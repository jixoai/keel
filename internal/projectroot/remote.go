package projectroot

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// RemoteMount is the narrow capability a remote project root needs. The HTTP
// adapter below is one implementation; a test or another transport may provide
// its own. Every path is already normalized by the shared scopedRoot (and the
// server re-validates), so a mount never parses caller input into a
// filesystem path.
type RemoteMount interface {
	Capabilities(ctx context.Context) (Capabilities, error)
	ListPlugins(ctx context.Context) ([]string, error)
	Read(ctx context.Context, pluginID, rel string) ([]byte, error)
	Write(ctx context.Context, pluginID, rel string, data []byte, mode os.FileMode, replace bool) error
	List(ctx context.Context, pluginID, rel string) ([]Entry, error)
	Stat(ctx context.Context, pluginID, rel string) (Entry, error)
	Remove(ctx context.Context, pluginID, rel string) error
	Usage(ctx context.Context, pluginID string) (used, limit, entries int64, err error)
}

// RemoteCapabilityReporter is the optional project capability source the HTTP
// server uses when the project handle itself does not report one.
type RemoteCapabilityReporter interface {
	Capabilities() Capabilities
}

// RemoteExporter is a mount that can stream a whole project export.
type RemoteExporter interface {
	Export(ctx context.Context) (io.ReadCloser, error)
}

// RemoteImporter is a mount that can restore a whole project export.
type RemoteImporter interface {
	Import(ctx context.Context, r io.Reader) error
}

// RemotePurger is a mount that can delete one plugin root.
type RemotePurger interface {
	Purge(ctx context.Context, pluginID string) error
}

// RemoteOptions configures the HTTP adapter.
type RemoteOptions struct {
	// ProjectID is the opaque project identity returned by ID.
	ProjectID string
	// BaseURL is the remote server root (for example https://example.test).
	BaseURL string
	// Token is the bearer token; it is never written into the project tree.
	Token string
	// Client is the HTTP client (nil uses http.DefaultClient).
	Client *http.Client
	// QuotaFor overrides the quota reported to a plugin per id.
	QuotaFor func(pluginID string) Quota
}

// RemoteProject is a capability-backed ProjectHandle.
type RemoteProject struct {
	id       string
	mount    RemoteMount
	caps     Capabilities
	quotaFor func(string) Quota
}

var _ ProjectHandle = (*RemoteProject)(nil)

// NewRemote probes the mount's capabilities and builds the project handle. A
// mount that cannot provide atomic replace/quota is *not* rejected here: the
// capabilities are reported honestly and only a plugin that requires the
// missing capability fails (Host/Require).
func NewRemote(opts RemoteOptions) (*RemoteProject, error) {
	base := strings.TrimSpace(opts.BaseURL)
	if base == "" {
		return nil, fmt.Errorf("%w: remote base URL is required", ErrInvalidPath)
	}
	mount, err := NewHTTPMount(base, opts.Token, opts.Client)
	if err != nil {
		return nil, err
	}
	return NewRemoteProject(opts.ProjectID, mount, opts.QuotaFor)
}

// NewRemoteProject builds a remote project over an arbitrary mount.
func NewRemoteProject(projectID string, mount RemoteMount, quotaFor func(string) Quota) (*RemoteProject, error) {
	if mount == nil {
		return nil, fmt.Errorf("%w: a remote mount is required", ErrInvalidPath)
	}
	caps, err := mount.Capabilities(context.Background())
	if err != nil {
		return nil, fmt.Errorf("projectroot: probe remote capabilities: %w", err)
	}
	caps.Kind = RootRemote
	if !caps.List || !caps.Remove {
		return nil, fmt.Errorf("%w: remote mount must provide list and remove", ErrCapability)
	}
	return &RemoteProject{id: projectID, mount: mount, caps: caps, quotaFor: quotaFor}, nil
}

func (p *RemoteProject) ID() string { return p.id }

func (p *RemoteProject) Kind() RootKind { return RootRemote }

func (p *RemoteProject) Capabilities() Capabilities { return p.caps }

func (p *RemoteProject) quota(pluginID string) Quota {
	if p.quotaFor != nil {
		return p.quotaFor(pluginID)
	}
	return Quota{}
}

