package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/blob"
	"github.com/jixoai/keel/internal/host"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/placement"
	placementwiring "github.com/jixoai/keel/internal/placement/wiring"
	"github.com/jixoai/keel/internal/quota"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/stream"
)

// placementFixture is the production wiring over a real database: the same
// placement gate, claim-time admission kernel and HTTP server the runtime
// boots. Inputs commit a pending Run; the first claim is the sole placement
// reservation point (design 4.6).
type placementFixture struct {
	st       *store.Store
	kern     *kernel.Kernel
	runtime  *placementwiring.Runtime
	server   *httptest.Server
	client   *http.Client
	tenant   uuid.UUID
	workerID string
}

type placementFixtureOptions struct {
	tenantRunLimit   int
	defaultGroupRuns int
}

func newPlacementFixture(t *testing.T, opts placementFixtureOptions) *placementFixture {
	t.Helper()
	ctx := context.Background()
	// The kernel binds only SQLite, so the production fixture runs on a real
	// SQLite control/tenant pair (no KEEL_TEST_DSN): the same placement gate,
	// claim-time admission and HTTP server the runtime boots.
	dir := t.TempDir()
	st, err := store.Open(ctx, store.Config{
		Backend:         store.BackendSQLite,
		DSN:             "sqlite:" + filepath.Join(dir, "control.db"),
		SQLiteTenantDir: filepath.Join(dir, "tenants"),
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	limits := quota.New(host.QuotaConfig{RunConcurrency: opts.tenantRunLimit})
	tenantLimit := func(ctx context.Context, tenantID uuid.UUID) (int, error) {
		resolved, err := limits.Quota(ctx, tenantID)
		if err != nil {
			return 0, err
		}
		return resolved.RunConcurrency, nil
	}
	kernelLog, err := kernel.NewSQLite(st, kernel.WithSQLitePlacementAdmission(tenantLimit))
	if err != nil {
		st.Close()
		t.Fatalf("kernel migrate: %v", err)
	}
	kern := kernel.New(kernelLog, kernel.Options{})
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	workerID := "http-e2e-" + uuid.NewString()[:8]
	rt, err := placementwiring.New(placementwiring.Config{
		Store:                    st,
		Kernel:                   kern,
		Quota:                    limits,
		WorkerID:                 workerID,
		Strategy:                 placement.Pack,
		DefaultMaxConcurrentRuns: opts.defaultGroupRuns,
		Logger:                   log,
	})
	if err != nil {
		st.Close()
		t.Fatalf("placement wiring: %v", err)
	}
	hub := NewHub(st, log)
	hubCtx, cancelHub := context.WithCancel(ctx)
	go hub.Run(hubCtx)
	srv := New(Config{
		Store:     st,
		Hub:       hub,
		Edge:      rt.Edge,
		Placement: rt.Gate,
		Events:    kern,
		Blobs:     blob.NewReader(st, 16, 1),
		Uploader:  &blob.Uploader{Store: st, CASDir: t.TempDir()},
		Scheduler: stream.NewScheduler(100),
		Admitter:  stream.NewAdmitter(1000, 2000),
		Metrics:   &stream.Metrics{},
		Logger:    log,
	})
	hs := httptest.NewServer(srv)
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "placement-http-"+tenant.String()[:8]); err != nil {
		hs.Close()
		st.Close()
		t.Fatalf("create tenant: %v", err)
	}
	t.Cleanup(func() {
		hs.Close()
		cancelHub()
		st.Close()
	})
	return &placementFixture{st: st, kern: kern, runtime: rt, server: hs, client: hs.Client(), tenant: tenant, workerID: workerID}
}

func (f *placementFixture) session(t *testing.T) uuid.UUID {
	t.Helper()
	session := uuid.New()
	if err := f.st.CreateSession(context.Background(), f.tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	return session
}

func (f *placementFixture) group(t *testing.T, name string, maxRuns int) placement.Group {
	t.Helper()
	group, err := f.runtime.Service.CreateGroup(context.Background(), placement.GroupSpec{
		TenantID: f.tenant, Name: name, MaxConcurrentRuns: maxRuns,
	})
	if err != nil {
		t.Fatalf("create group %s: %v", name, err)
	}
	return group
}

func (f *placementFixture) join(t *testing.T, session, group uuid.UUID) {
	t.Helper()
	if _, err := f.runtime.Service.Join(context.Background(), placement.JoinRequest{
		TenantID: f.tenant, SessionID: session, GroupID: &group,
		WorkerID: f.workerID, TTL: time.Minute,
	}); err != nil {
		t.Fatalf("join session into group: %v", err)
	}
}

type placementHTTPResult struct {
	code   int
	header http.Header
	body   map[string]any
}

func (f *placementFixture) post(t *testing.T, path string, body any) placementHTTPResult {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	req, err := http.NewRequest(http.MethodPost, f.server.URL+path, bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", f.tenant.String())
	resp, err := f.client.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	defer resp.Body.Close()
	var decoded map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&decoded)
	return placementHTTPResult{code: resp.StatusCode, header: resp.Header, body: decoded}
}

func (f *placementFixture) input(t *testing.T, session uuid.UUID, requestID, text string) placementHTTPResult {
	t.Helper()
	return f.post(t, "/v1/sessions/"+session.String()+"/input",
		map[string]string{"text": text, "requestId": requestID})
}

func (f *placementFixture) claim(t *testing.T, session uuid.UUID) (kernel.Lease, error) {
	t.Helper()
	return f.kern.ClaimScope(context.Background(),
		kernel.Scope{TenantID: f.tenant, SessionID: session}, f.workerID, time.Minute)
}

func (f *placementFixture) mustClaim(t *testing.T, session uuid.UUID) kernel.Lease {
	t.Helper()
	lease, err := f.claim(t, session)
	if err != nil {
		t.Fatalf("claim %s: %v", session, err)
	}
	return lease
}

func (f *placementFixture) finish(t *testing.T, session uuid.UUID, lease kernel.Lease, seq int64) {
	t.Helper()
	if err := f.kern.Finish(context.Background(), kernel.FinishRequest{
		Lease: lease, Cursor: seq, ReadThrough: seq, MaxAttempts: 3,
	}); err != nil {
		t.Fatalf("finish %s: %v", session, err)
	}
}

func (f *placementFixture) runRow(t *testing.T, session uuid.UUID) (status string, group *uuid.UUID, eventSeq int64) {
	t.Helper()
	var groupText string
	ctx := context.Background()
	err := f.st.TenantRead(ctx, f.tenant, func(q store.TenantQuerier) error {
		if err := q.QueryRow(ctx,
			`SELECT status, COALESCE(group_id, '') FROM runs
			  WHERE tenant_id = ?1 AND session_id = ?2
			  ORDER BY created_at, run_id LIMIT 1`,
			f.tenant.String(), session.String()).Scan(&status, &groupText); err != nil {
			return err
		}
		return q.QueryRow(ctx,
			`SELECT COALESCE(max(seq), 0) FROM events WHERE tenant_id = ?1 AND session_id = ?2 AND kind = 'user.message'`,
			f.tenant.String(), session.String()).Scan(&eventSeq)
	})
	if err != nil {
		t.Fatalf("read run row: %v", err)
	}
	if groupText != "" {
		parsed, err := uuid.Parse(groupText)
		if err != nil {
			t.Fatalf("parse run group %q: %v", groupText, err)
		}
		group = &parsed
	}
	return status, group, eventSeq
}

func (f *placementFixture) runQueue(t *testing.T, session uuid.UUID) (reason, block string, queueSeq int64) {
	t.Helper()
	var reasonRaw, blockRaw sql.NullString
	var seqRaw sql.NullInt64
	ctx := context.Background()
	if err := f.st.TenantRead(ctx, f.tenant, func(q store.TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT queue_reason, queue_block_reason, queue_seq FROM runs
			  WHERE tenant_id = ?1 AND session_id = ?2
			  ORDER BY created_at, run_id LIMIT 1`,
			f.tenant.String(), session.String()).Scan(&reasonRaw, &blockRaw, &seqRaw)
	}); err != nil {
		t.Fatalf("read run queue state: %v", err)
	}
	return reasonRaw.String, blockRaw.String, seqRaw.Int64
}

func (f *placementFixture) runRows(t *testing.T, session uuid.UUID) int {
	t.Helper()
	var n int
	ctx := context.Background()
	if err := f.st.TenantRead(ctx, f.tenant, func(q store.TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT count(*) FROM runs WHERE tenant_id = ?1 AND session_id = ?2`,
			f.tenant.String(), session.String()).Scan(&n)
	}); err != nil {
		t.Fatalf("count run rows: %v", err)
	}
	return n
}

func (f *placementFixture) attemptCount(t *testing.T, session uuid.UUID) int {
	t.Helper()
	var n int
	ctx := context.Background()
	if err := f.st.TenantRead(ctx, f.tenant, func(q store.TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT count(*) FROM run_attempts a
			  WHERE a.tenant_id = ?1 AND a.run_id = (
			      SELECT run_id FROM runs WHERE tenant_id = ?1 AND session_id = ?2
			      ORDER BY created_at, run_id LIMIT 1)`,
			f.tenant.String(), session.String()).Scan(&n)
	}); err != nil {
		t.Fatalf("count attempts: %v", err)
	}
	return n
}

func (f *placementFixture) activeGroupRuns(t *testing.T, group uuid.UUID) int {
	t.Helper()
	var n int
	ctx := context.Background()
	if err := f.st.TenantRead(ctx, f.tenant, func(q store.TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT count(*) FROM runs WHERE tenant_id = ?1 AND group_id = ?2
			  AND status IN ('pending','running')`,
			f.tenant.String(), group.String()).Scan(&n)
	}); err != nil {
		t.Fatalf("count active group runs: %v", err)
	}
	return n
}

