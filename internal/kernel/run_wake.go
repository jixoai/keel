package kernel

// Input title helper shared by the PG and SQLite input paths. The durable
// task.created event and Run creation itself live in the store lifecycle
// engine (internal/store/lifecycle_input_tx.go), called inside the session
// transaction.

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// kernelInputDelivery reads user.message.payload.delivery, defaulting to the
// durable queue behavior when absent.
func kernelInputDelivery(payload []byte) string {
	var p struct {
		Delivery string `json:"delivery"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return DeliveryQueue
	}
	if p.Delivery == DeliveryGuide {
		return DeliveryGuide
	}
	return DeliveryQueue
}

// kernelInputTitle derives the initial task card title from a user.message
// payload with the same trimming/shortening rule tasklog uses for its initial
// card.
func kernelInputTitle(payload []byte) string {
	var p struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return ""
	}
	text := strings.Join(strings.Fields(strings.TrimSpace(p.Text)), " ")
	if utf8.RuneCountInString(text) > 80 {
		runes := []rune(text)
		text = string(runes[:80]) + "…"
	}
	return text
}