// PluginDataRoot returns one plugin's remote root; the server creates the
// standard layout on first use.
func (p *RemoteProject) PluginDataRoot(ctx context.Context, pluginID string) (ScopedRoot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	pluginID = strings.TrimSpace(pluginID)
	if !pluginPattern.MatchString(pluginID) {
		return nil, fmt.Errorf("%w: plugin id %q is not a safe path component", ErrInvalidPath, pluginID)
	}
	// A stat of the root is the remote allocation/ensure operation: the server
	// creates the layout and the migration manifest if they are absent.
	if _, err := p.mount.Stat(ctx, pluginID, ""); err != nil {
		return nil, err
	}
	return newScopedRoot(pluginID, &remoteBackend{mount: p.mount, pluginID: pluginID, caps: p.caps}, p.quota(pluginID)), nil
}

func (p *RemoteProject) Plugins(ctx context.Context) ([]string, error) {
	return p.mount.ListPlugins(ctx)
}

func (p *RemoteProject) Export(ctx context.Context, w io.Writer, opts ExportOptions) error {
	if opts.IncludeCache {
		return fmt.Errorf("%w: cache is never exported", ErrUnsupported)
	}
	exporter, ok := p.mount.(RemoteExporter)
	if !ok {
		return fmt.Errorf("%w: remote mount cannot stream an export", ErrCapability)
	}
	body, err := exporter.Export(ctx)
	if err != nil {
		return err
	}
	defer body.Close()
	_, err = io.Copy(w, body)
	return err
}

func (p *RemoteProject) Import(ctx context.Context, r io.Reader) error {
	if !p.caps.AtomicImport {
		return fmt.Errorf("%w: remote mount cannot import atomically", ErrCapability)
	}
	importer, ok := p.mount.(RemoteImporter)
	if !ok {
		return fmt.Errorf("%w: remote mount cannot import", ErrCapability)
	}
	return importer.Import(ctx, r)
}

func (p *RemoteProject) PurgePlugin(ctx context.Context, pluginID string) error {
	purger, ok := p.mount.(RemotePurger)
	if !ok {
		return fmt.Errorf("%w: remote mount cannot purge", ErrCapability)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return purger.Purge(ctx, strings.TrimSpace(pluginID))
}

type remoteBackend struct {
	mount    RemoteMount
	pluginID string
	caps     Capabilities
}

var _ Backend = (*remoteBackend)(nil)

func (b *remoteBackend) Capabilities() Capabilities { return b.caps }

func (b *remoteBackend) Read(ctx context.Context, rel string) ([]byte, error) {
	return b.mount.Read(ctx, b.pluginID, rel)
}

func (b *remoteBackend) Write(ctx context.Context, rel string, data []byte, mode os.FileMode) error {
	return b.mount.Write(ctx, b.pluginID, rel, data, mode, false)
}

func (b *remoteBackend) Replace(ctx context.Context, rel string, data []byte, mode os.FileMode) error {
	if !b.caps.AtomicReplace {
		return fmt.Errorf("%w: remote mount cannot replace atomically", ErrCapability)
	}
	return b.mount.Write(ctx, b.pluginID, rel, data, mode, true)
}

func (b *remoteBackend) List(ctx context.Context, rel string) ([]Entry, error) {
	return b.mount.List(ctx, b.pluginID, rel)
}

func (b *remoteBackend) Stat(ctx context.Context, rel string) (Entry, error) {
	return b.mount.Stat(ctx, b.pluginID, rel)
}

func (b *remoteBackend) Remove(ctx context.Context, rel string) error {
	return b.mount.Remove(ctx, b.pluginID, rel)
}

func (b *remoteBackend) Usage(ctx context.Context) (int64, int64, error) {
	if !b.caps.Quota {
		return 0, 0, fmt.Errorf("%w: remote mount does not report quota", ErrCapability)
	}
	used, _, entries, err := b.mount.Usage(ctx, b.pluginID)
	return used, entries, err
}

// QuotaLimits reports the server-owned limit when the caller configured none.
func (b *remoteBackend) QuotaLimits(ctx context.Context) (int64, int64, error) {
	if !b.caps.Quota {
		return 0, 0, fmt.Errorf("%w: remote mount does not report quota", ErrCapability)
	}
	_, limit, _, err := b.mount.Usage(ctx, b.pluginID)
	return limit, 0, err
}

// --- HTTP mount -----------------------------------------------------------

const remoteErrorHeader = "X-Keel-Error"

// HTTPMount is the narrow HTTP implementation of RemoteMount.
type HTTPMount struct {
	base   string
	token  string
	client *http.Client
}

var _ RemoteMount = (*HTTPMount)(nil)
var _ RemoteExporter = (*HTTPMount)(nil)
var _ RemoteImporter = (*HTTPMount)(nil)
var _ RemotePurger = (*HTTPMount)(nil)

// NewHTTPMount builds the HTTP client adapter.
func NewHTTPMount(baseURL, token string, client *http.Client) (*HTTPMount, error) {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("%w: remote base URL %q", ErrInvalidPath, baseURL)
	}
	if client == nil {
		client = http.DefaultClient
	}
	return &HTTPMount{base: strings.TrimRight(parsed.String(), "/"), token: token, client: client}, nil
}

