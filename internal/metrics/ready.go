// Readiness probe metric set: how long each store probe takes and whether the
// /v1/ready answer came from the short-lived success cache. Every label value is
// from a closed vocabulary (probe=ping|schema|migration|total,
// result=ok|error|stale), so the series set is fixed.

package metrics

import (
	"time"
)

// ReadySet is the readiness probe metric set. It is safe for concurrent use.
type ReadySet struct {
	probeSeconds *HistogramVec
	cached       *CounterVec
}

// readinessProbeBuckets covers a fast ping through a probe that overruns the
// internal budget: 1ms .. 4s. Unit: seconds.
var readinessProbeBuckets = []float64{
	0.001, 0.002, 0.005, 0.01, 0.025, 0.05, 0.1, 0.2, 0.5, 1, 2, 4,
}

// NewReadySet registers the readiness probe families on reg.
func NewReadySet(reg *Registry) *ReadySet {
	return &ReadySet{
		probeSeconds: reg.NewHistogramVec("keel_ready_probe_seconds",
			"Wall-clock duration of one readiness store probe, by probe (ping|schema|migration|total).",
			[]string{"probe"}, readinessProbeBuckets),
		cached: reg.NewCounterVec("keel_ready_cached_total",
			"Readiness answers served from the short-lived success cache, by result (hit|miss|stale).",
			"result"),
	}
}

// Probe records one probe duration. probe must be a bounded name; an unknown
// value is folded into "total" so a caller cannot grow cardinality.
func (s *ReadySet) Probe(probe string, d time.Duration) {
	if s == nil || s.probeSeconds == nil {
		return
	}
	switch probe {
	case "ping", "schema", "migration", "total":
	default:
		probe = "total"
	}
	s.probeSeconds.With(probe).Observe(d.Seconds())
}

// Cached records how a readiness request was answered: "hit" (a fresh cached
// success), "miss" (a real probe ran), or "stale" (a cached value served past
// its TTL while another probe was in flight).
func (s *ReadySet) Cached(result string) {
	if s == nil || s.cached == nil {
		return
	}
	switch result {
	case "hit", "miss", "stale":
	default:
		return
	}
	s.cached.With(result).Inc()
}
