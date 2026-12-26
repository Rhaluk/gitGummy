package github

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestDeriveNotificationWebURL(t *testing.T) {
	cases := []struct {
		repo, html, kind, api, want string
	}{
		{
			"Rhaluk/gitGummy",
			"https://github.com/Rhaluk/gitGummy",
			"PullRequest",
			"https://api.github.com/repos/Rhaluk/gitGummy/pulls/6",
			"https://github.com/Rhaluk/gitGummy/pull/6",
		},
		{
			"Rhaluk/gitGummy",
			"https://github.com/Rhaluk/gitGummy",
			"Issue",
			"https://api.github.com/repos/Rhaluk/gitGummy/issues/14",
			"https://github.com/Rhaluk/gitGummy/issues/14",
		},
		{
			"Rhaluk/gitGummy",
			"https://github.com/Rhaluk/gitGummy",
			"Commit",
			"https://api.github.com/repos/Rhaluk/gitGummy/commits/d2cb7a5",
			"https://github.com/Rhaluk/gitGummy/commit/d2cb7a5",
		},
		{
			"Rhaluk/gitGummy",
			"https://github.com/Rhaluk/gitGummy",
			"CheckSuite",
			"",
			"https://github.com/Rhaluk/gitGummy/actions",
		},
		{
			"Rhaluk/gitGummy",
			"https://github.com/Rhaluk/gitGummy",
			"Release",
			"https://api.github.com/repos/Rhaluk/gitGummy/releases/9876",
			"https://github.com/Rhaluk/gitGummy/releases",
		},
	}

	for _, tc := range cases {
		if got := deriveNotificationWebURL(tc.repo, tc.html, tc.kind, tc.api); got != tc.want {
			t.Errorf("deriveNotificationWebURL(%q, %q) = %q, want %q", tc.kind, tc.api, got, tc.want)
		}
	}
}

func TestListAndMarkNotifications(t *testing.T) {
	var patchedThread atomic.Value
	var markedAll atomic.Bool

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/user":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"login":      "Rhaluk",
				"name":       "Haluk",
				"avatar_url": "https://avatars.githubusercontent.com/u/101?v=4",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/notifications":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id":         "thread-42",
					"unread":     true,
					"reason":     "review_requested",
					"updated_at": "2026-12-26T20:00:00Z",
					"repository": map[string]any{
						"full_name": "Rhaluk/gitGummy",
						"html_url":  "https://github.com/Rhaluk/gitGummy",
					},
					"subject": map[string]any{
						"title": "feat: add release drag-and-drop uploader",
						"type":  "PullRequest",
						"url":   "https://api.github.com/repos/Rhaluk/gitGummy/pulls/12",
					},
				},
			})
		case r.Method == http.MethodPatch && r.URL.Path == "/notifications/threads/thread-42":
			patchedThread.Store("thread-42")
			w.WriteHeader(http.StatusResetContent)
		case r.Method == http.MethodPut && r.URL.Path == "/notifications":
			markedAll.Store(true)
			w.WriteHeader(http.StatusAccepted)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	store := NewStore(filepath.Join(t.TempDir(), "github.json"))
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

	ctx := context.Background()
	// Signed out returns empty list with no error.
	if list, err := store.ListNotifications(ctx, 20); err != nil || len(list) != 0 {
		t.Fatalf("expected empty list when signed out, got len=%d err=%v", len(list), err)
	}

	if _, err := store.SignInWithToken(ctx, "gho_test"); err != nil {
		t.Fatalf("SignInWithToken failed: %v", err)
	}

	list, err := store.ListNotifications(ctx, 20)
	if err != nil || len(list) != 1 {
		t.Fatalf("ListNotifications failed: len=%d err=%v", len(list), err)
	}
	if list[0].ID != "thread-42" || !list[0].Unread || list[0].WebURL != "https://github.com/Rhaluk/gitGummy/pull/12" {
		t.Fatalf("unexpected notification item: %+v", list[0])
	}

	if err := store.MarkNotificationRead(ctx, "thread-42"); err != nil || patchedThread.Load() != "thread-42" {
		t.Fatalf("MarkNotificationRead failed: err=%v patched=%v", err, patchedThread.Load())
	}
	if err := store.MarkAllNotificationsRead(ctx); err != nil || !markedAll.Load() {
		t.Fatalf("MarkAllNotificationsRead failed: err=%v markedAll=%v", err, markedAll.Load())
	}
}
