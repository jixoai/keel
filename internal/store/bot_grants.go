package store

// Atomic Bot grant repair (review follow-up to change keel-bot-grant-coherence).
//
// `update_bot` replaces a Bot account's direct grants. Two properties must hold
// together or the repair is unsafe:
//
//   - Exclusivity is authoritative. A bounded bot/profile scan cannot prove the
//     account belongs to one identity; the check runs inside the write
//     transaction, counts without a LIMIT and locks the Profile row, so a
//     concurrent create with the same Profile serializes instead of slipping
//     between a scan and the grant write.
//   - Grants and the Bot document commit together. A rejected or failed repair
//     leaves the old grants and the old Harness in place; there is no window
//     where only one half changed.
//
// Bots created through the inline identity flow always own a dedicated account;
// only the legacy `profileId` attach path can share one, which is exactly the
// case this method refuses.

import (
	"context"

	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
)

// GrantKeyScope is one direct grant as key+scope. The store owns the grant row
// id, so callers describe the wanted set rather than individual rows.
type GrantKeyScope struct {
	Key   string
	Scope string
}

// GrantReplacement reports the rows one atomic replacement actually changed.
// The caller writes the matching audit rows; the store never invents audit.
type GrantReplacement struct {
	Granted []GrantKeyScope
	Revoked []GrantKeyScope
}

// SharedProfileError reports that a Bot's Profile/Account is not exclusive, so
// replacing the account's direct grants would change another identity's
// authority. It is produced inside the write transaction after the
// authoritative, unbounded count.
type SharedProfileError struct {
	ProfileID       uuid.UUID
	AccountID       uuid.UUID
	AccountKind     string
	OtherBotIDs     []string
	OtherProfileIDs []uuid.UUID
}

func (e *SharedProfileError) Error() string {
	sharers := make([]string, 0, len(e.OtherBotIDs)+len(e.OtherProfileIDs)+1)
	for _, id := range e.OtherProfileIDs {
		sharers = append(sharers, "profile "+id.String())
	}
	for _, id := range e.OtherBotIDs {
		sharers = append(sharers, "bot "+id)
	}
	if e.AccountKind != "" && e.AccountKind != "bot" {
		sharers = append(sharers, fmt.Sprintf("account kind %s", e.AccountKind))
	}
	if len(sharers) == 0 {
		sharers = append(sharers, "another identity")
	}
	return fmt.Sprintf("store: profile %s (account %s) is shared with %s",
		e.ProfileID, e.AccountID, strings.Join(sharers, ", "))
}

// CreateAccountGrants inserts a set of direct grants for one account in one
// transaction. The input names one scope per key: two rows for the same key
// would make a later "replace" ambiguous.
func (s *Store) CreateAccountGrants(ctx context.Context, tenantID, accountID uuid.UUID, grants []GrantKeyScope, grantedBy uuid.UUID) error {
	if tenantID == uuid.Nil || accountID == uuid.Nil || grantedBy == uuid.Nil {
		return invalidIdentity("create account grants", "tenant, account and granted-by ids are required")
	}
	normalized, err := normalizeGrantKeyScopes(grants)
	if err != nil {
		return err
	}
	if len(normalized) == 0 {
		return nil
	}
	return s.sqlite.createAccountGrants(ctx, tenantID, accountID, normalized, grantedBy)
}

// UpdateBotWithGrantReplacement writes the Bot document and replaces the
// Profile account's direct grants in one transaction. See the package comment
// for the exclusivity contract; a non-exclusive account returns
// *SharedProfileError and writes nothing.
func (s *Store) UpdateBotWithGrantReplacement(
	ctx context.Context,
	record BotRecord,
	expectedArchived bool,
	accountID uuid.UUID,
	grants []GrantKeyScope,
	grantedBy uuid.UUID,
) (BotRecord, GrantReplacement, error) {
	record = normalizeBotRecordDefaults(record)
	if err := validateBotRecord(record); err != nil {
		return BotRecord{}, GrantReplacement{}, err
	}
	if accountID == uuid.Nil || grantedBy == uuid.Nil {
		return BotRecord{}, GrantReplacement{}, invalidIdentity("update bot grants", "account and granted-by ids are required")
	}
	normalized, err := normalizeGrantKeyScopes(grants)
	if err != nil {
		return BotRecord{}, GrantReplacement{}, err
	}
	return s.sqlite.updateBotWithGrantReplacement(ctx, record, expectedArchived, accountID, normalized, grantedBy)
}

func normalizeGrantKeyScopes(grants []GrantKeyScope) ([]GrantKeyScope, error) {
	seen := make(map[string]bool, len(grants))
	out := make([]GrantKeyScope, 0, len(grants))
	for _, raw := range grants {
		key := strings.TrimSpace(raw.Key)
		scope := strings.TrimSpace(raw.Scope)
		if err := validatePermissionGrantFields(key, scope); err != nil {
			return nil, err
		}
		if seen[key] {
			return nil, invalidIdentity("grant replacement", "permission key %q appears twice; a replacement names one scope per key", key)
		}
		seen[key] = true
		out = append(out, GrantKeyScope{Key: key, Scope: scope})
	}
	sortGrantKeyScopes(out)
	return out, nil
}

func sortGrantKeyScopes(grants []GrantKeyScope) {
	sort.Slice(grants, func(i, j int) bool {
		if grants[i].Key != grants[j].Key {
			return grants[i].Key < grants[j].Key
		}
		return grants[i].Scope < grants[j].Scope
	})
}
