package git

import (
	"os/exec"
	"strings"
	"testing"
)

func newRewordRepo(t *testing.T) (string, func(args ...string) string) {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-b", "main")
	run("config", "user.name", "Test")
	run("config", "user.email", "test@example.com")
	return dir, run
}

func TestRewordCommitMiddleOfHistory(t *testing.T) {
	dir, run := newRewordRepo(t)
	run("commit", "--allow-empty", "-m", "one")
	run("commit", "--allow-empty", "-m", "two")
	run("commit", "--allow-empty", "-m", "three\n\nbody\n\nCo-Authored-By: Bot <bot@example.com>")
	two := run("rev-parse", "HEAD~1")
	oldTree := run("rev-parse", "HEAD^{tree}")
	oldAuthorDate := run("log", "-1", "--format=%aI")

	info, err := GetRewordInfo(dir, two)
	if err != nil || !info.CanReword || info.Descendants != 1 || info.Pushed {
		t.Fatalf("info: %+v, err %v", info, err)
	}

	newHash, err := RewordCommit(dir, two, "two reworded\n\nnew body\n\nCo-Authored-By: Human <h@example.com>")
	if err != nil {
		t.Fatal(err)
	}
	if got := run("log", "--format=%s", "-3"); got != "three\ntwo reworded\none" {
		t.Fatalf("subjects: %q", got)
	}
	if run("rev-parse", "HEAD~1") != newHash || newHash == two {
		t.Fatal("reworded commit hash not updated")
	}
	if !strings.Contains(run("log", "-1", "--format=%b", "HEAD~1"), "Human <h@example.com>") {
		t.Fatal("trailer missing")
	}
	// Descendant keeps its message, tree and author date.
	if !strings.Contains(run("log", "-1", "--format=%B"), "Co-Authored-By: Bot") {
		t.Fatal("descendant message changed")
	}
	if run("rev-parse", "HEAD^{tree}") != oldTree || run("log", "-1", "--format=%aI") != oldAuthorDate {
		t.Fatal("descendant tree or date changed")
	}
	if run("status", "--porcelain") != "" {
		t.Fatal("working tree touched")
	}
}

func TestRewordCommitHeadAndErrors(t *testing.T) {
	dir, run := newRewordRepo(t)
	run("commit", "--allow-empty", "-m", "one")
	if _, err := RewordCommit(dir, "HEAD", "  "); err == nil {
		t.Fatal("empty message must fail")
	}
	if _, err := RewordCommit(dir, "HEAD", "uno"); err != nil {
		t.Fatal(err)
	}
	if run("log", "-1", "--format=%s") != "uno" {
		t.Fatal("head not reworded")
	}

	// A merge after the target blocks rewording it.
	base := run("rev-parse", "HEAD")
	run("checkout", "-q", "-b", "side")
	run("commit", "--allow-empty", "-m", "side")
	run("checkout", "-q", "main")
	run("commit", "--allow-empty", "-m", "main2")
	run("merge", "--no-ff", "-m", "merge", "side")
	if info, _ := GetRewordInfo(dir, base); info.CanReword || info.Reason == "" {
		t.Fatalf("merge must block: %+v", info)
	}
	if _, err := RewordCommit(dir, base, "x"); err == nil {
		t.Fatal("merge must fail")
	}

	run("checkout", "-q", "--detach")
	if info, _ := GetRewordInfo(dir, "HEAD"); info.CanReword {
		t.Fatal("detached HEAD must block")
	}
}
