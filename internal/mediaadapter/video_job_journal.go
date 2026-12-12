package mediaadapter

// Durable video job journal (issue jixoai/keel#133, PR3 review P1-1/P1-2).
//
// The runner replays an uncommitted tool call at least once after a crash. A
// video job create is billable, so neither a crash replay nor two concurrent
// copies of the same call may POST twice. The journal maps one durable tool
// call identity (session + toolCallId) to a create reservation and then to the
// created job id:
//
//   - Reserve atomically creates a "creating" record with O_CREATE|O_EXCL. The
//     winner is the only caller allowed to POST /videos. A loser waits for the
//     winner's job id and resumes it; if the record stays "creating" without a
//     job id, the outcome is unknown and the call fails closed (no blind POST).
//   - Put records the created job id after the create response, before polling.
//     A crash after the provider created/billed the job but before Put leaves a
//     "creating" record; a replay fails closed instead of creating again.
//   - The Idempotency-Key header is a second defense, not the primary one.
//
// Records are retained: deleting one would reopen the create window if the tool
// result was not committed yet. The journal lives under
// <layerfs root>/video-jobs; it is not part of the CAS object layout.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Video job journal states.
const (
	videoJobStateCreating = "creating"
	videoJobStateCreated  = "created"
)

// VideoJobRecord is the durable fact a replay needs: the reservation state,
// the job to resume (once known), and the provider/model it belongs to.
type VideoJobRecord struct {
	JobID       string `json:"jobId,omitempty"`
	Fingerprint string `json:"fingerprint"`
	State       string `json:"state,omitempty"`
	CreatedAt   int64  `json:"createdAt"`
}

// VideoJobJournal persists one record per durable tool call identity.
type VideoJobJournal interface {
	// Reserve atomically claims the key for one create. claimed=true means the
	// caller won and must create. claimed=false returns an existing record: a
	// job id to resume (when it has one) or an unknown creating record.
	Reserve(ctx context.Context, key, fingerprint string) (VideoJobRecord, bool, error)
	// Put records the created job id. It is called only by the reserve winner.
	Put(ctx context.Context, key string, record VideoJobRecord) error
}

// LayerFSVideoJobJournal is the production journal. Dir lives beside the
// layerfs CAS (the artifact store's root) so it shares the deployment's durable
// state; it is not part of the CAS object layout.
type LayerFSVideoJobJournal struct {
	Dir string
	// ReserveWait bounds how long a loser waits for the winner's job id.
	// Non-positive uses 5 seconds. ReservePoll is the read cadence; non-positive
	// uses 25ms.
	ReserveWait time.Duration
	ReservePoll time.Duration
}

var _ VideoJobJournal = (*LayerFSVideoJobJournal)(nil)

// NewLayerFSVideoJobJournal places the journal under one layerfs root.
func NewLayerFSVideoJobJournal(layerfsRoot string) *LayerFSVideoJobJournal {
	return &LayerFSVideoJobJournal{Dir: filepath.Join(strings.TrimSpace(layerfsRoot), "video-jobs")}
}

// Reserve implements VideoJobJournal with an atomic file claim.
func (j *LayerFSVideoJobJournal) Reserve(ctx context.Context, key, fingerprint string) (VideoJobRecord, bool, error) {
	path, err := j.recordPath(key)
	if err != nil {
		return VideoJobRecord{}, false, err
	}
	if err := ctx.Err(); err != nil {
		return VideoJobRecord{}, false, err
	}
	if err := os.MkdirAll(j.Dir, 0o700); err != nil {
		return VideoJobRecord{}, false, &Error{Family: FamilyVideo, Op: "journal", Kind: KindArtifact, Message: "video job journal directory could not be created", Err: err}
	}
	wait := j.ReserveWait
	if wait <= 0 {
		wait = 5 * time.Second
	}
	poll := j.ReservePoll
	if poll <= 0 {
		poll = 25 * time.Millisecond
	}
	deadline := time.Now().Add(wait)
	var lastErr error
	for {
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			record := VideoJobRecord{
				Fingerprint: fingerprint,
				State:       videoJobStateCreating,
				CreatedAt:   time.Now().UTC().Unix(),
			}
			if err := writeJournalReservation(file, record); err != nil {
				_ = os.Remove(path)
				return VideoJobRecord{}, false, &Error{
					Family: FamilyVideo, Op: "journal", Kind: KindArtifact,
					Message: "video job journal reservation could not be written; refusing to create", Err: err,
				}
			}
			// Best-effort directory fsync so the reservation survives a crash
			// after the billable create but before the job id is journaled.
			syncJournalDirectory(j.Dir)
			return record, true, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return VideoJobRecord{}, false, &Error{
				Family: FamilyVideo, Op: "journal", Kind: KindArtifact,
				Message: "video job journal reservation could not be created", Err: err,
			}
		}
		record, readErr := readJournalRecord(path)
		if readErr == nil {
			lastErr = nil
			if record.State == videoJobStateCreated && strings.TrimSpace(record.JobID) == "" {
				return VideoJobRecord{}, false, &Error{
					Family: FamilyVideo, Op: "journal", Kind: KindConfig, Retryable: false,
					Message: "video job journal record is corrupt (created without a job id); refusing to create a duplicate job",
				}
			}
			if strings.TrimSpace(record.JobID) != "" {
				return record, false, nil
			}
			// A creating record without a job id: the winner may still be in
			// flight. Wait for its Put instead of POSTing a second job.
		} else if errors.Is(readErr, fs.ErrNotExist) {
			// The record disappeared (operator cleanup); retry the claim.
			lastErr = nil
			continue
		} else {
			// A torn/partial record while the winner is writing; retry until
			// the deadline. If it never becomes readable, fail closed.
			lastErr = readErr
		}
		if time.Now().After(deadline) {
			if lastErr != nil {
				return VideoJobRecord{}, false, &Error{
					Family: FamilyVideo, Op: "journal", Kind: KindConfig, Retryable: false,
					Message: "video job journal record is unreadable; refusing to create a duplicate job", Err: lastErr,
				}
			}
			return VideoJobRecord{}, false, &Error{
				Family: FamilyVideo, Op: "journal", Kind: KindConfig, Retryable: false,
				Message: "a previous video job create has an unknown outcome (no job id); refusing to POST again; manual confirmation required",
			}
		}
		if err := sleepContext(ctx, poll); err != nil {
			return VideoJobRecord{}, false, err
		}
	}
}

