package git

import (
	"errors"
	"strconv"
	"strings"
)

// CreateBranch creates branch name at start (a commit hash, or "" for HEAD)
// and, if checkout is set, switches to it. Git refuses the switch when it
// would overwrite uncommitted changes; the error says so.
func CreateBranch(repoPath, name, start string, checkout bool) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("branch name is required")
	}
	if err := checkRev(name); err != nil {
		return err
	}
	if start != "" {
		if err := checkRev(start); err != nil {
			return err
		}
	}
	dir, err := repoDir(repoPath)
	if err != nil {
		return err
	}

	args := []string{"branch", "--", name}
	if checkout {
		args = []string{"switch", "-c", name}
	}
	if start != "" {
		args = append(args, start)
	}
	_, err = runGit(dir, args...)
	return repoErr(dir, err)
}

// Stash saves all uncommitted changes, untracked files included, and cleans
// the working tree. message is optional.
func Stash(repoPath, message string) (string, error) {
	dir, err := repoDir(repoPath)
	if err != nil {
		return "", err
	}
	args := []string{"stash", "push", "--include-untracked"}
	if m := strings.TrimSpace(message); m != "" {
		args = append(args, "-m", m)
	}
	out, err := runGit(dir, args...)
	if err != nil {
		return "", repoErr(dir, err)
	}
	if strings.Contains(out, "No local changes to save") {
		return "", errors.New("no local changes to stash")
	}
	return out, nil
}

// StashEntry is one saved stash.
type StashEntry struct {
	// Ref is the current reflog name, e.g. "stash@{0}"; it shifts as stashes
	// are added or removed, so actions take Hash instead.
	Ref     string `json:"ref"`
	Hash    string `json:"hash"`
	Message string `json:"message"`
	// Time is when the stash was made, unix seconds.
	Time int64 `json:"time"`
}

// ListStashes returns all stashes, newest first.
func ListStashes(repoPath string) ([]StashEntry, error) {
	list := []StashEntry{}
	dir, err := repoDir(repoPath)
	if err != nil {
		return list, err
	}
	out, err := runGitRaw(dir, "stash", "list", "--format=%gd%x09%H%x09%ct%x09%gs")
	if err != nil {
		return list, repoErr(dir, err)
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.SplitN(line, "\t", 4)
		if len(f) != 4 {
			continue
		}
		t, _ := strconv.ParseInt(f[2], 10, 64)
		list = append(list, StashEntry{Ref: f[0], Hash: f[1], Message: f[3], Time: t})
	}
	return list, nil
}

// stashRef finds the current stash@{n} name of the stash with this hash.
func stashRef(dir, hash string) (string, error) {
	list, err := ListStashes(dir)
	if err != nil {
		return "", err
	}
	for _, s := range list {
		if s.Hash == hash {
			return s.Ref, nil
		}
	}
	return "", errors.New("stash not found; it may have been applied or dropped already")
}

// GetStashFiles lists the files a stash changes. Untracked files saved with
// the stash have Status "?".
func GetStashFiles(repoPath, hash string) ([]CommitFile, error) {
	dir, err := repoDir(repoPath)
	if err != nil {
		return nil, err
	}
	if err := checkRev(hash); err != nil {
		return nil, err
	}
	// A stash commit's first parent is the commit it was made on; its third
	// parent, if any, holds the untracked files.
	diffArgs := []string{"-c", "diff.renameLimit=400", "diff"}
	out, err := runGitRaw(dir, append(diffArgs, "--name-status", "-M", "-z", hash+"^1", hash)...)
	if err != nil {
		return nil, repoErr(dir, err)
	}
	files := parseNameStatus(out)
	if numstat, err := runGitRaw(dir, append(diffArgs, "--numstat", "-M", "-z", hash+"^1", hash)...); err == nil {
		applyLineStats(files, parseNumstat(numstat))
	}
	if hasRev(dir, hash+"^3") {
		out, err := runGitRaw(dir, "ls-tree", "-r", "--name-only", "-z", hash+"^3")
		if err != nil {
			return nil, err
		}
		before := len(files)
		for _, p := range strings.Split(out, "\x00") {
			if p != "" {
				files = append(files, CommitFile{Path: p, Status: "?"})
			}
		}
		if numstat, err := runGitRaw(dir, "diff-tree", "--no-commit-id", "--numstat", "-r", "--root", "-M", "-z", hash+"^3"); err == nil {
			applyLineStats(files[before:], parseNumstat(numstat))
		}
	}
	return files, nil
}

// GetStashFileDiff returns the diff of one file in a stash.
func GetStashFileDiff(repoPath, hash, file string, untracked bool) (string, error) {
	dir, err := repoDir(repoPath)
	if err != nil {
		return "", err
	}
	if err := checkRev(hash); err != nil {
		return "", err
	}
	to := hash
	if untracked {
		to = hash + "^3"
	}
	out, err := runGitDiffCapped(dir, false, "diff", "--no-color", "-M", hash+"^1", to, "--", file)
	if err != nil {
		return "", repoErr(dir, err)
	}
	return out, nil
}

// StashApply applies the stash with this hash and keeps it.
func StashApply(repoPath, hash string) (string, error) {
	return stashAction(repoPath, hash, "apply")
}

// StashDrop deletes the stash with this hash without applying it.
func StashDrop(repoPath, hash string) (string, error) {
	return stashAction(repoPath, hash, "drop")
}

// StashPop applies the stash with this hash ("" for the latest) and drops it.
// On a conflict git keeps the stash and the error explains what to resolve.
func StashPop(repoPath, hash string) (string, error) {
	if hash == "" {
		dir, err := repoDir(repoPath)
		if err != nil {
			return "", err
		}
		out, err := runGit(dir, "stash", "pop")
		return out, repoErr(dir, err)
	}
	return stashAction(repoPath, hash, "pop")
}

func stashAction(repoPath, hash, action string) (string, error) {
	dir, err := repoDir(repoPath)
	if err != nil {
		return "", err
	}
	ref, err := stashRef(dir, hash)
	if err != nil {
		return "", err
	}
	out, err := runGit(dir, "stash", action, ref)
	return out, repoErr(dir, err)
}

func hasRev(dir, rev string) bool {
	_, err := runGitRaw(dir, "rev-parse", "-q", "--verify", rev+"^{commit}")
	return err == nil
}
