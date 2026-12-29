package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// DefaultClientID can be set to GitGummy's registered GitHub OAuth App Client ID
// (public identifier; OAuth Device Flow requires no client secret).
// Users or builds can also override via GITGUMMY_GITHUB_CLIENT_ID or in-app setting.
// DefaultClientID is GitGummy's registered GitHub OAuth App Client ID (public identifier).
const DefaultClientID = "Ov23liMaFJQpmPrFKhxV"

// DefaultClientSecret is injected at build time via:
//   -ldflags "-X gitgummy/internal/github.DefaultClientSecret=..."
// Do NOT hardcode a raw secret here in git; put it in the gitignored .env file instead.
var DefaultClientSecret = ""

// DefaultScopes grants repository access, user profile read, and GitHub notifications sync.
const DefaultScopes = "repo read:user notifications"

var (
	ErrMissingClientID = errors.New("GitHub OAuth Client ID is required")
	ErrEmptyToken      = errors.New("GitHub token is required")
	ErrAuthExpired     = errors.New("authorization code expired; please start again")
	ErrAuthDenied      = errors.New("authorization was cancelled on GitHub")
	ErrAccountNotFound = errors.New("GitHub account not found")
)

// SavedAccount is a token-free summary of a stored GitHub account.
type SavedAccount struct {
	Login     string `json:"login"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatarUrl"`
	Active    bool   `json:"active"`
}

// AccountStatus is the safe, token-free authentication state exposed to the frontend.
type AccountStatus struct {
	SignedIn   bool           `json:"signedIn"`
	Login      string         `json:"login"`
	Name       string         `json:"name"`
	AvatarURL  string         `json:"avatarUrl"`
	Accounts   []SavedAccount `json:"accounts"`
	ClientID   string         `json:"clientId"`
	HasWebFlow bool           `json:"hasWebFlow"`
	Prompted   bool           `json:"prompted"`
}

// DeviceCodeChallenge holds the one-time code and verification URL shown to the user.
type DeviceCodeChallenge struct {
	UserCode        string `json:"userCode"`
	VerificationURI string `json:"verificationUri"`
	ExpiresIn       int    `json:"expiresIn"`
	Interval        int    `json:"interval"`
	deviceCode      string
}

type persistedAccount struct {
	Token     string `json:"token"`
	Login     string `json:"login"`
	Name      string `json:"name,omitempty"`
	AvatarURL string `json:"avatarUrl,omitempty"`
}

type persistedState struct {
	// Legacy single-account fields kept for automatic migration on read.
	Token     string `json:"token,omitempty"`
	Login     string `json:"login,omitempty"`
	Name      string `json:"name,omitempty"`
	AvatarURL string `json:"avatarUrl,omitempty"`

	ActiveLogin string             `json:"activeLogin,omitempty"`
	Accounts    []persistedAccount `json:"accounts,omitempty"`
	ClientID    string             `json:"clientId,omitempty"`
	Prompted    bool               `json:"prompted,omitempty"`
}

// Store manages persisted GitHub authentication state and OAuth API calls.
type Store struct {
	mu           sync.Mutex
	path         string
	httpClient   *http.Client
	oauthBaseURL string
	apiBaseURL   string

	avatarMu sync.Mutex
	avatars  *avatarMemoryCache
}

// NewStore creates a GitHub auth store persisted at filePath.
// If filePath is empty, it defaults to <UserConfigDir>/GitGummy/github.json.
func NewStore(filePath string) *Store {
	if filePath == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			dir = os.TempDir()
		}
		filePath = filepath.Join(dir, "GitGummy", "github.json")
	}
	return &Store{
		path:         filePath,
		httpClient:   &http.Client{Timeout: 20 * time.Second},
		oauthBaseURL: "https://github.com",
		apiBaseURL:   "https://api.github.com",
	}
}

// Status returns the current safe account status (without exposing the raw access token).
func (s *Store) Status() AccountStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.readLocked()
	return s.toStatus(st)
}

// Token returns the active account's GitHub OAuth / personal access token for backend API operations.
func (s *Store) Token() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	active, ok := activeAccount(s.readLocked())
	if !ok {
		return ""
	}
	return active.Token
}

// MarkPrompted records that the first-launch GitHub sign-in prompt has been shown.
func (s *Store) MarkPrompted() AccountStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.readLocked()
	st.Prompted = true
	s.writeLocked(st)
	s.resetAvatarCache()
	return s.toStatus(st)
}

// SetClientID saves a custom GitHub OAuth App Client ID.
func (s *Store) SetClientID(clientID string) AccountStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.readLocked()
	st.ClientID = strings.TrimSpace(clientID)
	s.writeLocked(st)
	return s.toStatus(st)
}

