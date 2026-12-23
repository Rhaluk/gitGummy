package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStagingAndCommitStagedOnly(t *testing.T) {
	dir, run := newTestRepo(t)
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	status := func() map[string]FileChange {
		t.Helper()
		st, err := GetWorkingStatus(dir)
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]FileChange{}
		for _, f := range st.Files {
			m[f.Path] = f
		}
		return m
	}

	// Before the first commit: stage and unstage work without HEAD.
	write("a.txt", "1\n")
	if err := StageFiles(dir, []string{"a.txt"}); err != nil {
		t.Fatal(err)
	}
	if status()["a.txt"].Index != "A" {
		t.Fatal("not staged before first commit")
	}
	if err := UnstageAll(dir); err != nil {
		t.Fatal(err)
	}
	if status()["a.txt"].Index != "?" {
		t.Fatal("not unstaged before first commit")
	}
	write("b.txt", "1\n")
	write("gone.txt", "x\n")
	if _, err := Commit(dir, "first", "", false, true); err != nil {
		t.Fatal(err)
	}

	// Modified, new and deleted files, staged one at a time.
	write("a.txt", "2\n")
	write("b.txt", "2\n")
	write("new.txt", "n\n")
	os.Remove(filepath.Join(dir, "gone.txt"))
	if err := StageFiles(dir, []string{"a.txt", "new.txt", "gone.txt"}); err != nil {
		t.Fatal(err)
	}
	st := status()
	if st["a.txt"].Index != "M" || st["new.txt"].Index != "A" || st["gone.txt"].Index != "D" || st["b.txt"].Index != " " {
		t.Fatalf("staged: %+v", st)
	}

	// Partly staged file: diffs show each side.
	write("a.txt", "3\n")
	if d, _ := GetFileDiff(dir, "a.txt", DiffStaged); !strings.Contains(d, "+2") || strings.Contains(d, "+3") {
		t.Fatalf("staged diff: %q", d)
	}
	if d, _ := GetFileDiff(dir, "a.txt", DiffUnstaged); !strings.Contains(d, "-2") || !strings.Contains(d, "+3") {
		t.Fatalf("unstaged diff: %q", d)
	}

	if err := UnstageFiles(dir, []string{"new.txt"}); err != nil {
		t.Fatal(err)
	}
	if status()["new.txt"].Index != "?" {
		t.Fatal("new.txt still staged")
	}

	// Committing takes only what is staged.
	if _, err := Commit(dir, "partial", "", false, false); err != nil {
		t.Fatal(err)
	}
	if files := run("show", "--name-only", "--format=", "HEAD"); files != "a.txt\ngone.txt" {
		t.Fatalf("committed files: %q", files)
	}
	st = status()
	if st["b.txt"].Worktree != "M" || st["new.txt"].Index != "?" || st["a.txt"].Worktree != "M" {
		t.Fatalf("unstaged changes must stay: %+v", st)
	}
	if run("show", "HEAD:a.txt") != "2" {
		t.Fatal("the staged version of a.txt must be committed")
	}

	// Renames report their old path, and unstaging both paths undoes them.
	run("add", "-A")
	run("commit", "-q", "-m", "rest")
	run("mv", "b.txt", "c.txt")
	st = status()
	if st["c.txt"].Index != "R" || st["c.txt"].OrigPath != "b.txt" {
		t.Fatalf("rename: %+v", st)
	}
	if err := UnstageFiles(dir, []string{"c.txt", "b.txt"}); err != nil {
		t.Fatal(err)
	}
	st = status()
	if st["b.txt"].Index != " " || st["b.txt"].Worktree != "D" || st["c.txt"].Index != "?" {
		t.Fatalf("rename not unstaged: %+v", st)
	}

	// Stage all / unstage all.
	if err := StageAll(dir); err != nil {
		t.Fatal(err)
	}
	for p, f := range status() {
		if f.Worktree != " " {
			t.Fatalf("%s not fully staged: %+v", p, f)
		}
	}
	if err := UnstageAll(dir); err != nil {
		t.Fatal(err)
	}
	for p, f := range status() {
		if f.Index != " " && f.Index != "?" {
			t.Fatalf("%s still staged: %+v", p, f)
		}
	}
}
