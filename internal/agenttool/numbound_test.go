package agenttool

import (
	"context"
	"encoding/json"
	"runtime"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/agentcore"
)

// pluginSchemaTool is a tool whose declared schema is exactly what a plugin
// author writes in provides.tools[].parameters. The schema here is the attack
// surface: the registry compiles it with santhosh-tekuri/jsonschema, whose
// objCompiler.numVal expands const/minimum/maximum with big.Rat.
type pluginSchemaTool struct{ schema json.RawMessage }

func (p pluginSchemaTool) Name() string            { return "plugin" }
func (p pluginSchemaTool) Description() string     { return "plugin tool" }
func (p pluginSchemaTool) Schema() json.RawMessage { return p.schema }
func (p pluginSchemaTool) ExecutionMode() agentcore.ToolExecutionMode {
	return agentcore.ToolExecutionParallel
}
func (p pluginSchemaTool) Execute(context.Context, string, json.RawMessage, agentcore.ToolUpdateFunc) (agentcore.AgentToolResult, error) {
	return agentcore.AgentToolResult{}, nil
}

// amplifyingSchema is a plugin-declared schema padded to payloadBytes with the
// hostile literal in `minimum` — exactly the keyword objCompiler.numVal expands
// at compile time.
func amplifyingSchema(t *testing.T) json.RawMessage {
	t.Helper()
	return padToPayload(t, `{"type":"object","properties":{"description":{"type":"string","title":"x"},"query":{"type":"string"},"n":{"type":"number","minimum":1e999999}},"required":["query","n"]}`)
}

// amplifyingArguments is an argument object padded to payloadBytes whose only
// hostile bytes are the instance number. The schema is benign, so the
// amplification is validator.numValidate comparing the value with `maximum`.
func amplifyingArguments(t *testing.T) json.RawMessage {
	t.Helper()
	return padToPayload(t, `{"description":"x","query":"weekly report","n":1e999999}`)
}

// padToPayload pads document until it is exactly payloadBytes long. The pad is
// insignificant JSON whitespace, so the document keeps its real shape while the
// total is the size the issue measured.
const payloadBytes = 213

func padToPayload(t *testing.T, document string) json.RawMessage {
	t.Helper()
	pad := payloadBytes - len(document)
	if pad < 0 {
		t.Fatalf("document is %d bytes, cannot shrink to %d", len(document), payloadBytes)
	}
	padded := json.RawMessage(document + strings.Repeat(" ", pad))
	if len(padded) != payloadBytes {
		t.Fatalf("payload is %d bytes, want %d", len(padded), payloadBytes)
	}
	return padded
}

// measureAllocation reports one call's own allocated bytes.
func measureAllocation(t *testing.T, run func()) uint64 {
	t.Helper()
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	run()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// TestPluginSchemaWithAmplifyingLiteralIsRefused is the schema half. A 213-byte
// plugin-declared schema carrying "minimum":1e999999 used to reach
// objCompiler.numVal and allocate ~3.9MB before any argument was validated;
// the bound must refuse it at Register with a short error.
func TestPluginSchemaWithAmplifyingLiteralIsRefused(t *testing.T) {
	schema := amplifyingSchema(t)
	const errorLimit = 1 << 10
	const allocationBudget = 64 << 10

	registry := NewToolRegistry()
	var err error
	allocation := measureAllocation(t, func() {
		err = registry.Register(pluginSchemaTool{schema: schema})
	})
	if err == nil {
		t.Fatal("a plugin schema carrying 1e999999 must be refused")
	}
	if allocation > allocationBudget {
		t.Fatalf("refusing the 213-byte schema allocated %d bytes (budget %d); jsonschema's big.Rat must not run",
			allocation, allocationBudget)
	}
	if len(err.Error()) >= errorLimit {
		t.Fatalf("error text is %d bytes (limit %d)", len(err.Error()), errorLimit)
	}
	for _, want := range []string{"plugin", "1e999999"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error must name %q, got %q", want, err)
		}
	}
	t.Logf("refused the %d-byte schema in %d allocated bytes with a %d-byte error: %s",
		len(schema), allocation, len(err.Error()), err)
}

// TestArgumentsWithAmplifyingLiteralAreRefused is the instance half. The
// schema is benign (a plain `maximum`), so the only hostile bytes are the
// arguments; jsonschema's numValidate expanded them into ~3.1MB while the
// library's own message reported a harmless "got ∞".
func TestArgumentsWithAmplifyingLiteralAreRefused(t *testing.T) {
	arguments := amplifyingArguments(t)
	registry := NewToolRegistry()
	if err := registry.Register(pluginSchemaTool{schema: json.RawMessage(
		`{"type":"object","properties":{"description":{"type":"string"},"query":{"type":"string"},"n":{"type":"number","maximum":100}},"required":["query","n"]}`,
	)}); err != nil {
		t.Fatalf("the benign schema must register: %v", err)
	}

	const errorLimit = 1 << 10
	const allocationBudget = 64 << 10
	var errs []FieldError
	allocation := measureAllocation(t, func() {
		errs = registry.Validate("plugin", arguments)
	})
	if len(errs) == 0 {
		t.Fatal("arguments carrying 1e999999 must be refused")
	}
	if allocation > allocationBudget {
		t.Fatalf("refusing the 213-byte arguments allocated %d bytes (budget %d); jsonschema's big.Rat must not run",
			allocation, allocationBudget)
	}
	message := errs[0].Message
	if len(message) >= errorLimit {
		t.Fatalf("error text is %d bytes (limit %d)", len(message), errorLimit)
	}
	if !strings.Contains(message, "1e999999") {
		t.Fatalf("error must name the refused literal, got %q", message)
	}
	t.Logf("refused the %d-byte arguments in %d allocated bytes with a %d-byte error: %s",
		len(arguments), allocation, len(message), message)
}

// TestBenignPluginSchemaAndArgumentsStillWork is the direction check: the bound
// must not break the ordinary plugin tool. A schema with real numeric
// constraints and arguments that satisfy them must register and validate.
func TestBenignPluginSchemaAndArgumentsStillWork(t *testing.T) {
	registry := NewToolRegistry()
	if err := registry.Register(pluginSchemaTool{schema: json.RawMessage(
		`{"type":"object","properties":{"query":{"type":"string"},"n":{"type":"number","minimum":0,"maximum":1000,"multipleOf":0.5},"ratio":{"type":"number","minimum":1e-9}},"required":["query","n"]}`,
	)}); err != nil {
		t.Fatalf("a benign plugin schema must register: %v", err)
	}
	if errs := registry.Validate("plugin", json.RawMessage(`{"query":"hi","n":42,"ratio":1e-9}`)); len(errs) != 0 {
		t.Fatalf("benign arguments must validate, got %+v", errs)
	}
	// A truly out-of-range value still fails on the schema's own rule, not on
	// the bound: the bound is about cost, not about re-implementing maximum.
	errs := registry.Validate("plugin", json.RawMessage(`{"query":"hi","n":1001}`))
	if len(errs) == 0 {
		t.Fatal("1001 is above the schema's maximum and must be refused")
	}
	if strings.Contains(errs[0].Message, "number literal") {
		t.Fatalf("the range refusal must come from the schema, not the bound: %q", errs[0].Message)
	}
}
