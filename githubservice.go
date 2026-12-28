package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"gitgummy/internal/git"
	"gitgummy/internal/github"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	eventGitHubAuth            = "github:auth"
	eventReleaseUploadProgress = "release:upload-progress"
	eventReleaseFilesDropped   = "release:files-dropped"
)

// ReleaseFilesDroppedEvent is emitted when OS files are dragged and dropped onto a release dropzone.
type ReleaseFilesDroppedEvent struct {
	Target   string                 `json:"target"`
	Files    []github.LocalFileInfo `json:"files"`
	Warnings []string               `json:"warnings"`
}

// GitHubAuthEvent is emitted when background OAuth Device Flow polling finishes.
type GitHubAuthEvent struct {
	Status github.AccountStatus `json:"status"`
	Error  string               `json:"error"`
}

// GitHubService exposes GitHub OAuth Device Flow, token sign-in, and session management to the UI.
type GitHubService struct {
	store      *github.Store
	mu         sync.Mutex
	pollCancel context.CancelFunc
}

func NewGitHubService(store *github.Store) *GitHubService {
	return &GitHubService{store: store}
}

// GetStatus returns the current signed-in GitHub user (without exposing raw tokens).
func (g *GitHubService) GetStatus() github.AccountStatus {
	if g.store == nil {
		return github.AccountStatus{}
	}
	return g.store.Status()
}

// DismissPrompt marks the first-launch GitHub authorize prompt as seen.
func (g *GitHubService) DismissPrompt() github.AccountStatus {
	if g.store == nil {
		return github.AccountStatus{Prompted: true}
	}
	return g.store.MarkPrompted()
}

// SaveClientID updates the GitHub OAuth App Client ID used for Device Flow.
func (g *GitHubService) SaveClientID(clientID string) github.AccountStatus {
	if g.store == nil {
		return github.AccountStatus{}
	}
	return g.store.SetClientID(clientID)
}

// StartWebAuth starts a code-free OAuth 2.0 loopback + PKCE (S256) authorization in the system browser.
// Returns the opened authorization URL so the UI can re-open it if needed.
func (g *GitHubService) StartWebAuth(clientID string) (string, error) {
	if g.store == nil {
		return "", errors.New("GitHub store not initialized")
	}

	g.CancelDeviceAuth()

	authCtx, cancelAuth := context.WithCancel(context.Background())
	authURL, wait, err := g.store.StartLoopbackWebFlow(authCtx, clientID)
	if err != nil {
		cancelAuth()
		return "", err
	}

	g.mu.Lock()
	g.pollCancel = cancelAuth
	g.mu.Unlock()

	if app := application.Get(); app != nil {
		_ = app.Browser.OpenURL(authURL)
	}

	go func() {
		status, waitErr := wait()
		if errors.Is(waitErr, context.Canceled) {
			return
		}
		ev := GitHubAuthEvent{Status: status}
		if waitErr != nil {
			ev.Status = g.store.Status()
			ev.Error = waitErr.Error()
		}
		if app := application.Get(); app != nil {
			app.Event.Emit(eventGitHubAuth, ev)
		}
	}()

	return authURL, nil
}

// StartDeviceAuth requests a one-time GitHub device code, copies it to the clipboard,
// opens github.com/login/device in the default browser, and polls in the background.
func (g *GitHubService) StartDeviceAuth(clientID string) (github.DeviceCodeChallenge, error) {
	if g.store == nil {
		return github.DeviceCodeChallenge{}, errors.New("GitHub store not initialized")
	}

	g.CancelDeviceAuth()

	reqCtx, cancelReq := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancelReq()

	challenge, err := g.store.RequestDeviceCode(reqCtx, clientID)
	if err != nil {
		return github.DeviceCodeChallenge{}, err
	}

	if app := application.Get(); app != nil {
		app.Clipboard.SetText(challenge.UserCode)
		_ = app.Browser.OpenURL(challenge.VerificationURI)
	}

	pollCtx, cancelPoll := context.WithCancel(context.Background())
	g.mu.Lock()
	g.pollCancel = cancelPoll
	g.mu.Unlock()

	go func() {
		status, pollErr := g.store.PollDeviceToken(pollCtx, clientID, challenge)
		if errors.Is(pollErr, context.Canceled) {
			return
		}
		ev := GitHubAuthEvent{Status: status}
		if pollErr != nil {
			ev.Status = g.store.Status()
			ev.Error = pollErr.Error()
		}
		if app := application.Get(); app != nil {
			app.Event.Emit(eventGitHubAuth, ev)
		}
	}()

	return challenge, nil
}

