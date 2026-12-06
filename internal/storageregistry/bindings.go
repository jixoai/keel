package storageregistry

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jixoai/keel/internal/store/storage"
)

// EnsureDefaults initializes the registry on a fresh core store: it seeds the
// global revision (1), the registry schema version, the core mount name, a
// random deployment id and every scope → coreMount, all in one transaction. It
// returns the current set and whether this call created the defaults.
//
// It is safe to call on every boot: when rows already exist it reads them and
// writes nothing. It does not compare the stored core mount/identity with the
// configured one; that fail-closed check belongs to the manager, which knows
// the configured mount and can produce the operator-facing message.
func EnsureDefaults(ctx context.Context, db storage.DB, dialect Dialect, coreMount string, scopes []string) (BindingSet, bool, error) {
	if db == nil {
		return BindingSet{}, false, errors.New("storageregistry: database is required")
	}
	if _, err := ddl(dialect); err != nil {
		return BindingSet{}, false, err
	}
	coreMount = strings.TrimSpace(coreMount)
	if coreMount == "" {
		return BindingSet{}, false, fmt.Errorf("%w: core mount is required", ErrInvalidMountName)
	}
	if len(scopes) == 0 {
		scopes = DefaultScopes()
	}
	seen := make(map[string]bool, len(scopes))
	for _, scope := range scopes {
		if err := ValidateScope(scope); err != nil {
			return BindingSet{}, false, err
		}
		if seen[scope] {
			return BindingSet{}, false, fmt.Errorf("%w: %q appears twice", ErrInvalidScope, scope)
		}
		seen[scope] = true
	}

	tx, err := db.Begin(ctx)
	if err != nil {
		return BindingSet{}, false, fmt.Errorf("storageregistry: ensure defaults begin: %w", err)
	}
	defer tx.Rollback(ctx)

	// Two processes may boot the same fresh database at once (a supervised
	// restart racing a manual start). Without the advisory lock both could read
	// "no rows" and both try to insert the same primary keys; the loser would
	// fail boot for a condition that is not an error. The lock is held for the
	// whole check-and-seed transaction.
	if err := lockDefaults(ctx, tx, dialect); err != nil {
		return BindingSet{}, false, err
	}

	existing, _, err := readBindingsTx(ctx, tx, dialect)
	if err != nil {
		return BindingSet{}, false, err
	}
	if len(existing) > 0 {
		if err := tx.Commit(ctx); err != nil {
			return BindingSet{}, false, fmt.Errorf("storageregistry: ensure defaults commit: %w", err)
		}
		// Read outside the transaction: the rows are the authority and a
		// concurrent writer may have bumped the revision after our commit.
		set, err := GetBindings(ctx, db, dialect)
		return set, false, err
	}

	now := time.Now().UTC()
	for _, scope := range scopes {
		if _, err := tx.Exec(ctx,
			rebind(dialect,
				`INSERT INTO storage_bindings (scope, mount_name, revision, updated_at) VALUES ($1, $2, $3, $4)`),
			scope, coreMount, int64(1), timeValue(dialect, now)); err != nil {
			return BindingSet{}, false, fmt.Errorf("storageregistry: seed binding %q: %w", scope, err)
		}
	}
	for _, pair := range [][2]string{
		{KeyBindingsRevision, "1"},
		{KeyRegistrySchema, strconv.Itoa(RegistrySchemaVersion)},
		{KeyCoreMount, coreMount},
		{KeyDeploymentID, randomUUID()},
	} {
		// The deployment id is write-once: a registry that lost its binding
		// rows must not mint a second identity that no longer matches the
		// anchor. The other defaults are safe to refresh because this branch
		// only runs on an otherwise-empty registry.
		var err error
		if pair[0] == KeyDeploymentID {
			err = setMetaIfAbsentTx(ctx, tx, dialect, pair[0], pair[1])
		} else {
			err = setMetaTx(ctx, tx, dialect, pair[0], pair[1])
		}
		if err != nil {
			return BindingSet{}, false, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return BindingSet{}, false, fmt.Errorf("storageregistry: ensure defaults commit: %w", err)
	}

	set, err := GetBindings(ctx, db, dialect)
	if err != nil {
		return BindingSet{}, false, err
	}
	return set, true, nil
}

// GetBindings reads every binding row and the global revision. An empty
// registry is not an error: a caller that needs rows asks EnsureDefaults first,
// and a status reader wants to see "uninitialized" without a read failing.
func GetBindings(ctx context.Context, db storage.DB, dialect Dialect) (BindingSet, error) {
	if db == nil {
		return BindingSet{}, errors.New("storageregistry: database is required")
	}
	bindings, revision, err := readBindings(ctx, db, dialect)
	if err != nil {
		return BindingSet{}, err
	}
	return BindingSet{Revision: revision, Bindings: bindings}, nil
}

// PutBindings applies a batch rebind under one compare-and-swap on the global
// revision. It runs in a single transaction:
//
//  1. lock the revision row (PostgreSQL; SQLite writes already serialize);
//  2. read every row and the global revision;
//  3. refuse without changing a row when expectedRevision differs, when the
//     update names core, or when the registry has no rows at all;
//  4. stamp every row — affected or not — with the new global revision, change
//     the mount and updated_at of the affected rows, insert any row the
//     snapshot lacked, and bump the global revision, all in that transaction;
//  5. write ONE batch audit row (ActionPutBindings, ResultOK) whose detail
//     carries the new revision and the scope/mount pairs. A refused attempt
//     writes one ResultDenied row with the revision mismatch instead, and
//     changes no binding.
//
// The returned revision is the new global revision. Mount existence is not
// checked here: the caller knows the configured mounts and refuses an unknown
// target before calling (the manager slice owns that check and its message).
func PutBindings(ctx context.Context, db storage.DB, dialect Dialect, updates map[string]string, expectedRevision int64, actor string) (int64, error) {
	if db == nil {
		return 0, errors.New("storageregistry: database is required")
	}
	if len(updates) == 0 {
		return 0, ErrNoBindings
	}
	actor = strings.TrimSpace(actor)
	if actor == "" {
		// An audit row with an unnamed actor is better than no row.
		actor = "unknown"
	}
	scopes := make([]string, 0, len(updates))
	for scope := range updates {
		scopes = append(scopes, scope)
	}
	sortStrings(scopes)
	for _, scope := range scopes {
		if err := ValidateScope(scope); err != nil {
			return 0, err
		}
		if strings.TrimSpace(updates[scope]) == "" {
			return 0, fmt.Errorf("%w: scope %q needs a mount name", ErrInvalidMountName, scope)
		}
		if scope == ScopeCore {
			return 0, fmt.Errorf("%w: scope %q is fixed to storage.core_mount", ErrCoreImmutable, scope)
		}
	}

	tx, err := db.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("storageregistry: put bindings begin: %w", err)
	}
	defer tx.Rollback(ctx)

	// Serialize the read-compare-write. SQLite needs nothing extra: its
	// transactions begin IMMEDIATE (the adapter pins _txlock=immediate), so a
	// second writer waits for the first. PostgreSQL runs at READ COMMITTED, so
	// two transactions could both read revision N and both commit N+1; locking
	// the revision row closes that window. The lock is taken before the read so
	// the comparison sees the value the lock protects.
	if err := lockRevision(ctx, tx, dialect); err != nil {
		return 0, err
	}

	existing, revision, err := readBindingsTx(ctx, tx, dialect)
	if err != nil {
		return 0, err
	}
	if len(existing) == 0 {
		return 0, fmt.Errorf("%w: call EnsureDefaults before writing bindings", ErrRegistryEmpty)
	}
	if revision != expectedRevision {
		return 0, refusePutBindings(ctx, tx, dialect, actor, revision, expectedRevision)
	}

	newRevision := revision + 1
	now := time.Now().UTC()

	// Every row carries the new global revision so the invariant "row revision
	// == global revision" holds for readers. Only the affected rows change
	// mount_name or updated_at.
	if _, err := tx.Exec(ctx,
		rebind(dialect, `UPDATE storage_bindings SET revision = $1`), newRevision); err != nil {
		return 0, fmt.Errorf("storageregistry: stamp binding revision: %w", err)
	}
	// Whether a scope has a row is decided from the snapshot, not from
	// RowsAffected: some drivers report 0 for a matched-but-unchanged UPDATE and
	// others report 1, so a RowsAffected branch would be driver-dependent.
	known := make(map[string]bool, len(existing))
	for _, binding := range existing {
		known[binding.Scope] = true
	}
	affected := make([]map[string]string, 0, len(scopes))
	for _, scope := range scopes {
		mount := strings.TrimSpace(updates[scope])
		if known[scope] {
			// Placeholders are written in ascending order and the args follow
			// the same order. The SQLite rewrite turns $1..$N into
			// appearance-order ?, and database/sql binds ? positionally, so a
			// statement that numbers WHERE before SET silently swaps values.
			if _, err := tx.Exec(ctx,
				rebind(dialect,
					`UPDATE storage_bindings SET mount_name = $1, updated_at = $2 WHERE scope = $3`),
				mount, timeValue(dialect, now), scope); err != nil {
				return 0, fmt.Errorf("storageregistry: update binding %q: %w", scope, err)
			}
		} else {
			// A scope the snapshot does not have: insert it at the new
			// revision. A seeded registry never needs this; it keeps a scope
			// added later from being silently dropped.
			if _, err := tx.Exec(ctx,
				rebind(dialect,
					`INSERT INTO storage_bindings (scope, mount_name, revision, updated_at) VALUES ($1, $2, $3, $4)`),
				scope, mount, newRevision, timeValue(dialect, now)); err != nil {
				return 0, fmt.Errorf("storageregistry: insert binding %q: %w", scope, err)
			}
		}
		affected = append(affected, map[string]string{"scope": scope, "mount": mount})
	}
	if err := setMetaTx(ctx, tx, dialect, KeyBindingsRevision, strconv.FormatInt(newRevision, 10)); err != nil {
		return 0, err
	}
	if err := appendAuditTx(ctx, tx, dialect, auditRow{
		Actor: actor, Action: ActionPutBindings, Result: ResultOK,
		Detail: detailJSON(
			"revision", strconv.FormatInt(newRevision, 10),
			"bindings", batchJSON(affected),
		),
	}); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("storageregistry: put bindings commit: %w", err)
	}
	return newRevision, nil
}

