package git

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Operation labels reported by WorkingStatus.Operation and ConflictState.Operation.
const (
	OperationNone   = ""
	OperationMerge  = "merge"
	OperationRebase = "rebase"
	// OperationCherryPick is a cherry-pick stopped on a conflict.
	OperationCherryPick = "cherry-pick"
	// OperationUnmerged marks unresolved conflict entries without a merge,
	// rebase or cherry-pick in progress (for example after `git stash pop`).
	OperationUnmerged = "unmerged"
)

// maxConflictTextBytes caps how much of a conflicted text file is loaded into
// memory and sent to the UI. Larger text files are flagged TooLargeText
// instead; binary and 3D assets never load at all (their sizes come from git
// object headers).
const maxConflictTextBytes = 2 * 1024 * 1024

// conflictMarker is the line git writes before the local version of a conflict.
const conflictMarker = "<<<<<<<"

// ConflictState describes a merge/rebase/cherry-pick in progress that has
// conflicts to resolve. Files lists the unmerged paths; Operation is "" when
// no operation is in progress.
type ConflictState struct {
	Operation      string         `json:"operation"`
	OursLabel      string         `json:"oursLabel"`      // e.g. "HEAD (main)"
	TheirsLabel    string         `json:"theirsLabel"`    // e.g. "origin/main (a1b2c3d)"
	DefaultMessage string         `json:"defaultMessage"` // MERGE_MSG content
	Files          []ConflictFile `json:"files"`
}

// ConflictSideMeta describes one side of a conflicted file: whether it exists,
// its blob size, and the last commit that touched it on that side.
type ConflictSideMeta struct {
	Exists    bool   `json:"exists"`
	Size      int64  `json:"size"`
	Hash      string `json:"hash"`
	Author    string `json:"author"`
	Timestamp int64  `json:"timestamp"`
	Subject   string `json:"subject"`
}

// ConflictFile is one unmerged path with everything the file list needs: the
// conflict code and kind, whether it is binary and which asset category it
// belongs to, and the sizes of every side. Sizes are read from git object
// headers (`cat-file --batch-check`), so a gigabyte .blend never loads.
type ConflictFile struct {
	Path          string `json:"path"`
	Code          string `json:"code"`         // "UU", "AA", "DU", "UD", "AU", "UA", "DD"
	ConflictKind  string `json:"conflictKind"` // "both_modified", "deleted_by_us", ...
	IsBinary      bool   `json:"isBinary"`
	AssetCategory string `json:"assetCategory"` // "3d", "image", "design", "audio_video", "engine", "binary", "text"
	BaseExists    bool   `json:"baseExists"`
	BaseSize      int64  `json:"baseSize"`
	OursExists    bool   `json:"oursExists"`
	OursSize      int64  `json:"oursSize"`
	TheirsExists  bool   `json:"theirsExists"`
	TheirsSize    int64  `json:"theirsSize"`
	WorktreeSize  int64  `json:"worktreeSize"`
	MarkerCount   int    `json:"markerCount"`
}

// ConflictFileDetail is everything the resolution view needs for one file:
// side metadata, text contents (empty for binaries and oversized text), the
// working copy with its conflict markers, and the Ours-vs-Theirs diff.
type ConflictFileDetail struct {
	File            ConflictFile     `json:"file"`
	OursMeta        ConflictSideMeta `json:"oursMeta"`
	TheirsMeta      ConflictSideMeta `json:"theirsMeta"`
	OursContent     string           `json:"oursContent"`     // empty when IsBinary
	TheirsContent   string           `json:"theirsContent"`   // empty when IsBinary
	BaseContent     string           `json:"baseContent"`     // empty when IsBinary
	WorktreeContent string           `json:"worktreeContent"` // current file with <<<<<<< markers
	UnifiedDiff     string           `json:"unifiedDiff"`     // Ours vs Theirs (or Base vs the surviving side)
	TooLargeText    bool             `json:"tooLargeText"`    // > 2 MB text guard
}

