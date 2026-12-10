package architecture

import "testing"

// modelKindPackage is the v2 model taxonomy (change keel-model-taxonomy):
// model kinds, per-kind capability contracts, the provider wire vocabulary,
// the document decoder and the reference table.
const modelKindPackage = "github.com/jixoai/keel/internal/modelkind"

// TestModelKindStaysPure pins the same purity rule internal/modelcfg carries:
// the taxonomy is pure data (decode/validate/match, no IO), so it must not
// depend on the kernel, the store, the product layers or the v1 configuration
// resolver. The two configuration layers have to stay independently
// replaceable until the runtime reading face moves to v2.
func TestModelKindStaysPure(t *testing.T) {
	forbidden := append([]string{}, kernelPackages...)
	forbidden = append(forbidden,
		"github.com/jixoai/keel/internal/harnessapi",
		"github.com/jixoai/keel/internal/harnessext",
		"github.com/jixoai/keel/internal/servicehost",
		"github.com/jixoai/keel/internal/access",
		"github.com/jixoai/keel/internal/auth",
		"github.com/jixoai/keel/internal/store",
		"github.com/jixoai/keel/internal/kernel",
		modelConfigPackage,
		"github.com/jixoai/keel/cmd/keel",
	)
	graph := packageGraph(t, modelKindPackage)
	for _, dependency := range forbidden {
		requireNoImport(t, graph, modelKindPackage, dependency)
	}
}
