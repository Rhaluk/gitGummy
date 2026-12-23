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

// GetCommitLog returns one page of the commit graph of all refs as packed
// text; see git.GetCommitLog for the format. limit <= 0 means no limit.
func (s *GitService) GetCommitLog(repoPath string, skip, limit int) (string, error) {
	return git.GetCommitLog(repoPath, skip, limit)
}

// GetRefs returns HEAD, the current branch and all branches and tags.
func (s *GitService) GetRefs(repoPath string) (git.RefsInfo, error) {
	return git.GetRefs(repoPath)
}

// GetCommitMessage returns the full message of a commit.
func (s *GitService) GetCommitMessage(repoPath, hash string) (string, error) {
	return git.GetCommitMessage(repoPath, hash)
}

// GetWorkingStatus returns counts of uncommitted changes in the repository at repoPath.
func (s *GitService) GetWorkingStatus(repoPath string) (git.WorkingStatus, error) {
	return git.GetWorkingStatus(repoPath)
}

// GetFileDiff returns the unified diff of one changed file in repoPath.
func (s *GitService) GetFileDiff(repoPath, file string, untracked bool) (string, error) {
	return git.GetFileDiff(repoPath, file, untracked)
}

// GetCommitFiles lists the files changed by the commit hash in repoPath.
func (s *GitService) GetCommitFiles(repoPath, hash string) ([]git.CommitFile, error) {
	return git.GetCommitFiles(repoPath, hash)
}

// GetCommitFileDiff returns the diff of one file in the commit hash.
func (s *GitService) GetCommitFileDiff(repoPath, hash, file string) (string, error) {
	return git.GetCommitFileDiff(repoPath, hash, file)
}

// CommitAll stages all changes in repoPath and commits them.
func (s *GitService) CommitAll(repoPath, summary, description string) (string, error) {
	return git.CommitAll(repoPath, summary, description)
}

// GetRewordInfo reports whether the message of a commit can be edited and what that affects.
func (s *GitService) GetRewordInfo(repoPath, hash string) (git.RewordInfo, error) {
	return git.GetRewordInfo(repoPath, hash)
}

// RewordCommit changes the message of a commit on the current branch and returns its new hash.
func (s *GitService) RewordCommit(repoPath, hash, message string) (string, error) {
	return git.RewordCommit(repoPath, hash, message)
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
