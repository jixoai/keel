package main

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestExtractTarRejectsTraversal(t *testing.T) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	if err := tw.WriteHeader(&tar.Header{Name: "../escape", Mode: 0o644, Size: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	err := extractTar(bytes.NewReader(buf.Bytes()), dst)
	if err == nil || !strings.Contains(err.Error(), "unsafe path") {
		t.Fatalf("extractTar error = %v; want an unsafe-path refusal", err)
	}
	if _, statErr := os.Stat(filepath.Join(dst, "..", "escape")); statErr == nil {
		t.Fatal("extractTar wrote outside the destination")
	}
}

func TestInfoPlistDeclaresSchemeAndLauncher(t *testing.T) {
	plist := infoPlist()
	for _, want := range []string{"<string>Keel</string>", "<string>keel</string>", "CFBundleURLSchemes"} {
		if !strings.Contains(plist, want) {
			t.Fatalf("Info.plist is missing %q", want)
		}
	}
}

func TestLocalTenantPersists(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	first, err := localTenant()
	if err != nil {
		t.Fatal(err)
	}
	second, err := localTenant()
	if err != nil {
		t.Fatal(err)
	}
	if first != second || len(first) != 36 {
		t.Fatalf("tenant = %q then %q; want one stable UUID", first, second)
	}
	if info, err := os.Stat(filepath.Join(home, "tenant")); err != nil {
		t.Fatal(err)
	} else if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("tenant file is accessible to group/other: %v", info.Mode())
	}
}

func TestExtractTarRejectsUnsafeLinkTargets(t *testing.T) {
	for name, header := range map[string]tar.Header{
		"absolute symlink":  {Name: "web/link", Linkname: "/etc/passwd", Typeflag: tar.TypeSymlink},
		"parent symlink":    {Name: "web/link", Linkname: "../../escape", Typeflag: tar.TypeSymlink},
		"absolute hardlink": {Name: "web/link", Linkname: "/etc/passwd", Typeflag: tar.TypeLink},
	} {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			tw := tar.NewWriter(&buf)
			if err := tw.WriteHeader(&header); err != nil {
				t.Fatal(err)
			}
			if err := tw.Close(); err != nil {
				t.Fatal(err)
			}
			if err := extractTar(bytes.NewReader(buf.Bytes()), t.TempDir()); err == nil {
				t.Fatal("unsafe link target was accepted")
			}
		})
	}
}

// TestSingleAssetNaming pins the single-binary release surface: one `keel`
// asset name and one executable name inside the archive.
func TestSingleAssetNaming(t *testing.T) {
	if assetStem != "keel" {
		t.Fatalf("assetStem = %q; want keel", assetStem)
	}
	if got := binaryName(); got != "keel" && got != "keel.exe" {
		t.Fatalf("binaryName() = %q", got)
	}
}

// TestHasInstallableAssetsRequiresEmbeddedWeb pins the installer gate: the
// embedded web client is the only requirement, not a PostgreSQL runtime.
func TestHasInstallableAssetsRequiresEmbeddedWeb(t *testing.T) {
	swapBundledAssets(t, map[string][]byte{embeddedReadme: []byte("source build\n")})
	if hasInstallableAssets() {
		t.Fatal("a source build was reported installable")
	}
	swapBundledAssets(t, map[string][]byte{
		embeddedWebArchive: tarGzFixture(t, map[string]string{"index.html": "<html>keel</html>"}),
	})
	if !hasInstallableAssets() {
		t.Fatal("an embedded web client was not installable without PostgreSQL")
	}
}
