package storageregistry

// Metadata, audit and the dialect helpers shared by the binding and schema
// files. The helpers are the whole dialect surface: placeholder rewriting,
// time binding and time scanning. No value is ever concatenated into SQL.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jixoai/keel/internal/store/storage"
)

// GetMeta reads one storage_meta value. found is false when the key is absent;
// that is not an error, because a fresh database has no rows.
func GetMeta(ctx context.Context, db storage.DB, dialect Dialect, key string) (string, bool, error) {
	if db == nil {
		return "", false, errors.New("storageregistry: database is required")
	}
	var value string
	err := db.QueryRow(ctx,
		rebind(dialect, `SELECT value FROM storage_meta WHERE key = $1`), key).Scan(&value)
	if errors.Is(err, storage.ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("storageregistry: read meta %q: %w", key, err)
	}
	return value, true, nil
}

// SetMeta upserts one storage_meta value. It refuses the keys this package
// owns through other entry points (the global binding revision and the registry
// schema version), so a caller cannot fork the CAS authority.
func SetMeta(ctx context.Context, db storage.DB, dialect Dialect, key, value string) error {
	if db == nil {
		return errors.New("storageregistry: database is required")
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("storageregistry: meta key is required")
	}
	switch key {
	case KeyBindingsRevision, KeyRegistrySchema:
		return fmt.Errorf("%w: %q", ErrReadOnlyMeta, key)
	}
	if err := setMetaTx(ctx, db, dialect, key, value); err != nil {
		return err
	}
	return nil
}

// setMetaTx is the upsert shared by SetMeta, EnsureDefaults and PutBindings.
// It takes a storage.Executor so a caller inside a transaction and a caller
// outside one use the same statement.
func setMetaTx(ctx context.Context, exec storage.Executor, dialect Dialect, key, value string) error {
	query := rebind(dialect,
		`INSERT INTO storage_meta (key, value) VALUES ($1, $2)
		 ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`)
	if _, err := exec.Exec(ctx, query, key, value); err != nil {
		return fmt.Errorf("storageregistry: write meta %q: %w", key, err)
	}
	return nil
}

// setMetaIfAbsentTx writes a meta value only when the key is absent. It is
// used for the deployment id: a registry that somehow lost its binding rows
// must not mint a second identity and silently invalidate the on-disk anchor.
func setMetaIfAbsentTx(ctx context.Context, exec storage.Executor, dialect Dialect, key, value string) error {
	query := rebind(dialect,
		`INSERT INTO storage_meta (key, value) VALUES ($1, $2)
		 ON CONFLICT (key) DO NOTHING`)
	if _, err := exec.Exec(ctx, query, key, value); err != nil {
		return fmt.Errorf("storageregistry: write meta %q if absent: %w", key, err)
	}
	return nil
}

// CoreIdentity reads the stored core location hash (KeyCoreIdentity).
func CoreIdentity(ctx context.Context, db storage.DB, dialect Dialect) (string, bool, error) {
	return GetMeta(ctx, db, dialect, KeyCoreIdentity)
}

// CoreMount reads the stored core mount name (KeyCoreMount).
func CoreMount(ctx context.Context, db storage.DB, dialect Dialect) (string, bool, error) {
	return GetMeta(ctx, db, dialect, KeyCoreMount)
}

// DeploymentID reads the stored random deployment id (KeyDeploymentID).
func DeploymentID(ctx context.Context, db storage.DB, dialect Dialect) (string, bool, error) {
	return GetMeta(ctx, db, dialect, KeyDeploymentID)
}

