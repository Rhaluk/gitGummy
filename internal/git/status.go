package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"unicode/utf8"
)

// WorkingStatus summarizes uncommitted changes in a repository.
type WorkingStatus struct {
	// Total is the number of changed files (staged, unstaged or untracked).
	Total     int `json:"total"`
	Staged    int `json:"staged"`
	Unstaged  int `json:"unstaged"`
	Untracked int `json:"untracked"`
	// Conflicted counts files with unresolved merge conflicts. They are not
	// counted as Staged or Unstaged: git's unmerged entries (UU, AA, DD, AU,
	// UA, DU, UD) touch both sides at once.
	Conflicted int `json:"conflicted"`
	// Operation is the merge-like operation in progress: "", "merge",
	// "rebase", "cherry-pick" or "unmerged" (conflict entries left without an
	// operation, e.g. by `git stash pop`).
	Operation string `json:"operation"`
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
	st := parseStatus(stdout.String())
	st.Operation = currentOperation(resolved, st.Conflicted)
	return st, nil
}

// currentOperation reports the merge-like operation in progress in dir. When
// conflict entries exist without one (a stash pop, for example) it reports
// "unmerged", which is still an operation the UI must treat specially.
func currentOperation(dir string, conflicted int) string {
	if op := detectOperation(dir); op != "" {
		return op
	}
	if conflicted > 0 {
		return OperationUnmerged
	}
	return OperationNone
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
		case isUnmergedPair(x, y):
			// Unmerged entries (UU, AA, DD, AU, UA, DU, UD) are conflicts,
			// not ordinary staged or unstaged changes: counting them on both
			// sides would show the same file twice.
			st.Conflicted++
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

// isUnmergedPair reports whether git's two-letter porcelain status codes
// describe an unresolved merge conflict: UU, AA, DD, AU, UA, DU or UD.
func isUnmergedPair(x, y byte) bool {
	switch x {
	case 'U':
		return y == 'U' || y == 'A' || y == 'D'
	case 'A':
		return y == 'A' || y == 'U'
	case 'D':
		return y == 'D' || y == 'U'
	}
	return false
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
	args := []string{"diff", "--no-color", "-M"}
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

	return runGitDiffCapped(resolved, untracked, args...)
}

type cappedDiffWriter struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
	cancel    context.CancelFunc
}

func (w *cappedDiffWriter) Write(p []byte) (int, error) {
	origLen := len(p)
	if w.truncated {
		return origLen, nil
	}
	rem := w.limit - w.buf.Len()
	if len(p) <= rem {
		_, _ = w.buf.Write(p)
		return origLen, nil
	}
	if rem > 0 {
		_, _ = w.buf.Write(p[:rem])
	}
	w.truncated = true
	w.cancel()
	return origLen, nil
}

// runGitDiffCapped runs a git diff/show command and stops reading (killing the
// child git process immediately) as soon as stdout exceeds maxDiffBytes, so
// multi-hundred-megabyte assets never buffer into memory.
func runGitDiffCapped(dir string, allowExit1 bool, args ...string) (string, error) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	stdout := &cappedDiffWriter{limit: maxDiffBytes, cancel: cancel}
	var stderr bytes.Buffer
	cmd.Stdout = stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if stdout.truncated {
		raw := stdout.buf.Bytes()
		// Cut cleanly at the last newline near the end (or drop trailing partial UTF-8 bytes).
		if idx := bytes.LastIndexByte(raw, '\n'); idx > len(raw)-512 && idx > 0 {
			raw = raw[:idx]
		} else {
			for len(raw) > 0 {
				r, size := utf8.DecodeLastRune(raw)
				if r != utf8.RuneError || size != 1 {
					break
				}
				raw = raw[:len(raw)-1]
			}
		}
		return string(raw) + "\n... diff truncated ...", nil
	}

	var exitErr *exec.ExitError
	if err != nil && !(allowExit1 && errors.As(err, &exitErr) && exitErr.ExitCode() == 1) {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", fmt.Errorf("%s", msg)
		}
		return "", fmt.Errorf("git diff failed: %w", err)
	}
	return stdout.buf.String(), nil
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
