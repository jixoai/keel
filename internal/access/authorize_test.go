package access

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

// newTestAuthorizer builds the pipeline with the fake sources.
func newTestAuthorizer(t *testing.T, grants *fakeGrantSource, relations *fakeRelationSource) *Authorizer {
	t.Helper()
	authorizer, err := NewAuthorizer(grants, relations)
	if err != nil {
		t.Fatalf("NewAuthorizer: %v", err)
	}
	return authorizer
}

func TestNewAuthorizerRequiresSources(t *testing.T) {
	relations := newFakeRelationSource()
	if _, err := NewAuthorizer(nil, relations); err == nil {
		t.Fatal("NewAuthorizer accepted a nil grant source")
	}
	if _, err := NewAuthorizer(&fakeGrantSource{}, nil); err == nil {
		t.Fatal("NewAuthorizer accepted a nil relation source")
	}
}

func TestAuthorizeUnknownKeyDoesNotConsultSources(t *testing.T) {
	grants := &fakeGrantSource{}
	relations := newFakeRelationSource()
	authorizer := newTestAuthorizer(t, grants, relations)

	decision, err := authorizer.Authorize(context.Background(),
		Principal{TenantID: tenantOne, AccountID: accountAlice},
		"session.fly", resourceOf(tenantOne, "session", "s-1"))
	if err != nil {
		t.Fatalf("Authorize: %v", err)
	}
	if decision.Allow || decision.Reason != ReasonUnknownKey {
		t.Fatalf("decision = %s, want unknown_key", decision)
	}
	if grants.directCalls != 0 || grants.groupCalls != 0 || relations.relationsCalls != 0 {
		t.Fatal("unknown key consulted a source")
	}
}

func TestAuthorizeInvalidPrincipalFailsClosed(t *testing.T) {
	grants := &fakeGrantSource{}
	relations := newFakeRelationSource()
	authorizer := newTestAuthorizer(t, grants, relations)

	cases := []struct {
		name      string
		principal Principal
	}{
		{name: "missing tenant", principal: Principal{AccountID: accountAlice}},
		{name: "missing account", principal: Principal{TenantID: tenantOne}},
		{name: "disabled", principal: Principal{TenantID: tenantOne, AccountID: accountAlice, Disabled: true}},
		{name: "bot super admin", principal: Principal{TenantID: tenantOne, AccountID: accountAlice, BotID: botX, IsSuperAdmin: true}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			decision, err := authorizer.Authorize(context.Background(), testCase.principal,
				KeySessionRead, resourceOf(tenantOne, "session", "s-1"))
			if err != nil {
				t.Fatalf("Authorize: %v", err)
			}
			if decision.Allow || decision.Reason != ReasonInvalidPrincipal {
				t.Fatalf("decision = %s, want invalid_principal", decision)
			}
		})
	}
	if grants.directCalls != 0 {
		t.Fatal("invalid principal consulted the grant source")
	}
}

func TestAuthorizeSuperAdminShortCircuits(t *testing.T) {
	grants := &fakeGrantSource{}
	relations := newFakeRelationSource()
	authorizer := newTestAuthorizer(t, grants, relations)
	superAdmin := Principal{TenantID: tenantOne, AccountID: accountAlice, IsSuperAdmin: true}

	// A super admin does not need a grant or a relation, and may cross tenants.
	decision, err := authorizer.Authorize(context.Background(), superAdmin,
		KeyBotInvoke, resourceOf(tenantTwo, "bot", botX))
	if err != nil {
		t.Fatalf("Authorize: %v", err)
	}
	if !decision.Allow || decision.Scope != ScopeAll || decision.Reason != ReasonAllow {
		t.Fatalf("decision = %s, want allow at scope all", decision)
	}
	if grants.directCalls != 0 || relations.relationsCalls != 0 {
		t.Fatal("super admin consulted a source")
	}

	// A super admin still cannot use a key that is not in the registry.
	decision, err = authorizer.Authorize(context.Background(), superAdmin, "session.fly", Resource{})
	if err != nil {
		t.Fatalf("Authorize(unknown key): %v", err)
	}
	if decision.Allow || decision.Reason != ReasonUnknownKey {
		t.Fatalf("unknown-key decision = %s, want unknown_key", decision)
	}
}