// SwitchAccount changes the active GitHub account to login (case-insensitive) without re-authenticating.
func (s *Store) SwitchAccount(login string) (AccountStatus, error) {
	target := strings.TrimSpace(login)
	if target == "" {
		return s.Status(), ErrAccountNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.readLocked()
	for _, acc := range st.Accounts {
		if strings.EqualFold(acc.Login, target) {
			st.ActiveLogin = acc.Login
			st.Prompted = true
			s.writeLocked(st)
			s.resetAvatarCache()
			return s.toStatus(st), nil
		}
	}
	return s.toStatus(st), fmt.Errorf("%w: @%s", ErrAccountNotFound, target)
}

// RemoveAccount removes one stored GitHub account by login.
// If the removed account was active and other accounts remain, the next saved account becomes active.
func (s *Store) RemoveAccount(login string) AccountStatus {
	target := strings.TrimSpace(login)
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.readLocked()
	if target != "" && len(st.Accounts) > 0 {
		kept := make([]persistedAccount, 0, len(st.Accounts))
		for _, acc := range st.Accounts {
			if !strings.EqualFold(acc.Login, target) {
				kept = append(kept, acc)
			}
		}
		st.Accounts = kept
	}
	st = normalizeState(st)
	st.Prompted = true
	s.writeLocked(st)
	s.resetAvatarCache()
	return s.toStatus(st)
}

// SignOut removes the currently active GitHub account (promoting the next saved account if any remain).
func (s *Store) SignOut() AccountStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.readLocked()
	if st.ActiveLogin != "" && len(st.Accounts) > 0 {
		kept := make([]persistedAccount, 0, len(st.Accounts))
		for _, acc := range st.Accounts {
			if !strings.EqualFold(acc.Login, st.ActiveLogin) {
				kept = append(kept, acc)
			}
		}
		st.Accounts = kept
	}
	st = normalizeState(st)
	st.Prompted = true
	s.writeLocked(st)
	s.resetAvatarCache()
	return s.toStatus(st)
}

// SignOutAll removes all saved GitHub accounts while remembering ClientID and Prompted.
func (s *Store) SignOutAll() AccountStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.readLocked()
	st.Accounts = nil
	st.ActiveLogin = ""
	st.Token = ""
	st.Login = ""
	st.Name = ""
	st.AvatarURL = ""
	st.Prompted = true
	s.writeLocked(st)
	s.resetAvatarCache()
	return s.toStatus(st)
}

// ResolveClientID picks explicit > stored > env > DefaultClientID.
func (s *Store) ResolveClientID(explicit string) string {
	if v := strings.TrimSpace(explicit); v != "" {
		return v
	}
	s.mu.Lock()
	stored := strings.TrimSpace(s.readLocked().ClientID)
	s.mu.Unlock()
	if stored != "" {
		return stored
	}
	if env := strings.TrimSpace(os.Getenv("GITGUMMY_GITHUB_CLIENT_ID")); env != "" {
		return env
	}
	return strings.TrimSpace(DefaultClientID)
}

// ResolveClientSecret picks ldflags DefaultClientSecret > env var > local .env file.
func (s *Store) ResolveClientSecret() string {
	if v := DecodeClientSecret(DefaultClientSecret); v != "" {
		return v
	}
	if v := DecodeClientSecret(os.Getenv("GITGUMMY_GITHUB_CLIENT_SECRET")); v != "" {
		return v
	}
	return DecodeClientSecret(ReadDotEnvSecret(".env"))
}

// ReadDotEnvSecret reads GITGUMMY_GITHUB_CLIENT_SECRET from a local .env file if present.
func ReadDotEnvSecret(filePath string) string {
	return readDotEnvValue(filePath, "GITGUMMY_GITHUB_CLIENT_SECRET")
}

func readDotEnvValue(filePath, key string) string {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return ""
	}
	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(k) != key {
			continue
		}
		v = strings.TrimSpace(v)
		v = strings.Trim(v, `"'`)
		return strings.TrimSpace(v)
	}
	return ""
}

