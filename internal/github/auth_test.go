package github

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestDeviceFlowAndPersistence(t *testing.T) {
	var tokenAttempts atomic.Int32

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/login/device/code":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"device_code":      "dev-123",
				"user_code":        "ABCD-1234",
				"verification_uri": "https://github.com/login/device",
				"expires_in":       60,
				"interval":         1,
			})
		case "/login/oauth/access_token":
			n := tokenAttempts.Add(1)
			if n == 1 {
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "authorization_pending"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "gho_testtoken123"})
		case "/user":
			if r.Header.Get("Authorization") != "Bearer gho_testtoken123" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"login":      "Rhaluk",
				"name":       "Haluk",
				"avatar_url": "https://avatars.githubusercontent.com/u/1?v=4",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	storePath := filepath.Join(t.TempDir(), "github.json")
	store := NewStore(storePath)
	store.httpClient = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			res := rec.Result()
			if res.Body == nil {
				res.Body = io.NopCloser(bytes.NewReader(nil))
			}
			return res, nil
		}),
	}

	initial := store.Status()
	if initial.SignedIn || initial.Prompted {
		t.Fatalf("expected signed-out unprompted initial state, got %+v", initial)
	}

	ctx := context.Background()
	ch, err := store.RequestDeviceCode(ctx, "Ov23liTestClientID")
	if err != nil {
		t.Fatalf("RequestDeviceCode failed: %v", err)
	}
	if ch.UserCode != "ABCD-1234" {
		t.Fatalf("unexpected user code: %s", ch.UserCode)
	}

	status, err := store.PollDeviceToken(ctx, "Ov23liTestClientID", ch)
	if err != nil {
		t.Fatalf("PollDeviceToken failed: %v", err)
	}
	if !status.SignedIn || status.Login != "Rhaluk" || status.Name != "Haluk" {
		t.Fatalf("unexpected signed-in status: %+v", status)
	}
	if store.Token() != "gho_testtoken123" {
		t.Fatalf("unexpected stored token: %q", store.Token())
	}

	// Verify file permissions are owner-only (0600).
	info, err := os.Stat(storePath)
	if err != nil {
		t.Fatalf("os.Stat failed: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("expected 0600 permissions on github.json, got %o", perm)
	}

	// Verify reload from disk and sign out.
	reloaded := NewStore(storePath)
	if !reloaded.Status().SignedIn || reloaded.Status().ClientID != "Ov23liTestClientID" {
		t.Fatalf("expected persisted session on reload, got %+v", reloaded.Status())
	}

	afterOut := reloaded.SignOut()
	if afterOut.SignedIn || reloaded.Token() != "" || !afterOut.Prompted {
		t.Fatalf("expected signed out with prompted=true, got %+v", afterOut)
	}
}

func TestPKCECallbackAndWebCodeExchange(t *testing.T) {
	pkce, err := generatePKCE()
	if err != nil {
		t.Fatalf("generatePKCE failed: %v", err)
	}
	if len(pkce.verifier) < 43 || pkce.challenge == "" || pkce.state == "" {
		t.Fatalf("unexpected PKCE params: %+v", pkce)
	}

	var gotOutcome callbackOutcome
	h := newCallbackHandler(pkce.state, func(out callbackOutcome) { gotOutcome = out })

	// Favicon must not trigger callback delivery.
	favRec := httptest.NewRecorder()
	h.ServeHTTP(favRec, httptest.NewRequest(http.MethodGet, "/favicon.ico", nil))
	if gotOutcome.code != "" || gotOutcome.err != nil {
		t.Fatalf("favicon should be ignored, got %+v", gotOutcome)
	}

	// Valid callback delivers authorization code.
	cbRec := httptest.NewRecorder()
	h.ServeHTTP(cbRec, httptest.NewRequest(http.MethodGet, "/?code=auth_code_999&state="+pkce.state, nil))
	if cbRec.Code != http.StatusOK || gotOutcome.code != "auth_code_999" {
		t.Fatalf("expected code auth_code_999, got code=%d outcome=%+v", cbRec.Code, gotOutcome)
	}

	// ExchangeWebCode sends client_id, client_secret, code, redirect_uri, and code_verifier.
	store := NewStore(filepath.Join(t.TempDir(), "github.json"))
	store.httpClient = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			_ = req.ParseForm()
			if req.Form.Get("client_secret") != "sec_xyz" || req.Form.Get("code_verifier") != pkce.verifier {
				rec.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(rec).Encode(map[string]string{"error": "bad_params"})
			} else {
				_ = json.NewEncoder(rec).Encode(map[string]string{"access_token": "gho_web_ok"})
			}
			return rec.Result(), nil
		}),
	}

	tok, err := store.ExchangeWebCode(context.Background(), DefaultClientID, "sec_xyz", gotOutcome.code, "http://127.0.0.1:55555", pkce.verifier)
	if err != nil || tok != "gho_web_ok" {
		t.Fatalf("ExchangeWebCode failed: tok=%q err=%v", tok, err)
	}
}

