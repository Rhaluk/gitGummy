package git

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// LfsGlobalConfig describes the global Git LFS installation and user settings.
type LfsGlobalConfig struct {
	Installed           bool   `json:"installed"`
	Version             string `json:"version"`
	SkipSmudge          bool   `json:"skipSmudge"`
	ConcurrentTransfers int    `json:"concurrentTransfers"`
	PruneOffsetDays     int    `json:"pruneOffsetDays"`
}

// LfsTrackedFile is one file tracked by Git LFS in the current HEAD tree.
type LfsTrackedFile struct {
	Path       string `json:"path"`
	OID        string `json:"oid"`
	Size       int64  `json:"size"`
	Downloaded bool   `json:"downloaded"`
}

// LfsLargeUntrackedFile is a changed or new working-tree file that is large
// enough to be a problem and is not routed through Git LFS.
type LfsLargeUntrackedFile struct {
	Path      string `json:"path"`
	Size      int64  `json:"size"`
	Extension string `json:"extension"`
}

// LfsPatternMatch is one working-tree file covered by an LFS tracking pattern.
type LfsPatternMatch struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
	// Tracked reports whether the file is already stored as an LFS object at HEAD.
	Tracked bool `json:"tracked"`
}

// LfsPatternMatches describes the tracked and unignored working-tree files
// covered by a set of patterns; the UI uses it to show what a tracking preset
// (3D assets, game engines, ...) actually contains in this repository.
type LfsPatternMatches struct {
	Patterns   []string          `json:"patterns"`
	Files      []LfsPatternMatch `json:"files"`
	TotalFiles int               `json:"totalFiles"`
	TotalBytes int64             `json:"totalBytes"`
}

// LfsRepoState is a snapshot of the Git LFS state of one repository.
type LfsRepoState struct {
	Installed        bool                    `json:"installed"`
	Version          string                  `json:"version"`
	HooksInitialized bool                    `json:"hooksInitialized"`
	RepoSkipSmudge   bool                    `json:"repoSkipSmudge"`
	Patterns         []string                `json:"patterns"`
	Files            []LfsTrackedFile        `json:"files"`
	CacheBytes       int64                   `json:"cacheBytes"`
	CacheObjectCount int                     `json:"cacheObjectCount"`
	LargeUntracked   []LfsLargeUntrackedFile `json:"largeUntracked"`
}

// LfsPruneResult reports what `git lfs prune` said.
type LfsPruneResult struct {
	DryRun  bool   `json:"dryRun"`
	Summary string `json:"summary"`
}

const (
	lfsPointerVersion     = "version https://git-lfs.github.com/spec/v1"
	lfsMaxPointerSize     = 1024
	lfsLargeFileThreshold = 50 * 1024 * 1024 // 50 MiB

	defaultLfsConcurrentTransfers = 8
	defaultLfsPruneOffsetDays     = 3
	minLfsConcurrentTransfers     = 1
	maxLfsConcurrentTransfers     = 16
	minLfsPruneOffsetDays         = 0
	maxLfsPruneOffsetDays         = 30

	defaultLfsPatternMatchLimit = 200
	maxLfsPatternMatchLimit     = 1000
)

var errGitLfsNotInstalled = errors.New("git-lfs is not installed; install it with `brew install git-lfs` or from https://git-lfs.com")

var lfsLegacyLineRE = regexp.MustCompile(`^([0-9a-fA-F]+)\s+([*-])\s+(.+?)\s+\(([^()]+)\)$`)

// Git LFS identification -----------------------------------------------------

func gitLfsOnPath() bool {
	_, err := exec.LookPath("git-lfs")
	return err == nil
}

func lfsVersionOutput(name string, args ...string) string {
	out, err := exec.Command(name, args...).Output()
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(string(out))
	if i := strings.IndexAny(line, "\r\n"); i >= 0 {
		line = strings.TrimSpace(line[:i])
	}
	return line
}

// runGitCommand runs git (optionally with -C dir) and returns the trimmed
// combined stdout/stderr, mirroring runGit's error style.
func runGitCommand(dir string, args ...string) (string, error) {
	var cmdArgs []string
	if dir != "" {
		cmdArgs = append(cmdArgs, "-C", dir)
	}
	cmdArgs = append(cmdArgs, args...)
	cmd := exec.Command("git", cmdArgs...)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	output := strings.TrimSpace(buf.String())
	if err != nil {
		if output != "" {
			return output, fmt.Errorf("%s", output)
		}
		return "", fmt.Errorf("git %s failed: %w", strings.Join(args, " "), err)
	}
	return output, nil
}

// detectGitLfs reports whether git-lfs is installed and returns the first line
// of `git lfs version` (e.g. "git-lfs/3.8.1 (GitHub; darwin arm64; ...)").
func detectGitLfs() (bool, string) {
	if !gitLfsOnPath() {
		return false, ""
	}
	version := lfsVersionOutput("git", "lfs", "version")
	if version == "" {
		// `git lfs` resolves git-lfs relative to git's exec path; fall back to
		// the binary found on PATH so a non-standard exec path still works.
		if binary, err := exec.LookPath("git-lfs"); err == nil {
			version = lfsVersionOutput(binary, "version")
		}
	}
	if version == "" {
		return false, ""
	}
	return true, version
}

func lfsGlobalConfigGet(key string) string {
	out, err := exec.Command("git", "config", "--global", "--get", key).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func lfsGlobalConfigSet(key, value string) error {
	cmd := exec.Command("git", "config", "--global", key, value)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return fmt.Errorf("git config --global %s failed: %s", key, msg)
		}
		return fmt.Errorf("git config --global %s failed: %w", key, err)
	}
	return nil
}

func parseLfsConfigInt(value string) (int, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, false
	}
	n, err := strconv.Atoi(value)
	if err != nil {
		return 0, false
	}
	return n, true
}

// GetLfsGlobalConfig returns the global Git LFS installation status and user
// preferences. Missing or invalid preference values fall back to defaults
// (8 concurrent transfers, 3 prune offset days). When git-lfs is not installed
// it returns Installed=false with defaults and a nil error so the UI can show
// install instructions.
func GetLfsGlobalConfig() (LfsGlobalConfig, error) {
	cfg := LfsGlobalConfig{
		ConcurrentTransfers: defaultLfsConcurrentTransfers,
		PruneOffsetDays:     defaultLfsPruneOffsetDays,
	}
	installed, version := detectGitLfs()
	cfg.Installed = installed
	cfg.Version = version
	if !installed {
		return cfg, nil
	}

	cfg.SkipSmudge = strings.Contains(lfsGlobalConfigGet("filter.lfs.smudge"), "--skip")
	if n, ok := parseLfsConfigInt(lfsGlobalConfigGet("lfs.concurrenttransfers")); ok && n >= minLfsConcurrentTransfers && n <= maxLfsConcurrentTransfers {
		cfg.ConcurrentTransfers = n
	}
	if n, ok := parseLfsConfigInt(lfsGlobalConfigGet("lfs.pruneoffsetdays")); ok && n >= minLfsPruneOffsetDays && n <= maxLfsPruneOffsetDays {
		cfg.PruneOffsetDays = n
	}
	return cfg, nil
}