func TestAuthorizeTenantLevelKey(t *testing.T) {
	grants := &fakeGrantSource{direct: map[uuid.UUID][]Grant{
		accountAlice: {grantOf(KeyAccountManage, ScopeTenant)},
	}}
	relations := newFakeRelationSource()
	authorizer := newTestAuthorizer(t, grants, relations)

	decision, err := authorizer.Authorize(context.Background(),
		Principal{TenantID: tenantOne, AccountID: accountAlice},
		KeyAccountManage, Resource{})
	if err != nil {
		t.Fatalf("Authorize: %v", err)
	}
	if !decision.Allow || decision.Scope != ScopeTenant {
		t.Fatalf("decision = %s, want allow at tenant scope", decision)
	}
	if relations.relationsCalls != 0 {
		t.Fatal("tenant-level key consulted the relation source")
	}
}

func TestAuthorizeTenantLevelKeyRespectsResourceTenant(t *testing.T) {
	target := Resource{TenantID: tenantTwo, Type: "account", ID: accountBob.String()}
	principal := Principal{TenantID: tenantOne, AccountID: accountAlice}

	tenantGrants := &fakeGrantSource{direct: map[uuid.UUID][]Grant{
		accountAlice: {grantOf(KeyAccountManage, ScopeTenant)},
	}}
	authorizer := newTestAuthorizer(t, tenantGrants, newFakeRelationSource())
	decision, err := authorizer.Authorize(context.Background(), principal, KeyAccountManage, target)
	if err != nil {
		t.Fatalf("Authorize: %v", err)
	}
	if decision.Allow || decision.Reason != ReasonMissingGrant {
		t.Fatalf("tenant-scoped decision = %s, want missing_grant across tenants", decision)
	}

	allGrants := &fakeGrantSource{direct: map[uuid.UUID][]Grant{
		accountAlice: {grantOf(KeyAccountManage, ScopeAll)},
	}}
	authorizer = newTestAuthorizer(t, allGrants, newFakeRelationSource())
	decision, err = authorizer.Authorize(context.Background(), principal, KeyAccountManage, target)
	if err != nil {
		t.Fatalf("Authorize: %v", err)
	}
	if !decision.Allow || decision.Scope != ScopeAll {
		t.Fatalf("all-scoped decision = %s, want allow", decision)
	}
}

func TestAuthorizeMissingGrant(t *testing.T) {
	authorizer := newTestAuthorizer(t, &fakeGrantSource{}, newFakeRelationSource())
	decision, err := authorizer.Authorize(context.Background(),
		Principal{TenantID: tenantOne, AccountID: accountAlice},
		KeySessionRead, resourceOf(tenantOne, "session", "s-1"))
	if err != nil {
		t.Fatalf("Authorize: %v", err)
	}
	if decision.Allow || decision.Reason != ReasonMissingGrant {
		t.Fatalf("decision = %s, want missing_grant", decision)
	}
}

func TestAuthorizeBotHarnessNarrows(t *testing.T) {
	grants := &fakeGrantSource{direct: map[uuid.UUID][]Grant{
		accountAlice: {grantOf(KeySessionRead, ScopeTenant)},
	}}
	relations := newFakeRelationSource()
	resource := resourceOf(tenantOne, "session", "s-1")
	relations.put(resource, RelationViewer, SubjectTypeAccount, accountAlice.String())
	authorizer := newTestAuthorizer(t, grants, relations)

	bot := Principal{
		TenantID: tenantOne, AccountID: accountAlice, BotID: botX,
		HarnessPermissions: []string{KeySessionWrite},
	}
	decision, err := authorizer.Authorize(context.Background(), bot, KeySessionRead, resource)
	if err != nil {
		t.Fatalf("Authorize: %v", err)
	}
	if decision.Allow || decision.Reason != ReasonMissingKey {
		t.Fatalf("decision = %s, want missing_key", decision)
	}

	bot.HarnessPermissions = []string{KeySessionRead}
	decision, err = authorizer.Authorize(context.Background(), bot, KeySessionRead, resource)
	if err != nil {
		t.Fatalf("Authorize: %v", err)
	}
	if !decision.Allow {
		t.Fatalf("decision = %s, want allow", decision)
	}
}

