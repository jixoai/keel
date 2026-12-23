package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// packageRecorder is the run seam: it records every argv and the environment
// each call received, and answers the rustup/nsh calls the driver needs. It
// fails the test on a command the driver never should have used (a shell).
type packageRecorder struct {
	t         *testing.T
	calls     []string
	envs      map[string][]string
	appDir    string
	host      string
	toolchain string
	nshVer    string
	listed    string
	noRunner  bool
	noXwin    bool
	// pinnedDir holds the toolchain's own cargo/rustc that `rustup which`
	// reports. It is created on first use. When splitBins is set, rustc lives in
	// a second directory, exercising the staging-directory path.
	pinnedDir string
	otherDir  string
	splitBins bool
	// bareCargo/bareRustc are what a bare `cargo --version`/`rustc --version`
	// prints after the driver's PATH is in place. The defaults are the pinned
	// versions; a test sets them to a fork's versions to prove the driver
	// refuses a mixed cargo/rustc build instead of packaging with it.
	bareCargo string
	bareRustc string
}

func newPackageRecorder(t *testing.T, appDir string) *packageRecorder {
	t.Helper()
	return &packageRecorder{
		t:      t,
		envs:   map[string][]string{},
		appDir: appDir,
		host:   "x86_64-pc-windows-msvc",
		nshVer: "nsh 0.11.0\n",
		listed: "stable-x86_64-pc-windows-msvc (default)\n1.100.1-x86_64-pc-windows-msvc\n",
	}
}

// newPackageCase wires a recorder and a config over one temp tree, so the app
// directory `nsh package` writes is where the driver looks for it.
func newPackageCase(t *testing.T) (*packageRecorder, packageConfig) {
	t.Helper()
	outDir := filepath.Join(t.TempDir(), "native-windows")
	rec := newPackageRecorder(t, filepath.Join(outDir, "Keel"))
	cfg := packageConfig{
		root:        t.TempDir(),
		outDir:      outDir,
		archivePath: filepath.Join(t.TempDir(), "client-windows-amd64.zip"),
		run:         rec.run,
	}
	return rec, cfg
}

func (r *packageRecorder) run(name string, args []string, dir string, env []string) (string, error) {
	argv := strings.TrimSpace(name + " " + strings.Join(args, " "))
	r.calls = append(r.calls, argv)
	if env != nil {
		r.envs[argv] = env
	}
	if strings.ContainsAny(name, "/\\") || name == "bash" || name == "sh" || name == "zsh" ||
		name == "cmd" || name == "powershell" || name == "pwsh" {
		r.t.Errorf("packaging invoked a shell or an absolute path: %s", argv)
	}
	toolchain := r.toolchain
	if toolchain == "" {
		toolchain = "1.100.1-" + r.host
	}
	switch {
	case argv == "rustup run stable rustc -vV" || argv == "rustc -vV":
		return "rustc 1.100.1 (abc 2026-01-01)\nbinary: rustc\nhost: " + r.host + "\nrelease: 1.100.1\n", nil
	case argv == "rustup toolchain list":
		return r.listed, nil
	case argv == "rustup toolchain install "+toolchain+" --profile minimal":
		r.listed += toolchain + "\n"
		return "", nil
	case argv == "nsh --version":
		return r.nshVer, nil
	case strings.HasPrefix(argv, "rustup target add "), strings.HasPrefix(argv, "rustup component add "):
		return "", nil
	case strings.HasPrefix(argv, "rustup run "+toolchain+" cargo xwin --version"):
		if r.noXwin {
			return "", fmt.Errorf("cargo-xwin not installed")
		}
		return "cargo-xwin 0.20.0\n", nil
	case strings.HasPrefix(argv, "rustup run "+toolchain+" cargo install --locked cargo-xwin"):
		r.noXwin = false
		return "", nil
	case strings.HasPrefix(argv, "rustup run "+toolchain+" rustc --print sysroot"):
		return "/rust/sysroot\n", nil
	case argv == "rustup which cargo --toolchain "+toolchain:
		return r.pinnedPath("cargo", ""), nil
	case argv == "rustup which rustc --toolchain "+toolchain:
		if r.splitBins {
			return r.pinnedPath("rustc", "staged-other"), nil
		}
		return r.pinnedPath("rustc", ""), nil
	// The two "what rustup says the pin is" answers, used as the expectation.
	case argv == "rustup run "+toolchain+" cargo --version":
		return "cargo 1.100.1 (abc 2026-01-01)\n", nil
	case argv == "rustup run "+toolchain+" rustc --version":
		return "rustc 1.100.1 (abc 2026-01-01)\n", nil
	// What a bare call resolves to once the driver's PATH is passed to it.
	case argv == "cargo --version":
		return defaultVersion(r.bareCargo, "cargo"), nil
	case argv == "rustc --version":
		return defaultVersion(r.bareRustc, "rustc"), nil
	case strings.HasPrefix(argv, "nsh package --target windows"):
		if r.noRunner {
			return "packaged without a runner\n", nil
		}
		if err := writeAppAt(r.t, r.appDir, capsGranting); err != nil {
			return "", err
		}
		return "packaged Keel\n", nil
	default:
		r.t.Fatalf("unexpected command: %s", argv)
		return "", nil
	}
}

