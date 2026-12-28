package git

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestResolveRepoRoot(t *testing.T) {
	dir, _ := newTestRepo(t)
	wantRoot, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}

	got, err := ResolveRepoRoot(dir)
	if err != nil {
		t.Fatalf("repo root: %v", err)
	}
	if real, _ := filepath.EvalSymlinks(got); real != wantRoot {
		t.Errorf("root = %q, want %q", got, wantRoot)
	}

	// A subfolder resolves to the repository it belongs to.
	sub := filepath.Join(dir, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err = ResolveRepoRoot(sub)
	if err != nil {
		t.Fatalf("subfolder: %v", err)
	}
	if real, _ := filepath.EvalSymlinks(got); real != wantRoot {
		t.Errorf("subfolder root = %q, want %q", got, wantRoot)
	}

	// A plain folder is not a repository.
	if _, err := ResolveRepoRoot(t.TempDir()); !errors.Is(err, ErrNotARepository) {
		t.Errorf("plain folder: expected ErrNotARepository, got %v", err)
	}

	// A file is not a folder.
	file := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveRepoRoot(file); !errors.Is(err, ErrNotAFolder) {
		t.Errorf("file: expected ErrNotAFolder, got %v", err)
	}

	// A missing path.
	if _, err := ResolveRepoRoot(filepath.Join(dir, "missing")); !errors.Is(err, ErrFolderMissing) {
		t.Errorf("missing: expected ErrFolderMissing, got %v", err)
	}
}
