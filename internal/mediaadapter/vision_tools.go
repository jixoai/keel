package mediaadapter

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jixoai/keel/internal/agentcore"
)

// VisionGroundArgs is the model-facing vision_ground input.
type VisionGroundArgs struct {
	// ImageRef is a string reference or an object with ref/snapshot_id.
	ImageRef json.RawMessage `json:"image_ref"`
	Question string          `json:"question"`
	Frame    *VisionFrameArg `json:"frame,omitempty"`
}

// VisionFrameArg is optional frame metadata (from observe). It is used only
// for the result envelope; the provider does not need pixel dimensions.
type VisionFrameArg struct {
	Width  int `json:"width,omitempty"`
	Height int `json:"height,omitempty"`
}

// VisionGroundOutput is the success envelope. It carries no image bytes, no
// base64 payload, no credential and no cost.
type VisionGroundOutput struct {
	Success    bool           `json:"success"`
	Provider   string         `json:"provider"`
	Model      string         `json:"model,omitempty"`
	Frame      VisionFrame    `json:"frame"`
	BBox       *VisionBBox    `json:"bbox,omitempty"`
	Target     *VisionTarget  `json:"target,omitempty"`
	Action     VisionAction   `json:"action"`
	Confidence *float64       `json:"confidence,omitempty"`
	Labels     []string       `json:"labels,omitempty"`
	Warnings   []string       `json:"warnings,omitempty"`
	Usage      Usage          `json:"usage"`
	Image      MediaInputFact `json:"image"`
}

// VisionTool exposes the configured vision provider as `vision_ground`.
type VisionTool struct {
	Adapter *VisionAdapter
}

// NewVisionGroundTool returns the vision_ground tool.
func NewVisionGroundTool(adapter *VisionAdapter) *VisionTool {
	return &VisionTool{Adapter: adapter}
}

// Name implements agentcore.AgentTool.
func (t *VisionTool) Name() string { return "vision_ground" }

// Description implements agentcore.AgentTool.
func (t *VisionTool) Description() string {
	return "Locate a UI element in a Desk frame or image and return a normalized bounding box plus a suggested action. " +
		"Pass a Desk observe snapshot_id (preferred; the frame is streamed through the loopback Desk client) or a layerfs sha256:/data:/https: image reference. " +
		"The provider and model are deployment configuration; the model cannot choose them. No image bytes or credentials are returned."
}

// Schema implements agentcore.AgentTool.
func (t *VisionTool) Schema() json.RawMessage {
	return json.RawMessage(`{
	  "type": "object",
	  "properties": {
	    "image_ref": {
	      "description": "The frame/image reference. Use {\"snapshot_id\":\"snap_...\"} for a Desk observe frame (preferred), or a layerfs sha256:/data:image/.../https: reference. Local paths and remote http URLs are rejected.",
	      "oneOf": [
	        {"type": "string", "maxLength": 48000000},
	        {
	          "type": "object",
	          "properties": {
	            "ref": {"type": "string", "maxLength": 48000000, "description": "A layerfs sha256:, data:image/... or https: reference."},
	            "snapshot_id": {"type": "string", "maxLength": 200, "description": "A Desk observe snapshot id; the frame is read through the paired loopback client."},
	            "sha256": {"type": "string", "maxLength": 128, "description": "Optional Desk frame sha256 assertion."},
	            "mime": {"type": "string", "maxLength": 64, "description": "Optional frame MIME (image/png or image/jpeg)."},
	            "bytes": {"type": "integer", "minimum": 1, "description": "Optional frame byte size from observe."},
	            "width": {"type": "integer", "minimum": 1, "description": "Optional frame width from observe."},
	            "height": {"type": "integer", "minimum": 1, "description": "Optional frame height from observe."},
	            "path": {"type": "string", "description": "Rejected: arbitrary local paths are not accepted."},
	            "url": {"type": "string", "description": "Rejected: remote URLs are not accepted; use snapshot_id."}
	          },
	          "additionalProperties": false
	        }
	      ]
	    },
	    "question": {"type": "string", "minLength": 1, "maxLength": 4096, "description": "Natural-language question, for example: where is the send button?"},
	    "frame": {
	      "type": "object",
	      "properties": {
	        "width": {"type": "integer", "minimum": 1},
	        "height": {"type": "integer", "minimum": 1}
	      },
	      "additionalProperties": false,
	      "description": "Optional frame dimensions from observe. The bbox is normalized, so these are metadata only."
	    }
	  },
	  "required": ["image_ref", "question"],
	  "additionalProperties": false
	}`)
}

// ExecutionMode implements agentcore.AgentTool.
func (t *VisionTool) ExecutionMode() agentcore.ToolExecutionMode {
	return agentcore.ToolExecutionParallel
}