// assetCategory maps a file extension to the UI category of the asset. Every
// known category here is binary content; unknown extensions are classified by
// scanning for a NUL byte instead.
var assetCategory = map[string]string{
	// 3D models and scenes
	".blend": "3d", ".fbx": "3d", ".glb": "3d", ".gltf": "3d", ".obj": "3d",
	".mtl": "3d", ".usd": "3d", ".usda": "3d", ".usdc": "3d", ".usdz": "3d",
	".ma": "3d", ".mb": "3d", ".max": "3d", ".c4d": "3d", ".abc": "3d",
	// Engine assets
	".uasset": "engine", ".umap": "engine",
	// Design and texture sources
	".psd": "design", ".psb": "design", ".ai": "design", ".eps": "design", ".sketch": "design",
	// Images
	".png": "image", ".jpg": "image", ".jpeg": "image", ".tga": "image", ".exr": "image",
	".hdr": "image", ".tif": "image", ".tiff": "image", ".bmp": "image", ".webp": "image",
	// Audio and video
	".wav": "audio_video", ".mp3": "audio_video", ".ogg": "audio_video", ".flac": "audio_video",
	".aiff": "audio_video", ".aac": "audio_video", ".m4a": "audio_video",
	".mp4": "audio_video", ".mov": "audio_video", ".avi": "audio_video", ".mkv": "audio_video", ".webm": "audio_video",
}

// GetConflictState describes the conflict resolution work in progress: the
// operation, the ours/theirs labels, the default merge message and every
// unmerged file with its sizes. It never loads file content.
func GetConflictState(repoPath string) (ConflictState, error) {
	dir, err := repoDir(repoPath)
	if err != nil {
		return ConflictState{Files: []ConflictFile{}}, err
	}
	operation := detectOperation(dir)
	entries, order, err := unmergedEntries(dir)
	if err != nil {
		return ConflictState{Files: []ConflictFile{}}, err
	}
	if operation == "" && len(order) > 0 {
		operation = OperationUnmerged
	}
	state := ConflictState{Operation: operation, Files: []ConflictFile{}}
	if operation == OperationNone && len(order) == 0 {
		return state, nil
	}

	state.OursLabel, state.TheirsLabel = conflictLabels(dir, operation)
	state.DefaultMessage = conflictDefaultMessage(dir)
	state.Files = buildConflictFiles(dir, entries, order)
	return state, nil
}

// GetConflictFileDetail returns everything the resolution view needs for one
// conflicted file. Text contents are capped at maxConflictTextBytes; binaries
// and oversized text come back without content (TooLargeText flags the latter).
func GetConflictFileDetail(repoPath, filePath string) (ConflictFileDetail, error) {
	dir, err := repoDir(repoPath)
	if err != nil {
		return ConflictFileDetail{}, err
	}
	rel, err := safeRepoPath(filePath)
	if err != nil {
		return ConflictFileDetail{}, err
	}
	entries, _, err := unmergedEntries(dir)
	if err != nil {
		return ConflictFileDetail{}, err
	}
	operation := detectOperation(dir)
	if operation == OperationNone {
		operation = OperationUnmerged
	}
	stages := entries[rel]
	if len(stages) == 0 {
		if operation == OperationUnmerged || operation == OperationNone {
			return ConflictFileDetail{}, fmt.Errorf("no conflict found for %q", rel)
		}
		// Already resolved and staged during an active merge/rebase/cherry-pick:
		// reconstruct Ours (HEAD) and Theirs (theirsRef) so the user can still
		// inspect differences or switch sides.
		stages = stagesFromOperationRefs(dir, rel, operation)
		if len(stages) == 0 {
			return ConflictFileDetail{}, fmt.Errorf("no conflict found for %q", rel)
		}
	}

	detail := ConflictFileDetail{}
	detail.File = conflictFileFrom(dir, rel, stages, blobSizes(dir, []string{stages[1], stages[2], stages[3]}))

	ref := theirsRef(operation)
	detail.OursMeta = sideMeta(dir, stages[2], detail.File.OursSize, "HEAD", rel)
	detail.TheirsMeta = sideMeta(dir, stages[3], detail.File.TheirsSize, ref, rel)

	if !detail.File.IsBinary {
		var tooLarge bool
		if detail.OursContent, tooLarge = readConflictBlob(dir, stages[2]); tooLarge {
			detail.TooLargeText = true
		}
		if detail.TheirsContent, tooLarge = readConflictBlob(dir, stages[3]); tooLarge {
			detail.TooLargeText = true
		}
		if detail.BaseContent, tooLarge = readConflictBlob(dir, stages[1]); tooLarge {
			detail.TooLargeText = true
		}
		if detail.WorktreeContent, tooLarge = readWorktreeCapped(dir, rel); tooLarge {
			detail.TooLargeText = true
		}
		detail.UnifiedDiff = conflictDiff(dir, rel, stages)
	}
	return detail, nil
}

