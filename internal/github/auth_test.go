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
