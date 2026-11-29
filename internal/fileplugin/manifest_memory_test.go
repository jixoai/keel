package fileplugin_test

import (
	"testing"

	"github.com/jixoai/keel/internal/fileplugin"
	"github.com/jixoai/keel/internal/fileplugin/conformance"
)

// TestMemoryManifestConformance runs the shared manifest contract against the
// in-memory implementation used by tests and a deployment without the
// projection tables.
func TestMemoryManifestConformance(t *testing.T) {
	conformance.Run(t, func(t *testing.T) fileplugin.Manifest {
		return fileplugin.NewMemoryManifest()
	})
}
