package git

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Supported repository configuration files that can be edited directly.
const (
	FileGitIgnore     = ".gitignore"
	FileGitAttributes = ".gitattributes"
	FileGitExclude    = ".git/info/exclude"
)

var ErrUnsupportedRepoFile = errors.New("unsupported repository configuration file")

// RepoConfigFile describes an editable Git configuration file in a repository.
type RepoConfigFile struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Exists      bool   `json:"exists"`
}

// PathSuggestion is a file, directory, or glob pattern returned for editor autocomplete.
type PathSuggestion struct {
	Label      string `json:"label"`
	InsertText string `json:"insertText"`
	Kind       string `json:"kind"` // "dir", "file", "pattern", or "attr"
	Untracked  bool   `json:"untracked"`
	Ignored    bool   `json:"ignored"`
	Hint       string `json:"hint"`
}

var supportedConfigFiles = []struct {
	name string
	desc string
}{
	{FileGitIgnore, "Shared ignore rules committed to the repository"},
	{FileGitAttributes, "Path attributes (line endings, binary, diff, LFS)"},
	{FileGitExclude, "Local-only ignore rules (not committed)"},
}

func worktreeRoot(repoPath string) (string, error) {
	dir, err := repoDir(repoPath)
	if err != nil {
		return "", err
	}
	out, err := runGit(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", repoErr(dir, err)
	}
	return filepath.Clean(out), nil
}

func resolveConfigFilePath(repoPath, fileName string) (string, error) {
	root, err := worktreeRoot(repoPath)
	if err != nil {
		return "", err
	}

	switch fileName {
	case FileGitIgnore:
		return filepath.Join(root, ".gitignore"), nil
	case FileGitAttributes:
		return filepath.Join(root, ".gitattributes"), nil
	case FileGitExclude:
		gitPath, err := runGit(root, "rev-parse", "--git-path", "info/exclude")
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(gitPath) {
			gitPath = filepath.Join(root, gitPath)
		}
		return filepath.Clean(gitPath), nil
	default:
		return "", fmt.Errorf("%w: %s", ErrUnsupportedRepoFile, fileName)
	}
}

// GetRepoConfigFiles lists the editable Git configuration files and whether each exists.
func GetRepoConfigFiles(repoPath string) ([]RepoConfigFile, error) {
	result := make([]RepoConfigFile, 0, len(supportedConfigFiles))
	for _, cfg := range supportedConfigFiles {
		fullPath, err := resolveConfigFilePath(repoPath, cfg.name)
		if err != nil {
			return nil, err
		}
		info, statErr := os.Stat(fullPath)
		exists := statErr == nil && !info.IsDir()
		result = append(result, RepoConfigFile{
			Name:        cfg.name,
			Description: cfg.desc,
			Exists:      exists,
		})
	}
	return result, nil
}

// ReadRepoConfigFile reads the content of a supported repository configuration file.
// If the file does not exist yet, it returns an empty string without error.
func ReadRepoConfigFile(repoPath, fileName string) (string, error) {
	fullPath, err := resolveConfigFilePath(repoPath, fileName)
	if err != nil {
		return "", err
	}

	info, err := os.Lstat(fullPath)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("cannot access %s: %w", fileName, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("refusing to read symlink %s", fileName)
	}

	data, err := os.ReadFile(fullPath)
	if err != nil {
		return "", fmt.Errorf("cannot read %s: %w", fileName, err)
	}
	return string(data), nil
}

// WriteRepoConfigFile writes content to a supported repository configuration file,
// creating parent directories (such as .git/info) if needed.
func WriteRepoConfigFile(repoPath, fileName, content string) error {
	fullPath, err := resolveConfigFilePath(repoPath, fileName)
	if err != nil {
		return err
	}

	if info, err := os.Lstat(fullPath); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to overwrite symlink %s", fileName)
	}

	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		return fmt.Errorf("cannot create directory for %s: %w", fileName, err)
	}
	if err := os.WriteFile(fullPath, []byte(content), 0o644); err != nil {
		return fmt.Errorf("cannot write %s: %w", fileName, err)
	}
	InvalidateRepoSuggestionsCache(repoPath)
	return nil
}

