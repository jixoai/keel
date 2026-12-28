package modelcfg

import (
	"strings"
)

// Match tiers reported by MatchModelByID. Exact and case-insensitive matches
// are identity answers (confirmed); normalized, family-prefix and token-overlap
// answers are approximate reference values.
const (
	MatchByExact           = "exact"
	MatchByCaseInsensitive = "case-insensitive"
	MatchByNormalized      = "normalized"
	MatchByFamilyPrefix    = "family-prefix"
	MatchByTokenOverlap    = "token-overlap"

	MatchConfidenceConfirmed = "confirmed"
	MatchConfidenceReference = "reference"
)

// CatalogMatch is one deterministic model-ID match answer. Matched is false for
// a miss, and the model is absent (never fabricated).
type CatalogMatch struct {
	Query       string       `json:"query"`
	Matched     bool         `json:"matched"`
	MatchedBy   string       `json:"matchedBy,omitempty"`
	Confidence  string       `json:"confidence,omitempty"`
	Approximate bool         `json:"approximate"`
	Kind        ProviderKind `json:"kind,omitempty"`
	KindMatched bool         `json:"kindMatched"`
	Model       *CSVModel    `json:"model,omitempty"`
	// IconName is the matched model creator's embedded mark iconName (empty
	// when the creator has no manifest brand entry).
	IconName string `json:"iconName,omitempty"`
}

// MatchOptions narrows a catalog match: ProviderID (when set) restricts the
// candidate to that creator provider; Kind (when set) refuses candidates of
// another kind and enables token-overlap.
type MatchOptions struct {
	ProviderID string
	Kind       ProviderKind
}

// MatchCSVModel resolves a bare or provider-prefixed model id against the
// catalog in a fixed deterministic order:
//
//  1. exact id (with an optional matching provider prefix stripped);
//  2. case-insensitive id;
//  3. normalized id (separators folded, provider prefix stripped);
//  4. family/id prefix on token boundaries;
//  5. token-overlap (Jaccard >= 0.6, >= 2 shared tokens, >= 1 non-numeric token;
//     only within a declared kind, mirroring modelkind.Lookup).
//
// Ties keep CSV row order, so the answer is deterministic. Approximate matches
// are always labeled confidence=reference / approximate=true.
func (c *CSVCatalog) MatchModelByID(query string, opts MatchOptions) CatalogMatch {
	trimmed := strings.TrimSpace(query)
	match := CatalogMatch{Query: trimmed, Kind: opts.Kind}
	if c == nil || trimmed == "" {
		return match
	}
	if opts.Kind != "" {
		if _, err := ParseProviderKind(string(opts.Kind)); err != nil {
			return match
		}
	}
	providerPrefix, bareQuery := c.splitProviderPrefix(trimmed)
	// A provider-qualified query also matches the exact (provider, id) pair.
	hit := func(index int, matchedBy string) CatalogMatch {
		model := c.models[index]
		copyModel := model
		match.Matched = true
		match.MatchedBy = matchedBy
		if matchedBy == MatchByExact {
			match.Confidence = MatchConfidenceConfirmed
			match.Approximate = false
		} else {
			match.Confidence = MatchConfidenceReference
			match.Approximate = true
		}
		match.KindMatched = opts.Kind != "" && model.Kind == opts.Kind
		match.Model = &copyModel
		match.IconName = c.iconByProvider[model.Provider]
		return match
	}
	accept := func(index int) bool {
		model := c.models[index]
		if opts.ProviderID != "" && model.Provider != opts.ProviderID {
			return false
		}
		if opts.Kind != "" && model.Kind != opts.Kind {
			return false
		}
		return true
	}
	// 1. Exact id (bare or provider-prefixed).
	if providerPrefix != "" {
		if index, ok := c.modelIndex[snapshotKey(providerPrefix, bareQuery)]; ok && accept(index) {
			return hit(index, MatchByExact)
		}
	}
	for _, index := range c.byID[trimmed] {
		if accept(index) {
			return hit(index, MatchByExact)
		}
	}
	// 2. Case-insensitive id.
	lower := strings.ToLower(bareQuery)
	for _, index := range c.byLowerID[lower] {
		if providerPrefix != "" && c.models[index].Provider != providerPrefix {
			continue
		}
		if accept(index) {
			return hit(index, MatchByCaseInsensitive)
		}
	}
	// 3. Normalized id (bare, then provider-prefixed).
	normalized := normalizeCatalogID(bareQuery)
	if providerPrefix != "" {
		if index, ok := c.findByIndex(c.byNormID[normalizeCatalogID(providerPrefix+"/"+bareQuery)], providerPrefix, opts.Kind); ok && accept(index) {
			return hit(index, MatchByNormalized)
		}
	}
	if indices, ok := c.byNormID[normalized]; ok {
		for _, index := range indices {
			if providerPrefix != "" && c.models[index].Provider != providerPrefix {
				continue
			}
			if accept(index) {
				return hit(index, MatchByNormalized)
			}
		}
	}
	// 4. Family / catalog id prefix on token boundaries.
	// A query that extends a catalog id or family at a separator boundary:
	// gpt-5-unknown -> gpt-5 (id prefix); claude-sonnet-4-6-x -> claude-sonnet-4-6.
	bestPrefix := -1
	bestPrefixLen := 0
	if normalized != "" {
		for index, model := range c.models {
			if !accept(index) {
				continue
			}
			if providerPrefix != "" && model.Provider != providerPrefix {
				continue
			}
			candidates := []string{normalizeCatalogID(model.ID), normalizeCatalogID(model.Family)}
			for _, candidate := range candidates {
				if candidate == "" || len(candidate) > len(normalized) {
					continue
				}
				if !tokenBoundaryPrefix(normalized, candidate) {
					continue
				}
				if len(candidate) > bestPrefixLen {
					bestPrefix = index
					bestPrefixLen = len(candidate)
				}
			}
		}
	}
	if bestPrefix >= 0 {
		return hit(bestPrefix, MatchByFamilyPrefix)
	}
	// 5. Token overlap within a declared kind only.
	if opts.Kind != "" && normalized != "" {
		bestToken := -1
		bestScore := 0.0
		for index, model := range c.models {
			if model.Kind != opts.Kind {
				continue
			}
			if providerPrefix != "" && model.Provider != providerPrefix {
				continue
			}
			if !accept(index) {
				continue
			}
			score := catalogTokenOverlap(normalized, model)
			if score >= 0.6 && score > bestScore {
				bestToken = index
				bestScore = score
			}
		}
		if bestToken >= 0 {
			return hit(bestToken, MatchByTokenOverlap)
		}
	}
	return match
}

