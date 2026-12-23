package session

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestStoreRoundTrip(t *testing.T) {
	s := NewStore(filepath.Join(t.TempDir(), "session.json"))

	if got := s.Load(); len(got.Tabs) != 0 || got.Active != "" {
		t.Fatalf("empty store: got %+v", got)
	}

	a, b := t.TempDir(), t.TempDir()
	want := State{Tabs: []string{a, b}, Active: b}
	s.Save(want)
	if got := s.Load(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}

	// Tabs whose folder is gone are dropped on load.
	s.Save(State{Tabs: []string{a, filepath.Join(a, "deleted"), b}, Active: b})
	if got := s.Load(); !reflect.DeepEqual(got.Tabs, []string{a, b}) {
		t.Fatalf("missing folder not dropped: %+v", got)
	}
}