func TestAuthorizeResourceRelations(t *testing.T) {
	resource := resourceOf(tenantOne, "session", "s-1")
	cases := []struct {
		name        string
		grantScope  Scope
		key         string
		relation    Relation
		subjectType SubjectType
		subjectID   string
		wantAllow   bool
		wantReason  Reason
	}{
		{
			name: "direct viewer with own grant", grantScope: ScopeOwn, key: KeySessionRead,
			relation: RelationViewer, subjectType: SubjectTypeAccount, subjectID: accountAlice.String(),
			wantAllow: true,
		},
		{
			name: "owner satisfies read", grantScope: ScopeOwn, key: KeySessionRead,
			relation: RelationOwner, subjectType: SubjectTypeAccount, subjectID: accountAlice.String(),
			wantAllow: true,
		},
		{
			name: "editor satisfies write", grantScope: ScopeOwn, key: KeySessionWrite,
			relation: RelationEditor, subjectType: SubjectTypeAccount, subjectID: accountAlice.String(),
			wantAllow: true,
		},
		{
			name: "viewer cannot write", grantScope: ScopeTenant, key: KeySessionWrite,
			relation: RelationViewer, subjectType: SubjectTypeAccount, subjectID: accountAlice.String(),
			wantReason: ReasonMissingRelation,
		},
		{
			name: "tenant scope with no relation", grantScope: ScopeTenant, key: KeySessionRead,
			wantReason: ReasonMissingRelation,
		},
		{
			name: "group viewer needs team scope", grantScope: ScopeOwn, key: KeySessionRead,
			relation: RelationViewer, subjectType: SubjectTypeGroup, subjectID: groupSupport.String(),
			wantReason: ReasonMissingRelation,
		},
		{
			name: "group viewer with team scope", grantScope: ScopeTeam, key: KeySessionRead,
			relation: RelationViewer, subjectType: SubjectTypeGroup, subjectID: groupSupport.String(),
			wantAllow: true,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			grants := &fakeGrantSource{direct: map[uuid.UUID][]Grant{
				accountAlice: {grantOf(testCase.key, testCase.grantScope)},
			}}
			relations := newFakeRelationSource()
			if testCase.relation != RelationNone {
				relations.put(resource, testCase.relation, testCase.subjectType, testCase.subjectID)
			}
			if testCase.subjectType == SubjectTypeGroup {
				relations.groups[testCase.subjectID] = map[string]bool{accountAlice.String(): true}
			}
			authorizer := newTestAuthorizer(t, grants, relations)
			decision, err := authorizer.Authorize(context.Background(),
				Principal{TenantID: tenantOne, AccountID: accountAlice}, testCase.key, resource)
			if err != nil {
				t.Fatalf("Authorize: %v", err)
			}
			if decision.Allow != testCase.wantAllow {
				t.Fatalf("decision = %s, want allow=%v", decision, testCase.wantAllow)
			}
			if !testCase.wantAllow && decision.Reason != testCase.wantReason {
				t.Fatalf("reason = %q, want %q", decision.Reason, testCase.wantReason)
			}
		})
	}
}

func TestAuthorizeUsesGroupGrants(t *testing.T) {
	resource := resourceOf(tenantOne, "session", "s-1")
	grants := &fakeGrantSource{group: map[uuid.UUID][]Grant{
		accountAlice: {grantOf(KeySessionRead, ScopeTeam)},
	}}
	relations := newFakeRelationSource()
	relations.put(resource, RelationViewer, SubjectTypeGroup, groupSupport.String())
	relations.groups[groupSupport.String()] = map[string]bool{accountAlice.String(): true}
	authorizer := newTestAuthorizer(t, grants, relations)

	decision, err := authorizer.Authorize(context.Background(),
		Principal{TenantID: tenantOne, AccountID: accountAlice}, KeySessionRead, resource)
	if err != nil {
		t.Fatalf("Authorize: %v", err)
	}
	if !decision.Allow || decision.Scope != ScopeTeam {
		t.Fatalf("decision = %s, want allow at team scope", decision)
	}
	if grants.groupCalls != 1 {
		t.Fatalf("group grant source calls = %d, want 1", grants.groupCalls)
	}
}

func TestAuthorizeUnresolvedSubjectFailsClosed(t *testing.T) {
	resource := resourceOf(tenantOne, "session", "s-1")
	grants := &fakeGrantSource{direct: map[uuid.UUID][]Grant{
		accountAlice: {grantOf(KeySessionRead, ScopeTenant)},
	}}
	relations := newFakeRelationSource()
	relations.put(resource, RelationViewer, SubjectTypeGroup, groupSupport.String())
	relations.unresolvedGroups[groupSupport.String()] = true
	authorizer := newTestAuthorizer(t, grants, relations)

	decision, err := authorizer.Authorize(context.Background(),
		Principal{TenantID: tenantOne, AccountID: accountAlice}, KeySessionRead, resource)
	if err != nil {
		t.Fatalf("Authorize: %v", err)
	}
	if decision.Allow || decision.Reason != ReasonUnresolvedSubject {
		t.Fatalf("decision = %s, want unresolved_subject", decision)
	}

	// A valid path still works even when another tuple is unresolved.
	relations.put(resource, RelationViewer, SubjectTypeAccount, accountAlice.String())
	decision, err = authorizer.Authorize(context.Background(),
		Principal{TenantID: tenantOne, AccountID: accountAlice}, KeySessionRead, resource)
	if err != nil {
		t.Fatalf("Authorize: %v", err)
	}
	if !decision.Allow {
		t.Fatalf("decision = %s, want allow through the direct tuple", decision)
	}
}

