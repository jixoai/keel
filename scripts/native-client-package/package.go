// Packaging without a POSIX shell (issue #245).
//
// `package` is the whole Windows native-client packaging path in one pure-Go
// command: toolchain resolution, the rustup installs, the cargo-xwin check, the
// `nsh package --target windows` call, the archive and its verification. It
// replaces `scripts/package-native-windows.sh` in CI: the native-windows job
// used to resolve Git for Windows' own `bin/bash.exe` (so a WSL stub on PATH
// could not win) and run the script through it. A pool without Git for Windows
// therefore could not package at all. Nothing here is a shell string or a
// `#!/bin/sh` shim, so no `bash`, `sh`, `zip`, `unzip`, `grep`, `sed`, `awk` or
// `file` has to exist on the runner.
//
// The rustup shim the old script wrote (a `#!/bin/sh` file that `exec`s
// `rustup run <toolchain>`) pinned cargo and rustc by wrapping them. That
// wrapper is gone, so the pin is enforced two other ways, because
// RUSTUP_TOOLCHAIN alone does not do it: it is read by the rustup *proxies*,
// and a standalone `cargo` is not a proxy. On a machine whose ~/.cargo/bin/cargo
// is a fork (this repository's packaging host has one), NSH execs the bare name
// `cargo` and would get the fork while rustc (a proxy) honoured the pin — a
// silent 1.102.0-cargo/1.100.1-rustc build.
//
//  1. `rustup which cargo/rustc --toolchain <pin>` resolves the toolchain's own
//     binaries; their directory leads PATH ahead of ~/.cargo/bin and the
//     inherited PATH, so the bare `cargo` and `rustc` NSH execs are the pinned
//     ones. When rustup reports them in different directories, they are hard
//     linked (copied if the filesystem refuses) into a shim directory that leads
//     PATH instead.
//  2. The driver then runs `cargo --version` and `rustc --version` with the
//     exact child environment and requires both to equal what
//     `rustup run <pin> ...` reports. A fork that still wins PATH fails the
//     build with an error naming the version and the path, instead of compiling
//     with a mismatched pair.
//
// The toolchain's `lib/rustlib/<host>/bin` (the host triple rustc -vV reports,
// not the toolchain name) also leads PATH. `llvm-tools` installs `llvm-ar`
// there, and putting it ahead of PATH is what the deleted shim did; the
// toolchain-name form (`lib/rustlib/<toolchain>/bin`) names no real directory.
package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// runFunc runs one external command. The packaging driver takes it as a seam:
// the release path uses execRun, and tests record the exact sequence and
// environment without starting a real nsh/rustup. dir and env are optional.
type runFunc func(name string, args []string, dir string, env []string) (string, error)

// execRun is the production runFunc: one argv, no shell. When env is given its
// PATH is authoritative for resolving `name` too: `exec.Command` resolves a bare
// name with the *parent* process PATH at construction, so setting cmd.Env later
// would run the parent's binary while the child's PATH said otherwise. That is
// exactly how a fork stays ahead of a pin.
func execRun(name string, args []string, dir string, env []string) (string, error) {
	resolved := name
	if env != nil {
		resolved = resolveInPath(pathFromEnv(env), name, env)
	}
	cmd := exec.Command(resolved, args...)
	cmd.Dir = dir
	if env != nil {
		cmd.Env = env
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return string(out), fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, msg)
		}
		return string(out), fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return string(out), nil
}

// pathFromEnv returns the PATH entry of env (case-insensitive on Windows).
func pathFromEnv(env []string) string {
	for _, entry := range env {
		key, value, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if key == "PATH" || runtime.GOOS == "windows" && strings.EqualFold(key, "PATH") {
			return value
		}
	}
	return ""
}

