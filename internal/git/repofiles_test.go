package git

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestRepoConfigFilesReadWriteAndQuerySuggestions(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, out)
		}
	}

	run("init", "-b", "main")
	run("config", "user.name", "Test")
	run("config", "user.email", "test@example.com")

	files, err := GetRepoConfigFiles(dir)
	if err != nil {
		t.Fatalf("GetRepoConfigFiles failed: %v", err)
	}
	if len(files) != 3 {
		t.Fatalf("expected 3 config files, got %d", len(files))
	}

	if _, err := ReadRepoConfigFile(dir, "../secret.txt"); !errors.Is(err, ErrUnsupportedRepoFile) {
		t.Errorf("expected ErrUnsupportedRepoFile, got %v", err)
	}
	if err := WriteRepoConfigFile(dir, "README.md", "nope"); !errors.Is(err, ErrUnsupportedRepoFile) {
		t.Errorf("expected ErrUnsupportedRepoFile on write, got %v", err)
	}

	if err := WriteRepoConfigFile(dir, FileGitIgnore, "dist/\n*.log\n"); err != nil {
		t.Fatalf("WriteRepoConfigFile(.gitignore) failed: %v", err)
	}
	if err := WriteRepoConfigFile(dir, FileGitAttributes, "* text=auto eol=lf\n"); err != nil {
		t.Fatalf("WriteRepoConfigFile(.gitattributes) failed: %v", err)
	}
	if err := WriteRepoConfigFile(dir, FileGitExclude, ".DS_Store\n"); err != nil {
		t.Fatalf("WriteRepoConfigFile(exclude) failed: %v", err)
	}

	mustWrite := func(rel, data string) {
		t.Helper()
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("MkdirAll failed: %v", err)
		}
		if err := os.WriteFile(full, []byte(data), 0o644); err != nil {
			t.Fatalf("WriteFile failed: %v", err)
		}
	}

	mustWrite("src/main.go", "package main\n")
	mustWrite("Assets/Harita/BalikciKiyisi/BK_Prinç.mat", "mat\n")
	run("add", "src/main.go", "Assets/Harita/BalikciKiyisi/BK_Prinç.mat", ".gitignore", ".gitattributes")
	run("commit", "-m", "initial")

	mustWrite("Tools/A/__pycache__/a.pyc", "x")
	mustWrite("Tools/B/__pycache__/b.pyc", "x")
	mustWrite("dist/bundle.js", "ignored\n")
	mustWrite("debug.log", "ignored log\n")
	if err := os.MkdirAll(filepath.Join(dir, "empty-folder"), 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}

	InvalidateRepoSuggestionsCache(dir)

	hasInsert := func(items []PathSuggestion, want string) bool {
		for _, it := range items {
			if it.InsertText == want {
				return true
			}
		}
		return false
	}

	// 1. Empty query must return 0 suggestions.
	emptyRes, err := QueryRepoSuggestions(dir, "   ")
	if err != nil || len(emptyRes) != 0 {
		t.Fatalf("expected 0 suggestions for empty query, got %v (err=%v)", emptyRes, err)
	}

	// 2. Directory query opens direct children (even inside ignored directory "dist/").
	distRes, err := QueryRepoSuggestions(dir, "dist/")
	if err != nil {
		t.Fatalf("QueryRepoSuggestions(dist/) failed: %v", err)
	}
	if !hasInsert(distRes, "dist/bundle.js") {
		t.Errorf("expected dist/bundle.js when browsing ignored dir dist/, got %+v", distRes)
	}

	// 3. Turkish diacritic-insensitive query finds deeply nested file.
	trRes, err := QueryRepoSuggestions(dir, "princ")
	if err != nil {
		t.Fatalf("QueryRepoSuggestions(princ) failed: %v", err)
	}
	if !hasInsert(trRes, "Assets/Harita/BalikciKiyisi/BK_Prinç.mat") {
		t.Errorf("expected BK_Prinç.mat for query 'princ', got %+v", trRes)
	}

	// 4. Wildcard/glob queries: `*.m` suggests `*.mat` AND matching `.mat` file; `**/__py` suggests `**/__pycache__/`.
	globExt, err := QueryRepoSuggestions(dir, "*.m")
	if err != nil {
		t.Fatalf("QueryRepoSuggestions(*.m) failed: %v", err)
	}
	if !hasInsert(globExt, "*.mat") || !hasInsert(globExt, "Assets/Harita/BalikciKiyisi/BK_Prinç.mat") {
		t.Errorf("expected *.mat pattern and matching file for '*.m', got %+v", globExt)
	}

	globDir, err := QueryRepoSuggestions(dir, "**/__py")
	if err != nil {
		t.Fatalf("QueryRepoSuggestions(**/__py) failed: %v", err)
	}
	if !hasInsert(globDir, "**/__pycache__/") {
		t.Errorf("expected **/__pycache__/ pattern for '**/__py', got %+v", globDir)
	}
}
