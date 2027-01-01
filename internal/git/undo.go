package git

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Unified Undo & Redo engine.
//
// Everything a user can change in a repository is captured as a
// content-addressed checkpoint: symbolic and detached HEAD, local branches,
// tags (annotated tag objects included), the stash stack, remote URLs, the
// staging area, in-progress merge/rebase/cherry-pick state, and modified or
// untracked working-tree files up to maxStoredFileBytes. File contents are
// written to .git/objects (through `git hash-object -w`), so checkpoints
// survive app restarts and never dirty the working tree. The journal lives per
// checkout in <git-dir>/gitgummy/undo.json, which gives every linked worktree
// its own independent undo timeline.

// UndoSource identifies where an operation came from.
type UndoSource string

const (
	UndoSourceUI       UndoSource = "ui"
	UndoSourceTerminal UndoSource = "terminal"
	UndoSourceExternal UndoSource = "external"
)

const (
	// maxUndoEntries caps how many operations are kept in the journal.
	maxUndoEntries = 50
	// maxStoredFileBytes is the largest working-tree file whose content is
	// snapshotted. Larger files (builds, disk images, 3D scenes) are left
	// untouched by undo/redo so terminal commands stay instantaneous.
	maxStoredFileBytes = 10 * 1024 * 1024
	// maxUndoSummaries is how many entries the timeline popover receives.
	maxUndoSummaries = 20
	// maxOperationMarkerBytes bounds marker files captured for an in-progress
	// merge/rebase/cherry-pick (rebase todo lists are tiny).
	maxOperationMarkerBytes = 10 * 1024 * 1024
)

var (
	ErrNothingToUndo     = errors.New("nothing to undo")
	ErrNothingToRedo     = errors.New("nothing to redo")
	ErrUndoDirtyConflict = errors.New("working tree has unsaved changes")
)

// StashRecord is one entry of the refs/stash reflog stack.
type StashRecord struct {
	Hash    string `json:"hash"`
	Message string `json:"message"`
}

// RefSnapshot captures every reference an undo can restore.
type RefSnapshot struct {
	HeadSymbolic string            `json:"headSymbolic"` // e.g. "refs/heads/main", "" when detached
	HeadHash     string            `json:"headHash"`     // "" on an unborn branch
	Refs         map[string]string `json:"refs"`         // refs/heads/* and refs/tags/* -> object SHA
	Stashes      []StashRecord     `json:"stashes"`      // newest first
	Remotes      map[string]string `json:"remotes"`      // remote name -> fetch URL
}

// FileSnap is one working-tree file as captured in a checkpoint.
type FileSnap struct {
	Exists   bool   `json:"exists"`
	Mode     string `json:"mode,omitempty"` // 100644, 100755, 120000, 160000
	SHA      string `json:"sha,omitempty"`  // blob SHA (or submodule commit)
	Stored   bool   `json:"stored,omitempty"`
	TooLarge bool   `json:"tooLarge,omitempty"`
	Size     int64  `json:"size,omitempty"`
}

// IndexEntry is one staging-area entry, including unmerged stages.
type IndexEntry struct {
	Mode  string `json:"mode"`
	SHA   string `json:"sha"`
	Stage int    `json:"stage"`
	Path  string `json:"path"`
}

// OperationFile is one marker file of an in-progress merge/rebase/cherry-pick
// (MERGE_HEAD, rebase-merge/*, ...), stored relative to the git directory.
type OperationFile struct {
	Path string `json:"path"`
	Mode uint32 `json:"mode"`
	Data []byte `json:"data"`
}

// ExcludeSnap captures the local-only .git/info/exclude file, which lives
// inside the git directory and is therefore invisible to `git status`.
type ExcludeSnap struct {
	Exists bool   `json:"exists"`
	Mode   uint32 `json:"mode,omitempty"`
	Data   []byte `json:"data,omitempty"`
}

// WorkSnapshot captures the index, the working tree, and operation state.
type WorkSnapshot struct {
	IndexTree      string              `json:"indexTree"` // staged index as a tree SHA ("" when unmerged/empty)
	WorkTree       string              `json:"workTree"`  // working tree (tracked + untracked <= 10 MB) as a tree SHA
	Tracked        map[string]FileSnap `json:"tracked"`   // changed & untracked paths
	Operation      string              `json:"operation"` // "", "merge", "rebase", "cherry-pick", "unmerged"
	IndexEntries   []IndexEntry        `json:"indexEntries,omitempty"`
	OperationFiles []OperationFile     `json:"operationFiles,omitempty"`
	Exclude        *ExcludeSnap        `json:"exclude,omitempty"`
}

// RepoCheckpoint is one full repository state.
type RepoCheckpoint struct {
	Refs RefSnapshot  `json:"refs"`
	Work WorkSnapshot `json:"work"`
}

// UndoEntry is one reversible operation.
type UndoEntry struct {
	ID        string         `json:"id"`
	Source    UndoSource     `json:"source"`
	Label     string         `json:"label"`
	Timestamp int64          `json:"timestamp"`
	Before    RepoCheckpoint `json:"before"`
	After     RepoCheckpoint `json:"after"`
	TouchesWT bool           `json:"touchesWT"`
}

// UndoSummary is the compact form of an entry shown in the toolbar timeline.
type UndoSummary struct {
	ID        string     `json:"id"`
	Source    UndoSource `json:"source"`
	Label     string     `json:"label"`
	Timestamp int64      `json:"timestamp"`
}

// UndoState is what the toolbar needs to render undo/redo controls.
type UndoState struct {
	CanUndo     bool          `json:"canUndo"`
	CanRedo     bool          `json:"canRedo"`
	UndoLabel   string        `json:"undoLabel"`
	RedoLabel   string        `json:"redoLabel"`
	UndoEntries []UndoSummary `json:"undoEntries"`
	RedoEntries []UndoSummary `json:"redoEntries"`
}

// UndoResult is returned by Undo/Redo. When NeedsConfirm is true the operation
// was not applied because overwriting newer edits requires force=true; Conflict
// lists the paths that would be overwritten.
type UndoResult struct {
	Applied      bool       `json:"applied"`
	NeedsConfirm bool       `json:"needsConfirm"`
	Conflicts    []string   `json:"conflicts"`
	Source       UndoSource `json:"source,omitempty"`
	Label        string     `json:"label,omitempty"`
	Notice       string     `json:"notice,omitempty"`
	State        UndoState  `json:"state"`
}

// undoStore is the on-disk journal (<git-dir>/gitgummy/undo.json).
type undoStore struct {
	Version     int            `json:"version"`
	Initialized bool           `json:"initialized"`
	RepoPath    string         `json:"repoPath,omitempty"`
	Baseline    RepoCheckpoint `json:"baseline"`
	Undo        []UndoEntry    `json:"undo"` // oldest first; last element is next to undo
	Redo        []UndoEntry    `json:"redo"` // oldest undone first; last element is next to redo
}

// ---- Public API ----

// CaptureCheckpoint snapshots the repository as it is right now.
func CaptureCheckpoint(repoPath string) (RepoCheckpoint, error) {
	root, gitDir, _, err := repoGitDirs(repoPath)
	if err != nil {
		return RepoCheckpoint{}, err
	}
	return captureCheckpointAt(root, gitDir)
}

