package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// NotificationItem represents a GitHub notification normalized for the UI.
type NotificationItem struct {
	ID        string `json:"id"`
	Unread    bool   `json:"unread"`
	Reason    string `json:"reason"`
	Kind      string `json:"kind"` // "PullRequest", "Issue", "Release", "Commit", "CheckSuite", etc.
	Title     string `json:"title"`
	Repo      string `json:"repo"` // "owner/repo"
	WebURL    string `json:"webUrl"`
	UpdatedAt int64  `json:"updatedAt"` // unix seconds
}

// ListNotifications fetches recent GitHub notifications (unread and read) for the signed-in account.
// If not signed in, it returns an empty slice and nil error.
func (s *Store) ListNotifications(ctx context.Context, limit int) ([]NotificationItem, error) {
	token := strings.TrimSpace(s.Token())
	if token == "" {
		return []NotificationItem{}, nil
	}
	if limit <= 0 || limit > 50 {
		limit = 30
	}

	path := fmt.Sprintf("/notifications?all=true&per_page=%d", limit)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(s.apiBaseURL, "/")+path, nil)
	if err != nil {
		return nil, err
	}
	setGitHubHeaders(req, token)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch GitHub notifications: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode == http.StatusNotModified {
		return []NotificationItem{}, nil
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, errors.New("GitHub token does not have permission to read notifications")
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("GitHub notifications API returned HTTP %d", resp.StatusCode)
	}

	var raw []struct {
		ID         string `json:"id"`
		Unread     bool   `json:"unread"`
		Reason     string `json:"reason"`
		UpdatedAt  string `json:"updated_at"`
		Repository struct {
			FullName string `json:"full_name"`
			HTMLURL  string `json:"html_url"`
		} `json:"repository"`
		Subject struct {
			Title string `json:"title"`
			URL   string `json:"url"`
			Type  string `json:"type"`
		} `json:"subject"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, errors.New("unexpected GitHub notifications response")
	}

	items := make([]NotificationItem, 0, len(raw))
	for _, n := range raw {
		if n.ID == "" {
			continue
		}
		var ts int64
		if parsed, err := time.Parse(time.RFC3339, n.UpdatedAt); err == nil {
			ts = parsed.Unix()
		}
		items = append(items, NotificationItem{
			ID:        n.ID,
			Unread:    n.Unread,
			Reason:    n.Reason,
			Kind:      n.Subject.Type,
			Title:     n.Subject.Title,
			Repo:      n.Repository.FullName,
			WebURL:    deriveNotificationWebURL(n.Repository.FullName, n.Repository.HTMLURL, n.Subject.Type, n.Subject.URL),
			UpdatedAt: ts,
		})
	}
	return items, nil
}

// MarkNotificationRead marks a single GitHub notification thread as read.
func (s *Store) MarkNotificationRead(ctx context.Context, threadID string) error {
	token := strings.TrimSpace(s.Token())
	if token == "" {
		return nil
	}
	id := strings.TrimSpace(threadID)
	if id == "" {
		return nil
	}

	path := "/notifications/threads/" + url.PathEscape(id)
	req, err := http.NewRequestWithContext(ctx, http.MethodPatch, strings.TrimRight(s.apiBaseURL, "/")+path, nil)
	if err != nil {
		return err
	}
	setGitHubHeaders(req, token)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 16*1024))

	if resp.StatusCode >= 400 {
		return fmt.Errorf("failed to mark notification read (HTTP %d)", resp.StatusCode)
	}
	return nil
}

// MarkAllNotificationsRead marks all GitHub notifications up to now as read.
func (s *Store) MarkAllNotificationsRead(ctx context.Context) error {
	token := strings.TrimSpace(s.Token())
	if token == "" {
		return nil
	}

	payload, _ := json.Marshal(map[string]any{
		"last_read_at": time.Now().UTC().Format(time.RFC3339),
		"read":         true,
	})
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPut,
		strings.TrimRight(s.apiBaseURL, "/")+"/notifications",
		bytes.NewReader(payload),
	)
	if err != nil {
		return err
	}
	setGitHubHeaders(req, token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 16*1024))

	if resp.StatusCode >= 400 {
		return fmt.Errorf("failed to mark notifications read (HTTP %d)", resp.StatusCode)
	}
	return nil
}

func setGitHubHeaders(req *http.Request, token string) {
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "GitGummy-Desktop")
}

// deriveNotificationWebURL converts a GitHub notification's API subject URL into a browser https://github.com/... URL.
func deriveNotificationWebURL(repoFullName, repoHTMLURL, subjectType, subjectAPIURL string) string {
	baseRepoURL := strings.TrimRight(strings.TrimSpace(repoHTMLURL), "/")
	if !strings.HasPrefix(baseRepoURL, "https://github.com/") {
		if strings.TrimSpace(repoFullName) != "" {
			baseRepoURL = "https://github.com/" + strings.Trim(repoFullName, "/")
		} else {
			baseRepoURL = "https://github.com/notifications"
		}
	}

	if apiURL := strings.TrimSpace(subjectAPIURL); apiURL != "" {
		if u, err := url.Parse(apiURL); err == nil {
			// API path looks like: /repos/{owner}/{repo}/{resource}/{id}
			p := strings.TrimPrefix(u.Path, "/")
			if strings.HasPrefix(p, "repos/") {
				parts := strings.Split(strings.TrimPrefix(p, "repos/"), "/")
				if len(parts) >= 4 {
					owner, repo, resource, tail := parts[0], parts[1], parts[2], parts[3]
					repoWeb := fmt.Sprintf("https://github.com/%s/%s", owner, repo)
					switch resource {
					case "pulls":
						return fmt.Sprintf("%s/pull/%s", repoWeb, tail)
					case "issues":
						return fmt.Sprintf("%s/issues/%s", repoWeb, tail)
					case "commits":
						return fmt.Sprintf("%s/commit/%s", repoWeb, tail)
					case "releases":
						return repoWeb + "/releases"
					case "discussions":
						return fmt.Sprintf("%s/discussions/%s", repoWeb, tail)
					}
				}
			}
		}
	}

	switch subjectType {
	case "CheckSuite":
		return baseRepoURL + "/actions"
	case "Release":
		return baseRepoURL + "/releases"
	case "RepositoryInvitation":
		return baseRepoURL + "/invitations"
	case "RepositoryVulnerabilityAlert", "RepositoryDependabotAlertsThread":
		return baseRepoURL + "/security"
	default:
		return baseRepoURL
	}
}
