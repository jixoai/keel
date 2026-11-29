package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/accesswire"
	"github.com/jixoai/keel/internal/boardintegration"
	"github.com/jixoai/keel/internal/store"
)

// boardDeploymentEnabled reads the deployment-level board switch.
//
// The board is OFF by default (keel-board-v1 design §20: /v1/board/* returns
// 404 board_disabled until a deployment opts in). KEEL_BOARD_ENABLED=1 (or
// true/yes/on) enables the surface; an empty or 0/false/no/off value keeps the
// routes mounted but answers 404 board_disabled. The tenant-level board.enabled
// and board.sync.enabled flags narrow this deployment switch further; they
// cannot enable a deployment that never opted in. An unrecognized value fails
// startup instead of guessing.
func boardDeploymentEnabled() (bool, error) {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv("KEEL_BOARD_ENABLED")))
	switch raw {
	case "1", "true", "yes", "on":
		return true, nil
	case "", "0", "false", "no", "off":
		return false, nil
	default:
		return false, fmt.Errorf("KEEL_BOARD_ENABLED=%q: want 1/true/yes/on or 0/false/no/off", raw)
	}
}

// boardDSN returns the board-specific PostgreSQL DSN. Keel's own DSN is never
// inherited: a board that should use the same database sets KEEL_BOARD_DSN to
// it explicitly. The value is used by the RLS role check only after Surface
// resolved a PostgreSQL backend.
func boardDSN() string {
	return strings.TrimSpace(os.Getenv("KEEL_BOARD_DSN"))
}

// boardFileHosts reads the inbound file/link URL host allowlist. Empty is the
// safe default: the sync host refuses every inbound URL rather than fetching an
// arbitrary host named by a platform payload.
func boardFileHosts() []string {
	raw := strings.TrimSpace(os.Getenv("KEEL_BOARD_FILE_HOSTS"))
	if raw == "" {
		return nil
	}
	out := make([]string, 0, 4)
	for _, part := range strings.Split(raw, ",") {
		if host := strings.TrimSpace(part); host != "" {
			out = append(out, host)
		}
	}
	return out
}

// boardProviderHosts reads the custom platform API endpoint allowlist. Empty
// keeps every adapter on its built-in endpoint.
func boardProviderHosts() []string {
	raw := strings.TrimSpace(os.Getenv("KEEL_BOARD_PROVIDER_HOSTS"))
	if raw == "" {
		return nil
	}
	out := make([]string, 0, 4)
	for _, part := range strings.Split(raw, ",") {
		if host := strings.TrimSpace(part); host != "" {
			out = append(out, host)
		}
	}
	return out
}

// boardServeOptions is the configure hook `keel serve` installs. Every
// environment-derived option lives here so the serve wiring itself is testable
// (in particular KEEL_BOARD_PROVIDER_HOSTS, which otherwise silently leaves a
// console-declared provider allowlist unused).
func boardServeOptions(secretBox *store.SecretBox, casDir string) func(*boardintegration.Options) {
	return func(options *boardintegration.Options) {
		// 10.6/12.x: tenant entry documents and their secrets. A deployment
		// without KEEL_SECRET_KEY keeps sync fail-closed (credential missing).
		options.SecretBox = secretBox
		options.BlobDir = casDir
		options.FileHosts = boardFileHosts()
		options.ProviderHosts = boardProviderHosts()
		options.MaxFileBytes = envInt64("KEEL_BOARD_MAX_FILE_BYTES", 0)
		options.MaxFiles = envInt("KEEL_BOARD_MAX_FILES", 0)
		options.MaxLinks = envInt("KEEL_BOARD_MAX_LINKS", 0)
		options.MaxWebhookBody = envInt64("KEEL_BOARD_MAX_WEBHOOK_BYTES", 0)
		options.FileFetchTimeout = envDuration("KEEL_BOARD_FILE_TIMEOUT", 0)
	}
}

// boardStorageConfig is the environment-derived board storage input. It does
// not pick a backend: an empty Backend is resolved from the DSN scheme or
// SQLite path by boardintegration.New. No board source at all yields a disabled
// board (ErrNotConfigured), never a PostgreSQL default.
type boardStorageConfig struct {
	Backend           boardintegration.Backend
	Profile           boardintegration.Profile
	DSN               string
	Schema            string
	SQLitePath        string
	SQLiteBusyTimeout time.Duration
}

