// Package plugins carries the checked-in plugin catalog.
//
// `catalog.json` is generated from `plugins/<id>/plugin.yaml` by
// `keel plugin catalog --write` and verified by `keel plugin catalog --check`
// (CI runs the same check). It is embedded here so `keel plugin list` and
// GET /v1/plugins/catalog answer without a repository checkout.
//
// The community array is curated and is not regenerated; see
// docs/COMMUNITY-PLUGINS.md.
package plugins

import (
	_ "embed"
	"fmt"

	"github.com/jixoai/keel/internal/plugincatalog"
)

// CatalogFileName is the catalog document beside the official package
// directories.
const CatalogFileName = "catalog.json"

//go:embed catalog.json
var catalogJSON []byte

// CatalogJSON returns a copy of the embedded catalog document.
func CatalogJSON() []byte { return append([]byte(nil), catalogJSON...) }

// Catalog parses the embedded document. The catalog is gated in CI, so a parse
// failure is a build defect rather than an operator condition; callers still
// receive the error instead of a panic.
func Catalog() (plugincatalog.Catalog, error) {
	catalog, err := plugincatalog.Parse(catalogJSON)
	if err != nil {
		return plugincatalog.Catalog{}, fmt.Errorf("embedded plugin catalog: %w", err)
	}
	return catalog, nil
}
