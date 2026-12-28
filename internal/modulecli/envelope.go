package modulecli

// Output and exit contract (change keel-bash-modules, proposal §2).
//
// Success is exactly one JSON document on stdout (newline-terminated) or the
// human rendering; failure with --json is exactly one {"error":{...}}
// document on stderr and an empty stdout. The exit code is the only other
// signal: 0 success, 1 refused/failed, 2 usage/argument error before any
// request, 3 pending human/owner approval. 125/126/127 belong to `sandbox run`
// (slice 3) and MUST NOT be produced by any other verb.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Exit codes.
const (
	ExitOK      = 0
	ExitFailure = 1
	ExitUsage   = 2
	ExitPending = 3
)

// FieldError is one field-path refusal, carrying the server's own field code.
type FieldError struct {
	Field   string `json:"field,omitempty"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

// Error is the failure document. Only the fields the owning layer actually
// supplied are present: the accessgate contributes requiredKey/reason/scope,
// a handler contributes code/message/fields. The CLI never rewrites one
// layer's code into another's.
type Error struct {
	Code        string       `json:"code"`
	Message     string       `json:"message"`
	Hint        string       `json:"hint,omitempty"`
	RequiredKey string       `json:"requiredKey,omitempty"`
	Reason      string       `json:"reason,omitempty"`
	Scope       string       `json:"scope,omitempty"`
	Fields      []FieldError `json:"fields,omitempty"`
	Retryable   bool         `json:"retryable,omitempty"`
	// Policy loosening approval facts: the decision id is the operator consent
	// handle; consentRequired is true while a widening write waits for it.
	DecisionID      string   `json:"decisionId,omitempty"`
	ConsentRequired bool     `json:"consentRequired,omitempty"`
	Reasons         []string `json:"reasons,omitempty"`
	AnswerURL       string   `json:"answerUrl,omitempty"`
}

// Error renders the document for human mode and satisfies error, so a reader
// can return a typed refusal through the ordinary error channel.
func (e *Error) Error() string {
	switch {
	case e == nil:
		return ""
	case e.Code != "" && e.Message != "":
		return e.Code + ": " + e.Message
	case e.Message != "":
		return e.Message
	case e.Code != "":
		return e.Code
	default:
		return "command failed"
	}
}

// Failure is an error document plus the exit code it maps to.
type Failure struct {
	Exit int
	Doc  Error
}

func (f *Failure) Error() string {
	if f == nil {
		return ""
	}
	return f.Doc.Error()
}

// UsageFailure is a pre-request argument error: exit 2, code usage_error.
func UsageFailure(format string, args ...any) *Failure {
	return &Failure{Exit: ExitUsage, Doc: Error{Code: "usage_error", Message: fmt.Sprintf(format, args...)}}
}

// RefusedFailure is a refused or failed request: exit 1.
func RefusedFailure(doc Error) *Failure {
	return &Failure{Exit: ExitFailure, Doc: doc}
}

// PendingFailure is a write/run waiting on human or owner approval: exit 3.
// Slice 1a has no such path; the constructor keeps the mapping in one place
// for the write and run slices.
func PendingFailure(doc Error) *Failure {
	return &Failure{Exit: ExitPending, Doc: doc}
}

// FailureFrom normalizes any error into a Failure. A reader that wants to
// preserve the server's code returns *Error (or wraps one); anything else is
// an untyped transport/runtime failure.
func FailureFrom(err error) *Failure {
	if err == nil {
		return nil
	}
	var failure *Failure
	if errors.As(err, &failure) {
		return normalizeFailure(failure)
	}
	var doc *Error
	if errors.As(err, &doc) {
		return normalizeFailure(RefusedFailure(*doc))
	}
	return normalizeFailure(RefusedFailure(Error{Code: "request_failed", Message: err.Error()}))
}

func normalizeFailure(failure *Failure) *Failure {
	if failure == nil {
		return nil
	}
	switch failure.Exit {
	case ExitFailure, ExitUsage, ExitPending:
	case ExitOK:
		failure.Exit = ExitFailure
	default:
		// 125/126/127 are reserved for `sandbox run`; any other code a handler
		// tries to return is normalized to the general failure.
		failure.Exit = ExitFailure
	}
	if strings.TrimSpace(failure.Doc.Code) == "" {
		failure.Doc.Code = "request_failed"
	}
	if strings.TrimSpace(failure.Doc.Message) == "" {
		failure.Doc.Message = "command failed"
	}
	return failure
}

// WriteDocument writes one success document, newline-terminated. HTML escaping
// is off so addresses and ids print verbatim.
func WriteDocument(w io.Writer, document any) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	return encoder.Encode(document)
}

// writeErrorDocument writes the {"error":{...}} envelope.
func writeErrorDocument(w io.Writer, doc Error) error {
	return WriteDocument(w, struct {
		Error Error `json:"error"`
	}{Error: doc})
}

// emitFailure renders a failure and returns its exit code. In --json mode the
// error document is the only thing written (to stderr, leaving stdout empty).
func emitFailure(out IO, failure *Failure, asJSON bool) int {
	failure = normalizeFailure(failure)
	if asJSON {
		// The document is the contract; a write error on a closed stderr is not
		// recoverable and must not change the exit code the failure named.
		_ = writeErrorDocument(out.Stderr, failure.Doc)
		return failure.Exit
	}
	writeHumanFailure(out.Stderr, failure.Doc)
	return failure.Exit
}

func writeHumanFailure(w io.Writer, doc Error) {
	fmt.Fprintf(w, "keel: %s\n", doc.Error())
	if doc.RequiredKey != "" {
		fmt.Fprintf(w, "  required permission: %s\n", doc.RequiredKey)
	}
	if doc.Reason != "" {
		fmt.Fprintf(w, "  reason: %s\n", doc.Reason)
	}
	if doc.Hint != "" {
		fmt.Fprintf(w, "  hint: %s\n", doc.Hint)
	}
	if doc.DecisionID != "" {
		fmt.Fprintf(w, "  consent decision: %s\n", doc.DecisionID)
	}
	for _, reason := range doc.Reasons {
		fmt.Fprintf(w, "  - %s\n", reason)
	}
	for _, field := range doc.Fields {
		if field.Field == "" {
			fmt.Fprintf(w, "  - %s: %s\n", field.Code, field.Message)
			continue
		}
		fmt.Fprintf(w, "  - %s (%s): %s\n", field.Field, field.Code, field.Message)
	}
}

// wantsJSON reports whether a --json flag is present in the raw arguments. It
// is lexical on purpose: usage errors are emitted before a command parses its
// flags, yet a caller that asked for --json still gets one error document.
func wantsJSON(args []string) bool {
	for _, arg := range args {
		switch arg {
		case "--json", "-json", "--json=true", "-json=true":
			return true
		}
	}
	return false
}
