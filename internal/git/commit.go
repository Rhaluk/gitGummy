package git

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// CommitFile is one file touched by a commit.
type CommitFile struct {
	Path string `json:"path"`
	// Status is git's single-letter code: A, M, D, R, C or T.
	Status  string `json:"status"`
	OldPath string `json:"oldPath"`
}

// GetCommitFiles lists the files changed by the commit hash (against its first
// parent; the root commit lists all its files).
func GetCommitFiles(repoPath, hash string) ([]CommitFile, error) {
	resolved, err := resolvePath(repoPath)
	if err != nil {
		return nil, err
	}
	if err := checkRev(hash); err != nil {
		return nil, err
	}

	out, err := runGitRaw(resolved, "diff-tree", "--no-commit-id", "--name-status", "-r", "-M", "--root", "-z", hash)
	if err != nil {
		return nil, err
	}
	return parseNameStatus(out), nil
}

// parseNameStatus parses `--name-status -z` output: STATUS\0path\0, with
// renames and copies as STATUS\0old\0new\0.
func parseNameStatus(out string) []CommitFile {
	files := []CommitFile{}
	parts := strings.Split(out, "\x00")
	for i := 0; i < len(parts); i++ {
		status := parts[i]
		if status == "" {
			continue
		}
		code := status[:1]
		if (code == "R" || code == "C") && i+2 < len(parts) {
			files = append(files, CommitFile{Path: parts[i+2], Status: code, OldPath: parts[i+1]})
			i += 2
			continue
		}
		if i+1 >= len(parts) {
			break
		}
		files = append(files, CommitFile{Path: parts[i+1], Status: code})
		i++
	}
	return files
}

// GetCommitFileDiff returns the unified diff of one file in the commit hash.
func GetCommitFileDiff(repoPath, hash, file string) (string, error) {
	resolved, err := resolvePath(repoPath)
	if err != nil {
		return "", err
	}
	if err := checkRev(hash); err != nil {
		return "", err
	}
	out, err := runGitRaw(resolved, "show", "--no-color", "--format=", "-M", hash, "--", file)
	if err != nil {
		return "", err
	}
	if len(out) > maxDiffBytes {
		out = out[:maxDiffBytes] + "\n... diff truncated ..."
	}
	return out, nil
}

// Commit commits what is staged. With stageAll, every change (untracked files
// included) is staged first. description, if not empty, becomes the commit
// body. With amend, the staged changes and the new message replace the last
// commit instead (its author is kept).
func Commit(repoPath, summary, description string, amend, stageAll bool) (string, error) {
	summary = strings.TrimSpace(summary)
	description = strings.TrimSpace(description)
	if summary == "" {
		return "", errors.New("commit summary is required")
	}
	resolved, err := resolvePath(repoPath)
	if err != nil {
		return "", err
	}

	if stageAll {
		if _, err := runGit(resolved, "add", "-A"); err != nil {
			return "", err
		}
	}
	args := []string{"commit", "-m", summary}
	if amend {
		args = append(args, "--amend")
	}
	if description != "" {
		args = append(args, "-m", description)
	}
	return runGit(resolved, args...)
}

// checkRev rejects values that git would read as an option.
func checkRev(rev string) error {
	if rev == "" || strings.HasPrefix(rev, "-") {
		return fmt.Errorf("invalid revision %q", rev)
	}
	return nil
}

// runGitRaw runs git without trimming output.
func runGitRaw(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", fmt.Errorf("%s", msg)
		}
		return "", fmt.Errorf("git %s failed: %w", strings.Join(args, " "), err)
	}
	return stdout.String(), nil
}
