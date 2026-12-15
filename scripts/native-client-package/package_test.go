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
}

func newPackageRecorder(t *testing.T, appDir string) *packageRecorder {
	t.Helper()
	return &packageRecorder{
		t:      t,
		envs:   map[string][]string{},
		appDir: appDir,
		host:   "x86_64-pc-windows-msvc",
		nshVer: "nsh 0.9.0\n",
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
	wantRustbin := filepath.Join("/rust/sysroot", "lib", "rustlib", "1.100.1-"+rec.host, "bin")
	parts := strings.Split(envMap["PATH"], string(os.PathListSeparator))
	if len(parts) < 2 || parts[0] != wantRustbin || parts[1] != cargoBin {
		t.Errorf("PATH does not lead with the rustlib bin and the rustup proxies: %q", envMap["PATH"])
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
	if err == nil || !strings.Contains(err.Error(), "0.9.x is required") {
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
