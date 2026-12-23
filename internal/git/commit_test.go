package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommitAllAndFiles(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	run("init", "-b", "main")
	run("config", "user.name", "Test")
	run("config", "user.email", "test@example.com")

	if _, err := Commit(dir, "  ", "", false, true); err == nil {
		t.Fatal("empty summary must fail")
	}

	write("a.txt", "1\n")
	if _, err := Commit(dir, "first", "", false, true); err != nil {
		t.Fatalf("first commit: %v", err)
	}
	write("a.txt", "2\n")
	write("new file.txt", "x\n")
	if _, err := Commit(dir, "second", "details here", false, true); err != nil {
		t.Fatalf("second commit: %v", err)
	}
	if body := run("log", "-1", "--format=%B"); !strings.Contains(body, "details here") {
		t.Fatalf("body missing: %q", body)
	}
	if st, _ := GetWorkingStatus(dir); st.Total != 0 {
		t.Fatalf("tree not clean: %+v", st)
	}

	head := run("rev-parse", "HEAD")
	files, err := GetCommitFiles(dir, head)
	if err != nil || len(files) != 2 {
		t.Fatalf("files: %+v, err %v", files, err)
	}
	diff, err := GetCommitFileDiff(dir, head, "new file.txt")
	if err != nil || !strings.Contains(diff, "+x") {
		t.Fatalf("diff: %q, err %v", diff, err)
	}

	root := run("rev-list", "--max-parents=0", "HEAD")
	if files, err := GetCommitFiles(dir, root); err != nil || len(files) != 1 || files[0].Status != "A" {
		t.Fatalf("root files: %+v, err %v", files, err)
	}
	if _, err := GetCommitFiles(dir, "--output=x"); err == nil {
		t.Fatal("option-like rev must fail")
	}
}

func TestParseNameStatusRename(t *testing.T) {
	got := parseNameStatus("R100\x00old.txt\x00new.txt\x00M\x00b.txt\x00")
	if len(got) != 2 || got[0].Path != "new.txt" || got[0].OldPath != "old.txt" || got[1].Path != "b.txt" {
		t.Fatalf("got %+v", got)
	}
}

func TestCommitAllAmend(t *testing.T) {
	dir, run := newTestRepo(t)
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.txt", "1\n")
	if _, err := Commit(dir, "first", "", false, true); err != nil {
		t.Fatal(err)
	}
	write("a.txt", "2\n")
	if _, err := Commit(dir, "second", "", false, true); err != nil {
		t.Fatal(err)
	}
	parent := run("rev-parse", "HEAD~1")

	write("b.txt", "new\n")
	if _, err := Commit(dir, "second, amended", "with body", true, true); err != nil {
		t.Fatal(err)
	}
	if n := run("rev-list", "--count", "HEAD"); n != "2" {
		t.Fatalf("amend must not add a commit, have %s", n)
	}
	if run("rev-parse", "HEAD~1") != parent {
		t.Fatal("amend changed the parent")
	}
	if msg := run("log", "-1", "--format=%B"); msg != "second, amended\n\nwith body" {
		t.Fatalf("message: %q", msg)
	}
	if files := run("show", "--name-only", "--format=", "HEAD"); files != "a.txt\nb.txt" {
		t.Fatalf("amended commit files: %q", files)
	}
	if st, _ := GetWorkingStatus(dir); st.Total != 0 {
		t.Fatalf("tree not clean: %+v", st)
	}
}