// RecordAction stores an operation if before and after differ. It clears the
// redo stack, updates the baseline, and persists the journal.
func RecordAction(repoPath string, source UndoSource, label string, before, after RepoCheckpoint) (bool, error) {
	_, gitDir, _, err := repoGitDirs(repoPath)
	if err != nil {
		return false, err
	}
	unlock := lockUndoRepo(gitDir)
	defer unlock()

	store, err := loadUndoStore(gitDir)
	if err != nil {
		return false, err
	}
	if checkpointsEqual(before, after) {
		if !store.Initialized {
			store.Initialized = true
			store.Baseline = after
			if err := saveUndoStore(gitDir, store); err != nil {
				return false, err
			}
		}
		return false, nil
	}
	entry := UndoEntry{
		ID:        newUndoID(),
		Source:    source,
		Label:     label,
		Timestamp: time.Now().Unix(),
		Before:    before,
		After:     after,
		TouchesWT: !workSnapshotsEqual(before.Work, after.Work),
	}
	store.Initialized = true
	store.Undo = append(store.Undo, entry)
	if len(store.Undo) > maxUndoEntries {
		store.Undo = store.Undo[len(store.Undo)-maxUndoEntries:]
	}
	store.Redo = nil
	store.Baseline = after
	if err := saveUndoStore(gitDir, store); err != nil {
		return false, err
	}
	return true, nil
}

// GetUndoState reads the persisted journal for the checkout containing repoPath.
func GetUndoState(repoPath string) (UndoState, error) {
	_, gitDir, _, err := repoGitDirs(repoPath)
	if err != nil {
		return UndoState{}, err
	}
	store, err := loadUndoStore(gitDir)
	if err != nil {
		return UndoState{}, err
	}
	return store.state(), nil
}

// SyncExternalChanges detects Git ref changes made outside UI/terminal tracked
// actions (for example in another terminal) and turns them into an external
// undo entry. Working-tree-only external edits are absorbed into the baseline
// without creating an entry, so focusing the window never spams the timeline.
func SyncExternalChanges(repoPath string) (UndoState, error) {
	root, gitDir, _, err := repoGitDirs(repoPath)
	if err != nil {
		return UndoState{}, err
	}
	unlock := lockUndoRepo(gitDir)
	defer unlock()

	store, err := loadUndoStore(gitDir)
	if err != nil {
		return UndoState{}, err
	}
	current, err := captureCheckpointAt(root, gitDir)
	if err != nil {
		return UndoState{}, err
	}
	if !store.Initialized {
		store.Initialized = true
		store.RepoPath = root
		store.Baseline = current
		if err := saveUndoStore(gitDir, store); err != nil {
			return UndoState{}, err
		}
		return store.state(), nil
	}
	refsChanged := !refSnapshotsEqual(store.Baseline.Refs, current.Refs)
	workChanged := !workSnapshotsEqual(store.Baseline.Work, current.Work)
	if refsChanged {
		label := "External: " + externalReflogSubject(root)
		entry := UndoEntry{
			ID:        newUndoID(),
			Source:    UndoSourceExternal,
			Label:     label,
			Timestamp: time.Now().Unix(),
			Before:    store.Baseline,
			After:     current,
			TouchesWT: !workSnapshotsEqual(store.Baseline.Work, current.Work),
		}
		store.Undo = append(store.Undo, entry)
		if len(store.Undo) > maxUndoEntries {
			store.Undo = store.Undo[len(store.Undo)-maxUndoEntries:]
		}
		store.Redo = nil
		store.Baseline = current
		store.RepoPath = root
		if err := saveUndoStore(gitDir, store); err != nil {
			return UndoState{}, err
		}
		return store.state(), nil
	}
	if workChanged {
		// External editor saves and similar working-tree changes are not
		// separate timeline entries, but the baseline must stay accurate.
		store.Baseline = current
		store.RepoPath = root
		if err := saveUndoStore(gitDir, store); err != nil {
			return UndoState{}, err
		}
	}
	return store.state(), nil
}

// Undo restores the state before the most recent operation.
func Undo(repoPath string, force bool) (UndoResult, error) {
	return undoOrRedo(repoPath, true, force)
}

// Redo re-applies the most recently undone operation.
func Redo(repoPath string, force bool) (UndoResult, error) {
	return undoOrRedo(repoPath, false, force)
}

func undoOrRedo(repoPath string, undo bool, force bool) (UndoResult, error) {
	root, gitDir, _, err := repoGitDirs(repoPath)
	if err != nil {
		return UndoResult{}, err
	}
	unlock := lockUndoRepo(gitDir)
	defer unlock()

	store, err := loadUndoStore(gitDir)
	if err != nil {
		return UndoResult{}, err
	}
	state := store.state()

	var entry UndoEntry
	var target, expected RepoCheckpoint
	if undo {
		if len(store.Undo) == 0 {
			return UndoResult{State: state}, ErrNothingToUndo
		}
		entry = store.Undo[len(store.Undo)-1]
		target, expected = entry.Before, entry.After
	} else {
		if len(store.Redo) == 0 {
			return UndoResult{State: state}, ErrNothingToRedo
		}
		entry = store.Redo[len(store.Redo)-1]
		target, expected = entry.After, entry.Before
	}

	current, err := captureCheckpointAt(root, gitDir)
	if err != nil {
		return UndoResult{}, err
	}
	touches := !workSnapshotsEqual(entry.Before.Work, entry.After.Work)
	if touches && !force {
		conflicts := dirtyConflictPaths(root, current, expected, target)
		if len(conflicts) > 0 {
			return UndoResult{
				Applied:      false,
				NeedsConfirm: true,
				Conflicts:    conflicts,
				Source:       entry.Source,
				Label:        entry.Label,
				State:        state,
			}, nil
		}
	}

	notice := ""
	if undo {
		notice = undoRemoteNotice(root, current, target)
	}
	if err := restoreSnapshot(root, gitDir, current, expected, target, touches); err != nil {
		return UndoResult{}, err
	}

	if undo {
		store.Undo = store.Undo[:len(store.Undo)-1]
		store.Redo = append(store.Redo, entry)
	} else {
		store.Redo = store.Redo[:len(store.Redo)-1]
		store.Undo = append(store.Undo, entry)
	}
	store.Baseline = target
	store.Initialized = true
	store.RepoPath = root
	if err := saveUndoStore(gitDir, store); err != nil {
		return UndoResult{}, err
	}
	return UndoResult{
		Applied: true,
		Source:  entry.Source,
		Label:   entry.Label,
		Notice:  notice,
		State:   store.state(),
	}, nil
}

// ---- Checkpoint capture ----

// repoGitDirs resolves repoPath to the working-tree root, the per-worktree git
// directory (where HEAD, index and undo.json live), and the shared common git
// directory (where refs and objects live).
func repoGitDirs(repoPath string) (root, gitDir, commonDir string, err error) {
	dir, err := repoDir(repoPath)
	if err != nil {
		return "", "", "", err
	}
	root, err = runGit(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", "", "", repoErr(dir, err)
	}
	root = strings.TrimSpace(root)
	if root == "" {
		return "", "", "", fmt.Errorf("bare repositories are not supported")
	}
	gitDir, err = runGit(root, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", "", "", repoErr(root, err)
	}
	gitDir = strings.TrimSpace(gitDir)
	commonDir, err = runGit(root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		// Older Git without --path-format: fall back to the relative output.
		commonDir, err = runGit(root, "rev-parse", "--git-common-dir")
		if err != nil {
			return "", "", "", repoErr(root, err)
		}
		commonDir = strings.TrimSpace(commonDir)
		if !filepath.IsAbs(commonDir) {
			commonDir = filepath.Join(root, commonDir)
		}
	}
	commonDir = strings.TrimSpace(commonDir)
	return root, gitDir, commonDir, nil
}

