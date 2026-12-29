package git

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"
)

// ListRemotes returns the configured remote names for the repository at repoPath.
func ListRemotes(repoPath string) ([]string, error) {
	resolved, err := resolvePath(repoPath)
	if err != nil {
		return nil, err
	}

	out, err := runGit(resolved, "remote")
	if err != nil {
		return nil, err
	}

	var remotes []string
	for _, line := range strings.Split(out, "\n") {
		if name := strings.TrimSpace(line); name != "" {
			remotes = append(remotes, name)
		}
	}
	return remotes, nil
}

// Pull runs `git pull` (from remote if non-empty) in the repository at repoPath.
// Since Git 2.33 a divergent pull without a configured pull.rebase stops with
// "Need to specify how to reconcile divergent branches"; that case retries
// once with --no-rebase so a plain merge resolves the divergence instead of
// blocking non-technical users on a Git setting.
func Pull(repoPath, remote string) (string, error) {
	resolved, err := resolvePath(repoPath)
	if err != nil {
		return "", err
	}

	remoteArgs := []string{}
	if r := strings.TrimSpace(remote); r != "" {
		remoteArgs = append(remoteArgs, r)
	}
	out, err := runGit(resolved, append([]string{"pull"}, remoteArgs...)...)
	// Git's wording changed across versions ("Need to specify how to reconcile
	// divergent branches" / "need to specify how to reconcile them"); the
	// shared fragment below matches both.
	if err != nil && strings.Contains(strings.ToLower(out), "specify how to reconcile") {
		return runGit(resolved, append([]string{"pull", "--no-rebase"}, remoteArgs...)...)
	}
	return out, err
}

// Push runs `git push` (to remote if non-empty) in the repository at repoPath.
func Push(repoPath, remote string) (string, error) {
	resolved, err := resolvePath(repoPath)
	if err != nil {
		return "", err
	}

	args := []string{"push"}
	if r := strings.TrimSpace(remote); r != "" {
		args = append(args, r, "HEAD")
	}
	return runGit(resolved, args...)
}

// IsNonFastForwardError reports whether err describes a push git rejected
// because the remote branch has commits the local one lacks: git says
// "non-fast-forward", "fetch first" or "[rejected]" in that case. The UI uses
// it to offer "Pull & Resolve" instead of a plain error.
func IsNonFastForwardError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "non-fast-forward") ||
		strings.Contains(msg, "fetch first") ||
		strings.Contains(msg, "[rejected]")
}

func runGit(dir string, args ...string) (string, error) {
	cmdArgs := append([]string{"-C", dir}, args...)
	cmd := exec.Command("git", cmdArgs...)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf

	err := cmd.Run()
	output := strings.TrimSpace(buf.String())
	if err != nil {
		if output != "" {
			return output, fmt.Errorf("%s", output)
		}
		return "", fmt.Errorf("git %s failed: %w", strings.Join(args, " "), err)
	}
	return output, nil
}
