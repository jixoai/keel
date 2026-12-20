package kernel

// In-append blob references on the SQLite kernel store. The reference row is
// written inside the same tenant transaction as the event, only a complete
// same-tenant blob admits it, a replayed (blob, session, event seq) is a no-op,
// and a rolled-back append leaves neither the ref nor the counter behind.

import (
	"crypto/sha256"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

func completeSQLiteBlob(t *testing.T, f *sqliteLogFixture, tenant uuid.UUID, mime string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	sum := sha256.Sum256(id[:])
	if _, _, err := f.st.CreateBlob(f.ctx, tenant, id, sum[:], 32, mime, store.StoragePGChunked); err != nil {
		t.Fatalf("create blob: %v", err)
	}
	if err := f.st.CompleteBlob(f.ctx, tenant, id, 0); err != nil {
		t.Fatalf("complete blob: %v", err)
	}
	return id
}

func sqliteBlobRefCount(t *testing.T, f *sqliteLogFixture, tenant, blobID uuid.UUID) int32 {
	t.Helper()
	meta, err := f.st.BlobMetaOf(f.ctx, tenant, blobID)
	if err != nil {
		t.Fatalf("blob meta: %v", err)
	}
	return meta.RefCount
}

func sqliteBlobRefRows(t *testing.T, f *sqliteLogFixture, tenant, blobID uuid.UUID) int {
	t.Helper()
	var n int64
	if err := f.st.TenantRead(f.ctx, tenant, func(q store.TenantQuerier) error {
		return q.QueryRow(f.ctx,
			`SELECT count(*) FROM blob_refs WHERE tenant_id = ?1 AND blob_id = ?2`,
			tenant.String(), blobID.String()).Scan(&n)
	}); err != nil {
		t.Fatalf("count refs: %v", err)
	}
	return int(n)
}

func TestSQLiteBlobRefsFollowCommittedEvents(t *testing.T) {
	f := newSQLiteLogFixture(t)
	ctx := f.ctx
	scope := f.scope()
	tenant := f.tenant
	k := New(f.log, Options{})

	userBlob := completeSQLiteBlob(t, f, tenant, "image/png")
	userPayload := fmt.Sprintf(`{"text":"see attached","attachments":[{"fileId":%q,"mime":"image/png"}]}`, userBlob.String())

	first, err := k.Commit(ctx, CommitRequest{
		Scope: scope, Kind: KindUserMessage, RequestID: "blob-ref-1", Payload: []byte(userPayload),
	})
	if err != nil || first.Seq != 1 {
		t.Fatalf("first commit = %+v err=%v", first, err)
	}
	if got := sqliteBlobRefCount(t, f, tenant, userBlob); got != 1 {
		t.Fatalf("ref_count after first user.message = %d, want 1", got)
	}
	if got := sqliteBlobRefRows(t, f, tenant, userBlob); got != 1 {
		t.Fatalf("blob_refs rows = %d, want 1", got)
	}
	var refSeq int64
	if err := f.st.TenantRead(ctx, tenant, func(q store.TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT event_seq FROM blob_refs WHERE tenant_id = ?1 AND blob_id = ?2`,
			tenant.String(), userBlob.String()).Scan(&refSeq)
	}); err != nil {
		t.Fatalf("read ref seq: %v", err)
	}
	if refSeq != first.Seq {
		t.Fatalf("ref seq = %d, want committed event seq %d", refSeq, first.Seq)
	}

	// Replaying the same request is a dedupe: no second ref, no second event.
	if _, err := k.Commit(ctx, CommitRequest{
		Scope: scope, Kind: KindUserMessage, RequestID: "blob-ref-1", Payload: []byte(userPayload),
	}); err != nil {
		t.Fatalf("replay: %v", err)
	}
	if got := sqliteBlobRefCount(t, f, tenant, userBlob); got != 1 {
		t.Fatalf("replayed ref_count = %d, want 1", got)
	}
	if got := sqliteBlobRefRows(t, f, tenant, userBlob); got != 1 {
		t.Fatalf("replayed blob_refs rows = %d, want 1", got)
	}

	// A second event referencing the same blob: +1.
	if _, err := k.Commit(ctx, CommitRequest{
		Scope: scope, Kind: KindUserMessage, RequestID: "blob-ref-2", Payload: []byte(userPayload),
	}); err != nil {
		t.Fatalf("second event: %v", err)
	}
	if got := sqliteBlobRefCount(t, f, tenant, userBlob); got != 2 {
		t.Fatalf("ref_count after second event = %d, want 2", got)
	}

	// assistant.message imageRef (the transcript's durable image shape).
	lease, err := k.ClaimScope(ctx, scope, "blob-refs", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	imageBlob := completeSQLiteBlob(t, f, tenant, "image/jpeg")
	assistantPayload := fmt.Sprintf(`{"content":[{"type":"text","text":"look"},{"type":"imageRef","blobId":%q,"mimeType":"image/jpeg"}]}`, imageBlob.String())
	if _, err := k.Commit(ctx, CommitRequest{
		Scope: scope, Kind: KindAssistantMessage, Token: lease.Token, GenerationID: "blob-ref-g1",
		Payload: []byte(assistantPayload),
	}); err != nil {
		t.Fatalf("assistant imageRef: %v", err)
	}
	if got := sqliteBlobRefCount(t, f, tenant, imageBlob); got != 1 {
		t.Fatalf("assistant imageRef ref_count = %d, want 1", got)
	}

	// tool.result structuredContent (a tool output blob) is a reference too.
	toolBlob := completeSQLiteBlob(t, f, tenant, "text/plain")
	if _, err := k.Commit(ctx, CommitRequest{
		Scope: scope, Kind: KindAssistantMessage, Token: lease.Token, GenerationID: "blob-ref-g2",
		Payload: []byte(`{"content":[{"type":"toolCall","id":"blob-ref-call","name":"bash","arguments":{}}]}`),
	}); err != nil {
		t.Fatalf("tool call: %v", err)
	}
	toolPayload := fmt.Sprintf(`{"toolCallId":"blob-ref-call","toolName":"bash","content":[{"type":"text","text":"done"}],"structuredContent":{"stdout":{"bytes":4,"blobId":%q}}}`, toolBlob.String())
	if _, err := k.Commit(ctx, CommitRequest{
		Scope: scope, Kind: KindToolResult, Token: lease.Token, ToolCallID: "blob-ref-call",
		Payload: []byte(toolPayload),
	}); err != nil {
		t.Fatalf("tool result: %v", err)
	}
	if got := sqliteBlobRefCount(t, f, tenant, toolBlob); got != 1 {
		t.Fatalf("tool.result ref_count = %d, want 1", got)
	}

	// Cross-tenant blob id: present in another tenant, must not gain a ref.
	foreignTenant := uuid.New()
	if created, err := f.st.CreateTenantReport(ctx, foreignTenant, "blob-refs-foreign"); err != nil || !created {
		t.Fatalf("create foreign tenant: created=%v err=%v", created, err)
	}
	foreignBlob := completeSQLiteBlob(t, f, foreignTenant, "image/png")
	foreignPayload := fmt.Sprintf(`{"text":"cross","attachments":[{"fileId":%q}]}`, foreignBlob.String())
	if _, err := k.Commit(ctx, CommitRequest{
		Scope: scope, Kind: KindUserMessage, RequestID: "blob-ref-foreign", Payload: []byte(foreignPayload),
	}); err != nil {
		t.Fatalf("cross-tenant commit: %v", err)
	}
	if got := sqliteBlobRefCount(t, f, foreignTenant, foreignBlob); got != 0 {
		t.Fatalf("cross-tenant ref_count = %d, want 0", got)
	}
	if got := sqliteBlobRefRows(t, f, tenant, foreignBlob); got != 0 {
		t.Fatalf("cross-tenant ref leaked into the event tenant: %d rows", got)
	}

	// Incomplete upload: metadata exists but no ref may be created.
	incomplete := uuid.New()
	sum := sha256.Sum256(incomplete[:])
	if _, _, err := f.st.CreateBlob(ctx, tenant, incomplete, sum[:], 32, "image/png", store.StoragePGChunked); err != nil {
		t.Fatalf("create incomplete blob: %v", err)
	}
	incompletePayload := fmt.Sprintf(`{"text":"partial","attachments":[{"fileId":%q}]}`, incomplete.String())
	if _, err := k.Commit(ctx, CommitRequest{
		Scope: scope, Kind: KindUserMessage, RequestID: "blob-ref-incomplete", Payload: []byte(incompletePayload),
	}); err != nil {
		t.Fatalf("incomplete commit: %v", err)
	}
	if got := sqliteBlobRefCount(t, f, tenant, incomplete); got != 0 {
		t.Fatalf("incomplete ref_count = %d, want 0", got)
	}

	// Unknown id: the event still commits (client data is tolerated), no ref.
	unknown := uuid.New()
	unknownPayload := fmt.Sprintf(`{"text":"missing","attachments":[{"fileId":%q}]}`, unknown.String())
	if _, err := k.Commit(ctx, CommitRequest{
		Scope: scope, Kind: KindUserMessage, RequestID: "blob-ref-unknown", Payload: []byte(unknownPayload),
	}); err != nil {
		t.Fatalf("unknown blob commit: %v", err)
	}
	if got := sqliteBlobRefRows(t, f, tenant, unknown); got != 0 {
		t.Fatalf("unknown blob refs = %d, want 0", got)
	}
}

// TestSQLiteBlobRefsShareTheAppendTransaction pins the same-transaction and
// replay rules directly on the session handle: a duplicated id and a repeated
// (blob, session, seq) count once, and a rollback removes both the event and
// its reference.
func TestSQLiteBlobRefsShareTheAppendTransaction(t *testing.T) {
	f := newSQLiteLogFixture(t)
	ctx := f.ctx
	scope := f.scope()
	blob := completeSQLiteBlob(t, f, f.tenant, "image/png")

	txn, err := f.log.BeginSession(ctx, scope.TenantID, scope.SessionID)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	seq, err := txn.Append(ctx, KindUserMessage, sqliteUserPayload(t, "one"), "")
	if err != nil {
		t.Fatalf("append: %v", err)
	}
	// The same id twice must still count once (the composite key is the
	// idempotency unit).
	if err := txn.AddBlobRefs(ctx, seq, []uuid.UUID{blob, blob}); err != nil {
		t.Fatalf("add refs: %v", err)
	}
	if err := txn.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if got := sqliteBlobRefCount(t, f, f.tenant, blob); got != 1 {
		t.Fatalf("ref_count after duplicate ids = %d, want 1", got)
	}
	if got := sqliteBlobRefRows(t, f, f.tenant, blob); got != 1 {
		t.Fatalf("blob_refs rows after duplicate ids = %d, want 1", got)
	}

	// Replaying the same (blob, session, event seq) is a no-op.
	txn, err = f.log.BeginSession(ctx, scope.TenantID, scope.SessionID)
	if err != nil {
		t.Fatalf("begin replay: %v", err)
	}
	if err := txn.AddBlobRefs(ctx, seq, []uuid.UUID{blob}); err != nil {
		t.Fatalf("replay refs: %v", err)
	}
	if err := txn.Commit(ctx); err != nil {
		t.Fatalf("commit replay: %v", err)
	}
	if got := sqliteBlobRefCount(t, f, f.tenant, blob); got != 1 {
		t.Fatalf("ref_count after replay = %d, want 1", got)
	}

	// A rolled-back append leaves neither the event nor the reference.
	txn, err = f.log.BeginSession(ctx, scope.TenantID, scope.SessionID)
	if err != nil {
		t.Fatalf("begin rollback: %v", err)
	}
	seq2, err := txn.Append(ctx, KindUserMessage, sqliteUserPayload(t, "discarded"), "")
	if err != nil {
		t.Fatalf("append rollback: %v", err)
	}
	if err := txn.AddBlobRefs(ctx, seq2, []uuid.UUID{blob}); err != nil {
		t.Fatalf("rollback refs: %v", err)
	}
	if err := txn.Rollback(ctx); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if got := sqliteBlobRefCount(t, f, f.tenant, blob); got != 1 {
		t.Fatalf("ref_count after rollback = %d, want 1", got)
	}
	if got := sqliteBlobRefRows(t, f, f.tenant, blob); got != 1 {
		t.Fatalf("blob_refs rows after rollback = %d, want 1", got)
	}
	events, err := f.log.LoadEvents(ctx, scope.TenantID, scope.SessionID, 0, 10)
	if err != nil || len(events) != 2 || events[0].Seq != seq || events[1].Kind != KindTaskCreated {
		t.Fatalf("events after rollback = %+v err=%v, want seq %d + task.created", events, err, seq)
	}
}

// TestSQLiteBlobRefProtectsReferencedBlobFromTheSweeper pins the TTL safety
// consequence: a complete blob whose event reference committed is not released
// even when its expiry passed, while an unreferenced expired blob still is.
func TestSQLiteBlobRefProtectsReferencedBlobFromTheSweeper(t *testing.T) {
	f := newSQLiteLogFixture(t)
	ctx := f.ctx
	tenant := f.tenant
	scope := f.scope()

	referenced := completeSQLiteBlob(t, f, tenant, "image/png")
	payload := fmt.Sprintf(`{"text":"live","attachments":[{"fileId":%q}]}`, referenced.String())
	k := New(f.log, Options{})
	if _, err := k.Commit(ctx, CommitRequest{
		Scope: scope, Kind: KindUserMessage, RequestID: "ttl-safe", Payload: []byte(payload),
	}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	unreferenced := completeSQLiteBlob(t, f, tenant, "image/png")
	past := time.Now().Add(-time.Minute)
	for _, blobID := range []uuid.UUID{referenced, unreferenced} {
		if ok, err := f.st.SetBlobExpiry(ctx, tenant, blobID, &past); err != nil || !ok {
			t.Fatalf("set expiry %s: ok=%v err=%v", blobID, ok, err)
		}
	}
	released, err := f.st.ReleaseExpired(ctx, 10)
	if err != nil {
		t.Fatalf("release expired: %v", err)
	}
	for _, blob := range released {
		if blob.TenantID == tenant && blob.BlobID == referenced {
			t.Fatalf("sweeper released a referenced blob: %+v", blob)
		}
	}
	if _, err := f.st.BlobMetaOf(ctx, tenant, referenced); err != nil {
		t.Fatalf("referenced blob was collected: %v", err)
	}
	if _, err := f.st.BlobMetaOf(ctx, tenant, unreferenced); err == nil {
		t.Fatal("unreferenced expired blob survived the sweeper")
	}
}
