package git

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// ---- Test helpers -----------------------------------------------------------

// setupLfsTest isolates the global Git configuration (HOME, XDG config and
// GIT_CONFIG_GLOBAL) so tests never read or modify the real user's config, and
// skips the test when git-lfs is not installed.
func setupLfsTest(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
	if _, err := exec.LookPath("git-lfs"); err != nil {
		t.Skip("git-lfs is not installed; skipping Git LFS tests")
	}
	if err := exec.Command("git", "lfs", "version").Run(); err != nil {
		t.Skipf("git lfs is not available: %v", err)
	}
	return home
}

func runTestGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func runTestGitWithEnv(t *testing.T, dir string, extraEnv []string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), extraEnv...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// newLfsTestRepo creates a repository with local Git LFS hooks/filters and a
// committed identity in the isolated environment.
func newLfsTestRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	runTestGit(t, root, "init", "-b", "main")
	runTestGit(t, root, "config", "user.name", "GitGummy LFS Test")
	runTestGit(t, root, "config", "user.email", "lfs-test@example.com")
	if err := LfsInitRepo(root, false); err != nil {
		t.Fatalf("LfsInitRepo failed: %v", err)
	}
	return root
}

func lfsTestBinary(size int, seed byte) []byte {
	data := make([]byte, size)
	for i := range data {
		data[i] = byte((i*31 + int(seed)*17 + i/251) % 256)
	}
	return data
}

func writeLfsTestFile(t *testing.T, root, rel string, data []byte) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("MkdirAll(%s): %v", rel, err)
	}
	if err := os.WriteFile(full, data, 0o644); err != nil {
		t.Fatalf("WriteFile(%s): %v", rel, err)
	}
}

// writeLfsTestSparseFile creates a sparse file of the requested logical size so
// large-file tests stay fast and do not consume real disk blocks.
func writeLfsTestSparseFile(t *testing.T, root, rel string, size int64) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("MkdirAll(%s): %v", rel, err)
	}
	f, err := os.Create(full)
	if err != nil {
		t.Fatalf("Create(%s): %v", rel, err)
	}
	if err := f.Truncate(size); err != nil {
		_ = f.Close()
		t.Fatalf("Truncate(%s): %v", rel, err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("Close(%s): %v", rel, err)
	}
}

func lfsTestCommonDir(t *testing.T, root string) string {
	t.Helper()
	dir := runTestGit(t, root, "rev-parse", "--git-common-dir")
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(root, dir)
	}
	return filepath.Clean(dir)
}

func lfsTestCachePath(commonDir, oid string) string {
	return filepath.Join(commonDir, "lfs", "objects", oid[:2], oid[2:4], oid)
}

func readLfsTestFile(t *testing.T, root, rel string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("ReadFile(%s): %v", rel, err)
	}
	return data
}

func findLfsFile(state LfsRepoState, p string) (LfsTrackedFile, bool) {
	for _, f := range state.Files {
		if f.Path == p {
			return f, true
		}
	}
	return LfsTrackedFile{}, false
}

func requireLfsFile(t *testing.T, state LfsRepoState, p string) LfsTrackedFile {
	t.Helper()
	f, ok := findLfsFile(state, p)
	if !ok {
		t.Fatalf("LFS file %q not present in state files %+v", p, state.Files)
	}
	return f
}

func assertLfsTestPointer(t *testing.T, root, rel, wantOID string, wantSize int64) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	info, err := os.Stat(full)
	if err != nil {
		t.Fatalf("stat(%s): %v", rel, err)
	}
	if info.Size() >= 1024 {
		t.Errorf("%s: expected an LFS pointer (< 1024 bytes), got %d bytes", rel, info.Size())
	}
	data, err := os.ReadFile(full)
	if err != nil {
		t.Fatalf("ReadFile(%s): %v", rel, err)
	}
	if !bytes.HasPrefix(data, []byte(lfsPointerVersion+"\n")) {
		t.Errorf("%s: expected pointer header, got %q", rel, data)
	}
	if wantOID != "" && !bytes.Contains(data, []byte("oid sha256:"+wantOID)) {
		t.Errorf("%s: pointer does not reference oid %s: %q", rel, wantOID, data)
	}
	if wantSize >= 0 && !bytes.Contains(data, []byte(fmt.Sprintf("size %d", wantSize))) {
		t.Errorf("%s: pointer does not reference size %d: %q", rel, wantSize, data)
	}
}

func assertLfsTestBytes(t *testing.T, root, rel string, want []byte) {
	t.Helper()
	got := readLfsTestFile(t, root, rel)
	if !bytes.Equal(got, want) {
		t.Errorf("%s: content mismatch (got %d bytes, want %d bytes)", rel, len(got), len(want))
	}
}

func assertLfsTestClean(t *testing.T, root string) {
	t.Helper()
	status, err := GetWorkingStatus(root)
	if err != nil {
		t.Fatalf("GetWorkingStatus(%s): %v", root, err)
	}
	if status.Total != 0 {
		t.Errorf("expected clean working tree, got %d change(s): %+v", status.Total, status.Files)
	}
}

