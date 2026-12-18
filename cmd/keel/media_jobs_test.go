package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMediaJobsRootPrefersHomeThenCache(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	root, ephemeral := mediaJobsRoot(serveOptions{})
	if ephemeral || root != filepath.Join(home, "media-jobs") {
		t.Fatalf("KEEL_HOME root = %q ephemeral=%v", root, ephemeral)
	}

	t.Setenv("KEEL_HOME", "")
	cas := t.TempDir()
	root, ephemeral = mediaJobsRoot(serveOptions{CASDir: cas})
	if ephemeral || root != filepath.Join(cas, "media-jobs") {
		t.Fatalf("CAS root = %q ephemeral=%v", root, ephemeral)
	}

	cacheHome := t.TempDir()
	t.Setenv("HOME", cacheHome)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(cacheHome, "cache"))
	t.Setenv("LOCALAPPDATA", filepath.Join(cacheHome, "local"))
	root, ephemeral = mediaJobsRoot(serveOptions{})
	if ephemeral {
		t.Fatalf("cache fallback reported ephemeral: %q", root)
	}
	if strings.HasPrefix(root, filepath.Join(os.TempDir(), "keel-media-jobs-")) {
		t.Fatalf("cache fallback used the per-user temp root: %q", root)
	}
	if !strings.HasSuffix(root, filepath.Join("keel", "media-jobs")) {
		t.Fatalf("cache fallback root = %q", root)
	}
}
