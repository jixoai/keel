package projectroot

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
)

// Sidecar environment. A sidecar never receives the project root or another
// plugin's root: only the resolved data-root directory, a host-issued marker
// bound to that plugin, and optionally the loopback guard URL the host uses to
// validate every path request.
const (
	// EnvDataRoot is the resolved data-root directory (local backends only).
	EnvDataRoot = "KEEL_PLUGIN_DATA_ROOT"
	// EnvDataRootMarker proves the directory was allocated by this host for
	// this plugin. It is per process and never written to disk.
	EnvDataRootMarker = "KEEL_PLUGIN_DATA_ROOT_MARKER"
	// EnvDataRootToken is the per-plugin bearer secret the sidecar presents to
	// the guard with every path request. It is distinct from the marker and is
	// never logged.
	EnvDataRootToken = "KEEL_PLUGIN_DATA_ROOT_TOKEN"
	// EnvDataRootURL is the loopback path-validation endpoint. Every request
	// carries the marker and token; the host refuses a path outside that
	// plugin's root.
	EnvDataRootURL = "KEEL_PLUGIN_DATA_ROOT_URL"
	// GuardPath is the path-validation endpoint.
	GuardPath = "/v1/project-root/resolve"
)

// SidecarDataRoot is the *only* project-file information a sidecar learns.
type SidecarDataRoot struct {
	Path   string
	Marker string
	Token  string
	URL    string
}

// HostOptions wires the per-plugin allocation host.
type HostOptions struct {
	// Project is the product project handle (required).
	Project ProjectHandle
	// Requirements reports the capabilities one plugin requires. Nil requires
	// nothing; a backend that lacks a required capability refuses that plugin
	// with ErrCapability.
	Requirements func(pluginID string) Requirements
	// Random overrides the marker entropy source (tests).
	Random io.Reader
}

// Host is the one authority that allocates plugin data roots, preserves them
// across lifecycle transitions, and issues sidecar path markers.
type Host struct {
	project      ProjectHandle
	requirements func(pluginID string) Requirements
	random       io.Reader

	mu       sync.Mutex
	markers  map[string]string // marker -> plugin id
	tokens   map[string]string // plugin id -> bearer token
	byPlugin map[string]string // plugin id -> marker
	endpoint string
	secret   string
}

// NewHost builds the allocation host.
func NewHost(opts HostOptions) (*Host, error) {
	if opts.Project == nil {
		return nil, fmt.Errorf("%w: a project handle is required", ErrInvalidPath)
	}
	random := opts.Random
	if random == nil {
		random = rand.Reader
	}
	return &Host{
		project:      opts.Project,
		requirements: opts.Requirements,
		random:       random,
		markers:      make(map[string]string),
		tokens:       make(map[string]string),
		byPlugin:     make(map[string]string),
	}, nil
}

// Project returns the underlying handle (export/import and audits only).
func (h *Host) Project() ProjectHandle { return h.project }

// ID is the project id.
func (h *Host) ID() string { return h.project.ID() }

// Kind is the project backend.
func (h *Host) Kind() RootKind { return h.project.Kind() }

// Allocate creates/returns one plugin's root and enforces its required
// capabilities. It is idempotent and is called on install, enable and boot.
func (h *Host) Allocate(ctx context.Context, pluginID string) (ScopedRoot, error) {
	root, err := h.project.PluginDataRoot(ctx, pluginID)
	if err != nil {
		return nil, err
	}
	if h.requirements != nil {
		if err := Require(root, h.requirements(pluginID)); err != nil {
			return nil, err
		}
	}
	return root, nil
}

// PluginDataRoot implements the plugin runtime's DataRootSource seam.
func (h *Host) PluginDataRoot(ctx context.Context, pluginID string) (ScopedRoot, error) {
	return h.Allocate(ctx, pluginID)
}

// Preserve repairs/keeps one root across disable/update/uninstall-default. It
// never deletes data.
func (h *Host) Preserve(ctx context.Context, pluginID string) error {
	_, err := h.Allocate(ctx, pluginID)
	return err
}

// Purge is the explicit deletion: only an operator purge reaches it.
func (h *Host) Purge(ctx context.Context, pluginID string) error {
	purger, ok := h.project.(Purger)
	if !ok {
		return fmt.Errorf("%w: project backend cannot purge", ErrCapability)
	}
	if err := purger.PurgePlugin(ctx, pluginID); err != nil {
		return err
	}
	h.mu.Lock()
	if marker, ok := h.byPlugin[pluginID]; ok {
		delete(h.markers, marker)
		delete(h.byPlugin, pluginID)
	}
	delete(h.tokens, pluginID)
	h.mu.Unlock()
	return nil
}

func (h *Host) Export(ctx context.Context, w io.Writer, opts ExportOptions) error {
	return h.project.Export(ctx, w, opts)
}

