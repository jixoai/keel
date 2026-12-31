package builtinskills_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accessgate"
	"github.com/jixoai/keel/internal/builtinskills"
	"github.com/jixoai/keel/internal/harnessapi"
	"github.com/jixoai/keel/internal/httpapi"
	"github.com/jixoai/keel/internal/toolsurface"
)

// This file is the anti-drift gate for the built-in manuals: every route,
// permission key, and tool action an OwnerBot is told to use must exist in the
// code. The reference tables are built from the real registries (harnessapi,
// httpapi, accessgate, access) and, for board routes, from the board surface
// the integration mounts.
//
// The gate intentionally fails on any unknown token instead of maintaining a
// separate hand-copied catalog: adding or renaming a route/key/action without
// updating the manuals is a test failure, and a manual edit that invents a
// route/key/action is caught the same way.

var methodWord = `(?:GET|POST|PUT|PATCH|DELETE|HEAD)`
var routeRefPattern = regexp.MustCompile(`(?:(` + methodWord + `(?:/` + methodWord + `)*)\s+)?(/v1(?:/[A-Za-z0-9_{}.\-/:<>?*]*)?)`)

func manualBodies(t *testing.T) map[string]string {
	t.Helper()
	bundles, err := builtinskills.Bundles()
	if err != nil {
		t.Fatalf("Bundles: %v", err)
	}
	out := make(map[string]string, len(bundles))
	for _, bundle := range bundles {
		out[bundle.Skill.Name] = bundle.Skill.Body
	}
	return out
}

func registeredRoutes(t *testing.T) map[string]map[string]bool {
	t.Helper()
	product := harnessapi.New(harnessapi.Config{})
	edge := httpapi.New(httpapi.Config{Product: product})
	patterns := append([]string{}, edge.Routes()...)
	patterns = append(patterns, product.Routes()...)
	patterns = append(patterns, accessgate.AuthRoutes()...)
	out := map[string]map[string]bool{}
	for _, pattern := range patterns {
		method, path := splitRoutePattern(pattern)
		if path == "/v1/" || path == "/v1" {
			continue
		}
		if out[path] == nil {
			out[path] = map[string]bool{}
		}
		out[path][method] = true
	}
	return out
}

func splitRoutePattern(pattern string) (string, string) {
	pattern = strings.TrimSpace(pattern)
	if strings.HasPrefix(pattern, "/") {
		return "", pattern
	}
	method, path, ok := strings.Cut(pattern, " ")
	if !ok {
		return "", pattern
	}
	return strings.ToUpper(method), strings.TrimSpace(path)
}

// boardRoutes is the board surface mounted at /v1/board by cmd/keel
// (boardintegration handler + keel-board v0.3 server routes). The board has its
// own route matcher and no route table is exported from the dependency, so the
// gate pins the endpoints the built-in manual names.
var boardRoutes = map[string][]string{
	"/v1/board":                        {"GET"},
	"/v1/board/channels":               {"GET", "POST"},
	"/v1/board/channels/manage":        {"GET", "POST"},
	"/v1/board/channels/manage/owners": {"POST"},
	"/v1/board/messages":               {"GET", "POST"},
	"/v1/board/messages/{id}":          {"GET"},
	"/v1/board/threads":                {"GET"},
	"/v1/board/tasks":                  {"GET", "POST"},
	"/v1/board/events":                 {"GET"},
	"/v1/board/me":                     {"GET"},
	"/v1/board/sync/status":            {"GET"},
	"/v1/board/sync/enabled":           {"POST"},
	"/v1/board/sync/entries":           {"GET", "POST"},
	"/v1/board/sync/entries/{key}":     {"PATCH", "GET"},
	"/v1/board/sync/credentials":       {"GET"},
	"/v1/board/sync/threads":           {"GET", "POST"},
	"/v1/board/sources/{key}/read":     {"GET"},
	"/v1/board/sources/{key}/join":     {"POST"},
}

func boardMethodExists(method, path string) bool {
	path = strings.TrimSuffix(path, "/")
	if path == "/v1/board" || path == "/v1/board/*" {
		return true
	}
	for pattern, methods := range boardRoutes {
		if !routePathMatches(pattern, path) {
			continue
		}
		if method == "" {
			return true
		}
		for _, available := range methods {
			if available == method {
				return true
			}
		}
	}
	return false
}

func boardRouteExists(path string) bool {
	path = strings.TrimSuffix(path, "/")
	if path == "/v1/board" || path == "/v1/board/*" {
		return true
	}
	if strings.HasSuffix(path, "*") {
		prefix := strings.TrimSuffix(path, "*")
		for pattern := range boardRoutes {
			if strings.HasPrefix(pattern, prefix) {
				return true
			}
		}
		return false
	}
	for pattern := range boardRoutes {
		if routePathMatches(pattern, path) {
			return true
		}
	}
	return false
}

