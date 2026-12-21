package recent

import (
	"path/filepath"
	"testing"
)

func TestStoreAddListClear(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "recent.json"))

	if got := store.List(); len(got) != 0 {
		t.Fatalf("expected empty list, got %v", got)
	}

	store.Add("/tmp/repo-a")
	store.Add("/tmp/repo-b")
	got := store.Add("/tmp/repo-a/") // duplicate with trailing slash

	if len(got) != 2 {
		t.Fatalf("expected 2 items, got %v", got)
	}
	if got[0] != "/tmp/repo-a" || got[1] != "/tmp/repo-b" {
		t.Fatalf("unexpected order: %v", got)
	}

	// Verify persistence on a fresh Store instance.
	reloaded := NewStore(store.path).List()
	if len(reloaded) != 2 || reloaded[0] != "/tmp/repo-a" {
		t.Fatalf("expected persisted list, got %v", reloaded)
	}

	cleared := store.Clear()
	if len(cleared) != 0 {
		t.Fatalf("expected empty after clear, got %v", cleared)
	}
}