// TestPlacementHTTPAdmitOK is the new happy path: HTTP accepts the input and
// creates a pending Run with no group; the first claim runs placement admission
// (design 4.6), stamps the pack group and starts the attempt.
func TestPlacementHTTPAdmitOK(t *testing.T) {
	f := newPlacementFixture(t, placementFixtureOptions{defaultGroupRuns: 2})
	session := f.session(t)

	res := f.input(t, session, "admit-ok", "hello")
	if res.code != http.StatusCreated {
		t.Fatalf("input = %d %v, want 201", res.code, res.body)
	}
	status, groupID, seq := f.runRow(t, session)
	if status != "pending" || groupID != nil || seq != 1 {
		t.Fatalf("pre-claim run = status %q group %v seq %d, want pending/no-group/seq 1", status, groupID, seq)
	}
	if n := f.attemptCount(t, session); n != 0 {
		t.Fatalf("pre-claim attempts = %d, want 0", n)
	}
	lease := f.mustClaim(t, session)
	if !lease.PendingInput {
		t.Fatalf("claim = %+v, want pending input", lease)
	}
	status, groupID, _ = f.runRow(t, session)
	if status != "running" || groupID == nil || *groupID == uuid.Nil {
		t.Fatalf("claimed run = status %q group %v, want running with a group", status, groupID)
	}
	placed, err := f.runtime.Service.Store().GetPlacement(context.Background(), f.tenant, session)
	if err != nil {
		t.Fatalf("read placement: %v", err)
	}
	if placed.GroupID != *groupID {
		t.Fatalf("placement group = %s, run group = %s", placed.GroupID, *groupID)
	}
	group, err := f.runtime.Service.GetGroup(context.Background(), f.tenant, placed.GroupID)
	if err != nil {
		t.Fatalf("get group: %v", err)
	}
	if group.Name != placement.PackDefaultGroupName {
		t.Fatalf("group = %q, want %q", group.Name, placement.PackDefaultGroupName)
	}
	if n := f.attemptCount(t, session); n != 1 {
		t.Fatalf("claimed attempts = %d, want 1", n)
	}
}

