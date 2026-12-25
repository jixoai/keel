package architecture

// External connection services stay ephemeral (plugin-action-tasks spec:
// "External services do not write primary tables"). The MCP connection pool and
// the realtime bridge may hold connection state in memory and may enqueue an
// action; they must not import the primary store, the process-plugin runtime or
// the action dispatcher and call them directly.
//
// The guard is over each package's own direct imports, not the transitive
// graph: internal/mcp intentionally depends on internal/mcp/oauth, which owns
// durable OAuth credential rows (product data, not connection state).
// internal/httpapi is the HTTP edge itself, not an external service.

import (
	"os/exec"
	"strings"
	"testing"
)

const (
	realtimeImportPath       = "github.com/jixoai/keel/internal/realtime"
	pluginHostImportPath     = "github.com/jixoai/keel/internal/pluginhost"
	pluginAssemblyImportPath = "github.com/jixoai/keel/internal/pluginassembly"
	pluginActionImportPath   = "github.com/jixoai/keel/internal/pluginaction"
)

func TestConnectionServicesStayEphemeral(t *testing.T) {
	for _, pkg := range []string{mcpImportPath, realtimeImportPath} {
		imports := directImports(t, pkg)
		for _, forbidden := range []string{
			storeImportPath,
			pluginHostImportPath,
			pluginAssemblyImportPath,
			pluginActionImportPath,
		} {
			if imports[forbidden] {
				t.Errorf("boundary violated: %s directly imports %s; connection services must stay ephemeral and enqueue actions", pkg, forbidden)
			}
		}
	}
}

func directImports(t *testing.T, pkg string) map[string]bool {
	t.Helper()
	out, err := exec.Command("go", "list", "-f", `{{join .Imports "\n"}}`, pkg).Output()
	if err != nil {
		t.Fatalf("go list imports %s: %v", pkg, err)
	}
	imports := make(map[string]bool)
	for _, line := range strings.Split(string(out), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			imports[line] = true
		}
	}
	return imports
}