func globalConfigValue(key string) string {
	out, err := exec.Command("git", "config", "--global", "--get", key).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// sortedStrings returns a sorted copy; git-lfs does not guarantee the order in
// which multiple patterns are appended to .gitattributes by `git lfs track`.
func sortedStrings(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}

// ---- Tests ------------------------------------------------------------------

func TestLfsInitRepoAndTrackPatterns(t *testing.T) {
	setupLfsTest(t)

	// A plain repository has no local LFS hooks/filters yet.
	plain := t.TempDir()
	runTestGit(t, plain, "init", "-b", "main")

	state, err := GetLfsRepoState(plain)
	if err != nil {
		t.Fatalf("GetLfsRepoState(plain) failed: %v", err)
	}
	if !state.Installed {
		t.Fatal("expected Installed=true with git-lfs available")
	}
	if !strings.HasPrefix(state.Version, "git-lfs/") {
		t.Errorf("expected version like git-lfs/3.x, got %q", state.Version)
	}
	if state.HooksInitialized {
		t.Error("expected HooksInitialized=false before LfsInitRepo")
	}
	if state.RepoSkipSmudge {
		t.Error("expected RepoSkipSmudge=false by default")
	}
	if state.Patterns == nil || len(state.Patterns) != 0 {
		t.Errorf("expected non-nil empty Patterns, got %#v", state.Patterns)
	}
	if state.Files == nil || len(state.Files) != 0 {
		t.Errorf("expected non-nil empty Files, got %#v", state.Files)
	}
	if state.LargeUntracked == nil || len(state.LargeUntracked) != 0 {
		t.Errorf("expected non-nil empty LargeUntracked, got %#v", state.LargeUntracked)
	}
	if state.CacheBytes != 0 || state.CacheObjectCount != 0 {
		t.Errorf("expected empty cache, got %d bytes / %d objects", state.CacheBytes, state.CacheObjectCount)
	}

	// Initialize hooks and local filters.
	if err := LfsInitRepo(plain, false); err != nil {
		t.Fatalf("LfsInitRepo(plain) failed: %v", err)
	}
	state, err = GetLfsRepoState(plain)
	if err != nil {
		t.Fatalf("GetLfsRepoState(plain) after init failed: %v", err)
	}
	if !state.HooksInitialized {
		t.Error("expected HooksInitialized=true after LfsInitRepo")
	}
	if state.RepoSkipSmudge {
		t.Error("expected RepoSkipSmudge=false after LfsInitRepo(false)")
	}
	if state.Patterns == nil || state.Files == nil || state.LargeUntracked == nil {
		t.Error("empty state slices must be non-nil")
	}

	// Track patterns and verify .gitattributes content and parsed patterns.
	if err := LfsTrackPatterns(plain, []string{"*.bin", "*.fbx"}); err != nil {
		t.Fatalf("LfsTrackPatterns failed: %v", err)
	}
	state, err = GetLfsRepoState(plain)
	if err != nil {
		t.Fatalf("GetLfsRepoState after track failed: %v", err)
	}
	if want := []string{"*.bin", "*.fbx"}; !reflect.DeepEqual(sortedStrings(state.Patterns), want) {
		t.Errorf("Patterns = %#v, want %#v", state.Patterns, want)
	}
	attributes, err := os.ReadFile(filepath.Join(plain, ".gitattributes"))
	if err != nil {
		t.Fatalf("read .gitattributes: %v", err)
	}
	for _, want := range []string{"*.bin filter=lfs diff=lfs merge=lfs -text", "*.fbx filter=lfs diff=lfs merge=lfs -text"} {
		if !strings.Contains(string(attributes), want) {
			t.Errorf(".gitattributes missing %q:\n%s", want, attributes)
		}
	}

	// Re-tracking an existing pattern is harmless and does not duplicate it.
	if err := LfsTrackPatterns(plain, []string{"*.bin", "*.psd"}); err != nil {
		t.Fatalf("LfsTrackPatterns (re-track) failed: %v", err)
	}
	state, err = GetLfsRepoState(plain)
	if err != nil {
		t.Fatalf("GetLfsRepoState after re-track failed: %v", err)
	}
	if want := []string{"*.bin", "*.fbx", "*.psd"}; !reflect.DeepEqual(sortedStrings(state.Patterns), want) {
		t.Errorf("Patterns after re-track = %#v, want %#v", state.Patterns, want)
	}

	// Untrack one pattern.
	if err := LfsUntrackPattern(plain, "*.fbx"); err != nil {
		t.Fatalf("LfsUntrackPattern failed: %v", err)
	}
	state, err = GetLfsRepoState(plain)
	if err != nil {
		t.Fatalf("GetLfsRepoState after untrack failed: %v", err)
	}
	if want := []string{"*.bin", "*.psd"}; !reflect.DeepEqual(sortedStrings(state.Patterns), want) {
		t.Errorf("Patterns after untrack = %#v, want %#v", state.Patterns, want)
	}
	attributes, err = os.ReadFile(filepath.Join(plain, ".gitattributes"))
	if err != nil {
		t.Fatalf("read .gitattributes: %v", err)
	}
	if strings.Contains(string(attributes), "*.fbx filter=lfs") {
		t.Errorf(".gitattributes still tracks *.fbx:\n%s", attributes)
	}

	// Input validation.
	for _, patterns := range [][]string{nil, {}, {"   "}, {"*.bin", "  "}, {"-odd.bin"}, {"bad\npattern"}} {
		if err := LfsTrackPatterns(plain, patterns); err == nil {
			t.Errorf("LfsTrackPatterns(%q): expected error, got nil", patterns)
		}
	}
	for _, pattern := range []string{"", "   ", "-odd.bin", "bad\npattern"} {
		if err := LfsUntrackPattern(plain, pattern); err == nil {
			t.Errorf("LfsUntrackPattern(%q): expected error, got nil", pattern)
		}
	}
	state, err = GetLfsRepoState(plain)
	if err != nil {
		t.Fatalf("GetLfsRepoState after invalid changes failed: %v", err)
	}
	if want := []string{"*.bin", "*.psd"}; !reflect.DeepEqual(sortedStrings(state.Patterns), want) {
		t.Errorf("failed track/untrack calls modified .gitattributes: %#v", state.Patterns)
	}

	// Skip-smudge can be switched on and off for the repository.
	if err := LfsInitRepo(plain, true); err != nil {
		t.Fatalf("LfsInitRepo(skipSmudge=true) failed: %v", err)
	}
	state, err = GetLfsRepoState(plain)
	if err != nil {
		t.Fatalf("GetLfsRepoState after skip-smudge init failed: %v", err)
	}
	if !state.RepoSkipSmudge {
		t.Error("expected RepoSkipSmudge=true after LfsInitRepo(true)")
	}
	if !state.HooksInitialized {
		t.Error("expected HooksInitialized=true with skip-smudge")
	}
	if err := LfsInitRepo(plain, false); err != nil {
		t.Fatalf("LfsInitRepo(skipSmudge=false) failed: %v", err)
	}
	state, err = GetLfsRepoState(plain)
	if err != nil {
		t.Fatalf("GetLfsRepoState after normal init failed: %v", err)
	}
	if state.RepoSkipSmudge {
		t.Error("expected RepoSkipSmudge=false after LfsInitRepo(false)")
	}
}

func TestLfsRepoStateWithTrackedFiles(t *testing.T) {
	setupLfsTest(t)
	repo := newLfsTestRepo(t)

	if err := LfsTrackPatterns(repo, []string{"*.bin", "*.fbx"}); err != nil {
		t.Fatalf("LfsTrackPatterns failed: %v", err)
	}
	aData := lfsTestBinary(200_000, 1)
	bData := lfsTestBinary(128_003, 2)
	writeLfsTestFile(t, repo, "assets/a.bin", aData)
	writeLfsTestFile(t, repo, "assets/b.fbx", bData)
	writeLfsTestFile(t, repo, "docs/readme.txt", []byte("not tracked by LFS\n"))
	runTestGit(t, repo, "add", ".gitattributes", "assets/a.bin", "assets/b.fbx", "docs/readme.txt")
	runTestGit(t, repo, "commit", "-m", "add LFS assets")

	state, err := GetLfsRepoState(repo)
	if err != nil {
		t.Fatalf("GetLfsRepoState failed: %v", err)
	}
	if !state.Installed || !strings.HasPrefix(state.Version, "git-lfs/") {
		t.Errorf("expected installed git-lfs, got installed=%v version=%q", state.Installed, state.Version)
	}
	if !state.HooksInitialized {
		t.Error("expected HooksInitialized=true")
	}
	if state.RepoSkipSmudge {
		t.Error("expected RepoSkipSmudge=false")
	}
	if want := []string{"*.bin", "*.fbx"}; !reflect.DeepEqual(sortedStrings(state.Patterns), want) {
		t.Errorf("Patterns = %#v, want %#v", state.Patterns, want)
	}
	if len(state.Files) != 2 {
		t.Fatalf("expected 2 LFS files, got %+v", state.Files)
	}
	// Files must be sorted by path.
	if state.Files[0].Path != "assets/a.bin" || state.Files[1].Path != "assets/b.fbx" {
		t.Errorf("Files not sorted by path: %+v", state.Files)
	}

	commonDir := lfsTestCommonDir(t, repo)
	expected := map[string]struct {
		data []byte
		size int64
	}{
		"assets/a.bin": {aData, int64(len(aData))},
		"assets/b.fbx": {bData, int64(len(bData))},
	}
	for rel, want := range expected {
		f := requireLfsFile(t, state, rel)
		if f.Size != want.size {
			t.Errorf("%s: Size = %d, want %d", rel, f.Size, want.size)
		}
		if len(f.OID) != 64 {
			t.Errorf("%s: expected 64-char sha256 oid, got %q", rel, f.OID)
		}
		if f.OID != strings.ToLower(f.OID) {
			t.Errorf("%s: expected lowercase oid, got %q", rel, f.OID)
		}
		if !f.Downloaded {
			t.Errorf("%s: expected Downloaded=true after commit", rel)
		}
		cachePath := lfsTestCachePath(commonDir, f.OID)
		info, statErr := os.Stat(cachePath)
		if statErr != nil {
			t.Errorf("%s: cache object missing at %s: %v", rel, cachePath, statErr)
			continue
		}
		if info.Size() != want.size {
			t.Errorf("%s: cache object size = %d, want %d", rel, info.Size(), want.size)
		}
		if got := readLfsTestFile(t, repo, rel); !bytes.Equal(got, want.data) {
			t.Errorf("%s: worktree content does not match committed bytes", rel)
		}
	}

	wantCacheBytes := int64(len(aData) + len(bData))
	if state.CacheBytes != wantCacheBytes {
		t.Errorf("CacheBytes = %d, want %d", state.CacheBytes, wantCacheBytes)
	}
	if state.CacheObjectCount != 2 {
		t.Errorf("CacheObjectCount = %d, want 2", state.CacheObjectCount)
	}
	if len(state.LargeUntracked) != 0 {
		t.Errorf("expected no large untracked files, got %+v", state.LargeUntracked)
	}
	assertLfsTestClean(t, repo)
}

func TestLfsOffloadAndHydrate(t *testing.T) {
	setupLfsTest(t)
	repo := newLfsTestRepo(t)

	if err := LfsTrackPatterns(repo, []string{"*.bin"}); err != nil {
		t.Fatalf("LfsTrackPatterns failed: %v", err)
	}
	original := lfsTestBinary(300_000, 3)
	writeLfsTestFile(t, repo, "assets/model.bin", original)
	writeLfsTestFile(t, repo, "docs/readme.md", []byte("readme\n"))
	runTestGit(t, repo, "add", ".gitattributes", "assets/model.bin", "docs/readme.md")
	runTestGit(t, repo, "commit", "-m", "add model")

	before, err := GetLfsRepoState(repo)
	if err != nil {
		t.Fatalf("GetLfsRepoState before offload failed: %v", err)
	}
	beforeFile := requireLfsFile(t, before, "assets/model.bin")
	if !beforeFile.Downloaded {
		t.Fatal("expected model.bin Downloaded=true before offload")
	}
	if beforeFile.Size != int64(len(original)) {
		t.Fatalf("Size = %d, want %d", beforeFile.Size, len(original))
	}
	if before.CacheBytes <= 0 || before.CacheObjectCount != 1 {
		t.Fatalf("expected populated cache before offload, got %d bytes / %d objects", before.CacheBytes, before.CacheObjectCount)
	}

	if err := LfsOffloadFiles(repo, []string{"./assets/model.bin"}); err != nil {
		t.Fatalf("LfsOffloadFiles failed: %v", err)
	}

	// The working-tree file is now the small LFS pointer; the index stays clean.
	assertLfsTestPointer(t, repo, "assets/model.bin", beforeFile.OID, beforeFile.Size)
	if info, err := os.Stat(filepath.Join(repo, "assets/model.bin")); err != nil || info.Size() >= 1024 {
		t.Errorf("expected offloaded file < 1024 bytes, stat=%v err=%v", info, err)
	}
	assertLfsTestClean(t, repo)

	offloaded, err := GetLfsRepoState(repo)
	if err != nil {
		t.Fatalf("GetLfsRepoState after offload failed: %v", err)
	}
	offloadedFile := requireLfsFile(t, offloaded, "assets/model.bin")
	if offloadedFile.Downloaded {
		t.Error("expected Downloaded=false after offload")
	}
	if offloadedFile.OID != beforeFile.OID || offloadedFile.Size != beforeFile.Size {
		t.Errorf("offload changed reported oid/size: %+v -> %+v", beforeFile, offloadedFile)
	}
	if offloaded.CacheBytes != before.CacheBytes || offloaded.CacheObjectCount != before.CacheObjectCount {
		t.Errorf("offload should not touch the cache: before %d/%d, after %d/%d",
			before.CacheBytes, before.CacheObjectCount, offloaded.CacheBytes, offloaded.CacheObjectCount)
	}

	// Offloading an already-pointer file is an idempotent no-op.
	if err := LfsOffloadFiles(repo, []string{"assets/model.bin"}); err != nil {
		t.Fatalf("second LfsOffloadFiles failed: %v", err)
	}
	assertLfsTestPointer(t, repo, "assets/model.bin", beforeFile.OID, beforeFile.Size)
	assertLfsTestClean(t, repo)

	// Pulling the file hydrates it from the local cache (no remote configured).
	out, err := LfsPull(repo, "", []string{"./assets/model.bin"})
	if err != nil {
		t.Fatalf("LfsPull(include cached) failed: %v (output=%q)", err, out)
	}
	assertLfsTestBytes(t, repo, "assets/model.bin", original)
	assertLfsTestClean(t, repo)

	hydrated, err := GetLfsRepoState(repo)
	if err != nil {
		t.Fatalf("GetLfsRepoState after hydrate failed: %v", err)
	}
	if !requireLfsFile(t, hydrated, "assets/model.bin").Downloaded {
		t.Error("expected Downloaded=true after LfsPull hydrated the file")
	}
	if got := readLfsTestFile(t, repo, "assets/model.bin"); !bytes.Equal(got, original) {
		t.Error("hydrated file content does not match the original bytes")
	}
}

func TestLfsOffloadRefusesDirtyAndNonLFS(t *testing.T) {
	setupLfsTest(t)
	repo := newLfsTestRepo(t)

	if err := LfsTrackPatterns(repo, []string{"*.bin"}); err != nil {
		t.Fatalf("LfsTrackPatterns failed: %v", err)
	}
	cleanData := lfsTestBinary(80_000, 4)
	dirtyData := lfsTestBinary(70_000, 5)
	writeLfsTestFile(t, repo, "assets/clean.bin", cleanData)
	writeLfsTestFile(t, repo, "assets/dirty.bin", dirtyData)
	writeLfsTestFile(t, repo, "notes.txt", bytes.Repeat([]byte("note "), 600)) // > 1024 bytes, not LFS
	runTestGit(t, repo, "add", ".gitattributes", "assets/clean.bin", "assets/dirty.bin", "notes.txt")
	runTestGit(t, repo, "commit", "-m", "initial")

	// All-or-nothing: a clean file listed alongside a modified one must not be
	// mutated when the batch is rejected.
	modifiedData := lfsTestBinary(70_000, 9)
	writeLfsTestFile(t, repo, "assets/dirty.bin", modifiedData)
	if err := LfsOffloadFiles(repo, []string{"assets/clean.bin", "assets/dirty.bin"}); err == nil {
		t.Fatal("expected LfsOffloadFiles to refuse a modified file")
	}
	assertLfsTestBytes(t, repo, "assets/clean.bin", cleanData)
	assertLfsTestBytes(t, repo, "assets/dirty.bin", modifiedData)

	// Unstaged modification is refused.
	if err := LfsOffloadFiles(repo, []string{"assets/dirty.bin"}); err == nil {
		t.Fatal("expected LfsOffloadFiles to refuse an unstaged modification")
	}
	assertLfsTestBytes(t, repo, "assets/dirty.bin", modifiedData)

	// Staged modification is refused as well.
	runTestGit(t, repo, "add", "assets/dirty.bin")
	if err := LfsOffloadFiles(repo, []string{"assets/dirty.bin"}); err == nil {
		t.Fatal("expected LfsOffloadFiles to refuse a staged modification")
	}
	assertLfsTestBytes(t, repo, "assets/dirty.bin", modifiedData)
	runTestGit(t, repo, "reset", "--hard", "HEAD")
	assertLfsTestClean(t, repo)

	// Untracked new file (even matching an LFS pattern) is refused.
	newData := lfsTestBinary(60_000, 8)
	writeLfsTestFile(t, repo, "assets/new.bin", newData)
	if err := LfsOffloadFiles(repo, []string{"assets/new.bin"}); err == nil {
		t.Fatal("expected LfsOffloadFiles to refuse an uncommitted file")
	}
	assertLfsTestBytes(t, repo, "assets/new.bin", newData)
	if err := os.Remove(filepath.Join(repo, "assets/new.bin")); err != nil {
		t.Fatalf("remove untracked file: %v", err)
	}

	// A committed non-LFS file is refused.
	if err := LfsOffloadFiles(repo, []string{"notes.txt"}); err == nil {
		t.Fatal("expected LfsOffloadFiles to refuse a non-LFS file")
	}

	// Missing paths, directories and empty entries are refused.
	for _, bad := range [][]string{{"assets/missing.bin"}, {"assets"}, {""}, {"   "}, {"../outside.bin"}} {
		if err := LfsOffloadFiles(repo, bad); err == nil {
			t.Errorf("LfsOffloadFiles(%q): expected error, got nil", bad)
		}
	}
	assertLfsTestClean(t, repo)

	// Symlinks are never replaced by a pointer.
	cleanFull := filepath.Join(repo, "assets", "clean.bin")
	if err := os.Remove(cleanFull); err != nil {
		t.Fatalf("remove clean.bin: %v", err)
	}
	if err := os.Symlink(filepath.Join(repo, "notes.txt"), cleanFull); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if err := LfsOffloadFiles(repo, []string{"assets/clean.bin"}); err == nil {
		t.Fatal("expected LfsOffloadFiles to refuse a symlink")
	}
	if info, err := os.Lstat(cleanFull); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected symlink to remain untouched, info=%v err=%v", info, err)
	}
	runTestGit(t, repo, "checkout", "--", "assets/clean.bin")
	assertLfsTestBytes(t, repo, "assets/clean.bin", cleanData)
	assertLfsTestClean(t, repo)

	// Safety: with no local cache copy and HEAD not reachable from any
	// remote-tracking branch, offloading would remove the only copy and must be
	// refused. The working-tree file must stay intact.
	commonDir := lfsTestCommonDir(t, repo)
	if err := os.RemoveAll(filepath.Join(commonDir, "lfs", "objects")); err != nil {
		t.Fatalf("remove local LFS cache: %v", err)
	}
	err := LfsOffloadFiles(repo, []string{"assets/clean.bin"})
	if err == nil {
		t.Fatal("expected LfsOffloadFiles to refuse when the LFS object is neither cached nor pushed")
	}
	if !strings.Contains(err.Error(), "local cache") {
		t.Errorf("expected a clear safety error mentioning the local cache, got: %v", err)
	}
	assertLfsTestBytes(t, repo, "assets/clean.bin", cleanData)
	if info, statErr := os.Stat(cleanFull); statErr != nil || info.Size() != int64(len(cleanData)) {
		t.Errorf("refused offload modified the file: stat=%v err=%v", info, statErr)
	}
}

