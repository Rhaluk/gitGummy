package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitUndoTestRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestGitServiceUndoIntegration(t *testing.T) {
	dir := t.TempDir()
	gitUndoTestRun(t, dir, "init", "-b", "main")
	gitUndoTestRun(t, dir, "config", "user.name", "Test")
	gitUndoTestRun(t, dir, "config", "user.email", "test@example.com")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitUndoTestRun(t, dir, "add", ".")
	gitUndoTestRun(t, dir, "commit", "-m", "initial")
	initial := gitUndoTestRun(t, dir, "rev-parse", "HEAD")

	svc := NewGitService(nil, nil)

	// StageFiles through the service is recorded automatically.
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := svc.StageFiles(dir, []string{"a.txt"}); err != nil {
		t.Fatalf("StageFiles: %v", err)
	}
	state, err := svc.GetUndoState(dir)
	if err != nil {
		t.Fatalf("GetUndoState: %v", err)
	}
	if !state.CanUndo || state.UndoLabel != "Stage files" {
		t.Fatalf("expected recorded Stage files entry, got %+v", state)
	}

	// Commit through the service, labeled with the summary.
	if _, err := svc.Commit(dir, "service commit", "", false, false); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	committed := gitUndoTestRun(t, dir, "rev-parse", "HEAD")
	if committed == initial {
		t.Fatal("commit did not advance HEAD")
	}
	state, err = svc.GetUndoState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !state.CanUndo || state.UndoLabel != "Commit: service commit" || len(state.UndoEntries) != 2 {
		t.Fatalf("unexpected state after commit: %+v", state)
	}
	if state.UndoEntries[0].Source != "ui" || state.UndoEntries[1].Source != "ui" {
		t.Fatalf("expected ui sources, got %+v", state.UndoEntries)
	}

	// Undo the commit: returns to staged change.
	res, err := svc.Undo(dir, false)
	if err != nil {
		t.Fatalf("Undo: %v", err)
	}
	if !res.Applied || res.Label != "Commit: service commit" {
		t.Fatalf("unexpected undo result: %+v", res)
	}
	if got := gitUndoTestRun(t, dir, "rev-parse", "HEAD"); got != initial {
		t.Fatalf("HEAD after undo = %s, want %s", got, initial)
	}
	if st := gitUndoTestRun(t, dir, "status", "--porcelain=v1"); st != "M  a.txt" {
		t.Fatalf("status after undo commit = %q, want staged change", st)
	}
	if !res.State.CanRedo || res.State.RedoLabel != "Commit: service commit" {
		t.Fatalf("redo state wrong: %+v", res.State)
	}

	// Redo the commit.
	res, err = svc.Redo(dir, false)
	if err != nil {
		t.Fatalf("Redo: %v", err)
	}
	if !res.Applied {
		t.Fatalf("redo not applied: %+v", res)
	}
	if got := gitUndoTestRun(t, dir, "rev-parse", "HEAD"); got != committed {
		t.Fatalf("HEAD after redo = %s, want %s", got, committed)
	}

	// Dirty guard through the service: edit after the action, then undo.
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("newer unsaved\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err = svc.Undo(dir, false)
	if err != nil {
		t.Fatalf("Undo with dirty worktree: %v", err)
	}
	if res.Applied || !res.NeedsConfirm {
		t.Fatalf("expected needsConfirm, got %+v", res)
	}
	if len(res.Conflicts) != 1 || res.Conflicts[0] != "a.txt" {
		t.Fatalf("expected conflict [a.txt], got %v", res.Conflicts)
	}
	if got := gitUndoTestRun(t, dir, "rev-parse", "HEAD"); got != committed {
		t.Fatal("dirty guard should not have moved HEAD")
	}
	// Force undo overwrites and succeeds.
	res, err = svc.Undo(dir, true)
	if err != nil {
		t.Fatalf("force Undo: %v", err)
	}
	if !res.Applied {
		t.Fatalf("force undo not applied: %+v", res)
	}
	if got := gitUndoTestRun(t, dir, "rev-parse", "HEAD"); got != initial {
		t.Fatalf("HEAD after force undo = %s, want %s", got, initial)
	}

	// Branch creation/deletion through the service is recorded and undoable.
	if err := svc.CreateBranch(dir, "side", "", false); err != nil {
		t.Fatalf("CreateBranch: %v", err)
	}
	state, err = svc.GetUndoState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if state.UndoLabel != "Create branch side" {
		t.Fatalf("expected Create branch label, got %q", state.UndoLabel)
	}
	res, err = svc.Undo(dir, false)
	if err != nil {
		t.Fatalf("Undo create branch: %v", err)
	}
	if !res.Applied {
		t.Fatalf("undo branch not applied: %+v", res)
	}
	if out, err := exec.Command("git", "-C", dir, "rev-parse", "--verify", "refs/heads/side").CombinedOutput(); err == nil {
		t.Fatalf("side branch should be deleted after undo: %s", out)
	}

	// Non-repository paths must still surface the real action error.
	if _, err := svc.Commit(t.TempDir(), "x", "", false, false); err == nil {
		t.Fatal("commit in non-repository should fail")
	}
}

func TestGitServiceSyncUndoBaseline(t *testing.T) {
	dir := t.TempDir()
	gitUndoTestRun(t, dir, "init", "-b", "main")
	gitUndoTestRun(t, dir, "config", "user.name", "Test")
	gitUndoTestRun(t, dir, "config", "user.email", "test@example.com")
	gitUndoTestRun(t, dir, "commit", "--allow-empty", "-m", "initial")
	svc := NewGitService(nil, nil)

	state, err := svc.SyncUndoBaseline(dir)
	if err != nil {
		t.Fatalf("SyncUndoBaseline: %v", err)
	}
	if state.CanUndo {
		t.Fatalf("first baseline sync should be empty: %+v", state)
	}

	gitUndoTestRun(t, dir, "commit", "--allow-empty", "-m", "external work")
	state, err = svc.SyncUndoBaseline(dir)
	if err != nil {
		t.Fatalf("second SyncUndoBaseline: %v", err)
	}
	if !state.CanUndo || !strings.HasPrefix(state.UndoLabel, "External:") {
		t.Fatalf("expected external undo entry, got %+v", state)
	}
	res, err := svc.Undo(dir, false)
	if err != nil || !res.Applied {
		t.Fatalf("undo external entry: res=%+v err=%v", res, err)
	}
	if log := gitUndoTestRun(t, dir, "log", "-1", "--format=%s"); log != "initial" {
		t.Fatalf("expected HEAD back at initial, got %q", log)
	}
}
