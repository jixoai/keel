package harnessext

// keel.skills: the plugin behind the skill library (manifest:
// internal/pluginpkg/builtin/keel.skills.yaml).
//
// The plugin boundary rule is the same one keel.tasks follows: the model-facing
// `skills` aggregate tool belongs to the harness (toolsurface) and stays
// registered whatever happens here, while the capability itself is a normal
// builtin plugin an operator can disable. The plugin's tools are Internal —
// they are invocable through the plugin manager (and the model reaches the
// same work through the aggregate tool) but never published as a second
// model-visible surface.
//
// The four actions delegate to the deployment's skill library (internal/skilllib
// through the SkillsBackend seam). A deployment without a library answers a
// typed not_wired from every tool instead of pretending the capability exists.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/skills"
)

const (
	// SkillsPluginID is the builtin plugin id (manifest:
	// internal/pluginpkg/builtin/keel.skills.yaml).
	SkillsPluginID = "keel.skills"
	// SkillsPluginVersion is the bundled version.
	SkillsPluginVersion = "1.0.0"
)

// Internal tool names. They are namespaced and never published to the model:
// the harness-owned `skills` tool owns the model-facing name and action set.
const (
	SkillsToolLs      = "keel.skills.ls"
	SkillsToolView    = "keel.skills.view"
	SkillsToolManage  = "keel.skills.manage"
	SkillsToolSources = "keel.skills.sources"
)

// Closed nested action sets, mirroring the aggregate tool's contract.
var (
	skillsManageOps  = []string{"create", "patch", "put", "delete", "write_file", "remove_file"}
	skillsSourcesOps = []string{"list", "subscribe", "unsubscribe", "pin"}
)

// SkillsBackend is the skill library seam behind keel.skills. It is the same
// contract toolsurface's aggregate tool consumes (internal/skilllib.Library
// implements both), restated here because harnessext must not import
// toolsurface (toolsurface imports harnessext for the backend adapters).
//
// A nil backend is not an error at construction: every tool answers the typed
// not_wired result, which is how a deployment without a managed library
// reports the capability honestly.
type SkillsBackend interface {
	// SkillsList returns the skills installed in the calling run's tenant
	// library.
	SkillsList(ctx context.Context) ([]skills.Skill, error)
	// SkillsManage runs one manage operation (create/patch/put/delete/
	// write_file/remove_file). The backend validates the fields it needs.
	SkillsManage(ctx context.Context, op string, args json.RawMessage) (any, error)
	// SkillsSources runs one sources operation (list/subscribe/unsubscribe/pin).
	SkillsSources(ctx context.Context, op string, args json.RawMessage) (any, error)
}

// SkillsOptions wires the keel.skills plugin.
type SkillsOptions struct {
	Library SkillsBackend
}

type skillsPlugin struct {
	libraries SkillsBackend
}

// NewSkillsPlugin builds the keel.skills plugin.
func NewSkillsPlugin(opts SkillsOptions) *Plugin {
	plugin := &skillsPlugin{libraries: opts.Library}
	return &Plugin{
		ID:       SkillsPluginID,
		Version:  SkillsPluginVersion,
		Provides: []string{"cap:skill-library"},
		Tools:    plugin.tools(),
	}
}