// TestPlacementHTTPEventsPreflight pins P1-2: POST /v1/sessions/{id}/events
// with user.message applies Placement.Prepare before Edge.Commit. A fresh
// session gets a placement row at accept time so the pending Run is claimable
// in one claim instead of bouncing to placement_unavailable forever.
func TestPlacementHTTPEventsPreflight(t *testing.T) {
	f := newPlacementFixture(t, placementFixtureOptions{defaultGroupRuns: 2})
	session := f.session(t)

	res := f.post(t, "/v1/sessions/"+session.String()+"/events", map[string]any{
		"kind":    "user.message",
		"payload": map[string]any{"text": "edge hello", "requestId": "edge-fresh"},
	})
	if res.code != http.StatusCreated {
		t.Fatalf("POST /events = %d %v, want 201", res.code, res.body)
	}
	placed, err := f.runtime.Service.Store().GetPlacement(context.Background(), f.tenant, session)
	if err != nil {
		t.Fatalf("placement after /events: %v", err)
	}
	if placed.WorkerID != f.workerID {
		t.Fatalf("placement worker = %q, want %q", placed.WorkerID, f.workerID)
	}
	if status, groupID, _ := f.runRow(t, session); status != "pending" || groupID != nil {
		t.Fatalf("pre-claim /events run = status %q group %v, want pending/no-group", status, groupID)
	}
	lease := f.mustClaim(t, session)
	if !lease.PendingInput {
		t.Fatalf("claim after /events = %+v, want pending input", lease)
	}
	if status, groupID, _ := f.runRow(t, session); status != "running" || groupID == nil {
		t.Fatalf("claimed /events run = status %q group %v, want running with group", status, groupID)
	}
}

// TestPlacementHTTPEventsRecoversMissingPlacement pins the recovery half: a
// pending Run stranded without a placement row (accepted before the edge
// preflight) becomes claimable after a user.message POST /events commits and
// runs the placement preflight.
func TestPlacementHTTPEventsRecoversMissingPlacement(t *testing.T) {
	f := newPlacementFixture(t, placementFixtureOptions{defaultGroupRuns: 2})
	session := f.session(t)
	if err := f.st.EnqueueRun(context.Background(), f.tenant, session); err != nil {
		t.Fatalf("enqueue pending run without placement: %v", err)
	}
	if _, err := f.runtime.Service.Store().GetPlacement(context.Background(), f.tenant, session); err == nil {
		t.Fatal("fixture unexpectedly has a placement before /events")
	}
	res := f.post(t, "/v1/sessions/"+session.String()+"/events", map[string]any{
		"kind":    "user.message",
		"payload": map[string]any{"text": "recover", "requestId": "edge-recover"},
	})
	if res.code != http.StatusCreated {
		t.Fatalf("POST /events recovery = %d %v, want 201", res.code, res.body)
	}
	if _, err := f.runtime.Service.Store().GetPlacement(context.Background(), f.tenant, session); err != nil {
		t.Fatalf("placement after recovery /events: %v", err)
	}
	lease := f.mustClaim(t, session)
	if lease.Scope.SessionID != session {
		t.Fatalf("recovered claim = %+v, want session %s", lease, session)
	}
	status, groupID, _ := f.runRow(t, session)
	if status != "running" || groupID == nil {
		t.Fatalf("recovered run = status %q group %v, want running with group", status, groupID)
	}
}

