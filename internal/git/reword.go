package git

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// RewordInfo tells the UI what editing a commit message would involve.
type RewordInfo struct {
	// CanReword is false when Reason explains why the message cannot be edited.
	CanReword bool   `json:"canReword"`
	Reason    string `json:"reason"`
	// Descendants is how many later commits get a new hash.
	Descendants int `json:"descendants"`
	// Pushed is true when a remote-tracking branch already contains the commit,
	// so publishing the change needs a force push.
	Pushed bool `json:"pushed"`
}

type rewordPlan struct {
	dir     string
	ref     string   // current branch ref, e.g. refs/heads/main
	oldHead string   // HEAD before the rewrite
	target  string   // full hash of the commit to reword
	chain   []string // commits after target up to HEAD, oldest first
}

// GetRewordInfo reports whether the message of commit hash can be edited.
func GetRewordInfo(repoPath, hash string) (RewordInfo, error) {
	resolved, err := resolvePath(repoPath)
	if err != nil {
		return RewordInfo{}, err
	}
	plan, err := planReword(resolved, hash)
	if err != nil {
		return RewordInfo{Reason: err.Error()}, nil
	}
	out, err := runGitRaw(resolved, "for-each-ref", "--contains", plan.target, "--format=%(refname)", "refs/remotes")
	pushed := err == nil && strings.TrimSpace(out) != ""
	return RewordInfo{CanReword: true, Descendants: len(plan.chain), Pushed: pushed}, nil
}

// RewordCommit replaces the message of commit hash on the current branch and
// returns the new hash of that commit.
//
// Commits after it are recreated with the same trees, authors and dates, so
// their hashes change; the working tree and index are not touched. Only linear
// history after the commit is supported. The old commits stay reachable through
// the reflog.
func RewordCommit(repoPath, hash, message string) (string, error) {
	message = strings.TrimSpace(message)
	if message == "" {
		return "", errors.New("commit message cannot be empty")
	}
	resolved, err := resolvePath(repoPath)
	if err != nil {
		return "", err
	}
	plan, err := planReword(resolved, hash)
	if err != nil {
		return "", err
	}

	newTarget, err := plan.recommit(plan.target, "", message+"\n")
	if err != nil {
		return "", err
	}
	newHead := newTarget
	for _, c := range plan.chain {
		raw, err := runGitRaw(resolved, "show", "-s", "--format=%B", c)
		if err != nil {
			return "", err
		}
		// %B ends with the message's own newline plus one from git show.
		msg := strings.TrimRight(raw, "\n") + "\n"
		if newHead, err = plan.recommit(c, newHead, msg); err != nil {
			return "", err
		}
	}

	// The old value makes this fail if the branch moved in the meantime.
	if _, err := runGit(resolved, "update-ref", "-m", "gitgummy: reword "+plan.target[:7], plan.ref, newHead, plan.oldHead); err != nil {
		return "", err
	}
	return newTarget, nil
}

func planReword(dir, hash string) (*rewordPlan, error) {
	if err := checkRev(hash); err != nil {
		return nil, err
	}
	target, err := runGit(dir, "rev-parse", "--verify", "-q", hash+"^{commit}")
	if err != nil {
		return nil, fmt.Errorf("commit %q not found", hash)
	}
	ref, err := runGit(dir, "symbolic-ref", "-q", "HEAD")
	if err != nil {
		return nil, errors.New("HEAD is detached; check out a branch first")
	}
	oldHead, err := runGit(dir, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return nil, err
	}
	if err := exec.Command("git", "-C", dir, "merge-base", "--is-ancestor", target, oldHead).Run(); err != nil {
		return nil, errors.New("commit is not on the current branch")
	}

	out, err := runGit(dir, "rev-list", "--reverse", "--topo-order", "--parents", target+".."+oldHead)
	if err != nil {
		return nil, err
	}
	var chain []string
	prev := target
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if len(f) != 2 || f[1] != prev {
			return nil, errors.New("history after this commit contains a merge, so its message cannot be edited safely")
		}
		chain = append(chain, f[0])
		prev = f[0]
	}
	return &rewordPlan{dir: dir, ref: ref, oldHead: oldHead, target: target, chain: chain}, nil
}

// recommit creates a copy of commit c with the given message, keeping its tree,
// author and committer. newParent replaces c's only parent; pass "" to keep
// c's original parents.
func (p *rewordPlan) recommit(c, newParent, message string) (string, error) {
	meta, err := runGitRaw(p.dir, "show", "-s", "--format=%T%x1f%P%x1f%an%x1f%ae%x1f%aI%x1f%cn%x1f%ce%x1f%cI", c)
	if err != nil {
		return "", err
	}
	f := strings.Split(strings.TrimSpace(meta), "\x1f")
	if len(f) != 8 {
		return "", fmt.Errorf("unexpected commit metadata for %s", c)
	}
	parents := strings.Fields(f[1])
	if newParent != "" {
		parents = []string{newParent}
	}

	args := []string{"-C", p.dir, "commit-tree", f[0]}
	for _, par := range parents {
		args = append(args, "-p", par)
	}
	cmd := exec.Command("git", args...)
	cmd.Env = append(cmd.Environ(),
		"GIT_AUTHOR_NAME="+f[2], "GIT_AUTHOR_EMAIL="+f[3], "GIT_AUTHOR_DATE="+f[4],
		"GIT_COMMITTER_NAME="+f[5], "GIT_COMMITTER_EMAIL="+f[6], "GIT_COMMITTER_DATE="+f[7],
	)
	cmd.Stdin = strings.NewReader(message)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", fmt.Errorf("%s", msg)
		}
		return "", fmt.Errorf("git commit-tree failed: %w", err)
	}
	return strings.TrimSpace(stdout.String()), nil
}
