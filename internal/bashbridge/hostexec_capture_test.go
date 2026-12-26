//go:build !windows

package bashbridge_test

// Host-exec workspace materialization over the production layerfs workspace
// (change keel-bash-host-exec, #621; review C-P3-9): a host process write is
// reconciled into the real session workspace and close settles it as one
// fs.capture, not just an in-memory fixture.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/bashbridge"
	"github.com/jixoai/keel/internal/hostcmd"
	"github.com/jixoai/keel/internal/hostexec"
	"github.com/jixoai/keel/internal/kernel"
)

func TestHostExecWriteIsVisibleAndCapturedOverLayerfs(t *testing.T) {
	h := newSeamHarness(t)
	root := t.TempDir()
	script := filepath.Join(root, "writer")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n/bin/mkdir -p deep/a/b\nprintf 'from-host\\n' > out.txt\nprintf 'nested\\n' > deep/a/b/nested.txt\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	resolver := hostcmd.NewResolver([]string{root}, nil)
	runner := hostcmd.NewRunner(hostcmd.RunnerOptions{Resolver: resolver, ScratchRoot: t.TempDir()})
	builder := hostexec.NewBuilder(hostexec.SessionBuilderOptions{
		Resolver: resolver,
		Runner:   runner,
	})
	options, err := builder.SessionOptions(h.ctx, h.scope.TenantID, h.scope.SessionID)
	if err != nil {
		t.Fatalf("session options: %v", err)
	}
	bridge := bashbridge.New(bashbridge.Config{Workspace: h.provider, Commands: bashbridge.NewJobCommands(nil)})
	session, err := bridge.NewSessionWithOptions(h.bashCtx("call-host-write"), options)
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	var stdout, stderr strings.Builder
	result, err := session.Run(h.bashCtx("call-host-write"), bashbridge.RunSpec{
		Command: "writer",
		Stdout:  &stdout,
		Stderr:  &stderr,
	})
	if err != nil {
		_ = session.Close()
		t.Fatalf("host run: %v stderr=%q", err, stderr.String())
	}
	if result.ExitCode != 0 {
		_ = session.Close()
		t.Fatalf("host write exit = %d stderr=%q stdout=%q", result.ExitCode, stderr.String(), stdout.String())
	}
	if err := session.Close(); err != nil {
		t.Fatalf("close (capture): %v", err)
	}

	read, err := h.service.Read(h.fileCtx("call-host-read"), mustArgs(t, map[string]any{"path": "out.txt"}))
	if err != nil {
		t.Fatalf("read host-written workspace file: %v", err)
	}
	if read.Content != "from-host\n" {
		t.Fatalf("host-written content = %q", read.Content)
	}
	nested, err := h.service.Read(h.fileCtx("call-host-read-nested"), mustArgs(t, map[string]any{"path": "deep/a/b/nested.txt"}))
	if err != nil {
		t.Fatalf("read nested host-written workspace file: %v", err)
	}
	if nested.Content != "nested\n" {
		t.Fatalf("nested host-written content = %q", nested.Content)
	}
	captures := h.captures(t, kernel.KindFSCapture)
	if len(captures) != 1 {
		t.Fatalf("fs.capture events = %d, want exactly 1", len(captures))
	}
	var payload struct {
		Count int `json:"count"`
	}
	if err := json.Unmarshal(captures[0].Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Count != 2 {
		t.Fatalf("capture count = %d, want the two host-written files", payload.Count)
	}
}
