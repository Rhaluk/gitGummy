package git

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func newTestRepo(t *testing.T) (string, func(args ...string) string) {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE=2026-01-02T03:04:05Z", "GIT_COMMITTER_DATE=2026-01-02T03:04:05Z")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-b", "main")
	run("config", "user.name", "Test User")
	run("config", "user.email", "test@example.com")
	return dir, run
}

type logLine struct{ hash, parents, time, author, email, subject string }

func parseLines(t *testing.T, out string) []logLine {
	t.Helper()
	var lines []logLine
	for _, l := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if l == "" {
			continue
		}
		f := strings.SplitN(l, "\t", 6)
		if len(f) != 6 {
			t.Fatalf("bad line %q", l)
		}
		lines = append(lines, logLine{f[0], f[1], f[2], f[3], f[4], f[5]})
	}
	return lines
}

func TestGetCommitLogAllRefs(t *testing.T) {
	dir, run := newTestRepo(t)

	if out, err := GetCommitLog(dir, 0, 0); err != nil || out != "" {
		t.Fatalf("empty repo: %q, %v", out, err)
	}

	run("commit", "--allow-empty", "-m", "root")
	root := run("rev-parse", "HEAD")
	run("checkout", "-q", "-b", "feature")
	run("commit", "--allow-empty", "-m", "feature work\twith tab")
	run("checkout", "-q", "main")
	run("commit", "--allow-empty", "-m", "main work\n\nbody is not in the log")
	run("merge", "--no-ff", "-q", "-m", "merge feature", "feature")
	run("checkout", "-q", "-b", "unmerged", root)
	run("commit", "--allow-empty", "-m", "side branch")
	run("checkout", "-q", "main")
	run("tag", "-a", "v1", "-m", "release", root)

	out, err := GetCommitLog(dir, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	lines := parseLines(t, out)
	if len(lines) != 5 {
		t.Fatalf("want 5 commits from all branches, got %d:\n%s", len(lines), out)
	}
	pos := map[string]int{}
	for i, l := range lines {
		pos[l.hash] = i
		if l.author != "Test User" || l.email != "test@example.com" || l.time != "1767323045" {
			t.Fatalf("bad fields: %+v", l)
		}
	}
	// Children come before parents.
	for _, l := range lines {
		for _, p := range strings.Fields(l.parents) {
			if pos[p] <= pos[l.hash] {
				t.Fatalf("parent %s listed before child %s", p, l.hash)
			}
		}
	}
	var sawMerge, sawTab bool
	for _, l := range lines {
		sawMerge = sawMerge || (l.subject == "merge feature" && len(strings.Fields(l.parents)) == 2)
		sawTab = sawTab || l.subject == "feature work\twith tab"
		if strings.Contains(l.subject, "body") {
			t.Fatal("log must carry subjects only")
		}
	}
	if !sawMerge || !sawTab {
		t.Fatalf("missing merge or tab subject:\n%s", out)
	}

	// Pages concatenate to the full log.
	first, _ := GetCommitLog(dir, 0, 2)
	rest, _ := GetCommitLog(dir, 2, 0)
	if first+rest != out {
		t.Fatalf("pages differ from full log")
	}

	info, err := GetRefs(dir)
	if err != nil {
		t.Fatal(err)
	}
	if info.Branch != "main" || info.Head != run("rev-parse", "HEAD") {
		t.Fatalf("head: %+v", info)
	}
	kinds := map[string]Ref{}
	for _, r := range info.Refs {
		kinds[r.Name] = r
	}
	if kinds["v1"].Kind != "tag" || kinds["v1"].Hash != root {
		t.Fatalf("annotated tag must be peeled to the commit: %+v", kinds["v1"])
	}
	if kinds["feature"].Kind != "branch" || kinds["unmerged"].Kind != "branch" {
		t.Fatalf("branches: %+v", info.Refs)
	}

	run("checkout", "-q", "--detach", "feature")
	if detached, err := GetRefs(dir); err != nil || detached.Branch != "" || detached.Head != run("rev-parse", "feature") {
		t.Fatalf("detached head: %+v, %v", detached, err)
	}
	run("checkout", "-q", "main")

	msg, err := GetCommitMessage(dir, lines[pos[run("rev-parse", "HEAD~1")]].hash)
	if err != nil || msg != "main work\n\nbody is not in the log" {
		t.Fatalf("message: %q, %v", msg, err)
	}

	mainWorkHash := lines[pos[run("rev-parse", "HEAD~1")]].hash
	previews, err := GetCommitBodyPreviews(dir, []string{mainWorkHash, root})
	if err != nil {
		t.Fatalf("previews: %v", err)
	}
	if previews[mainWorkHash] != "body is not in the log" || previews[root] != "" {
		t.Fatalf("unexpected previews: %+v", previews)
	}
}

func TestGetCommitLogErrors(t *testing.T) {
	if _, err := GetCommitLog("   ", 0, 0); !errors.Is(err, ErrEmptyPath) {
		t.Errorf("expected ErrEmptyPath, got %v", err)
	}
	if _, err := GetCommitLog(t.TempDir(), 0, 0); !errors.Is(err, ErrNotARepository) {
		t.Errorf("expected ErrNotARepository, got %v", err)
	}
}

// Regression: git names some packs "loose-*" (e.g. after `git maintenance`),
// which go-git could not read ("object not found").
func TestGetCommitLogNonStandardPackNames(t *testing.T) {
	dir, run := newTestRepo(t)
	run("commit", "--allow-empty", "-m", "one")
	run("commit", "--allow-empty", "-m", "two")
	run("repack", "-a", "-d")

	packDir := filepath.Join(dir, ".git", "objects", "pack")
	entries, err := os.ReadDir(packDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "pack-") {
			if err := os.Rename(filepath.Join(packDir, e.Name()), filepath.Join(packDir, "loose-"+strings.TrimPrefix(e.Name(), "pack-"))); err != nil {
				t.Fatal(err)
			}
		}
	}

	out, err := GetCommitLog(dir, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if lines := parseLines(t, out); len(lines) != 2 || lines[0].subject != "two" {
		t.Fatalf("unexpected log: %q", out)
	}
}
