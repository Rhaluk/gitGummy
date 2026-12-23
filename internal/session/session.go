// Package session persists the open repository tabs between launches.
package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// State is the saved tab layout: open repository paths and the active one.
type State struct {
	Tabs   []string `json:"tabs"`
	Active string   `json:"active"`
}

// Store persists State in a JSON file.
type Store struct {
	mu   sync.Mutex
	path string
}

// NewStore creates a Store backed by filePath.
// If filePath is empty, it defaults to <UserConfigDir>/GitGummy/session.json.
func NewStore(filePath string) *Store {
	if filePath == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			dir = os.TempDir()
		}
		filePath = filepath.Join(dir, "GitGummy", "session.json")
	}
	return &Store{path: filePath}
}

// Load returns the saved state, or an empty state if none is readable.
func (s *Store) Load() State {
	s.mu.Lock()
	defer s.mu.Unlock()

	empty := State{Tabs: []string{}}
	data, err := os.ReadFile(s.path)
	if err != nil {
		return empty
	}
	var st State
	if err := json.Unmarshal(data, &st); err != nil || st.Tabs == nil {
		return empty
	}
	// Folders deleted since the last run (temporary checkouts, removed
	// worktrees) would only reopen as broken tabs.
	tabs := []string{}
	for _, t := range st.Tabs {
		if info, err := os.Stat(t); err == nil && info.IsDir() {
			tabs = append(tabs, t)
		}
	}
	st.Tabs = tabs
	return st
}

// Save writes state to disk. Errors are ignored: the session is best effort.
func (s *Store) Save(st State) {
	if st.Tabs == nil {
		st.Tabs = []string{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(s.path, data, 0o644)
}
