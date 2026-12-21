package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestListRemotesAndPushPull(t *testing.T) {
	bareDir := t.TempDir()
	if out, err := exec.Command("git", "init", "--bare", bareDir).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare failed: %v (%s)", err, out)
	}

	workDir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", workDir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, out)
		}
	}

	run("init", "-b", "main")
	run("config", "user.name", "Test")
	run("config", "user.email", "test@example.com")

	if err := os.WriteFile(filepath.Join(workDir, "a.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	run("add", "a.txt")
	run("commit", "-m", "initial")

	// No remotes initially.
	remotes, err := ListRemotes(workDir)
	if err != nil {
		t.Fatalf("ListRemotes failed: %v", err)
	}
	if len(remotes) != 0 {
		t.Fatalf("expected 0 remotes, got %v", remotes)
	}

	run("remote", "add", "origin", bareDir)
	run("remote", "add", "backup", bareDir)

	remotes, err = ListRemotes(workDir)
	if err != nil {
		t.Fatalf("ListRemotes failed: %v", err)
	}
	if len(remotes) != 2 {
		t.Fatalf("expected 2 remotes, got %v", remotes)
	}

	// Push to explicit remote.
	if _, err := Push(workDir, "origin"); err != nil {
		t.Fatalf("Push to origin failed: %v", err)
	}

	// Set upstream and test Pull with explicit remote.
	run("branch", "--set-upstream-to=origin/main", "main")
	if _, err := Pull(workDir, "origin"); err != nil {
		t.Fatalf("Pull failed: %v", err)
	}
}