// lockDefaults serializes a first-boot seed on PostgreSQL. It takes the same
// package-scoped advisory key as Migrate: concurrent first boots queue here,
// then the loser reads the winner's rows and reports created=false instead of
// failing on a duplicate primary key. SQLite needs nothing extra (BEGIN
// IMMEDIATE already serializes the writers).
func lockDefaults(ctx context.Context, tx storage.Tx, dialect Dialect) error {
	if dialect != DialectPostgres {
		return nil
	}
	if _, err := tx.Exec(ctx, fmt.Sprintf("SELECT pg_advisory_xact_lock(%d)", migrateLockKey)); err != nil {
		return fmt.Errorf("storageregistry: ensure defaults lock: %w", err)
	}
	return nil
}

// lockRevision makes the binding CAS serial on PostgreSQL. It is a no-op on
// SQLite, whose transactions already serialize writers (BEGIN IMMEDIATE), and
// a no-op when the revision row is absent (the caller then fails with
// ErrRegistryEmpty before writing).
//
// FOR UPDATE on the one revision row is the cheapest serialization point that
// every writer must touch, so they queue behind it instead of racing at READ
// COMMITTED.
func lockRevision(ctx context.Context, tx storage.Tx, dialect Dialect) error {
	if dialect != DialectPostgres {
		return nil
	}
	// A missing row is not an error: SELECT ... FOR UPDATE with no match returns
	// no rows, and the caller's ErrRegistryEmpty check handles it.
	rows, err := tx.Query(ctx,
		rebind(dialect, `SELECT value FROM storage_meta WHERE key = $1 FOR UPDATE`), KeyBindingsRevision)
	if err != nil {
		return fmt.Errorf("storageregistry: lock %s: %w", KeyBindingsRevision, err)
	}
	defer rows.Close()
	// Drain: database/sql releases the lock-holding statement only when the
	// result set is closed, and a driver may need Next to execute the query.
	for rows.Next() {
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("storageregistry: lock %s: %w", KeyBindingsRevision, err)
	}
	return nil
}

