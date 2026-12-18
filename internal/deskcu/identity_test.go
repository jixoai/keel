package deskcu

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func injectArgs(t *testing.T, ctx context.Context, args string, callID string) (map[string]any, bool) {
	t.Helper()
	injected, changed, err := InjectToolArguments(ctx, json.RawMessage(args), callID)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(injected, &decoded); err != nil {
		t.Fatal(err)
	}
	command, _ := decoded["command"].(map[string]any)
	if command == nil {
		t.Fatalf("injected arguments lost the command object: %s", injected)
	}
	return command, changed
}

func TestInjectIdentityIsStablePerLogicalAction(t *testing.T) {
	t.Setenv(EnvTaskID, "")
	ctx := WithTaskID(context.Background(), "task-20261219-001/wechat")
	args := `{"command":{"name":"act.vision.click","x":100,"y":200,"space":"normalized_1000"},"timeoutMs":15000}`

	first, changed := injectArgs(t, ctx, args, "call-1")
	if !changed {
		t.Fatal("identity was not injected")
	}
	key, _ := first["idempotency_key"].(string)
	if !ValidIdempotencyKey(key) {
		t.Fatalf("idempotency_key = %q", key)
	}
	if first["task_id"] != "task-20261219-001/wechat" {
		t.Fatalf("task_id = %v", first["task_id"])
	}
	// A transport-level retry of the same logical call reuses the same id and
	// therefore the same key.
	second, _ := injectArgs(t, ctx, args, "call-1")
	if second["idempotency_key"] != key {
		t.Fatalf("retry key changed: %v -> %v", key, second["idempotency_key"])
	}
	// A genuinely new logical action gets a different key.
	third, _ := injectArgs(t, ctx, args, "call-2")
	if third["idempotency_key"] == key {
		t.Fatalf("distinct action reused key %q", key)
	}
	if _, present := first["request_id"]; present {
		t.Fatal("the injector must not invent request_id; the adapter derives it from the key")
	}
}

func TestInjectIdentityPreservesExplicitValues(t *testing.T) {
	t.Setenv(EnvTaskID, "env-task/app")
	ctx := WithTaskID(context.Background(), "context-task/app")
	args := `{"command":{"name":"act.vision.type","text":"hi","task_id":"model-task/chat","idempotency_key":"caller-key-123"}}`
	command, changed := injectArgs(t, ctx, args, "call-1")
	if changed {
		t.Fatal("explicit identity was rewritten")
	}
	if command["task_id"] != "model-task/chat" || command["idempotency_key"] != "caller-key-123" {
		t.Fatalf("command = %v", command)
	}
}

func TestInjectIdentityObserveGetsTaskButNoKey(t *testing.T) {
	t.Setenv(EnvTaskID, "")
	ctx := WithTaskID(context.Background(), "task/app")
	command, changed := injectArgs(t, ctx, `{"command":{"name":"observe.capture","mode":"vision"}}`, "call-1")
	if !changed || command["task_id"] != "task/app" {
		t.Fatalf("command = %v", command)
	}
	if _, present := command["idempotency_key"]; present {
		t.Fatal("observe must not carry an idempotency_key")
	}
}

func TestInjectIdentityEnvironmentFallbackAndFailClosed(t *testing.T) {
	t.Setenv(EnvTaskID, "single-task-deploy/app")
	command, changed := injectArgs(t, context.Background(), `{"command":{"name":"act.vision.key","key":"Enter","delivery":"foreground"}}`, "call-9")
	if !changed || command["task_id"] != "single-task-deploy/app" {
		t.Fatalf("environment task id was not injected: %v", command)
	}

	// Without any task identity Keel leaves the command untouched: the Desk
	// adapter must answer INVALID_ARGS/task_id_required (fail closed).
	t.Setenv(EnvTaskID, "")
	command, changed = injectArgs(t, context.Background(), `{"command":{"name":"act.vision.key","key":"Enter"}}`, "call-9")
	if changed {
		t.Fatalf("a task id was fabricated: %v", command)
	}
	if _, present := command["task_id"]; present {
		t.Fatalf("task_id appeared without a source: %v", command)
	}
	if _, present := command["idempotency_key"]; present {
		t.Fatalf("idempotency_key appeared without a task id: %v", command)
	}
}

func TestInjectIdentityLeavesNonCommandShapesAndMetaAlone(t *testing.T) {
	t.Setenv(EnvTaskID, "task/app")
	ctx := WithTaskID(context.Background(), "task/app")
	for _, args := range []string{
		`{}`,
		`{"command":"not-an-object"}`,
		`{"command":{"name":"meta.capabilities"}}`,
		`{"command":{"name":"status"}}`,
		`not json`,
	} {
		injected, changed, err := InjectToolArguments(ctx, json.RawMessage(args), "call-1")
		if err != nil || changed {
			t.Fatalf("%s: changed=%v err=%v", args, changed, err)
		}
		if string(injected) != args {
			t.Fatalf("%s was rewritten to %s", args, injected)
		}
	}
}

func TestInjectIdentityNeverAddsImagePayloads(t *testing.T) {
	t.Setenv(EnvTaskID, "")
	ctx := WithTaskID(context.Background(), "task/app")
	command, _ := injectArgs(t, ctx, `{"command":{"name":"act.vision.click","x":1,"y":2}}`, "call-1")
	raw, err := json.Marshal(command)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "base64") || strings.Contains(string(raw), "image") {
		t.Fatalf("identity injection added image material: %s", raw)
	}
}

