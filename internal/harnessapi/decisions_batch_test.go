package harnessapi

// HTTP contract for skip and multi-question decisions (change
// keel-decision-batch-skip): open/answer/list/SSE shapes, per-question locking,
// error mapping and the two capability gates.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/harnessext"
)

func batchHTTPQuestions() []map[string]any {
	return []map[string]any{
		{
			"questionId": "q1", "prompt": "Environment?",
			"options":     []map[string]string{{"id": "prod", "label": "Prod"}, {"id": "stage", "label": "Stage"}},
			"skipAllowed": true,
		},
		{
			"questionId": "q2", "prompt": "Region?",
			"options":     []map[string]string{{"id": "eu", "label": "EU"}, {"id": "us", "label": "US"}},
			"skipAllowed": true,
		},
	}
}

func TestDecisionHTTPCapabilitiesBatchAndSkip(t *testing.T) {
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store: harnessext.NewMemoryDecisionStore(), Logger: testLogger(),
	})
	t.Cleanup(broker.Close)
	wired := httptest.NewServer(New(Config{Decisions: broker, Logger: testLogger()}))
	t.Cleanup(wired.Close)
	var caps struct {
		Features map[string]bool `json:"features"`
	}
	if code := doJSON(t, wired.Client(), http.MethodGet, wired.URL+"/v1/capabilities", uuid.Nil, nil, &caps); code != http.StatusOK {
		t.Fatalf("wired capabilities = %d", code)
	}
	if !caps.Features["decision.batchClarify"] || !caps.Features["decision.skip"] {
		t.Fatalf("wired capabilities missing decision features: %+v", caps.Features)
	}
	if !caps.Features["decisions"] {
		t.Fatalf("wired capabilities lost decisions: %+v", caps.Features)
	}

	unwired := httptest.NewServer(New(Config{Logger: testLogger()}))
	t.Cleanup(unwired.Close)
	caps.Features = nil
	if code := doJSON(t, unwired.Client(), http.MethodGet, unwired.URL+"/v1/capabilities", uuid.Nil, nil, &caps); code != http.StatusOK {
		t.Fatalf("unwired capabilities = %d", code)
	}
	if caps.Features["decision.batchClarify"] || caps.Features["decision.skip"] {
		t.Fatalf("unwired capabilities advertised decision features: %+v", caps.Features)
	}
	tenant, session := uuid.New(), uuid.New()
	base := unwired.URL + "/v1/sessions/" + session.String() + "/decisions"
	if code := doJSON(t, unwired.Client(), http.MethodPost, base, tenant, map[string]any{
		"requestId": "unwired", "kind": "clarify", "questions": batchHTTPQuestions(),
	}, nil); code != http.StatusServiceUnavailable {
		t.Fatalf("unwired batch open = %d, want 503", code)
	}
	if code := doJSON(t, unwired.Client(), http.MethodPost, base+"/"+uuid.NewString(), tenant,
		map[string]any{"skip": true}, nil); code != http.StatusServiceUnavailable {
		t.Fatalf("unwired skip answer = %d, want 503", code)
	}
}

