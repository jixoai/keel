package modelkind_test

import (
	"encoding/json"
	"runtime"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/modelkind"
)

// numberDocument renders a one-provider/one-model v2 document whose text
// capabilities carry the given raw number literal in contextWindow. The literal
// is spliced verbatim: json.Marshal refuses to emit a number outside float64
// range, and these tests are about what the decoder does with such a literal.
func numberDocument(literal string) []byte {
	return []byte(`{"schemaVersion":2,` +
		`"providers":[{"id":"p","access":{"type":"none"},"wire":{"text":{"type":"demo"}}}],` +
		`"models":[{"id":"m","providerId":"p","kind":"text",` +
		`"capabilities":{"input":["text"],"contextWindow":` + literal + `}}]}`)
}

// boundedErrorLimit is the largest error text these tests accept for a refused
// number. The issue measured a 1,000,118-byte message from a 213-byte input;
// the bound makes the message independent of the input, so anything under a few
// hundred bytes proves it no longer carries the expansion.
const boundedErrorLimit = 300

// assertShortError fails when an error text is not bounded or does not name the
// refused number, and fails when it contains a long digit run (the signature of
// a leaked big.Rat expansion).
func assertShortError(t *testing.T, err error, wantSubstring string) {
	t.Helper()
	if err == nil {
		t.Fatal("the literal must be refused")
	}
	message := err.Error()
	if len(message) > boundedErrorLimit {
		t.Fatalf("error text is %d bytes (limit %d): it must not carry the literal's expansion",
			len(message), boundedErrorLimit)
	}
	if !strings.Contains(message, wantSubstring) {
		t.Fatalf("error must contain %q, got %q", wantSubstring, message)
	}
	if run := longestDigitRun(message); run > 40 {
		t.Fatalf("error carries a %d-digit run, which is an expansion leak: %q", run, message)
	}
}

// longestDigitRun returns the longest run of ASCII digits in s.
func longestDigitRun(s string) int {
	longest, current := 0, 0
	for _, r := range s {
		if r >= '0' && r <= '9' {
			current++
			if current > longest {
				longest = current
			}
			continue
		}
		current = 0
	}
	return longest
}

// TestExponentLiteralIsRefusedWithAShortError is the regression for issue #169:
// the 213-byte document below used to make big.Rat build a ~3.3M-digit integer
// (34MB, 97.5ms) and then render the full expansion in the error (1,000,118
// bytes). The literal must be refused before that work starts, with a message
// that names the problem and stays short.
func TestExponentLiteralIsRefusedWithAShortError(t *testing.T) {
	for _, literal := range []string{"1e999999", "1e400000", "1e800000", "-1e999999", "1.0e999999", "10e-999999"} {
		t.Run(literal, func(t *testing.T) {
			raw := numberDocument(literal)
			if len(raw) > 300 {
				t.Fatalf("the input must stay small for this regression to mean anything: %d bytes", len(raw))
			}
			_, err := modelkind.LoadDocument(raw)
			assertShortError(t, err, "exponent")
		})
	}
}

// TestOversizedLiteralIsRefused: the byte bound is independent of the exponent
// bound. A multi-kilobyte mantissa is multi-kilobyte big.Rat input, so it is
// refused on length alone, before parsing, and the error truncates the literal.
func TestOversizedLiteralIsRefused(t *testing.T) {
	literal := strings.Repeat("9", 4096) + ".0"
	_, err := modelkind.LoadDocument(numberDocument(literal))
	assertShortError(t, err, "byte limit")
	if !strings.Contains(err.Error(), "bytes)") {
		t.Fatalf("the error must report the original length, got %q", err)
	}
}

// TestExpandedIntegerIsRefused: within the 64-byte literal bound a plain 40-digit
// integer still fits (no exponent), so the expanded-digit guard is reachable on
// its own. It refuses anything wider than int64, which cannot be a document
// integer.
func TestExpandedIntegerIsRefused(t *testing.T) {
	const literal = "1234567890123456789012345678901234567890"
	_, err := modelkind.LoadDocument(numberDocument(literal))
	assertShortError(t, err, "digit")
}

// TestUnboundedExponentIsRefusedOnTheSchemaPath: ValidateSchemaDocument is the
// editor-facing half of the contract and the jsonschema library also expands
// numbers with big.Rat (const/minimum/maximum). The probe for issue #169
// measured ~7MB allocated on this path for a 270-byte document, so the bound
// must cover it too. The allocation check is the substantive assertion: the
// library's own message prints an infinite-looking value rather than the
// expansion, so only the cost proves the amplifier is gone.
func TestUnboundedExponentIsRefusedOnTheSchemaPath(t *testing.T) {
	for _, literal := range []string{"1e999999", "1e400000", "1e800000", "-1e999999"} {
		t.Run(literal, func(t *testing.T) {
			raw := numberDocument(literal)
			// Warm the compiled schema so compile cost is not counted.
			_ = modelkind.ValidateSchemaDocument([]byte(`{"schemaVersion":2,"providers":[],"models":[]}`))
			// The allocation assertion runs first: it is the one that catches a
			// missing bound even when the library's own message looks harmless.
			runtime.GC()
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			err := modelkind.ValidateSchemaDocument(raw)
			runtime.ReadMemStats(&after)
			const budget = 64 << 10
			if allocated := after.TotalAlloc - before.TotalAlloc; allocated > budget {
				t.Fatalf("refusing %s on the schema path allocated %d bytes (budget %d); it used to allocate ~7MB",
					literal, allocated, budget)
			}
			assertShortError(t, err, "number literal")
		})
	}
}

