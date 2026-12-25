// Package numbound refuses JSON number literals whose magnitude would make an
// exact-rational expansion (big.Rat.SetString) explode.
//
// santhosh-tekuri/jsonschema compares numbers with big.Rat in two places: when
// it compiles a schema (const/minimum/maximum/multipleOf go through
// objCompiler.numVal) and when it validates an instance against those keywords
// (validator.numValidate). big.Rat expands an exponent literally, so a 7-byte
// "1e999999" builds a ~3.3M-digit numerator: a 213-byte document allocated
// ~34MB in modelkind's decoder and ~7MB through the schema path (issue #169).
// #255 fixed that inside modelkind; this package is the same bound, extracted
// so the four remaining entry points that hand untrusted JSON to the library —
// agenttool, durable (structured output + tool arguments) and modelprovider —
// apply it before any call into jsonschema.
//
// The bounds are on the VALUE, not on the spelling. parseNumberValue decomposes
// a literal into significant digits and an effective decimal exponent with
// string work alone, so a long fixed-point spelling of a small value — "1."
// followed by 10,000 zeros, or "0." followed by 299 zeros and a 1 — is measured
// by what it denotes, not by how many bytes it occupies. There is deliberately
// no literal-length cap: length only costs an O(len) scan, while the value
// bounds below are what make big.Rat's expansion impossible.
//
// The limits are pinned to what a JSON number can legitimately denote, not
// chosen "large enough":
//
//   - MaxExponent 400: a JSON number any consumer can hold is at most an int64
//     or a float64. int64 tops out at 19 digits (|value| < 1e19) and a
//     float64's finite range is about 5e-324..1.8e308, so an effective decimal
//     exponent beyond |400| cannot describe a value; it is refused before
//     big.Rat runs. The bound applies to the effective exponent (explicit
//     exponent minus fraction digits plus stripped trailing zeros), so it
//     measures magnitude, not spelling.
//   - MaxIntegralDigits 20: an integer-valued literal whose expanded magnitude
//     exceeds 20 digits is refused. 20 digits is already wider than int64 and
//     wider than float64's 17 significant digits, so a wider integer cannot be
//     a legitimate JSON integer. The check runs on the significant digits plus
//     the non-negative effective exponent, before big.Rat.
//
// big.Rat therefore only ever sees a literal whose value is already known to be
// small: at most a 20-digit integer, or a non-integer whose effective exponent
// is within 400. Its expansion is bounded by construction, so a 10KB spelling
// of the value 1 costs an O(len) scan plus a small big.Rat parse rather than an
// exponent-sized allocation.
//
// A number outside these bounds is REFUSED with a short error, not passed
// through with its raw spelling: passing "1e999999" through would hand a
// multi-megabyte expansion to the next consumer and merely move the amplifier
// downstream.
package numbound

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

const (
	// MaxExponent is the largest effective decimal exponent a legitimate JSON
	// number can carry (see the package comment for the derivation).
	MaxExponent = 400
	// MaxIntegralDigits is the widest expanded integer a legitimate JSON number
	// can denote.
	MaxIntegralDigits = 20
)

// Limit names which bound a number literal exceeded.
type Limit int

const (
	// WithinBounds means the literal is safe to hand to big.Rat.
	WithinBounds Limit = iota
	// UnparsableExponent means the literal's e/E exponent does not fit int64,
	// which is out of range by inspection.
	UnparsableExponent
	// Exponent means an effective (or, for zero, explicit) exponent is outside
	// ±MaxExponent.
	Exponent
	// IntegralDigits means an integer-valued literal expands to more than
	// MaxIntegralDigits digits.
	IntegralDigits
)

// Violation is the reason a literal is outside the bounds. Value carries the
// measurement (an exponent for Exponent, a digit count for IntegralDigits) and
// Zero reports that the literal's value is exactly zero, whose only bounded
// quantity is the explicit exponent. A caller that owns its error vocabulary
// formats the message from these fields; CheckLiteral renders the generic one.
type Violation struct {
	Limit Limit
	Value int64
	Zero  bool
}

