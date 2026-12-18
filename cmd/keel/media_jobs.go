package main

// Wiring for the external media job surface (jixoai/keel#487).
//
// The job service is process-wide but tenant-scoped: the journal lives under
// $KEEL_HOME/media-jobs (or the CAS root when KEEL_HOME is unset), and the
// runner rebuilds the current generation's VideoTool for every attempt so a
// model-settings write reaches the next job without a restart.

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/mediaadapter"
	"github.com/jixoai/keel/internal/mediajobs"
)

// newMediaJobService builds the service over the deployment's durable journal.
func newMediaJobService(opts serveOptions, build func() (*mediaadapter.VideoTool, error), log *slog.Logger) (*mediajobs.Service, error) {
	root, ephemeral := mediaJobsRoot(opts)
	if ephemeral {
		log.Warn("media jobs journal uses an ephemeral temp root; queued jobs survive a process restart but not a reboot",
			"root", root)
	}
	servingTenant := ""
	if opts.TenantID != uuid.Nil {
		servingTenant = opts.TenantID.String()
	}
	return mediajobs.New(mediajobs.Config{
		Root:          root,
		Runner:        &mediajobs.VideoRunner{Build: build},
		ServingTenant: servingTenant,
		Logger:        log,
	})
}

// mediaJobsRoot prefers KEEL_HOME, then the CAS root. Without either it falls
// back to a temp dir and reports ephemeral=true instead of disabling the API.
func mediaJobsRoot(opts serveOptions) (string, bool) {
	if home := strings.TrimSpace(os.Getenv("KEEL_HOME")); home != "" {
		return filepath.Join(home, "media-jobs"), false
	}
	if cas := strings.TrimSpace(opts.CASDir); cas != "" {
		return filepath.Join(cas, "media-jobs"), false
	}
	return filepath.Join(os.TempDir(), "keel-media-jobs"), true
}