// resolveInPath finds `name` through one PATH string, without consulting the
// parent environment. On Windows the PATHEXT suffixes are tried, so `cargo`
// resolves to `cargo.exe`; elsewhere a regular file with any executable bit
// counts, matching what exec would do.
func resolveInPath(pathEnv, name string, env []string) string {
	if pathEnv == "" {
		return name
	}
	suffixes := []string{""}
	if runtime.GOOS == "windows" {
		suffixes = []string{".exe", ".cmd", ".bat", ""}
		if ext := envValue(env, "PATHEXT"); ext != "" {
			suffixes = strings.Split(ext, ";")
			suffixes = append(suffixes, "")
		}
	}
	for _, dir := range filepath.SplitList(pathEnv) {
		if dir == "" {
			continue
		}
		for _, suffix := range suffixes {
			candidate := filepath.Join(dir, name+suffix)
			info, err := os.Stat(candidate)
			if err != nil || info.IsDir() {
				continue
			}
			if runtime.GOOS != "windows" && info.Mode()&0o111 == 0 {
				continue
			}
			return candidate
		}
	}
	// Not found under the given PATH: leave the bare name to exec, whose error
	// then names it.
	return name
}

func envValue(env []string, key string) string {
	for _, entry := range env {
		if k, v, ok := strings.Cut(entry, "="); ok && k == key {
			return v
		}
	}
	return ""
}

// packageConfig is the driver's input. Empty fields take the CLI defaults so
// the release step only passes the two positional paths.
type packageConfig struct {
	// root is the repository root; `nsh package` runs with `<root>/web` as its
	// working directory, exactly as the old script did.
	root string
	// outDir receives NSH's app directory (`<outDir>/Keel`).
	outDir string
	// archivePath is the flat ZIP the Go binary embeds as client.zip.
	archivePath string
	// toolchain overrides NSH_RUST_TOOLCHAIN and the 1.100.1-<host> default.
	toolchain string
	// targetDir overrides CARGO_TARGET_DIR / <root>/web/.nsh/target-native-windows.
	targetDir string
	// run is the command seam; nil means execRun.
	run runFunc
}

const (
	// windowsTarget is the Rust target NSH builds the runner for. The Go release
	// target is windows/amd64, so the runner must be x86_64.
	windowsTarget = "x86_64-pc-windows-msvc"
	// pinnedRust is the toolchain series the release pins; the probe asserts
	// 1.100.1-<host> unless NSH_RUST_TOOLCHAIN overrides it.
	pinnedRust = "1.100.1"
)

