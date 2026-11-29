package harnessapi

// The official/community plugin catalog (change keel-plugin-ecosystem):
// GET /v1/plugins/catalog returns the index generated from the packages that
// ship in this repository, plus the curated community list.
//
// This route is deliberately independent of the plugin manager: a deployment
// with no install surface still has an official package list to show, and the
// catalog is not tenant state. `GET /v1/plugins` remains the live inventory
// (what is installed/enabled for this tenant).

import (
	"net/http"

	"github.com/jixoai/keel/internal/plugincatalog"
	"github.com/jixoai/keel/plugins"
)

func (s *Server) pluginCatalogRoutes() {
	s.mux.HandleFunc("GET /v1/plugins/catalog", s.pluginCatalog)
}

// pluginCatalog answers the checked-in catalog. Official entries are generated
// from plugin.yaml and carry a package-tree sha256; community entries are
// listed separately, marked endorsed=false, and are never presented as
// official support.
func (s *Server) pluginCatalog(w http.ResponseWriter, _ *http.Request) {
	catalog, err := plugins.Catalog()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	// A malformed embedded document is a build defect (the CI gate exists for
	// it). Refuse it rather than serving a catalog a client would trust.
	if problems := plugincatalog.Validate(catalog, ""); len(problems) > 0 {
		writeJSON(w, http.StatusInternalServerError, map[string]any{
			"error":    "embedded plugin catalog is invalid",
			"problems": problems,
		})
		return
	}
	writeJSON(w, http.StatusOK, catalog)
}
