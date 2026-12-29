package main

// Owner tool feedback (issue #158).
//
// The owner tool is the model's only path to identity administration. A bare
// conflict or permission denial makes the model conclude a capability does not
// exist (the OwnerBot incident: create_bot on an existing botId -> "modification
// is impossible", because nothing pointed at update_bot). Every error therefore
// carries a hint, and whenever another action can fix the call, a next_action
// with copy-pasteable arguments. Success results carry state so the model can
// confirm the effective tools/permissions/revision instead of guessing.

import (
	"fmt"
	"sort"
	"strings"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/botteam"
	"github.com/jixoai/keel/internal/toolsurface"
)

// ownerErrorFeedback composes the feedback for one owner refusal. It is
// code-driven so every error path has a non-empty hint even when the call site
// supplies no targeted context; call sites add context fields (botId,
// permission, tool, members, ...) to make the hint specific.
func ownerErrorFeedback(code, message string, extra map[string]any) toolsurface.ToolFeedback {
	feedback := toolsurface.ToolFeedback{}
	botID := stringExtra(extra, "botId")
	teamBotID := stringExtra(extra, "teamBotId")
	permission := stringExtra(extra, "permission")
	toolName := stringExtra(extra, "tool")
	reason := stringExtra(extra, "reason")
	status := stringExtra(extra, "status")

	var next *toolsurface.ToolNextAction
	setNext := func(feedbackNext *toolsurface.ToolNextAction) {
		if next == nil {
			next = feedbackNext
		}
	}

	switch code {
	case toolsurface.CodeUnknownAction:
		feedback.Hint = fmt.Sprintf(
			"owner has a closed action set; %s is not one of them. Use one of: %s. "+
				"list_bots/list_teams show current identity state and list_permissions shows the permission catalog.",
			message, strings.Join(toolsurface.OwnerActions(), ", "))
		setNext(ownerNext(toolsurface.ActionListPermissions, map[string]any{}))

	case toolsurface.CodeNotWired:
		feedback.Hint = "The owner backend is not wired in this deployment, so identity administration is unavailable " +
			"here. Retrying with different arguments cannot succeed; report this deployment gap to the operator."

	case toolsurface.CodeRunScopeMissing:
		feedback.Hint = "The owner tool only runs inside a model run that carries the tenant and session scope. " +
			"This is a harness wiring problem, not a request-shape problem; retrying cannot help. Report it to the operator."

	case toolsurface.CodeNotFound:
		switch {
		case teamBotID != "":
			feedback.Hint = fmt.Sprintf(
				"teamBotId %q does not exist in this tenant. Call list_teams {\"action\":\"list_teams\","+
					"\"includeArchived\":true} to resolve the stored teamBotId, then retry update_team/archive_team with that id.",
				teamBotID)
			setNext(ownerNext(toolsurface.ActionListTeams, map[string]any{"includeArchived": true}))
		case botID != "":
			feedback.Hint = fmt.Sprintf(
				"botId %q does not exist in this tenant. Call list_bots {\"action\":\"list_bots\","+
					"\"includeArchived\":true} to resolve the stored botId, then retry update_bot/archive_bot with that id.",
				botID)
			setNext(ownerNext(toolsurface.ActionListBots, map[string]any{"includeArchived": true}))
		default:
			feedback.Hint = "The target id does not exist in this tenant. Call list_bots {\"includeArchived\":true} " +
				"or list_teams {\"includeArchived\":true} to resolve the stored id, then retry the same action with it."
			setNext(ownerNext(toolsurface.ActionListBots, map[string]any{"includeArchived": true}))
		}

	case toolsurface.CodeConflict:
		switch {
		case status == "desk_revision_conflict":
			feedback.Hint = "Desk profile revisions moved while configure_cu was writing. Re-read GET /cu/v1/profiles, " +
				"then retry configure_cu with the current document revision (or omit expectedRevision); per-profile " +
				"expected revisions are always re-read and are never copied from your argument."
		case status == "desk_idempotency_in_progress":
			feedback.Hint = "Desk still has this idempotency key in flight, so configure_cu did not resend it. Wait at " +
				"least the reported retryAfterMs, re-read GET /cu/v1/profiles, and verify the entry before retrying."
		case status == "desk_idempotency_conflict":
			feedback.Hint = "Desk refused the idempotency key because it was previously used with a different body. " +
				"Re-read GET /cu/v1/profiles and retry with a newly computed key; do not reuse the old key or request body."
		case strings.Contains(message, "already exists") && botID != "" &&
			strings.HasPrefix(strings.TrimSpace(message), "bot "):
			feedback.Hint = fmt.Sprintf(
				"botId %q already exists, so create_bot cannot create it again. To modify the existing Bot "+
					"(name, instruction, tools or model), call update_bot {\"action\":\"update_bot\",\"botId\":%q}. "+
					"To change permissions, pass the complete desired set: permissions replaces the stored set, so "+
					"include every key the Bot already holds plus the ones you add (omitting permissions keeps the "+
					"stored set unchanged). To retire it, call archive_bot {\"action\":\"archive_bot\",\"botId\":%q}. "+
					"Do not retry create_bot with this id. owner actions: %s.",
				botID, botID, botID, strings.Join(toolsurface.OwnerActions(), ", "))
			setNext(ownerNext(toolsurface.ActionUpdateBot, map[string]any{"botId": botID}))
		case strings.Contains(message, "already exists") && stringExtra(extra, "username") != "":
			username := stringExtra(extra, "username")
			feedback.Hint = fmt.Sprintf(
				"the derived account username %q already exists even though that Bot handle does not. "+
					"Choose a different botId and retry create_bot; list_bots {\"includeArchived\":true} shows the "+
					"existing handles.", username)
			setNext(ownerNext(toolsurface.ActionListBots, map[string]any{"includeArchived": true}))
		case strings.Contains(message, "already exists") && teamBotID != "":
			feedback.Hint = fmt.Sprintf(
				"teamBotId %q already exists, so create_team cannot seal it again. Use update_team {\"action\":\"update_team\","+
					"\"teamBotId\":%q,\"mission\":\"<new mission>\"} to re-seal it, or pick a different teamBotId.",
				teamBotID, teamBotID)
			setNext(ownerNext(toolsurface.ActionUpdateTeam, map[string]any{"teamBotId": teamBotID}))
		case strings.Contains(message, "archived") && botID != "":
			feedback.Hint = fmt.Sprintf(
				"bot %q is archived, and archive is one-way: it cannot be updated or restored. Create a replacement "+
					"with create_bot {\"action\":\"create_bot\",\"name\":\"Replacement Bot\",\"botId\":\"replacement-bot\"} "+
					"and move work to it; list_bots {\"includeArchived\":true} shows archived rows.", botID)
			setNext(ownerNext(toolsurface.ActionCreateBot, map[string]any{
				"name": "Replacement Bot", "botId": "replacement-bot",
			}))
		case strings.Contains(message, "archived") && teamBotID != "":
			feedback.Hint = fmt.Sprintf(
				"team bot %q is archived, and archive is one-way: it cannot be updated or restored. Create a "+
					"replacement with create_team {\"action\":\"create_team\",\"name\":\"Replacement Team\","+
					"\"mission\":\"Continue the archived team's work\"}; an omitted roster seats the calling Bot as captain.",
				teamBotID)
			setNext(ownerNext(toolsurface.ActionCreateTeam, map[string]any{
				"name": "Replacement Team", "mission": "Continue the archived team's work",
			}))
		case strings.Contains(message, "revision moved"):
			feedback.Hint = fmt.Sprintf(
				"team bot %q changed since the revision this call expected (CAS conflict). Call list_teams "+
					"{\"action\":\"list_teams\",\"includeArchived\":true}, read the current revision, then retry "+
					"update_team {\"action\":\"update_team\",\"teamBotId\":%q,\"expectedRevision\":<current revision>}.",
				teamBotID, teamBotID)
			setNext(ownerNext(toolsurface.ActionListTeams, map[string]any{"includeArchived": true}))
		case strings.Contains(message, "sealed inconsistently"):
			feedback.Hint = "The stored team document is inconsistent (revision/hash mismatch), so it cannot be " +
				"re-sealed in place. Re-read it with list_teams; if the conflict persists, create a replacement team " +
				"with create_team and report the stored team to the operator."
			setNext(ownerNext(toolsurface.ActionListTeams, map[string]any{"includeArchived": true}))
		default:
			feedback.Hint = "The write conflicts with an existing row (a unique handle or name already exists). " +
				"list_bots/list_teams {\"includeArchived\":true} shows the stored handles; retry with a different " +
				"botId/teamBotId/name, or use update_bot/update_team to modify the existing identity."
			setNext(ownerNext(toolsurface.ActionListBots, map[string]any{"includeArchived": true}))
		}

	case toolsurface.CodePermissionDenied:
		switch {
		case strings.HasPrefix(stringExtra(extra, "code"), "policy_consent") ||
			stringExtra(extra, "code") == "policy_not_approved":
			// A hostExec policy loosening is an approval decision, not a missing
			// key grant: the OwnerBot normally holds shell.exec.policy. Point the
			// hint at the decision handle instead of telling the caller it lacks
			// a key it holds.
			code := stringExtra(extra, "code")
			decisionID := stringExtra(extra, "decisionId")
			answerURL := stringExtra(extra, "answerUrl")
			switch code {
			case "policy_not_approved":
				feedback.Hint = fmt.Sprintf(
					"The hostExec policy loosens the effective executable view and needs operator approval. "+
						"Decision %s is open: answer %s as a human holding shell.exec.policy, then retry this "+
						"exact call with the same requestId and consent set to the decisionId. The stored policy is unchanged.",
					decisionID, answerURL)
			case "policy_consent_denied":
				feedback.Hint = "The operator denied the hostExec policy loosening decision, so the stored policy is " +
					"unchanged. Retry the loosening with a new requestId (or no requestId) to ask again; do not reuse the denied decisionId."
			case "policy_consent_expired":
				feedback.Hint = "The hostExec policy approval decision expired or was cancelled, so the stored policy is " +
					"unchanged. Retry the loosening with a new requestId (or no requestId) to ask again."
			case "policy_consent_conflict":
				feedback.Hint = "The hostExec policy loosening request conflicts with an existing approval decision under " +
					"this requestId. Start a new loosening request with a different requestId (or omit requestId) and repeat the same hostExec document."
			case "policy_consent_unavailable":
				feedback.Hint = "HostExec policy loosening consent needs the deployment decision broker, which is not wired. " +
					"Retrying cannot succeed; tighten the policy instead or ask the operator to wire decisions."
			default:
				feedback.Hint = "The consent handle does not authorize this exact hostExec change and caller. Send the " +
					"request without consent to open a fresh approval decision, or reuse the decisionId returned by the refusal."
			}
		case status == "desk_permission_denied":
			feedback.Hint = "The Desk CU token lacks the profile scope configure_cu needs. Issue or rotate the Keel " +
				"pairing token with cu.profile.read and cu.profile.write (the Keel cu.configure grant does not grant " +
				"Desk scopes), then retry. Any Keel writes from this run were rolled back."
		case reason == "owner_bot_reserved":
			feedback.Hint = "configure_cu is reserved for the seeded Owner Bot; the caller is not the Owner Bot. " +
				"Granting cu.configure or retrying as this Bot cannot change the identity: invoke configure_cu " +
				"from the Owner Bot session. list_bots shows the stored Owner Bot handle."
			setNext(ownerNext(toolsurface.ActionListBots, map[string]any{}))
		case strings.Contains(message, "no session.read relation on any matching session"):
			// list_sessions: the key may be held (reason missing_relation on every
			// candidate), but the caller has no relation on any matching session.
			// This is visibility, not a missing grant: an empty list would be wrong
			// and granting the key again cannot help.
			scope := ""
			if botID != "" {
				scope = fmt.Sprintf(" for bot %q", botID)
			}
			feedback.Hint = fmt.Sprintf(
				"The caller holds session.read but has no viewer/editor/owner relation on any matching session%s, "+
					"so list_sessions returns a typed refusal instead of an empty list or invisible rows. A tenant owner "+
					"must share the session with the calling account (or the caller must be its owner); widening the "+
					"grant cannot substitute for the relation. list_bots resolves Bot handles for the botId filter.", scope)
			setNext(ownerNext(toolsurface.ActionListBots, map[string]any{}))

		case reason == string(access.ReasonMissingRelation) || reason == string(access.ReasonUnresolvedSubject):
			// The key grant is present; the refusal is about a resource
			// relation. Telling the caller to grant the key again would be
			// wrong advice and cannot repair the call.
			target := "the target resource"
			switch {
			case botID != "":
				target = fmt.Sprintf("bot %q", botID)
			case teamBotID != "":
				target = fmt.Sprintf("team bot %q", teamBotID)
			}
			relation := "required"
			if spec, ok := access.Lookup(permission); ok && spec.Relation != access.RelationNone {
				relation = string(spec.Relation)
			}
			if reason == string(access.ReasonUnresolvedSubject) {
				feedback.Hint = fmt.Sprintf(
					"The caller holds %s, but the relation check on %s could not resolve a subject (a group or team "+
						"tuple is broken). This is an identity-graph problem, not a missing grant: retrying cannot "+
						"help; report the stored relation to the operator. list_bots/list_teams "+
						"{\"includeArchived\":true} shows the stored handles.", permission, target)
			} else {
				feedback.Hint = fmt.Sprintf(
					"The caller holds %s, but has no %q relation on %s, so this call is denied before any write. "+
						"Granting %s again cannot help: a tenant owner must give the calling account the %q relation "+
						"on that resource (or the call must run as an account that already owns it). list_bots/list_teams "+
						"{\"includeArchived\":true} resolves the stored handle.",
					permission, relation, target, permission, relation)
			}
			if teamBotID != "" && botID == "" {
				setNext(ownerNext(toolsurface.ActionListTeams, map[string]any{"includeArchived": true}))
			} else {
				setNext(ownerNext(toolsurface.ActionListBots, map[string]any{"includeArchived": true}))
			}
		case permission == access.KeyAccountPermissionGrant:
			retry := "retry the permission-changing action (create_bot or update_bot) with permissions"
			if botID != "" {
				retry = fmt.Sprintf(
					"retry update_bot {\"action\":\"update_bot\",\"botId\":%q,\"permissions\":[...]}", botID)
			}
			feedback.Hint = fmt.Sprintf(
				"Changing a Bot's permissions requires account.permission.grant, which this caller does not hold, so "+
					"retrying the same call cannot succeed. Ask a tenant owner to grant account.permission.grant to the "+
					"calling Bot at tenant scope, then %s. To change only name/instruction/tools/model, omit the "+
					"permissions field. list_permissions {\"held\":true} shows which keys this caller holds.", retry)
			setNext(ownerNext(toolsurface.ActionListPermissions, map[string]any{"held": true}))
		case permission != "":
			feedback.Hint = fmt.Sprintf(
				"The caller lacks %s, so this call cannot succeed: this is an authority limit, not a transient "+
					"failure. Call list_permissions {\"held\":true} to see what this caller holds, and ask a tenant "+
					"owner to grant %s at the needed scope (tenant) before retrying.",
				permission, permission)
			setNext(ownerNext(toolsurface.ActionListPermissions, map[string]any{"held": true}))
		default:
			feedback.Hint = "The caller lacks a required owner permission. Call list_permissions {\"held\":true} to " +
				"see the held keys; ask a tenant owner for the missing authority before retrying."
			setNext(ownerNext(toolsurface.ActionListPermissions, map[string]any{"held": true}))
		}

	case toolsurface.CodeInvalidArguments:
		feedback.Hint, next = ownerInvalidArgumentsFeedback(message, extra, botID, toolName)

	case toolsurface.CodeBackendFailed:
		switch stringExtra(extra, "status") {
		case "desk_auth_missing":
			feedback.Hint = "Desk CU is not paired for Keel, so configure_cu cannot read or write App Profiles. Complete " +
				"the local Desk pairing (POST /cu/v1/pair/claim with a one-time user-issued code) so Keel has its own " +
				"cu.profile.read/cu.profile.write token, then retry. This run did not report success and any Keel " +
				"writes were rolled back."
		case "desk_unavailable":
			feedback.Hint = "The local Desk CU service is not reachable. Start Desk (desk-cu serve) or fix " +
				"DESK_CU_ENDPOINT/endpoint.json so its loopback base URL and /cu/v1/health work, then retry. This " +
				"run did not report success and any Keel writes were rolled back."
		case "keel_configuration_failed":
			feedback.Hint = "The Keel side of configure_cu failed after it started writing. This run's Keel writes were " +
				"rolled back and the message names the failing rule; fix that (for example an archived roster member or " +
				"a captain without an executable llm model) and retry."
		case "desk_outcome_uncertain":
			feedback.Hint = "Desk could not confirm whether the profile write was delivered. Re-read GET /cu/v1/profiles " +
				"and verify the entry before retrying; do not resend the same action blindly."
		case "desk_idempotency_in_progress":
			feedback.Hint = "Desk still has this idempotency key in flight. Wait at least the reported retryAfterMs, " +
				"re-read GET /cu/v1/profiles, and verify the entry before retrying."
		case "desk_idempotency_conflict":
			feedback.Hint = "Desk refused the idempotency key because it was previously used with a different body. " +
				"Re-read GET /cu/v1/profiles and retry with a newly computed key."
		default:
			feedback.Hint = fmt.Sprintf(
				"The owner backend failed while handling this call (%s). This is not a request-shape problem: retry "+
					"once; if it persists, report the operation to the operator and use list_bots/list_teams to verify "+
					"that no partial write remains.", firstLine(message))
			setNext(ownerNext(toolsurface.ActionListBots, map[string]any{"includeArchived": true}))
		}

	case toolsurface.CodeNotImplemented:
		switch stringExtra(extra, "status") {
		case "real_text_model_required":
			feedback.Hint = "CU configuration initialization needs a real text model first. The Owner Bot still uses the " +
				"zero-config fake/fake placeholder (it is visible only, never an executable CU baseline) or its default " +
				"model is not an enabled llm-family model. Configure a text provider/model whose provider family is llm " +
				"and let boot reconcile the Owner Bot, then retry configure_cu. No Keel or Desk configuration was written."
		default:
			feedback.Hint = "This owner action is not implemented in this harness slice; retrying cannot help. Use one " +
				"of: " + strings.Join(toolsurface.OwnerActions(), ", ") + "."
		}

	default:
		feedback.Hint = fmt.Sprintf(
			"%s: %s. Fix the request as named in message; every owner action and its arguments are documented in "+
				"the tool description.", code, firstLine(message))
	}

	if incomplete, _ := extra["compensationIncomplete"].(bool); incomplete {
		feedback.Hint = strings.TrimSpace(feedback.Hint + " Compensation is INCOMPLETE: the residual Desk/Keel " +
			"entries are listed in the result and may still be in effect. Re-read GET /cu/v1/profiles and verify " +
			"before retrying.")
	}
	feedback.NextAction = next
	return feedback
}

