package mediawiring

// Per-attempt fail-closed media tools (issue jixoai/keel#133, PR2 review fix).
//
// The host wires a family tool only when the tenant document has an executable
// family default (the pre-PR2 behavior). A Bot whose media choice names a
// family the host did not wire — the provider/model was deleted, the family is
// absent or demo-only, or the stored reference is half — must still see the
// capability: the runner calls FailClosedMediaTools and appends a tool from this
// file when the host registry does not serve the same name. Every call returns
// the typed config failure; no provider request is possible.

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/mediaadapter"
)

// FailClosedMediaTools returns one fail-closed media tool for each non-zero
// family in selection. The returned tools carry the real image_generate /
// video_generate name, description and schema, so the model sees the capability
// and can report a precise error; Execute always returns mediaadapter.KindConfig
// and never touches the wire.
func FailClosedMediaTools(selection agentcore.MediaSelection) []agentcore.AgentTool {
	tools := make([]agentcore.AgentTool, 0, 2)
	if !selection.Image.IsZero() {
		tools = append(tools, newFailClosedMediaTool(FamilyImage, selection.Image))
	}
	if !selection.Video.IsZero() {
		tools = append(tools, newFailClosedMediaTool(FamilyVideo, selection.Video))
	}
	return tools
}

type failClosedMediaTool struct {
	agentcore.AgentTool // metadata: name, description, schema, execution mode
	family              string
	reason              string
}

func newFailClosedMediaTool(family string, reference agentcore.MediaModelRef) agentcore.AgentTool {
	var metadata agentcore.AgentTool
	switch family {
	case FamilyImage:
		metadata = mediaadapter.NewImageTool(nil)
	case FamilyVideo:
		metadata = mediaadapter.NewVideoTool(nil)
	default:
		return nil
	}
	return &failClosedMediaTool{
		AgentTool: metadata,
		family:    family,
		reason:    failClosedMediaReason(family, reference),
	}
}

func failClosedMediaReason(family string, reference agentcore.MediaModelRef) string {
	if !reference.Complete() {
		return fmt.Sprintf(
			"bot media.%s: reference is incomplete; providerId and modelId must be set together",
			family)
	}
	return fmt.Sprintf(
		"bot media.%s: the selected model %s/%s is not available in this deployment's model catalog; the host did not wire a %s route",
		family, reference.ProviderID, reference.ModelID, family)
}

func (t *failClosedMediaTool) Execute(context.Context, string, json.RawMessage, agentcore.ToolUpdateFunc) (agentcore.AgentToolResult, error) {
	payload := mediaadapter.ToolFailure{
		Success:   false,
		Error:     t.reason,
		ErrorType: string(mediaadapter.KindConfig),
		Retryable: false,
	}
	raw, _ := json.Marshal(payload)
	return agentcore.AgentToolResult{
		Content:           agentcore.ContentList{agentcore.NewTextContent(string(raw))},
		StructuredContent: payload,
		IsError:           failClosedBoolPtr(true),
		Details: map[string]any{
			"errorType": string(mediaadapter.KindConfig),
			"retryable": false,
		},
	}, nil
}

func failClosedBoolPtr(value bool) *bool { return &value }
