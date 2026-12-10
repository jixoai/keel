package store

// ProbeReady report tests: the failure state and the parallel timing bound. The
// schema/migration failure cases need DDL rights and live in
// ready_probe_pgtest_test.go (tag pgtest); the ping failure and the timing
// bound run against the configured test database.

import (
	"context"
	"testing"
	"time"
)

// TestProbeReadyReportsPingFailure pins the state a dead pool reports: ping,
// with the internal error kept in the report (the HTTP layer logs it and never
// serializes it).
func TestProbeReadyReportsPingFailure(t *testing.T) {
	st := readyTestStore(t)
	st.Close()
	report := st.ProbeReady(context.Background())
	if report.State != ReadyPing {
		t.Fatalf("state = %q, want %q (err %v)", report.State, ReadyPing, report.Err)
	}
	if report.Ready() {
		t.Fatal("closed store reported ready")
	}
	if report.Err == nil {
		t.Fatal("ping failure carries no error detail")
	}
	if report.Durations.Total <= 0 {
		t.Fatalf("total duration = %v, want > 0", report.Durations.Total)
	}
}

// TestProbeReadyReportsOK pins the healthy report and the per-probe durations.
func TestProbeReadyReportsOK(t *testing.T) {
	st := readyTestStore(t)
	applyHandoffSchema(t, st)
	report := st.ProbeReady(context.Background())
	if report.State != ReadyOK || !report.Ready() {
		t.Fatalf("state = %q err = %v, want ok", report.State, report.Err)
	}
	if report.Err != nil {
		t.Fatalf("healthy report carries err %v", report.Err)
	}
	if report.Durations.Ping <= 0 || report.Durations.Schema <= 0 {
		t.Fatalf("durations = %+v, want each probe measured", report.Durations)
	}
	if report.Durations.Total < report.Durations.Schema && report.Durations.Total < report.Durations.Ping {
		t.Fatalf("total %v is smaller than both probe durations %+v", report.Durations.Total, report.Durations)
	}
}

// TestProbeReadyRunsProbesInParallel proves the budget is the slowest probe,
// not the sum: with an injected 150ms ping and 100ms catalog probe, a serial
// implementation would need ≥250ms while the parallel one stays near 150ms.
func TestProbeReadyRunsProbesInParallel(t *testing.T) {
	st := readyTestStore(t)
	applyHandoffSchema(t, st)
	const pingDelay, schemaDelay = 150 * time.Millisecond, 100 * time.Millisecond
	st.setReadyProbeDelay(func(probe string) time.Duration {
		switch probe {
		case "ping":
			return pingDelay
		case "schema":
			return schemaDelay
		}
		return 0
	})
	t.Cleanup(func() { st.setReadyProbeDelay(nil) })

	report := st.ProbeReady(context.Background())
	if report.State != ReadyOK {
		t.Fatalf("state = %q err = %v", report.State, report.Err)
	}
	sum := pingDelay + schemaDelay
	if report.Durations.Total >= sum {
		t.Fatalf("total = %v, want less than the serial sum %v (probes are not parallel)", report.Durations.Total, sum)
	}
	// Generous upper bound: the slowest probe plus scheduling slack, far below
	// the serial sum.
	if report.Durations.Total > pingDelay+80*time.Millisecond {
		t.Fatalf("total = %v, want ~%v (max of the probes)", report.Durations.Total, pingDelay)
	}
	if report.Durations.Ping < pingDelay/2 {
		t.Fatalf("ping duration = %v, want the injected delay measured", report.Durations.Ping)
	}
}

// TestProbeReadyReportsBothFailedProbesInDependencyOrder pins the deterministic
// state when more than one probe fails: ping wins over schema, because a
// reachability failure is the more fundamental condition.
func TestProbeReadyReportsBothFailedProbesInDependencyOrder(t *testing.T) {
	st := readyTestStore(t)
	st.Close()
	// A closed pool fails the ping; the catalog probe fails with a cancelled
	// context. The report must still name ping.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	report := st.ProbeReady(ctx)
	if report.State != ReadyPing {
		t.Fatalf("state = %q, want ping when both probes fail", report.State)
	}
}