func (h *Host) Import(ctx context.Context, r io.Reader) error {
	importer, ok := h.project.(Importer)
	if !ok {
		return fmt.Errorf("%w: project backend cannot import", ErrCapability)
	}
	return importer.Import(ctx, r)
}

func (h *Host) Plugins(ctx context.Context) ([]string, error) {
	lister, ok := h.project.(PluginLister)
	if !ok {
		return nil, fmt.Errorf("%w: project backend cannot list plugins", ErrCapability)
	}
	return lister.Plugins(ctx)
}

// SetSidecarEndpoint records the loopback guard URL and its bearer secret. It
// is called once at boot, before any sidecar loads.
func (h *Host) SetSidecarEndpoint(url, secret string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.endpoint = strings.TrimSpace(url)
	h.secret = secret
}

// Sidecar returns what a sidecar may learn about its root. A backend without a
// local path (layerfs/remote) fails closed: there is no directory to hand a
// process, and pretending otherwise would bypass the scoped contract.
func (h *Host) Sidecar(ctx context.Context, pluginID string) (SidecarDataRoot, error) {
	root, err := h.Allocate(ctx, pluginID)
	if err != nil {
		return SidecarDataRoot{}, err
	}
	locator, ok := root.(PathLocator)
	if !ok {
		return SidecarDataRoot{}, fmt.Errorf("%w: sidecar data roots require a local-path backend", ErrCapability)
	}
	marker, token, err := h.credentials(pluginID)
	if err != nil {
		return SidecarDataRoot{}, err
	}
	h.mu.Lock()
	endpoint := h.endpoint
	h.mu.Unlock()
	return SidecarDataRoot{Path: locator.LocalPath(), Marker: marker, Token: token, URL: endpoint}, nil
}

func (h *Host) credentials(pluginID string) (string, string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if marker, ok := h.byPlugin[pluginID]; ok {
		return marker, h.tokens[pluginID], nil
	}
	marker, err := newSecret(h.random)
	if err != nil {
		return "", "", fmt.Errorf("projectroot: generate data-root marker: %w", err)
	}
	token, err := newSecret(h.random)
	if err != nil {
		return "", "", fmt.Errorf("projectroot: generate data-root token: %w", err)
	}
	h.markers[marker] = pluginID
	h.byPlugin[pluginID] = marker
	h.tokens[pluginID] = token
	return marker, token, nil
}

func newSecret(random io.Reader) (string, error) {
	buffer := make([]byte, 32)
	if _, err := io.ReadFull(random, buffer); err != nil {
		return "", err
	}
	return hex.EncodeToString(buffer), nil
}

// Resolve validates one sidecar path request against the marker and token of
// its plugin root and returns the absolute path. It never accepts a plugin id
// from the caller and never logs either credential.
func (h *Host) Resolve(ctx context.Context, marker, token, rel string) (string, error) {
	h.mu.Lock()
	pluginID, ok := h.markers[marker]
	expected := ""
	if ok {
		expected = h.tokens[pluginID]
	}
	h.mu.Unlock()
	if !ok || subtle.ConstantTimeCompare([]byte(token), []byte(expected)) != 1 {
		return "", ErrUnauthorized
	}
	root, err := h.Allocate(ctx, pluginID)
	if err != nil {
		return "", err
	}
	locator, ok := root.(PathLocator)
	if !ok {
		return "", fmt.Errorf("%w: sidecar data roots require a local-path backend", ErrCapability)
	}
	return locator.ResolvePath(ctx, rel)
}

// Handler is the loopback path guard. It requires the per-process service
// secret (when configured) and the plugin marker, validates the relative path
// through the same scoped root the in-process plugin received, and answers the
// absolute path. It never echoes the marker.
func (h *Host) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			writeGuardError(w, http.StatusMethodNotAllowed, "post only")
			return
		}
		h.mu.Lock()
		secret := h.secret
		h.mu.Unlock()
		if secret != "" {
			header := strings.TrimSpace(r.Header.Get("Authorization"))
			const prefix = "bearer "
			if len(header) < len(prefix) ||
				subtle.ConstantTimeCompare([]byte(strings.TrimSpace(header[len(prefix):])), []byte(secret)) != 1 {
				writeGuardError(w, http.StatusUnauthorized, "unauthorized")
				return
			}
		}
		var request struct {
			Marker string `json:"marker"`
			Token  string `json:"token"`
			Path   string `json:"path"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&request); err != nil {
			writeGuardError(w, http.StatusBadRequest, "malformed request")
			return
		}
		resolved, err := h.Resolve(r.Context(), request.Marker, request.Token, request.Path)
		if err != nil {
			status := http.StatusForbidden
			if errors.Is(err, ErrInvalidPath) || errors.Is(err, ErrCrossPlugin) {
				status = http.StatusBadRequest
			}
			writeGuardError(w, status, "path refused")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"path": resolved})
	})
}

func writeGuardError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}