// ownerInvalidArgumentsFeedback handles the invalid_arguments branches. The
// message is the owner tool's own prose; extra carries the structured context
// the call site already knows.
func ownerInvalidArgumentsFeedback(message string, extra map[string]any, botID, toolName string) (string, *toolsurface.ToolNextAction) {
	switch {
	case strings.Contains(message, "unknown permission key"):
		key := stringExtra(extra, "permission")
		nearest := nearestPermissionKeys(key, 3)
		hint := fmt.Sprintf("permission key %q is not in the catalog.", key)
		if len(nearest) > 0 {
			hint += " Nearest valid keys: " + strings.Join(nearest, ", ") + "."
		}
		hint += " Call list_permissions {\"action\":\"list_permissions\"} for the full catalog with display names, " +
			"risk, allowed scopes and which keys this caller holds."
		return hint, ownerNext(toolsurface.ActionListPermissions, map[string]any{})

	case strings.Contains(message, "none of them has a derivable builtin key"):
		// This message also starts with "permissions is empty", so it MUST be
		// matched first: none of the declared tools has a key to name, and the
		// generic branch would tell the caller to pass a key that does not exist.
		tools := stringSliceExtra(extra, "tools")
		hint := fmt.Sprintf(
			"Tools %s have no derivable builtin permission keys, so an empty permissions list cannot work: the "+
				"Bot would be unable to invoke any of them. Pass the exact permissions these tools need (call "+
				"list_permissions {\"action\":\"list_permissions\"} to find the keys) or drop the tools.",
			joinOr(tools, "in the request"))
		return hint, ownerNext(toolsurface.ActionListPermissions, map[string]any{})

	case strings.Contains(message, "permissions is empty"):
		tools := stringSliceExtra(extra, "tools")
		keys := stringSliceExtra(extra, "permissions")
		hint := fmt.Sprintf(
			"permissions is explicitly empty while tools %s are declared, so the Bot would be unable to invoke any "+
				"tool. Pass permissions including %s (create_bot/update_bot {\"permissions\":[...]}) or drop the "+
				"offending tools.", joinOr(tools, "the declared tools"), joinOr(keys, "the tools' required keys"))
		return hint, ownerNext(toolsurface.ActionListPermissions, map[string]any{})

	case strings.Contains(message, "outside the builtin permission catalog"):
		hint := fmt.Sprintf(
			"Tool %q has no derivable builtin permission key, so it must be covered by an explicit permissions "+
				"list or removed. Add the key this tool needs to permissions (list_permissions "+
				"{\"action\":\"list_permissions\"} shows the catalog) or drop %q from tools.", toolName, toolName)
		return hint, ownerNext(toolsurface.ActionListPermissions, map[string]any{})

	case strings.Contains(message, "incoherent bot harness"):
		unusable := stringSliceExtra(extra, "unusableTools")
		missing := stringSliceExtra(extra, "missingPermissions")
		pairs := toolKeyPairs(unusable, missing)
		hint := fmt.Sprintf(
			"Declared tools require permission keys that are not in the requested permissions, so the Bot could "+
				"see them but never invoke them. Tool -> required key: %s. Add the missing keys to permissions (they "+
				"must also be in the caller's own grants) or remove the tools. list_permissions {\"held\":true} shows "+
				"which keys the caller can grant.", pairs)
		return hint, ownerNext(toolsurface.ActionListPermissions, map[string]any{"held": true})

	case strings.Contains(message, "shares profile"):
		hint := fmt.Sprintf(
			"bot %q shares its profile/account with another identity, so update_bot cannot replace the account's "+
				"grants without revoking theirs. No grant was written. Give the Bot a dedicated account by creating "+
				"it with create_bot, or change grants through the identity API.", botID)
		return hint, ownerNext(toolsurface.ActionListBots, map[string]any{"includeArchived": true})

	case strings.Contains(message, "invalid team bot"):
		hint := "The TeamBot document is invalid: " + firstLine(message) + ". Each roster seat needs an existing " +
			"botId and role captain/member, at least one captain is required, and name/mission must be non-empty. " +
			"list_bots {\"includeArchived\":true} resolves botIds."
		return hint, ownerNext(toolsurface.ActionListBots, map[string]any{"includeArchived": true})

	case strings.Contains(message, "every roster member is unusable"):
		members := memberDiagnosticsExtra(extra)
		hint := "Every roster member is unusable, so the team could not do any work. Per member: " +
			memberDiagnosticsHint(members) + ". Grant each member the missing keys with update_bot " +
			"{\"action\":\"update_bot\",\"botId\":\"<member>\",\"tools\":[...],\"permissions\":[...]} (the caller " +
			"must hold them too) or seat a capable Bot. list_permissions {\"held\":true} shows what can be granted."
		next := ownerNext(toolsurface.ActionListPermissions, map[string]any{"held": true})
		if len(members) > 0 {
			next = ownerNext(toolsurface.ActionUpdateBot, map[string]any{"botId": members[0].BotID})
		}
		return hint, next

	case strings.Contains(message, "botId is required"):
		return "botId is required: update_bot/archive_bot address an existing Bot by its handle. Call list_bots " +
			"{\"action\":\"list_bots\",\"includeArchived\":true} to get it.", ownerNext(toolsurface.ActionListBots, map[string]any{"includeArchived": true})

	case strings.Contains(message, "teamBotId is required"):
		return "teamBotId is required: update_team/archive_team address an existing team by its handle. Call " +
			"list_teams {\"action\":\"list_teams\",\"includeArchived\":true} to get it.", ownerNext(toolsurface.ActionListTeams, map[string]any{"includeArchived": true})

	case strings.Contains(message, "roster is required"):
		return "A roster is required when the caller is not a Bot session: pass roster:[{botId, role}] with at " +
			"least one captain. list_bots {\"includeArchived\":true} resolves botIds.", ownerNext(toolsurface.ActionListBots, map[string]any{"includeArchived": true})

	case strings.Contains(message, "name is required"):
		return "name is required: pass a non-empty display name, e.g. create_bot {\"action\":\"create_bot\"," +
			"\"name\":\"Research Bot\"} or create_team {\"action\":\"create_team\",\"name\":\"Research Team\"," +
			"\"mission\":\"...\"}.", ownerNext(toolsurface.ActionCreateBot, map[string]any{"name": "Research Bot"})

	case strings.Contains(message, "providerId and modelId"):
		return "Pass providerId and modelId together, or omit both to inherit the caller Bot's default model. " +
			"Example: create_bot {\"action\":\"create_bot\",\"name\":\"Research Bot\",\"providerId\":\"<provider>\"," +
			"\"modelId\":\"<model>\"}.", ownerNext(toolsurface.ActionCreateBot, map[string]any{"name": "Research Bot"})

	case strings.Contains(message, "not valid JSON"):
		return "The arguments MUST be a JSON object with an action field; see the tool description for per-action " +
			"examples.", ownerNext(toolsurface.ActionListBots, map[string]any{})

	case strings.Contains(message, "invalid bot"):
		return "The Bot document is invalid: " + firstLine(message) + ". Fix the named field and retry; the tool " +
			"description lists every action's accepted fields.", nil

	default:
		return "invalid_arguments: " + firstLine(message) + ". Fix the named argument and retry; the tool " +
			"description lists every owner action and its accepted fields.", nil
	}
}

