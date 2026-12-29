package github

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	avatarThumbSize   = 48
	negativeAvatarTTL = 10 * time.Minute
	repoWarmTTL       = 15 * time.Minute
	maxLookupBatch    = 24
	lookupConcurrency = 4
)

// CommitAuthorQuery identifies one unique commit author in a repository.
type CommitAuthorQuery struct {
	Key        string `json:"key"`
	Name       string `json:"name"`
	Email      string `json:"email"`
	SampleHash string `json:"sampleHash"`
}

type avatarCacheEntry struct {
	url       string
	expiresAt time.Time // zero means never expires (positive hit)
}

func (e avatarCacheEntry) valid(now time.Time) bool {
	return e.expiresAt.IsZero() || now.Before(e.expiresAt)
}

type avatarMemoryCache struct {
	byKey      map[string]avatarCacheEntry
	byEmail    map[string]avatarCacheEntry
	byLogin    map[string]avatarCacheEntry
	byRepoName map[string]string
	warmedRepo map[string]time.Time
}

func newAvatarMemoryCache() *avatarMemoryCache {
	return &avatarMemoryCache{
		byKey:      make(map[string]avatarCacheEntry),
		byEmail:    make(map[string]avatarCacheEntry),
		byLogin:    make(map[string]avatarCacheEntry),
		byRepoName: make(map[string]string),
		warmedRepo: make(map[string]time.Time),
	}
}

func (s *Store) resetAvatarCache() {
	s.avatarMu.Lock()
	s.avatars = newAvatarMemoryCache()
	s.avatarMu.Unlock()
}

func (s *Store) ensureAvatarCacheLocked() *avatarMemoryCache {
	if s.avatars == nil {
		s.avatars = newAvatarMemoryCache()
	}
	return s.avatars
}

// ParseGitHubRepo extracts (owner, repo) from an HTTPS or SSH GitHub remote URL.
func ParseGitHubRepo(remoteURL string) (string, string, bool) {
	raw := strings.TrimSpace(remoteURL)
	if raw == "" {
		return "", "", false
	}

	var pathPart string
	switch {
	case strings.HasPrefix(raw, "git@github.com:"):
		pathPart = strings.TrimPrefix(raw, "git@github.com:")
	case strings.Contains(raw, "://"):
		u, err := url.Parse(raw)
		if err != nil || !strings.EqualFold(u.Hostname(), "github.com") {
			return "", "", false
		}
		pathPart = strings.TrimPrefix(u.Path, "/")
	default:
		return "", "", false
	}

	pathPart = strings.Trim(pathPart, "/")
	pathPart = strings.TrimSuffix(pathPart, ".git")
	owner, repo, ok := strings.Cut(pathPart, "/")
	if !ok || owner == "" || repo == "" || strings.Contains(repo, "/") {
		return "", "", false
	}
	return owner, repo, true
}

func pickPrimaryGitHubRepo(remoteURLs []string) (string, string, bool) {
	for _, u := range remoteURLs {
		if owner, repo, ok := ParseGitHubRepo(u); ok {
			return owner, repo, true
		}
	}
	return "", "", false
}

