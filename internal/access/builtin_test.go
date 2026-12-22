package access

import (
	"strings"
	"testing"
)

func TestBuiltinGroupsSelfCheck(t *testing.T) {
	if err := SelfCheckBuiltinGroups(); err != nil {
		t.Fatalf("built-in groups failed self-check: %v", err)
	}
	groups := BuiltinGroups()
	if len(groups) != 5 {
		t.Fatalf("built-in group count = %d, want 5", len(groups))
	}
	names := strings.Join(BuiltinGroupNames(), ",")
	for _, want := range []string{"auditor", "bot-operator", "super-admin", "tenant-admin", "viewer"} {
		if !strings.Contains(names, want) {
			t.Fatalf("missing preset %q in %s", want, names)
		}
	}
	for _, group := range groups {
		if len(group.Grants) == 0 {
			t.Fatalf("preset %q has no grants", group.Name)
		}
	}
}

func TestBuiltinSuperAdminHasEveryKeyAndNeverTheFlag(t *testing.T) {
	preset, ok := LookupBuiltinGroup("super-admin")
	if !ok {
		t.Fatal("super-admin preset missing")
	}
	if len(preset.Grants) != len(Keys()) {
		t.Fatalf("super-admin has %d grants, want all %d keys", len(preset.Grants), len(Keys()))
	}
	held := make(map[string]Scope, len(preset.Grants))
	for _, grant := range preset.Grants {
		held[grant.Key] = grant.Scope
	}
	for _, key := range Keys() {
		if held[key] != ScopeAll {
			t.Fatalf("super-admin key %q scope = %q, want all", key, held[key])
		}
	}
	// A group is a grant set only. Its name must not be mistaken for the
	// deployment super-admin flag: there is no field that could carry it.
	if _, isGrant := held["is_super_admin"]; isGrant {
		t.Fatal("a permission key named is_super_admin exists")
	}
}

// TestBotOperatorTriggerGrantsReachTheRoute pins the preset against the route
// matrix: GET /v1/triggers and POST /v1/triggers/{id}/fire use tenant-scoped
// keys (triggers are tenant-global and have no relation tuples). A team-scoped
// preset grant would pass the key check and then be refused by the route.
func TestBotOperatorTriggerGrantsReachTheRoute(t *testing.T) {
	preset, ok := LookupBuiltinGroup("bot-operator")
	if !ok {
		t.Fatal("bot-operator preset missing")
	}
	held := make(map[string]Scope, len(preset.Grants))
	for _, grant := range preset.Grants {
		held[grant.Key] = grant.Scope
	}
	for _, key := range []string{KeyTriggerRead, KeyTriggerManage} {
		scope, ok := held[key]
		if !ok {
			t.Fatalf("bot-operator does not grant %q", key)
		}
		if !scope.Covers(ScopeTenant) {
			t.Fatalf("bot-operator %q scope = %q, want tenant or wider", key, scope)
		}
	}
}

// TestBotOperatorCarriesBoardKeys pins the superagent operator preset: the
// mirror grants this group a relation on the queue channel, and that relation
// can only authorize an action when the group also holds board.read/write.
func TestBotOperatorCarriesBoardKeys(t *testing.T) {
	preset, ok := LookupBuiltinGroup("bot-operator")
	if !ok {
		t.Fatal("bot-operator preset missing")
	}
	held := make(map[string]Scope, len(preset.Grants))
	for _, grant := range preset.Grants {
		held[grant.Key] = grant.Scope
	}
	for _, key := range []string{KeyBoardRead, KeyBoardWrite} {
		scope, ok := held[key]
		if !ok {
			t.Fatalf("bot-operator does not grant %q", key)
		}
		if !scope.Covers(ScopeTeam) {
			t.Fatalf("bot-operator %q scope = %q, want team or wider", key, scope)
		}
	}
	if _, held := held[KeyBoardManage]; held {
		t.Fatal("bot-operator must not administer board settings or sync")
	}
}

// TestBotOperatorDoesNotCreateIdentities pins the product contract: the preset
// keeps bot.create for the legacy profileId path, but it does not carry the
// account/role/profile document keys an inline identity create needs, so the UI
// must not offer it a create flow.
func TestBotOperatorDoesNotCreateIdentities(t *testing.T) {
	preset, ok := LookupBuiltinGroup("bot-operator")
	if !ok {
		t.Fatal("bot-operator preset missing")
	}
	held := make(map[string]bool, len(preset.Grants))
	for _, grant := range preset.Grants {
		held[grant.Key] = true
	}
	if !held[KeyBotCreate] {
		t.Fatal("bot-operator keeps bot.create for the compatibility path")
	}
	for _, key := range []string{KeyAccountManage, KeyRoleManage, KeyProfileManage} {
		if held[key] {
			t.Fatalf("bot-operator must not grant %q: it does not create identities", key)
		}
	}
}

