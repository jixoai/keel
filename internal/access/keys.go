package access

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Permission keys. They are the only permission vocabulary in the product:
// an HTTP route, tool, CLI subcommand or UI action names one of these keys and
// nothing else (design §3.1, L7). Keys are coarse `domain.action` names with a
// small high-risk refinement in the secret/plugin/account domains.
const (
	// Sessions.
	KeySessionRead   = "session.read"
	KeySessionWrite  = "session.write"
	KeySessionDelete = "session.delete"
	// KeySessionShare is separate from session.write so an editor cannot
	// re-share a session (widening access); sharing needs the owner relation.
	KeySessionShare = "session.share"
	// KeySessionFreeze is the high-risk read-only lock. It is deliberately
	// separate from session.write: holding write (or tenant-wide scope) never
	// implies freeze authority, and the owner relation is always required.
	KeySessionFreeze = "session.freeze"
	// KeySessionPin is the account-scoped pin/reorder action. It is a
	// resource-scoped read action: a caller may only pin a session it can see.
	KeySessionPin = "session.pin"

	// Projects (change keel-work-ia). Project membership is explicit data, not
	// a permission relation, so these are tenant-level actions.
	KeyProjectRead   = "project.read"
	KeyProjectManage = "project.manage"

	// Roles and profiles. Role is identity/soul only and never grants a
	// permission; these keys govern editing the documents, not authority.
	KeyRoleRead      = "role.read"
	KeyRoleManage    = "role.manage"
	KeyProfileRead   = "profile.read"
	KeyProfileManage = "profile.manage"

	// Bots.
	KeyBotRead   = "bot.read"
	KeyBotCreate = "bot.create"
	KeyBotManage = "bot.manage"
	KeyBotBind   = "bot.bind"
	// KeyBotInvoke is the capability-authorization boundary (L2/L13): the
	// caller may drive the Bot, which then acts with its own permissions.
	KeyBotInvoke = "bot.invoke"

	// Team bots.
	KeyTeamBotRead   = "team_bot.read"
	KeyTeamBotManage = "team_bot.manage"

	// Triggers (scheduled/webhook/unattended entry points).
	KeyTriggerRead   = "trigger.read"
	KeyTriggerManage = "trigger.manage"

	// Plugins. The lifecycle actions are the high-risk refinement; there is no
	// coarse plugin.install/uninstall key that could bypass them.
	KeyPluginRead               = "plugin.read"
	KeyPluginInvoke             = "plugin.invoke"
	KeyPluginLifecycleInstall   = "plugin.lifecycle.install"
	KeyPluginLifecycleEnable    = "plugin.lifecycle.enable"
	KeyPluginLifecycleDisable   = "plugin.lifecycle.disable"
	KeyPluginLifecycleUninstall = "plugin.lifecycle.uninstall"

	// Model configuration and model use. model.invoke is the action of asking a
	// configured model to produce an answer (the decision/media ask surfaces);
	// it is separate from model.configure so a caller can use a model without
	// being able to replace its provider credentials.
	KeyModelRead      = "model.read"
	KeyModelConfigure = "model.configure"
	KeyModelInvoke    = "model.invoke"

	// KeyCUConfigure is the owner.configure_cu capability (change
	// keel-cu-ownerbot-team). It initializes the computer-use workspace
	// (Keel model/team configuration plus the Desk App Profile defaults); it is
	// tenant-level because the workspace is deployment configuration, not a
	// per-resource action, and it never grants CU execution (that stays behind
	// the approved computer-use tool surface).
	KeyCUConfigure = "cu.configure"

	// Application discovery and tenant quota. These are tenant-level reads: they
	// carry no resource relation and no tenant data beyond the caller's own
	// deployment surface.
	KeyAppRead = "app.read"

	// Self-update (the local product's Settings → About → 更新 surface). The
	// manage key replaces the running binary, so it is critical and tenant
	// scope only.
	KeyUpdateRead   = "update.read"
	KeyUpdateManage = "update.manage"

	// Files (tenant blob storage). Files have no ReBAC tuples of their own; the
	// key is tenant-scoped and the blob store carries the tenant predicate.
	KeyFileRead  = "file.read"
	KeyFileWrite = "file.write"
	// KeyFileFetch is the outbound-URL fetch action: it writes a blob from a
	// server-side download, so it is a separate high-risk key and never implied
	// by file.write.
	KeyFileFetch = "file.fetch"

	// Media gateway capabilities. media.read is discovery; media.invoke spends
	// the deployment's provider credential.
	KeyMediaRead   = "media.read"
	KeyMediaInvoke = "media.invoke"

	// MCP servers and apps. mcp.read is discovery/state; mcp.use executes an app
	// bridge action (tools/call, resources/read, ui/message, context).
	KeyMCPRead = "mcp.read"
	KeyMCPUse  = "mcp.use"

	// Skills library. The settings surface owns the writes; skill.read is the
	// list/detail projection.
	KeySkillRead   = "skill.read"
	KeySkillManage = "skill.manage"

	// Notifications. The list is tenant-scoped at the key level and filtered to
	// the caller's visible sessions in the handler; the write half covers both
	// the ack and the Web Push device management surface (#349 stage 4), which is
	// why its display description names more than "ack".
	KeyNotificationRead  = "notification.read"
	KeyNotificationWrite = "notification.write"

	// Model tool actions. These are the runtime tool surface's own keys: the
	// session is the resource, so a key alone never reaches another account's
	// sandbox, task cards or approval queue. A4.2b1.
	KeyShellExec = "shell.exec"
	// KeyShellExecPolicy authorizes reading and writing executable policy
	// documents (change keel-bash-host-exec, #621). It is separate from
	// shell.exec: shell.exec gates whether bash may run at all, while this key
	// governs host-executable policy documents and never authorizes a shell run.
	// It is tenant-level (no resource relation), high risk.
	KeyShellExecPolicy = "shell.exec.policy"
	KeyTaskRead        = "task.read"
	KeyTaskWrite       = "task.write"
	KeyApprovalRead    = "approval.read"
	KeyApprovalWrite   = "approval.write"
	KeyDecisionAsk     = "decision.ask"
	// KeyVisionGround is the visual grounding tool (change
	// keel-cu-ownerbot-team, task 4.2a). It reads one screen frame and spends a
	// configured vision provider credential, so it is a resource-scoped tool
	// action like decision.ask, never implied by media.invoke/model.invoke.
	KeyVisionGround = "vision.ground"

	// KeyBrowserUse is the model-facing `browser` tool (change
	// keel-model-browser-tool). It drives a real logged-in browser profile:
	// navigation, form fills and uploads/downloads are side effects, and read
	// commands require an open lease on that profile, so one key covers all 15
	// BrowserPort commands. It is tenant-level (the profile binding is derived
	// from the trusted account principal, not a Keel resource with relation
	// tuples) and high risk.
	KeyBrowserUse = "browser.use"

	// Secrets. Reads are split so metadata can be shown without exposing the
	// value; there is no coarse secret.read that would include both.
	KeySecretReadMetadata = "secret.read.metadata"
	KeySecretReadValue    = "secret.read.value"
	KeySecretWrite        = "secret.write"

	// Accounts. Credential reset and permission grant are separated from
	// ordinary account edits because both are privilege operations.
	KeyAccountRead            = "account.read"
	KeyAccountManage          = "account.manage"
	KeyAccountCredentialReset = "account.credential.reset"
	KeyAccountPermissionGrant = "account.permission.grant"

	// Permission groups.
	KeyPermissionRead   = "permission.read"
	KeyPermissionManage = "permission.manage"

	// Audit trail.
	KeyAuditRead = "audit.read"

	// Sandbox (change keel-sandbox). A sandbox is a tenant-scoped external
	// device view, not the session's own sandbox: read lists definitions,
	// manage maps host directories and edits rules, run executes inside the
	// device. They are tenant-level in the slice without per-sandbox relation
	// tuples; reference passing adds the resource-scoped refinement later.
	KeySandboxRead   = "sandbox.read"
	KeySandboxManage = "sandbox.manage"
	KeySandboxRun    = "sandbox.run"

	// Devices (change keel-work-ia slice C; issue #195 Q1). A device is the SSH
	// transport target the sandbox plane is eventually built on. read lists
	// devices; manage adds one (which records a reachability fact) and re-probes.
	// They are tenant-level: a device is not a session or project resource.
	KeyDeviceRead   = "device.read"
	KeyDeviceManage = "device.manage"

	// Board (change keel-board-v1, Phase 1). read/write are resource-scoped
	// against a board channel's viewer/editor relation; manage is the
	// tenant-level administration key (channel metadata, sync entries, audit,
	// projection operations). manage implies read and write on the board
	// surface but never bypasses a channel relation.
	KeyBoardRead   = "board.read"
	KeyBoardWrite  = "board.write"
	KeyBoardManage = "board.manage"

	// Lens domain actions (change keel-lens-domain-keys). These name what an
	// account may do in Lens's own data domains; Keel stores no source account,
	// bid project or report, and declares no relation tuples for them, so every
	// key here is a tenant-level action. Each key is independent: a read grant
	// never authorizes a manage/collect/probe action in another domain, and
	// report.handoff never follows from report.read/signoff/publish.
	KeySourceRead    = "source.read"
	KeySourceManage  = "source.manage"
	KeyBidRead       = "bid.read"
	KeyBidManage     = "bid.manage"
	KeyReportHandoff = "report.handoff"

	// Reports (change keel-report-signoff-publish-permissions). Internal
	// sign-off and external publication are deliberately two keys: granting the
	// internal act must never hand over the outward one. Neither has a Keel
	// resource relation (the report belongs to the consuming product, Lens), so
	// both are tenant-level actions. ReportRead (change keel-report-read-key) is
	// a third, separate key: seeing a report must not imply approving or
	// publishing it.
	KeyReportRead    = "report.read"
	KeyReportSignoff = "report.signoff"
	KeyReportPublish = "report.publish"
)