func TestAuthorizeCrossTenant(t *testing.T) {
	otherResource := resourceOf(tenantTwo, "session", "s-2")
	relations := newFakeRelationSource()
	relations.put(otherResource, RelationViewer, SubjectTypeAccount, accountAlice.String())

	tenantGrants := &fakeGrantSource{direct: map[uuid.UUID][]Grant{
		accountAlice: {grantOf(KeySessionRead, ScopeTenant)},
	}}
	authorizer := newTestAuthorizer(t, tenantGrants, relations)
	decision, err := authorizer.Authorize(context.Background(),
		Principal{TenantID: tenantOne, AccountID: accountAlice}, KeySessionRead, otherResource)
	if err != nil {
		t.Fatalf("Authorize: %v", err)
	}
	if decision.Allow || decision.Reason != ReasonMissingGrant {
		t.Fatalf("tenant-scoped decision = %s, want missing_grant", decision)
	}
	if relations.relationsCalls != 0 {
		t.Fatal("cross-tenant tenant-scope check queried the relation source")
	}

	allGrants := &fakeGrantSource{direct: map[uuid.UUID][]Grant{
		accountAlice: {grantOf(KeySessionRead, ScopeAll)},
	}}
	authorizer = newTestAuthorizer(t, allGrants, relations)
	decision, err = authorizer.Authorize(context.Background(),
		Principal{TenantID: tenantOne, AccountID: accountAlice}, KeySessionRead, otherResource)
	if err != nil {
		t.Fatalf("Authorize: %v", err)
	}
	if !decision.Allow {
		t.Fatalf("all-scoped decision = %s, want allow with a relation", decision)
	}
}

func TestAuthorizeIncompleteResource(t *testing.T) {
	grants := &fakeGrantSource{direct: map[uuid.UUID][]Grant{
		accountAlice: {grantOf(KeySessionRead, ScopeTenant)},
	}}
	authorizer := newTestAuthorizer(t, grants, newFakeRelationSource())
	decision, err := authorizer.Authorize(context.Background(),
		Principal{TenantID: tenantOne, AccountID: accountAlice}, KeySessionRead,
		Resource{TenantID: tenantOne, Type: "session"})
	if err != nil {
		t.Fatalf("Authorize: %v", err)
	}
	if decision.Allow || decision.Reason != ReasonMissingRelation {
		t.Fatalf("decision = %s, want missing_relation", decision)
	}
}

func TestAuthorizeSourceErrorsAreErrors(t *testing.T) {
	authorizer := newTestAuthorizer(t,
		&fakeGrantSource{directErr: failErr}, newFakeRelationSource())
	if _, err := authorizer.Authorize(context.Background(),
		Principal{TenantID: tenantOne, AccountID: accountAlice},
		KeySessionRead, resourceOf(tenantOne, "session", "s-1")); !errors.Is(err, failErr) {
		t.Fatalf("grant source error = %v, want %v", err, failErr)
	}

	grants := &fakeGrantSource{direct: map[uuid.UUID][]Grant{
		accountAlice: {grantOf(KeySessionRead, ScopeTenant)},
	}}
	relations := newFakeRelationSource()
	relations.relationsErr = failErr
	authorizer = newTestAuthorizer(t, grants, relations)
	if _, err := authorizer.Authorize(context.Background(),
		Principal{TenantID: tenantOne, AccountID: accountAlice},
		KeySessionRead, resourceOf(tenantOne, "session", "s-1")); !errors.Is(err, failErr) {
		t.Fatalf("relation source error = %v, want %v", err, failErr)
	}
}

func TestAuthorizeNilAuthorizer(t *testing.T) {
	var authorizer *Authorizer
	if _, err := authorizer.Authorize(context.Background(),
		Principal{TenantID: tenantOne, AccountID: accountAlice},
		KeySessionRead, Resource{}); err == nil {
		t.Fatal("nil authorizer succeeded")
	}
}

