package durable

import (
	"encoding/json"
	"runtime"
	"strings"
	"testing"
)

// The four payloads below are the two attack shapes × the two entry points this
// package owns:
//
//   - a tool-declared schema (Tool.Parameters / Tool.StructuredOutputSchema),
//     compiled by santhosh-tekuri/jsonschema, whose objCompiler.numVal expands
//     const/minimum/maximum with big.Rat at compile time;
//   - a value being validated (model arguments / a tool's structuredOutput),
//     compared by validator.numValidate, which builds a big.Rat from the
//     instance number.
//
// Each builder pads a real-shaped document to exactly payloadBytes (213, the
// size of the issue's reference payload) with a benign string member, and every
// test asserts the resulting byte count, so a later edit cannot silently shrink
// the payload into an 8-byte stub that proves nothing.
const payloadBytes = 213

// padToPayload pads document until it is exactly payloadBytes long.
func padToPayload(t *testing.T, document string) json.RawMessage {
	t.Helper()
	pad := payloadBytes - len(document)
	if pad < 0 {
		t.Fatalf("document is %d bytes, cannot shrink to %d", len(document), payloadBytes)
	}
	padded := document + strings.Repeat(" ", pad)
	if len(padded) != payloadBytes {
		t.Fatalf("payload is %d bytes, want %d", len(padded), payloadBytes)
	}
	return json.RawMessage(padded)
}

// benignToolSchema accepts the payload shapes above without a hostile literal,
// so the instance-side tests prove the refusal comes from the value, not from
// the schema.
const benignToolSchema = `{"type":"object","properties":{"path":{"type":"string"},"note":{"type":"string"},"offset":{"type":"number","maximum":100},"summary":{"type":"string"},"score":{"type":"number","maximum":100}},"required":[]}`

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

// assertBoundedRefusal is the shared assertion: the answer is a non-empty
// refusal, its text is under 1KB, it names the literal, and it did not cost an
// expansion.
func assertBoundedRefusal(t *testing.T, message string, allocation uint64) {
	t.Helper()
	if message == "" {
		t.Fatal("the amplifying literal must be refused")
	}
	if len(message) >= 1<<10 {
		t.Fatalf("error text is %d bytes (limit %d): it must not carry the literal's expansion",
			len(message), 1<<10)
	}
	if allocation > 64<<10 {
		t.Fatalf("refusing the 213-byte payload allocated %d bytes (budget %d); jsonschema's big.Rat must not run",
			allocation, 64<<10)
	}
	if !strings.Contains(message, "1e999999") {
		t.Fatalf("error must name the refused literal, got %q", message)
	}
	t.Logf("refused in %d allocated bytes with a %d-byte error: %s", allocation, len(message), message)
}

// TestToolParametersSchemaWithAmplifyingLiteralIsRefused is the compile-time
// half for tool arguments: a plugin-declared Parameters document with
// "minimum":1e999999 used to allocate ~3.9MB inside objCompiler.numVal.
func TestToolParametersSchemaWithAmplifyingLiteralIsRefused(t *testing.T) {
	payload := padToPayload(t, `{"type":"object","properties":{"path":{"type":"string","description":"x"},"offset":{"type":"number","minimum":1e999999}},"required":["path","offset"]}`)
	tool := &Tool{Name: "plugin", Parameters: payload}
	var message string
	allocation := measureAllocation(t, func() {
		_, err := validateToolArguments(tool, json.RawMessage(`{"path":"a","offset":1}`))
		if err != nil {
			message = err.Error()
		}
	})
	assertBoundedRefusal(t, message, allocation)
	if !strings.Contains(message, "tool schema") {
		t.Fatalf("the refusal must be attributed to the tool schema, got %q", message)
	}
}

