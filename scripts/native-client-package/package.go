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
// `rustup run <toolchain>`) is replaced by two PATH entries ahead of the
// inherited PATH plus RUSTUP_TOOLCHAIN: the toolchain's `lib/rustlib/<host>/bin`
// (where cc-rs looks for llvm-ar) and the rustup proxy directory
// (`~/.cargo/bin`). A custom `cargo` fork earlier on PATH is shadowed by the
// proxy directory, and the proxies follow RUSTUP_TOOLCHAIN, which is the same
// toolchain the shim used to pick.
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

// execRun is the production runFunc: one argv, no shell.
func execRun(name string, args []string, dir string, env []string) (string, error) {
	cmd := exec.Command(name, args...)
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
	// The probe is the version gate: nsh 0.9.x and the pinned toolchain.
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

	rustbin, err := rustlibBin(run, toolchain)
	if err != nil {
		return err
	}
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
	childPath := strings.Join([]string{rustbin, cargoBin, os.Getenv("PATH")}, string(os.PathListSeparator))
	env := mergeEnv(os.Environ(), map[string]string{
		"PATH":                        childPath,
		"RUSTUP_TOOLCHAIN":            toolchain,
		"CARGO_TARGET_DIR":            targetDir,
		"CARGO_PROFILE_RELEASE_STRIP": "none",
	})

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

// rustlibBin is `<sysroot>/lib/rustlib/<toolchain>/bin`, the directory cc-rs
// searches for llvm-ar/llvm-lib when it builds the MSVC target.
func rustlibBin(run runFunc, toolchain string) (string, error) {
	sysroot, err := run("rustup", []string{"run", toolchain, "rustc", "--print", "sysroot"}, "", nil)
	if err != nil {
		return "", fmt.Errorf("resolve the %s sysroot: %w", toolchain, err)
	}
	sysroot = strings.TrimSpace(sysroot)
	if sysroot == "" {
		return "", fmt.Errorf("rustup run %s rustc --print sysroot printed nothing", toolchain)
	}
	return filepath.Join(sysroot, "lib", "rustlib", toolchain, "bin"), nil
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