func captureCheckpointAt(root, gitDir string) (RepoCheckpoint, error) {
	refs, err := captureRefs(root)
	if err != nil {
		return RepoCheckpoint{}, err
	}
	work, err := captureWork(root, gitDir)
	if err != nil {
		return RepoCheckpoint{}, err
	}
	return RepoCheckpoint{Refs: refs, Work: work}, nil
}

func captureRefs(root string) (RefSnapshot, error) {
	snap := RefSnapshot{
		Refs:    map[string]string{},
		Stashes: []StashRecord{},
		Remotes: map[string]string{},
	}
	if sym, err := runGit(root, "symbolic-ref", "-q", "HEAD"); err == nil {
		snap.HeadSymbolic = strings.TrimSpace(sym)
	}
	if hash, err := runGit(root, "rev-parse", "-q", "--verify", "HEAD"); err == nil {
		snap.HeadHash = strings.TrimSpace(hash)
	}

	out, err := runGitRaw(root, "for-each-ref", "--format=%(objectname)%09%(refname)", "refs/heads", "refs/tags")
	if err != nil {
		return snap, repoErr(root, err)
	}
	for _, line := range strings.Split(out, "\n") {
		sha, ref, ok := strings.Cut(strings.TrimSuffix(line, "\r"), "\t")
		if !ok || sha == "" || ref == "" {
			continue
		}
		snap.Refs[ref] = sha
	}

	out, err = runGitRaw(root, "stash", "list", "--format=%H%x09%gs")
	if err != nil {
		return snap, repoErr(root, err)
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			continue
		}
		hash, msg, ok := strings.Cut(line, "\t")
		if !ok || hash == "" {
			continue
		}
		snap.Stashes = append(snap.Stashes, StashRecord{Hash: hash, Message: msg})
	}

	out, err = runGitRaw(root, "remote", "-v")
	if err != nil {
		return snap, repoErr(root, err)
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSuffix(line, "\r")
		name, rest, ok := strings.Cut(line, "\t")
		if !ok || !strings.HasSuffix(rest, " (fetch)") {
			continue
		}
		if _, exists := snap.Remotes[name]; exists {
			continue
		}
		snap.Remotes[name] = strings.TrimSuffix(rest, " (fetch)")
	}
	return snap, nil
}

func captureWork(root, gitDir string) (WorkSnapshot, error) {
	work := WorkSnapshot{
		Tracked:   map[string]FileSnap{},
		Operation: detectOperation(root),
	}

	indexEntries, err := listIndexEntries(root)
	if err != nil {
		return work, err
	}
	// Staged index as a tree (temporary index copy; the live index is untouched).
	if tree, err := writeIndexTree(root, gitDir); err == nil {
		work.IndexTree = tree
	} else {
		// Unmerged entries make write-tree fail; store the full index instead.
		work.IndexEntries = indexEntries
	}

	statusOut, err := runGitRaw(root, "status", "--porcelain=v1", "-z", "--untracked-files=all", "--no-renames")
	if err != nil {
		return work, repoErr(root, err)
	}
	statusPaths := []string{}
	for _, part := range strings.Split(statusOut, "\x00") {
		if len(part) < 4 {
			continue
		}
		path := part[3:]
		if path == "" {
			continue
		}
		statusPaths = append(statusPaths, path)
		snap, err := captureFileSnap(root, path)
		if err != nil {
			return work, err
		}
		work.Tracked[path] = snap
	}

	for _, cfg := range []string{FileGitIgnore, FileGitAttributes} {
		if _, seen := work.Tracked[cfg]; !seen && !hasIndexPath(indexEntries, cfg) {
			if snap, err := captureFileSnap(root, cfg); err == nil && snap.Exists {
				statusPaths = append(statusPaths, cfg)
				work.Tracked[cfg] = snap
			}
		}
	}

	workTree, err := buildWorkTree(root, indexEntries, work.Tracked, statusPaths)
	if err != nil {
		return work, err
	}
	work.WorkTree = workTree

	if opFiles, err := captureOperationFiles(gitDir); err == nil {
		work.OperationFiles = opFiles
	}
	if ex, err := captureExcludeSnap(root); err == nil {
		work.Exclude = ex
	}
	return work, nil
}

func hasIndexPath(entries []IndexEntry, path string) bool {
	for _, e := range entries {
		if e.Path == path {
			return true
		}
	}
	return false
}

func captureExcludeSnap(root string) (*ExcludeSnap, error) {
	p, err := resolveConfigFilePath(root, FileGitExclude)
	if err != nil {
		return nil, err
	}
	fi, err := os.Lstat(p)
	if err != nil {
		if os.IsNotExist(err) {
			return &ExcludeSnap{Exists: false}, nil
		}
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > maxOperationMarkerBytes {
		return nil, nil
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	return &ExcludeSnap{Exists: true, Mode: uint32(fi.Mode().Perm()), Data: data}, nil
}

func restoreExcludeSnap(root string, snap *ExcludeSnap) error {
	if snap == nil {
		return nil
	}
	p, err := resolveConfigFilePath(root, FileGitExclude)
	if err != nil {
		return err
	}
	if !snap.Exists {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	mode := os.FileMode(snap.Mode).Perm()
	if mode == 0 {
		mode = 0o644
	}
	return writeFileAtomic(p, snap.Data, mode)
}

// captureFileSnap records one working-tree path. Files up to 10 MB are stored
// as blobs; larger files only keep their blob SHA (without -w) for change
// detection and are never overwritten by undo/redo.
func captureFileSnap(root, path string) (FileSnap, error) {
	abs := filepath.Join(root, filepath.FromSlash(path))
	fi, err := os.Lstat(abs)
	if err != nil {
		if os.IsNotExist(err) {
			return FileSnap{Exists: false}, nil
		}
		return FileSnap{}, fmt.Errorf("cannot stat %s: %w", path, err)
	}
	switch {
	case fi.Mode()&os.ModeSymlink != 0:
		target, err := os.Readlink(abs)
		if err != nil {
			return FileSnap{}, fmt.Errorf("cannot read symlink %s: %w", path, err)
		}
		sha, err := hashObjectStdin(root, []byte(target), true)
		if err != nil {
			return FileSnap{}, err
		}
		return FileSnap{Exists: true, Mode: "120000", SHA: sha, Stored: true, Size: int64(len(target))}, nil
	case fi.IsDir():
		// Submodule or nested repository: record its commit without storing content.
		sub := FileSnap{Exists: true, Mode: "160000", TooLarge: true}
		if sha, err := runGit(abs, "rev-parse", "--verify", "HEAD"); err == nil {
			sub.SHA = strings.TrimSpace(sha)
		}
		return sub, nil
	default:
		mode := "100644"
		if fi.Mode().Perm()&0o111 != 0 {
			mode = "100755"
		}
		if fi.Size() <= maxStoredFileBytes {
			sha, err := hashWorktreeFile(root, path, abs, true)
			if err != nil {
				return FileSnap{}, err
			}
			return FileSnap{Exists: true, Mode: mode, SHA: sha, Stored: true, Size: fi.Size()}, nil
		}
		sha, _ := hashWorktreeFile(root, path, abs, false)
		return FileSnap{Exists: true, Mode: mode, SHA: sha, Stored: false, TooLarge: true, Size: fi.Size()}, nil
	}
}

func hashWorktreeFile(root, rel, abs string, write bool) (string, error) {
	args := []string{"-C", root, "hash-object"}
	if write {
		args = append(args, "-w")
	}
	args = append(args, "--path="+rel, "--", abs)
	cmd := exec.Command("git", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", fmt.Errorf("%s", msg)
		}
		return "", fmt.Errorf("git hash-object %s failed: %w", rel, err)
	}
	return strings.TrimSpace(stdout.String()), nil
}

func hashObjectStdin(root string, data []byte, write bool) (string, error) {
	args := []string{"-C", root, "hash-object"}
	if write {
		args = append(args, "-w")
	}
	args = append(args, "--stdin")
	cmd := exec.Command("git", args...)
	cmd.Stdin = bytes.NewReader(data)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", fmt.Errorf("%s", msg)
		}
		return "", fmt.Errorf("git hash-object --stdin failed: %w", err)
	}
	return strings.TrimSpace(stdout.String()), nil
}

