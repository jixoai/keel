package harnessapi

// Session artifact readback route (issue #133 PR4) over the SQLite store and a
// real layerfs CAS. The artifact is written through the production
// mediaadapter.LayerFSStore, so the metadata record and the retention
// reference are the ones a media tool call writes; the route is exercised
// behind the real access gate, so session.read on the target session is what
// grants the cross-session read.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accessgate"
	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/artifactstore"
	"github.com/jixoai/keel/internal/layerfs"
	"github.com/jixoai/keel/internal/mediaadapter"
	"github.com/jixoai/keel/internal/store"
)

type artifactRouteCall struct {
	Key      string
	Resource access.Resource
}

// artifactRouteAccess is the gate's authorization seam for these tests. It
// records every decision and can deny session.read on one target session, so
// the route's declared key/resource is proven without a PostgreSQL engine.
type artifactRouteAccess struct {
	accountID   uuid.UUID
	denySession uuid.UUID
	calls       []artifactRouteCall
}

func (f *artifactRouteAccess) Principal(_ context.Context, tenantID uuid.UUID) (access.Principal, error) {
	return access.Principal{TenantID: tenantID, AccountID: f.accountID}, nil
}

func (f *artifactRouteAccess) Authorize(_ context.Context, _ access.Principal, key string, resource access.Resource) (access.Decision, error) {
	f.calls = append(f.calls, artifactRouteCall{Key: key, Resource: resource})
	if f.denySession != uuid.Nil && key == access.KeySessionRead && resource.ID == f.denySession.String() {
		return access.Decision{Allow: false, Key: key, Reason: access.ReasonMissingRelation,
			Detail: "no relation satisfies session.read"}, nil
	}
	return access.Decision{Allow: true, Key: key, Reason: access.ReasonAllow, Scope: access.ScopeOwn}, nil
}

func (f *artifactRouteAccess) Effective(context.Context, access.Principal) (access.Grants, error) {
	return access.Grants{}, nil
}

func (f *artifactRouteAccess) Visible(_ context.Context, _ access.Principal, key, _ string, candidates []string) (access.VisibleResult, error) {
	return access.VisibleResult{IDs: candidates,
		Decision: access.Decision{Allow: true, Key: key, Reason: access.ReasonAllow}}, nil
}

func (f *artifactRouteAccess) Denied(context.Context, access.Principal, access.Decision, access.Resource) {
}

type sessionArtifactRouteEnv struct {
	gate        http.Handler
	api         *Server
	seam        *artifactRouteAccess
	st          *store.Store
	cas         *layerfs.Store
	media       *mediaadapter.LayerFSStore
	metadata    *artifactstore.MetadataStore
	reader      *artifactstore.Reader
	tenant      uuid.UUID
	otherTenant uuid.UUID
	owner       uuid.UUID
	other       uuid.UUID
	payload     []byte
	artifact    mediaadapter.Artifact
	// manifestOnly is a retained layerfs object with no artifact metadata (the
	// file write path), used to prove the route does not guess a type.
	manifestOnly layerfs.Hash
}

