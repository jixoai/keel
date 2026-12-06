package storageregistry

// Concurrency tests: the revision CAS must admit exactly one winner when two
// clients write with the same expected revision, and the seed must tolerate two
// boots racing on a fresh database. SQLite serializes its writers itself
// (BEGIN IMMEDIATE), so these exercise the same code path PostgreSQL protects
// with the advisory/row locks.

import (
	"errors"
	"sync"
	"testing"
)

func TestPutBindingsConcurrentSameRevision(t *testing.T) {
	db := openTestSQLite(t)
	context := ctx(t)
	if err := Migrate(context, db, DialectSQLite); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	set, _, err := EnsureDefaults(context, db, DialectSQLite, "core-a", nil)
	if err != nil {
		t.Fatalf("EnsureDefaults: %v", err)
	}

	const writers = 4
	results := make([]error, writers)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			<-start
			mount := []string{"core-a", "core-b", "core-c", "core-d"}[index]
			_, results[index] = PutBindings(context, db, DialectSQLite,
				map[string]string{ScopeBoard: mount}, set.Revision, "writer")
		}(i)
	}
	close(start)
	wg.Wait()

	successes, conflicts := 0, 0
	for _, err := range results {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, ErrRevisionConflict):
			conflicts++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if successes != 1 || conflicts != writers-1 {
		t.Fatalf("successes=%d conflicts=%d; want exactly one winner and %d conflicts",
			successes, conflicts, writers-1)
	}

	// The persisted state is the winner's alone, at revision 2.
	final, err := GetBindings(context, db, DialectSQLite)
	if err != nil {
		t.Fatalf("GetBindings: %v", err)
	}
	if final.Revision != 2 {
		t.Fatalf("revision = %d, want 2 after exactly one write", final.Revision)
	}
	board := bindingsByScope(final)[ScopeBoard]
	if board.Revision != 2 {
		t.Fatalf("board revision = %d, want the declared 2", board.Revision)
	}
	// The stored mount must be the one the single successful writer asked for.
	// core-a is also the default for board, so "unchanged" is a legitimate
	// winner; a mount no writer ever requested would not be.
	mounts := []string{"core-a", "core-b", "core-c", "core-d"}
	winnerMount := ""
	for index, err := range results {
		if err == nil {
			winnerMount = mounts[index]
		}
	}
	if winnerMount == "" {
		t.Fatal("no writer succeeded")
	}
	if board.Mount != winnerMount {
		t.Fatalf("board mount = %q, want the winner's %q", board.Mount, winnerMount)
	}
}

func TestEnsureDefaultsConcurrentBoots(t *testing.T) {
	db := openTestSQLite(t)
	context := ctx(t)
	if err := Migrate(context, db, DialectSQLite); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	const boots = 4
	type outcome struct {
		created bool
		err     error
	}
	results := make([]outcome, boots)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < boots; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			<-start
			// A fresh context per goroutine: the shared test context is
			// cancelled by t.Cleanup only after the test body returns.
			bg := context
			_, created, err := EnsureDefaults(bg, db, DialectSQLite, "local", nil)
			results[index] = outcome{created: created, err: err}
		}(i)
	}
	close(start)
	wg.Wait()

	created := 0
	for index, result := range results {
		if result.err != nil {
			t.Fatalf("boot %d: %v", index, result.err)
		}
		if result.created {
			created++
		}
	}
	if created != 1 {
		t.Fatalf("%d boots created defaults, want exactly 1", created)
	}
	set, err := GetBindings(context, db, DialectSQLite)
	if err != nil {
		t.Fatalf("GetBindings: %v", err)
	}
	if len(set.Bindings) != 3 || set.Revision != 1 {
		t.Fatalf("set after concurrent boots = %+v, want 3 rows at revision 1", set)
	}
}