func listIndexEntries(root string) ([]IndexEntry, error) {
	out, err := runGitRaw(root, "ls-files", "-s", "-z")
	if err != nil {
		return nil, repoErr(root, err)
	}
	entries := []IndexEntry{}
	for _, part := range strings.Split(out, "\x00") {
		if part == "" {
			continue
		}
		meta, path, ok := strings.Cut(part, "\t")
		if !ok || path == "" {
			continue
		}
		fields := strings.Fields(meta)
		if len(fields) != 3 {
			continue
		}
		stage, err := strconv.Atoi(fields[2])
		if err != nil {
			continue
		}
		entries = append(entries, IndexEntry{Mode: fields[0], SHA: fields[1], Stage: stage, Path: path})
	}
	return entries, nil
}

// writeIndexTree hashes the staged index into a tree object using a temporary
// GIT_INDEX_FILE, leaving the live index untouched even during conflicts.
func writeIndexTree(root, gitDir string) (string, error) {
	tmpDir, err := os.MkdirTemp("", "gitgummy-undo-idx-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmpDir)
	tmpIndex := filepath.Join(tmpDir, "index")
	if data, err := os.ReadFile(filepath.Join(gitDir, "index")); err == nil {
		if err := os.WriteFile(tmpIndex, data, 0o600); err != nil {
			return "", err
		}
	}
	tree, err := runGitWithEnv(root, []string{"GIT_INDEX_FILE=" + tmpIndex}, "write-tree")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(tree), nil
}

// buildWorkTree builds a tree SHA for the working tree (tracked modifications,
// deletions, staged additions and untracked non-ignored files) using a
// temporary index and temp-index plumbing. Files above 10 MB are not stored:
// tracked ones keep their old index entry (change detection uses Tracked),
// untracked ones are omitted.
func buildWorkTree(root string, indexEntries []IndexEntry, tracked map[string]FileSnap, statusPaths []string) (string, error) {
	type key struct {
		path  string
		stage int
	}
	entryMap := map[key]IndexEntry{}
	for _, e := range indexEntries {
		entryMap[key{e.Path, e.Stage}] = e
	}
	for _, path := range statusPaths {
		// Drop every stage entry for a path reported by status (includes unmerged).
		old := map[int]IndexEntry{}
		for k, e := range entryMap {
			if k.path == path {
				old[k.stage] = e
				delete(entryMap, k)
			}
		}
		snap, ok := tracked[path]
		if !ok {
			continue
		}
		switch {
		case !snap.Exists:
			// deleted in the working tree; nothing to add
		case snap.Mode == "160000":
			if snap.SHA != "" {
				entryMap[key{path, 0}] = IndexEntry{Mode: "160000", SHA: snap.SHA, Stage: 0, Path: path}
			} else if e, ok := old[0]; ok {
				entryMap[key{path, 0}] = e
			}
		case !snap.TooLarge && snap.SHA != "":
			entryMap[key{path, 0}] = IndexEntry{Mode: snap.Mode, SHA: snap.SHA, Stage: 0, Path: path}
		default:
			// > 10 MB file: keep the previous index entry when one exists so the
			// tree stays well-formed; Tracked carries the content hash.
			if e, ok := old[0]; ok {
				entryMap[key{path, 0}] = e
			}
		}
	}

	entries := make([]IndexEntry, 0, len(entryMap))
	for _, e := range entryMap {
		entries = append(entries, e)
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Path != entries[j].Path {
			return entries[i].Path < entries[j].Path
		}
		return entries[i].Stage < entries[j].Stage
	})

	tmpDir, err := os.MkdirTemp("", "gitgummy-undo-wt-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmpDir)
	tmpIndex := filepath.Join(tmpDir, "index")
	if len(entries) > 0 {
		var buf bytes.Buffer
		for _, e := range entries {
			if e.Stage == 0 {
				fmt.Fprintf(&buf, "%s %s\t%s\x00", e.Mode, e.SHA, e.Path)
			} else {
				fmt.Fprintf(&buf, "%s %s %d\t%s\x00", e.Mode, e.SHA, e.Stage, e.Path)
			}
		}
		cmd := exec.Command("git", "-C", root, "update-index", "-z", "--index-info")
		cmd.Env = append(os.Environ(), "GIT_INDEX_FILE="+tmpIndex)
		cmd.Stdin = &buf
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			if msg := strings.TrimSpace(stderr.String()); msg != "" {
				return "", fmt.Errorf("%s", msg)
			}
			return "", fmt.Errorf("git update-index failed: %w", err)
		}
	}
	tree, err := runGitWithEnv(root, []string{"GIT_INDEX_FILE=" + tmpIndex}, "write-tree")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(tree), nil
}

var operationMarkerNames = []string{
	"MERGE_HEAD", "MERGE_MSG", "MERGE_MODE", "MERGE_AUTOSTASH", "SQUASH_MSG",
	"CHERRY_PICK_HEAD", "REVERT_HEAD",
	"rebase-merge", "rebase-apply", "sequencer",
}

func operationMarkersPresent(gitDir string) bool {
	for _, name := range operationMarkerNames {
		if _, err := os.Lstat(filepath.Join(gitDir, name)); err == nil {
			return true
		}
	}
	return false
}

