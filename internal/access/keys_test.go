package access

import (
	"errors"
	"sort"
	"strings"
	"testing"
)

func TestRegistrySelfCheck(t *testing.T) {
	if err := SelfCheck(); err != nil {
		t.Fatalf("SelfCheck: %v", err)
	}
}

func TestRegistryEntriesAreWellFormed(t *testing.T) {
	specs := All()
	if len(specs) == 0 {
		t.Fatal("registry is empty")
	}
	seen := make(map[string]bool, len(specs))
	for _, spec := range specs {
		if seen[spec.Key] {
			t.Fatalf("duplicate key %q", spec.Key)
		}
		seen[spec.Key] = true
		if !permissionKeyPattern.MatchString(spec.Key) {
			t.Fatalf("key %q does not match the permission-key grammar", spec.Key)
		}
		if spec.Domain != strings.SplitN(spec.Key, ".", 2)[0] {
			t.Fatalf("key %q has domain %q", spec.Key, spec.Domain)
		}
		if strings.TrimSpace(spec.DisplayName) == "" {
			t.Fatalf("key %q has no display name", spec.Key)
		}
		if !ValidRisk(spec.Risk) {
			t.Fatalf("key %q has unknown risk %q", spec.Key, spec.Risk)
		}
		if spec.Relation != RelationNone && !ValidRelation(spec.Relation) {
			t.Fatalf("key %q has unknown relation %q", spec.Key, spec.Relation)
		}
		if len(spec.AllowedScopes) == 0 {
			t.Fatalf("key %q has no allowed scopes", spec.Key)
		}
		for _, scope := range spec.AllowedScopes {
			if !ValidScope(scope) {
				t.Fatalf("key %q allows unknown scope %q", spec.Key, scope)
			}
		}
		if spec.Relation == RelationNone && (spec.AllowsScope(ScopeOwn) || spec.AllowsScope(ScopeTeam)) {
			t.Fatalf("tenant-level key %q allows own/team scope", spec.Key)
		}
	}
}

// TestRegistryCoversAcceptanceSurface is the completeness check for A3: every
// functional area acceptance.md exercises has a key, and the catalog has no
// unreviewed extra. Add to both lists together when the surface grows.
func TestRegistryCoversAcceptanceSurface(t *testing.T) {
	required := []string{
		KeySessionRead, KeySessionWrite, KeySessionDelete, KeySessionShare,
		KeyRoleRead, KeyRoleManage, KeyProfileRead, KeyProfileManage,
		KeyBotRead, KeyBotCreate, KeyBotManage, KeyBotBind, KeyBotInvoke,
		KeyTeamBotRead, KeyTeamBotManage,
		KeyTriggerRead, KeyTriggerManage,
		KeyPluginRead, KeyPluginInvoke, KeyPluginLifecycleInstall, KeyPluginLifecycleEnable,
		KeyPluginLifecycleDisable, KeyPluginLifecycleUninstall,
		KeyModelRead, KeyModelConfigure, KeyModelInvoke,
		KeyCUConfigure,
		KeySecretReadMetadata, KeySecretReadValue, KeySecretWrite,
		KeyAccountRead, KeyAccountManage, KeyAccountCredentialReset, KeyAccountPermissionGrant,
		KeyPermissionRead, KeyPermissionManage,
		KeyAuditRead,
		KeyBoardRead, KeyBoardWrite, KeyBoardManage,
		KeyAppRead, KeyFileRead, KeyFileWrite, KeyFileFetch, KeyMediaRead, KeyMediaInvoke,
		KeyMCPRead, KeyMCPUse, KeySkillRead, KeySkillManage,
		KeyNotificationRead, KeyNotificationWrite,
		KeyShellExec, KeyShellExecPolicy, KeyTaskRead, KeyTaskWrite, KeyApprovalRead, KeyApprovalWrite, KeyDecisionAsk,
		KeyVisionGround,
		KeyBrowserUse,
		KeyUpdateRead, KeyUpdateManage,
		KeySourceRead, KeySourceManage, KeyBidRead, KeyBidManage,
		KeyReportRead, KeyReportSignoff, KeyReportPublish, KeyReportHandoff,
		KeySandboxRead, KeySandboxManage, KeySandboxRun,
		KeyDeviceRead, KeyDeviceManage,
		KeySessionPin, KeyProjectRead, KeyProjectManage,
		KeySessionFreeze,
	}
	for _, key := range required {
		if err := ValidateKey(key); err != nil {
			t.Fatalf("acceptance surface key missing: %v", err)
		}
	}
	all := Keys()
	if len(required) != len(all) {
		t.Fatalf("acceptance surface lists %d keys, registry has %d; keep the catalog and the list in sync", len(required), len(all))
	}
	requiredSet := make(map[string]bool, len(required))
	for _, key := range required {
		requiredSet[key] = true
	}
	for _, key := range all {
		if !requiredSet[key] {
			t.Fatalf("registry key %q is not in the acceptance surface list", key)
		}
	}
}

