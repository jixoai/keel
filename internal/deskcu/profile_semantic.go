package deskcu

import (
	"bytes"
	"encoding/json"
	"sort"
)

// SemanticEqual reports whether two profiles carry the same semantic content as
// the Desk "ensure" mode defines it: version/updatedAt/updatedBy are ignored,
// match values and fallback.on are sets (order-insensitive), while observe/act
// chain order is meaningful. It lets configure_cu skip a PUT that Desk would
// answer with changed:false.
func SemanticEqual(left, right Profile) bool {
	return string(profileContentKey(left)) == string(profileContentKey(right))
}

// profileContentKey builds the canonical comparison key. It mirrors
// packages/shared/src/cu-profile-registry.ts profileContentKey.
func profileContentKey(profile Profile) []byte {
	match := normalizedMatch(profile.Match)
	constraints := normalizedObject(profile.Constraints)
	fallback := normalizedFallback(profile.Fallback)
	key := []any{
		match,
		append([]string{}, profile.Observe...),
		append([]string{}, profile.Act...),
		constraints,
		fallback,
	}
	encoded, _ := json.Marshal(key)
	return encoded
}

func normalizedMatch(raw json.RawMessage) any {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil || document == nil {
		// An unparseable match is compared verbatim so a difference is never
		// hidden; Desk will reject it with invalid_profile.
		return string(raw)
	}
	out := make(map[string][]string, len(document))
	for key, value := range document {
		out[key] = sortedStrings(value)
	}
	return out
}

func normalizedFallback(raw json.RawMessage) any {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	var document struct {
		On      []string `json:"on"`
		Observe []string `json:"observe"`
		Act     []string `json:"act"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		return string(raw)
	}
	if document.On != nil {
		sort.Strings(document.On)
	}
	return document
}

func normalizedObject(raw json.RawMessage) any {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil || document == nil {
		return string(raw)
	}
	return document
}

func sortedStrings(value any) []string {
	var values []string
	switch typed := value.(type) {
	case string:
		values = []string{typed}
	case []any:
		for _, item := range typed {
			if text, ok := item.(string); ok {
				values = append(values, text)
			}
		}
	}
	sort.Strings(values)
	return values
}
