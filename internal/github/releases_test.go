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

func TestCreateReleaseAndStreamDMGEXEAssets(t *testing.T) {
	tmpDir := t.TempDir()
	dmgPath := filepath.Join(tmpDir, "GitGummy-0.2.0-arm64.dmg")
	exePath := filepath.Join(tmpDir, "GitGummy-0.2.0-setup.exe")
	if err := os.WriteFile(dmgPath, bytes.Repeat([]byte("DMGDATA!"), 1024), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exePath, bytes.Repeat([]byte("MZ-EXE!!"), 512), 0o644); err != nil {
		t.Fatal(err)
	}

	var uploadedNames []string
	var uploadedSizes []int64
	var progressCalls atomic.Int32

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/user":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"login":      "Rhaluk",
				"name":       "Haluk",
				"avatar_url": "https://avatars.githubusercontent.com/u/101?v=4",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/repos/Rhaluk/gitGummy/releases/generate-notes":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"name": "v0.2.0",
				"body": "## What's Changed\n* Added drag-and-drop release builder",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/repos/Rhaluk/gitGummy/releases":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":               777,
				"tag_name":         "v0.2.0",
				"target_commitish": "main",
				"name":             "GitGummy v0.2.0",
				"body":             "Desktop builds",
				"draft":            true,
				"prerelease":       false,
				"html_url":         "https://github.com/Rhaluk/gitGummy/releases/tag/v0.2.0",
				"upload_url":       "https://uploads.github.com/repos/Rhaluk/gitGummy/releases/777/assets{?name,label}",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/repos/Rhaluk/gitGummy/releases/777/assets":
			data, _ := io.ReadAll(r.Body)
			name := r.URL.Query().Get("name")
			uploadedNames = append(uploadedNames, name)
			uploadedSizes = append(uploadedSizes, int64(len(data)))
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":                   1000 + len(uploadedNames),
				"name":                 name,
				"size":                 len(data),
				"download_count":       0,
				"content_type":         r.Header.Get("Content-Type"),
				"browser_download_url": "https://github.com/Rhaluk/gitGummy/releases/download/v0.2.0/" + name,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/Rhaluk/gitGummy/releases/777":
			assets := make([]map[string]any, 0, len(uploadedNames))
			for i, n := range uploadedNames {
				assets = append(assets, map[string]any{
					"id":                   1001 + i,
					"name":                 n,
					"size":                 uploadedSizes[i],
					"download_count":       0,
					"browser_download_url": "https://github.com/Rhaluk/gitGummy/releases/download/v0.2.0/" + n,
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":         777,
				"tag_name":   "v0.2.0",
				"name":       "GitGummy v0.2.0",
				"draft":      true,
				"html_url":   "https://github.com/Rhaluk/gitGummy/releases/tag/v0.2.0",
				"upload_url": "https://uploads.github.com/repos/Rhaluk/gitGummy/releases/777/assets{?name,label}",
				"assets":     assets,
			})
		case r.Method == http.MethodPatch && r.URL.Path == "/repos/Rhaluk/gitGummy/releases/777":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":       777,
				"tag_name": "v0.2.0",
				"name":     "GitGummy v0.2.0",
				"draft":    false,
				"html_url": "https://github.com/Rhaluk/gitGummy/releases/tag/v0.2.0",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	store := NewStore(filepath.Join(tmpDir, "github.json"))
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
	if _, err := store.SignInWithToken(ctx, "gho_release_test"); err != nil {
		t.Fatalf("SignInWithToken failed: %v", err)
	}

	notes, err := store.GenerateReleaseNotes(ctx, "Rhaluk", "gitGummy", "v0.2.0", "main")
	if err != nil || notes.Body == "" {
		t.Fatalf("GenerateReleaseNotes failed: notes=%+v err=%v", notes, err)
	}

	created, err := store.CreateRelease(ctx, "Rhaluk", "gitGummy", CreateReleaseInput{
		TagName:    "v0.2.0",
		Target:     "main",
		Name:       "GitGummy v0.2.0",
		Body:       notes.Body,
		Draft:      true,
		AssetPaths: []string{dmgPath, exePath},
	}, func(p ReleaseUploadProgress) {
		progressCalls.Add(1)
	})
	if err != nil {
		t.Fatalf("CreateRelease failed: %v", err)
	}
	if len(created.Assets) != 2 || created.Assets[0].Name != "GitGummy-0.2.0-arm64.dmg" || created.Assets[1].Name != "GitGummy-0.2.0-setup.exe" {
		t.Fatalf("unexpected uploaded assets: %+v", created.Assets)
	}
	if uploadedSizes[0] != 8192 || uploadedSizes[1] != 4096 {
		t.Fatalf("unexpected streamed asset sizes: %v", uploadedSizes)
	}
	if progressCalls.Load() < 2 {
		t.Fatalf("expected upload progress callbacks, got %d", progressCalls.Load())
	}

	published, err := store.PublishDraftRelease(ctx, "Rhaluk", "gitGummy", 777)
	if err != nil || published.Draft {
		t.Fatalf("PublishDraftRelease failed: rel=%+v err=%v", published, err)
	}

	// Verify .app directory bundle warning and 0-byte file rejection.
	appBundle := filepath.Join(tmpDir, "GitGummy.app")
	if err := os.MkdirAll(appBundle, 0o755); err != nil {
		t.Fatal(err)
	}
	emptyFile := filepath.Join(tmpDir, "empty.dmg")
	if err := os.WriteFile(emptyFile, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	validFiles, warnings := InspectLocalFilesWithNotes([]string{appBundle, emptyFile, dmgPath})
	if len(validFiles) != 1 || validFiles[0].Name != "GitGummy-0.2.0-arm64.dmg" {
		t.Fatalf("expected only non-empty dmg to pass, got %+v", validFiles)
	}
	if len(warnings) != 2 {
		t.Fatalf("expected 2 warnings (.app bundle + 0-byte file), got %v", warnings)
	}
}
