package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/deploymentconfig"
	"github.com/jixoai/keel/internal/projectroot"
)

// Project file roots (change plugin-product-contracts, capability
// project-file-roots). The product block in keel.toml names a product
// namespace; this wiring turns it into one local ProjectHandle, starts the
// loopback path guard sidecars call, and exposes the Host to the plugin
// runtime/manager. A project without `[project] product` exposes no file root
// at all: plugins receive a nil DataRoot and sidecars receive no
// KEEL_PLUGIN_DATA_ROOT* variables.
type projectRootWiring struct {
	host    *projectroot.Host
	project projectroot.ProjectHandle
	guard   *projectRootGuard
	logger  *slog.Logger
}

// Close stops the loopback guard. It runs after the plugin runtime unloads.
func (w *projectRootWiring) Close(ctx context.Context) {
	if w == nil {
		return
	}
	if w.guard != nil {
		w.guard.Close(ctx)
	}
	if closer, ok := w.project.(interface{ Close() error }); ok {
		_ = closer.Close()
	}
}

// projectRootGuard is the loopback listener that validates sidecar path
// requests. It never exposes the project root: every request is bound to one
// plugin by its marker.
type projectRootGuard struct {
	server   *http.Server
	listener net.Listener
	url      string
}

func (g *projectRootGuard) Close(ctx context.Context) {
	if g == nil {
		return
	}
	if g.server != nil {
		if err := g.server.Shutdown(ctx); err != nil {
			slog.Default().Warn("project data-root guard shutdown", "err", err)
		}
	}
	if g.listener != nil {
		_ = g.listener.Close()
	}
}

func newProjectRootWiring(opts serveOptions, log *slog.Logger) (*projectRootWiring, error) {
	product := strings.TrimSpace(opts.ProjectProduct)
	backend := strings.TrimSpace(opts.ProjectDataBackend)
	if backend == "" {
		backend = deploymentconfig.DataBackendLocal
	}
	if product == "" {
		if backend != deploymentconfig.DataBackendLocal || strings.TrimSpace(opts.ProjectDataRoot) != "" ||
			strings.TrimSpace(opts.ProjectDataRemoteURL) != "" {
			return nil, fmt.Errorf("%w: project data roots require [project] product", projectroot.ErrConfig)
		}
		return nil, nil
	}
	if !deploymentconfig.ValidDataBackend(backend) {
		return nil, fmt.Errorf("%w: data_backend %q", projectroot.ErrConfig, opts.ProjectDataBackend)
	}
	projectRoot := strings.TrimSpace(opts.ProjectHome)
	if projectRoot == "" {
		return nil, fmt.Errorf("%w: project data roots require a project home", projectroot.ErrConfig)
	}
	projectID := opts.ProjectHome
	if opts.TenantID != uuid.Nil {
		projectID = opts.TenantID.String()
	}
	productRoot := strings.TrimSpace(opts.ProjectDataRoot)
	if productRoot == "" {
		productRoot = strings.TrimSpace(opts.ProjectProductRoot)
	}
	var project projectroot.ProjectHandle
	switch backend {
	case deploymentconfig.DataBackendLocal:
		local, err := projectroot.NewLocal(projectroot.LocalOptions{
			ProjectID:   projectID,
			ProjectRoot: projectRoot,
			Product:     product,
			ProductRoot: productRoot,
		})
		if err != nil {
			return nil, fmt.Errorf("%w: %v", projectroot.ErrConfig, err)
		}
		project = local
	case deploymentconfig.DataBackendLayerFS:
		layer, err := projectroot.NewLayerFS(projectroot.LayerFSOptions{
			ProjectID:   projectID,
			ProjectRoot: projectRoot,
			Product:     product,
			ProductRoot: productRoot,
		})
		if err != nil {
			return nil, fmt.Errorf("%w: %v", projectroot.ErrConfig, err)
		}
		project = layer
	case deploymentconfig.DataBackendRemote:
		remoteURL := strings.TrimSpace(opts.ProjectDataRemoteURL)
		if remoteURL == "" {
			return nil, fmt.Errorf("%w: data_backend=remote requires data_remote_url", projectroot.ErrConfig)
		}
		token := strings.TrimSpace(opts.ProjectDataRemoteToken)
		if token == "" {
			return nil, fmt.Errorf("%w: data_backend=remote requires a resolved data_remote_token_env", projectroot.ErrConfig)
		}
		remote, err := projectroot.NewRemote(projectroot.RemoteOptions{
			ProjectID: projectID,
			BaseURL:   remoteURL,
			Token:     token,
		})
		if err != nil {
			return nil, fmt.Errorf("%w: %v", projectroot.ErrConfig, err)
		}
		project = remote
	default:
		return nil, fmt.Errorf("%w: data_backend %q", projectroot.ErrConfig, backend)
	}
	host, err := projectroot.NewHost(projectroot.HostOptions{Project: project})
	if err != nil {
		return nil, fmt.Errorf("%w: %v", projectroot.ErrConfig, err)
	}
	guard, err := startProjectRootGuard(host, log)
	if err != nil {
		return nil, err
	}
	host.SetSidecarEndpoint(guard.url, "")
	// The token is deliberately absent from this line: it is env-only.
	log.Info("project file roots enabled", "product", product, "backend", backend, "root", projectRoot, "guard", guard.url)
	return &projectRootWiring{host: host, project: project, guard: guard, logger: log}, nil
}

func startProjectRootGuard(host *projectroot.Host, log *slog.Logger) (*projectRootGuard, error) {
	mux := http.NewServeMux()
	mux.Handle(projectroot.GuardPath, host.Handler())
	server := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    8 << 10,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("project data-root guard listen: %w", err)
	}
	guard := &projectRootGuard{
		server:   server,
		listener: listener,
		url:      "http://" + listener.Addr().String() + projectroot.GuardPath,
	}
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("project data-root guard serve", "err", err)
		}
	}()
	return guard, nil
}
