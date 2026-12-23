package git

import (
	"os/exec"
	"strings"
	"testing"
)

func TestRemotesBranchesAndTags(t *testing.T) {
	bare := t.TempDir()
	if out, err := exec.Command("git", "init", "--bare", "-b", "main", bare).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	dir, run := newTestRepo(t)
	run("commit", "--allow-empty", "-m", "one")
	first := run("rev-parse", "HEAD")
	run("commit", "--allow-empty", "-m", "two")
	run("push", "-q", bare, "main", "main:shared")

	// Remotes.
	if err := AddRemote(dir, "", bare); err == nil {
		t.Fatal("empty name must fail")
	}
	if err := AddRemote(dir, "up", "--upload-pack=evil"); err == nil {
		t.Fatal("option-like URL must fail")
	}
	if err := AddRemote(dir, "up", bare); err != nil {
		t.Fatal(err)
	}
	if remotes, err := GetRemotes(dir); err != nil || len(remotes) != 1 || remotes[0].Name != "up" || remotes[0].URL != bare {
		t.Fatalf("remotes: %+v, %v", remotes, err)
	}
	// Added remotes are fetched right away.
	if run("rev-parse", "up/shared") != run("rev-parse", "main") {
		t.Fatal("remote not fetched")
	}
	if err := AddRemote(dir, "bad", "/does/not/exist"); err == nil {
		t.Fatal("fetch from a missing URL must report an error")
	}
	if remotes, _ := GetRemotes(dir); len(remotes) != 2 {
		t.Fatal("remote with a failed fetch is kept")
	}
	if err := RemoveRemote(dir, "bad"); err != nil {
		t.Fatal(err)
	}
	// Fetch prunes branches deleted on the remote.
	if out, err := exec.Command("git", "-C", bare, "branch", "-D", "shared").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if _, err := FetchRemote(dir, "up"); err != nil {
		t.Fatal(err)
	}
	if hasRev(dir, "up/shared") {
		t.Fatal("deleted remote branch not pruned")
	}

	// Branch deletion: unmerged needs force.
	run("branch", "merged", first)
	run("checkout", "-q", "-b", "unmerged")
	run("commit", "--allow-empty", "-m", "only here")
	run("checkout", "-q", "main")
	if err := DeleteBranch(dir, "merged", false); err != nil {
		t.Fatal(err)
	}
	if err := DeleteBranch(dir, "unmerged", false); err == nil || !strings.Contains(err.Error(), "not fully merged") {
		t.Fatalf("unmerged delete: %v", err)
	}
	if err := DeleteBranch(dir, "unmerged", true); err != nil {
		t.Fatal(err)
	}

	// Tags.
	if err := CreateTag(dir, "v1", first, ""); err != nil {
		t.Fatal(err)
	}
	if err := CreateTag(dir, "v2", "", "release two"); err != nil {
		t.Fatal(err)
	}
	if run("cat-file", "-t", "v1") != "commit" || run("cat-file", "-t", "v2") != "tag" {
		t.Fatal("tag kinds")
	}
	if run("rev-parse", "v2^{commit}") != run("rev-parse", "HEAD") || run("rev-parse", "v1") != first {
		t.Fatal("tag targets")
	}
	if err := CreateTag(dir, "v1", "", ""); err == nil {
		t.Fatal("duplicate tag must fail")
	}
	if err := DeleteTag(dir, "v1"); err != nil {
		t.Fatal(err)
	}
	if hasRev(dir, "refs/tags/v1") {
		t.Fatal("tag not deleted")
	}

	if err := RemoveRemote(dir, "up"); err != nil {
		t.Fatal(err)
	}
	if remotes, _ := GetRemotes(dir); len(remotes) != 0 {
		t.Fatal("remote not removed")
	}
}