// ResolveConflictSide takes one side of a conflicted file and stages it as
// resolved: the side's version is checked out (`git checkout --ours/--theirs`),
// or when the chosen side deleted the file the deletion is staged
// (`git rm -f`), because checking out a deleted side would fail.
func ResolveConflictSide(repoPath, filePath, side string) error {
	dir, err := repoDir(repoPath)
	if err != nil {
		return err
	}
	rel, err := safeRepoPath(filePath)
	if err != nil {
		return err
	}
	if side != "ours" && side != "theirs" {
		return fmt.Errorf("unknown side %q (want \"ours\" or \"theirs\")", side)
	}
	entries, _, err := unmergedEntries(dir)
	if err != nil {
		return err
	}
	stages := entries[rel]
	operation := detectOperation(dir)
	if len(stages) == 0 {
		if operation == OperationNone {
			return fmt.Errorf("no conflict found for %q", rel)
		}
		ref := "HEAD"
		if side == "theirs" {
			ref = theirsRef(operation)
		}
		if ref == "" {
			return fmt.Errorf("no conflict found for %q", rel)
		}
		var runErr error
		if blobHashAt(dir, ref, rel) == "" {
			_, runErr = runGit(dir, "rm", "-f", "--", rel)
		} else if _, err := runGit(dir, "checkout", ref, "--", rel); err != nil {
			runErr = err
		} else {
			_, runErr = runGit(dir, "add", "--", rel)
		}
		return repoErr(dir, runErr)
	}

	stage := 2
	flag := "--ours"
	if side == "theirs" {
		stage = 3
		flag = "--theirs"
	}
	var runErr error
	if stages[stage] == "" {
		// The chosen side deleted the file: stage the deletion instead.
		_, runErr = runGit(dir, "rm", "-f", "--", rel)
	} else if _, err := runGit(dir, "checkout", flag, "--", rel); err != nil {
		runErr = err
	} else {
		_, runErr = runGit(dir, "add", "--", rel)
	}
	return repoErr(dir, runErr)
}

// SaveConflictResolution writes hand-edited content to a conflicted file,
// keeping its existing permissions, and stages it as resolved.
func SaveConflictResolution(repoPath, filePath, content string) error {
	dir, err := repoDir(repoPath)
	if err != nil {
		return err
	}
	rel, err := safeRepoPath(filePath)
	if err != nil {
		return err
	}
	entries, _, err := unmergedEntries(dir)
	if err != nil {
		return err
	}
	if len(entries[rel]) == 0 && detectOperation(dir) == OperationNone {
		return fmt.Errorf("no conflict found for %q", rel)
	}
	abs := filepath.Join(dir, filepath.FromSlash(rel))
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(abs); err == nil {
		mode = fi.Mode().Perm()
	}
	if err := os.WriteFile(abs, []byte(content), mode); err != nil {
		return fmt.Errorf("cannot write %s: %w", rel, err)
	}
	_, err = runGit(dir, "add", "--", rel)
	return repoErr(dir, err)
}

