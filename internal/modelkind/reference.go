package modelkind

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"
)

// The reference table is a repo-maintained catalog of common model families. It
// never asserts a local deployment fact: every entry is marked "confirmed"
// (vendor-published for this exact id) or "reference" (family-level/approximate).
// A lookup miss returns no capabilities at all, so a consumer cannot turn an
// unknown model into 0/false facts.
//
//go:embed reference/models.json
var builtinReferenceJSON []byte

const (
	// ConfidenceConfirmed marks a value published by the vendor for this exact
	// model id.
	ConfidenceConfirmed = "confirmed"
	// ConfidenceReference marks a family-level or approximate value. Consumers
	// must label it "参考值" and must not write it back as a confirmed fact.
	ConfidenceReference = "reference"
)

// ReferenceEntry is one row of the reference table. Capabilities stays raw so
// absent fields stay absent: re-encoding a typed struct would turn every
// undeclared boolean into false, which is exactly the fabricated fact this table
// must not produce.
type ReferenceEntry struct {
	ModelID      string          `json:"modelId"`
	Family       string          `json:"family"`
	Aliases      []string        `json:"aliases,omitempty"`
	Kind         Kind            `json:"kind"`
	Confidence   string          `json:"confidence"`
	Source       string          `json:"source"`
	Capabilities json.RawMessage `json:"capabilities"`
}

// Validate checks one entry's identity, confidence, provenance and capability
// contract. The capability object is decoded with the same per-kind strictness
// as configuration, so the reference table cannot drift from the schema.
func (e ReferenceEntry) Validate() error {
	if err := validateIdentifier(e.ModelID, "modelId"); err != nil {
		return err
	}
	if e.Family == "" {
		return errors.New("family is required")
	}
	if err := validateIdentifier(e.Family, "family"); err != nil {
		return err
	}
	if !e.Kind.Valid() {
		return fmt.Errorf("kind %q is not a model kind (want %s)", e.Kind, strings.Join(KindTokens(), "|"))
	}
	switch e.Confidence {
	case ConfidenceConfirmed, ConfidenceReference:
	default:
		return fmt.Errorf("confidence %q is not supported (want %s|%s)", e.Confidence, ConfidenceConfirmed, ConfidenceReference)
	}
	if strings.TrimSpace(e.Source) == "" {
		return errors.New("source is required")
	}
	if strings.ContainsAny(e.Source, "\r\n") {
		return errors.New("source must not contain line breaks")
	}
	if utf8.RuneCountInString(e.Source) > 200 {
		return errors.New("source must be at most 200 characters")
	}
	seen := make(map[string]struct{}, len(e.Aliases))
	for i, alias := range e.Aliases {
		if err := validateIdentifier(alias, fmt.Sprintf("aliases[%d]", i)); err != nil {
			return err
		}
		if _, duplicate := seen[alias]; duplicate {
			return fmt.Errorf("aliases[%d] %q is duplicated", i, alias)
		}
		seen[alias] = struct{}{}
	}
	if _, err := decodeCapabilities(e.Kind, e.Capabilities); err != nil {
		return fmt.Errorf("capabilities: %w", err)
	}
	return nil
}

// referenceDocument is the strict envelope of the embedded table.
type referenceDocument struct {
	SchemaVersion *int              `json:"schemaVersion"`
	Models        []json.RawMessage `json:"models"`
}

// ReferenceTable is a validated, immutable reference catalog.
type ReferenceTable struct {
	entries []ReferenceEntry
}

// LoadReference parses and validates a reference table. It is exported for tests
// and for a future tenant-level override; the embedded table is the default.
func LoadReference(raw []byte) (*ReferenceTable, error) {
	var envelope referenceDocument
	if err := decodeStrict(raw, &envelope); err != nil {
		return nil, fmt.Errorf("reference table: %w", err)
	}
	if envelope.SchemaVersion == nil || *envelope.SchemaVersion != 1 {
		return nil, errors.New("reference table: schemaVersion must be 1")
	}
	table := &ReferenceTable{entries: make([]ReferenceEntry, 0, len(envelope.Models))}
	modelIDs := make(map[string]struct{}, len(envelope.Models))
	families := make(map[string]struct{}, len(envelope.Models))
	for i, rawEntry := range envelope.Models {
		var entry ReferenceEntry
		if err := decodeStrict(rawEntry, &entry); err != nil {
			return nil, fmt.Errorf("models[%d]: %w", i, err)
		}
		entry.Kind = Kind(strings.TrimSpace(string(entry.Kind)))
		if err := entry.Validate(); err != nil {
			return nil, fmt.Errorf("models[%d]: %w", i, err)
		}
		if _, duplicate := modelIDs[entry.ModelID]; duplicate {
			return nil, fmt.Errorf("models[%d].modelId %q is duplicated", i, entry.ModelID)
		}
		modelIDs[entry.ModelID] = struct{}{}
		familyKey := normalizeModelID(entry.Family)
		if _, duplicate := families[familyKey]; duplicate {
			return nil, fmt.Errorf("models[%d].family %q is duplicated", i, entry.Family)
		}
		families[familyKey] = struct{}{}
		table.entries = append(table.entries, entry)
	}
	return table, nil
}

var (
	referenceOnce sync.Once
	referenceTbl  *ReferenceTable
	referenceErr  error
)

// EmbeddedReference returns the compiled-in reference table. An invalid embedded
// table is a build/programming error and panics rather than silently returning
// wrong facts.
func EmbeddedReference() *ReferenceTable {
	referenceOnce.Do(func() {
		referenceTbl, referenceErr = LoadReference(builtinReferenceJSON)
	})
	if referenceErr != nil {
		panic("modelkind: embedded reference table: " + referenceErr.Error())
	}
	return referenceTbl
}