// CheckLiteral refuses a literal whose value would make big.Rat expand an
// unbounded number and returns its generic message. Callers run it before any
// big-number work: CheckValue covers a decoded document or instance, and
// Inspect covers a caller that renders its own error text.
func CheckLiteral(literal string) error {
	violation := Inspect(literal)
	switch violation.Limit {
	case UnparsableExponent:
		// An exponent with more than 19 digits is certainly out of range; say
		// so without echoing it.
		return fmt.Errorf(
			"number literal %s has an exponent outside the supported range (|exponent| <= %d)",
			TruncateLiteral(literal), MaxExponent)
	case Exponent:
		noun := "effective exponent"
		if violation.Zero {
			noun = "exponent"
		}
		return fmt.Errorf(
			"number literal %s has %s %d outside the supported range (|exponent| <= %d): a larger magnitude expands to an unbounded number",
			TruncateLiteral(literal), noun, violation.Value, MaxExponent)
	case IntegralDigits:
		return IntegralDigitsError(literal, int(violation.Value))
	}
	return nil
}

// IntegralDigitsError is the refusal for an integer-valued literal that expands
// to more than MaxIntegralDigits digits. CheckLiteral returns it pre-big.Rat; a
// caller that additionally runs big.Rat repeats the check on the expanded
// Num() as defense in depth and can report the same shape of message.
func IntegralDigitsError(literal string, digits int) error {
	return fmt.Errorf(
		"number literal %s expands to %d digits, above the %d-digit limit for a JSON integer",
		TruncateLiteral(literal), digits, MaxIntegralDigits)
}

// Inspect classifies a literal against the bounds without touching big.Int or
// big.Rat, so it is O(len(literal)) and never builds the expanded value.
func Inspect(literal string) Violation {
	value, ok := parseNumberValue(literal)
	if !ok {
		return Violation{Limit: UnparsableExponent}
	}
	if value.zero() {
		// Zero has no magnitude to expand, so only the explicit exponent is
		// bounded. This keeps 0e999999 refused while a long fixed-point zero
		// (0.000…0, explicit exponent 0) stays legal.
		if value.exponent > MaxExponent || value.exponent < -MaxExponent {
			return Violation{Limit: Exponent, Value: value.exponent, Zero: true}
		}
		return Violation{}
	}
	if value.exponent > MaxExponent || value.exponent < -MaxExponent {
		return Violation{Limit: Exponent, Value: value.exponent}
	}
	if value.exponent >= 0 {
		// The value is an integer: the significant digits followed by
		// value.exponent zeros. More than MaxIntegralDigits cannot be a JSON
		// integer, and refusing it here keeps big.Rat from ever seeing the
		// expansion.
		if digits := int64(len(value.digits)) + value.exponent; digits > MaxIntegralDigits {
			return Violation{Limit: IntegralDigits, Value: digits}
		}
	}
	return Violation{}
}

// CheckValue walks a decoded JSON value and applies CheckLiteral to every
// number in it. It is the one entry point for both halves of a validation: the
// schema document (before jsonschema compiles its const/minimum/maximum
// keywords) and the instance (before jsonschema compares its numbers).
//
// The walk is depth-first over map[string]any and []any, the two containers a
// UseNumber decode produces. Other numeric Go types are left alone: a float64
// cannot carry an exponent outside its own finite range, so it has no
// amplification to bound.
//
// Map iteration order is undefined, so when a value carries several
// out-of-bounds numbers any one of them may be reported. The refusal is what
// matters, not which literal is named first.
func CheckValue(value any) error {
	switch typed := value.(type) {
	case map[string]any:
		for _, child := range typed {
			if err := CheckValue(child); err != nil {
				return err
			}
		}
	case []any:
		for _, item := range typed {
			if err := CheckValue(item); err != nil {
				return err
			}
		}
	case json.Number:
		return CheckLiteral(typed.String())
	}
	return nil
}