// ownerSuccessFeedback builds the success contract: what changed plus the
// effective values the model can self-confirm.
func ownerSuccessFeedback(hint string, changed []string, values map[string]any) toolsurface.ToolFeedback {
	if changed == nil {
		changed = []string{}
	}
	return toolsurface.ToolFeedback{
		Hint:  hint,
		State: &toolsurface.ToolState{Changed: changed, Values: values},
	}
}

// ownerHarnessFeedbackExtra carries the structured coherence facts (which tools
// are unusable and which keys are missing) so the hint can name both sides.
func ownerHarnessFeedbackExtra(harness botteam.Harness, botID string) map[string]any {
	unusable, missing, _ := botteam.CheckToolPermissionCoherence(harness.Tools, harness.Context.Permissions)
	return map[string]any{
		"botId": botID, "unusableTools": unusable, "missingPermissions": missing,
	}
}

// sameStringSlice compares two string slices element-wise. Stored tool lists and
// permission sets are normalized/sorted by the domain layer.
func sameStringSlice(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

// sameRoster compares two roster slices element-wise. RosterEntry has only
// comparable fields.
func sameRoster(left, right []botteam.RosterEntry) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

// ownerNext builds one follow-up invocation with the action field included in
// its example arguments.
func ownerNext(action string, example map[string]any) *toolsurface.ToolNextAction {
	args := make(map[string]any, len(example)+1)
	for key, value := range example {
		args[key] = value
	}
	args["action"] = action
	return toolsurface.NextAction(toolsurface.Owner, action, args)
}

// nearestPermissionKeys returns up to limit catalog keys closest to unknown.
// The catalog is the only source: a nearest suggestion can never invent a key.
// Candidates sharing the unknown key's domain prefix (the text before the first
// dot) are preferred, so a `file.*` typo suggests file keys rather than an
// equally-distant key from another domain.
func nearestPermissionKeys(unknown string, limit int) []string {
	unknown = strings.TrimSpace(unknown)
	if unknown == "" || limit <= 0 {
		return nil
	}
	prefix := ""
	if index := strings.IndexByte(unknown, '.'); index > 0 {
		prefix = strings.ToLower(unknown[:index])
	}
	type candidate struct {
		key      string
		distance int
	}
	collect := func(sameDomain bool) []candidate {
		candidates := make([]candidate, 0, len(access.All()))
		for _, spec := range access.All() {
			if sameDomain {
				keyPrefix := spec.Key
				if index := strings.IndexByte(keyPrefix, '.'); index > 0 {
					keyPrefix = keyPrefix[:index]
				}
				if !strings.EqualFold(keyPrefix, prefix) {
					continue
				}
			}
			candidates = append(candidates, candidate{
				key:      spec.Key,
				distance: permissionDistance(strings.ToLower(unknown), strings.ToLower(spec.Key)),
			})
		}
		return candidates
	}
	candidates := collect(true)
	if len(candidates) == 0 {
		candidates = collect(false)
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].distance != candidates[j].distance {
			return candidates[i].distance < candidates[j].distance
		}
		return candidates[i].key < candidates[j].key
	})
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	out := make([]string, 0, len(candidates))
	for _, item := range candidates {
		out = append(out, item.key)
	}
	return out
}