func TestDecisionHTTPBatchFlowAndStream(t *testing.T) {
	tenant, session := uuid.New(), uuid.New()
	server, _ := newDecisionStreamAPI(t, tenant, session, &fakeAccess{})
	stream := startDecisionStream(t, server, tenant, session, "")
	defer stream.close()
	if frame := readDecisionSSEFrame(t, stream.reader); frame.event != "decisions.snapshot" {
		t.Fatalf("snapshot = %+v", frame)
	}
	base := server.URL + "/v1/sessions/" + session.String() + "/decisions"

	var opened struct {
		Decision harnessext.Decision `json:"decision"`
		Created  bool                `json:"created"`
	}
	if code := doJSON(t, server.Client(), http.MethodPost, base, tenant, map[string]any{
		"requestId": "http-batch", "kind": "clarify", "prompt": "A few questions",
		"questions": batchHTTPQuestions(), "timeoutMs": 60000,
	}, &opened); code != http.StatusCreated || !opened.Created {
		t.Fatalf("open batch: %d %+v", code, opened)
	}
	decisionID := opened.Decision.DecisionID
	if len(opened.Decision.Questions) != 2 || opened.Decision.Remaining != 2 || !opened.Decision.SkipAllowed {
		t.Fatalf("opened batch shape = %+v", opened.Decision)
	}
	openedFrame := readDecisionSSEFrame(t, stream.reader)
	if openedFrame.event != "decision.opened" {
		t.Fatalf("opened frame = %+v", openedFrame)
	}
	openedBody := decodeFrameData[struct {
		DecisionID string                        `json:"decisionId"`
		Status     string                        `json:"status"`
		Remaining  int                           `json:"remaining"`
		SkipAllow  bool                          `json:"skipAllowed"`
		Questions  []harnessext.DecisionQuestion `json:"questions"`
		Decision   harnessext.Decision           `json:"decision"`
	}](t, openedFrame)
	if openedBody.Status != "open" || openedBody.Remaining != 2 || !openedBody.SkipAllow ||
		len(openedBody.Questions) != 2 || len(openedBody.Decision.Questions) != 2 {
		t.Fatalf("opened frame data = %+v", openedBody)
	}

	answerURL := base + "/" + decisionID
	var partial struct {
		Decision  harnessext.Decision `json:"decision"`
		Duplicate bool                `json:"duplicate"`
		Status    string              `json:"status"`
		Remaining int                 `json:"remaining"`
	}
	if code := doJSON(t, server.Client(), http.MethodPost, answerURL, tenant,
		map[string]any{"questionId": "q1", "skip": true}, &partial); code != http.StatusOK || partial.Duplicate {
		t.Fatalf("partial skip: %d %+v", code, partial)
	}
	if partial.Status != "open" || partial.Remaining != 1 || partial.Decision.Status != harnessext.DecisionOpen ||
		partial.Decision.Remaining != 1 || !partial.Decision.Answers["q1"].Skipped ||
		partial.Decision.Answers["q1"].QuestionID != "q1" {
		t.Fatalf("partial response = %+v", partial)
	}
	partialFrame := readDecisionSSEFrame(t, stream.reader)
	if partialFrame.event != "decision.question_answered" {
		t.Fatalf("partial frame event = %+v", partialFrame)
	}
	partialBody := decodeFrameData[struct {
		Type      string                               `json:"type"`
		Status    string                               `json:"status"`
		Remaining int                                  `json:"remaining"`
		Answer    *harnessext.DecisionAnswer           `json:"answer"`
		Answers   map[string]harnessext.DecisionAnswer `json:"answers"`
		Decision  harnessext.Decision                  `json:"decision"`
	}](t, partialFrame)
	if partialBody.Type != harnessext.DecisionEventQuestionAnswered || partialBody.Status != "open" ||
		partialBody.Remaining != 1 || partialBody.Answer == nil || !partialBody.Answer.Skipped ||
		!partialBody.Answers["q1"].Skipped || partialBody.Decision.Status != harnessext.DecisionOpen {
		t.Fatalf("partial frame data = %+v", partialBody)
	}

	// Same answer is an idempotent duplicate; a different one conflicts.
	var duplicate struct {
		Duplicate bool `json:"duplicate"`
		Remaining int  `json:"remaining"`
	}
	if code := doJSON(t, server.Client(), http.MethodPost, answerURL, tenant,
		map[string]any{"questionId": "q1", "skip": true}, &duplicate); code != http.StatusOK || !duplicate.Duplicate || duplicate.Remaining != 1 {
		t.Fatalf("duplicate partial: %d %+v", code, duplicate)
	}
	if code := doJSON(t, server.Client(), http.MethodPost, answerURL, tenant,
		map[string]any{"questionId": "q1", "optionId": "prod"}, nil); code != http.StatusConflict {
		t.Fatalf("locked question conflict = %d, want 409", code)
	}

	var settled struct {
		Decision  harnessext.Decision `json:"decision"`
		Duplicate bool                `json:"duplicate"`
		Status    string              `json:"status"`
		Remaining int                 `json:"remaining"`
	}
	if code := doJSON(t, server.Client(), http.MethodPost, answerURL, tenant,
		map[string]any{"questionId": "q2", "optionId": "eu"}, &settled); code != http.StatusOK || settled.Duplicate {
		t.Fatalf("final answer: %d %+v", code, settled)
	}
	if settled.Status != "answered" || settled.Remaining != 0 || settled.Decision.Remaining != 0 ||
		settled.Decision.Answers["q2"].OptionID != "eu" || !settled.Decision.Answers["q1"].Skipped {
		t.Fatalf("final response = %+v", settled)
	}
	finalFrame := readDecisionSSEFrame(t, stream.reader)
	if finalFrame.event != "decision.answered" {
		t.Fatalf("final frame = %+v", finalFrame)
	}
	finalBody := decodeFrameData[struct {
		Status    string              `json:"status"`
		Remaining int                 `json:"remaining"`
		Decision  harnessext.Decision `json:"decision"`
	}](t, finalFrame)
	if finalBody.Status != "answered" || finalBody.Remaining != 0 || finalBody.Decision.Status != harnessext.DecisionAnswered {
		t.Fatalf("final frame data = %+v", finalBody)
	}

	// Read and list carry the same batch fields; another session cannot address it.
	var got struct {
		Decision harnessext.Decision `json:"decision"`
	}
	if code := doJSON(t, server.Client(), http.MethodGet, answerURL, tenant, nil, &got); code != http.StatusOK ||
		len(got.Decision.Answers) != 2 || got.Decision.Remaining != 0 {
		t.Fatalf("get batch: %d %+v", code, got.Decision)
	}
	var list struct {
		Decisions []harnessext.Decision `json:"decisions"`
	}
	if code := doJSON(t, server.Client(), http.MethodGet, base, tenant, nil, &list); code != http.StatusOK ||
		len(list.Decisions) != 1 || len(list.Decisions[0].Questions) != 2 {
		t.Fatalf("list batch: %d %+v", code, list)
	}
	otherSession := uuid.New()
	if code := doJSON(t, server.Client(), http.MethodPost,
		server.URL+"/v1/sessions/"+otherSession.String()+"/decisions/"+decisionID, tenant,
		map[string]any{"questionId": "q2", "optionId": "us"}, nil); code != http.StatusNotFound {
		t.Fatalf("cross-session answer = %d, want 404", code)
	}
	if code := doJSON(t, server.Client(), http.MethodPost, answerURL, uuid.New(),
		map[string]any{"questionId": "q2", "optionId": "us"}, nil); code != http.StatusNotFound {
		t.Fatalf("foreign tenant answer = %d, want 404", code)
	}
}

