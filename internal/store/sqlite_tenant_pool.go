//go:build sqlite

package store

// Tenant database routing for the multi-file SQLite layout.
//
// The control database is the only file opened at boot. A tenant file is
// opened lazily on first use and kept in a bounded, reference-counted LRU:
// idle handles are closed by a janitor, and when the cap is exceeded the least
// recently used idle handle is evicted (busy handles are never evicted). A
// handle is safe for concurrent use; refs only gate eviction/close, not
// serialization.
//
// Every session/event/checkpoint/task/submission operation for one tenant
// resolves to exactly one file, so its transaction is atomic and never spans
// files. This is also where a future per-cell routing layer plugs in: the
// control catalog already carries the cell and file name, and the manager
// validates that the opened file's tenant_meta matches the requested tenant.

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/sqliteadapter"
)

const (
	defaultMaxOpenTenants   = 16
	defaultTenantIdlePeriod = 5 * time.Minute
)

var errTenantPoolClosed = errors.New("store: SQLite tenant database pool is closed")

type tenantHandle struct {
	id       uuid.UUID
	db       *sqliteadapter.DB
	refs     int
	lastUsed time.Time
	elem     *list.Element
}

// tenantDBPool is the LRU of open tenant database handles.
type tenantDBPool struct {
	mu          sync.Mutex
	control     *sqliteadapter.DB
	dir         string
	template    sqliteadapter.Config
	maxOpen     int
	idleTimeout time.Duration
	handles     map[uuid.UUID]*tenantHandle
	lru         list.List // front = most recently used
	// opening holds one in-flight open per tenant. A cold open runs the
	// adapter's schema migration and the tenant_meta pin before the handle is
	// published; serializing it here means those writes have no competing
	// Store writer, so they do not need the tenant write slot (which the
	// caller may already hold).
	opening   map[uuid.UUID]chan struct{}
	writer    *controlWriteCoordinator
	closed    bool
	closeErrs []error
	done      chan struct{}
	closeOnce sync.Once
	// openHook and openGateWaits are test/evidence seams for the cold-open
	// gate. Production leaves openHook nil; the counter records callers that
	// actually waited on another goroutine's in-flight open.
	openHook      func()
	openGateWaits int
}

func newTenantDBPool(control *sqliteadapter.DB, dir string, template sqliteadapter.Config, maxOpen int, idleTimeout time.Duration, writer *controlWriteCoordinator) *tenantDBPool {
	if maxOpen <= 0 {
		maxOpen = defaultMaxOpenTenants
	}
	if idleTimeout <= 0 {
		idleTimeout = defaultTenantIdlePeriod
	}
	template.Schema = sqliteadapter.TenantSchema
	if template.MaxOpenConns <= 0 {
		template.MaxOpenConns = 2
	}
	if template.MaxOpenConns > 2 {
		template.MaxOpenConns = 2
	}
	p := &tenantDBPool{
		control:     control,
		dir:         dir,
		template:    template,
		maxOpen:     maxOpen,
		idleTimeout: idleTimeout,
		handles:     make(map[uuid.UUID]*tenantHandle),
		opening:     make(map[uuid.UUID]chan struct{}),
		writer:      writer,
		done:        make(chan struct{}),
	}
	go p.janitor()
	return p
}

// acquire returns a tenant handle and a release function. The release must be
// called once the caller is done with the handle (including any transaction it
// started). The handle stays open until an LRU/idle eviction with refs == 0.
func (p *tenantDBPool) acquire(ctx context.Context, tenantID uuid.UUID) (*sqliteadapter.DB, func(), error) {
	for {
		p.mu.Lock()
		if p.closed {
			p.mu.Unlock()
			return nil, nil, errTenantPoolClosed
		}
		if h := p.handles[tenantID]; h != nil {
			h.refs++
			p.touchLocked(h)
			p.mu.Unlock()
			return h.db, func() { p.release(h) }, nil
		}
		if wait := p.opening[tenantID]; wait != nil {
			p.openGateWaits++
			p.mu.Unlock()
			select {
			case <-wait:
				continue
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			}
		}
		wait := make(chan struct{})
		p.opening[tenantID] = wait
		p.mu.Unlock()
		return p.openTenant(ctx, tenantID, wait)
	}
}