// CompleteMerge finishes the in-progress operation once every conflict is
// resolved and staged: `git commit` for a merge (with message when given,
// MERGE_MSG otherwise), `git rebase --continue` or
// `git cherry-pick --continue` for those, both without opening an editor.
func CompleteMerge(repoPath, message string) (string, error) {
	dir, err := repoDir(repoPath)
	if err != nil {
		return "", err
	}
	operation := detectOperation(dir)
	entries, _, err := unmergedEntries(dir)
	if err != nil {
		return "", err
	}
	if len(entries) > 0 {
		n := len(entries)
		word := "files"
		if n == 1 {
			word = "file"
		}
		return "", fmt.Errorf("%d conflict %s still unresolved", n, word)
	}
	switch operation {
	case OperationMerge:
		if msg := strings.TrimSpace(message); msg != "" {
			return runGit(dir, "commit", "-m", msg)
		}
		return runGit(dir, "commit", "--no-edit")
	case OperationRebase:
		// A resolution that keeps both sides identical leaves nothing to
		// commit; git then refuses --continue and suggests --skip.
		if stagedTreeMatchesHead(dir) {
			if _, err := runGitEnv(dir, "rebase", "--skip"); err != nil {
				return "", err
			}
			return "Skipped the empty rebase step", nil
		}
		return runGitEnv(dir, "rebase", "--continue")
	case OperationCherryPick:
		if stagedTreeMatchesHead(dir) {
			if _, err := runGitEnv(dir, "cherry-pick", "--skip"); err != nil {
				return "", err
			}
			return "The cherry-picked changes were already present; skipped the empty pick", nil
		}
		return runGitEnv(dir, "cherry-pick", "--continue")
	case OperationUnmerged:
		return "", fmt.Errorf("no merge to complete: the conflicts are resolved, commit the staged files normally")
	default:
		return "", fmt.Errorf("no merge, rebase or cherry-pick in progress")
	}
}

// stagedTreeMatchesHead reports whether the index equals HEAD, meaning the
// conflict resolution left nothing new to commit (an empty cherry-pick or
// rebase step).
func stagedTreeMatchesHead(dir string) bool {
	return exec.Command("git", "-C", dir, "diff", "--cached", "--quiet", "HEAD").Run() == nil
}

// AbortMerge cancels the in-progress merge, rebase or cherry-pick and returns
// the branch to its state before the operation started.
func AbortMerge(repoPath string) error {
	dir, err := repoDir(repoPath)
	if err != nil {
		return err
	}
	var runErr error
	switch detectOperation(dir) {
	case OperationMerge:
		_, runErr = runGit(dir, "merge", "--abort")
	case OperationRebase:
		_, runErr = runGit(dir, "rebase", "--abort")
	case OperationCherryPick:
		_, runErr = runGit(dir, "cherry-pick", "--abort")
	default:
		return fmt.Errorf("no merge, rebase or cherry-pick to abort")
	}
	return repoErr(dir, runErr)
}

// detectOperation reports the merge-like operation in progress: "merge",
// "rebase", "cherry-pick" or "". It resolves the git directory with
// `git rev-parse --absolute-git-dir` — so linked worktrees work too — and then
// checks the operation markers on disk without starting another git process.
func detectOperation(dir string) string {
	gitDir, err := runGit(dir, "rev-parse", "--absolute-git-dir")
	if err != nil || strings.TrimSpace(gitDir) == "" {
		return ""
	}
	gitDir = strings.TrimSpace(gitDir)
	// MERGE_HEAD only exists for merges; cherry-picks write CHERRY_PICK_HEAD
	// and rebases create rebase-merge or rebase-apply.
	if fileExists(filepath.Join(gitDir, "MERGE_HEAD")) {
		return OperationMerge
	}
	if dirExists(filepath.Join(gitDir, "rebase-merge")) || dirExists(filepath.Join(gitDir, "rebase-apply")) {
		return OperationRebase
	}
	if fileExists(filepath.Join(gitDir, "CHERRY_PICK_HEAD")) {
		return OperationCherryPick
	}
	return ""
}

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}

func dirExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// unmergedEntries returns the unmerged index entries grouped by path, in
// first-seen order: path -> stage (1=base, 2=ours, 3=theirs) -> blob hash.
func unmergedEntries(dir string) (map[string]map[int]string, []string, error) {
	cmd := exec.Command("git", "-C", dir, "ls-files", "-u", "-z")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, nil, fmt.Errorf("%s", msg)
		}
		return nil, nil, fmt.Errorf("git ls-files -u failed: %w", err)
	}
	res := map[string]map[int]string{}
	var order []string
	// With -z every record is "mode hash stage<TAB>path" followed by NUL.
	for _, rec := range strings.Split(stdout.String(), "\x00") {
		rec = strings.TrimRight(rec, "\n")
		if rec == "" {
			continue
		}
		meta, path, found := strings.Cut(rec, "\t")
		if !found {
			continue
		}
		// "mode hash stage"; older git layouts may insert the object type, so
		// read the hash and stage from the end of the field list.
		fields := strings.Fields(meta)
		if len(fields) < 3 {
			continue
		}
		var stage int
		if _, err := fmt.Sscanf(fields[len(fields)-1], "%d", &stage); err != nil || stage < 1 || stage > 3 {
			continue
		}
		stages := res[path]
		if stages == nil {
			stages = map[int]string{}
			res[path] = stages
			order = append(order, path)
		}
		stages[stage] = fields[len(fields)-2]
	}
	return res, order, nil
}