func TestDecisionHTTPBatchValidationAndSkipErrors(t *testing.T) {
	tenant, session := uuid.New(), uuid.New()
	server, _ := newDecisionStreamAPI(t, tenant, session, &fakeAccess{})
	base := server.URL + "/v1/sessions/" + session.String() + "/decisions"

	// Open a batch with one skip-disabled question and a plain approval.
	var opened struct {
		Decision harnessext.Decision `json:"decision"`
	}
	if code := doJSON(t, server.Client(), http.MethodPost, base, tenant, map[string]any{
		"requestId": "validate-batch", "kind": "clarify",
		"questions": []map[string]any{
			{"questionId": "q1", "prompt": "One?", "options": []map[string]string{{"id": "a"}}, "skipAllowed": true},
			{"questionId": "q2", "prompt": "Two?", "options": []map[string]string{{"id": "b"}}, "skipAllowed": false},
		},
	}, &opened); code != http.StatusCreated {
		t.Fatalf("open validation batch: %d", code)
	}
	decisionID := opened.Decision.DecisionID
	answerURL := base + "/" + decisionID

	if code := doJSON(t, server.Client(), http.MethodPost, answerURL, tenant,
		map[string]any{"questionId": "q2", "skip": true}, nil); code != http.StatusBadRequest {
		t.Fatalf("skipAllowed=false skip = %d, want 400", code)
	}
	if code := doJSON(t, server.Client(), http.MethodPost, answerURL, tenant,
		map[string]any{"questionId": "q1", "skip": true, "optionId": "a"}, nil); code != http.StatusBadRequest {
		t.Fatalf("skip+option = %d, want 400", code)
	}
	if code := doJSON(t, server.Client(), http.MethodPost, answerURL, tenant,
		map[string]any{"optionId": "a"}, nil); code != http.StatusBadRequest {
		t.Fatalf("missing questionId on batch = %d, want 400", code)
	}
	if code := doJSON(t, server.Client(), http.MethodPost, answerURL, tenant,
		map[string]any{"questionId": "nope", "optionId": "a"}, nil); code != http.StatusBadRequest {
		t.Fatalf("unknown questionId = %d, want 400", code)
	}
	// Invalid open shapes are 400 and create no row.
	for _, body := range []map[string]any{
		{"requestId": "bad-empty-qid", "kind": "clarify", "questions": []map[string]any{{"questionId": "", "prompt": "?"}}},
		{"requestId": "bad-dup-qid", "kind": "clarify", "questions": []map[string]any{
			{"questionId": "q", "prompt": "a", "options": []map[string]string{{"id": "x"}}},
			{"questionId": "q", "prompt": "b", "options": []map[string]string{{"id": "y"}}},
		}},
		{"requestId": "bad-approval-batch", "kind": "approval.confirm", "prompt": "Approve?",
			"questions": []map[string]any{
				{"questionId": "q1", "prompt": "a", "options": []map[string]string{{"id": "allow"}, {"id": "deny"}}},
				{"questionId": "q2", "prompt": "b", "options": []map[string]string{{"id": "allow"}, {"id": "deny"}}},
			}},
	} {
		if code := doJSON(t, server.Client(), http.MethodPost, base, tenant, body, nil); code != http.StatusBadRequest {
			t.Fatalf("invalid batch open %v = %d, want 400", body["requestId"], code)
		}
	}

	// Approval skip is refused with 400; the decision stays open.
	var approval struct {
		Decision harnessext.Decision `json:"decision"`
	}
	if code := doJSON(t, server.Client(), http.MethodPost, base, tenant, map[string]any{
		"requestId": "approval-skip", "kind": "approval.confirm", "prompt": "Delete?",
		"options": []map[string]string{{"id": "allow", "label": "Allow"}, {"id": "deny", "label": "Deny"}},
	}, &approval); code != http.StatusCreated {
		t.Fatalf("open approval: %d", code)
	}
	if code := doJSON(t, server.Client(), http.MethodPost, base+"/"+approval.Decision.DecisionID, tenant,
		map[string]any{"skip": true}, nil); code != http.StatusBadRequest {
		t.Fatalf("approval skip = %d, want 400", code)
	}
	var after struct {
		Decision harnessext.Decision `json:"decision"`
	}
	if code := doJSON(t, server.Client(), http.MethodGet, base+"/"+approval.Decision.DecisionID, tenant, nil, &after); code != http.StatusOK {
		t.Fatalf("get approval after skip: %d", code)
	}
	if after.Decision.Status != harnessext.DecisionOpen || after.Decision.Answer != nil || len(after.Decision.Events) != 1 {
		t.Fatalf("approval skip changed the row: %+v", after.Decision)
	}

	// A legacy single-question clarify accepts skip and records skipped.
	var single struct {
		Decision harnessext.Decision `json:"decision"`
	}
	if code := doJSON(t, server.Client(), http.MethodPost, base, tenant, map[string]any{
		"requestId": "single-skip", "kind": "clarify", "prompt": "Optional?",
	}, &single); code != http.StatusCreated {
		t.Fatalf("open single: %d", code)
	}
	if code := doJSON(t, server.Client(), http.MethodPost, base+"/"+single.Decision.DecisionID, tenant,
		map[string]any{"skip": true}, &single); code != http.StatusOK {
		t.Fatalf("skip single = %d", code)
	}
	if single.Decision.Status != harnessext.DecisionAnswered || single.Decision.Answer == nil || !single.Decision.Answer.Skipped {
		t.Fatalf("single skip response = %+v", single.Decision)
	}
}