func TestMaskAndDecodeClientSecret(t *testing.T) {
	const sample = "a1b2c3d4e5f60718293a4b5c6d7e8f9012345678"
	masked, err := EncodeClientSecret(sample)
	if err != nil {
		t.Fatalf("EncodeClientSecret failed: %v", err)
	}
	if !strings.HasPrefix(masked, "xor:") {
		t.Fatalf("expected xor: prefix, got %q", masked)
	}
	if strings.Contains(masked, sample) {
		t.Fatalf("masked output leaked plaintext secret")
	}
	if got := DecodeClientSecret(masked); got != sample {
		t.Fatalf("DecodeClientSecret mismatch: got %q, want %q", got, sample)
	}
}

func TestMultiAccountSwitchMigrateAndRemove(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "github.json")

	// Seed a legacy single-account github.json file to verify seamless migration.
	legacyJSON := `{"token":"gho_legacy_1","login":"Rhaluk","name":"Haluk Personal","avatarUrl":"https://avatars/1","prompted":true}`
	if err := os.WriteFile(storePath, []byte(legacyJSON), 0o600); err != nil {
		t.Fatalf("WriteFile legacy failed: %v", err)
	}

	store := NewStore(storePath)
	store.httpClient = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			rec.Header().Set("Content-Type", "application/json")
			switch req.Header.Get("Authorization") {
			case "Bearer gho_work_2":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"login":      "haluk-work",
					"name":       "Haluk Work",
					"avatar_url": "https://avatars/2",
				})
			case "Bearer gho_legacy_refreshed":
				_ = json.NewEncoder(rec).Encode(map[string]any{
					"login":      "Rhaluk",
					"name":       "Haluk Updated",
					"avatar_url": "https://avatars/1b",
				})
			default:
				rec.WriteHeader(http.StatusUnauthorized)
			}
			return rec.Result(), nil
		}),
	}

	// 1. Legacy single-account JSON migrates cleanly to Accounts[0].
	st0 := store.Status()
	if !st0.SignedIn || st0.Login != "Rhaluk" || len(st0.Accounts) != 1 || !st0.Accounts[0].Active {
		t.Fatalf("unexpected migrated status: %+v", st0)
	}
	if store.Token() != "gho_legacy_1" {
		t.Fatalf("unexpected legacy token: %q", store.Token())
	}

	// 2. Sign in a second account -> becomes active while keeping the first saved.
	ctx := context.Background()
	st1, err := store.SignInWithToken(ctx, "gho_work_2")
	if err != nil {
		t.Fatalf("SignInWithToken second account failed: %v", err)
	}
	if st1.Login != "haluk-work" || len(st1.Accounts) != 2 {
		t.Fatalf("expected 2 accounts with haluk-work active, got %+v", st1)
	}
	if store.Token() != "gho_work_2" {
		t.Fatalf("expected active token gho_work_2, got %q", store.Token())
	}

	// Verify authorize URL includes prompt=select_account when accounts exist.
	pkce, _ := generatePKCE()
	u := buildAuthorizeURL("https://github.com", DefaultClientID, "http://127.0.0.1:12345", pkce, len(st1.Accounts) > 0)
	if !strings.Contains(u, "prompt=select_account") {
		t.Fatalf("expected prompt=select_account in authorize URL, got %s", u)
	}

	// 3. Instant switch back to first account (case-insensitive login).
	switched, err := store.SwitchAccount("rhaluk")
	if err != nil {
		t.Fatalf("SwitchAccount failed: %v", err)
	}
	if switched.Login != "Rhaluk" || store.Token() != "gho_legacy_1" {
		t.Fatalf("expected Rhaluk active with legacy token, got status=%+v tok=%q", switched, store.Token())
	}

	// 4. Re-authenticating an existing account updates it in place without duplicating.
	updated, err := store.SignInWithToken(ctx, "gho_legacy_refreshed")
	if err != nil {
		t.Fatalf("SignInWithToken refresh failed: %v", err)
	}
	if len(updated.Accounts) != 2 || updated.Name != "Haluk Updated" || store.Token() != "gho_legacy_refreshed" {
		t.Fatalf("expected in-place account update, got %+v", updated)
	}

	// 5. Removing active account promotes the remaining saved account automatically.
	afterRemoveActive := store.RemoveAccount("Rhaluk")
	if !afterRemoveActive.SignedIn || afterRemoveActive.Login != "haluk-work" || len(afterRemoveActive.Accounts) != 1 {
		t.Fatalf("expected fallback to haluk-work after removing Rhaluk, got %+v", afterRemoveActive)
	}
	if store.Token() != "gho_work_2" {
		t.Fatalf("expected gho_work_2 after fallback, got %q", store.Token())
	}

	// 6. SignOutAll clears everything.
	afterAll := store.SignOutAll()
	if afterAll.SignedIn || len(afterAll.Accounts) != 0 || store.Token() != "" {
		t.Fatalf("expected empty signed-out state after SignOutAll, got %+v", afterAll)
	}
}
