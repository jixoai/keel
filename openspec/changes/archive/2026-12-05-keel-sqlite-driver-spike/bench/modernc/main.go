// Command modernc runs the shared concurrent-write workload against
// modernc.org/sqlite v1.63.0. It is a separate module because modernc and
// liustack both register the "sqlite" driver name.
package main

import (
	"database/sql"
	"errors"

	"github.com/jixoai/keel-spike-bench/harness"
	sqlite "modernc.org/sqlite"
)

type driver struct{}

func (driver) Name() string { return "modernc.org/sqlite v1.63.0" }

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
	// modernc's Code returns the extended result code.
	extended := sqliteErr.Code()
	return harness.ErrorClass{
		Primary:  extended & 0xff,
		Extended: extended,
		Known:    true,
	}
}

func (driver) Stats() any {
	return map[string]any{
		"note": "modernc exposes no exported SQLite heap gauge; process RSS and Go heap cover it",
	}
}

func main() {
	harness.Main(driver{})
}
