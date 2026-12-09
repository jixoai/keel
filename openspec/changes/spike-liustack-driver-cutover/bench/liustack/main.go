// Command liustack runs the shared concurrent-write workload against
// github.com/liustack/sqlite v0.6.1. It is a separate module because
// modernc and liustack both register the "sqlite" driver name.
package main

import (
	"database/sql"
	"errors"

	"github.com/jixoai/keel-spike-bench/harness"
	sqlite "github.com/liustack/sqlite"
)

type driver struct{}

func (driver) Name() string { return "github.com/liustack/sqlite v0.6.1" }

func (driver) DSN(path string, cfg harness.Config) string {
	return harness.BaseDSN(path, cfg)
}

func (driver) Open(dsn string, maxConns int) (*sql.DB, error) {
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(maxConns)
	db.SetMaxIdleConns(maxConns)
	db.SetConnMaxLifetime(0)
	return db, nil
}

func (driver) Classify(err error) harness.ErrorClass {
	var sqliteErr *sqlite.Error
	if !errors.As(err, &sqliteErr) {
		return harness.ErrorClass{}
	}
	// liustack keeps the primary code in Code and the extended code in
	// ExtendedCode. Keel's current Classify expects the extended code, so
	// both are reported here.
	return harness.ErrorClass{
		Primary:  sqliteErr.Code(),
		Extended: sqliteErr.ExtendedCode(),
		Known:    true,
	}
}

func (driver) Stats() any {
	return sqlite.Stats()
}

func main() {
	harness.Main(driver{})
}