// conflictCode maps the set of index stages git recorded for a path to the
// two-letter porcelain code `git status` shows for it.
func conflictCode(stages map[int]string) string {
	base, ours, theirs := stages[1] != "", stages[2] != "", stages[3] != ""
	switch {
	case base && ours && theirs:
		return "UU" // both modified
	case ours && theirs:
		return "AA" // both added
	case base && ours && !theirs:
		return "UD" // deleted by them
	case base && theirs && !ours:
		return "DU" // deleted by us
	case ours && !base && !theirs:
		return "AU" // added by us
	case theirs && !base && !ours:
		return "UA" // added by them
	case base && !ours && !theirs:
		return "DD" // both deleted
	}
	return "UU"
}

// conflictKind names the conflict code in words for the UI badges.
func conflictKind(code string) string {
	switch code {
	case "UU":
		return "both_modified"
	case "AA":
		return "both_added"
	case "DD":
		return "both_deleted"
	case "AU":
		return "added_by_us"
	case "UA":
		return "added_by_them"
	case "UD":
		return "deleted_by_them"
	case "DU":
		return "deleted_by_us"
	}
	return "unknown"
}

// buildConflictFiles turns unmerged entries into list metadata, reading every
// side's size in one `cat-file --batch-check` round trip.
func buildConflictFiles(dir string, entries map[string]map[int]string, order []string) []ConflictFile {
	var hashes []string
	for _, p := range order {
		for _, stage := range []int{1, 2, 3} {
			if h := entries[p][stage]; h != "" {
				hashes = append(hashes, h)
			}
		}
	}
	sizes := blobSizes(dir, hashes)
	files := make([]ConflictFile, 0, len(order))
	for _, p := range order {
		files = append(files, conflictFileFrom(dir, p, entries[p], sizes))
	}
	return files
}

func conflictFileFrom(dir, path string, stages map[int]string, sizes map[string]int64) ConflictFile {
	code := conflictCode(stages)
	f := ConflictFile{Path: path, Code: code, ConflictKind: conflictKind(code)}
	f.BaseExists = stages[1] != ""
	f.BaseSize = sizes[stages[1]]
	f.OursExists = stages[2] != ""
	f.OursSize = sizes[stages[2]]
	f.TheirsExists = stages[3] != ""
	f.TheirsSize = sizes[stages[3]]
	abs := filepath.Join(dir, filepath.FromSlash(path))
	if fi, err := os.Stat(abs); err == nil {
		f.WorktreeSize = fi.Size()
	}
	f.IsBinary, f.AssetCategory = classifyFile(dir, path, stages, f.WorktreeSize > 0)
	if !f.IsBinary && f.WorktreeSize > 0 {
		f.MarkerCount = markerCount(abs)
	}
	return f
}

// classifyFile decides whether a conflicted file is binary and which asset
// category it belongs to: known extensions win, otherwise the first 8 KB of
// the working copy (or of a side blob) is scanned for a NUL byte.
func classifyFile(dir, path string, stages map[int]string, worktreeExists bool) (isBinary bool, category string) {
	if cat, ok := assetCategory[strings.ToLower(filepath.Ext(path))]; ok {
		return true, cat
	}
	if worktreeExists && peekBinaryFile(filepath.Join(dir, filepath.FromSlash(path))) {
		return true, "binary"
	}
	// One side blob is enough: sides differ in content, not in kind.
	for _, stage := range []int{2, 3} {
		if h := stages[stage]; h != "" {
			if peekBinaryBlob(dir, h) {
				return true, "binary"
			}
			break
		}
	}
	return false, "text"
}

// peekBinaryFile reports whether the first 8 KB of a file contain a NUL byte,
// the standard heuristic for binary content.
func peekBinaryFile(abs string) bool {
	f, err := os.Open(abs)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, 8192)
	n, _ := f.Read(buf)
	return bytes.IndexByte(buf[:n], 0) >= 0
}

