package mediaadapter

// Durable video job journal (issue jixoai/keel#133, PR3 review P1-1).
//
// The runner replays an uncommitted tool call at least once after a crash. A
// video job create is billable, so a replay MUST NOT POST /videos again once a
// job id exists. The journal maps one durable tool call identity (session +
// toolCallId) to the created job id and the provider/model fingerprint. It is
// written after the create response and before polling; a replay reads it and
// resumes polling instead of creating a second job.
//
// The layerfs-backed implementation stores one small JSON document per key in
// <layerfs root>/video-jobs. Writes are atomic (temp file + rename + fsync), so
// a crash either leaves the previous record or the complete new one. Records
// are retained: deleting one would reopen the create window if the tool result
// was not committed yet.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// VideoJobRecord is the durable fact a replay needs: which job to resume and
// which provider/model it belongs to.
type VideoJobRecord struct {
	JobID       string `json:"jobId"`
	Fingerprint string `json:"fingerprint"`
	CreatedAt   int64  `json:"createdAt"`
}

// VideoJobJournal persists one record per durable tool call identity.
type VideoJobJournal interface {
	Get(ctx context.Context, key string) (VideoJobRecord, bool, error)
	Put(ctx context.Context, key string, record VideoJobRecord) error
}

// LayerFSVideoJobJournal is the production journal. Dir lives beside the
// layerfs CAS (the artifact store's root) so it shares the deployment's durable
// state; it is not part of the CAS object layout.
type LayerFSVideoJobJournal struct {
	Dir string
}

var _ VideoJobJournal = (*LayerFSVideoJobJournal)(nil)

// NewLayerFSVideoJobJournal places the journal under one layerfs root.
func NewLayerFSVideoJobJournal(layerfsRoot string) *LayerFSVideoJobJournal {
	return &LayerFSVideoJobJournal{Dir: filepath.Join(strings.TrimSpace(layerfsRoot), "video-jobs")}
}

// Get implements VideoJobJournal.
func (j *LayerFSVideoJobJournal) Get(ctx context.Context, key string) (VideoJobRecord, bool, error) {
	if j == nil || strings.TrimSpace(j.Dir) == "" {
		return VideoJobRecord{}, false, configError(FamilyVideo, "journal", "video job journal is not configured")
	}
	if err := ctx.Err(); err != nil {
		return VideoJobRecord{}, false, err
	}
	name, err := videoJobJournalName(key)
	if err != nil {
		return VideoJobRecord{}, false, err
	}
	raw, err := os.ReadFile(filepath.Join(j.Dir, name))
	if err != nil {
		if os.IsNotExist(err) {
			return VideoJobRecord{}, false, nil
		}
		return VideoJobRecord{}, false, &Error{
			Family: FamilyVideo, Op: "journal", Kind: KindArtifact,
			Message: "video job journal could not be read", Err: err,
		}
	}
	var record VideoJobRecord
	if err := json.Unmarshal(raw, &record); err != nil {
		return VideoJobRecord{}, false, &Error{
			Family: FamilyVideo, Op: "journal", Kind: KindArtifact,
			Message: "video job journal record is corrupt; refusing to create a duplicate job", Err: err,
		}
	}
	if strings.TrimSpace(record.JobID) == "" {
		return VideoJobRecord{}, false, &Error{
			Family: FamilyVideo, Op: "journal", Kind: KindArtifact,
			Message: "video job journal record has no job id; refusing to create a duplicate job",
		}
	}
	return record, true, nil
}

// Put implements VideoJobJournal atomically.
func (j *LayerFSVideoJobJournal) Put(ctx context.Context, key string, record VideoJobRecord) error {
	if j == nil || strings.TrimSpace(j.Dir) == "" {
		return configError(FamilyVideo, "journal", "video job journal is not configured")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	name, err := videoJobJournalName(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(j.Dir, 0o700); err != nil {
		return &Error{Family: FamilyVideo, Op: "journal", Kind: KindArtifact, Message: "video job journal directory could not be created", Err: err}
	}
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
	if err := os.Rename(tempName, filepath.Join(j.Dir, name)); err != nil {
		return &Error{Family: FamilyVideo, Op: "journal", Kind: KindArtifact, Message: "video job journal record could not be committed", Err: err}
	}
	// Best-effort directory fsync so the rename itself survives a crash. The
	// record is already visible to this process after the rename.
	if dir, err := os.Open(j.Dir); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return nil
}

func videoJobJournalName(key string) (string, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return "", configError(FamilyVideo, "journal", "video job journal key is empty")
	}
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:]) + ".json", nil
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
