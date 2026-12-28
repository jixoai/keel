package harnessapi

// The human-facing task write routes (jixoai/keel#54). These tests drive the
// real *tasklog.Service over an in-memory ledger/projection, so the route
// tests exercise the same event keys, parent validation, projection update and
// idempotency behavior the production service uses; only PostgreSQL is
// substituted. The panel read is wired to the same service, which is how the
// "write then read back" contract is asserted without a second projection.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/tasklog"
)

// --- in-memory ledger and projection -------------------------------------

type memLedger struct {
	mu      sync.Mutex
	seq     map[string]int64
	events  map[string][]tasklog.Event
	dedupe  map[string]tasklog.Event
	payload map[string][]byte
}

func newMemLedger() *memLedger {
	return &memLedger{
		seq:     map[string]int64{},
		events:  map[string][]tasklog.Event{},
		dedupe:  map[string]tasklog.Event{},
		payload: map[string][]byte{},
	}
}

func memSessionKey(tenantID, sessionID uuid.UUID) string {
	return tenantID.String() + "/" + sessionID.String()
}

func (l *memLedger) Commit(_ context.Context, req kernel.CommitRequest) (kernel.Receipt, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	key := req.TaskEventKey
	if key == "" {
		return kernel.Receipt{}, fmt.Errorf("mem ledger: commit without a task event key")
	}
	if existing, found := l.dedupe[key]; found {
		if !bytes.Equal(l.payload[key], req.Payload) {
			return kernel.Receipt{}, fmt.Errorf("mem ledger: key %q names different content: %w", key, kernel.ErrKeyConflict)
		}
		return kernel.Receipt{Seq: existing.Seq, Kind: kernel.EventKind(existing.Kind), Deduped: true}, nil
	}
	sessionKey := memSessionKey(req.Scope.TenantID, req.Scope.SessionID)
	l.seq[sessionKey]++
	event := tasklog.Event{
		TaskID:    taskIDFromPayload(req.Payload),
		Kind:      string(req.Kind),
		Seq:       l.seq[sessionKey],
		Payload:   append([]byte(nil), req.Payload...),
		CreatedAt: testTime,
	}
	l.events[sessionKey] = append(l.events[sessionKey], event)
	l.dedupe[key] = event
	l.payload[key] = append([]byte(nil), req.Payload...)
	return kernel.Receipt{Seq: event.Seq, Kind: req.Kind}, nil
}

func (l *memLedger) Lookup(_ context.Context, _ kernel.Scope, key kernel.KeyRef) (kernel.Receipt, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	existing, found := l.dedupe[key.Value]
	if !found {
		return kernel.Receipt{}, false, nil
	}
	return kernel.Receipt{Seq: existing.Seq, Kind: kernel.EventKind(existing.Kind), Deduped: true}, true, nil
}

func (l *memLedger) LoadEvents(_ context.Context, scope kernel.Scope, afterSeq int64, limit int) ([]kernel.Event, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	sessionKey := memSessionKey(scope.TenantID, scope.SessionID)
	var out []kernel.Event
	for _, event := range l.events[sessionKey] {
		if event.Seq <= afterSeq {
			continue
		}
		out = append(out, kernel.Event{Seq: event.Seq, Kind: kernel.EventKind(event.Kind), Payload: event.Payload})
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (l *memLedger) LoadEventsRange(context.Context, kernel.Scope, kernel.EventRangeQuery) (kernel.EventRangeResult, error) {
	return kernel.EventRangeResult{}, nil
}

func (l *memLedger) UnresolvedToolCalls(context.Context, kernel.Scope) ([]kernel.ToolCallRef, error) {
	return nil, nil
}

// TaskLedgerSeq is the ledger half of the staleness probe. The in-memory ledger
// stores only task events, so the newest row under the bound is the newest
// task.* sequence.
func (l *memLedger) TaskLedgerSeq(_ context.Context, scope kernel.Scope, beforeSeq int64) (int64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	events := l.events[memSessionKey(scope.TenantID, scope.SessionID)]
	for i := len(events) - 1; i >= 0; i-- {
		if beforeSeq > 0 && events[i].Seq >= beforeSeq {
			continue
		}
		return events[i].Seq, nil
	}
	return 0, nil
}

func (l *memLedger) eventsOfKind(scope kernel.Scope, kind string) []tasklog.Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []tasklog.Event
	for _, event := range l.events[memSessionKey(scope.TenantID, scope.SessionID)] {
		if event.Kind == kind {
			out = append(out, event)
		}
	}
	return out
}

func (l *memLedger) eventCount(scope kernel.Scope) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.events[memSessionKey(scope.TenantID, scope.SessionID)])
}

