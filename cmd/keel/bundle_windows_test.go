//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRuntimeRootUsesASCIIFallbackForNonASCIIHome(t *testing.T) {
	base := t.TempDir()
	cache := filepath.Join(base, "cache")
	if err := os.MkdirAll(cache, 0o700); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(base, "中文 home")
	t.Setenv("KEEL_HOME", home)
	t.Setenv("LOCALAPPDATA", cache)

	got := runtimeRoot()
	want := filepath.Join(cache, "Keel", "runtime", version)
	if got != want {
		t.Fatalf("runtimeRoot() = %q; want ASCII fallback %q", got, want)
	}
	if !isASCII(got) {
		t.Fatalf("runtimeRoot() returned a non-ASCII path %q", got)
	}

	asciiHome := filepath.Join(base, "ascii-home")
	t.Setenv("KEEL_HOME", asciiHome)
	if got, want := runtimeRoot(), filepath.Join(asciiHome, "runtime", version); got != want {
		t.Fatalf("ASCII home runtimeRoot() = %q; want %q", got, want)
	}
}

func TestIsASCII(t *testing.T) {
	if !isASCII(`C:\keel\runtime\0.6.2`) {
		t.Fatal("ASCII path reported non-ASCII")
	}
	if isASCII(`C:\中文\keel`) {
		t.Fatal("Chinese path reported ASCII")
	}
}