func newSessionArtifactRouteEnv(t *testing.T, payload []byte) *sessionArtifactRouteEnv {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "session-artifacts.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "artifacts-"+tenant.String()[:8]); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	actor, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "artifacts-" + tenant.String()[:8],
		DisplayName: "Artifacts Actor", Kind: "human",
	})
	if err != nil {
		t.Fatal(err)
	}
	owner, other := uuid.New(), uuid.New()
	for _, sessionID := range []uuid.UUID{owner, other} {
		if err := st.CreateAccountOwnedSession(ctx, tenant, sessionID, actor.ID); err != nil {
			t.Fatalf("create session %s: %v", sessionID, err)
		}
	}
	otherTenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, otherTenant, "artifacts-other-"+otherTenant.String()[:8]); err != nil || !created {
		t.Fatalf("create other tenant: created=%v err=%v", created, err)
	}

	cas, err := layerfs.Open(t.TempDir(), layerfs.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cas.Close() })
	seq := int64(0)
	media := &mediaadapter.LayerFSStore{
		Store:   cas,
		NextSeq: func(context.Context) (int64, error) { seq++; return seq, nil },
	}
	putCtx := agentcore.WithToolRunScope(ctx, agentcore.ToolRunScope{
		TenantID: tenant.String(), SessionID: owner.String(),
	})
	artifact, err := media.Put(putCtx, mediaadapter.ArtifactInput{
		Session: owner.String(), Kind: mediaadapter.ArtifactImage,
		Mime: "image/png", Data: payload, Name: "fixture.png",
		Width: 4, Height: 3,
	})
	if err != nil {
		t.Fatalf("put fixture artifact: %v", err)
	}
	// A file write retains bytes without artifact metadata. The route must not
	// infer a Content-Type from them.
	manifestOnly, _, err := cas.PutBytes([]byte("manifest-only-bytes"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cas.Retain(manifestOnly, layerfs.Ref{Session: owner.String(), Seq: 99}); err != nil {
		t.Fatal(err)
	}

	metadata := artifactstore.NewMetadataStore(cas.Root())
	reader := &artifactstore.Reader{Store: cas, Metadata: metadata}
	seam := &artifactRouteAccess{accountID: actor.ID}
	api := New(Config{
		Identity:         st,
		SessionArtifacts: reader,
		Logger:           testLogger(),
		SessionExists: func(ctx context.Context, tenantID, sessionID uuid.UUID) (bool, error) {
			_, exists, err := st.SessionOwner(ctx, tenantID, sessionID)
			return exists, err
		},
	})
	return &sessionArtifactRouteEnv{
		gate:         accessgate.New(seam, api, testLogger()),
		api:          api,
		seam:         seam,
		st:           st,
		cas:          cas,
		media:        media,
		metadata:     metadata,
		reader:       reader,
		tenant:       tenant,
		otherTenant:  otherTenant,
		owner:        owner,
		other:        other,
		payload:      payload,
		artifact:     artifact,
		manifestOnly: manifestOnly,
	}
}

func (e *sessionArtifactRouteEnv) artifactPath(session uuid.UUID, ref string) string {
	return "/v1/sessions/" + session.String() + "/artifacts/" + ref
}

// writeRawOwnerMetadata places a record directly in one owner directory,
// bypassing MetadataStore.Put's validation. It models a legacy/corrupt record
// so the read path's non-servable defense stays covered.
func writeRawOwnerMetadata(t *testing.T, cas *layerfs.Store, tenant, session uuid.UUID, hash layerfs.Hash, raw []byte) {
	t.Helper()
	ownerSum := sha256.Sum256([]byte(tenant.String() + "\x00" + session.String()))
	dir := filepath.Join(cas.Root(), "artifacts", "owners", hex.EncodeToString(ownerSum[:]))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, string(hash)+".json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (e *sessionArtifactRouteEnv) get(t *testing.T, tenant, session uuid.UUID, ref string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, e.artifactPath(session, ref), nil)
	req.Header.Set("X-Tenant-ID", tenant.String())
	rec := httptest.NewRecorder()
	e.gate.ServeHTTP(rec, req)
	return rec
}

// getConditional sends If-None-Match so the route can answer 304 when the
// caller's validator still names the current representation.
func (e *sessionArtifactRouteEnv) getConditional(t *testing.T, tenant, session uuid.UUID, ref, etag string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, e.artifactPath(session, ref), nil)
	req.Header.Set("X-Tenant-ID", tenant.String())
	req.Header.Set("If-None-Match", etag)
	rec := httptest.NewRecorder()
	e.gate.ServeHTTP(rec, req)
	return rec
}

// artifactETag reads the production Reader's representation validator so the
// handler's exact ETag can be asserted without duplicating its formula.
func (e *sessionArtifactRouteEnv) artifactETag(t *testing.T, tenant, session uuid.UUID, ref string) string {
	t.Helper()
	opened, err := e.reader.OpenSessionArtifact(context.Background(), tenant, session, ref)
	if err != nil {
		t.Fatalf("open artifact for ETag: %v", err)
	}
	defer func() { _ = opened.Content.Close() }()
	if opened.ETag == "" {
		t.Fatal("reader returned an empty ETag")
	}
	return opened.ETag
}

