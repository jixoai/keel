package access

// Web display catalogue parity (change keel-bash-host-exec, #621; Slice S3,
// task 3.5). The server registry (internal/access/keys.go) is the authority:
// web/src/data/permission-catalog.ts is the display vocabulary copied from it.
// This test pins that every display entry exists in the registry with the same
// domain, risk class and allowed scopes, and that the localized label for
// shell.exec.policy is present in both locales (change keel-bash-host-exec's
// new key). The three pre-existing sandbox capability labels missing from the
// locale tables are tolerated (recorded baseline gap, unrelated to this key); a
// new missing label fails.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

type webCapabilityEntry struct {
	Key         string
	DisplayName string
	Risk        string
	Scopes      string
}

var webSpecPattern = regexp.MustCompile(`(?m)^\s*spec\("([^"]+)",\s*"([^"]+)",\s*"(normal|high|critical)"(?:,\s*(ALL_SCOPES|TENANT_SCOPES))?\)`)

func readWebRepoFile(t *testing.T, parts ...string) []byte {
	t.Helper()
	path := filepath.Join(append([]string{"..", ".."}, parts...)...)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return raw
}

func parseWebCapabilities(t *testing.T, source []byte) []webCapabilityEntry {
	t.Helper()
	matches := webSpecPattern.FindAllSubmatch(source, -1)
	entries := make([]webCapabilityEntry, 0, len(matches))
	for _, match := range matches {
		entry := webCapabilityEntry{Key: string(match[1]), DisplayName: string(match[2]), Risk: string(match[3])}
		if len(match) > 4 {
			entry.Scopes = string(match[4])
		}
		entries = append(entries, entry)
	}
	return entries
}

func TestPermissionCatalogWebParity(t *testing.T) {
	t.Parallel()
	entries := parseWebCapabilities(t, readWebRepoFile(t, "web", "src", "data", "permission-catalog.ts"))
	registry := All()
	if len(entries) != len(registry) {
		t.Fatalf("web catalogue has %d entries, registry has %d; update web/src/data/permission-catalog.ts with internal/access/keys.go", len(entries), len(registry))
	}

	webByKey := make(map[string]webCapabilityEntry, len(entries))
	for _, entry := range entries {
		if _, dup := webByKey[entry.Key]; dup {
			t.Fatalf("web catalogue repeats key %q", entry.Key)
		}
		webByKey[entry.Key] = entry
	}
	allScopes := []string{string(ScopeOwn), string(ScopeTeam), string(ScopeTenant), string(ScopeAll)}
	tenantScopes := []string{string(ScopeTenant), string(ScopeAll)}

	registryByKey := make(map[string]KeySpec, len(registry))
	for _, spec := range registry {
		registryByKey[spec.Key] = spec
		web, ok := webByKey[spec.Key]
		if !ok {
			t.Errorf("registry key %q is missing from web/src/data/permission-catalog.ts", spec.Key)
			continue
		}
		if web.Risk != string(spec.Risk) {
			t.Errorf("key %q web risk = %q, registry risk = %q", spec.Key, web.Risk, spec.Risk)
		}
		allScopesSorted := append([]string(nil), allScopes...)
		tenantScopesSorted := append([]string(nil), tenantScopes...)
		sort.Strings(allScopesSorted)
		sort.Strings(tenantScopesSorted)
		actualScopes := make([]string, len(spec.AllowedScopes))
		for index, scope := range spec.AllowedScopes {
			actualScopes[index] = string(scope)
		}
		sort.Strings(actualScopes)
		wantToken := ""
		switch strings.Join(actualScopes, ",") {
		case strings.Join(allScopesSorted, ","):
			wantToken = "ALL_SCOPES"
		case strings.Join(tenantScopesSorted, ","):
			wantToken = "TENANT_SCOPES"
		default:
			t.Errorf("key %q has an unexpected scope set in the registry: %v", spec.Key, spec.AllowedScopes)
			continue
		}
		// An omitted fourth argument in spec(...) means ALL_SCOPES (the default).
		if web.Scopes == "" {
			web.Scopes = "ALL_SCOPES"
		}
		if web.Scopes != wantToken {
			t.Errorf("key %q web scopes = %s, registry scopes = %v (want %s)", spec.Key, web.Scopes, spec.AllowedScopes, wantToken)
		}
		if !strings.HasPrefix(spec.Key, web.Key+".") && spec.Key != web.Key {
			t.Errorf("key %q domain mismatch in web catalogue", spec.Key)
		}
	}
	for key := range webByKey {
		if _, ok := Lookup(key); !ok {
			t.Errorf("web catalogue key %q is not in the registry", key)
		}
	}

	// Locale labels: the zh-CN display label must equal the catalogue's row
	// label wherever the locale carries the key; every key (except the recorded
	// pre-existing sandbox gap) must carry both locale entries.
	zh := readLocaleTable(t, "web", "locales", "zh-CN.json")
	en := readLocaleTable(t, "web", "locales", "en.json")
	toleratedMissing := map[string]bool{"sandbox.read": true, "sandbox.manage": true, "sandbox.run": true}
	for _, entry := range entries {
		localeKey := "identity.capability." + strings.ReplaceAll(entry.Key, ".", "_")
		zhLabel, hasZH := zh[localeKey]
		enLabel, hasEN := en[localeKey]
		if !hasZH || !hasEN {
			if !toleratedMissing[entry.Key] {
				t.Errorf("key %q has no locale label (%s): zh=%v en=%v", entry.Key, localeKey, hasZH, hasEN)
			}
			continue
		}
		if zhLabel != entry.DisplayName {
			t.Errorf("key %q zh-CN locale label %q != catalogue displayName %q", entry.Key, zhLabel, entry.DisplayName)
		}
		if strings.TrimSpace(enLabel) == "" {
			t.Errorf("key %q has an empty en locale label", entry.Key)
		}
	}
	// zh-CN and en tables carry the same key set (existing repository parity).
	zhKeys, enKeys := sortedMapKeys(zh), sortedMapKeys(en)
	if strings.Join(zhKeys, "\n") != strings.Join(enKeys, "\n") {
		t.Errorf("locale key sets differ: zh-CN=%d en=%d", len(zhKeys), len(enKeys))
	}

	// The change's specific key: display entry + zh-CN label + risk high +
	// tenant-level scopes, and the en label.
	policy, ok := webByKey[KeyShellExecPolicy]
	if !ok {
		t.Fatalf("%s missing from web catalogue", KeyShellExecPolicy)
	}
	if policy.DisplayName != "管理宿主命令策略" || policy.Risk != "high" || policy.Scopes != "TENANT_SCOPES" {
		t.Fatalf("%s web entry = %+v, want 管理宿主命令策略 / high / TENANT_SCOPES", KeyShellExecPolicy, policy)
	}
	if got := zh["identity.capability.shell_exec_policy"]; got != "管理宿主命令策略" {
		t.Fatalf("zh-CN %s label = %q, want 管理宿主命令策略", KeyShellExecPolicy, got)
	}
	if got := en["identity.capability.shell_exec_policy"]; got != "Manage host execution policies" {
		t.Fatalf("en %s label = %q, want Manage host execution policies", KeyShellExecPolicy, got)
	}
}

func readLocaleTable(t *testing.T, parts ...string) map[string]string {
	t.Helper()
	var table map[string]string
	if err := json.Unmarshal(readWebRepoFile(t, parts...), &table); err != nil {
		t.Fatalf("decode locale table %v: %v", parts, err)
	}
	return table
}

func sortedMapKeys(table map[string]string) []string {
	keys := make([]string, 0, len(table))
	for key := range table {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
