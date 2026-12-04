// Package sqlite is a minimal modernc.org/sqlite API shim for the spike only.
//
// It exists so the real internal/store/sqliteadapter can be compiled and its
// tests run against github.com/liustack/sqlite without editing the adapter.
// The authorizer surface is intentionally a no-op: liustack has no public
// per-connection authorizer, so the shim records the registered policy and
// discards it. Tests that assert authorizer denials must fail; that failure is
// the evidence, not a shim bug.
package sqlite

import (
	"context"
	"database/sql/driver"
	"net/url"
	"strings"
	"sync"

	liu "github.com/liustack/sqlite"
)

// Error aliases liustack's SQLite result error. Code returns the primary
// result code, unlike modernc's Code (extended); the adapter's Classify must
// change if the engine changes.
type Error = liu.Error

// AuthorizerActionCode is modernc's action code surface, kept only so the
// adapter compiles.
type AuthorizerActionCode int

const (
	AuthAttach AuthorizerActionCode = iota
	AuthDetach
	AuthPragma
	AuthInsert
	AuthUpdate
	AuthDelete
	AuthCreateTable
	AuthCreateTempTable
	AuthDropTable
	AuthDropTempTable
	AuthAlterTable
	AuthCreateTrigger
	AuthCreateTempTrigger
	AuthDropTrigger
	AuthDropTempTrigger
	AuthCreateView
	AuthCreateTempView
	AuthDropView
	AuthDropTempView
	AuthCreateVTable
	AuthDropVTable
	AuthCreateIndex
	AuthCreateTempIndex
	AuthDropIndex
	AuthDropTempIndex
)

// AuthorizerReturnCode is modernc's authorizer verdict.
type AuthorizerReturnCode int

const (
	AuthorizerOK AuthorizerReturnCode = iota
	AuthorizerDeny
)

// AuthorizerFn is modernc's per-connection policy shape.
type AuthorizerFn func(action AuthorizerActionCode, arg1, arg2, databaseName, triggerOrView string) AuthorizerReturnCode

// ExecQuerierContext is what the connection hook receives. The adapter only
// type-asserts it to AuthorizerRegisterer.
type ExecQuerierContext any

// AuthorizerRegisterer is the optional connection capability the adapter uses.
type AuthorizerRegisterer interface {
	RegisterAuthorizer(AuthorizerFn) error
}

// ConnectionHookFn is modernc's connection hook shape.
type ConnectionHookFn func(conn ExecQuerierContext, dsn string) error

var globalHooks struct {
	sync.Mutex
	fns []ConnectionHookFn
}

// RegisterConnectionHook registers a process-wide hook. The shim stores it and
// invokes it on every Open with a no-op authorizer connection.
func RegisterConnectionHook(fn ConnectionHookFn) {
	globalHooks.Lock()
	globalHooks.fns = append(globalHooks.fns, fn)
	globalHooks.Unlock()
}

// Driver implements database/sql/driver.Driver over liustack.
type Driver struct {
	mu    sync.Mutex
	hooks []ConnectionHookFn
}

// RegisterConnectionHook registers a hook for this driver only.
func (d *Driver) RegisterConnectionHook(fn ConnectionHookFn) {
	d.mu.Lock()
	d.hooks = append(d.hooks, fn)
	d.mu.Unlock()
}

// Open opens one liustack connection and runs the registered hooks.
func (d *Driver) Open(dsn string) (driver.Conn, error) {
	connector, err := liu.NewConnector(cleanDSN(dsn))
	if err != nil {
		return nil, err
	}
	conn, err := connector.Connect(context.Background())
	if err != nil {
		return nil, err
	}
	globalHooks.Lock()
	hooks := append([]ConnectionHookFn(nil), globalHooks.fns...)
	globalHooks.Unlock()
	d.mu.Lock()
	hooks = append(hooks, d.hooks...)
	d.mu.Unlock()
	for _, fn := range hooks {
		if err := fn(&hookConn{}, dsn); err != nil {
			_ = conn.Close()
			return nil, err
		}
	}
	return conn, nil
}

// hookConn is the no-op authorizer registerer. It deliberately does not
// enforce the policy: liustack offers no per-connection authorizer hook.
type hookConn struct{}

func (*hookConn) RegisterAuthorizer(AuthorizerFn) error { return nil }

// cleanDSN removes modernc-only parameters that liustack rejects and disables
// liustack's own WAL truncation so the adapter's WAL governor is the only
// governor in the swap test.
func cleanDSN(dsn string) string {
	base, query, ok := strings.Cut(dsn, "?")
	if !ok {
		return dsn
	}
	q, err := url.ParseQuery(query)
	if err != nil {
		return dsn
	}
	q.Del("_time_integer_format")
	q.Del("_inttotime")
	q.Set("_wal_limit", "0")
	return base + "?" + q.Encode()
}
