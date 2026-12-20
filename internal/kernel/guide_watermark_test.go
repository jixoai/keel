package kernel

import (
	"context"
	"encoding/json"
	"os"
	"testing"
)

// TestPGGuideInputBeyondWatermarkFallsBackToQueuedRun is the P3-2 kernel
// regression: a guide input whose seq is already covered by the pending head's
// read_watermark must not be silently treated as joined; the fallback creates a
// queued successor Run that owns the input.
func TestPGGuideInputBeyondWatermarkFallsBackToQueuedRun(t *testing.T) {
	if os.Getenv("KEEL_TEST_DSN") == "" {
		t.Skip("KEEL_TEST_DSN not set")
	}
	h := newPGHarness(t)
	ctx := context.Background()
	if _, err := h.st.ControlDB().Exec(ctx,
		`UPDATE runs SET read_watermark = 1000, pending_input = false
		  WHERE tenant_id = $1 AND session_id = $2`, h.tenant, h.session); err != nil {
		t.Fatalf("seed high watermark: %v", err)
	}
	payload, err := json.Marshal(map[string]any{"text": "late guide", "delivery": "guide"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.k.Commit(ctx, CommitRequest{
		Scope: h.scope, Kind: KindUserMessage,
		RequestID: "guide-over-watermark", Payload: payload,
	}); err != nil {
		t.Fatalf("commit guide over watermark: %v", err)
	}
	rows, err := h.st.ControlDB().Query(ctx,
		`SELECT status, COALESCE(queue_reason, '') FROM runs
		  WHERE tenant_id = $1 AND session_id = $2 ORDER BY created_at, run_id`, h.tenant, h.session)
	if err != nil {
		t.Fatalf("list runs: %v", err)
	}
	defer rows.Close()
	type row struct{ status, reason string }
	var got []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.status, &r.reason); err != nil {
			t.Fatal(err)
		}
		got = append(got, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("runs after guide fallback = %+v, want pending head + queued successor", got)
	}
	queued := 0
	pending := 0
	for _, r := range got {
		switch r.status {
		case "pending":
			pending++
		case "queued":
			queued++
			if r.reason != "session" {
				t.Fatalf("queued fallback reason = %q, want session", r.reason)
			}
		}
	}
	if pending != 1 || queued != 1 {
		t.Fatalf("runs after guide fallback = %+v, want 1 pending + 1 queued", got)
	}
}
