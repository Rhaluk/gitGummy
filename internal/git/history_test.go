package git

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
)

func TestGetCommitHistory(t *testing.T) {
	dir := t.TempDir()

	repo, err := gogit.PlainInit(dir, false)
	if err != nil {
		t.Fatalf("PlainInit failed: %v", err)
	}

	// Empty repo before any commits should return an empty slice, not an error.
	emptyCommits, err := GetCommitHistory(dir, 0)
	if err != nil {
		t.Fatalf("expected no error on unborn HEAD, got: %v", err)
	}
	if len(emptyCommits) != 0 {
		t.Fatalf("expected 0 commits, got %d", len(emptyCommits))
	}

	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("Worktree failed: %v", err)
	}

	writeAndCommit := func(relPath, content, msg string, when time.Time) string {
		full := filepath.Join(dir, relPath)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("MkdirAll failed: %v", err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("WriteFile failed: %v", err)
		}
		if _, err := wt.Add(relPath); err != nil {
			t.Fatalf("wt.Add failed: %v", err)
		}
		sig := &object.Signature{
			Name:  "Test Author",
			Email: "test@example.com",
			When:  when,
		}
		h, err := wt.Commit(msg, &gogit.CommitOptions{
			Author:    sig,
			Committer: sig,
		})
		if err != nil {
			t.Fatalf("wt.Commit failed: %v", err)
		}
		return h.String()
	}

	t1 := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

	firstHash := writeAndCommit("README.md", "hello\n", "feat: initial readme\n\nBody details here.", t1)
	secondHash := writeAndCommit("sub/app.txt", "v2\n", "fix: add nested file", t2)

	// Query from a nested subdirectory to verify DetectDotGit works.
	subDir := filepath.Join(dir, "sub")
	commits, err := GetCommitHistory(subDir, 0)
	if err != nil {
		t.Fatalf("GetCommitHistory failed: %v", err)
	}

	if len(commits) != 2 {
		t.Fatalf("expected 2 commits, got %d", len(commits))
	}

	if commits[0].Hash != secondHash {
		t.Errorf("expected latest commit %s, got %s", secondHash, commits[0].Hash)
	}
	if commits[0].Subject != "fix: add nested file" {
		t.Errorf("unexpected subject: %q", commits[0].Subject)
	}
	if len(commits[0].Parents) != 1 || commits[0].Parents[0] != firstHash {
		t.Errorf("expected parent %s, got %v", firstHash, commits[0].Parents)
	}

	if commits[1].Hash != firstHash {
		t.Errorf("expected first commit %s, got %s", firstHash, commits[1].Hash)
	}
	if commits[1].Subject != "feat: initial readme" {
		t.Errorf("unexpected first commit subject: %q", commits[1].Subject)
	}
	if commits[1].Message != "feat: initial readme\n\nBody details here." {
		t.Errorf("unexpected full message: %q", commits[1].Message)
	}
	if len(commits[1].ShortHash) != 7 {
		t.Errorf("expected 7-char short hash, got %q", commits[1].ShortHash)
	}
	if len(commits[1].Parents) != 0 {
		t.Errorf("expected 0 parents on root commit, got %v", commits[1].Parents)
	}

	// Verify limit parameter.
	limited, err := GetCommitHistory(dir, 1)
	if err != nil {
		t.Fatalf("GetCommitHistory with limit failed: %v", err)
	}
	if len(limited) != 1 || limited[0].Hash != secondHash {
		t.Fatalf("expected 1 commit (%s), got %+v", secondHash, limited)
	}
}

func TestGetCommitHistoryErrors(t *testing.T) {
	if _, err := GetCommitHistory("   ", 0); !errors.Is(err, ErrEmptyPath) {
		t.Errorf("expected ErrEmptyPath, got %v", err)
	}

	nonRepo := t.TempDir()
	if _, err := GetCommitHistory(nonRepo, 0); !errors.Is(err, ErrNotARepository) {
		t.Errorf("expected ErrNotARepository, got %v", err)
	}
}

// Regression: git names some packs "loose-*" (e.g. after `git maintenance`),
// which go-git cannot read ("object not found").
func TestGetCommitHistoryNonStandardPackNames(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, out)
		}
	}
	run("init", "-b", "main")
	run("config", "user.name", "Test")
	run("config", "user.email", "test@example.com")
	for _, msg := range []string{"one", "two\n\nbody text"} {
		run("commit", "--allow-empty", "-m", msg)
	}
	run("repack", "-a", "-d")

	packDir := filepath.Join(dir, ".git", "objects", "pack")
	entries, err := os.ReadDir(packDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "pack-") {
			old := filepath.Join(packDir, e.Name())
			if err := os.Rename(old, filepath.Join(packDir, "loose-"+strings.TrimPrefix(e.Name(), "pack-"))); err != nil {
				t.Fatal(err)
			}
		}
	}

	commits, err := GetCommitHistory(dir, 0)
	if err != nil {
		t.Fatalf("GetCommitHistory: %v", err)
	}
	if len(commits) != 2 || commits[0].Subject != "two" || commits[0].Message != "two\n\nbody text" || len(commits[0].Parents) != 1 {
		t.Fatalf("unexpected commits: %+v", commits)
	}
	if limited, _ := GetCommitHistory(dir, 1); len(limited) != 1 {
		t.Fatalf("limit not applied: %d", len(limited))
	}
}
