package git

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// WorkingStatus summarizes uncommitted changes in a repository.
type WorkingStatus struct {
	// Total is the number of changed files (staged, unstaged or untracked).
	Total     int `json:"total"`
	Staged    int `json:"staged"`
	Unstaged  int `json:"unstaged"`
	Untracked int `json:"untracked"`
	// Files lists every changed file in git's output order.
	Files []FileChange `json:"files"`
}

// FileChange is one changed file. Index and Worktree hold git's single-letter
// status codes (M, A, D, R, ?) or a space when that side is unchanged.
type FileChange struct {
	Path     string `json:"path"`
	Index    string `json:"index"`
	Worktree string `json:"worktree"`
}

// GetWorkingStatus returns counts of uncommitted changes in the repository at
// or containing repoPath.
func GetWorkingStatus(repoPath string) (WorkingStatus, error) {
	resolved, err := resolvePath(repoPath)
	if err != nil {
		return WorkingStatus{Files: []FileChange{}}, err
	}

	// Not runGit: it trims output, which would eat the leading space of the
	// first " M path" entry.
	cmd := exec.Command("git", "-C", resolved, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return WorkingStatus{}, fmt.Errorf("%s", msg)
		}
		return WorkingStatus{}, fmt.Errorf("git status failed: %w", err)
	}
	return parseStatus(stdout.String()), nil
}

func parseStatus(out string) WorkingStatus {
	st := WorkingStatus{Files: []FileChange{}}
	entries := strings.Split(out, "\x00")
	for i := 0; i < len(entries); i++ {
		e := entries[i]
		if len(e) < 3 {
			continue
		}
		x, y := e[0], e[1]
		// Renames and copies carry the original path as an extra entry.
		if x == 'R' || x == 'C' || y == 'R' || y == 'C' {
			i++
		}
		st.Total++
		st.Files = append(st.Files, FileChange{Path: e[3:], Index: string(x), Worktree: string(y)})
		switch {
		case x == '?' && y == '?':
			st.Untracked++
		default:
			if x != ' ' {
				st.Staged++
			}
			if y != ' ' {
				st.Unstaged++
			}
		}
	}
	return st
}

const maxDiffBytes = 256 * 1024

// GetFileDiff returns the unified diff of one file against HEAD, covering
// staged and unstaged edits together. Untracked files are shown as fully added.
func GetFileDiff(repoPath, file string, untracked bool) (string, error) {
	resolved, err := resolvePath(repoPath)
	if err != nil {
		return "", err
	}

	args := []string{"-C", resolved, "diff", "--no-color"}
	switch {
	case untracked:
		args = append(args, "--no-index", "--", os.DevNull, file)
	case hasHead(resolved):
		args = append(args, "HEAD", "--", file)
	default:
		// No commits yet: everything staged is new.
		args = append(args, "--cached", "--", file)
	}

	cmd := exec.Command("git", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	// `diff --no-index` exits 1 when the files differ.
	var exitErr *exec.ExitError
	if err != nil && !(untracked && errors.As(err, &exitErr) && exitErr.ExitCode() == 1) {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", fmt.Errorf("%s", msg)
		}
		return "", fmt.Errorf("git diff failed: %w", err)
	}

	out := stdout.String()
	if len(out) > maxDiffBytes {
		out = out[:maxDiffBytes] + "\n... diff truncated ..."
	}
	return out, nil
}

func hasHead(dir string) bool {
	return exec.Command("git", "-C", dir, "rev-parse", "--verify", "-q", "HEAD").Run() == nil
}