func taskIDFromPayload(raw []byte) uuid.UUID {
	var payload struct {
		TaskID string `json:"taskId"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return uuid.Nil
	}
	id, _ := uuid.Parse(payload.TaskID)
	return id
}

type memProjection struct {
	mu      sync.Mutex
	cards   map[string]tasklog.Card
	events  map[string][]tasklog.Event
	upserts int
}

func newMemProjection() *memProjection {
	return &memProjection{cards: map[string]tasklog.Card{}, events: map[string][]tasklog.Event{}}
}

func cardKey(tenantID, sessionID, taskID uuid.UUID) string {
	return tenantID.String() + "/" + sessionID.String() + "/" + taskID.String()
}

func projectSessionKey(tenantID, sessionID uuid.UUID) string {
	return tenantID.String() + "/" + sessionID.String()
}

func (p *memProjection) GetCard(_ context.Context, tenantID, sessionID, taskID uuid.UUID) (tasklog.Card, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	card, ok := p.cards[cardKey(tenantID, sessionID, taskID)]
	if !ok {
		return tasklog.Card{}, tasklog.ErrTaskNotFound
	}
	return card, nil
}

func (p *memProjection) GetCardByID(_ context.Context, tenantID, taskID uuid.UUID) (tasklog.Card, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, card := range p.cards {
		if card.TenantID == tenantID && card.TaskID == taskID {
			return card, nil
		}
	}
	return tasklog.Card{}, tasklog.ErrTaskNotFound
}

func (p *memProjection) ListCards(_ context.Context, tenantID uuid.UUID, sessionID, parentTaskID *uuid.UUID, status string) ([]tasklog.Card, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := []tasklog.Card{}
	for _, card := range p.cards {
		if card.TenantID != tenantID {
			continue
		}
		if sessionID != nil && card.SessionID != *sessionID {
			continue
		}
		if parentTaskID != nil && (card.ParentTaskID == nil || *card.ParentTaskID != *parentTaskID) {
			continue
		}
		if status != "" && card.Status != status {
			continue
		}
		out = append(out, card)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].UpdatedAt.After(out[j].UpdatedAt)
		}
		return out[i].TaskID.String() < out[j].TaskID.String()
	})
	return out, nil
}

func (p *memProjection) ListPanelCards(_ context.Context, tenantID, sessionID uuid.UUID, limit int) ([]tasklog.Card, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := []tasklog.Card{}
	for _, card := range p.cards {
		if card.TenantID == tenantID && card.SessionID == sessionID {
			out = append(out, card)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedSeq != out[j].CreatedSeq {
			return out[i].CreatedSeq < out[j].CreatedSeq
		}
		return out[i].TaskID.String() < out[j].TaskID.String()
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (p *memProjection) ListChildCards(_ context.Context, tenantID, parentSessionID uuid.UUID, limit int, _ *time.Time, _ *uuid.UUID) ([]tasklog.Card, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	parents := map[uuid.UUID]bool{}
	for _, card := range p.cards {
		if card.TenantID == tenantID && card.SessionID == parentSessionID {
			parents[card.TaskID] = true
		}
	}
	out := []tasklog.Card{}
	for _, card := range p.cards {
		if card.TenantID != tenantID || card.ParentTaskID == nil || !parents[*card.ParentTaskID] {
			continue
		}
		out = append(out, card)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].UpdatedAt.After(out[j].UpdatedAt)
		}
		return out[i].TaskID.String() > out[j].TaskID.String()
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (p *memProjection) ListEvents(_ context.Context, tenantID, sessionID, taskID uuid.UUID) ([]tasklog.Event, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := []tasklog.Event{}
	for _, event := range p.events[projectSessionKey(tenantID, sessionID)] {
		if event.TaskID == taskID {
			out = append(out, event)
		}
	}
	return out, nil
}

func (p *memProjection) ListSessionEvents(_ context.Context, tenantID, sessionID uuid.UUID, limit int) ([]tasklog.Event, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	events := append([]tasklog.Event(nil), p.events[projectSessionKey(tenantID, sessionID)]...)
	if limit > 0 && len(events) > limit {
		events = events[len(events)-limit:]
	}
	return events, nil
}

func (p *memProjection) ListSessionAttachmentEvents(_ context.Context, tenantID, sessionID uuid.UUID, limit int) ([]tasklog.Event, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := []tasklog.Event{}
	for _, event := range p.events[projectSessionKey(tenantID, sessionID)] {
		if event.Kind == string(kernel.KindTaskAttached) || event.Kind == string(kernel.KindTaskDetached) {
			out = append(out, event)
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, nil
}

func (p *memProjection) CountEvents(_ context.Context, tenantID, sessionID uuid.UUID) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.events[projectSessionKey(tenantID, sessionID)]), nil
}

// ApplyEvent mirrors the store's atomic projection write: the event row and
// the card row land together, under one lock.
func (p *memProjection) ApplyEvent(ctx context.Context, tenantID, sessionID uuid.UUID, event tasklog.Event, card *tasklog.Card) error {
	if err := p.InsertEvent(ctx, tenantID, sessionID, event); err != nil {
		return err
	}
	if card == nil {
		return nil
	}
	return p.upsertCard(*card)
}

func (p *memProjection) upsertCard(card tasklog.Card) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.upserts++
	key := cardKey(card.TenantID, card.SessionID, card.TaskID)
	existing, found := p.cards[key]
	if !found {
		p.cards[key] = card
		return nil
	}
	// Mirror the SQL projection: newer sequences win; an older upsert must not
	// roll back the parent/title/status or bump updated_at.
	if card.UpdatedSeq >= existing.UpdatedSeq {
		existing.Title = card.Title
		existing.Status = card.Status
		existing.Origin = card.Origin
		existing.OriginSeq = card.OriginSeq
		if card.ParentTaskID != nil {
			existing.ParentTaskID = card.ParentTaskID
		}
		if !card.UpdatedAt.IsZero() && (existing.UpdatedAt.IsZero() || !card.UpdatedAt.Before(existing.UpdatedAt)) {
			existing.UpdatedAt = card.UpdatedAt
		}
	}
	if card.CreatedSeq > 0 && existing.CreatedSeq == 0 {
		existing.CreatedSeq = card.CreatedSeq
	}
	if card.UpdatedSeq > existing.UpdatedSeq {
		existing.UpdatedSeq = card.UpdatedSeq
	}
	if card.ClosedSeq > existing.ClosedSeq {
		existing.ClosedSeq = card.ClosedSeq
	}
	if existing.CreatedAt.IsZero() {
		existing.CreatedAt = card.CreatedAt
	}
	p.cards[key] = existing
	return nil
}

func (p *memProjection) ProjectedSeq(_ context.Context, tenantID, sessionID uuid.UUID) (int64, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var head int64
	for _, event := range p.events[projectSessionKey(tenantID, sessionID)] {
		if event.Seq > head {
			head = event.Seq
		}
	}
	return head, nil
}

func (p *memProjection) InsertEvent(_ context.Context, tenantID, sessionID uuid.UUID, event tasklog.Event) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	key := projectSessionKey(tenantID, sessionID)
	for _, existing := range p.events[key] {
		if existing.Seq == event.Seq {
			return nil
		}
	}
	p.events[key] = append(p.events[key], event)
	return nil
}

func (p *memProjection) ReplaceSession(_ context.Context, tenantID, sessionID uuid.UUID, cards []tasklog.Card, events []tasklog.Event) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	key := projectSessionKey(tenantID, sessionID)
	for cardKey, card := range p.cards {
		if card.TenantID == tenantID && card.SessionID == sessionID {
			delete(p.cards, cardKey)
		}
	}
	for _, card := range cards {
		p.cards[cardKey(tenantID, sessionID, card.TaskID)] = card
	}
	p.events[key] = append([]tasklog.Event(nil), events...)
	return nil
}

func (p *memProjection) cardCount(tenantID, sessionID uuid.UUID) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	count := 0
	for _, card := range p.cards {
		if card.TenantID == tenantID && card.SessionID == sessionID {
			count++
		}
	}
	return count
}

func (p *memProjection) upsertCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.upserts
}

// --- test harness ---------------------------------------------------------

type taskWriteFixture struct {
	server     *httptest.Server
	service    *tasklog.Service
	ledger     *memLedger
	projection *memProjection
	tenant     uuid.UUID
	session    uuid.UUID
}

func newTaskWriteFixture(t *testing.T) *taskWriteFixture {
	t.Helper()
	ledger := newMemLedger()
	projection := newMemProjection()
	service := tasklog.New(tasklog.Options{
		Committer:  ledger,
		Reader:     ledger,
		Projection: projection,
		Now:        func() time.Time { return testTime },
	})
	fixture := &taskWriteFixture{
		service: service, ledger: ledger, projection: projection,
		tenant: uuid.New(), session: uuid.New(),
	}
	guardStore := openGuardTestStore(t)
	ensureGuardSession(t, guardStore, fixture.tenant, fixture.session)
	fixture.server = settingsServer(t, func(cfg *Config) {
		cfg.TaskWrites = service
		cfg.TaskPanel = service
		cfg.SessionTasks = service
		cfg.SessionStore = guardStore
		// One session exists in the fixture's tenant; every other pair answers
		// "not found" exactly like the store's tenant-scoped owner read.
		cfg.SessionExists = func(_ context.Context, tenantID, sessionID uuid.UUID) (bool, error) {
			return tenantID == fixture.tenant && sessionID == fixture.session, nil
		}
	})
	return fixture
}

func (f *taskWriteFixture) scope() kernel.Scope {
	return kernel.Scope{TenantID: f.tenant, SessionID: f.session}
}

func (f *taskWriteFixture) taskURL(taskID uuid.UUID) string {
	return f.server.URL + "/v1/sessions/" + f.session.String() + "/tasks/" + taskID.String()
}

func doTaskJSON(t *testing.T, client *http.Client, method, url string, tenant uuid.UUID, headers map[string]string, body any, out any) int {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if tenant != uuid.Nil {
		req.Header.Set("X-Tenant-ID", tenant.String())
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatalf("decode %s %s (%d): %v body=%s", method, url, res.StatusCode, err, raw)
		}
	}
	return res.StatusCode
}

type taskCardResponse struct {
	Task TaskPanelTree `json:"task"`
}

type taskNoteResponse struct {
	Note TaskNoteView `json:"note"`
}

func (f *taskWriteFixture) createTask(t *testing.T, title string, headers map[string]string) TaskPanelTree {
	t.Helper()
	var body taskCardResponse
	code := doTaskJSON(t, f.server.Client(), http.MethodPost,
		f.server.URL+"/v1/sessions/"+f.session.String()+"/tasks", f.tenant, headers,
		map[string]any{"title": title}, &body)
	if code != http.StatusCreated {
		t.Fatalf("create %q = %d", title, code)
	}
	return body.Task
}

func (f *taskWriteFixture) panel(t *testing.T) TaskPanelView {
	t.Helper()
	var panel TaskPanelView
	if code := doJSON(t, f.server.Client(), http.MethodGet,
		f.server.URL+"/v1/sessions/"+f.session.String()+"/task-panel", f.tenant, nil, &panel); code != http.StatusOK {
		t.Fatalf("task-panel = %d", code)
	}
	return panel
}

func (f *taskWriteFixture) panelCard(t *testing.T, taskID string) TaskPanelTree {
	t.Helper()
	for _, card := range f.panel(t).Cards {
		if card.TaskID == taskID {
			return card
		}
	}
	t.Fatalf("task-panel does not carry card %s", taskID)
	return TaskPanelTree{}
}

// assertCardMatchesPanel pins the write response to the panel projection: a
// replay must not answer one card while the panel shows another.
func assertCardMatchesPanel(t *testing.T, response TaskPanelTree, panel TaskPanelTree) {
	t.Helper()
	if response.TaskID != panel.TaskID || response.Title != panel.Title ||
		response.Status != panel.Status || response.ParentTaskID != panel.ParentTaskID ||
		response.UpdatedSeq != panel.UpdatedSeq {
		t.Fatalf("response card %+v != panel card %+v", response, panel)
	}
}

// --- lifecycle and read-back ----------------------------------------------

func TestTaskWriteLifecycleAndPanelReadBack(t *testing.T) {
	fixture := newTaskWriteFixture(t)
	client := fixture.server.Client()

	created := fixture.createTask(t, "本周退款原因分析", nil)
	if created.TaskID == "" || created.Title != "本周退款原因分析" {
		t.Fatalf("created card = %+v", created)
	}
	if created.SessionID != fixture.session.String() {
		t.Fatalf("card session = %q, want %q", created.SessionID, fixture.session)
	}
	if created.Status != tasklog.StatusOpen || created.CreatedSeq == 0 || created.UpdatedSeq == 0 {
		t.Fatalf("created card seq/status = %+v", created)
	}
	if created.Origin != tasklog.OriginHuman {
		t.Fatalf("created card origin = %q, want %q", created.Origin, tasklog.OriginHuman)
	}

	taskID, err := uuid.Parse(created.TaskID)
	if err != nil {
		t.Fatal(err)
	}

	var updated taskCardResponse
	if code := doTaskJSON(t, client, http.MethodPatch, fixture.taskURL(taskID), fixture.tenant, nil,
		map[string]any{"title": "本周退款原因分析（核对订单）", "status": tasklog.StatusInProgress}, &updated); code != http.StatusOK {
		t.Fatalf("update = %d", code)
	}
	if updated.Task.Title != "本周退款原因分析（核对订单）" || updated.Task.Status != tasklog.StatusInProgress {
		t.Fatalf("updated card = %+v", updated.Task)
	}
	if updated.Task.UpdatedSeq <= created.UpdatedSeq {
		t.Fatalf("updated seq did not advance: %d -> %d", created.UpdatedSeq, updated.Task.UpdatedSeq)
	}

	var noted taskNoteResponse
	if code := doTaskJSON(t, client, http.MethodPost, fixture.taskURL(taskID)+"/notes", fixture.tenant, nil,
		map[string]any{"text": "归因完成，已同步客服"}, &noted); code != http.StatusCreated {
		t.Fatalf("note = %d", code)
	}
	if noted.Note.Kind != string(kernel.KindTaskNote) || noted.Note.Seq == 0 || noted.Note.TaskID != taskID.String() {
		t.Fatalf("note = %+v", noted.Note)
	}
	if noted.Note.Text != "归因完成，已同步客服" {
		t.Fatalf("note text = %q", noted.Note.Text)
	}

	var closed taskCardResponse
	if code := doTaskJSON(t, client, http.MethodPost, fixture.taskURL(taskID)+"/close", fixture.tenant, nil,
		map[string]any{"reason": "结论已确认"}, &closed); code != http.StatusOK {
		t.Fatalf("close = %d", code)
	}
	if closed.Task.Status != tasklog.StatusClosed || closed.Task.ClosedSeq == 0 {
		t.Fatalf("closed card = %+v", closed.Task)
	}

	// A closed card is terminal: update and note are refused with 409, and the
	// ledger gains no event (the task log's C1 contract).
	for _, probe := range []struct {
		name   string
		method string
		url    string
		body   any
	}{
		{"update closed", http.MethodPatch, fixture.taskURL(taskID), map[string]any{"title": "改不动"}},
		{"note closed", http.MethodPost, fixture.taskURL(taskID) + "/notes", map[string]any{"text": "写不进"}},
	} {
		if code := doTaskJSON(t, client, probe.method, probe.url, fixture.tenant, nil, probe.body, nil); code != http.StatusConflict {
			t.Fatalf("%s = %d, want 409", probe.name, code)
		}
	}
	if got := fixture.ledger.eventCount(fixture.scope()); got != 4 {
		t.Fatalf("ledger task events = %d, want 4 (created/updated/note/closed)", got)
	}

	// The panel read is the same projection the writes updated: the card and
	// every event are visible immediately, in ledger order.
	var panel TaskPanelView
	if code := doJSON(t, client, http.MethodGet,
		fixture.server.URL+"/v1/sessions/"+fixture.session.String()+"/task-panel", fixture.tenant, nil, &panel); code != http.StatusOK {
		t.Fatalf("panel = %d", code)
	}
	if len(panel.Cards) != 1 || panel.Cards[0].TaskID != taskID.String() {
		t.Fatalf("panel cards = %+v", panel.Cards)
	}
	if panel.Cards[0].Status != tasklog.StatusClosed || panel.Cards[0].ClosedSeq != closed.Task.ClosedSeq {
		t.Fatalf("panel card = %+v", panel.Cards[0])
	}
	kinds := map[string]bool{}
	for _, event := range panel.Events {
		kinds[event.Kind] = true
	}
	for _, kind := range []string{
		string(kernel.KindTaskCreated), string(kernel.KindTaskUpdated),
		string(kernel.KindTaskClosed), string(kernel.KindTaskNote),
	} {
		if !kinds[kind] {
			t.Fatalf("panel events miss %s: %+v", kind, panel.Events)
		}
	}

	// The composer's `$` read still answers the same card projection.
	var tasks struct {
		Tasks []SessionTaskView `json:"tasks"`
	}
	if code := doJSON(t, client, http.MethodGet,
		fixture.server.URL+"/v1/sessions/"+fixture.session.String()+"/tasks", fixture.tenant, nil, &tasks); code != http.StatusOK {
		t.Fatalf("tasks read = %d", code)
	}
	if len(tasks.Tasks) != 1 || tasks.Tasks[0].TaskID != taskID.String() {
		t.Fatalf("tasks read = %+v", tasks.Tasks)
	}
}

// --- idempotency ----------------------------------------------------------

func TestTaskWriteCreateIdempotency(t *testing.T) {
	fixture := newTaskWriteFixture(t)
	client := fixture.server.Client()
	headers := map[string]string{"Idempotency-Key": "create-1"}

	first := fixture.createTask(t, "同一张卡", headers)
	second := fixture.createTask(t, "同一张卡", headers)
	if first.TaskID != second.TaskID {
		t.Fatalf("idempotent create minted a second card: %s vs %s", first.TaskID, second.TaskID)
	}
	if got := len(fixture.ledger.eventsOfKind(fixture.scope(), string(kernel.KindTaskCreated))); got != 1 {
		t.Fatalf("task.created events = %d, want 1", got)
	}
	if got := fixture.projection.cardCount(fixture.tenant, fixture.session); got != 1 {
		t.Fatalf("cards = %d, want 1", got)
	}

	// Same key, different payload: the kernel's key-conflict refusal surfaces
	// as 409, never as a silent overwrite or a second card.
	var body taskCardResponse
	code := doTaskJSON(t, client, http.MethodPost,
		fixture.server.URL+"/v1/sessions/"+fixture.session.String()+"/tasks", fixture.tenant, headers,
		map[string]any{"title": "另一个标题"}, &body)
	if code != http.StatusConflict {
		t.Fatalf("conflicting create = %d, want 409", code)
	}
	if got := fixture.projection.cardCount(fixture.tenant, fixture.session); got != 1 {
		t.Fatalf("cards after conflict = %d, want 1", got)
	}

	// Without a key a create is a new fact, so two calls yield two cards.
	fixture.createTask(t, "另一张卡", nil)
	fixture.createTask(t, "第三张卡", nil)
	if got := fixture.projection.cardCount(fixture.tenant, fixture.session); got != 3 {
		t.Fatalf("cards after keyless creates = %d, want 3", got)
	}
}

func TestTaskWriteUpdateCloseNoteIdempotency(t *testing.T) {
	fixture := newTaskWriteFixture(t)
	client := fixture.server.Client()
	card := fixture.createTask(t, "幂等卡", nil)
	taskID, _ := uuid.Parse(card.TaskID)

	updateHeaders := map[string]string{"Idempotency-Key": "update-1"}
	for i := 0; i < 2; i++ {
		var body taskCardResponse
		if code := doTaskJSON(t, client, http.MethodPatch, fixture.taskURL(taskID), fixture.tenant, updateHeaders,
			map[string]any{"title": "幂等卡（改）"}, &body); code != http.StatusOK {
			t.Fatalf("update %d = %d", i, code)
		}
	}
	if got := len(fixture.ledger.eventsOfKind(fixture.scope(), string(kernel.KindTaskUpdated))); got != 1 {
		t.Fatalf("task.updated events = %d, want 1", got)
	}

	noteHeaders := map[string]string{"Idempotency-Key": "note-1"}
	for i := 0; i < 2; i++ {
		var body taskNoteResponse
		if code := doTaskJSON(t, client, http.MethodPost, fixture.taskURL(taskID)+"/notes", fixture.tenant, noteHeaders,
			map[string]any{"text": "同一条注记"}, &body); code != http.StatusCreated {
			t.Fatalf("note %d = %d", i, code)
		}
	}
	if got := len(fixture.ledger.eventsOfKind(fixture.scope(), string(kernel.KindTaskNote))); got != 1 {
		t.Fatalf("task.note events = %d, want 1", got)
	}

	// Close is idempotent ahead of the key-conflict rule: a second close with
	// the same key (and even a different reason) answers 200 and appends
	// nothing, because the history already carries the closure fact.
	closeHeaders := map[string]string{"Idempotency-Key": "close-1"}
	for i := 0; i < 2; i++ {
		var body taskCardResponse
		if code := doTaskJSON(t, client, http.MethodPost, fixture.taskURL(taskID)+"/close", fixture.tenant, closeHeaders,
			map[string]any{"reason": fmt.Sprintf("reason-%d", i)}, &body); code != http.StatusOK {
			t.Fatalf("close %d = %d", i, code)
		}
		if body.Task.Status != tasklog.StatusClosed {
			t.Fatalf("close %d card = %+v", i, body.Task)
		}
	}
	if got := len(fixture.ledger.eventsOfKind(fixture.scope(), string(kernel.KindTaskClosed))); got != 1 {
		t.Fatalf("task.closed events = %d, want 1", got)
	}
}

// --- replay must not roll the projection back -----------------------------

func TestTaskWriteCreateReplayAfterUpdateKeepsNewestCard(t *testing.T) {
	fixture := newTaskWriteFixture(t)
	client := fixture.server.Client()
	base := fixture.server.URL + "/v1/sessions/" + fixture.session.String() + "/tasks"
	headers := map[string]string{"Idempotency-Key": "replay-after-update"}

	created := fixture.createTask(t, "初始标题", headers)
	taskID := mustUUID(t, created.TaskID)

	var updated taskCardResponse
	if code := doTaskJSON(t, client, http.MethodPatch, fixture.taskURL(taskID), fixture.tenant, nil,
		map[string]any{"title": "更新后的标题", "status": tasklog.StatusInProgress}, &updated); code != http.StatusOK {
		t.Fatalf("update = %d", code)
	}

	// Replaying the create with its original payload must answer the current
	// card, not re-apply task.created over the newer update.
	beforeUpserts := fixture.projection.upsertCount()
	var replay taskCardResponse
	if code := doTaskJSON(t, client, http.MethodPost, base, fixture.tenant, headers,
		map[string]any{"title": "初始标题"}, &replay); code != http.StatusCreated {
		t.Fatalf("create replay = %d", code)
	}
	if after := fixture.projection.upsertCount(); after != beforeUpserts {
		t.Fatalf("create replay re-projected the card: %d -> %d", beforeUpserts, after)
	}
	if replay.Task.TaskID != created.TaskID {
		t.Fatalf("replay taskId = %q, want %q", replay.Task.TaskID, created.TaskID)
	}
	if replay.Task.Title != "更新后的标题" || replay.Task.Status != tasklog.StatusInProgress {
		t.Fatalf("replay rolled the card back: %+v", replay.Task)
	}
	if replay.Task.UpdatedSeq != updated.Task.UpdatedSeq {
		t.Fatalf("replay updatedSeq = %d, want %d", replay.Task.UpdatedSeq, updated.Task.UpdatedSeq)
	}
	if !replay.Task.CreatedAt.Equal(created.CreatedAt) {
		t.Fatalf("replay createdAt = %s, want %s", replay.Task.CreatedAt, created.CreatedAt)
	}
	assertCardMatchesPanel(t, replay.Task, fixture.panelCard(t, created.TaskID))
	if got := len(fixture.ledger.eventsOfKind(fixture.scope(), string(kernel.KindTaskCreated))); got != 1 {
		t.Fatalf("task.created events = %d, want 1", got)
	}
}

func TestTaskWriteCreateReplayAfterCloseKeepsClosedCard(t *testing.T) {
	fixture := newTaskWriteFixture(t)
	client := fixture.server.Client()
	base := fixture.server.URL + "/v1/sessions/" + fixture.session.String() + "/tasks"
	headers := map[string]string{"Idempotency-Key": "replay-after-close"}

	created := fixture.createTask(t, "关闭前的卡", headers)
	taskID := mustUUID(t, created.TaskID)

	var closed taskCardResponse
	if code := doTaskJSON(t, client, http.MethodPost, fixture.taskURL(taskID)+"/close", fixture.tenant, nil,
		map[string]any{"reason": "done"}, &closed); code != http.StatusOK {
		t.Fatalf("close = %d", code)
	}

	beforeUpserts := fixture.projection.upsertCount()
	var replay taskCardResponse
	if code := doTaskJSON(t, client, http.MethodPost, base, fixture.tenant, headers,
		map[string]any{"title": "关闭前的卡"}, &replay); code != http.StatusCreated {
		t.Fatalf("create replay = %d", code)
	}
	if after := fixture.projection.upsertCount(); after != beforeUpserts {
		t.Fatalf("create replay re-projected the closed card: %d -> %d", beforeUpserts, after)
	}
	if replay.Task.Status != tasklog.StatusClosed || replay.Task.ClosedSeq != closed.Task.ClosedSeq {
		t.Fatalf("replay reopened the card: %+v", replay.Task)
	}
	if replay.Task.UpdatedSeq != closed.Task.UpdatedSeq {
		t.Fatalf("replay updatedSeq = %d, want %d", replay.Task.UpdatedSeq, closed.Task.UpdatedSeq)
	}
	if !replay.Task.CreatedAt.Equal(created.CreatedAt) {
		t.Fatalf("replay createdAt = %s, want %s", replay.Task.CreatedAt, created.CreatedAt)
	}
	assertCardMatchesPanel(t, replay.Task, fixture.panelCard(t, created.TaskID))
	if got := len(fixture.ledger.eventsOfKind(fixture.scope(), string(kernel.KindTaskCreated))); got != 1 {
		t.Fatalf("task.created events = %d, want 1", got)
	}
	if got := len(fixture.ledger.eventsOfKind(fixture.scope(), string(kernel.KindTaskClosed))); got != 1 {
		t.Fatalf("task.closed events = %d, want 1", got)
	}
}

func TestTaskWriteReplayAfterReparentKeepsNewestParent(t *testing.T) {
	fixture := newTaskWriteFixture(t)
	client := fixture.server.Client()
	base := fixture.server.URL + "/v1/sessions/" + fixture.session.String() + "/tasks"

	parentA := fixture.createTask(t, "父 A", nil)
	parentB := fixture.createTask(t, "父 B", nil)

	createHeaders := map[string]string{"Idempotency-Key": "reparent-create"}
	var child taskCardResponse
	if code := doTaskJSON(t, client, http.MethodPost, base, fixture.tenant, createHeaders,
		map[string]any{"title": "子卡", "parentTaskId": parentA.TaskID}, &child); code != http.StatusCreated {
		t.Fatalf("child create = %d", code)
	}
	childID := mustUUID(t, child.Task.TaskID)
	if child.Task.ParentTaskID != parentA.TaskID {
		t.Fatalf("child parent = %q, want A %q", child.Task.ParentTaskID, parentA.TaskID)
	}

	firstUpdate := map[string]string{"Idempotency-Key": "reparent-1"}
	var reparented taskCardResponse
	if code := doTaskJSON(t, client, http.MethodPatch, fixture.taskURL(childID), fixture.tenant, firstUpdate,
		map[string]any{"parentTaskId": parentB.TaskID}, &reparented); code != http.StatusOK {
		t.Fatalf("reparent to B = %d", code)
	}
	if reparented.Task.ParentTaskID != parentB.TaskID {
		t.Fatalf("reparented card = %+v", reparented.Task)
	}

	// The create replay carries parent A in its payload; the newer parent B
	// must win.
	beforeCreateUpserts := fixture.projection.upsertCount()
	var replayCreate taskCardResponse
	if code := doTaskJSON(t, client, http.MethodPost, base, fixture.tenant, createHeaders,
		map[string]any{"title": "子卡", "parentTaskId": parentA.TaskID}, &replayCreate); code != http.StatusCreated {
		t.Fatalf("create replay = %d", code)
	}
	if after := fixture.projection.upsertCount(); after != beforeCreateUpserts {
		t.Fatalf("create replay re-projected the card: %d -> %d", beforeCreateUpserts, after)
	}
	if replayCreate.Task.ParentTaskID != parentB.TaskID {
		t.Fatalf("create replay rolled the parent back: %+v", replayCreate.Task)
	}
	assertCardMatchesPanel(t, replayCreate.Task, fixture.panelCard(t, child.Task.TaskID))

	// Reparent back to A, then replay the old update (payload B). The response
	// and the projection must keep A.
	if code := doTaskJSON(t, client, http.MethodPatch, fixture.taskURL(childID), fixture.tenant,
		map[string]string{"Idempotency-Key": "reparent-2"},
		map[string]any{"parentTaskId": parentA.TaskID}, nil); code != http.StatusOK {
		t.Fatalf("reparent back to A = %d", code)
	}
	beforeUpdateUpserts := fixture.projection.upsertCount()
	var replayUpdate taskCardResponse
	if code := doTaskJSON(t, client, http.MethodPatch, fixture.taskURL(childID), fixture.tenant, firstUpdate,
		map[string]any{"parentTaskId": parentB.TaskID}, &replayUpdate); code != http.StatusOK {
		t.Fatalf("update replay = %d", code)
	}
	if after := fixture.projection.upsertCount(); after != beforeUpdateUpserts {
		t.Fatalf("update replay re-projected the card: %d -> %d", beforeUpdateUpserts, after)
	}
	if replayUpdate.Task.ParentTaskID != parentA.TaskID {
		t.Fatalf("update replay rolled the parent back: %+v", replayUpdate.Task)
	}
	assertCardMatchesPanel(t, replayUpdate.Task, fixture.panelCard(t, child.Task.TaskID))
	if got := len(fixture.ledger.eventsOfKind(fixture.scope(), string(kernel.KindTaskUpdated))); got != 2 {
		t.Fatalf("task.updated events = %d, want 2 (two real reparents, replays deduped)", got)
	}
}

// --- validation, not-found and tenant boundary ----------------------------

func TestTaskWriteValidation(t *testing.T) {
	fixture := newTaskWriteFixture(t)
	client := fixture.server.Client()
	base := fixture.server.URL + "/v1/sessions/" + fixture.session.String() + "/tasks"
	card := fixture.createTask(t, "合法卡", nil)
	taskID, _ := uuid.Parse(card.TaskID)

	cases := []struct {
		name   string
		method string
		url    string
		body   any
		want   int
	}{
		{"empty title", http.MethodPost, base, map[string]any{"title": "  "}, http.StatusBadRequest},
		{"bad status", http.MethodPost, base, map[string]any{"title": "x", "status": "archived"}, http.StatusBadRequest},
		{"create closed status", http.MethodPost, base, map[string]any{"title": "x", "status": "closed"}, http.StatusBadRequest},
		{"create padded closed status", http.MethodPost, base, map[string]any{"title": "x", "status": " closed "}, http.StatusBadRequest},
		{"bad parent uuid", http.MethodPost, base, map[string]any{"title": "x", "parentTaskId": "not-a-uuid"}, http.StatusBadRequest},
		{"empty parent", http.MethodPost, base, map[string]any{"title": "x", "parentTaskId": ""}, http.StatusBadRequest},
		{"update no fields", http.MethodPatch, fixture.taskURL(taskID), map[string]any{}, http.StatusBadRequest},
		{"update bad status", http.MethodPatch, fixture.taskURL(taskID), map[string]any{"status": "archived"}, http.StatusBadRequest},
		{"update closed status", http.MethodPatch, fixture.taskURL(taskID), map[string]any{"status": "closed"}, http.StatusBadRequest},
		{"update missing card", http.MethodPatch, fixture.taskURL(uuid.New()), map[string]any{"title": "x"}, http.StatusNotFound},
		{"note empty text", http.MethodPost, fixture.taskURL(taskID) + "/notes", map[string]any{"text": " "}, http.StatusBadRequest},
		{"note missing card", http.MethodPost, fixture.taskURL(uuid.New()) + "/notes", map[string]any{"text": "x"}, http.StatusNotFound},
		{"close missing card", http.MethodPost, fixture.taskURL(uuid.New()) + "/close", map[string]any{}, http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if code := doTaskJSON(t, client, tc.method, tc.url, fixture.tenant, nil, tc.body, nil); code != tc.want {
				t.Fatalf("%s = %d, want %d", tc.name, code, tc.want)
			}
		})
	}

	// A malformed task id is a 400 before any card read.
	if code := doTaskJSON(t, client, http.MethodPatch, base+"/not-a-uuid", fixture.tenant, nil,
		map[string]any{"title": "x"}, nil); code != http.StatusBadRequest {
		t.Fatalf("malformed task id = %d", code)
	}

	// A parent card in another tenant is indistinguishable from a missing one.
	otherTenant, otherSession := uuid.New(), uuid.New()
	otherCard, err := fixture.service.Create(context.Background(),
		kernel.Scope{TenantID: otherTenant, SessionID: otherSession},
		tasklog.CreateInput{Title: "外租户卡"}, "other-create")
	if err != nil {
		t.Fatalf("seed other tenant: %v", err)
	}
	if code := doTaskJSON(t, client, http.MethodPost, base, fixture.tenant, nil,
		map[string]any{"title": "x", "parentTaskId": otherCard.TaskID.String()}, nil); code != http.StatusNotFound {
		t.Fatalf("cross-tenant parent = %d, want 404", code)
	}
	// A card of the same tenant but another session is also invisible to this
	// session's write routes (the route's scope is the path session).
	if code := doTaskJSON(t, client, http.MethodPatch, fixture.taskURL(otherCard.TaskID), fixture.tenant, nil,
		map[string]any{"title": "x"}, nil); code != http.StatusNotFound {
		t.Fatalf("foreign-session card = %d, want 404", code)
	}

	// The HTTP parent must live in the path session: a same-tenant card of
	// another session answers 404 exactly like a missing one (subagent/fork
	// links stay tool-side).
	sameTenantOtherSession := uuid.New()
	otherSessionCard, err := fixture.service.Create(context.Background(),
		kernel.Scope{TenantID: fixture.tenant, SessionID: sameTenantOtherSession},
		tasklog.CreateInput{Title: "同租户另一会话卡"}, "seed-other-session")
	if err != nil {
		t.Fatalf("seed same-tenant other session: %v", err)
	}
	if code := doTaskJSON(t, client, http.MethodPost, base, fixture.tenant, nil,
		map[string]any{"title": "x", "parentTaskId": otherSessionCard.TaskID.String()}, nil); code != http.StatusNotFound {
		t.Fatalf("same-tenant cross-session parent = %d, want 404", code)
	}
	if code := doTaskJSON(t, client, http.MethodPatch, fixture.taskURL(taskID), fixture.tenant, nil,
		map[string]any{"parentTaskId": otherSessionCard.TaskID.String()}, nil); code != http.StatusNotFound {
		t.Fatalf("same-tenant cross-session reparent = %d, want 404", code)
	}
	if got := len(fixture.ledger.eventsOfKind(fixture.scope(), string(kernel.KindTaskUpdated))); got != 0 {
		t.Fatalf("refused updates appended %d task.updated event(s)", got)
	}

	// The idempotency key has a bound, and the two spellings must agree.
	longKey := make([]byte, MaxTaskIdempotencyKeyLen+1)
	for i := range longKey {
		longKey[i] = 'k'
	}
	if code := doTaskJSON(t, client, http.MethodPost, base, fixture.tenant,
		map[string]string{"Idempotency-Key": string(longKey)}, map[string]any{"title": "x"}, nil); code != http.StatusBadRequest {
		t.Fatalf("long idempotency key = %d, want 400", code)
	}
	// The bound counts UTF-8 characters, not bytes: 128 CJK runes pass, 129 do not.
	cjkKey := strings.Repeat("卡", MaxTaskIdempotencyKeyLen)
	if code := doTaskJSON(t, client, http.MethodPost, base, fixture.tenant,
		map[string]string{"Idempotency-Key": cjkKey}, map[string]any{"title": "CJK 键"}, nil); code != http.StatusCreated {
		t.Fatalf("128-character CJK key = %d, want 201", code)
	}
	if code := doTaskJSON(t, client, http.MethodPost, base, fixture.tenant,
		map[string]string{"Idempotency-Key": cjkKey + "卡"}, map[string]any{"title": "CJK 键过长"}, nil); code != http.StatusBadRequest {
		t.Fatalf("129-character CJK key = %d, want 400", code)
	}
	if code := doTaskJSON(t, client, http.MethodPost, base, fixture.tenant,
		map[string]string{"Idempotency-Key": "a"}, map[string]any{"title": "x", "requestId": "b"}, nil); code != http.StatusBadRequest {
		t.Fatalf("disagreeing idempotency keys = %d, want 400", code)
	}
}

func TestTaskWriteIdempotencyKeyHeaderAndBodyAgree(t *testing.T) {
	fixture := newTaskWriteFixture(t)
	client := fixture.server.Client()
	base := fixture.server.URL + "/v1/sessions/" + fixture.session.String() + "/tasks"
	body := map[string]any{"title": "同值键", "requestId": "same-key"}
	headers := map[string]string{"Idempotency-Key": "same-key"}

	var first, second taskCardResponse
	if code := doTaskJSON(t, client, http.MethodPost, base, fixture.tenant, headers, body, &first); code != http.StatusCreated {
		t.Fatalf("header+body agree = %d", code)
	}
	if code := doTaskJSON(t, client, http.MethodPost, base, fixture.tenant, headers, body, &second); code != http.StatusCreated {
		t.Fatalf("header+body agree replay = %d", code)
	}
	if first.Task.TaskID != second.Task.TaskID {
		t.Fatalf("replay taskId = %q, want %q", second.Task.TaskID, first.Task.TaskID)
	}
	if got := len(fixture.ledger.eventsOfKind(fixture.scope(), string(kernel.KindTaskCreated))); got != 1 {
		t.Fatalf("task.created events = %d, want 1", got)
	}
}

func TestTaskWriteTenantBoundary(t *testing.T) {
	fixture := newTaskWriteFixture(t)
	client := fixture.server.Client()
	base := fixture.server.URL + "/v1/sessions/" + fixture.session.String() + "/tasks"

	// Missing tenant header is 401, never an implicit default tenant.
	if code := doTaskJSON(t, client, http.MethodPost, base, uuid.Nil, nil, map[string]any{"title": "x"}, nil); code != http.StatusUnauthorized {
		t.Fatalf("missing tenant = %d, want 401", code)
	}
	// A session of another tenant (or a missing one) is 404.
	foreign := fixture.server.URL + "/v1/sessions/" + uuid.NewString() + "/tasks"
	if code := doTaskJSON(t, client, http.MethodPost, foreign, fixture.tenant, nil, map[string]any{"title": "x"}, nil); code != http.StatusNotFound {
		t.Fatalf("unknown session = %d, want 404", code)
	}
	if code := doTaskJSON(t, client, http.MethodPost,
		fixture.server.URL+"/v1/sessions/"+fixture.session.String()+"/tasks", uuid.New(), nil,
		map[string]any{"title": "x"}, nil); code != http.StatusNotFound {
		t.Fatalf("foreign tenant session = %d, want 404", code)
	}
}

// --- wiring and capability ------------------------------------------------

func TestTaskWriteCapabilityAndUnwired(t *testing.T) {
	// Unwired: the write routes answer 501 (not_wired) and the capability is false.
	unwired := settingsServer(t, func(cfg *Config) {})
	session := uuid.New()
	if code := doJSON(t, unwired.Client(), http.MethodPost,
		unwired.URL+"/v1/sessions/"+session.String()+"/tasks", uuid.New(),
		map[string]any{"title": "x"}, nil); code != http.StatusNotImplemented {
		t.Fatalf("unwired create = %d, want 501", code)
	}
	var capabilities struct {
		Features map[string]bool `json:"features"`
	}
	tenant := uuid.New()
	if code := doJSON(t, unwired.Client(), http.MethodGet, unwired.URL+"/v1/capabilities", tenant, nil, &capabilities); code != http.StatusOK {
		t.Fatalf("capabilities = %d", code)
	}
	if capabilities.Features["task.write"] {
		t.Fatal("task.write reported true without a task write seam")
	}

	// Wired: the capability follows the seam.
	fixture := newTaskWriteFixture(t)
	var wired struct {
		Features map[string]bool `json:"features"`
	}
	if code := doJSON(t, fixture.server.Client(), http.MethodGet, fixture.server.URL+"/v1/capabilities", fixture.tenant, nil, &wired); code != http.StatusOK {
		t.Fatalf("wired capabilities = %d", code)
	}
	if !wired.Features["task.write"] {
		t.Fatal("task.write reported false with a wired task log")
	}
}

// --- auto-attribution and parent links ------------------------------------

func TestTaskWriteParentAndInitialCard(t *testing.T) {
	fixture := newTaskWriteFixture(t)
	client := fixture.server.Client()

	// A card can be created as a child of any card in the same tenant, and the
	// panel renders the link.
	parent := fixture.createTask(t, "父卡", nil)
	parentID, _ := uuid.Parse(parent.TaskID)
	var child taskCardResponse
	if code := doTaskJSON(t, client, http.MethodPost,
		fixture.server.URL+"/v1/sessions/"+fixture.session.String()+"/tasks", fixture.tenant, nil,
		map[string]any{"title": "子卡", "parentTaskId": parent.TaskID}, &child); code != http.StatusCreated {
		t.Fatalf("child create = %d", code)
	}
	if child.Task.ParentTaskID != parent.TaskID {
		t.Fatalf("child parent = %q, want %q", child.Task.ParentTaskID, parent.TaskID)
	}

	// A cycle is refused: the parent cannot point at its own descendant.
	childID, _ := uuid.Parse(child.Task.TaskID)
	if code := doTaskJSON(t, client, http.MethodPatch, fixture.taskURL(parentID), fixture.tenant, nil,
		map[string]any{"parentTaskId": childID.String()}, nil); code != http.StatusBadRequest {
		t.Fatalf("cycle update = %d, want 400", code)
	}
}