func TestLfsPrune(t *testing.T) {
	setupLfsTest(t)
	repo := newLfsTestRepo(t)

	remoteRoot := t.TempDir()
	bare := filepath.Join(remoteRoot, "remote.git")
	runTestGit(t, remoteRoot, "init", "--bare", "-b", "main", bare)
	runTestGit(t, repo, "remote", "add", "origin", bare)
	if err := LfsTrackPatterns(repo, []string{"*.bin"}); err != nil {
		t.Fatalf("LfsTrackPatterns failed: %v", err)
	}

	keepData := lfsTestBinary(120_000, 11)
	writeLfsTestFile(t, repo, "assets/keep.bin", keepData)
	runTestGit(t, repo, "add", ".gitattributes", "assets/keep.bin")
	runTestGit(t, repo, "commit", "-m", "add keep")
	runTestGit(t, repo, "push", "-u", "origin", "main")

	// An old commit referencing a second object, pushed to origin, then removed
	// from the current tree. Old dates plus zero prune offset make the object
	// eligible for pruning (it is neither current nor recent nor unpushed).
	oldData := lfsTestBinary(77_000, 12)
	writeLfsTestFile(t, repo, "assets/old.bin", oldData)
	runTestGit(t, repo, "add", "assets/old.bin")
	runTestGitWithEnv(t, repo,
		[]string{"GIT_AUTHOR_DATE=2020-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2020-01-01T00:00:00Z"},
		"commit", "-m", "add old")
	runTestGit(t, repo, "push", "origin", "main")

	oldState, err := GetLfsRepoState(repo)
	if err != nil {
		t.Fatalf("GetLfsRepoState (with old.bin) failed: %v", err)
	}
	oldFile := requireLfsFile(t, oldState, "assets/old.bin")
	keepFile := requireLfsFile(t, oldState, "assets/keep.bin")
	commonDir := lfsTestCommonDir(t, repo)
	oldCache := lfsTestCachePath(commonDir, oldFile.OID)
	keepCache := lfsTestCachePath(commonDir, keepFile.OID)
	if _, err := os.Stat(oldCache); err != nil {
		t.Fatalf("expected old object in cache before removal: %v", err)
	}
	if _, err := os.Stat(keepCache); err != nil {
		t.Fatalf("expected keep object in cache: %v", err)
	}

	runTestGit(t, repo, "rm", "-q", "assets/old.bin")
	runTestGitWithEnv(t, repo,
		[]string{"GIT_AUTHOR_DATE=2020-01-02T00:00:00Z", "GIT_COMMITTER_DATE=2020-01-02T00:00:00Z"},
		"commit", "-m", "remove old")
	runTestGit(t, repo, "push", "origin", "main")

	// Remove the "recent" retention windows so the result does not depend on
	// git-lfs's defaults; only the current checkout should protect keep.bin.
	runTestGit(t, repo, "config", "lfs.pruneoffsetdays", "0")
	runTestGit(t, repo, "config", "lfs.fetchrecentrefsdays", "0")
	runTestGit(t, repo, "config", "lfs.fetchrecentcommitsdays", "0")

	// Dry run: reports what would be pruned and deletes nothing.
	dry, err := LfsPrune(repo, true)
	if err != nil {
		t.Fatalf("LfsPrune(dryRun=true) failed: %v", err)
	}
	if !dry.DryRun {
		t.Error("expected DryRun=true in result")
	}
	if strings.TrimSpace(dry.Summary) == "" {
		t.Error("expected a non-empty dry-run prune summary")
	}
	if !strings.Contains(strings.ToLower(dry.Summary), "prun") {
		t.Errorf("unexpected dry-run summary: %q", dry.Summary)
	}
	if _, err := os.Stat(oldCache); err != nil {
		t.Errorf("dry-run must not delete the old object: %v", err)
	}
	if _, err := os.Stat(keepCache); err != nil {
		t.Errorf("dry-run must not delete the current object: %v", err)
	}

	// Real prune: removes the unreferenced old object, retains the current one.
	real, err := LfsPrune(repo, false)
	if err != nil {
		t.Fatalf("LfsPrune(dryRun=false) failed: %v", err)
	}
	if real.DryRun {
		t.Error("expected DryRun=false in result")
	}
	if strings.TrimSpace(real.Summary) == "" {
		t.Error("expected a non-empty prune summary")
	}
	if _, err := os.Stat(oldCache); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expected old object to be pruned, stat error = %v", err)
	}
	keepInfo, err := os.Stat(keepCache)
	if err != nil {
		t.Fatalf("current object must be retained after prune: %v", err)
	}
	if keepInfo.Size() != int64(len(keepData)) {
		t.Errorf("retained cache object size = %d, want %d", keepInfo.Size(), len(keepData))
	}

	prunedState, err := GetLfsRepoState(repo)
	if err != nil {
		t.Fatalf("GetLfsRepoState after prune failed: %v", err)
	}
	if len(prunedState.Files) != 1 || prunedState.Files[0].Path != "assets/keep.bin" {
		t.Errorf("expected only assets/keep.bin in state, got %+v", prunedState.Files)
	}
	keepAfter := requireLfsFile(t, prunedState, "assets/keep.bin")
	if !keepAfter.Downloaded {
		t.Error("expected current LFS file to remain downloaded after prune")
	}
	if prunedState.CacheObjectCount != 1 {
		t.Errorf("CacheObjectCount after prune = %d, want 1", prunedState.CacheObjectCount)
	}
	if prunedState.CacheBytes != int64(len(keepData)) {
		t.Errorf("CacheBytes after prune = %d, want %d", prunedState.CacheBytes, len(keepData))
	}
	assertLfsTestBytes(t, repo, "assets/keep.bin", keepData)
	assertLfsTestClean(t, repo)
}

