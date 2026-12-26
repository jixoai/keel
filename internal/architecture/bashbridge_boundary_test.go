package architecture

// The gbash adapter must never spawn a host process. The contract
// (docs/GBASH-CONTRACT.md §4.3) names a `go list -deps` assertion; this is that
// assertion. The sandbox host-command bridge is a separate, deployment-
// allowlisted package, so this guard pins the adapter itself rather than the
// whole module.

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestBashbridgeAdapterDoesNotImportHostExec(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "go", "list", "-deps", "github.com/jixoai/keel/internal/bashbridge").Output()
	if err != nil {
		t.Fatalf("go list -deps bashbridge: %v", err)
	}
	for _, dependency := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if dependency == "os/exec" {
			t.Errorf("the gbash adapter imports os/exec; host command execution belongs to the explicit sandbox bridge")
		}
		// The session host-exec runner (internal/hostcmd) is an os/exec owner;
		// even a transitive dependency on it would pull os/exec into the adapter.
		if dependency == "github.com/jixoai/keel/internal/hostcmd" {
			t.Errorf("the gbash adapter imports internal/hostcmd; host command execution belongs to the assembly-layer wrapper")
		}
	}
}