func routePathMatches(pattern, candidate string) bool {
	pattern = strings.TrimSuffix(strings.TrimSpace(pattern), "/")
	candidate = strings.TrimSuffix(strings.TrimSpace(candidate), "/")
	if candidate == "" {
		return false
	}
	// A wildcard path in the manual (`/v1/settings/skills*`, `/v1/sessions*`)
	// names a prefix family, not one literal route.
	if strings.HasSuffix(candidate, "*") {
		prefix := strings.TrimSuffix(candidate, "*")
		if strings.HasSuffix(prefix, "/") {
			return strings.HasPrefix(pattern+"/", prefix) || strings.HasPrefix(pattern, prefix)
		}
		return strings.HasPrefix(pattern, prefix) || pattern == prefix
	}
	if strings.Contains(candidate, "...") {
		return strings.HasPrefix(pattern, strings.TrimSuffix(candidate, "..."))
	}
	patternSegs := strings.Split(strings.TrimPrefix(pattern, "/"), "/")
	candidateSegs := strings.Split(strings.TrimPrefix(candidate, "/"), "/")
	for index, want := range candidateSegs {
		if index >= len(patternSegs) {
			return false
		}
		have := patternSegs[index]
		switch {
		case strings.HasPrefix(have, "{") && strings.HasSuffix(have, "}"):
			if strings.HasSuffix(have, "...}") {
				return true
			}
			if want == "" {
				return false
			}
		case strings.HasPrefix(want, "{") && strings.HasSuffix(want, "}"):
			if have == "" {
				return false
			}
		case strings.HasPrefix(want, "<") && strings.HasSuffix(want, ">"):
			if have == "" {
				return false
			}
		case want == "*":
			return true
		default:
			if want != have {
				return false
			}
		}
	}
	return len(patternSegs) == len(candidateSegs)
}