// captureOperationFiles stores the marker files of an in-progress
// merge/rebase/cherry-pick so undoing a completion/abort can reopen it.
func captureOperationFiles(gitDir string) ([]OperationFile, error) {
	if !operationMarkersPresent(gitDir) {
		return nil, nil
	}
	files := []OperationFile{}
	for _, name := range operationMarkerNames {
		base := filepath.Join(gitDir, name)
		fi, err := os.Lstat(base)
		if err != nil {
			continue
		}
		if fi.IsDir() {
			err := filepath.Walk(base, func(p string, info os.FileInfo, walkErr error) error {
				if walkErr != nil {
					return nil
				}
				if info.IsDir() {
					return nil
				}
				if !info.Mode().IsRegular() || info.Size() > maxOperationMarkerBytes {
					return nil
				}
				rel, err := filepath.Rel(gitDir, p)
				if err != nil {
					return nil
				}
				data, err := os.ReadFile(p)
				if err != nil {
					return nil
				}
				files = append(files, OperationFile{Path: filepath.ToSlash(rel), Mode: uint32(info.Mode().Perm()), Data: data})
				return nil
			})
			if err != nil {
				return nil, err
			}
			continue
		}
		if !fi.Mode().IsRegular() || fi.Size() > maxOperationMarkerBytes {
			continue
		}
		data, err := os.ReadFile(base)
		if err != nil {
			continue
		}
		files = append(files, OperationFile{Path: name, Mode: uint32(fi.Mode().Perm()), Data: data})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}

func removeOperationMarkers(gitDir string) {
	for _, name := range operationMarkerNames {
		_ = os.RemoveAll(filepath.Join(gitDir, name))
	}
}

func writeOperationFiles(gitDir string, files []OperationFile) error {
	for _, f := range files {
		if f.Path == "" || strings.Contains(f.Path, "..") {
			continue
		}
		target := filepath.Join(gitDir, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		mode := os.FileMode(f.Mode).Perm()
		if mode == 0 {
			mode = 0o644
		}
		if err := os.WriteFile(target, f.Data, mode); err != nil {
			return err
		}
	}
	return nil
}

// ---- Comparison / guard helpers ----

func refSnapshotsEqual(a, b RefSnapshot) bool {
	if a.HeadSymbolic != b.HeadSymbolic || a.HeadHash != b.HeadHash {
		return false
	}
	if len(a.Refs) != len(b.Refs) || len(a.Remotes) != len(b.Remotes) || len(a.Stashes) != len(b.Stashes) {
		return false
	}
	for k, v := range a.Refs {
		if b.Refs[k] != v {
			return false
		}
	}
	for k, v := range a.Remotes {
		if b.Remotes[k] != v {
			return false
		}
	}
	for i := range a.Stashes {
		if a.Stashes[i] != b.Stashes[i] {
			return false
		}
	}
	return true
}

func filesSnapEqual(a, b FileSnap) bool {
	return a == b
}

func trackedEqual(a, b map[string]FileSnap) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if !filesSnapEqual(v, b[k]) {
			return false
		}
	}
	return true
}

func indexEntriesEqual(a, b []IndexEntry) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func excludeSnapsEqual(a, b *ExcludeSnap) bool {
	if a == nil || b == nil {
		return true
	}
	return a.Exists == b.Exists && bytes.Equal(a.Data, b.Data)
}

func workSnapshotsEqual(a, b WorkSnapshot) bool {
	return a.IndexTree == b.IndexTree &&
		a.WorkTree == b.WorkTree &&
		a.Operation == b.Operation &&
		trackedEqual(a.Tracked, b.Tracked) &&
		indexEntriesEqual(a.IndexEntries, b.IndexEntries) &&
		excludeSnapsEqual(a.Exclude, b.Exclude)
}

func checkpointsEqual(a, b RepoCheckpoint) bool {
	return refSnapshotsEqual(a.Refs, b.Refs) && workSnapshotsEqual(a.Work, b.Work)
}

// diffWorkPaths lists paths whose working-tree content differs between two
// snapshots. It uses the WorkTree trees for content comparison and falls back
// to the tracked maps for files that are too large to store.
func diffWorkPaths(root string, a, b WorkSnapshot) []string {
	changed := map[string]bool{}
	if a.WorkTree != "" && b.WorkTree != "" {
		if a.WorkTree != b.WorkTree {
			if paths, err := diffTreePaths(root, a.WorkTree, b.WorkTree); err == nil {
				for _, p := range paths {
					changed[p] = true
				}
			}
		}
	} else {
		for p := range a.Tracked {
			changed[p] = true
		}
		for p := range b.Tracked {
			changed[p] = true
		}
	}
	for p, sa := range a.Tracked {
		if sb, ok := b.Tracked[p]; !ok || !filesSnapEqual(sa, sb) {
			changed[p] = true
		}
	}
	for p := range b.Tracked {
		if _, ok := a.Tracked[p]; !ok {
			changed[p] = true
		}
	}
	return mapKeys(changed)
}

// indexEntriesFromSnapshot returns the index entries of a snapshot, deriving
// them from the tree when the compact IndexTree form was used.
func indexEntriesFromSnapshot(root string, work WorkSnapshot) map[string][]IndexEntry {
	out := map[string][]IndexEntry{}
	if len(work.IndexEntries) > 0 {
		for _, e := range work.IndexEntries {
			out[e.Path] = append(out[e.Path], e)
		}
		for p := range out {
			sort.Slice(out[p], func(i, j int) bool { return out[p][i].Stage < out[p][j].Stage })
		}
		return out
	}
	if work.IndexTree == "" {
		return out
	}
	raw, err := runGitRaw(root, "ls-tree", "-r", "-z", work.IndexTree)
	if err != nil {
		return out
	}
	for _, part := range strings.Split(raw, "\x00") {
		if part == "" {
			continue
		}
		meta, path, ok := strings.Cut(part, "\t")
		if !ok {
			continue
		}
		fields := strings.Fields(meta)
		if len(fields) != 3 {
			continue
		}
		out[path] = append(out[path], IndexEntry{Mode: fields[0], SHA: fields[2], Stage: 0, Path: path})
	}
	return out
}

func diffIndexPaths(root string, a, b WorkSnapshot) []string {
	am := indexEntriesFromSnapshot(root, a)
	bm := indexEntriesFromSnapshot(root, b)
	changed := map[string]bool{}
	for p, ae := range am {
		if !indexEntriesEqual(ae, bm[p]) {
			changed[p] = true
		}
	}
	for p := range bm {
		if _, ok := am[p]; !ok {
			changed[p] = true
		}
	}
	return mapKeys(changed)
}

func diffTreePaths(root, a, b string) ([]string, error) {
	if a == b {
		return nil, nil
	}
	if a == "" || b == "" {
		return nil, errors.New("missing tree snapshot")
	}
	out, err := runGitRaw(root, "diff-tree", "-r", "--no-commit-id", "--name-only", "-z", a, b)
	if err != nil {
		return nil, err
	}
	paths := []string{}
	for _, p := range strings.Split(out, "\x00") {
		if p != "" {
			paths = append(paths, p)
		}
	}
	return paths, nil
}

