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
	// OrigPath is the old path of a renamed or copied file, else "".
	OrigPath string `json:"origPath"`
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
		f := FileChange{Path: e[3:], Index: string(x), Worktree: string(y)}
		// Renames and copies carry the original path as an extra entry.
		if (x == 'R' || x == 'C' || y == 'R' || y == 'C') && i+1 < len(entries) {
			i++
			f.OrigPath = entries[i]
		}
		st.Total++
		st.Files = append(st.Files, f)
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

// Which side of a change GetFileDiff shows.
const (
	DiffStaged    = "staged"    // index against HEAD
	DiffUnstaged  = "unstaged"  // working tree against the index
	DiffUntracked = "untracked" // a new file git does not track yet, as fully added
)

// GetFileDiff returns the unified diff of one file: its staged changes, its
// unstaged changes, or, for an untracked file, its whole content as added.
func GetFileDiff(repoPath, file, area string) (string, error) {
	resolved, err := resolvePath(repoPath)
	if err != nil {
		return "", err
	}

	untracked := area == DiffUntracked
	args := []string{"-C", resolved, "diff", "--no-color", "-M"}
	switch area {
	case DiffUntracked:
		args = append(args, "--no-index", "--", os.DevNull, file)
	case DiffStaged:
		// Before the first commit --cached compares with an empty tree.
		args = append(args, "--cached", "--", file)
	case DiffUnstaged:
		args = append(args, "--", file)
	default:
		return "", fmt.Errorf("unknown diff area %q", area)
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

// StageFiles adds paths to the index: new, modified and deleted files alike.
func StageFiles(repoPath string, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	dir, err := repoDir(repoPath)
	if err != nil {
		return err
	}
	_, err = runGit(dir, append([]string{"add", "-A", "--"}, paths...)...)
	return repoErr(dir, err)
}

// UnstageFiles takes paths out of the index again; the working tree keeps the
// changes. For a renamed file pass both its new and its old path.
func UnstageFiles(repoPath string, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	dir, err := repoDir(repoPath)
	if err != nil {
		return err
	}
	if hasHead(dir) {
		_, err = runGit(dir, append([]string{"restore", "--staged", "--"}, paths...)...)
	} else {
		// No commit to restore from: just drop the paths from the index.
		_, err = runGit(dir, append([]string{"rm", "--cached", "-r", "-q", "--"}, paths...)...)
	}
	return repoErr(dir, err)
}

// StageAll stages every change, untracked files included.
func StageAll(repoPath string) error {
	dir, err := repoDir(repoPath)
	if err != nil {
		return err
	}
	_, err = runGit(dir, "add", "-A")
	return repoErr(dir, err)
}

// UnstageAll empties the staging area; the working tree keeps the changes.
func UnstageAll(repoPath string) error {
	dir, err := repoDir(repoPath)
	if err != nil {
		return err
	}
	if hasHead(dir) {
		_, err = runGit(dir, "reset", "-q")
	} else {
		_, err = runGit(dir, "rm", "--cached", "-r", "-q", "--", ".")
	}
	return repoErr(dir, err)
}