// TestSaneNumbersStillNormalize: the bounds must not be so tight that a
// legitimate document breaks. 1e6 is the widest exponent that carries a real
// taxonomy value, 2e0/2.0 are the schema-accepted alternate spellings, and the
// schema field maxima must all survive both halves of the contract.
func TestSaneNumbersStillNormalize(t *testing.T) {
	cases := []struct {
		literal string
		want    int
	}{
		{"1e6", 1000000},
		{"2e0", 2},
		{"2.0", 2},
		{"1e8", 100000000}, // maxTokenLimit, the widest real value in the taxonomy
		{"1e5", 100000},    // maxEmbeddingDims
		{"0", 0},
		{"1000000", 1000000},
		{"1.5e2", 150},
	}
	for _, tc := range cases {
		t.Run(tc.literal, func(t *testing.T) {
			raw := []byte(`{"schemaVersion":2.0,` +
				`"providers":[{"id":"p","access":{"type":"none"},"wire":{"text":{"type":"demo"}}}],` +
				`"models":[{"id":"m","providerId":"p","kind":"text",` +
				`"capabilities":{"input":["text"],"contextWindow":` + tc.literal + `}}]}`)
			doc, err := modelkind.LoadDocument(raw)
			if err != nil {
				t.Fatalf("%s is a legitimate integer spelling and must load: %v", tc.literal, err)
			}
			text, ok := doc.Models[0].Capabilities.(modelkind.TextCapabilities)
			if !ok {
				t.Fatalf("capabilities decoded as %T", doc.Models[0].Capabilities)
			}
			if text.ContextWindow != tc.want {
				t.Fatalf("contextWindow = %d, want %d (%s normalized)", text.ContextWindow, tc.want, tc.literal)
			}
			if err := modelkind.ValidateSchemaDocument(raw); err != nil {
				t.Fatalf("the schema rejected a document the decoder accepts: %v", err)
			}
		})
	}
}

// TestInt64WideLiteralIsRefusedByRangeNotByTheBound: the bounds are about cost,
// not about re-implementing every field's range. A full-int64 literal must
// reach the ordinary range validation, proving the bound admits it — if the
// bounds were narrowed below the document's own contract, this would fail with
// a bound error instead of the range error.
func TestInt64WideLiteralIsRefusedByRangeNotByTheBound(t *testing.T) {
	_, err := modelkind.LoadDocument(numberDocument("9223372036854775807"))
	if err == nil {
		t.Fatal("contextWindow above the taxonomy maximum must be refused")
	}
	message := err.Error()
	for _, boundWord := range []string{"byte limit", "exponent", "digit"} {
		if strings.Contains(message, boundWord) {
			t.Fatalf("%q must fail on the field range, not on the numeric cost bound: %q", "9223372036854775807", message)
		}
	}
	if !strings.Contains(message, "contextWindow must be between") {
		t.Fatalf("want the range refusal, got %q", message)
	}
}

// TestFloatSpellingsStayAccepted guards the other direction of the bound: most
// numeric fields are Go ints, but durationsSeconds is float64, and a float
// literal may legitimately use a large negative exponent (1e-21, 1e-300). A
// bound tight enough to refuse those would break documents the schema accepts,
// so the exponent range is derived from float64's finite range rather than from
// the integer fields alone.
func TestFloatSpellingsStayAccepted(t *testing.T) {
	for _, literal := range []string{"1e-21", "1e-300", "1.5e-3", "0.5", "1e2"} {
		t.Run(literal, func(t *testing.T) {
			raw := []byte(`{"schemaVersion":2,` +
				`"providers":[{"id":"p","access":{"type":"none"},` +
				`"wire":{"video":{"type":"openai-videos","baseUrl":"https://p.test/v1","job":"async"}}}],` +
				`"models":[{"id":"m","providerId":"p","kind":"video",` +
				`"capabilities":{"input":["text"],"durationsSeconds":{"minSeconds":` + literal + `,"maxSeconds":600}}}]}`)
			if _, err := modelkind.LoadDocument(raw); err != nil {
				t.Fatalf("%s is a legitimate float spelling and must load: %v", literal, err)
			}
			if err := modelkind.ValidateSchemaDocument(raw); err != nil {
				t.Fatalf("the schema rejected a float spelling the decoder accepts: %v", err)
			}
		})
	}
}

