package httpapi

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestClientInputPayloadStampsTimestamp pins issue #601 for POST /input: the
// committed user.message payload carries a real millisecond commit time. Before
// the fix the payload had no timestamp at all, so the client fell back to the
// event seq for createdAt.
func TestClientInputPayloadStampsTimestamp(t *testing.T) {
	payload, err := marshalClientInputPayload(ClientInput{
		TenantID:  uuid.New(),
		SessionID: uuid.New(),
		RequestID: "req-1",
		Text:      "hello",
	}, nil)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	var doc struct {
		Timestamp int64 `json:"timestamp"`
	}
	if err := json.Unmarshal(payload, &doc); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	if doc.Timestamp <= 0 {
		t.Fatalf("timestamp = %d, want a real epoch ms", doc.Timestamp)
	}
	delta := time.Now().UnixMilli() - doc.Timestamp
	if delta < 0 {
		delta = -delta
	}
	if delta > 60_000 {
		t.Fatalf("timestamp = %d, off by %dms from now", doc.Timestamp, delta)
	}
}