// packageClient runs the whole Windows packaging path and verifies the archive
// it writes. Every step is a named command, so a failure says which tool or
// stage failed instead of reporting a generic exit status.
func packageClient(cfg packageConfig, out io.Writer) error {
	if cfg.root == "" {
		return fmt.Errorf("package needs the repository root")
	}
	if cfg.run == nil {
		cfg.run = execRun
	}
	if cfg.outDir == "" {
		cfg.outDir = filepath.Join(cfg.root, "web", ".nsh", "out-native-windows")
	}
	if cfg.archivePath == "" {
		cfg.archivePath = filepath.Join(cfg.root, "cmd", "keel", "assets", "client.zip")
	}
	run := cfg.run
	webDir := filepath.Join(cfg.root, "web")
	appDir := filepath.Join(cfg.outDir, "Keel")

	host, err := rustcHostWith(run)
	if err != nil {
		return err
	}
	toolchain := cfg.toolchain
	if toolchain == "" {
		toolchain = os.Getenv("NSH_RUST_TOOLCHAIN")
	}
	if toolchain == "" {
		toolchain = toolchainForHost(host)
	}
	fmt.Fprintf(out, "host=%s\ntoolchain=%s\n", host, toolchain)

	// Install the pinned toolchain before the probe: the first probe of the old
	// script was allowed to fail only because the toolchain was missing, and a
	// single run here has to work on a fresh pool.
	if err := ensureToolchain(run, toolchain, out); err != nil {
		return err
	}
	// The probe is the version gate: nsh 0.11.x and the pinned toolchain.
	if err := assertProbe(run, toolchain, out); err != nil {
		return err
	}

	if _, err := run("rustup", []string{"target", "add", windowsTarget, "--toolchain", toolchain}, "", nil); err != nil {
		return fmt.Errorf("add the %s target to %s: %w", windowsTarget, toolchain, err)
	}
	// cc-rs resolves llvm-ar from the rustlib bin directory for the MSVC target.
	if _, err := run("rustup", []string{"component", "add", "llvm-tools", "--toolchain", toolchain}, "", nil); err != nil {
		return fmt.Errorf("the %s toolchain has no llvm-tools component: %w", toolchain, err)
	}
	if _, err := run("rustup", []string{"run", toolchain, "cargo", "xwin", "--version"}, "", nil); err != nil {
		fmt.Fprintf(out, "installing cargo-xwin for %s\n", toolchain)
		if _, err := run("rustup", []string{"run", toolchain, "cargo", "install", "--locked", "cargo-xwin"}, "", nil); err != nil {
			return fmt.Errorf("install cargo-xwin: %w", err)
		}
	}

	rustbin, err := rustlibBin(run, toolchain, host)
	if err != nil {
		return err
	}
	// The pin: the toolchain's own cargo and rustc lead PATH, so the bare names
	// NSH execs are the pinned ones even when ~/.cargo/bin holds a fork.
	shimDir, cleanupShim, err := pinnedToolchainBin(run, toolchain)
	if err != nil {
		return err
	}
	defer cleanupShim()
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("resolve the home directory for ~/.cargo/bin: %w", err)
	}
	cargoBin := filepath.Join(home, ".cargo", "bin")
	targetDir := cfg.targetDir
	if targetDir == "" {
		targetDir = os.Getenv("CARGO_TARGET_DIR")
	}
	if targetDir == "" {
		targetDir = filepath.Join(cfg.root, "web", ".nsh", "target-native-windows")
	}
	childPath := strings.Join([]string{shimDir, rustbin, cargoBin, os.Getenv("PATH")}, string(os.PathListSeparator))
	env := mergeEnv(os.Environ(), map[string]string{
		"PATH":                        childPath,
		"RUSTUP_TOOLCHAIN":            toolchain,
		"CARGO_TARGET_DIR":            targetDir,
		"CARGO_PROFILE_RELEASE_STRIP": "none",
	})

	// The pin is proven, not assumed: with the child PATH in place, cargo and
	// rustc must both report the toolchain rustup resolved for the pin. A fork
	// still ahead of PATH (or a proxy ignoring the pin) fails here, naming the
	// version and the executable, instead of producing a mixed build.
	if err := assertPinnedToolchain(run, toolchain, env); err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(cfg.archivePath), 0o755); err != nil {
		return err
	}
	if _, err := run("nsh", []string{"package", "--target", "windows", "-o", cfg.outDir}, webDir, env); err != nil {
		return fmt.Errorf("nsh package --target windows: %w", err)
	}

	// NSH writes <out>/<AppName>/ (runner + nsh bundle) plus its own archive and
	// optional Inno Setup script. The payload is the app directory's contents, so
	// extraction yields client/Keel.exe and client/nsh/... with no wrapper folder.
	if info, err := os.Stat(filepath.Join(appDir, "Keel.exe")); err != nil || info.IsDir() {
		return fmt.Errorf("no Keel.exe runner at %s", appDir)
	}
	if info, err := os.Stat(filepath.Join(appDir, "nsh")); err != nil || !info.IsDir() {
		return fmt.Errorf("no nsh bundle beside %s/Keel.exe", appDir)
	}

	if err := archive(appDir, cfg.archivePath); err != nil {
		return err
	}
	return verify(cfg.archivePath, "")
}