// direct exercises the handler's own shape validation without the gate; the
// gate is covered separately and encoded path shapes can be normalized by
// ServeMux before the handler sees them.
func (e *sessionArtifactRouteEnv) direct(t *testing.T, tenant, session uuid.UUID, rawPath string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, rawPath, nil)
	req.Header.Set("X-Tenant-ID", tenant.String())
	rec := httptest.NewRecorder()
	e.api.ServeHTTP(rec, req)
	return rec
}

func fixturePayload() []byte {
	payload := make([]byte, 1024)
	for index := range payload {
		payload[index] = byte((index * 31) % 251)
	}
	return payload
}

func TestSessionArtifactRouteETagTracksRepresentation(t *testing.T) {
	env := newSessionArtifactRouteEnv(t, fixturePayload())
	first := env.get(t, env.tenant, env.owner, env.artifact.BlobID)
	if first.Code != http.StatusOK {
		t.Fatalf("first GET status = %d body=%s", first.Code, first.Body.String())
	}
	originalETag := first.Header().Get("ETag")
	if originalETag == "" {
		t.Fatal("first GET has no ETag")
	}
	if want := env.artifactETag(t, env.tenant, env.owner, env.artifact.BlobID); originalETag != want {
		t.Fatalf("first ETag = %q, want reader ETag %q", originalETag, want)
	}
	// The same representation keeps the conditional-request benefit.
	if rec := env.getConditional(t, env.tenant, env.owner, env.artifact.BlobID, originalETag); rec.Code != http.StatusNotModified {
		t.Fatalf("same-representation conditional status = %d, want 304", rec.Code)
	}

	// Same owner, same bytes, new declared MIME: the metadata change is a new
	// representation and must not reuse the old validator.
	ctx := agentcore.WithToolRunScope(context.Background(), agentcore.ToolRunScope{
		TenantID: env.tenant.String(), SessionID: env.owner.String(),
	})
	updated, err := env.media.Put(ctx, mediaadapter.ArtifactInput{
		Session: env.owner.String(), Kind: mediaadapter.ArtifactImage,
		Mime: "image/jpeg", Data: env.payload, Name: "fixture.jpg",
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.BlobID != env.artifact.BlobID {
		t.Fatalf("same bytes changed blob id: %s -> %s", env.artifact.BlobID, updated.BlobID)
	}
	fresh := env.get(t, env.tenant, env.owner, env.artifact.BlobID)
	if fresh.Code != http.StatusOK || fresh.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("fresh GET = %d Content-Type=%q, want 200 image/jpeg", fresh.Code, fresh.Header().Get("Content-Type"))
	}
	newETag := fresh.Header().Get("ETag")
	stale := env.getConditional(t, env.tenant, env.owner, env.artifact.BlobID, originalETag)
	if stale.Code != http.StatusOK {
		t.Fatalf("stale-ETag conditional status = %d, want 200 (not 304)", stale.Code)
	}
	if got := stale.Header().Get("Content-Type"); got != "image/jpeg" {
		t.Fatalf("stale-ETag Content-Type = %q, want image/jpeg", got)
	}
	if newETag == "" || newETag == originalETag {
		t.Fatalf("ETag did not change with representation: %q -> %q", originalETag, newETag)
	}
	if got := stale.Header().Get("ETag"); got != newETag {
		t.Fatalf("stale-ETag response ETag = %q, want %q", got, newETag)
	}
	if want := env.artifactETag(t, env.tenant, env.owner, env.artifact.BlobID); newETag != want {
		t.Fatalf("new ETag = %q, want reader ETag %q", newETag, want)
	}
	if got := first.Header().Get("Cache-Control"); got != "private, no-cache" {
		t.Fatalf("Cache-Control = %q, want private, no-cache", got)
	}
}

func TestSessionArtifactRouteETagSeparatesTenants(t *testing.T) {
	env := newSessionArtifactRouteEnv(t, fixturePayload())
	ctx := context.Background()
	// The other tenant owns the same session UUID. Its own write of the same
	// bytes declares a different MIME, so its representation (and validator)
	// must be distinct from tenant A's.
	otherActor, err := env.st.CreateAccount(ctx, store.AccountRecord{
		TenantID: env.otherTenant, ID: uuid.New(),
		Username: "etag-other-" + env.otherTenant.String()[:8], DisplayName: "Other Tenant", Kind: "human",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := env.st.CreateAccountOwnedSession(ctx, env.otherTenant, env.owner, otherActor.ID); err != nil {
		t.Fatal(err)
	}
	otherCtx := agentcore.WithToolRunScope(ctx, agentcore.ToolRunScope{
		TenantID: env.otherTenant.String(), SessionID: env.owner.String(),
	})
	otherArtifact, err := env.media.Put(otherCtx, mediaadapter.ArtifactInput{
		Session: env.owner.String(), Kind: mediaadapter.ArtifactImage,
		Mime: "image/jpeg", Data: env.payload, Name: "other.jpg",
	})
	if err != nil {
		t.Fatal(err)
	}
	if otherArtifact.BlobID != env.artifact.BlobID {
		t.Fatalf("same bytes produced different blob ids: %s vs %s", env.artifact.BlobID, otherArtifact.BlobID)
	}

	a := env.get(t, env.tenant, env.owner, env.artifact.BlobID)
	b := env.get(t, env.otherTenant, env.owner, env.artifact.BlobID)
	if a.Code != http.StatusOK || b.Code != http.StatusOK {
		t.Fatalf("fresh GETs = %d/%d, want 200/200", a.Code, b.Code)
	}
	if a.Header().Get("Content-Type") != "image/png" || b.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("Content-Types = %q/%q, want image/png and image/jpeg",
			a.Header().Get("Content-Type"), b.Header().Get("Content-Type"))
	}
	aETag, bETag := a.Header().Get("ETag"), b.Header().Get("ETag")
	if want := env.artifactETag(t, env.tenant, env.owner, env.artifact.BlobID); aETag != want {
		t.Fatalf("tenant A ETag = %q, want reader ETag %q", aETag, want)
	}
	if want := env.artifactETag(t, env.otherTenant, env.owner, env.artifact.BlobID); bETag != want {
		t.Fatalf("tenant B ETag = %q, want reader ETag %q", bETag, want)
	}
	// A validator from tenant A must not produce a 304 for tenant B.
	stale := env.getConditional(t, env.otherTenant, env.owner, env.artifact.BlobID, aETag)
	if stale.Code != http.StatusOK {
		t.Fatalf("cross-tenant stale-ETag status = %d, want 200 (not 304)", stale.Code)
	}
	if got := stale.Header().Get("Content-Type"); got != "image/jpeg" {
		t.Fatalf("cross-tenant stale-ETag Content-Type = %q, want image/jpeg", got)
	}
	if aETag == "" || bETag == "" || aETag == bETag {
		t.Fatalf("ETags must differ by representation: A=%q B=%q", aETag, bETag)
	}
	if got := stale.Header().Get("ETag"); got != bETag {
		t.Fatalf("cross-tenant stale-ETag response ETag = %q, want %q", got, bETag)
	}
}

func TestSessionArtifactRouteReadsExactBytesAndContentType(t *testing.T) {
	env := newSessionArtifactRouteEnv(t, fixturePayload())
	rec := env.get(t, env.tenant, env.owner, env.artifact.BlobID)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "image/png" {
		t.Fatalf("Content-Type = %q, want image/png", got)
	}
	wantETag := env.artifactETag(t, env.tenant, env.owner, env.artifact.BlobID)
	if got := rec.Header().Get("ETag"); got != wantETag {
		t.Fatalf("ETag = %q, want %q", got, wantETag)
	}
	if wantETag == `"`+env.artifact.BlobID+`"` {
		t.Fatalf("ETag must be representation-level, not the bare blob id %q", wantETag)
	}
	if got := rec.Header().Get("Content-Security-Policy"); got != "default-src 'none'; sandbox" {
		t.Fatalf("Content-Security-Policy = %q, want %q", got, "default-src 'none'; sandbox")
	}
	if got := rec.Header().Get("Content-Length"); got != strconv.Itoa(len(env.payload)) {
		t.Fatalf("Content-Length = %q, want %d", got, len(env.payload))
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing nosniff: %v", rec.Header())
	}
	if got := rec.Header().Get("Cache-Control"); got != "private, no-cache" {
		t.Fatalf("Cache-Control = %q, want private, no-cache", got)
	}
	if !bytes.Equal(rec.Body.Bytes(), env.payload) {
		t.Fatalf("body differs: got %d bytes, want %d", rec.Body.Len(), len(env.payload))
	}
	sum := sha256.Sum256(rec.Body.Bytes())
	if got := "sha256:" + hex.EncodeToString(sum[:]); got != env.artifact.BlobID {
		t.Fatalf("body sha256 = %s, want blob id %s", got, env.artifact.BlobID)
	}
	// The gate decided session.read on the named session.
	if len(env.seam.calls) != 1 ||
		env.seam.calls[0].Key != access.KeySessionRead ||
		env.seam.calls[0].Resource.Type != "session" ||
		env.seam.calls[0].Resource.ID != env.owner.String() {
		t.Fatalf("gate calls = %+v", env.seam.calls)
	}
	// The uppercase display form is the same object (PR3's case handling).
	upper := "SHA256:" + strings.ToUpper(strings.TrimPrefix(env.artifact.BlobID, "sha256:"))
	upperRec := env.get(t, env.tenant, env.owner, upper)
	if upperRec.Code != http.StatusOK || !bytes.Equal(upperRec.Body.Bytes(), env.payload) {
		t.Fatalf("uppercase ref = %d, %d bytes", upperRec.Code, upperRec.Body.Len())
	}
}

func TestSessionArtifactRouteRangeForms(t *testing.T) {
	env := newSessionArtifactRouteEnv(t, fixturePayload())
	size := len(env.payload)
	wantETag := env.artifactETag(t, env.tenant, env.owner, env.artifact.BlobID)
	cases := []struct {
		name        string
		rangeHeader string
		status      int
		start, end  int
	}{
		{name: "start-end", rangeHeader: "bytes=0-15", status: http.StatusPartialContent, start: 0, end: 15},
		{name: "start-open", rangeHeader: "bytes=1000-", status: http.StatusPartialContent, start: 1000, end: size - 1},
		{name: "suffix", rangeHeader: "bytes=-16", status: http.StatusPartialContent, start: size - 16, end: size - 1},
		{name: "whole-file", rangeHeader: "bytes=0-", status: http.StatusPartialContent, start: 0, end: size - 1},
		{name: "end-past-eof", rangeHeader: "bytes=1000-999999", status: http.StatusPartialContent, start: 1000, end: size - 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, env.artifactPath(env.owner, env.artifact.BlobID), nil)
			req.Header.Set("X-Tenant-ID", env.tenant.String())
			req.Header.Set("Range", tc.rangeHeader)
			rec := httptest.NewRecorder()
			env.gate.ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
			}
			wantRange := "bytes " + strconv.Itoa(tc.start) + "-" + strconv.Itoa(tc.end) + "/" + strconv.Itoa(size)
			if got := rec.Header().Get("Content-Range"); got != wantRange {
				t.Fatalf("Content-Range = %q, want %q", got, wantRange)
			}
			if got := rec.Header().Get("ETag"); got != wantETag {
				t.Fatalf("206 ETag = %q, want %q", got, wantETag)
			}
			if got := rec.Header().Get("Content-Length"); got != strconv.Itoa(tc.end-tc.start+1) {
				t.Fatalf("Content-Length = %q, want %d", got, tc.end-tc.start+1)
			}
			if !bytes.Equal(rec.Body.Bytes(), env.payload[tc.start:tc.end+1]) {
				t.Fatalf("range body differs: %d bytes", rec.Body.Len())
			}
			// A range response is not a whole-file fallback: the rest of the
			// object must not have been written.
			if rec.Body.Len() != tc.end-tc.start+1 {
				t.Fatalf("body length = %d, want %d", rec.Body.Len(), tc.end-tc.start+1)
			}
		})
	}
}

