// Command native-client-package builds the Windows native client and verifies
// the archive the release embeds as cmd/keel/assets/client.zip (issue #245).
//
// The native-windows job may run on a Windows self-hosted pool with no
// zip/unzip/grep, no POSIX shell and no PowerShell that may run scripts. Every
// step is this pure-Go helper, so no `bash`, `sh`, `sed`, `awk`, `grep`, `zip`,
// `unzip` or `file` has to exist on the runner:
//
//	go run ./scripts/native-client-package package [out-dir] [zip-path]
//	go run ./scripts/native-client-package probe
//	go run ./scripts/native-client-package archive <app-dir> <zip-path>
//	go run ./scripts/native-client-package verify <zip-path> [expected-version]
//
// `package` is the whole release path: resolve the host, install the pinned
// toolchain, assert nsh 0.11.x, add the MSVC target and llvm-tools, install
// cargo-xwin when missing, run `nsh package --target windows` with the pinned
// toolchain environment, check the app directory, then archive and verify it.
// `probe` prints host=<triple> and toolchain=<name> as soon as they are
// resolved, then fails unless nsh is 0.11.x and the toolchain is installed.
// `archive` writes the app directory's contents flat, so extraction yields
// client/Keel.exe and client/nsh/... with no wrapping folder. `verify` fails
// unless the archive has a top-level Keel.exe that is a PE32+ x86-64 image,
// nsh/bundle.nshc, the tray icon, and nsh/capabilities.json granting the
// application capability and KEEL_DESKTOP_EXIT_TOKEN. When expected-version is
// given, nsh/app.json's version must equal it.
package main

import (
	"archive/zip"
	"bytes"
	"debug/pe"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

const (
	pe32PlusMagic         = 0x20b
	imageFileMachineAMD64 = 0x8664
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "package":
		if len(os.Args) > 4 {
			err = fmt.Errorf("package takes at most <out-dir> <zip-path>")
		} else {
			cfg := packageConfig{}
			if len(os.Args) >= 3 {
				cfg.outDir = os.Args[2]
			}
			if len(os.Args) == 4 {
				cfg.archivePath = os.Args[3]
			}
			if cfg.root, err = os.Getwd(); err == nil {
				err = packageClient(cfg, os.Stdout)
			}
		}
	case "probe":
		if len(os.Args) != 2 {
			err = fmt.Errorf("probe takes no arguments")
		} else {
			err = probe(os.Stdout)
		}
	case "archive":
		if len(os.Args) != 4 {
			err = fmt.Errorf("archive needs <app-dir> <zip-path>")
		} else {
			err = archive(os.Args[2], os.Args[3])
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
		fmt.Fprintf(os.Stderr, "native-client-package: %v\n", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: native-client-package package [out-dir] [zip-path] | probe | archive <app-dir> <zip-path> | verify <zip-path> [expected-version]")
	os.Exit(2)
}

// probe resolves the Rust host/toolchain and fails closed on the NSH version
// and toolchain pin. The resolved values are printed before the assertions so
// the caller can still read them when a check fails (e.g. to install the
// missing toolchain and re-run probe).
func probe(out io.Writer) error {
	host, err := rustcHost()
	if err != nil {
		return err
	}
	toolchain := os.Getenv("NSH_RUST_TOOLCHAIN")
	if toolchain == "" {
		toolchain = toolchainForHost(host)
	}
	fmt.Fprintf(out, "host=%s\n", host)
	fmt.Fprintf(out, "toolchain=%s\n", toolchain)
	return assertProbe(execRun, toolchain, out)
}

// toolchainForHost is the release's toolchain naming rule: the pinned Rust
// series on the host triple rustc reports.
func toolchainForHost(host string) string { return pinnedRust + "-" + host }

// assertProbe is the version gate the packaging driver runs before it builds:
// nsh must be 0.11.x and the pinned toolchain must be installed.
func assertProbe(run runFunc, toolchain string, out io.Writer) error {
	nshVersion, err := nshVersionWith(run)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(nshVersion, "0.11.") {
		return fmt.Errorf("nsh 0.11.x is required (found %s)", nshVersion)
	}
	installed, err := toolchainInstalled(run, toolchain)
	if err != nil {
		return err
	}
	if !installed {
		return fmt.Errorf("rustup toolchain %s is not installed", toolchain)
	}
	fmt.Fprintf(out, "nsh=%s\n", nshVersion)
	return nil
}

// rustcHost asks rustup's stable toolchain first (a developer machine may have
// a custom cargo fork first on PATH), then falls back to rustc on PATH.
func rustcHost() (string, error) { return rustcHostWith(execRun) }

func rustcHostWith(run runFunc) (string, error) {
	var out string
	var err error
	if _, lookErr := exec.LookPath("rustup"); lookErr == nil {
		out, err = run("rustup", []string{"run", "stable", "rustc", "-vV"}, "", nil)
	}
	if out == "" || err != nil {
		out, err = run("rustc", []string{"-vV"}, "", nil)
	}
	if err != nil {
		return "", err
	}
	return parseRustcHost(out)
}

func parseRustcHost(out string) (string, error) {
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "host:") {
			host := strings.TrimSpace(strings.TrimPrefix(line, "host:"))
			if host != "" {
				return host, nil
			}
		}
	}
	return "", fmt.Errorf("rustc -vV: no host: line in output %q", strings.TrimSpace(out))
}

func nshVersion() (string, error) { return nshVersionWith(execRun) }

func nshVersionWith(run runFunc) (string, error) {
	out, err := run("nsh", []string{"--version"}, "", nil)
	if err != nil {
		return "", fmt.Errorf("nsh 0.11.x is required: %w", err)
	}
	return parseNshVersion(out)
}

func parseNshVersion(out string) (string, error) {
	fields := strings.Fields(out)
	if len(fields) < 2 {
		return "", fmt.Errorf("nsh --version: unexpected output %q", strings.TrimSpace(out))
	}
	return fields[1], nil
}

func toolchainInstalled(run runFunc, toolchain string) (bool, error) {
	out, err := run("rustup", []string{"toolchain", "list"}, "", nil)
	if err != nil {
		return false, err
	}
	return hasToolchain(out, toolchain), nil
}

func hasToolchain(list, toolchain string) bool {
	for _, line := range strings.Split(list, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), toolchain) {
			return true
		}
	}
	return false
}

