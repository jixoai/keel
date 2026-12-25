package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/projectroot"
)

func TestProjectRootWiringSelectsBackend(t *testing.T) {
	for _, backend := range []string{"", "local", "layerfs"} {
		t.Run("backend="+backend, func(t *testing.T) {
			wiring, err := newProjectRootWiring(serveOptions{
				ProjectHome: t.TempDir(), ProjectProduct: "acme", ProjectDataBackend: backend,
			}, discardLogger())
			if err != nil {
				t.Fatalf("wiring: %v", err)
			}
			t.Cleanup(func() { wiring.Close(context.Background()) })
			want := projectroot.RootLocal
			if backend == "layerfs" {
				want = projectroot.RootLayerFS
			}
			if wiring.host.Kind() != want {
				t.Fatalf("kind = %q, want %q", wiring.host.Kind(), want)
			}
			if _, err := wiring.host.Allocate(context.Background(), "vendor.plugin"); err != nil {
				t.Fatalf("allocate: %v", err)
			}
		})
	}
	t.Run("remote", func(t *testing.T) {
		local, err := projectroot.NewLocal(projectroot.LocalOptions{
			ProjectID: "remote-server", ProjectRoot: t.TempDir(), Product: "acme",
		})
		if err != nil {
			t.Fatal(err)
		}
		handler, err := projectroot.NewRemoteHandler(local, projectroot.RemoteServerOptions{Token: "remote-token"})
		if err != nil {
			t.Fatal(err)
		}
		server := httptest.NewServer(handler)
		defer server.Close()
		wiring, err := newProjectRootWiring(serveOptions{
			ProjectHome:            t.TempDir(),
			ProjectProduct:         "acme",
			ProjectDataBackend:     "remote",
			ProjectDataRemoteURL:   server.URL,
			ProjectDataRemoteToken: "remote-token",
		}, discardLogger())
		if err != nil {
			t.Fatalf("remote wiring: %v", err)
		}
		defer wiring.Close(context.Background())
		if wiring.host.Kind() != projectroot.RootRemote {
			t.Fatalf("kind = %q", wiring.host.Kind())
		}
		if _, err := wiring.host.Allocate(context.Background(), "vendor.plugin"); err != nil {
			t.Fatalf("remote allocate: %v", err)
		}
	})
	t.Run("remote missing url", func(t *testing.T) {
		_, err := newProjectRootWiring(serveOptions{
			ProjectHome: t.TempDir(), ProjectProduct: "acme", ProjectDataBackend: "remote",
			ProjectDataRemoteToken: "token",
		}, discardLogger())
		if !errors.Is(err, projectroot.ErrConfig) {
			t.Fatalf("missing url error = %v", err)
		}
	})
	t.Run("remote missing token", func(t *testing.T) {
		_, err := newProjectRootWiring(serveOptions{
			ProjectHome: t.TempDir(), ProjectProduct: "acme", ProjectDataBackend: "remote",
			ProjectDataRemoteURL: "https://example.test",
		}, discardLogger())
		if !errors.Is(err, projectroot.ErrConfig) {
			t.Fatalf("missing token error = %v", err)
		}
	})
	t.Run("unknown backend", func(t *testing.T) {
		_, err := newProjectRootWiring(serveOptions{
			ProjectHome: t.TempDir(), ProjectProduct: "acme", ProjectDataBackend: "s3",
		}, discardLogger())
		if !errors.Is(err, projectroot.ErrConfig) {
			t.Fatalf("unknown backend error = %v", err)
		}
	})
}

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
	post := func(marker, token, path string) int {
		body, _ := json.Marshal(map[string]string{"marker": marker, "token": token, "path": path})
		response, err := http.Post(sidecar.URL, "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatalf("guard post: %v", err)
		}
		defer response.Body.Close()
		return response.StatusCode
	}
	if status := post(sidecar.Marker, sidecar.Token, "data/report.json"); status != http.StatusOK {
		t.Fatalf("valid resolve status = %d", status)
	}
	if status := post(sidecar.Marker, sidecar.Token, "../vendor.other/data/x"); status != http.StatusBadRequest {
		t.Fatalf("traversal resolve status = %d", status)
	}
	if status := post(sidecar.Marker, "forged-token", "data/report.json"); status != http.StatusForbidden {
		t.Fatalf("forged token status = %d", status)
	}
	if status := post("forged-marker", sidecar.Token, "data/report.json"); status != http.StatusForbidden {
		t.Fatalf("forged marker status = %d", status)
	}
	if !strings.Contains(sidecar.Path, filepath.Join("acme", "plugins", "vendor.plugin")) {
		t.Fatalf("sidecar path escaped the product namespace: %q", sidecar.Path)
	}
}
