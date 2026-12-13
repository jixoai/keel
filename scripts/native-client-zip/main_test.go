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

// peImage builds the smallest byte sequence verifyRunner accepts: MZ, a PE
// header at 0x3c, machine AMD64, PE32+ optional-header magic.
func peImage(machine uint16, magic uint16) []byte {
	data := make([]byte, 256)
	copy(data[0:], "MZ")
	binary.LittleEndian.PutUint32(data[0x3c:], 0x80)
	copy(data[0x80:], "PE\x00\x00")
	binary.LittleEndian.PutUint16(data[0x80+4:], machine)
	binary.LittleEndian.PutUint16(data[0x80+optionalHeaderPE32PlusOffset:], magic)
	return data
}

const capsGranting = `{"application":true,"process":{"env":["KEEL_AGENT_URL","KEEL_DESKTOP_EXIT_TOKEN"]}}`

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
	if err := verifyRunner([]byte("ELF")); err == nil || !strings.Contains(err.Error(), "not an MZ executable") {
		t.Fatalf("non-PE: %v", err)
	}
	noPE := peImage(imageFileMachineAMD64, pe32PlusMagic)
	noPE[0x80] = 'X'
	if err := verifyRunner(noPE); err == nil || !strings.Contains(err.Error(), "no PE header") {
		t.Fatalf("PE signature at 0x80: %v", err)
	}
}

func TestVerifyCapabilities(t *testing.T) {
	if err := verifyCapabilities([]byte(capsGranting)); err != nil {
		t.Fatalf("granting capabilities rejected: %v", err)
	}
	var missing struct{ body string }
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
	_ = missing
}

// writeApp lays out the NSH Windows app directory (Keel.exe, nsh/bundle.nshc,
// nsh/capabilities.json, nsh/assets/tray-star.svg).
func writeApp(t *testing.T, caps string) string {
	t.Helper()
	app := t.TempDir()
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
			t.Fatal(err)
		}
		if err := os.WriteFile(path, body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return app
}

func TestPackAndVerifyRoundTrip(t *testing.T) {
	app := writeApp(t, capsGranting)
	archive := filepath.Join(t.TempDir(), "client-windows-amd64.zip")
	if err := pack(app, archive); err != nil {
		t.Fatalf("pack: %v", err)
	}
	if err := verify(archive, ""); err != nil {
		t.Fatalf("verify a freshly packed archive: %v", err)
	}

	zr, err := zip.OpenReader(archive)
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

func TestPackRefusesMissingRunnerAndBundle(t *testing.T) {
	app := writeApp(t, capsGranting)
	if err := os.Remove(filepath.Join(app, "Keel.exe")); err != nil {
		t.Fatal(err)
	}
	if err := pack(app, filepath.Join(t.TempDir(), "out.zip")); err == nil || !strings.Contains(err.Error(), "no Keel.exe") {
		t.Fatalf("missing runner: %v", err)
	}
	bundleApp := writeApp(t, capsGranting)
	if err := os.Remove(filepath.Join(bundleApp, "nsh", "bundle.nshc")); err != nil {
		t.Fatal(err)
	}
	if err := pack(bundleApp, filepath.Join(t.TempDir(), "out.zip")); err == nil || !strings.Contains(err.Error(), "no nsh bundle") {
		t.Fatalf("missing bundle: %v", err)
	}
}

func TestVerifyRefusesIncompleteArchives(t *testing.T) {
	app := writeApp(t, capsGranting)
	archive := filepath.Join(t.TempDir(), "out.zip")
	if err := pack(app, archive); err != nil {
		t.Fatal(err)
	}

	// Rewrite the capabilities file without the exit token grant.
	broken := filepath.Join(t.TempDir(), "broken.zip")
	if err := pack(writeApp(t, `{"application":true,"process":{"env":[]}}`), broken); err != nil {
		t.Fatal(err)
	}
	if err := verify(broken, ""); err == nil || !strings.Contains(err.Error(), "KEEL_DESKTOP_EXIT_TOKEN") {
		t.Fatalf("missing exit token: %v", err)
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.CreateHeader(&zip.FileHeader{Name: "Keel.exe"})
	_, _ = w.Write(peImage(imageFileMachineAMD64, pe32PlusMagic))
	_ = zw.Close()
	noBundle := filepath.Join(t.TempDir(), "nobundle.zip")
	if err := os.WriteFile(noBundle, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := verify(noBundle, ""); err == nil || !strings.Contains(err.Error(), "no nsh/bundle.nshc") {
		t.Fatalf("missing bundle: %v", err)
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
	archive := filepath.Join(t.TempDir(), "out.zip")
	if err := pack(writeApp(t, capsGranting), archive); err != nil {
		t.Fatal(err)
	}
	if err := verify(archive, "0.17.0"); err != nil {
		t.Fatalf("tagged archive rejected: %v", err)
	}
	if err := verify(archive, "0.18.0"); err == nil || !strings.Contains(err.Error(), "!= tag") {
		t.Fatalf("wrong tag accepted: %v", err)
	}
}
