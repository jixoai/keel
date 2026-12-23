//go:build !race

package pendinginputs

import (
	"testing"
	"time"
)

// TestProjectScalesWithTranscriptLength is the #538 regression: the fold used
// to rescan the whole input order for every seq in every assistant message's
// inputSeqs (cubic in session length). Under the session row lock that turned
// a ~950-input session into ~1s per commit, starving lease renewal (2s TTL)
// and input commits. A 2000-input transcript must project well under the old
// per-answer cost: the old loop takes seconds at this size, the bySeq map tens
// of milliseconds. Excluded under -race, whose instrumentation slows the same
// linear fold by ~15x without changing the complexity class.
func TestProjectScalesWithTranscriptLength(t *testing.T) {
	const inputs = 2000
	facts := projectionFacts(inputs)
	start := time.Now()
	out := Project(facts)
	elapsed := time.Since(start)
	if len(out) != inputs {
		t.Fatalf("projected %d inputs, want %d", len(out), inputs)
	}
	if elapsed > time.Second {
		t.Fatalf("Project of %d-input transcript took %s, want < 1s (cubic fold regression)", inputs, elapsed)
	}
}
