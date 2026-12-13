package numbound_test

import (
	"encoding/json"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/numbound"
)

// exponentPayload is the reference malicious literal from issue #169: eight
// bytes that big.Rat expands into a ~3.3M-digit numerator. Every refusal test
// below builds its document around this spelling.
const exponentPayload = "1e999999"

// paddedDocument builds a JSON document of exactly want bytes whose "probe"
// member is the number literal. The padding is a benign string member, so the
// document stays a plain object: this is the shape a plugin-declared schema or
// a tool argument really has, not a 8-byte stub that trivially proves nothing.
func paddedDocument(t *testing.T, want int, literal string) []byte {
	t.Helper()
	base := `{"title":"","probe":` + literal + `}`
	pad := want - len(base)
	if pad < 0 {
		t.Fatalf("base document is %d bytes, cannot shrink to %d", len(base), want)
	}
	document := `{"title":"` + strings.Repeat("x", pad) + `","probe":` + literal + `}`
	if len(document) != want {
		t.Fatalf("padded document is %d bytes, want %d", len(document), want)
	}
	return []byte(document)
}

// decodeInstance decodes a document the way every caller does: with UseNumber,
// so the number stays a json.Number carrying the literal.
func decodeInstance(t *testing.T, document []byte) any {
	t.Helper()
	decoder := json.NewDecoder(strings.NewReader(string(document)))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return value
}

// measureAllocation reports the bytes allocated by one call, after a GC so the
// number is the call's own cost rather than garbage the previous test left.
func measureAllocation(t *testing.T, run func()) uint64 {
	t.Helper()
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	run()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// TestCheckLiteralRefusesAmplifyingExponent is the core assertion for the
// shared bound: the 213-byte payload from the issue is refused, the error is
// under 1KB, and the refusal does not allocate like an expansion.
func TestCheckLiteralRefusesAmplifyingExponent(t *testing.T) {
	document := paddedDocument(t, 213, exponentPayload)
	const errorLimit = 1 << 10
	// The refusal's own cost: decoding the 213-byte document, then walking it.
	// Far above what a short walk needs, far below the ~34MB an exponent
	// expansion costs.
	const allocationBudget = 64 << 10

	allocation := measureAllocation(t, func() {
		if err := numbound.CheckValue(decodeInstance(t, document)); err == nil {
			t.Fatal("the amplifying literal must be refused")
		}
	})
	if allocation > allocationBudget {
		t.Fatalf("refusing the 213-byte payload allocated %d bytes (budget %d): big.Rat must not run",
			allocation, allocationBudget)
	}

	err := numbound.CheckValue(decodeInstance(t, document))
	if err == nil {
		t.Fatal("the amplifying literal must be refused")
	}
	if len(err.Error()) >= errorLimit {
		t.Fatalf("error text is %d bytes (limit %d): it must not carry the literal's expansion",
			len(err.Error()), errorLimit)
	}
	for _, want := range []string{"1e999999", "exponent"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error must name %q, got %q", want, err)
		}
	}
	if run := longestDigitRun(err.Error()); run > 40 {
		t.Fatalf("error carries a %d-digit run, which is an expansion leak: %q", run, err)
	}
	t.Logf("refused the %d-byte payload in %d allocations bytes with a %d-byte error: %s",
		len(document), allocation, len(err.Error()), err)
}

// TestCheckLiteralMeasurementIsValueScale pins the property that made PR #255
// replace its first byte cap: a long fixed-point spelling of a small value is
// legal because the bound measures magnitude, not bytes. A cap that failed here
// would be a regression the reviewers already caught.
func TestCheckLiteralMeasurementIsValueScale(t *testing.T) {
	accepted := []string{
		"1." + strings.Repeat("0", 70),        // 72 bytes, value 1
		"0." + strings.Repeat("0", 299) + "1", // 302 bytes, value 1e-300
		"1." + strings.Repeat("0", 10*1024-2), // 10KB, value 1
		"0." + strings.Repeat("0", 10*1024),   // 10KB, value 0
		"1e6", "2e0", "2.0", "1e8", "1e-21", "1e-300", "0", "1.5e2",
		"9223372036854775807", // full int64 width, 19 digits
	}
	for _, literal := range accepted {
		name := literal
		if len(name) > 24 {
			name = literal[:12] + "…"
		}
		t.Run(name, func(t *testing.T) {
			if err := numbound.CheckLiteral(literal); err != nil {
				t.Fatalf("%d-byte spelling %q must be accepted: %v", len(literal), name, err)
			}
		})
	}
}