func TestLfsLargeUntrackedDetection(t *testing.T) {
	setupLfsTest(t)
	repo := newLfsTestRepo(t)

	if err := LfsTrackPatterns(repo, []string{"*.bin"}); err != nil {
		t.Fatalf("LfsTrackPatterns failed: %v", err)
	}
	const threshold = int64(50 * 1024 * 1024)

	// Baseline: a small LFS file, a small non-LFS file that will be modified,
	// and a large non-LFS file that will be renamed.
	writeLfsTestFile(t, repo, "assets/small.bin", lfsTestBinary(1024, 21))
	writeLfsTestFile(t, repo, "docs/manual.pdf", []byte("manual v1\n"))
	writeLfsTestFile(t, repo, "assets/small.txt", bytes.Repeat([]byte("s"), 32))
	writeLfsTestSparseFile(t, repo, "docs/rename-me.log", threshold+2)
	runTestGit(t, repo, "add", ".gitattributes", "assets/small.bin", "assets/small.txt", "docs/manual.pdf", "docs/rename-me.log")
	runTestGit(t, repo, "commit", "-m", "baseline")

	// Changed tracked file that grew large (non-LFS).
	writeLfsTestSparseFile(t, repo, "docs/manual.pdf", threshold+5)
	// Staged rename of a large non-LFS file: "R  new\0old\0" in -z porcelain.
	runTestGit(t, repo, "mv", "docs/rename-me.log", "docs/renamed file.log")
	// Staged new large non-LFS file.
	writeLfsTestSparseFile(t, repo, "docs/staged.pdf", threshold+7)
	runTestGit(t, repo, "add", "docs/staged.pdf")

	// Untracked files: large non-LFS, exact-threshold no-extension, path with a
	// space, a large file matched by the LFS pattern, and a small non-LFS file.
	writeLfsTestSparseFile(t, repo, "assets/boss.fbx", threshold+1)
	writeLfsTestSparseFile(t, repo, "assets/RAW", threshold)
	writeLfsTestSparseFile(t, repo, "assets/big model.fbx", threshold+3)
	writeLfsTestSparseFile(t, repo, "assets/lfs-pending.bin", threshold+10)
	writeLfsTestFile(t, repo, "assets/tiny.txt", []byte("tiny\n"))

	state, err := GetLfsRepoState(repo)
	if err != nil {
		t.Fatalf("GetLfsRepoState failed: %v", err)
	}

	expected := []LfsLargeUntrackedFile{
		{Path: "assets/RAW", Size: threshold, Extension: "RAW"},
		{Path: "assets/big model.fbx", Size: threshold + 3, Extension: "*.fbx"},
		{Path: "assets/boss.fbx", Size: threshold + 1, Extension: "*.fbx"},
		{Path: "docs/manual.pdf", Size: threshold + 5, Extension: "*.pdf"},
		{Path: "docs/renamed file.log", Size: threshold + 2, Extension: "*.log"},
		{Path: "docs/staged.pdf", Size: threshold + 7, Extension: "*.pdf"},
	}
	if !reflect.DeepEqual(state.LargeUntracked, expected) {
		t.Fatalf("LargeUntracked mismatch:\n got: %+v\nwant: %+v", state.LargeUntracked, expected)
	}
	// Sorted deterministically by path, and never contains the old rename path
	// or any LFS-tracked / small file.
	paths := make([]string, len(state.LargeUntracked))
	for i, f := range state.LargeUntracked {
		paths[i] = f.Path
	}
	if !sort.StringsAreSorted(paths) {
		t.Errorf("LargeUntracked is not sorted by path: %v", paths)
	}
	for _, unwanted := range []string{"docs/rename-me.log", "assets/lfs-pending.bin", "assets/small.bin", "assets/tiny.txt"} {
		for _, f := range state.LargeUntracked {
			if f.Path == unwanted {
				t.Errorf("LargeUntracked must not include %q", unwanted)
			}
		}
	}
}

