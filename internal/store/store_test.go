package store_test

import (
	"path/filepath"
	"testing"

	"github.com/AdvaithMahendrakar12/mini-rds/internal/store"
	"github.com/AdvaithMahendrakar12/mini-rds/internal/wal"
)

func TestStateSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal.log")

	s, err := store.Open(path, wal.Options{})
	if err != nil {
		t.Fatal(err)
	}
	must(t, s.Put("user:1", "ada"))
	must(t, s.Put("user:2", "linus"))
	must(t, s.Put("user:1", "grace")) // overwrite
	must(t, s.Delete("user:2"))
	s.Close()

	s, err = store.Open(path, wal.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	if v, ok := s.Get("user:1"); !ok || v != "grace" {
		t.Fatalf("user:1 = %q, %v; want \"grace\", true", v, ok)
	}
	if _, ok := s.Get("user:2"); ok {
		t.Fatal("user:2 should be deleted after restart")
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
