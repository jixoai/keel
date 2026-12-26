package harnessext

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/hostexec"
	"github.com/jixoai/keel/internal/jobqueue"
)

func TestShellPluginContributesOnlyInternalTools(t *testing.T) {
	plugin := NewShellPlugin(ShellOptions{})
	if plugin.ID != ShellPluginID {
		t.Fatalf("id = %q", plugin.ID)
	}
	if len(plugin.Tools) != 4 {
		t.Fatalf("tools = %d, want 4 (run, jobs, checkpoint, decide)", len(plugin.Tools))
	}
	for _, tool := range plugin.Tools {
		if !tool.Internal {
			t.Fatalf("tool %q is model-facing; keel.shell tools must stay internal", tool.Name)
		}
	}
	if len(plugin.PromptSections) != 0 {
		t.Fatalf("keel.shell must not contribute a prompt section: %v", plugin.PromptSections)
	}
}

func TestShellBackendWithoutManagerIsPluginState(t *testing.T) {
	_, err := (ShellBackend{}).Invoke(context.Background(), "run", nil)
	if !errors.Is(err, ErrPluginState) {
		t.Fatalf("err = %v, want ErrPluginState", err)
	}
}

func TestShellCheckpointRoutesToTheExplicitSurface(t *testing.T) {
	calls := 0
	plugin := NewShellPlugin(ShellOptions{
		Checkpoint: func(context.Context) (map[string]any, error) {
			calls++
			return map[string]any{"captured": true, "seq": 7, "count": 2}, nil
		},
	})
	var tool *ToolSpec
	for i := range plugin.Tools {
		if plugin.Tools[i].Name == shellCheckpointTool {
			tool = &plugin.Tools[i]
		}
	}
	if tool == nil {
		t.Fatalf("keel.shell does not expose %s", shellCheckpointTool)
	}
	result, err := tool.Execute(context.Background(), "call-checkpoint", []byte(`{"action":"checkpoint"}`), nil)
	if err != nil {
		t.Fatalf("checkpoint: %v", err)
	}
	if calls != 1 {
		t.Fatalf("checkpoint surface calls = %d, want 1", calls)
	}
	document, ok := result.StructuredContent.(map[string]any)
	if !ok || document["captured"] != true || document["seq"] != 7 {
		t.Fatalf("checkpoint document = %#v", result.StructuredContent)
	}
	if text := agentcore.ContentToText(result.Content); !strings.Contains(text, "checkpointed") {
		t.Fatalf("checkpoint text = %q", text)
	}
}

func TestShellCheckpointWithoutSurfaceIsTyped(t *testing.T) {
	plugin := NewShellPlugin(ShellOptions{})
	var tool *ToolSpec
	for i := range plugin.Tools {
		if plugin.Tools[i].Name == shellCheckpointTool {
			tool = &plugin.Tools[i]
		}
	}
	if tool == nil {
		t.Fatalf("keel.shell does not expose %s", shellCheckpointTool)
	}
	result, err := tool.Execute(context.Background(), "call-checkpoint", nil, nil)
	if err != nil {
		t.Fatalf("checkpoint: %v", err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatalf("unwired checkpoint result = %#v, want an error", result)
	}
	document := result.StructuredContent.(map[string]any)["error"].(map[string]any)
	if document["code"] != shellCodeBackendFailed || document["reason"] != "checkpoint_unavailable" {
		t.Fatalf("unwired checkpoint document = %#v", document)
	}
}

func TestShellInvokeWithoutServiceIsPluginState(t *testing.T) {
	_, err := shellInvoke(context.Background(), ShellOptions{}, "run", []byte(`{"command":"ls"}`))
	if !errors.Is(err, ErrPluginState) {
		t.Fatalf("err = %v, want ErrPluginState", err)
	}
}

func TestShellEnvAllowlist(t *testing.T) {
	if err := validateShellEnv(map[string]string{"PATH": "/usr/bin:/bin", "LANG": "C.UTF-8"}); err != nil {
		t.Fatalf("allowed env rejected: %v", err)
	}
	for _, name := range []string{"LD_PRELOAD", "DYLD_INSERT_LIBRARIES", "BASH_ENV", "IFS", "HOME_ESCAPE"} {
		err := validateShellEnv(map[string]string{name: "x"})
		if err == nil {
			t.Fatalf("env %q was accepted", name)
		}
		if !strings.Contains(err.Error(), "not allowed") {
			t.Fatalf("env %q error = %v", name, err)
		}
	}
	tooLarge := map[string]string{"PATH": strings.Repeat("x", shellMaxEnvValue+1)}
	if err := validateShellEnv(tooLarge); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("oversized env error = %v", err)
	}
}

