package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectRootWiringAllocatesAndGuardsSidecarPaths(t *testing.T) {
	projectHome := t.TempDir()
	wiring, err := newProjectRootWiring(serveOptions{ProjectHome: projectHome, ProjectProduct: "acme"}, discardLogger())
	if err != nil {
		t.Fatalf("wiring: %v", err)
	}
	if wiring == nil {
		t.Fatal("a project with [project] product must expose file roots")
	}
	t.Cleanup(func() { wiring.Close(context.Background()) })
	ctx := context.Background()
	if _, err := wiring.host.Allocate(ctx, "vendor.plugin"); err != nil {
		t.Fatalf("allocate: %v", err)
	}
	sidecar, err := wiring.host.Sidecar(ctx, "vendor.plugin")
	if err != nil {
		t.Fatalf("sidecar: %v", err)
	}
	want := filepath.Join(projectHome, ".keel", "products", "acme", "plugins", "vendor.plugin")
	if sidecar.Path != want {
		t.Fatalf("path = %q, want %q", sidecar.Path, want)
	}
	if sidecar.URL == "" || sidecar.Marker == "" {
		t.Fatalf("sidecar = %+v", sidecar)
	}
	post := func(marker, path string) int {
		body, _ := json.Marshal(map[string]string{"marker": marker, "path": path})
		response, err := http.Post(sidecar.URL, "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatalf("guard post: %v", err)
		}
		defer response.Body.Close()
		return response.StatusCode
	}
	if status := post(sidecar.Marker, "data/report.json"); status != http.StatusOK {
		t.Fatalf("valid resolve status = %d", status)
	}
	if status := post(sidecar.Marker, "../vendor.other/data/x"); status != http.StatusBadRequest {
		t.Fatalf("traversal resolve status = %d", status)
	}
	if status := post("forged-marker", "data/report.json"); status != http.StatusForbidden {
		t.Fatalf("forged marker status = %d", status)
	}
	if !strings.Contains(sidecar.Path, filepath.Join("acme", "plugins", "vendor.plugin")) {
		t.Fatalf("sidecar path escaped the product namespace: %q", sidecar.Path)
	}
}