// SaveLfsGlobalConfig persists global Git LFS preferences. It installs the
// global LFS filters (with or without skip-smudge) and stores the concurrent
// transfer and prune retention settings in the global Git config. Repository
// hooks are never touched here; use LfsInitRepo for that.
func SaveLfsGlobalConfig(cfg LfsGlobalConfig) error {
	if cfg.ConcurrentTransfers < 0 || cfg.ConcurrentTransfers > maxLfsConcurrentTransfers {
		return fmt.Errorf("concurrent LFS transfers must be between %d and %d (got %d)", minLfsConcurrentTransfers, maxLfsConcurrentTransfers, cfg.ConcurrentTransfers)
	}
	if cfg.PruneOffsetDays < minLfsPruneOffsetDays || cfg.PruneOffsetDays > maxLfsPruneOffsetDays {
		return fmt.Errorf("LFS prune retention days must be between %d and %d (got %d)", minLfsPruneOffsetDays, maxLfsPruneOffsetDays, cfg.PruneOffsetDays)
	}
	if !gitLfsOnPath() {
		return errGitLfsNotInstalled
	}

	// --skip-repo keeps this strictly global: even when the process happens to
	// run inside a repository, no hooks are written there. git-lfs detects its
	// own --skip-smudge filters and switches back to normal smudging when the
	// flag is omitted.
	args := []string{"lfs", "install", "--skip-repo"}
	if cfg.SkipSmudge {
		args = append(args, "--skip-smudge")
	}
	if _, err := runGitCommand("", args...); err != nil {
		return err
	}
	if cfg.ConcurrentTransfers > 0 {
		if err := lfsGlobalConfigSet("lfs.concurrenttransfers", strconv.Itoa(cfg.ConcurrentTransfers)); err != nil {
			return err
		}
	}
	// A zero offset is meaningful (prune everything that is safe to prune
	// immediately), so it is always written when in range.
	if err := lfsGlobalConfigSet("lfs.pruneoffsetdays", strconv.Itoa(cfg.PruneOffsetDays)); err != nil {
		return err
	}
	return nil
}

// Repository state -----------------------------------------------------------

func gitConfigValue(root, scope, key string) string {
	args := []string{"config"}
	if scope != "" {
		args = append(args, scope)
	}
	args = append(args, "--get", key)
	out, err := runGit(root, args...)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// lfsCommonGitDir resolves the shared git directory of the repository (and of
// any linked worktree) so LFS hooks and objects are found where git-lfs keeps
// them.
func lfsCommonGitDir(root string) (string, error) {
	out, err := runGit(root, "rev-parse", "--git-common-dir")
	if err != nil {
		return "", repoErr(root, err)
	}
	dir := strings.TrimSpace(out)
	if dir == "" {
		return "", fmt.Errorf("cannot resolve git common directory for %s", root)
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(root, dir)
	}
	return filepath.Clean(dir), nil
}

func lfsHooksInitialized(root string) bool {
	hookPath, err := runGit(root, "rev-parse", "--git-path", "hooks/pre-push")
	if err != nil {
		return false
	}
	hookPath = strings.TrimSpace(hookPath)
	if hookPath == "" {
		return false
	}
	if !filepath.IsAbs(hookPath) {
		hookPath = filepath.Join(root, hookPath)
	}
	info, err := os.Stat(hookPath)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return false
	}
	// A pre-push hook only counts when it actually runs git-lfs. Husky,
	// pre-commit, or other hook managers leave a non-empty script that must not
	// be mistaken for an initialized LFS repository.
	data, readErr := os.ReadFile(hookPath)
	if readErr != nil || !hookInvokesLfs(data) {
		return false
	}
	// A local filter config is what `git lfs install --local` writes; fall back
	// to the effective config which also covers a global `git lfs install`.
	if strings.Contains(gitConfigValue(root, "--local", "filter.lfs.clean"), "git-lfs") {
		return true
	}
	return strings.Contains(gitConfigValue(root, "", "filter.lfs.clean"), "git-lfs")
}

// hookInvokesLfs reports whether a hook script runs git-lfs, either through the
// `git lfs` subcommand or the `git-lfs` binary.
func hookInvokesLfs(data []byte) bool {
	content := string(data)
	return strings.Contains(content, "git-lfs") || strings.Contains(content, "git lfs")
}

// readLfsPatterns parses the repository root .gitattributes and returns the
// patterns whose attributes include `filter=lfs`, in file order.
func readLfsPatterns(attributesPath string) ([]string, error) {
	patterns := []string{}
	data, err := os.ReadFile(attributesPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return patterns, nil
		}
		return patterns, fmt.Errorf("cannot read .gitattributes: %w", err)
	}
	seen := make(map[string]bool)
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		pattern, rest, ok := splitGitAttributesPattern(line)
		if !ok || pattern == "" {
			continue
		}
		if !hasFilterLfsAttribute(rest) {
			continue
		}
		if !seen[pattern] {
			seen[pattern] = true
			patterns = append(patterns, pattern)
		}
	}
	return patterns, nil
}

// splitGitAttributesPattern splits the leading path pattern from the attribute
// list, undoing git's C-style quoting for patterns that contain whitespace or
// other special characters.
func splitGitAttributesPattern(line string) (pattern, rest string, ok bool) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", "", false
	}
	if line[0] != '"' {
		if i := strings.IndexAny(line, " \t"); i >= 0 {
			return line[:i], strings.TrimSpace(line[i:]), true
		}
		return line, "", true
	}

	var b strings.Builder
	for i := 1; i < len(line); i++ {
		c := line[i]
		switch c {
		case '"':
			return b.String(), strings.TrimSpace(line[i+1:]), true
		case '\\':
			if i+1 >= len(line) {
				return "", "", false
			}
			i++
			esc := line[i]
			switch esc {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'r':
				b.WriteByte('\r')
			case 'b':
				b.WriteByte('\b')
			case 'f':
				b.WriteByte('\f')
			case 'v':
				b.WriteByte('\v')
			case 'a':
				b.WriteByte('\a')
			case '\\', '"':
				b.WriteByte(esc)
			default:
				// Octal escapes such as \303 for UTF-8 bytes.
				if esc >= '0' && esc <= '7' && i+2 < len(line) {
					octal := line[i : i+3]
					if v, err := strconv.ParseUint(octal, 8, 8); err == nil {
						b.WriteByte(byte(v))
						i += 2
						continue
					}
				}
				b.WriteByte(esc)
			}
		default:
			b.WriteByte(c)
		}
	}
	return "", "", false
}

