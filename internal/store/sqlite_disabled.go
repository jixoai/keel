//go:build !sqlite

package store

import "context"

// openSQLite fails closed in the default build: the SQLite driver is not
// linked, so selecting the backend reports the missing build tag instead of
// pretending to open a database. Build with -tags sqlite for the lite artifact.
func openSQLite(context.Context, Config) (*Store, error) {
	return nil, unsupportedBackend("SQLite support is not compiled into this binary (build with -tags sqlite)")
}
