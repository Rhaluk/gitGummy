package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"

	"gitgummy/internal/git"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type GitService struct{}

// GetCommitHistory returns the commit history for the repository at or containing repoPath.
// Pass limit <= 0 to fetch all reachable commits from HEAD.
func (s *GitService) GetCommitHistory(repoPath string, limit int) ([]git.Commit, error) {
	return git.GetCommitHistory(repoPath, limit)
}

// OpenTerminal opens the system terminal application in the given directory.
func (s *GitService) OpenTerminal(dir string) error {
	if dir == "" {
		return errors.New("no repository is open")
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return fmt.Errorf("not a directory: %s", dir)
	}

	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", "-a", "Terminal", dir)
	case "windows":
		cmd = exec.Command("cmd", "/C", "start", "cmd.exe", "/K", "cd /d \""+dir+"\"")
	default:
		cmd = exec.Command("x-terminal-emulator", "--working-directory="+dir)
	}
	cmd.Dir = dir
	return cmd.Start()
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
