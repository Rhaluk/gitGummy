package git

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSwitchBranchAndWorktrees(t *testing.T) {
	bare := t.TempDir()
	if out, err := exec.Command("git", "init", "--bare", "-b", "main", bare).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	dir, run := newTestRepo(t)
	run("commit", "--allow-empty", "-m", "one")
	run("branch", "feature/x")
	run("branch", "other")
	run("remote", "add", "origin", bare)
	run("push", "-q", "origin", "main", "feature/x")
	run("branch", "-q", "-D", "feature/x")
	run("checkout", "-q", "-b", "remote-only-src")
	run("push", "-q", "origin", "remote-only-src:only-remote")
	run("checkout", "-q", "main")
	run("fetch", "-q", "origin")

	// Local switch.
	if err := SwitchBranch(dir, "other", false); err != nil {
		t.Fatal(err)
	}
	if run("branch", "--show-current") != "other" {
		t.Fatal("not on other")
	}
	// Remote branch with no local one: creates a tracking branch.
	if err := SwitchBranch(dir, "origin/feature/x", true); err != nil {
		t.Fatal(err)
	}
	if run("branch", "--show-current") != "feature/x" || run("rev-parse", "--abbrev-ref", "feature/x@{upstream}") != "origin/feature/x" {
		t.Fatal("tracking branch not created")
	}
	// Remote branch whose local branch exists: switches to it.
	run("switch", "-q", "main")
	if err := SwitchBranch(dir, "origin/feature/x", true); err != nil || run("branch", "--show-current") != "feature/x" {
		t.Fatalf("switch to existing local: %v", err)
	}
	if err := SwitchBranch(dir, "nope/x", true); err == nil {
		t.Fatal("unknown remote must fail")
	}
	run("switch", "-q", "main")

	// Open a branch in its own worktree, next to the main checkout.
	path, err := OpenBranchWorktree(dir, "feature/x", false)
	if err != nil {
		t.Fatal(err)
	}
	real := mustEval(t, dir)
	want := filepath.Join(filepath.Dir(real), filepath.Base(real)+".worktrees", "feature-x")
	if path != want {
		t.Fatalf("path %q, want %q", path, want)
	}
	if b, _ := exec.Command("git", "-C", path, "branch", "--show-current").Output(); strings.TrimSpace(string(b)) != "feature/x" {
		t.Fatal("worktree not on feature/x")
	}
	// Reused on a second open, also from inside the worktree.
	if again, err := OpenBranchWorktree(path, "feature/x", false); err != nil || again != path {
		t.Fatalf("reuse: %q, %v", again, err)
	}
	// The main checkout's branch opens the main checkout.
	if p, err := OpenBranchWorktree(path, "main", false); err != nil || p != mustEval(t, dir) {
		t.Fatalf("main: %q, %v", p, err)
	}
	// A branch checked out elsewhere cannot be switched to here.
	if err := SwitchBranch(dir, "feature/x", false); err == nil {
		t.Fatal("switching to a branch used by another worktree must fail")
	}
	// Remote-only branch in a new worktree gets a tracking branch.
	p2, err := OpenBranchWorktree(dir, "origin/only-remote", true)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := exec.Command("git", "-C", p2, "rev-parse", "--abbrev-ref", "@{upstream}").Output(); strings.TrimSpace(string(b)) != "origin/only-remote" {
		t.Fatal("remote worktree not tracking")
	}

	trees, err := ListWorktrees(dir)
	if err != nil || len(trees) != 3 || trees[0].Branch != "main" {
		t.Fatalf("worktrees: %+v, %v", trees, err)
	}
}

func mustEval(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// Regression: a worktree whose folder was deleted made its branch look
// checked out elsewhere, so the branch menu opened a tab for a missing folder.
func TestStaleWorktreeIsIgnoredAndPruned(t *testing.T) {
	dir, run := newTestRepo(t)
	run("commit", "--allow-empty", "-m", "one")
	run("branch", "side")
	stale := filepath.Join(t.TempDir(), "gone")
	run("worktree", "add", "-q", stale, "side")
	if err := os.RemoveAll(stale); err != nil {
		t.Fatal(err)
	}

	trees, err := ListWorktrees(dir)
	if err != nil || len(trees) != 1 {
		t.Fatalf("stale worktree listed: %+v, %v", trees, err)
	}
	// Opening the branch makes a fresh worktree instead of the missing one.
	path, err := OpenBranchWorktree(dir, "side", false)
	if err != nil {
		t.Fatal(err)
	}
	if path == stale {
		t.Fatal("returned the deleted folder")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("new worktree missing: %v", err)
	}
	run("worktree", "remove", path)

	// Switching to a branch held by a deleted worktree works too.
	stale2 := filepath.Join(t.TempDir(), "gone2")
	run("worktree", "add", "-q", stale2, "side")
	os.RemoveAll(stale2)
	if err := SwitchBranch(dir, "side", false); err != nil {
		t.Fatalf("switch blocked by stale worktree: %v", err)
	}

	if _, err := GetCommitLog(stale2, 0, 0); !errors.Is(err, ErrFolderMissing) {
		t.Fatalf("missing folder error: %v", err)
	}
}
