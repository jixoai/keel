// Command native-client-zip packs and verifies the NSH Windows native client
// archive the release embeds as `cmd/keel/assets/client.zip` (issue #212).
//
// The release used to run this on a macOS runner with POSIX `zip`, `unzip`,
// `file` and `grep`. The Windows client now builds in its own `native-windows`
// job, which runs on a Windows runner (repository variable `WIN_POOL`, hosted
// `windows-latest` when unset): `file`, `unzip -Z1` and grep are not
// guaranteed there, and a fleet self-hosted Windows pool may have no usable
// `bash` (it can resolve to the WSL stub) and a restricted PowerShell
// execution policy. This tool is pure Go, so the pack and the verification are
// byte-identical on every runner and can be exercised by unit tests locally.
//
// Usage:
//
//	go run ./scripts/native-client-zip pack <app-dir> <zip-path>
//	go run ./scripts/native-client-zip verify <zip-path> [expected-version]
//
// `pack` writes the contents of the NSH app directory flat, so extraction
// yields `client/Keel.exe` and `client/nsh/...` with no wrapping folder.
// `verify` fails unless the archive has a top-level `Keel.exe` that is a PE32+
// x86-64 image, `nsh/bundle.nshc`, the tray icon, and a `nsh/capabilities.json`
// granting the application capability and `KEEL_DESKTOP_EXIT_TOKEN` (a missing
// grant makes the tray a no-op or leaves quit unable to stop the host, issue
// #75). When `expected-version` is given, `nsh/app.json`'s `version` must equal
// it, so a tag can never ship a Windows client built from another revision.
package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Windows PE constants needed by verifyRunner.
const (
	pe32PlusMagic                = 0x20b
	imageFileMachineAMD64        = 0x8664
	optionalHeaderPE32PlusOffset = 24 // after the 4-byte signature and 20-byte COFF header
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: native-client-zip pack <app-dir> <zip-path> | verify <zip-path>")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "pack":
		if len(os.Args) != 4 {
			err = fmt.Errorf("pack needs <app-dir> <zip-path>")
		} else {
			err = pack(os.Args[2], os.Args[3])
		}
	case "verify":
		if len(os.Args) != 3 && len(os.Args) != 4 {
			err = fmt.Errorf("verify needs <zip-path> [expected-version]")
		} else {
			expected := ""
			if len(os.Args) == 4 {
				expected = os.Args[3]
			}
			err = verify(os.Args[2], expected)
		}
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "native-client-zip: %v\n", err)
		os.Exit(1)
	}
}

// pack writes every entry below appDir into a ZIP at archivePath with entry
// names relative to appDir and forward slashes (the extractor refuses
// backslashes and drive prefixes).
func pack(appDir, archivePath string) error {
	runner := filepath.Join(appDir, "Keel.exe")
	if info, err := os.Stat(runner); err != nil || info.IsDir() {
		return fmt.Errorf("no Keel.exe runner at %s", runner)
	}
	bundle := filepath.Join(appDir, "nsh", "bundle.nshc")
	if info, err := os.Stat(bundle); err != nil || info.IsDir() {
		return fmt.Errorf("no nsh bundle beside %s", runner)
	}

	var entries []string
	err := filepath.WalkDir(appDir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == appDir {
			return nil
		}
		entries = append(entries, path)
		return nil
	})
	if err != nil {
		return err
	}
	sort.Strings(entries) // deterministic archive: stable bytes and hashes

	if dir := filepath.Dir(archivePath); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	_ = os.Remove(archivePath)
	out, err := os.Create(archivePath)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(out)
	for _, path := range entries {
		info, err := os.Lstat(path)
		if err != nil {
			_ = zw.Close()
			_ = out.Close()
			return err
		}
		rel, err := filepath.Rel(appDir, path)
		if err != nil {
			_ = zw.Close()
			_ = out.Close()
			return err
		}
		name := filepath.ToSlash(rel)
		if info.IsDir() {
			// Directories are implied by the file entries; no dir entries keeps
			// the archive's entry set exactly the payload files.
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			_ = zw.Close()
			_ = out.Close()
			return fmt.Errorf("refusing to pack symlink %s", rel)
		}
		hdr := &zip.FileHeader{Name: name, Method: zip.Deflate}
		hdr.SetMode(info.Mode())
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			_ = zw.Close()
			_ = out.Close()
			return err
		}
		src, err := os.Open(path)
		if err != nil {
			_ = zw.Close()
			_ = out.Close()
			return err
		}
		_, copyErr := io.Copy(w, src)
		closeErr := src.Close()
		if copyErr != nil {
			_ = zw.Close()
			_ = out.Close()
			return copyErr
		}
		if closeErr != nil {
			_ = zw.Close()
			_ = out.Close()
			return closeErr
		}
	}
	if err := zw.Close(); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	info, err := os.Stat(archivePath)
	if err != nil {
		return err
	}
	fmt.Printf("native client (windows-amd64): %s (%d bytes, %d entries)\n", archivePath, info.Size(), len(entries))
	return nil
}