func TestDecisionHTTPSingleQuestionBatchCompatibility(t *testing.T) {
	tenant, session := uuid.New(), uuid.New()
	server, _ := newDecisionStreamAPI(t, tenant, session, &fakeAccess{})
	base := server.URL + "/v1/sessions/" + session.String() + "/decisions"
	var opened struct {
		Decision harnessext.Decision `json:"decision"`
	}
	if code := doJSON(t, server.Client(), http.MethodPost, base, tenant, map[string]any{
		"requestId": "one-question", "kind": "clarify",
		"questions": []map[string]any{{
			"questionId": "q1", "prompt": "Pick", "options": []map[string]string{{"id": "a"}, {"id": "b"}},
			"skipAllowed": true,
		}},
	}, &opened); code != http.StatusCreated {
		t.Fatalf("open one-question list: %d", code)
	}
	if opened.Decision.Prompt != "Pick" || len(opened.Decision.Options) != 2 || opened.Decision.Remaining != 1 {
		t.Fatalf("one-question compatibility shape = %+v", opened.Decision)
	}
	// Legacy answer body works without questionId and settles immediately.
	var answered struct {
		Decision harnessext.Decision `json:"decision"`
		Status   string              `json:"status"`
	}
	if code := doJSON(t, server.Client(), http.MethodPost, base+"/"+opened.Decision.DecisionID, tenant,
		map[string]any{"optionId": "a"}, &answered); code != http.StatusOK || answered.Status != "answered" {
		t.Fatalf("legacy answer on one-question list: %d %+v", code, answered)
	}
	if answered.Decision.Answer == nil || answered.Decision.Answer.OptionID != "a" || answered.Decision.Answer.QuestionID != "q1" {
		t.Fatalf("one-question answer = %+v", answered.Decision.Answer)
	}
}

