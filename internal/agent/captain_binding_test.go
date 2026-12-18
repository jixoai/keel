package agent

import (
	"encoding/json"
	"testing"
)

// TestCaptainOffDefaultMerge pins the captain no-thinking default against the
// existing fallback chain: the Bot's off level fills an input that names none,
// an explicit input level wins, and another model never inherits the captain's
// level. The merge itself is the pre-existing helper; this is the regression
// the captain policy relies on.
func TestCaptainOffDefaultMerge(t *testing.T) {
	captain := &SurfaceModelBinding{ProviderID: "p", ModelID: "m", ReasoningLevel: "off"}
	cases := []struct {
		name      string
		selection string
		want      string
	}{
		{name: "no model gains off", selection: `{"botId":"c"}`, want: `{"botId":"c","modelId":"m","providerId":"p","reasoningLevel":"off"}`},
		{name: "same model gains off", selection: `{"providerId":"p","modelId":"m"}`, want: `{"providerId":"p","modelId":"m","reasoningLevel":"off"}`},
		{name: "explicit input level wins", selection: `{"providerId":"p","modelId":"m","reasoningLevel":"high"}`, want: `{"providerId":"p","modelId":"m","reasoningLevel":"high"}`},
		{name: "options alias wins", selection: `{"providerId":"p","modelId":"m","options":{"reasoningLevel":"low"}}`, want: `{"providerId":"p","modelId":"m","options":{"reasoningLevel":"low"}}`},
		{name: "another model keeps its own default", selection: `{"providerId":"p2","modelId":"m2"}`, want: `{"providerId":"p2","modelId":"m2"}`},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got := MergeSelectionDefaults(json.RawMessage(test.selection), captain)
			if !jsonEqual(string(got), test.want) {
				t.Fatalf("merged = %s, want %s", got, test.want)
			}
		})
	}
	if got := MergeSelectionDefaults(nil, captain); !jsonEqual(string(got), `{"modelId":"m","providerId":"p","reasoningLevel":"off"}`) {
		t.Fatalf("nil fact = %s, want the captain model with off", got)
	}
}
