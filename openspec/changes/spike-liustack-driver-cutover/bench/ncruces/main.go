// Command ncruces runs the shared workloads against
// github.com/ncruces/go-sqlite3 v0.38.2 (WASM, cgo-free). It registers the
// "sqlite3" driver name, so it can coexist with modernc in one module graph.
package main

import (
	"database/sql"
	"errors"

	sqlite3 "github.com/ncruces/go-sqlite3"
	"github.com/jixoai/keel-spike-bench/harness"
	_ "github.com/ncruces/go-sqlite3/driver"
)

type driver struct{}

func (driver) Name() string { return "github.com/ncruces/go-sqlite3 v0.38.2" }

func (driver) DSN(path string, cfg harness.Config) string {
	return harness.BaseDSN(path, cfg)
}

func (driver) Open(dsn string, maxConns int) (*sql.DB, error) {
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(maxConns)
	db.SetMaxIdleConns(maxConns)
	db.SetConnMaxLifetime(0)
	return db, nil
}

func (driver) Classify(err error) harness.ErrorClass {
	var se *sqlite3.Error
	if !errors.As(err, &se) {
		return harness.ErrorClass{}
	}
	return harness.ErrorClass{Primary: int(se.Code()), Extended: int(se.ExtendedCode()), Known: true}
}

func (driver) Stats() any { return nil }

func main() {
	harness.Main(driver{})
}
