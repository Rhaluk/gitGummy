package main

import (
	"runtime"

	"gitgummy/internal/git"
	"gitgummy/internal/recent"
	"gitgummy/internal/session"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type GitService struct {
	recentStore  *recent.Store
	recentMenu   *application.Menu
	sessionStore *session.Store
}

func NewGitService(store *recent.Store, sessions *session.Store) *GitService {
	return &GitService{recentStore: store, sessionStore: sessions}
}

func (s *GitService) SetRecentMenu(menu *application.Menu) {
	s.recentMenu = menu
}

// GetOS returns the current operating system identifier (e.g. "darwin", "windows", "linux").
func (s *GitService) GetOS() string {
	return runtime.GOOS
}

// GetCommitHistory returns the commit history for the repository at or containing repoPath.
// Pass limit <= 0 to fetch all reachable commits from HEAD.
func (s *GitService) GetCommitHistory(repoPath string, limit int) ([]git.Commit, error) {
	return git.GetCommitHistory(repoPath, limit)
}

// GetWorkingStatus returns counts of uncommitted changes in the repository at repoPath.
func (s *GitService) GetWorkingStatus(repoPath string) (git.WorkingStatus, error) {
	return git.GetWorkingStatus(repoPath)
}

// GetFileDiff returns the unified diff of one changed file in repoPath.
func (s *GitService) GetFileDiff(repoPath, file string, staged, untracked bool) (string, error) {
	return git.GetFileDiff(repoPath, file, staged, untracked)
}

// ListRemotes returns the configured remote names for the repository at repoPath.
func (s *GitService) ListRemotes(repoPath string) ([]string, error) {
	return git.ListRemotes(repoPath)
}

// PullRepo runs `git pull` (from the specified remote if non-empty) in repoPath.
func (s *GitService) PullRepo(repoPath string, remote string) (string, error) {
	return git.Pull(repoPath, remote)
}

// PushRepo runs `git push` (to the specified remote if non-empty) in repoPath.
func (s *GitService) PushRepo(repoPath string, remote string) (string, error) {
	return git.Push(repoPath, remote)
}

// GetSession returns the saved tab layout from the previous run.
func (s *GitService) GetSession() session.State {
	if s.sessionStore == nil {
		return session.State{Tabs: []string{}}
	}
	return s.sessionStore.Load()
}

// SaveSession stores the current tab layout.
func (s *GitService) SaveSession(state session.State) {
	if s.sessionStore != nil {
		s.sessionStore.Save(state)
	}
}

// GetRecentRepos returns the list of recently opened repository paths.
func (s *GitService) GetRecentRepos() []string {
	if s.recentStore == nil {
		return []string{}
	}
	return s.recentStore.List()
}

// AddRecentRepo records repoPath as recently opened and refreshes the macOS menu if present.
func (s *GitService) AddRecentRepo(repoPath string) []string {
	if s.recentStore == nil {
		return []string{}
	}
	updated := s.recentStore.Add(repoPath)
	rebuildRecentMenu(application.Get(), s.recentMenu, s.recentStore)
	return updated
}

// ClearRecentRepos clears all saved recent repositories and refreshes the macOS menu if present.
func (s *GitService) ClearRecentRepos() []string {
	if s.recentStore == nil {
		return []string{}
	}
	cleared := s.recentStore.Clear()
	rebuildRecentMenu(application.Get(), s.recentMenu, s.recentStore)
	return cleared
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
