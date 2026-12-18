package mediajobs

import (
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

// journal is the tenant-scoped durable job store.
//
// Layout:
//
//	<root>/<tenant>/<jobId>.json
//	<root>/<tenant>/idem-<sha256(tenant, clientJobId)>.json
//
// The idempotency record is written first with O_EXCL, then the job. A crash
// between the two leaves a reservation with no job, which is reported as an
// in-progress error rather than silently creating a second billable job.
type journal struct {
	root string
}

func newJournal(root string) (*journal, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return nil, errors.New("media jobs journal root is empty")
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve media jobs journal root: %w", err)
	}
	return &journal{root: absolute}, nil
}

func (j *journal) tenantDir(tenant string) string {
	return filepath.Join(j.root, tenant)
}

func (j *journal) jobPath(tenant, jobID string) string {
	return filepath.Join(j.tenantDir(tenant), jobID+".json")
}

func (j *journal) idemPath(tenant, clientJobID string) string {
	sum := sha256.Sum256([]byte(tenant + "\x00" + clientJobID))
	return filepath.Join(j.tenantDir(tenant), "idem-"+hex.EncodeToString(sum[:])+".json")
}

// reserveIdempotency claims clientJobID for jobID. reserved=false returns the
// job id an earlier submit recorded. The record is fsynced before the caller
// writes the job, so a crash cannot lead to two jobs under one client key.
func (j *journal) reserveIdempotency(tenant, clientJobID, jobID string) (string, bool, error) {
	dir := j.tenantDir(tenant)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", false, fmt.Errorf("create media job tenant directory: %w", err)
	}
	path := j.idemPath(tenant, clientJobID)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err == nil {
		record := idempotencyRecord{JobID: jobID}
		raw, marshalErr := json.Marshal(record)
		if marshalErr == nil {
			_, marshalErr = file.Write(raw)
		}
		if marshalErr == nil {
			marshalErr = file.Sync()
		}
		closeErr := file.Close()
		if marshalErr == nil {
			marshalErr = closeErr
		}
		if marshalErr != nil {
			_ = os.Remove(path)
			return "", false, fmt.Errorf("write media job idempotency record: %w", marshalErr)
		}
		syncDir(dir)
		return "", true, nil
	}
	if !errors.Is(err, fs.ErrExist) {
		return "", false, fmt.Errorf("reserve media job idempotency record: %w", err)
	}
	// The winner created the file with O_EXCL and is writing it now. A
	// concurrent loser can observe the empty/partial record; retry briefly
	// instead of reporting corruption. A crashed winner still fails closed.
	var lastErr error
	for attempt := 0; attempt < 200; attempt++ {
		raw, readErr := os.ReadFile(path)
		if readErr == nil {
			var record idempotencyRecord
			if err := json.Unmarshal(raw, &record); err == nil && strings.TrimSpace(record.JobID) != "" {
				return record.JobID, false, nil
			}
			lastErr = errors.New("media job idempotency record is empty or corrupt")
		} else {
			lastErr = readErr
		}
		time.Sleep(5 * time.Millisecond)
	}
	return "", false, fmt.Errorf("read media job idempotency record: %w", lastErr)
}

func (j *journal) removeIdempotency(tenant, clientJobID string) {
	_ = os.Remove(j.idemPath(tenant, clientJobID))
}

type idempotencyRecord struct {
	JobID string `json:"jobId"`
}

// put writes one job atomically. The caller serializes writes for a job id in
// this process; the rename makes a concurrent reader see either the old or the
// new record, never a torn one.
func (j *journal) put(job Job) error {
	dir := j.tenantDir(job.TenantID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create media job tenant directory: %w", err)
	}
	raw, err := json.Marshal(job)
	if err != nil {
		return fmt.Errorf("encode media job: %w", err)
	}
	path := j.jobPath(job.TenantID, job.ID)
	temp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("create media job temp file: %w", err)
	}
	tempName := temp.Name()
	defer func() { _ = os.Remove(tempName) }()
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return fmt.Errorf("secure media job temp file: %w", err)
	}
	if _, err := temp.Write(raw); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write media job: %w", err)
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return fmt.Errorf("sync media job: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close media job: %w", err)
	}
	if err := os.Rename(tempName, path); err != nil {
		return fmt.Errorf("commit media job: %w", err)
	}
	syncDir(dir)
	return nil
}

func (j *journal) get(tenant, jobID string) (Job, error) {
	raw, err := os.ReadFile(j.jobPath(tenant, jobID))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Job{}, ErrNotFound
		}
		return Job{}, err
	}
	var job Job
	if err := json.Unmarshal(raw, &job); err != nil {
		return Job{}, fmt.Errorf("read media job %s: %w", jobID, err)
	}
	job.TenantID = tenant
	return job, nil
}

// list returns every job in the journal. The tenant comes from the directory
// name; idempotency records and temp files are skipped.
func (j *journal) list() ([]Job, error) {
	tenants, err := os.ReadDir(j.root)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var jobs []Job
	for _, tenantEntry := range tenants {
		if !tenantEntry.IsDir() || strings.HasPrefix(tenantEntry.Name(), ".") {
			continue
		}
		tenant := tenantEntry.Name()
		entries, err := os.ReadDir(j.tenantDir(tenant))
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "idem-") || !strings.HasSuffix(name, ".json") {
				continue
			}
			jobID := strings.TrimSuffix(name, ".json")
			job, err := j.get(tenant, jobID)
			if err != nil {
				continue
			}
			jobs = append(jobs, job)
		}
	}
	return jobs, nil
}

// syncDir is best-effort: the record is already readable after rename; a
// directory fsync only improves crash durability.
func syncDir(dir string) {
	handle, err := os.Open(dir)
	if err != nil {
		return
	}
	_ = handle.Sync()
	_ = handle.Close()
}
