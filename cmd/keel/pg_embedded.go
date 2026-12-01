//go:build keel_pg_embedded

package main

import (
	"embed"
	"io"
	"io/fs"
)

// pgassets is deliberately a separate embedded directory: the default `assets`
// tree (web archive, icon, README) is embedded by every variant, while only
// the self-contained full build may carry the ~68 MiB compressed runtime.
// Keeping it out of `assets` means a stray pg.txz can never be embedded by a
// thin or lite build.
//
//go:embed pgassets
var embeddedPGFiles embed.FS

func hasEmbeddedPG() bool {
	info, err := fs.Stat(embeddedPGFiles, embeddedPGRoot)
	return err == nil && !info.IsDir() && info.Size() > 0
}

func embeddedPGSize() int64 {
	info, err := fs.Stat(embeddedPGFiles, embeddedPGRoot)
	if err != nil {
		return 0
	}
	return info.Size()
}

func openEmbeddedPG() (io.ReadCloser, error) {
	return embeddedPGFiles.Open(embeddedPGRoot)
}