// ---- Full-repository path index & query engine ----

type indexedEntry struct {
	path       string // slash-separated; directories end with "/"
	folded     string // NFC + lowercase + Turkish/ASCII diacritic-folded path
	base       string // last path segment (without trailing "/")
	baseFold   string // folded last path segment
	parentDir  string // parent directory ending with "/", or "" for root items
	parentFold string // folded parent directory
	kind       string // "dir" or "file"
	depth      int
	untracked  bool
	ignored    bool
}

type extStat struct {
	ext       string // e.g. ".mat"
	pattern   string // e.g. "*.mat"
	count     int
	untracked bool
}

type basenameStat struct {
	name      string // e.g. "__pycache__"
	isDir     bool
	count     int
	untracked bool
}

type repoIndex struct {
	root      string
	builtAt   time.Time
	entries   []indexedEntry
	byPath    map[string]int
	exts      []extStat
	basenames []basenameStat
}

const (
	indexCacheTTL     = 15 * time.Second
	maxQueryResults   = 60
	maxTotalIndexed   = 250000
)

var (
	indexCacheMu sync.Mutex
	indexCache   = make(map[string]*repoIndex)
)

// InvalidateRepoSuggestionsCache drops any cached path index for repoPath.
func InvalidateRepoSuggestionsCache(repoPath string) {
	root, err := worktreeRoot(repoPath)
	if err != nil {
		return
	}
	indexCacheMu.Lock()
	delete(indexCache, root)
	indexCacheMu.Unlock()
}

// RepoPathCount returns how many paths are indexed for repoPath (building the cache if needed).
func RepoPathCount(repoPath string) (int, error) {
	idx, err := getOrBuildIndex(repoPath)
	if err != nil {
		return 0, err
	}
	return len(idx.entries), nil
}

// foldSearch normalizes Unicode (NFC), lowercases, and folds Turkish & Latin diacritics
// so e.g. "balikci", "princ", "ds", or "DŞ" all match "BK_Prinç.mat" and "DŞ _ Akarsu.mat".
func foldSearch(s string) string {
	nfc := norm.NFC.String(s)
	var b strings.Builder
	b.Grow(len(nfc))
	for _, r := range nfc {
		switch r {
		case 'İ', 'I', 'ı':
			b.WriteByte('i')
		case 'Ş', 'ş':
			b.WriteByte('s')
		case 'Ğ', 'ğ':
			b.WriteByte('g')
		case 'Ü', 'ü':
			b.WriteByte('u')
		case 'Ö', 'ö':
			b.WriteByte('o')
		case 'Ç', 'ç':
			b.WriteByte('c')
		default:
			lr := unicode.ToLower(r)
			b.WriteRune(lr)
		}
	}
	return b.String()
}

func splitParentAndBase(slashPath string) (parent, base string, depth int) {
	clean := strings.TrimSuffix(slashPath, "/")
	idx := strings.LastIndexByte(clean, '/')
	if idx == -1 {
		return "", clean, 0
	}
	return clean[:idx+1], clean[idx+1:], strings.Count(clean, "/")
}

func getOrBuildIndex(repoPath string) (*repoIndex, error) {
	root, err := worktreeRoot(repoPath)
	if err != nil {
		return nil, err
	}

	indexCacheMu.Lock()
	cached := indexCache[root]
	if cached != nil && time.Since(cached.builtAt) < indexCacheTTL {
		indexCacheMu.Unlock()
		return cached, nil
	}
	indexCacheMu.Unlock()

	built, err := buildRepoIndex(root)
	if err != nil {
		return nil, err
	}

	indexCacheMu.Lock()
	indexCache[root] = built
	indexCacheMu.Unlock()
	return built, nil
}

