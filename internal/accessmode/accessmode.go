// Package accessmode owns the per-session access-mode vocabulary (change
// keel-composer-model-context-access, #745): who answers tool confirmations
// for a session.
//
//   - ask (default): every guardian / destructive-tool confirmation goes to a
//     human;
//   - auto: non-destructive confirmations (sandbox file read/stat/…) are
//     auto-allowed; destructive actions still ask a human;
//   - full: guardian and destructive confirmations are auto-allowed without a
//     human question, still subject to hard policy denies.
//
// The package is a leaf: store, httpapi, the guardian transports and the
// assembly layer all name the same values, and nothing here imports a store or
// a transport.
package accessmode

import (
	"context"
	"strings"

	"github.com/google/uuid"
)

// Access modes.
const (
	Ask  = "ask"
	Auto = "auto"
	Full = "full"
)

// Valid reports whether mode is one of the closed vocabulary.
func Valid(mode string) bool {
	switch mode {
	case Ask, Auto, Full:
		return true
	}
	return false
}

// Normalize maps an empty value to the default (`ask`) and trims the rest. An
// unknown non-empty value is returned unchanged so the caller fails closed.
func Normalize(mode string) string {
	mode = strings.TrimSpace(mode)
	if mode == "" {
		return Ask
	}
	return mode
}

// Reader is the durable session-mode read seam the guardian transports and the
// MCP approval gate consult. *store.Store implements it verbatim. A nil reader
// or a read error keeps the default `ask` behavior (a human decision), never an
// auto-allow.
type Reader interface {
	GetSessionAccessMode(ctx context.Context, tenantID, sessionID uuid.UUID) (string, error)
}

// ModeOf reads the mode through an optional reader. A nil reader, a read error
// or an unknown stored value all resolve to `ask` (the safe, pre-change
// behavior): a confirmation is never auto-allowed on an unreadable mode.
func ModeOf(ctx context.Context, reader Reader, tenantID, sessionID uuid.UUID) string {
	if reader == nil || tenantID == uuid.Nil || sessionID == uuid.Nil {
		return Ask
	}
	mode, err := reader.GetSessionAccessMode(ctx, tenantID, sessionID)
	if err != nil {
		return Ask
	}
	mode = Normalize(mode)
	if !Valid(mode) {
		return Ask
	}
	return mode
}