// archive writes every entry below appDir into a ZIP at archivePath with entry
// names relative to appDir and forward slashes (the extractor refuses
// backslashes and drive prefixes). The app directory itself is not wrapped.
func archive(appDir, archivePath string) error {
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
	fail := func(err error) error {
		_ = zw.Close()
		_ = out.Close()
		return err
	}
	for _, path := range entries {
		info, err := os.Lstat(path)
		if err != nil {
			return fail(err)
		}
		rel, err := filepath.Rel(appDir, path)
		if err != nil {
			return fail(err)
		}
		name := filepath.ToSlash(rel)
		if info.IsDir() {
			// Directories are implied by the file entries; no dir entries keeps
			// the archive's entry set exactly the payload files.
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fail(fmt.Errorf("refusing to pack symlink %s", rel))
		}
		hdr := &zip.FileHeader{Name: name, Method: zip.Deflate}
		hdr.SetMode(info.Mode())
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return fail(err)
		}
		src, err := os.Open(path)
		if err != nil {
			return fail(err)
		}
		_, copyErr := io.Copy(w, src)
		closeErr := src.Close()
		if copyErr != nil {
			return fail(copyErr)
		}
		if closeErr != nil {
			return fail(closeErr)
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
		case strings.HasPrefix(filepath.ToSlash(entry.Name), "nsh/assets/") &&
			strings.Contains(entry.Name, "tray-star") && strings.HasSuffix(entry.Name, ".svg"):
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
	fmt.Printf("verified %s\n", archivePath)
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
	f, err := pe.NewFile(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("Keel.exe is not a PE image: %w", err)
	}
	defer f.Close()
	if f.FileHeader.Machine != imageFileMachineAMD64 {
		return fmt.Errorf("Keel.exe machine is 0x%04x, not x86-64 (0x%04x)", f.FileHeader.Machine, imageFileMachineAMD64)
	}
	oh, ok := f.OptionalHeader.(*pe.OptionalHeader64)
	if !ok {
		return errors.New("Keel.exe optional header is not PE32+")
	}
	if oh.Magic != pe32PlusMagic {
		return fmt.Errorf("Keel.exe optional header magic is 0x%03x, not PE32+ (0x%03x)", oh.Magic, pe32PlusMagic)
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
			return nil
		}
	}
	return errors.New("the bundle does not grant KEEL_DESKTOP_EXIT_TOKEN; the tray quit could not stop the host (issue #75)")
}
