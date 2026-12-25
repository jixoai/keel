package store

// Device rows (change keel-work-ia, slice C; issue #195 Q1).
//
// A device is the SSH transport target plus the reachability fact recorded when
// it was admitted. It deliberately carries no credential: DESIGN §5.5 keeps
// keys and known_hosts in device management, and this slice stores neither. The
// row's `root_address` is the device root Sandbox address (`device://<id>`);
// admission writes that root Sandbox in the same transaction, so a device never
// exists without its tree root.
//
// The SQL reuses the projects.go dialect seam (rebindProjectSQL + the
// per-dialect id/time casts), so PostgreSQL and SQLite run one statement set.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

var (
	// ErrDeviceNotFound is a missing device, including a foreign-tenant id.
	ErrDeviceNotFound = errors.New("store: device not found")
	// ErrDeviceExists reports a duplicate SSH address in this tenant. The
	// address is the device's identity: two rows for one target would make
	// "which device is this" unanswerable.
	ErrDeviceExists = errors.New("store: a device with this SSH address already exists")
	// ErrDeviceIDExists reports a duplicate device id. The id is the
	// `device://<id>` address segment, so two names that slug to the same id
	// would collide in the address space even though the SSH targets differ.
	ErrDeviceIDExists = errors.New("store: a device with this id already exists")
)

// DeviceRecord is one devices row.
type DeviceRecord struct {
	TenantID uuid.UUID
	// DeviceID is the `device://<id>` segment, the product-visible id.
	DeviceID string
	Name     string
	// SSHAddress is the transport target (`ssh://user@host:port`).
	SSHAddress string
	// RootAddress is `device://<DeviceID>`.
	RootAddress string
	// OwnerBotID names the Bot that owns the device root Sandbox created with
	// the device. The root row lives in `sandboxes`; the device row itself does
	// not duplicate it.
	OwnerBotID string
	// Probed reports whether the automatic probe ran for this row.
	Probed bool
	// Status is online/offline/unverified; see the device package's constants.
	Status    string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// deviceScanColumns is the one column list both the read and list statements
// share, so a new column cannot be added to one and forgotten in the other.
func (s *Store) deviceColumns() string {
	return s.projectTextID("device_id") + `, name, ssh_address, root_address, probed, status,
	       ` + s.projectTime("created_at") + `, ` + s.projectTime("updated_at")
}

// scanDevice reads one device row. Timestamps arrive as integer microseconds
// on both dialects because the SELECT wraps them with projectTime.
func scanDevice(scanner storage.Row, tenantID uuid.UUID) (DeviceRecord, error) {
	var (
		record                      DeviceRecord
		created, updated            sql.NullInt64
		probed                      sql.NullBool
		id, name, ssh, root, status string
	)
	if err := scanner.Scan(&id, &name, &ssh, &root, &probed, &status, &created, &updated); err != nil {
		return DeviceRecord{}, err
	}
	record.TenantID = tenantID
	record.DeviceID = id
	record.Name = name
	record.SSHAddress = ssh
	record.RootAddress = root
	record.Probed = probed.Bool
	record.Status = status
	if created.Valid {
		record.CreatedAt = time.UnixMicro(created.Int64).UTC()
	}
	if updated.Valid {
		record.UpdatedAt = time.UnixMicro(updated.Int64).UTC()
	}
	return record, nil
}

// CreateDevice inserts one device row and its root Sandbox in one transaction.
//
// The root Sandbox (`device://<id>`, empty parent_address) is part of the device
// admission, not a follow-up call: a device without its root would be a tree
// that has no root and every later parent walk would refuse it. The owner Bot is
// required because the root row names one; an unknown owner rolls the device
// row back with it.
//
// A duplicate SSH address is ErrDeviceExists rather than a raw constraint error:
// the address is the product identity, so the caller must be able to say "that
// device is already here" instead of re-reading a SQLSTATE. The pre-check inside
// the transaction is what produces that answer on both dialects; the unique
// index is the backstop for a concurrent writer.
func (s *Store) CreateDevice(ctx context.Context, record DeviceRecord) (DeviceRecord, error) {
	record.Name = strings.TrimSpace(record.Name)
	record.DeviceID = strings.TrimSpace(record.DeviceID)
	record.SSHAddress = strings.TrimSpace(record.SSHAddress)
	record.RootAddress = strings.TrimSpace(record.RootAddress)
	record.OwnerBotID = strings.TrimSpace(record.OwnerBotID)
	if record.TenantID == uuid.Nil || record.DeviceID == "" || record.Name == "" || record.SSHAddress == "" {
		return DeviceRecord{}, invalidIdentity("create device", "tenant, device id, name and ssh address are required")
	}
	if record.OwnerBotID == "" {
		return DeviceRecord{}, invalidIdentity("create device", "owner bot is required for the device root sandbox")
	}
	err := s.projectWrite(ctx, record.TenantID, func(db projectDB) error {
		var existing int
		probeErr := db.QueryRow(ctx, s.projectQuery(
			`SELECT 1 FROM devices WHERE tenant_id = ? AND ssh_address = ?`),
			s.projectIDArg(record.TenantID), record.SSHAddress).Scan(&existing)
		if probeErr == nil {
			return fmt.Errorf("create device: %w", ErrDeviceExists)
		}
		if !errors.Is(probeErr, sql.ErrNoRows) && !errors.Is(probeErr, ErrNotFound) {
			return probeErr
		}
		// The id is the `device://<id>` segment, so a second name that slugs to
		// an existing id is a collision in the address space, not a duplicate
		// target. Reporting it as a conflict here keeps a PK violation from
		// surfacing as a 500.
		idErr := db.QueryRow(ctx, s.projectQuery(
			`SELECT 1 FROM devices WHERE tenant_id = ? AND device_id = ?`),
			s.projectIDArg(record.TenantID), record.DeviceID).Scan(&existing)
		if idErr == nil {
			return fmt.Errorf("create device: %w", ErrDeviceIDExists)
		}
		if !errors.Is(idErr, sql.ErrNoRows) && !errors.Is(idErr, ErrNotFound) {
			return idErr
		}
		if _, err := db.Exec(ctx, s.projectQuery(`
			INSERT INTO devices (tenant_id, device_id, name, ssh_address, root_address, probed, status)
			VALUES (?, ?, ?, ?, ?, ?, ?)`),
			s.projectIDArg(record.TenantID), record.DeviceID, record.Name,
			record.SSHAddress, record.RootAddress, record.Probed, record.Status); err != nil {
			return identityWriteError("create device", err)
		}
		return s.insertDeviceRootSandbox(ctx, db, record.TenantID, record.DeviceID, record.OwnerBotID)
	})
	if err != nil {
		return DeviceRecord{}, err
	}
	return s.GetDevice(ctx, record.TenantID, record.DeviceID)
}

// GetDevice reads one device by its product id.
func (s *Store) GetDevice(ctx context.Context, tenantID uuid.UUID, deviceID string) (DeviceRecord, error) {
	deviceID = strings.TrimSpace(deviceID)
	if tenantID == uuid.Nil || deviceID == "" {
		return DeviceRecord{}, invalidIdentity("get device", "tenant and device id are required")
	}
	var record DeviceRecord
	err := s.projectRead(ctx, tenantID, func(db projectDB) error {
		var queryErr error
		record, queryErr = scanDevice(db.QueryRow(ctx, s.projectQuery(
			`SELECT `+s.deviceColumns()+` FROM devices WHERE tenant_id = ? AND device_id = ?`),
			s.projectIDArg(tenantID), deviceID), tenantID)
		return queryErr
	})
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrNotFound) {
		return DeviceRecord{}, ErrDeviceNotFound
	}
	if err != nil {
		return DeviceRecord{}, err
	}
	return record, nil
}