// Put implements VideoJobJournal. The winner updates the reservation in place;
// a replay never calls Put because Reserve returns the job id.
func (j *LayerFSVideoJobJournal) Put(ctx context.Context, key string, record VideoJobRecord) error {
	path, err := j.recordPath(key)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(record.JobID) == "" {
		return configError(FamilyVideo, "journal", "video job journal record needs a job id")
	}
	record.State = videoJobStateCreated
	if record.CreatedAt == 0 {
		record.CreatedAt = time.Now().UTC().Unix()
	}
	raw, err := json.Marshal(record)
	if err != nil {
		return &Error{Family: FamilyVideo, Op: "journal", Kind: KindArtifact, Message: "video job journal record is not encodable", Err: err}
	}
	temp, err := os.CreateTemp(j.Dir, ".tmp-*")
	if err != nil {
		return &Error{Family: FamilyVideo, Op: "journal", Kind: KindArtifact, Message: "video job journal temp file could not be created", Err: err}
	}
	tempName := temp.Name()
	defer func() { _ = os.Remove(tempName) }()
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return &Error{Family: FamilyVideo, Op: "journal", Kind: KindArtifact, Message: "video job journal temp file could not be secured", Err: err}
	}
	if _, err := temp.Write(raw); err != nil {
		_ = temp.Close()
		return &Error{Family: FamilyVideo, Op: "journal", Kind: KindArtifact, Message: "video job journal record could not be written", Err: err}
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return &Error{Family: FamilyVideo, Op: "journal", Kind: KindArtifact, Message: "video job journal record could not be synced", Err: err}
	}
	if err := temp.Close(); err != nil {
		return &Error{Family: FamilyVideo, Op: "journal", Kind: KindArtifact, Message: "video job journal record could not be closed", Err: err}
	}
	if err := os.Rename(tempName, path); err != nil {
		return &Error{Family: FamilyVideo, Op: "journal", Kind: KindArtifact, Message: "video job journal record could not be committed", Err: err}
	}
	// Best-effort directory fsync so the rename itself survives a crash.
	syncJournalDirectory(j.Dir)
	return nil
}

func (j *LayerFSVideoJobJournal) recordPath(key string) (string, error) {
	if j == nil || strings.TrimSpace(j.Dir) == "" {
		return "", configError(FamilyVideo, "journal", "video job journal is not configured")
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return "", configError(FamilyVideo, "journal", "video job journal key is empty")
	}
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(j.Dir, hex.EncodeToString(sum[:])+".json"), nil
}

// writeJournalReservation writes and syncs the exclusive reservation file. The
// caller owns the file; on error it removes the path so a later call can claim.
func writeJournalReservation(file *os.File, record VideoJobRecord) error {
	raw, err := json.Marshal(record)
	if err != nil {
		_ = file.Close()
		return err
	}
	if _, err := file.Write(raw); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func readJournalRecord(path string) (VideoJobRecord, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return VideoJobRecord{}, err
	}
	var record VideoJobRecord
	if err := json.Unmarshal(raw, &record); err != nil {
		return VideoJobRecord{}, err
	}
	return record, nil
}

// syncJournalDirectory is the best-effort directory fsync for reservation
// creation and job-id rename. A failure is not fatal: the record is already
// readable by this process, and the Idempotency-Key remains the second defense.
func syncJournalDirectory(dir string) {
	directory, err := os.Open(dir)
	if err != nil {
		return
	}
	_ = directory.Sync()
	_ = directory.Close()
}

// videoJobJournalKey is the durable tool-call identity. The session scope keeps
// two sessions' model-generated call ids from colliding.
func videoJobJournalKey(session, callID string) (string, error) {
	session = strings.TrimSpace(session)
	callID = strings.TrimSpace(callID)
	if session == "" {
		return "", configError(FamilyVideo, "journal", "video job requires a session for crash replay protection")
	}
	if callID == "" {
		return "", configError(FamilyVideo, "journal", "video job requires a stable tool call id for crash replay protection")
	}
	return session + "\x00" + callID, nil
}

func videoJobFingerprint(baseURL, model string) string {
	sum := sha256.Sum256([]byte(strings.TrimRight(strings.TrimSpace(baseURL), "/") + "\x00" + strings.TrimSpace(model)))
	return hex.EncodeToString(sum[:])
}

func videoJobIdempotencyKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return fmt.Sprintf("keel-video-%s", hex.EncodeToString(sum[:]))
}