func TestManualRoutesExistInRegisteredTables(t *testing.T) {
	routes := registeredRoutes(t)
	bodies := manualBodies(t)
	checked := 0
	for name, body := range bodies {
		for _, match := range routeRefPattern.FindAllStringSubmatch(body, -1) {
			methodList, rawPath := match[1], match[2]
			path := strings.TrimRight(rawPath, ".,;:")
			if query := strings.IndexByte(path, '?'); query >= 0 {
				path = path[:query]
			}
			if path == "/v1" || path == "/v1/" {
				continue
			}
			if strings.HasPrefix(path, "/v1/board") {
				if strings.Contains(path, "*") || strings.Contains(path, "...") {
					if !boardRouteExists(path) {
						t.Errorf("%s references unknown board route family %q", name, path)
					}
					continue
				}
				if !boardRouteExists(path) {
					t.Errorf("%s references unknown board route %q", name, path)
				}
				if methodList != "" {
					for _, method := range strings.Split(methodList, "/") {
						method = strings.ToUpper(strings.TrimSpace(method))
						if !boardMethodExists(method, path) {
							t.Errorf("%s references board route %s %q: method not in board table", name, method, path)
						}
					}
				}
				continue
			}
			checked++
			matchedAny := false
			matchedMethods := map[string]bool{}
			for pattern, methods := range routes {
				if !routePathMatches(pattern, path) {
					continue
				}
				matchedAny = true
				if methodList == "" {
					for method := range methods {
						matchedMethods[method] = true
					}
					continue
				}
				for _, method := range strings.Split(methodList, "/") {
					method = strings.ToUpper(strings.TrimSpace(method))
					if methods[method] || methods[""] {
						matchedMethods[method] = true
					}
				}
			}
			if !matchedAny {
				t.Errorf("%s references unknown route %q", name, path)
				continue
			}
			if methodList != "" {
				for _, method := range strings.Split(methodList, "/") {
					method = strings.ToUpper(strings.TrimSpace(method))
					if !matchedMethods[method] {
						t.Errorf("%s references %s %q but no registered route declares that method", name, method, path)
					}
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("route gate checked no routes; the manual extractor is broken")
	}
}

var allowedNonPermissionDotted = map[string]bool{
	// Configuration / document terms and event names, not permission keys.
	"access.env":         true,
	"access.ref":         true,
	"access.type":        true,
	"api.headers":        true,
	"api.type":           true,
	"api.wire":           true,
	"board.sync.enabled": true,
	"domain.action":      true,
	"keel.board.db":      true,
	"keel.bot":           true,
	"keel.shell":         true,
	"keel.skills":        true,
	"keel.superagent.db": true,
	"models.csv":         true,
	"policy.denied":      true,
	"provider.type":      true,
	"server.tenant":      true,
	"shell.host_exec":    true,
	// Non-key shorthand / filenames / placeholder hosts that appear in manuals.
	"plugin.lifecycle":    true,
	"keys.go":             true,
	"modules.board":       true,
	"keel.db":             true,
	"keel.toml":           true,
	"keel.local.toml":     true,
	"config.toml":         true,
	"secret.key":          true,
	"registry.json":       true,
	"document.json":       true,
	"gateway.example.com": true,
	"session.access_mode": true,
	"gw.example":          true,
	"host.example":        true,
}

var backtickPattern = regexp.MustCompile("`([^`]*)`")

func TestManualPermissionKeysAreReal(t *testing.T) {
	keys := make(map[string]bool, len(access.Keys()))
	for _, key := range access.Keys() {
		keys[key] = true
	}
	if len(keys) == 0 {
		t.Fatal("access registry returned no keys")
	}
	bodies := manualBodies(t)
	// Backticked dotted tokens are the manual's explicit vocabulary references
	// (permission keys, config field paths, event names). Split each span on
	// list/punctuation delimiters and check whole candidates so field paths like
	// api.baseUrl (mixed case) and version strings (v4.1) are not misread as
	// partial keys.
	seenKeys := map[string]bool{}
	checked := 0
	candidate := regexp.MustCompile(`^[a-z][a-z0-9_]*(?:\.[a-z][a-z0-9_]*)+$`)
	splitter := regexp.MustCompile("[\\s/,;:()|]+")
	for name, body := range bodies {
		for _, span := range backtickPattern.FindAllStringSubmatch(body, -1) {
			for _, rawToken := range splitter.Split(span[1], -1) {
				token := strings.Trim(rawToken, ".,")
				if !candidate.MatchString(token) {
					continue
				}
				checked++
				if keys[token] {
					seenKeys[token] = true
					continue
				}
				if allowedNonPermissionDotted[token] {
					continue
				}
				t.Errorf("%s backticked dotted token %q is not a permission key or documented config/event term", name, token)
			}
		}
	}
	if checked == 0 {
		t.Fatal("permission gate checked no dotted tokens; the manual extractor is broken")
	}
	if len(seenKeys) < 20 {
		t.Fatalf("manuals mention only %d real permission keys; expected broad coverage", len(seenKeys))
	}
	for _, key := range []string{
		access.KeySkillRead, access.KeySkillManage, access.KeyBotManage,
		access.KeyAccountPermissionGrant, access.KeyModelRead, access.KeyModelConfigure,
		access.KeyShellExecPolicy, access.KeySessionRead,
	} {
		if !seenKeys[key] {
			t.Errorf("built-in manuals never mention required key %q", key)
		}
	}
}

var jsonActionPattern = regexp.MustCompile(`"action"\s*:\s*"([a-z_]+)"`)

func TestManualToolActionExamplesMatchClosedSets(t *testing.T) {
	allowed := map[string]bool{}
	for _, action := range []string{
		"ls", "view", "manage", "sources", // skills
		"create", "update", "attach", "detach", "close", "list", "show", "note", // tasks
		"confirm", "prompt", "choice", // approve
		"run", "jobs", "checkpoint", "decide", // bash / sandbox
		"list", "describe", "call", // mcp
		"spawn", "fork", "resume", "cancel", "list", "status", // agent
		"catalog", "scaffold", "read", "write", "validate", "install", "list", "remove", // creation
		"push", "list", "ack", // notify
		"create", "update", "delete", "run", "decide", // sandbox
	} {
		allowed[action] = true
	}
	for _, action := range toolsurface.OwnerActions() {
		allowed[action] = true
	}
	bodies := manualBodies(t)
	count := 0
	for name, body := range bodies {
		for _, match := range jsonActionPattern.FindAllStringSubmatch(body, -1) {
			count++
			action := match[1]
			if !allowed[action] {
				t.Errorf("%s has a JSON tool example with unknown action %q", name, action)
			}
		}
	}
	if count == 0 {
		t.Fatal("no JSON action examples found in manuals")
	}
}

func TestManualOwnerActionExamplesUseOnlyClosedOwnerSet(t *testing.T) {
	ownerSet := map[string]bool{}
	for _, action := range toolsurface.OwnerActions() {
		ownerSet[action] = true
	}
	// Extract JSON blocks with an action and a nearby owner-indicative field
	// (botId/name/roster/permissions/held); the owner tool name itself is not
	// in the JSON envelope, so the fields identify it.
	block := regexp.MustCompile(`(?s)\{[^{}]*"action"\s*:\s*"([a-z_]+)"[^{}]*\}`)
	bodies := manualBodies(t)
	count := 0
	for name, body := range bodies {
		for _, match := range block.FindAllStringSubmatch(body, -1) {
			fragment, action := match[0], match[1]
			if !strings.Contains(fragment, "botId") && !strings.Contains(fragment, "roster") &&
				!strings.Contains(fragment, "permissions") && !strings.Contains(fragment, "held") &&
				!strings.Contains(fragment, "teamBotId") {
				continue
			}
			if !ownerSet[action] {
				t.Errorf("%s owner example uses action %q outside the closed owner set", name, action)
			}
			count++
		}
	}
	if count == 0 {
		t.Fatal("no owner tool examples found in manuals")
	}
}
