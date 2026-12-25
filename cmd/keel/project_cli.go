package main

// `keel project list|show|member list|session list`: the read verbs of the
// Project module (change keel-bash-modules, slice 1a, tasks C.2/C.3).
//
// It is a thin HTTP client of /v1/projects. The write verbs
// (create|update|archive|member add|remove|session add|remove) stay on their
// existing client paths in project.go until their slices move them onto the
// module table; this file owns the reads only.
//
// `show` asks for the four sections in one request
// (`?include=members,sessions,sandboxes,board`) so a shell does not race four
// reads. The server builds the whole document or refuses; the CLI therefore
// never has to stitch sections together, and a failure keeps the failing
// section's own code.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"strings"

	"github.com/jixoai/keel/internal/modulecli"
)

// projectHTTPReader is the operator host's transport for the project read
// verbs. It never opens the database.
type projectHTTPReader struct {
	client *cliClient
}

func (r *projectHTTPReader) ListProjects(_ context.Context, request modulecli.ProjectListRequest) (json.RawMessage, error) {
	path := "/v1/projects"
	if request.IncludeArchived {
		path += "?includeArchived=true"
	}
	return r.getRaw(path)
}

func (r *projectHTTPReader) ShowProject(_ context.Context, request modulecli.ProjectShowRequest) (json.RawMessage, error) {
	query := url.Values{}
	if len(request.Include) > 0 {
		query.Set("include", joinComma(request.Include))
	}
	path := "/v1/projects/" + url.PathEscape(request.ProjectID)
	if encoded := query.Encode(); encoded != "" {
		path += "?" + encoded
	}
	return r.getRaw(path)
}

func (r *projectHTTPReader) ListProjectMembers(_ context.Context, projectID string) (json.RawMessage, error) {
	return r.getRaw("/v1/projects/" + url.PathEscape(projectID) + "/members")
}

func (r *projectHTTPReader) ListProjectSessions(_ context.Context, projectID string) (json.RawMessage, error) {
	return r.getRaw("/v1/projects/" + url.PathEscape(projectID) + "/sessions")
}

// getRaw performs one GET and returns the server's JSON document untouched. The
// CLI re-indents it for --json but never decodes and re-encodes it, so a
// section the server omitted cannot reappear as an empty one.
func (r *projectHTTPReader) getRaw(path string) (json.RawMessage, error) {
	raw, err := r.client.getJSON(path)
	if err != nil {
		return nil, moduleCLIError(err)
	}
	return raw, nil
}

// runProjectReads dispatches the read verbs through internal/modulecli: the
// same closed table the agent shell will run in-process in slice 1b.
func runProjectReads(args []string, stdout, stderr io.Writer) int {
	registry := modulecli.New(modulecli.ReadOnlyCommands()...)
	return registry.Dispatch(context.Background(), "project", args, modulecli.Env{
		DefaultServer: envOr("KEEL_SERVE_ADDR", defaultServeAddr),
		NewProject: func(server string) (modulecli.ProjectReader, error) {
			client, err := newCLIClient(server)
			if err != nil {
				return nil, err
			}
			return &projectHTTPReader{client: client}, nil
		},
	}, modulecli.IO{Stdout: stdout, Stderr: stderr})
}

// moduleCLIError preserves each layer's own code (task E.2). The accessgate's
// flat forbidden body, a handler's code/message body and the board's nested
// {"error":{"code","message","hint"}} body are decoded by cliClient.getJSON
// into one apiError and mapped here without being relabeled.
func moduleCLIError(err error) error {
	var refusal *apiError
	if !errors.As(err, &refusal) {
		return err
	}
	fields := make([]modulecli.FieldError, 0, len(refusal.Fields))
	for _, field := range refusal.Fields {
		fields = append(fields, modulecli.FieldError{
			Field: field.Field, Code: field.Code, Message: field.Message,
		})
	}
	return &modulecli.Error{
		Code:        refusal.Code,
		Message:     refusal.Message,
		Hint:        refusal.Hint,
		RequiredKey: refusal.RequiredKey,
		Reason:      refusal.Reason,
		Scope:       refusal.Scope,
		Fields:      fields,
	}
}

func joinComma(values []string) string { return strings.Join(values, ",") }

var _ modulecli.ProjectReader = (*projectHTTPReader)(nil)
