package harnessext

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/deskcu"
	"github.com/jixoai/keel/internal/pluginpkg"
)

// TestSidecarSuppliedEnvIsScopedToDeclaredNames pins the host-resolution path
// the Desk adapter uses: Keel supplies the endpoint and token *file path* only
// to a manifest that declares those names, and an undeclared supplied value
// never reaches the child environment.
func TestSidecarSuppliedEnvIsScopedToDeclaredNames(t *testing.T) {
	loader := NewSidecarLoader(SidecarOptions{
		BaseEnv: []string{
			"DESK_CU_TOKEN_FILE=stale-process-value",
			"KEEL_TEST_HOST_SECRET=must-not-arrive",
		},
		SuppliedEnv: map[string]string{
			"DESK_CU_ENDPOINT":      "http://127.0.0.1:51342",
			"DESK_CU_TOKEN_FILE":    `C:\Users\owner\AppData\desk\keel-token`,
			"DESK_CU_TASK_ID":       "task-20261219-001/wechat",
			"UNDECLARED_SUPPLIED":   "must-not-arrive",
			"KEEL_TEST_HOST_SECRET": "also-not-declared",
		},
	})
	pkg := pluginpkg.Package{Dir: t.TempDir()}
	manifest := &pluginpkg.Manifest{
		ID:      "keel.computer-use",
		Version: "1.0.0",
		Entry: pluginpkg.Entry{Env: []string{
			"DESK_CU_ENDPOINT", "DESK_CU_TOKEN_FILE", "DESK_CU_TASK_ID",
		}},
	}
	env := loader.environment(pkg, manifest, nil, nil)
	for _, want := range []string{
		"DESK_CU_ENDPOINT=http://127.0.0.1:51342",
		`DESK_CU_TOKEN_FILE=C:\Users\owner\AppData\desk\keel-token`,
		"DESK_CU_TASK_ID=task-20261219-001/wechat",
	} {
		if !contains(env, want) {
			t.Fatalf("supplied value %q missing from %v", want, env)
		}
	}
	if contains(env, "DESK_CU_TOKEN_FILE=stale-process-value") {
		t.Fatalf("the process value shadowed the host-resolved token path: %v", env)
	}
	for _, forbidden := range []string{"UNDECLARED_SUPPLIED", "KEEL_TEST_HOST_SECRET"} {
		if envHasPrefix(env, forbidden+"=") {
			t.Fatalf("undeclared supplied name %s reached the child environment: %v", forbidden, env)
		}
	}
	// The token value is never one of the supplied names.
	for _, entry := range env {
		if strings.Contains(entry, "dcu1_") || strings.Contains(entry, "test-only-direct-secret") {
			t.Fatalf("a token value reached the child environment: %s", entry)
		}
	}
}

func envHasPrefix(env []string, prefix string) bool {
	for _, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			return true
		}
	}
	return false
}

func TestSidecarCUIdentityInjectionBoundary(t *testing.T) {
	t.Setenv(deskcu.EnvTaskID, "")
	ctx := deskcu.WithTaskID(context.Background(), "task/app")
	args := json.RawMessage(`{"command":{"name":"act.vision.click","x":1,"y":2},"timeoutMs":15000}`)

	// Only the official Desk-adapter tool is touched.
	if _, changed, err := applyCUCommandIdentity(ctx, true, "demo.sidecar", "computer_use", args, "call-1"); err != nil || changed {
		t.Fatalf("a non-CU plugin was modified: changed=%v err=%v", changed, err)
	}
	if _, changed, err := applyCUCommandIdentity(ctx, true, "keel.computer-use", "computer_status", args, "call-1"); err != nil || changed {
		t.Fatalf("a status probe was modified: changed=%v err=%v", changed, err)
	}
	if _, changed, err := applyCUCommandIdentity(ctx, false, "keel.computer-use", "computer_use", args, "call-1"); err != nil || changed {
		t.Fatalf("the legacy core path was modified: changed=%v err=%v", changed, err)
	}

	injected, changed, err := applyCUCommandIdentity(ctx, true, "keel.computer-use", "computer_use", args, "call-1")
	if err != nil || !changed {
		t.Fatalf("injection changed=%v err=%v", changed, err)
	}
	var document struct {
		Command map[string]any `json:"command"`
	}
	if err := json.Unmarshal(injected, &document); err != nil {
		t.Fatal(err)
	}
	if document.Command["task_id"] != "task/app" {
		t.Fatalf("task_id = %v", document.Command["task_id"])
	}
	key, _ := document.Command["idempotency_key"].(string)
	if !deskcu.ValidIdempotencyKey(key) {
		t.Fatalf("idempotency_key = %q", key)
	}
	// The retry of the same logical call (same tool-call id) keeps the key.
	retry, _, err := applyCUCommandIdentity(ctx, true, "keel.computer-use", "computer_use", args, "call-1")
	if err != nil {
		t.Fatal(err)
	}
	var retried struct {
		Command map[string]any `json:"command"`
	}
	if err := json.Unmarshal(retry, &retried); err != nil {
		t.Fatal(err)
	}
	if retried.Command["idempotency_key"] != key {
		t.Fatalf("retry key changed: %v -> %v", key, retried.Command["idempotency_key"])
	}
}

// TestSidecarCUIdentityLegacyCoreStripsExtensionFields proves a rollback to a
// non-Desk core never forwards the Desk-only fields, even when the model (or an
// earlier prompt) supplied them.
func TestSidecarCUIdentityLegacyCoreStripsExtensionFields(t *testing.T) {
	t.Setenv(deskcu.EnvTaskID, "env-task/app")
	args := json.RawMessage(`{"command":{"name":"act.vision.click","x":1,"y":2,"task_id":"model-task/app","idempotency_key":"caller-key-123"},"timeoutMs":15000}`)
	stripped, changed, err := applyCUCommandIdentity(context.Background(), false, "keel.computer-use", "computer_use", args, "call-1")
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	var document struct {
		Command map[string]any `json:"command"`
	}
	if err := json.Unmarshal(stripped, &document); err != nil {
		t.Fatal(err)
	}
	if _, present := document.Command["task_id"]; present {
		t.Fatalf("legacy core received task_id: %s", stripped)
	}
	if _, present := document.Command["idempotency_key"]; present {
		t.Fatalf("legacy core received idempotency_key: %s", stripped)
	}
	if document.Command["x"] != float64(1) {
		t.Fatalf("stripping corrupted the command: %s", stripped)
	}
	// A non-CU tool is never rewritten.
	if _, changed, err := applyCUCommandIdentity(context.Background(), false, "demo.sidecar", "computer_use", args, "call-1"); err != nil || changed {
		t.Fatalf("a non-CU plugin was modified: changed=%v err=%v", changed, err)
	}
}

// TestSidecarCUIdentityFailClosedLeavesCommandUntouched proves Keel does not
// fabricate a task id: with no command/context/environment identity the
// adapter is the one that reports INVALID_ARGS/task_id_required.
func TestSidecarCUIdentityFailClosedLeavesCommandUntouched(t *testing.T) {
	t.Setenv(deskcu.EnvTaskID, "")
	args := json.RawMessage(`{"command":{"name":"act.vision.key","key":"Enter"}}`)
	injected, changed, err := applyCUCommandIdentity(context.Background(), true, "keel.computer-use", "computer_use", args, "call-1")
	if err != nil || changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if string(injected) != string(args) {
		t.Fatalf("command was rewritten: %s", injected)
	}
}