func (m *HTTPMount) Capabilities(ctx context.Context) (Capabilities, error) {
	var caps Capabilities
	if err := m.doJSON(ctx, http.MethodGet, "/v1/project-root/capabilities", nil, &caps); err != nil {
		return Capabilities{}, err
	}
	return caps, nil
}

func (m *HTTPMount) ListPlugins(ctx context.Context) ([]string, error) {
	var response struct {
		Plugins []string `json:"plugins"`
	}
	if err := m.doJSON(ctx, http.MethodGet, "/v1/project-root/plugins", nil, &response); err != nil {
		return nil, err
	}
	return response.Plugins, nil
}

func (m *HTTPMount) Read(ctx context.Context, pluginID, rel string) ([]byte, error) {
	return m.do(ctx, http.MethodGet, m.fileURL(pluginID, rel, url.Values{}), nil)
}

func (m *HTTPMount) Write(ctx context.Context, pluginID, rel string, data []byte, mode os.FileMode, replace bool) error {
	query := url.Values{}
	query.Set("mode", fmt.Sprintf("%04o", mode&0o777))
	if replace {
		query.Set("replace", "1")
	}
	_, err := m.do(ctx, http.MethodPut, m.fileURL(pluginID, rel, query), bytes.NewReader(data))
	return err
}

func (m *HTTPMount) List(ctx context.Context, pluginID, rel string) ([]Entry, error) {
	var response struct {
		Entries []Entry `json:"entries"`
	}
	target := m.base + "/v1/project-root/plugins/" + url.PathEscape(pluginID) + "/list?" + url.Values{"path": {rel}}.Encode()
	raw, err := m.do(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return nil, fmt.Errorf("projectroot: decode remote list: %w", err)
	}
	return response.Entries, nil
}

func (m *HTTPMount) Stat(ctx context.Context, pluginID, rel string) (Entry, error) {
	target := m.base + "/v1/project-root/plugins/" + url.PathEscape(pluginID) + "/stat?" + url.Values{"path": {rel}}.Encode()
	raw, err := m.do(ctx, http.MethodGet, target, nil)
	if err != nil {
		return Entry{}, err
	}
	var entry Entry
	if err := json.Unmarshal(raw, &entry); err != nil {
		return Entry{}, fmt.Errorf("projectroot: decode remote stat: %w", err)
	}
	return entry, nil
}

func (m *HTTPMount) Remove(ctx context.Context, pluginID, rel string) error {
	_, err := m.do(ctx, http.MethodDelete, m.fileURL(pluginID, rel, url.Values{}), nil)
	return err
}