func TestShellRunTextIsBounded(t *testing.T) {
	exit := 0
	jobID := uuid.New()
	result := jobqueue.RunResult{
		JobID:    &jobID,
		Status:   "running",
		TimedOut: true,
		Cwd:      "/workspace",
		Duration: 250 * time.Millisecond,
		ExitCode: &exit,
		Stdout: jobqueue.Output{
			Head:  "HEAD",
			Tail:  "TAIL",
			Bytes: 200_000_000,
		},
		Stderr: jobqueue.Output{Head: "ERR", Bytes: 3},
	}
	text := shellRunText(result)
	if !strings.Contains(text, "continues as background job "+jobID.String()) {
		t.Fatalf("timed-out text does not name the job: %q", text)
	}
	if !strings.Contains(text, `jobId:"`+jobID.String()+`"`) &&
		!strings.Contains(text, "jobId:"+jobID.String()) {
		t.Fatalf("timed-out text does not tell the model how to query the job: %q", text)
	}
	if !strings.Contains(text, "HEAD") || !strings.Contains(text, "TAIL") {
		t.Fatalf("bounded output missing: %q", text)
	}
	if !strings.Contains(text, "[199999992 bytes omitted]") {
		t.Fatalf("omitted byte count missing: %q", text)
	}
	if len(text) > 64<<10 {
		t.Fatalf("text is %d bytes; the model view must stay bounded", len(text))
	}
}

func TestShellJobsListTextIsBoundedAndInformative(t *testing.T) {
	jobs := make([]jobqueue.JobView, 0, 20)
	for i := 0; i < 20; i++ {
		id := uuid.New()
		exit := i
		jobs = append(jobs, jobqueue.JobView{
			JobID:     id,
			Command:   strings.Repeat("long-command ", 100),
			Cwd:       "/workspace",
			Status:    "exited",
			ExitCode:  &exit,
			CreatedAt: time.Now(),
		})
	}
	text := shellJobsListText(jobs)
	if !strings.Contains(text, "20 background job(s)") {
		t.Fatalf("text = %q", text)
	}
	if !strings.Contains(text, jobs[0].JobID.String()) || !strings.Contains(text, "exitCode=0") {
		t.Fatalf("text lost the job facts: %q", text)
	}
	if len(text) > 32<<10 {
		t.Fatalf("list text is %d bytes; it must stay bounded", len(text))
	}
	if shellJobsListText(nil) != "no background jobs" {
		t.Fatalf("empty list text = %q", shellJobsListText(nil))
	}
}

func TestShellErrorShape(t *testing.T) {
	result := shellError(shellCodeInvalidArguments, "bad", map[string]any{"availableOperations": []string{"list"}})
	if result.IsError == nil || !*result.IsError {
		t.Fatal("shellError must set IsError")
	}
	document, ok := result.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("structured content = %#v", result.StructuredContent)
	}
	problem := document["error"].(map[string]any)
	if problem["code"] != shellCodeInvalidArguments || problem["tool"] != "bash" {
		t.Fatalf("error document = %#v", problem)
	}
	if text := agentcore.ContentToText(result.Content); !strings.Contains(text, `"code":"invalid_arguments"`) {
		t.Fatalf("text = %q", text)
	}
}

// fakeGuardianAnswers records decide answers and returns a configurable result.
type fakeGuardianAnswers struct {
	caller   hostexec.Caller
	request  string
	decision string
	reason   string
	calls    int
	result   hostexec.GuardianDecision
	err      error
}

func (f *fakeGuardianAnswers) Answer(_ context.Context, caller hostexec.Caller, requestID, decision, reason string) (hostexec.GuardianDecision, error) {
	f.caller, f.request, f.decision, f.reason = caller, requestID, decision, reason
	f.calls++
	return f.result, f.err
}

func decideCaller(tenant, session uuid.UUID) ShellCaller {
	return func(context.Context, uuid.UUID, uuid.UUID) (hostexec.Caller, error) {
		return hostexec.Caller{TenantID: tenant, AccountID: uuid.New(), BotID: "bot-parent", SessionID: session}, nil
	}
}