// dirtyConflictPaths returns the files edited after expected that restoring
// target would overwrite. Only paths changed since expected AND changed by the
// restore are reported, so ref-only operations never conflict with newer edits.
func dirtyConflictPaths(root string, current, expected, target RepoCheckpoint) []string {
	changedSince := map[string]bool{}
	for _, p := range diffWorkPaths(root, expected.Work, current.Work) {
		changedSince[p] = true
	}
	for _, p := range diffIndexPaths(root, expected.Work, current.Work) {
		changedSince[p] = true
	}
	wouldChange := map[string]bool{}
	for _, p := range diffWorkPaths(root, expected.Work, target.Work) {
		wouldChange[p] = true
	}
	for _, p := range diffIndexPaths(root, expected.Work, target.Work) {
		wouldChange[p] = true
	}
	conflicts := []string{}
	for p := range changedSince {
		if wouldChange[p] {
			conflicts = append(conflicts, p)
		}
	}
	if !excludeSnapsEqual(expected.Work.Exclude, current.Work.Exclude) &&
		!excludeSnapsEqual(expected.Work.Exclude, target.Work.Exclude) {
		conflicts = append(conflicts, FileGitExclude)
	}
	sort.Strings(conflicts)
	return conflicts
}

func mapKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// undoRemoteNotice warns when a local branch being rolled back is reachable
// from a remote-tracking ref: the remote is intentionally never force-pushed.
func undoRemoteNotice(root string, current, target RepoCheckpoint) string {
	refs := make([]string, 0, len(current.Refs.Refs))
	for ref := range current.Refs.Refs {
		refs = append(refs, ref)
	}
	sort.Strings(refs)
	for _, ref := range refs {
		if !strings.HasPrefix(ref, "refs/heads/") {
			continue
		}
		curSHA := current.Refs.Refs[ref]
		if target.Refs.Refs[ref] == curSHA {
			continue
		}
		out, err := runGitRaw(root, "for-each-ref", "--contains", curSHA, "--format=%(refname)", "refs/remotes")
		if err == nil && strings.TrimSpace(out) != "" {
			return "The remote branch was left untouched: GitGummy never force-pushes on undo."
		}
	}
	return ""
}

// ---- Snapshot restore ----

func restoreSnapshot(root, gitDir string, current, expected, target RepoCheckpoint, touchesWT bool) error {
	if !touchesWT {
		// Ref-only fast path: restore only the refs/stashes/remotes this action
		// changed and keep the current index and working tree (including any
		// newer edits) untouched.
		return restoreRefsAndConfig(root, expected, target)
	}

	if current.Work.Operation != "" && current.Work.Operation != target.Work.Operation {
		abortOperation(root, current.Work.Operation)
	}
	removeOperationMarkers(gitDir)

	if err := restoreRefsAndConfig(root, expected, target); err != nil {
		return err
	}

	expectedIdx := indexEntriesFromSnapshot(root, expected.Work)
	targetIdx := indexEntriesFromSnapshot(root, target.Work)
	indexDelta := diffIndexEntryMaps(expectedIdx, targetIdx)
	if err := restoreIndexDelta(root, indexDelta, targetIdx); err != nil {
		return err
	}
	if err := restoreWorktreeDelta(root, current, expected, target, expectedIdx, targetIdx, indexDelta); err != nil {
		return err
	}
	if !excludeSnapsEqual(expected.Work.Exclude, target.Work.Exclude) {
		if err := restoreExcludeSnap(root, target.Work.Exclude); err != nil {
			return err
		}
	}
	if target.Work.Operation != "" && len(target.Work.OperationFiles) > 0 {
		if err := writeOperationFiles(gitDir, target.Work.OperationFiles); err != nil {
			return err
		}
	}
	return nil
}

func abortOperation(root, op string) {
	switch op {
	case OperationMerge:
		_, _ = runGit(root, "merge", "--abort")
	case OperationRebase:
		_, _ = runGit(root, "rebase", "--abort")
	case OperationCherryPick:
		_, _ = runGit(root, "cherry-pick", "--abort")
	}
}

func restoreRefsAndConfig(root string, expected, target RepoCheckpoint) error {
	if err := restoreRefs(root, expected.Refs, target.Refs); err != nil {
		return err
	}
	if err := restoreStashes(root, expected.Refs.Stashes, target.Refs.Stashes); err != nil {
		return err
	}
	if err := restoreRemotes(root, expected.Refs.Remotes, target.Refs.Remotes); err != nil {
		return err
	}
	return nil
}

