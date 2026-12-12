package web

import (
	"context"
	"path/filepath"
	"sync"
	"testing"

	"github.com/aqlanhadi/kwgn-ledger/internal/store"
)

// The shared run is reused until the database changes, through this server or through another connection (the CLI).
func TestCheckCacheFollowsTheDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.db")
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := New(db, Options{})
	ctx := context.Background()

	a, err := s.checkResult(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := s.checkResult(ctx); b != a {
		t.Fatal("an unchanged database ran the checks again")
	}
	// A write through the server's own pool.
	if err := db.SetSetting("probe", "1"); err != nil {
		t.Fatal(err)
	}
	b, _ := s.checkResult(ctx)
	if b == a {
		t.Fatal("a write through the server kept the old run")
	}
	// A write from another process's connection.
	other, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := other.SetSetting("probe", "2"); err != nil {
		t.Fatal(err)
	}
	other.Close()
	c, _ := s.checkResult(ctx)
	if c == b {
		t.Fatal("a write from another connection kept the old run")
	}
	// Callers at the same time share one run.
	if err := db.SetSetting("probe", "3"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	got := make([]any, 8)
	for i := range got {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			r, err := s.checkResult(ctx)
			if err != nil {
				t.Error(err)
			}
			got[i] = r
		}(i)
	}
	wg.Wait()
	for _, r := range got[1:] {
		if r != got[0] {
			t.Fatal("callers at the same time ran the checks more than once")
		}
	}
}