// permissionDistance is the Levenshtein edit distance between two keys. Keys
// are short, so the quadratic table is negligible.
func permissionDistance(a, b string) int {
	left, right := []rune(a), []rune(b)
	previous := make([]int, len(right)+1)
	for index := range previous {
		previous[index] = index
	}
	for i := 1; i <= len(left); i++ {
		current := make([]int, len(right)+1)
		current[0] = i
		for j := 1; j <= len(right); j++ {
			cost := 1
			if left[i-1] == right[j-1] {
				cost = 0
			}
			current[j] = min(previous[j]+1, current[j-1]+1, previous[j-1]+cost)
		}
		previous = current
	}
	return previous[len(right)]
}

// toolKeyPairs renders "tool -> key1, key2" for the coherence hint.
func toolKeyPairs(tools, missing []string) string {
	missingSet := make(map[string]bool, len(missing))
	for _, key := range missing {
		missingSet[key] = true
	}
	parts := make([]string, 0, len(tools))
	for _, tool := range tools {
		keys := botteam.ToolRequiredKeys(tool)
		needed := make([]string, 0, len(keys))
		for _, key := range keys {
			if len(missingSet) == 0 || missingSet[key] {
				needed = append(needed, key)
			}
		}
		if len(needed) == 0 && len(keys) == 0 {
			parts = append(parts, tool+" -> (no builtin key; pass its key explicitly)")
			continue
		}
		if len(needed) > 0 {
			parts = append(parts, tool+" -> "+strings.Join(needed, ", "))
		}
	}
	if len(parts) == 0 {
		return "see missingPermissions"
	}
	return strings.Join(parts, "; ")
}

