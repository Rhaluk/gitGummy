package recent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const maxRecentRepos = 10

// Store persists recently opened repository paths in a JSON file.
type Store struct {
	mu   sync.Mutex
	path string
}

// NewStore creates a Store backed by filePath.
// If filePath is empty, it defaults to <UserConfigDir>/GitGummy/recent.json.
func NewStore(filePath string) *Store {
	if filePath == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			dir = os.TempDir()
		}
		filePath = filepath.Join(dir, "GitGummy", "recent.json")
	}
	return &Store{path: filePath}
}

// List returns the saved recent repository paths, most recent first.
func (s *Store) List() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readLocked()
}

// Add inserts repoPath at the front of the recent list, deduplicates,
// caps at maxRecentRepos, persists to disk, and returns the updated list.
func (s *Store) Add(repoPath string) []string {
	trimmed := strings.TrimSpace(repoPath)
	if trimmed == "" {
		return s.List()
	}
	cleaned := filepath.Clean(trimmed)

	s.mu.Lock()
	defer s.mu.Unlock()

	items := s.readLocked()
	updated := make([]string, 0, len(items)+1)
	updated = append(updated, cleaned)
	for _, item := range items {
		if item != cleaned {
			updated = append(updated, item)
		}
		if len(updated) >= maxRecentRepos {
			break
		}
	}

	s.writeLocked(updated)
	return updated
}

// Clear removes all saved recent repository paths.
func (s *Store) Clear() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	empty := []string{}
	s.writeLocked(empty)
	return empty
}

func (s *Store) readLocked() []string {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return []string{}
	}
	var items []string
	if err := json.Unmarshal(data, &items); err != nil {
		return []string{}
	}
	if items == nil {
		return []string{}
	}
	return items
}

func (s *Store) writeLocked(items []string) {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return
	}
	data, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(s.path, data, 0o644)
}
