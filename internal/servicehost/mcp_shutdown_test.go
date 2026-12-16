package servicehost

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/host"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/loadout"
	"github.com/jixoai/keel/internal/mcp"
	"github.com/jixoai/keel/internal/mcphost"
)

const mcpShutdownHelperEnv = "KEEL_SERVICEHOST_MCP_SHUTDOWN_HELPER"

// TestMCPServiceShutdownHelperProcess is a stdio MCP child that completes the
// legacy handshake, then stays alive without ever reading stdin again. The
// parent's next large Send fills the pipe and blocks until the transport is
// closed/unblocked.
func TestMCPServiceShutdownHelperProcess(t *testing.T) {
	if os.Getenv(mcpShutdownHelperEnv) != "1" {
		t.Skip("helper process entry point; set " + mcpShutdownHelperEnv + "=1")
	}
	os.Exit(runMCPServiceShutdownHelper())
}

func runMCPServiceShutdownHelper() int {
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64*1024), mcp.DefaultMaxMessageBytes)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var request struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if err := json.Unmarshal(line, &request); err != nil || len(request.ID) == 0 {
			continue // notification or malformed line
		}
		var result any
		switch request.Method {
		case "initialize":
			result = map[string]any{
				"protocolVersion": "2025-11-25",
				"capabilities":    map[string]any{"tools": map[string]any{"listChanged": true}},
				"serverInfo":      map[string]any{"name": "shutdown-fixture", "version": "1.0.0"},
			}
		case "tools/list":
			result = map[string]any{
				"tools": []any{map[string]any{
					"name":        "stall",
					"inputSchema": map[string]any{"type": "object"},
				}},
			}
		default:
			result = map[string]any{}
		}
		encoded, err := json.Marshal(map[string]any{
			"jsonrpc": mcp.JSONRPCVersion,
			"id":      request.ID,
			"result":  result,
		})
		if err == nil {
			_, _ = os.Stdout.Write(append(encoded, '\n'))
		}
		if request.Method == "tools/list" {
			// The handshake is complete; never read stdin again.
			for {
				time.Sleep(time.Hour)
			}
		}
	}
	return 0
}

func shutdownLargeMessage() mcp.Message {
	return &mcp.Notification{
		JSONRPC: mcp.JSONRPCVersion,
		Method:  "notifications/stalled",
		Params:  json.RawMessage(`"` + strings.Repeat("x", 1<<20) + `"`),
	}
}

// waitShutdownTransportWriteBlocked waits until the transport has a Send stuck
// in stdin.Write: a probe Send with a short context then expires waiting for
// the write slot instead of fitting into the pipe.
func waitShutdownTransportWriteBlocked(t *testing.T, transport *mcp.StdioTransport) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		probeCtx, cancel := context.WithTimeout(context.Background(), 15*time.Millisecond)
		lastErr = transport.Send(probeCtx, &mcp.Notification{JSONRPC: mcp.JSONRPCVersion, Method: "notifications/probe"})
		cancel()
		if errors.Is(lastErr, context.DeadlineExceeded) {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("Send never blocked in stdin.Write (last probe err: %v)", lastErr)
}

// shutdownRefreshFleet signals when a debounced catalogue refresh enters
// RefreshServer, then delegates to the real manager. The refresh uses the
// dispatcher's background context; its ListTools Send blocks behind the already
// blocked Send until the shutdown path closes/unblocks the transport.
type shutdownRefreshFleet struct {
	*mcp.Manager
	once    sync.Once
	entered chan struct{}
}

func (f *shutdownRefreshFleet) RefreshServer(ctx context.Context, name string) (mcp.ToolDiff, error) {
	f.once.Do(func() { close(f.entered) })
	return f.Manager.RefreshServer(ctx, name)
}