// CancelDeviceAuth stops any in-flight OAuth Device Flow polling.
func (g *GitHubService) CancelDeviceAuth() {
	g.mu.Lock()
	cancel := g.pollCancel
	g.pollCancel = nil
	g.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// SignInWithToken authenticates using a GitHub Personal Access Token.
func (g *GitHubService) SignInWithToken(token string) (github.AccountStatus, error) {
	if g.store == nil {
		return github.AccountStatus{}, errors.New("GitHub store not initialized")
	}
	g.CancelDeviceAuth()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return g.store.SignInWithToken(ctx, token)
}

// SwitchAccount switches the active GitHub account to login without re-authenticating.
func (g *GitHubService) SwitchAccount(login string) (github.AccountStatus, error) {
	if g.store == nil {
		return github.AccountStatus{}, errors.New("GitHub store not initialized")
	}
	g.CancelDeviceAuth()
	return g.store.SwitchAccount(login)
}

// RemoveAccount removes a single saved GitHub account by login.
// If it was the active account and another saved account exists, GitGummy switches to the remaining account.
func (g *GitHubService) RemoveAccount(login string) github.AccountStatus {
	g.CancelDeviceAuth()
	if g.store == nil {
		return github.AccountStatus{Prompted: true}
	}
	return g.store.RemoveAccount(login)
}

// SignOut removes the currently active GitHub account (or switches to the next saved account if any remain).
func (g *GitHubService) SignOut() github.AccountStatus {
	g.CancelDeviceAuth()
	if g.store == nil {
		return github.AccountStatus{Prompted: true}
	}
	return g.store.SignOut()
}

// SignOutAll removes all saved GitHub accounts.
func (g *GitHubService) SignOutAll() github.AccountStatus {
	g.CancelDeviceAuth()
	if g.store == nil {
		return github.AccountStatus{Prompted: true}
	}
	return g.store.SignOutAll()
}

// OpenGitHubURL opens a github.com URL in the user's system browser.
func (g *GitHubService) OpenGitHubURL(targetURL string) error {
	trimmed := strings.TrimSpace(targetURL)
	if !strings.HasPrefix(trimmed, "https://github.com/") {
		return errors.New("only https://github.com/ URLs are allowed")
	}
	if app := application.Get(); app != nil {
		return app.Browser.OpenURL(trimmed)
	}
	return nil
}

// CopyCode copies the given one-time authorization code to the system clipboard.
func (g *GitHubService) CopyCode(code string) bool {
	if app := application.Get(); app != nil {
		return app.Clipboard.SetText(code)
	}
	return false
}

// ResolveCommitAvatars resolves GitHub profile avatar URLs for commit authors in repoPath
// when the user is signed in to GitHub.
func (g *GitHubService) ResolveCommitAvatars(repoPath string, queries []github.CommitAuthorQuery) map[string]string {
	if g.store == nil || len(queries) == 0 {
		return map[string]string{}
	}
	var remoteURLs []string
	if strings.TrimSpace(repoPath) != "" {
		if remotes, err := git.GetRemotes(repoPath); err == nil {
			for _, r := range remotes {
				if r.Name == "origin" {
					remoteURLs = append([]string{r.URL}, remoteURLs...)
				} else {
					remoteURLs = append(remoteURLs, r.URL)
				}
			}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return g.store.ResolveCommitAvatars(ctx, remoteURLs, queries)
}

// ListNotifications fetches recent GitHub notifications for the signed-in user.
func (g *GitHubService) ListNotifications(limit int) ([]github.NotificationItem, error) {
	if g.store == nil {
		return []github.NotificationItem{}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return g.store.ListNotifications(ctx, limit)
}

// MarkNotificationRead marks a single GitHub notification thread as read.
func (g *GitHubService) MarkNotificationRead(threadID string) error {
	if g.store == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return g.store.MarkNotificationRead(ctx, threadID)
}

// MarkAllNotificationsRead marks all GitHub notifications as read.
func (g *GitHubService) MarkAllNotificationsRead() error {
	if g.store == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return g.store.MarkAllNotificationsRead(ctx)
}

func resolveRepoGitHubOwnerRepo(repoPath string) (string, string, error) {
	if strings.TrimSpace(repoPath) == "" {
		return "", "", errors.New("open a Git repository first")
	}
	remotes, err := git.GetRemotes(repoPath)
	if err != nil || len(remotes) == 0 {
		return "", "", errors.New("this repository has no remotes configured")
	}
	// Prefer origin first, then any other GitHub remote.
	for _, r := range remotes {
		if r.Name == "origin" {
			if owner, repo, ok := github.ParseGitHubRepo(r.URL); ok {
				return owner, repo, nil
			}
		}
	}
	for _, r := range remotes {
		if owner, repo, ok := github.ParseGitHubRepo(r.URL); ok {
			return owner, repo, nil
		}
	}
	return "", "", errors.New("no GitHub remote (github.com/owner/repo) found in this repository")
}

// GetRepoGitHubSlug returns "owner/repo" for repoPath's GitHub remote, or "" if none is configured.
func (g *GitHubService) GetRepoGitHubSlug(repoPath string) string {
	owner, repo, err := resolveRepoGitHubOwnerRepo(repoPath)
	if err != nil {
		return ""
	}
	return owner + "/" + repo
}

// SelectReleaseFiles opens a native multi-file dialog to choose build artifacts (.dmg, .exe, .zip, etc.).
func (g *GitHubService) SelectReleaseFiles() ([]github.LocalFileInfo, error) {
	app := application.Get()
	if app == nil {
		return []github.LocalFileInfo{}, nil
	}
	paths, err := app.Dialog.OpenFile().
		SetTitle("Select Release Build Files (.dmg, .exe, .zip, .AppImage, ...)").
		CanChooseFiles(true).
		CanChooseDirectories(false).
		PromptForMultipleSelection()
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "cancel") {
			return []github.LocalFileInfo{}, nil
		}
		return nil, err
	}
	if len(paths) == 0 {
		return []github.LocalFileInfo{}, nil
	}
	files, warnings := github.InspectLocalFilesWithNotes(paths)
	if len(files) == 0 && len(warnings) > 0 {
		return nil, errors.New(strings.Join(warnings, " "))
	}
	return files, nil
}

// InspectReleaseFiles returns verified file names and sizes for local file paths.
func (g *GitHubService) InspectReleaseFiles(paths []string) []github.LocalFileInfo {
	return github.InspectLocalFiles(paths)
}

// ListReleases lists GitHub Releases and their downloadable build assets for repoPath.
func (g *GitHubService) ListReleases(repoPath string) ([]github.ReleaseItem, error) {
	if g.store == nil {
		return nil, errors.New("GitHub store not initialized")
	}
	owner, repo, err := resolveRepoGitHubOwnerRepo(repoPath)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return g.store.ListReleases(ctx, owner, repo, 30)
}

// GenerateReleaseNotes asks GitHub to auto-generate release title and changelog notes for tagName.
func (g *GitHubService) GenerateReleaseNotes(repoPath, tagName, target string) (github.ReleaseNotesPreview, error) {
	if g.store == nil {
		return github.ReleaseNotesPreview{}, errors.New("GitHub store not initialized")
	}
	owner, repo, err := resolveRepoGitHubOwnerRepo(repoPath)
	if err != nil {
		return github.ReleaseNotesPreview{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return g.store.GenerateReleaseNotes(ctx, owner, repo, tagName, target)
}

// CreateRelease creates a GitHub Release and streams all queued local build files (.dmg, .exe, etc.) with progress events.
func (g *GitHubService) CreateRelease(repoPath string, input github.CreateReleaseInput) (github.ReleaseItem, error) {
	if g.store == nil {
		return github.ReleaseItem{}, errors.New("GitHub store not initialized")
	}
	owner, repo, err := resolveRepoGitHubOwnerRepo(repoPath)
	if err != nil {
		return github.ReleaseItem{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	return g.store.CreateRelease(ctx, owner, repo, input, emitReleaseProgress)
}

// UploadReleaseAssets streams additional local build files (.dmg, .exe, etc.) onto an existing GitHub Release.
func (g *GitHubService) UploadReleaseAssets(repoPath string, releaseID int64, assetPaths []string) (github.ReleaseItem, error) {
	if g.store == nil {
		return github.ReleaseItem{}, errors.New("GitHub store not initialized")
	}
	owner, repo, err := resolveRepoGitHubOwnerRepo(repoPath)
	if err != nil {
		return github.ReleaseItem{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	return g.store.UploadReleaseAssets(ctx, owner, repo, releaseID, assetPaths, emitReleaseProgress)
}

// PublishDraftRelease publishes a draft GitHub Release.
func (g *GitHubService) PublishDraftRelease(repoPath string, releaseID int64) (github.ReleaseItem, error) {
	if g.store == nil {
		return github.ReleaseItem{}, errors.New("GitHub store not initialized")
	}
	owner, repo, err := resolveRepoGitHubOwnerRepo(repoPath)
	if err != nil {
		return github.ReleaseItem{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return g.store.PublishDraftRelease(ctx, owner, repo, releaseID)
}

// DeleteReleaseAsset deletes a single build asset from a GitHub Release.
func (g *GitHubService) DeleteReleaseAsset(repoPath string, assetID int64) error {
	if g.store == nil {
		return errors.New("GitHub store not initialized")
	}
	owner, repo, err := resolveRepoGitHubOwnerRepo(repoPath)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return g.store.DeleteReleaseAsset(ctx, owner, repo, assetID)
}

// DeleteRelease deletes a GitHub Release.
func (g *GitHubService) DeleteRelease(repoPath string, releaseID int64) error {
	if g.store == nil {
		return errors.New("GitHub store not initialized")
	}
	owner, repo, err := resolveRepoGitHubOwnerRepo(repoPath)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return g.store.DeleteRelease(ctx, owner, repo, releaseID)
}

func emitReleaseProgress(p github.ReleaseUploadProgress) {
	if app := application.Get(); app != nil {
		app.Event.Emit(eventReleaseUploadProgress, p)
	}
}
