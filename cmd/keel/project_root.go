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
	host   *projectroot.Host
	guard  *projectRootGuard
	logger *slog.Logger
}

// Close stops the loopback guard. It runs after the plugin runtime unloads.
func (w *projectRootWiring) Close(ctx context.Context) {
	if w == nil || w.guard == nil {
		return
	}
	w.guard.Close(ctx)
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
	if product == "" {
		return nil, nil
	}
	projectRoot := strings.TrimSpace(opts.ProjectHome)
	if projectRoot == "" {
		return nil, errors.New("project file roots: [project] product requires a project home")
	}
	projectID := opts.ProjectHome
	if opts.TenantID != uuid.Nil {
		projectID = opts.TenantID.String()
	}
	project, err := projectroot.NewLocal(projectroot.LocalOptions{
		ProjectID:   projectID,
		ProjectRoot: projectRoot,
		Product:     product,
		ProductRoot: strings.TrimSpace(opts.ProjectProductRoot),
	})
	if err != nil {
		return nil, fmt.Errorf("project file roots: %w", err)
	}
	host, err := projectroot.NewHost(projectroot.HostOptions{Project: project})
	if err != nil {
		return nil, fmt.Errorf("project file roots: %w", err)
	}
	guard, err := startProjectRootGuard(host, log)
	if err != nil {
		return nil, err
	}
	host.SetSidecarEndpoint(guard.url, "")
	log.Info("project file roots enabled", "product", product, "root", projectRoot, "guard", guard.url)
	return &projectRootWiring{host: host, guard: guard, logger: log}, nil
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