// openTenant performs the cold open while holding the tenant's open gate, so
// exactly one goroutine migrates and pins the file. The deferred close wakes
// waiters, which retry and find either the published handle or the error.
func (p *tenantDBPool) openTenant(ctx context.Context, tenantID uuid.UUID, wait chan struct{}) (*sqliteadapter.DB, func(), error) {
	defer func() {
		p.mu.Lock()
		delete(p.opening, tenantID)
		close(wait)
		p.mu.Unlock()
	}()
	if hook := p.openHook; hook != nil {
		hook()
	}
	file, initialized, err := p.catalogFile(ctx, tenantID)
	if err != nil {
		return nil, nil, err
	}
	abs := filepath.Join(p.dir, file)
	info, statErr := os.Stat(abs)
	if statErr != nil {
		if !errors.Is(statErr, os.ErrNotExist) {
			return nil, nil, fmt.Errorf("store: inspect tenant database %s: %w", file, statErr)
		}
		if initialized {
			return nil, nil, fmt.Errorf("store: tenant database %s is missing (initialized tenant); refusing to create an empty replacement", file)
		}
	} else if initialized && info.Size() == 0 {
		return nil, nil, fmt.Errorf("store: tenant database %s is empty (initialized tenant); refusing to treat it as a fresh database", file)
	}
	cfg := p.template
	cfg.Path = abs
	// The adapter needs the tenant id to scope migration DML and to install
	// the guard for a file that predates it. It is never derived from the file.
	cfg.TenantID = tenantID.String()
	db, err := sqliteadapter.Open(ctx, cfg)
	if err != nil {
		return nil, nil, fmt.Errorf("store: open tenant database %s: %w", file, err)
	}
	if err := pinTenantIdentity(ctx, db, tenantID, initialized); err != nil {
		db.Close()
		return nil, nil, err
	}
	if !initialized {
		if err := p.markInitialized(ctx, tenantID); err != nil {
			db.Close()
			return nil, nil, fmt.Errorf("store: mark tenant database initialized: %w", err)
		}
	}

	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		db.Close()
		return nil, nil, errTenantPoolClosed
	}
	if h := p.handles[tenantID]; h != nil {
		// Defensive: the open gate makes this unreachable, but keeping one
		// handle is cheaper than leaking the file if it ever changes.
		h.refs++
		p.touchLocked(h)
		p.mu.Unlock()
		db.Close()
		return h.db, func() { p.release(h) }, nil
	}
	h := &tenantHandle{id: tenantID, db: db, refs: 1, lastUsed: time.Now()}
	h.elem = p.lru.PushFront(h)
	p.handles[tenantID] = h
	p.evictLocked()
	p.mu.Unlock()
	return db, func() { p.release(h) }, nil
}

// markInitialized flips the control catalog row after the tenant file is
// created. It takes the control file's write slot: tenant creation, control
// migration and any other Store.ControlDB() write share that queue, and no
// control-slot holder ever needs a tenant slot, so the tenant-then-control
// order here is the only nesting.
func (p *tenantDBPool) markInitialized(ctx context.Context, tenantID uuid.UUID) error {
	release, err := p.writer.acquire(ctx, controlWriteKey)
	if err != nil {
		return err
	}
	defer release()
	_, err = p.control.Exec(ctx,
		`UPDATE tenant_databases SET initialized = 1 WHERE tenant_id = $1`,
		tenantID.String())
	return err
}

func (p *tenantDBPool) release(h *tenantHandle) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if h.refs > 0 {
		h.refs--
	}
	p.touchLocked(h)
	// Sweep on release as well as on open: a burst that briefly exceeded the
	// cap must return to it as soon as the busy handles become idle.
	p.evictLocked()
}

func (p *tenantDBPool) touchLocked(h *tenantHandle) {
	h.lastUsed = time.Now()
	if h.elem != nil {
		p.lru.MoveToFront(h.elem)
	}
}

// catalogFile reads the tenant's file name from the control catalog. The
// catalog stores a plain file name; anything else is refused so a corrupted
// row cannot escape the tenant directory.
func (p *tenantDBPool) catalogFile(ctx context.Context, tenantID uuid.UUID) (string, bool, error) {
	var (
		file        string
		initialized int64
	)
	err := p.control.QueryRow(ctx,
		`SELECT database_file, initialized FROM tenant_databases WHERE tenant_id = $1`,
		tenantID.String()).Scan(&file, &initialized)
	if errors.Is(err, ErrNotFound) {
		return "", false, fmt.Errorf("store: tenant %s has no SQLite database catalog row: %w", tenantID, ErrNoTenant)
	}
	if err != nil {
		return "", false, fmt.Errorf("store: resolve tenant database: %w", err)
	}
	if !plainFileName(file) {
		return "", false, fmt.Errorf("store: tenant database file %q is not a plain file name", file)
	}
	return file, initialized != 0, nil
}

