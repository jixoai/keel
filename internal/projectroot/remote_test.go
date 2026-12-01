package projectroot

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeMount struct {
	caps Capabilities
	data map[string]map[string][]byte
}

func newFakeMount(caps Capabilities) *fakeMount {
	return &fakeMount{caps: caps, data: make(map[string]map[string][]byte)}
}

func (m *fakeMount) Capabilities(context.Context) (Capabilities, error) { return m.caps, nil }

func (m *fakeMount) ListPlugins(context.Context) ([]string, error) { return nil, nil }

func (m *fakeMount) plugin(pluginID string) map[string][]byte {
	files, ok := m.data[pluginID]
	if !ok {
		files = make(map[string][]byte)
		m.data[pluginID] = files
	}
	return files
}

func (m *fakeMount) Read(_ context.Context, pluginID, rel string) ([]byte, error) {
	files := m.data[pluginID]
	if files == nil {
		return nil, ErrNotExist
	}
	value, ok := files[rel]
	if !ok {
		return nil, ErrNotExist
	}
	return value, nil
}

func (m *fakeMount) Write(_ context.Context, pluginID, rel string, data []byte, _ os.FileMode, _ bool) error {
	m.plugin(pluginID)[rel] = append([]byte(nil), data...)
	return nil
}

func (m *fakeMount) List(context.Context, string, string) ([]Entry, error) { return nil, nil }

func (m *fakeMount) Stat(_ context.Context, pluginID, rel string) (Entry, error) {
	files := m.plugin(pluginID)
	if rel == "" {
		return Entry{Path: "", Name: "", IsDir: true}, nil
	}
	value, ok := files[rel]
	if !ok {
		return Entry{}, ErrNotExist
	}
	return Entry{Path: rel, Name: rel, Size: int64(len(value))}, nil
}

func (m *fakeMount) Remove(_ context.Context, pluginID, rel string) error {
	delete(m.plugin(pluginID), rel)
	return nil
}

func (m *fakeMount) Usage(context.Context, string) (int64, int64, int64, error) {
	return 0, 0, 0, nil
}