func TestBuiltinTenantAdminIsTenantScoped(t *testing.T) {
	preset, ok := LookupBuiltinGroup("tenant-admin")
	if !ok {
		t.Fatal("tenant-admin preset missing")
	}
	for _, grant := range preset.Grants {
		if grant.Scope != ScopeTenant {
			t.Fatalf("tenant-admin grant %q scope = %q, want tenant", grant.Key, grant.Scope)
		}
	}
	if len(preset.Grants) != len(Keys()) {
		t.Fatalf("tenant-admin covers %d keys, want %d", len(preset.Grants), len(Keys()))
	}
}

// TestBrowserUseKeyAndPresetGrants pins the model-facing browser key (change
// keel-model-browser-tool): high risk, tenant-level (no relation, tenant/all
// scopes). super-admin/tenant-admin inherit it through allKeysAt; bot-operator
// holds an explicit tenant-scope grant; viewer and auditor stay default-deny.
func TestBrowserUseKeyAndPresetGrants(t *testing.T) {
	spec, ok := Lookup(KeyBrowserUse)
	if !ok {
		t.Fatalf("key %q is missing from the registry", KeyBrowserUse)
	}
	if spec.Domain != "browser" {
		t.Fatalf("key %q domain = %q, want browser", spec.Key, spec.Domain)
	}
	if spec.Risk != RiskHigh {
		t.Fatalf("key %q risk = %q, want high", spec.Key, spec.Risk)
	}
	if spec.RequiresRelation() {
		t.Fatalf("key %q declares relation %q; browser.use is tenant-level", spec.Key, spec.Relation)
	}
	if !spec.AllowsScope(ScopeTenant) || !spec.AllowsScope(ScopeAll) {
		t.Fatalf("key %q scopes = %v, want tenant and all", spec.Key, spec.AllowedScopes)
	}
	for _, scope := range []Scope{ScopeOwn, ScopeTeam} {
		if spec.AllowsScope(scope) {
			t.Fatalf("key %q allows scope %q; a tenant-level key cannot be granted per resource", spec.Key, scope)
		}
	}

	heldBy := func(presetName string) map[string]Scope {
		preset, ok := LookupBuiltinGroup(presetName)
		if !ok {
			t.Fatalf("%s preset missing", presetName)
		}
		held := make(map[string]Scope, len(preset.Grants))
		for _, grant := range preset.Grants {
			held[grant.Key] = grant.Scope
		}
		return held
	}
	if scope, ok := heldBy("super-admin")[KeyBrowserUse]; !ok || scope != ScopeAll {
		t.Fatalf("super-admin browser.use = %q (held=%v), want all", scope, ok)
	}
	if scope, ok := heldBy("tenant-admin")[KeyBrowserUse]; !ok || scope != ScopeTenant {
		t.Fatalf("tenant-admin browser.use = %q (held=%v), want tenant", scope, ok)
	}
	if scope, ok := heldBy("bot-operator")[KeyBrowserUse]; !ok || scope != ScopeTenant {
		t.Fatalf("bot-operator browser.use = %q (held=%v), want tenant", scope, ok)
	}
	for _, preset := range []string{"viewer", "auditor"} {
		if _, ok := heldBy(preset)[KeyBrowserUse]; ok {
			t.Fatalf("%s must not hold browser.use by default", preset)
		}
	}
	if err := SelfCheck(); err != nil {
		t.Fatalf("SelfCheck: %v", err)
	}
}

func TestBuiltinGroupIDsAreDeterministicPerTenant(t *testing.T) {
	first := BuiltinGroupID(tenantOne, "viewer")
	second := BuiltinGroupID(tenantOne, "viewer")
	if first != second {
		t.Fatalf("ids differ: %s vs %s", first, second)
	}
	if other := BuiltinGroupID(tenantTwo, "viewer"); other == first {
		t.Fatal("different tenants share a built-in group id")
	}
	if other := BuiltinGroupID(tenantOne, "auditor"); other == first {
		t.Fatal("different names share a built-in group id in one tenant")
	}
}

func TestBuiltinGroupsReturnCopies(t *testing.T) {
	groups := BuiltinGroups()
	groups[0].Grants[0].Key = "session.fly"
	groups[0].Name = "mutated"
	fresh := BuiltinGroups()
	if fresh[0].Grants[0].Key == "session.fly" || fresh[0].Name == "mutated" {
		t.Fatal("BuiltinGroups returned a shared mutable catalog")
	}
}

