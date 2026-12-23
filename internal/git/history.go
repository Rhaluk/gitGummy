package git

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var (
	ErrEmptyPath      = errors.New("repository path is required")
	ErrNotARepository = errors.New("path is not a git repository")
)

// repoDir resolves repoPath to an existing directory. It does not start git:
// callers run their git command there and pass its error through repoErr, so
// a missing repository costs no extra process.
func repoDir(repoPath string) (string, error) {
	resolved, err := resolvePath(repoPath)
	if err != nil {
		return "", err
	}

	info, err := os.Stat(resolved)
	if err != nil {
		return "", fmt.Errorf("cannot access path %q: %w", resolved, err)
	}
	if !info.IsDir() {
		resolved = filepath.Dir(resolved)
	}
	return resolved, nil
}

// repoErr maps git's "not a git repository" failure to ErrNotARepository.
func repoErr(dir string, err error) error {
	if err != nil && strings.Contains(err.Error(), "not a git repository") {
		return fmt.Errorf("%w: %s", ErrNotARepository, dir)
	}
	return err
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
