package modelprovider

import (
	"encoding/json"
	"runtime"
	"strings"
	"testing"
)

// payloadBytes is the issue's reference payload size. Every payload below is
// padded to exactly this many bytes and the test asserts it, so a later edit
// cannot silently shrink the input into a stub that proves nothing.
const payloadBytes = 213

// padToPayload pads document to exactly payloadBytes with insignificant JSON
// whitespace, keeping the document's real shape.
func padToPayload(t *testing.T, document string) json.RawMessage {
	t.Helper()
	padded := document + strings.Repeat(" ", payloadBytes-len(document))
	if len(padded) != payloadBytes {
		t.Fatalf("payload is %d bytes, want %d", len(padded), payloadBytes)
	}
	return json.RawMessage(padded)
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

// assertBoundedRefusal is the shared assertion: a non-empty refusal under 1KB
// that names the literal and did not cost an expansion.
func assertBoundedRefusal(t *testing.T, err error, allocation uint64) {
	t.Helper()
	if err == nil {
		t.Fatal("the amplifying literal must be refused")
	}
	message := err.Error()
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

// TestInlineConfigSchemaWithAmplifyingLiteralIsRefused covers the inline
// document a plugin writes in its provider type declaration. compileInlineSchema
// hands it to santhosh-tekuri/jsonschema, whose objCompiler.numVal expanded a
// minimum/maximum exponent with big.Rat: the 73-byte document
// {"...":"minimum":1e999999} allocated ~3.9MB here.
func TestInlineConfigSchemaWithAmplifyingLiteralIsRefused(t *testing.T) {
	payload := padToPayload(t, `{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","title":"x","properties":{"budget":{"type":"number","minimum":1e999999}}}`)
	var err error
	allocation := measureAllocation(t, func() {
		err = compileInlineSchema(payload)
	})
	assertBoundedRefusal(t, err, allocation)

	// The same document through the public path: a provider type whose
	// configSchema carries the hostile inline document must fail validation
	// with the invalid-schema code, not hang or allocate megabytes.
	declaration := testProviderType()
	declaration.ConfigSchema = SchemaRef{Inline: payload}
	err = declaration.Validate(testSchemas())
	if err == nil {
		t.Fatal("a provider type with an amplifying config schema must be refused")
	}
	if !HasCode(err, CodeInvalidSchema) {
		t.Fatalf("expected %s, got %v", CodeInvalidSchema, err)
	}
	if len(err.Error()) >= 1<<10 {
		t.Fatalf("validation error text is %d bytes (limit %d)", len(err.Error()), 1<<10)
	}
	if !strings.Contains(err.Error(), "1e999999") {
		t.Fatalf("validation error must name the refused literal, got %q", err)
	}
	t.Logf("provider type validation refused it with a %d-byte error: %s", len(err.Error()), err)
}

// TestSchemaSetDocumentWithAmplifyingLiteralIsRefused covers the other compile
// entry point: a document named in the plugin's SchemaSet. Plugin assembly calls
// SchemaSet.Validate once per plugin, so this is the path every schema a plugin
// ships goes through.
func TestSchemaSetDocumentWithAmplifyingLiteralIsRefused(t *testing.T) {
	payload := padToPayload(t, `{"type":"object","title":"x","properties":{"timeoutMs":{"type":"number","maximum":1e999999},"retries":{"type":"integer"}}}`)
	var err error
	allocation := measureAllocation(t, func() {
		err = SchemaSet{"family.config": payload}.Validate()
	})
	assertBoundedRefusal(t, err, allocation)
	if !HasCode(err, CodeInvalidSchema) {
		t.Fatalf("expected %s, got %v", CodeInvalidSchema, err)
	}
	if !strings.Contains(err.Error(), `schemas["family.config"]`) {
		t.Fatalf("the refusal must name the offending document, got %q", err)
	}
}

// TestBenignSchemasStillCompile is the direction check: the bound must not
// reject ordinary schemas. Real numeric constraints — a fractional multipleOf
// and a small exclusive minimum — must still compile through both entry points.
func TestBenignSchemasStillCompile(t *testing.T) {
	document := json.RawMessage(`{"type":"object","properties":{"budget":{"type":"number","minimum":0,"exclusiveMaximum":1000,"multipleOf":0.5},"timeoutMs":{"type":"integer"}}}`)
	requireNoError(t, compileInlineSchema(document))
	requireNoError(t, SchemaSet{"family.config": document}.Validate())
	requireNoError(t, testSchemas().Validate())
}