// TestRegistryCatalogSize pins the reviewed size of the catalogue. It is the
// number the web display catalogue and the TUI "全部能力（N 项）" assertion carry
// (61 before change keel-lens-domain-keys, 66 after it, 69 after keel-sandbox,
// 72 after keel-work-ia's project/pin keys, 74 after its device keys,
// 75 after keel-session-freeze, 76 after keel-fetch-url's file.fetch,
// 77 after keel-cu-ownerbot-team's cu.configure, 78 after its vision.ground,
// 79 after keel-model-browser-tool's browser.use,
// 80 after keel-bash-host-exec's shell.exec.policy):
// a key added or removed
// without the display catalogue moving is caught here with the exact number,
// not only by the two-list comparison above.
func TestRegistryCatalogSize(t *testing.T) {
	const wantCatalogSize = 80
	if got := len(Keys()); got != wantCatalogSize {
		t.Fatalf("registry has %d keys, want %d; update internal/access/keys.go, web/src/data/permission-catalog.ts and the TUI catalogue assertion together", got, wantCatalogSize)
	}
}

func TestLookupReturnsCopies(t *testing.T) {
	spec, ok := Lookup(KeySessionRead)
	if !ok {
		t.Fatal("Lookup(session.read) failed")
	}
	if spec.Key != KeySessionRead || spec.Domain != "session" {
		t.Fatalf("Lookup(session.read) = %+v", spec)
	}
	spec.AllowedScopes[0] = ScopeAll
	again, _ := Lookup(KeySessionRead)
	if again.AllowedScopes[0] != ScopeOwn {
		t.Fatal("Lookup exposed the registry's scope slice")
	}
	if _, ok := Lookup("session.fly"); ok {
		t.Fatal("Lookup accepted an unknown key")
	}
}

func TestAllIsSortedAndCopied(t *testing.T) {
	specs := All()
	if !sort.SliceIsSorted(specs, func(i, j int) bool {
		if specs[i].Domain != specs[j].Domain {
			return specs[i].Domain < specs[j].Domain
		}
		return specs[i].Key < specs[j].Key
	}) {
		t.Fatal("All() is not sorted by domain then key")
	}
	original := specs[0].DisplayName
	specs[0].DisplayName = "mutated"
	again, _ := Lookup(specs[0].Key)
	if again.DisplayName != original {
		t.Fatal("All() exposed the registry's backing data")
	}
	keys := Keys()
	if len(keys) != len(specs) {
		t.Fatalf("Keys() has %d entries, All() has %d", len(keys), len(specs))
	}
}

func TestValidateKey(t *testing.T) {
	if err := ValidateKey(KeyBotInvoke); err != nil {
		t.Fatalf("ValidateKey(%q): %v", KeyBotInvoke, err)
	}
	for _, key := range []string{"", "session.fly", "SESSION.READ", "session read", "session"} {
		err := ValidateKey(key)
		if err == nil {
			t.Fatalf("ValidateKey(%q) succeeded, want an error", key)
		}
		if !errors.Is(err, ErrUnknownKey) {
			t.Fatalf("ValidateKey(%q) error = %v, want ErrUnknownKey", key, err)
		}
	}
}

func validSpec() KeySpec {
	return KeySpec{
		Key:           "session.read",
		Domain:        "session",
		DisplayName:   "Read sessions",
		Risk:          RiskNormal,
		Relation:      RelationViewer,
		AllowedScopes: []Scope{ScopeOwn, ScopeTeam, ScopeTenant, ScopeAll},
	}
}

