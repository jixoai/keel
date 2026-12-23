package compaction

import (
	"testing"

	"github.com/jixoai/keel/internal/agentcore"
)

// Provider decoders hand compaction mutually exclusive input-side counters, so
// the context estimate is a plain sum. A cached OpenAI response must not be
// counted twice (prompt total + cache read).
func TestCalculateContextTokensSumsExclusiveCounters(t *testing.T) {
	usage := agentcore.Usage{
		InputTokens:      50,
		OutputTokens:     40,
		CacheReadTokens:  30,
		CacheWriteTokens: 20,
		ReasoningTokens:  10,
	}
	if got := calculateContextTokens(usage); got != 140 {
		t.Fatalf("context tokens = %d, want 140", got)
	}
}

func TestCalculateContextTokensWithoutCacheIsInputPlusOutput(t *testing.T) {
	usage := agentcore.Usage{InputTokens: 7, OutputTokens: 3}
	if got := calculateContextTokens(usage); got != 10 {
		t.Fatalf("context tokens = %d, want 10", got)
	}
}

// A live loop message is not stamped yet (providers never set Timestamp and the
// runner stamps only the committed copy), so it carries Timestamp 0. After a
// timestamped committed answer (a rebuilt/resumed history) the 0 must still be
// treated as the newest assistant: otherwise the compacted context uses stale
// usage and only char-estimates the live tail. Regression for issue #601.
func TestLastAssistantUsageAcceptsUnstampedLiveAnswerAfterCommittedAnswer(t *testing.T) {
	committed := piAssistant(piText("old", 100))
	committed.Timestamp = 100
	committed.Usage = &agentcore.Usage{InputTokens: 100, OutputTokens: 20}
	live := piAssistant(piText("fresh", 100))
	live.Timestamp = 0
	live.Usage = &agentcore.Usage{InputTokens: 580, OutputTokens: 20}

	msgs := []agentcore.Message{piUser("hi"), committed, live}
	est := EstimateContextTokens(msgs)
	if est.LastUsageIndex != 2 {
		t.Fatalf("LastUsageIndex = %d, want live answer index 2", est.LastUsageIndex)
	}
	if est.UsageTokens != 600 || est.Tokens != 600 {
		t.Fatalf("estimate = %+v, want the live usage 600", est)
	}
}

// The compaction checkpoint carries the commit clock while the answer it
// precedes in the live loop is unstamped: a fresh live answer after a
// timestamped marker must still supply usage (otherwise every post-compaction
// request would fall back to character estimation).
func TestLastAssistantUsageAcceptsUnstampedLiveAnswerAfterCompactionMarker(t *testing.T) {
	measured := piAssistant(piText("before", 100))
	measured.Timestamp = 100
	measured.Usage = &agentcore.Usage{InputTokens: 1000, OutputTokens: 0}
	marker := agentcore.CompactionMessage{RoleField: agentcore.RoleCompaction, Summary: "SUMMARY", Timestamp: 1_700_000_000_000}
	live := piAssistant(piText("fresh", 100))
	live.Timestamp = 0
	live.Usage = &agentcore.Usage{InputTokens: 580, OutputTokens: 20}

	est := EstimateContextTokens([]agentcore.Message{measured, marker, live})
	if est.LastUsageIndex != 2 || est.UsageTokens != 600 {
		t.Fatalf("estimate = %+v, want the post-marker live answer usage 600", est)
	}
	// The pre-marker committed usage still cannot describe the compacted
	// prefix when no live answer follows.
	est = EstimateContextTokens([]agentcore.Message{measured, marker})
	if est.LastUsageIndex != -1 || est.UsageTokens != 0 {
		t.Fatalf("pre-marker usage was used: %+v, want all-estimated", est)
	}
}
