package main

import (
	"gitgummy/internal/git"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type GitService struct{}

// GetCommitHistory returns the commit history for the repository at or containing repoPath.
// Pass limit <= 0 to fetch all reachable commits from HEAD.
func (s *GitService) GetCommitHistory(repoPath string, limit int) ([]git.Commit, error) {
	return git.GetCommitHistory(repoPath, limit)
}

// SelectDirectory opens a native folder picker dialog and returns the selected directory path.
func (s *GitService) SelectDirectory() (string, error) {
	app := application.Get()
	if app == nil {
		return "", nil
	}

	return app.Dialog.OpenFile().
		SetTitle("Select Git Repository Folder").
		CanChooseDirectories(true).
		CanChooseFiles(false).
		PromptForSingleSelection()
}