func TestSessionArtifactRouteRejectsUnsatisfiableRanges(t *testing.T) {
	env := newSessionArtifactRouteEnv(t, fixturePayload())
	size := len(env.payload)
	cases := []struct {
		name         string
		header       string
		contentRange string
	}{
		{name: "start-past-eof", header: "bytes=4096-", contentRange: "bytes */" + strconv.Itoa(size)},
		{name: "start-past-end", header: "bytes=5000-6000", contentRange: "bytes */" + strconv.Itoa(size)},
		// Syntactically malformed ranges are 416; net/http does not add the
		// unsatisfied-range form for a parse error.
		{name: "inverted", header: "bytes=10-5"},
		{name: "malformed", header: "bytes=abc"},
		{name: "wrong-unit", header: "items=0-1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, env.artifactPath(env.owner, env.artifact.BlobID), nil)
			req.Header.Set("X-Tenant-ID", env.tenant.String())
			req.Header.Set("Range", tc.header)
			rec := httptest.NewRecorder()
			env.gate.ServeHTTP(rec, req)
			if rec.Code != http.StatusRequestedRangeNotSatisfiable {
				t.Fatalf("status = %d body=%s, want 416", rec.Code, rec.Body.String())
			}
			if tc.contentRange != "" {
				if got := rec.Header().Get("Content-Range"); got != tc.contentRange {
					t.Fatalf("Content-Range = %q, want %q", got, tc.contentRange)
				}
			}
		})
	}
}