// ResetIdentity rewrites the core identity triple — deployment_id, core_mount
// and core_identity — and appends its audit row in ONE transaction, returning
// the bindings revision it preserved. It is the destructive, operator-confirmed
// half of `keel storage reset-core`; storage_bindings and the revision are never
// touched, because a reset changes who the core database is, not what is bound
// where.
//
// actor names the reset (the CLI passes "reset-core"); the audit detail carries
// the new deployment id only, never a secret.
//
// An empty registry is refused (ErrRegistryEmpty): a reset must preserve an
// existing binding matrix, so an uninitialized database is initialized first.
func ResetIdentity(ctx context.Context, db storage.DB, dialect Dialect,
	deploymentID, coreMount, coreIdentity, actor string) (int64, error) {
	if db == nil {
		return 0, errors.New("storageregistry: database is required")
	}
	deploymentID = strings.TrimSpace(deploymentID)
	coreMount = strings.TrimSpace(coreMount)
	coreIdentity = strings.TrimSpace(coreIdentity)
	if deploymentID == "" || coreMount == "" || coreIdentity == "" {
		return 0, fmt.Errorf("%w: deployment id, core mount and core identity are required", ErrInvalidMountName)
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("storageregistry: reset identity begin: %w", err)
	}
	defer tx.Rollback(ctx)
	existing, revision, err := readBindingsTx(ctx, tx, dialect)
	if err != nil {
		return 0, err
	}
	if len(existing) == 0 {
		return 0, fmt.Errorf("%w: call EnsureDefaults before resetting the identity", ErrRegistryEmpty)
	}
	for _, pair := range [][2]string{
		{KeyDeploymentID, deploymentID},
		{KeyCoreMount, coreMount},
		{KeyCoreIdentity, coreIdentity},
	} {
		if err := setMetaTx(ctx, tx, dialect, pair[0], pair[1]); err != nil {
			return 0, err
		}
	}
	// The audit row commits with the identity: a reset whose trail could not be
	// written must not leave a rewritten database (the CLI would otherwise be
	// unable to explain the change).
	if err := appendAuditTx(ctx, tx, dialect, auditRow{
		Actor: actor, Action: ActionResetIdentity, Result: ResultOK,
		Detail: detailJSON("deployment_id", deploymentID),
	}); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("storageregistry: reset identity commit: %w", err)
	}
	return revision, nil
}

// AppendAudit appends one standalone audit row outside a transaction. Binding
// writes call appendAuditTx instead, so their audit row commits with the
// binding rows. Detail must be a JSON object; an empty value becomes "{}" and a
// malformed value is refused rather than stored as text a jsonb column would
// reject.
func AppendAudit(ctx context.Context, db storage.DB, dialect Dialect, entry AuditEntry) error {
	if db == nil {
		return errors.New("storageregistry: database is required")
	}
	if entry.Actor == "" {
		entry.Actor = "unknown"
	}
	if entry.Result == "" {
		entry.Result = ResultOK
	}
	detail := strings.TrimSpace(entry.Detail)
	if detail == "" {
		detail = "{}"
	}
	if !isJSONObject(detail) {
		return fmt.Errorf("%w: %q", ErrInvalidDetail, detail)
	}
	if err := appendAudit(ctx, db, dialect, auditRow{
		Actor: entry.Actor, Action: entry.Action, Scope: entry.Scope,
		Mount: entry.Mount, Result: entry.Result, Detail: detail,
	}); err != nil {
		return err
	}
	return nil
}

// rebind rewrites a $N statement into the dialect's placeholder style. Every
// value still travels as a bind parameter: only the marker changes, so no
// value is ever concatenated into SQL. This package uses placeholders $1-$7
// only; a wider rewrite would need to parse $10+.
func rebind(dialect Dialect, query string) string {
	if dialect != DialectSQLite {
		return query
	}
	var b strings.Builder
	b.Grow(len(query))
	for i := 0; i < len(query); i++ {
		if query[i] == '$' && i+1 < len(query) && query[i+1] >= '1' && query[i+1] <= '9' {
			b.WriteByte('?')
			i++
			continue
		}
		b.WriteByte(query[i])
	}
	return b.String()
}

// timeValue binds a time for the dialect: PostgreSQL takes time.Time; SQLite
// binds INTEGER Unix microseconds, the SQLite control schema's convention.
func timeValue(dialect Dialect, t time.Time) any {
	if dialect == DialectSQLite {
		return t.UnixMicro()
	}
	return t
}

// timeFromValue converts a scanned updated_at into UTC. SQLite returns int64
// microseconds; PostgreSQL returns time.Time. A []byte or string is parsed as
// a decimal integer so a text-affinity SQLite column still reads.
func timeFromValue(dialect Dialect, value any) (time.Time, error) {
	switch v := value.(type) {
	case nil:
		return time.Time{}, nil
	case time.Time:
		return v.UTC(), nil
	case int64:
		return time.UnixMicro(v).UTC(), nil
	case []byte:
		micros, err := strconv.ParseInt(string(v), 10, 64)
		if err != nil {
			return time.Time{}, err
		}
		return time.UnixMicro(micros).UTC(), nil
	case string:
		micros, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return time.Time{}, err
		}
		return time.UnixMicro(micros).UTC(), nil
	default:
		return time.Time{}, fmt.Errorf("unsupported time value %T for dialect %q", value, dialect)
	}
}

// auditRow is the internal write shape of one audit row.
type auditRow struct {
	Actor  string
	Action string
	Scope  string
	Mount  string
	Result string
	Detail string
}

