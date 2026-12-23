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

// TestStampUserMessagePayload pins the shared stamping helper used by the
// /events door: a raw user.message object keeps every field and gets the
// server commit clock written into timestamp.
func TestStampUserMessagePayload(t *testing.T) {
	raw := json.RawMessage(`{"text":"hi","requestId":"r1","selection":{"providerId":"p"},"timestamp":5}`)
	stamped, err := stampUserMessagePayload(raw)
	if err != nil {
		t.Fatalf("stamp payload: %v", err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(stamped, &doc); err != nil {
		t.Fatalf("decode stamped payload: %v", err)
	}
	var text, requestID string
	if err := json.Unmarshal(doc["text"], &text); err != nil || text != "hi" {
		t.Fatalf("text = %q (err %v), want hi", text, err)
	}
	if err := json.Unmarshal(doc["requestId"], &requestID); err != nil || requestID != "r1" {
		t.Fatalf("requestId = %q (err %v), want r1", requestID, err)
	}
	if _, present := doc["selection"]; !present {
		t.Fatal("selection was dropped")
	}
	var ts int64
	if err := json.Unmarshal(doc["timestamp"], &ts); err != nil {
		t.Fatalf("decode timestamp: %v", err)
	}
	delta := time.Now().UnixMilli() - ts
	if delta < 0 {
		delta = -delta
	}
	if ts <= 0 || delta > 60_000 {
		t.Fatalf("timestamp = %d, want a real epoch ms near now", ts)
	}
}

// TestEventsDoorStampsUserMessageTimestamp pins issue #601 for the second
// submission door: POST /v1/sessions/{id}/events commits the client's
// user.message payload with the server commit clock, never the client's
// absent or supplied timestamp.
func TestEventsDoorStampsUserMessageTimestamp(t *testing.T) {
	hs, _ := newTestServer(t)
	hc := hs.Client()
	tenant := uuid.NewString()
	if code := createTestTenant(t, hc, hs.URL, tenant, "t"); code != 201 {
		t.Fatalf("create tenant: %d", code)
	}
	var sess struct {
		SessionID string `json:"sessionId"`
	}
	if code := doJSON(t, hc, "POST", hs.URL+"/v1/sessions", tenant, map[string]string{}, &sess); code != 201 {
		t.Fatalf("create session: %d", code)
	}
	var appended struct {
		Seq int64 `json:"seq"`
	}
	body := map[string]any{
		"kind":    "user.message",
		"payload": map[string]any{"text": "hi", "requestId": "edge-ts", "timestamp": 1},
	}
	if code := doJSON(t, hc, "POST", hs.URL+"/v1/sessions/"+sess.SessionID+"/events", tenant, body, &appended); code != 201 {
		t.Fatalf("append event: %d", code)
	}
	var events struct {
		Events []struct {
			Seq     int64           `json:"seq"`
			Kind    string          `json:"kind"`
			Payload json.RawMessage `json:"payload"`
		} `json:"events"`
	}
	if code := doJSON(t, hc, "GET", hs.URL+"/v1/sessions/"+sess.SessionID+"/events", tenant, nil, &events); code != 200 {
		t.Fatalf("list events: %d", code)
	}
	found := false
	for _, event := range events.Events {
		if event.Kind != "user.message" {
			continue
		}
		var payload struct {
			Text      string `json:"text"`
			RequestID string `json:"requestId"`
			Timestamp int64  `json:"timestamp"`
		}
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			t.Fatalf("decode user.message: %v", err)
		}
		if payload.Text != "hi" || payload.RequestID != "edge-ts" {
			t.Fatalf("payload = %+v, want text/requestId preserved", payload)
		}
		delta := time.Now().UnixMilli() - payload.Timestamp
		if delta < 0 {
			delta = -delta
		}
		if payload.Timestamp <= 0 || delta > 60_000 {
			t.Fatalf("user.message timestamp = %d, want a real epoch ms near now", payload.Timestamp)
		}
		found = true
	}
	if !found {
		t.Fatal("no user.message committed through /events")
	}
}