// ResolveCommitAvatars resolves GitHub profile avatar URLs for commit authors.
// Returns an empty map immediately if the user is not signed in to GitHub.
func (s *Store) ResolveCommitAvatars(
	ctx context.Context,
	remoteURLs []string,
	queries []CommitAuthorQuery,
) map[string]string {
	if len(queries) == 0 {
		return map[string]string{}
	}

	s.mu.Lock()
	st := s.readLocked()
	s.mu.Unlock()

	active, hasActive := activeAccount(st)
	if !hasActive {
		return map[string]string{}
	}
	token := strings.TrimSpace(active.Token)
	if token == "" {
		return map[string]string{}
	}

	owner, repo, hasRepo := pickPrimaryGitHubRepo(remoteURLs)
	repoSlug := ""
	if hasRepo {
		repoSlug = strings.ToLower(owner + "/" + repo)
		s.warmRepoAvatars(ctx, token, owner, repo, repoSlug)
	}

	out := make(map[string]string, len(queries))
	var pending []CommitAuthorQuery
	seenPending := make(map[string]bool)

	now := time.Now()
	s.avatarMu.Lock()
	cache := s.ensureAvatarCacheLocked()

	for _, q := range queries {
		key := strings.TrimSpace(q.Key)
		if key == "" {
			continue
		}
		if entry, ok := cache.byKey[key]; ok && entry.valid(now) {
			out[key] = entry.url
			continue
		}

		name := strings.TrimSpace(q.Name)
		nameLower := strings.ToLower(name)
		emailLower := strings.ToLower(strings.TrimSpace(q.Email))

		if nr := parseNoReplyAvatar(emailLower); nr != "" {
			cache.byKey[key] = avatarCacheEntry{url: nr}
			cache.byEmail[emailLower] = avatarCacheEntry{url: nr}
			out[key] = nr
			continue
		}

		if emailLower != "" {
			if entry, ok := cache.byEmail[emailLower]; ok && entry.valid(now) && entry.url != "" {
				cache.byKey[key] = avatarCacheEntry{url: entry.url}
				out[key] = entry.url
				continue
			}
		}

		if repoSlug != "" && nameLower != "" {
			if avatar := cache.byRepoName[repoSlug+"|"+nameLower]; avatar != "" {
				cache.byKey[key] = avatarCacheEntry{url: avatar}
				out[key] = avatar
				continue
			}
		}

		if name != "" {
			matchedAvatar := ""
			for _, acc := range append([]persistedAccount{active}, st.Accounts...) {
				if acc.AvatarURL != "" && (strings.EqualFold(name, acc.Login) || (acc.Name != "" && strings.EqualFold(name, acc.Name))) {
					matchedAvatar = acc.AvatarURL
					break
				}
			}
			if matchedAvatar != "" {
				sized := withAvatarSize(matchedAvatar, avatarThumbSize)
				cache.byKey[key] = avatarCacheEntry{url: sized}
				if emailLower != "" {
					cache.byEmail[emailLower] = avatarCacheEntry{url: sized}
				}
				out[key] = sized
				continue
			}
		}

		if nameLower != "" {
			if entry, ok := cache.byLogin[nameLower]; ok && entry.valid(now) && entry.url != "" {
				cache.byKey[key] = avatarCacheEntry{url: entry.url}
				out[key] = entry.url
				continue
			}
		}

		if seenPending[key] || len(pending) >= maxLookupBatch {
			continue
		}
		seenPending[key] = true
		pending = append(pending, CommitAuthorQuery{
			Key:        key,
			Name:       name,
			Email:      emailLower,
			SampleHash: strings.TrimSpace(q.SampleHash),
		})
	}
	s.avatarMu.Unlock()

	if len(pending) == 0 {
		return out
	}

	type resolvedItem struct {
		q     CommitAuthorQuery
		url   string
		login string
	}
	results := make([]resolvedItem, len(pending))
	sem := make(chan struct{}, lookupConcurrency)
	var wg sync.WaitGroup

	for i, q := range pending {
		wg.Add(1)
		go func(idx int, query CommitAuthorQuery) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			avatarURL, login := s.lookupSingleAuthorAvatar(ctx, token, owner, repo, query)
			results[idx] = resolvedItem{q: query, url: avatarURL, login: login}
		}(i, q)
	}
	wg.Wait()

	exp := time.Now().Add(negativeAvatarTTL)
	s.avatarMu.Lock()
	cache = s.ensureAvatarCacheLocked()
	for _, r := range results {
		if r.url != "" {
			sized := withAvatarSize(r.url, avatarThumbSize)
			cache.byKey[r.q.Key] = avatarCacheEntry{url: sized}
			if r.q.Email != "" {
				cache.byEmail[r.q.Email] = avatarCacheEntry{url: sized}
			}
			if r.login != "" {
				cache.byLogin[strings.ToLower(r.login)] = avatarCacheEntry{url: sized}
			}
			if repoSlug != "" && r.q.Name != "" {
				cache.byRepoName[repoSlug+"|"+strings.ToLower(r.q.Name)] = sized
			}
			out[r.q.Key] = sized
		} else if ctx.Err() == nil {
			cache.byKey[r.q.Key] = avatarCacheEntry{url: "", expiresAt: exp}
			out[r.q.Key] = ""
		}
	}
	s.avatarMu.Unlock()

	return out
}