func (p *skillsPlugin) tools() []ToolSpec {
	return []ToolSpec{
		{
			Name:        SkillsToolLs,
			Description: "List the skills installed in this tenant: name, description and path.",
			Schema:      json.RawMessage(`{"type":"object","properties":{},"additionalProperties":true}`),
			Internal:    true,
			Execute:     p.ls,
		},
		{
			Name: SkillsToolView,
			Description: "Read one skill: the SKILL.md body plus linkedFiles, or one linked file " +
				"under references/, templates/, scripts/ or assets/ when file is set.",
			Schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "name": {"type": "string", "description": "the skill name"},
    "file": {"type": "string", "description": "relative support file, e.g. references/api.md"},
    "filePath": {"type": "string", "description": "alias of file"}
  },
  "required": ["name"],
  "additionalProperties": true
}`),
			Internal: true,
			Execute:  p.view,
		},
		{
			Name:        SkillsToolManage,
			Description: "Create or edit a skill: create|patch|put|delete|write_file|remove_file. Each edit produces an immutable version.",
			Schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "op": {"type": "string", "enum": ["create", "patch", "put", "delete", "write_file", "remove_file"]},
    "name": {"type": "string"},
    "description": {"type": "string"},
    "body": {"type": "string"},
    "path": {"type": "string"},
    "content": {"type": "string"},
    "files": {"type": "array"}
  },
  "required": ["op"],
  "additionalProperties": true
}`),
			Internal: true,
			Execute:  p.manage,
		},
		{
			Name:        SkillsToolSources,
			Description: "Manage subscription sources: list|subscribe|unsubscribe|pin.",
			Schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "op": {"type": "string", "enum": ["list", "subscribe", "unsubscribe", "pin"]},
    "id": {"type": "string"},
    "kind": {"type": "string"},
    "url": {"type": "string"},
    "name": {"type": "string"},
    "hash": {"type": "string"},
    "pin": {"type": "boolean"}
  },
  "required": ["op"],
  "additionalProperties": true
}`),
			Internal: true,
			Execute:  p.sources,
		},
	}
}

func (p *skillsPlugin) ls(ctx context.Context, _ string, _ json.RawMessage, _ agentcore.ToolUpdateFunc) (agentcore.AgentToolResult, error) {
	if p.libraries == nil {
		return skillsToolError("not_wired", SkillsToolLs, "the skill library is not wired in this deployment")
	}
	installed, err := p.libraries.SkillsList(ctx)
	if err != nil {
		return skillsToolFailure(SkillsToolLs, err)
	}
	items := make([]map[string]any, 0, len(installed))
	for _, skill := range installed {
		if skill.DisableModelInvocation {
			continue
		}
		items = append(items, map[string]any{
			"name":        skill.Name,
			"description": skill.Description,
			"path":        skill.Path,
		})
	}
	return skillsToolDocument(map[string]any{"count": len(items), "skills": items})
}

func (p *skillsPlugin) view(ctx context.Context, _ string, raw json.RawMessage, _ agentcore.ToolUpdateFunc) (agentcore.AgentToolResult, error) {
	var input struct {
		Name     string `json:"name"`
		File     string `json:"file"`
		FilePath string `json:"filePath"`
	}
	if err := json.Unmarshal(raw, &input); err != nil {
		return skillsToolError("invalid_arguments", SkillsToolView, err.Error())
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return skillsToolError("invalid_arguments", SkillsToolView, "view requires name")
	}
	file := strings.TrimSpace(input.File)
	if file == "" {
		file = strings.TrimSpace(input.FilePath)
	}
	if p.libraries == nil {
		return skillsToolError("not_wired", SkillsToolView, "the skill library is not wired in this deployment")
	}
	all, err := p.libraries.SkillsList(ctx)
	if err != nil {
		return skillsToolFailure(SkillsToolView, err)
	}
	for _, skill := range all {
		if skill.Name != name {
			continue
		}
		if file != "" {
			return skillsLinkedFile(skill, file)
		}
		document := map[string]any{
			"name":        skill.Name,
			"description": skill.Description,
			"path":        skill.Path,
			"body":        skill.Body,
			"linkedFiles": skills.ListSupportFiles(skill.Dir()),
		}
		return agentcore.AgentToolResult{
			Content: agentcore.ContentList{agentcore.NewTextContent(
				fmt.Sprintf("Skill %s (%s)\n\n%s", skill.Name, skill.Path, skill.Body),
			)},
			StructuredContent: document,
		}, nil
	}
	return skillsToolError("not_found", SkillsToolView, fmt.Sprintf("unknown skill %q", name))
}

func (p *skillsPlugin) manage(ctx context.Context, _ string, raw json.RawMessage, _ agentcore.ToolUpdateFunc) (agentcore.AgentToolResult, error) {
	op, failed, ok := skillsSubAction(SkillsToolManage, raw, skillsManageOps)
	if !ok {
		return failed, nil
	}
	if p.libraries == nil {
		return skillsToolError("not_wired", SkillsToolManage, "the skill library is not wired in this deployment")
	}
	result, err := p.libraries.SkillsManage(ctx, op, raw)
	if err != nil {
		return skillsToolFailure(SkillsToolManage, err)
	}
	return skillsToolValue(SkillsToolManage, result)
}

func (p *skillsPlugin) sources(ctx context.Context, _ string, raw json.RawMessage, _ agentcore.ToolUpdateFunc) (agentcore.AgentToolResult, error) {
	op, failed, ok := skillsSubAction(SkillsToolSources, raw, skillsSourcesOps)
	if !ok {
		return failed, nil
	}
	if p.libraries == nil {
		return skillsToolError("not_wired", SkillsToolSources, "the skill library is not wired in this deployment")
	}
	result, err := p.libraries.SkillsSources(ctx, op, raw)
	if err != nil {
		return skillsToolFailure(SkillsToolSources, err)
	}
	return skillsToolValue(SkillsToolSources, result)
}

// skillsLinkedFile answers `view` with one support file. The resolver owns the
// path grammar, containability and text limits; this layer only maps its typed
// errors onto the tool-result codes.
func skillsLinkedFile(skill skills.Skill, file string) (agentcore.AgentToolResult, error) {
	resolved, err := skills.ResolveSupportFile(skill.Dir(), file)
	if err != nil {
		switch {
		case errors.Is(err, skills.ErrSupportPathInvalid):
			return skillsToolError("invalid_arguments", SkillsToolView, err.Error())
		case errors.Is(err, skills.ErrSupportFileTooLarge):
			return skillsToolError("file_too_large", SkillsToolView, err.Error())
		case errors.Is(err, skills.ErrSupportFileNotText):
			return skillsToolError("file_not_text", SkillsToolView, err.Error())
		case errors.Is(err, skills.ErrSupportFileNotFound):
			return skillsToolError("not_found", SkillsToolView, err.Error())
		default:
			return skillsToolError("backend_error", SkillsToolView, err.Error())
		}
	}
	document := map[string]any{
		"name":         skill.Name,
		"path":         resolved.Path,
		"absolutePath": resolved.AbsolutePath,
		"bytes":        resolved.Bytes,
		"content":      resolved.Content,
	}
	return agentcore.AgentToolResult{
		Content:           agentcore.ContentList{agentcore.NewTextContent(resolved.Content)},
		StructuredContent: document,
	}, nil
}

// skillsSubAction reads the nested operation name. The aggregate tool accepts
// `op`, `manageAction` and `sourceAction`; the internal tools accept the same
// spellings so a caller routed through the plugin does not have to relearn the
// grammar. An unknown or missing op is invalid_arguments with the closed list.
func skillsSubAction(tool string, raw json.RawMessage, allowed []string) (string, agentcore.AgentToolResult, bool) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		result, _ := skillsToolError("invalid_arguments", tool, err.Error())
		return "", result, false
	}
	op := ""
	for _, key := range []string{"op", "manageAction", "sourceAction"} {
		rawValue, ok := fields[key]
		if !ok {
			continue
		}
		var value string
		if err := json.Unmarshal(rawValue, &value); err == nil && value != "" {
			op = value
			break
		}
	}
	if op == "" {
		result, _ := skillsToolError("invalid_arguments", tool, "the nested action is required (one of: "+strings.Join(allowed, ", ")+")")
		return "", result, false
	}
	for _, candidate := range allowed {
		if op == candidate {
			return op, agentcore.AgentToolResult{}, true
		}
	}
	result, _ := skillsToolError("invalid_arguments", tool, fmt.Sprintf("unknown nested action %q (available: %s)", op, strings.Join(allowed, ", ")))
	return "", result, false
}

// skillsToolFailure maps a library error onto the tool-result vocabulary. A
// library that implements the ToolCode seam (skilllib.Error) publishes its own
// stable code; anything else is a backend failure.
func skillsToolFailure(tool string, err error) (agentcore.AgentToolResult, error) {
	code := "backend_error"
	var coder interface{ ToolCode() string }
	if errors.As(err, &coder) {
		if value := coder.ToolCode(); value != "" {
			code = value
		}
	}
	return skillsToolError(code, tool, err.Error())
}

func skillsToolError(code, tool, message string) (agentcore.AgentToolResult, error) {
	document := map[string]any{"error": map[string]any{
		"code":    code,
		"tool":    tool,
		"message": strings.TrimSpace(message),
	}}
	encoded, _ := json.Marshal(document)
	isError := true
	return agentcore.AgentToolResult{
		Content:           agentcore.ContentList{agentcore.NewTextContent(string(encoded))},
		StructuredContent: document,
		IsError:           &isError,
	}, nil
}

func skillsToolDocument(document map[string]any) (agentcore.AgentToolResult, error) {
	encoded, err := json.Marshal(document)
	if err != nil {
		return skillsToolError("backend_error", SkillsPluginID, err.Error())
	}
	return agentcore.AgentToolResult{
		Content:           agentcore.ContentList{agentcore.NewTextContent(string(encoded))},
		StructuredContent: document,
	}, nil
}

// skillsToolValue renders the library's own result document unchanged: the
// record shapes are the library's contract and the plugin must not reshape
// them into a second dialect.
func skillsToolValue(tool string, value any) (agentcore.AgentToolResult, error) {
	if value == nil {
		return skillsToolDocument(map[string]any{"ok": true})
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return skillsToolError("backend_error", tool, " cannot encode the result: "+err.Error())
	}
	var document any
	if err := json.Unmarshal(raw, &document); err != nil {
		return skillsToolError("backend_error", tool, " cannot encode the result: "+err.Error())
	}
	return agentcore.AgentToolResult{
		Content:           agentcore.ContentList{agentcore.NewTextContent(string(raw))},
		StructuredContent: document,
	}, nil
}