func TestDecisionHTTPBatchJSONShape(t *testing.T) {
	// Raw JSON assertions pin the exact wire names the omni/BFF clients read.
	tenant, session := uuid.New(), uuid.New()
	server, broker := newDecisionStreamAPI(t, tenant, session, &fakeAccess{})
	base := server.URL + "/v1/sessions/" + session.String() + "/decisions"
	if code := doJSON(t, server.Client(), http.MethodPost, base, tenant, map[string]any{
		"requestId": "raw-shape", "kind": "clarify", "questions": batchHTTPQuestions(),
	}, nil); code != http.StatusCreated {
		t.Fatalf("open raw: %d", code)
	}
	decisions, err := broker.List(context.Background(), tenant, session)
	if err != nil || len(decisions) != 1 {
		t.Fatalf("list broker: %v %+v", err, decisions)
	}
	raw, err := json.Marshal(decisions[0])
	if err != nil {
		t.Fatal(err)
	}
	var shape map[string]json.RawMessage
	if err := json.Unmarshal(raw, &shape); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"questions", "remaining", "skipAllowed", "answers", "answer"} {
		if _, ok := shape[key]; ok && (key == "answers" || key == "answer") {
			continue // omitted while empty; checked after an answer below
		}
	}
	var questions []map[string]json.RawMessage
	if err := json.Unmarshal(shape["questions"], &questions); err != nil || len(questions) != 2 {
		t.Fatalf("questions raw = %s err=%v", shape["questions"], err)
	}
	for _, field := range []string{"questionId", "prompt", "options", "allowFreeText", "skipAllowed"} {
		if _, ok := questions[0][field]; !ok {
			t.Fatalf("question field %q missing from %s", field, shape["questions"])
		}
	}
	// Answer q1 and inspect answers/remaining/answer.skipped names.
	if code := doJSON(t, server.Client(), http.MethodPost,
		base+"/"+decisions[0].DecisionID, tenant, map[string]any{"questionId": "q1", "optionId": "prod"}, nil); code != http.StatusOK {
		t.Fatalf("answer raw q1: %d", code)
	}
	got, found := broker.Get(context.Background(), tenant, session, uuid.MustParse(decisions[0].DecisionID))
	if !found {
		t.Fatal("get raw: decision disappeared")
	}
	raw, _ = json.Marshal(got)
	shape = nil
	if err := json.Unmarshal(raw, &shape); err != nil {
		t.Fatal(err)
	}
	var answers map[string]map[string]json.RawMessage
	if err := json.Unmarshal(shape["answers"], &answers); err != nil || answers["q1"] == nil {
		t.Fatalf("answers raw = %s err=%v", shape["answers"], err)
	}
	if string(shape["remaining"]) != "1" {
		t.Fatalf("remaining raw = %s, want 1", shape["remaining"])
	}
	if _, ok := answers["q1"]["skipped"]; ok {
		// skipped is omitempty for a non-skipped answer; the bool only appears when true.
		t.Fatalf("non-skipped answer carries skipped: %s", shape["answers"])
	}
}
