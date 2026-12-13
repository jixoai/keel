package modelkind_test

import (
	"testing"

	"github.com/jixoai/keel/internal/modelkind"
)

// TestNumberBoundErrorTextIsUnchanged pins the exact refusal text modelkind
// produced before its bound was delegated to internal/numbound (#258). The
// delegation must move the derivation, not the wording: an operator reads these
// messages, so the strings below were captured from origin/main @ ebb48920 (the
// pre-#258 implementation) and must match byte-for-byte.
//
// Note the decoder path has no "models[0].capabilities:" prefix: the refusal
// happens while canonicalizing, before that layer is added. That is pre-existing
// behaviour, captured from the baseline rather than assumed.
func TestNumberBoundErrorTextIsUnchanged(t *testing.T) {
	cases := []struct {
		name    string
		literal string
		want    string
	}{
		{
			name:    "exponent beyond the range",
			literal: "1e999999",
			want:    `model document: number literal "1e999999" has effective exponent 999999 outside the supported range (|exponent| <= 400): a larger magnitude expands to an unbounded number`,
		},
		{
			name:    "negative exponent beyond the range",
			literal: "1e-999999",
			want:    `model document: number literal "1e-999999" has effective exponent -999999 outside the supported range (|exponent| <= 400): a larger magnitude expands to an unbounded number`,
		},
		{
			name:    "zero keeps the explicit-exponent rule",
			literal: "0e999999",
			want:    `model document: number literal "0e999999" has exponent 999999 outside the supported range (|exponent| <= 400): a larger magnitude expands to an unbounded number`,
		},
		{
			name:    "unparsable exponent",
			literal: "1e99999999999999999999999",
			want:    `model document: number literal "1e99999999999999999999999" has an exponent outside the supported range (|exponent| <= 400)`,
		},
		{
			name:    "expanded integer above the digit limit",
			literal: "123456789012345678901",
			want:    `model document: number literal "123456789012345678901" expands to 21 digits, above the 20-digit limit for a model document integer`,
		},
		{
			name:    "exponent form that expands above the digit limit",
			literal: "1e21",
			want:    `model document: number literal "1e21" expands to 22 digits, above the 20-digit limit for a model document integer`,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := modelkind.LoadDocument(numberDocument(testCase.literal))
			if err == nil {
				t.Fatalf("%s must be refused", testCase.literal)
			}
			if got := err.Error(); got != testCase.want {
				t.Fatalf("error text drifted:\n got: %s\nwant: %s", got, testCase.want)
			}
			if len(err.Error()) >= 1<<10 {
				t.Fatalf("error text is %d bytes, must stay under 1KB", len(err.Error()))
			}
		})
	}
}

// TestSchemaPathNumberBoundErrorTextIsUnchanged pins the schema half's wording
// too, because ValidateSchemaDocument wraps the same refusal differently.
func TestSchemaPathNumberBoundErrorTextIsUnchanged(t *testing.T) {
	cases := []struct {
		name    string
		literal string
		want    string
	}{
		{
			name:    "exponent beyond the range",
			literal: "1e999999",
			want:    `model document: number literal "1e999999" has effective exponent 999999 outside the supported range (|exponent| <= 400): a larger magnitude expands to an unbounded number`,
		},
		{
			name:    "expanded integer above the digit limit",
			literal: "123456789012345678901",
			want:    `model document: number literal "123456789012345678901" expands to 21 digits, above the 20-digit limit for a model document integer`,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			err := modelkind.ValidateSchemaDocument(numberDocument(testCase.literal))
			if err == nil {
				t.Fatalf("%s must be refused on the schema path", testCase.literal)
			}
			if got := err.Error(); got != testCase.want {
				t.Fatalf("schema-path error text drifted:\n got: %s\nwant: %s", got, testCase.want)
			}
		})
	}
}
