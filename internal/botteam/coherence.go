package botteam

import (
	"fmt"
	"sort"
	"strings"
)

// Permission keys duplicated here so the domain layer does not import access.
// They are the same string values the access registry uses; the drift guard in
// coherence_test.go pins every row against internal/toolsurface's runtime
// catalog so the two cannot drift.
const (
	KeyShellExec           = "shell.exec"
	KeyFileRead            = "file.read"
	KeyFileWrite           = "file.write"
	KeyMCPUse              = "mcp.use"
	KeySkillRead           = "skill.read"
	KeySkillManage         = "skill.manage"
	KeyTaskRead            = "task.read"
	KeyTaskWrite           = "task.write"
	KeyBotInvoke           = "bot.invoke"
	KeyApprovalRead        = "approval.read"
	KeyApprovalWrite       = "approval.write"
	KeyNotificationRead    = "notification.read"
	KeyNotificationWrite   = "notification.write"
	KeyPluginInvoke        = "plugin.invoke"
	KeyPluginLifecycleAdd  = "plugin.lifecycle.install"
	KeyPluginLifecycleDrop = "plugin.lifecycle.uninstall"
)

// ToolPermission is one (tool, action) -> required permission key declaration.
// It mirrors the runtime tool surface catalog so the domain layer can reason
// about tool/permission coherence without importing the tool layer.
type ToolPermission struct {
	Tool   string
	Action string
	Key    string
}

// toolPermissionCatalog is the domain-side copy of the runtime catalog. An
// aggregate tool lists every one of its actions so "declared capability"
// expands to all its keys; a single-action tool has an empty Action.
var toolPermissionCatalog = []ToolPermission{
	{Tool: "bash", Action: "run", Key: KeyShellExec},
	{Tool: "bash", Action: "jobs", Key: KeyShellExec},
	{Tool: "bash", Action: "checkpoint", Key: KeyFileWrite},
	{Tool: "bash", Action: "decide", Key: KeyShellExec},

	{Tool: "read", Key: KeyFileRead},
	{Tool: "write", Key: KeyFileWrite},
	{Tool: "edit", Key: KeyFileWrite},

	{Tool: "mcp", Action: "list", Key: KeyMCPUse},
	{Tool: "mcp", Action: "describe", Key: KeyMCPUse},
	{Tool: "mcp", Action: "call", Key: KeyMCPUse},

	{Tool: "skills", Action: "ls", Key: KeySkillRead},
	{Tool: "skills", Action: "view", Key: KeySkillRead},
	{Tool: "skills", Action: "manage", Key: KeySkillManage},
	{Tool: "skills", Action: "sources", Key: KeySkillManage},

	{Tool: "tasks", Action: "create", Key: KeyTaskWrite},
	{Tool: "tasks", Action: "update", Key: KeyTaskWrite},
	{Tool: "tasks", Action: "attach", Key: KeyTaskWrite},
	{Tool: "tasks", Action: "detach", Key: KeyTaskWrite},
	{Tool: "tasks", Action: "close", Key: KeyTaskWrite},
	{Tool: "tasks", Action: "note", Key: KeyTaskWrite},
	{Tool: "tasks", Action: "list", Key: KeyTaskRead},
	{Tool: "tasks", Action: "show", Key: KeyTaskRead},

	{Tool: "agent", Action: "spawn", Key: KeyBotInvoke},
	{Tool: "agent", Action: "fork", Key: KeyBotInvoke},
	{Tool: "agent", Action: "resume", Key: KeyBotInvoke},
	{Tool: "agent", Action: "cancel", Key: KeyBotInvoke},
	{Tool: "agent", Action: "list", Key: KeyBotInvoke},
	{Tool: "agent", Action: "status", Key: KeyBotInvoke},

	{Tool: "approve", Action: "confirm", Key: KeyApprovalWrite},
	{Tool: "approve", Action: "prompt", Key: KeyApprovalRead},
	{Tool: "approve", Action: "choice", Key: KeyApprovalRead},

	{Tool: "notify", Action: "push", Key: KeyNotificationWrite},
	{Tool: "notify", Action: "ack", Key: KeyNotificationWrite},
	{Tool: "notify", Action: "list", Key: KeyNotificationRead},

	{Tool: "creation", Action: "catalog", Key: KeyPluginInvoke},
	{Tool: "creation", Action: "scaffold", Key: KeyPluginInvoke},
	{Tool: "creation", Action: "read", Key: KeyPluginInvoke},
	{Tool: "creation", Action: "write", Key: KeyPluginInvoke},
	{Tool: "creation", Action: "validate", Key: KeyPluginInvoke},
	{Tool: "creation", Action: "list", Key: KeyPluginInvoke},
	{Tool: "creation", Action: "install", Key: KeyPluginLifecycleAdd},
	{Tool: "creation", Action: "remove", Key: KeyPluginLifecycleDrop},
}