func TestSelfCheckRejectsBadCatalogs(t *testing.T) {
	cases := []struct {
		name  string
		specs []KeySpec
	}{
		{name: "empty", specs: nil},
		{name: "empty key", specs: []KeySpec{func() KeySpec { s := validSpec(); s.Key = ""; return s }()}},
		{name: "illegal key", specs: []KeySpec{func() KeySpec { s := validSpec(); s.Key = "Session.Read"; return s }()}},
		{name: "single segment", specs: []KeySpec{func() KeySpec { s := validSpec(); s.Key = "session"; s.Domain = "session"; return s }()}},
		{name: "empty domain", specs: []KeySpec{func() KeySpec { s := validSpec(); s.Domain = ""; return s }()}},
		{name: "domain mismatch", specs: []KeySpec{func() KeySpec { s := validSpec(); s.Domain = "bot"; return s }()}},
		{name: "empty display name", specs: []KeySpec{func() KeySpec { s := validSpec(); s.DisplayName = "  "; return s }()}},
		{name: "unknown risk", specs: []KeySpec{func() KeySpec { s := validSpec(); s.Risk = "medium"; return s }()}},
		{name: "unknown relation", specs: []KeySpec{func() KeySpec { s := validSpec(); s.Relation = "admin"; return s }()}},
		{name: "empty scopes", specs: []KeySpec{func() KeySpec { s := validSpec(); s.AllowedScopes = nil; return s }()}},
		{name: "unknown scope", specs: []KeySpec{func() KeySpec { s := validSpec(); s.AllowedScopes = []Scope{ScopeOwn, "world"}; return s }()}},
		{name: "duplicate scope", specs: []KeySpec{func() KeySpec { s := validSpec(); s.AllowedScopes = []Scope{ScopeOwn, ScopeOwn}; return s }()}},
		{name: "tenant key with own scope", specs: []KeySpec{func() KeySpec {
			s := validSpec()
			s.Key, s.Domain, s.Relation = "account.read", "account", RelationNone
			s.AllowedScopes = []Scope{ScopeOwn, ScopeTenant}
			return s
		}()}},
		{name: "duplicate key", specs: []KeySpec{validSpec(), validSpec()}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if err := selfCheckCatalog(testCase.specs); err == nil {
				t.Fatal("selfCheckCatalog succeeded, want an error")
			}
		})
	}
}

// TestCatalogStartsWithReviewedRiskLevels is a small pin against accidental
// downgrades of the most sensitive keys.
func TestCatalogStartsWithReviewedRiskLevels(t *testing.T) {
	critical := []string{
		KeyBotInvoke,
		KeyPluginLifecycleInstall,
		KeyPluginLifecycleEnable,
		KeyPluginLifecycleDisable,
		KeyPluginLifecycleUninstall,
		KeySecretReadValue,
		KeyAccountCredentialReset,
		KeyAccountPermissionGrant,
		KeyReportPublish,
	}
	for _, key := range critical {
		spec, ok := Lookup(key)
		if !ok {
			t.Fatalf("critical key %q missing", key)
		}
		if spec.Risk != RiskCritical {
			t.Fatalf("key %q risk = %q, want critical", key, spec.Risk)
		}
	}
	// Change keel-lens-domain-keys: the source and report handoff writes expose
	// or destroy access to a consuming product's data, so they stay high risk;
	// bid.manage is a normal-risk product write (the Owner chose a single manage
	// key for bid and reserved friction for source/handoff).
	high := []string{KeySourceManage, KeyReportHandoff}
	for _, key := range high {
		spec, ok := Lookup(key)
		if !ok {
			t.Fatalf("high-risk key %q missing", key)
		}
		if spec.Risk != RiskHigh {
			t.Fatalf("key %q risk = %q, want high", key, spec.Risk)
		}
	}
}