// Risk classifies how dangerous a key is. The UI uses it to add friction to a
// grant; the engine itself treats every key equally.
type Risk string

// Risk levels.
const (
	RiskNormal   Risk = "normal"
	RiskHigh     Risk = "high"
	RiskCritical Risk = "critical"
)

// ValidRisk reports whether risk is a known risk level.
func ValidRisk(risk Risk) bool {
	switch risk {
	case RiskNormal, RiskHigh, RiskCritical:
		return true
	}
	return false
}

// KeySpec is the metadata of one permission key. It is the single source of
// truth for the key's domain, display name, risk, required resource relation
// and the scopes a grant may use. A4 builds UI matrices and route tables from
// this, never from a second list.
type KeySpec struct {
	// Key is the `domain.action` token.
	Key string
	// Domain is the first key segment.
	Domain string
	// DisplayName is the human-readable label.
	DisplayName string
	// Risk is normal, high or critical.
	Risk Risk
	// Relation is the resource relation an action requires; RelationNone means
	// the key is a tenant-level action with no per-resource relation.
	Relation Relation
	// AllowedScopes is the closed set of scopes a grant for this key may use.
	AllowedScopes []Scope
}

// RequiresRelation reports whether the key is resource-scoped.
func (s KeySpec) RequiresRelation() bool { return s.Relation != RelationNone }

