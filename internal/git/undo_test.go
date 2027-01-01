package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// ---- Test helpers ----

type undoRepo struct {
	t   *testing.T
	dir string
}

func newUndoRepo(t *testing.T, withInitial bool) *undoRepo {
	t.Helper()
	r := &undoRepo{t: t, dir: t.TempDir()}
	r.mustGit("init", "-b", "main")
	r.mustGit("config", "user.name", "Test User")
	r.mustGit("config", "user.email", "test@example.com")
	if withInitial {
		r.write("a.txt", "a\n")
		r.write("b.txt", "b\n")
		r.mustGit("add", ".")
		r.mustGit("commit", "-m", "initial")
	}
	return r
}

func (r *undoRepo) mustGit(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", r.dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r *undoRepo) tryGit(args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", r.dir}, args...)...)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func (r *undoRepo) write(rel, body string) {
	r.t.Helper()
	abs := filepath.Join(r.dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte(body), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *undoRepo) read(rel string) string {
	r.t.Helper()
	data, err := os.ReadFile(filepath.Join(r.dir, filepath.FromSlash(rel)))
	if err != nil {
		r.t.Fatalf("read %s: %v", rel, err)
	}
	return string(data)
}

func (r *undoRepo) exists(rel string) bool {
	_, err := os.Lstat(filepath.Join(r.dir, filepath.FromSlash(rel)))
	return err == nil
}

func (r *undoRepo) head() string {
	out, err := r.tryGit("rev-parse", "--verify", "-q", "HEAD")
	if err != nil {
		return ""
	}
	return out
}

func (r *undoRepo) status() string {
	r.t.Helper()
	cmd := exec.Command("git", "-C", r.dir, "status", "--porcelain=v1", "--untracked-files=all")
	out, err := cmd.Output()
	if err != nil {
		r.t.Fatalf("git status failed: %v", err)
	}
	return strings.TrimRight(string(out), "\n")
}

func (r *undoRepo) stashHashes() []string {
	r.t.Helper()
	out := r.mustGit("stash", "list", "--format=%H")
	if out == "" {
		return nil
	}
	return strings.Split(out, "\n")
}

func capture(t *testing.T, dir string) RepoCheckpoint {
	t.Helper()
	cp, err := CaptureCheckpoint(dir)
	if err != nil {
		t.Fatalf("CaptureCheckpoint: %v", err)
	}
	return cp
}

// record runs fn between two captures and records it as a UI action.
func record(t *testing.T, dir, label string, fn func()) (RepoCheckpoint, RepoCheckpoint) {
	t.Helper()
	before := capture(t, dir)
	fn()
	after := capture(t, dir)
	ok, err := RecordAction(dir, UndoSourceUI, label, before, after)
	if err != nil {
		t.Fatalf("RecordAction: %v", err)
	}
	if !ok {
		t.Fatalf("action %q was not recorded (no change detected)", label)
	}
	return before, after
}

func assertCheckpointEqual(t *testing.T, what string, want, got RepoCheckpoint) {
	t.Helper()
	if checkpointsEqual(want, got) {
		return
	}
	t.Fatalf("%s: checkpoint mismatch", what)
}

func mustUndo(t *testing.T, dir string, force bool) UndoResult {
	t.Helper()
	res, err := Undo(dir, force)
	if err != nil {
		t.Fatalf("Undo: %v", err)
	}
	if !res.Applied || res.NeedsConfirm {
		t.Fatalf("Undo not applied: %+v", res)
	}
	return res
}

func mustRedo(t *testing.T, dir string, force bool) UndoResult {
	t.Helper()
	res, err := Redo(dir, force)
	if err != nil {
		t.Fatalf("Redo: %v", err)
	}
	if !res.Applied || res.NeedsConfirm {
		t.Fatalf("Redo not applied: %+v", res)
	}
	return res
}

// ---- Tests ----

func TestUndoRootCommit(t *testing.T) {
	r := newUndoRepo(t, false)
	r.write("hello.txt", "hello\n")
	r.mustGit("add", "hello.txt")

	before, after := record(t, r.dir, "Commit: hello", func() {
		if _, err := Commit(r.dir, "hello", "", false, false); err != nil {
			t.Fatal(err)
		}
	})
	if r.head() == "" {
		t.Fatal("commit did not create HEAD")
	}

	mustUndo(t, r.dir, false)
	if r.head() != "" {
		t.Fatalf("HEAD should be unborn after undoing root commit, got %s", r.head())
	}
	if sym := r.mustGit("symbolic-ref", "HEAD"); sym != "refs/heads/main" {
		t.Fatalf("expected HEAD -> refs/heads/main, got %s", sym)
	}
	if _, err := r.tryGit("rev-parse", "--verify", "-q", "refs/heads/main"); err == nil {
		t.Fatal("main branch ref should be deleted after undoing root commit")
	}
	if st := r.status(); st != "A  hello.txt" {
		t.Fatalf("expected staged file after undo, got status %q", st)
	}
	if got := r.read("hello.txt"); got != "hello\n" {
		t.Fatalf("file content lost: %q", got)
	}
	assertCheckpointEqual(t, "root undo", before, capture(t, r.dir))

	mustRedo(t, r.dir, false)
	if r.head() == "" {
		t.Fatal("redo should restore the root commit")
	}
	if st := r.status(); st != "" {
		t.Fatalf("expected clean status after redo, got %q", st)
	}
	assertCheckpointEqual(t, "root redo", after, capture(t, r.dir))
}

func TestUndoCommitAndAmend(t *testing.T) {
	r := newUndoRepo(t, true)
	initial := r.head()

	// Normal commit with staged changes.
	r.write("a.txt", "a2\n")
	r.mustGit("add", "a.txt")
	before, after := record(t, r.dir, "Commit: second", func() {
		if _, err := Commit(r.dir, "second", "", false, false); err != nil {
			t.Fatal(err)
		}
	})
	second := r.head()
	if second == initial {
		t.Fatal("commit did not advance HEAD")
	}
	mustUndo(t, r.dir, false)
	if r.head() != initial {
		t.Fatalf("undo commit: HEAD = %s, want %s", r.head(), initial)
	}
	if st := r.status(); st != "M  a.txt" {
		t.Fatalf("expected staged modification after undoing commit, got %q", st)
	}
	assertCheckpointEqual(t, "commit undo", before, capture(t, r.dir))

	mustRedo(t, r.dir, false)
	if r.head() != second {
		t.Fatalf("redo commit: HEAD = %s, want %s", r.head(), second)
	}
	if st := r.status(); st != "" {
		t.Fatalf("expected clean status after redo, got %q", st)
	}
	assertCheckpointEqual(t, "commit redo", after, capture(t, r.dir))

	// Amend with stageAll.
	r.write("a.txt", "a3\n")
	r.write("new.txt", "new\n")
	before, after = record(t, r.dir, "Amend commit: second", func() {
		if _, err := Commit(r.dir, "second amended", "", true, true); err != nil {
			t.Fatal(err)
		}
	})
	amended := r.head()
	if amended == second {
		t.Fatal("amend did not rewrite HEAD")
	}
	mustUndo(t, r.dir, false)
	if r.head() != second {
		t.Fatalf("undo amend: HEAD = %s, want %s", r.head(), second)
	}
	if st := r.status(); !strings.Contains(st, "M a.txt") && !strings.Contains(st, "M  a.txt") {
		t.Fatalf("expected a.txt changes after amend undo, got %q", st)
	}
	if !r.exists("new.txt") {
		t.Fatal("untracked file added by stageAll should be restored by amend undo")
	}
	assertCheckpointEqual(t, "amend undo", before, capture(t, r.dir))

	mustRedo(t, r.dir, false)
	if r.head() != amended {
		t.Fatalf("redo amend: HEAD = %s, want %s", r.head(), amended)
	}
	if st := r.status(); st != "" {
		t.Fatalf("expected clean status after redo amend, got %q", st)
	}
	assertCheckpointEqual(t, "amend redo", after, capture(t, r.dir))
}

func TestUndoRewordCommit(t *testing.T) {
	r := newUndoRepo(t, true)
	r.write("a.txt", "a2\n")
	r.mustGit("add", ".")
	r.mustGit("commit", "-m", "second")
	oldHead := r.head()

	before, after := record(t, r.dir, "Reword commit", func() {
		if _, err := RewordCommit(r.dir, oldHead, "second reworded"); err != nil {
			t.Fatal(err)
		}
	})
	newHead := r.head()
	if newHead == oldHead {
		t.Fatal("reword did not change HEAD")
	}
	if msg := r.mustGit("log", "-1", "--format=%B"); msg != "second reworded" {
		t.Fatalf("unexpected message after reword: %q", msg)
	}

	mustUndo(t, r.dir, false)
	if r.head() != oldHead {
		t.Fatalf("undo reword: HEAD = %s, want %s", r.head(), oldHead)
	}
	if msg := r.mustGit("log", "-1", "--format=%B"); msg != "second" {
		t.Fatalf("unexpected message after undo reword: %q", msg)
	}
	assertCheckpointEqual(t, "reword undo", before, capture(t, r.dir))

	mustRedo(t, r.dir, false)
	if r.head() != newHead {
		t.Fatalf("redo reword: HEAD = %s, want %s", r.head(), newHead)
	}
	assertCheckpointEqual(t, "reword redo", after, capture(t, r.dir))
}

func TestUndoBranchCreateDeleteAndSwitch(t *testing.T) {
	r := newUndoRepo(t, true)

	// Create branch (no checkout).
	before, after := record(t, r.dir, "Create branch feature", func() {
		if err := CreateBranch(r.dir, "feature", "", false); err != nil {
			t.Fatal(err)
		}
	})
	if _, err := r.tryGit("rev-parse", "--verify", "refs/heads/feature"); err != nil {
		t.Fatal("feature branch was not created")
	}
	mustUndo(t, r.dir, false)
	if _, err := r.tryGit("rev-parse", "--verify", "refs/heads/feature"); err == nil {
		t.Fatal("undo create branch should delete it")
	}
	assertCheckpointEqual(t, "create branch undo", before, capture(t, r.dir))
	mustRedo(t, r.dir, false)
	assertCheckpointEqual(t, "create branch redo", after, capture(t, r.dir))

	// Create an unmerged branch and delete it with -D.
	r.write("a.txt", "feature edit\n")
	r.mustGit("checkout", "-b", "unmerged")
	r.mustGit("commit", "-am", "unmerged work")
	unmergedTip := r.head()
	r.mustGit("checkout", "main")

	before, after = record(t, r.dir, "Delete branch unmerged", func() {
		if err := DeleteBranch(r.dir, "unmerged", true); err != nil {
			t.Fatal(err)
		}
	})
	if _, err := r.tryGit("rev-parse", "--verify", "refs/heads/unmerged"); err == nil {
		t.Fatal("unmerged branch should be deleted")
	}
	mustUndo(t, r.dir, false)
	gotTip, err := r.tryGit("rev-parse", "--verify", "refs/heads/unmerged")
	if err != nil || gotTip != unmergedTip {
		t.Fatalf("undo -D branch: tip = %q err %v, want %s", gotTip, err, unmergedTip)
	}
	assertCheckpointEqual(t, "delete branch undo", before, capture(t, r.dir))
	mustRedo(t, r.dir, false)
	if _, err := r.tryGit("rev-parse", "--verify", "refs/heads/unmerged"); err == nil {
		t.Fatal("redo delete branch should remove it")
	}
	assertCheckpointEqual(t, "delete branch redo", after, capture(t, r.dir))

	// Switch branch with different content in the working tree.
	mustUndo(t, r.dir, false) // restore the deleted branch for the switch test
	r.mustGit("checkout", "unmerged")
	r.write("only-on-main.txt", "main\n") // untracked, must survive switch? checkout would keep untracked
	r.mustGit("checkout", "main")

	before, after = record(t, r.dir, "Switch branch unmerged", func() {
		if err := SwitchBranch(r.dir, "unmerged", false); err != nil {
			t.Fatal(err)
		}
	})
	if sym := r.mustGit("symbolic-ref", "HEAD"); sym != "refs/heads/unmerged" {
		t.Fatalf("expected unmerged checked out, got %s", sym)
	}
	if got := r.read("a.txt"); got != "feature edit\n" {
		t.Fatalf("expected feature content, got %q", got)
	}
	mustUndo(t, r.dir, false)
	if sym := r.mustGit("symbolic-ref", "HEAD"); sym != "refs/heads/main" {
		t.Fatalf("undo switch: HEAD -> %s, want refs/heads/main", sym)
	}
	if got := r.read("a.txt"); got != "a\n" {
		t.Fatalf("undo switch did not restore working tree: %q", got)
	}
	assertCheckpointEqual(t, "switch undo", before, capture(t, r.dir))
	mustRedo(t, r.dir, false)
	assertCheckpointEqual(t, "switch redo", after, capture(t, r.dir))
}

func TestUndoTagsLightweightAndAnnotated(t *testing.T) {
	r := newUndoRepo(t, true)

	// Lightweight tag create.
	before, after := record(t, r.dir, "Create tag v1", func() {
		if err := CreateTag(r.dir, "v1", "", ""); err != nil {
			t.Fatal(err)
		}
	})
	mustUndo(t, r.dir, false)
	if _, err := r.tryGit("rev-parse", "--verify", "refs/tags/v1"); err == nil {
		t.Fatal("undo lightweight tag create should delete it")
	}
	assertCheckpointEqual(t, "tag create undo", before, capture(t, r.dir))
	mustRedo(t, r.dir, false)
	assertCheckpointEqual(t, "tag create redo", after, capture(t, r.dir))

	// Annotated tag create + delete + recovery must preserve the tag object.
	before, after = record(t, r.dir, "Create annotated tag v2", func() {
		if err := CreateTag(r.dir, "v2", "", "release v2"); err != nil {
			t.Fatal(err)
		}
	})
	tagSHA := r.mustGit("rev-parse", "refs/tags/v2")
	if typ := r.mustGit("cat-file", "-t", tagSHA); typ != "tag" {
		t.Fatalf("expected annotated tag object, got %s", typ)
	}
	mustUndo(t, r.dir, false)
	if _, err := r.tryGit("rev-parse", "--verify", "refs/tags/v2"); err == nil {
		t.Fatal("undo annotated tag create should delete it")
	}
	mustRedo(t, r.dir, false)
	if got := r.mustGit("rev-parse", "refs/tags/v2"); got != tagSHA {
		t.Fatalf("redo annotated tag: %s, want %s", got, tagSHA)
	}

	before, after = record(t, r.dir, "Delete tag v2", func() {
		if err := DeleteTag(r.dir, "v2"); err != nil {
			t.Fatal(err)
		}
	})
	mustUndo(t, r.dir, false)
	if got := r.mustGit("rev-parse", "refs/tags/v2"); got != tagSHA {
		t.Fatalf("undo delete annotated tag: %s, want %s", got, tagSHA)
	}
	if typ := r.mustGit("cat-file", "-t", tagSHA); typ != "tag" {
		t.Fatalf("annotated tag object lost: %s", typ)
	}
	assertCheckpointEqual(t, "delete tag undo", before, capture(t, r.dir))
	mustRedo(t, r.dir, false)
	if _, err := r.tryGit("rev-parse", "--verify", "refs/tags/v2"); err == nil {
		t.Fatal("redo delete tag should remove it")
	}
	assertCheckpointEqual(t, "delete tag redo", after, capture(t, r.dir))
}

func TestUndoStashPopDrop(t *testing.T) {
	r := newUndoRepo(t, true)
	r.write("a.txt", "stashed change\n")
	r.write("untracked.txt", "untracked\n")
	if _, err := Stash(r.dir, "first stash"); err != nil {
		t.Fatal(err)
	}
	r.write("b.txt", "second change\n")
	if _, err := Stash(r.dir, "second stash"); err != nil {
		t.Fatal(err)
	}
	stashesBefore := r.stashHashes()
	if len(stashesBefore) != 2 {
		t.Fatalf("expected 2 stashes, got %v", stashesBefore)
	}

	// StashDrop the top stash: undo must restore the exact stack order.
	before, after := record(t, r.dir, "Stash drop", func() {
		if _, err := StashDrop(r.dir, stashesBefore[0]); err != nil {
			t.Fatal(err)
		}
	})
	if got := r.stashHashes(); len(got) != 1 || got[0] != stashesBefore[1] {
		t.Fatalf("unexpected stashes after drop: %v", got)
	}
	mustUndo(t, r.dir, false)
	got := r.stashHashes()
	if len(got) != 2 || got[0] != stashesBefore[0] || got[1] != stashesBefore[1] {
		t.Fatalf("undo drop restored wrong stack: %v, want %v", got, stashesBefore)
	}
	assertCheckpointEqual(t, "stash drop undo", before, capture(t, r.dir))
	mustRedo(t, r.dir, false)
	assertCheckpointEqual(t, "stash drop redo", after, capture(t, r.dir))

	// Undo the redo (drop) then pop the newest stash; undo restores work + stash.
	mustUndo(t, r.dir, false)
	before, after = record(t, r.dir, "Stash pop", func() {
		if _, err := StashPop(r.dir, ""); err != nil {
			t.Fatal(err)
		}
	})
	if len(r.stashHashes()) != 1 {
		t.Fatalf("expected one stash after pop, got %v", r.stashHashes())
	}
	if r.read("b.txt") != "second change\n" {
		t.Fatal("stash pop did not apply changes")
	}
	mustUndo(t, r.dir, false)
	if len(r.stashHashes()) != 2 {
		t.Fatalf("undo pop should restore stash stack, got %v", r.stashHashes())
	}
	if r.status() != "" {
		t.Fatalf("undo pop should leave a clean worktree, got %q", r.status())
	}
	assertCheckpointEqual(t, "stash pop undo", before, capture(t, r.dir))
	mustRedo(t, r.dir, false)
	assertCheckpointEqual(t, "stash pop redo", after, capture(t, r.dir))

	// Stash (push) with untracked files; undo restores both modified and untracked.
	mustUndo(t, r.dir, false) // undo the StashPop redo: clean worktree + both stashes
	if len(r.stashHashes()) != 2 {
		t.Fatalf("test setup: expected 2 stashes, got %v", r.stashHashes())
	}
	r.write("a.txt", "to stash\n")
	r.write("new-untracked.txt", "brand new\n")
	before, after = record(t, r.dir, "Stash changes", func() {
		if _, err := Stash(r.dir, "third"); err != nil {
			t.Fatal(err)
		}
	})
	if st := r.status(); st != "" {
		t.Fatalf("expected clean status after stash, got %q", st)
	}
	mustUndo(t, r.dir, false)
	if got := r.read("a.txt"); got != "to stash\n" {
		t.Fatalf("undo stash did not restore modified file: %q", got)
	}
	if got := r.read("new-untracked.txt"); got != "brand new\n" {
		t.Fatalf("undo stash did not restore untracked file: %q", got)
	}
	if len(r.stashHashes()) != 2 {
		t.Fatalf("undo stash should remove the created stash, got %v", r.stashHashes())
	}
	assertCheckpointEqual(t, "stash undo", before, capture(t, r.dir))
	mustRedo(t, r.dir, false)
	assertCheckpointEqual(t, "stash redo", after, capture(t, r.dir))
}

func TestUndoStageUnstageAndConfigFile(t *testing.T) {
	r := newUndoRepo(t, true)
	r.write("a.txt", "changed\n")

	// StageFiles.
	before, after := record(t, r.dir, "Stage files", func() {
		if err := StageFiles(r.dir, []string{"a.txt"}); err != nil {
			t.Fatal(err)
		}
	})
	if st := r.status(); st != "M  a.txt" {
		t.Fatalf("expected staged change, got %q", st)
	}
	mustUndo(t, r.dir, false)
	if st := r.status(); st != " M a.txt" {
		t.Fatalf("expected unstaged change after undo stage, got %q", st)
	}
	assertCheckpointEqual(t, "stage undo", before, capture(t, r.dir))
	mustRedo(t, r.dir, false)
	assertCheckpointEqual(t, "stage redo", after, capture(t, r.dir))

	// UnstageFiles.
	before, after = record(t, r.dir, "Unstage files", func() {
		if err := UnstageFiles(r.dir, []string{"a.txt"}); err != nil {
			t.Fatal(err)
		}
	})
	if st := r.status(); st != " M a.txt" {
		t.Fatalf("expected unstaged change, got %q", st)
	}
	mustUndo(t, r.dir, false)
	if st := r.status(); st != "M  a.txt" {
		t.Fatalf("expected staged change after undo unstage, got %q", st)
	}
	assertCheckpointEqual(t, "unstage undo", before, capture(t, r.dir))
	mustRedo(t, r.dir, false)
	assertCheckpointEqual(t, "unstage redo", after, capture(t, r.dir))

	// StageAll / UnstageAll.
	before, after = record(t, r.dir, "Stage all changes", func() {
		if err := StageAll(r.dir); err != nil {
			t.Fatal(err)
		}
	})
	mustUndo(t, r.dir, false)
	assertCheckpointEqual(t, "stage all undo", before, capture(t, r.dir))
	mustRedo(t, r.dir, false)
	assertCheckpointEqual(t, "stage all redo", after, capture(t, r.dir))

	before, after = record(t, r.dir, "Unstage all changes", func() {
		if err := UnstageAll(r.dir); err != nil {
			t.Fatal(err)
		}
	})
	mustUndo(t, r.dir, false)
	assertCheckpointEqual(t, "unstage all undo", before, capture(t, r.dir))
	mustRedo(t, r.dir, false)
	assertCheckpointEqual(t, "unstage all redo", after, capture(t, r.dir))

	// .gitignore edit: text content changes are tracked even if untracked.
	before, after = record(t, r.dir, "Edit .gitignore", func() {
		if err := WriteRepoConfigFile(r.dir, ".gitignore", "*.log\n"); err != nil {
			t.Fatal(err)
		}
	})
	if !r.exists(".gitignore") {
		t.Fatal(".gitignore was not written")
	}
	mustUndo(t, r.dir, false)
	if r.exists(".gitignore") {
		t.Fatal("undo .gitignore edit should remove the newly created file")
	}
	assertCheckpointEqual(t, "gitignore undo", before, capture(t, r.dir))
	mustRedo(t, r.dir, false)
	if got := r.read(".gitignore"); got != "*.log\n" {
		t.Fatalf("redo .gitignore edit: %q", got)
	}
	assertCheckpointEqual(t, "gitignore redo", after, capture(t, r.dir))
}

func TestUndoTerminalResetHardAndFileDelete(t *testing.T) {
	r := newUndoRepo(t, true)
	r.write("a.txt", "a2\n")
	r.mustGit("add", "a.txt")
	r.mustGit("commit", "-m", "second")
	tip := r.head()

	// Simulate a terminal `git reset --hard HEAD~1`.
	before, after := record(t, r.dir, "Terminal: git reset --hard HEAD~1", func() {
		r.mustGit("reset", "--hard", "HEAD~1")
	})
	if r.head() == tip {
		t.Fatal("reset --hard did not move HEAD")
	}
	if got := r.read("a.txt"); got != "a\n" {
		t.Fatalf("expected reset worktree, got %q", got)
	}
	mustUndo(t, r.dir, false)
	if r.head() != tip {
		t.Fatalf("undo reset --hard: HEAD = %s, want %s", r.head(), tip)
	}
	if got := r.read("a.txt"); got != "a2\n" {
		t.Fatalf("undo reset --hard did not restore file: %q", got)
	}
	assertCheckpointEqual(t, "reset --hard undo", before, capture(t, r.dir))
	mustRedo(t, r.dir, false)
	assertCheckpointEqual(t, "reset --hard redo", after, capture(t, r.dir))

	// Simulate `rm tracked-file.txt`.
	r.mustGit("reset", "--hard", tip)
	r.write("tracked-file.txt", "keep me\n")
	r.mustGit("add", "tracked-file.txt")
	r.mustGit("commit", "-m", "add tracked-file")
	before, after = record(t, r.dir, "Terminal: rm tracked-file.txt", func() {
		if err := os.Remove(filepath.Join(r.dir, "tracked-file.txt")); err != nil {
			t.Fatal(err)
		}
	})
	if r.exists("tracked-file.txt") {
		t.Fatal("file should be removed")
	}
	mustUndo(t, r.dir, false)
	if got := r.read("tracked-file.txt"); got != "keep me\n" {
		t.Fatalf("undo rm did not restore file: %q", got)
	}
	if st := r.status(); st != "" {
		t.Fatalf("expected clean status after undo rm, got %q", st)
	}
	assertCheckpointEqual(t, "rm undo", before, capture(t, r.dir))
	mustRedo(t, r.dir, false)
	if r.exists("tracked-file.txt") {
		t.Fatal("redo rm should delete the file")
	}
	assertCheckpointEqual(t, "rm redo", after, capture(t, r.dir))
}

func TestUndoDirtyConflictGuard(t *testing.T) {
	r := newUndoRepo(t, true)
	r.write("a.txt", "committed\n")
	before, after := record(t, r.dir, "Commit: second", func() {
		if _, err := Commit(r.dir, "second", "", false, true); err != nil {
			t.Fatal(err)
		}
	})
	// Edit a.txt after the recorded action.
	r.write("a.txt", "newer unsaved edit\n")

	res, err := Undo(r.dir, false)
	if err != nil {
		t.Fatalf("Undo: %v", err)
	}
	if res.Applied || !res.NeedsConfirm {
		t.Fatalf("expected dirty conflict confirmation, got %+v", res)
	}
	if len(res.Conflicts) != 1 || res.Conflicts[0] != "a.txt" {
		t.Fatalf("expected conflict [a.txt], got %v", res.Conflicts)
	}
	if got := r.read("a.txt"); got != "newer unsaved edit\n" {
		t.Fatalf("dirty guard must not modify files: %q", got)
	}
	if r.head() == before.Refs.HeadHash {
		t.Fatal("dirty guard must not undo before confirmation")
	}

	// Force overwrite proceeds and restores the pre-commit state.
	res = mustUndo(t, r.dir, true)
	if res.Applied != true {
		t.Fatalf("force undo failed: %+v", res)
	}
	if got := r.read("a.txt"); got != "committed\n" {
		// The staged content before the commit was "committed\n".
		t.Fatalf("force undo should restore the pre-commit content, got %q", got)
	}
	assertCheckpointEqual(t, "force undo", before, capture(t, r.dir))

	// Redo applies the after state again.
	mustRedo(t, r.dir, false)
	assertCheckpointEqual(t, "force redo", after, capture(t, r.dir))
}

func TestUndoPreservesUnrelatedNewerEdits(t *testing.T) {
	r := newUndoRepo(t, true)
	r.write("a.txt", "committed change\n")
	r.mustGit("add", "a.txt")
	before, after := record(t, r.dir, "Commit: second", func() {
		if _, err := Commit(r.dir, "second", "", false, false); err != nil {
			t.Fatal(err)
		}
	})

	// After the commit, edit an unrelated tracked file and stage a new file.
	r.write("b.txt", "newer edit to b\n")
	r.write("c.txt", "new staged file\n")
	r.mustGit("add", "c.txt")

	res, err := Undo(r.dir, false)
	if err != nil {
		t.Fatalf("Undo: %v", err)
	}
	if !res.Applied || res.NeedsConfirm {
		t.Fatalf("unrelated edits should not block undo: %+v", res)
	}
	if r.head() != before.Refs.HeadHash {
		t.Fatalf("undo commit did not restore HEAD")
	}
	// The action's change is reverted: a.txt is staged again.
	if got := r.read("a.txt"); got != "committed change\n" {
		t.Fatalf("a.txt content after undo: %q", got)
	}
	if st := r.status(); !strings.Contains(st, "M  a.txt") {
		t.Fatalf("a.txt should be staged after undo, status: %q", st)
	}
	// Unrelated newer edits survive untouched.
	if got := r.read("b.txt"); got != "newer edit to b\n" {
		t.Fatalf("undo overwrote an unrelated newer edit: %q", got)
	}
	if got := r.read("c.txt"); got != "new staged file\n" {
		t.Fatalf("undo lost an unrelated newer file: %q", got)
	}
	if st := r.status(); !strings.Contains(st, "A  c.txt") {
		t.Fatalf("c.txt staging should survive undo, status: %q", st)
	}
	if st := r.status(); !strings.Contains(st, " M b.txt") {
		t.Fatalf("b.txt newer edit should remain unstaged, status: %q", st)
	}

	// Redo moves HEAD forward again but still preserves the later edits.
	mustRedo(t, r.dir, false)
	if r.head() == before.Refs.HeadHash {
		t.Fatal("redo did not move HEAD forward")
	}
	if got := r.read("b.txt"); got != "newer edit to b\n" {
		t.Fatalf("redo overwrote an unrelated newer edit: %q", got)
	}
	if got := r.read("c.txt"); got != "new staged file\n" {
		t.Fatalf("redo lost an unrelated newer file: %q", got)
	}
	_ = after
}

func TestUndoDirtyConflictGuardIgnoresRefOnlyUndo(t *testing.T) {
	r := newUndoRepo(t, true)
	before, after := record(t, r.dir, "Create branch side", func() {
		if err := CreateBranch(r.dir, "side", "", false); err != nil {
			t.Fatal(err)
		}
	})
	// New working-tree edits after the ref-only action must survive undo.
	r.write("a.txt", "unsaved work\n")
	r.write("new.txt", "unsaved new file\n")

	res := mustUndo(t, r.dir, false)
	if !res.Applied || res.NeedsConfirm {
		t.Fatalf("unexpected result: %+v", res)
	}
	if _, err := r.tryGit("rev-parse", "--verify", "refs/heads/side"); err == nil {
		t.Fatal("ref-only undo should delete the branch")
	}
	if got := r.read("a.txt"); got != "unsaved work\n" {
		t.Fatalf("ref-only undo must preserve newer edits: %q", got)
	}
	if got := r.read("new.txt"); got != "unsaved new file\n" {
		t.Fatalf("ref-only undo must preserve untracked files: %q", got)
	}
	_ = before
	_ = after
}

func TestUndoMergeConflictResolution(t *testing.T) {
	r := newUndoRepo(t, true)
	r.write("a.txt", "base\n")
	r.mustGit("add", ".")
	r.mustGit("commit", "-m", "base")
	r.mustGit("checkout", "-b", "side")
	r.write("a.txt", "side\n")
	r.mustGit("commit", "-am", "side change")
	r.mustGit("checkout", "main")
	r.write("a.txt", "main\n")
	r.mustGit("commit", "-am", "main change")
	if _, err := r.tryGit("merge", "side"); err == nil {
		t.Fatal("expected merge conflict")
	}
	if !strings.Contains(r.read("a.txt"), "<<<<<<<") {
		t.Fatalf("expected conflict markers, got %q", r.read("a.txt"))
	}

	before, after := record(t, r.dir, "Resolve conflict ours", func() {
		if err := ResolveConflictSide(r.dir, "a.txt", "ours"); err != nil {
			t.Fatal(err)
		}
	})
	if unmerged := r.mustGit("ls-files", "-u"); unmerged != "" {
		t.Fatalf("expected no unmerged entries after resolve, got %q", unmerged)
	}
	if op, _ := GetConflictState(r.dir); op.Operation != OperationMerge {
		t.Fatalf("expected merge still in progress, got %+v", op)
	}

	mustUndo(t, r.dir, false)
	state, err := GetConflictState(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	if state.Operation != OperationMerge {
		t.Fatalf("undo resolution should reopen merge, got operation %q", state.Operation)
	}
	if len(state.Files) != 1 || state.Files[0].Path != "a.txt" {
		t.Fatalf("expected a.txt conflict after undo, got %+v", state.Files)
	}
	if unmerged := r.mustGit("ls-files", "-u"); !strings.Contains(unmerged, "a.txt") {
		t.Fatalf("expected unmerged index entries after undo, got %q", unmerged)
	}
	if !strings.Contains(r.read("a.txt"), "<<<<<<<") {
		t.Fatalf("undo should restore conflict markers, got %q", r.read("a.txt"))
	}
	assertCheckpointEqual(t, "resolve undo", before, capture(t, r.dir))

	mustRedo(t, r.dir, false)
	if unmerged := r.mustGit("ls-files", "-u"); unmerged != "" {
		t.Fatalf("redo resolution should leave no unmerged entries, got %q", unmerged)
	}
	if got := r.read("a.txt"); got != "main\n" {
		t.Fatalf("redo resolution: %q", got)
	}
	assertCheckpointEqual(t, "resolve redo", after, capture(t, r.dir))

	// CompleteMerge and undo it: the merge conflict state must reopen.
	before, after = record(t, r.dir, "Complete merge", func() {
		if _, err := CompleteMerge(r.dir, "merge side"); err != nil {
			t.Fatal(err)
		}
	})
	if st := r.status(); st != "" {
		t.Fatalf("expected clean status after completing merge, got %q", st)
	}
	mustUndo(t, r.dir, false)
	reopened, err := GetConflictState(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	if reopened.Operation != OperationMerge {
		t.Fatalf("undo merge completion should reopen the merge in progress, got %q", reopened.Operation)
	}
	if unmerged := r.mustGit("ls-files", "-u"); unmerged != "" {
		t.Fatalf("resolved index should come back on undo of completion, got %q", unmerged)
	}
	assertCheckpointEqual(t, "complete merge undo", before, capture(t, r.dir))
	mustRedo(t, r.dir, false)
	assertCheckpointEqual(t, "complete merge redo", after, capture(t, r.dir))
}

func TestUndoSyncExternalChanges(t *testing.T) {
	r := newUndoRepo(t, true)

	// First sync initializes the baseline without creating an entry.
	state, err := SyncExternalChanges(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	if state.CanUndo || state.CanRedo {
		t.Fatalf("first sync should not record an entry: %+v", state)
	}

	// An external commit (as if run from another terminal) becomes undoable.
	r.write("external.txt", "from outside\n")
	r.mustGit("add", ".")
	r.mustGit("commit", "-m", "external quick fix")
	externalTip := r.head()

	state, err = SyncExternalChanges(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	if !state.CanUndo || !strings.HasPrefix(state.UndoLabel, "External:") {
		t.Fatalf("expected External undo entry, got %+v", state)
	}
	if !strings.Contains(state.UndoLabel, "external quick fix") {
		t.Fatalf("expected reflog subject in label, got %q", state.UndoLabel)
	}

	// A second sync with no changes must not add entries.
	state, err = SyncExternalChanges(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.UndoEntries) != 1 {
		t.Fatalf("no-op sync added entries: %+v", state.UndoEntries)
	}

	mustUndo(t, r.dir, false)
	if r.head() == externalTip {
		t.Fatal("undo external commit did not move HEAD")
	}
	if r.exists("external.txt") {
		t.Fatal("undo external commit should remove the committed file")
	}
	state, _ = GetUndoState(r.dir)
	if !state.CanRedo || !strings.HasPrefix(state.RedoLabel, "External:") {
		t.Fatalf("expected redo entry, got %+v", state)
	}
	mustRedo(t, r.dir, false)
	if r.head() != externalTip || r.read("external.txt") != "from outside\n" {
		t.Fatal("redo external commit did not restore it")
	}
}

func TestUndoWorktreeIsolation(t *testing.T) {
	r := newUndoRepo(t, true)
	wtPath := filepath.Join(t.TempDir(), "linked-wt")
	r.mustGit("worktree", "add", "-b", "side-wt", wtPath)

	// Record an action in the linked worktree only.
	side := &undoRepo{t: t, dir: wtPath}
	side.write("a.txt", "worktree edit\n")
	record(t, wtPath, "Worktree edit", func() {
		if _, err := Commit(wtPath, "worktree commit", "", false, true); err != nil {
			t.Fatal(err)
		}
	})
	// And a different action in the main checkout.
	r.write("b.txt", "main edit\n")
	record(t, r.dir, "Main edit", func() {
		if _, err := Commit(r.dir, "main commit", "", false, true); err != nil {
			t.Fatal(err)
		}
	})

	sideState, err := GetUndoState(wtPath)
	if err != nil {
		t.Fatal(err)
	}
	mainState, err := GetUndoState(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	if !sideState.CanUndo || sideState.UndoLabel != "Worktree edit" {
		t.Fatalf("worktree journal wrong: %+v", sideState)
	}
	if !mainState.CanUndo || mainState.UndoLabel != "Main edit" {
		t.Fatalf("main journal wrong: %+v", mainState)
	}
	if len(sideState.UndoEntries) != 1 || len(mainState.UndoEntries) != 1 {
		t.Fatalf("journals leaked across worktrees: side=%+v main=%+v", sideState.UndoEntries, mainState.UndoEntries)
	}
	if _, err := os.Stat(filepath.Join(wtPath, ".git")); err != nil {
		t.Fatalf("expected linked worktree .git: %v", err)
	}

	// Undo in the linked worktree restores that worktree's branch and pre-commit
	// working state (the edit was uncommitted when the action was captured).
	mainTipBefore := r.head()
	mustUndo(t, wtPath, false)
	if sym := side.mustGit("symbolic-ref", "HEAD"); sym != "refs/heads/side-wt" {
		t.Fatalf("worktree branch changed unexpectedly: %s", sym)
	}
	initialTip := r.mustGit("rev-parse", "refs/heads/main~1")
	if side.head() != initialTip {
		t.Fatalf("undo in linked worktree should move its branch back to %s, got %s", initialTip, side.head())
	}
	if got := side.read("a.txt"); got != "worktree edit\n" {
		t.Fatalf("undo in linked worktree lost the pre-commit edit: %q", got)
	}
	if st := side.status(); st != " M a.txt" {
		t.Fatalf("unexpected worktree status after undo: %q", st)
	}
	// The main checkout's commit and journal are untouched by the worktree undo.
	if got := r.head(); got != mainTipBefore {
		t.Fatalf("worktree undo rewound main branch: %s, want %s", got, mainTipBefore)
	}
	mainState, _ = GetUndoState(r.dir)
	if len(mainState.UndoEntries) != 1 || mainState.UndoLabel != "Main edit" {
		t.Fatalf("main journal changed by worktree undo: %+v", mainState)
	}
}

func TestUndoLargeFileGuard(t *testing.T) {
	r := newUndoRepo(t, true)

	// A large untracked file must not be stored, and must survive undo.
	largeUntracked := strings.Repeat("x", maxStoredFileBytes+1024)
	r.write("huge.bin", largeUntracked)
	r.write("a.txt", "small change\n")
	before, after := record(t, r.dir, "Edit a.txt", func() {
		if err := os.WriteFile(filepath.Join(r.dir, "a.txt"), []byte("small change 2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	if fs, ok := before.Work.Tracked["huge.bin"]; !ok || fs.Stored || !fs.TooLarge {
		t.Fatalf("large untracked file should be recorded as TooLarge/not stored: %+v (ok=%v)", fs, ok)
	}
	// A large file created after the action must not be removed by undo.
	if err := os.WriteFile(filepath.Join(r.dir, "huge-new.bin"), []byte(largeUntracked), 0o644); err != nil {
		t.Fatal(err)
	}

	mustUndo(t, r.dir, false)
	if !r.exists("huge.bin") || len(r.read("huge.bin")) != len(largeUntracked) {
		t.Fatal("undo removed or changed a >10MB untracked file")
	}
	if !r.exists("huge-new.bin") {
		t.Fatal("undo removed a >10MB file created after the action")
	}
	if got := r.read("a.txt"); got != "small change\n" {
		t.Fatalf("undo small file failed: %q", got)
	}
	_ = after
	// Cleanup the big files before redo comparison to keep it quick.
	_ = os.Remove(filepath.Join(r.dir, "huge.bin"))
	_ = os.Remove(filepath.Join(r.dir, "huge-new.bin"))

	mustRedo(t, r.dir, false)
	if got := r.read("a.txt"); got != "small change 2\n" {
		t.Fatalf("redo small file failed: %q", got)
	}
}

func TestUndoNoOpNotRecordedAndState(t *testing.T) {
	r := newUndoRepo(t, true)
	before := capture(t, r.dir)
	recorded, err := RecordAction(r.dir, UndoSourceUI, "No-op", before, before)
	if err != nil {
		t.Fatal(err)
	}
	if recorded {
		t.Fatal("identical checkpoints must not be recorded")
	}
	state, err := GetUndoState(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	if state.CanUndo || state.CanRedo {
		t.Fatalf("no-op should leave state empty: %+v", state)
	}
	if _, err := Undo(r.dir, false); err != ErrNothingToUndo {
		t.Fatalf("expected ErrNothingToUndo, got %v", err)
	}
	if _, err := Redo(r.dir, false); err != ErrNothingToRedo {
		t.Fatalf("expected ErrNothingToRedo, got %v", err)
	}

	// A new action after undo clears the redo stack.
	r.write("a.txt", "one\n")
	_, _ = record(t, r.dir, "Commit: one", func() {
		if _, err := Commit(r.dir, "one", "", false, true); err != nil {
			t.Fatal(err)
		}
	})
	mustUndo(t, r.dir, false)
	state, _ = GetUndoState(r.dir)
	if !state.CanRedo {
		t.Fatal("expected redo available after undo")
	}
	r.write("b.txt", "two\n")
	_, _ = record(t, r.dir, "Commit: two", func() {
		if _, err := Commit(r.dir, "two", "", false, true); err != nil {
			t.Fatal(err)
		}
	})
	state, _ = GetUndoState(r.dir)
	if state.CanRedo {
		t.Fatalf("new action should clear redo stack: %+v", state)
	}
	if !state.CanUndo || state.UndoLabel != "Commit: two" {
		t.Fatalf("unexpected state: %+v", state)
	}
}

func TestUndoStackCap(t *testing.T) {
	r := newUndoRepo(t, true)
	// Record more than maxUndoEntries small staged edits.
	for i := 0; i < maxUndoEntries+5; i++ {
		r.write("a.txt", strings.Repeat("x", i+1)+"\n")
		if err := StageFiles(r.dir, []string{"a.txt"}); err != nil {
			t.Fatal(err)
		}
		before := capture(t, r.dir)
		if err := os.WriteFile(filepath.Join(r.dir, "a.txt"), []byte(strings.Repeat("y", i+1)+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := StageFiles(r.dir, []string{"a.txt"}); err != nil {
			t.Fatal(err)
		}
		after := capture(t, r.dir)
		if _, err := RecordAction(r.dir, UndoSourceUI, "Stage edit", before, after); err != nil {
			t.Fatal(err)
		}
	}
	state, err := GetUndoState(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.UndoEntries) > maxUndoSummaries {
		t.Fatalf("timeline should be capped at %d summaries, got %d", maxUndoSummaries, len(state.UndoEntries))
	}
	// Persisted stack itself is capped at maxUndoEntries.
	_, gitDir, _, err := repoGitDirs(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	store, err := loadUndoStore(gitDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(store.Undo) != maxUndoEntries {
		t.Fatalf("undo stack length = %d, want %d", len(store.Undo), maxUndoEntries)
	}
}

func TestUndoRemoteNotice(t *testing.T) {
	r := newUndoRepo(t, true)
	remote := t.TempDir()
	if out, err := exec.Command("git", "init", "--bare", "-b", "main", remote).CombinedOutput(); err != nil {
		t.Fatalf("init bare remote: %v %s", err, out)
	}
	r.mustGit("remote", "add", "origin", remote)
	r.mustGit("push", "-q", "-u", "origin", "main")

	r.write("a.txt", "pushed change\n")
	_, _ = record(t, r.dir, "Commit: pushed change", func() {
		if _, err := Commit(r.dir, "pushed change", "", false, true); err != nil {
			t.Fatal(err)
		}
	})
	r.mustGit("push", "-q", "origin", "main")

	res := mustUndo(t, r.dir, false)
	if res.Notice == "" || !strings.Contains(strings.ToLower(res.Notice), "remote") {
		t.Fatalf("expected remote notice when undoing a pushed commit, got %q", res.Notice)
	}
	// The remote must not be modified by undo.
	remoteHead := strings.TrimSpace(runGitOutput(t, remote, "rev-parse", "refs/heads/main"))
	localHead := r.head()
	if remoteHead == localHead {
		t.Fatal("undo must not rewind the remote branch")
	}
}

func runGitOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
	return string(out)
}

func TestUndoAddRemoveRemote(t *testing.T) {
	r := newUndoRepo(t, true)
	remote := t.TempDir()
	if out, err := exec.Command("git", "init", "--bare", "-b", "main", remote).CombinedOutput(); err != nil {
		t.Fatalf("init bare remote: %v %s", err, out)
	}
	before, after := record(t, r.dir, "Add remote origin", func() {
		if err := AddRemote(r.dir, "origin", remote); err != nil {
			t.Fatal(err)
		}
	})
	if remotes := r.mustGit("remote"); remotes != "origin" {
		t.Fatalf("expected origin remote, got %q", remotes)
	}
	mustUndo(t, r.dir, false)
	if remotes := r.mustGit("remote"); remotes != "" {
		t.Fatalf("undo add remote should remove it, got %q", remotes)
	}
	assertCheckpointEqual(t, "add remote undo", before, capture(t, r.dir))
	mustRedo(t, r.dir, false)
	if remotes := r.mustGit("remote"); remotes != "origin" {
		t.Fatalf("redo add remote failed, got %q", remotes)
	}
	assertCheckpointEqual(t, "add remote redo", after, capture(t, r.dir))

	before, after = record(t, r.dir, "Remove remote origin", func() {
		if err := RemoveRemote(r.dir, "origin"); err != nil {
			t.Fatal(err)
		}
	})
	mustUndo(t, r.dir, false)
	if remotes := r.mustGit("remote"); remotes != "origin" {
		t.Fatalf("undo remove remote should restore it, got %q", remotes)
	}
	if got := r.mustGit("remote", "get-url", "origin"); got != remote {
		t.Fatalf("restored remote URL = %q, want %q", got, remote)
	}
	assertCheckpointEqual(t, "remove remote undo", before, capture(t, r.dir))
	mustRedo(t, r.dir, false)
	assertCheckpointEqual(t, "remove remote redo", after, capture(t, r.dir))
}

func TestUndoGitInfoExcludeAndSelfIgnoredGitignore(t *testing.T) {
	r := newUndoRepo(t, true)
	// Remove default git init info/exclude first so we test creation + modification + deletion.
	excludePath, err := resolveConfigFilePath(r.dir, FileGitExclude)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(excludePath)

	beforeCreate, afterCreate := record(t, r.dir, "Edit .git/info/exclude", func() {
		if err := WriteRepoConfigFile(r.dir, FileGitExclude, "*.local\n"); err != nil {
			t.Fatal(err)
		}
	})
	if got, err := ReadRepoConfigFile(r.dir, FileGitExclude); err != nil || got != "*.local\n" {
		t.Fatalf("exclude after write = %q, %v", got, err)
	}

	mustUndo(t, r.dir, false)
	if _, err := os.Lstat(excludePath); !os.IsNotExist(err) {
		t.Fatalf("undo creating info/exclude should remove it, stat err = %v", err)
	}
	assertCheckpointEqual(t, "exclude create undo", beforeCreate, capture(t, r.dir))

	mustRedo(t, r.dir, false)
	if got, err := ReadRepoConfigFile(r.dir, FileGitExclude); err != nil || got != "*.local\n" {
		t.Fatalf("exclude after redo = %q, %v", got, err)
	}
	assertCheckpointEqual(t, "exclude create redo", afterCreate, capture(t, r.dir))

	// Self-ignored untracked .gitignore (e.g. .gitignore lists ".gitignore").
	beforeSelf, afterSelf := record(t, r.dir, "Edit .gitignore", func() {
		if err := WriteRepoConfigFile(r.dir, FileGitIgnore, ".gitignore\n*.tmp\n"); err != nil {
			t.Fatal(err)
		}
	})
	mustUndo(t, r.dir, false)
	if r.exists(".gitignore") {
		t.Fatal("undo self-ignored .gitignore creation should remove .gitignore")
	}
	assertCheckpointEqual(t, "self-ignored gitignore undo", beforeSelf, capture(t, r.dir))

	mustRedo(t, r.dir, false)
	if got := r.read(".gitignore"); got != ".gitignore\n*.tmp\n" {
		t.Fatalf("redo self-ignored .gitignore: %q", got)
	}
	assertCheckpointEqual(t, "self-ignored gitignore redo", afterSelf, capture(t, r.dir))
}