func (m *HTTPMount) Usage(ctx context.Context, pluginID string) (int64, int64, int64, error) {
	target := m.base + "/v1/project-root/plugins/" + url.PathEscape(pluginID) + "/usage"
	raw, err := m.do(ctx, http.MethodGet, target, nil)
	if err != nil {
		return 0, 0, 0, err
	}
	var response struct {
		Used    int64 `json:"used"`
		Limit   int64 `json:"limit"`
		Entries int64 `json:"entries"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return 0, 0, 0, fmt.Errorf("projectroot: decode remote usage: %w", err)
	}
	return response.Used, response.Limit, response.Entries, nil
}

func (m *HTTPMount) Export(ctx context.Context) (io.ReadCloser, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, m.base+"/v1/project-root/export", nil)
	if err != nil {
		return nil, err
	}
	m.authorize(request)
	response, err := m.client.Do(request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		defer response.Body.Close()
		return nil, remoteError(response)
	}
	return response.Body, nil
}

func (m *HTTPMount) Import(ctx context.Context, r io.Reader) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, m.base+"/v1/project-root/import", r)
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/x-tar")
	m.authorize(request)
	response, err := m.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusNoContent {
		return remoteError(response)
	}
	return nil
}

func (m *HTTPMount) Purge(ctx context.Context, pluginID string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodDelete, m.base+"/v1/project-root/plugins/"+url.PathEscape(pluginID), nil)
	if err != nil {
		return err
	}
	m.authorize(request)
	response, err := m.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusNoContent {
		return remoteError(response)
	}
	return nil
}

func (m *HTTPMount) fileURL(pluginID, rel string, query url.Values) string {
	target := m.base + "/v1/project-root/plugins/" + url.PathEscape(pluginID) + "/file"
	if rel != "" {
		query.Set("path", rel)
	}
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	return target
}

func (m *HTTPMount) doJSON(ctx context.Context, method, target string, body io.Reader, out any) error {
	raw, err := m.do(ctx, method, m.base+target, body)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("projectroot: decode remote response: %w", err)
	}
	return nil
}

func (m *HTTPMount) do(ctx context.Context, method, target string, body io.Reader) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, err
	}
	m.authorize(request)
	response, err := m.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, remoteError(response)
	}
	return io.ReadAll(io.LimitReader(response.Body, MaxRemoteResponseBytes))
}

func (m *HTTPMount) authorize(request *http.Request) {
	if m.token != "" {
		request.Header.Set("Authorization", "Bearer "+m.token)
	}
}

// MaxRemoteResponseBytes bounds one non-streamed remote response. Streaming
// export is not bounded (the tar reader consumes it incrementally).
const MaxRemoteResponseBytes = 64 << 20

func remoteError(response *http.Response) error {
	reason := strings.TrimSpace(response.Header.Get(remoteErrorHeader))
	body, _ := io.ReadAll(io.LimitReader(response.Body, 512))
	switch reason {
	case "not-exist":
		return ErrNotExist
	case "quota":
		return fmt.Errorf("%w: %s", ErrQuota, strings.TrimSpace(string(body)))
	case "path":
		return fmt.Errorf("%w: %s", ErrInvalidPath, strings.TrimSpace(string(body)))
	case "cross-plugin":
		return ErrCrossPlugin
	case "symlink":
		return ErrSymlink
	case "capability":
		return fmt.Errorf("%w: %s", ErrCapability, strings.TrimSpace(string(body)))
	default:
		return fmt.Errorf("projectroot: remote status %d: %s", response.StatusCode, strings.TrimSpace(string(body)))
	}
}

// --- HTTP server ----------------------------------------------------------

// RemoteServerOptions configures the remote handler.
type RemoteServerOptions struct {
	// Token requires a bearer token when non-empty.
	Token string
	// Capabilities is used when the project handle does not report its own.
	Capabilities Capabilities
	// AtomicImport advertises/accepts atomic import when the project handle
	// does not implement AtomicImportReporter (default false: fail closed).
	AtomicImport bool
	// MaxBody bounds one upload (0 uses 256 MiB).
	MaxBody int64
}

type remoteServer struct {
	project ProjectHandle
	opts    RemoteServerOptions
	caps    Capabilities
}

// NewRemoteHandler serves a ProjectHandle over the remote wire contract. It is
// the server half of HTTPMount; tests run it on httptest and production can
// mount it behind its own authentication.
func NewRemoteHandler(project ProjectHandle, opts RemoteServerOptions) (http.Handler, error) {
	if project == nil {
		return nil, fmt.Errorf("%w: a project handle is required", ErrInvalidPath)
	}
	caps := opts.Capabilities
	if reporter, ok := project.(RemoteCapabilityReporter); ok {
		caps = reporter.Capabilities()
	}
	if caps.Kind == "" {
		caps.Kind = project.Kind()
	}
	if reporter, ok := project.(AtomicImportReporter); ok {
		caps.AtomicImport = reporter.AtomicImport()
	} else {
		caps.AtomicImport = opts.AtomicImport
	}
	if opts.MaxBody <= 0 {
		opts.MaxBody = 256 << 20
	}
	server := &remoteServer{project: project, opts: opts, caps: caps}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/project-root/capabilities", server.withAuth(server.capabilities))
	mux.HandleFunc("GET /v1/project-root/plugins", server.withAuth(server.plugins))
	mux.HandleFunc("GET /v1/project-root/export", server.withAuth(server.export))
	mux.HandleFunc("POST /v1/project-root/import", server.withAuth(server.importTar))
	mux.HandleFunc("GET /v1/project-root/plugins/{id}/file", server.withAuth(server.read))
	mux.HandleFunc("PUT /v1/project-root/plugins/{id}/file", server.withAuth(server.write))
	mux.HandleFunc("DELETE /v1/project-root/plugins/{id}/file", server.withAuth(server.remove))
	mux.HandleFunc("GET /v1/project-root/plugins/{id}/list", server.withAuth(server.list))
	mux.HandleFunc("GET /v1/project-root/plugins/{id}/stat", server.withAuth(server.stat))
	mux.HandleFunc("GET /v1/project-root/plugins/{id}/usage", server.withAuth(server.usage))
	mux.HandleFunc("DELETE /v1/project-root/plugins/{id}", server.withAuth(server.purge))
	return mux, nil
}

func (s *remoteServer) withAuth(handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.opts.Token != "" {
			header := strings.TrimSpace(r.Header.Get("Authorization"))
			const prefix = "bearer "
			if len(header) < len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) ||
				subtle.ConstantTimeCompare([]byte(strings.TrimSpace(header[len(prefix):])), []byte(s.opts.Token)) != 1 {
				remoteWriteError(w, http.StatusUnauthorized, "unauthorized")
				return
			}
		}
		handler(w, r)
	}
}

func (s *remoteServer) capabilities(w http.ResponseWriter, _ *http.Request) {
	remoteWriteJSON(w, s.caps)
}

func (s *remoteServer) plugins(w http.ResponseWriter, r *http.Request) {
	lister, ok := s.project.(PluginLister)
	if !ok {
		remoteWriteError(w, http.StatusNotImplemented, "capability")
		return
	}
	plugins, err := lister.Plugins(r.Context())
	if err != nil {
		remoteWriteFailure(w, err)
		return
	}
	remoteWriteJSON(w, map[string]any{"plugins": plugins})
}

func (s *remoteServer) export(w http.ResponseWriter, r *http.Request) {
	// Materialize the export before writing a status/header: a mid-stream
	// failure would otherwise be appended to a 200 tar body and look like a
	// truncated but successful download.
	tmp, err := os.CreateTemp("", "keel-project-export-*.tar")
	if err != nil {
		remoteWriteFailure(w, err)
		return
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := s.project.Export(r.Context(), tmp, ExportOptions{}); err != nil {
		_ = tmp.Close()
		remoteWriteFailure(w, err)
		return
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		_ = tmp.Close()
		remoteWriteFailure(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/x-tar")
	if _, err := io.Copy(w, tmp); err != nil {
		_ = tmp.Close()
		return
	}
	_ = tmp.Close()
}

func (s *remoteServer) importTar(w http.ResponseWriter, r *http.Request) {
	importer, ok := s.project.(Importer)
	if !ok || !s.caps.AtomicImport {
		remoteWriteError(w, http.StatusNotImplemented, "capability")
		return
	}
	body := http.MaxBytesReader(w, r.Body, s.opts.MaxBody)
	defer body.Close()
	if err := importer.Import(r.Context(), body); err != nil {
		remoteWriteFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *remoteServer) root(w http.ResponseWriter, r *http.Request) (ScopedRoot, bool) {
	pluginID := r.PathValue("id")
	root, err := s.project.PluginDataRoot(r.Context(), pluginID)
	if err != nil {
		remoteWriteFailure(w, err)
		return nil, false
	}
	return root, true
}

func (s *remoteServer) read(w http.ResponseWriter, r *http.Request) {
	root, ok := s.root(w, r)
	if !ok {
		return
	}
	data, err := root.Read(r.Context(), r.URL.Query().Get("path"))
	if err != nil {
		remoteWriteFailure(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	_, _ = w.Write(data)
}

func (s *remoteServer) write(w http.ResponseWriter, r *http.Request) {
	root, ok := s.root(w, r)
	if !ok {
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, s.opts.MaxBody))
	if err != nil {
		remoteWriteFailure(w, err)
		return
	}
	mode := os.FileMode(0o600)
	if raw := r.URL.Query().Get("mode"); raw != "" {
		parsed, err := strconv.ParseUint(raw, 8, 32)
		if err != nil {
			remoteWriteError(w, http.StatusBadRequest, "path")
			return
		}
		mode = os.FileMode(parsed) & 0o777
	}
	replace := r.URL.Query().Get("replace") == "1"
	if replace {
		err = root.Replace(r.Context(), r.URL.Query().Get("path"), data, mode)
	} else {
		err = root.Write(r.Context(), r.URL.Query().Get("path"), data, mode)
	}
	if err != nil {
		remoteWriteFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *remoteServer) remove(w http.ResponseWriter, r *http.Request) {
	root, ok := s.root(w, r)
	if !ok {
		return
	}
	if err := root.Remove(r.Context(), r.URL.Query().Get("path")); err != nil {
		remoteWriteFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *remoteServer) list(w http.ResponseWriter, r *http.Request) {
	root, ok := s.root(w, r)
	if !ok {
		return
	}
	entries, err := root.List(r.Context(), r.URL.Query().Get("path"))
	if err != nil {
		remoteWriteFailure(w, err)
		return
	}
	remoteWriteJSON(w, map[string]any{"entries": entries})
}

func (s *remoteServer) stat(w http.ResponseWriter, r *http.Request) {
	root, ok := s.root(w, r)
	if !ok {
		return
	}
	entry, err := root.Stat(r.Context(), r.URL.Query().Get("path"))
	if err != nil {
		remoteWriteFailure(w, err)
		return
	}
	remoteWriteJSON(w, entry)
}

func (s *remoteServer) usage(w http.ResponseWriter, r *http.Request) {
	root, ok := s.root(w, r)
	if !ok {
		return
	}
	used, limit, err := root.Quota(r.Context())
	if err != nil {
		remoteWriteFailure(w, err)
		return
	}
	entries := int64(0)
	if detail, ok := root.(QuotaDetail); ok {
		_, _, entries, _ = detail.QuotaDetail(r.Context())
	}
	remoteWriteJSON(w, map[string]any{"used": used, "limit": limit, "entries": entries})
}

func (s *remoteServer) purge(w http.ResponseWriter, r *http.Request) {
	purger, ok := s.project.(Purger)
	if !ok {
		remoteWriteError(w, http.StatusNotImplemented, "capability")
		return
	}
	if err := purger.PurgePlugin(r.Context(), r.PathValue("id")); err != nil {
		remoteWriteFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func remoteWriteJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func remoteWriteError(w http.ResponseWriter, status int, reason string) {
	w.Header().Set(remoteErrorHeader, reason)
	http.Error(w, reason, status)
}

func remoteWriteFailure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNotExist):
		remoteWriteError(w, http.StatusNotFound, "not-exist")
	case errors.Is(err, ErrQuota):
		remoteWriteError(w, http.StatusConflict, "quota")
	case errors.Is(err, ErrCrossPlugin):
		remoteWriteError(w, http.StatusBadRequest, "cross-plugin")
	case errors.Is(err, ErrInvalidPath):
		remoteWriteError(w, http.StatusBadRequest, "path")
	case errors.Is(err, ErrSymlink):
		remoteWriteError(w, http.StatusBadRequest, "symlink")
	case errors.Is(err, ErrCapability), errors.Is(err, ErrUnsupported):
		remoteWriteError(w, http.StatusNotImplemented, "capability")
	default:
		remoteWriteError(w, http.StatusInternalServerError, "")
	}
}