func (s *Store) warmRepoAvatars(ctx context.Context, token, owner, repo, repoSlug string) {
	now := time.Now()
	s.avatarMu.Lock()
	cache := s.ensureAvatarCacheLocked()
	if until, ok := cache.warmedRepo[repoSlug]; ok && now.Before(until) {
		s.avatarMu.Unlock()
		return
	}
	cache.warmedRepo[repoSlug] = now.Add(repoWarmTTL)
	s.avatarMu.Unlock()

	warmCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	type commitEntry struct {
		Commit struct {
			Author struct {
				Name  string `json:"name"`
				Email string `json:"email"`
			} `json:"author"`
		} `json:"commit"`
		Author struct {
			Login     string `json:"login"`
			AvatarURL string `json:"avatar_url"`
		} `json:"author"`
	}
	type contributorEntry struct {
		Login     string `json:"login"`
		AvatarURL string `json:"avatar_url"`
	}

	var (
		commitsList []commitEntry
		contribs    []contributorEntry
		wg          sync.WaitGroup
	)

	wg.Add(2)
	go func() {
		defer wg.Done()
		path := fmt.Sprintf("/repos/%s/%s/commits?per_page=100", url.PathEscape(owner), url.PathEscape(repo))
		_ = s.githubGetJSON(warmCtx, token, path, &commitsList)
	}()
	go func() {
		defer wg.Done()
		path := fmt.Sprintf("/repos/%s/%s/contributors?per_page=100", url.PathEscape(owner), url.PathEscape(repo))
		_ = s.githubGetJSON(warmCtx, token, path, &contribs)
	}()
	wg.Wait()

	s.avatarMu.Lock()
	defer s.avatarMu.Unlock()
	cache = s.ensureAvatarCacheLocked()

	for _, c := range contribs {
		if c.Login == "" || c.AvatarURL == "" {
			continue
		}
		sized := withAvatarSize(c.AvatarURL, avatarThumbSize)
		ll := strings.ToLower(c.Login)
		cache.byLogin[ll] = avatarCacheEntry{url: sized}
		cache.byRepoName[repoSlug+"|"+ll] = sized
	}

	for _, item := range commitsList {
		if item.Author.AvatarURL == "" {
			continue
		}
		sized := withAvatarSize(item.Author.AvatarURL, avatarThumbSize)
		if item.Author.Login != "" {
			ll := strings.ToLower(item.Author.Login)
			cache.byLogin[ll] = avatarCacheEntry{url: sized}
			cache.byRepoName[repoSlug+"|"+ll] = sized
		}
		if em := strings.ToLower(strings.TrimSpace(item.Commit.Author.Email)); em != "" {
			cache.byEmail[em] = avatarCacheEntry{url: sized}
		}
		if nm := strings.ToLower(strings.TrimSpace(item.Commit.Author.Name)); nm != "" {
			cache.byRepoName[repoSlug+"|"+nm] = sized
		}
	}
}

