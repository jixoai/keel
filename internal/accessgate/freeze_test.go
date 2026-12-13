package accessgate

// Coverage gates for change keel-session-freeze. Two independent checks must
// hold, and each has a negative control that fails without its fix:
//
//  1. every mutating route that can address a session is classified as
//     freeze-guarded, turn-appending, or session metadata (key-blind: a
//     bot.invoke / trigger.manage route is covered too);
//  2. the declarations are real routes (no stale allow-list).

import (
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/access"
)

func TestFreezeGuardCoverageDeclarations(t *testing.T) {
	if err := checkFreezeGuardRules(rules); err != nil {
		t.Fatal(err)
	}
	// Every declaration must be a real matrix route whose rule is marked, so a
	// rename cannot silently drop a covered route.
	for route := range freezeGuardedRoutes {
		found := false
		for _, rule := range rules {
			if rule.Method+" "+rule.Pattern != route {
				continue
			}
			found = true
			if !rule.FreezeGuarded {
				t.Fatalf("%s is declared but its matrix rule is not marked", route)
			}
		}
		if !found {
			t.Fatalf("freeze-guard declaration %s has no matrix rule", route)
		}
	}
	for route := range turnAppendingRoutes {
		found := false
		for _, rule := range rules {
			if rule.Method+" "+rule.Pattern != route {
				continue
			}
			found = true
			if !rule.AppendsTurn {
				t.Fatalf("%s is declared turn-appending but its rule is not marked", route)
			}
		}
		if !found {
			t.Fatalf("turn-append declaration %s has no matrix rule", route)
		}
	}
}

// TestTurnAppendingRoutesAreTheFutureHole pins the three routes that used to
// escape the key-name check. They must be classified even though none carries
// session.write, and the classification must be turn-appending (the refusal
// lives in TurnStarter.StartTurn, not in a per-route freeze call).
func TestTurnAppendingRoutesAreTheFutureHole(t *testing.T) {
	for _, route := range []string{
		"POST /v1/bots/{id}/invoke",
		"POST /v1/team-bots/{id}/start",
		"POST /v1/triggers/{id}/fire",
	} {
		rule, found := ruleByRoute(route)
		if !found {
			t.Fatalf("%s is not a matrix route", route)
		}
		if !rule.AppendsTurn {
			t.Fatalf("%s is not declared turn-appending", route)
		}
		if rule.FreezeGuarded {
			t.Fatalf("%s is declared freeze-guarded; its refusal is in TurnStarter", route)
		}
	}
}

// Negative control 1: a NEW session-bearing route with a NON-session key must
// fail the gate. This is the exact blind spot the first version had.
func TestFreezeGateRejectsUnclassifiedBodySessionRoute(t *testing.T) {
	synthetic := append([]Rule(nil), rules...)
	synthetic = append(synthetic, Rule{
		Method: "POST", Pattern: "/v1/bots/{id}/send",
		Mode: ModeResourceKey, Key: access.KeyBotInvoke,
		ResourceType: "bot", ResourceParam: "path:id",
	})
	sessionBodyRoutes["POST /v1/bots/{id}/send"] = true
	defer delete(sessionBodyRoutes, "POST /v1/bots/{id}/send")

	err := checkFreezeGuardRules(synthetic)
	if err == nil || !strings.Contains(err.Error(), "POST /v1/bots/{id}/send") {
		t.Fatalf("unclassified body-session route error = %v", err)
	}
}

// Negative control 2: a NEW session.write route without a declaration must fail
// (the original control), and the error must name the route.
func TestFreezeGateRejectsUndeclaredSessionWrite(t *testing.T) {
	synthetic := append([]Rule(nil), rules...)
	synthetic = append(synthetic, Rule{
		Method: "POST", Pattern: "/v1/sessions/{id}/new-content-write",
		Mode: ModeResourceKey, Key: access.KeySessionWrite,
		ResourceType: "session", ResourceParam: "path:id",
	})
	err := checkFreezeGuardRules(synthetic)
	if err == nil || !strings.Contains(err.Error(), "/v1/sessions/{id}/new-content-write") {
		t.Fatalf("undeclared write route error = %v", err)
	}
}

// Negative control 3: removing a turn-append declaration re-opens the hole and
// the gate must fail, naming the route.
func TestFreezeGateRejectsMissingTurnAppendDeclaration(t *testing.T) {
	// `rules` carries the init-time marks, so the hole is modelled the way the
	// real drift happens: the route exists WITHOUT the declaration (as if the
	// map entry were deleted before init ran).
	synthetic := append([]Rule(nil), rules...)
	for i := range synthetic {
		if synthetic[i].Method+" "+synthetic[i].Pattern == "POST /v1/bots/{id}/invoke" {
			synthetic[i].AppendsTurn = false
		}
	}
	delete(turnAppendingRoutes, "POST /v1/bots/{id}/invoke")
	defer func() { turnAppendingRoutes["POST /v1/bots/{id}/invoke"] = true }()

	err := checkFreezeGuardRules(synthetic)
	if err == nil || !strings.Contains(err.Error(), "POST /v1/bots/{id}/invoke") {
		t.Fatalf("missing turn-append declaration error = %v", err)
	}
}

// Negative control 4: a stale declaration (a route that no longer exists) fails
// instead of silently covering nothing.
func TestFreezeGateRejectsStaleDeclarations(t *testing.T) {
	turnAppendingRoutes["POST /v1/bots/{id}/gone"] = true
	defer delete(turnAppendingRoutes, "POST /v1/bots/{id}/gone")

	err := checkFreezeGuardRules(rules)
	if err == nil || !strings.Contains(err.Error(), "POST /v1/bots/{id}/gone") {
		t.Fatalf("stale declaration error = %v", err)
	}
}

func ruleByRoute(route string) (Rule, bool) {
	for _, rule := range rules {
		if rule.Method+" "+rule.Pattern == route {
			return rule, true
		}
	}
	return Rule{}, false
}