func TestSelfCheckRejectsBadBuiltinCatalog(t *testing.T) {
	cases := map[string][]BuiltinGroup{
		"empty":       nil,
		"empty name":  {{Name: " ", Grants: []Grant{{Key: KeySessionRead, Scope: ScopeOwn}}}},
		"unknown key": {{Name: "x", Grants: []Grant{{Key: "session.fly", Scope: ScopeOwn}}}},
		"bad scope":   {{Name: "x", Grants: []Grant{{Key: KeySessionRead, Scope: "galaxy"}}}},
		"scope":       {{Name: "x", Grants: []Grant{{Key: KeyAccountRead, Scope: ScopeOwn}}}},
		"duplicate": {{Name: "x", Grants: []Grant{
			{Key: KeySessionRead, Scope: ScopeOwn},
			{Key: KeySessionRead, Scope: ScopeOwn},
		}}},
		"duplicate name": {
			{Name: "x", Grants: []Grant{{Key: KeySessionRead, Scope: ScopeOwn}}},
			{Name: "X", Grants: []Grant{{Key: KeySessionRead, Scope: ScopeOwn}}},
		},
	}
	for name, groups := range cases {
		if err := selfCheckBuiltinGroups(groups); err == nil {
			t.Fatalf("%s: bad catalog passed", name)
		}
	}
}

func TestCheckCoverageFloorRejectsEmptyCatalog(t *testing.T) {
	report := CheckCoverageFloor(nil, 10)
	if report.OK() {
		t.Fatal("empty catalog passed the floor gate")
	}
	if len(report.Issues) == 0 || report.Issues[0].Reason != CoverageTooFewEndpoints {
		t.Fatalf("issues = %+v, want too_few_endpoints first", report.Issues)
	}
}

func TestCheckCoverageFloorAcceptsLargeCatalog(t *testing.T) {
	endpoints := make([]Endpoint, 0, MinHTTPEndpoints)
	for index := 0; index < MinHTTPEndpoints; index++ {
		endpoints = append(endpoints, Endpoint{Kind: EndpointHTTP, Name: "GET /v1/x", RequiredKey: KeySessionRead})
	}
	if report := CheckCoverageFloor(endpoints, 0); !report.OK() {
		t.Fatalf("catalog at the floor failed: %v", report.Err())
	}
	if report := CheckCoverageFloor(endpoints[:MinHTTPEndpoints-1], 0); report.OK() {
		t.Fatal("catalog below the floor passed")
	}
}

// TestSessionFreezeIsOwnerBoundAndNotImplied pins the freeze key's shape and
// the preset behaviour the change requires: session.write never implies
// session.freeze, and a tenant-scoped grant without the owner relation cannot
// freeze. The route handler enforces the relation; this pins the catalog facts
// (risk high, owner relation, resource scopes) that make it enforceable.
func TestSessionFreezeIsOwnerBoundAndNotImplied(t *testing.T) {
	spec, ok := Lookup(KeySessionFreeze)
	if !ok {
		t.Fatalf("%s missing from the catalog", KeySessionFreeze)
	}
	if spec.Risk != RiskHigh {
		t.Fatalf("session.freeze risk = %q, want high", spec.Risk)
	}
	if spec.Relation != RelationOwner {
		t.Fatalf("session.freeze relation = %q, want owner", spec.Relation)
	}
	if !spec.RequiresRelation() {
		t.Fatal("session.freeze must require a resource relation")
	}
	for _, scope := range []Scope{ScopeOwn, ScopeTeam, ScopeTenant, ScopeAll} {
		if !spec.AllowsScope(scope) {
			t.Fatalf("session.freeze does not allow scope %q", scope)
		}
	}

	// super-admin and tenant-admin hold every key (including session.freeze) at
	// all/tenant scope by construction; that is why the handler checks the owner
	// relation explicitly instead of inferring it from a successful decision.
	// The presets that WRITE sessions without being tenant administrators must
	// not thereby hold the freeze key: the lock stays a separate authority.
	//
	// The bot-operator preset writes and manages sessions; it must not thereby
	// hold the freeze key (the lock is a separate, owner-bound authority).
	preset, ok := LookupBuiltinGroup("bot-operator")
	if !ok {
		t.Fatal("bot-operator preset missing")
	}
	for _, grant := range preset.Grants {
		if grant.Key == KeySessionFreeze {
			t.Fatal("bot-operator implicitly carries session.freeze through its write grants")
		}
	}

	// The viewer preset is read-only and holds no freeze key either.
	viewer, ok := LookupBuiltinGroup("viewer")
	if !ok {
		t.Fatal("viewer preset missing")
	}
	for _, grant := range viewer.Grants {
		if grant.Key == KeySessionFreeze {
			t.Fatal("viewer preset carries session.freeze")
		}
	}

	// A session.write decision can never be read as a freeze decision: the keys
	// are distinct strings and distinct catalog entries.
	if KeySessionWrite == KeySessionFreeze {
		t.Fatal("session.write and session.freeze are the same key")
	}
	if writeSpec, _ := Lookup(KeySessionWrite); writeSpec.Relation != RelationEditor {
		t.Fatalf("session.write relation = %q, want editor", writeSpec.Relation)
	}
}
