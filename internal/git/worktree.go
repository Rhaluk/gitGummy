package git

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Worktree is one checkout of the repository: the main one or a linked one.
type Worktree struct {
	Path string `json:"path"`
	// Branch is the checked-out branch, or "" when detached.
	Branch string `json:"branch"`
}

// ListWorktrees returns the worktrees of the repository at repoPath, the
// main one first. Worktrees whose folder was deleted ("prunable") are left
// out: git still lists them until pruned, but there is nothing to open.
func ListWorktrees(repoPath string) ([]Worktree, error) {
	dir, err := repoDir(repoPath)
	if err != nil {
		return nil, err
	}
	all, err := listWorktrees(dir)
	if err != nil {
		return nil, err
	}
	list := []Worktree{}
	for _, w := range all {
		if !w.prunable {
			list = append(list, w.Worktree)
		}
	}
	return list, nil
}

type worktreeEntry struct {
	Worktree
	prunable bool
}

func listWorktrees(dir string) ([]worktreeEntry, error) {
	out, err := runGitRaw(dir, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, repoErr(dir, err)
	}
	var list []worktreeEntry
	var cur *worktreeEntry
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			list = append(list, worktreeEntry{Worktree: Worktree{Path: strings.TrimPrefix(line, "worktree ")}})
			cur = &list[len(list)-1]
		case cur == nil:
		case strings.HasPrefix(line, "branch "):
			cur.Branch = strings.TrimPrefix(strings.TrimPrefix(line, "branch "), "refs/heads/")
		case line == "prunable" || strings.HasPrefix(line, "prunable "):
			cur.prunable = true
		}
	}
	return list, nil
}

// pruneStaleWorktrees drops git's records of worktrees whose folder no longer
// exists. Until then git treats their branches as checked out there and
// refuses to check them out anywhere else. Only records are removed; no
// files are touched, and locked worktrees are kept.
func pruneStaleWorktrees(dir string) error {
	list, err := listWorktrees(dir)
	if err != nil {
		return err
	}
	for _, w := range list {
		if w.prunable {
			_, err := runGit(dir, "worktree", "prune")
			return repoErr(dir, err)
		}
	}
	return nil
}

// SwitchBranch checks out name in the repository at repoPath. A remote branch
// ("origin/feature") switches to the local branch of the same name, creating
// it to track the remote one if needed. Git refuses when uncommitted changes
// would be overwritten or the branch is checked out in another worktree.
func SwitchBranch(repoPath, name string, remote bool) error {
	dir, err := repoDir(repoPath)
	if err != nil {
		return err
	}
	if err := checkRev(name); err != nil {
		return err
	}
	if err := pruneStaleWorktrees(dir); err != nil {
		return err
	}
	if !remote {
		_, err := runGit(dir, "switch", name)
		return repoErr(dir, err)
	}
	local, err := localNameOf(dir, name)
	if err != nil {
		return err
	}
	if hasRev(dir, "refs/heads/"+local) {
		_, err = runGit(dir, "switch", local)
	} else {
		_, err = runGit(dir, "switch", "--track", name)
	}
	return repoErr(dir, err)
}

// OpenBranchWorktree returns a directory where branch name is checked out, so
// it can be opened in its own tab next to the main checkout. An existing
// worktree of the branch is reused; otherwise a new one is added beside the
// main checkout, in "<repo>.worktrees/<branch>". A remote branch gets a local
// tracking branch, as with SwitchBranch.
func OpenBranchWorktree(repoPath, name string, remote bool) (string, error) {
	dir, err := repoDir(repoPath)
	if err != nil {
		return "", err
	}
	if err := checkRev(name); err != nil {
		return "", err
	}
	local := name
	if remote {
		if local, err = localNameOf(dir, name); err != nil {
			return "", err
		}
	}

	if err := pruneStaleWorktrees(dir); err != nil {
		return "", err
	}
	trees, err := ListWorktrees(dir)
	if err != nil {
		return "", err
	}
	for _, w := range trees {
		if w.Branch == local {
			return w.Path, nil
		}
	}
	if len(trees) == 0 {
		return "", errors.New("no worktrees found")
	}

	main := trees[0].Path
	path := filepath.Join(filepath.Dir(main), filepath.Base(main)+".worktrees", strings.ReplaceAll(local, "/", "-"))
	if _, err := os.Stat(path); err == nil {
		return "", fmt.Errorf("%s already exists and is not a worktree of %s", path, local)
	}

	args := []string{"worktree", "add", path, local}
	if remote && !hasRev(dir, "refs/heads/"+local) {
		args = []string{"worktree", "add", "--track", "-b", local, path, name}
	}
	if _, err := runGit(dir, args...); err != nil {
		return "", repoErr(dir, err)
	}
	return path, nil
}

// localNameOf turns "origin/feature/x" into "feature/x", using the configured
// remote names so remotes are not confused with branch path segments.
func localNameOf(dir, remoteBranch string) (string, error) {
	out, err := runGit(dir, "remote")
	if err != nil {
		return "", repoErr(dir, err)
	}
	best := ""
	for _, r := range strings.Fields(out) {
		if strings.HasPrefix(remoteBranch, r+"/") && len(r) > len(best) {
			best = r
		}
	}
	if best == "" {
		return "", fmt.Errorf("%q is not a branch of a configured remote", remoteBranch)
	}
	return strings.TrimPrefix(remoteBranch, best+"/"), nil
}