// ensureToolchain installs the pinned toolchain when rustup does not list it.
// `rustup toolchain install` is idempotent, so a listed-but-broken toolchain is
// caught by the probe instead of reinstalled here.
func ensureToolchain(run runFunc, toolchain string, out io.Writer) error {
	list, err := run("rustup", []string{"toolchain", "list"}, "", nil)
	if err != nil {
		return fmt.Errorf("rustup toolchain list: %w", err)
	}
	if hasToolchain(list, toolchain) {
		return nil
	}
	fmt.Fprintf(out, "installing rustup toolchain %s\n", toolchain)
	if _, err := run("rustup", []string{"toolchain", "install", toolchain, "--profile", "minimal"}, "", nil); err != nil {
		return fmt.Errorf("install rustup toolchain %s: %w", toolchain, err)
	}
	return nil
}

// rustlibBin is `<sysroot>/lib/rustlib/<host-triple>/bin`. rustlib names its
// per-target directories by the *target triple* rustc reports as `host:` in
// `rustc -vV` (for example `aarch64-apple-darwin`), never by the toolchain name
// (`1.100.1-aarch64-apple-darwin`), so the toolchain name would point at a
// directory that does not exist. cc-rs looks for llvm-ar/llvm-lib in rustlib's
// per-target `bin`, and the `llvm-tools` component installs into the host
// target's directory, so the host triple is the one to add.
func rustlibBin(run runFunc, toolchain, host string) (string, error) {
	sysroot, err := run("rustup", []string{"run", toolchain, "rustc", "--print", "sysroot"}, "", nil)
	if err != nil {
		return "", fmt.Errorf("resolve the %s sysroot: %w", toolchain, err)
	}
	sysroot = strings.TrimSpace(sysroot)
	if sysroot == "" {
		return "", fmt.Errorf("rustup run %s rustc --print sysroot printed nothing", toolchain)
	}
	return filepath.Join(sysroot, "lib", "rustlib", host, "bin"), nil
}

// pinnedToolchainBin resolves the pinned toolchain's own cargo and rustc with
// `rustup which` and returns the PATH entry that makes bare `cargo`/`rustc`
// resolve to them, plus a cleanup that removes a staging directory when one was
// needed. RUSTUP_TOOLCHAIN alone is not enough: it is read by the rustup
// proxies, and a standalone cargo (a fork in ~/.cargo/bin) ignores it — a mixed
// cargo/rustc build with no error.
//
// When rustup reports both binaries in one directory (the usual
// `<toolchain>/bin`), that directory is returned as-is. Otherwise the two are
// hard-linked into a fresh directory (copied when the filesystem refuses a
// link), so one PATH entry covers both.
func pinnedToolchainBin(run runFunc, toolchain string) (dir string, cleanup func(), err error) {
	noop := func() {}
	cargo, err := rustupWhich(run, toolchain, "cargo")
	if err != nil {
		return "", noop, err
	}
	rustc, err := rustupWhich(run, toolchain, "rustc")
	if err != nil {
		return "", noop, err
	}
	if filepath.Dir(cargo) == filepath.Dir(rustc) {
		return filepath.Dir(cargo), noop, nil
	}
	dir, err = os.MkdirTemp("", "keel-native-client-bin-")
	if err != nil {
		return "", noop, err
	}
	remove := func() { _ = os.RemoveAll(dir) }
	for _, tool := range []string{cargo, rustc} {
		dst := filepath.Join(dir, filepath.Base(tool))
		if err := os.Link(tool, dst); err == nil {
			continue
		}
		body, readErr := os.ReadFile(tool)
		if readErr != nil {
			remove()
			return "", noop, readErr
		}
		if writeErr := os.WriteFile(dst, body, 0o755); writeErr != nil {
			remove()
			return "", noop, writeErr
		}
	}
	return dir, remove, nil
}

