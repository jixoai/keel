package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/jixoai/keel/internal/browserport"
	"github.com/jixoai/keel/internal/plugincontext"
	"github.com/jixoai/keel/internal/pluginpkg"
)

// BrowserPort v1 edge wiring (change keel-browser-port, task 1.3).
//
// The wire handler authenticates with two independent factors: a per-process
// bearer secret and the host-signed `keel.invocation` envelope. Neither is a
// keel session, bot key, CSRF token or command argument. The route is mounted
// beside the board bridge and bypasses machinePrincipal for exactly one POST
// path; every other /v1 route keeps the normal session/bot-key edge.

// browserPortPath is the only route the BrowserPort sidecar may call.
const browserPortPath = browserport.WirePath

// The two names task 1.6 injects into the one BrowserPort sidecar. The same
// names gate which manifest supplies the wire audience at boot.
const (
	browserPortEnvURL    = "KEEL_BROWSER_PORT_URL"
	browserPortEnvSecret = "KEEL_BROWSER_PORT_SECRET"
)

// browserPortRoute reports whether (method, path) is the explicit edge-bypass
// route. Only POST is a wire call; other methods are not an unauthenticated
// surface and stay on the normal auth path.
func browserPortRoute(method, path string) bool {
	return method == http.MethodPost && path == browserPortPath
}

// browserPortWiring is the process-lifetime BrowserPort surface. secret is the
// per-process value generated at boot; it is handed to the handler and, by
// task 1.6, to the one sidecar whose manifest declares the two env names. It is
// never persisted or logged.
type browserPortWiring struct {
	handler http.Handler
	secret  string
}

// newBrowserPortWiring builds the v1 handler over port for the one trusted
// sidecar audience derived from its manifest. A nil verifier or port fails here
// instead of degrading to an anonymous, unsalted or foreign-audience surface.
func newBrowserPortWiring(verifier *plugincontext.Verifier, port browserport.Port, audience plugincontext.Audience) (*browserPortWiring, error) {
	if verifier == nil {
		return nil, errors.New("browser port: an envelope verifier is required")
	}
	if err := audience.Validate(); err != nil {
		return nil, fmt.Errorf("browser port: audience: %w", err)
	}
	secret, err := plugincontext.NewServiceSecret()
	if err != nil {
		return nil, err
	}
	wire, err := browserport.NewWire(browserport.WireOptions{
		Port:     port,
		Secret:   []byte(secret),
		Verifier: verifier,
		Audience: audience,
	})
	if err != nil {
		return nil, err
	}
	return &browserPortWiring{handler: wire, secret: secret}, nil
}

// newBrowserPortWiringForServe selects the adapter for one configured sidecar
// audience. Production binds the fail-closed port: no command can produce a
// fake success until a real adapter replaces it at assembly time. The
// in-process mock is an explicit development/test opt-in
// (KEEL_BROWSER_PORT_MOCK), never the production default.
func newBrowserPortWiringForServe(mock bool, verifier *plugincontext.Verifier, audience plugincontext.Audience) (*browserPortWiring, error) {
	if mock {
		return newBrowserPortWiring(verifier, browserport.NewMock(browserport.DefaultMockConfig()), audience)
	}
	return newBrowserPortWiring(verifier, browserPortUnavailable{}, audience)
}

// browserPortUnavailable is the production default until a real adapter is
// bound. Every operation fails closed with adapter_unavailable; it never reads
// page state and never fabricates a success.
type browserPortUnavailable struct{}

// Execute implements browserport.Port.
func (browserPortUnavailable) Execute(context.Context, browserport.Request) browserport.Result {
	return browserport.Result{
		Outcome: browserport.OutcomeFailed,
		Error: &browserport.Error{
			Code:    browserport.CodeAdapterUnavailable,
			Message: "no browser adapter is bound",
		},
	}
}

// Heartbeat implements browserport.Port.
func (browserPortUnavailable) Heartbeat(context.Context, browserport.Invocation, browserport.AccountRef, browserport.ProfileRef, string) (browserport.LeaseInfo, *browserport.Error) {
	return browserport.LeaseInfo{}, &browserport.Error{
		Code:    browserport.CodeAdapterUnavailable,
		Message: "no browser adapter is bound",
	}
}

// browserPortAudienceFromManifests derives the one trusted tool audience of the
// sidecar that declares both BrowserPort env names. The manifest is the signing
// authority: harnessext signs the envelope with manifest.ID and the local tool
// name, so deriving the same pair here prevents a silent 401 when they drift.
//
// No matching sidecar means the port is not configured (configured=false). More
// than one matching sidecar, or a matching sidecar without exactly one trusted
// tool, is a boot error: the route has one envelope audience, and guessing
// would turn a configuration mistake into a runtime refusal.
func browserPortAudienceFromManifests(manifests []*pluginpkg.Manifest) (plugincontext.Audience, bool, error) {
	var matches []*pluginpkg.Manifest
	for _, manifest := range manifests {
		if manifest == nil || manifest.Kind != pluginpkg.KindSidecar {
			continue
		}
		if manifestDeclaresEnv(manifest, browserPortEnvURL) && manifestDeclaresEnv(manifest, browserPortEnvSecret) {
			matches = append(matches, manifest)
		}
	}
	switch len(matches) {
	case 0:
		return plugincontext.Audience{}, false, nil
	case 1:
	default:
		ids := make([]string, 0, len(matches))
		for _, manifest := range matches {
			ids = append(ids, manifest.ID)
		}
		sort.Strings(ids)
		return plugincontext.Audience{}, false, fmt.Errorf(
			"browser port: %d sidecars declare %s and %s (%s); exactly one may",
			len(matches), browserPortEnvURL, browserPortEnvSecret, strings.Join(ids, ", "))
	}

	manifest := matches[0]
	tools := make([]string, 0, len(manifest.TrustedContext.Tools))
	seen := make(map[string]bool, len(manifest.TrustedContext.Tools))
	for _, declared := range manifest.TrustedContext.Tools {
		local := declared
		if bare, ok := strings.CutPrefix(declared, manifest.ID+"."); ok {
			local = bare
		}
		local = strings.TrimSpace(local)
		if local == "" {
			return plugincontext.Audience{}, false, fmt.Errorf(
				"browser port: sidecar %q declares an empty trusted_context tool", manifest.ID)
		}
		if !seen[local] {
			seen[local] = true
			tools = append(tools, local)
		}
	}
	if len(tools) != 1 {
		return plugincontext.Audience{}, false, fmt.Errorf(
			"browser port: sidecar %q must declare exactly one trusted_context tool (found %d)",
			manifest.ID, len(tools))
	}
	if !providesTool(manifest, tools[0]) {
		return plugincontext.Audience{}, false, fmt.Errorf(
			"browser port: sidecar %q trusted tool %q is not in provides.tools", manifest.ID, tools[0])
	}
	return plugincontext.Audience{PluginID: manifest.ID, Tool: tools[0]}, true, nil
}

func manifestDeclaresEnv(manifest *pluginpkg.Manifest, name string) bool {
	for _, declared := range manifest.Entry.Env {
		if declared == name {
			return true
		}
	}
	return false
}

func providesTool(manifest *pluginpkg.Manifest, tool string) bool {
	for _, declared := range manifest.Provides.Tools {
		if declared == tool {
			return true
		}
	}
	return false
}