func plainFileName(name string) bool {
	return name != "" && name != "." && name != ".." &&
		filepath.Base(name) == name && !strings.ContainsAny(name, `/\`)
}

func (p *tenantDBPool) evictLocked() {
	for len(p.handles) > p.maxOpen {
		var victim *tenantHandle
		for e := p.lru.Back(); e != nil; e = e.Prev() {
			h := e.Value.(*tenantHandle)
			if h.refs == 0 {
				victim = h
				break
			}
		}
		if victim == nil {
			return // every open tenant is in use; allow a temporary overage
		}
		p.removeLocked(victim)
	}
}

func (p *tenantDBPool) evictIdle() {
	cutoff := time.Now().Add(-p.idleTimeout)
	p.mu.Lock()
	defer p.mu.Unlock()
	var victims []*tenantHandle
	for e := p.lru.Back(); e != nil; e = e.Prev() {
		h := e.Value.(*tenantHandle)
		if h.refs == 0 && h.lastUsed.Before(cutoff) {
			victims = append(victims, h)
		}
	}
	for _, h := range victims {
		p.removeLocked(h)
	}
}

func (p *tenantDBPool) removeLocked(h *tenantHandle) {
	delete(p.handles, h.id)
	if h.elem != nil {
		p.lru.Remove(h.elem)
		h.elem = nil
	}
	if err := h.db.CloseWithCheckpoint(); err != nil {
		p.closeErrs = append(p.closeErrs, err)
	}
}

func (p *tenantDBPool) janitor() {
	interval := p.idleTimeout / 2
	if interval < 10*time.Millisecond {
		interval = 10 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-p.done:
			return
		case <-ticker.C:
			p.evictIdle()
		}
	}
}

func (p *tenantDBPool) close() {
	p.closeOnce.Do(func() {
		close(p.done)
		p.mu.Lock()
		p.closed = true
		for _, h := range p.handles {
			if h.elem != nil {
				p.lru.Remove(h.elem)
				h.elem = nil
			}
			if err := h.db.CloseWithCheckpoint(); err != nil {
				p.closeErrs = append(p.closeErrs, err)
			}
		}
		p.handles = make(map[uuid.UUID]*tenantHandle)
		p.mu.Unlock()
	})
}

func (p *tenantDBPool) closeErrors() []error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]error(nil), p.closeErrs...)
}

// openCount is the test/evidence seam for the LRU bound.
func (p *tenantDBPool) openCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.handles)
}

// openGateWaitCount is the test/evidence seam for the cold-open gate.
func (p *tenantDBPool) openGateWaitCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.openGateWaits
}

// pinTenantIdentity makes the file's tenant_meta match the requested tenant.
// SQL is idempotent (INSERT ... ON CONFLICT(id) DO NOTHING then compare), so
// two workers that cold-open the same file cannot turn the race into
// ErrConflict. An initialized file with no tenant_meta is refused: adopting it
// could serve an empty or wrong ledger.
//
// The pin runs in one explicit, tenant-scoped transaction: the scope is set
// before the DML (tenant_meta itself is not guarded, but the pin is the
// identity decision every later guarded write relies on) and Commit clears it.
// A pooled connection therefore never carries the pin's scope into a read or
// an unscoped write.
func pinTenantIdentity(ctx context.Context, db *sqliteadapter.DB, tenantID uuid.UUID, initialized bool) error {
	tx, err := db.BeginTenant(ctx, tenantID.String())
	if err != nil {
		return fmt.Errorf("store: begin tenant identity transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if !initialized {
		if _, err := tx.Exec(ctx,
			`INSERT INTO tenant_meta (id, tenant_id) VALUES (1, $1) ON CONFLICT (id) DO NOTHING`,
			tenantID.String()); err != nil {
			return fmt.Errorf("store: pin tenant database identity: %w", err)
		}
	}
	var stored string
	err = tx.QueryRow(ctx, `SELECT tenant_id FROM tenant_meta WHERE id = 1`).Scan(&stored)
	if errors.Is(err, ErrNotFound) {
		if initialized {
			return fmt.Errorf("store: initialized tenant database has no tenant_meta; refusing to adopt it")
		}
		return fmt.Errorf("store: tenant database has no tenant_meta after pinning")
	}
	if err != nil {
		return fmt.Errorf("store: read tenant database identity: %w", err)
	}
	if stored != tenantID.String() {
		return fmt.Errorf("store: tenant database belongs to %s, not %s", stored, tenantID)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("store: commit tenant database identity: %w", err)
	}
	return nil
}