// verify checks the archive against the embedding contract. Every check is a
// named error, so a failure says what is missing rather than that the file is
// "bad".
func verify(archivePath, expectedVersion string) error {
	data, err := os.ReadFile(archivePath)
	if err != nil {
		return err
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf("read %s: %w", archivePath, err)
	}
	var runner []byte
	var caps, appJSON []byte
	var hasBundle, hasTray bool
	for _, entry := range zr.File {
		if strings.ContainsAny(entry.Name, `\:`) || strings.HasPrefix(entry.Name, "/") {
			return fmt.Errorf("unsafe entry name %q", entry.Name)
		}
		rc, err := entry.Open()
		if err != nil {
			return err
		}
		switch {
		case entry.Name == "Keel.exe":
			runner, err = io.ReadAll(rc)
		case entry.Name == "nsh/bundle.nshc":
			hasBundle = true
		case entry.Name == "nsh/capabilities.json":
			caps, err = io.ReadAll(rc)
		case entry.Name == "nsh/app.json":
			appJSON, err = io.ReadAll(rc)
		case strings.HasPrefix(filepath.ToSlash(entry.Name), "nsh/assets/") && strings.Contains(entry.Name, "tray-star") && strings.HasSuffix(entry.Name, ".svg"):
			hasTray = true
		}
		_ = rc.Close()
		if err != nil {
			return fmt.Errorf("read %q: %w", entry.Name, err)
		}
	}
	if len(runner) == 0 {
		return errors.New("archive has no top-level Keel.exe")
	}
	if !hasBundle {
		return errors.New("archive has no nsh/bundle.nshc")
	}
	if !hasTray {
		return errors.New("tray icon asset (tray-star*.svg) is not inside the archive")
	}
	if err := verifyRunner(runner); err != nil {
		return err
	}
	if err := verifyCapabilities(caps); err != nil {
		return err
	}
	if expectedVersion != "" {
		if err := verifyAppVersion(appJSON, expectedVersion); err != nil {
			return err
		}
	}
	return nil
}

// verifyAppVersion proves the packaged app is the tagged revision's version,
// not a client built from another commit.
func verifyAppVersion(appJSON []byte, expected string) error {
	if len(appJSON) == 0 {
		return errors.New("archive has no nsh/app.json; the client version cannot be checked")
	}
	var app struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(appJSON, &app); err != nil {
		return fmt.Errorf("nsh/app.json is not valid JSON: %w", err)
	}
	if app.Version != expected {
		return fmt.Errorf("native client version %q != tag %q", app.Version, expected)
	}
	return nil
}

// verifyRunner refuses anything that is not a PE32+ x86-64 image: the NSH
// Windows runner must be 64-bit, and a 32-bit or non-PE payload would fail at
// launch on the target instead of at release time.
func verifyRunner(data []byte) error {
	if len(data) < 64 || string(data[0:2]) != "MZ" {
		return errors.New("Keel.exe is not an MZ executable")
	}
	peOffset := int(binary.LittleEndian.Uint32(data[0x3c:]))
	if peOffset <= 0 || peOffset+24 > len(data) || string(data[peOffset:peOffset+4]) != "PE\x00\x00" {
		return errors.New("Keel.exe has no PE header")
	}
	machine := binary.LittleEndian.Uint16(data[peOffset+4:])
	if machine != imageFileMachineAMD64 {
		return fmt.Errorf("Keel.exe machine is 0x%04x, not x86-64 (0x%04x)", machine, imageFileMachineAMD64)
	}
	magic := binary.LittleEndian.Uint16(data[peOffset+optionalHeaderPE32PlusOffset:])
	if magic != pe32PlusMagic {
		return fmt.Errorf("Keel.exe optional header magic is 0x%03x, not PE32+ (0x%03x)", magic, pe32PlusMagic)
	}
	return nil
}

// verifyCapabilities requires the two grants the desktop surface depends on.
func verifyCapabilities(data []byte) error {
	if len(data) == 0 {
		return errors.New("archive has no nsh/capabilities.json")
	}
	var caps struct {
		Application bool `json:"application"`
		Process     struct {
			Env []string `json:"env"`
		} `json:"process"`
	}
	if err := json.Unmarshal(data, &caps); err != nil {
		return fmt.Errorf("nsh/capabilities.json is not valid JSON: %w", err)
	}
	if !caps.Application {
		return errors.New("the bundle does not grant the application capability; the tray would be a no-op")
	}
	for _, name := range caps.Process.Env {
		if name == "KEEL_DESKTOP_EXIT_TOKEN" {
			fmt.Printf("verified %s\n", "the Windows native client archive")
			return nil
		}
	}
	return errors.New("the bundle does not grant KEEL_DESKTOP_EXIT_TOKEN; the tray quit could not stop the host (issue #75)")
}