// RequestDeviceCode initiates GitHub's OAuth 2.0 Device Authorization Flow (RFC 8628).
func (s *Store) RequestDeviceCode(ctx context.Context, clientID string) (DeviceCodeChallenge, error) {
	cid := s.ResolveClientID(clientID)
	if cid == "" {
		return DeviceCodeChallenge{}, ErrMissingClientID
	}
	s.SetClientID(cid)

	form := url.Values{
		"client_id": {cid},
		"scope":     {DefaultScopes},
	}
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		strings.TrimRight(s.oauthBaseURL, "/")+"/login/device/code",
		strings.NewReader(form.Encode()),
	)
	if err != nil {
		return DeviceCodeChallenge{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return DeviceCodeChallenge{}, fmt.Errorf("failed to contact GitHub: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	var payload struct {
		DeviceCode      string `json:"device_code"`
		UserCode        string `json:"user_code"`
		VerificationURI string `json:"verification_uri"`
		ExpiresIn       int    `json:"expires_in"`
		Interval        int    `json:"interval"`
		Error           string `json:"error"`
		ErrorDesc       string `json:"error_description"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return DeviceCodeChallenge{}, fmt.Errorf("unexpected GitHub response (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode >= 400 || payload.Error != "" || payload.DeviceCode == "" {
		msg := payload.ErrorDesc
		if msg == "" {
			msg = payload.Error
		}
		if msg == "" {
			msg = fmt.Sprintf("GitHub device authorization failed (HTTP %d)", resp.StatusCode)
		}
		return DeviceCodeChallenge{}, errors.New(msg)
	}

	if payload.Interval <= 0 {
		payload.Interval = 5
	}
	if payload.ExpiresIn <= 0 {
		payload.ExpiresIn = 900
	}

	return DeviceCodeChallenge{
		UserCode:        payload.UserCode,
		VerificationURI: payload.VerificationURI,
		ExpiresIn:       payload.ExpiresIn,
		Interval:        payload.Interval,
		deviceCode:      payload.DeviceCode,
	}, nil
}

// PollDeviceToken polls GitHub until the user completes browser authorization, cancels, or the code expires.
func (s *Store) PollDeviceToken(ctx context.Context, clientID string, challenge DeviceCodeChallenge) (AccountStatus, error) {
	cid := s.ResolveClientID(clientID)
	if cid == "" {
		return AccountStatus{}, ErrMissingClientID
	}
	if challenge.deviceCode == "" {
		return AccountStatus{}, errors.New("invalid device challenge")
	}

	interval := time.Duration(challenge.Interval) * time.Second
	if interval < time.Second {
		interval = 5 * time.Second
	}
	deadline := time.Now().Add(time.Duration(challenge.ExpiresIn) * time.Second)

	for {
		if time.Now().After(deadline) {
			return AccountStatus{}, ErrAuthExpired
		}
		select {
		case <-ctx.Done():
			return AccountStatus{}, ctx.Err()
		case <-time.After(interval):
		}

		token, nextInterval, err := s.exchangeDeviceCodeOnce(ctx, cid, challenge.deviceCode, interval)
		if err != nil {
			return AccountStatus{}, err
		}
		if nextInterval > interval {
			interval = nextInterval
		}
		if token != "" {
			return s.SignInWithToken(ctx, token)
		}
	}
}

func (s *Store) exchangeDeviceCodeOnce(
	ctx context.Context,
	clientID, deviceCode string,
	currentInterval time.Duration,
) (string, time.Duration, error) {
	form := url.Values{
		"client_id":   {clientID},
		"device_code": {deviceCode},
		"grant_type":  {"urn:ietf:params:oauth:grant-type:device_code"},
	}
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		strings.TrimRight(s.oauthBaseURL, "/")+"/login/oauth/access_token",
		strings.NewReader(form.Encode()),
	)
	if err != nil {
		return "", currentInterval, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		// Transient network hiccup during polling: keep trying on next tick.
		return "", currentInterval, nil
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	var payload struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
		ErrorDesc   string `json:"error_description"`
		Interval    int    `json:"interval"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", currentInterval, fmt.Errorf("unexpected OAuth token response")
	}

	if payload.AccessToken != "" {
		return payload.AccessToken, currentInterval, nil
	}

	switch payload.Error {
	case "authorization_pending":
		return "", currentInterval, nil
	case "slow_down":
		next := currentInterval + 5*time.Second
		if payload.Interval > 0 {
			if serverSuggested := time.Duration(payload.Interval) * time.Second; serverSuggested > next {
				next = serverSuggested
			}
		}
		return "", next, nil
	case "expired_token":
		return "", currentInterval, ErrAuthExpired
	case "access_denied":
		return "", currentInterval, ErrAuthDenied
	default:
		msg := payload.ErrorDesc
		if msg == "" {
			msg = payload.Error
		}
		if msg == "" {
			msg = "GitHub authorization failed"
		}
		return "", currentInterval, errors.New(msg)
	}
}

// SignInWithToken verifies a GitHub OAuth or Personal Access Token against /user and persists the session.
func (s *Store) SignInWithToken(ctx context.Context, rawToken string) (AccountStatus, error) {
	token := strings.TrimSpace(rawToken)
	if token == "" {
		return AccountStatus{}, ErrEmptyToken
	}

	user, err := s.fetchAuthenticatedUser(ctx, token)
	if err != nil {
		return AccountStatus{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.readLocked()
	entry := persistedAccount{
		Token:     token,
		Login:     user.Login,
		Name:      user.Name,
		AvatarURL: user.AvatarURL,
	}
	replaced := false
	for i, acc := range st.Accounts {
		if strings.EqualFold(acc.Login, user.Login) {
			st.Accounts[i] = entry
			replaced = true
			break
		}
	}
	if !replaced {
		st.Accounts = append(st.Accounts, entry)
	}
	st.ActiveLogin = user.Login
	st.Prompted = true
	st = normalizeState(st)
	s.writeLocked(st)
	s.resetAvatarCache()
	return s.toStatus(st), nil
}

type githubUser struct {
	Login     string `json:"login"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatar_url"`
}

func (s *Store) fetchAuthenticatedUser(ctx context.Context, token string) (githubUser, error) {
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		strings.TrimRight(s.apiBaseURL, "/")+"/user",
		nil,
	)
	if err != nil {
		return githubUser{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "GitGummy-Desktop")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return githubUser{}, fmt.Errorf("failed to verify GitHub account: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode == http.StatusUnauthorized {
		return githubUser{}, errors.New("invalid or expired GitHub token")
	}
	if resp.StatusCode >= 400 {
		return githubUser{}, fmt.Errorf("GitHub API returned HTTP %d", resp.StatusCode)
	}

	var u githubUser
	if err := json.Unmarshal(body, &u); err != nil || u.Login == "" {
		return githubUser{}, errors.New("could not read GitHub user profile")
	}
	return u, nil
}

func normalizeState(st persistedState) persistedState {
	cleaned := make([]persistedAccount, 0, len(st.Accounts)+1)
	seen := make(map[string]struct{}, len(st.Accounts)+1)

	addUnique := func(acc persistedAccount) {
		acc.Token = strings.TrimSpace(acc.Token)
		acc.Login = strings.TrimSpace(acc.Login)
		if acc.Token == "" || acc.Login == "" {
			return
		}
		key := strings.ToLower(acc.Login)
		if _, exists := seen[key]; exists {
			return
		}
		seen[key] = struct{}{}
		cleaned = append(cleaned, acc)
	}

	for _, acc := range st.Accounts {
		addUnique(acc)
	}
	if st.Token != "" && st.Login != "" {
		addUnique(persistedAccount{
			Token:     st.Token,
			Login:     st.Login,
			Name:      st.Name,
			AvatarURL: st.AvatarURL,
		})
		if st.ActiveLogin == "" {
			st.ActiveLogin = st.Login
		}
	}

	st.Token = ""
	st.Login = ""
	st.Name = ""
	st.AvatarURL = ""
	st.Accounts = cleaned

	if len(st.Accounts) == 0 {
		st.ActiveLogin = ""
		return st
	}

	canonicalActive := ""
	for _, acc := range st.Accounts {
		if strings.EqualFold(acc.Login, st.ActiveLogin) {
			canonicalActive = acc.Login
			break
		}
	}
	if canonicalActive == "" {
		canonicalActive = st.Accounts[0].Login
	}
	st.ActiveLogin = canonicalActive
	return st
}

func activeAccount(st persistedState) (persistedAccount, bool) {
	if st.ActiveLogin == "" || len(st.Accounts) == 0 {
		return persistedAccount{}, false
	}
	for _, acc := range st.Accounts {
		if strings.EqualFold(acc.Login, st.ActiveLogin) && acc.Token != "" && acc.Login != "" {
			return acc, true
		}
	}
	return persistedAccount{}, false
}

func (s *Store) toStatus(st persistedState) AccountStatus {
	st = normalizeState(st)
	cid := strings.TrimSpace(st.ClientID)
	if cid == "" {
		cid = strings.TrimSpace(os.Getenv("GITGUMMY_GITHUB_CLIENT_ID"))
	}
	if cid == "" {
		cid = strings.TrimSpace(DefaultClientID)
	}
	active, hasActive := activeAccount(st)
	accounts := make([]SavedAccount, 0, len(st.Accounts))
	for _, acc := range st.Accounts {
		accounts = append(accounts, SavedAccount{
			Login:     acc.Login,
			Name:      acc.Name,
			AvatarURL: acc.AvatarURL,
			Active:    hasActive && strings.EqualFold(acc.Login, active.Login),
		})
	}
	return AccountStatus{
		SignedIn:   hasActive,
		Login:      active.Login,
		Name:       active.Name,
		AvatarURL:  active.AvatarURL,
		Accounts:   accounts,
		ClientID:   cid,
		HasWebFlow: cid != "" && s.ResolveClientSecret() != "",
		Prompted:   st.Prompted,
	}
}

func (s *Store) readLocked() persistedState {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return persistedState{}
	}
	var st persistedState
	if err := json.Unmarshal(data, &st); err != nil {
		return persistedState{}
	}
	return normalizeState(st)
}

func (s *Store) writeLocked(st persistedState) {
	st = normalizeState(st)
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(s.path, data, 0o600)
}