func TestSessionArtifactRouteHead(t *testing.T) {
	env := newSessionArtifactRouteEnv(t, fixturePayload())
	path := env.artifactPath(env.owner, env.artifact.BlobID)
	wantETag := env.artifactETag(t, env.tenant, env.owner, env.artifact.BlobID)
	for _, tc := range []struct {
		name     string
		rangeHdr string
		status   int
		length   string
		crange   string
	}{
		{name: "full", status: http.StatusOK, length: strconv.Itoa(len(env.payload))},
		{name: "range", rangeHdr: "bytes=0-15", status: http.StatusPartialContent,
			length: "16", crange: "bytes 0-15/" + strconv.Itoa(len(env.payload))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodHead, path, nil)
			req.Header.Set("X-Tenant-ID", env.tenant.String())
			if tc.rangeHdr != "" {
				req.Header.Set("Range", tc.rangeHdr)
			}
			rec := httptest.NewRecorder()
			env.gate.ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("status = %d", rec.Code)
			}
			if rec.Body.Len() != 0 {
				t.Fatalf("HEAD body = %d bytes, want 0", rec.Body.Len())
			}
			if got := rec.Header().Get("Content-Length"); got != tc.length {
				t.Fatalf("Content-Length = %q, want %q", got, tc.length)
			}
			if tc.crange != "" && rec.Header().Get("Content-Range") != tc.crange {
				t.Fatalf("Content-Range = %q, want %q", rec.Header().Get("Content-Range"), tc.crange)
			}
			if got := rec.Header().Get("Content-Type"); got != "image/png" {
				t.Fatalf("Content-Type = %q", got)
			}
			if got := rec.Header().Get("ETag"); got != wantETag {
				t.Fatalf("HEAD ETag = %q, want %q", got, wantETag)
			}
			if got := rec.Header().Get("Content-Security-Policy"); got != "default-src 'none'; sandbox" {
				t.Fatalf("HEAD Content-Security-Policy = %q, want %q", got, "default-src 'none'; sandbox")
			}
		})
	}
}