// refusePutBindings writes the denial audit row and commits it, then returns the
// conflict. A refused attempt is still an audit event, but it must not leave a
// binding change behind: only the audit row is written.
func refusePutBindings(ctx context.Context, tx storage.Tx, dialect Dialect, actor string, have, expected int64) error {
	conflict := fmt.Errorf("%w: have %d, expected %d", ErrRevisionConflict, have, expected)
	if err := appendAuditTx(ctx, tx, dialect, auditRow{
		Actor: actor, Action: ActionPutBindings, Result: ResultDenied,
		Detail: detailJSON(
			"revision", strconv.FormatInt(have, 10),
			"expected", strconv.FormatInt(expected, 10),
		),
	}); err != nil {
		return errors.Join(conflict, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return errors.Join(conflict, fmt.Errorf("storageregistry: commit refusal audit: %w", err))
	}
	return conflict
}

// readBindings reads every binding row and the global revision. An absent
// revision row yields 0, so a caller's expectedRevision fails with a clear
// conflict instead of a silent write.
func readBindings(ctx context.Context, db storage.DB, dialect Dialect) ([]Binding, int64, error) {
	rows, err := db.Query(ctx,
		`SELECT scope, mount_name, revision, updated_at FROM storage_bindings ORDER BY scope`)
	if err != nil {
		return nil, 0, fmt.Errorf("storageregistry: read bindings: %w", err)
	}
	defer rows.Close()
	bindings, err := scanBindings(rows, dialect)
	if err != nil {
		return nil, 0, err
	}
	revision, err := readRevision(ctx, db, dialect)
	return bindings, revision, err
}

// readBindingsTx reads the same snapshot inside a transaction: the rows and the
// revision must come from one snapshot for a CAS to be meaningful.
func readBindingsTx(ctx context.Context, tx storage.Tx, dialect Dialect) ([]Binding, int64, error) {
	rows, err := tx.Query(ctx,
		`SELECT scope, mount_name, revision, updated_at FROM storage_bindings ORDER BY scope`)
	if err != nil {
		return nil, 0, fmt.Errorf("storageregistry: read bindings: %w", err)
	}
	defer rows.Close()
	bindings, err := scanBindings(rows, dialect)
	if err != nil {
		return nil, 0, err
	}
	revision, err := readRevision(ctx, tx, dialect)
	return bindings, revision, err
}

// scanBindings drains the binding rows and converts each updated_at.
func scanBindings(rows storage.Rows, dialect Dialect) ([]Binding, error) {
	var bindings []Binding
	for rows.Next() {
		var (
			binding   Binding
			updatedAt any
		)
		if err := rows.Scan(&binding.Scope, &binding.Mount, &binding.Revision, &updatedAt); err != nil {
			return nil, fmt.Errorf("storageregistry: scan binding: %w", err)
		}
		at, err := timeFromValue(dialect, updatedAt)
		if err != nil {
			return nil, fmt.Errorf("storageregistry: binding %q time: %w", binding.Scope, err)
		}
		binding.UpdatedAt = at
		bindings = append(bindings, binding)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("storageregistry: read bindings: %w", err)
	}
	return bindings, nil
}

// readRevision reads the global revision. An absent row means 0.
func readRevision(ctx context.Context, q storage.RowQueryer, dialect Dialect) (int64, error) {
	var raw string
	err := q.QueryRow(ctx,
		rebind(dialect, `SELECT value FROM storage_meta WHERE key = $1`), KeyBindingsRevision).Scan(&raw)
	if errors.Is(err, storage.ErrNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("storageregistry: read %s: %w", KeyBindingsRevision, err)
	}
	revision, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("storageregistry: parse %s = %q: %w", KeyBindingsRevision, raw, err)
	}
	return revision, nil
}
