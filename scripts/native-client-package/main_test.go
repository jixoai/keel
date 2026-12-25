package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const capsGranting = `{"application":true,"process":{"env":["KEEL_AGENT_URL","KEEL_DESKTOP_EXIT_TOKEN"]}}`

// peImage builds a minimal image debug/pe accepts: a DOS header, a PE
// signature at 0x3c, one COFF header and an optional header whose size
// matches its magic (PE32+ = 112 bytes without data directories, PE32 = 96).
func peImage(machine uint16, magic uint16) []byte {
	optionalSize := 112 // PE32+ minimum
	if magic == 0x10b {
		optionalSize = 96 // PE32 minimum
	}
	data := make([]byte, 96+4+20+optionalSize)
	copy(data[0:], "MZ")
	binary.LittleEndian.PutUint32(data[0x3c:], 96)
	copy(data[96:], "PE\x00\x00")
	binary.LittleEndian.PutUint16(data[100:], machine)
	binary.LittleEndian.PutUint16(data[100+16:], uint16(optionalSize))
	binary.LittleEndian.PutUint16(data[120:], magic)
	return data
}

func TestParseRustcHost(t *testing.T) {
	out := "rustc 1.100.1 (abc123 2026-01-01)\nbinary: rustc\nhost: x86_64-pc-windows-msvc\nrelease: 1.100.1\n"
	host, err := parseRustcHost(out)
	if err != nil {
		t.Fatalf("parse host: %v", err)
	}
	if host != "x86_64-pc-windows-msvc" {
		t.Fatalf("host = %q", host)
	}
	if _, err := parseRustcHost("rustc 1.100.1\n"); err == nil || !strings.Contains(err.Error(), "no host:") {
		t.Fatalf("missing host line: %v", err)
	}
}

func TestParseNshVersion(t *testing.T) {
	version, err := parseNshVersion("nsh 0.9.0\n")
	if err != nil {
		t.Fatalf("parse nsh version: %v", err)
	}
	if version != "0.9.0" {
		t.Fatalf("version = %q", version)
	}
	if _, err := parseNshVersion("nsh\n"); err == nil || !strings.Contains(err.Error(), "unexpected output") {
		t.Fatalf("short nsh output: %v", err)
	}
}

func TestHasToolchain(t *testing.T) {
	list := "stable-x86_64-pc-windows-msvc (default)\n1.100.1-x86_64-pc-windows-msvc\n"
	if !hasToolchain(list, "1.100.1-x86_64-pc-windows-msvc") {
		t.Fatal("installed toolchain not matched")
	}
	if hasToolchain(list, "1.100.1-aarch64-apple-darwin") {
		t.Fatal("missing toolchain matched")
	}
}

func TestVerifyRunnerAcceptsPE32PlusAMD64(t *testing.T) {
	if err := verifyRunner(peImage(imageFileMachineAMD64, pe32PlusMagic)); err != nil {
		t.Fatalf("valid PE32+ x86-64 rejected: %v", err)
	}
}

func TestVerifyRunnerRefusesBadImages(t *testing.T) {
	arm64 := peImage(0xaa64, pe32PlusMagic)
	if err := verifyRunner(arm64); err == nil || !strings.Contains(err.Error(), "not x86-64") {
		t.Fatalf("arm64 image: %v", err)
	}
	pe32 := peImage(imageFileMachineAMD64, 0x10b)
	if err := verifyRunner(pe32); err == nil || !strings.Contains(err.Error(), "not PE32+") {
		t.Fatalf("PE32 image: %v", err)
	}
	if err := verifyRunner([]byte("not a PE at all")); err == nil || !strings.Contains(err.Error(), "not a PE image") {
		t.Fatalf("non-PE: %v", err)
	}
	noPE := peImage(imageFileMachineAMD64, pe32PlusMagic)
	noPE[96] = 'X'
	if err := verifyRunner(noPE); err == nil || !strings.Contains(err.Error(), "not a PE image") {
		t.Fatalf("bad PE signature: %v", err)
	}
}

