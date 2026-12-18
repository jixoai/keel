package main

// Wiring for the external media job surface (jixoai/keel#487).
//
// The job service is process-wide but tenant-scoped: the journal lives under
// $KEEL_HOME/media-jobs (or the CAS root when KEEL_HOME is unset), and the
// runner rebuilds the current generation's VideoTool for every attempt so a
// model-settings write reaches the next job without a restart.

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/artifactstore"
	"github.com/jixoai/keel/internal/layerfs"
	"github.com/jixoai/keel/internal/mediaadapter"
	"github.com/jixoai/keel/internal/mediajobs"
)

// newMediaJobService builds the service over the deployment's durable journal.
func newMediaJobService(
	opts serveOptions,
	build func() (*mediaadapter.VideoTool, error),
	sessionExists func(ctx context.Context, tenantID, sessionID uuid.UUID) (bool, error),
	validateReference func(ctx context.Context, tenantID, sessionID uuid.UUID, ref string) error,
	log *slog.Logger,
) (*mediajobs.Service, error) {
	root, ephemeral := mediaJobsRoot(opts)
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, fmt.Errorf("create media jobs journal root: %w", err)
	}
	// The root holds every tenant's job records; keep it owner-only even when a
	// previous run or the OS created it with looser permissions.
	_ = os.Chmod(root, 0o700)
	configuredRoot := strings.TrimSpace(os.Getenv("KEEL_HOME")) != "" || strings.TrimSpace(opts.CASDir) != ""
	if !configuredRoot {
		log.Warn("media jobs journal is using a per-user cache/temp root, not the deployment state; set KEEL_HOME or KEEL_CAS_DIR for durable deployment storage",
			"root", root, "ephemeral", ephemeral)
	} else if ephemeral {
		log.Warn("media jobs journal uses a per-user temp root; queued jobs survive a process restart but not a reboot",
			"root", root)
	}
	servingTenant := ""
	if opts.TenantID != uuid.Nil {
		servingTenant = opts.TenantID.String()
	}
	return mediajobs.New(mediajobs.Config{
		Root:              root,
		Runner:            &mediajobs.VideoRunner{Build: build},
		ServingTenant:     servingTenant,
		SessionExists:     sessionExists,
		ValidateReference: validateReference,
		Logger:            log,
	})
}

// mediaJobReferenceValidator checks a caller-supplied sha256: reference against
// the (tenant, session) owner marker written by the media artifact store. It
// opens no bytes: OpenSessionArtifact validates the owner, retention reference
// and metadata, then returns an open object the validator closes.
func mediaJobReferenceValidator(store *layerfs.Store) func(context.Context, uuid.UUID, uuid.UUID, string) error {
	if store == nil {
		return nil
	}
	reader := &artifactstore.Reader{
		Store:    store,
		Metadata: artifactstore.NewMetadataStore(store.Root()),
	}
	return func(ctx context.Context, tenantID, sessionID uuid.UUID, ref string) error {
		artifact, err := reader.OpenSessionArtifact(ctx, tenantID, sessionID, ref)
		if err != nil {
			return err
		}
		return artifact.Content.Close()
	}
}

// mediaJobsRoot prefers KEEL_HOME, then the CAS root, then the per-user cache
// directory. Only when the cache dir is unavailable does it use a per-user temp
// path (never the fixed world-writable /tmp/keel-media-jobs) and report
// ephemeral=true.
func mediaJobsRoot(opts serveOptions) (string, bool) {
	if home := strings.TrimSpace(os.Getenv("KEEL_HOME")); home != "" {
		return filepath.Join(home, "media-jobs"), false
	}
	if cas := strings.TrimSpace(opts.CASDir); cas != "" {
		return filepath.Join(cas, "media-jobs"), false
	}
	if cache, err := os.UserCacheDir(); err == nil && strings.TrimSpace(cache) != "" {
		return filepath.Join(cache, "keel", "media-jobs"), false
	}
	user := strings.TrimSpace(os.Getenv("USER"))
	if user == "" {
		user = strings.TrimSpace(os.Getenv("USERNAME"))
	}
	if user == "" {
		user = "unknown"
	}
	user = strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		default:
			return '_'
		}
	}, user)
	return filepath.Join(os.TempDir(), "keel-media-jobs-"+user), true
}