// TestAuthorizeCapabilityDoesNotMergeCallerPermissions is the L2/L13 contract:
// bot.invoke authorizes the caller to drive the Bot; the Bot then acts with its
// own Account permissions ∩ Harness, and neither side inherits the other's
// grants.
func TestAuthorizeCapabilityDoesNotMergeCallerPermissions(t *testing.T) {
	botResource := resourceOf(tenantOne, "bot", botX)
	secretResource := resourceOf(tenantOne, "secret", "secret-1")
	otherBotResource := resourceOf(tenantOne, "bot", botY)

	relations := newFakeRelationSource()
	// Alice may view/use bot-x.
	relations.put(botResource, RelationViewer, SubjectTypeAccount, accountAlice.String())
	// Bot-x's owning account owns the secret.
	relations.put(secretResource, RelationOwner, SubjectTypeAccount, accountBob.String())

	grants := &fakeGrantSource{direct: map[uuid.UUID][]Grant{
		// The caller only holds bot.invoke.
		accountAlice: {grantOf(KeyBotInvoke, ScopeTenant)},
		// The callee's account can read secrets.
		accountBob: {grantOf(KeySecretReadValue, ScopeTenant)},
	}}
	authorizer := newTestAuthorizer(t, grants, relations)
	caller := Principal{TenantID: tenantOne, AccountID: accountAlice}
	callee := Principal{
		TenantID: tenantOne, AccountID: accountBob, BotID: botX,
		HarnessPermissions: []string{KeySecretReadValue},
	}

	// 1. The caller may invoke bot-x.
	decision, err := authorizer.Authorize(context.Background(), caller, KeyBotInvoke, botResource)
	if err != nil {
		t.Fatalf("Authorize(caller invoke): %v", err)
	}
	if !decision.Allow {
		t.Fatalf("caller invoke decision = %s, want allow", decision)
	}

	// 2. The caller does not gain the callee's secret.read.
	decision, err = authorizer.Authorize(context.Background(), caller, KeySecretReadValue, secretResource)
	if err != nil {
		t.Fatalf("Authorize(caller secret): %v", err)
	}
	if decision.Allow || decision.Reason != ReasonMissingGrant {
		t.Fatalf("caller secret decision = %s, want missing_grant", decision)
	}

	// 3. The callee acts with its own permission.
	decision, err = authorizer.Authorize(context.Background(), callee, KeySecretReadValue, secretResource)
	if err != nil {
		t.Fatalf("Authorize(callee secret): %v", err)
	}
	if !decision.Allow {
		t.Fatalf("callee secret decision = %s, want allow", decision)
	}

	// 4. The callee does not gain the caller's bot.invoke.
	decision, err = authorizer.Authorize(context.Background(), callee, KeyBotInvoke, otherBotResource)
	if err != nil {
		t.Fatalf("Authorize(callee invoke): %v", err)
	}
	if decision.Allow || decision.Reason != ReasonMissingGrant {
		t.Fatalf("callee invoke decision = %s, want missing_grant", decision)
	}
}

func TestDecisionStringAndDenied(t *testing.T) {
	allow := allowDecision(KeySessionRead, ScopeOwn)
	if allow.Denied() || allow.String() == "" {
		t.Fatalf("allow decision = %s", allow)
	}
	deny := denyDecision(KeySessionRead, ScopeOwn, ReasonMissingRelation, "no viewer")
	if !deny.Denied() || deny.String() != "deny session.read: missing_relation: no viewer" {
		t.Fatalf("deny decision = %s", deny)
	}
}

