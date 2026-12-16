//go:build !windows

package main

// Real-process fixture for issue #245 review P1. The seam tests prove the
// driver's decision logic; this one proves the decision survives a real exec: a
// standalone `cargo` fork earlier on PATH than the pinned toolchain must not
// become the `cargo` the build runs.
//
// It is hermetic: every binary it runs — rustup, cargo, rustc — is a `#!/bin/sh`
// stub written into a temp dir, and the stub rustup answers the `run <pin>`
// queries the version proof makes. It needs no installed Rust, no specific
// host triple and no platform-specific binary names, so it behaves the same on
// the macOS and Linux runners. `!windows` only because the stubs are POSIX
// shell scripts; the production code path it exercises is shared.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeStub(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

// The fork answers 1.102.0 whatever RUSTUP_TOOLCHAIN says, exactly like the
// huacnlee/cargo fork on this repository's packaging host. The pinned
// toolchain's binaries answer 1.100.1.
func TestRealProcessPinnedCargoBeatsAFork(t *testing.T) {
	dir := t.TempDir()
	pinned := filepath.Join(dir, "toolchain-bin")
	fork := filepath.Join(dir, "fork-bin")
	tools := filepath.Join(dir, "tools")

	writeStub(t, filepath.Join(pinned, "cargo"), "#!/bin/sh\necho 'cargo 1.100.1 (3acc79c0c 2026-11-05)'\n")
	writeStub(t, filepath.Join(pinned, "rustc"), "#!/bin/sh\necho 'rustc 1.100.1 (20ddd0171 2026-11-25)'\n")
	writeStub(t, filepath.Join(fork, "cargo"), "#!/bin/sh\necho 'cargo 1.102.0 (b5c018a28 2026-12-01) (huacnlee/cargo 0.103.0-2)'\n")
	writeStub(t, filepath.Join(fork, "rustc"), "#!/bin/sh\necho 'rustc 1.100.1 (20ddd0171 2026-11-25)'\n")

	// The pin name is opaque to the driver (it only passes it to rustup), so the
	// fixture uses a value no real host has and the stub answers it.
	const pin = "1.100.1-pinned-test"
	// A stub rustup: `run <pin> cargo|rustc --version` reports the pin's
	// versions; everything else the proof may ask succeeds with no output.
	writeStub(t, filepath.Join(tools, "rustup"), `#!/bin/sh
if [ "$1" = "run" ] && [ "$2" = "`+pin+`" ]; then
  case "$3 $4" in
    "cargo --version") echo 'cargo 1.100.1 (3acc79c0c 2026-11-05)' ;;
    "rustc --version") echo 'rustc 1.100.1 (20ddd0171 2026-11-25)' ;;
    *) exit 0 ;;
  esac
  exit 0
fi
exit 0
`)

	// The proof calls `rustup` without a child env, so it resolves through the
	// process PATH: lead it with the stub, keeping the real PATH for /bin/sh.
	t.Setenv("PATH", tools+string(os.PathListSeparator)+os.Getenv("PATH"))

	// Pinned ahead: the assertion passes and bare cargo is the toolchain's.
	good := mergeEnv(os.Environ(), map[string]string{
		"PATH":             pinned + string(os.PathListSeparator) + fork + string(os.PathListSeparator) + os.Getenv("PATH"),
		"RUSTUP_TOOLCHAIN": pin,
	})
	if err := assertPinnedToolchain(execRun, pin, good); err != nil {
		t.Fatalf("the pinned PATH did not win over the fork: %v", err)
	}
	out, err := execRun("cargo", []string{"--version"}, "", good)
	if err != nil {
		t.Fatalf("bare cargo: %v", err)
	}
	if !strings.Contains(out, "1.100.1") || strings.Contains(out, "1.102.0") {
		t.Fatalf("bare cargo under the pinned PATH = %q", strings.TrimSpace(out))
	}

	// Fork ahead: the mixed pair must be refused, naming both versions. This is
	// the silent cargo-1.102/rustc-1.100.1 build the review found.
	bad := mergeEnv(os.Environ(), map[string]string{
		"PATH":             fork + string(os.PathListSeparator) + pinned + string(os.PathListSeparator) + os.Getenv("PATH"),
		"RUSTUP_TOOLCHAIN": pin,
	})
	err = assertPinnedToolchain(execRun, pin, bad)
	if err == nil {
		t.Fatal("a fork ahead of the pin was accepted")
	}
	for _, want := range []string{"cargo", "1.102.0", "1.100.1", "mismatched"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal does not name %q: %v", want, err)
		}
	}
}

// execRun must resolve a bare name through the child env's PATH, never the
// parent's: `exec.Command` resolves at construction, before `cmd.Env` applies.
func TestRealProcessChildPathGovernsResolution(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first")
	second := filepath.Join(dir, "second")
	writeStub(t, filepath.Join(first, "probe"), "#!/bin/sh\necho first\n")
	writeStub(t, filepath.Join(second, "probe"), "#!/bin/sh\necho second\n")
	// The parent sees only `second`; the child env names only `first`.
	t.Setenv("PATH", second+string(os.PathListSeparator)+os.Getenv("PATH"))
	env := mergeEnv(os.Environ(), map[string]string{
		"PATH": first + string(os.PathListSeparator) + os.Getenv("PATH"),
	})
	out, err := execRun("probe", nil, "", env)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if strings.TrimSpace(out) != "first" {
		t.Fatalf("child PATH did not govern resolution: %q", strings.TrimSpace(out))
	}
}