func buildRepoIndex(root string) (*repoIndex, error) {
	var (
		wg          sync.WaitGroup
		untrackedOut string
		cachedOut    string
		ignoredOut   string
	)

	// Run all three git ls-files queries in parallel to cut latency in half on large repos.
	wg.Add(3)
	go func() {
		defer wg.Done()
		untrackedOut, _ = runGitRaw(root, "ls-files", "-z", "--others", "--exclude-standard")
	}()
	go func() {
		defer wg.Done()
		cachedOut, _ = runGitRaw(root, "ls-files", "-z", "--cached")
	}()
	go func() {
		defer wg.Done()
		ignoredOut, _ = runGitRaw(root, "ls-files", "-z", "--others", "-i", "--exclude-standard", "--directory")
	}()
	wg.Wait()

	type rawMeta struct {
		kind      string
		untracked bool
		ignored   bool
	}
	rawMap := make(map[string]*rawMeta, 1024)
	trackedDirs := make(map[string]bool, 256)
	untrackedDirs := make(map[string]bool, 64)

	upsert := func(p, kind string, untracked, ignored bool) {
		p = norm.NFC.String(filepath.ToSlash(strings.TrimSpace(p)))
		if p == "" || p == "." || p == ".git" || strings.HasPrefix(p, ".git/") {
			return
		}
		if kind == "dir" && !strings.HasSuffix(p, "/") {
			p += "/"
		}
		if m, ok := rawMap[p]; ok {
			if untracked {
				m.untracked = true
			}
			if ignored {
				m.ignored = true
			}
			return
		}
		if len(rawMap) >= maxTotalIndexed {
			return
		}
		rawMap[p] = &rawMeta{kind: kind, untracked: untracked, ignored: ignored}
	}

	noteAncestors := func(filePath string, tracked bool) {
		clean := strings.TrimSuffix(norm.NFC.String(filepath.ToSlash(filePath)), "/")
		for {
			slash := strings.LastIndexByte(clean, '/')
			if slash <= 0 {
				break
			}
			clean = clean[:slash]
			if tracked {
				if trackedDirs[clean] {
					// Ancestors above this were already marked tracked too.
					break
				}
				trackedDirs[clean] = true
			} else {
				untrackedDirs[clean] = true
			}
		}
	}

	for _, entry := range strings.Split(untrackedOut, "\x00") {
		if entry == "" {
			continue
		}
		upsert(entry, "file", true, false)
		noteAncestors(entry, false)
	}

	for _, entry := range strings.Split(cachedOut, "\x00") {
		if entry == "" {
			continue
		}
		upsert(entry, "file", false, false)
		noteAncestors(entry, true)
	}

	for _, entry := range strings.Split(ignoredOut, "\x00") {
		if entry == "" {
			continue
		}
		if strings.HasSuffix(entry, "/") {
			upsert(entry, "dir", false, true)
		} else {
			upsert(entry, "file", false, true)
		}
		noteAncestors(entry, false)
	}

	for dir := range trackedDirs {
		upsert(dir+"/", "dir", false, false)
	}
	for dir := range untrackedDirs {
		upsert(dir+"/", "dir", !trackedDirs[dir], false)
	}

	if rootEntries, err := os.ReadDir(root); err == nil {
		for _, e := range rootEntries {
			name := norm.NFC.String(e.Name())
			if name == ".git" {
				continue
			}
			if e.IsDir() {
				key := name + "/"
				if _, ok := rawMap[key]; !ok {
					upsert(key, "dir", true, false)
				}
			} else if _, ok := rawMap[name]; !ok {
				upsert(name, "file", true, false)
			}
		}
	}

	entries := make([]indexedEntry, 0, len(rawMap))
	extMap := make(map[string]*extStat)
	baseMap := make(map[string]*basenameStat)

	for p, meta := range rawMap {
		parent, base, depth := splitParentAndBase(p)
		ie := indexedEntry{
			path:       p,
			folded:     foldSearch(p),
			base:       base,
			baseFold:   foldSearch(base),
			parentDir:  parent,
			parentFold: foldSearch(parent),
			kind:       meta.kind,
			depth:      depth,
			untracked:  meta.untracked,
			ignored:    meta.ignored,
		}
		entries = append(entries, ie)

		if meta.kind == "file" {
			if dot := strings.LastIndexByte(base, '.'); dot > 0 && dot < len(base)-1 && len(base)-dot <= 12 {
				ext := strings.ToLower(base[dot:])
				st := extMap[ext]
				if st == nil {
					st = &extStat{ext: ext, pattern: "*" + ext}
					extMap[ext] = st
				}
				st.count++
				if meta.untracked {
					st.untracked = true
				}
			}
		}

		bKey := meta.kind + ":" + base
		bs := baseMap[bKey]
		if bs == nil {
			bs = &basenameStat{name: base, isDir: meta.kind == "dir"}
			baseMap[bKey] = bs
		}
		bs.count++
		if meta.untracked {
			bs.untracked = true
		}
	}

	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.untracked != b.untracked {
			return a.untracked
		}
		if a.kind != b.kind {
			return a.kind == "dir"
		}
		if a.depth != b.depth {
			return a.depth < b.depth
		}
		return a.path < b.path
	})

	byPath := make(map[string]int, len(entries))
	for i, e := range entries {
		byPath[e.path] = i
	}

	exts := make([]extStat, 0, len(extMap))
	for _, st := range extMap {
		exts = append(exts, *st)
	}
	sort.Slice(exts, func(i, j int) bool {
		if exts[i].untracked != exts[j].untracked {
			return exts[i].untracked
		}
		if exts[i].count != exts[j].count {
			return exts[i].count > exts[j].count
		}
		return exts[i].ext < exts[j].ext
	})

	basenames := make([]basenameStat, 0, len(baseMap))
	for _, bs := range baseMap {
		if bs.count >= 2 || bs.isDir {
			basenames = append(basenames, *bs)
		}
	}
	sort.Slice(basenames, func(i, j int) bool {
		if basenames[i].untracked != basenames[j].untracked {
			return basenames[i].untracked
		}
		if basenames[i].count != basenames[j].count {
			return basenames[i].count > basenames[j].count
		}
		return basenames[i].name < basenames[j].name
	})

	return &repoIndex{
		root:      root,
		builtAt:   time.Now(),
		entries:   entries,
		byPath:    byPath,
		exts:      exts,
		basenames: basenames,
	}, nil
}