// TestReportKeysFollowTheGrantModel is the authorization contract for the
// report keys (changes keel-report-signoff-publish-permissions,
// keel-report-read-key and keel-lens-domain-keys): a deployment super admin
// holds them without a grant, an ordinary account is refused until it is
// granted, the grant is the only thing that opens the door, and a grant of one
// key never implies another. None of the keys needs a resource relation, so the
// check is tenant-level.
func TestReportKeysFollowTheGrantModel(t *testing.T) {
	reportKeys := []string{KeyReportRead, KeyReportSignoff, KeyReportPublish, KeyReportHandoff}

	t.Run("super admin owns every report key", func(t *testing.T) {
		grants := &fakeGrantSource{}
		relations := newFakeRelationSource()
		authorizer := newTestAuthorizer(t, grants, relations)
		superAdmin := Principal{TenantID: tenantOne, AccountID: accountAlice, IsSuperAdmin: true}
		for _, key := range reportKeys {
			decision, err := authorizer.Authorize(context.Background(), superAdmin, key, Resource{})
			if err != nil {
				t.Fatalf("Authorize(%q): %v", key, err)
			}
			if !decision.Allow || decision.Scope != ScopeAll {
				t.Fatalf("super admin %q decision = %s, want allow at scope all", key, decision)
			}
		}
		if grants.directCalls != 0 || relations.relationsCalls != 0 {
			t.Fatal("a super admin report decision consulted a source")
		}
	})

	t.Run("ordinary account is refused until granted", func(t *testing.T) {
		grants := &fakeGrantSource{}
		authorizer := newTestAuthorizer(t, grants, newFakeRelationSource())
		ordinary := Principal{TenantID: tenantOne, AccountID: accountBob}
		for _, key := range reportKeys {
			decision, err := authorizer.Authorize(context.Background(), ordinary, key, Resource{})
			if err != nil {
				t.Fatalf("Authorize(%q): %v", key, err)
			}
			if decision.Allow || decision.Reason != ReasonMissingGrant {
				t.Fatalf("ungranted %q decision = %s, want missing_grant", key, decision)
			}
		}
		if grants.directCalls != len(reportKeys) {
			t.Fatalf("direct grant reads = %d, want %d", grants.directCalls, len(reportKeys))
		}
	})

	t.Run("an explicit grant authorizes one key only", func(t *testing.T) {
		// A reviewer granted report.signoff must not also read, publish, hand off
		// or otherwise reach the other report keys.
		grants := &fakeGrantSource{direct: map[uuid.UUID][]Grant{
			accountBob: {grantOf(KeyReportSignoff, ScopeTenant)},
		}}
		authorizer := newTestAuthorizer(t, grants, newFakeRelationSource())
		reviewer := Principal{TenantID: tenantOne, AccountID: accountBob}

		decision, err := authorizer.Authorize(context.Background(), reviewer, KeyReportSignoff, Resource{})
		if err != nil {
			t.Fatalf("Authorize(report.signoff): %v", err)
		}
		if !decision.Allow || decision.Scope != ScopeTenant {
			t.Fatalf("granted signoff decision = %s, want allow at tenant scope", decision)
		}

		for _, other := range []string{KeyReportRead, KeyReportPublish, KeyReportHandoff} {
			decision, err = authorizer.Authorize(context.Background(), reviewer, other, Resource{})
			if err != nil {
				t.Fatalf("Authorize(%q): %v", other, err)
			}
			if decision.Allow || decision.Reason != ReasonMissingGrant {
				t.Fatalf("%q without its grant decision = %s, want missing_grant", other, decision)
			}
		}
	})

	t.Run("read does not imply sign-off, publish or handoff", func(t *testing.T) {
		// The read key (change keel-report-read-key) is visibility only: a reader
		// must not thereby be able to approve, publish or hand off a report.
		grants := &fakeGrantSource{direct: map[uuid.UUID][]Grant{
			accountBob: {grantOf(KeyReportRead, ScopeTenant)},
		}}
		authorizer := newTestAuthorizer(t, grants, newFakeRelationSource())
		reader := Principal{TenantID: tenantOne, AccountID: accountBob}

		decision, err := authorizer.Authorize(context.Background(), reader, KeyReportRead, Resource{})
		if err != nil {
			t.Fatalf("Authorize(report.read): %v", err)
		}
		if !decision.Allow || decision.Scope != ScopeTenant {
			t.Fatalf("granted read decision = %s, want allow at tenant scope", decision)
		}

		for _, other := range []string{KeyReportSignoff, KeyReportPublish, KeyReportHandoff} {
			decision, err = authorizer.Authorize(context.Background(), reader, other, Resource{})
			if err != nil {
				t.Fatalf("Authorize(%q): %v", other, err)
			}
			if decision.Allow || decision.Reason != ReasonMissingGrant {
				t.Fatalf("%q implied by read decision = %s, want missing_grant", other, decision)
			}
		}
	})

	t.Run("publish does not imply handoff", func(t *testing.T) {
		// Change keel-lens-domain-keys: handoff is the second outward act, so
		// publishing must not silently grant it (and vice versa is covered below).
		grants := &fakeGrantSource{direct: map[uuid.UUID][]Grant{
			accountBob: {grantOf(KeyReportPublish, ScopeTenant)},
		}}
		authorizer := newTestAuthorizer(t, grants, newFakeRelationSource())
		publisher := Principal{TenantID: tenantOne, AccountID: accountBob}

		decision, err := authorizer.Authorize(context.Background(), publisher, KeyReportPublish, Resource{})
		if err != nil {
			t.Fatalf("Authorize(report.publish): %v", err)
		}
		if !decision.Allow || decision.Scope != ScopeTenant {
			t.Fatalf("granted publish decision = %s, want allow at tenant scope", decision)
		}

		decision, err = authorizer.Authorize(context.Background(), publisher, KeyReportHandoff, Resource{})
		if err != nil {
			t.Fatalf("Authorize(report.handoff): %v", err)
		}
		if decision.Allow || decision.Reason != ReasonMissingGrant {
			t.Fatalf("report.handoff implied by publish decision = %s, want missing_grant", decision)
		}
	})

	t.Run("a group grant also works and a bot harness narrows it", func(t *testing.T) {
		grants := &fakeGrantSource{group: map[uuid.UUID][]Grant{
			accountBob: {grantOf(KeyReportPublish, ScopeTenant)},
		}}
		authorizer := newTestAuthorizer(t, grants, newFakeRelationSource())
		human := Principal{TenantID: tenantOne, AccountID: accountBob}
		decision, err := authorizer.Authorize(context.Background(), human, KeyReportPublish, Resource{})
		if err != nil {
			t.Fatalf("Authorize(group publish): %v", err)
		}
		if !decision.Allow {
			t.Fatalf("group-granted publish decision = %s, want allow", decision)
		}

		bot := Principal{
			TenantID: tenantOne, AccountID: accountBob, BotID: botX,
			HarnessPermissions: []string{KeyReportSignoff},
		}
		decision, err = authorizer.Authorize(context.Background(), bot, KeyReportPublish, Resource{})
		if err != nil {
			t.Fatalf("Authorize(bot publish): %v", err)
		}
		if decision.Allow || decision.Reason != ReasonMissingKey {
			t.Fatalf("narrowed bot publish decision = %s, want missing_key", decision)
		}

		bot.HarnessPermissions = []string{KeyReportPublish}
		decision, err = authorizer.Authorize(context.Background(), bot, KeyReportPublish, Resource{})
		if err != nil {
			t.Fatalf("Authorize(bot publish with harness): %v", err)
		}
		if !decision.Allow || decision.Scope != ScopeTenant {
			t.Fatalf("harness-allowed bot publish decision = %s, want allow", decision)
		}
	})
}

