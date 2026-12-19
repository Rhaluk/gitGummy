package git

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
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

// GetCommitHistory opens the Git repository at (or containing) repoPath and
// returns commits reachable from HEAD ordered by committer time.
// If limit > 0, at most limit commits are returned; if limit <= 0, all reachable commits are returned.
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

	repo, err := gogit.PlainOpenWithOptions(resolved, &gogit.PlainOpenOptions{
		DetectDotGit:          true,
		EnableDotGitCommonDir: true,
	})
	if err != nil {
		if errors.Is(err, gogit.ErrRepositoryNotExists) {
			return nil, fmt.Errorf("%w: %s", ErrNotARepository, resolved)
		}
		return nil, fmt.Errorf("failed to open repository at %q: %w", resolved, err)
	}

	head, err := repo.Head()
	if err != nil {
		if errors.Is(err, plumbing.ErrReferenceNotFound) {
			// Repository is initialized (`git init`) but has no commits yet.
			return []Commit{}, nil
		}
		return nil, fmt.Errorf("failed to resolve HEAD: %w", err)
	}

	iter, err := repo.Log(&gogit.LogOptions{
		From:  head.Hash(),
		Order: gogit.LogOrderCommitterTime,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to read commit log: %w", err)
	}
	defer iter.Close()

	commits := make([]Commit, 0)
	for {
		if limit > 0 && len(commits) >= limit {
			break
		}

		c, err := iter.Next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, fmt.Errorf("failed while iterating commits: %w", err)
		}

		hash := c.Hash.String()
		shortHash := hash
		if len(shortHash) > 7 {
			shortHash = shortHash[:7]
		}

		trimmedMsg := strings.TrimSpace(c.Message)
		subject := firstLine(trimmedMsg)

		parents := make([]string, len(c.ParentHashes))
		for i, p := range c.ParentHashes {
			parents[i] = p.String()
		}

		commits = append(commits, Commit{
			Hash:          hash,
			ShortHash:     shortHash,
			Subject:       subject,
			Message:       trimmedMsg,
			AuthorName:    c.Author.Name,
			AuthorEmail:   c.Author.Email,
			AuthorDate:    c.Author.When,
			CommitterName: c.Committer.Name,
			CommitterDate: c.Committer.When,
			Parents:       parents,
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