// TestRuntimeCloseBoundsBlockedMCPStdioWrite is the #418 regression: a child
// that stops reading stdin leaves a Send blocked in stdin.Write, and a
// background debounce refresh is queued behind it. Runtime.Close(ctx) must
// cancel producers, close/unblock the transport and join within the deadline,
// stopping the child instead of waiting forever before close.
func TestRuntimeCloseBoundsBlockedMCPStdioWrite(t *testing.T) {
	if testing.Short() {
		t.Skip("spawns a helper child and exercises real teardown timing")
	}
	logs := &bytes.Buffer{}
	logger := slog.New(slog.NewTextHandler(logs, nil))
	k := kernel.New(kernel.NewMemStore(), kernel.Options{})
	rt, err := Boot(context.Background(), Config{
		Seams: Seams{Committer: k, Reader: k, Leases: k, External: k, Runs: fakeMirror{}, Logger: logger},
		Tenant: host.TenantConfig{
			MCP: host.MCPConfig{Servers: map[string]host.MCPServerConfig{
				"fixture": {Command: os.Args[0]},
			}},
		},
		Options:   loadout.Options{Revision: 1},
		RuntimeID: "mcp-shutdown-test",
		MCP: MCPOptions{
			Entries: []mcp.ServerEntry{{
				Name: "fixture",
				Config: map[string]any{
					"command": os.Args[0],
					"args":    []any{"-test.run=^TestMCPServiceShutdownHelperProcess$"},
					"env":     map[string]any{mcpShutdownHelperEnv: "1"},
				},
			}},
			ConnectOptions: mcp.ConnectOptions{
				ClientName:          "shutdown-test",
				ClientVersion:       "1.0.0",
				Logger:              logger,
				Stderr:              io.Discard,
				RequestTimeout:      30 * time.Minute,
				HealthCheckInterval: time.Hour,
				Era:                 mcp.EraLegacy,
			},
			Events: &mcphost.EventsOptions{Debounce: 10 * time.Millisecond, Logger: logger},
		},
	})
	if err != nil {
		t.Fatalf("Boot: %v", err)
	}

	manager := rt.MCPManager()
	if manager == nil {
		t.Fatal("MCP manager did not activate")
	}
	servers := manager.Servers()
	if len(servers) != 1 || servers[0].Err != nil || servers[0].Client == nil {
		t.Fatalf("MCP servers = %#v", servers)
	}
	transport, ok := servers[0].Transport.(*mcp.StdioTransport)
	if !ok || transport == nil {
		t.Fatalf("MCP transport = %T, want *mcp.StdioTransport", servers[0].Transport)
	}
	pid := transport.PID()
	if pid == 0 {
		t.Fatal("helper child has no pid")
	}

	sendDone := make(chan error, 1)
	go func() { sendDone <- transport.Send(context.Background(), shutdownLargeMessage()) }()
	t.Cleanup(func() {
		// Release the blocked write even if an assertion below fails early.
		transport.Unblock()
		_ = transport.Close()
	})
	waitShutdownTransportWriteBlocked(t, transport)

	svc, ok := rt.engine.Lookup(loadout.ServiceMCP)
	if !ok {
		t.Fatal("mcp service missing from the live graph")
	}
	mcpSvc, ok := svc.(*mcpService)
	if !ok || mcpSvc.events == nil {
		t.Fatalf("mcp service = %T, want events-wired *mcpService", svc)
	}
	probe := &shutdownRefreshFleet{Manager: manager, entered: make(chan struct{})}
	mcpSvc.events.SetFleet(probe)
	mcpSvc.events.MarkDirty("fixture", "tools")
	select {
	case <-probe.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("debounced refresh never started")
	}

	closeCtx, cancelClose := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancelClose()
	closeDone := make(chan error, 1)
	start := time.Now()
	go func() { closeDone <- rt.Close(closeCtx) }()
	select {
	case err := <-closeDone:
		elapsed := time.Since(start)
		if err != nil {
			t.Fatalf("Runtime.Close: %v", err)
		}
		if elapsed > 1500*time.Millisecond {
			t.Fatalf("Runtime.Close returned after %s, want well inside the 2s deadline", elapsed)
		}
		if got := mcpSvc.events.AbandonedJoins(); got != 0 {
			t.Fatalf("Events.AbandonedJoins = %d, want 0 (transport was not unblocked before join)", got)
		}
		if got := manager.AbandonedJoins(); got != 0 {
			t.Fatalf("Manager.AbandonedJoins = %d, want 0", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Runtime.Close hung on a blocked MCP stdio write")
	}

	select {
	case <-transport.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("helper child was not stopped after Runtime.Close")
	}
	if err := transport.Send(context.Background(), &mcp.Notification{JSONRPC: mcp.JSONRPCVersion, Method: "notifications/after"}); err == nil {
		t.Fatal("Send succeeded after the transport closed")
	}
	if !strings.Contains(logs.String(), "mcp catalogue refresh failed") && !strings.Contains(logs.String(), "mcp listen") {
		// The refresh failure is expected; missing logs are not a failure, but
		// keep the log buffer inspected on failure diagnostics.
		_ = logs
	}
	if !strings.Contains(logs.String(), "mcp catalogue refresh failed") {
		t.Fatalf("debounced refresh did not fail through the closed transport; logs:\n%s", logs.String())
	}
	select {
	case err := <-sendDone:
		if err == nil {
			t.Fatal("blocked Send returned nil after shutdown")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("blocked Send did not return after shutdown unblocked the transport")
	}
	if got := servers[0].Client.State(); got != mcp.ClientClosed {
		t.Fatalf("client state = %q, want closed", got)
	}
}
