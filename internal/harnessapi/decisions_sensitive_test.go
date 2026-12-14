package harnessapi

// HTTP projection of the decision sensitivity marker (issue #307): the opener
// accepts it, and list/get/open return the same document. Default false is the
// plain-input contract.

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/harnessext"
)

func TestDecisionHTTPSensitiveMarker(t *testing.T) {
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store: harnessext.NewMemoryDecisionStore(), Logger: testLogger(),
	})
	t.Cleanup(broker.Close)
	server, _ := newGuardAutoServer(t, Config{Decisions: broker, Logger: testLogger()})
	tenant, session := uuid.New(), uuid.New()
	openURL := server.URL + "/v1/sessions/" + session.String() + "/decisions"

	var opened struct {
		Decision harnessext.Decision `json:"decision"`
		Created  bool                `json:"created"`
	}
	if code := doJSON(t, server.Client(), http.MethodPost, openURL, tenant, map[string]any{
		"requestId":     "sensitive-open",
		"kind":          "approval.prompt",
		"prompt":        "Paste the tenant API key",
		"allowFreeText": true,
		"sensitive":     true,
	}, &opened); code != http.StatusCreated || !opened.Created {
		t.Fatalf("open sensitive: %d %+v", code, opened)
	}
	if !opened.Decision.Sensitive || !opened.Decision.AllowFreeText {
		t.Fatalf("opened decision = %+v", opened.Decision)
	}
	decisionID := opened.Decision.DecisionID

	var got struct {
		Decision harnessext.Decision `json:"decision"`
	}
	if code := doJSON(t, server.Client(), http.MethodGet, openURL+"/"+decisionID, tenant, nil, &got); code != http.StatusOK {
		t.Fatalf("get: %d", code)
	}
	if !got.Decision.Sensitive || got.Decision.DecisionID != decisionID {
		t.Fatalf("get decision = %+v", got.Decision)
	}

	var list struct {
		Decisions []harnessext.Decision `json:"decisions"`
	}
	if code := doJSON(t, server.Client(), http.MethodGet, openURL, tenant, nil, &list); code != http.StatusOK || len(list.Decisions) != 1 {
		t.Fatalf("list: %d %+v", code, list)
	}
	if !list.Decisions[0].Sensitive {
		t.Fatalf("list lost the marker: %+v", list.Decisions[0])
	}

	// A decision without the field stays plain: missing means false.
	var plain struct {
		Decision harnessext.Decision `json:"decision"`
	}
	if code := doJSON(t, server.Client(), http.MethodPost, openURL, tenant, map[string]any{
		"requestId":     "plain-open",
		"kind":          "approval.password",
		"prompt":        "Password?",
		"allowFreeText": true,
	}, &plain); code != http.StatusCreated {
		t.Fatalf("open plain: %d", code)
	}
	if plain.Decision.Sensitive {
		t.Fatalf("a password-looking kind became sensitive: %+v", plain.Decision)
	}
}