func (s *Store) lookupSingleAuthorAvatar(
	ctx context.Context,
	token, owner, repo string,
	q CommitAuthorQuery,
) (string, string) {
	// 1. If the repository is hosted on GitHub and we have a sample commit SHA, ask the repo commits endpoint.
	if owner != "" && repo != "" && isCommitSHA(q.SampleHash) {
		var payload struct {
			Author struct {
				Login     string `json:"login"`
				AvatarURL string `json:"avatar_url"`
			} `json:"author"`
		}
		path := fmt.Sprintf(
			"/repos/%s/%s/commits/%s",
			url.PathEscape(owner),
			url.PathEscape(repo),
			url.PathEscape(q.SampleHash),
		)
		if err := s.githubGetJSON(ctx, token, path, &payload); err == nil && payload.Author.AvatarURL != "" {
			return payload.Author.AvatarURL, payload.Author.Login
		}
	}

	// 2. Search by author email across GitHub commits and public user profiles.
	if isSearchableEmail(q.Email) {
		var commitSearch struct {
			Items []struct {
				Author struct {
					Login     string `json:"login"`
					AvatarURL string `json:"avatar_url"`
				} `json:"author"`
			} `json:"items"`
		}
		cPath := "/search/commits?per_page=1&q=" + url.QueryEscape("author-email:"+q.Email)
		if err := s.githubGetJSON(ctx, token, cPath, &commitSearch); err == nil &&
			len(commitSearch.Items) > 0 &&
			commitSearch.Items[0].Author.AvatarURL != "" {
			return commitSearch.Items[0].Author.AvatarURL, commitSearch.Items[0].Author.Login
		}

		var userSearch struct {
			Items []struct {
				Login     string `json:"login"`
				AvatarURL string `json:"avatar_url"`
			} `json:"items"`
		}
		uPath := "/search/users?per_page=1&q=" + url.QueryEscape(q.Email+" in:email")
		if err := s.githubGetJSON(ctx, token, uPath, &userSearch); err == nil &&
			len(userSearch.Items) > 0 &&
			userSearch.Items[0].AvatarURL != "" {
			return userSearch.Items[0].AvatarURL, userSearch.Items[0].Login
		}
	}

	// 3. Fallback when email is missing/non-searchable and author name itself is a valid GitHub handle.
	if !isSearchableEmail(q.Email) && isValidGitHubUsername(q.Name) {
		var user struct {
			Login     string `json:"login"`
			AvatarURL string `json:"avatar_url"`
		}
		if err := s.githubGetJSON(ctx, token, "/users/"+url.PathEscape(q.Name), &user); err == nil && user.AvatarURL != "" {
			return user.AvatarURL, user.Login
		}
	}

	return "", ""
}

func (s *Store) githubGetJSON(ctx context.Context, token, apiPath string, dest any) error {
	reqURL := strings.TrimRight(s.apiBaseURL, "/") + apiPath
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "GitGummy-Desktop")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return json.Unmarshal(body, dest)
}

func parseNoReplyAvatar(emailLower string) string {
	const suffix = "@users.noreply.github.com"
	if !strings.HasSuffix(emailLower, suffix) {
		return ""
	}
	local := strings.TrimSuffix(emailLower, suffix)
	if local == "" {
		return ""
	}
	if idPart, userPart, hasPlus := strings.Cut(local, "+"); hasPlus {
		if isDigits(idPart) {
			return fmt.Sprintf("https://avatars.githubusercontent.com/u/%s?s=%d&v=4", idPart, avatarThumbSize)
		}
		if isValidGitHubUsername(userPart) {
			return fmt.Sprintf("https://avatars.githubusercontent.com/%s?s=%d", userPart, avatarThumbSize)
		}
		return ""
	}
	if isValidGitHubUsername(local) {
		return fmt.Sprintf("https://avatars.githubusercontent.com/%s?s=%d", local, avatarThumbSize)
	}
	return ""
}

func withAvatarSize(rawURL string, size int) string {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return trimmed
	}
	q := u.Query()
	q.Set("s", strconv.Itoa(size))
	u.RawQuery = q.Encode()
	return u.String()
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func isCommitSHA(s string) bool {
	if len(s) < 7 || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func isSearchableEmail(emailLower string) bool {
	at := strings.IndexByte(emailLower, '@')
	if at <= 0 || at == len(emailLower)-1 {
		return false
	}
	domain := emailLower[at+1:]
	if !strings.Contains(domain, ".") {
		return false
	}
	switch {
	case domain == "example.com",
		domain == "example.org",
		domain == "example.net",
		domain == "localhost",
		strings.HasSuffix(domain, ".local"),
		strings.HasSuffix(domain, ".invalid"),
		strings.HasSuffix(domain, ".internal"):
		return false
	}
	return true
}

func isValidGitHubUsername(s string) bool {
	if len(s) == 0 || len(s) > 39 {
		return false
	}
	if s[0] == '-' || s[len(s)-1] == '-' || strings.Contains(s, "--") {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-') {
			return false
		}
	}
	return true
}
