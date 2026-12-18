package main

// Desk frame source for the vision_ground tool (task 4.2a).
//
// The adapter is intentionally lazy: a deployment that is not paired can still
// run every other tool, and a later pairing (or a token rotation) is picked up
// on the next grounding call without restarting the process. The frame bytes
// are returned as a stream; no caller reads them into memory here.

import (
	"context"
	"errors"
	"io"

	"github.com/jixoai/keel/internal/deskcu"
	"github.com/jixoai/keel/internal/mediaadapter"
)

type deskFrameSource struct{}

func (deskFrameSource) Snapshot(ctx context.Context, snapshotID string) (mediaadapter.DeskFrameInfo, error) {
	client, err := deskcu.NewFromEnvironment()
	if err != nil {
		return mediaadapter.DeskFrameInfo{}, deskFrameError("resolve", err)
	}
	frame, err := client.SnapshotFrame(ctx, snapshotID)
	if err != nil {
		return mediaadapter.DeskFrameInfo{}, deskFrameError("resolve", err)
	}
	return mediaadapter.DeskFrameInfo{
		SnapshotID: snapshotID,
		Mime:       frame.Mime,
		Width:      frame.Width,
		Height:     frame.Height,
		Bytes:      frame.Bytes,
		SHA256:     frame.SHA256,
	}, nil
}

func (deskFrameSource) OpenFrame(ctx context.Context, snapshotID string) (io.ReadCloser, error) {
	client, err := deskcu.NewFromEnvironment()
	if err != nil {
		return nil, deskFrameError("stream", err)
	}
	frame, err := client.OpenFrame(ctx, snapshotID)
	if err != nil {
		return nil, deskFrameError("stream", err)
	}
	return frame, nil
}

// deskFrameError turns a Desk client failure into the vision family's typed
// error. A missing token is missing_credentials (readable, non-retryable), a
// stale/oversized/unauthorized frame is a request/config failure, and a
// transport or server failure stays retryable. A cancelled or timed-out request
// is never described as retryable. The token is never formatted.
func deskFrameError(op string, err error) error {
	if errors.Is(err, context.Canceled) {
		return &mediaadapter.Error{
			Family: mediaadapter.FamilyVision, Op: op, Kind: mediaadapter.KindCancelled,
			Message: "Desk frame request was cancelled", Retryable: false, Err: err,
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &mediaadapter.Error{
			Family: mediaadapter.FamilyVision, Op: op, Kind: mediaadapter.KindTimeout,
			Message: "Desk frame request timed out", Retryable: false, Err: err,
		}
	}
	if errors.Is(err, deskcu.ErrAuthMissing) {
		return &mediaadapter.Error{
			Family: mediaadapter.FamilyVision, Op: op, Kind: mediaadapter.KindMissingCredentials,
			Message: "Desk CU is not paired; pair Desk before grounding from a snapshot_id",
		}
	}
	var apiErr *deskcu.APIError
	if errors.As(err, &apiErr) {
		kind := mediaadapter.KindUpstream
		retryable := apiErr.Retryable
		switch apiErr.Code {
		case "invalid_argument", "stale_snapshot", "frame_too_large", "not_found",
			"snapshot_expired", "response_too_large", "invalid_response":
			kind = mediaadapter.KindRequest
			retryable = false
		case "unauthenticated", "permission_denied":
			kind = mediaadapter.KindConfig
			retryable = false
		case "desk_unavailable":
			kind = mediaadapter.KindProviderUnavailable
			retryable = true
		}
		message := "Desk " + apiErr.Code
		if apiErr.Message != "" {
			message += ": " + apiErr.Message
		}
		return &mediaadapter.Error{
			Family: mediaadapter.FamilyVision, Op: op, Kind: kind, Status: apiErr.Status,
			Message: message, Retryable: retryable, Err: err,
		}
	}
	if errors.Is(err, deskcu.ErrUnavailable) {
		return &mediaadapter.Error{
			Family: mediaadapter.FamilyVision, Op: op, Kind: mediaadapter.KindProviderUnavailable,
			Message: "Desk CU endpoint is unavailable", Retryable: true, Err: err,
		}
	}
	return &mediaadapter.Error{
		Family: mediaadapter.FamilyVision, Op: op, Kind: mediaadapter.KindProviderUnavailable,
		Message: "Desk frame request failed", Retryable: true, Err: err,
	}
}

var _ mediaadapter.DeskFrameSource = deskFrameSource{}
