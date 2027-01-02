//go:build !windows

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// seedResetTargets creates the control file, its SQLite sidecars and the
// tenant directory so a test can assert whether resetDatabase removed them.
func seedResetTargets(t *testing.T, dir, name string) (control string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create target dir %s: %v", dir, err)
	}
	control = filepath.Join(dir, name)
	for _, p := range []string{control, control + "-wal", control + "-shm"} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatalf("seed %s: %v", p, err)
		}
	}
	if err := os.MkdirAll(control+".tenants", 0o755); err != nil {
		t.Fatalf("seed tenants dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(control+".tenants", "tenant.db"), []byte("x"), 0o644); err != nil {
		t.Fatalf("seed tenant file: %v", err)
	}
	return control
}

func assertTargetsRemoved(t *testing.T, control string) {
	t.Helper()
	for _, p := range []string{control, control + "-wal", control + "-shm", control + ".tenants"} {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Fatalf("%s still exists after resetDatabase (err=%v)", p, err)
		}
	}
}

func assertTargetsPresent(t *testing.T, control string) {
	t.Helper()
	for _, p := range []string{control, control + "-wal", control + "-shm", filepath.Join(control+".tenants", "tenant.db")} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s was removed although resetDatabase refused: %v", p, err)
		}
	}
}

func TestResetDatabaseAcceptsDedicatedNames(t *testing.T) {
	cases := []struct {
		name string
		file string
		dsn  func(dir string) string
	}{
		{"wrapper name keel_g5_chaos_e2e.db", "keel_g5_chaos_e2e.db", func(d string) string { return "sqlite:" + filepath.Join(d, "keel_g5_chaos_e2e.db") }},
		{"test marker", "unit_test.db", func(d string) string { return "sqlite:" + filepath.Join(d, "unit_test.db") }},
		{"chaos marker", "chaos.db", func(d string) string { return "sqlite:" + filepath.Join(d, "chaos.db") }},
		{"e2e marker", "keel-e2e.db", func(d string) string { return "sqlite:" + filepath.Join(d, "keel-e2e.db") }},
		{"smoke marker", "smoke.db", func(d string) string { return "sqlite:" + filepath.Join(d, "smoke.db") }},
		{"uppercase marker", "KEEL_E2E.DB", func(d string) string { return "sqlite:" + filepath.Join(d, "KEEL_E2E.DB") }},
		{"triple slash sqlite uri", "keel_g5_chaos_e2e.db", func(d string) string {
			return "sqlite:///" + strings.TrimPrefix(filepath.Join(d, "keel_g5_chaos_e2e.db"), "/")
		}},
		{"leading and trailing spaces", "keel_g5_chaos_e2e.db", func(d string) string { return "  sqlite:" + filepath.Join(d, "keel_g5_chaos_e2e.db") + "  " }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "keel_g5_chaos_data")
			control := seedResetTargets(t, dir, tc.file)
			if err := resetDatabase(context.Background(), tc.dsn(dir)); err != nil {
				t.Fatalf("resetDatabase(%q) = %v, want nil", tc.dsn(dir), err)
			}
			assertTargetsRemoved(t, control)
			// The parent directory stays so a runtime can create the fresh file.
			if st, err := os.Stat(dir); err != nil || !st.IsDir() {
				t.Fatalf("parent directory %s missing after reset (err=%v)", dir, err)
			}
		})
	}
}

func TestResetDatabaseRejectsNonDedicatedNames(t *testing.T) {
	cases := []struct {
		name string
		file string
	}{
		{"generic runtime.db", "runtime.db"},
		// The #790 root cause: a dedicated parent directory does not make the
		// control file dedicated — the guard checks only the base name.
		{"generic runtime.db inside dedicated dir", "runtime.db"},
		{"plain keel.db", "keel.db"},
		{"plain data.db", "data.db"},
		{"no extension", "runtime"},
		{"dotfile", ".db"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "keel_g5_chaos_e2e")
			control := seedResetTargets(t, dir, tc.file)
			dsn := "sqlite:" + control
			err := resetDatabase(context.Background(), dsn)
			if err == nil {
				t.Fatalf("resetDatabase(%q) = nil, want refusal for non-dedicated %q", dsn, tc.file)
			}
			if !strings.Contains(err.Error(), "must look dedicated") {
				t.Fatalf("resetDatabase(%q) error = %v, want the dedicated-name refusal", dsn, err)
			}
			assertTargetsPresent(t, control)
		})
	}
}

