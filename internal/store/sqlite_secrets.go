//go:build sqlite

// Encrypted tenant secrets on SQLite (tenant schema v13).
//
// The value is AES-256-GCM ciphertext at rest, sealed by the same SecretBox and
// KEEL_SECRET_KEY as the PostgreSQL path, bound to (tenant, name) as additional
// authenticated data. The plaintext never appears in a column, a response, a
// log or an error; the masked preview is computed at write time so a list read
// never needs the value. A nil box is ErrSecretKeyMissing — a deployment
// without a key has no secret storage and must not fall back to plaintext.
//
// Reads on a tenant that was never provisioned answer empty/not-found, like
// PostgreSQL's row-keyed settings; writes require a catalogued tenant file.

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

func (b *sqliteBackend) listTenantSecrets(ctx context.Context, tenantID uuid.UUID) ([]TenantSecretMeta, error) {
	out := make([]TenantSecretMeta, 0, 8)
	err := b.tenantRead(ctx, tenantID, func(db TenantQuerier) error {
		rows, err := db.Query(ctx,
			`SELECT name, preview, created_at, updated_at FROM tenant_secrets
			 WHERE tenant_id = $1 ORDER BY name COLLATE BINARY`,
			tenantID.String())
		if err != nil {
			return fmt.Errorf("store: list tenant secrets: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var (
				meta                 TenantSecretMeta
				preview              sql.NullString
				createdAt, updatedAt int64
			)
			if err := rows.Scan(&meta.Name, &preview, &createdAt, &updatedAt); err != nil {
				return fmt.Errorf("store: scan tenant secret: %w", err)
			}
			if preview.Valid {
				meta.Preview = preview.String
			}
			meta.CreatedAt = microTime(createdAt)
			meta.UpdatedAt = microTime(updatedAt)
			out = append(out, meta)
		}
		return rows.Err()
	})
	if errors.Is(err, ErrNoTenant) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (b *sqliteBackend) getTenantSecret(ctx context.Context, tenantID uuid.UUID, name string, box *SecretBox) ([]byte, bool, error) {
	if box == nil {
		return nil, false, ErrSecretKeyMissing
	}
	var sealed []byte
	found := false
	err := b.tenantRead(ctx, tenantID, func(db TenantQuerier) error {
		err := db.QueryRow(ctx,
			`SELECT ciphertext FROM tenant_secrets WHERE tenant_id = $1 AND name = $2`,
			tenantID.String(), name).Scan(&sealed)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("store: get tenant secret: %w", err)
		}
		found = true
		return nil
	})
	if errors.Is(err, ErrNoTenant) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if !found {
		return nil, false, nil
	}
	plaintext, err := box.Open(sealed, TenantSecretAAD(tenantID, name))
	if err != nil {
		return nil, false, err
	}
	return plaintext, true, nil
}

func (b *sqliteBackend) putTenantSecret(ctx context.Context, tenantID uuid.UUID, name string, plaintext []byte, box *SecretBox) (time.Time, error) {
	if box == nil {
		return time.Time{}, ErrSecretKeyMissing
	}
	sealed, err := box.Seal(plaintext, TenantSecretAAD(tenantID, name))
	if err != nil {
		return time.Time{}, err
	}
	now := microsNow()
	var updatedAt int64
	err = b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		if err := tx.QueryRow(ctx,
			`INSERT INTO tenant_secrets (tenant_id, name, ciphertext, preview, created_at, updated_at)
			 VALUES ($1, $2, $3, $4, $5, $5)
			 ON CONFLICT (tenant_id, name) DO UPDATE
			 SET ciphertext = excluded.ciphertext, preview = excluded.preview, updated_at = excluded.updated_at
			 RETURNING updated_at`,
			tenantID.String(), name, sealed, SecretPreview(plaintext), now).Scan(&updatedAt); err != nil {
			return fmt.Errorf("store: put tenant secret: %w", err)
		}
		return nil
	})
	if err != nil {
		return time.Time{}, err
	}
	return microTime(updatedAt), nil
}

func (b *sqliteBackend) deleteTenantSecret(ctx context.Context, tenantID uuid.UUID, name string) (bool, error) {
	var deleted bool
	err := b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		tag, err := tx.Exec(ctx,
			`DELETE FROM tenant_secrets WHERE tenant_id = $1 AND name = $2`,
			tenantID.String(), name)
		if err != nil {
			return fmt.Errorf("store: delete tenant secret: %w", err)
		}
		deleted = tag.RowsAffected() > 0
		return nil
	})
	if err != nil {
		return false, err
	}
	return deleted, nil
}