// Entries returns a copy of the table rows in table order.
func (t *ReferenceTable) Entries() []ReferenceEntry {
	out := make([]ReferenceEntry, len(t.entries))
	for i, entry := range t.entries {
		out[i] = entry.clone()
	}
	return out
}

func (e ReferenceEntry) clone() ReferenceEntry {
	entry := e
	entry.Aliases = append([]string(nil), e.Aliases...)
	entry.Capabilities = append(json.RawMessage(nil), e.Capabilities...)
	return entry
}

// ReferenceMatch is the lookup answer. MatchedBy is one of exact, alias, family
// or token-overlap. A miss leaves Reference nil; it never synthesizes values.
type ReferenceMatch struct {
	ModelID   string          `json:"modelId"`
	Matched   bool            `json:"matched"`
	MatchedBy string          `json:"matchedBy,omitempty"`
	Reference *ReferenceEntry `json:"reference,omitempty"`
}

// ModelReference looks up modelID in the embedded reference table. It is the
// service form of GET /v1/models/reference.
func ModelReference(modelID string) ReferenceMatch {
	return EmbeddedReference().Lookup(modelID)
}

// Lookup resolves the closest reference entry for modelID:
//
//  1. exact normalized model id;
//  2. exact normalized alias;
//  3. longest family prefix (separator boundary);
//  4. token overlap >= 0.6 with at least two shared tokens.
//
// Ties keep table order, so the answer is deterministic.
func (t *ReferenceTable) Lookup(modelID string) ReferenceMatch {
	query := strings.TrimSpace(modelID)
	match := ReferenceMatch{ModelID: query}
	if query == "" || len(t.entries) == 0 {
		return match
	}
	normalized := normalizeModelID(query)
	if normalized == "" {
		return match
	}
	for _, entry := range t.entries {
		if normalizeModelID(entry.ModelID) == normalized {
			return match.hit(entry, "exact")
		}
	}
	for _, entry := range t.entries {
		for _, alias := range entry.Aliases {
			if normalizeModelID(alias) == normalized {
				return match.hit(entry, "alias")
			}
		}
	}
	bestFamily := -1
	bestFamilyLen := 0
	for i, entry := range t.entries {
		family := normalizeModelID(entry.Family)
		if !familyPrefixMatches(normalized, family) {
			continue
		}
		if len(family) > bestFamilyLen {
			bestFamily = i
			bestFamilyLen = len(family)
		}
	}
	if bestFamily >= 0 {
		return match.hit(t.entries[bestFamily], "family")
	}
	bestToken := -1
	bestScore := 0.0
	for i, entry := range t.entries {
		score := tokenOverlap(normalized, entry)
		if score >= 0.6 && score > bestScore {
			bestToken = i
			bestScore = score
		}
	}
	if bestToken >= 0 {
		return match.hit(t.entries[bestToken], "token-overlap")
	}
	return match
}

func (m ReferenceMatch) hit(entry ReferenceEntry, matchedBy string) ReferenceMatch {
	cloned := entry.clone()
	return ReferenceMatch{
		ModelID:   m.ModelID,
		Matched:   true,
		MatchedBy: matchedBy,
		Reference: &cloned,
	}
}

// familyPrefixMatches reports whether normalized query names the family or
// extends it at a separator boundary (deepseek-chat-0324 -> deepseek-chat).
func familyPrefixMatches(query, family string) bool {
	if family == "" || query == "" {
		return false
	}
	if query == family {
		return true
	}
	return strings.HasPrefix(query, family+"-")
}

var modelIDReplacer = strings.NewReplacer(
	".", "-", "_", "-", " ", "-", ":", "-", "@", "-",
)

// normalizeModelID lower-cases, drops a vendor prefix, folds separators to '-'
// and collapses runs. It is the comparison form only; stored ids keep their
// original spelling.
func normalizeModelID(raw string) string {
	value := strings.ToLower(strings.TrimSpace(raw))
	if i := strings.LastIndex(value, "/"); i >= 0 {
		value = value[i+1:]
	}
	value = modelIDReplacer.Replace(value)
	for strings.Contains(value, "--") {
		value = strings.ReplaceAll(value, "--", "-")
	}
	return strings.Trim(value, "-")
}

// tokenOverlap is the shared-token coverage of the query against one entry's id,
// family and aliases. It requires at least two shared tokens so a single generic
// word cannot invent a match.
func tokenOverlap(normalizedQuery string, entry ReferenceEntry) float64 {
	queryTokens := tokenize(normalizedQuery)
	if len(queryTokens) == 0 {
		return 0
	}
	entryTokens := make(map[string]struct{})
	entryValues := []string{entry.ModelID, entry.Family}
	entryValues = append(entryValues, entry.Aliases...)
	for _, value := range entryValues {
		for token := range tokenize(normalizeModelID(value)) {
			entryTokens[token] = struct{}{}
		}
	}
	shared := 0
	for token := range queryTokens {
		if _, ok := entryTokens[token]; ok {
			shared++
		}
	}
	if shared < 2 {
		return 0
	}
	return float64(shared) / float64(len(queryTokens))
}

func tokenize(value string) map[string]struct{} {
	out := make(map[string]struct{})
	start := -1
	for i, r := range value {
		isToken := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if isToken {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 {
			out[value[start:i]] = struct{}{}
			start = -1
		}
	}
	if start >= 0 {
		out[value[start:]] = struct{}{}
	}
	return out
}