// TestResetDatabaseRefusesGenericFileInDedicatedDirectory pins the exact
// nightly Chaos failure (#790): the wrapper's data directory was named
// keel_g5_chaos_e2e but the control file was runtime.db, which resetDatabase
// refused before any runtime started.
func TestResetDatabaseRefusesGenericFileInDedicatedDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "keel_g5_chaos_e2e", "keel-g5-chaos-data-keel_g5_chaos_e2e")
	if !strings.Contains(dir, "chaos") || !strings.Contains(dir, "e2e") {
		t.Fatalf("test directory %q must carry dedicated markers: the guard checks the base name only", dir)
	}
	dsn := "sqlite:" + filepath.Join(dir, "runtime.db")
	err := resetDatabase(context.Background(), dsn)
	if err == nil {
		t.Fatalf("resetDatabase(%q) = nil, want refusal: a dedicated directory must not admit runtime.db", dsn)
	}
	if !strings.Contains(err.Error(), `"`) || !strings.Contains(err.Error(), "runtime.db") {
		t.Fatalf("refusal error %q must name the offending file runtime.db", err.Error())
	}
}

func TestResetDatabaseRejectsNonSQLiteDSNs(t *testing.T) {
	cases := []struct {
		name string
		dsn  string
		want string
	}{
		{"postgres uri", "postgres://user:pw@localhost:5432/keel_e2e", "refusing PostgreSQL DSN"},
		{"postgresql uri", "postgresql://user:pw@localhost:5432/keel_e2e", "refusing PostgreSQL DSN"},
		{"empty", "", "want a sqlite:<path> DSN"},
		{"bare path", "/tmp/keel_g5_chaos_e2e/keel_g5_chaos_e2e.db", "want a sqlite:<path> DSN"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := resetDatabase(context.Background(), tc.dsn)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("resetDatabase(%q) = %v, want error containing %q", tc.dsn, err, tc.want)
			}
		})
	}
}

// TestRunbookChaosExampleUsesDedicatedControlFile pins the documented manual
// chaos command (#790): the RUNBOOK example must hand cmd/chaos a dedicated
// control file name, never a generic runtime.db the reset guard refuses.
func TestRunbookChaosExampleUsesDedicatedControlFile(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(root, "docs", "RUNBOOK.md"))
	if err != nil {
		t.Fatalf("read RUNBOOK: %v", err)
	}
	var dsn string
	for _, line := range strings.Split(string(raw), "\n") {
		if !strings.Contains(line, "keel-chaos") || !strings.Contains(line, "-dsn") {
			continue
		}
		m := regexp.MustCompile(`-dsn\s+'([^']+)'`).FindStringSubmatch(line)
		if m == nil {
			t.Fatalf("RUNBOOK chaos example line has -dsn but no quoted value:\n%s", line)
		}
		dsn = m[1]
		break
	}
	if dsn == "" {
		t.Fatal("RUNBOOK chaos example with -dsn not found")
	}
	if !strings.HasPrefix(dsn, "sqlite:") {
		t.Fatalf("RUNBOOK chaos DSN %q must be a sqlite:<path> DSN", dsn)
	}
	path := strings.TrimPrefix(dsn, "sqlite:")
	base := filepath.Base(path)
	if base == "runtime.db" {
		t.Fatalf("RUNBOOK chaos DSN %q uses the generic runtime.db the reset guard refuses", dsn)
	}
	// Prove the documented base name passes the guard without touching the
	// documented path: reset a copy with the same base in a temp directory.
	copyPath := filepath.Join(t.TempDir(), base)
	if err := resetDatabase(context.Background(), "sqlite:"+copyPath); err != nil {
		t.Fatalf("RUNBOOK chaos DSN %q: resetDatabase(%q) = %v, want nil", dsn, copyPath, err)
	}
}

// runChaosConfig runs the wrapper's --print-config mode (guards only: no
// build, no runtime, no port) with extra environment values.
func runChaosConfig(t *testing.T, env ...string) (string, error) {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	script := filepath.Join(root, "scripts", "acceptance-g5-chaos.sh")
	cmd := exec.Command("bash", script, "--print-config")
	cmd.Dir = root
	// Drop any KEEL_G5_* inherited from the caller so each case controls the
	// wrapper environment deterministically (no duplicate env keys).
	base := make([]string, 0, len(os.Environ()))
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "KEEL_G5_") {
			base = append(base, kv)
		}
	}
	cmd.Env = append(base, env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func configValue(t *testing.T, out, key string) string {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, key+"=") {
			return strings.TrimPrefix(line, key+"=")
		}
	}
	t.Fatalf("--print-config output missing %s=:\n%s", key, out)
	return ""
}