// memberDiagnosticsHint renders each roster member's unusable tools and missing
// keys for the all-unusable refusal.
func memberDiagnosticsHint(members []teamMemberDiagnostic) string {
	if len(members) == 0 {
		return "no member diagnostics"
	}
	parts := make([]string, 0, len(members))
	for _, member := range members {
		detail := member.BotID + ": "
		switch {
		case len(member.UnusableTools) == 0 && len(member.MissingPermissions) == 0:
			detail += "no declared tools"
		default:
			detail += "unusable tools [" + strings.Join(member.UnusableTools, ", ") + "]"
			if len(member.MissingPermissions) > 0 {
				detail += ", missing permissions [" + strings.Join(member.MissingPermissions, ", ") + "]"
			}
		}
		parts = append(parts, detail)
	}
	return strings.Join(parts, "; ")
}

func memberDiagnosticsExtra(extra map[string]any) []teamMemberDiagnostic {
	switch members := extra["members"].(type) {
	case []teamMemberDiagnostic:
		return members
	case *[]teamMemberDiagnostic:
		if members != nil {
			return *members
		}
	}
	return nil
}

func stringExtra(extra map[string]any, key string) string {
	if extra == nil {
		return ""
	}
	value, _ := extra[key].(string)
	return strings.TrimSpace(value)
}

func stringSliceExtra(extra map[string]any, key string) []string {
	if extra == nil {
		return nil
	}
	switch values := extra[key].(type) {
	case []string:
		return append([]string(nil), values...)
	case []any:
		out := make([]string, 0, len(values))
		for _, value := range values {
			if text, ok := value.(string); ok {
				out = append(out, text)
			}
		}
		return out
	}
	return nil
}

func joinOr(values []string, fallback string) string {
	if len(values) == 0 {
		return fallback
	}
	return strings.Join(values, ", ")
}

func firstLine(message string) string {
	message = strings.TrimSpace(message)
	if index := strings.IndexByte(message, '\n'); index >= 0 {
		return message[:index]
	}
	return message
}
