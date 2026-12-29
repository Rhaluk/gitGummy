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
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ReleaseAsset describes one uploaded binary artifact (.dmg, .exe, .zip, etc.) on a GitHub Release.
type ReleaseAsset struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	Size          int64  `json:"size"`
	DownloadCount int64  `json:"downloadCount"`
	ContentType   string `json:"contentType"`
	DownloadURL   string `json:"downloadUrl"`
	CreatedAt     int64  `json:"createdAt"`
}

// ReleaseItem describes a GitHub Release and its attached build assets.
type ReleaseItem struct {
	ID          int64          `json:"id"`
	TagName     string         `json:"tagName"`
	Target      string         `json:"target"`
	Name        string         `json:"name"`
	Body        string         `json:"body"`
	Draft       bool           `json:"draft"`
	Prerelease  bool           `json:"prerelease"`
	HTMLURL     string         `json:"htmlUrl"`
	UploadURL   string         `json:"uploadUrl"`
	AuthorLogin string         `json:"authorLogin"`
	CreatedAt   int64          `json:"createdAt"`
	PublishedAt int64          `json:"publishedAt"`
	Assets      []ReleaseAsset `json:"assets"`
}

// CreateReleaseInput holds the parameters for creating a GitHub Release and uploading build files.
type CreateReleaseInput struct {
	TagName       string   `json:"tagName"`
	Target        string   `json:"target"`
	Name          string   `json:"name"`
	Body          string   `json:"body"`
	Draft         bool     `json:"draft"`
	Prerelease    bool     `json:"prerelease"`
	GenerateNotes bool     `json:"generateNotes"`
	AssetPaths    []string `json:"assetPaths"`
}

// ReleaseNotesPreview holds auto-generated release title and markdown notes from GitHub.
type ReleaseNotesPreview struct {
	Name string `json:"name"`
	Body string `json:"body"`
}