func hasFilterLfsAttribute(rest string) bool {
	for _, field := range strings.Fields(rest) {
		if field == "filter=lfs" {
			return true
		}
	}
	return false
}

// LFS pointers ----------------------------------------------------------------

type lfsPointer struct {
	OID  string
	Size int64
	Raw  []byte
}

func isHexString(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}

// parseLfsPointer validates a Git LFS pointer document and extracts its object
// id and size. Any `version .../spec/v1` pointer with a valid oid and size is
// accepted; unrecognised extension lines are ignored.
func parseLfsPointer(data []byte) (lfsPointer, bool) {
	if len(data) == 0 || len(data) > lfsMaxPointerSize {
		return lfsPointer{}, false
	}
	lines := strings.Split(string(data), "\n")
	if strings.TrimSuffix(lines[0], "\r") != lfsPointerVersion {
		return lfsPointer{}, false
	}
	var p lfsPointer
	haveOID, haveSize := false, false
	for _, raw := range lines[1:] {
		line := strings.TrimSuffix(raw, "\r")
		switch {
		case strings.HasPrefix(line, "oid "):
			value := strings.TrimSpace(strings.TrimPrefix(line, "oid "))
			algo, hexPart, found := strings.Cut(value, ":")
			if !found || !isHexString(hexPart) {
				return lfsPointer{}, false
			}
			switch algo {
			case "sha256":
				if len(hexPart) != 64 {
					return lfsPointer{}, false
				}
			case "sha1":
				if len(hexPart) != 40 {
					return lfsPointer{}, false
				}
			default:
				return lfsPointer{}, false
			}
			p.OID = strings.ToLower(hexPart)
			haveOID = true
		case strings.HasPrefix(line, "size "):
			value := strings.TrimSpace(strings.TrimPrefix(line, "size "))
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil || n < 0 {
				return lfsPointer{}, false
			}
			p.Size = n
			haveSize = true
		}
	}
	if !haveOID || !haveSize {
		return lfsPointer{}, false
	}
	p.Raw = append([]byte(nil), data...)
	return p, true
}

func isLfsPointerBytes(data []byte) bool {
	if len(data) == 0 || len(data) > lfsMaxPointerSize {
		return false
	}
	first := data
	if i := bytes.IndexByte(first, '\n'); i >= 0 {
		first = first[:i]
	}
	return strings.TrimSuffix(string(first), "\r") == lfsPointerVersion
}

func isLfsPointerFile(fullPath string, size int64) bool {
	if size < 0 || size > lfsMaxPointerSize {
		return false
	}
	data, err := os.ReadFile(fullPath)
	if err != nil {
		return false
	}
	return isLfsPointerBytes(data)
}

// readHeadLfsPointer reads the blob at HEAD:<rel> and requires it to be a valid
// LFS pointer. The blob size is checked before reading so multi-hundred-MB
// non-LFS files are never buffered into memory.
func readHeadLfsPointer(root, rel string) (lfsPointer, error) {
	spec := "HEAD:" + rel
	sizeOut, err := runGit(root, "cat-file", "-s", spec)
	if err != nil {
		return lfsPointer{}, fmt.Errorf("path is not committed at HEAD: %w", err)
	}
	size, err := strconv.ParseInt(strings.TrimSpace(sizeOut), 10, 64)
	if err != nil || size < 0 {
		return lfsPointer{}, fmt.Errorf("cannot determine blob size at HEAD")
	}
	if size > lfsMaxPointerSize {
		return lfsPointer{}, fmt.Errorf("HEAD blob is not a Git LFS pointer")
	}
	blob, err := runGitRaw(root, "cat-file", "blob", spec)
	if err != nil {
		return lfsPointer{}, fmt.Errorf("cannot read HEAD blob: %w", err)
	}
	pointer, ok := parseLfsPointer([]byte(blob))
	if !ok {
		return lfsPointer{}, fmt.Errorf("HEAD blob is not a Git LFS pointer")
	}
	return pointer, nil
}

// Object cache ----------------------------------------------------------------

func lfsObjectCachePath(commonDir, oid string) string {
	oid = strings.ToLower(strings.TrimSpace(oid))
	if len(oid) < 4 || !isHexString(oid) {
		return ""
	}
	return filepath.Join(commonDir, "lfs", "objects", oid[:2], oid[2:4], oid)
}

// lfsObjectCached reports whether the object is present in the local LFS cache
// as a regular file of the expected size.
func lfsObjectCached(commonDir, oid string, expectedSize int64) bool {
	fullPath := lfsObjectCachePath(commonDir, oid)
	if fullPath == "" {
		return false
	}
	info, err := os.Lstat(fullPath)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	if expectedSize >= 0 && info.Size() != expectedSize {
		return false
	}
	return true
}

func lfsCacheStats(commonDir string) (int64, int, error) {
	dir := filepath.Join(commonDir, "lfs", "objects")
	info, err := os.Stat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, fmt.Errorf("cannot access LFS cache: %w", err)
	}
	if !info.IsDir() {
		return 0, 0, nil
	}
	var total int64
	count := 0
	err = filepath.WalkDir(dir, func(walkPath string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, fs.ErrNotExist) {
				return nil
			}
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		fileInfo, infoErr := entry.Info()
		if infoErr != nil {
			if errors.Is(infoErr, fs.ErrNotExist) {
				return nil
			}
			return infoErr
		}
		if !fileInfo.Mode().IsRegular() {
			return nil
		}
		total += fileInfo.Size()
		count++
		return nil
	})
	if err != nil {
		return 0, 0, fmt.Errorf("cannot scan LFS cache: %w", err)
	}
	return total, count, nil
}

// Tracked file listing --------------------------------------------------------

