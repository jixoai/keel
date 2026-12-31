// TeamBot persistence (change keel-bot-identity-access, A1).
//
// A team_bots row is Mission + Roster. It has no account/profile/model columns
// because a TeamBot is not a permission subject (L12); the roster is a JSON
// document owned by internal/botteam, and revision/content_hash are its change
// identity and optimistic guard.
package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// rosterBotIDs returns the distinct, sorted Bot handles named by a roster. A
// document that is not an array of {botId} entries yields no ids: the domain
// owns shape validation, and this helper only feeds the write-serialization
// locks.
func rosterBotIDs(roster json.RawMessage) []string {
	trimmed := bytes.TrimSpace(roster)
	if len(trimmed) == 0 {
		return nil
	}
	var entries []struct {
		BotID string `json:"botId"`
	}
	if err := json.Unmarshal(trimmed, &entries); err != nil {
		return nil
	}
	seen := make(map[string]bool, len(entries))
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		id := strings.TrimSpace(entry.BotID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// lockRosterBots locks every Bot a TeamBot roster names, in sorted order, and
// refuses a roster that names a Bot which does not exist. DeleteBot holds the
// same Bot row FOR UPDATE, so either the roster write commits before the delete
// guard reads it (delete refuses 409) or the delete commits first and this
// writer fails instead of storing a dangling reference.
func lockRosterBots(ctx context.Context, tx storage.Tx, tenantID uuid.UUID, roster json.RawMessage) error {
	for _, botID := range rosterBotIDs(roster) {
		var one int
		err := tx.QueryRow(ctx,
			`SELECT 1 FROM bots WHERE tenant_id = $1 AND bot_id = $2 FOR UPDATE`,
			tenantID, botID).Scan(&one)
		if errors.Is(err, ErrNotFound) {
			return identityWriteError("team roster", fmt.Errorf("%w: bot %s", ErrBotNotFound, botID))
		}
		if err != nil {
			return identityWriteError("team roster", err)
		}
	}
	return nil
}

// TeamBotRecord is one stored TeamBot row.
type TeamBotRecord struct {
	TenantID uuid.UUID
	// ID is the stable team handle (team_bots.team_bot_id).
	ID string
	// Name is the editable display name.
	Name string
	// Mission is the team objective injected into member/captain sessions.
	Mission string
	// Roster is the JSON array of bot references.
	Roster json.RawMessage
	// Revision is the monotonic content revision derived by botteam.Seal.
	Revision int64
	// ContentHash is the content hash derived by botteam.Seal.
	ContentHash string
	// Archived marks a retired team.
	Archived  bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// CreateTeamBot inserts a TeamBot. A duplicate handle is ErrConflict.
func (s *Store) CreateTeamBot(ctx context.Context, record TeamBotRecord) (TeamBotRecord, error) {

	return s.sqlite.createTeamBot(ctx, record)

}

// CreateTeamBotWithOwner inserts a TeamBot and its owner relation in one
// transaction. The owner is the creating account; TeamBot is a resource, never
// a permission subject (L12).
func (s *Store) CreateTeamBotWithOwner(ctx context.Context, record TeamBotRecord, ownerAccountID, createdBy uuid.UUID) (TeamBotRecord, error) {

	return s.sqlite.createTeamBotWithOwner(ctx, record, ownerAccountID, createdBy)

}

// GetTeamBot reads one TeamBot. Another tenant's team is ErrNotFound.
func (s *Store) GetTeamBot(ctx context.Context, tenantID uuid.UUID, teamBotID string) (TeamBotRecord, error) {

	return s.sqlite.getTeamBot(ctx, tenantID, teamBotID)

}

// ListTeamBots returns up to limit TeamBots ordered by handle. Archived teams
// are excluded unless includeArchived is true.
func (s *Store) ListTeamBots(ctx context.Context, tenantID uuid.UUID, includeArchived bool, limit int) ([]TeamBotRecord, error) {

	return s.sqlite.listTeamBots(ctx, tenantID, includeArchived, limit)

}

// UpdateTeamBot replaces the content, guarded by expectedRevision. A row whose
// revision moved is ErrConflict; a missing/foreign row is ErrNotFound. An
// archived team can be updated but not unarchived by this call.
func (s *Store) UpdateTeamBot(ctx context.Context, record TeamBotRecord, expectedRevision int64) (TeamBotRecord, error) {

	return s.sqlite.updateTeamBot(ctx, record, expectedRevision)

}

// ArchiveTeamBot marks a TeamBot archived. It is idempotent. Archiving is a
// lifecycle write, not a content edit: the revision and content hash do not
// move (the hash covers content only).
func (s *Store) ArchiveTeamBot(ctx context.Context, tenantID uuid.UUID, teamBotID string) error {

	return s.sqlite.archiveTeamBot(ctx, tenantID, teamBotID)

}

// DeleteTeamBot removes a TeamBot and its owner relation. This is deliberately
// not a product lifecycle path: archive_team remains one-way. It exists only for
// compensating a TeamBot created by the same uncommitted configuration run
// (owner.configure_cu), before any Session could reference it. The caller must
// prove that provenance; a missing row is ErrNotFound.
func (s *Store) DeleteTeamBot(ctx context.Context, tenantID uuid.UUID, teamBotID string) error {

	return s.sqlite.deleteTeamBot(ctx, tenantID, teamBotID)

}

func validateTeamBotRecord(record TeamBotRecord) error {
	switch {
	case record.TenantID == uuid.Nil:
		return invalidIdentity("team bot", "tenant id is required")
	case strings.TrimSpace(record.ID) == "":
		return invalidIdentity("team bot", "team bot id is required")
	case strings.TrimSpace(record.Name) == "":
		return invalidIdentity("team bot", "name is required")
	case strings.TrimSpace(record.Mission) == "":
		return invalidIdentity("team bot", "mission is required")
	case len(record.Roster) == 0 || !json.Valid(record.Roster):
		return invalidIdentity("team bot", "roster is not valid JSON")
	case record.Revision < 0:
		return invalidIdentity("team bot", "revision must not be negative")
	}
	return nil
}

func scanTeamBotRow(row rowScanner) (TeamBotRecord, error) {
	var (
		record TeamBotRecord
		roster []byte
	)
	err := row.Scan(&record.TenantID, &record.ID, &record.Name, &record.Mission,
		&roster, &record.Revision, &record.ContentHash, &record.Archived,
		&record.CreatedAt, &record.UpdatedAt)
	record.Roster = json.RawMessage(roster)
	return record, err
}
