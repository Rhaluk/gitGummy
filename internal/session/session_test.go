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

	want := State{Tabs: []string{"/a", "/b"}, Active: "/b"}
	s.Save(want)
	if got := s.Load(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}