func TestLfsPushAndPullRemote(t *testing.T) {
	setupLfsTest(t)
	repo := newLfsTestRepo(t)

	remoteRoot := t.TempDir()
	bare := filepath.Join(remoteRoot, "remote.git")
	runTestGit(t, remoteRoot, "init", "--bare", "-b", "main", bare)
	runTestGit(t, repo, "remote", "add", "origin", bare)
	if err := LfsTrackPatterns(repo, []string{"*.bin", "*.fbx"}); err != nil {
		t.Fatalf("LfsTrackPatterns failed: %v", err)
	}

	aData := lfsTestBinary(300_000, 31)
	bData := lfsTestBinary(150_000, 32)
	writeLfsTestFile(t, repo, "assets/a.bin", aData)
	writeLfsTestFile(t, repo, "assets/b.fbx", bData)
	writeLfsTestFile(t, repo, "docs/readme.md", []byte("hello lfs\n"))
	runTestGit(t, repo, "add", ".gitattributes", "assets", "docs/readme.md")
	runTestGit(t, repo, "commit", "-m", "add LFS assets")

	state, err := GetLfsRepoState(repo)
	if err != nil {
		t.Fatalf("GetLfsRepoState failed: %v", err)
	}
	aFile := requireLfsFile(t, state, "assets/a.bin")
	bFile := requireLfsFile(t, state, "assets/b.fbx")
	remoteObj := func(oid string) string {
		return filepath.Join(bare, "lfs", "objects", oid[:2], oid[2:4], oid)
	}

	// LfsPush uploads the objects referenced by HEAD. It must run before the
	// branch is pushed: git-lfs filters out objects already referenced by the
	// local clone of the remote (and a normal `git push` would upload them via
	// the pre-push hook anyway).
	for _, f := range state.Files {
		if _, err := os.Stat(remoteObj(f.OID)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected %s to be absent from the remote before LfsPush (stat err=%v)", f.Path, err)
		}
	}

	// With no explicit remote, LfsPush prefers origin.
	if out, err := LfsPush(repo, ""); err != nil {
		t.Fatalf("LfsPush(default) failed: %v (output=%q)", err, out)
	}
	for _, f := range []LfsTrackedFile{aFile, bFile} {
		info, err := os.Stat(remoteObj(f.OID))
		if err != nil {
			t.Fatalf("expected LFS object for %s on remote after LfsPush: %v", f.Path, err)
		}
		if info.Size() != f.Size {
			t.Errorf("remote object size for %s = %d, want %d", f.Path, info.Size(), f.Size)
		}
	}
	// Push the branch without running the pre-push hook (the objects are already
	// on the remote thanks to LfsPush); -u sets the upstream used as the default
	// remote by the full pull below.
	runTestGit(t, repo, "push", "--no-verify", "-u", "origin", "main")
	// Explicit remote and an idempotent second push both succeed.
	if out, err := LfsPush(repo, "origin"); err != nil {
		t.Fatalf("LfsPush(origin) failed: %v (output=%q)", err, out)
	}

	// Full pull from the default remote after deleting the local cache and
	// offloading must re-download the objects.
	commonDir := lfsTestCommonDir(t, repo)
	if err := os.RemoveAll(filepath.Join(commonDir, "lfs", "objects")); err != nil {
		t.Fatalf("remove local LFS cache: %v", err)
	}
	// The objects are no longer cached, but HEAD is reachable from origin/main
	// (a remote-tracking ref), so the offload safety check must still allow it.
	if err := LfsOffloadFiles(repo, []string{"assets/a.bin", "assets/b.fbx"}); err != nil {
		t.Fatalf("LfsOffloadFiles with empty cache but pushed HEAD failed: %v", err)
	}
	// A status refresh during offload may repopulate the cache; clear it again
	// so the full pull below has to download from the remote.
	if err := os.RemoveAll(filepath.Join(commonDir, "lfs", "objects")); err != nil {
		t.Fatalf("clear local LFS cache after offload: %v", err)
	}
	emptied, err := GetLfsRepoState(repo)
	if err != nil {
		t.Fatalf("GetLfsRepoState with empty cache failed: %v", err)
	}
	for _, rel := range []string{"assets/a.bin", "assets/b.fbx"} {
		if requireLfsFile(t, emptied, rel).Downloaded {
			t.Errorf("%s: expected Downloaded=false after offload with empty cache", rel)
		}
	}
	if emptied.CacheObjectCount != 0 || emptied.CacheBytes != 0 {
		t.Errorf("expected empty cache, got %d bytes / %d objects", emptied.CacheBytes, emptied.CacheObjectCount)
	}

	out, err := LfsPull(repo, "", nil)
	if err != nil {
		t.Fatalf("LfsPull(default remote, all) failed: %v (output=%q)", err, out)
	}
	assertLfsTestBytes(t, repo, "assets/a.bin", aData)
	assertLfsTestBytes(t, repo, "assets/b.fbx", bData)
	assertLfsTestClean(t, repo)
	afterPull, err := GetLfsRepoState(repo)
	if err != nil {
		t.Fatalf("GetLfsRepoState after full pull failed: %v", err)
	}
	for _, rel := range []string{"assets/a.bin", "assets/b.fbx"} {
		if !requireLfsFile(t, afterPull, rel).Downloaded {
			t.Errorf("%s: expected Downloaded=true after full pull", rel)
		}
	}
	if afterPull.CacheObjectCount != 2 {
		t.Errorf("CacheObjectCount after full pull = %d, want 2", afterPull.CacheObjectCount)
	}

	// Selective pull from the remote: only the requested object is downloaded
	// and hydrated, the other stays a pointer.
	if err := LfsOffloadFiles(repo, []string{"assets/a.bin", "assets/b.fbx"}); err != nil {
		t.Fatalf("second LfsOffloadFiles failed: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(commonDir, "lfs", "objects")); err != nil {
		t.Fatalf("remove local LFS cache again: %v", err)
	}
	out, err = LfsPull(repo, "origin", []string{"assets/a.bin"})
	if err != nil {
		t.Fatalf("selective LfsPull(assets/a.bin) failed: %v (output=%q)", err, out)
	}
	assertLfsTestBytes(t, repo, "assets/a.bin", aData)
	assertLfsTestPointer(t, repo, "assets/b.fbx", bFile.OID, bFile.Size)
	assertLfsTestClean(t, repo)
	selective, err := GetLfsRepoState(repo)
	if err != nil {
		t.Fatalf("GetLfsRepoState after selective pull failed: %v", err)
	}
	if !requireLfsFile(t, selective, "assets/a.bin").Downloaded {
		t.Error("expected assets/a.bin Downloaded=true after selective pull")
	}
	if requireLfsFile(t, selective, "assets/b.fbx").Downloaded {
		t.Error("expected assets/b.fbx Downloaded=false after selective pull")
	}
	if selective.CacheObjectCount != 1 {
		t.Errorf("CacheObjectCount after selective pull = %d, want 1", selective.CacheObjectCount)
	}
	if _, err := os.Stat(lfsTestCachePath(commonDir, bFile.OID)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("selective pull should not have fetched assets/b.fbx, stat err=%v", err)
	}

	// Pull the second file; the first stays hydrated.
	out, err = LfsPull(repo, "origin", []string{"./assets/b.fbx"})
	if err != nil {
		t.Fatalf("selective LfsPull(assets/b.fbx) failed: %v (output=%q)", err, out)
	}
	assertLfsTestBytes(t, repo, "assets/a.bin", aData)
	assertLfsTestBytes(t, repo, "assets/b.fbx", bData)
	assertLfsTestClean(t, repo)
	finalState, err := GetLfsRepoState(repo)
	if err != nil {
		t.Fatalf("GetLfsRepoState after second selective pull failed: %v", err)
	}
	for _, rel := range []string{"assets/a.bin", "assets/b.fbx"} {
		if !requireLfsFile(t, finalState, rel).Downloaded {
			t.Errorf("%s: expected Downloaded=true after pulling it", rel)
		}
	}
	if finalState.CacheObjectCount != 2 {
		t.Errorf("CacheObjectCount at end = %d, want 2", finalState.CacheObjectCount)
	}
}

func TestLfsPushRemoteSelection(t *testing.T) {
	setupLfsTest(t)

	// No remote configured: LfsPush must return a clear error.
	noRemote := newLfsTestRepo(t)
	if err := LfsTrackPatterns(noRemote, []string{"*.bin"}); err != nil {
		t.Fatalf("LfsTrackPatterns failed: %v", err)
	}
	writeLfsTestFile(t, noRemote, "assets/x.bin", lfsTestBinary(20_000, 41))
	runTestGit(t, noRemote, "add", ".gitattributes", "assets/x.bin")
	runTestGit(t, noRemote, "commit", "-m", "add x")
	if _, err := LfsPush(noRemote, ""); err == nil {
		t.Fatal("expected LfsPush to fail when no remote is configured")
	} else if !strings.Contains(strings.ToLower(err.Error()), "remote") {
		t.Errorf("expected error to mention the missing remote, got: %v", err)
	}

	// Without an "origin", LfsPush falls back to the first configured remote.
	repo := newLfsTestRepo(t)
	remoteRoot := t.TempDir()
	bare := filepath.Join(remoteRoot, "backup.git")
	runTestGit(t, remoteRoot, "init", "--bare", "-b", "main", bare)
	runTestGit(t, repo, "remote", "add", "backup", bare)
	if err := LfsTrackPatterns(repo, []string{"*.bin"}); err != nil {
		t.Fatalf("LfsTrackPatterns failed: %v", err)
	}
	writeLfsTestFile(t, repo, "assets/y.bin", lfsTestBinary(25_000, 42))
	runTestGit(t, repo, "add", ".gitattributes", "assets/y.bin")
	runTestGit(t, repo, "commit", "-m", "add y")
	state, err := GetLfsRepoState(repo)
	if err != nil {
		t.Fatalf("GetLfsRepoState failed: %v", err)
	}
	yFile := requireLfsFile(t, state, "assets/y.bin")

	if out, err := LfsPush(repo, ""); err != nil {
		t.Fatalf("LfsPush with non-origin remote failed: %v (output=%q)", err, out)
	}
	remotePath := filepath.Join(bare, "lfs", "objects", yFile.OID[:2], yFile.OID[2:4], yFile.OID)
	if _, err := os.Stat(remotePath); err != nil {
		t.Fatalf("expected object on fallback remote after LfsPush: %v", err)
	}
	runTestGit(t, repo, "push", "--no-verify", "-u", "backup", "main")
}

func TestLfsSelectivePullOffline(t *testing.T) {
	setupLfsTest(t)
	repo := newLfsTestRepo(t) // no remote configured

	if err := LfsTrackPatterns(repo, []string{"*.bin"}); err != nil {
		t.Fatalf("LfsTrackPatterns failed: %v", err)
	}
	oneData := lfsTestBinary(180_000, 51)
	twoData := lfsTestBinary(140_000, 52)
	writeLfsTestFile(t, repo, "assets/one.bin", oneData)
	writeLfsTestFile(t, repo, "assets/two.bin", twoData)
	runTestGit(t, repo, "add", ".gitattributes", "assets/one.bin", "assets/two.bin")
	runTestGit(t, repo, "commit", "-m", "add two LFS files")

	state, err := GetLfsRepoState(repo)
	if err != nil {
		t.Fatalf("GetLfsRepoState failed: %v", err)
	}
	oneFile := requireLfsFile(t, state, "assets/one.bin")
	twoFile := requireLfsFile(t, state, "assets/two.bin")

	if err := LfsOffloadFiles(repo, []string{"assets/one.bin", "assets/two.bin"}); err != nil {
		t.Fatalf("LfsOffloadFiles failed: %v", err)
	}
	assertLfsTestPointer(t, repo, "assets/one.bin", oneFile.OID, oneFile.Size)
	assertLfsTestPointer(t, repo, "assets/two.bin", twoFile.OID, twoFile.Size)
	assertLfsTestClean(t, repo)

	// Pull only one file; its object is already in the local cache, so this
	// works without a remote.
	out, err := LfsPull(repo, "", []string{"./assets/one.bin"})
	if err != nil {
		t.Fatalf("offline selective LfsPull failed: %v (output=%q)", err, out)
	}
	assertLfsTestBytes(t, repo, "assets/one.bin", oneData)
	assertLfsTestPointer(t, repo, "assets/two.bin", twoFile.OID, twoFile.Size)
	assertLfsTestClean(t, repo)

	afterOne, err := GetLfsRepoState(repo)
	if err != nil {
		t.Fatalf("GetLfsRepoState after pulling one failed: %v", err)
	}
	if !requireLfsFile(t, afterOne, "assets/one.bin").Downloaded {
		t.Error("expected assets/one.bin Downloaded=true")
	}
	if requireLfsFile(t, afterOne, "assets/two.bin").Downloaded {
		t.Error("expected assets/two.bin Downloaded=false (still a pointer)")
	}

	// Invalid include paths are rejected before doing any work.
	for _, bad := range [][]string{{""}, {"   "}, {"../escape.bin"}, {"/abs/path.bin"}} {
		if _, err := LfsPull(repo, "", bad); err == nil {
			t.Errorf("LfsPull(%q): expected error for invalid include path", bad)
		}
	}
	// Paths that are not LFS files are harmless no-ops.
	writeLfsTestFile(t, repo, "notes.txt", []byte("plain\n"))
	if out, err := LfsPull(repo, "", []string{"notes.txt"}); err != nil {
		t.Fatalf("LfsPull(non-LFS path) failed: %v (output=%q)", err, out)
	}
	if got := readLfsTestFile(t, repo, "notes.txt"); string(got) != "plain\n" {
		t.Errorf("non-LFS path was modified by LfsPull: %q", got)
	}
	if err := os.Remove(filepath.Join(repo, "notes.txt")); err != nil {
		t.Fatalf("remove notes.txt: %v", err)
	}

	// Pull the remaining file offline.
	out, err = LfsPull(repo, "", []string{"assets/two.bin"})
	if err != nil {
		t.Fatalf("offline LfsPull(assets/two.bin) failed: %v (output=%q)", err, out)
	}
	assertLfsTestBytes(t, repo, "assets/two.bin", twoData)
	assertLfsTestClean(t, repo)

	afterTwo, err := GetLfsRepoState(repo)
	if err != nil {
		t.Fatalf("GetLfsRepoState after pulling two failed: %v", err)
	}
	if !requireLfsFile(t, afterTwo, "assets/two.bin").Downloaded || !requireLfsFile(t, afterTwo, "assets/one.bin").Downloaded {
		t.Error("expected both files Downloaded=true after pulling the second")
	}

	// No remote and no cached object: LfsPull must fail clearly and leave the
	// pointers in place.
	if err := LfsOffloadFiles(repo, []string{"assets/one.bin", "assets/two.bin"}); err != nil {
		t.Fatalf("second LfsOffloadFiles failed: %v", err)
	}
	commonDir := lfsTestCommonDir(t, repo)
	if err := os.RemoveAll(filepath.Join(commonDir, "lfs", "objects")); err != nil {
		t.Fatalf("remove local LFS cache: %v", err)
	}

	_, err = LfsPull(repo, "", []string{"assets/one.bin"})
	if err == nil {
		t.Fatal("expected LfsPull to fail without a remote or cached object")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "remote") || !strings.Contains(strings.ToLower(err.Error()), "cache") {
		t.Errorf("expected a clear no-remote/cache error, got: %v", err)
	}

	_, err = LfsPull(repo, "", nil)
	if err == nil {
		t.Fatal("expected full LfsPull to fail without a remote or cached objects")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "remote") || !strings.Contains(strings.ToLower(err.Error()), "cache") {
		t.Errorf("expected a clear no-remote/cache error, got: %v", err)
	}
	assertLfsTestPointer(t, repo, "assets/one.bin", oneFile.OID, oneFile.Size)
	assertLfsTestPointer(t, repo, "assets/two.bin", twoFile.OID, twoFile.Size)
	assertLfsTestClean(t, repo)
}

func TestLfsGlobalConfig(t *testing.T) {
	home := setupLfsTest(t)

	cfg, err := GetLfsGlobalConfig()
	if err != nil {
		t.Fatalf("GetLfsGlobalConfig failed: %v", err)
	}
	if !cfg.Installed {
		t.Fatal("expected Installed=true with git-lfs available")
	}
	if !strings.HasPrefix(cfg.Version, "git-lfs/") {
		t.Errorf("Version = %q, want prefix git-lfs/", cfg.Version)
	}
	if cfg.SkipSmudge {
		t.Error("fresh isolated global config must not have skip-smudge enabled")
	}
	if cfg.ConcurrentTransfers != 8 {
		t.Errorf("default ConcurrentTransfers = %d, want 8", cfg.ConcurrentTransfers)
	}
	if cfg.PruneOffsetDays != 3 {
		t.Errorf("default PruneOffsetDays = %d, want 3", cfg.PruneOffsetDays)
	}

	// Save skip-smudge + valid numeric settings.
	if err := SaveLfsGlobalConfig(LfsGlobalConfig{SkipSmudge: true, ConcurrentTransfers: 4, PruneOffsetDays: 7}); err != nil {
		t.Fatalf("SaveLfsGlobalConfig(skip) failed: %v", err)
	}
	if v := globalConfigValue("filter.lfs.smudge"); !strings.Contains(v, "--skip") {
		t.Errorf("global filter.lfs.smudge = %q, want --skip", v)
	}
	if v := globalConfigValue("filter.lfs.clean"); !strings.Contains(v, "git-lfs") {
		t.Errorf("global filter.lfs.clean = %q, want git-lfs command", v)
	}
	if v := globalConfigValue("lfs.concurrenttransfers"); v != "4" {
		t.Errorf("lfs.concurrenttransfers = %q, want 4", v)
	}
	if v := globalConfigValue("lfs.pruneoffsetdays"); v != "7" {
		t.Errorf("lfs.pruneoffsetdays = %q, want 7", v)
	}
	// No repository hooks should have been installed into the test HOME.
	if _, err := os.Stat(filepath.Join(home, ".git", "hooks", "pre-push")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("SaveLfsGlobalConfig should not create repository hooks, stat err=%v", err)
	}

	cfg, err = GetLfsGlobalConfig()
	if err != nil {
		t.Fatalf("GetLfsGlobalConfig after skip save failed: %v", err)
	}
	if !cfg.SkipSmudge || cfg.ConcurrentTransfers != 4 || cfg.PruneOffsetDays != 7 {
		t.Errorf("GetLfsGlobalConfig after skip save = %+v", cfg)
	}

	// Turn automatic downloads back on (skip-smudge off), set boundaries.
	if err := SaveLfsGlobalConfig(LfsGlobalConfig{SkipSmudge: false, ConcurrentTransfers: 16, PruneOffsetDays: 0}); err != nil {
		t.Fatalf("SaveLfsGlobalConfig(no-skip) failed: %v", err)
	}
	if v := globalConfigValue("filter.lfs.smudge"); strings.Contains(v, "--skip") {
		t.Errorf("global filter.lfs.smudge = %q, must not contain --skip", v)
	}
	if v := globalConfigValue("filter.lfs.process"); strings.Contains(v, "--skip") {
		t.Errorf("global filter.lfs.process = %q, must not contain --skip", v)
	}
	if v := globalConfigValue("lfs.concurrenttransfers"); v != "16" {
		t.Errorf("lfs.concurrenttransfers = %q, want 16", v)
	}
	if v := globalConfigValue("lfs.pruneoffsetdays"); v != "0" {
		t.Errorf("lfs.pruneoffsetdays = %q, want 0", v)
	}
	cfg, err = GetLfsGlobalConfig()
	if err != nil {
		t.Fatalf("GetLfsGlobalConfig after no-skip save failed: %v", err)
	}
	if cfg.SkipSmudge || cfg.ConcurrentTransfers != 16 || cfg.PruneOffsetDays != 0 {
		t.Errorf("GetLfsGlobalConfig after no-skip save = %+v", cfg)
	}

	// Validation rejects out-of-range values without changing the stored config.
	for _, bad := range []LfsGlobalConfig{
		{ConcurrentTransfers: 17, PruneOffsetDays: 3},
		{ConcurrentTransfers: -1, PruneOffsetDays: 3},
		{ConcurrentTransfers: 4, PruneOffsetDays: 31},
		{ConcurrentTransfers: 4, PruneOffsetDays: -1},
	} {
		if err := SaveLfsGlobalConfig(bad); err == nil {
			t.Errorf("SaveLfsGlobalConfig(%+v): expected validation error", bad)
		}
	}
	if v := globalConfigValue("lfs.concurrenttransfers"); v != "16" {
		t.Errorf("invalid save changed lfs.concurrenttransfers to %q", v)
	}
	if v := globalConfigValue("lfs.pruneoffsetdays"); v != "0" {
		t.Errorf("invalid save changed lfs.pruneoffsetdays to %q", v)
	}

	// A zero ConcurrentTransfers leaves the stored value unchanged (zero means
	// "not provided" for that field); PruneOffsetDays=0 is still written.
	if err := SaveLfsGlobalConfig(LfsGlobalConfig{SkipSmudge: false, ConcurrentTransfers: 0, PruneOffsetDays: 2}); err != nil {
		t.Fatalf("SaveLfsGlobalConfig(zero concurrent) failed: %v", err)
	}
	if v := globalConfigValue("lfs.concurrenttransfers"); v != "16" {
		t.Errorf("lfs.concurrenttransfers = %q, want unchanged 16", v)
	}
	if v := globalConfigValue("lfs.pruneoffsetdays"); v != "2" {
		t.Errorf("lfs.pruneoffsetdays = %q, want 2", v)
	}

	// Unset/invalid stored values fall back to defaults; 0 is a valid prune offset.
	runTestGit(t, home, "config", "--global", "lfs.concurrenttransfers", "lots")
	runTestGit(t, home, "config", "--global", "lfs.pruneoffsetdays", "99")
	cfg, err = GetLfsGlobalConfig()
	if err != nil {
		t.Fatalf("GetLfsGlobalConfig with invalid values failed: %v", err)
	}
	if cfg.ConcurrentTransfers != 8 || cfg.PruneOffsetDays != 3 {
		t.Errorf("invalid stored values: got concurrent=%d prune=%d, want 8/3", cfg.ConcurrentTransfers, cfg.PruneOffsetDays)
	}
	runTestGit(t, home, "config", "--global", "lfs.concurrenttransfers", "0")
	runTestGit(t, home, "config", "--global", "lfs.pruneoffsetdays", "0")
	cfg, err = GetLfsGlobalConfig()
	if err != nil {
		t.Fatalf("GetLfsGlobalConfig with zero values failed: %v", err)
	}
	if cfg.ConcurrentTransfers != 8 || cfg.PruneOffsetDays != 0 {
		t.Errorf("zero stored values: got concurrent=%d prune=%d, want 8/0", cfg.ConcurrentTransfers, cfg.PruneOffsetDays)
	}
}

func TestLfsGlobalConfigNotInstalled(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
	// An empty PATH hides git-lfs; no git command is invoked in this case.
	t.Setenv("PATH", t.TempDir())

	cfg, err := GetLfsGlobalConfig()
	if err != nil {
		t.Fatalf("GetLfsGlobalConfig should not error when git-lfs is missing: %v", err)
	}
	if cfg.Installed {
		t.Error("expected Installed=false when git-lfs is not on PATH")
	}
	if cfg.Version != "" {
		t.Errorf("expected empty Version when not installed, got %q", cfg.Version)
	}
	if cfg.ConcurrentTransfers != 8 || cfg.PruneOffsetDays != 3 {
		t.Errorf("expected defaults 8/3 when not installed, got %d/%d", cfg.ConcurrentTransfers, cfg.PruneOffsetDays)
	}
	if err := SaveLfsGlobalConfig(LfsGlobalConfig{ConcurrentTransfers: 4, PruneOffsetDays: 2}); err == nil {
		t.Fatal("expected SaveLfsGlobalConfig to fail when git-lfs is not installed")
	} else if !strings.Contains(strings.ToLower(err.Error()), "git-lfs") {
		t.Errorf("expected clear git-lfs install error, got: %v", err)
	}
}

func TestLfsHooksInitializedRequiresLfsHook(t *testing.T) {
	setupLfsTest(t)

	repo := t.TempDir()
	runTestGit(t, repo, "init", "-b", "main")
	runTestGit(t, repo, "config", "user.name", "LFS Test")
	runTestGit(t, repo, "config", "user.email", "lfs@example.com")

	// Global LFS filters exist, but no repository hook does: the repository is
	// not initialized yet.
	if err := SaveLfsGlobalConfig(LfsGlobalConfig{SkipSmudge: false, ConcurrentTransfers: 8, PruneOffsetDays: 3}); err != nil {
		t.Fatalf("SaveLfsGlobalConfig failed: %v", err)
	}
	state, err := GetLfsRepoState(repo)
	if err != nil {
		t.Fatalf("GetLfsRepoState failed: %v", err)
	}
	if state.HooksInitialized {
		t.Error("expected HooksInitialized=false with only global filters installed")
	}

	// A non-empty hook from another hook manager (Husky, pre-commit, ...) must
	// not be mistaken for an LFS hook even though the global filters are set.
	hooksDir := filepath.Join(repo, ".git", "hooks")
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(hooks): %v", err)
	}
	foreignHook := []byte("#!/usr/bin/env sh\n. \"$(dirname -- \"$0\")/_/husky.sh\"\nnpx lint-staged\n")
	if err := os.WriteFile(filepath.Join(hooksDir, "pre-push"), foreignHook, 0o755); err != nil {
		t.Fatalf("WriteFile(pre-push): %v", err)
	}
	state, err = GetLfsRepoState(repo)
	if err != nil {
		t.Fatalf("GetLfsRepoState with foreign hook failed: %v", err)
	}
	if state.HooksInitialized {
		t.Error("expected HooksInitialized=false for a non-LFS pre-push hook")
	}

	// git-lfs refuses to overwrite a foreign hook; LfsInitRepo must report
	// that with actionable merge guidance rather than a bare failure.
	initErr := LfsInitRepo(repo, false)
	if initErr == nil {
		t.Fatal("expected LfsInitRepo to fail while a foreign pre-push hook exists")
	}
	if !strings.Contains(initErr.Error(), "pre-push hook") || !strings.Contains(initErr.Error(), "git lfs update") {
		t.Errorf("expected actionable hook-conflict error, got: %v", initErr)
	}
	if got, err := os.ReadFile(filepath.Join(hooksDir, "pre-push")); err != nil || !bytes.Equal(got, foreignHook) {
		t.Errorf("failed LfsInitRepo must not modify the foreign hook (err=%v)", err)
	}

	// A hook that really runs git-lfs flips the badge on, even when it was
	// merged manually into a hook manager script.
	mergedHook := []byte("#!/usr/bin/env sh\n. \"$(dirname -- \"$0\")/_/husky.sh\"\ngit lfs pre-push \"$@\"\n")
	if err := os.WriteFile(filepath.Join(hooksDir, "pre-push"), mergedHook, 0o755); err != nil {
		t.Fatalf("WriteFile(merged pre-push): %v", err)
	}
	state, err = GetLfsRepoState(repo)
	if err != nil {
		t.Fatalf("GetLfsRepoState with merged hook failed: %v", err)
	}
	if !state.HooksInitialized {
		t.Error("expected HooksInitialized=true for a merged hook that invokes git lfs")
	}

	// A hook that exists but does not mention git-lfs (e.g. it was overwritten
	// by another tool) flips the badge back off.
	if err := os.WriteFile(filepath.Join(hooksDir, "pre-push"), foreignHook, 0o755); err != nil {
		t.Fatalf("WriteFile(foreign pre-push): %v", err)
	}
	state, err = GetLfsRepoState(repo)
	if err != nil {
		t.Fatalf("GetLfsRepoState with overwritten hook failed: %v", err)
	}
	if state.HooksInitialized {
		t.Error("expected HooksInitialized=false after the pre-push hook stopped invoking git-lfs")
	}
}

