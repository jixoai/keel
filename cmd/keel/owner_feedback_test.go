package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/agenttool"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/toolsurface"
)

func decodeOwnerResult(t *testing.T, structured any) map[string]any {
	t.Helper()
	encoded, err := json.Marshal(structured)
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(encoded, &document); err != nil {
		t.Fatal(err)
	}
	return document
}

func decodeOwnerError(t *testing.T, structured any) map[string]any {
	t.Helper()
	document := decodeOwnerResult(t, structured)
	problem, ok := document["error"].(map[string]any)
	if !ok {
		t.Fatalf("structured content = %#v, want an error document", document)
	}
	return problem
}

func ownerString(t *testing.T, document map[string]any, key string) string {
	t.Helper()
	value, _ := document[key].(string)
	return value
}

func ownerStringList(t *testing.T, document map[string]any, key string) []string {
	t.Helper()
	raw, ok := document[key].([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

func ownerMap(t *testing.T, document map[string]any, key string) map[string]any {
	t.Helper()
	value, _ := document[key].(map[string]any)
	return value
}

func containsAll(haystack string, needles ...string) bool {
	for _, needle := range needles {
		if !strings.Contains(haystack, needle) {
			return false
		}
	}
	return true
}

// Issue #158 regression: create_bot on an existing botId must point at
// update_bot (and archive_bot), not leave the model concluding that
// modification is impossible.
func TestOwnerToolCreateBotExistingIDHintNamesUpdateBot(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackend(t)
	createBotForTest(t, backend, ctx,
		`{"name":"Researcher","botId":"researcher","tools":["read"],"permissions":["file.read"]}`)

	result, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"Researcher Again","botId":"researcher","tools":["read"],"permissions":["file.read"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("create_bot on an existing botId was accepted")
	}
	problem := decodeOwnerError(t, result.StructuredContent)
	if problem["code"] != toolsurface.CodeConflict {
		t.Fatalf("code = %v, want conflict", problem["code"])
	}
	hint := ownerString(t, problem, "hint")
	if !containsAll(hint, `"researcher" already exists`, "update_bot", "archive_bot",
		"create_bot", "list_permissions", strings.Join(toolsurface.OwnerActions(), ", ")) {
		t.Fatalf("conflict hint does not name the repair actions:\n%s", hint)
	}
	next := ownerMap(t, problem, "next_action")
	if next["tool"] != toolsurface.Owner || next["action"] != toolsurface.ActionUpdateBot {
		t.Fatalf("next_action = %+v, want owner.update_bot", next)
	}
	example := ownerMap(t, next, "example")
	if example["action"] != toolsurface.ActionUpdateBot || example["botId"] != "researcher" {
		t.Fatalf("next_action example = %+v", example)
	}
	// The refused create must not have written a second row.
	bots, err := backend.store.ListBots(ctx, tenant, false, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(bots) != 2 { // Owner Bot + researcher
		t.Fatalf("bot count = %d, want Owner Bot + researcher only", len(bots))
	}
}

// A conflict hint is copy-paste guidance. Its update_bot example MUST NOT
// carry a partial permissions list: permissions replaces the stored set, so a
// literal copy would silently revoke keys the Bot still holds.
func TestOwnerToolConflictHintExampleKeepsExistingPermissions(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackend(t)
	botID := createBotForTest(t, backend, ctx,
		`{"name":"Keep Perms","botId":"keep-perms","tools":["read","write"],"permissions":["file.read","file.write"]}`)
	result, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"Keep Perms Again","botId":"keep-perms","tools":["read","write"],"permissions":["file.read","file.write"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("create_bot on an existing botId was accepted")
	}
	problem := decodeOwnerError(t, result.StructuredContent)
	if problem["code"] != toolsurface.CodeConflict {
		t.Fatalf("code = %v, want conflict", problem["code"])
	}
	hint := ownerString(t, problem, "hint")
	if !containsAll(hint, "complete", "existing", "replaces") {
		t.Fatalf("conflict hint does not warn that permissions replaces the stored set:\n%s", hint)
	}
	next := ownerMap(t, problem, "next_action")
	if next["action"] != toolsurface.ActionUpdateBot {
		t.Fatalf("next_action = %+v, want update_bot", next)
	}
	example := ownerMap(t, next, "example")
	if _, present := example["permissions"]; present {
		t.Fatalf("next_action example carries permissions and would replace the stored set: %+v", example)
	}
	// Follow the example literally: the existing grants must survive.
	encoded, err := json.Marshal(example)
	if err != nil {
		t.Fatal(err)
	}
	follow, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, encoded)
	if err != nil {
		t.Fatal(err)
	}
	if follow.IsError != nil && *follow.IsError {
		t.Fatalf("following the conflict hint example was refused: %+v", follow.StructuredContent)
	}
	record, err := backend.store.GetBot(ctx, tenant, botID)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := backend.store.GetProfile(ctx, tenant, record.ProfileID)
	if err != nil {
		t.Fatal(err)
	}
	grants := grantKeyMap(t, backend, ctx, tenant, profile.AccountID)
	for _, key := range []string{access.KeyFileRead, access.KeyFileWrite} {
		if _, held := grants[key]; !held {
			t.Fatalf("following the hint example dropped %s: %v", key, grants)
		}
	}
}

// Issue #158 regression: update_bot that changes permissions requires
// account.permission.grant; the refusal must name the exact key and how to
// obtain it at the right scope.
func TestOwnerToolUpdateBotWithoutGrantHintNamesExactKey(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackend(t)
	botID := createBotForTest(t, backend, ctx,
		`{"name":"Needs Grant","botId":"needs-grant","tools":["read"],"permissions":["file.read"]}`)

	narrowOwnerHarness(t, backend, tenant, []string{
		"bot.manage", "bot.read", "permission.read",
	})

	result, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"`+botID+`","tools":["read","write"],"permissions":["file.read","file.write"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("update_bot changing permissions succeeded without account.permission.grant")
	}
	problem := decodeOwnerError(t, result.StructuredContent)
	if problem["code"] != toolsurface.CodePermissionDenied {
		t.Fatalf("code = %v, want permission_denied", problem["code"])
	}
	if problem["permission"] != "account.permission.grant" {
		t.Fatalf("permission = %v, want account.permission.grant", problem["permission"])
	}
	hint := ownerString(t, problem, "hint")
	if !containsAll(hint, "account.permission.grant", "tenant scope", "retrying",
		"omit the permissions field", "list_permissions", `"botId":"needs-grant"`) {
		t.Fatalf("grant hint does not name the key, scope and alternatives:\n%s", hint)
	}
	next := ownerMap(t, problem, "next_action")
	if next["action"] != toolsurface.ActionListPermissions {
		t.Fatalf("next_action = %+v, want list_permissions", next)
	}
	example := ownerMap(t, next, "example")
	if example["held"] != true {
		t.Fatalf("next_action example = %+v, want held:true", example)
	}
	// No grant was written and the stored harness is unchanged.
	bot, err := backend.store.GetBot(ctx, tenant, botID)
	if err != nil {
		t.Fatal(err)
	}
	harness := botHarness(bot)
	if len(harness.Context.Permissions) != 1 || harness.Context.Permissions[0] != "file.read" {
		t.Fatalf("permissions after refused update = %v", harness.Context.Permissions)
	}
	if len(harness.Tools) != 1 || harness.Tools[0] != "read" {
		t.Fatalf("tools after refused update = %v", harness.Tools)
	}
}

// A declared tool whose required key is missing must name the tool/key pair
// and the two repairs: add the key or remove the tool.
func TestOwnerToolCoherenceHintNamesToolAndKey(t *testing.T) {
	backend, ctx, _, _ := ownerToolTestBackend(t)
	result, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"Incoherent","botId":"incoherent","tools":["read","write"],"permissions":["file.read"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("create_bot accepted write without file.write")
	}
	problem := decodeOwnerError(t, result.StructuredContent)
	if problem["code"] != toolsurface.CodeInvalidArguments {
		t.Fatalf("code = %v, want invalid_arguments", problem["code"])
	}
	hint := ownerString(t, problem, "hint")
	if !containsAll(hint, "write -> file.write", "Add the missing keys", "remove the tools",
		"list_permissions") {
		t.Fatalf("coherence hint does not name tool -> key and both repairs:\n%s", hint)
	}
	unusable := ownerStringList(t, problem, "unusableTools")
	missing := ownerStringList(t, problem, "missingPermissions")
	if len(unusable) != 1 || unusable[0] != "write" || len(missing) != 1 || missing[0] != "file.write" {
		t.Fatalf("structured coherence fields = %v / %v", unusable, missing)
	}
}

// The "none of them has a derivable builtin key" branch must win over the
// generic "permissions is empty" branch: its message also starts with
// "permissions is empty", and the generic repair would name keys that do not
// exist.
func TestOwnerToolEmptyPermissionsNoDerivableToolHintIsSpecific(t *testing.T) {
	backend, ctx, _, _ := ownerToolTestBackend(t)
	result, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"Owner Only","permissions":[],"tools":["owner"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("create_bot accepted an empty permissions list with a tool that has no derivable key")
	}
	problem := decodeOwnerError(t, result.StructuredContent)
	if problem["code"] != toolsurface.CodeInvalidArguments {
		t.Fatalf("code = %v, want invalid_arguments", problem["code"])
	}
	hint := ownerString(t, problem, "hint")
	if !containsAll(hint, "no derivable builtin permission keys", "Pass the exact permissions") {
		t.Fatalf("no-derivable-key hint is not specific:\n%s", hint)
	}
	if strings.Contains(hint, "the tools' required keys") {
		t.Fatalf("no-derivable-key hint fell through to the generic empty-permissions branch:\n%s", hint)
	}
}

// A typo'd permission key must suggest catalog keys instead of only saying
// "unknown".
func TestOwnerToolUnknownPermissionKeyHintSuggestsValidKeys(t *testing.T) {
	backend, ctx, _, _ := ownerToolTestBackend(t)
	result, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"Typo","permissions":["file.reed"],"tools":["read"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("an unknown permission key was accepted")
	}
	problem := decodeOwnerError(t, result.StructuredContent)
	if problem["code"] != toolsurface.CodeInvalidArguments {
		t.Fatalf("code = %v, want invalid_arguments", problem["code"])
	}
	hint := ownerString(t, problem, "hint")
	if !containsAll(hint, `"file.reed"`, "Nearest valid keys", "file.read", "file.write", "list_permissions") {
		t.Fatalf("unknown-key hint does not suggest the catalog:\n%s", hint)
	}
	next := ownerMap(t, problem, "next_action")
	if next["action"] != toolsurface.ActionListPermissions {
		t.Fatalf("next_action = %+v, want list_permissions", next)
	}
}

// Issue #158 regression: an all-unusable roster refusal must list every member,
// its unusable tools and the missing keys.
func TestOwnerToolTeamAllUnusableHintListsMembers(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackend(t)
	first := createBotForTest(t, backend, ctx,
		`{"name":"Weak A","botId":"weak-a","tools":["read"],"permissions":["file.read"]}`)
	second := createBotForTest(t, backend, ctx,
		`{"name":"Weak B","botId":"weak-b","tools":["read"],"permissions":["file.read"]}`)
	for _, botID := range []string{first, second} {
		bot, err := backend.store.GetBot(ctx, tenant, botID)
		if err != nil {
			t.Fatal(err)
		}
		harness := botHarness(bot)
		harness.Tools = []string{"write"} // file.write is not held
		encoded, err := json.Marshal(harness)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := backend.store.UpdateBot(ctx, store.BotRecord{
			TenantID: tenant, ID: bot.ID, Name: bot.Name, ProfileID: bot.ProfileID,
			ModelKind: bot.ModelKind, DefaultModel: bot.DefaultModel, Harness: encoded,
		}, false); err != nil {
			t.Fatal(err)
		}
	}

	result, err := backend.Invoke(ctx, toolsurface.ActionCreateTeam, json.RawMessage(
		`{"name":"All Weak","mission":"m","roster":[{"botId":"weak-a","role":"captain"},{"botId":"weak-b","role":"member"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("create_team sealed a roster where every member is unusable")
	}
	problem := decodeOwnerError(t, result.StructuredContent)
	if problem["code"] != toolsurface.CodeInvalidArguments {
		t.Fatalf("code = %v, want invalid_arguments", problem["code"])
	}
	hint := ownerString(t, problem, "hint")
	if !containsAll(hint, "weak-a", "weak-b", "write", "file.write", "missing permissions", "update_bot") {
		t.Fatalf("all-unusable hint does not list members and keys:\n%s", hint)
	}
	next := ownerMap(t, problem, "next_action")
	if next["action"] != toolsurface.ActionUpdateBot {
		t.Fatalf("next_action = %+v, want update_bot", next)
	}
	example := ownerMap(t, next, "example")
	if example["botId"] != "weak-a" {
		t.Fatalf("next_action example = %+v, want the first member", example)
	}
	// The structured diagnostics carry the missing keys too.
	members, ok := problem["members"].([]any)
	if !ok || len(members) != 2 {
		t.Fatalf("members = %#v, want two diagnostics", problem["members"])
	}
	for _, raw := range members {
		member, _ := raw.(map[string]any)
		missing := ownerStringList(t, member, "missingPermissions")
		if len(missing) != 1 || missing[0] != "file.write" {
			t.Fatalf("member diagnostic = %+v, want missingPermissions [file.write]", member)
		}
	}
}

// Every owner error path carries a non-empty hint. The table exercises the
// actual backend calls; a separate direct table below covers every typed code
// the feedback composer accepts.
func TestOwnerToolEveryErrorPathCarriesHint(t *testing.T) {
	cases := []struct {
		name string
		run  func(t *testing.T, backend *ownerToolBackend, ctx context.Context) (string, any)
		want string
	}{
		{
			name: "unknown_action",
			run: func(t *testing.T, backend *ownerToolBackend, ctx context.Context) (string, any) {
				result, err := backend.Invoke(ctx, "delete_everything", json.RawMessage(`{}`))
				if err != nil {
					t.Fatal(err)
				}
				return "owner refuses an action outside its closed set", result.StructuredContent
			},
			want: toolsurface.CodeUnknownAction,
		},
		{
			name: "invalid_arguments_missing_name",
			run: func(t *testing.T, backend *ownerToolBackend, ctx context.Context) (string, any) {
				result, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(`{}`))
				if err != nil {
					t.Fatal(err)
				}
				return "create_bot requires a name", result.StructuredContent
			},
			want: toolsurface.CodeInvalidArguments,
		},
		{
			name: "invalid_arguments_unknown_permission",
			run: func(t *testing.T, backend *ownerToolBackend, ctx context.Context) (string, any) {
				result, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
					`{"name":"Typo","permissions":["nope.nope"],"tools":["read"]}`))
				if err != nil {
					t.Fatal(err)
				}
				return "an unknown permission key is invalid_arguments", result.StructuredContent
			},
			want: toolsurface.CodeInvalidArguments,
		},
		{
			// An unknown botId is denied by the resource authorizer before the
			// store read (existence is not leaked), so the model sees
			// permission_denied. The not_found hint is covered by the direct code
			// table below.
			name: "unknown_resource_is_denied_with_a_hint",
			run: func(t *testing.T, backend *ownerToolBackend, ctx context.Context) (string, any) {
				result, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
					`{"botId":"does-not-exist","name":"x"}`))
				if err != nil {
					t.Fatal(err)
				}
				return "update_bot on a missing id is refused by the authorizer", result.StructuredContent
			},
			want: toolsurface.CodePermissionDenied,
		},
		{
			name: "conflict",
			run: func(t *testing.T, backend *ownerToolBackend, ctx context.Context) (string, any) {
				createBotForTest(t, backend, ctx,
					`{"name":"Duplicate","botId":"duplicate","tools":["read"],"permissions":["file.read"]}`)
				result, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
					`{"name":"Duplicate Again","botId":"duplicate","tools":["read"],"permissions":["file.read"]}`))
				if err != nil {
					t.Fatal(err)
				}
				return "a duplicate botId is conflict", result.StructuredContent
			},
			want: toolsurface.CodeConflict,
		},
		{
			name: "permission_denied",
			run: func(t *testing.T, backend *ownerToolBackend, ctx context.Context) (string, any) {
				tenant := tenantOf(t, backend, ctx)
				botID := createBotForTest(t, backend, ctx,
					`{"name":"Grantless","botId":"grantless","tools":["read"],"permissions":["file.read"]}`)
				narrowOwnerHarness(t, backend, tenant, []string{"bot.manage", "bot.read", "permission.read"})
				result, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
					`{"botId":"`+botID+`","permissions":["file.read","file.write"]}`))
				if err != nil {
					t.Fatal(err)
				}
				return "changing permissions without the grant key is permission_denied", result.StructuredContent
			},
			want: toolsurface.CodePermissionDenied,
		},
		{
			name: "backend_error",
			run: func(t *testing.T, backend *ownerToolBackend, ctx context.Context) (string, any) {
				backend.setServedSource(func() []string { return nil })
				result, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
					`{"name":"No Registry","tools":["read"],"permissions":["file.read"]}`))
				if err != nil {
					t.Fatal(err)
				}
				return "an unavailable assembly is backend_error", result.StructuredContent
			},
			want: toolsurface.CodeBackendFailed,
		},
		{
			name: "not_wired",
			run: func(t *testing.T, _ *ownerToolBackend, _ context.Context) (string, any) {
				var unconfigured ownerToolBackend
				result, err := unconfigured.Invoke(context.Background(), toolsurface.ActionListBots, json.RawMessage(`{}`))
				if err != nil {
					t.Fatal(err)
				}
				return "an unconfigured backend is not_wired", result.StructuredContent
			},
			want: toolsurface.CodeNotWired,
		},
		{
			// The live re-check between resolution and the grant write is a
			// public update_bot path; its refusal must carry the same hint as
			// every other owner error, never a bare ErrorResult.
			name: "recheck_denial_inside_revocation_window",
			run: func(t *testing.T, backend *ownerToolBackend, ctx context.Context) (string, any) {
				tenant := tenantOf(t, backend, ctx)
				botID := createBotForTest(t, backend, ctx,
					`{"name":"Window","botId":"window","tools":["read","write"],"permissions":["file.read","file.write"]}`)
				groupID := access.BuiltinGroupID(tenant, "tenant-admin")
				backend.beforeGrantWrite = func() {
					if err := backend.store.RemovePermissionGroupGrant(context.Background(), tenant,
						groupID, access.KeyFileWrite, string(access.ScopeTenant)); err != nil {
						t.Errorf("revoke file.write: %v", err)
					}
				}
				result, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
					`{"botId":"`+botID+`","permissions":["file.read","file.write"]}`))
				if err != nil {
					t.Fatal(err)
				}
				return "the re-check refuses a key revoked mid-flight", result.StructuredContent
			},
			want: toolsurface.CodePermissionDenied,
		},
		{
			name: "run_scope_missing",
			run: func(t *testing.T, backend *ownerToolBackend, _ context.Context) (string, any) {
				result, err := backend.Invoke(context.Background(), toolsurface.ActionListBots, json.RawMessage(`{}`))
				if err != nil {
					t.Fatal(err)
				}
				return "a call outside a run has no scope", result.StructuredContent
			},
			want: toolsurface.CodeRunScopeMissing,
		},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			backend, ctx, _, _ := ownerToolTestBackend(t)
			_, structured := test.run(t, backend, ctx)
			problem := decodeOwnerError(t, structured)
			if problem["code"] != test.want {
				t.Fatalf("%s: code = %v, want %s", test.name, problem["code"], test.want)
			}
			for _, key := range []string{"code", "tool", "message"} {
				if _, present := problem[key]; !present {
					t.Fatalf("%s: the error envelope lost %q: %+v", test.name, key, problem)
				}
			}
			hint := ownerString(t, problem, "hint")
			if strings.TrimSpace(hint) == "" {
				t.Fatalf("%s: error has no hint: %+v", test.name, problem)
			}
		})
	}
}

// The unknown action must reach the owner backend on the model path, where the
// typed owner envelope (code, availableActions, hint, next_action) is built.
// A schema enum would make generic validation answer with an untyped
// ValidationErrorResult whose structured content is null.
func TestOwnerToolModelPathUnknownActionIsTyped(t *testing.T) {
	backend, ctx, _, _ := ownerToolTestBackend(t)
	outcome := agenttool.RunToolCall(ctx, agentcore.AgentToolCall{
		ID: "call-unknown", Name: toolsurface.Owner,
		Arguments: json.RawMessage(`{"action":"delete_everything"}`),
	}, agenttool.RunToolCallOptions{Tools: []agentcore.AgentTool{toolsurface.NewOwnerTool(backend)}})
	if !outcome.IsError {
		t.Fatal("unknown owner action did not produce an error outcome")
	}
	if outcome.Result.StructuredContent == nil {
		t.Fatalf("model-path unknown action returned an untyped result (structured=null): content=%q details=%#v",
			agentcore.ContentToText(outcome.Result.Content), outcome.Result.Details)
	}
	problem := decodeOwnerError(t, outcome.Result.StructuredContent)
	if problem["code"] != toolsurface.CodeUnknownAction {
		t.Fatalf("code = %v, want %s", problem["code"], toolsurface.CodeUnknownAction)
	}
	if hint := ownerString(t, problem, "hint"); !containsAll(hint, "closed action set", "update_bot") {
		t.Fatalf("unknown-action hint does not teach the closed set:\n%s", hint)
	}
	next := ownerMap(t, problem, "next_action")
	if next["tool"] != toolsurface.Owner || next["action"] != toolsurface.ActionListPermissions {
		t.Fatalf("next_action = %+v, want owner.list_permissions", next)
	}
	available := ownerStringList(t, problem, "availableActions")
	if len(available) != len(toolsurface.OwnerActions()) {
		t.Fatalf("availableActions = %v, want %v", available, toolsurface.OwnerActions())
	}
	if !containsAll(toolsurface.NewOwnerTool(nil).Description(), "closed action set") {
		t.Fatal("owner description no longer states the closed action set")
	}
}

// Direct coverage: every typed code the owner feedback composer can receive
// produces a non-empty hint. This is the guard against a future code path
// forgetting the contract.
func TestOwnerErrorFeedbackCoversEveryCode(t *testing.T) {
	codes := []string{
		toolsurface.CodeUnknownAction,
		toolsurface.CodeNotImplemented,
		toolsurface.CodeInvalidArguments,
		toolsurface.CodeNotFound,
		toolsurface.CodePluginDisabled,
		toolsurface.CodeNotWired,
		toolsurface.CodeRunScopeMissing,
		toolsurface.CodeBackendFailed,
		toolsurface.CodeCapacity,
		toolsurface.CodePermissionDenied,
		toolsurface.CodeConflict,
	}
	for _, code := range codes {
		t.Run(code, func(t *testing.T) {
			feedback := ownerErrorFeedback(code, "fixture message", map[string]any{"botId": "fixture-bot"})
			if strings.TrimSpace(feedback.Hint) == "" {
				t.Fatalf("code %s has no hint", code)
			}
			if feedback.NextAction != nil {
				if feedback.NextAction.Tool != toolsurface.Owner {
					t.Fatalf("code %s next_action.tool = %q", code, feedback.NextAction.Tool)
				}
				if feedback.NextAction.Example["action"] != feedback.NextAction.Action {
					t.Fatalf("code %s next_action example = %+v, action = %s", code,
						feedback.NextAction.Example, feedback.NextAction.Action)
				}
			}
		})
	}
}

// Success results carry state (what changed + effective values) without
// renaming any existing field.
func TestOwnerToolSuccessCarriesStateWithoutRenamingFields(t *testing.T) {
	backend, ctx, _, _ := ownerToolTestBackend(t)

	created, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"Stateful","botId":"stateful","tools":["read"],"permissions":["file.read"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if created.IsError != nil && *created.IsError {
		t.Fatalf("create_bot refused: %+v", created.StructuredContent)
	}
	document := decodeOwnerResult(t, created.StructuredContent)
	botView := ownerMap(t, document, "bot")
	if botView["botId"] != "stateful" || botView["name"] != "Stateful" {
		t.Fatalf("existing bot fields changed: %+v", botView)
	}
	if ownerStringList(t, botView, "tools")[0] != "read" {
		t.Fatalf("existing bot.tools changed: %+v", botView["tools"])
	}
	state := ownerMap(t, document, "state")
	if state == nil {
		t.Fatal("create_bot success has no state")
	}
	if changed := ownerStringList(t, state, "changed"); len(changed) != 1 || changed[0] != "bot.created" {
		t.Fatalf("state.changed = %v, want [bot.created]", changed)
	}
	values := ownerMap(t, state, "values")
	if values["botId"] != "stateful" {
		t.Fatalf("state.values = %+v", values)
	}
	if effective := ownerStringList(t, values, "effectivePermissions"); len(effective) != 1 || effective[0] != "file.read" {
		t.Fatalf("state.values.effectivePermissions = %v, want [file.read]", effective)
	}

	updated, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"stateful","tools":["read","write"],"permissions":["file.read","file.write"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if updated.IsError != nil && *updated.IsError {
		t.Fatalf("update_bot refused: %+v", updated.StructuredContent)
	}
	document = decodeOwnerResult(t, updated.StructuredContent)
	botView = ownerMap(t, document, "bot")
	if botView["botId"] != "stateful" || botView["archived"] != false {
		t.Fatalf("existing update_bot fields changed: %+v", botView)
	}
	state = ownerMap(t, document, "state")
	changed := ownerStringList(t, state, "changed")
	for _, want := range []string{"tools", "permissions"} {
		found := false
		for _, field := range changed {
			if field == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("update_bot state.changed = %v, want %s", changed, want)
		}
	}
	values = ownerMap(t, state, "values")
	effective := ownerStringList(t, values, "effectivePermissions")
	if !containsAll(strings.Join(effective, ","), "file.read", "file.write") {
		t.Fatalf("state.values.effectivePermissions = %v", effective)
	}

	team, err := backend.Invoke(ctx, toolsurface.ActionCreateTeam, json.RawMessage(
		`{"name":"State Team","mission":"m","roster":[{"botId":"stateful","role":"captain"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if team.IsError != nil && *team.IsError {
		t.Fatalf("create_team refused: %+v", team.StructuredContent)
	}
	document = decodeOwnerResult(t, team.StructuredContent)
	if ownerMap(t, document, "teamBot")["teamBotId"] == "" {
		t.Fatalf("existing teamBot document changed: %+v", document)
	}
	state = ownerMap(t, document, "state")
	values = ownerMap(t, state, "values")
	if values["revision"] != float64(1) {
		t.Fatalf("state.values.revision = %v, want 1", values["revision"])
	}
	if members, ok := values["members"].([]any); !ok || len(members) != 1 {
		t.Fatalf("state.values.members = %#v", values["members"])
	}
}

// TestOwnerBotRecoverySequence replays the incident as one fixture: create_bot
// success -> create_bot conflict pointing at update_bot -> update_bot denied
// for the missing grant key -> update_bot success with effective state.
func TestOwnerBotRecoverySequence(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackend(t)

	created, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"Researcher","botId":"researcher","tools":["read"],"permissions":["file.read"]}`))
	if err != nil || (created.IsError != nil && *created.IsError) {
		t.Fatalf("step 1 create_bot: %v %+v", err, created.StructuredContent)
	}

	conflict, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"Researcher","botId":"researcher","tools":["read"],"permissions":["file.read"]}`))
	if err != nil {
		t.Fatal(err)
	}
	problem := decodeOwnerError(t, conflict.StructuredContent)
	if problem["code"] != toolsurface.CodeConflict {
		t.Fatalf("step 2 code = %v", problem["code"])
	}
	if !containsAll(ownerString(t, problem, "hint"), "update_bot") {
		t.Fatalf("step 2 hint did not mention update_bot: %v", problem["hint"])
	}

	narrowOwnerHarness(t, backend, tenant, []string{"bot.manage", "bot.read", "permission.read"})
	denied, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"researcher","permissions":["file.read","file.write"]}`))
	if err != nil {
		t.Fatal(err)
	}
	problem = decodeOwnerError(t, denied.StructuredContent)
	if problem["code"] != toolsurface.CodePermissionDenied {
		t.Fatalf("step 3 code = %v", problem["code"])
	}
	if !containsAll(ownerString(t, problem, "hint"), "account.permission.grant") {
		t.Fatalf("step 3 hint did not name grant key: %v", problem["hint"])
	}

	grantOwnerHarnessPermissions(ctx, backend.store, tenant)
	repaired, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"researcher","tools":["read","write"],"permissions":["file.read","file.write"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if repaired.IsError != nil && *repaired.IsError {
		t.Fatalf("step 4 update_bot refused: %+v", repaired.StructuredContent)
	}
	document := decodeOwnerResult(t, repaired.StructuredContent)
	state := ownerMap(t, document, "state")
	values := ownerMap(t, state, "values")
	if values["botId"] != "researcher" {
		t.Fatalf("step 4 state = %+v", state)
	}
	effective := ownerStringList(t, values, "effectivePermissions")
	if !containsAll(strings.Join(effective, ","), "file.read", "file.write") {
		t.Fatalf("step 4 effectivePermissions = %v", effective)
	}
}

func tenantOf(t *testing.T, backend *ownerToolBackend, ctx context.Context) uuid.UUID {
	t.Helper()
	scope, ok := agentcore.ToolRunScopeFromContext(ctx)
	if !ok {
		t.Fatal("test context has no run scope")
	}
	tenant, err := uuid.Parse(scope.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	return tenant
}
