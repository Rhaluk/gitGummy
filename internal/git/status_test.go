package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestGetWorkingStatus(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, out)
		}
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
	write("a.txt", "1\n")
	write("b.txt", "1\n")
	run("add", ".")
	run("commit", "-m", "initial")

	st, err := GetWorkingStatus(dir)
	if err != nil || st.Total != 0 || len(st.Files) != 0 {
		t.Fatalf("clean repo: got %+v, err %v", st, err)
	}

	write("a.txt", "2\n")       // unstaged modification (leading-space entry)
	write("c.txt", "new\n")     // untracked
	run("mv", "b.txt", "d.txt") // staged rename
	st, err = GetWorkingStatus(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.Total != 3 || st.Staged != 1 || st.Unstaged != 1 || st.Untracked != 1 || len(st.Files) != 3 {
		t.Fatalf("got %+v", st)
	}

	diff, err := GetFileDiff(dir, "a.txt", DiffUnstaged)
	if err != nil || !strings.Contains(diff, "+2") {
		t.Fatalf("worktree diff: %q, err %v", diff, err)
	}
	diff, err = GetFileDiff(dir, "c.txt", DiffUntracked)
	if err != nil || !strings.Contains(diff, "+new") {
		t.Fatalf("untracked diff: %q, err %v", diff, err)
	}
	diff, err = GetFileDiff(dir, "d.txt", DiffStaged)
	if err != nil || !strings.Contains(diff, "+++ b/d.txt") {
		t.Fatalf("staged diff: %q, err %v", diff, err)
	}

	// Huge file diff (2 MB with multi-byte UTF-8) must stop streaming early at maxDiffBytes and stay valid UTF-8.
	hugeLine := strings.Repeat("ğüşiöç-unity-yaml-line-0123456789-", 4) + "\n"
	write("huge.unity", strings.Repeat(hugeLine, 15000))
	hugeDiff, err := GetFileDiff(dir, "huge.unity", DiffUntracked)
	if err != nil {
		t.Fatalf("huge untracked diff failed: %v", err)
	}
	if !strings.HasSuffix(hugeDiff, "\n... diff truncated ...") {
		t.Fatalf("expected truncated suffix on huge diff, len=%d", len(hugeDiff))
	}
	if !utf8.ValidString(hugeDiff) {
		t.Fatalf("expected valid UTF-8 after truncation")
	}
}