// TestCheckLiteralRefusesCommonSpellings covers the shapes an attacker
// actually writes: sign variants, mantissas with fraction digits, and negative
// exponents, so the bound is not a one-string check.
func TestCheckLiteralRefusesCommonSpellings(t *testing.T) {
	refused := []struct {
		literal string
		want    string
	}{
		{"1e999999", "exponent"},
		{"1e400000", "exponent"},
		{"-1e999999", "exponent"},
		{"1.0e999999", "exponent"},
		{"10e-999999", "exponent"},
		{"1e-999999", "exponent"},
		{"0e999999", "exponent"}, // zero keeps the explicit-exponent rule
		{"123456789012345678901", "digit"},
		{"1e21", "digit"},
		{"1e309", "digit"},
	}
	for _, testCase := range refused {
		t.Run(testCase.literal, func(t *testing.T) {
			err := numbound.CheckLiteral(testCase.literal)
			if err == nil {
				t.Fatalf("%q must be refused", testCase.literal)
			}
			if len(err.Error()) >= 1<<10 {
				t.Fatalf("error text is %d bytes, must stay under 1KB", len(err.Error()))
			}
			if !strings.Contains(err.Error(), testCase.want) {
				t.Fatalf("error must name %q, got %q", testCase.want, err)
			}
		})
	}
}

// TestCheckValueWalksNestedContainers proves the walk reaches numbers at any
// depth: a bound that only checked top-level numbers would miss the schema
// keywords (minimum sits inside properties.<name>) and nested tool arguments.
func TestCheckValueWalksNestedContainers(t *testing.T) {
	nested := map[string]any{
		"properties": map[string]any{
			"inner":  map[string]any{"minimum": json.Number(exponentPayload)},
			"other":  []any{"ok", json.Number("1"), map[string]any{"const": json.Number("1e999999")}},
			"offset": json.Number("5"),
		},
		"list": []any{[]any{json.Number("2")}},
	}
	if err := numbound.CheckValue(nested); err == nil {
		t.Fatal("a number two levels down must still be refused")
	}

	clean := map[string]any{
		"properties": map[string]any{
			"a": map[string]any{"minimum": json.Number("1e6")},
			"b": []any{json.Number("0.5"), json.Number("1e-300")},
		},
		"float":  float64(1e308),
		"string": "1e999999",
	}
	if err := numbound.CheckValue(clean); err != nil {
		t.Fatalf("benign values must pass, including a float literal inside a string: %v", err)
	}
	if err := numbound.CheckValue(nil); err != nil {
		t.Fatalf("nil must pass: %v", err)
	}
}

// TestCheckValueIsLinearInTheInput guards the cost that made this a P1: the
// bound must be an O(len) scan, so a large but benign spelling of 1 stays in
// the microsecond range instead of becoming an exponent-sized allocation.
func TestCheckValueIsLinearInTheInput(t *testing.T) {
	literal := "1." + strings.Repeat("0", 64*1024-2)
	if err := numbound.CheckLiteral(literal); err != nil {
		t.Fatalf("a 64KB spelling of 1 must be accepted: %v", err)
	}
	const runs = 20
	start := time.Now()
	for run := 0; run < runs; run++ {
		if err := numbound.CheckLiteral(literal); err != nil {
			t.Fatalf("a 64KB spelling of 1 must be accepted: %v", err)
		}
	}
	perOp := time.Since(start) / runs
	t.Logf("64KB literal spelling 1: %v/op", perOp)
	if perOp > 5*time.Millisecond {
		t.Fatalf("a 64KB spelling of 1 costs %v/op; the bound must stay an O(len) scan", perOp)
	}
}

// TestViolationReportsWhatWasMeasured pins the structured half of the API: the
// callers that render their own wording (modelkind says "model document
// integer") read Limit/Value/Zero rather than re-deriving the bound.
func TestViolationReportsWhatWasMeasured(t *testing.T) {
	cases := []struct {
		literal string
		limit   numbound.Limit
		value   int64
		zero    bool
	}{
		{"1e999999", numbound.Exponent, 999999, false},
		{"1.5e999999", numbound.Exponent, 999998, false},
		{"0e999999", numbound.Exponent, 999999, true},
		{"1" + strings.Repeat("0", 20), numbound.IntegralDigits, 21, false},
		{"1e21", numbound.IntegralDigits, 22, false},
		{"1e99999999999999999999999", numbound.UnparsableExponent, 0, false},
		{"1e6", numbound.WithinBounds, 0, false},
	}
	for _, testCase := range cases {
		t.Run(testCase.literal, func(t *testing.T) {
			violation := numbound.Inspect(testCase.literal)
			if violation.Limit != testCase.limit {
				t.Fatalf("Limit = %d, want %d", violation.Limit, testCase.limit)
			}
			if violation.Limit == numbound.Exponent || violation.Limit == numbound.IntegralDigits {
				if violation.Value != testCase.value {
					t.Fatalf("Value = %d, want %d", violation.Value, testCase.value)
				}
			}
			if violation.Zero != testCase.zero {
				t.Fatalf("Zero = %v, want %v", violation.Zero, testCase.zero)
			}
		})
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
