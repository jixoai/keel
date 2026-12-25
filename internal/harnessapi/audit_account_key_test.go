package harnessapi

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

// Account-key lifecycle rows are account events in the records page, with the
// target account as the object and a readable summary. They are not Bot events
// and must not invent a bot id from their detail.
func TestAuditAccountKeyEventView(t *testing.T) {
	accountID := uuid.New()
	cases := []struct {
		kind    string
		summary string
	}{
		{store.AuthEventAccountKeyIssued, "签发账号密钥"},
		{store.AuthEventAccountKeyRevoked, "吊销账号密钥"},
	}
	for _, tc := range cases {
		view := auditEventViewOf(store.AuditEventRecord{
			TenantID: uuid.New(), EventID: 1, AccountID: &accountID,
			Kind: tc.kind, Result: store.AuthResultOK, CreatedAt: time.Now().UTC(),
			Detail: map[string]any{"key_id": uuid.NewString(), "key_prefix": "keel_svc_abcd1234"},
		})
		if view.Kind != "account" {
			t.Fatalf("%s kind = %q, want account", tc.kind, view.Kind)
		}
		if view.ObjectType != "账号" || view.ObjectID != accountID.String() {
			t.Fatalf("%s object = %q/%q", tc.kind, view.ObjectType, view.ObjectID)
		}
		if view.Summary != tc.summary {
			t.Fatalf("%s summary = %q, want %q", tc.kind, view.Summary, tc.summary)
		}
		// The records projection redacts credential-shaped detail, including
		// the display prefix; the row still carries the key and must not leak it.
		if _, ok := view.Detail["key_prefix"]; !ok {
			t.Fatalf("%s lost its key prefix detail: %v", tc.kind, view.Detail)
		}
		if strings.Contains(fmt.Sprint(view.Detail["key_prefix"]), "keel_svc_abcd1234") {
			t.Fatalf("%s leaked the key prefix: %v", tc.kind, view.Detail)
		}
	}
}

// account.updated rendered as a bare kind string on the Owner's audit page
// before its summary case existed. The sentence names the renamed account, in
// the same shape as the sibling account.* rows.
func TestAuditAccountUpdatedEventView(t *testing.T) {
	accountID := uuid.New()
	view := auditEventViewOf(store.AuditEventRecord{
		TenantID: uuid.New(), EventID: 1, AccountID: &accountID,
		Kind: store.AuthEventAccountUpdated, Result: store.AuthResultOK, CreatedAt: time.Now().UTC(),
		Detail: map[string]any{"username": "bob", "display_name": "Bob Renamed"},
	})
	if view.Kind != "account" {
		t.Fatalf("kind = %q, want account", view.Kind)
	}
	if view.ObjectType != "账号" || view.ObjectID != accountID.String() {
		t.Fatalf("object = %q/%q", view.ObjectType, view.ObjectID)
	}
	if want := "修改账号显示名 bob"; view.Summary != want {
		t.Fatalf("summary = %q, want %q", view.Summary, want)
	}
}