// defaultVersion is the pinned answer unless a test set a fork's.
func defaultVersion(configured, tool string) string {
	if configured != "" {
		return configured
	}
	return tool + " 1.100.1 (abc 2026-01-01)\n"
}

// pinnedPath is the file `rustup which` reports for a tool. It is a real file
// on disk, so pinnedToolchainBin can hard-link or copy it in the split-bin case.
// All tools share one directory unless `other` asks for a second one.
func (r *packageRecorder) pinnedPath(tool, other string) string {
	if r.pinnedDir == "" {
		r.pinnedDir = r.t.TempDir()
	}
	dir := r.pinnedDir
	if other != "" {
		if r.otherDir == "" {
			r.otherDir = r.t.TempDir()
		}
		dir = r.otherDir
	}
	path := filepath.Join(dir, tool)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		r.t.Fatalf("%v", err)
	}
	return path
}

func TestPackageUsesNoShellAndPinsTheToolchainEnvironment(t *testing.T) {
	// The default target dir consults CARGO_TARGET_DIR; make the default
	// assertion deterministic instead of inheriting a developer's shell.
	t.Setenv("CARGO_TARGET_DIR", "")
	rec, cfg := newPackageCase(t)
	root := cfg.root
	outDir := cfg.outDir
	archivePath := cfg.archivePath
	var log strings.Builder
	if err := packageClient(cfg, &log); err != nil {
		t.Fatalf("package: %v", err)
	}
	if _, err := os.Stat(archivePath); err != nil {
		t.Fatalf("archive not written: %v", err)
	}

	want := []string{
		"rustup toolchain list",
		"nsh --version",
		"rustup target add x86_64-pc-windows-msvc --toolchain 1.100.1-" + rec.host,
		"rustup component add llvm-tools --toolchain 1.100.1-" + rec.host,
		"nsh package --target windows -o " + outDir,
	}
	for _, w := range want {
		found := false
		for _, c := range rec.calls {
			if c == w {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("missing command %q; calls were:\n%s", w, strings.Join(rec.calls, "\n"))
		}
	}
	for _, c := range rec.calls {
		for _, shell := range []string{"bash", "sh -c", "bash -c", "pwsh", "powershell", "cmd /c"} {
			if strings.Contains(c, shell) {
				t.Errorf("command %q depends on %q", c, shell)
			}
		}
	}

	nshEnv, ok := rec.envs["nsh package --target windows -o "+outDir]
	if !ok {
		t.Fatalf("nsh package received no environment; calls: %v", rec.calls)
	}
	envMap := envLookup(nshEnv)
	if got := envMap["RUSTUP_TOOLCHAIN"]; got != "1.100.1-"+rec.host {
		t.Errorf("RUSTUP_TOOLCHAIN = %q", got)
	}
	if got := envMap["CARGO_PROFILE_RELEASE_STRIP"]; got != "none" {
		t.Errorf("CARGO_PROFILE_RELEASE_STRIP = %q", got)
	}
	wantTarget := filepath.Join(root, "web", ".nsh", "target-native-windows")
	if got := envMap["CARGO_TARGET_DIR"]; got != wantTarget {
		t.Errorf("CARGO_TARGET_DIR = %q, want %q", got, wantTarget)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	cargoBin := filepath.Join(home, ".cargo", "bin")
	// rustlib is keyed by the host triple rustc reports, not by the toolchain
	// name (issue #245 review: `<rustlib>/<toolchain>/bin` does not exist).
	wantRustbin := filepath.Join("/rust/sysroot", "lib", "rustlib", rec.host, "bin")
	parts := strings.Split(envMap["PATH"], string(os.PathListSeparator))
	// The pinned toolchain's own directory leads (so bare `cargo`/`rustc` are
	// rustup's), then rustlib's host-triple bin, then ~/.cargo/bin.
	if len(parts) < 3 || parts[0] != rec.pinnedDir || parts[1] != wantRustbin || parts[2] != cargoBin {
		t.Errorf("PATH does not lead with the pinned toolchain, the host-triple rustlib bin and ~/.cargo/bin: %q", envMap["PATH"])
	}
	if _, present := envMap["HOME"]; !present && os.Getenv("HOME") != "" {
		t.Errorf("the inherited environment was not passed through")
	}
	if strings.Count(strings.Join(nshEnv, "\n"), "RUSTUP_TOOLCHAIN=") != 1 {
		t.Errorf("RUSTUP_TOOLCHAIN appears more than once; a duplicate would shadow the override")
	}
}

func TestPackageRefusesADriftedNsh(t *testing.T) {
	rec, cfg := newPackageCase(t)
	rec.nshVer = "nsh 0.8.1\n"
	err := packageClient(cfg, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "0.11.x is required") {
		t.Fatalf("drifted nsh: %v", err)
	}
	for _, c := range rec.calls {
		if strings.HasPrefix(c, "nsh package") {
			t.Fatalf("a 0.8 nsh was allowed to package: %s", c)
		}
	}
}

func TestPackageInstallsTheToolchainOnlyWhenMissing(t *testing.T) {
	rec, cfg := newPackageCase(t)
	rec.listed = "stable-x86_64-pc-windows-msvc (default)\n"
	if err := packageClient(cfg, &strings.Builder{}); err != nil {
		t.Fatalf("package: %v", err)
	}
	if !strings.Contains(strings.Join(rec.calls, "\n"), "rustup toolchain install 1.100.1-x86_64-pc-windows-msvc --profile minimal") {
		t.Fatalf("a missing toolchain was not installed: %v", rec.calls)
	}
}

func TestPackageRefusesAMissingRunner(t *testing.T) {
	rec, cfg := newPackageCase(t)
	rec.noRunner = true
	err := packageClient(cfg, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "no Keel.exe runner") {
		t.Fatalf("missing runner: %v", err)
	}
	if _, statErr := os.Stat(cfg.archivePath); !os.IsNotExist(statErr) {
		t.Errorf("an archive was written without a runner")
	}
}

func TestPackageInstallsCargoXwinWhenMissing(t *testing.T) {
	rec, cfg := newPackageCase(t)
	rec.noXwin = true
	var log strings.Builder
	if err := packageClient(cfg, &log); err != nil {
		t.Fatalf("package: %v", err)
	}
	if !strings.Contains(log.String(), "installing cargo-xwin") {
		t.Errorf("the install was not reported: %s", log.String())
	}
	if !strings.Contains(strings.Join(rec.calls, "\n"), "cargo install --locked cargo-xwin") {
		t.Errorf("cargo-xwin was not installed: %v", rec.calls)
	}
}

func TestPackageHonoursTheToolchainOverride(t *testing.T) {
	t.Setenv("NSH_RUST_TOOLCHAIN", "1.100.1-aarch64-apple-darwin")
	rec, cfg := newPackageCase(t)
	rec.toolchain = "1.100.1-aarch64-apple-darwin"
	rec.listed = "stable-x86_64-pc-windows-msvc (default)\n1.100.1-aarch64-apple-darwin\n"
	var log strings.Builder
	if err := packageClient(cfg, &log); err != nil {
		t.Fatalf("package: %v", err)
	}
	if !strings.Contains(log.String(), "toolchain=1.100.1-aarch64-apple-darwin") {
		t.Errorf("the override was not used:\n%s", log.String())
	}
	if strings.Contains(log.String(), "toolchain=1.100.1-x86_64-pc-windows-msvc") {
		t.Errorf("the host default overrode NSH_RUST_TOOLCHAIN:\n%s", log.String())
	}
}

// Issue #245 review P1: the deleted `#!/bin/sh` shim pinned cargo and rustc by
// wrapping them. RUSTUP_TOOLCHAIN does not replace that, because it is read by
// the rustup proxies and a standalone cargo (a fork in ~/.cargo/bin) ignores it:
// cargo 1.102 + rustc 1.100.1 would build silently. The driver must therefore
// reject the mixed pair, not package with it.
func TestPackageRefusesAForkCargoThatIgnoresThePin(t *testing.T) {
	rec, cfg := newPackageCase(t)
	// A bare `cargo` resolves to the fork even with the driver's PATH, while
	// rustc still reports the pin: exactly the mixed build the shim prevented.
	rec.bareCargo = "cargo 1.102.0 (b5c018a28 2026-12-01) (huacnlee/cargo 0.103.0-2)\n"
	var log strings.Builder
	err := packageClient(cfg, &log)
	if err == nil {
		t.Fatalf("a fork cargo was accepted; log:\n%s", log.String())
	}
	msg := err.Error()
	for _, want := range []string{"cargo", "1.102.0", "1.100.1", "mismatched", "1.100.1-" + rec.host} {
		if !strings.Contains(msg, want) {
			t.Errorf("refusal does not name %q:\n%s", want, msg)
		}
	}
	for _, c := range rec.calls {
		if strings.HasPrefix(c, "nsh package") {
			t.Fatalf("a mixed cargo/rustc pair was allowed to package: %s", c)
		}
	}
}

// The same fixture with a pinned cargo (the default answers) must package: the
// assertion is the fork's *wrong version*, not the mere presence of a check.
func TestPackageAcceptsAMatchingCargoAndRustc(t *testing.T) {
	rec, cfg := newPackageCase(t)
	var log strings.Builder
	if err := packageClient(cfg, &log); err != nil {
		t.Fatalf("a matching pair was refused: %v", err)
	}
	if !strings.Contains(strings.Join(rec.calls, "\n"), "cargo --version") ||
		!strings.Contains(strings.Join(rec.calls, "\n"), "rustc --version") {
		t.Errorf("the pin was not proven with cargo/rustc --version: %v", rec.calls)
	}
}

// A fork rustc is the other half of the mixed pair.
func TestPackageRefusesAForkRustc(t *testing.T) {
	rec, cfg := newPackageCase(t)
	rec.bareRustc = "rustc 1.102.0 (fork)\n"
	err := packageClient(cfg, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "rustc") || !strings.Contains(err.Error(), "mismatched") {
		t.Fatalf("a fork rustc was not refused with a naming error: %v", err)
	}
	for _, c := range rec.calls {
		if strings.HasPrefix(c, "nsh package") {
			t.Fatalf("a mixed cargo/rustc pair was allowed to package: %s", c)
		}
	}
}

// When rustup reports cargo and rustc in different directories, one PATH entry
// cannot cover both; the driver stages them in a directory that leads PATH.
func TestPinnedToolchainBinStagesSplitBins(t *testing.T) {
	rec := newPackageRecorder(t, t.TempDir())
	rec.splitBins = true
	dir, cleanup, err := pinnedToolchainBin(rec.run, "1.100.1-"+rec.host)
	if err != nil {
		t.Fatalf("stage the pinned binaries: %v", err)
	}
	defer cleanup()
	if dir == rec.pinnedDir {
		t.Fatalf("split bins need a staging dir, got the shared one: %s", dir)
	}
	if _, err := os.Stat(filepath.Join(dir, "cargo")); err != nil {
		t.Errorf("staged cargo missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "rustc")); err != nil {
		t.Errorf("staged rustc missing: %v", err)
	}
}

func TestRustlibBinUsesTheHostTriple(t *testing.T) {
	rec, cfg := newPackageCase(t)
	rec.host = "aarch64-apple-darwin"
	if err := packageClient(cfg, &strings.Builder{}); err != nil {
		t.Fatalf("package: %v", err)
	}
	want := filepath.Join("/rust/sysroot", "lib", "rustlib", "aarch64-apple-darwin", "bin")
	for argv, env := range rec.envs {
		if !strings.HasPrefix(argv, "nsh package") {
			continue
		}
		path := envLookup(env)["PATH"]
		if !strings.Contains(path, want) {
			t.Errorf("PATH lacks the host-triple rustlib bin %q: %s", want, path)
		}
		if strings.Contains(path, filepath.Join("/rust/sysroot", "lib", "rustlib", "1.100.1-aarch64-apple-darwin")) {
			t.Errorf("PATH still names the toolchain keyed rustlib dir: %s", path)
		}
	}
}

func TestMergeEnvReplacesInPlace(t *testing.T) {
	base := []string{"PATH=/old", "HOME=/home/u", "PATH=/second", "ODD"}
	merged := mergeEnv(base, map[string]string{"PATH": "/new", "CARGO_TARGET_DIR": "/t"})
	env := envLookup(merged)
	if env["PATH"] != "/new" || env["HOME"] != "/home/u" || env["CARGO_TARGET_DIR"] != "/t" {
		t.Fatalf("merged env = %v", env)
	}
	if strings.Contains(strings.Join(merged, "\n"), "PATH=/old") {
		t.Errorf("a duplicate PATH survived: %v", merged)
	}
	for _, entry := range merged {
		if entry == "ODD" {
			return
		}
	}
	t.Errorf("an entry without = was dropped: %v", merged)
}

func envLookup(env []string) map[string]string {
	out := map[string]string{}
	for _, entry := range env {
		key, value, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		out[key] = value
	}
	return out
}

// The native-windows job must stay free of POSIX shell dependencies (issue
// #245): no `shell: bash`, no bash invocation, no `package-native-windows.sh`,
// and no zip/unzip/grep in its steps. YAML comments are excluded: the job's own
// comment names `bash` to explain why it is not used.
func TestReleaseWorkflowWindowsPackagingNeedsNoPOSIXShell(t *testing.T) {
	if _, err := os.Stat("../../scripts/package-native-windows.sh"); !os.IsNotExist(err) {
		t.Errorf("scripts/package-native-windows.sh still exists; the packaging path is the Go driver")
	}
	body, err := os.ReadFile("../../.github/workflows/release.yml")
	if err != nil {
		t.Fatal(err)
	}
	job := stripComments(jobBlock(t, string(body), "native-windows"))
	for _, banned := range []string{
		"shell: bash", "bash.exe", "bin/bash", "$bash", "package-native-windows.sh",
		"bash ", "sh -c", "bash -c",
	} {
		if strings.Contains(job, banned) {
			t.Errorf("native-windows still mentions %q:\n%s", banned, job)
		}
	}
	tools := regexp.MustCompile(`(?:^|[^A-Za-z0-9._-])(zip|unzip|grep|sed|awk|file)(?:[ \t]|$)`)
	if match := tools.FindString(job); match != "" {
		t.Errorf("native-windows calls a POSIX tool %q", strings.TrimSpace(match))
	}
	for _, want := range []string{
		"shell: pwsh",
		"go run ./scripts/native-client-package package",
	} {
		if !strings.Contains(job, want) {
			t.Errorf("native-windows lost %q:\n%s", want, job)
		}
	}
	// The macOS job may keep its scripts: only the Windows path is the promise.
	if mac := jobBlock(t, string(body), "native-macos"); !strings.Contains(mac, "package-native.sh") {
		t.Errorf("the macOS job no longer runs package-native.sh; the jobBlock parser is wrong")
	}
}

// stripComments drops whole-line YAML comments (`# ...`), keeping inline values.
func stripComments(block string) string {
	var b strings.Builder
	for _, line := range strings.Split(block, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		b.WriteString(line)
		b.WriteString("\n")
	}
	return b.String()
}

// jobBlock returns the YAML block of a top-level job (two-space key to the next
// two-space key).
func jobBlock(t *testing.T, workflow, name string) string {
	t.Helper()
	lines := strings.Split(workflow, "\n")
	start := -1
	key := regexp.MustCompile(`^  ([A-Za-z0-9_-]+):\s*$`)
	next := regexp.MustCompile(`^  [A-Za-z0-9_-]+:\s*$`)
	for i, line := range lines {
		if key.MatchString(line) && strings.TrimSpace(line) == name+":" {
			start = i
			continue
		}
		if start >= 0 && i > start && next.MatchString(line) {
			return strings.Join(lines[start:i], "\n")
		}
	}
	if start >= 0 {
		return strings.Join(lines[start:], "\n")
	}
	t.Fatalf("job %q not found", name)
	return ""
}