// AllowsScope reports whether a grant for this key may use scope.
func (s KeySpec) AllowsScope(scope Scope) bool {
	for _, allowed := range s.AllowedScopes {
		if allowed == scope {
			return true
		}
	}
	return false
}

func (s KeySpec) clone() KeySpec {
	s.AllowedScopes = append([]Scope(nil), s.AllowedScopes...)
	return s
}

// ErrUnknownKey marks a permission key that is not in the registry.
var ErrUnknownKey = errors.New("access: unknown permission key")

// permissionKeyPattern is the key grammar: lowercase dot-separated segments,
// at least domain.action. It matches internal/botteam's structural check; the
// registry is the authority on which keys exist.
var permissionKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$`)

// resourceScopes is the scope set of a key that is checked against a resource
// relation.
var resourceScopes = []Scope{ScopeOwn, ScopeTeam, ScopeTenant, ScopeAll}

// tenantScopes is the scope set of a tenant-level key. Such a key has no
// resource to establish ownership or team reach, so own/team would be
// meaningless; the self-check rejects them.
var tenantScopes = []Scope{ScopeTenant, ScopeAll}

// key builds one catalog entry, deriving the domain from the key's first
// segment and copying the scope slice so no caller can mutate the catalog.
func key(name, displayName string, risk Risk, relation Relation, scopes ...Scope) KeySpec {
	domain := name
	if index := strings.IndexByte(name, '.'); index >= 0 {
		domain = name[:index]
	}
	return KeySpec{
		Key:           name,
		Domain:        domain,
		DisplayName:   displayName,
		Risk:          risk,
		Relation:      relation,
		AllowedScopes: append([]Scope(nil), scopes...),
	}
}

// keyCatalog is the initial permission catalog. It is ordered by domain for
// reviewability; All() sorts defensively.
//
// The catalog covers the acceptance surface: sessions, roles, profiles, bots,
// team bots, triggers, plugins, models, secrets, accounts, permission groups
// and audit. It deliberately has no coarse secret.read or
// plugin.install/uninstall: the refined keys are the enforcement point, so a
// UI cannot grant a weaker key and then reach the stronger action.
var keyCatalog = []KeySpec{
	// Sessions.
	key(KeySessionRead, "Read sessions", RiskNormal, RelationForAction(ActionRead), resourceScopes...),
	key(KeySessionWrite, "Write sessions", RiskNormal, RelationForAction(ActionWrite), resourceScopes...),
	key(KeySessionDelete, "Delete sessions", RiskHigh, RelationForAction(ActionDelete), resourceScopes...),
	key(KeySessionShare, "Share sessions", RiskHigh, RelationForAction(ActionManage), resourceScopes...),
	// Freeze is owner-bound high-risk state: never implied by session.write.
	key(KeySessionFreeze, "Freeze sessions", RiskHigh, RelationForAction(ActionManage), resourceScopes...),
	// Pinning is account-scoped, but the session must still be visible to the
	// caller: the resource relation is read.
	key(KeySessionPin, "Pin sessions", RiskNormal, RelationForAction(ActionRead), resourceScopes...),

	// Projects (change keel-work-ia). Membership is data, not a relation, so
	// read/manage are tenant-level keys.
	key(KeyProjectRead, "Read projects", RiskNormal, RelationNone, tenantScopes...),
	key(KeyProjectManage, "Manage projects", RiskHigh, RelationNone, tenantScopes...),

	// Roles and profiles.
	key(KeyRoleRead, "Read roles", RiskNormal, RelationNone, tenantScopes...),
	key(KeyRoleManage, "Manage roles", RiskHigh, RelationNone, tenantScopes...),
	key(KeyProfileRead, "Read profiles", RiskNormal, RelationNone, tenantScopes...),
	key(KeyProfileManage, "Manage profiles", RiskHigh, RelationNone, tenantScopes...),

	// Bots.
	key(KeyBotRead, "Read bots", RiskNormal, RelationForAction(ActionRead), resourceScopes...),
	key(KeyBotCreate, "Create bots", RiskNormal, RelationForAction(ActionCreate), tenantScopes...),
	key(KeyBotManage, "Manage bots", RiskHigh, RelationForAction(ActionManage), resourceScopes...),
	key(KeyBotBind, "Bind bot profile and harness", RiskHigh, RelationForAction(ActionManage), resourceScopes...),
	key(KeyBotInvoke, "Invoke bots", RiskCritical, RelationForAction(ActionInvoke), resourceScopes...),

	// Team bots. A TeamBot is a resource, never a permission subject (L12).
	key(KeyTeamBotRead, "Read team bots", RiskNormal, RelationForAction(ActionRead), resourceScopes...),
	key(KeyTeamBotManage, "Manage team bots", RiskHigh, RelationForAction(ActionManage), resourceScopes...),

	// Triggers.
	key(KeyTriggerRead, "Read triggers", RiskNormal, RelationForAction(ActionRead), resourceScopes...),
	key(KeyTriggerManage, "Manage triggers", RiskHigh, RelationForAction(ActionManage), resourceScopes...),

	// Plugins.
	key(KeyPluginRead, "Read plugins", RiskNormal, RelationNone, tenantScopes...),
	key(KeyPluginInvoke, "Invoke plugin actions", RiskHigh, RelationNone, tenantScopes...),
	key(KeyPluginLifecycleInstall, "Install plugins", RiskCritical, RelationNone, tenantScopes...),
	key(KeyPluginLifecycleEnable, "Enable plugins", RiskCritical, RelationNone, tenantScopes...),
	key(KeyPluginLifecycleDisable, "Disable plugins", RiskCritical, RelationNone, tenantScopes...),
	key(KeyPluginLifecycleUninstall, "Uninstall plugins", RiskCritical, RelationNone, tenantScopes...),

	// Model configuration.
	key(KeyModelRead, "Read model configuration", RiskNormal, RelationNone, tenantScopes...),
	key(KeyModelConfigure, "Configure models", RiskHigh, RelationNone, tenantScopes...),
	key(KeyModelInvoke, "Invoke configured models", RiskHigh, RelationNone, tenantScopes...),

	// Computer-use workspace configuration. It writes the deployment's CU
	// baseline (models, team, ASR/TTS and Desk Profile defaults) but never
	// executes screen/input actions, so it is not shell.exec or a CU tool key.
	key(KeyCUConfigure, "Configure computer-use workspaces", RiskHigh, RelationNone, tenantScopes...),

	// Application discovery and quota.
	key(KeyAppRead, "Read application capabilities", RiskNormal, RelationNone, tenantScopes...),

	// Self-update. The read half polls status/progress; the manage half replaces
	// the installed binary and changes the mirror/manifest.
	key(KeyUpdateRead, "Read update status", RiskNormal, RelationNone, tenantScopes...),
	key(KeyUpdateManage, "Install updates and change update settings", RiskCritical, RelationNone, tenantScopes...),

	// Files (tenant blob storage).
	key(KeyFileRead, "Read files", RiskNormal, RelationNone, tenantScopes...),
	key(KeyFileWrite, "Write files", RiskHigh, RelationNone, tenantScopes...),
	key(KeyFileFetch, "Fetch files from URLs", RiskHigh, RelationNone, tenantScopes...),

	// Media gateway.
	key(KeyMediaRead, "Read media capabilities", RiskNormal, RelationNone, tenantScopes...),
	key(KeyMediaInvoke, "Invoke media providers", RiskHigh, RelationNone, tenantScopes...),

	// MCP servers and apps.
	key(KeyMCPRead, "Read MCP servers and apps", RiskNormal, RelationNone, tenantScopes...),
	key(KeyMCPUse, "Use MCP app actions", RiskHigh, RelationNone, tenantScopes...),

	// Skills library.
	key(KeySkillRead, "Read skills", RiskNormal, RelationNone, tenantScopes...),
	key(KeySkillManage, "Manage skills", RiskHigh, RelationNone, tenantScopes...),

	// Notifications.
	key(KeyNotificationRead, "Read notifications", RiskNormal, RelationNone, tenantScopes...),
	key(KeyNotificationWrite, "Acknowledge notifications and manage push devices", RiskHigh, RelationNone, tenantScopes...),

	// Model tool actions. The resource is the session whose sandbox, task cards
	// or approval queue the tool touches; the relation is what keeps one
	// account's key from reaching another account's session data.
	key(KeyShellExec, "Execute shell commands", RiskHigh, RelationEditor, resourceScopes...),
	// Host executable policy documents (change keel-bash-host-exec, #621): read
	// and write the typed shell.host_exec permission policy; distinct from
	// shell.exec so a policy admin does not gain shell execution and a shell
	// runner does not gain policy edits.
	key(KeyShellExecPolicy, "Manage host execution policies", RiskHigh, RelationNone, tenantScopes...),
	key(KeyTaskRead, "Read task cards", RiskNormal, RelationViewer, resourceScopes...),
	key(KeyTaskWrite, "Write task cards", RiskNormal, RelationEditor, resourceScopes...),
	key(KeyApprovalRead, "Ask a human for input", RiskNormal, RelationViewer, resourceScopes...),
	key(KeyApprovalWrite, "Request human approvals", RiskHigh, RelationEditor, resourceScopes...),
	key(KeyDecisionAsk, "Ask decision models", RiskHigh, RelationViewer, resourceScopes...),
	key(KeyVisionGround, "Ground visual targets", RiskHigh, RelationViewer, resourceScopes...),
	// The model-facing browser tool (change keel-model-browser-tool): the
	// profile binding is account-scoped by trusted context, not a resource
	// relation, so the key is tenant-level like mcp.use/sandbox.run.
	key(KeyBrowserUse, "Use the browser", RiskHigh, RelationNone, tenantScopes...),

	// Secrets.
	key(KeySecretReadMetadata, "Read secret metadata", RiskNormal, RelationNone, tenantScopes...),
	key(KeySecretReadValue, "Read secret values", RiskCritical, RelationNone, tenantScopes...),
	key(KeySecretWrite, "Write secrets", RiskHigh, RelationNone, tenantScopes...),

	// Accounts.
	key(KeyAccountRead, "Read accounts", RiskNormal, RelationNone, tenantScopes...),
	key(KeyAccountManage, "Manage accounts", RiskHigh, RelationNone, tenantScopes...),
	key(KeyAccountCredentialReset, "Reset account credentials", RiskCritical, RelationNone, tenantScopes...),
	key(KeyAccountPermissionGrant, "Grant account permissions", RiskCritical, RelationNone, tenantScopes...),

	// Permission groups.
	key(KeyPermissionRead, "Read permission groups", RiskNormal, RelationNone, tenantScopes...),
	key(KeyPermissionManage, "Manage permission groups", RiskHigh, RelationNone, tenantScopes...),

	// Audit.
	key(KeyAuditRead, "Read the audit trail", RiskHigh, RelationNone, tenantScopes...),

	// Sandbox. A sandbox definition is tenant-global until reference passing
	// introduces per-sandbox relations; the keys therefore carry no relation.
	key(KeySandboxRead, "Read sandboxes", RiskNormal, RelationNone, tenantScopes...),
	key(KeySandboxManage, "Manage sandboxes", RiskHigh, RelationNone, tenantScopes...),
	key(KeySandboxRun, "Run sandbox commands", RiskHigh, RelationNone, tenantScopes...),

	// Devices. Adding a device records an outbound SSH target, so manage is
	// high risk; read is the list projection and carries no relation.
	key(KeyDeviceRead, "Read devices", RiskNormal, RelationNone, tenantScopes...),
	key(KeyDeviceManage, "Add and probe devices", RiskHigh, RelationNone, tenantScopes...),

	// Board. A channel is the resource for read/write; the relation vocabulary
	// is the existing viewer/editor/owner set on resource_type=board_channel.
	key(KeyBoardRead, "Read boards", RiskNormal, RelationForAction(ActionRead), resourceScopes...),
	key(KeyBoardWrite, "Write boards", RiskNormal, RelationForAction(ActionWrite), resourceScopes...),
	key(KeyBoardManage, "Manage board settings and sync", RiskHigh, RelationNone, tenantScopes...),

	// Lens data domains (change keel-lens-domain-keys). A source account, a bid
	// project and its analyses live in the consuming product (Lens), so Keel
	// holds no relation tuples for them and these are tenant-level actions. The
	// read halves cover the lists/probes/history/analysis views; the manage
	// halves cover creation plus the mutating verbs (probe, verify, revoke,
	// collect, use, health for sources; analyze, review, response draft for
	// bids). Each key is independent of every other key in the registry.
	key(KeySourceRead, "Read data sources", RiskNormal, RelationNone, tenantScopes...),
	key(KeySourceManage, "Manage data sources", RiskHigh, RelationNone, tenantScopes...),
	key(KeyBidRead, "Read bid projects", RiskNormal, RelationNone, tenantScopes...),
	key(KeyBidManage, "Manage bid projects", RiskNormal, RelationNone, tenantScopes...),

	// Reports. These are product actions on a report owned by the consuming
	// product (Lens); Keel stores no report and has no relation tuples for it.
	// Read is the visibility of a report; sign-off is the internal approval
	// (`awaiting_signoff → signed`); publish is the outward act
	// (`signed → published`) and is the higher-risk half, because it exposes the
	// result outside the organization. Handoff passes the report to an external
	// system after publication, so it is a second separate high-risk key: no
	// report key implies another. The four are independent: holding read does
	// not allow approving, publishing or handing off.
	key(KeyReportRead, "Read reports", RiskNormal, RelationNone, tenantScopes...),
	key(KeyReportSignoff, "Sign off reports", RiskHigh, RelationNone, tenantScopes...),
	key(KeyReportPublish, "Publish reports", RiskCritical, RelationNone, tenantScopes...),
	key(KeyReportHandoff, "Hand off reports", RiskHigh, RelationNone, tenantScopes...),
}

// registry is the key lookup index. It is built once from keyCatalog.
var registry = indexCatalog(keyCatalog)

func indexCatalog(specs []KeySpec) map[string]KeySpec {
	byKey := make(map[string]KeySpec, len(specs))
	for _, spec := range specs {
		byKey[spec.Key] = spec
	}
	return byKey
}

func init() {
	if err := SelfCheck(); err != nil {
		panic("access: permission registry self-check failed: " + err.Error())
	}
}

// Lookup returns the metadata of one key. The returned spec owns its scope
// slice, so a caller cannot mutate the registry.
func Lookup(key string) (KeySpec, bool) {
	spec, ok := registry[key]
	if !ok {
		return KeySpec{}, false
	}
	return spec.clone(), true
}

// All returns every key's metadata sorted by domain then key. The result is a
// copy.
func All() []KeySpec {
	out := make([]KeySpec, len(keyCatalog))
	for index, spec := range keyCatalog {
		out[index] = spec.clone()
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Domain != out[j].Domain {
			return out[i].Domain < out[j].Domain
		}
		return out[i].Key < out[j].Key
	})
	return out
}

// Keys returns every permission key sorted by domain then key.
func Keys() []string {
	specs := All()
	out := make([]string, len(specs))
	for index, spec := range specs {
		out[index] = spec.Key
	}
	return out
}

// ValidateKey reports whether key exists in the registry. An unknown key is an
// error; there is no wildcard and no implicit key.
func ValidateKey(key string) error {
	if _, ok := registry[key]; !ok {
		return fmt.Errorf("%w: %q", ErrUnknownKey, key)
	}
	return nil
}

// SelfCheck validates the registry's invariants: a non-empty catalog, unique
// keys, legal names, metadata present, and scopes consistent with whether the
// key is resource-scoped. It runs at package init; callers may also run it at
// startup for an explicit error.
func SelfCheck() error {
	if err := selfCheckCatalog(keyCatalog); err != nil {
		return err
	}
	if err := SelfCheckBuiltinGroups(); err != nil {
		return err
	}
	if len(registry) != len(keyCatalog) {
		return fmt.Errorf("registry has %d keys but the catalog has %d", len(registry), len(keyCatalog))
	}
	return nil
}

// selfCheckCatalog is the testable half of SelfCheck: it accepts a synthetic
// catalog so the failure modes can be exercised without corrupting the real
// registry.
func selfCheckCatalog(specs []KeySpec) error {
	if len(specs) == 0 {
		return errors.New("permission catalog is empty")
	}
	seen := make(map[string]int, len(specs))
	for index, spec := range specs {
		where := fmt.Sprintf("catalog[%d]", index)
		switch {
		case spec.Key == "":
			return fmt.Errorf("%s: key is empty", where)
		case !permissionKeyPattern.MatchString(spec.Key):
			return fmt.Errorf("%s: key %q must be lowercase dot-separated segments (domain.action)", where, spec.Key)
		case spec.Domain == "":
			return fmt.Errorf("%s (%s): domain is empty", where, spec.Key)
		case strings.SplitN(spec.Key, ".", 2)[0] != spec.Domain:
			return fmt.Errorf("%s (%s): domain %q is not the first key segment", where, spec.Key, spec.Domain)
		case strings.TrimSpace(spec.DisplayName) == "":
			return fmt.Errorf("%s (%s): display name is empty", where, spec.Key)
		case !ValidRisk(spec.Risk):
			return fmt.Errorf("%s (%s): unknown risk %q", where, spec.Key, spec.Risk)
		case spec.Relation != RelationNone && !ValidRelation(spec.Relation):
			return fmt.Errorf("%s (%s): unknown relation %q", where, spec.Key, spec.Relation)
		case len(spec.AllowedScopes) == 0:
			return fmt.Errorf("%s (%s): allowed scopes are empty", where, spec.Key)
		}
		if previous, duplicate := seen[spec.Key]; duplicate {
			return fmt.Errorf("%s: duplicate key %q (already at catalog[%d])", where, spec.Key, previous)
		}
		seen[spec.Key] = index

		scopeSeen := make(map[Scope]bool, len(spec.AllowedScopes))
		for _, scope := range spec.AllowedScopes {
			if !ValidScope(scope) {
				return fmt.Errorf("%s (%s): unknown scope %q", where, spec.Key, scope)
			}
			if scopeSeen[scope] {
				return fmt.Errorf("%s (%s): duplicate scope %q", where, spec.Key, scope)
			}
			scopeSeen[scope] = true
		}
		if spec.Relation == RelationNone && (scopeSeen[ScopeOwn] || scopeSeen[ScopeTeam]) {
			return fmt.Errorf("%s (%s): a key without a resource relation cannot allow own/team scope", where, spec.Key)
		}
	}
	return nil
}