func TestInjectIdentityDoesNotMaskMalformedCallerIdentity(t *testing.T) {
	t.Setenv(EnvTaskID, "env-task/app")
	ctx := WithTaskID(context.Background(), "context-task/app")
	for _, args := range []string{
		`{"command":{"name":"act.vision.key","task_id":123}}`,
		`{"command":{"name":"act.vision.key","task_id":"` + strings.Repeat("x", 129) + `"}}`,
		`{"command":{"name":"act.vision.key","task_id":"task/app","idempotency_key":42}}`,
	} {
		injected, changed, err := InjectToolArguments(ctx, json.RawMessage(args), "call-1")
		if err != nil || changed {
			t.Fatalf("%s: changed=%v err=%v", args, changed, err)
		}
		if string(injected) != args {
			t.Fatalf("%s was rewritten to %s", args, injected)
		}
	}
}

func TestInjectIdentityPreservesLargeIntegers(t *testing.T) {
	t.Setenv(EnvTaskID, "")
	ctx := WithTaskID(context.Background(), "task/app")
	injected, changed, err := InjectToolArguments(ctx,
		json.RawMessage(`{"command":{"name":"act.window.focus","window_id":9007199254740993}}`), "call-1")
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if !strings.Contains(string(injected), `"window_id":9007199254740993`) {
		t.Fatalf("an int64 window id was corrupted by re-encoding: %s", injected)
	}
}

func TestDeskAdapterConfigured(t *testing.T) {
	env := func(values map[string]string) func(string) string {
		return func(name string) string { return values[name] }
	}
	for _, tc := range []struct {
		values map[string]string
		want   bool
	}{
		{map[string]string{"KEEL_CU_BIN": "desk-cu"}, true},
		{map[string]string{"KEEL_CU_BIN": `C:\tools\desk-cu.exe`}, true},
		{map[string]string{"KEEL_CU_BIN": "fde2e-cu"}, false},
		// A path that merely mentions desk-cu (old build/backup tree) is not
		// the Desk adapter.
		{map[string]string{"KEEL_CU_BIN": `C:\backup\desk-cu-old\fde2e-cu.exe`}, false},
		{map[string]string{"KEEL_CU_BIN": "/opt/desk-cu-legacy/bin/fde2e-cu"}, false},
		{map[string]string{"KEEL_CU_BIN": "/usr/local/bin/python", "KEEL_CU_ARGS": `["-m","desk_cu.cli"]`}, false},
		{map[string]string{"KEEL_CU_BIN": "/usr/local/bin/python", "KEEL_CU_ARGS": `["/opt/desk-cu-old/run.py"]`}, false},
		// An argv element is data, not the executable: wrappers must opt in.
		{map[string]string{"KEEL_CU_BIN": "node", "KEEL_CU_ARGS": `["C:\\tools\\desk-cu.exe"]`}, false},
		{map[string]string{"KEEL_CU_BIN": "node", "KEEL_CU_ARGS": `["/opt/desk-cu-adapter.mjs"]`}, false},
		{map[string]string{"KEEL_CU_BIN": "node", "KEEL_CU_ARGS": `["--target","/opt/desk-cu"]`}, false},
		{map[string]string{"KEEL_CU_BIN": "node", "KEEL_CU_ADAPTER": "desk"}, true},
		{map[string]string{"KEEL_CU_BIN": "desk-cu", "KEEL_CU_ADAPTER": "fde2e"}, false},
		{map[string]string{"KEEL_CU_BIN": "desk-cu", "KEEL_CU_ARGS": "not-json"}, true},
	} {
		if got := DeskAdapterConfigured(env(tc.values)); got != tc.want {
			t.Fatalf("%v = %v, want %v", tc.values, got, tc.want)
		}
	}
}

func TestStripDeskExtensionFields(t *testing.T) {
	t.Setenv(EnvTaskID, "env-task/app")
	args := `{"command":{"name":"act.vision.click","x":1,"window_id":9007199254740993,"task_id":"model-task/app","idempotency_key":"caller-key-123"},"timeoutMs":15000}`
	stripped, changed, err := StripDeskExtensionFields(json.RawMessage(args))
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if strings.Contains(string(stripped), "task_id") || strings.Contains(string(stripped), "idempotency_key") {
		t.Fatalf("extension fields survived: %s", stripped)
	}
	if !strings.Contains(string(stripped), `"window_id":9007199254740993`) {
		t.Fatalf("stripping corrupted an int64 field: %s", stripped)
	}
	// Nothing to strip: the original bytes are returned.
	clean := `{"command":{"name":"act.vision.click","x":1}}`
	out, changed, err := StripDeskExtensionFields(json.RawMessage(clean))
	if err != nil || changed || string(out) != clean {
		t.Fatalf("clean command rewritten: changed=%v err=%v out=%s", changed, err, out)
	}
	// Non-command shapes are untouched.
	for _, raw := range []string{`{}`, `{"command":"x"}`, `not json`} {
		out, changed, err := StripDeskExtensionFields(json.RawMessage(raw))
		if err != nil || changed || string(out) != raw {
			t.Fatalf("%s rewritten: changed=%v err=%v out=%s", raw, changed, err, out)
		}
	}
}