// TestToolArgumentsWithAmplifyingLiteralAreRefused is the validate-time half:
// a model-authored argument carrying 1e999999 used to allocate ~11MB inside
// validator.numValidate while the library reported a harmless-looking "got ∞".
func TestToolArgumentsWithAmplifyingLiteralAreRefused(t *testing.T) {
	payload := padToPayload(t, `{"path":"internal/durable/tool.go","note":"x","offset":1e999999}`)
	tool := &Tool{Name: "read", Parameters: json.RawMessage(benignToolSchema)}
	// Warm the schema cache so the measurement is the refusal, not the compile
	// of the benign schema's first use.
	if _, err := validateToolArguments(tool, json.RawMessage(`{"path":"a","offset":1}`)); err != nil {
		t.Fatalf("the benign schema must accept a benign argument: %v", err)
	}
	var message string
	allocation := measureAllocation(t, func() {
		_, err := validateToolArguments(tool, payload)
		if err != nil {
			message = err.Error()
		}
	})
	assertBoundedRefusal(t, message, allocation)
	if !strings.Contains(message, "arguments") {
		t.Fatalf("the refusal must be attributed to the arguments, got %q", message)
	}
}

// TestStructuredOutputSchemaWithAmplifyingLiteralIsRefused is the compile-time
// half for tool results: StructuredOutputSchema is written by the same plugin
// author, and its keywords reach the same objCompiler.numVal.
func TestStructuredOutputSchemaWithAmplifyingLiteralIsRefused(t *testing.T) {
	payload := padToPayload(t, `{"type":"object","properties":{"summary":{"type":"string","title":"x"},"score":{"type":"number","maximum":1e999999}},"required":["summary","score"]}`)
	tool := &Tool{Name: "plugin", StructuredOutputSchema: payload}
	var message string
	allocation := measureAllocation(t, func() {
		message = structuredOutputError(tool, ToolResult{StructuredOutput: json.RawMessage(`{"summary":"a","score":1}`)})
	})
	assertBoundedRefusal(t, message, allocation)
	if !strings.Contains(message, "uncompilable structuredOutputSchema") {
		t.Fatalf("the refusal must be attributed to the schema, got %q", message)
	}
}

// TestStructuredOutputValueWithAmplifyingLiteralIsRefused is the validate-time
// half: the value is produced by a tool, and a plugin tool is third-party code.
// The schema is benign, so only the instance number amplifies.
func TestStructuredOutputValueWithAmplifyingLiteralIsRefused(t *testing.T) {
	payload := padToPayload(t, `{"summary":"x","score":1e999999}`)
	tool := &Tool{Name: "plugin", StructuredOutputSchema: json.RawMessage(benignToolSchema)}
	var message string
	allocation := measureAllocation(t, func() {
		message = structuredOutputError(tool, ToolResult{StructuredOutput: payload})
	})
	assertBoundedRefusal(t, message, allocation)
	if !strings.Contains(message, "unbounded number") {
		t.Fatalf("the refusal must name the bounded-number rule, got %q", message)
	}
}

// TestBenignToolSchemasAndValuesStillWork is the direction check: the bound
// must not disturb ordinary tools. Real numeric constraints, including a
// fractional multipleOf and a small minimum, must still compile and validate.
func TestBenignToolSchemasAndValuesStillWork(t *testing.T) {
	tool := &Tool{
		Name: "read",
		Parameters: json.RawMessage(
			`{"type":"object","properties":{"path":{"type":"string"},"offset":{"type":"number","minimum":0,"maximum":1000,"multipleOf":0.5}},"required":["path"]}`),
		StructuredOutputSchema: json.RawMessage(
			`{"type":"object","properties":{"summary":{"type":"string"},"score":{"type":"number","minimum":1e-9,"maximum":1}},"required":["summary"]}`),
	}
	if _, err := validateToolArguments(tool, json.RawMessage(`{"path":"a","offset":12.5}`)); err != nil {
		t.Fatalf("benign arguments must validate: %v", err)
	}
	if message := structuredOutputError(tool, ToolResult{StructuredOutput: json.RawMessage(`{"summary":"a","score":1e-9}`)}); message != "" {
		t.Fatalf("benign structured output must validate, got %q", message)
	}
	// The schema's own rules still apply: an out-of-range offset fails on the
	// maximum, not on the numeric bound.
	if _, err := validateToolArguments(tool, json.RawMessage(`{"path":"a","offset":1001}`)); err == nil {
		t.Fatal("1001 is above the schema's maximum and must be refused")
	} else if strings.Contains(err.Error(), "number literal") {
		t.Fatalf("the range refusal must come from the schema, not the bound: %v", err)
	}
}
