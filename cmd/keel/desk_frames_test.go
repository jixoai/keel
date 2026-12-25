package main

import (
	"context"
	"errors"
	"testing"

	"github.com/jixoai/keel/internal/deskcu"
	"github.com/jixoai/keel/internal/mediaadapter"
)

func TestDeskFrameErrorKeepsContextAndDeskCodes(t *testing.T) {
	cases := []struct {
		name      string
		err       error
		kind      mediaadapter.ErrorKind
		retryable bool
	}{
		{"cancelled", context.Canceled, mediaadapter.KindCancelled, false},
		{"cancelled through APIError", &deskcu.APIError{Code: "desk_unavailable", Cause: context.Canceled}, mediaadapter.KindCancelled, false},
		{"deadline", context.DeadlineExceeded, mediaadapter.KindTimeout, false},
		{"deadline through APIError", &deskcu.APIError{Code: "desk_unavailable", Cause: context.DeadlineExceeded}, mediaadapter.KindTimeout, false},
		{"auth missing", deskcu.ErrAuthMissing, mediaadapter.KindMissingCredentials, false},
		{"stale", &deskcu.APIError{Code: "stale_snapshot", Status: 410}, mediaadapter.KindRequest, false},
		{"not found", &deskcu.APIError{Code: "not_found", Status: 404}, mediaadapter.KindRequest, false},
		{"response too large", &deskcu.APIError{Code: "response_too_large", Status: 200}, mediaadapter.KindRequest, false},
		{"invalid response", &deskcu.APIError{Code: "invalid_response", Status: 200}, mediaadapter.KindRequest, false},
		{"unauthorized", &deskcu.APIError{Code: "unauthenticated", Status: 401}, mediaadapter.KindConfig, false},
		{"unavailable", &deskcu.APIError{Code: "desk_unavailable", Status: 0}, mediaadapter.KindProviderUnavailable, true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			err := deskFrameError("stream", test.err)
			var typed *mediaadapter.Error
			if !errors.As(err, &typed) {
				t.Fatalf("error = %v, want a typed media error", err)
			}
			if typed.Kind != test.kind || typed.Retryable != test.retryable {
				t.Fatalf("error = %+v, want kind %s retryable=%v", typed, test.kind, test.retryable)
			}
			if errors.Is(err, context.Canceled) != errors.Is(test.err, context.Canceled) {
				t.Fatalf("cancellation cause was not preserved: %v", err)
			}
			if errors.Is(err, context.DeadlineExceeded) != errors.Is(test.err, context.DeadlineExceeded) {
				t.Fatalf("deadline cause was not preserved: %v", err)
			}
		})
	}
}