func TestLfsSaveGlobalConfigSkipsRepoHooks(t *testing.T) {
	setupLfsTest(t)

	repo := t.TempDir()
	runTestGit(t, repo, "init", "-b", "main")
	hooksDir := filepath.Join(repo, ".git", "hooks")
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(hooks): %v", err)
	}
	customHook := []byte("#!/usr/bin/env sh\necho custom\n")
	customPath := filepath.Join(hooksDir, "pre-push")
	if err := os.WriteFile(customPath, customHook, 0o755); err != nil {
		t.Fatalf("WriteFile(custom pre-push): %v", err)
	}

	// Save from inside a repository: --skip-repo must keep it global-only.
	t.Chdir(repo)
	if err := SaveLfsGlobalConfig(LfsGlobalConfig{SkipSmudge: true, ConcurrentTransfers: 3, PruneOffsetDays: 1}); err != nil {
		t.Fatalf("SaveLfsGlobalConfig failed: %v", err)
	}
	got, err := os.ReadFile(customPath)
	if err != nil {
		t.Fatalf("existing pre-push hook must be preserved: %v", err)
	}
	if !bytes.Equal(got, customHook) {
		t.Errorf("SaveLfsGlobalConfig modified the repository pre-push hook: %q", got)
	}
	if v := globalConfigValue("filter.lfs.smudge"); !strings.Contains(v, "--skip") {
		t.Errorf("global filter.lfs.smudge = %q, want --skip", v)
	}
	if v := globalConfigValue("filter.lfs.clean"); !strings.Contains(v, "git-lfs") {
		t.Errorf("global filter.lfs.clean = %q, want git-lfs command", v)
	}
	if v := globalConfigValue("lfs.concurrenttransfers"); v != "3" {
		t.Errorf("lfs.concurrenttransfers = %q, want 3", v)
	}
	if v := globalConfigValue("lfs.pruneoffsetdays"); v != "1" {
		t.Errorf("lfs.pruneoffsetdays = %q, want 1", v)
	}
	if _, err := os.Stat(filepath.Join(hooksDir, "post-checkout")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("SaveLfsGlobalConfig must not install LFS hooks into the repository, stat err=%v", err)
	}
}

