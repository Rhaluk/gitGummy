package main

import (
	"errors"
	"fmt"
	"path/filepath"

	"gitgummy/internal/git"
)

// RepoDroppedEvent is emitted when folders are dropped onto the app window.
// Repos holds the repository roots to open; Errors holds one message per
// dropped item that is not a Git repository.
type RepoDroppedEvent struct {
	Repos  []string `json:"repos"`
	Errors []string `json:"errors"`
}

// resolveDroppedRepos maps dropped paths to repository roots, de-duplicating
// folders that belong to the same repository.
func resolveDroppedRepos(paths []string) RepoDroppedEvent {
	out := RepoDroppedEvent{Repos: []string{}, Errors: []string{}}
	seen := map[string]bool{}
	for _, p := range paths {
		name := filepath.Base(p)
		root, err := git.ResolveRepoRoot(p)
		switch {
		case err == nil:
			if !seen[root] {
				seen[root] = true
				out.Repos = append(out.Repos, root)
			}
		case errors.Is(err, git.ErrNotAFolder):
			out.Errors = append(out.Errors, fmt.Sprintf("\"%s\" is a file. Drop a folder to open it as a repository.", name))
		case errors.Is(err, git.ErrNotARepository):
			out.Errors = append(out.Errors, fmt.Sprintf("\"%s\" is not a Git repository.", name))
		default:
			out.Errors = append(out.Errors, fmt.Sprintf("Could not open \"%s\": %v", name, err))
		}
	}
	return out
}