func TestVerifyCapabilities(t *testing.T) {
	if err := verifyCapabilities([]byte(capsGranting)); err != nil {
		t.Fatalf("granting capabilities rejected: %v", err)
	}
	cases := []struct {
		name, body, want string
	}{
		{"absent", "", "no nsh/capabilities.json"},
		{"not json", "{", "not valid JSON"},
		{"no application", `{"application":false,"process":{"env":["KEEL_DESKTOP_EXIT_TOKEN"]}}`, "application capability"},
		{"no exit token", `{"application":true,"process":{"env":["KEEL_AGENT_URL"]}}`, "KEEL_DESKTOP_EXIT_TOKEN"},
	}
	for _, c := range cases {
		err := verifyCapabilities([]byte(c.body))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.name, err, c.want)
		}
	}
}

// writeApp lays out the NSH Windows app directory (Keel.exe, nsh/bundle.nshc,
// nsh/capabilities.json, nsh/assets/tray-star.svg).
func writeApp(t *testing.T, caps string) string {
	t.Helper()
	app := t.TempDir()
	if err := writeAppAt(t, app, caps); err != nil {
		t.Fatal(err)
	}
	return app
}

// writeAppAt writes the same layout below an existing directory, so the
// packaging driver test can place it where `nsh package` would.
func writeAppAt(t *testing.T, app, caps string) error {
	t.Helper()
	files := map[string][]byte{
		"Keel.exe":                 peImage(imageFileMachineAMD64, pe32PlusMagic),
		"nsh/bundle.nshc":          []byte("bytecode"),
		"nsh/capabilities.json":    []byte(caps),
		"nsh/app.json":             []byte(`{"name":"Keel","version":"0.17.0"}`),
		"nsh/assets/tray-star.svg": []byte("<svg/>"),
		"nsh/assets/assets/app.js": []byte("console.log(1)"),
	}
	for name, body := range files {
		path := filepath.Join(app, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, body, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func writeZip(t *testing.T, files map[string][]byte) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "client.zip")
	if err := os.WriteFile(archive, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return archive
}

func TestArchiveAndVerifyRoundTrip(t *testing.T) {
	app := writeApp(t, capsGranting)
	archivePath := filepath.Join(t.TempDir(), "client-windows-amd64.zip")
	if err := archive(app, archivePath); err != nil {
		t.Fatalf("archive: %v", err)
	}
	if err := verify(archivePath, ""); err != nil {
		t.Fatalf("verify a freshly packed archive: %v", err)
	}

	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	names := make(map[string]bool, len(zr.File))
	for _, f := range zr.File {
		names[f.Name] = true
	}
	// Flat, forward-slash, no directory entries, no wrapping Keel/ folder.
	for _, want := range []string{"Keel.exe", "nsh/bundle.nshc", "nsh/capabilities.json", "nsh/assets/tray-star.svg"} {
		if !names[want] {
			t.Errorf("archive is missing %q; entries: %v", want, names)
		}
	}
	for name := range names {
		if strings.HasSuffix(name, "/") {
			t.Errorf("directory entry %q is not needed", name)
		}
		if strings.HasPrefix(name, "Keel/") {
			t.Errorf("archive wraps entries in Keel/: %q", name)
		}
	}
}

func TestArchiveRefusesMissingRunnerAndBundle(t *testing.T) {
	app := writeApp(t, capsGranting)
	if err := os.Remove(filepath.Join(app, "Keel.exe")); err != nil {
		t.Fatal(err)
	}
	if err := archive(app, filepath.Join(t.TempDir(), "out.zip")); err == nil || !strings.Contains(err.Error(), "no Keel.exe") {
		t.Fatalf("missing runner: %v", err)
	}
	bundleApp := writeApp(t, capsGranting)
	if err := os.Remove(filepath.Join(bundleApp, "nsh", "bundle.nshc")); err != nil {
		t.Fatal(err)
	}
	if err := archive(bundleApp, filepath.Join(t.TempDir(), "out.zip")); err == nil || !strings.Contains(err.Error(), "no nsh bundle") {
		t.Fatalf("missing bundle: %v", err)
	}
}

// Negative control required by issue #245: a ZIP without Keel.exe must fail
// verification, not merely fail to pack.
func TestVerifyRefusesArchiveMissingKeelExe(t *testing.T) {
	archive := writeZip(t, map[string][]byte{
		"nsh/bundle.nshc":          []byte("bytecode"),
		"nsh/capabilities.json":    []byte(capsGranting),
		"nsh/assets/tray-star.svg": []byte("<svg/>"),
	})
	if err := verify(archive, ""); err == nil || !strings.Contains(err.Error(), "no top-level Keel.exe") {
		t.Fatalf("missing Keel.exe: %v", err)
	} else {
		t.Logf("negative control (missing Keel.exe): %v", err)
	}
}

// Negative control required by issue #245: a non-PE32+ Keel.exe must fail.
func TestVerifyRefusesNonPE32PlusRunner(t *testing.T) {
	archive := writeZip(t, map[string][]byte{
		"Keel.exe":                 peImage(imageFileMachineAMD64, 0x10b), // PE32, not PE32+
		"nsh/bundle.nshc":          []byte("bytecode"),
		"nsh/capabilities.json":    []byte(capsGranting),
		"nsh/assets/tray-star.svg": []byte("<svg/>"),
	})
	if err := verify(archive, ""); err == nil || !strings.Contains(err.Error(), "not PE32+") {
		t.Fatalf("PE32 runner: %v", err)
	} else {
		t.Logf("negative control (PE32): %v", err)
	}

	text := writeZip(t, map[string][]byte{
		"Keel.exe":                 []byte("this is not a Windows executable"),
		"nsh/bundle.nshc":          []byte("bytecode"),
		"nsh/capabilities.json":    []byte(capsGranting),
		"nsh/assets/tray-star.svg": []byte("<svg/>"),
	})
	if err := verify(text, ""); err == nil || !strings.Contains(err.Error(), "not a PE image") {
		t.Fatalf("non-PE runner: %v", err)
	} else {
		t.Logf("negative control (non-PE): %v", err)
	}
}

// Negative control required by issue #245: application=false must fail.
func TestVerifyRefusesApplicationFalse(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "out.zip")
	if err := archive(writeApp(t, `{"application":false,"process":{"env":["KEEL_DESKTOP_EXIT_TOKEN"]}}`), archivePath); err != nil {
		t.Fatal(err)
	}
	if err := verify(archivePath, ""); err == nil || !strings.Contains(err.Error(), "application capability") {
		t.Fatalf("application=false: %v", err)
	} else {
		t.Logf("negative control (application=false): %v", err)
	}
}

func TestVerifyRefusesMissingBundleAndExitToken(t *testing.T) {
	noBundle := writeZip(t, map[string][]byte{
		"Keel.exe":                 peImage(imageFileMachineAMD64, pe32PlusMagic),
		"nsh/capabilities.json":    []byte(capsGranting),
		"nsh/assets/tray-star.svg": []byte("<svg/>"),
	})
	if err := verify(noBundle, ""); err == nil || !strings.Contains(err.Error(), "no nsh/bundle.nshc") {
		t.Fatalf("missing bundle: %v", err)
	}

	noToken := filepath.Join(t.TempDir(), "out.zip")
	if err := archive(writeApp(t, `{"application":true,"process":{"env":[]}}`), noToken); err != nil {
		t.Fatal(err)
	}
	if err := verify(noToken, ""); err == nil || !strings.Contains(err.Error(), "KEEL_DESKTOP_EXIT_TOKEN") {
		t.Fatalf("missing exit token: %v", err)
	}
}

func TestVerifyAppVersion(t *testing.T) {
	if err := verifyAppVersion([]byte(`{"name":"Keel","version":"0.17.0"}`), "0.17.0"); err != nil {
		t.Fatalf("matching version rejected: %v", err)
	}
	if err := verifyAppVersion([]byte(`{"version":"0.16.0"}`), "0.17.0"); err == nil || !strings.Contains(err.Error(), "!= tag") {
		t.Fatalf("drifted version: %v", err)
	}
	if err := verifyAppVersion(nil, "0.17.0"); err == nil || !strings.Contains(err.Error(), "no nsh/app.json") {
		t.Fatalf("missing app.json: %v", err)
	}
}

func TestVerifyWithExpectedVersion(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "out.zip")
	if err := archive(writeApp(t, capsGranting), archivePath); err != nil {
		t.Fatal(err)
	}
	if err := verify(archivePath, "0.17.0"); err != nil {
		t.Fatalf("tagged archive rejected: %v", err)
	}
	if err := verify(archivePath, "0.18.0"); err == nil || !strings.Contains(err.Error(), "!= tag") {
		t.Fatalf("wrong tag accepted: %v", err)
	}
}