// readDiskDirEntries reads direct children of relDir (e.g. "Library/" or "Assets/Harita/")
// directly from disk so even ignored or untracked directories not expanded by `git ls-files`
// can be browsed seamlessly when a line points to that directory!
func readDiskDirEntries(root, relDir string, idx *repoIndex) []indexedEntry {
	cleanRel := filepath.Clean(strings.TrimSuffix(relDir, "/"))
	if cleanRel == "." || cleanRel == "" || strings.HasPrefix(cleanRel, "..") {
		return nil
	}
	fullDir := filepath.Join(root, filepath.FromSlash(cleanRel))
	// Ensure fullDir stays inside root.
	relCheck, err := filepath.Rel(root, fullDir)
	if err != nil || strings.HasPrefix(relCheck, "..") {
		return nil
	}
	dirEntries, err := os.ReadDir(fullDir)
	if err != nil {
		return nil
	}

	prefix := norm.NFC.String(filepath.ToSlash(cleanRel)) + "/"
	out := make([]indexedEntry, 0, len(dirEntries))
	for _, e := range dirEntries {
		name := norm.NFC.String(e.Name())
		if name == ".git" {
			continue
		}
		kind := "file"
		p := prefix + name
		if e.IsDir() {
			kind = "dir"
			p += "/"
		}
		if existingIdx, ok := idx.byPath[p]; ok {
			out = append(out, idx.entries[existingIdx])
			continue
		}
		parent, base, depth := splitParentAndBase(p)
		out = append(out, indexedEntry{
			path:       p,
			folded:     foldSearch(p),
			base:       base,
			baseFold:   foldSearch(base),
			parentDir:  parent,
			parentFold: foldSearch(parent),
			kind:       kind,
			depth:      depth,
			ignored:    true,
		})
	}
	return out
}

func hasGlobMeta(s string) bool {
	return strings.ContainsAny(s, "*?[")
}

