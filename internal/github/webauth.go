package github

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

var ErrMissingClientSecret = errors.New("GitHub OAuth Client Secret is not configured")

const webAuthTimeout = 5 * time.Minute

type pkceParams struct {
	state     string
	verifier  string
	challenge string
}

func generatePKCE() (pkceParams, error) {
	verifierBytes := make([]byte, 32)
	if _, err := rand.Read(verifierBytes); err != nil {
		return pkceParams{}, err
	}
	stateBytes := make([]byte, 16)
	if _, err := rand.Read(stateBytes); err != nil {
		return pkceParams{}, err
	}

	verifier := base64.RawURLEncoding.EncodeToString(verifierBytes)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	state := base64.RawURLEncoding.EncodeToString(stateBytes)

	return pkceParams{
		state:     state,
		verifier:  verifier,
		challenge: challenge,
	}, nil
}

func buildAuthorizeURL(oauthBase, clientID, redirectURI string, pkce pkceParams, selectAccount bool) string {
	q := url.Values{
		"client_id":             {clientID},
		"redirect_uri":          {redirectURI},
		"scope":                 {DefaultScopes},
		"state":                 {pkce.state},
		"code_challenge":        {pkce.challenge},
		"code_challenge_method": {"S256"},
	}
	if selectAccount {
		q.Set("prompt", "select_account")
	}
	return strings.TrimRight(oauthBase, "/") + "/login/oauth/authorize?" + q.Encode()
}

type callbackOutcome struct {
	code string
	err  error
}

func newCallbackHandler(expectedState string, deliver func(callbackOutcome)) http.Handler {
	var once sync.Once
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/favicon.ico" {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		q := r.URL.Query()
		gotState := q.Get("state")
		if subtle.ConstantTimeCompare([]byte(gotState), []byte(expectedState)) != 1 {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, renderCallbackHTML(false, "Invalid OAuth state parameter. Please return to GitGummy and try again."))
			once.Do(func() {
				deliver(callbackOutcome{err: errors.New("OAuth state mismatch")})
			})
			return
		}

		if errCode := q.Get("error"); errCode != "" {
			desc := q.Get("error_description")
			if desc == "" {
				desc = errCode
			}
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, renderCallbackHTML(false, desc))
			once.Do(func() {
				if errCode == "access_denied" {
					deliver(callbackOutcome{err: ErrAuthDenied})
				} else {
					deliver(callbackOutcome{err: errors.New(desc)})
				}
			})
			return
		}

		code := strings.TrimSpace(q.Get("code"))
		if code == "" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, renderCallbackHTML(false, "Missing authorization code."))
			return
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, renderCallbackHTML(true, "You are signed in to GitGummy. You can close this browser tab."))
		once.Do(func() {
			deliver(callbackOutcome{code: code})
		})
	})
}

func renderCallbackHTML(ok bool, message string) string {
	title := "GitGummy Authorized"
	accent := "#3aa0d8"
	if !ok {
		title = "Authorization Cancelled"
		accent = "#e5534b"
	}
	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8" />
<title>%s</title>
<style>
  body { margin: 0; height: 100vh; display: grid; place-items: center; background: #1b1d23; color: #d7dae0; font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif; }
  .card { max-width: 420px; padding: 28px 32px; border-radius: 8px; background: #22252c; border: 1px solid #33363f; text-align: center; box-shadow: 0 20px 40px rgba(0,0,0,.45); }
  .dot { width: 10px; height: 10px; border-radius: 50%%; background: %s; display: inline-block; margin-right: 8px; }
  h1 { font-size: 16px; margin: 0 0 10px; display: flex; align-items: center; justify-content: center; }
  p { font-size: 13px; color: #8a8f9a; margin: 0; line-height: 1.5; }
</style>
</head>
<body>
  <div class="card">
    <h1><span class="dot"></span>%s</h1>
    <p>%s</p>
  </div>
  <script>setTimeout(function(){ try { window.close(); } catch(e){} }, 1200);</script>
</body>
</html>`, html.EscapeString(title), accent, html.EscapeString(title), html.EscapeString(message))
}

// StartLoopbackWebFlow starts a temporary 127.0.0.1 HTTP callback listener and
// returns the GitHub OAuth authorize URL (with PKCE S256) plus a wait function
// that exchanges the callback code and signs the user in without any one-time code entry.
func (s *Store) StartLoopbackWebFlow(ctx context.Context, clientID string) (string, func() (AccountStatus, error), error) {
	cid := s.ResolveClientID(clientID)
	if cid == "" {
		return "", nil, ErrMissingClientID
	}
	secret := s.ResolveClientSecret()
	if secret == "" {
		return "", nil, ErrMissingClientSecret
	}

	pkce, err := generatePKCE()
	if err != nil {
		return "", nil, fmt.Errorf("failed to generate PKCE parameters: %w", err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, fmt.Errorf("failed to start local callback listener: %w", err)
	}

	port := ln.Addr().(*net.TCPAddr).Port
	redirectURI := fmt.Sprintf("http://127.0.0.1:%d", port)
	// When at least one GitHub account is already connected, ask GitHub to show its
	// account picker instead of silently re-authorizing the active browser session.
	selectAccount := len(s.Status().Accounts) > 0
	authURL := buildAuthorizeURL(s.oauthBaseURL, cid, redirectURI, pkce, selectAccount)

	resultCh := make(chan callbackOutcome, 1)
	srv := &http.Server{
		Handler:           newCallbackHandler(pkce.state, func(out callbackOutcome) { resultCh <- out }),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		_ = srv.Serve(ln)
	}()

	wait := func() (AccountStatus, error) {
		defer func() {
			shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = srv.Shutdown(shutCtx)
			_ = ln.Close()
		}()

		timer := time.NewTimer(webAuthTimeout)
		defer timer.Stop()

		select {
		case <-ctx.Done():
			return AccountStatus{}, ctx.Err()
		case <-timer.C:
			return AccountStatus{}, ErrAuthExpired
		case out := <-resultCh:
			if out.err != nil {
				return AccountStatus{}, out.err
			}
			exCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			token, err := s.ExchangeWebCode(exCtx, cid, secret, out.code, redirectURI, pkce.verifier)
			if err != nil {
				return AccountStatus{}, err
			}
			return s.SignInWithToken(exCtx, token)
		}
	}

	return authURL, wait, nil
}

// ExchangeWebCode trades an OAuth authorization code + PKCE verifier for an access token.
func (s *Store) ExchangeWebCode(
	ctx context.Context,
	clientID, clientSecret, code, redirectURI, codeVerifier string,
) (string, error) {
	form := url.Values{
		"client_id":     {clientID},
		"client_secret": {clientSecret},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"code_verifier": {codeVerifier},
	}
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		strings.TrimRight(s.oauthBaseURL, "/")+"/login/oauth/access_token",
		strings.NewReader(form.Encode()),
	)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to exchange GitHub authorization code: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	var payload struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
		ErrorDesc   string `json:"error_description"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", fmt.Errorf("unexpected GitHub OAuth response (HTTP %d)", resp.StatusCode)
	}
	if payload.AccessToken == "" {
		msg := payload.ErrorDesc
		if msg == "" {
			msg = payload.Error
		}
		if msg == "" {
			msg = "GitHub code exchange failed"
		}
		return "", errors.New(msg)
	}
	return payload.AccessToken, nil
}
