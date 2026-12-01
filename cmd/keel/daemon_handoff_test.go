package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/deploymentconfig"
	"github.com/jixoai/keel/internal/hotrestart"
)

// TestChildHandoffHelper is re-executed as the supervised child. It acquires
// the daemon's already-bound listener, writes the readiness marker and serves
// HTTP until SIGTERM.
func TestChildHandoffHelper(t *testing.T) {
	if os.Getenv("KEEL_DAEMON_HANDOFF_HELPER") != "1" {
		t.Skip("child listener handoff helper only")
	}
	ln, err := hotrestart.AcquireFromEnv(context.Background())
	if err != nil {
		fmt.Fprintf(os.Stderr, "acquire listener: %v\n", err)
		os.Exit(2)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "child")
	})}
	if path := os.Getenv(serveReadyFileEnv); path != "" {
		if err := os.WriteFile(path, []byte("ready\n"), 0o600); err != nil {
			fmt.Fprintf(os.Stderr, "write ready marker: %v\n", err)
			os.Exit(3)
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		_ = server.Close()
	}()
	if err := server.Serve(ln); err != nil && err != http.ErrServerClosed {
		fmt.Fprintf(os.Stderr, "serve: %v\n", err)
		os.Exit(4)
	}
	os.Exit(0)
}

func TestChildProjectRunnerUsesDaemonOwnedListener(t *testing.T) {
	if !hotrestart.ListenerFDSupported() {
		t.Skip("daemon listener handoff uses the documented bounded rebind fallback on this platform")
	}
	dir := t.TempDir()
	root := filepath.Join(dir, "app")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatalf("mkdir project: %v", err)
	}
	project := daemonProject{
		Name: "handoff",
		Root: root,
		Config: &deploymentconfig.Project{Config: deploymentconfig.Config{
			Server: deploymentconfig.ServerConfig{Addr: "127.0.0.1:0"},
		}},
	}
	ready := make(chan struct{})
	var once bool
	project.Ready = func() {
		if !once {
			once = true
			close(ready)
		}
	}
	runner := &childProjectRunner{
		logDir:     t.TempDir(),
		executable: os.Executable,
		command: func(ctx context.Context, path string, _ daemonProject) *exec.Cmd {
			cmd := exec.CommandContext(ctx, path, "-test.run=^TestChildHandoffHelper$")
			cmd.Env = append(cmd.Env, "KEEL_DAEMON_HANDOFF_HELPER=1")
			return cmd
		},
		handoff: &projectHandoff{},
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- runner.Run(ctx, project) }()
	stopped := false
	defer func() {
		cancel()
		if !stopped {
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Error("child did not stop")
			}
		}
		runner.handoff.close()
	}()

	select {
	case <-ready:
	case err := <-done:
		t.Fatalf("child exited before ready: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("child never became ready")
	}
	owner := runner.handoff.owner
	if owner == nil {
		t.Fatal("daemon did not bind the project listener")
	}
	addr := owner.AddrString()
	client := &http.Client{Timeout: 2 * time.Second}
	response, err := client.Get("http://" + addr + "/")
	if err != nil {
		t.Fatalf("request handed-over listener: %v", err)
	}
	body, _ := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK || string(body) != "child" {
		t.Fatalf("handed-over response = %d %q", response.StatusCode, body)
	}
	if second, err := net.Listen("tcp", addr); err == nil {
		_ = second.Close()
		t.Fatal("project address became bindable while the daemon owned it")
	}
	// The daemon socket remains bound while the child exits, so a successor
	// can acquire the same listener instead of rebinding.
	cancel()
	select {
	case err := <-done:
		stopped = true
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("child stop = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("child did not exit after cancellation")
	}
	// The address stays owned by the daemon until close.
	if second, err := net.Listen("tcp", addr); err == nil {
		_ = second.Close()
		t.Fatal("project address became bindable after the child exited")
	}
}