// boardStorageConfigFromEnv maps the board storage environment. A board source
// (KEEL_BOARD_DSN, KEEL_BOARD_BACKEND or KEEL_BOARD_SQLITE_PATH) is required;
// keel's own DSN is never inherited. Backend/profile/duration syntax is
// validated here; scheme inference, mixed-source refusal and the SQLite/PG
// capability gate belong to boardintegration.New.
func boardStorageConfigFromEnv() (boardStorageConfig, error) {
	backend := boardintegration.Backend(strings.ToLower(strings.TrimSpace(os.Getenv("KEEL_BOARD_BACKEND"))))
	switch backend {
	case "", boardintegration.BackendPostgres, boardintegration.BackendSQLite:
	default:
		return boardStorageConfig{}, fmt.Errorf("%w: KEEL_BOARD_BACKEND=%q wants postgres or sqlite", boardintegration.ErrInvalidStorageConfig, backend)
	}
	profile := boardintegration.Profile(strings.ToLower(strings.TrimSpace(os.Getenv("KEEL_BOARD_PROFILE"))))
	switch profile {
	case "", boardintegration.ProfileCluster, boardintegration.ProfileSingle:
	default:
		return boardStorageConfig{}, fmt.Errorf("%w: KEEL_BOARD_PROFILE=%q wants cluster or single", boardintegration.ErrInvalidStorageConfig, profile)
	}
	sqlitePath := strings.TrimSpace(os.Getenv("KEEL_BOARD_SQLITE_PATH"))
	var busyTimeout time.Duration
	if raw := strings.TrimSpace(os.Getenv("KEEL_BOARD_SQLITE_BUSY_TIMEOUT")); raw != "" {
		parsed, parseErr := time.ParseDuration(raw)
		if parseErr != nil || parsed < 0 || (parsed > 0 && (parsed < time.Millisecond || parsed%time.Millisecond != 0)) {
			return boardStorageConfig{}, fmt.Errorf("%w: KEEL_BOARD_SQLITE_BUSY_TIMEOUT=%q wants a whole number of milliseconds and at least 1ms, such as 5s", boardintegration.ErrInvalidStorageConfig, raw)
		}
		busyTimeout = parsed
	}
	// Only a board-specific source enables the mount. keel's DSN is not
	// inherited: a deployment sharing the keel database sets KEEL_BOARD_DSN.
	dsn := strings.TrimSpace(os.Getenv("KEEL_BOARD_DSN"))
	return boardStorageConfig{
		Backend: backend, Profile: profile, DSN: dsn,
		Schema:     strings.TrimSpace(os.Getenv("KEEL_BOARD_SCHEMA")),
		SQLitePath: sqlitePath, SQLiteBusyTimeout: busyTimeout,
	}, nil
}

// boardWiring is the board surface as the serve loop mounts it. A disabled
// deployment still supplies handlers (404 board_disabled) so the route shape
// does not change with the flag.
type boardWiring struct {
	API     http.Handler
	Webhook http.Handler
	Surface *boardintegration.Surface
}

// newBoardWiring selects the board handlers for this deployment. It is the
// tested seam between the flag and the HTTP mux; the disabled path never opens
// a board connection.
func newBoardWiring(ctx context.Context, _ string, tenantID uuid.UUID, access *accesswire.Bridge, st *store.Store, logger *slog.Logger) (*boardWiring, error) {
	return newBoardWiringWithOptions(ctx, "", tenantID, access, st, logger, nil)
}

// newBoardWiringWithOptions is newBoardWiring plus the sync wiring a serve
// process supplies (tenant secret box, blob directory, file/link allowlist,
// limits). Keeping it separate leaves the default-off seam testable without
// constructing a store or a secret key.
// The second parameter is kept for the serve call shape but is intentionally
// ignored: a non-empty keel DSN must not enable or select board storage.
func newBoardWiringWithOptions(ctx context.Context, _ string, tenantID uuid.UUID, access *accesswire.Bridge, st *store.Store, logger *slog.Logger, configure func(*boardintegration.Options)) (*boardWiring, error) {
	enabled, err := boardDeploymentEnabled()
	if err != nil {
		return nil, err
	}
	if !enabled {
		return disabledBoardWiring(), nil
	}
	cfg, err := boardStorageConfigFromEnv()
	if err != nil {
		return nil, err
	}
	options := boardintegration.Options{
		Backend:             cfg.Backend,
		Profile:             cfg.Profile,
		DSN:                 cfg.DSN,
		Schema:              cfg.Schema,
		SQLitePath:          cfg.SQLitePath,
		SQLiteBusyTimeout:   cfg.SQLiteBusyTimeout,
		Access:              access,
		Store:               st,
		TenantID:            tenantID,
		Logger:              logger,
		ChannelScanInterval: envDuration("KEEL_BOARD_CHANNEL_SCAN", 0),
	}
	if configure != nil {
		configure(&options)
	}
	surface, err := boardintegration.New(ctx, options)
	if errors.Is(err, boardintegration.ErrNotConfigured) {
		// The deployment opted in but supplied no board storage at all. Keep the
		// routes mounted as disabled instead of guessing PostgreSQL.
		if logger != nil {
			logger.Warn("board is enabled but no board storage backend is configured; board stays disabled")
		}
		return disabledBoardWiring(), nil
	}
	if err != nil {
		return nil, fmt.Errorf("board surface: %w", err)
	}
	return &boardWiring{API: surface.API(), Webhook: surface.Webhook(), Surface: surface}, nil
}

// disabledBoardWiring keeps the route shape without opening storage.
func disabledBoardWiring() *boardWiring {
	return &boardWiring{
		API:     boardintegration.DisabledHandler(),
		Webhook: boardintegration.DisabledHandler(),
	}
}