// splitProviderPrefix splits "openai/gpt-5" into ("openai", "gpt-5") only when
// the prefix names a catalog provider; otherwise the whole query stays bare (the
// CSV has ids that themselves contain a slash, e.g. nvidia/nemotron-...). A
// provider-qualified id may carry extra leading segments (for example
// openrouter/anthropic/claude-haiku-5-5), so segments are scanned left to right
// and the first catalog provider segment names the provider; the remainder
// keeps its slashes.
func (c *CSVCatalog) splitProviderPrefix(query string) (provider, bare string) {
	if c == nil {
		return "", query
	}
	rest := query
	for {
		slash := strings.Index(rest, "/")
		if slash <= 0 || slash == len(rest)-1 {
			return "", query
		}
		candidate := strings.ToLower(strings.TrimSpace(rest[:slash]))
		if candidate != "" && c.hasProvider(candidate) {
			return candidate, rest[slash+1:]
		}
		rest = rest[slash+1:]
	}
}

// tokenBoundaryPrefix reports whether query extends base at a separator
// boundary: base equals query or query starts with base + '-' or base + '/'.
func tokenBoundaryPrefix(query, base string) bool {
	if base == "" || query == "" {
		return false
	}
	if query == base {
		return true
	}
	return strings.HasPrefix(query, base+"-") || strings.HasPrefix(query, base+"/")
}

// catalogTokenOverlap is the Jaccard similarity of the query tokens and the
// model's id/family tokens, requiring >= 2 shared tokens and >= 1 non-numeric.
func catalogTokenOverlap(normalizedQuery string, model CSVModel) float64 {
	queryTokens := tokenize(normalizedQuery)
	if len(queryTokens) == 0 {
		return 0
	}
	modelTokens := make(map[string]struct{})
	for _, value := range []string{model.ID, model.Family} {
		for token := range tokenize(normalizeCatalogID(value)) {
			modelTokens[token] = struct{}{}
		}
	}
	shared := 0
	nonNumeric := false
	for token := range queryTokens {
		if _, ok := modelTokens[token]; ok {
			shared++
			if !numericToken(token) {
				nonNumeric = true
			}
		}
	}
	if shared < 2 || !nonNumeric {
		return 0
	}
	union := len(queryTokens) + len(modelTokens) - shared
	if union <= 0 {
		return 0
	}
	return float64(shared) / float64(union)
}

func numericToken(token string) bool {
	if token == "" {
		return false
	}
	for _, r := range token {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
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