// TestPlacementHTTPGroupFullClaimQueues pins the claim-time full-group path:
// HTTP accepts and durably commits both inputs; the second claim is the point
// that queues it with a block reason, FIFO position and ETA, and promotion
// makes it claimable after the holder settles.
func TestPlacementHTTPGroupFullClaimQueues(t *testing.T) {
	f := newPlacementFixture(t, placementFixtureOptions{})
	group := f.group(t, "limited", 1)
	running, waiting := f.session(t), f.session(t)
	f.join(t, running, group.GroupID)
	f.join(t, waiting, group.GroupID)

	if res := f.input(t, running, "slot-1", "first"); res.code != http.StatusCreated {
		t.Fatalf("first input = %d %v", res.code, res.body)
	}
	holder := f.mustClaim(t, running)
	_, _, holderSeq := f.runRow(t, running)
	if holderSeq != 1 {
		t.Fatalf("holder user.message seq = %d, want 1", holderSeq)
	}
	if err := f.runtime.Service.ObserveRunDuration(context.Background(), f.tenant, running, 2*time.Second); err != nil {
		t.Fatalf("observe duration: %v", err)
	}

	if res := f.input(t, waiting, "slot-2", "second"); res.code != http.StatusCreated {
		t.Fatalf("second input = %d %v, want 201 (durable before claim)", res.code, res.body)
	}
	if status, groupID, seq := f.runRow(t, waiting); status != "pending" || groupID != nil || seq != 1 {
		t.Fatalf("pre-claim waiting run = %q group %v seq %d, want pending/no-group/1", status, groupID, seq)
	}
	if _, err := f.claim(t, waiting); !errors.Is(err, kernel.ErrNoRunnable) {
		t.Fatalf("claim of full-group run = %v, want ErrNoRunnable", err)
	}
	status, groupID, _ := f.runRow(t, waiting)
	reason, block, queueSeq := f.runQueue(t, waiting)
	if status != "queued" || reason != "placement" || block != "group_concurrency" ||
		groupID == nil || *groupID != group.GroupID || queueSeq == 0 {
		t.Fatalf("queued waiting run = status %q reason %q block %q group %v seq %d",
			status, reason, block, groupID, queueSeq)
	}
	if n := f.attemptCount(t, waiting); n != 0 {
		t.Fatalf("blocked claim attempts = %d, want 0", n)
	}
	queued, err := f.runtime.Service.QueueState(context.Background(), f.tenant, waiting)
	if err != nil || !queued.Queued || queued.Position != 1 || queued.Active != 1 || queued.Limit != 1 ||
		queued.GroupID != group.GroupID || !queued.ETA.Known || queued.ETA.Wait != 2*time.Second {
		t.Fatalf("queue state = %+v err=%v, want position 1 active 1 limit 1 eta 2s", queued, err)
	}
	if got := f.activeGroupRuns(t, group.GroupID); got != 1 {
		t.Fatalf("active group runs = %d, want 1 (the queued row holds no slot)", got)
	}

	// The running attempt settles; promotion makes the queued head pending and
	// the next claim re-runs admission and starts it.
	f.finish(t, running, holder, holderSeq)
	promoted, err := f.runtime.Service.PromoteQueued(context.Background(), f.tenant)
	if err != nil || len(promoted) != 1 || promoted[0].SessionID != waiting {
		t.Fatalf("promotion = %+v err=%v, want waiting promoted", promoted, err)
	}
	status, _, _ = f.runRow(t, waiting)
	if status != "pending" {
		t.Fatalf("run after promotion = %q, want pending", status)
	}
	waitingLease := f.mustClaim(t, waiting)
	if !waitingLease.PendingInput {
		t.Fatalf("promoted claim = %+v, want pending input", waitingLease)
	}
	if got := f.activeGroupRuns(t, group.GroupID); got != 1 {
		t.Fatalf("active group runs after promotion/claim = %d, want 1", got)
	}
}

// TestPlacementHTTPTenantQuotaAcrossGroups proves grouping cannot oversell the
// tenant quota under claim-time admission: both inputs are committed durably,
// the second claim blocks with tenant_quota, and after the holder settles
// promotion + claim admit it.
func TestPlacementHTTPTenantQuotaAcrossGroups(t *testing.T) {
	f := newPlacementFixture(t, placementFixtureOptions{tenantRunLimit: 1})
	groupA := f.group(t, "quota-a", 0)
	groupB := f.group(t, "quota-b", 0)
	sessionA, sessionB := f.session(t), f.session(t)
	f.join(t, sessionA, groupA.GroupID)
	f.join(t, sessionB, groupB.GroupID)

	if res := f.input(t, sessionA, "quota-a-1", "a"); res.code != http.StatusCreated {
		t.Fatalf("group A input = %d %v", res.code, res.body)
	}
	holder := f.mustClaim(t, sessionA)
	_, _, holderSeq := f.runRow(t, sessionA)

	if res := f.input(t, sessionB, "quota-b-1", "b"); res.code != http.StatusCreated {
		t.Fatalf("cross-group input = %d %v, want 201 (durable before claim)", res.code, res.body)
	}
	if _, err := f.claim(t, sessionB); !errors.Is(err, kernel.ErrNoRunnable) {
		t.Fatalf("claim under spent tenant quota = %v, want ErrNoRunnable", err)
	}
	status, groupID, _ := f.runRow(t, sessionB)
	reason, block, _ := f.runQueue(t, sessionB)
	if status != "queued" || reason != "placement" || block != "tenant_quota" ||
		groupID == nil || *groupID != groupB.GroupID {
		t.Fatalf("quota-blocked run = status %q reason %q block %q group %v",
			status, reason, block, groupID)
	}
	if n := f.attemptCount(t, sessionB); n != 0 {
		t.Fatalf("quota-blocked attempts = %d, want 0", n)
	}

	f.finish(t, sessionA, holder, holderSeq)
	promoted, err := f.runtime.Service.PromoteQueued(context.Background(), f.tenant)
	if err != nil || len(promoted) != 1 || promoted[0].SessionID != sessionB {
		t.Fatalf("promotion after quota release = %+v err=%v, want session B", promoted, err)
	}
	f.mustClaim(t, sessionB)
	status, groupID, _ = f.runRow(t, sessionB)
	if status != "running" || groupID == nil || *groupID != groupB.GroupID {
		t.Fatalf("session B after claim = status %q group %v, want running in %s", status, groupID, groupB.GroupID)
	}
}