// TestReportKeysAreTenantLevelProductActions pins the report keys (changes
// keel-report-signoff-publish-permissions, keel-report-read-key and
// keel-lens-domain-keys): read, sign-off, publication and handoff are actions
// on a report owned by the consuming product, so Keel declares no resource
// relation for them. They must be a closed tenant-scope grant set; read is the
// normal-risk visibility action, handoff is the second high-risk act next to
// sign-off, and the outward act stays the most dangerous half.
func TestReportKeysAreTenantLevelProductActions(t *testing.T) {
	cases := []struct {
		key         string
		displayName string
		risk        Risk
	}{
		{KeyReportRead, "Read reports", RiskNormal},
		{KeyReportSignoff, "Sign off reports", RiskHigh},
		{KeyReportPublish, "Publish reports", RiskCritical},
		{KeyReportHandoff, "Hand off reports", RiskHigh},
	}
	for _, testCase := range cases {
		spec, ok := Lookup(testCase.key)
		if !ok {
			t.Fatalf("report key %q is missing from the registry", testCase.key)
		}
		if spec.Domain != "report" {
			t.Fatalf("key %q domain = %q, want report", spec.Key, spec.Domain)
		}
		if spec.DisplayName != testCase.displayName {
			t.Fatalf("key %q display name = %q, want %q", spec.Key, spec.DisplayName, testCase.displayName)
		}
		if spec.Risk != testCase.risk {
			t.Fatalf("key %q risk = %q, want %q", spec.Key, spec.Risk, testCase.risk)
		}
		if spec.RequiresRelation() {
			t.Fatalf("key %q declares relation %q; it is a product action, not a Keel resource", spec.Key, spec.Relation)
		}
		if !spec.AllowsScope(ScopeTenant) || !spec.AllowsScope(ScopeAll) {
			t.Fatalf("key %q scopes = %v, want tenant and all", spec.Key, spec.AllowedScopes)
		}
		for _, scope := range []Scope{ScopeOwn, ScopeTeam} {
			if spec.AllowsScope(scope) {
				t.Fatalf("key %q allows scope %q; a tenant-level key cannot be granted per resource", spec.Key, scope)
			}
		}
	}
}

// TestLensDomainKeysAreTenantLevelProductActions pins the five Lens domain keys
// (change keel-lens-domain-keys): a data source, a bid project and a report
// handoff are actions on data owned by the consuming product, so Keel declares
// no resource relation for them. Each must be a closed tenant-scope grant set
// with the risk level the Owner reviewed; source.manage and report.handoff stay
// high because they hand over or revoke access to another product's data.
func TestLensDomainKeysAreTenantLevelProductActions(t *testing.T) {
	cases := []struct {
		key         string
		displayName string
		risk        Risk
	}{
		{KeySourceRead, "Read data sources", RiskNormal},
		{KeySourceManage, "Manage data sources", RiskHigh},
		{KeyBidRead, "Read bid projects", RiskNormal},
		{KeyBidManage, "Manage bid projects", RiskNormal},
		{KeyReportHandoff, "Hand off reports", RiskHigh},
	}
	for _, testCase := range cases {
		spec, ok := Lookup(testCase.key)
		if !ok {
			t.Fatalf("Lens domain key %q is missing from the registry", testCase.key)
		}
		wantDomain, _, _ := strings.Cut(testCase.key, ".")
		if spec.Domain != wantDomain {
			t.Fatalf("key %q domain = %q, want %q", spec.Key, spec.Domain, wantDomain)
		}
		if spec.DisplayName != testCase.displayName {
			t.Fatalf("key %q display name = %q, want %q", spec.Key, spec.DisplayName, testCase.displayName)
		}
		if spec.Risk != testCase.risk {
			t.Fatalf("key %q risk = %q, want %q", spec.Key, spec.Risk, testCase.risk)
		}
		if spec.RequiresRelation() {
			t.Fatalf("key %q declares relation %q; it is a product action, not a Keel resource", spec.Key, spec.Relation)
		}
		if !spec.AllowsScope(ScopeTenant) || !spec.AllowsScope(ScopeAll) {
			t.Fatalf("key %q scopes = %v, want tenant and all", spec.Key, spec.AllowedScopes)
		}
		for _, scope := range []Scope{ScopeOwn, ScopeTeam} {
			if spec.AllowsScope(scope) {
				t.Fatalf("key %q allows scope %q; a tenant-level key cannot be granted per resource", spec.Key, scope)
			}
		}
	}
}