// TestWrapperDSNPassesResetGuard proves the wrapper and the harness agree: the
// script's resolved DSN names a dedicated control file and resetDatabase
// accepts it (and resets it). Before #790 the script printed runtime.db and the
// harness refused it on startup.
func TestWrapperDSNPassesResetGuard(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "wrapper-data")
	out, err := runChaosConfig(t, "KEEL_G5_CHAOS_DATA_DIR="+dir, "KEEL_G5_CHAOS_DB=")
	if err != nil {
		t.Fatalf("--print-config failed: %v\n%s", err, out)
	}
	db := configValue(t, out, "database")
	controlFile := configValue(t, out, "control_file")
	dsn := configValue(t, out, "dsn")
	if db != "keel_g5_chaos_e2e" {
		t.Fatalf("database=%q, want keel_g5_chaos_e2e", db)
	}
	if want := filepath.Join(dir, "keel_g5_chaos_e2e.db"); controlFile != want {
		t.Fatalf("control_file=%q, want %q", controlFile, want)
	}
	if want := "sqlite:" + filepath.Join(dir, "keel_g5_chaos_e2e.db"); dsn != want {
		t.Fatalf("dsn=%q, want %q", dsn, want)
	}
	basename := filepath.Base(strings.TrimPrefix(dsn, "sqlite:"))
	if !strings.Contains(basename, "chaos") || !strings.Contains(basename, "e2e") {
		t.Fatalf("control file base name %q must carry dedicated markers", basename)
	}
	// The exact DSN the wrapper hands to cmd/chaos must pass the guard.
	control := seedResetTargets(t, dir, "keel_g5_chaos_e2e.db")
	if err := resetDatabase(context.Background(), dsn); err != nil {
		t.Fatalf("resetDatabase(%q) = %v, want nil: the wrapper's DSN must pass the guard", dsn, err)
	}
	assertTargetsRemoved(t, control)
}

// TestWrapperRejectsNonDedicatedDatabaseName confirms the shell interlock fails
// closed before any build or harness launch when the database name does not
// look dedicated or tries to escape the data directory.
func TestWrapperRejectsNonDedicatedDatabaseName(t *testing.T) {
	cases := []string{"runtime", "runtime.db", "keel", "keel_g5_accept", "../chaos", "nested/chaos", "   ", "keel_chaos_e2e.db"}
	for _, db := range cases {
		t.Run(db, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "wrapper-data")
			out, err := runChaosConfig(t,
				"KEEL_G5_CHAOS_DB="+db,
				"KEEL_G5_CHAOS_DATA_DIR="+dir,
				// Subscale accepts the non-formal duration; the guard must fire
				// independently of the formal-gate checks.
				"KEEL_G5_ALLOW_SUBSCALE=1",
				"KEEL_G5_CHAOS_DURATION=60s",
				"KEEL_G5_CHAOS_KILL_EVERY=15s",
			)
			if err == nil {
				t.Fatalf("--print-config accepted non-dedicated KEEL_G5_CHAOS_DB=%q:\n%s", db, out)
			}
			if !strings.Contains(out, "G5 CHAOS FATAL: refusing database") {
				t.Fatalf("refusal output for %q missing the FATAL guard line:\n%s", db, out)
			}
			if strings.Contains(out, "dsn=") {
				t.Fatalf("refused run must not print a resolved dsn:\n%s", out)
			}
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Fatalf("refused run created data directory %s", dir)
			}
		})
	}
}

// TestWrapperConfigKeepsFormalGate: --print-config still enforces the formal
// 600s/30s rule unless subscale is explicitly allowed.
func TestWrapperConfigRefusesSubscaleWithoutOptIn(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "wrapper-data")
	out, err := runChaosConfig(t,
		"KEEL_G5_CHAOS_DATA_DIR="+dir,
		"KEEL_G5_CHAOS_DB=",
		"KEEL_G5_ALLOW_SUBSCALE=0",
		"KEEL_G5_CHAOS_DURATION=60s",
		"KEEL_G5_CHAOS_KILL_EVERY=15s",
	)
	if err == nil {
		t.Fatalf("--print-config accepted subscale without KEEL_G5_ALLOW_SUBSCALE=1:\n%s", out)
	}
	if !strings.Contains(out, "formal chaos requires 600s") {
		t.Fatalf("subscale refusal missing formal-gate line:\n%s", out)
	}
}