// auditColumns is the one column list both audit appenders write.
const auditColumns = `actor, action, scope, mount_name, result, detail, created_at`

// auditPlaceholders is the one value list both audit appenders bind. It is
// numbered in appearance order, which the SQLite rewrite requires.
const auditPlaceholders = `$1, $2, $3, $4, $5, $6, $7`

// appendAuditTx appends inside the caller's transaction, so a successful write
// and its audit row commit together (or both roll back).
func appendAuditTx(ctx context.Context, tx storage.Tx, dialect Dialect, row auditRow) error {
	if _, err := tx.Exec(ctx,
		rebind(dialect,
			`INSERT INTO storage_audit (`+auditColumns+`) VALUES (`+auditPlaceholders+`)`),
		row.Actor, row.Action, nullText(row.Scope), nullText(row.Mount), row.Result,
		row.Detail, timeValue(dialect, time.Now().UTC())); err != nil {
		return fmt.Errorf("storageregistry: append audit: %w", err)
	}
	return nil
}

// appendAudit appends outside a transaction (a standalone audit event).
func appendAudit(ctx context.Context, db storage.DB, dialect Dialect, row auditRow) error {
	if _, err := db.Exec(ctx,
		rebind(dialect,
			`INSERT INTO storage_audit (`+auditColumns+`) VALUES (`+auditPlaceholders+`)`),
		row.Actor, row.Action, nullText(row.Scope), nullText(row.Mount), row.Result,
		row.Detail, timeValue(dialect, time.Now().UTC())); err != nil {
		return fmt.Errorf("storageregistry: append audit: %w", err)
	}
	return nil
}

// nullText binds "" as NULL for the nullable audit columns, so "no scope" is
// stored as absence rather than an empty string a filter must special-case.
func nullText(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}

// detailJSON builds a JSON object from alternating keys and values. A value
// that is a jsonFragment is embedded raw; a string is quoted and escaped.
func detailJSON(pairs ...any) string {
	var b strings.Builder
	b.WriteString("{")
	for i := 0; i+1 < len(pairs); i += 2 {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`"`)
		b.WriteString(jsonEscape(fmt.Sprint(pairs[i])))
		b.WriteString(`":`)
		switch value := pairs[i+1].(type) {
		case string:
			b.WriteString(`"`)
			b.WriteString(jsonEscape(value))
			b.WriteString(`"`)
		case jsonFragment:
			b.WriteString(string(value))
		default:
			b.WriteString(`"`)
			b.WriteString(jsonEscape(fmt.Sprint(value)))
			b.WriteString(`"`)
		}
	}
	b.WriteString("}")
	return b.String()
}

// jsonFragment marks an already-encoded JSON value for detailJSON.
type jsonFragment string

// batchJSON encodes the scopes/mounts of one batch write as a JSON array.
func batchJSON(batch []map[string]string) jsonFragment {
	var b strings.Builder
	b.WriteString("[")
	for i, entry := range batch {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`{"scope":"`)
		b.WriteString(jsonEscape(entry["scope"]))
		b.WriteString(`","mount":"`)
		b.WriteString(jsonEscape(entry["mount"]))
		b.WriteString(`"}`)
	}
	b.WriteString("]")
	return jsonFragment(b.String())
}

// jsonEscape escapes the characters that must not appear raw inside a JSON
// string. The inputs are mount/scope names and fixed keys, so this is
// defence-in-depth for the detail column, not a general encoder.
func jsonEscape(value string) string {
	var b strings.Builder
	for _, r := range value {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				b.WriteString(fmt.Sprintf(`\u%04x`, r))
				continue
			}
			b.WriteRune(r)
		}
	}
	return b.String()
}

// randomUUID returns a random RFC 4122 version 4 UUID string. It is used for the
// deployment id, so two fresh databases never share one.
func randomUUID() string {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		// crypto/rand failing is fatal in practice; a time-based fallback keeps
		// first init working instead of panicking mid-migration.
		return fmt.Sprintf("fallback-%016x", time.Now().UnixNano())
	}
	buf[6] = (buf[6] & 0x0f) | 0x40
	buf[8] = (buf[8] & 0x3f) | 0x80
	return fmt.Sprintf("%s-%s-%s-%s-%s",
		hex.EncodeToString(buf[0:2]), hex.EncodeToString(buf[2:4]),
		hex.EncodeToString(buf[4:6]), hex.EncodeToString(buf[6:8]),
		hex.EncodeToString(buf[8:16]))
}
