package harnessapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

// TestPluginCatalogRoute pins the read-only catalog surface: it answers without
// a plugin manager (the catalog is distribution data, not tenant inventory),
// lists the official packages that ship in this repository, marks the deferred
// package, and keeps the community list separate with endorsed=false.
func TestPluginCatalogRoute(t *testing.T) {
	server := httptest.NewServer(New(Config{Access: permitAllAccess(), Logger: testLogger()}))
	defer server.Close()

	var body struct {
		Schema   string `json:"schema"`
		Official []struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			Version     string `json:"version"`
			Status      string `json:"status"`
			Support     string `json:"support"`
			Permissions struct {
				FS    []string `json:"fs"`
				Net   []string `json:"net"`
				Tools []string `json:"tools"`
			} `json:"permissions"`
			Integrity struct {
				Algorithm string `json:"algorithm"`
				Digest    string `json:"digest"`
				Scope     string `json:"scope"`
			} `json:"integrity"`
			Source struct {
				Kind string `json:"kind"`
				Path string `json:"path"`
			} `json:"source"`
			Capabilities struct {
				Tools []string `json:"tools"`
			} `json:"capabilities"`
		} `json:"official"`
		Community []struct {
			ID       string `json:"id"`
			Support  string `json:"support"`
			Endorsed bool   `json:"endorsed"`
		} `json:"community"`
	}
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/plugins/catalog", uuid.New(), nil, &body); code != http.StatusOK {
		t.Fatalf("catalog: %d", code)
	}
	if body.Schema != "keel.plugin-catalog/1" {
		t.Fatalf("schema = %q", body.Schema)
	}
	if len(body.Official) == 0 {
		t.Fatal("the official catalog is empty")
	}
	byID := map[string]int{}
	for index, entry := range body.Official {
		byID[entry.ID] = index
		switch {
		case entry.Name == "":
			t.Errorf("%s has no name", entry.ID)
		case entry.Version == "":
			t.Errorf("%s has no version", entry.ID)
		case entry.Support != "official":
			t.Errorf("%s support = %q", entry.ID, entry.Support)
		case entry.Source.Kind != "official-repository":
			t.Errorf("%s source kind = %q", entry.ID, entry.Source.Kind)
		case entry.Source.Path == "":
			t.Errorf("%s has no source path", entry.ID)
		case entry.Integrity.Algorithm != "sha256" || len(entry.Integrity.Digest) != 64 || entry.Integrity.Scope != "package-tree":
			t.Errorf("%s integrity = %+v", entry.ID, entry.Integrity)
		}
		if len(entry.Capabilities.Tools) == 0 && entry.ID != "keel.oar" {
			t.Errorf("%s declares no tools", entry.ID)
		}
	}
	webSearch := body.Official[byID["keel.web-search"]]
	if webSearch.Status != "available" || len(webSearch.Capabilities.Tools) != 1 || webSearch.Capabilities.Tools[0] != "keel_web-search_search" {
		t.Fatalf("keel.web-search = %+v", webSearch)
	}
	if len(webSearch.Permissions.Net) == 0 {
		t.Fatal("keel.web-search lost its net permissions")
	}
	oar := body.Official[byID["keel.oar"]]
	if oar.Status != "deferred" {
		t.Fatalf("keel.oar status = %q, want deferred", oar.Status)
	}
	for _, entry := range body.Community {
		if entry.Support != "community" || entry.Endorsed {
			t.Fatalf("community entry %s = %+v, want support=community endorsed=false", entry.ID, entry)
		}
	}
}
