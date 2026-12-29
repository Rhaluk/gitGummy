package github

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseGitHubRepo(t *testing.T) {
	cases := []struct {
		url   string
		owner string
		repo  string
		ok    bool
	}{
		{"https://github.com/Rhaluk/gitGummy.git", "Rhaluk", "gitGummy", true},
		{"https://github.com/Rhaluk/gitGummy", "Rhaluk", "gitGummy", true},
		{"git@github.com:BatuhanPotuk/voicecast.git", "BatuhanPotuk", "voicecast", true},
		{"ssh://git@github.com/org-1/my-repo.git", "org-1", "my-repo", true},
		{"https://gitlab.com/foo/bar.git", "", "", false},
	}
	for _, tc := range cases {
		owner, repo, ok := ParseGitHubRepo(tc.url)
		if ok != tc.ok || owner != tc.owner || repo != tc.repo {
			t.Errorf("ParseGitHubRepo(%q) = (%q, %q, %v), want (%q, %q, %v)",
				tc.url, owner, repo, ok, tc.owner, tc.repo, tc.ok)
		}
	}
}

func TestResolveCommitAvatarsSignedOutAndSignedIn(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/user":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"login":      "Rhaluk",
				"name":       "Haluk",
				"avatar_url": "https://avatars.githubusercontent.com/u/101?v=4",
			})
		case r.URL.Path == "/repos/Rhaluk/gitGummy/commits":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"commit": map[string]any{
						"author": map[string]any{"name": "haluk", "email": "halukr64@gmail.com"},
					},
					"author": map[string]any{
						"login":      "Rhaluk",
						"avatar_url": "https://avatars.githubusercontent.com/u/101?v=4",
					},
				},
			})
		case r.URL.Path == "/repos/Rhaluk/gitGummy/contributors":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"login": "BatuhanPotuk", "avatar_url": "https://avatars.githubusercontent.com/u/202?v=4"},
			})
		case r.URL.Path == "/search/commits":
			if strings.Contains(r.URL.RawQuery, "otherdev%40gmail.com") || strings.Contains(r.URL.RawQuery, "otherdev@gmail.com") {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"items": []map[string]any{
						{"author": map[string]any{"login": "otherdev", "avatar_url": "https://avatars.githubusercontent.com/u/303?v=4"}},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{}})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{}})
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

	queries := []CommitAuthorQuery{
		{Key: "halukr64@gmail.com|haluk", Name: "haluk", Email: "halukr64@gmail.com", SampleHash: "abcdef1234567"},
		{Key: "999+octocat@users.noreply.github.com|octocat", Name: "octocat", Email: "999+octocat@users.noreply.github.com"},
		{Key: "b@x.io|batuhanpotuk", Name: "BatuhanPotuk", Email: "b@x.io"},
		{Key: "otherdev@gmail.com|other dev", Name: "Other Dev", Email: "otherdev@gmail.com"},
	}

	// Signed-out must return empty without resolving avatars.
	if got := store.ResolveCommitAvatars(context.Background(), []string{"https://github.com/Rhaluk/gitGummy.git"}, queries); len(got) != 0 {
		t.Fatalf("expected empty map when signed out, got %+v", got)
	}

	// Sign in and resolve.
	if _, err := store.SignInWithToken(context.Background(), "gho_valid"); err != nil {
		t.Fatalf("SignInWithToken failed: %v", err)
	}
	got := store.ResolveCommitAvatars(context.Background(), []string{"https://github.com/Rhaluk/gitGummy.git"}, queries)
	if !strings.Contains(got["halukr64@gmail.com|haluk"], "/u/101?") {
		t.Errorf("expected Rhaluk avatar for haluk <halukr64@gmail.com>, got %q", got["halukr64@gmail.com|haluk"])
	}
	if !strings.Contains(got["999+octocat@users.noreply.github.com|octocat"], "/u/999?") {
		t.Errorf("expected noreply id 999 avatar, got %q", got["999+octocat@users.noreply.github.com|octocat"])
	}
	if !strings.Contains(got["b@x.io|batuhanpotuk"], "/u/202?") {
		t.Errorf("expected BatuhanPotuk contributor avatar, got %q", got["b@x.io|batuhanpotuk"])
	}
	if !strings.Contains(got["otherdev@gmail.com|other dev"], "/u/303?") {
		t.Errorf("expected commit-search avatar for otherdev@gmail.com, got %q", got["otherdev@gmail.com|other dev"])
	}
}