// compileGlobMatcher turns a gitignore-style glob query (while typing) into a folded regex.
// Trailing partial text without a trailing `$` anchor allows live prefix completion while typing
// e.g. `*Pake` -> matches `Hastane_Paketi/`, `**/*.ma` -> matches `Assets/.../BK_Prinç.mat`.
func compileGlobMatcher(foldedGlob string) *regexp.Regexp {
	var b strings.Builder
	hasSlash := strings.Contains(strings.TrimSuffix(foldedGlob, "/"), "/")
	if hasSlash {
		b.WriteString("^")
	} else {
		// Basename-level glob (like `*.mat` or `*paketi*`): match either whole path or after a `/`
		b.WriteString("(?:^|/)")
	}

	runes := []rune(foldedGlob)
	for i := 0; i < len(runes); i++ {
		c := runes[i]
		switch c {
		case '*':
			if i+1 < len(runes) && runes[i+1] == '*' {
				if i+2 < len(runes) && runes[i+2] == '/' {
					b.WriteString("(?:.+/)?")
					i += 2
				} else {
					b.WriteString(".*")
					i++
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}

	re, err := regexp.Compile(b.String())
	if err != nil {
		return nil
	}
	return re
}

func formatCountHint(count int, noun string, untracked bool, ignored bool) string {
	if count > 0 {
		plural := noun
		if count != 1 {
			if strings.HasSuffix(noun, "y") {
				plural = strings.TrimSuffix(noun, "y") + "ies"
			} else {
				plural = noun + "s"
			}
		}
		return fmt.Sprintf("%d %s", count, plural)
	}
	if untracked {
		return "untracked"
	}
	if ignored {
		return "ignored"
	}
	return ""
}

type scoredSuggestion struct {
	item  PathSuggestion
	score int
}

// QueryRepoSuggestions returns ranked path, directory, or glob suggestions for the
// given query token across the ENTIRE repository (50k+ files included without truncation).
// Empty query returns an empty slice.
func QueryRepoSuggestions(repoPath, rawQuery string) ([]PathSuggestion, error) {
	q := strings.TrimSpace(rawQuery)
	if q == "" {
		return []PathSuggestion{}, nil
	}

	idx, err := getOrBuildIndex(repoPath)
	if err != nil {
		return nil, err
	}

	// Strip leading gitignore modifiers (`!` and leading `/`) if caller passed them.
	q = strings.TrimPrefix(q, "!")
	q = strings.TrimPrefix(q, "/")
	if q == "" {
		return []PathSuggestion{}, nil
	}

	foldedQ := foldSearch(q)
	var scored []scoredSuggestion
	seen := make(map[string]bool, 128)

	addCandidate := func(s PathSuggestion, score int) {
		if seen[s.InsertText] {
			return
		}
		seen[s.InsertText] = true
		scored = append(scored, scoredSuggestion{item: s, score: score})
	}

	// ---- Mode 1: Wildcard / Glob query (`*`, `**`, `?`, `[...]`) ----
	if hasGlobMeta(q) {
		// 1A. Suggest matching `*.ext` wildcard rules from the repo (e.g. `*`, `*.`, `*.m`, `**/*.m`).
		extFilter := ""
		useDoubleStarExt := false
		if q == "*" || q == "*." {
			extFilter = "."
		} else if strings.HasPrefix(foldedQ, "*.") && !strings.Contains(foldedQ[2:], "/") {
			extFilter = strings.TrimSuffix(foldedQ[1:], "*")
		} else if strings.HasPrefix(foldedQ, "**/*.") && !strings.Contains(foldedQ[5:], "/") {
			extFilter = strings.TrimSuffix(foldedQ[4:], "*")
			useDoubleStarExt = true
		}
		if extFilter != "" {
			for _, st := range idx.exts {
				if strings.HasPrefix(st.ext, extFilter) || (extFilter == "." && st.ext != "") {
					pat := st.pattern
					if useDoubleStarExt {
						pat = "**/" + st.pattern
					}
					sc := 220
					if st.ext == extFilter {
						sc = 250
					}
					if st.untracked {
						sc += 10
					}
					addCandidate(PathSuggestion{
						Label:      pat,
						InsertText: pat,
						Kind:       "pattern",
						Untracked:  st.untracked,
						Hint:       formatCountHint(st.count, "file", st.untracked, false),
					}, sc)
				}
			}
		}

		// 1B. Suggest `**/<dirname>/` or `*<name>*` patterns when typing `**/...` or `*...`
		if strings.HasPrefix(foldedQ, "**/") {
			sub := strings.TrimSuffix(strings.TrimPrefix(foldedQ, "**/"), "/")
			sub = strings.ReplaceAll(sub, "*", "")
			for _, bs := range idx.basenames {
				bFold := foldSearch(bs.name)
				if sub == "" || strings.HasPrefix(bFold, sub) || strings.Contains(bFold, sub) {
					pat := "**/" + bs.name
					if bs.isDir {
						pat += "/"
					}
					sc := 190
					if sub != "" && strings.HasPrefix(bFold, sub) {
						sc = 230
					}
					noun := "file"
					if bs.isDir {
						noun = "folder"
					}
					addCandidate(PathSuggestion{
						Label:      pat,
						InsertText: pat,
						Kind:       "pattern",
						Untracked:  bs.untracked,
						Hint:       formatCountHint(bs.count, noun, bs.untracked, false),
					}, sc)
					if len(scored) >= 35 {
						break
					}
				}
			}
		}

		// 1C. Match actual repository files and directories against the glob!
		if re := compileGlobMatcher(foldedQ); re != nil {
			matchedFiles := 0
			for _, e := range idx.entries {
				target := strings.TrimSuffix(e.folded, "/")
				if !re.MatchString(target) {
					continue
				}
				sc := 150 - minInt(25, e.depth*2)
				if e.kind == "dir" {
					sc += 12
				}
				if e.untracked {
					sc += 10
				}
				addCandidate(PathSuggestion{
					Label:      e.path,
					InsertText: e.path,
					Kind:       e.kind,
					Untracked:  e.untracked,
					Ignored:    e.ignored,
					Hint:       formatCountHint(0, "", e.untracked, e.ignored),
				}, sc)
				matchedFiles++
				if matchedFiles >= 80 {
					break
				}
			}
		}

		sort.Slice(scored, func(i, j int) bool {
			if scored[i].score != scored[j].score {
				return scored[i].score > scored[j].score
			}
			return scored[i].item.Label < scored[j].item.Label
		})
		return takeSuggestions(scored, maxQueryResults), nil
	}

	// ---- Mode 2: Directory & Path Search across the entire repository ----
	// Determine if the whole line points to (or sits inside) a directory so we open that directory's contents!
	var browseDir string // directory prefix ending with "/", e.g. "Assets/Harita/"
	var childFilter string

	foldedNoSlash := strings.TrimSuffix(foldedQ, "/")
	var matchedDir *indexedEntry
	if !strings.HasSuffix(q, "/") {
		targetDirFold := foldedNoSlash + "/"
		for i := range idx.entries {
			if idx.entries[i].kind == "dir" && idx.entries[i].folded == targetDirFold {
				matchedDir = &idx.entries[i]
				break
			}
		}
	}

	if strings.HasSuffix(q, "/") {
		browseDir = q
		childFilter = ""
	} else if matchedDir != nil {
		// Exact directory name without trailing slash yet (e.g. "frontend" or "assets/harita"):
		// surface the directory itself AND open its children right below!
		addCandidate(PathSuggestion{
			Label:      matchedDir.path,
			InsertText: matchedDir.path,
			Kind:       "dir",
			Untracked:  matchedDir.untracked,
			Ignored:    matchedDir.ignored,
			Hint:       formatCountHint(0, "", matchedDir.untracked, matchedDir.ignored),
		}, 300)
		browseDir = matchedDir.path
		childFilter = ""
	} else if slashIdx := strings.LastIndexByte(q, '/'); slashIdx != -1 {
		browseDir = q[:slashIdx+1]
		childFilter = foldSearch(q[slashIdx+1:])
	}

	// If browsing inside a specific directory (including ignored ones on disk like Library/),
	// merge direct disk entries so subfolders/files inside ignored folders are never missing!
	if browseDir != "" {
		foldedBrowse := foldSearch(browseDir)
		// Resolve canonical case of browseDir if it matches an indexed directory case-insensitively.
		actualDir := browseDir
		for _, e := range idx.entries {
			if e.kind == "dir" && e.folded == foldedBrowse {
				actualDir = e.path
				break
			}
		}

		for _, child := range readDiskDirEntries(idx.root, actualDir, idx) {
			if childFilter != "" && !strings.HasPrefix(child.baseFold, childFilter) && !strings.Contains(child.baseFold, childFilter) {
				continue
			}
			sc := 260
			if childFilter != "" && !strings.HasPrefix(child.baseFold, childFilter) {
				sc = 220
			}
			if child.kind == "dir" {
				sc += 8
			}
			if child.untracked {
				sc += 10
			}
			addCandidate(PathSuggestion{
				Label:      child.path,
				InsertText: child.path,
				Kind:       child.kind,
				Untracked:  child.untracked,
				Ignored:    child.ignored,
				Hint:       formatCountHint(0, "", child.untracked, child.ignored),
			}, sc)
		}
	}

	foldedBrowse := foldSearch(browseDir)
	for _, e := range idx.entries {
		sc := -1

		// Direct child of the line's target directory: highest priority!
		if foldedBrowse != "" && e.parentFold == foldedBrowse {
			if childFilter == "" {
				sc = 260
			} else if strings.HasPrefix(e.baseFold, childFilter) {
				sc = 265
			} else if strings.Contains(e.baseFold, childFilter) {
				sc = 225
			}
		}

		if sc < 0 {
			switch {
			case e.folded == foldedNoSlash || e.folded == foldedQ:
				sc = 290
			case strings.HasPrefix(e.folded, foldedQ):
				sc = 200 - minInt(30, e.depth*3)
			case e.baseFold == foldedNoSlash:
				sc = 190 - minInt(25, e.depth*2)
			case strings.HasPrefix(e.baseFold, foldedNoSlash):
				sc = 170 - minInt(25, e.depth*2)
			case strings.Contains(e.baseFold, foldedNoSlash):
				sc = 135 - minInt(25, e.depth*2)
			case strings.Contains(e.folded, foldedQ):
				sc = 105 - minInt(25, e.depth*2)
			}
		}

		if sc < 0 {
			continue
		}
		if e.kind == "dir" {
			sc += 6
		}
		if e.untracked {
			sc += 10
		}

		addCandidate(PathSuggestion{
			Label:      e.path,
			InsertText: e.path,
			Kind:       e.kind,
			Untracked:  e.untracked,
			Ignored:    e.ignored,
			Hint:       formatCountHint(0, "", e.untracked, e.ignored),
		}, sc)
	}

	// Also include matching `*.ext` pattern if user typed an extension name like "csproj" or ".mat"
	extQ := strings.TrimPrefix(foldedNoSlash, ".")
	if !strings.Contains(foldedQ, "/") && len(extQ) >= 2 {
		for _, st := range idx.exts {
			if strings.HasPrefix(strings.TrimPrefix(st.ext, "."), extQ) {
				addCandidate(PathSuggestion{
					Label:      st.pattern,
					InsertText: st.pattern,
					Kind:       "pattern",
					Untracked:  st.untracked,
					Hint:       formatCountHint(st.count, "file", st.untracked, false),
				}, 160)
			}
		}
	}

	sort.Slice(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		return scored[i].item.Label < scored[j].item.Label
	})

	return takeSuggestions(scored, maxQueryResults), nil
}

func takeSuggestions(scored []scoredSuggestion, limit int) []PathSuggestion {
	if len(scored) > limit {
		scored = scored[:limit]
	}
	out := make([]PathSuggestion, len(scored))
	for i := range scored {
		out[i] = scored[i].item
	}
	return out
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
