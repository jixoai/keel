package host

import (
	"encoding/json"
	"testing"

	"github.com/jixoai/keel/internal/boardintegration"
)

// TestBoardTenantConfig covers the tenant switch document the board mount
// reads (keel-board-v1 design §20) with the issue #146 default: a document
// without board.enabled is on, an explicit false is off, sync stays opt-in,
// and validation does not reject a sync-only document (it is inert until
// board.enabled is also on).
func TestBoardTenantConfig(t *testing.T) {
	for _, raw := range []string{
		`{"board":{"enabled":true,"sync":{"enabled":true}}}`,
		`{"board":{"enabled":true}}`,
		`{"board":{"enabled":false,"sync":{"enabled":true}}}`,
		`{"board":{"sync":{"enabled":true}}}`,
		`{"board":{}}`,
	} {
		config, err := ParseTenantConfig([]byte(raw))
		if err != nil {
			t.Fatalf("ParseTenantConfig(%s): %v", raw, err)
		}
		if err := config.Validate(); err != nil {
			t.Fatalf("Validate(%s): %v", raw, err)
		}
	}
	for _, raw := range []string{`{}`, `{"board":{}}`} {
		config, err := ParseTenantConfig([]byte(raw))
		if err != nil {
			t.Fatalf("ParseTenantConfig(%s): %v", raw, err)
		}
		if !config.Board.BoardEnabled() || config.Board.Sync.Enabled {
			t.Fatalf("%s board flags = %+v, want board on and sync off", raw, config.Board)
		}
	}
	syncOnly, err := ParseTenantConfig([]byte(`{"board":{"sync":{"enabled":true}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !syncOnly.Board.BoardEnabled() || !syncOnly.Board.Sync.Enabled {
		t.Fatalf("sync-only board flags = %+v, want board on (default) and sync on (explicit)", syncOnly.Board)
	}
	off, err := ParseTenantConfig([]byte(`{"board":{"enabled":false,"sync":{"enabled":true}}}`))
	if err != nil {
		t.Fatal(err)
	}
	// The document keeps the operator's sync field; the runtime reader
	// (boardintegration.ParseBoardFlags) makes a disabled board's sync inert.
	if off.Board.BoardEnabled() {
		t.Fatalf("explicit off board flags = %+v, want board disabled", off.Board)
	}
	merged := Merge(TenantConfig{}, TenantConfig{Board: BoardConfig{
		Enabled: boolPointer(true),
		Sync:    BoardSyncConfig{Enabled: true},
	}})
	if !merged.Board.BoardEnabled() || !merged.Board.Sync.Enabled {
		t.Fatalf("merge dropped board flags: %+v", merged.Board)
	}
	disallowed := Merge(TenantConfig{}, TenantConfig{Board: BoardConfig{
		Enabled: boolPointer(false),
		Sync:    BoardSyncConfig{Enabled: true},
	}})
	if disallowed.Board.BoardEnabled() {
		t.Fatalf("merge dropped an explicit false: %+v", disallowed.Board)
	}
}

// TestBoardExplicitFalseRoundTrip is the P0 gate: the admin API stores the
// canonical marshaling of the parsed document (internal/httpapi/admin.go
// putTenantConfig), and the board mount later reads that stored JSON
// (boardintegration.ParseBoardFlags). A plain `bool` with `omitempty` dropped
// the explicit false, so the reader saw "absent" and the default-on rule
// re-enabled a board the operator had just disabled.
func TestBoardExplicitFalseRoundTrip(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"deployment only", `{"board":{"enabled":false}}`},
		{"sync escalation attempt", `{"board":{"enabled":false,"sync":{"enabled":true}}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			config, err := ParseTenantConfig([]byte(tc.raw))
			if err != nil {
				t.Fatalf("ParseTenantConfig(%s): %v", tc.raw, err)
			}
			if err := config.Validate(); err != nil {
				t.Fatalf("Validate(%s): %v", tc.raw, err)
			}
			canonical, err := json.Marshal(config)
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}
			t.Logf("stored canonical document: %s", canonical)
			flags, err := boardintegration.ParseBoardFlags(canonical)
			if err != nil {
				t.Fatalf("ParseBoardFlags(%s): %v", canonical, err)
			}
			if flags.Enabled {
				t.Fatalf("admin round-trip re-enabled the board: stored %s -> %+v", canonical, flags)
			}
			if flags.Sync {
				t.Fatalf("admin round-trip kept sync on a disabled board: stored %s -> %+v", canonical, flags)
			}
		})
	}
	// The absent case must still resolve to the default-on board.
	t.Run("absent", func(t *testing.T) {
		config, err := ParseTenantConfig([]byte(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		canonical, err := json.Marshal(config)
		if err != nil {
			t.Fatal(err)
		}
		flags, err := boardintegration.ParseBoardFlags(canonical)
		if err != nil {
			t.Fatalf("ParseBoardFlags(%s): %v", canonical, err)
		}
		if !flags.Enabled || flags.Sync {
			t.Fatalf("absent board document = %+v, want default-on board and sync off", flags)
		}
	})
}

func boolPointer(value bool) *bool { return &value }