// ToolPermissionCatalog returns a copy of the domain tool→key catalog. It is
// exported for the drift guard that compares it with the runtime catalog.
func ToolPermissionCatalog() []ToolPermission {
	return append([]ToolPermission(nil), toolPermissionCatalog...)
}

// RequiredKey returns the permission key a tool/action needs, if declared. The
// fallback order matches the runtime registry: an exact (tool, action) entry,
// then the tool's single-action entry, then the tool's first declared key.
func RequiredKey(tool, action string) (string, bool) {
	tool = strings.TrimSpace(tool)
	action = strings.TrimSpace(action)
	for _, entry := range toolPermissionCatalog {
		if entry.Tool == tool && entry.Action == action {
			return entry.Key, true
		}
	}
	if action != "" {
		for _, entry := range toolPermissionCatalog {
			if entry.Tool == tool && entry.Action == "" {
				return entry.Key, true
			}
		}
	}
	for _, entry := range toolPermissionCatalog {
		if entry.Tool == tool {
			return entry.Key, true
		}
	}
	return "", false
}

// ToolRequiredKeys returns every key a declared tool needs, across all of its
// actions (an aggregate tool expands to every action key). Sorted and unique.
func ToolRequiredKeys(tool string) []string {
	tool = strings.TrimSpace(tool)
	seen := make(map[string]bool)
	out := make([]string, 0, 2)
	for _, entry := range toolPermissionCatalog {
		if entry.Tool != tool || seen[entry.Key] {
			continue
		}
		seen[entry.Key] = true
		out = append(out, entry.Key)
	}
	sort.Strings(out)
	return out
}

// ToolPermissionKeys returns the union of required keys for a set of tools,
// sorted and de-duplicated. A tool outside the catalog needs no extra key.
func ToolPermissionKeys(tools []string) []string {
	seen := make(map[string]bool)
	out := make([]string, 0)
	for _, raw := range tools {
		for _, key := range ToolRequiredKeys(raw) {
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, key)
		}
	}
	sort.Strings(out)
	return out
}

// CheckToolPermissionCoherence reports which declared tools are unusable
// because the caller does not hold one of the required permission keys, and
// which keys are missing. A tool outside the builtin catalog (a
// plugin-published, media or owner tool) is not flagged: its key is resolved by
// the runtime authorizer at call time, not by this builtin derivation. The
// result order follows the declared tools; missing keys are sorted.
func CheckToolPermissionCoherence(tools, permissions []string) (unusable []string, missing []string, err error) {
	held := make(map[string]bool, len(permissions))
	for _, raw := range permissions {
		key := strings.TrimSpace(raw)
		if key == "" {
			continue
		}
		held[key] = true
	}
	seenMissing := make(map[string]bool)
	for _, raw := range tools {
		tool := strings.TrimSpace(raw)
		if tool == "" {
			continue
		}
		absent := 0
		for _, key := range ToolRequiredKeys(tool) {
			if held[key] {
				continue
			}
			absent++
			if !seenMissing[key] {
				seenMissing[key] = true
				missing = append(missing, key)
			}
		}
		if absent > 0 {
			unusable = append(unusable, tool)
		}
	}
	sort.Strings(missing)
	return unusable, missing, nil
}

// CoherenceError renders the missing keys as a stable error.
func CoherenceError(missing []string) error {
	if len(missing) == 0 {
		return nil
	}
	return fmt.Errorf("missing permissions: %s", strings.Join(missing, ", "))
}
