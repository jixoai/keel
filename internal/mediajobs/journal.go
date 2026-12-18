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
	"sync"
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
	mu   sync.Mutex
	// claims serializes reserveIdempotency per client key in this process. The
	// stale-reclaim path must not let one goroutine rename the claim another
	// goroutine just created.
	claims map[string]*sync.Mutex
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
	return &journal{root: absolute, claims: make(map[string]*sync.Mutex)}, nil
}

func (j *journal) claimMutex(path string) *sync.Mutex {
	j.mu.Lock()
	defer j.mu.Unlock()
	mutex := j.claims[path]
	if mutex == nil {
		mutex = &sync.Mutex{}
		j.claims[path] = mutex
	}
	return mutex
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

// idempotencyStaleAfter releases a claim whose job was never written (a crash
// between the O_EXCL claim and the job rename). A live claim is never older
// than this: Submit writes the job immediately after the claim.
const idempotencyStaleAfter = 10 * time.Minute

// reserveIdempotency claims clientJobID for jobID. reserved=false returns the
// job id an earlier submit recorded. The record is fsynced before the caller
// writes the job, so a crash cannot lead to two jobs under one client key.
// A dangling claim older than idempotencyStaleAfter is released and reclaimed,
// so a crash cannot burn clientJobId forever.
func (j *journal) reserveIdempotency(tenant, clientJobID, jobID string) (string, bool, error) {
	path := j.idemPath(tenant, clientJobID)
	claim := j.claimMutex(path)
	claim.Lock()
	defer claim.Unlock()
	dir := j.tenantDir(tenant)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", false, fmt.Errorf("create media job tenant directory: %w", err)
	}
	for {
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
		record, readErr := readIdempotencyRecord(path)
		if readErr == nil {
			if _, statErr := os.Stat(j.jobPath(tenant, record.JobID)); statErr == nil {
				return record.JobID, false, nil
			}
			if idempotencyStale(path) {
				// A crashed submit left a claim without a job. Release it and
				// let this submit create a job instead of permanently failing.
				// Rename is the compare-and-swap: only one concurrent reclaimer
				// can move the stale record, so another goroutine cannot delete
				// the new claim that replaces it.
				if err := j.releaseStaleClaim(path); err != nil {
					return "", false, err
				}
				continue
			}
			return record.JobID, false, nil
		}
		if idempotencyStale(path) {
			if err := j.releaseStaleClaim(path); err != nil {
				return "", false, err
			}
			continue
		}
		return "", false, fmt.Errorf("read media job idempotency record: %w", readErr)
	}
}

// releaseStaleClaim atomically moves a stale idempotency record out of the
// claim path. Only one concurrent reclaimer can rename it; the loser retries
// and will see either no claim or the winner's new one.
func (j *journal) releaseStaleClaim(path string) error {
	dir := filepath.Dir(path)
	temp, err := os.CreateTemp(dir, ".stale-*")
	if err != nil {
		return fmt.Errorf("create stale media job claim marker: %w", err)
	}
	tempName := temp.Name()
	_ = temp.Close()
	// Rename over a unique, already-removed temp path; a random CreateTemp name
	// makes another actor's collision practically impossible.
	_ = os.Remove(tempName)
	// Rename is the compare-and-swap; a Windows reader holding the stale claim
	// can surface the same transient sharing violation as a job commit.
	if err := renameWithRetry(path, tempName); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			// Another reclaimer won the race; the caller retries and sees the
			// winner's claim (or claims a fresh record itself).
			return nil
		}
		return fmt.Errorf("release stale media job claim: %w", err)
	}
	_ = os.Remove(tempName)
	return nil
}

// readIdempotencyRecord retries the winner's partial write window (the file is
// created before its payload is fsynced). Each read carries the bounded
// sharing/access-denied retry; a persistent sharing failure is returned instead
// of being multiplied by this loop.
func readIdempotencyRecord(path string) (idempotencyRecord, error) {
	var lastErr error
	for attempt := 0; attempt < 200; attempt++ {
		raw, err := readFileWithRetry(path)
		if err == nil {
			var record idempotencyRecord
			if err := json.Unmarshal(raw, &record); err == nil && strings.TrimSpace(record.JobID) != "" {
				return record, nil
			}
			lastErr = errors.New("media job idempotency record is empty or corrupt")
		} else {
			if transientFSError(err) {
				// readFileWithRetry already spent the bounded sharing budget;
				// retrying here again would stall a submit for seconds.
				return idempotencyRecord{}, err
			}
			lastErr = err
		}
		time.Sleep(5 * time.Millisecond)
	}
	return idempotencyRecord{}, lastErr
}

func idempotencyStale(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return time.Since(info.ModTime()) > idempotencyStaleAfter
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
	if err := renameWithRetry(tempName, path); err != nil {
		return fmt.Errorf("commit media job: %w", err)
	}
	syncDir(dir)
	return nil
}

func (j *journal) get(tenant, jobID string) (Job, error) {
	raw, err := readFileWithRetry(j.jobPath(tenant, jobID))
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
// name; idempotency records and temp files are skipped. A serving process uses
// listTenant so it never reads another tenant's job input.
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
		tenantJobs, err := j.listTenant(tenantEntry.Name())
		if err != nil {
			continue
		}
		jobs = append(jobs, tenantJobs...)
	}
	return jobs, nil
}

// listTenant returns one tenant's jobs. A missing tenant directory is empty,
// not an error (a fresh deployment has no jobs yet).
func (j *journal) listTenant(tenant string) ([]Job, error) {
	entries, err := os.ReadDir(j.tenantDir(tenant))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var jobs []Job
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
