package host

import "testing"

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
		if !config.Board.Enabled || config.Board.Sync.Enabled {
			t.Fatalf("%s board flags = %+v, want board on and sync off", raw, config.Board)
		}
	}
	syncOnly, err := ParseTenantConfig([]byte(`{"board":{"sync":{"enabled":true}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !syncOnly.Board.Enabled || !syncOnly.Board.Sync.Enabled {
		t.Fatalf("sync-only board flags = %+v, want board on (default) and sync on (explicit)", syncOnly.Board)
	}
	off, err := ParseTenantConfig([]byte(`{"board":{"enabled":false,"sync":{"enabled":true}}}`))
	if err != nil {
		t.Fatal(err)
	}
	// The document keeps the operator's sync field; the runtime reader
	// (boardintegration.ParseBoardFlags) makes a disabled board's sync inert.
	if off.Board.Enabled {
		t.Fatalf("explicit off board flags = %+v, want board disabled", off.Board)
	}
	merged := Merge(TenantConfig{}, TenantConfig{Board: BoardConfig{Enabled: true, Sync: BoardSyncConfig{Enabled: true}}})
	if !merged.Board.Enabled || !merged.Board.Sync.Enabled {
		t.Fatalf("merge dropped board flags: %+v", merged.Board)
	}
}