// peekBinaryBlob reports whether the first 8 KB of a blob contain a NUL byte.
// Reading stops after the window and the git process is killed, so a huge
// asset is never buffered into memory.
func peekBinaryBlob(dir, hash string) bool {
	cmd := exec.Command("git", "-C", dir, "cat-file", "blob", hash)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return false
	}
	if err := cmd.Start(); err != nil {
		return false
	}
	buf := make([]byte, 8192)
	n, _ := stdout.Read(buf)
	_ = cmd.Process.Kill()
	_, _ = io.Copy(io.Discard, stdout)
	_ = cmd.Wait()
	return bytes.IndexByte(buf[:n], 0) >= 0
}

// markerCount counts conflict marker lines in the working copy, reading at
// most maxConflictTextBytes.
func markerCount(abs string) int {
	f, err := os.Open(abs)
	if err != nil {
		return 0
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxConflictTextBytes))
	if err != nil {
		return 0
	}
	return strings.Count(string(data), conflictMarker)
}

// blobSizes returns the size of each listed blob without loading its content:
// `git cat-file --batch-check` reads sizes from object headers only. Missing
// blobs are simply absent from the result.
func blobSizes(dir string, hashes []string) map[string]int64 {
	uniq := map[string]bool{}
	var list []string
	for _, h := range hashes {
		if h == "" || uniq[h] {
			continue
		}
		uniq[h] = true
		list = append(list, h)
	}
	sizes := map[string]int64{}
	if len(list) == 0 {
		return sizes
	}
	cmd := exec.Command("git", "-C", dir, "cat-file", "--batch-check")
	cmd.Stdin = strings.NewReader(strings.Join(list, "\n") + "\n")
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	// A missing object makes cat-file exit non-zero; the lines it printed are
	// still valid, so the error is ignored.
	_ = cmd.Run()
	for _, line := range strings.Split(stdout.String(), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 || fields[1] == "missing" {
			continue
		}
		var size int64
		if _, err := fmt.Sscanf(fields[2], "%d", &size); err == nil {
			sizes[fields[0]] = size
		}
	}
	return sizes
}

// theirsRef returns the revision the "theirs" side of an operation comes from.
func theirsRef(operation string) string {
	switch operation {
	case OperationMerge:
		return "MERGE_HEAD"
	case OperationCherryPick:
		return "CHERRY_PICK_HEAD"
	case OperationRebase:
		return "REBASE_HEAD"
	}
	return ""
}