func TestLfsPatternMatches(t *testing.T) {
	setupLfsTest(t)
	repo := newLfsTestRepo(t)

	if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte("*.cache.uasset\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(.gitignore): %v", err)
	}
	bossBytes := lfsTestBinary(4096, 1) // > 130 B pointer size so offload size check is meaningful
	writeLfsTestFile(t, repo, "Assets/boss.uasset", bossBytes)
	writeLfsTestFile(t, repo, "Assets/level.umap", lfsTestBinary(80, 2))
	writeLfsTestFile(t, repo, "AA_Untracked/first.unity", lfsTestBinary(40, 3))
	writeLfsTestFile(t, repo, "Textures/Characters/Hero/face.PSD", lfsTestBinary(64, 4))
	writeLfsTestFile(t, repo, "Other/ignored_folder.png", lfsTestBinary(30, 6))
	writeLfsTestFile(t, repo, "Sprites/ui.png", lfsTestBinary(50, 7))
	writeLfsTestFile(t, repo, "Assets/notes.txt", []byte("plain text"))
	writeLfsTestFile(t, repo, "Assets/hidden.cache.uasset", lfsTestBinary(10, 5))

	patterns := []string{"*.uasset", "*.umap", "*.unity", "Textures/**/*.psd", "Sprites/*.png", "*.uasset"}
	if err := LfsTrackPatterns(repo, []string{"*.uasset", "*.umap", "*.unity", "Textures/**/*.psd", "Sprites/*.png"}); err != nil {
		t.Fatalf("LfsTrackPatterns failed: %v", err)
	}
	runTestGit(t, repo, "add", ".gitattributes", "Assets/boss.uasset")
	runTestGit(t, repo, "commit", "-m", "track boss asset with lfs")

	// Offload boss.uasset to a 130 B pointer: GetLfsPatternMatches must still
	// report its real 4096 B LFS size instead of 130 B!
	if err := LfsOffloadFiles(repo, []string{"Assets/boss.uasset"}); err != nil {
		t.Fatalf("LfsOffloadFiles failed: %v", err)
	}

	matches, err := GetLfsPatternMatches(repo, patterns, 0)
	if err != nil {
		t.Fatalf("GetLfsPatternMatches failed: %v", err)
	}
	if len(matches.Patterns) != 5 {
		t.Errorf("Patterns = %v, want 5 deduplicated patterns", matches.Patterns)
	}
	if matches.TotalFiles != 5 {
		t.Errorf("TotalFiles = %d, want 5 (%v)", matches.TotalFiles, matches.Files)
	}
	wantBytes := int64(4096 + 80 + 40 + 64 + 50)
	if matches.TotalBytes != wantBytes {
		t.Errorf("TotalBytes = %d, want %d", matches.TotalBytes, wantBytes)
	}

	byPath := make(map[string]LfsPatternMatch, len(matches.Files))
	for _, match := range matches.Files {
		byPath[match.Path] = match
	}
	if match, ok := byPath["Assets/boss.uasset"]; !ok || !match.Tracked || match.Size != 4096 {
		t.Errorf("Assets/boss.uasset = %+v (present=%v), want tracked real size 4096", match, ok)
	}
	if match, ok := byPath["Assets/level.umap"]; !ok || match.Tracked || match.Size != 80 {
		t.Errorf("Assets/level.umap = %+v (present=%v), want untracked size 80", match, ok)
	}
	if match, ok := byPath["Textures/Characters/Hero/face.PSD"]; !ok || match.Size != 64 {
		t.Errorf("Textures/Characters/Hero/face.PSD = %+v (present=%v), want recursive ** match size 64", match, ok)
	}
	if match, ok := byPath["Sprites/ui.png"]; !ok || match.Size != 50 {
		t.Errorf("Sprites/ui.png = %+v (present=%v), want folder-scoped match size 50", match, ok)
	}
	if _, ok := byPath["Other/ignored_folder.png"]; ok {
		t.Error("Other/ignored_folder.png must not match Sprites/*.png")
	}
	if _, ok := byPath["Assets/hidden.cache.uasset"]; ok {
		t.Error("ignored *.cache.uasset must not be listed")
	}
	if _, ok := byPath["Assets/notes.txt"]; ok {
		t.Error("notes.txt does not match any pattern and must not be listed")
	}

	// Untracked AA_Untracked/first.unity must sort first even though git ls-files
	// emits --others after --cached.
	limited, err := GetLfsPatternMatches(repo, patterns, 2)
	if err != nil {
		t.Fatalf("GetLfsPatternMatches(limit 2) failed: %v", err)
	}
	if len(limited.Files) != 2 || limited.Files[0].Path != "AA_Untracked/first.unity" {
		t.Errorf("limited Files = %+v, want AA_Untracked/first.unity first", limited.Files)
	}
	if limited.TotalFiles != 5 || limited.TotalBytes != wantBytes {
		t.Errorf("limited totals = %d files/%d bytes, want 5/%d", limited.TotalFiles, limited.TotalBytes, wantBytes)
	}

	empty, err := GetLfsPatternMatches(repo, nil, 0)
	if err != nil {
		t.Fatalf("GetLfsPatternMatches(no patterns) failed: %v", err)
	}
	if len(empty.Patterns) != 0 || len(empty.Files) != 0 || empty.TotalFiles != 0 {
		t.Errorf("empty patterns = %+v, want empty result", empty)
	}
}

