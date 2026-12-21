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
func Pull(repoPath, remote string) (string, error) {
	resolved, err := resolvePath(repoPath)
	if err != nil {
		return "", err
	}

	args := []string{"pull"}
	if r := strings.TrimSpace(remote); r != "" {
		args = append(args, r)
	}
	return runGit(resolved, args...)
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