func blobHashAt(dir, ref, rel string) string {
	if ref == "" {
		return ""
	}
	out, err := runGit(dir, "rev-parse", "-q", "--verify", ref+":"+rel)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

func stagesFromOperationRefs(dir, rel, operation string) map[int]string {
	stages := map[int]string{}
	if h := blobHashAt(dir, "HEAD", rel); h != "" {
		stages[2] = h
	}
	if h := blobHashAt(dir, theirsRef(operation), rel); h != "" {
		stages[3] = h
	}
	if len(stages) == 0 {
		return nil
	}
	return stages
}

// conflictLabels builds the human-readable "ours"/"theirs" labels shown in the
// conflict header, e.g. "HEAD (main)" and "origin/main (a1b2c3d)".
func conflictLabels(dir, operation string) (string, string) {
	ours := "HEAD"
	if b, err := runGit(dir, "rev-parse", "--abbrev-ref", "HEAD"); err == nil {
		if b = strings.TrimSpace(b); b != "" && b != "HEAD" {
			ours = fmt.Sprintf("HEAD (%s)", b)
		}
	}
	theirs := "incoming changes"
	if operation == OperationUnmerged {
		theirs = "stashed changes"
	}
	if ref := theirsRef(operation); ref != "" {
		if short, err := runGit(dir, "rev-parse", "--short", ref); err == nil {
			if short = strings.TrimSpace(short); short != "" {
				name := short
				if n, err := runGit(dir, "name-rev", "--name-only", ref); err == nil {
					if n = strings.TrimSpace(n); n != "" && n != "undefined" && !strings.HasPrefix(n, "*") {
						name = n
					}
				}
				if name != short {
					theirs = fmt.Sprintf("%s (%s)", name, short)
				} else {
					theirs = short
				}
			}
		}
	}
	return ours, theirs
}

// conflictDefaultMessage returns MERGE_MSG (which merges and cherry-picks
// both write), trimmed, or "" when there is none.
func conflictDefaultMessage(dir string) string {
	gitDir, err := runGit(dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(strings.TrimSpace(gitDir), "MERGE_MSG"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// sideMeta describes one side of a conflicted file: the last commit that
// touched the path at ref ("" skips the commit lookup).
func sideMeta(dir, hash string, size int64, ref, path string) ConflictSideMeta {
	m := ConflictSideMeta{Exists: hash != "", Size: size, Hash: hash}
	if hash == "" || ref == "" {
		return m
	}
	out, err := runGit(dir, "log", "-1", "--format=%H%n%an%n%at%n%s", ref, "--", path)
	if err != nil {
		return m
	}
	parts := strings.SplitN(strings.TrimRight(out, "\n"), "\n", 4)
	if len(parts) >= 1 && parts[0] != "" {
		m.Hash = parts[0]
	}
	if len(parts) >= 2 {
		m.Author = parts[1]
	}
	if len(parts) >= 3 {
		fmt.Sscanf(parts[2], "%d", &m.Timestamp)
	}
	if len(parts) >= 4 {
		m.Subject = parts[3]
	}
	return m
}

// readConflictBlob returns a blob's content when it is small enough to send
// to the UI; oversized text is flagged instead of loaded.
func readConflictBlob(dir, hash string) (content string, tooLarge bool) {
	if hash == "" {
		return "", false
	}
	sizes := blobSizes(dir, []string{hash})
	if size, ok := sizes[hash]; ok && size > maxConflictTextBytes {
		return "", true
	}
	// cat-file output must not be trimmed: trailing newlines are content.
	cmd := exec.Command("git", "-C", dir, "cat-file", "blob", hash)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", false
	}
	return stdout.String(), false
}

// readWorktreeCapped returns a working copy's content when it is small enough
// to send to the UI.
func readWorktreeCapped(dir, rel string) (content string, tooLarge bool) {
	abs := filepath.Join(dir, filepath.FromSlash(rel))
	fi, err := os.Stat(abs)
	if err != nil {
		return "", false
	}
	if fi.Size() > maxConflictTextBytes {
		return "", true
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return "", false
	}
	return string(data), false
}

// conflictDiff builds the Ours-vs-Theirs comparison. When both sides exist it
// diffs them directly; for delete/modify conflicts it diffs the base against
// the surviving side, which is what actually changed there.
func conflictDiff(dir, rel string, stages map[int]string) string {
	var args []string
	switch {
	case stages[2] != "" && stages[3] != "":
		args = []string{"diff", "--no-color", ":2:" + rel, ":3:" + rel}
	case stages[1] != "" && stages[2] != "":
		args = []string{"diff", "--no-color", ":1:" + rel, ":2:" + rel}
	case stages[1] != "" && stages[3] != "":
		args = []string{"diff", "--no-color", ":1:" + rel, ":3:" + rel}
	default:
		return ""
	}
	// git diff exits 1 when the blobs differ, which is the normal case.
	out, _ := runGitDiffCapped(dir, true, args...)
	return out
}

// safeRepoPath rejects absolute paths and ".." segments so a conflict path
// coming from the UI can never read, write or stage outside the repository.
func safeRepoPath(p string) (string, error) {
	clean := strings.TrimSpace(filepath.ToSlash(p))
	if clean == "" || clean == "." || clean == "/" || strings.HasPrefix(clean, "/") || filepath.IsAbs(p) {
		return "", fmt.Errorf("invalid repository path %q", p)
	}
	for _, seg := range strings.Split(clean, "/") {
		if seg == ".." {
			return "", fmt.Errorf("invalid repository path %q", p)
		}
	}
	return clean, nil
}

// runGitEnv runs git with extra environment variables (GIT_EDITOR=true keeps
// rebase/cherry-pick continue from opening an editor).
func runGitEnv(dir string, args ...string) (string, error) {
	cmdArgs := append([]string{"-C", dir}, args...)
	cmd := exec.Command("git", cmdArgs...)
	cmd.Env = append(os.Environ(), "GIT_EDITOR=true")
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