func TestLfsRepoStateInLinkedWorktree(t *testing.T) {
	setupLfsTest(t)
	repo := newLfsTestRepo(t)
	if err := LfsTrackPatterns(repo, []string{"*.bin"}); err != nil {
		t.Fatalf("LfsTrackPatterns failed: %v", err)
	}
	data := lfsTestBinary(50_000, 61)
	writeLfsTestFile(t, repo, "assets/shared.bin", data)
	runTestGit(t, repo, "add", ".gitattributes", "assets/shared.bin")
	runTestGit(t, repo, "commit", "-m", "add shared")

	worktree := filepath.Join(t.TempDir(), "wt")
	runTestGit(t, repo, "worktree", "add", "-q", "-b", "wt-lfs", worktree)
	assertLfsTestBytes(t, worktree, "assets/shared.bin", data)

	state, err := GetLfsRepoState(worktree)
	if err != nil {
		t.Fatalf("GetLfsRepoState(linked worktree) failed: %v", err)
	}
	if !state.Installed || !state.HooksInitialized {
		t.Errorf("linked worktree state: installed=%v hooks=%v", state.Installed, state.HooksInitialized)
	}
	if state.CacheObjectCount != 1 || state.CacheBytes != int64(len(data)) {
		t.Errorf("linked worktree cache: %d bytes / %d objects, want %d/1", state.CacheBytes, state.CacheObjectCount, len(data))
	}
	file := requireLfsFile(t, state, "assets/shared.bin")
	if !file.Downloaded {
		t.Error("expected linked worktree file Downloaded=true")
	}

	// Offloading/pulling inside the linked worktree uses the shared cache and
	// leaves the main worktree untouched.
	if err := LfsOffloadFiles(worktree, []string{"assets/shared.bin"}); err != nil {
		t.Fatalf("LfsOffloadFiles(worktree) failed: %v", err)
	}
	assertLfsTestPointer(t, worktree, "assets/shared.bin", file.OID, file.Size)
	assertLfsTestBytes(t, repo, "assets/shared.bin", data)
	assertLfsTestClean(t, worktree)

	wtState, err := GetLfsRepoState(worktree)
	if err != nil {
		t.Fatalf("GetLfsRepoState(worktree) after offload failed: %v", err)
	}
	if requireLfsFile(t, wtState, "assets/shared.bin").Downloaded {
		t.Error("expected linked worktree file Downloaded=false after offload")
	}

	if out, err := LfsPull(worktree, "", []string{"assets/shared.bin"}); err != nil {
		t.Fatalf("LfsPull(worktree) failed: %v (output=%q)", err, out)
	}
	assertLfsTestBytes(t, worktree, "assets/shared.bin", data)
	assertLfsTestClean(t, worktree)
}

func TestLfsPatternParsing(t *testing.T) {
	setupLfsTest(t)
	repo := t.TempDir()
	runTestGit(t, repo, "init", "-b", "main")

	attributes := strings.Join([]string{
		"# *.ignored filter=lfs diff=lfs merge=lfs -text",
		"*.bin filter=lfs diff=lfs merge=lfs -text",
		"\"my assets/*.fbx\" filter=lfs diff=lfs merge=lfs -text",
		"*.txt -filter=lfs",
		"",
		"*.psd filter=lfs",
	}, "\n") + "\n"
	writeLfsTestFile(t, repo, ".gitattributes", []byte(attributes))

	state, err := GetLfsRepoState(repo)
	if err != nil {
		t.Fatalf("GetLfsRepoState failed: %v", err)
	}
	want := []string{"*.bin", "my assets/*.fbx", "*.psd"}
	if !reflect.DeepEqual(state.Patterns, want) {
		t.Errorf("Patterns = %#v, want %#v", state.Patterns, want)
	}
}

func TestLfsPointerParsing(t *testing.T) {
	oid := strings.Repeat("ab", 32)
	valid := fmt.Sprintf("%s\noid sha256:%s\nsize 12345\n", lfsPointerVersion, oid)
	pointer, ok := parseLfsPointer([]byte(valid))
	if !ok {
		t.Fatal("expected valid pointer to parse")
	}
	if pointer.OID != oid || pointer.Size != 12345 {
		t.Errorf("parsed oid=%q size=%d, want %q/12345", pointer.OID, pointer.Size, oid)
	}
	if string(pointer.Raw) != valid {
		t.Errorf("Raw = %q, want the original pointer bytes", pointer.Raw)
	}

	// CRLF line endings and extension lines are tolerated.
	crlf := fmt.Sprintf("%s\r\noid sha256:%s\r\nsize 7\r\n", lfsPointerVersion, oid)
	if p, ok := parseLfsPointer([]byte(crlf)); !ok || p.Size != 7 || p.OID != oid {
		t.Errorf("expected CRLF pointer to parse, got %+v ok=%v", p, ok)
	}

	invalid := []string{
		"",
		"not a pointer",
		"version https://git-lfs.github.com/spec/v2\noid sha256:" + oid + "\nsize 1\n",
		lfsPointerVersion + "\noid sha256:" + oid + "\n",
		lfsPointerVersion + "\noid md5:" + oid + "\nsize 1\n",
		lfsPointerVersion + "\noid sha256:xyz\nsize 1\n",
		lfsPointerVersion + "\noid sha256:" + oid + "\nsize -1\n",
		lfsPointerVersion + "\noid sha256:" + oid + "\nsize nope\n",
		strings.Repeat("x", lfsMaxPointerSize+1),
	}
	for _, raw := range invalid {
		if _, ok := parseLfsPointer([]byte(raw)); ok {
			t.Errorf("expected invalid pointer to be rejected: %q", raw)
		}
	}

	if !isLfsPointerBytes([]byte(valid)) {
		t.Error("expected isLfsPointerBytes(valid) = true")
	}
	if isLfsPointerBytes([]byte(strings.Repeat("x", lfsMaxPointerSize+1))) {
		t.Error("oversized data must not be treated as a pointer")
	}
	if isLfsPointerBytes([]byte("version https://git-lfs.github.com/spec/v1extra\n")) {
		t.Error("version prefix must match the whole first line")
	}
}

func TestLfsLegacyLsFilesParsing(t *testing.T) {
	oid1 := strings.Repeat("12", 32)
	oid2 := strings.Repeat("34", 32)
	out := fmt.Sprintf("%s * assets/a.bin (256 KB)\n%s - assets/with space.fbx (128 KB)\n", oid1, oid2)
	files := parseLfsLsFilesLegacy(out)
	want := []LfsTrackedFile{
		{Path: "assets/a.bin", OID: oid1, Size: 256 * 1024, Downloaded: true},
		{Path: "assets/with space.fbx", OID: oid2, Size: 128 * 1024, Downloaded: false},
	}
	if !reflect.DeepEqual(files, want) {
		t.Errorf("parseLfsLsFilesLegacy:\n got: %+v\nwant: %+v", files, want)
	}

	sizeCases := map[string]int64{
		"25 B":   25,
		"2 KB":   2 * 1024,
		"1.5 MB": int64(1.5 * 1024 * 1024),
		"2.0 GB": 2 * 1024 * 1024 * 1024,
		"bogus":  0,
	}
	for input, wantSize := range sizeCases {
		if got := parseLfsHumanSize(input); got != wantSize {
			t.Errorf("parseLfsHumanSize(%q) = %d, want %d", input, got, wantSize)
		}
	}
}

func TestLfsExtensionPattern(t *testing.T) {
	cases := map[string]string{
		"assets/boss.fbx":       "*.fbx",
		"assets/boss.FBX":       "*.fbx",
		"assets/archive.tar.GZ": "*.gz",
		"assets/RAW":            "RAW",
		"assets/.env":           ".env",
		"Makefile":              "Makefile",
	}
	for input, want := range cases {
		if got := lfsPatternForExtension(input); got != want {
			t.Errorf("lfsPatternForExtension(%q) = %q, want %q", input, got, want)
		}
	}
}