// ListDevices lists the tenant's devices, newest first.
func (s *Store) ListDevices(ctx context.Context, tenantID uuid.UUID, limit int) ([]DeviceRecord, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var records []DeviceRecord
	err := s.projectRead(ctx, tenantID, func(db projectDB) error {
		rows, err := db.Query(ctx, s.projectQuery(
			`SELECT `+s.deviceColumns()+` FROM devices WHERE tenant_id = ?
			  ORDER BY created_at DESC, device_id ASC LIMIT ?`),
			s.projectIDArg(tenantID), limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			record, scanErr := scanDevice(rows, tenantID)
			if scanErr != nil {
				return scanErr
			}
			records = append(records, record)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return records, nil
}

// SetDeviceProbe records a probe result on an existing device. A successful
// probe writes online; a failed one writes offline. Admission is unchanged:
// recording a failure never deletes a row the operator already accepted.
func (s *Store) SetDeviceProbe(ctx context.Context, tenantID uuid.UUID, deviceID, status string) error {
	deviceID = strings.TrimSpace(deviceID)
	status = strings.TrimSpace(status)
	if tenantID == uuid.Nil || deviceID == "" {
		return invalidIdentity("set device probe", "tenant and device id are required")
	}
	if status != "online" && status != "offline" && status != "unverified" {
		return invalidIdentity("set device probe", "status must be online, offline or unverified")
	}
	return s.projectWrite(ctx, tenantID, func(db projectDB) error {
		result, err := db.Exec(ctx, s.projectQuery(
			`UPDATE devices SET probed = ?, status = ?, updated_at = `+s.deviceNow()+
				` WHERE tenant_id = ? AND device_id = ?`),
			true, status, s.projectIDArg(tenantID), deviceID)
		if err != nil {
			return identityWriteError("set device probe", err)
		}
		if result.RowsAffected() == 0 {
			return ErrDeviceNotFound
		}
		return nil
	})
}

// deviceNow is the per-dialect "now" expression for an UPDATE. PostgreSQL keeps
// the column's timestamptz type and SQLite keeps its integer microseconds.
func (s *Store) deviceNow() string {
	if s.sqlite != nil {
		return `CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)`
	}
	return "now()"
}