// numberValue is the exact value of a JSON number literal as
//
//	sign * digits * 10^exponent
//
// where digits has no leading or trailing zeros. digits is empty for zero;
// its exponent then holds the explicit e/E exponent so the zero-exponent rule
// (0e999999 is refused) is preserved.
type numberValue struct {
	digits   string
	exponent int64
}

func (v numberValue) zero() bool { return v.digits == "" }

// parseNumberValue decomposes a JSON number literal with string work only:
// strip the sign, split off the e/E exponent, remove the decimal point, then
// strip leading and trailing zeros. Each stripped trailing zero raises the
// effective exponent by one, so the value is preserved exactly:
//
//	1.50   -> digits "15", exponent -1
//	1.50e2 -> digits "15", exponent 1
//	0.001  -> digits "1", exponent -3
//	10e-9  -> digits "1", exponent -8
//
// It is O(len(literal)) and never builds the expanded value. ok is false only
// when the explicit exponent does not fit int64, which is out of range by
// inspection.
func parseNumberValue(literal string) (value numberValue, ok bool) {
	rest := literal
	if strings.HasPrefix(rest, "-") {
		rest = rest[1:]
	}
	exponent := int64(0)
	if index := strings.LastIndexAny(rest, "eE"); index >= 0 {
		parsed, parsedOK := parseNumberExponent(rest[index+1:])
		if !parsedOK {
			return numberValue{}, false
		}
		exponent = parsed
		rest = rest[:index]
	}
	fractionDigits := int64(0)
	if index := strings.IndexByte(rest, '.'); index >= 0 {
		fractionDigits = int64(len(rest) - index - 1)
		rest = rest[:index] + rest[index+1:]
	}
	significant := strings.TrimLeft(rest, "0")
	if significant == "" {
		// Zero has no magnitude, but keep the explicit exponent: the bound
		// preserves the rule that 0e999999 is refused while a long
		// fixed-point zero (0.000…0, explicit exponent 0) stays legal.
		value.exponent = exponent
		return value, true
	}
	trimmed := strings.TrimRight(significant, "0")
	value.digits = trimmed
	value.exponent = shiftExponent(exponent, -fractionDigits)
	value.exponent = shiftExponent(value.exponent, int64(len(significant)-len(trimmed)))
	return value, true
}

// shiftExponent adds delta to an exponent, saturating at the int64 limits. The
// bound only needs to know whether the result is within ±MaxExponent, so
// saturation is exact for its purpose and keeps the arithmetic from wrapping
// when a literal's explicit exponent is near an int64 limit.
func shiftExponent(exponent, delta int64) int64 {
	const (
		maxInt64 = int64(1<<63 - 1)
		minInt64 = -maxInt64 - 1
	)
	if delta > 0 && exponent > maxInt64-delta {
		return maxInt64
	}
	if delta < 0 && exponent < minInt64-delta {
		return minInt64
	}
	return exponent + delta
}

// parseNumberExponent parses the e/E suffix of a JSON number. An exponent that
// does not fit int64 is out of range by inspection.
func parseNumberExponent(raw string) (int64, bool) {
	exponent, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, false
	}
	return exponent, true
}

// TruncateLiteral renders an offending literal for an error message without
// reproducing it: the first 32 bytes plus an ellipsis and the original byte
// count. The literal comes from the request, so the error text (which reaches
// logs and HTTP responses) must be bounded independently of it — the issue's
// 213-byte input otherwise produced a 1,000,118-byte message.
func TruncateLiteral(literal string) string {
	const head = 32
	if len(literal) <= head {
		return strconv.Quote(literal)
	}
	return strconv.Quote(literal[:head]) + "… (" + strconv.Itoa(len(literal)) + " bytes)"
}