// restoreRefs reverts only the branch/tag/HEAD changes between expected (the
// state right after the action) and target (the state to restore). References
// that the action did not touch are left at their current values, so undoing
// in one worktree never rewinds unrelated commits made in another.
func restoreRefs(root string, expected, target RefSnapshot) error {
	refSet := map[string]bool{}
	for ref := range expected.Refs {
		refSet[ref] = true
	}
	for ref := range target.Refs {
		refSet[ref] = true
	}
	refs := make([]string, 0, len(refSet))
	for ref := range refSet {
		refs = append(refs, ref)
	}
	sort.Strings(refs)

	deleted := map[string]bool{}
	for _, ref := range refs {
		fromSHA, fromOK := expected.Refs[ref]
		toSHA, toOK := target.Refs[ref]
		if fromOK == toOK && fromSHA == toSHA {
			continue // untouched by this action
		}
		if toOK {
			if _, err := runGit(root, "update-ref", ref, toSHA); err != nil {
				return err
			}
			continue
		}
		if _, err := runGit(root, "rev-parse", "--verify", "-q", ref); err == nil {
			if _, err := runGit(root, "update-ref", "-d", ref); err != nil {
				return err
			}
			deleted[ref] = true
		}
	}

	headChanged := expected.HeadSymbolic != target.HeadSymbolic || expected.HeadHash != target.HeadHash
	if headChanged {
		if target.HeadSymbolic != "" {
			if target.HeadHash == "" {
				// Unborn target branch: the branch ref must not exist.
				if _, err := runGit(root, "rev-parse", "--verify", "-q", target.HeadSymbolic); err == nil {
					if _, err := runGit(root, "update-ref", "-d", target.HeadSymbolic); err != nil {
						return err
					}
				}
			}
			if _, err := runGit(root, "symbolic-ref", "HEAD", target.HeadSymbolic); err != nil {
				return err
			}
		} else if target.HeadHash != "" {
			if _, err := runGit(root, "update-ref", "--no-deref", "HEAD", target.HeadHash); err != nil {
				return err
			}
		}
		return nil
	}

	// The action did not move HEAD. If a branch this action deleted happened to
	// be checked out now (the user switched to it after the action), avoid
	// leaving HEAD dangling on an unborn branch.
	if liveSym, err := runGit(root, "symbolic-ref", "-q", "HEAD"); err == nil {
		liveSym = strings.TrimSpace(liveSym)
		if deleted[liveSym] {
			if target.HeadSymbolic != "" {
				if _, err := runGit(root, "symbolic-ref", "HEAD", target.HeadSymbolic); err != nil {
					return err
				}
			} else if target.HeadHash != "" {
				if _, err := runGit(root, "update-ref", "--no-deref", "HEAD", target.HeadHash); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func stashRecordsEqual(a, b []StashRecord) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// restoreStashes rebuilds the exact stash stack only when the action changed
// it, so newer stashes created after an unrelated action survive undo.
func restoreStashes(root string, expected, target []StashRecord) error {
	if stashRecordsEqual(expected, target) {
		return nil
	}
	if _, err := runGit(root, "rev-parse", "--verify", "-q", "refs/stash"); err == nil {
		if _, err := runGit(root, "update-ref", "-d", "refs/stash"); err != nil {
			return err
		}
	}
	// stash list is newest first; `stash store` pushes onto the top, so replay
	// oldest first to rebuild the exact stack order.
	for i := len(target) - 1; i >= 0; i-- {
		s := target[i]
		if s.Hash == "" {
			continue
		}
		if _, err := runGit(root, "stash", "store", "-m", s.Message, s.Hash); err != nil {
			return err
		}
	}
	return nil
}

// restoreRemotes applies only the remote configuration changes this action
// made (add/remove/set-url), leaving unrelated remotes alone.
func restoreRemotes(root string, expected, target map[string]string) error {
	names := map[string]bool{}
	for name := range expected {
		names[name] = true
	}
	for name := range target {
		names[name] = true
	}
	ordered := make([]string, 0, len(names))
	for name := range names {
		ordered = append(ordered, name)
	}
	sort.Strings(ordered)

	live := map[string]string{}
	if out, err := runGitRaw(root, "remote", "-v"); err == nil {
		for _, line := range strings.Split(out, "\n") {
			name, rest, ok := strings.Cut(strings.TrimSuffix(line, "\r"), "\t")
			if !ok || !strings.HasSuffix(rest, " (fetch)") {
				continue
			}
			if _, exists := live[name]; !exists {
				live[name] = strings.TrimSuffix(rest, " (fetch)")
			}
		}
	}

	for _, name := range ordered {
		fromURL, fromOK := expected[name]
		toURL, toOK := target[name]
		if fromOK == toOK && fromURL == toURL {
			continue // untouched by this action
		}
		curURL, curOK := live[name]
		if toOK {
			if !curOK {
				if _, err := runGit(root, "remote", "add", "--", name, toURL); err != nil {
					return err
				}
			} else if curURL != toURL {
				if _, err := runGit(root, "remote", "set-url", name, toURL); err != nil {
					return err
				}
			}
			continue
		}
		if curOK {
			if _, err := runGit(root, "remote", "remove", name); err != nil {
				return err
			}
		}
	}
	return nil
}

func diffIndexEntryMaps(a, b map[string][]IndexEntry) []string {
	seen := map[string]bool{}
	for p := range a {
		seen[p] = true
	}
	for p := range b {
		seen[p] = true
	}
	paths := []string{}
	for p := range seen {
		if !indexEntriesEqual(a[p], b[p]) {
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	return paths
}

// restoreIndexDelta rewrites the staging entries only for the paths this
// action changed, leaving staging changes made afterwards on other paths alone.
func restoreIndexDelta(root string, delta []string, targetIdx map[string][]IndexEntry) error {
	if len(delta) == 0 {
		return nil
	}
	var removeBuf bytes.Buffer
	for _, p := range delta {
		removeBuf.WriteString(p)
		removeBuf.WriteByte(0)
	}
	removeCmd := exec.Command("git", "-C", root, "update-index", "--force-remove", "-z", "--stdin")
	removeCmd.Stdin = &removeBuf
	var removeErr bytes.Buffer
	removeCmd.Stderr = &removeErr
	if err := removeCmd.Run(); err != nil {
		if msg := strings.TrimSpace(removeErr.String()); msg != "" {
			return fmt.Errorf("%s", msg)
		}
		return fmt.Errorf("git update-index --force-remove failed: %w", err)
	}

	var addBuf bytes.Buffer
	hasEntries := false
	for _, p := range delta {
		entries := append([]IndexEntry(nil), targetIdx[p]...)
		sort.Slice(entries, func(i, j int) bool { return entries[i].Stage < entries[j].Stage })
		for _, e := range entries {
			hasEntries = true
			if e.Stage == 0 {
				fmt.Fprintf(&addBuf, "%s %s\t%s\x00", e.Mode, e.SHA, e.Path)
			} else {
				fmt.Fprintf(&addBuf, "%s %s %d\t%s\x00", e.Mode, e.SHA, e.Stage, e.Path)
			}
		}
	}
	if !hasEntries {
		return nil
	}
	addCmd := exec.Command("git", "-C", root, "update-index", "-z", "--index-info")
	addCmd.Stdin = &addBuf
	var addErr bytes.Buffer
	addCmd.Stderr = &addErr
	if err := addCmd.Run(); err != nil {
		if msg := strings.TrimSpace(addErr.String()); msg != "" {
			return fmt.Errorf("%s", msg)
		}
		return fmt.Errorf("git update-index --index-info failed: %w", err)
	}
	return nil
}

// resolveWorkState returns the effective working-tree state of path in a
// snapshot: an explicit tracked snapshot when present, otherwise the content of
// its stage-0 index entry, otherwise absent.
func resolveWorkState(work WorkSnapshot, idx map[string][]IndexEntry, path string) FileSnap {
	if fs, ok := work.Tracked[path]; ok {
		return fs
	}
	for _, e := range idx[path] {
		if e.Stage != 0 {
			continue
		}
		if e.Mode == "160000" {
			return FileSnap{Exists: true, Mode: e.Mode, SHA: e.SHA, TooLarge: true}
		}
		return FileSnap{Exists: true, Mode: e.Mode, SHA: e.SHA, Stored: true}
	}
	return FileSnap{Exists: false}
}

func workStatesEqual(a, b FileSnap) bool {
	if a.Exists != b.Exists {
		return false
	}
	if !a.Exists {
		return true
	}
	if a.Mode != b.Mode || a.SHA != b.SHA {
		return false
	}
	if a.SHA == "" {
		return a.TooLarge == b.TooLarge && a.Size == b.Size
	}
	return true
}

// restoreWorktreeDelta applies only the working-tree changes between expected
// and target. Files untouched by the action keep their current content, so
// newer unrelated edits survive undo/redo; paths the action changes are
// restored to the exact target snapshot (after the dirty-work guard has either
// passed or been explicitly overridden with force).
func restoreWorktreeDelta(root string, current, expected, target RepoCheckpoint, expectedIdx, targetIdx map[string][]IndexEntry, indexDelta []string) error {
	indexDeltaSet := map[string]bool{}
	for _, p := range indexDelta {
		indexDeltaSet[p] = true
	}

	delta := map[string]bool{}
	for _, p := range indexDelta {
		delta[p] = true
	}
	if expected.Work.WorkTree != "" && target.Work.WorkTree != "" && expected.Work.WorkTree != target.Work.WorkTree {
		paths, err := diffTreePaths(root, expected.Work.WorkTree, target.Work.WorkTree)
		if err != nil {
			return err
		}
		for _, p := range paths {
			delta[p] = true
		}
	}
	for p := range expected.Work.Tracked {
		delta[p] = true
	}
	for p := range target.Work.Tracked {
		delta[p] = true
	}

	skipLarge := map[string]bool{}
	for p, fs := range target.Work.Tracked {
		if fs.Exists && !fs.Stored {
			skipLarge[p] = true
		}
	}
	for p, fs := range current.Work.Tracked {
		if fs.Exists && !fs.Stored {
			skipLarge[p] = true
		}
	}

	paths := make([]string, 0, len(delta))
	for p := range delta {
		expState := resolveWorkState(expected.Work, expectedIdx, p)
		tgtState := resolveWorkState(target.Work, targetIdx, p)
		if indexDeltaSet[p] || !workStatesEqual(expState, tgtState) {
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)

	// 1. Restore paths whose target content comes from the target index (clean
	//    tracked files) via a fast native checkout of just those paths.
	checkout := []string{}
	for _, p := range paths {
		if skipLarge[p] {
			continue
		}
		if _, explicit := target.Work.Tracked[p]; explicit {
			continue
		}
		tgtState := resolveWorkState(target.Work, targetIdx, p)
		if !tgtState.Exists || !tgtState.Stored || tgtState.Mode == "160000" || len(targetIdx[p]) == 0 {
			continue
		}
		checkout = append(checkout, p)
	}
	if len(checkout) > 0 {
		var buf bytes.Buffer
		for _, p := range checkout {
			buf.WriteString(p)
			buf.WriteByte(0)
		}
		cmd := exec.Command("git", "-C", root, "checkout-index", "-f", "-z", "--stdin")
		cmd.Stdin = &buf
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			if msg := strings.TrimSpace(stderr.String()); msg != "" {
				return fmt.Errorf("%s", msg)
			}
			return fmt.Errorf("git checkout-index failed: %w", err)
		}
	}

	// 2. Apply explicit working-tree snapshots (modified/untracked files,
	//    deletions, symlinks, executable bits, conflict marker files).
	for _, p := range paths {
		if skipLarge[p] {
			continue
		}
		abs := filepath.Join(root, filepath.FromSlash(p))
		fs, explicit := target.Work.Tracked[p]
		if !explicit {
			tgtState := resolveWorkState(target.Work, targetIdx, p)
			if tgtState.Exists {
				continue // already handled by checkout-index
			}
			if cfs, ok := current.Work.Tracked[p]; ok && cfs.Exists && !cfs.Stored {
				continue
			}
			if err := removeWorktreeFile(root, abs); err != nil {
				return err
			}
			continue
		}
		if !fs.Exists {
			if cfs, ok := current.Work.Tracked[p]; ok && cfs.Exists && !cfs.Stored {
				continue
			}
			if err := removeWorktreeFile(root, abs); err != nil {
				return err
			}
			continue
		}
		if !fs.Stored || fs.SHA == "" {
			continue
		}
		data, err := readGitBlob(root, fs.SHA)
		if err != nil {
			return err
		}
		if fs.Mode == "120000" {
			if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
				return err
			}
			if fi, lerr := os.Lstat(abs); lerr == nil && !fi.IsDir() {
				_ = os.Remove(abs)
			}
			if err := os.Symlink(string(data), abs); err != nil {
				return err
			}
			continue
		}
		perm := os.FileMode(0o644)
		if fs.Mode == "100755" {
			perm = 0o755
		}
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			return err
		}
		if fi, lerr := os.Lstat(abs); lerr == nil && fi.IsDir() {
			return fmt.Errorf("cannot restore file %s: a directory exists there", p)
		}
		if err := writeFileAtomic(abs, data, perm); err != nil {
			return err
		}
	}
	return nil
}

func removeWorktreeFile(root, abs string) error {
	fi, lerr := os.Lstat(abs)
	if lerr != nil {
		if os.IsNotExist(lerr) {
			return nil
		}
		return lerr
	}
	if fi.IsDir() {
		return nil
	}
	if err := os.Remove(abs); err != nil && !os.IsNotExist(err) {
		return err
	}
	pruneEmptyParents(root, filepath.Dir(abs))
	return nil
}

func readGitBlob(root, sha string) ([]byte, error) {
	cmd := exec.Command("git", "-C", root, "cat-file", "blob", sha)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("%s", msg)
		}
		return nil, fmt.Errorf("git cat-file blob %s failed: %w", sha, err)
	}
	return stdout.Bytes(), nil
}

func pruneEmptyParents(root, dir string) {
	rootClean := filepath.Clean(root)
	for {
		dir = filepath.Clean(dir)
		if dir == rootClean || dir == "." || dir == string(filepath.Separator) || !strings.HasPrefix(dir, rootClean+string(filepath.Separator)) {
			return
		}
		if err := os.Remove(dir); err != nil {
			return
		}
		dir = filepath.Dir(dir)
	}
}

// ---- Journal persistence ----

func undoStorePath(gitDir string) string {
	return filepath.Join(gitDir, "gitgummy", "undo.json")
}

func loadUndoStore(gitDir string) (*undoStore, error) {
	store := &undoStore{Version: 1, Undo: []UndoEntry{}, Redo: []UndoEntry{}}
	data, err := os.ReadFile(undoStorePath(gitDir))
	if err != nil {
		if os.IsNotExist(err) {
			return store, nil
		}
		return nil, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return store, nil
	}
	var loaded undoStore
	if err := json.Unmarshal(data, &loaded); err != nil {
		// A corrupt journal should never brick undo for the repository; start fresh.
		return store, nil
	}
	if loaded.Undo == nil {
		loaded.Undo = []UndoEntry{}
	}
	if loaded.Redo == nil {
		loaded.Redo = []UndoEntry{}
	}
	if loaded.Version == 0 {
		loaded.Version = 1
	}
	return &loaded, nil
}

func saveUndoStore(gitDir string, store *undoStore) error {
	dir := filepath.Dir(undoStorePath(gitDir))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeFileAtomic(undoStorePath(gitDir), data, 0o644)
}

func (s *undoStore) state() UndoState {
	st := UndoState{
		UndoEntries: []UndoSummary{},
		RedoEntries: []UndoSummary{},
	}
	if n := len(s.Undo); n > 0 {
		st.CanUndo = true
		last := s.Undo[n-1]
		st.UndoLabel = last.Label
		for i := n - 1; i >= 0 && len(st.UndoEntries) < maxUndoSummaries; i-- {
			e := s.Undo[i]
			st.UndoEntries = append(st.UndoEntries, UndoSummary{ID: e.ID, Source: e.Source, Label: e.Label, Timestamp: e.Timestamp})
		}
	}
	if n := len(s.Redo); n > 0 {
		st.CanRedo = true
		last := s.Redo[n-1]
		st.RedoLabel = last.Label
		for i := n - 1; i >= 0 && len(st.RedoEntries) < maxUndoSummaries; i-- {
			e := s.Redo[i]
			st.RedoEntries = append(st.RedoEntries, UndoSummary{ID: e.ID, Source: e.Source, Label: e.Label, Timestamp: e.Timestamp})
		}
	}
	return st
}

func newUndoID() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return fmt.Sprintf("%d-%s", time.Now().UnixNano(), hex.EncodeToString(b[:]))
}

func externalReflogSubject(root string) string {
	if out, err := runGit(root, "reflog", "-1", "--format=%gs"); err == nil {
		if subject := strings.TrimSpace(out); subject != "" {
			return subject
		}
	}
	return "Git changes"
}

// ---- Small plumbing helpers ----

func runGitWithEnv(dir string, env []string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", fmt.Errorf("%s", msg)
		}
		return "", fmt.Errorf("git %s failed: %w", strings.Join(args, " "), err)
	}
	return stdout.String(), nil
}

// ---- Per-repository serialization ----

var (
	undoLocksMu sync.Mutex
	undoLocks   = map[string]*sync.Mutex{}
)

func lockUndoRepo(key string) func() {
	undoLocksMu.Lock()
	mu, ok := undoLocks[key]
	if !ok {
		mu = &sync.Mutex{}
		undoLocks[key] = mu
	}
	undoLocksMu.Unlock()
	mu.Lock()
	return mu.Unlock
}