// LocalFileInfo describes a local build file queued for upload.
type LocalFileInfo struct {
	Path string `json:"path"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// ReleaseUploadProgress reports streaming byte progress while uploading binary build assets.
type ReleaseUploadProgress struct {
	FileName   string `json:"fileName"`
	FileIndex  int    `json:"fileIndex"`
	TotalFiles int    `json:"totalFiles"`
	BytesSent  int64  `json:"bytesSent"`
	TotalBytes int64  `json:"totalBytes"`
	Percent    int    `json:"percent"`
}

// InspectLocalFiles validates local file paths and returns regular non-empty files with their byte sizes.
func InspectLocalFiles(paths []string) []LocalFileInfo {
	files, _ := InspectLocalFilesWithNotes(paths)
	return files
}

// InspectLocalFilesWithNotes validates dropped/picked paths, flags macOS .app folder bundles
// and 0-byte files with actionable messages, and extracts build artifacts if a build folder is dropped.
func InspectLocalFilesWithNotes(paths []string) ([]LocalFileInfo, []string) {
	out := make([]LocalFileInfo, 0, len(paths))
	var warnings []string
	seen := make(map[string]bool, len(paths))

	addRegular := func(p string, info os.FileInfo) {
		if seen[p] {
			return
		}
		if info.Size() == 0 {
			warnings = append(warnings, fmt.Sprintf("%s is empty (0 bytes) and cannot be uploaded.", filepath.Base(p)))
			return
		}
		seen[p] = true
		out = append(out, LocalFileInfo{
			Path: p,
			Name: filepath.Base(p),
			Size: info.Size(),
		})
	}

	for _, raw := range paths {
		cleaned := filepath.Clean(strings.TrimSpace(raw))
		if cleaned == "" || cleaned == "." || seen[cleaned] {
			continue
		}
		info, err := os.Stat(cleaned)
		if err != nil {
			continue
		}
		if info.IsDir() {
			base := filepath.Base(cleaned)
			if strings.HasSuffix(strings.ToLower(base), ".app") {
				warnings = append(warnings, fmt.Sprintf("%s is a macOS .app bundle directory — drop a .dmg or .zip archive instead.", base))
				continue
			}
			// If user dropped a build output directory (e.g. bin/), pick up build packages inside it.
			entries, readErr := os.ReadDir(cleaned)
			if readErr != nil {
				continue
			}
			foundInDir := 0
			for _, ent := range entries {
				if ent.IsDir() || !isLikelyBuildArtifact(ent.Name()) {
					continue
				}
				subPath := filepath.Join(cleaned, ent.Name())
				if subInfo, statErr := os.Stat(subPath); statErr == nil && subInfo.Mode().IsRegular() {
					addRegular(subPath, subInfo)
					foundInDir++
				}
			}
			if foundInDir == 0 {
				warnings = append(warnings, fmt.Sprintf("Folder %s contains no .dmg, .exe, .zip, or installer artifacts.", base))
			}
			continue
		}
		if info.Mode().IsRegular() {
			addRegular(cleaned, info)
		}
	}
	return out, warnings
}

func isLikelyBuildArtifact(name string) bool {
	lower := strings.ToLower(name)
	for _, ext := range []string{".dmg", ".exe", ".msi", ".msix", ".pkg", ".zip", ".tar.gz", ".tgz", ".appimage", ".deb", ".rpm"} {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}

type rawGitHubRelease struct {
	ID              int64  `json:"id"`
	TagName         string `json:"tag_name"`
	TargetCommitish string `json:"target_commitish"`
	Name            string `json:"name"`
	Body            string `json:"body"`
	Draft           bool   `json:"draft"`
	Prerelease      bool   `json:"prerelease"`
	HTMLURL         string `json:"html_url"`
	UploadURL       string `json:"upload_url"`
	CreatedAt       string `json:"created_at"`
	PublishedAt     string `json:"published_at"`
	Author          struct {
		Login string `json:"login"`
	} `json:"author"`
	Assets []struct {
		ID                 int64  `json:"id"`
		Name               string `json:"name"`
		Size               int64  `json:"size"`
		DownloadCount      int64  `json:"download_count"`
		ContentType        string `json:"content_type"`
		BrowserDownloadURL string `json:"browser_download_url"`
		CreatedAt          string `json:"created_at"`
	} `json:"assets"`
}

func mapRawRelease(r rawGitHubRelease) ReleaseItem {
	parseTS := func(s string) int64 {
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			return t.Unix()
		}
		return 0
	}
	assets := make([]ReleaseAsset, 0, len(r.Assets))
	for _, a := range r.Assets {
		assets = append(assets, ReleaseAsset{
			ID:            a.ID,
			Name:          a.Name,
			Size:          a.Size,
			DownloadCount: a.DownloadCount,
			ContentType:   a.ContentType,
			DownloadURL:   a.BrowserDownloadURL,
			CreatedAt:     parseTS(a.CreatedAt),
		})
	}
	name := strings.TrimSpace(r.Name)
	if name == "" {
		name = r.TagName
	}
	return ReleaseItem{
		ID:          r.ID,
		TagName:     r.TagName,
		Target:      r.TargetCommitish,
		Name:        name,
		Body:        r.Body,
		Draft:       r.Draft,
		Prerelease:  r.Prerelease,
		HTMLURL:     r.HTMLURL,
		UploadURL:   cleanUploadBaseURL(r.UploadURL),
		AuthorLogin: r.Author.Login,
		CreatedAt:   parseTS(r.CreatedAt),
		PublishedAt: parseTS(r.PublishedAt),
		Assets:      assets,
	}
}

func cleanUploadBaseURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if idx := strings.IndexByte(trimmed, '{'); idx != -1 {
		return trimmed[:idx]
	}
	return trimmed
}

// ListReleases fetches releases (including drafts when signed in with write access) for owner/repo.
func (s *Store) ListReleases(ctx context.Context, owner, repo string, limit int) ([]ReleaseItem, error) {
	token, err := s.requireToken()
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 50 {
		limit = 30
	}
	path := fmt.Sprintf("/repos/%s/%s/releases?per_page=%d", url.PathEscape(owner), url.PathEscape(repo), limit)
	var raw []rawGitHubRelease
	if err := s.doAPIJSON(ctx, token, http.MethodGet, path, nil, &raw); err != nil {
		return nil, err
	}
	out := make([]ReleaseItem, 0, len(raw))
	for _, r := range raw {
		out = append(out, mapRawRelease(r))
	}
	return out, nil
}

// GenerateReleaseNotes asks GitHub to auto-generate a release title and changelog body for tagName.
func (s *Store) GenerateReleaseNotes(
	ctx context.Context,
	owner, repo, tagName, target string,
) (ReleaseNotesPreview, error) {
	token, err := s.requireToken()
	if err != nil {
		return ReleaseNotesPreview{}, err
	}
	tag := strings.TrimSpace(tagName)
	if tag == "" {
		return ReleaseNotesPreview{}, errors.New("tag name is required to generate release notes")
	}
	payload := map[string]any{"tag_name": tag}
	if t := strings.TrimSpace(target); t != "" {
		payload["target_commitish"] = t
	}
	path := fmt.Sprintf("/repos/%s/%s/releases/generate-notes", url.PathEscape(owner), url.PathEscape(repo))
	var out ReleaseNotesPreview
	if err := s.doAPIJSON(ctx, token, http.MethodPost, path, payload, &out); err != nil {
		return ReleaseNotesPreview{}, err
	}
	return out, nil
}

// CreateRelease creates a new GitHub Release and streams any local build files (.dmg, .exe, etc.) as release assets.
func (s *Store) CreateRelease(
	ctx context.Context,
	owner, repo string,
	input CreateReleaseInput,
	onProgress func(ReleaseUploadProgress),
) (ReleaseItem, error) {
	token, err := s.requireToken()
	if err != nil {
		return ReleaseItem{}, err
	}
	tag := strings.TrimSpace(input.TagName)
	if tag == "" {
		return ReleaseItem{}, errors.New("release tag name is required (e.g. v0.1.0)")
	}
	title := strings.TrimSpace(input.Name)
	if title == "" {
		title = tag
	}

	files := InspectLocalFiles(input.AssetPaths)
	if len(input.AssetPaths) > 0 && len(files) == 0 {
		return ReleaseItem{}, errors.New("none of the selected build files could be read from disk")
	}

	payload := map[string]any{
		"tag_name":               tag,
		"name":                   title,
		"body":                   input.Body,
		"draft":                  input.Draft,
		"prerelease":             input.Prerelease,
		"generate_release_notes": input.GenerateNotes && strings.TrimSpace(input.Body) == "",
	}
	if t := strings.TrimSpace(input.Target); t != "" {
		payload["target_commitish"] = t
	}

	path := fmt.Sprintf("/repos/%s/%s/releases", url.PathEscape(owner), url.PathEscape(repo))
	var created rawGitHubRelease
	if err := s.doAPIJSON(ctx, token, http.MethodPost, path, payload, &created); err != nil {
		return ReleaseItem{}, err
	}
	rel := mapRawRelease(created)

	if len(files) == 0 {
		return rel, nil
	}
	return s.uploadFilesToRelease(ctx, token, owner, repo, rel, files, onProgress)
}

// UploadReleaseAssets uploads additional build files (.dmg, .exe, etc.) to an existing release.
// If an asset with the same filename already exists on that release, the old asset is replaced.
func (s *Store) UploadReleaseAssets(
	ctx context.Context,
	owner, repo string,
	releaseID int64,
	assetPaths []string,
	onProgress func(ReleaseUploadProgress),
) (ReleaseItem, error) {
	token, err := s.requireToken()
	if err != nil {
		return ReleaseItem{}, err
	}
	files := InspectLocalFiles(assetPaths)
	if len(files) == 0 {
		return ReleaseItem{}, errors.New("no valid build files selected to upload")
	}

	rel, err := s.getRelease(ctx, token, owner, repo, releaseID)
	if err != nil {
		return ReleaseItem{}, err
	}

	// Replace existing assets that have the exact same filename so re-dropping a rebuilt .dmg/.exe works cleanly.
	existingByName := make(map[string]int64, len(rel.Assets))
	for _, a := range rel.Assets {
		existingByName[a.Name] = a.ID
	}
	for _, f := range files {
		if oldID, dup := existingByName[f.Name]; dup {
			_ = s.DeleteReleaseAsset(ctx, owner, repo, oldID)
		}
	}

	return s.uploadFilesToRelease(ctx, token, owner, repo, rel, files, onProgress)
}

// PublishDraftRelease flips a draft release to published (`draft: false`).
func (s *Store) PublishDraftRelease(ctx context.Context, owner, repo string, releaseID int64) (ReleaseItem, error) {
	token, err := s.requireToken()
	if err != nil {
		return ReleaseItem{}, err
	}
	path := fmt.Sprintf("/repos/%s/%s/releases/%d", url.PathEscape(owner), url.PathEscape(repo), releaseID)
	var updated rawGitHubRelease
	if err := s.doAPIJSON(ctx, token, http.MethodPatch, path, map[string]any{"draft": false}, &updated); err != nil {
		return ReleaseItem{}, err
	}
	return mapRawRelease(updated), nil
}

// DeleteReleaseAsset deletes a single uploaded asset from a GitHub Release.
func (s *Store) DeleteReleaseAsset(ctx context.Context, owner, repo string, assetID int64) error {
	token, err := s.requireToken()
	if err != nil {
		return err
	}
	path := fmt.Sprintf("/repos/%s/%s/releases/assets/%d", url.PathEscape(owner), url.PathEscape(repo), assetID)
	return s.doAPIJSON(ctx, token, http.MethodDelete, path, nil, nil)
}

// DeleteRelease deletes a GitHub Release (leaving the Git tag intact unless deleted separately).
func (s *Store) DeleteRelease(ctx context.Context, owner, repo string, releaseID int64) error {
	token, err := s.requireToken()
	if err != nil {
		return err
	}
	path := fmt.Sprintf("/repos/%s/%s/releases/%d", url.PathEscape(owner), url.PathEscape(repo), releaseID)
	return s.doAPIJSON(ctx, token, http.MethodDelete, path, nil, nil)
}

func (s *Store) getRelease(ctx context.Context, token, owner, repo string, releaseID int64) (ReleaseItem, error) {
	path := fmt.Sprintf("/repos/%s/%s/releases/%d", url.PathEscape(owner), url.PathEscape(repo), releaseID)
	var raw rawGitHubRelease
	if err := s.doAPIJSON(ctx, token, http.MethodGet, path, nil, &raw); err != nil {
		return ReleaseItem{}, err
	}
	return mapRawRelease(raw), nil
}

func (s *Store) uploadFilesToRelease(
	ctx context.Context,
	token, owner, repo string,
	rel ReleaseItem,
	files []LocalFileInfo,
	onProgress func(ReleaseUploadProgress),
) (ReleaseItem, error) {
	uploadBase := rel.UploadURL
	if uploadBase == "" {
		base := strings.Replace(strings.TrimRight(s.apiBaseURL, "/"), "://api.github.com", "://uploads.github.com", 1)
		uploadBase = fmt.Sprintf("%s/repos/%s/%s/releases/%d/assets", base, url.PathEscape(owner), url.PathEscape(repo), rel.ID)
	}

	// Dedicated long-timeout HTTP client for large binary uploads (.dmg / .exe can be hundreds of MB).
	uploadClient := &http.Client{
		Timeout:   30 * time.Minute,
		Transport: s.httpClient.Transport,
	}

	for idx, f := range files {
		if err := s.uploadSingleAsset(ctx, uploadClient, token, uploadBase, f, idx+1, len(files), onProgress); err != nil {
			return rel, fmt.Errorf("failed uploading %s: %w", f.Name, err)
		}
	}

	// Re-fetch the release so all freshly uploaded assets (with download URLs and IDs) are returned accurately.
	refreshed, err := s.getRelease(ctx, token, owner, repo, rel.ID)
	if err != nil {
		return rel, nil
	}
	return refreshed, nil
}

func (s *Store) uploadSingleAsset(
	ctx context.Context,
	client *http.Client,
	token, uploadBase string,
	file LocalFileInfo,
	fileIndex, totalFiles int,
	onProgress func(ReleaseUploadProgress),
) error {
	if file.Size <= 0 {
		return fmt.Errorf("%s is empty (0 bytes)", file.Name)
	}

	openReader := func() (io.ReadCloser, error) {
		f, err := os.Open(file.Path)
		if err != nil {
			return nil, err
		}
		if onProgress == nil {
			return f, nil
		}
		return &progressReadCloser{
			rc:         f,
			fileName:   file.Name,
			fileIndex:  fileIndex,
			totalFiles: totalFiles,
			totalBytes: file.Size,
			onProgress: onProgress,
		}, nil
	}

	bodyReader, err := openReader()
	if err != nil {
		return err
	}
	defer bodyReader.Close()

	sep := "?"
	if strings.Contains(uploadBase, "?") {
		sep = "&"
	}
	targetURL := uploadBase + sep + "name=" + url.QueryEscape(file.Name)

	if onProgress != nil {
		onProgress(ReleaseUploadProgress{
			FileName:   file.Name,
			FileIndex:  fileIndex,
			TotalFiles: totalFiles,
			BytesSent:  0,
			TotalBytes: file.Size,
			Percent:    0,
		})
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bodyReader)
	if err != nil {
		return err
	}
	req.ContentLength = file.Size
	req.GetBody = openReader
	setGitHubHeaders(req, token)
	req.Header.Set("Content-Type", detectAssetContentType(file.Name))

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return parseGitHubAPIError(resp.StatusCode, respBody)
	}

	if onProgress != nil {
		onProgress(ReleaseUploadProgress{
			FileName:   file.Name,
			FileIndex:  fileIndex,
			TotalFiles: totalFiles,
			BytesSent:  file.Size,
			TotalBytes: file.Size,
			Percent:    100,
		})
	}
	return nil
}

type progressReadCloser struct {
	rc         io.ReadCloser
	fileName   string
	fileIndex  int
	totalFiles int
	totalBytes int64
	sent       int64
	lastEmit   time.Time
	onProgress func(ReleaseUploadProgress)
}

func (p *progressReadCloser) Read(buf []byte) (int, error) {
	n, err := p.rc.Read(buf)
	if n > 0 {
		p.sent += int64(n)
		now := time.Now()
		if now.Sub(p.lastEmit) >= 100*time.Millisecond || p.sent >= p.totalBytes {
			p.lastEmit = now
			pct := 100
			if p.totalBytes > 0 {
				pct = int((p.sent * 100) / p.totalBytes)
				if pct > 100 {
					pct = 100
				}
			}
			p.onProgress(ReleaseUploadProgress{
				FileName:   p.fileName,
				FileIndex:  p.fileIndex,
				TotalFiles: p.totalFiles,
				BytesSent:  p.sent,
				TotalBytes: p.totalBytes,
				Percent:    pct,
			})
		}
	}
	return n, err
}

func (p *progressReadCloser) Close() error {
	return p.rc.Close()
}

func detectAssetContentType(name string) string {
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, ".dmg"):
		return "application/x-apple-diskimage"
	case strings.HasSuffix(lower, ".exe"), strings.HasSuffix(lower, ".msi"):
		return "application/vnd.microsoft.portable-executable"
	case strings.HasSuffix(lower, ".zip"):
		return "application/zip"
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		return "application/gzip"
	case strings.HasSuffix(lower, ".deb"):
		return "application/vnd.debian.binary-package"
	case strings.HasSuffix(lower, ".rpm"):
		return "application/x-rpm"
	case strings.HasSuffix(lower, ".pkg"):
		return "application/octet-stream"
	case strings.HasSuffix(lower, ".txt"), strings.HasSuffix(lower, ".sha256"), strings.HasSuffix(lower, ".sha256sum"):
		return "text/plain; charset=utf-8"
	default:
		return "application/octet-stream"
	}
}

func (s *Store) requireToken() (string, error) {
	tok := strings.TrimSpace(s.Token())
	if tok == "" {
		return "", errors.New("sign in to GitHub first to manage releases")
	}
	return tok, nil
}

func (s *Store) doAPIJSON(ctx context.Context, token, method, apiPath string, reqBody any, dest any) error {
	var reader io.Reader
	if reqBody != nil {
		encoded, err := json.Marshal(reqBody)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(encoded)
	}

	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(s.apiBaseURL, "/")+apiPath, reader)
	if err != nil {
		return err
	}
	setGitHubHeaders(req, token)
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("GitHub API request failed: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return parseGitHubAPIError(resp.StatusCode, body)
	}
	if dest != nil && len(body) > 0 {
		if err := json.Unmarshal(body, dest); err != nil {
			return errors.New("unexpected GitHub API response format")
		}
	}
	return nil
}

func parseGitHubAPIError(statusCode int, body []byte) error {
	var payload struct {
		Message string `json:"message"`
		Errors  []struct {
			Code    string `json:"code"`
			Field   string `json:"field"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(body, &payload); err == nil && payload.Message != "" {
		if len(payload.Errors) > 0 {
			e0 := payload.Errors[0]
			if e0.Code == "already_exists" && e0.Field == "tag_name" {
				return errors.New("a release for this tag already exists on GitHub")
			}
			if e0.Message != "" {
				return fmt.Errorf("%s (%s)", payload.Message, e0.Message)
			}
		}
		return errors.New(payload.Message)
	}
	if statusCode == http.StatusNotFound {
		return errors.New("GitHub repository not found or your account does not have write access to releases")
	}
	if statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden {
		return errors.New("GitHub permission denied (ensure you are signed in with repo access)")
	}
	return fmt.Errorf("GitHub API returned HTTP %d", statusCode)
}