// Execute implements agentcore.AgentTool.
func (t *VisionTool) Execute(ctx context.Context, _ string, args json.RawMessage, _ agentcore.ToolUpdateFunc) (result agentcore.AgentToolResult, err error) {
	defer recoverToolPanic(FamilyVision, &result, &err)
	var input VisionGroundArgs
	if len(strings.TrimSpace(string(args))) > 0 {
		if err := json.Unmarshal(args, &input); err != nil {
			return toolFailure("arguments are not valid JSON: "+err.Error(), ToolCodeInvalidArguments, false, nil, nil), nil
		}
	}
	echo := visionRequestEcho{Question: strings.TrimSpace(input.Question)}
	if t.Adapter == nil {
		return toolFailure("vision provider is not configured", string(KindConfig), false, nil, echo), nil
	}
	if echo.Question == "" {
		return toolFailure("question is required", string(KindRequest), false,
			[]FieldError{{Field: "question", Message: "a non-empty question is required"}}, echo), nil
	}
	if len(echo.Question) > VisionMaxQuestionBytes {
		return toolFailure(fmt.Sprintf("question exceeds the %d-byte limit", VisionMaxQuestionBytes),
			string(KindRequest), false,
			[]FieldError{{Field: "question", Message: "question is too long"}}, echo), nil
	}
	ref, refErr := VisionImageRefOf(input.ImageRef)
	if refErr != nil {
		return toolFailureFromError(FamilyVision, refErr, echo), nil
	}
	echo.ImageRefKind = visionRefKind(ref)
	frame := VisionFrame{}
	if input.Frame != nil {
		frame.Width, frame.Height = input.Frame.Width, input.Frame.Height
		echo.HasFrame = frame.Width > 0 || frame.Height > 0
	}
	image, fact, resolvedFrame, resolveErr := t.Adapter.ResolveImageRef(ctx, ref, frame)
	if resolveErr != nil {
		if fact.Source != "" {
			echo.ImageInputs = []MediaInputFact{fact}
		}
		return toolFailureFromError(FamilyVision, resolveErr, echo), nil
	}
	echo.ImageInputs = []MediaInputFact{fact}
	grounded, groundErr := t.Adapter.Ground(ctx, VisionRequest{
		Image: image, ImageFact: fact, Question: input.Question, Frame: resolvedFrame,
	})
	if groundErr != nil {
		return toolFailureFromError(FamilyVision, groundErr, echo), nil
	}
	output := VisionGroundOutput{
		Success:    true,
		Provider:   grounded.Provider,
		Model:      grounded.Model,
		Frame:      grounded.Frame,
		BBox:       grounded.BBox,
		Action:     grounded.Action,
		Confidence: grounded.Confidence,
		Labels:     grounded.Labels,
		Warnings:   grounded.Warnings,
		Usage:      grounded.Usage,
		Image:      grounded.Image,
	}
	if grounded.BBox != nil {
		if grounded.Image.Source == "desk_frame" && grounded.Image.SnapshotID != "" {
			target := grounded.BBox.DeskTarget()
			output.Target = &target
		} else {
			output.Warnings = append(output.Warnings,
				"target omitted: Desk act requires a snapshot_id from observe; this image reference is not act-ready")
		}
	}
	raw, _ := json.Marshal(output)
	return agentcore.AgentToolResult{
		Content:           agentcore.ContentList{agentcore.NewTextContent(string(raw))},
		StructuredContent: output,
		Details: map[string]any{
			"vision": map[string]any{
				"provider": output.Provider,
				"model":    output.Model,
				"frame":    output.Frame,
				"bbox":     output.BBox,
				"target":   output.Target,
				"action":   output.Action,
				"image":    output.Image,
				"usage":    output.Usage,
			},
		},
	}, nil
}

type visionRequestEcho struct {
	Question          string           `json:"question"`
	ImageRefKind      string           `json:"image_ref_kind,omitempty"`
	HasFrame          bool             `json:"has_frame,omitempty"`
	ImageInputs       []MediaInputFact `json:"image_inputs,omitempty"`
	BodyBytesEstimate int64            `json:"body_bytes_estimate,omitempty"`
}

func visionRefKind(ref VisionImageRef) string {
	switch {
	case strings.TrimSpace(ref.Path) != "" || strings.TrimSpace(ref.URL) != "":
		return "rejected"
	case strings.TrimSpace(ref.SnapshotID) != "":
		return "desk_frame"
	case strings.TrimSpace(ref.Ref) != "":
		return "reference"
	default:
		return "missing"
	}
}

var _ agentcore.AgentTool = (*VisionTool)(nil)