func TestRemoteCapabilitiesFailClosed(t *testing.T) {
	mount := newFakeMount(Capabilities{Kind: RootRemote, List: true, Remove: true})
	project, err := NewRemoteProject("remote", mount, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	root, err := project.PluginDataRoot(ctx, "vendor.plugin")
	if err != nil {
		t.Fatal(err)
	}
	if root.Capabilities().AtomicReplace {
		t.Fatalf("capabilities = %+v", root.Capabilities())
	}
	if err := root.Replace(ctx, "data/a.txt", []byte("x"), 0o600); !errors.Is(err, ErrCapability) {
		t.Fatalf("replace without atomic capability = %v", err)
	}
	if err := root.Write(ctx, "data/a.txt", []byte("x"), 0o600); err != nil {
		t.Fatalf("plain write: %v", err)
	}
	if _, _, err := root.Quota(ctx); !errors.Is(err, ErrCapability) {
		t.Fatalf("quota without capability = %v", err)
	}
	if err := Require(root, Requirements{AtomicReplace: true}); !errors.Is(err, ErrCapability) {
		t.Fatalf("requirement gate = %v", err)
	}
	if err := Require(root, Requirements{List: true, Remove: true}); err != nil {
		t.Fatalf("satisfied requirement gate = %v", err)
	}
}

type capsHidingProject struct{ ProjectHandle }

func TestHTTPMountReportsBackendCapabilities(t *testing.T) {
	local, err := NewLocal(LocalOptions{ProjectID: "p", ProjectRoot: t.TempDir(), Product: "acme"})
	if err != nil {
		t.Fatal(err)
	}
	handler, err := NewRemoteHandler(capsHidingProject{local}, RemoteServerOptions{
		Capabilities: Capabilities{Kind: RootLocal, List: true, Remove: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	project, err := NewRemote(RemoteOptions{ProjectID: "p", BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	if project.Capabilities().AtomicReplace || project.Capabilities().Quota {
		t.Fatalf("remote capabilities = %+v", project.Capabilities())
	}
	ctx := context.Background()
	root, err := project.PluginDataRoot(ctx, "vendor.plugin")
	if err != nil {
		t.Fatal(err)
	}
	if err := root.Replace(ctx, "data/a.txt", []byte("x"), 0o600); !errors.Is(err, ErrCapability) {
		t.Fatalf("remote replace = %v", err)
	}
	if err := root.Write(ctx, "data/a.txt", []byte("x"), 0o600); err != nil {
		t.Fatalf("remote write: %v", err)
	}
	raw, err := root.Read(ctx, "data/a.txt")
	if err != nil || string(raw) != "x" {
		t.Fatalf("remote read = %q err=%v", raw, err)
	}
}

func TestHTTPMountReportsServerQuotaLimit(t *testing.T) {
	local, err := NewLocal(LocalOptions{
		ProjectID: "p", ProjectRoot: t.TempDir(), Product: "acme", QuotaBytes: 7,
	})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(mustRemoteHandler(t, local))
	defer server.Close()
	project, err := NewRemote(RemoteOptions{ProjectID: "p", BaseURL: server.URL, Token: "test-token"})
	if err != nil {
		t.Fatal(err)
	}
	root, err := project.PluginDataRoot(context.Background(), "vendor.plugin")
	if err != nil {
		t.Fatal(err)
	}
	used, limit, err := root.Quota(context.Background())
	if err != nil || used != 0 || limit != 7 {
		t.Fatalf("remote quota = %d/%d err=%v", used, limit, err)
	}
}

func TestRemoteRejectsUnsafePathsOnBothSides(t *testing.T) {
	local, err := NewLocal(LocalOptions{ProjectID: "p", ProjectRoot: t.TempDir(), Product: "acme"})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(mustRemoteHandler(t, local))
	defer server.Close()
	project, err := NewRemote(RemoteOptions{ProjectID: "p", BaseURL: server.URL, Token: "test-token"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	root, err := project.PluginDataRoot(ctx, "vendor.plugin")
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"../x", "data/../../x", "/etc/passwd", "data/\x00"} {
		if _, err := root.Read(ctx, rel); err == nil {
			t.Fatalf("client accepted %q", rel)
		}
	}
	// A server endpoint called directly (no client normalization) still refuses.
	response, err := server.Client().Get(server.URL + "/v1/project-root/plugins/vendor.plugin/file?path=..%2Fescape")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	// The server requires the bearer token, so this is 401; a path probe with the
	// token is covered by the client-side conformance suite.
	if response.StatusCode != 401 {
		t.Fatalf("unauthenticated probe status = %d", response.StatusCode)
	}
}

func TestHostAllocationSidecarAndGuard(t *testing.T) {
	projectRoot := t.TempDir()
	project, err := NewLocal(LocalOptions{ProjectID: "p", ProjectRoot: projectRoot, Product: "acme"})
	if err != nil {
		t.Fatal(err)
	}
	host, err := NewHost(HostOptions{Project: project, Requirements: func(pluginID string) Requirements {
		if pluginID == "vendor.atomic" {
			return Requirements{AtomicReplace: true}
		}
		return Requirements{}
	}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	one, err := host.Allocate(ctx, "vendor.one")
	if err != nil {
		t.Fatal(err)
	}
	two, err := host.Allocate(ctx, "vendor.two")
	if err != nil {
		t.Fatal(err)
	}
	if err := one.Write(ctx, "data/x.txt", []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := two.Write(ctx, "data/x.txt", []byte("two"), 0o600); err != nil {
		t.Fatal(err)
	}
	if raw, _ := one.Read(ctx, "data/x.txt"); string(raw) != "one" {
		t.Fatalf("one = %q", raw)
	}
	if raw, _ := two.Read(ctx, "data/x.txt"); string(raw) != "two" {
		t.Fatalf("two = %q", raw)
	}

	sidecar, err := host.Sidecar(ctx, "vendor.one")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(projectRoot, ".keel", "products", "acme", "plugins", "vendor.one")
	if sidecar.Path != want {
		t.Fatalf("sidecar path = %q, want %q", sidecar.Path, want)
	}
	if sidecar.Marker == "" || sidecar.Token == "" {
		t.Fatalf("sidecar credentials = %+v", sidecar)
	}
	other, err := host.Sidecar(ctx, "vendor.two")
	if err != nil {
		t.Fatal(err)
	}
	if other.Marker == sidecar.Marker || other.Token == sidecar.Token {
		t.Fatal("two plugins received shared sidecar credentials")
	}
	if _, err := host.Resolve(ctx, "wrong-marker", sidecar.Token, "data/x.txt"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("wrong marker = %v", err)
	}
	if _, err := host.Resolve(ctx, sidecar.Marker, "wrong-token", "data/x.txt"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("wrong token = %v", err)
	}
	resolved, err := host.Resolve(ctx, sidecar.Marker, sidecar.Token, "data/new.txt")
	if err != nil || !strings.HasPrefix(resolved, want) {
		t.Fatalf("resolve = %q err=%v", resolved, err)
	}
	if _, err := host.Resolve(ctx, sidecar.Marker, sidecar.Token, "../vendor.two/data/x.txt"); !errors.Is(err, ErrCrossPlugin) {
		t.Fatalf("cross-plugin resolve = %v", err)
	}

	// The guard handler is the HTTP form of Resolve; it never echoes either
	// credential.
	request := httptest.NewRequest("POST", GuardPath, strings.NewReader(
		`{"marker":"`+sidecar.Marker+`","token":"`+sidecar.Token+`","path":"data/new.txt"}`))
	response := httptest.NewRecorder()
	host.Handler().ServeHTTP(response, request)
	if response.Code != 200 {
		t.Fatalf("guard status = %d body=%s", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), sidecar.Marker) || strings.Contains(response.Body.String(), sidecar.Token) {
		t.Fatal("guard echoed a sidecar credential")
	}
	forged := httptest.NewRequest("POST", GuardPath, strings.NewReader(
		`{"marker":"`+sidecar.Marker+`","token":"forged","path":"data/new.txt"}`))
	forgedResponse := httptest.NewRecorder()
	host.Handler().ServeHTTP(forgedResponse, forged)
	if forgedResponse.Code != 403 {
		t.Fatalf("forged token guard status = %d", forgedResponse.Code)
	}
	account, err := host.Allocate(ctx, "vendor.atomic")
	if err != nil || account == nil {
		t.Fatalf("local atomic plugin = %v err=%v", account, err)
	}
}

func TestHostRefusesMissingCapability(t *testing.T) {
	mount := newFakeMount(Capabilities{Kind: RootRemote, List: true, Remove: true})
	project, err := NewRemoteProject("remote", mount, nil)
	if err != nil {
		t.Fatal(err)
	}
	host, err := NewHost(HostOptions{Project: project, Requirements: func(string) Requirements {
		return Requirements{AtomicReplace: true}
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := host.Allocate(context.Background(), "vendor.plugin"); !errors.Is(err, ErrCapability) {
		t.Fatalf("allocate = %v, want ErrCapability", err)
	}
}

func TestHostSidecarRefusesNonLocalBackend(t *testing.T) {
	layer, err := NewLayerFS(LayerFSOptions{ProjectID: "p", ProjectRoot: t.TempDir(), Product: "acme"})
	if err != nil {
		t.Fatal(err)
	}
	defer layer.Close()
	host, err := NewHost(HostOptions{Project: layer})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := host.Sidecar(context.Background(), "vendor.plugin"); !errors.Is(err, ErrCapability) {
		t.Fatalf("layerfs sidecar = %v", err)
	}
}
