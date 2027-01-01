package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreateBranch(t *testing.T) {
	dir, run := newTestRepo(t)
	run("commit", "--allow-empty", "-m", "one")
	first := run("rev-parse", "HEAD")
	run("commit", "--allow-empty", "-m", "two")

	if err := CreateBranch(dir, "  ", "", true); err == nil {
		t.Fatal("empty name must fail")
	}
	if err := CreateBranch(dir, "-x", "", true); err == nil {
		t.Fatal("option-like name must fail")
	}

	if err := CreateBranch(dir, "keep", first, false); err != nil {
		t.Fatal(err)
	}
	if run("rev-parse", "keep") != first || run("branch", "--show-current") != "main" {
		t.Fatal("branch without checkout")
	}

	if err := CreateBranch(dir, "feature", "", true); err != nil {
		t.Fatal(err)
	}
	if run("branch", "--show-current") != "feature" {
		t.Fatal("not switched")
	}
	if err := CreateBranch(dir, "feature", "", true); err == nil {
		t.Fatal("duplicate name must fail")
	}
}

func TestStashAndPop(t *testing.T) {
	dir, run := newTestRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-m", "one")

	if _, err := Stash(dir, ""); err == nil {
		t.Fatal("clean tree must fail")
	}
	if info, _ := GetRefs(dir); info.Stash != "" {
		t.Fatal("no stash expected")
	}

	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("2\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "new.txt"), []byte("n\n"), 0o644)
	if _, err := Stash(dir, "wip stuff"); err != nil {
		t.Fatal(err)
	}
	if st, _ := GetWorkingStatus(dir); st.Total != 0 {
		t.Fatalf("tree not clean after stash: %+v", st)
	}
	info, _ := GetRefs(dir)
	if info.Stash == "" {
		t.Fatal("stash ref missing")
	}
	for _, r := range info.Refs {
		if r.Hash == info.Stash {
			t.Fatal("stash must not be listed as a ref")
		}
	}
	if run("stash", "list", "--format=%s") != "On main: wip stuff" {
		t.Fatal("stash message")
	}

	if _, err := StashPop(dir, ""); err != nil {
		t.Fatal(err)
	}
	if st, _ := GetWorkingStatus(dir); st.Total != 2 {
		t.Fatalf("changes not restored: %+v", st)
	}
	if info, _ := GetRefs(dir); info.Stash != "" {
		t.Fatal("stash not dropped")
	}
	if _, err := StashPop(dir, ""); err == nil {
		t.Fatal("pop without stash must fail")
	}
}

func TestMultipleStashes(t *testing.T) {
	dir, run := newTestRepo(t)
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.txt", "1\n")
	run("add", ".")
	run("commit", "-m", "one")

	write("a.txt", "first\n")
	if _, err := Stash(dir, "first"); err != nil {
		t.Fatal(err)
	}
	write("u.txt", "untracked\n")
	write("a.txt", "second\n")
	if _, err := Stash(dir, "second"); err != nil {
		t.Fatal(err)
	}

	list, err := ListStashes(dir)
	if err != nil || len(list) != 2 || list[0].Ref != "stash@{0}" || list[0].Message != "On main: second" || list[1].Message != "On main: first" {
		t.Fatalf("list: %+v, %v", list, err)
	}
	second, first := list[0], list[1]

	files, err := GetStashFiles(dir, second.Hash)
	if err != nil || len(files) != 2 || files[0].Path != "a.txt" || files[0].Status != "M" || files[1].Path != "u.txt" || files[1].Status != "?" {
		t.Fatalf("files: %+v, %v", files, err)
	}
	if files[0].Added != 1 || files[0].Deleted != 1 || files[1].Added != 1 || files[1].Deleted != 0 {
		t.Fatalf("stash file stats: %+v", files)
	}
	if d, err := GetStashFileDiff(dir, second.Hash, "a.txt", false); err != nil || !strings.Contains(d, "+second") {
		t.Fatalf("tracked diff: %q, %v", d, err)
	}
	if d, err := GetStashFileDiff(dir, second.Hash, "u.txt", true); err != nil || !strings.Contains(d, "+untracked") {
		t.Fatalf("untracked diff: %q, %v", d, err)
	}
	if files, _ := GetStashFiles(dir, first.Hash); len(files) != 1 {
		t.Fatalf("first stash files: %+v", files)
	}

	// Apply the older stash by hash and keep it.
	if _, err := StashApply(dir, first.Hash); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(b) != "first\n" {
		t.Fatalf("apply: %q", b)
	}
	if l, _ := ListStashes(dir); len(l) != 2 {
		t.Fatal("apply must keep the stash")
	}
	run("checkout", "--", ".")

	// Drop the newer one; the older one becomes stash@{0}.
	if _, err := StashDrop(dir, second.Hash); err != nil {
		t.Fatal(err)
	}
	if l, _ := ListStashes(dir); len(l) != 1 || l[0].Hash != first.Hash || l[0].Ref != "stash@{0}" {
		t.Fatalf("after drop: %+v", l)
	}
	if _, err := StashDrop(dir, second.Hash); err == nil {
		t.Fatal("dropping a missing stash must fail")
	}

	if _, err := StashPop(dir, first.Hash); err != nil {
		t.Fatal(err)
	}
	if l, _ := ListStashes(dir); len(l) != 0 {
		t.Fatal("pop must drop")
	}
}
