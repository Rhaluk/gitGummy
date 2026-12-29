package git

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

// ErrNotAFolder is returned when a path that should be a repository folder is a file.
var ErrNotAFolder = errors.New("not a folder")

// ResolveRepoRoot returns the top-level working directory of the Git repository
// containing path. It fails with ErrNotAFolder for files and with
// ErrNotARepository for folders outside any work tree (including bare repos
// and .git directories).
func ResolveRepoRoot(path string) (string, error) {
	resolved, err := resolvePath(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(resolved)
	if errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("%w: %s", ErrFolderMissing, resolved)
	}
	if err != nil {
		return "", fmt.Errorf("cannot access path %q: %w", resolved, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%w: %s", ErrNotAFolder, resolved)
	}

	out, err := runGitRaw(resolved, "rev-parse", "--show-toplevel")
	if err != nil {
		if strings.Contains(err.Error(), "not a git repository") || strings.Contains(err.Error(), "work tree") {
			return "", fmt.Errorf("%w: %s", ErrNotARepository, resolved)
		}
		return "", err
	}
	root := strings.TrimSpace(out)
	if root == "" {
		return "", fmt.Errorf("%w: %s", ErrNotARepository, resolved)
	}
	return root, nil
}
