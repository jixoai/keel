//go:build !keel_pg_embedded

package main

import (
	"io"
	"io/fs"
)

func hasEmbeddedPG() bool { return false }

func embeddedPGSize() int64 { return 0 }

func openEmbeddedPG() (io.ReadCloser, error) { return nil, fs.ErrNotExist }
