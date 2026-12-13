package modelkind

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// The machine-readable configuration schema of the v2 model document. It is
// the form a Provider editor, a plugin and an SDK consume; the Go decoder
// (document.go) is the server's authority. Both are exercised by the same
// fixture (TestSchemaAndDecoderAgree), so a drift between them fails the build
// rather than surfacing as "the UI saved a document the server refuses".
//
//go:embed schema/models.v2.schema.json
var schemaJSON []byte

var (
	schemaOnce     sync.Once
	schemaCompiled *jsonschema.Schema
	schemaErr      error
)

// Schema returns the v2 model-document JSON Schema bytes (a copy).
func Schema() []byte {
	return append([]byte(nil), schemaJSON...)
}

// ValidateSchemaDocument validates an arbitrary JSON document against
// modelkind.Schema(). It is the client-side half of the contract: an editor can
// refuse a document before sending it, with the same rules the server applies.
//
// The number bounds run first for the same reason they run in LoadDocument:
// the JSON Schema validator expands numbers with big.Rat when it evaluates
// const/minimum/maximum, so an exponent literal like 1e999999 allocated ~7MB
// here too and produced a megabyte-scale error text (issue #169). Refusing the
// literal up front keeps both halves of the contract on one bound and the
// error short.
//
// An invalid embedded schema is a build/programming error and panics; a
// document that fails validation returns that error unchanged.
func ValidateSchemaDocument(raw []byte) error {
	var document any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&document); err != nil {
		return fmt.Errorf("model document: %w", err)
	}
	if err := refuseUnboundedNumbers(document, false); err != nil {
		return fmt.Errorf("model document: %w", err)
	}
	return compiledSchema().Validate(document)
}

// compiledSchema compiles the embedded schema at most once.
func compiledSchema() *jsonschema.Schema {
	schemaOnce.Do(func() {
		schemaCompiled, schemaErr = compileSchemaJSON(schemaJSON)
	})
	if schemaErr != nil {
		panic("modelkind: embedded schema: " + schemaErr.Error())
	}
	return schemaCompiled
}

// compileSchemaJSON compiles one in-memory schema document.
func compileSchemaJSON(raw []byte) (*jsonschema.Schema, error) {
	document, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	compiler := jsonschema.NewCompiler()
	const location = "mem:///modelkind/models.v2.schema.json"
	if err := compiler.AddResource(location, document); err != nil {
		return nil, err
	}
	return compiler.Compile(location)
}