// TestOpaqueParametersKeepUnboundedNumbers is the negative control for the fix:
// parameters is opaque value content that never reaches big.Rat, so a
// legitimate large number there must pass through unchanged. Tightening the
// bounds must not start refusing documents whose knobs carry a big number.
func TestOpaqueParametersKeepUnboundedNumbers(t *testing.T) {
	const knob = "123456789012345678901234567890123456789012345678901234567890"
	raw := []byte(`{"schemaVersion":2,` +
		`"providers":[{"id":"p","access":{"type":"none"},"wire":{"text":{"type":"demo"}}}],` +
		`"models":[{"id":"m","providerId":"p","kind":"text",` +
		`"capabilities":{"input":["text"]},` +
		`"parameters":{"seedScale":` + knob + `,"nested":{"also":` + knob + `}}}]}`)
	doc, err := modelkind.LoadDocument(raw)
	if err != nil {
		t.Fatalf("an opaque parameter number must pass through unchanged: %v", err)
	}
	parameters := doc.Models[0].Parameters
	if got := parameters["seedScale"]; got != json.Number(knob) {
		t.Fatalf("parameters.seedScale = %#v, want the original spelling %q", got, knob)
	}
	nested, ok := parameters["nested"].(map[string]any)
	if !ok {
		t.Fatalf("parameters.nested decoded as %T", parameters["nested"])
	}
	if got := nested["also"]; got != json.Number(knob) {
		t.Fatalf("parameters.nested.also = %#v, want the original spelling %q", got, knob)
	}
	if err := modelkind.ValidateSchemaDocument(raw); err != nil {
		t.Fatalf("the schema must keep accepting the opaque parameter: %v", err)
	}
}

// TestOpaqueParametersKeepAnExponentLiteral: the exemption is about the subtree,
// not about the shape of the number. A parameter spelling 1e999999 is still
// opaque content — stored, never expanded — so it must survive too.
func TestOpaqueParametersKeepAnExponentLiteral(t *testing.T) {
	raw := []byte(`{"schemaVersion":2,` +
		`"providers":[{"id":"p","access":{"type":"none"},"wire":{"text":{"type":"demo"}}}],` +
		`"models":[{"id":"m","providerId":"p","kind":"text",` +
		`"capabilities":{"input":["text"]},` +
		`"parameters":{"scale":1e999999}}]}`)
	doc, err := modelkind.LoadDocument(raw)
	if err != nil {
		t.Fatalf("an opaque exponent literal must pass through unchanged: %v", err)
	}
	if got := doc.Models[0].Parameters["scale"]; got != json.Number("1e999999") {
		t.Fatalf("parameters.scale = %#v, want the original spelling", got)
	}
	if err := modelkind.ValidateSchemaDocument(raw); err != nil {
		t.Fatalf("the schema must keep accepting the opaque parameter: %v", err)
	}
}

// TestNonIntegralNumbersKeepTheirSpelling: 2.5 is not an integer, so the
// normalizer leaves it alone and the decoder refuses it. That path is
// unchanged; the fix must not turn it into a bound refusal.
func TestNonIntegralNumbersKeepTheirSpelling(t *testing.T) {
	_, err := modelkind.LoadDocument(numberDocument("2.5"))
	if err == nil {
		t.Fatal("2.5 is not an integer and the decoder must refuse it")
	}
	message := err.Error()
	if !strings.Contains(message, "cannot unmarshal number 2.5") {
		t.Fatalf("the refusal must come from the integer decoder, not the new bound: %q", message)
	}
}

// TestRefusedNumberAllocationsAreBounded is the benchmark-shaped assertion the
// issue asked for: refusing the malicious input must cost a bounded amount of
// memory even though it used to cost ~34MB (158,627x amplification on 213
// bytes). 64KB is far above what a short parse needs and far below that.
func TestRefusedNumberAllocationsAreBounded(t *testing.T) {
	raw := numberDocument("1e999999")
	if _, err := modelkind.LoadDocument(raw); err == nil {
		t.Fatal("the malicious literal must be refused")
	}
	const budget = 64 << 10
	worst := uint64(0)
	for run := 0; run < 10; run++ {
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		if _, err := modelkind.LoadDocument(raw); err == nil {
			t.Fatal("the malicious literal must be refused")
		}
		runtime.ReadMemStats(&after)
		if allocated := after.TotalAlloc - before.TotalAlloc; allocated > worst {
			worst = allocated
		}
	}
	if worst > budget {
		t.Fatalf("refusing 1e999999 allocated %d bytes (budget %d)", worst, budget)
	}
	t.Logf("worst allocation for refusing the 1e999999 document: %d bytes (was ~33.8MB)", worst)
}