func parseLfsLsFilesJSON(data []byte) ([]LfsTrackedFile, error) {
	var payload struct {
		Files []struct {
			Name       string `json:"name"`
			Size       int64  `json:"size"`
			OID        string `json:"oid"`
			Checkout   bool   `json:"checkout"`
			Downloaded bool   `json:"downloaded"`
		} `json:"files"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, err
	}
	files := make([]LfsTrackedFile, 0, len(payload.Files))
	for _, entry := range payload.Files {
		if entry.Name == "" {
			continue
		}
		files = append(files, LfsTrackedFile{
			Path: entry.Name,
			OID:  strings.ToLower(entry.OID),
			Size: entry.Size,
			// `checkout` is true only when the full object is present in the
			// working tree; `downloaded` only says it is in the local cache.
			Downloaded: entry.Checkout,
		})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}

func parseLfsHumanSize(value string) int64 {
	fields := strings.Fields(strings.TrimSpace(value))
	if len(fields) != 2 {
		return 0
	}
	number, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0
	}
	var multiplier float64
	switch strings.ToUpper(fields[1]) {
	case "B":
		multiplier = 1
	case "KB":
		multiplier = 1024
	case "MB":
		multiplier = 1024 * 1024
	case "GB":
		multiplier = 1024 * 1024 * 1024
	case "TB":
		multiplier = 1024 * 1024 * 1024 * 1024
	default:
		return 0
	}
	return int64(math.Round(number * multiplier))
}

func parseLfsLsFilesLegacy(out string) []LfsTrackedFile {
	files := []LfsTrackedFile{}
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if line == "" {
			continue
		}
		match := lfsLegacyLineRE.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		files = append(files, LfsTrackedFile{
			Path:       match[3],
			OID:        strings.ToLower(match[1]),
			Size:       parseLfsHumanSize(match[4]),
			Downloaded: match[2] == "*",
		})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files
}

// lfsListFiles lists the LFS files in the current HEAD tree. It prefers the
// structured `--json` output of git-lfs 3.x and falls back to the classic
// `-l -s` listing for older git-lfs versions.
func lfsListFiles(root string) ([]LfsTrackedFile, error) {
	jsonOut, jsonErr := runGitRaw(root, "lfs", "ls-files", "--json")
	if jsonErr == nil {
		if files, err := parseLfsLsFilesJSON([]byte(jsonOut)); err == nil {
			return files, nil
		}
	}

	legacyOut, legacyErr := runGitRaw(root, "lfs", "ls-files", "-l", "-s")
	if legacyErr != nil {
		if jsonErr != nil {
			return nil, repoErr(root, jsonErr)
		}
		return nil, repoErr(root, legacyErr)
	}
	files := parseLfsLsFilesLegacy(legacyOut)
	// The legacy listing rounds sizes; refine oid/size from HEAD pointers when
	// possible so callers always see the exact object size.
	for i := range files {
		if pointer, err := readHeadLfsPointer(root, files[i].Path); err == nil {
			files[i].OID = pointer.OID
			files[i].Size = pointer.Size
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}

// Large untracked files -------------------------------------------------------

func lfsPatternForExtension(filePath string) string {
	base := path.Base(filepath.ToSlash(filePath))
	ext := path.Ext(base)
	if len(ext) <= 1 || ext == base {
		return base
	}
	return "*" + strings.ToLower(ext)
}

// lfsCheckFilterAttr resolves the `filter` attribute for every path in one
// batch. Paths are sent NUL-separated so spaces, quotes and newlines survive.
func lfsCheckFilterAttr(root string, paths []string) (map[string]string, error) {
	var stdin bytes.Buffer
	for _, p := range paths {
		stdin.WriteString(p)
		stdin.WriteByte(0)
	}
	cmd := exec.Command("git", "-C", root, "check-attr", "--stdin", "-z", "filter")
	cmd.Stdin = &stdin
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("%s", msg)
		}
		return nil, fmt.Errorf("git check-attr failed: %w", err)
	}
	values := make(map[string]string, len(paths))
	fields := strings.Split(stdout.String(), "\x00")
	for i := 0; i+2 < len(fields); i += 3 {
		values[fields[i]] = fields[i+2]
	}
	return values, nil
}

// lfsLargeUntracked finds changed or new working-tree files of at least 50 MiB
// that are not routed through Git LFS (so a normal git push could hit GitHub's
// 100 MB limit).
func lfsLargeUntracked(root string) ([]LfsLargeUntrackedFile, error) {
	result := []LfsLargeUntrackedFile{}
	statusOut, err := runGitRaw(root, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return result, repoErr(root, err)
	}

	type candidate struct {
		path string
		size int64
	}
	var candidates []candidate
	seen := make(map[string]bool)
	entries := strings.Split(statusOut, "\x00")
	for i := 0; i < len(entries); i++ {
		entry := entries[i]
		if len(entry) < 4 {
			continue
		}
		x, y := entry[0], entry[1]
		rel := entry[3:]
		// Renames and copies store the original path in the next NUL record.
		if (x == 'R' || x == 'C' || y == 'R' || y == 'C') && i+1 < len(entries) {
			i++
		}
		if rel == "" || rel == ".git" || strings.HasPrefix(rel, ".git/") {
			continue
		}
		if x == 'D' || y == 'D' {
			continue
		}
		if rel == "." || rel == ".." || strings.HasPrefix(rel, "../") || filepath.IsAbs(rel) {
			continue
		}
		if seen[rel] {
			continue
		}
		seen[rel] = true

		info, statErr := os.Lstat(filepath.Join(root, filepath.FromSlash(rel)))
		if statErr != nil || !info.Mode().IsRegular() {
			continue
		}
		if info.Size() < lfsLargeFileThreshold {
			continue
		}
		candidates = append(candidates, candidate{path: rel, size: info.Size()})
	}
	if len(candidates) == 0 {
		return result, nil
	}

	paths := make([]string, len(candidates))
	for i, c := range candidates {
		paths[i] = c.path
	}
	attrs, err := lfsCheckFilterAttr(root, paths)
	if err != nil {
		return result, err
	}
	for _, c := range candidates {
		if attrs[c.path] == "lfs" {
			continue
		}
		result = append(result, LfsLargeUntrackedFile{
			Path:      c.path,
			Size:      c.size,
			Extension: lfsPatternForExtension(c.path),
		})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Path < result[j].Path })
	return result, nil
}

// GetLfsRepoState inspects the repository at repoPath and returns its Git LFS
// state: tracked patterns, HEAD LFS files, local cache usage, hooks/filter
// configuration and large non-LFS working-tree files.
func GetLfsRepoState(repoPath string) (LfsRepoState, error) {
	state := LfsRepoState{
		Patterns:       []string{},
		Files:          []LfsTrackedFile{},
		LargeUntracked: []LfsLargeUntrackedFile{},
	}

	root, err := worktreeRoot(repoPath)
	if err != nil {
		return state, err
	}

	state.Installed, state.Version = detectGitLfs()

	commonDir, err := lfsCommonGitDir(root)
	if err != nil {
		return state, err
	}

	patterns, err := readLfsPatterns(filepath.Join(root, ".gitattributes"))
	if err != nil {
		return state, err
	}
	state.Patterns = patterns
	state.HooksInitialized = lfsHooksInitialized(root)
	state.RepoSkipSmudge = strings.Contains(gitConfigValue(root, "", "filter.lfs.smudge"), "--skip")

	// Without git-lfs the file list cannot be produced, but the remaining state
	// (hooks, filters, cache, large files) is still meaningful.
	if state.Installed {
		files, err := lfsListFiles(root)
		if err != nil {
			return state, err
		}
		state.Files = files
	}

	cacheBytes, cacheCount, err := lfsCacheStats(commonDir)
	if err != nil {
		return state, err
	}
	state.CacheBytes = cacheBytes
	state.CacheObjectCount = cacheCount

	large, err := lfsLargeUntracked(root)
	if err != nil {
		return state, err
	}
	state.LargeUntracked = large

	return state, nil
}

// lfsGlobSegmentMatch matches a single path segment (no '/') against a glob
// segment (supporting *, ?, and [...] character classes), case-insensitively.
func lfsGlobSegmentMatch(patternSeg, nameSeg string) bool {
	// Collapse "**" inside a single segment (e.g. "foo**bar") to "*" since
	// segment boundaries were already split on '/'.
	for strings.Contains(patternSeg, "**") {
		patternSeg = strings.ReplaceAll(patternSeg, "**", "*")
	}
	if ok, err := path.Match(patternSeg, nameSeg); err == nil && ok {
		return true
	}
	ok, err := path.Match(strings.ToLower(patternSeg), strings.ToLower(nameSeg))
	return err == nil && ok
}

func lfsMatchSegments(patSegs, pathSegs []string) bool {
	for len(patSegs) > 0 {
		if patSegs[0] == "**" {
			// Collapse consecutive "**" segments.
			for len(patSegs) > 1 && patSegs[1] == "**" {
				patSegs = patSegs[1:]
			}
			// Trailing "**" matches everything remaining.
			if len(patSegs) == 1 {
				return true
			}
			for k := 0; k <= len(pathSegs); k++ {
				if lfsMatchSegments(patSegs[1:], pathSegs[k:]) {
					return true
				}
			}
			return false
		}
		if len(pathSegs) == 0 {
			return false
		}
		if !lfsGlobSegmentMatch(patSegs[0], pathSegs[0]) {
			return false
		}
		patSegs = patSegs[1:]
		pathSegs = pathSegs[1:]
	}
	return len(pathSegs) == 0
}

// lfsPatternMatchesPath reports whether a slash-separated repository-relative
// path matches an LFS .gitattributes pattern:
//   - patterns without '/' (e.g. "*.psd", "*.usd*") match the basename anywhere;
//   - patterns with '/' (e.g. "assets/*.png", "/Textures/*.tga", "Art/**/*.psd")
//     match against the repository-relative path with "**" multi-directory support.
func lfsPatternMatchesPath(pattern, rel string) bool {
	anchored := strings.HasPrefix(pattern, "/")
	cleanPat := strings.Trim(pattern, "/")
	if cleanPat == "" {
		return false
	}
	if !anchored && !strings.Contains(cleanPat, "/") {
		return lfsGlobSegmentMatch(cleanPat, path.Base(rel))
	}
	return lfsMatchSegments(strings.Split(cleanPat, "/"), strings.Split(rel, "/"))
}

// GetLfsPatternMatches lists the tracked and untracked (but not ignored)
// working-tree files covered by patterns, with their sizes and whether each one
// is already stored as an LFS object at HEAD. limit caps the returned Files
// slice (default 200, max 1000); TotalFiles and TotalBytes always cover every
// match, so the UI can report the full preset size while previewing only a page.
func GetLfsPatternMatches(repoPath string, patterns []string, limit int) (LfsPatternMatches, error) {
	result := LfsPatternMatches{Patterns: []string{}, Files: []LfsPatternMatch{}}
	root, err := worktreeRoot(repoPath)
	if err != nil {
		return result, err
	}

	cleaned := make([]string, 0, len(patterns))
	seenPatterns := make(map[string]bool, len(patterns))
	for _, raw := range patterns {
		pattern := strings.TrimSpace(raw)
		if pattern == "" {
			continue
		}
		if err := validateLfsPattern(pattern); err != nil {
			return result, err
		}
		if !seenPatterns[pattern] {
			seenPatterns[pattern] = true
			cleaned = append(cleaned, pattern)
		}
	}
	if len(cleaned) == 0 {
		return result, nil
	}
	result.Patterns = cleaned

	if limit <= 0 {
		limit = defaultLfsPatternMatchLimit
	}
	if limit > maxLfsPatternMatchLimit {
		limit = maxLfsPatternMatchLimit
	}

	// HEAD tells whether a matched file is already an LFS object and gives its
	// real binary size when the working tree only holds a 130-byte pointer.
	lfsTracked := make(map[string]bool)
	lfsTrackedSize := make(map[string]int64)
	if gitLfsOnPath() {
		if files, listErr := lfsListFiles(root); listErr == nil {
			for _, file := range files {
				lfsTracked[file.Path] = true
				lfsTrackedSize[file.Path] = file.Size
			}
		}
	}

	out, err := runGitRaw(root, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return result, repoErr(root, err)
	}
	seenPaths := make(map[string]bool, 128)
	var allMatches []LfsPatternMatch
	for _, entry := range strings.Split(out, "\x00") {
		if entry == "" {
			continue
		}
		rel := filepath.ToSlash(entry)
		if rel == ".git" || strings.HasPrefix(rel, ".git/") {
			continue
		}
		if seenPaths[rel] {
			continue
		}
		matched := false
		for _, pattern := range cleaned {
			if lfsPatternMatchesPath(pattern, rel) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		seenPaths[rel] = true

		fullPath := filepath.Join(root, filepath.FromSlash(rel))
		info, statErr := os.Lstat(fullPath)
		if statErr != nil || !info.Mode().IsRegular() {
			continue
		}
		fileSize := info.Size()
		if isLfsPointerFile(fullPath, fileSize) {
			if realSize, ok := lfsTrackedSize[rel]; ok && realSize > 0 {
				fileSize = realSize
			} else if data, readErr := os.ReadFile(fullPath); readErr == nil {
				if ptr, ok := parseLfsPointer(data); ok {
					fileSize = ptr.Size
				}
			}
		}
		result.TotalFiles++
		result.TotalBytes += fileSize
		allMatches = append(allMatches, LfsPatternMatch{
			Path:    rel,
			Size:    fileSize,
			Tracked: lfsTracked[rel],
		})
	}
	sort.Slice(allMatches, func(i, j int) bool { return allMatches[i].Path < allMatches[j].Path })
	if len(allMatches) > limit {
		result.Files = allMatches[:limit]
	} else if len(allMatches) > 0 {
		result.Files = allMatches
	}
	return result, nil
}

// Repository operations -------------------------------------------------------

// LfsInitRepo installs Git LFS hooks and repository-local filters in the
// repository at repoPath. With skipSmudge the repository's smudge filter is
// configured to leave pointers in place until `git lfs pull` is run.
func LfsInitRepo(repoPath string, skipSmudge bool) error {
	root, err := worktreeRoot(repoPath)
	if err != nil {
		return err
	}
	if !gitLfsOnPath() {
		return errGitLfsNotInstalled
	}
	args := []string{"lfs", "install", "--local"}
	if skipSmudge {
		args = append(args, "--skip-smudge")
	}
	if _, err := runGit(root, args...); err != nil {
		// Husky/pre-commit users already own .git/hooks/pre-push; git-lfs
		// refuses to overwrite it and prints merge instructions. Surface that
		// as an actionable error instead of a bare command failure.
		if strings.Contains(err.Error(), "Hook already exists") {
			return fmt.Errorf("cannot install Git LFS hooks: a pre-push hook already exists (for example from Husky or pre-commit). Merge it with `git lfs update --manual`, or replace it with `git lfs update --force`, then retry: %w", err)
		}
		return repoErr(root, err)
	}
	return nil
}

func validateLfsPattern(pattern string) error {
	if pattern == "" {
		return errors.New("LFS pattern must not be empty")
	}
	if strings.HasPrefix(pattern, "-") {
		return fmt.Errorf("invalid LFS pattern %q: patterns must not start with '-'", pattern)
	}
	if strings.ContainsAny(pattern, "\x00\n\r") {
		return fmt.Errorf("invalid LFS pattern %q: control characters are not allowed", pattern)
	}
	return nil
}

// LfsTrackPatterns registers one or more gitattributes patterns with Git LFS.
func LfsTrackPatterns(repoPath string, patterns []string) error {
	if len(patterns) == 0 {
		return errors.New("at least one LFS pattern is required")
	}
	cleaned := make([]string, 0, len(patterns))
	seen := make(map[string]bool, len(patterns))
	for _, raw := range patterns {
		p := strings.TrimSpace(raw)
		if err := validateLfsPattern(p); err != nil {
			return err
		}
		if !seen[p] {
			seen[p] = true
			cleaned = append(cleaned, p)
		}
	}

	root, err := worktreeRoot(repoPath)
	if err != nil {
		return err
	}
	if !gitLfsOnPath() {
		return errGitLfsNotInstalled
	}
	if _, err := runGit(root, append([]string{"lfs", "track", "--"}, cleaned...)...); err != nil {
		return repoErr(root, err)
	}
	InvalidateRepoSuggestionsCache(root)
	return nil
}

// LfsUntrackPattern removes a pattern from the repository's LFS rules.
func LfsUntrackPattern(repoPath, pattern string) error {
	p := strings.TrimSpace(pattern)
	if err := validateLfsPattern(p); err != nil {
		return err
	}

	root, err := worktreeRoot(repoPath)
	if err != nil {
		return err
	}
	if !gitLfsOnPath() {
		return errGitLfsNotInstalled
	}
	if _, err := runGit(root, "lfs", "untrack", "--", p); err != nil {
		return repoErr(root, err)
	}
	InvalidateRepoSuggestionsCache(root)
	return nil
}

// normalizeRepoRelativePaths normalizes slash-separated repository-relative
// paths, rejects empty/absolute/escaping entries and removes duplicates while
// preserving order.
func normalizeRepoRelativePaths(rawPaths []string, kind string) ([]string, error) {
	if len(rawPaths) == 0 {
		return []string{}, nil
	}
	seen := make(map[string]bool, len(rawPaths))
	out := make([]string, 0, len(rawPaths))
	for _, raw := range rawPaths {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return nil, fmt.Errorf("%s must not be empty", kind)
		}
		if strings.ContainsRune(trimmed, '\x00') {
			return nil, fmt.Errorf("invalid %s %q", kind, raw)
		}
		cleaned := path.Clean(filepath.ToSlash(trimmed))
		if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") || filepath.IsAbs(cleaned) {
			return nil, fmt.Errorf("%s %q must be a relative path inside the repository", kind, raw)
		}
		if seen[cleaned] {
			continue
		}
		seen[cleaned] = true
		out = append(out, cleaned)
	}
	return out, nil
}

// escapeLfsPattern escapes wildmatch metacharacters so an exact file path can
// be passed to git-lfs include filters and `git lfs checkout` patterns.
// Spaces and commas are intentionally left alone (git-lfs handles spaces
// verbatim; comma-containing paths are routed through a full pull).
func escapeLfsPattern(p string) string {
	var b strings.Builder
	b.Grow(len(p) + 8)
	for i := 0; i < len(p); i++ {
		switch p[i] {
		case '\\', '*', '?', '[', ']':
			b.WriteByte('\\')
		}
		b.WriteByte(p[i])
	}
	return b.String()
}

func formatLfsPathList(paths []string) string {
	const maxShown = 3
	shown := paths
	if len(shown) > maxShown {
		shown = shown[:maxShown]
	}
	list := strings.Join(shown, ", ")
	if len(paths) > maxShown {
		list += fmt.Sprintf(", ... (%d total)", len(paths))
	}
	return list
}

func lfsCheckoutPaths(root string, paths []string) (string, error) {
	args := []string{"lfs", "checkout", "--"}
	for _, p := range paths {
		args = append(args, escapeLfsPattern(p))
	}
	out, err := runGit(root, args...)
	if err != nil {
		return out, repoErr(root, err)
	}
	return out, nil
}

// lfsHasDefaultRemote reports whether `git lfs pull` without an explicit
// remote can resolve a default remote: origin when present, or the upstream
// configured for the current branch.
func lfsHasDefaultRemote(root string) bool {
	remotes, err := ListRemotes(root)
	if err != nil || len(remotes) == 0 {
		return false
	}
	for _, r := range remotes {
		if r == "origin" {
			return true
		}
	}
	out, err := runGit(root, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}")
	return err == nil && strings.TrimSpace(out) != ""
}

// lfsCheckoutAllCached implements the offline fallback for `git lfs pull` when
// no remote is configured: every pointer that still needs its object must be
// available in the local cache, then `git lfs checkout` hydrates them.
func lfsCheckoutAllCached(root string) (string, error) {
	commonDir, err := lfsCommonGitDir(root)
	if err != nil {
		return "", err
	}
	files, err := lfsListFiles(root)
	if err != nil {
		return "", err
	}
	var missing []string
	for _, f := range files {
		if f.Downloaded {
			continue
		}
		if !lfsObjectCached(commonDir, f.OID, f.Size) {
			missing = append(missing, f.Path)
		}
	}
	if len(missing) > 0 {
		return "", fmt.Errorf("no remote configured and %d LFS object(s) are not in the local cache (%s); download them before retrying", len(missing), formatLfsPathList(missing))
	}
	out, err := runGit(root, "lfs", "checkout")
	if err != nil {
		return out, repoErr(root, err)
	}
	return out, nil
}

// LfsPull downloads LFS objects and updates the working tree. With no
// includePaths it behaves like `git lfs pull [remote]`. With includePaths it
// is deterministic and selective:
//   - if every requested object is already in the local cache (or the paths
//     are not LFS files at HEAD), it only hydrates those paths with
//     `git lfs checkout -- <paths...>` (works offline);
//   - otherwise it fetches each missing path with `git lfs pull [remote]
//     --include=<path> --exclude=`, then checks out the requested paths;
//   - with no remote configured it falls back to a cached checkout or returns
//     a clear error when an object is missing.
func LfsPull(repoPath, remote string, includePaths []string) (string, error) {
	root, err := worktreeRoot(repoPath)
	if err != nil {
		return "", err
	}
	if !gitLfsOnPath() {
		return "", errGitLfsNotInstalled
	}
	remote = strings.TrimSpace(remote)
	if strings.HasPrefix(remote, "-") {
		return "", fmt.Errorf("invalid remote name %q", remote)
	}
	requested, err := normalizeRepoRelativePaths(includePaths, "LFS pull path")
	if err != nil {
		return "", err
	}

	// Full pull: no explicit paths requested.
	if len(requested) == 0 {
		if remote == "" && !lfsHasDefaultRemote(root) {
			return lfsCheckoutAllCached(root)
		}
		args := []string{"lfs", "pull"}
		if remote != "" {
			args = append(args, remote)
		}
		out, err := runGit(root, args...)
		if err != nil {
			return out, repoErr(root, err)
		}
		return out, nil
	}

	commonDir, err := lfsCommonGitDir(root)
	if err != nil {
		return "", err
	}
	files, err := lfsListFiles(root)
	if err != nil {
		return "", err
	}
	byPath := make(map[string]LfsTrackedFile, len(files))
	for _, f := range files {
		byPath[f.Path] = f
	}

	// Paths that are not LFS files at HEAD need no object and are no-ops for
	// `git lfs checkout`; only missing LFS objects require a remote fetch.
	var missing []string
	for _, p := range requested {
		f, tracked := byPath[p]
		if !tracked {
			continue
		}
		if !lfsObjectCached(commonDir, f.OID, f.Size) {
			missing = append(missing, p)
		}
	}

	if len(missing) == 0 {
		out, err := lfsCheckoutPaths(root, requested)
		if err != nil {
			return out, err
		}
		return out, nil
	}

	if remote == "" && !lfsHasDefaultRemote(root) {
		return "", fmt.Errorf("no remote configured and %d requested LFS object(s) are not in the local cache (%s)", len(missing), formatLfsPathList(missing))
	}

	var outputs []string
	appendOutput := func(s string) {
		if s = strings.TrimSpace(s); s != "" {
			outputs = append(outputs, s)
		}
	}

	// `git lfs pull` splits --include values on commas and breaks on newlines,
	// so such paths fall back to fetching the whole ref and checking out only
	// the requested paths below.
	fullPull := false
	for _, p := range missing {
		if strings.ContainsAny(p, ",\n\r") {
			fullPull = true
			break
		}
	}
	if fullPull {
		args := []string{"lfs", "pull"}
		if remote != "" {
			args = append(args, remote)
		}
		out, pullErr := runGit(root, args...)
		appendOutput(out)
		if pullErr != nil {
			return strings.Join(outputs, "\n"), repoErr(root, pullErr)
		}
	} else {
		for _, p := range missing {
			args := []string{"lfs", "pull"}
			if remote != "" {
				args = append(args, remote)
			}
			args = append(args, "--include="+escapeLfsPattern(p), "--exclude=")
			out, pullErr := runGit(root, args...)
			appendOutput(out)
			if pullErr != nil {
				return strings.Join(outputs, "\n"), repoErr(root, pullErr)
			}
			if f := byPath[p]; !lfsObjectCached(commonDir, f.OID, f.Size) {
				return strings.Join(outputs, "\n"), fmt.Errorf("LFS object for %q was not downloaded from the remote", p)
			}
		}
		// Ensure the working copy is hydrated even if the pull did not check
		// out the requested paths itself.
		out, checkoutErr := lfsCheckoutPaths(root, requested)
		appendOutput(out)
		if checkoutErr != nil {
			return strings.Join(outputs, "\n"), checkoutErr
		}
		return strings.Join(outputs, "\n"), nil
	}

	// Full-pull fallback: check out only the paths the caller asked for.
	out, checkoutErr := lfsCheckoutPaths(root, requested)
	appendOutput(out)
	if checkoutErr != nil {
		return strings.Join(outputs, "\n"), checkoutErr
	}
	return strings.Join(outputs, "\n"), nil
}

// LfsPush uploads the LFS objects referenced by HEAD to the given remote. When
// remote is empty it prefers "origin" and otherwise uses the first configured
// remote.
func LfsPush(repoPath, remote string) (string, error) {
	root, err := worktreeRoot(repoPath)
	if err != nil {
		return "", err
	}
	if !gitLfsOnPath() {
		return "", errGitLfsNotInstalled
	}
	remote = strings.TrimSpace(remote)
	if remote == "" {
		remotes, remotesErr := ListRemotes(root)
		if remotesErr != nil {
			return "", repoErr(root, remotesErr)
		}
		if len(remotes) == 0 {
			return "", errors.New("no remote configured for this repository")
		}
		remote = remotes[0]
		for _, candidate := range remotes {
			if candidate == "origin" {
				remote = "origin"
				break
			}
		}
	}
	if strings.HasPrefix(remote, "-") {
		return "", fmt.Errorf("invalid remote name %q", remote)
	}
	out, err := runGit(root, "lfs", "push", remote, "HEAD")
	if err != nil {
		return out, repoErr(root, err)
	}
	return out, nil
}

// LfsPrune removes old, unreferenced objects from the local LFS cache. With
// dryRun it only reports what would be removed. stdout and stderr are both
// captured because git-lfs writes progress and summary lines to different
// streams depending on the environment.
func LfsPrune(repoPath string, dryRun bool) (LfsPruneResult, error) {
	result := LfsPruneResult{DryRun: dryRun}
	root, err := worktreeRoot(repoPath)
	if err != nil {
		return result, err
	}
	if !gitLfsOnPath() {
		return result, errGitLfsNotInstalled
	}
	args := []string{"lfs", "prune"}
	if dryRun {
		args = append(args, "--dry-run")
	}
	out, err := runGit(root, args...)
	result.Summary = strings.TrimSpace(out)
	if err != nil {
		return result, repoErr(root, err)
	}
	return result, nil
}

// Offloading ------------------------------------------------------------------

func lfsHeadReachableFromRemote(root string) bool {
	out, err := runGit(root, "for-each-ref", "--contains", "HEAD", "refs/remotes")
	if err != nil {
		return false
	}
	return strings.TrimSpace(out) != ""
}

type lfsOffloadPlan struct {
	rel     string
	full    string
	pointer []byte
	mode    os.FileMode
}

// prepareLfsOffload validates one path without modifying anything. It returns
// skip=true when the working-tree file is already an LFS pointer.
func prepareLfsOffload(root, commonDir, rel string) (lfsOffloadPlan, bool, error) {
	full := filepath.Join(root, filepath.FromSlash(rel))
	info, err := os.Lstat(full)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return lfsOffloadPlan{}, false, fmt.Errorf("cannot offload %q: file does not exist", rel)
		}
		return lfsOffloadPlan{}, false, fmt.Errorf("cannot offload %q: %w", rel, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return lfsOffloadPlan{}, false, fmt.Errorf("cannot offload %q: refusing to replace a symlink", rel)
	}
	if info.IsDir() {
		return lfsOffloadPlan{}, false, fmt.Errorf("cannot offload %q: path is a directory", rel)
	}
	if !info.Mode().IsRegular() {
		return lfsOffloadPlan{}, false, fmt.Errorf("cannot offload %q: path is not a regular file", rel)
	}

	pointer, err := readHeadLfsPointer(root, rel)
	if err != nil {
		return lfsOffloadPlan{}, false, fmt.Errorf("cannot offload %q: path is not tracked by Git LFS at HEAD (%v)", rel, err)
	}
	alreadyPointer := isLfsPointerFile(full, info.Size())

	if !alreadyPointer {
		// Never remove the only copy of an object: it must either be in the
		// local LFS cache (matching the pointer's size) or HEAD must be
		// reachable from a remote-tracking branch, which means the commit (and
		// its LFS objects) has been pushed. This check intentionally runs
		// before `git status`: a status refresh can invoke the LFS clean filter,
		// which would (re)populate the cache from the working-tree file and
		// defeat the safety check.
		if !lfsObjectCached(commonDir, pointer.OID, pointer.Size) && !lfsHeadReachableFromRemote(root) {
			return lfsOffloadPlan{}, false, fmt.Errorf("cannot offload %q: LFS object %s is not in the local cache and HEAD is not reachable from any remote-tracking branch; refusing to remove the only local copy", rel, pointer.OID)
		}
	}

	// The working-tree file must match the index and HEAD exactly. Literal
	// pathspecs keep filenames containing glob characters from matching other
	// files.
	statusOut, err := runGitRaw(root, "--literal-pathspecs", "status", "--porcelain=v1", "-z", "--untracked-files=all", "--", rel)
	if err != nil {
		return lfsOffloadPlan{}, false, repoErr(root, err)
	}
	if strings.TrimSpace(statusOut) != "" {
		return lfsOffloadPlan{}, false, fmt.Errorf("cannot offload %q: file has uncommitted changes", rel)
	}

	// Already a pointer (already offloaded or skip-smudge checkout): nothing to
	// do, and no safety check is needed because no bytes are replaced.
	if alreadyPointer {
		return lfsOffloadPlan{}, true, nil
	}

	return lfsOffloadPlan{
		rel:     rel,
		full:    full,
		pointer: pointer.Raw,
		mode:    info.Mode().Perm(),
	}, false, nil
}

// writeFileAtomic replaces path with data via a temporary file in the same
// directory, preserving the original permission bits.
func writeFileAtomic(target string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, ".gitgummy-lfs-offload-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Chmod(mode.Perm()); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

// LfsOffloadFiles replaces clean, committed LFS files in the working tree with
// their pointer files, freeing the local disk space without changing the
// repository contents. The index is refreshed afterwards so `git status` stays
// clean.
//
// Every path is validated before any file is modified (all-or-nothing for
// precondition failures): the path must be a clean, tracked LFS file at HEAD,
// a regular non-symlink file; the LFS object must be in the local cache or
// HEAD must be reachable from a remote-tracking branch so the only copy is
// never lost. Paths that are already pointers are skipped.
func LfsOffloadFiles(repoPath string, paths []string) error {
	root, err := worktreeRoot(repoPath)
	if err != nil {
		return err
	}
	normalized, err := normalizeRepoRelativePaths(paths, "path")
	if err != nil {
		return err
	}
	if len(normalized) == 0 {
		return nil
	}
	commonDir, err := lfsCommonGitDir(root)
	if err != nil {
		return err
	}

	plans := make([]lfsOffloadPlan, 0, len(normalized))
	for _, rel := range normalized {
		if rel == ".git" || strings.HasPrefix(rel, ".git/") {
			return fmt.Errorf("cannot offload %q: refusing to touch .git metadata", rel)
		}
		plan, skip, err := prepareLfsOffload(root, commonDir, rel)
		if err != nil {
			return err
		}
		if !skip {
			plans = append(plans, plan)
		}
	}

	for _, plan := range plans {
		if err := writeFileAtomic(plan.full, plan.pointer, plan.mode); err != nil {
			return fmt.Errorf("cannot offload %q: %w", plan.rel, err)
		}
		// Refresh the index entry's stat data (the pointer blob is unchanged),
		// keeping the working tree reported as clean.
		if _, err := runGit(root, "--literal-pathspecs", "add", "--", plan.rel); err != nil {
			return fmt.Errorf("offloaded %q but could not refresh the index: %w", plan.rel, err)
		}
	}
	return nil
}
