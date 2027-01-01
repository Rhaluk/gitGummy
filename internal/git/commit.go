package git

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// CommitFile is one file touched by a commit.
type CommitFile struct {
	Path string `json:"path"`
	// Status is git's single-letter code: A, M, D, R, C or T.
	Status  string `json:"status"`
	OldPath string `json:"oldPath"`
	// Added and Deleted count changed lines. Binary files have no line counts.
	Added   int  `json:"added"`
	Deleted int  `json:"deleted"`
	Binary  bool `json:"binary"`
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

	// show --first-parent handles root, ordinary and merge commits uniformly:
	// for merges it lists what the merge brought onto its first-parent line,
	// matching GetCommitFileDiff. (diff-tree needs -m, which prints both sides.)
	diffArgs := []string{"-c", "diff.renameLimit=400", "show", "--format=", "--first-parent", "-r", "-M", "-z"}
	out, err := runGitRaw(resolved, append(diffArgs, "--name-status", hash)...)
	if err != nil {
		return nil, err
	}
	files := parseNameStatus(out)
	// Numstat is supplementary: if it fails, still return the file list.
	if numstat, err := runGitRaw(resolved, append(diffArgs, "--numstat", hash)...); err == nil {
		applyLineStats(files, parseNumstat(numstat))
	}
	return files, nil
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

type fileLineStats struct {
	Added   int
	Deleted int
	Binary  bool
}

// parseNumstat parses `--numstat -z` output. A normal entry is
// "added\tdeleted\tpath\0". Renames/copies use an empty path field followed
// by the old and new paths: "added\tdeleted\t\0old\0new\0". Binary files have
// "-" for both counts.
func parseNumstat(out string) map[string]fileLineStats {
	stats := map[string]fileLineStats{}
	parts := strings.Split(out, "\x00")
	for i := 0; i < len(parts); {
		field := parts[i]
		if field == "" {
			i++
			continue
		}
		cols := strings.SplitN(field, "\t", 3)
		if len(cols) < 3 {
			i++
			continue
		}
		path := cols[2]
		if path == "" {
			// Rename or copy: consume old and new paths.
			if i+2 >= len(parts) {
				break
			}
			path = parts[i+2]
			i += 3
		} else {
			i++
		}
		entry := fileLineStats{Binary: cols[0] == "-" || cols[1] == "-"}
		if !entry.Binary {
			added, errAdded := strconv.Atoi(cols[0])
			deleted, errDeleted := strconv.Atoi(cols[1])
			if errAdded != nil || errDeleted != nil {
				continue
			}
			entry.Added = added
			entry.Deleted = deleted
		}
		stats[path] = entry
	}
	return stats
}

func applyLineStats(files []CommitFile, stats map[string]fileLineStats) {
	for i := range files {
		if s, ok := stats[files[i].Path]; ok {
			files[i].Added = s.Added
			files[i].Deleted = s.Deleted
			files[i].Binary = s.Binary
		}
	}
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
	// --first-parent keeps merge-commit diffs in step with the file list above.
	return runGitDiffCapped(resolved, false, "show", "--no-color", "--format=", "-M", "--first-parent", hash, "--", file)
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
