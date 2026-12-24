package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"gitgummy/internal/github"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const eventGitHubAuth = "github:auth"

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

// SignOut removes the stored GitHub token and profile.
func (g *GitHubService) SignOut() github.AccountStatus {
	g.CancelDeviceAuth()
	if g.store == nil {
		return github.AccountStatus{Prompted: true}
	}
	return g.store.SignOut()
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