// TestLensDomainKeysFollowTheGrantModel is the authorization contract for the
// five Lens domain keys (change keel-lens-domain-keys): a deployment super admin
// holds them without a grant, an ordinary account is refused until it is
// granted, and one granted key never opens another domain (nor any report key).
// None needs a resource relation, so the check is tenant-level.
func TestLensDomainKeysFollowTheGrantModel(t *testing.T) {
	lensKeys := []string{KeySourceRead, KeySourceManage, KeyBidRead, KeyBidManage, KeyReportHandoff}

	t.Run("super admin owns every Lens domain key", func(t *testing.T) {
		grants := &fakeGrantSource{}
		relations := newFakeRelationSource()
		authorizer := newTestAuthorizer(t, grants, relations)
		superAdmin := Principal{TenantID: tenantOne, AccountID: accountAlice, IsSuperAdmin: true}
		for _, key := range lensKeys {
			decision, err := authorizer.Authorize(context.Background(), superAdmin, key, Resource{})
			if err != nil {
				t.Fatalf("Authorize(%q): %v", key, err)
			}
			if !decision.Allow || decision.Scope != ScopeAll {
				t.Fatalf("super admin %q decision = %s, want allow at scope all", key, decision)
			}
		}
		if grants.directCalls != 0 || relations.relationsCalls != 0 {
			t.Fatal("a super admin Lens decision consulted a source")
		}
	})

	t.Run("ordinary account is refused until granted", func(t *testing.T) {
		grants := &fakeGrantSource{}
		authorizer := newTestAuthorizer(t, grants, newFakeRelationSource())
		ordinary := Principal{TenantID: tenantOne, AccountID: accountBob}
		for _, key := range lensKeys {
			decision, err := authorizer.Authorize(context.Background(), ordinary, key, Resource{})
			if err != nil {
				t.Fatalf("Authorize(%q): %v", key, err)
			}
			if decision.Allow || decision.Reason != ReasonMissingGrant {
				t.Fatalf("ungranted %q decision = %s, want missing_grant", key, decision)
			}
		}
		if grants.directCalls != len(lensKeys) {
			t.Fatalf("direct grant reads = %d, want %d", grants.directCalls, len(lensKeys))
		}
	})

	t.Run("a grant opens its own key only", func(t *testing.T) {
		// Grant each Lens key in turn and assert every other Lens key — including
		// report.handoff — and the three earlier report keys stay missing_grant:
		// the domains are disjoint, and source.read must not stand in for
		// source.manage, bid.read for bid.manage, or any read for handoff.
		strangers := []string{KeyReportRead, KeyReportSignoff, KeyReportPublish}
		for _, granted := range lensKeys {
			granted := granted
			t.Run(granted, func(t *testing.T) {
				grants := &fakeGrantSource{direct: map[uuid.UUID][]Grant{
					accountBob: {grantOf(granted, ScopeTenant)},
				}}
				authorizer := newTestAuthorizer(t, grants, newFakeRelationSource())
				principal := Principal{TenantID: tenantOne, AccountID: accountBob}

				decision, err := authorizer.Authorize(context.Background(), principal, granted, Resource{})
				if err != nil {
					t.Fatalf("Authorize(%q): %v", granted, err)
				}
				if !decision.Allow || decision.Scope != ScopeTenant {
					t.Fatalf("granted %q decision = %s, want allow at tenant scope", granted, decision)
				}

				others := append([]string(nil), strangers...)
				for _, other := range lensKeys {
					if other != granted {
						others = append(others, other)
					}
				}
				for _, other := range others {
					decision, err = authorizer.Authorize(context.Background(), principal, other, Resource{})
					if err != nil {
						t.Fatalf("Authorize(%q): %v", other, err)
					}
					if decision.Allow || decision.Reason != ReasonMissingGrant {
						t.Fatalf("%q implied by %q decision = %s, want missing_grant", other, granted, decision)
					}
				}
			})
		}
	})

	t.Run("foreign keys do not imply any Lens key", func(t *testing.T) {
		// The reverse direction of the contract: a grant of a session or report
		// key must not open any of the five Lens keys. The earlier report tests
		// cover report-to-report non-implication; this table covers
		// session/report keys as grantors for the Lens vocabulary.
		grantors := []string{KeySessionRead, KeyReportRead, KeyReportSignoff, KeyReportPublish}
		for _, grantor := range grantors {
			grantor := grantor
			t.Run(grantor, func(t *testing.T) {
				grants := &fakeGrantSource{direct: map[uuid.UUID][]Grant{
					accountBob: {grantOf(grantor, ScopeTenant)},
				}}
				relations := newFakeRelationSource()
				authorizer := newTestAuthorizer(t, grants, relations)
				principal := Principal{TenantID: tenantOne, AccountID: accountBob}

				// Prove the grant is held: a resource-scoped grantor (session.read)
				// needs a viewer relation on its own resource type, a tenant-level
				// one (the report keys) needs no resource at all.
				resource := Resource{}
				if spec, ok := Lookup(grantor); ok && spec.RequiresRelation() {
					resource = resourceOf(tenantOne, spec.Domain, "foreign-1")
					relations.put(resource, RelationViewer, SubjectTypeAccount, accountBob.String())
				}
				decision, err := authorizer.Authorize(context.Background(), principal, grantor, resource)
				if err != nil {
					t.Fatalf("Authorize(%q): %v", grantor, err)
				}
				if !decision.Allow {
					t.Fatalf("granted %q decision = %s, want allow", grantor, decision)
				}

				for _, key := range lensKeys {
					decision, err = authorizer.Authorize(context.Background(), principal, key, Resource{})
					if err != nil {
						t.Fatalf("Authorize(%q): %v", key, err)
					}
					if decision.Allow || decision.Reason != ReasonMissingGrant {
						t.Fatalf("%q implied by %q decision = %s, want missing_grant", key, grantor, decision)
					}
				}
			})
		}
	})

	t.Run("a group grant works and a bot harness narrows it", func(t *testing.T) {
		grants := &fakeGrantSource{group: map[uuid.UUID][]Grant{
			accountBob: {grantOf(KeySourceManage, ScopeTenant)},
		}}
		authorizer := newTestAuthorizer(t, grants, newFakeRelationSource())
		human := Principal{TenantID: tenantOne, AccountID: accountBob}
		decision, err := authorizer.Authorize(context.Background(), human, KeySourceManage, Resource{})
		if err != nil {
			t.Fatalf("Authorize(group source.manage): %v", err)
		}
		if !decision.Allow {
			t.Fatalf("group-granted source.manage decision = %s, want allow", decision)
		}

		bot := Principal{
			TenantID: tenantOne, AccountID: accountBob, BotID: botX,
			HarnessPermissions: []string{KeySourceRead},
		}
		decision, err = authorizer.Authorize(context.Background(), bot, KeySourceManage, Resource{})
		if err != nil {
			t.Fatalf("Authorize(bot source.manage): %v", err)
		}
		if decision.Allow || decision.Reason != ReasonMissingKey {
			t.Fatalf("narrowed bot source.manage decision = %s, want missing_key", decision)
		}

		bot.HarnessPermissions = []string{KeySourceManage}
		decision, err = authorizer.Authorize(context.Background(), bot, KeySourceManage, Resource{})
		if err != nil {
			t.Fatalf("Authorize(bot source.manage with harness): %v", err)
		}
		if !decision.Allow || decision.Scope != ScopeTenant {
			t.Fatalf("harness-allowed bot source.manage decision = %s, want allow", decision)
		}
	})
}