// TestPlacementHTTPConcurrentAdmissionsNoOversell fires concurrent HTTP inputs
// (all 201 durable) and then concurrent claims: exactly the group limit starts
// attempts, the rest become queued/placement with no attempt, and no input or
// slot is lost.
func TestPlacementHTTPConcurrentAdmissionsNoOversell(t *testing.T) {
	f := newPlacementFixture(t, placementFixtureOptions{})
	const limit = 3
	const attempts = 12
	group := f.group(t, "race", limit)
	sessions := make([]uuid.UUID, attempts)
	for i := range sessions {
		sessions[i] = f.session(t)
		f.join(t, sessions[i], group.GroupID)
	}
	var other int
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i, session := range sessions {
		i, session := i, session
		wg.Add(1)
		go func() {
			defer wg.Done()
			res := f.input(t, session, fmt.Sprintf("race-%d", i), "race")
			if res.code != http.StatusCreated {
				mu.Lock()
				other++
				mu.Unlock()
				t.Errorf("race input %d = %d %v, want 201", i, res.code, res.body)
			}
		}()
	}
	wg.Wait()
	if other != 0 {
		t.Fatalf("unexpected HTTP failures = %d", other)
	}
	if got := f.runRows(t, sessions[0]); got != 1 {
		t.Fatalf("runs per session = %d, want 1", got)
	}

	var admitted, blocked, claimErrors int
	for _, session := range sessions {
		session := session
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := f.claim(t, session)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				admitted++
			case errors.Is(err, kernel.ErrNoRunnable):
				blocked++
			default:
				claimErrors++
				t.Errorf("claim %s: %v", session, err)
			}
		}()
	}
	wg.Wait()
	if admitted != limit || blocked != attempts-limit || claimErrors != 0 {
		t.Fatalf("admitted=%d blocked=%d errors=%d, want %d/%d/0",
			admitted, blocked, claimErrors, limit, attempts-limit)
	}
	if got := f.activeGroupRuns(t, group.GroupID); got != limit {
		t.Fatalf("active runs in group = %d, want %d", got, limit)
	}
	var committed, stored, waiting int
	ctx := context.Background()
	if err := f.st.TenantRead(ctx, f.tenant, func(q store.TenantQuerier) error {
		if err := q.QueryRow(ctx,
			`SELECT count(*) FROM events WHERE tenant_id = ?1 AND kind = 'user.message'`,
			f.tenant.String()).Scan(&committed); err != nil {
			return err
		}
		if err := q.QueryRow(ctx,
			`SELECT count(*) FROM runs WHERE tenant_id = ?1 AND group_id = ?2 AND status = 'queued'
			    AND queue_reason = 'placement' AND queue_block_reason = 'group_concurrency'`,
			f.tenant.String(), group.GroupID.String()).Scan(&waiting); err != nil {
			return err
		}
		return q.QueryRow(ctx,
			`SELECT count(*) FROM runs WHERE tenant_id = ?1 AND group_id = ?2`,
			f.tenant.String(), group.GroupID.String()).Scan(&stored)
	}); err != nil {
		t.Fatal(err)
	}
	if committed != attempts || stored != attempts {
		t.Fatalf("committed messages=%d run rows=%d, want %d/%d (no input lost, no slot oversold)",
			committed, stored, attempts, attempts)
	}
	if waiting != attempts-limit {
		t.Fatalf("queued rows = %d, want %d", waiting, attempts-limit)
	}
	var activeAttempts int
	if err := f.st.TenantRead(ctx, f.tenant, func(q store.TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT count(*) FROM run_attempts a
			  JOIN runs r ON r.tenant_id = a.tenant_id AND r.run_id = a.run_id
			 WHERE r.tenant_id = ?1 AND r.group_id = ?2
			   AND a.status IN ('running', 'canceling')`,
			f.tenant.String(), group.GroupID.String()).Scan(&activeAttempts)
	}); err != nil {
		t.Fatal(err)
	}
	if activeAttempts != limit {
		t.Fatalf("active attempts = %d, want %d", activeAttempts, limit)
	}
}

// TestPlacementHTTPCancelReleasesSlot settles a claimed run through the
// kernel's cancel outcome and proves the slot is free for the next claim.
func TestPlacementHTTPCancelReleasesSlot(t *testing.T) {
	f := newPlacementFixture(t, placementFixtureOptions{})
	group := f.group(t, "cancel", 1)
	cancelled, next := f.session(t), f.session(t)
	f.join(t, cancelled, group.GroupID)
	f.join(t, next, group.GroupID)

	if res := f.input(t, cancelled, "cancel-1", "long task"); res.code != http.StatusCreated {
		t.Fatalf("input = %d %v", res.code, res.body)
	}
	ctx := context.Background()
	lease := f.mustClaim(t, cancelled)
	_, _, seq := f.runRow(t, cancelled)
	if err := f.kern.Finish(ctx, kernel.FinishRequest{
		Lease: lease, Cursor: seq, ReadThrough: seq, Err: nil, MaxAttempts: 3, Cancelled: true,
	}); err != nil {
		t.Fatalf("cancel finish: %v", err)
	}
	status, _, _ := f.runRow(t, cancelled)
	if status != "failed" {
		t.Fatalf("cancelled run status = %q, want failed (the terminal policy)", status)
	}
	if got := f.activeGroupRuns(t, group.GroupID); got != 0 {
		t.Fatalf("active group runs after cancel = %d, want 0", got)
	}
	if res := f.input(t, next, "cancel-2", "after cancel"); res.code != http.StatusCreated {
		t.Fatalf("input after cancel = %d %v, want 201", res.code, res.body)
	}
	nextLease := f.mustClaim(t, next)
	if nextLease.Scope.SessionID != next {
		t.Fatalf("claim after cancel = %+v, want next session", nextLease)
	}
	status, groupID, _ := f.runRow(t, next)
	if status != "running" || groupID == nil || *groupID != group.GroupID {
		t.Fatalf("next run = status %q group %v, want running in %s", status, groupID, group.GroupID)
	}
}

// TestPlacementHTTPCrashPendingConverges simulates a stale pending Run created
// without input (the legacy facility path), then proves a new input is durably
// accepted, its claim queues behind the stale holder, and after the stale run
// settles promotion makes it claimable.
func TestPlacementHTTPCrashPendingConverges(t *testing.T) {
	f := newPlacementFixture(t, placementFixtureOptions{})
	group := f.group(t, "crash", 1)
	stale, next := f.session(t), f.session(t)
	f.join(t, stale, group.GroupID)
	f.join(t, next, group.GroupID)

	admission, err := f.runtime.Gate.Admit(context.Background(), f.tenant, stale)
	if err != nil {
		t.Fatalf("admit before crash: %v", err)
	}
	status, groupID, seq := f.runRow(t, stale)
	if status != "pending" || groupID == nil || *groupID != admission.GroupID || seq != 0 {
		t.Fatalf("pre-crash run = %q group %v seq %d", status, groupID, seq)
	}
	res := f.input(t, next, "crash-next", "blocked while the stale run holds the slot")
	if res.code != http.StatusCreated {
		t.Fatalf("input while stale pending run holds the slot = %d %v, want 201", res.code, res.body)
	}
	if status, groupID, seq := f.runRow(t, next); status != "pending" || groupID != nil || seq != 1 {
		t.Fatalf("next run before claim = %q group %v seq %d, want pending/no-group/1", status, groupID, seq)
	}
	if _, err := f.claim(t, next); !errors.Is(err, kernel.ErrNoRunnable) {
		t.Fatalf("claim behind stale holder = %v, want ErrNoRunnable", err)
	}
	status, groupID, _ = f.runRow(t, next)
	reason, block, _ := f.runQueue(t, next)
	if status != "queued" || reason != "placement" || block != "group_concurrency" ||
		groupID == nil || *groupID != group.GroupID {
		t.Fatalf("blocked next run = status %q reason %q block %q group %v", status, reason, block, groupID)
	}

	// Restart: a worker claims the stale pending row, sees no owed input, and
	// settles it; promotion makes the queued input pending.
	ctx := context.Background()
	lease := f.mustClaim(t, stale)
	if err := f.kern.Finish(ctx, kernel.FinishRequest{Lease: lease, MaxAttempts: 3}); err != nil {
		t.Fatalf("restart settle: %v", err)
	}
	status, _, _ = f.runRow(t, stale)
	if status != "done" {
		t.Fatalf("stale run after restart = %q, want done", status)
	}
	promoted, err := f.runtime.Service.PromoteQueued(ctx, f.tenant)
	if err != nil || len(promoted) != 1 || promoted[0].SessionID != next {
		t.Fatalf("promotion after restart = %+v err=%v, want next promoted", promoted, err)
	}
	status, _, _ = f.runRow(t, next)
	if status != "pending" {
		t.Fatalf("queued run after promotion = %q, want pending", status)
	}
	f.mustClaim(t, next)
	if got := f.activeGroupRuns(t, group.GroupID); got != 1 {
		t.Fatalf("active runs after convergence = %d, want the promoted run (1)", got)
	}
	if res := f.input(t, next, "crash-next-2", "after restart"); res.code != http.StatusCreated {
		t.Fatalf("input after restart = %d %v, want 201", res.code, res.body)
	}
}

// TestPlacementHTTPDrainingGroupClaimBlocks proves a draining group is a
// claim-time placement block (group_status) instead of an HTTP refusal: the
// input commits durably, the claim queues it, and no attempt/slot is taken.
func TestPlacementHTTPDrainingGroupClaimBlocks(t *testing.T) {
	f := newPlacementFixture(t, placementFixtureOptions{})
	group := f.group(t, "draining", 2)
	session := f.session(t)
	f.join(t, session, group.GroupID)
	if _, err := f.runtime.Service.SetGroupStatus(context.Background(), f.tenant, group.GroupID, placement.StatusDraining); err != nil {
		t.Fatalf("drain group: %v", err)
	}

	res := f.input(t, session, "draining-1", "hello")
	if res.code != http.StatusCreated {
		t.Fatalf("input into a draining group = %d %v, want 201 (durable)", res.code, res.body)
	}
	if _, err := f.claim(t, session); !errors.Is(err, kernel.ErrNoRunnable) {
		t.Fatalf("claim into draining group = %v, want ErrNoRunnable", err)
	}
	status, groupID, seq := f.runRow(t, session)
	reason, block, _ := f.runQueue(t, session)
	if status != "queued" || reason != "placement" || block != "group_status" ||
		groupID == nil || *groupID != group.GroupID || seq != 1 {
		t.Fatalf("draining run = status %q reason %q block %q group %v seq %d",
			status, reason, block, groupID, seq)
	}
	if n := f.attemptCount(t, session); n != 0 {
		t.Fatalf("draining claim attempts = %d, want 0", n)
	}
	if got := f.activeGroupRuns(t, group.GroupID); got != 0 {
		t.Fatalf("active runs in draining group = %d, want 0", got)
	}
}

// TestPlacementHTTPTriggerRunClaimGated covers the second enqueue door: POST
// /run answers 202 enqueued and creates a pending Run; the first claim applies
// admission, queues when the group is full, and promotion + claim start it.
func TestPlacementHTTPTriggerRunClaimGated(t *testing.T) {
	f := newPlacementFixture(t, placementFixtureOptions{})
	group := f.group(t, "trigger", 1)
	first, second := f.session(t), f.session(t)
	f.join(t, first, group.GroupID)
	f.join(t, second, group.GroupID)

	firstRes := f.post(t, "/v1/sessions/"+first.String()+"/run", map[string]any{})
	if firstRes.code != http.StatusAccepted {
		t.Fatalf("trigger first = %d %v, want 202", firstRes.code, firstRes.body)
	}
	if enqueued, _ := firstRes.body["enqueued"].(bool); !enqueued {
		t.Fatalf("trigger first body = %v, want enqueued true", firstRes.body)
	}
	firstLease := f.mustClaim(t, first)
	if status, groupID, _ := f.runRow(t, first); status != "running" || groupID == nil || *groupID != group.GroupID {
		t.Fatalf("trigger first after claim = %q group %v, want running in %s", status, groupID, group.GroupID)
	}
	if err := f.st.TenantScoped(context.Background(), f.tenant, func(tx store.TenantTx) error {
		_, err := tx.Exec(context.Background(),
			`INSERT INTO run_duration_samples (tenant_id, group_id, duration_ms)
			 VALUES (?1, ?2, 4000)`, f.tenant.String(), group.GroupID.String())
		return err
	}); err != nil {
		t.Fatalf("insert duration sample: %v", err)
	}
	res := f.post(t, "/v1/sessions/"+second.String()+"/run", map[string]any{})
	if res.code != http.StatusAccepted {
		t.Fatalf("trigger second = %d %v, want 202 enqueued", res.code, res.body)
	}
	if status, groupID, _ := f.runRow(t, second); status != "pending" || groupID != nil {
		t.Fatalf("trigger second before claim = %q group %v, want pending/no-group", status, groupID)
	}
	if _, err := f.claim(t, second); !errors.Is(err, kernel.ErrNoRunnable) {
		t.Fatalf("claim second trigger = %v, want ErrNoRunnable", err)
	}
	queued, err := f.runtime.Service.QueueState(context.Background(), f.tenant, second)
	if err != nil || !queued.Queued || queued.Position != 1 || queued.Active != 1 || queued.Limit != 1 {
		t.Fatalf("trigger queue state = %+v err=%v, want queued position 1 active 1 limit 1", queued, err)
	}
	if !queued.ETA.Known || queued.ETA.Wait != 4*time.Second || queued.ETA.Samples != 1 || queued.ETA.Basis != "group" {
		t.Fatalf("trigger queue ETA = %+v, want known/4s/1/group", queued.ETA)
	}
	if queued.GroupID != group.GroupID {
		t.Fatalf("trigger queue group = %s, want %s", queued.GroupID, group.GroupID)
	}
	if status, _, _ := f.runRow(t, second); status != "queued" {
		t.Fatalf("triggered run status = %q, want queued", status)
	}
	// The trigger run has no user.message; finishing it frees the slot.
	if err := f.kern.Finish(context.Background(), kernel.FinishRequest{Lease: firstLease, MaxAttempts: 3}); err != nil {
		t.Fatalf("finish first trigger: %v", err)
	}
	promoted, err := f.runtime.Service.PromoteQueued(context.Background(), f.tenant)
	if err != nil || len(promoted) != 1 || promoted[0].SessionID != second {
		t.Fatalf("promotion after trigger release = %+v err=%v, want second", promoted, err)
	}
	f.mustClaim(t, second)
	if status, groupID, _ := f.runRow(t, second); status != "running" || groupID == nil || *groupID != group.GroupID {
		t.Fatalf("second trigger after promotion = %q group %v, want running", status, groupID)
	}
}

// TestPlacementHTTPMemoryRefusalDiagnostics pins the wire shape of a memory
// refusal: Active is the active-RUN count (never the number of groups) and
// usedBytes is filled whenever the admission knows the usage.
func TestPlacementHTTPMemoryRefusalDiagnostics(t *testing.T) {
	rec := httptest.NewRecorder()
	err := &placement.CapacityError{
		Reason:     placement.CapacityGroupMemory,
		Resource:   "group_memory",
		Active:     3,
		LimitBytes: 100,
		UsedBytes:  60,
		RetryAfter: 2 * time.Second,
	}
	if !writePlacementError(rec, err) {
		t.Fatal("writePlacementError did not handle the capacity refusal")
	}
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", rec.Code)
	}
	if got := rec.Header().Get("Retry-After"); got != "2" {
		t.Fatalf("Retry-After = %q, want 2", got)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if reason, _ := body["reason"].(string); reason != string(placement.CapacityGroupMemory) {
		t.Fatalf("reason = %v, want %s", body["reason"], placement.CapacityGroupMemory)
	}
	if active, _ := body["active"].(float64); active != 3 {
		t.Fatalf("active = %v, want the 3 active runs", body["active"])
	}
	if used, _ := body["usedBytes"].(float64); used != 60 {
		t.Fatalf("usedBytes = %v, want 60", body["usedBytes"])
	}
	if limit, _ := body["limitBytes"].(float64); limit != 100 {
		t.Fatalf("limitBytes = %v, want 100", body["limitBytes"])
	}
}

// TestPlacementHTTPMemoryEstimateUnavailableAtClaim pins the fail-closed memory
// contract at the claim: HTTP accepts the durable input, the claim sees the
// bounded group without an estimate and terminalizes the Run failed with
// run.admission_failed (no attempt, no run.finished).
func TestPlacementHTTPMemoryEstimateUnavailableAtClaim(t *testing.T) {
	f := newPlacementFixture(t, placementFixtureOptions{})
	group, err := f.runtime.Service.CreateGroup(context.Background(), placement.GroupSpec{
		TenantID: f.tenant, Name: "memory-bounded", MaxConcurrentRuns: 2, MemoryLimitBytes: 64 << 20,
	})
	if err != nil {
		t.Fatalf("create memory group: %v", err)
	}
	session := f.session(t)
	f.join(t, session, group.GroupID)

	res := f.input(t, session, "memory-1", "hello")
	if res.code != http.StatusCreated {
		t.Fatalf("memory-bounded input = %d %v, want 201 (durable before claim)", res.code, res.body)
	}
	if _, err := f.claim(t, session); !errors.Is(err, kernel.ErrNoRunnable) {
		t.Fatalf("claim without memory estimate = %v, want ErrNoRunnable", err)
	}
	status, _, seq := f.runRow(t, session)
	if status != "failed" || seq != 1 {
		t.Fatalf("memory-failed run = status %q seq %d, want failed with committed input", status, seq)
	}
	var lastError string
	ctx := context.Background()
	if err := f.st.TenantRead(ctx, f.tenant, func(q store.TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT COALESCE(last_error, '') FROM runs WHERE tenant_id = ?1 AND session_id = ?2`,
			f.tenant.String(), session.String()).Scan(&lastError)
	}); err != nil {
		t.Fatal(err)
	}
	if lastError != string(placement.ReasonMemoryEstimateUnavailable) {
		t.Fatalf("last_error = %q, want %s", lastError, placement.ReasonMemoryEstimateUnavailable)
	}
	if n := f.attemptCount(t, session); n != 0 {
		t.Fatalf("admission-failed attempts = %d, want 0", n)
	}
	var admissionEvents, finishedEvents int
	if err := f.st.TenantRead(ctx, f.tenant, func(q store.TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT count(*) FILTER (WHERE kind = 'run.admission_failed'),
			        count(*) FILTER (WHERE kind = 'run.finished')
			   FROM events WHERE tenant_id = ?1 AND session_id = ?2`,
			f.tenant.String(), session.String()).Scan(&admissionEvents, &finishedEvents)
	}); err != nil {
		t.Fatal(err)
	}
	if admissionEvents != 1 || finishedEvents != 0 {
		t.Fatalf("events admission_failed=%d run.finished=%d, want 1/0", admissionEvents, finishedEvents)
	}
	var outcome, reason string
	if err := f.st.TenantRead(ctx, f.tenant, func(q store.TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT COALESCE(json_extract(payload, '$.outcome'), ''),
			        COALESCE(json_extract(payload, '$.reason'), '')
			   FROM events
			  WHERE tenant_id = ?1 AND session_id = ?2 AND kind = 'run.admission_failed'`,
			f.tenant.String(), session.String()).Scan(&outcome, &reason)
	}); err != nil {
		t.Fatal(err)
	}
	if outcome != "admission_unschedulable" || reason != string(placement.ReasonMemoryEstimateUnavailable) {
		t.Fatalf("run.admission_failed = outcome %q reason %q", outcome, reason)
	}
	if got := f.activeGroupRuns(t, group.GroupID); got != 0 {
		t.Fatalf("active runs after admission failure = %d, want 0", got)
	}
}
