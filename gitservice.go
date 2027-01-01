package main

import (
	"runtime"
	"strings"
	"sync"

	"gitgummy/internal/git"
	"gitgummy/internal/recent"
	"gitgummy/internal/session"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type GitService struct {
	recentStore  *recent.Store
	recentMenu   *application.Menu
	sessionStore *session.Store

	// undoMu serializes UI mutations so their before/after checkpoints never
	// interleave with another UI action's capture.
	undoMu sync.Mutex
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

// GetCommitBodyPreviews returns the first body preview line for a batch of commit hashes.
func (s *GitService) GetCommitBodyPreviews(repoPath string, hashes []string) (map[string]string, error) {
	return git.GetCommitBodyPreviews(repoPath, hashes)
}

// GetWorkingStatus returns counts of uncommitted changes in the repository at repoPath.
func (s *GitService) GetWorkingStatus(repoPath string) (git.WorkingStatus, error) {
	return git.GetWorkingStatus(repoPath)
}

// GetFileDiff returns the unified diff of one changed file in repoPath.
// area is "staged", "unstaged" or "untracked".
func (s *GitService) GetFileDiff(repoPath, file, area string) (string, error) {
	return git.GetFileDiff(repoPath, file, area)
}

// GetCommitFiles lists the files changed by the commit hash in repoPath.
func (s *GitService) GetCommitFiles(repoPath, hash string) ([]git.CommitFile, error) {
	return git.GetCommitFiles(repoPath, hash)
}

// GetCommitFileDiff returns the diff of one file in the commit hash.
func (s *GitService) GetCommitFileDiff(repoPath, hash, file string) (string, error) {
	return git.GetCommitFileDiff(repoPath, hash, file)
}

// Commit commits the staged changes (all changes first, with stageAll), or
// amends the last commit with them when amend is set.
func (s *GitService) Commit(repoPath, summary, description string, amend, stageAll bool) (string, error) {
	label := "Commit: " + undoLabelText(summary)
	if amend {
		label = "Amend commit: " + undoLabelText(summary)
	}
	return s.undoableString(repoPath, label, func() (string, error) {
		return git.Commit(repoPath, summary, description, amend, stageAll)
	})
}

// StageFiles stages the given paths.
func (s *GitService) StageFiles(repoPath string, paths []string) error {
	return s.undoable(repoPath, "Stage files", func() error {
		return git.StageFiles(repoPath, paths)
	})
}

// UnstageFiles unstages the given paths, keeping the working tree changes.
func (s *GitService) UnstageFiles(repoPath string, paths []string) error {
	return s.undoable(repoPath, "Unstage files", func() error {
		return git.UnstageFiles(repoPath, paths)
	})
}

// StageAll stages every change, untracked files included.
func (s *GitService) StageAll(repoPath string) error {
	return s.undoable(repoPath, "Stage all changes", func() error {
		return git.StageAll(repoPath)
	})
}

// UnstageAll empties the staging area.
func (s *GitService) UnstageAll(repoPath string) error {
	return s.undoable(repoPath, "Unstage all changes", func() error {
		return git.UnstageAll(repoPath)
	})
}

// GetRewordInfo reports whether the message of a commit can be edited and what that affects.
func (s *GitService) GetRewordInfo(repoPath, hash string) (git.RewordInfo, error) {
	return git.GetRewordInfo(repoPath, hash)
}

// RewordCommit changes the message of a commit on the current branch and returns its new hash.
func (s *GitService) RewordCommit(repoPath, hash, message string) (string, error) {
	return s.undoableString(repoPath, "Reword commit: "+shortUndoHash(hash), func() (string, error) {
		return git.RewordCommit(repoPath, hash, message)
	})
}

// CreateBranch creates a branch at start ("" for HEAD), optionally switching to it.
func (s *GitService) CreateBranch(repoPath, name, start string, checkout bool) error {
	return s.undoable(repoPath, "Create branch "+strings.TrimSpace(name), func() error {
		return git.CreateBranch(repoPath, name, start, checkout)
	})
}

// Stash stashes all uncommitted changes, untracked files included.
func (s *GitService) Stash(repoPath, message string) (string, error) {
	return s.undoableString(repoPath, "Stash changes", func() (string, error) {
		return git.Stash(repoPath, message)
	})
}

// StashPop applies and drops the stash with this hash ("" for the latest).
func (s *GitService) StashPop(repoPath, hash string) (string, error) {
	return s.undoableString(repoPath, "Stash pop", func() (string, error) {
		return git.StashPop(repoPath, hash)
	})
}

// StashApply applies the stash with this hash and keeps it.
func (s *GitService) StashApply(repoPath, hash string) (string, error) {
	return s.undoableString(repoPath, "Stash apply", func() (string, error) {
		return git.StashApply(repoPath, hash)
	})
}

// StashDrop deletes the stash with this hash.
func (s *GitService) StashDrop(repoPath, hash string) (string, error) {
	return s.undoableString(repoPath, "Stash drop", func() (string, error) {
		return git.StashDrop(repoPath, hash)
	})
}

// ListStashes returns all stashes, newest first.
func (s *GitService) ListStashes(repoPath string) ([]git.StashEntry, error) {
	return git.ListStashes(repoPath)
}

// GetStashFiles lists the files a stash changes; untracked ones have status "?".
func (s *GitService) GetStashFiles(repoPath, hash string) ([]git.CommitFile, error) {
	return git.GetStashFiles(repoPath, hash)
}

// GetStashFileDiff returns the diff of one file in a stash.
func (s *GitService) GetStashFileDiff(repoPath, hash, file string, untracked bool) (string, error) {
	return git.GetStashFileDiff(repoPath, hash, file, untracked)
}

// SwitchBranch checks out a local branch, or the local branch of a remote one
// (creating it to track the remote if needed).
func (s *GitService) SwitchBranch(repoPath, name string, remote bool) error {
	return s.undoable(repoPath, "Switch branch "+strings.TrimSpace(name), func() error {
		return git.SwitchBranch(repoPath, name, remote)
	})
}

// ListWorktrees returns every worktree of the repository, the main one first.
func (s *GitService) ListWorktrees(repoPath string) ([]git.Worktree, error) {
	return git.ListWorktrees(repoPath)
}

// OpenBranchWorktree returns a directory with the branch checked out, adding
// a worktree beside the main checkout if the branch has none yet.
func (s *GitService) OpenBranchWorktree(repoPath, name string, remote bool) (string, error) {
	return git.OpenBranchWorktree(repoPath, name, remote)
}

// GetRemotes returns the configured remotes with their URLs.
func (s *GitService) GetRemotes(repoPath string) ([]git.Remote, error) {
	return git.GetRemotes(repoPath)
}

// AddRemote adds a remote and fetches it.
func (s *GitService) AddRemote(repoPath, name, url string) error {
	return s.undoable(repoPath, "Add remote "+strings.TrimSpace(name), func() error {
		return git.AddRemote(repoPath, name, url)
	})
}

// RemoveRemote deletes a remote and its remote-tracking branches.
func (s *GitService) RemoveRemote(repoPath, name string) error {
	return s.undoable(repoPath, "Remove remote "+strings.TrimSpace(name), func() error {
		return git.RemoveRemote(repoPath, name)
	})
}

// FetchRemote fetches a remote, pruning branches deleted there.
func (s *GitService) FetchRemote(repoPath, name string) (string, error) {
	return git.FetchRemote(repoPath, name)
}

// DeleteBranch deletes a local branch; force deletes it even if unmerged.
func (s *GitService) DeleteBranch(repoPath, name string, force bool) error {
	return s.undoable(repoPath, "Delete branch "+strings.TrimSpace(name), func() error {
		return git.DeleteBranch(repoPath, name, force)
	})
}

// CreateTag tags target ("" for HEAD); a message makes it an annotated tag.
func (s *GitService) CreateTag(repoPath, name, target, message string) error {
	return s.undoable(repoPath, "Create tag "+strings.TrimSpace(name), func() error {
		return git.CreateTag(repoPath, name, target, message)
	})
}

// DeleteTag deletes a local tag.
func (s *GitService) DeleteTag(repoPath, name string) error {
	return s.undoable(repoPath, "Delete tag "+strings.TrimSpace(name), func() error {
		return git.DeleteTag(repoPath, name)
	})
}

// ListRemotes returns the configured remote names for the repository at repoPath.
func (s *GitService) ListRemotes(repoPath string) ([]string, error) {
	return git.ListRemotes(repoPath)
}

// PullRepo runs `git pull` (from the specified remote if non-empty) in repoPath.
func (s *GitService) PullRepo(repoPath string, remote string) (string, error) {
	label := "Pull"
	if r := strings.TrimSpace(remote); r != "" {
		label = "Pull from " + r
	}
	return s.undoableString(repoPath, label, func() (string, error) {
		return git.Pull(repoPath, remote)
	})
}

// PushRepo runs `git push` (to the specified remote if non-empty) in repoPath.
func (s *GitService) PushRepo(repoPath string, remote string) (string, error) {
	return git.Push(repoPath, remote)
}

// GetConflictState returns the merge/rebase/cherry-pick conflict state of
// repoPath: the operation, ours/theirs labels, the default merge message and
// every unmerged file with its sizes (never its content).
func (s *GitService) GetConflictState(repoPath string) (git.ConflictState, error) {
	return git.GetConflictState(repoPath)
}

// GetConflictFileDetail returns the resolution data of one conflicted file:
// side metadata, text contents, the working copy and the Ours-vs-Theirs diff.
func (s *GitService) GetConflictFileDetail(repoPath, filePath string) (git.ConflictFileDetail, error) {
	return git.GetConflictFileDetail(repoPath, filePath)
}

// ResolveConflictSide takes the "ours" or "theirs" version of a conflicted
// file and stages it as resolved.
func (s *GitService) ResolveConflictSide(repoPath, filePath, side string) error {
	return s.undoable(repoPath, "Resolve conflict ("+side+"): "+filePath, func() error {
		return git.ResolveConflictSide(repoPath, filePath, side)
	})
}

// SaveConflictResolution writes hand-edited content to a conflicted file and
// stages it as resolved.
func (s *GitService) SaveConflictResolution(repoPath, filePath, content string) error {
	return s.undoable(repoPath, "Edit conflict resolution: "+filePath, func() error {
		return git.SaveConflictResolution(repoPath, filePath, content)
	})
}

// CompleteMerge finishes the in-progress merge, rebase or cherry-pick once
// every conflict is resolved; it returns the command output.
func (s *GitService) CompleteMerge(repoPath, message string) (string, error) {
	return s.undoableString(repoPath, "Complete merge", func() (string, error) {
		return git.CompleteMerge(repoPath, message)
	})
}

// AbortMerge cancels the in-progress merge, rebase or cherry-pick and returns
// the branch to its state before the operation.
func (s *GitService) AbortMerge(repoPath string) error {
	return s.undoable(repoPath, "Abort merge", func() error {
		return git.AbortMerge(repoPath)
	})
}

// GetRepoConfigFiles returns editable Git configuration files (.gitignore, .gitattributes, etc.) and whether each exists.
func (s *GitService) GetRepoConfigFiles(repoPath string) ([]git.RepoConfigFile, error) {
	return git.GetRepoConfigFiles(repoPath)
}

// ReadRepoConfigFile reads the content of a supported repository configuration file.
func (s *GitService) ReadRepoConfigFile(repoPath, fileName string) (string, error) {
	return git.ReadRepoConfigFile(repoPath, fileName)
}

// WriteRepoConfigFile writes content to a supported repository configuration file.
func (s *GitService) WriteRepoConfigFile(repoPath, fileName, content string) error {
	return s.undoable(repoPath, "Edit "+fileName, func() error {
		return git.WriteRepoConfigFile(repoPath, fileName, content)
	})
}

// QueryRepoSuggestions searches the repository's full file/directory/glob index for query.
func (s *GitService) QueryRepoSuggestions(repoPath, query string) ([]git.PathSuggestion, error) {
	return git.QueryRepoSuggestions(repoPath, query)
}

// GetRepoPathCount returns the total number of indexed paths in repoPath.
func (s *GitService) GetRepoPathCount(repoPath string) (int, error) {
	return git.RepoPathCount(repoPath)
}

// RefreshRepoSuggestions invalidates the cached path index for repoPath and returns the fresh count.
func (s *GitService) RefreshRepoSuggestions(repoPath string) (int, error) {
	git.InvalidateRepoSuggestionsCache(repoPath)
	return git.RepoPathCount(repoPath)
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

// GetLfsGlobalConfig returns the global Git LFS installation and settings.
func (s *GitService) GetLfsGlobalConfig() (git.LfsGlobalConfig, error) {
	return git.GetLfsGlobalConfig()
}

// SaveLfsGlobalConfig updates the global Git LFS settings and install state.
func (s *GitService) SaveLfsGlobalConfig(cfg git.LfsGlobalConfig) error {
	return git.SaveLfsGlobalConfig(cfg)
}

// GetLfsRepoState returns the Git LFS state of the repository at repoPath.
func (s *GitService) GetLfsRepoState(repoPath string) (git.LfsRepoState, error) {
	return git.GetLfsRepoState(repoPath)
}

// LfsInitRepo installs Git LFS hooks in the repository at repoPath.
func (s *GitService) LfsInitRepo(repoPath string, skipSmudge bool) error {
	return git.LfsInitRepo(repoPath, skipSmudge)
}

// LfsTrackPatterns adds LFS tracking patterns to .gitattributes.
func (s *GitService) LfsTrackPatterns(repoPath string, patterns []string) error {
	return s.undoable(repoPath, "Track with Git LFS", func() error {
		return git.LfsTrackPatterns(repoPath, patterns)
	})
}

// LfsUntrackPattern removes an LFS tracking pattern from .gitattributes.
func (s *GitService) LfsUntrackPattern(repoPath, pattern string) error {
	return s.undoable(repoPath, "Untrack LFS pattern", func() error {
		return git.LfsUntrackPattern(repoPath, pattern)
	})
}

// LfsPull downloads LFS objects for the given paths (all when empty).
func (s *GitService) LfsPull(repoPath, remote string, includePaths []string) (string, error) {
	return git.LfsPull(repoPath, remote, includePaths)
}

// LfsPush uploads pending local LFS objects to remote.
func (s *GitService) LfsPush(repoPath, remote string) (string, error) {
	return git.LfsPush(repoPath, remote)
}

// LfsOffloadFiles replaces downloaded LFS files in the working tree with pointers.
func (s *GitService) LfsOffloadFiles(repoPath string, paths []string) error {
	return git.LfsOffloadFiles(repoPath, paths)
}

// LfsPrune removes old and unreferenced local LFS objects.
func (s *GitService) LfsPrune(repoPath string, dryRun bool) (git.LfsPruneResult, error) {
	return git.LfsPrune(repoPath, dryRun)
}

// GetLfsPatternMatches lists repository files matching LFS patterns, for the
// tracking preset previews.
func (s *GitService) GetLfsPatternMatches(repoPath string, patterns []string, limit int) (git.LfsPatternMatches, error) {
	return git.GetLfsPatternMatches(repoPath, patterns, limit)
}

// GetUndoState returns the persisted undo/redo timeline for the checkout at repoPath.
func (s *GitService) GetUndoState(repoPath string) (git.UndoState, error) {
	return git.GetUndoState(repoPath)
}

// SyncUndoBaseline detects Git ref changes made outside GitGummy (for example
// in an external terminal) and turns them into an external undo entry. It is
// called when a repository is opened and when the window regains focus.
func (s *GitService) SyncUndoBaseline(repoPath string) (git.UndoState, error) {
	return git.SyncExternalChanges(repoPath)
}

// Undo restores the repository to the state before the most recent operation.
// When newer unsaved edits would be overwritten it returns NeedsConfirm=true
// with the conflicting paths instead of changing anything.
func (s *GitService) Undo(repoPath string, force bool) (git.UndoResult, error) {
	return git.Undo(repoPath, force)
}

// Redo re-applies the most recently undone operation, with the same dirty-work
// confirmation contract as Undo.
func (s *GitService) Redo(repoPath string, force bool) (git.UndoResult, error) {
	return git.Redo(repoPath, force)
}

// undoable wraps a mutating UI action: capture before, run, capture after, and
// record the operation if anything changed. Failed actions that still mutated
// the repository (for example a conflicted pull) are recorded too.
func (s *GitService) undoable(repoPath, label string, action func() error) error {
	_, err := s.undoableString(repoPath, label, func() (string, error) {
		return "", action()
	})
	return err
}

func (s *GitService) undoableString(repoPath, label string, action func() (string, error)) (string, error) {
	repoPath = strings.TrimSpace(repoPath)
	if repoPath == "" {
		return action()
	}
	s.undoMu.Lock()
	defer s.undoMu.Unlock()
	before, captureErr := git.CaptureCheckpoint(repoPath)
	out, actionErr := action()
	if captureErr == nil {
		if after, err := git.CaptureCheckpoint(repoPath); err == nil {
			_, _ = git.RecordAction(repoPath, git.UndoSourceUI, label, before, after)
		}
	}
	return out, actionErr
}

func undoLabelText(text string) string {
	text = strings.Join(strings.Fields(strings.TrimSpace(text)), " ")
	if len(text) > 72 {
		text = text[:69] + "..."
	}
	if text == "" {
		return "(no message)"
	}
	return text
}

func shortUndoHash(hash string) string {
	hash = strings.TrimSpace(hash)
	if len(hash) > 7 {
		return hash[:7]
	}
	return hash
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