func TestSessionArtifactRouteHidesOtherSessionsAndTenants(t *testing.T) {
	env := newSessionArtifactRouteEnv(t, fixturePayload())
	ref := env.artifact.BlobID

	// Same tenant, another session: no 200, no existence leak.
	if rec := env.get(t, env.tenant, env.other, ref); rec.Code != http.StatusNotFound {
		t.Fatalf("other session status = %d body=%s, want 404", rec.Code, rec.Body.String())
	}
	// Another tenant naming the owner session: the session lookup answers 404
	// before the blob reference is examined.
	if rec := env.get(t, env.otherTenant, env.owner, ref); rec.Code != http.StatusNotFound {
		t.Fatalf("other tenant status = %d body=%s, want 404", rec.Code, rec.Body.String())
	}
	// Session ids are tenant-scoped rows and the session-create API accepts a
	// client-supplied id. Make the other tenant own the SAME uuid: requireSession
	// passes, and only the tenant+session owner marker keeps the bytes private.
	ctx := context.Background()
	otherActor, err := env.st.CreateAccount(ctx, store.AccountRecord{
		TenantID: env.otherTenant, ID: uuid.New(),
		Username: "collision-" + env.otherTenant.String()[:8], DisplayName: "Collision Actor", Kind: "human",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := env.st.CreateAccountOwnedSession(ctx, env.otherTenant, env.owner, otherActor.ID); err != nil {
		t.Fatal(err)
	}
	if rec := env.get(t, env.otherTenant, env.owner, ref); rec.Code != http.StatusNotFound {
		t.Fatalf("colliding session id status = %d body=%s, want 404 (owner marker)", rec.Code, rec.Body.String())
	}
	// A well-formed but unreferenced hash is also 404.
	unknown := "sha256:" + strings.Repeat("f", 64)
	if rec := env.get(t, env.tenant, env.owner, unknown); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown ref status = %d, want 404", rec.Code)
	}
	// A retained layerfs object without artifact metadata is not guessed.
	manifestRef := env.manifestOnly.Prefixed()
	if rec := env.get(t, env.tenant, env.owner, manifestRef); rec.Code != http.StatusNotFound {
		t.Fatalf("manifest-only status = %d body=%s, want 404", rec.Code, rec.Body.String())
	}
	// A provider-controlled active type is refused, not served inline.
	active := []byte("active-content")
	activeHash, _, err := env.cas.PutBytes(active)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.cas.Retain(activeHash, layerfs.Ref{Session: env.owner.String(), Seq: 500}); err != nil {
		t.Fatal(err)
	}
	if err := artifactstore.NewOwnerStore(env.cas.Root()).Put(env.tenant.String(), env.owner.String(), activeHash); err != nil {
		t.Fatal(err)
	}
	if err := env.metadata.Put(env.tenant.String(), env.owner.String(), activeHash, artifactstore.Metadata{
		Kind: mediaadapter.ArtifactImage, Mime: "text/html", Size: int64(len(active)),
	}); err == nil {
		t.Fatal("metadata Put accepted text/html")
	}
	// Simulate a legacy/corrupt record written around the storage invariant:
	// the read path must still refuse it rather than serve active content.
	rawMetadata, _ := json.Marshal(artifactstore.Metadata{
		BlobID: activeHash.Prefixed(), Kind: mediaadapter.ArtifactImage,
		Mime: "text/html", Size: int64(len(active)),
	})
	writeRawOwnerMetadata(t, env.cas, env.tenant, env.owner, activeHash, rawMetadata)
	if rec := env.get(t, env.tenant, env.owner, activeHash.Prefixed()); rec.Code != http.StatusNotFound {
		t.Fatalf("text/html status = %d body=%s, want 404", rec.Code, rec.Body.String())
	}
}

func TestSessionArtifactRouteNeedsSessionRead(t *testing.T) {
	env := newSessionArtifactRouteEnv(t, fixturePayload())
	env.seam.denySession = env.owner
	rec := env.get(t, env.tenant, env.owner, env.artifact.BlobID)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d body=%s, want 403", rec.Code, rec.Body.String())
	}
	var payload struct {
		Code        string `json:"code"`
		RequiredKey string `json:"requiredKey"`
		Reason      string `json:"reason"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode: %v (%s)", err, rec.Body.String())
	}
	if payload.Code != "forbidden" || payload.RequiredKey != access.KeySessionRead ||
		payload.Reason != access.ReasonMissingRelation.String() {
		t.Fatalf("denial = %+v", payload)
	}
	if len(env.seam.calls) != 1 || env.seam.calls[0].Key != access.KeySessionRead ||
		env.seam.calls[0].Resource.ID != env.owner.String() {
		t.Fatalf("gate calls = %+v", env.seam.calls)
	}
}

func TestSessionArtifactRouteRejectsMalformedBlobRefs(t *testing.T) {
	env := newSessionArtifactRouteEnv(t, fixturePayload())
	digest := strings.TrimPrefix(env.artifact.BlobID, "sha256:")
	cases := []struct {
		name string
		ref  string
	}{
		{name: "bare hex", ref: digest},
		{name: "short digest", ref: "sha256:" + digest[:63]},
		{name: "long digest", ref: "sha256:" + digest + "ab"},
		{name: "wrong prefix", ref: "md5:" + digest},
		{name: "non hex", ref: "sha256:" + strings.Repeat("z", 64)},
		{name: "trailing space", ref: "sha256:" + digest + "%20"},
		{name: "traversal", ref: "%2e%2e%2fsecret"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := env.direct(t, env.tenant, env.owner, env.artifactPath(env.owner, tc.ref))
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d body=%s, want 400", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestSessionArtifactRouteNotWired(t *testing.T) {
	// A deployment without the seam keeps the route registered and answers 501,
	// matching the neighboring "not wired" surfaces.
	api := New(Config{Logger: testLogger()})
	req := httptest.NewRequest(http.MethodGet, "/v1/sessions/"+uuid.New().String()+"/artifacts/sha256:"+strings.Repeat("a", 64), nil)
	req.Header.Set("X-Tenant-ID", uuid.New().String())
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d body=%s, want 501", rec.Code, rec.Body.String())
	}
}

// discardResponseWriter drops the body while counting it. An
// httptest.ResponseRecorder would buffer the whole response, which would make
// the allocation assertion below measure the test harness instead of the
// handler.
type discardResponseWriter struct {
	header  http.Header
	status  int
	written int64
}

func (w *discardResponseWriter) Header() http.Header {
	if w.header == nil {
		w.header = make(http.Header)
	}
	return w.header
}

func (w *discardResponseWriter) WriteHeader(status int) { w.status = status }

func (w *discardResponseWriter) Write(raw []byte) (int, error) {
	w.written += int64(len(raw))
	return len(raw), nil
}

func TestSessionArtifactRouteStreamsWithoutWholeFileAllocation(t *testing.T) {
	const size = 32 << 20
	payload := make([]byte, size)
	for index := range payload {
		payload[index] = byte(index % 251)
	}
	env := newSessionArtifactRouteEnv(t, payload)
	path := env.artifactPath(env.owner, env.artifact.BlobID)

	doRequest := func() *discardResponseWriter {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("X-Tenant-ID", env.tenant.String())
		writer := &discardResponseWriter{}
		env.api.ServeHTTP(writer, req)
		return writer
	}
	// Warm the handler/store path once so the measured pass does not include
	// one-time buffers of the test harness.
	warm := doRequest()
	if warm.status != http.StatusOK || warm.written != size {
		t.Fatalf("warm response status=%d bytes=%d", warm.status, warm.written)
	}
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	rec := doRequest()
	runtime.ReadMemStats(&after)
	if rec.status != http.StatusOK || rec.written != size {
		t.Fatalf("response status=%d bytes=%d, want 200/%d", rec.status, rec.written, size)
	}
	allocated := after.TotalAlloc - before.TotalAlloc
	// A whole-file ReadAll would allocate at least the 32 MiB object (plus the
	// response copy). ServeContent streams through a bounded buffer; 16 MiB is
	// a generous ceiling for SQLite/lookup/HTTP-header noise on a 32 MiB body.
	if allocated >= 16<<20 {
		t.Fatalf("serving a %d-byte artifact allocated %d bytes; the handler must stream", size, allocated)
	}
	t.Logf("streamed %d bytes with %d bytes allocated", size, allocated)
}

type failingArtifactReader struct{ err error }

func (f failingArtifactReader) OpenSessionArtifact(context.Context, uuid.UUID, uuid.UUID, string) (SessionArtifact, error) {
	return SessionArtifact{}, f.err
}

func TestSessionArtifactRouteMapsCorruptionTo500WithoutDetail(t *testing.T) {
	api := New(Config{
		SessionArtifacts: failingArtifactReader{err: fmt.Errorf("%w: metadata size 10, object size 20",
			artifactstore.ErrCorrupt)},
		Logger: testLogger(),
	})
	req := httptest.NewRequest(http.MethodGet,
		"/v1/sessions/"+uuid.New().String()+"/artifacts/sha256:"+strings.Repeat("a", 64), nil)
	req.Header.Set("X-Tenant-ID", uuid.New().String())
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d body=%s, want 500", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "metadata size") || strings.Contains(rec.Body.String(), "object size") {
		t.Fatalf("response leaked internal corruption detail: %s", rec.Body.String())
	}
}
