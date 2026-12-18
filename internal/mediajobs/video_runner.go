package mediajobs

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/mediaadapter"
)

// VideoRunner executes a job through the existing video_generate tool.
//
// Build is called once per job attempt so the tool reflects the current
// tenant/model generation (a settings write installs a new generation). It is
// expected to be cheap: mediawiring.Build only records route metadata and
// resolves credentials lazily on the actual call.
type VideoRunner struct {
	Build func() (*mediaadapter.VideoTool, error)
}

var _ Runner = (*VideoRunner)(nil)

// Run implements Runner.
func (r *VideoRunner) Run(ctx context.Context, job Job) (Result, error) {
	if r == nil || r.Build == nil {
		return Result{}, &RunError{Code: "config", Message: "video job runner is not configured"}
	}
	tool, err := r.Build()
	if err != nil {
		return Result{}, &RunError{Code: "config", Message: err.Error()}
	}
	if tool == nil {
		return Result{}, &RunError{
			Code:    "config",
			Message: "video generation is not configured for this tenant",
		}
	}
	session := strings.TrimSpace(job.Session)
	if session == "" {
		session = job.ID
	}
	args, err := json.Marshal(mediaadapter.VideoToolArgs{
		Prompt:             job.Input.Prompt,
		Duration:           job.Input.Duration,
		AspectRatio:        job.Input.AspectRatio,
		Resolution:         job.Input.Resolution,
		ImageURL:           job.Input.ImageURL,
		ReferenceImageURLs: job.Input.ReferenceImageURLs,
		Seed:               job.Input.Seed,
		Audio:              job.Input.Audio,
	})
	if err != nil {
		return Result{}, &RunError{Code: "invalid_arguments", Message: "video job input is not encodable"}
	}
	// The job id is the durable tool-call identity: the provider journal keys
	// (session, callID), so a restart of the same job resumes the provider task
	// instead of creating a second billable one.
	ctx = agentcore.WithToolRunScope(ctx, agentcore.ToolRunScope{
		TenantID:  job.TenantID,
		SessionID: session,
	})
	ctx = mediaadapter.WithToolCallID(ctx, job.ID)
	ctx = mediaadapter.WithArtifactSession(ctx, session)

	result, err := tool.Execute(ctx, job.ID, args, nil)
	if err != nil {
		return Result{}, &RunError{Code: "internal_error", Message: err.Error(), Retryable: true}
	}
	if result.IsError != nil && *result.IsError {
		return Result{}, toolFailure(result.StructuredContent)
	}
	output, ok := result.StructuredContent.(mediaadapter.VideoToolOutput)
	if !ok {
		return Result{}, &RunError{Code: "internal_error", Message: "video tool returned an unexpected success shape"}
	}
	return Result{
		Model:     output.Model,
		Usage:     output.Usage,
		Artifacts: append([]mediaadapter.Artifact(nil), output.Videos...),
		TaskID:    output.TaskID,
	}, nil
}

func toolFailure(payload any) error {
	switch failure := payload.(type) {
	case mediaadapter.ToolFailure:
		code := strings.TrimSpace(failure.ErrorType)
		if code == "" {
			code = "tool_error"
		}
		return &RunError{
			Code:      code,
			Message:   failure.Error,
			Retryable: failure.Retryable,
			TaskID:    failure.TaskID,
		}
	case *mediaadapter.ToolFailure:
		if failure == nil {
			break
		}
		return toolFailure(*failure)
	}
	return &RunError{Code: "tool_error", Message: "video generation failed"}
}