func TestShellDecideRoutesToGuardianAnswers(t *testing.T) {
	tenant, session := uuid.New(), uuid.New()
	answers := &fakeGuardianAnswers{result: hostexec.GuardianDecision{Allowed: true, DecidedBy: "bot-parent", RequestID: "req-1"}}
	opts := ShellOptions{GuardianAnswers: answers, Caller: decideCaller(tenant, session)}
	ctx := WithRunScope(context.Background(), RunScope{TenantID: tenant, SessionID: session})
	result, err := shellInvoke(ctx, opts, "decide", []byte(`{"requestId":"req-1","decision":"allow","reason":"ok"}`))
	if err != nil {
		t.Fatalf("decide: %v", err)
	}
	if answers.calls != 1 || answers.request != "req-1" || answers.decision != "allow" || answers.reason != "ok" {
		t.Fatalf("answers call = %+v", answers)
	}
	if answers.caller.SessionID != session || answers.caller.TenantID != tenant || answers.caller.BotID != "bot-parent" {
		t.Fatalf("decide caller = %+v", answers.caller)
	}
	if result.IsError != nil && *result.IsError {
		t.Fatalf("decide result error: %#v", result.StructuredContent)
	}
	document := result.StructuredContent.(map[string]any)
	if document["requestId"] != "req-1" || document["decision"] != "allow" || document["decidedBy"] != "bot-parent" {
		t.Fatalf("decide document = %#v", document)
	}
}

func TestShellDecideWithoutSeamIsTypedNotWired(t *testing.T) {
	result, err := shellInvoke(context.Background(), ShellOptions{}, "decide", []byte(`{"requestId":"r","decision":"allow"}`))
	if err != nil {
		t.Fatalf("decide: %v", err)
	}
	problem := result.StructuredContent.(map[string]any)["error"].(map[string]any)
	if problem["code"] != shellCodeNotWired {
		t.Fatalf("unwired decide code = %v, want %s", problem["code"], shellCodeNotWired)
	}
}

func TestShellDecideValidatesArgumentsAndMapsErrors(t *testing.T) {
	tenant, session := uuid.New(), uuid.New()
	ctx := WithRunScope(context.Background(), RunScope{TenantID: tenant, SessionID: session})
	for _, raw := range []string{`not-json`, `{}`, `{"requestId":"r","decision":"maybe"}`} {
		result, err := shellInvoke(ctx, ShellOptions{GuardianAnswers: &fakeGuardianAnswers{}, Caller: decideCaller(tenant, session)}, "decide", []byte(raw))
		if err != nil {
			t.Fatalf("decide %q: %v", raw, err)
		}
		problem := result.StructuredContent.(map[string]any)["error"].(map[string]any)
		if problem["code"] != shellCodeInvalidArguments {
			t.Fatalf("decide %q code = %v, want %s", raw, problem["code"], shellCodeInvalidArguments)
		}
	}
	cases := []struct {
		err  error
		code string
	}{
		{hostexec.ErrGuardianRequestNotFound, shellCodeNotFound},
		{hostexec.ErrGuardianNotAuthorized, shellCodePermissionDenied},
		{hostexec.ErrGuardianNotParent, shellCodePermissionDenied},
		{hostexec.ErrGuardianStale, shellCodeConflict},
		{hostexec.ErrGuardianNotBound, shellCodeNotWired},
		{errors.New("boom"), shellCodeBackendFailed},
	}
	for _, tc := range cases {
		answers := &fakeGuardianAnswers{err: tc.err}
		result, _ := shellInvoke(ctx, ShellOptions{GuardianAnswers: answers, Caller: decideCaller(tenant, session)},
			"decide", []byte(`{"requestId":"r","decision":"deny"}`))
		problem := result.StructuredContent.(map[string]any)["error"].(map[string]any)
		if problem["code"] != tc.code {
			t.Fatalf("decide error %v code = %v, want %s", tc.err, problem["code"], tc.code)
		}
	}
	// The closed action list (including decide) is pinned by the tool-surface
	// tests; here the decide validation vocabulary is pinned above.
}

// decidePluginToolInvocation drives the plugin's internal decide tool directly
// and proves the internal tool is registered and Internal.
func TestShellPluginDecideToolIsInternal(t *testing.T) {
	plugin := NewShellPlugin(ShellOptions{})
	var found *ToolSpec
	for i := range plugin.Tools {
		if plugin.Tools[i].Name == shellDecideTool {
			found = &plugin.Tools[i]
		}
	}
	if found == nil {
		t.Fatalf("keel.shell does not expose %s", shellDecideTool)
	}
	if !found.Internal {
		t.Fatalf("%s is model-facing; the bash aggregate tool reaches it via action", shellDecideTool)
	}
	result, err := found.Execute(context.Background(), "call-decide", []byte(`{"requestId":"r","decision":"allow"}`), nil)
	if err != nil {
		t.Fatalf("decide tool: %v", err)
	}
	problem := result.StructuredContent.(map[string]any)["error"].(map[string]any)
	if problem["code"] != shellCodeNotWired {
		t.Fatalf("unwired decide code = %v", problem["code"])
	}
}