// rustupWhich resolves one tool of the pinned toolchain. `rustup which <tool>
// --toolchain <pin>` is the form this rustup accepts (1.29.3, verified locally).
func rustupWhich(run runFunc, toolchain, tool string) (string, error) {
	out, err := run("rustup", []string{"which", tool, "--toolchain", toolchain}, "", nil)
	if err != nil {
		return "", fmt.Errorf("resolve the %s %s: %w", toolchain, tool, err)
	}
	path := strings.TrimSpace(out)
	if path == "" {
		return "", fmt.Errorf("rustup which %s --toolchain %s printed nothing", tool, toolchain)
	}
	return path, nil
}

// assertPinnedToolchain runs the pinned toolchain's report through the exact
// child environment. It fails when bare `cargo`/`rustc` resolve to anything but
// the binaries rustup reports for the pin — the mixed-version build the shim
// used to prevent.
func assertPinnedToolchain(run runFunc, toolchain string, env []string) error {
	for _, spec := range []struct {
		tool    string
		version string // the argv that prints "<name> <version>"
	}{
		{"cargo", "--version"},
		{"rustc", "--version"},
	} {
		got, err := run(spec.tool, []string{spec.version}, "", env)
		if err != nil {
			return fmt.Errorf("%s %s under the pinned PATH: %w", spec.tool, spec.version, err)
		}
		want, err := run("rustup", []string{"run", toolchain, spec.tool, spec.version}, "", nil)
		if err != nil {
			return fmt.Errorf("rustup run %s %s %s: %w", toolchain, spec.tool, spec.version, err)
		}
		if normalizeVersion(got) != normalizeVersion(want) {
			return fmt.Errorf(
				"%s resolves to %q under the pinned PATH but the %s toolchain reports %q at %s; "+
					"a cargo/rustc fork ahead of PATH would build with mismatched versions "+
					"(the driver requires rustup's own %s)",
				spec.tool, strings.TrimSpace(got), toolchain, strings.TrimSpace(want),
				pinnedToolchainBinPath(run, toolchain, spec.tool), spec.tool,
			)
		}
	}
	return nil
}

// pinnedToolchainBinPath names where rustup says the tool lives, for the
// failure message above. A resolution error only weakens that message, so it
// yields a placeholder instead of a second failure.
func pinnedToolchainBinPath(run runFunc, toolchain, tool string) string {
	if path, err := rustupWhich(run, toolchain, tool); err == nil {
		return path
	}
	return "rustup which " + tool
}

// normalizeVersion makes the two version strings comparable: `cargo 1.100.1
// (hash date)` and `cargo 1.100.1` differ only by what the release prints, so
// only the name and the version number are compared.
func normalizeVersion(out string) string {
	fields := strings.Fields(strings.TrimSpace(out))
	if len(fields) < 2 {
		return strings.TrimSpace(out)
	}
	return fields[0] + " " + fields[1]
}

// mergeEnv returns base with the given keys replaced in place, so a child gets
// one value per key (execve preserves duplicates and getenv would read the
// first one, not the override). On Windows the comparison is case-insensitive:
// the inherited block usually spells the variable `Path`, and appending a
// second `PATH=` would leave the choice to the OS.
func mergeEnv(base []string, overrides map[string]string) []string {
	env := make([]string, 0, len(base)+len(overrides))
	for _, entry := range base {
		key, _, ok := strings.Cut(entry, "=")
		if !ok {
			env = append(env, entry)
			continue
		}
		if _, replaced := lookupKey(overrides, key); replaced {
			continue
		}
		env = append(env, entry)
	}
	for key, value := range overrides {
		env = append(env, key+"="+value)
	}
	return env
}

// lookupKey finds an override by key, folding case on Windows.
func lookupKey(overrides map[string]string, key string) (string, bool) {
	if value, ok := overrides[key]; ok {
		return value, true
	}
	if runtime.GOOS != "windows" {
		return "", false
	}
	for candidate, value := range overrides {
		if strings.EqualFold(candidate, key) {
			return value, true
		}
	}
	return "", false
}
