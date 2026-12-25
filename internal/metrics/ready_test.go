package metrics

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

// TestReadyMetricFamilies pins the readiness families and the probe label
// vocabulary: three probe series plus total, and the cache counter.
func TestReadyMetricFamilies(t *testing.T) {
	reg := NewRegistry()
	set := NewReadySet(reg)
	set.Probe("ping", 2*time.Millisecond)
	set.Probe("schema", 15*time.Millisecond)
	set.Probe("migration", 15*time.Millisecond)
	set.Probe("total", 20*time.Millisecond)
	// An unknown probe name must fold into total, not create a new series.
	set.Probe("tenant_secret", time.Millisecond)
	set.Cached("hit")
	set.Cached("miss")
	set.Cached("shared")
	set.Cached("stale")
	set.Cached("not-a-result") // ignored: bounded vocabulary
	var buf bytes.Buffer
	if err := reg.WriteText(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	text := buf.String()
	for _, want := range []string{
		"# TYPE keel_ready_probe_seconds histogram",
		`keel_ready_probe_seconds_count{probe="ping"} 1`,
		`keel_ready_probe_seconds_count{probe="schema"} 1`,
		`keel_ready_probe_seconds_count{probe="migration"} 1`,
		`keel_ready_probe_seconds_count{probe="total"} 2`,
		"# TYPE keel_ready_cached_total counter",
		`keel_ready_cached_total{result="hit"} 1`,
		`keel_ready_cached_total{result="miss"} 1`,
		`keel_ready_cached_total{result="shared"} 1`,
		`keel_ready_cached_total{result="stale"} 1`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("metrics missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "tenant_secret") {
		t.Fatalf("an unknown probe name grew the series set:\n%s", text)
	}
}

// TestReadySetNilIsSafe pins the nil-receiver contract: a deployment without a
// registry can call the setters unconditionally.
func TestReadySetNilIsSafe(t *testing.T) {
	var set *ReadySet
	set.Probe("ping", time.Second)
	set.Cached("hit")
}
