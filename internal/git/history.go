package git

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var (
	ErrEmptyPath      = errors.New("repository path is required")
	ErrNotARepository = errors.New("path is not a git repository")
)

// Commit represents a single commit entry in a repository's history.
type Commit struct {
	Hash          string    `json:"hash"`
	ShortHash     string    `json:"shortHash"`
	Subject       string    `json:"subject"`
	Message       string    `json:"message"`
	AuthorName    string    `json:"authorName"`
	AuthorEmail   string    `json:"authorEmail"`
	AuthorDate    time.Time `json:"authorDate"`
	CommitterName string    `json:"committerName"`
	CommitterDate time.Time `json:"committerDate"`
	Parents       []string  `json:"parents"`
}

// GetCommitHistory returns commits reachable from HEAD of the Git repository at
// (or containing) repoPath, newest first.
// If limit > 0, at most limit commits are returned; if limit <= 0, all reachable commits are returned.
//
// It shells out to git rather than using go-git: go-git only reads packs named
// "pack-*", so repositories whose packs git itself names differently (for
// example "loose-*" from `git maintenance`) fail with "object not found".
func GetCommitHistory(repoPath string, limit int) ([]Commit, error) {
	resolved, err := resolvePath(repoPath)
	if err != nil {
		return nil, err
	}

	info, err := os.Stat(resolved)
	if err != nil {
		return nil, fmt.Errorf("cannot access path %q: %w", resolved, err)
	}
	if !info.IsDir() {
		resolved = filepath.Dir(resolved)
	}

	if _, err := runGitRaw(resolved, "rev-parse", "--git-dir"); err != nil {
		if strings.Contains(err.Error(), "not a git repository") {
			return nil, fmt.Errorf("%w: %s", ErrNotARepository, resolved)
		}
		return nil, fmt.Errorf("failed to open repository at %q: %w", resolved, err)
	}
	if !hasHead(resolved) {
		// Repository is initialized (`git init`) but has no commits yet.
		return []Commit{}, nil
	}

	args := []string{"log", "--no-color", "--format=" + logFormat}
	if limit > 0 {
		args = append(args, "-n", strconv.Itoa(limit))
	}
	out, err := runGitRaw(resolved, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to read commit log: %w", err)
	}
	return parseLog(out)
}

// Fields are separated by US (0x1f) and records end with NUL, so commit
// messages can contain any text.
const logFormat = "%H%x1f%P%x1f%an%x1f%ae%x1f%aI%x1f%cn%x1f%cI%x1f%B%x00"

func parseLog(out string) ([]Commit, error) {
	commits := make([]Commit, 0)
	for _, rec := range strings.Split(out, "\x00") {
		rec = strings.TrimLeft(rec, "\n")
		if rec == "" {
			continue
		}
		f := strings.SplitN(rec, "\x1f", 8)
		if len(f) != 8 {
			return nil, fmt.Errorf("unexpected git log record: %q", rec)
		}
		authorDate, err := time.Parse(time.RFC3339, f[4])
		if err != nil {
			return nil, fmt.Errorf("bad author date %q: %w", f[4], err)
		}
		committerDate, err := time.Parse(time.RFC3339, f[6])
		if err != nil {
			return nil, fmt.Errorf("bad committer date %q: %w", f[6], err)
		}

		hash := f[0]
		shortHash := hash
		if len(shortHash) > 7 {
			shortHash = shortHash[:7]
		}
		msg := strings.TrimSpace(f[7])
		commits = append(commits, Commit{
			Hash:          hash,
			ShortHash:     shortHash,
			Subject:       firstLine(msg),
			Message:       msg,
			AuthorName:    f[2],
			AuthorEmail:   f[3],
			AuthorDate:    authorDate,
			CommitterName: f[5],
			CommitterDate: committerDate,
			Parents:       strings.Fields(f[1]),
		})
	}
	return commits, nil
}

func resolvePath(p string) (string, error) {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return "", ErrEmptyPath
	}

	if trimmed == "~" || strings.HasPrefix(trimmed, "~/") {
		home, err := os.UserHomeDir()
		if err == nil {
			if trimmed == "~" {
				trimmed = home
			} else {
				trimmed = filepath.Join(home, trimmed[2:])
			}
		}
	}

	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid path %q: %w", p, err)
	}
	return filepath.Clean(abs), nil
}

func firstLine(s string) string {
	if idx := strings.IndexAny(s, "\r\n"); idx != -1 {
		return strings.TrimSpace(s[:idx])
	}
	return s
}
