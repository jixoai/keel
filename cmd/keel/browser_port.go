package main

import (
	"net/http"

	"github.com/jixoai/keel/internal/browserport"
	"github.com/jixoai/keel/internal/plugincontext"
)

// BrowserPort v1 edge wiring (change keel-browser-port, task 1.3).
//
// The wire handler authenticates with two independent factors: a per-process
// bearer secret and the host-signed `keel.invocation` envelope. Neither is a
// keel session, bot key, CSRF token or command argument. The route is mounted
// beside the board bridge and bypasses machinePrincipal for exactly one POST
// path; every other /v1 route keeps the normal session/bot-key edge.

// browserPortPath is the only route the BrowserPort sidecar may call.
const browserPortPath = "/v1/browser-port/v1/commands"

// browserPortAudience is the plugin/tool identity the envelope must name. The
// only v1 caller is the Lens sidecar; its browser tool receives the envelope in
// tool-call _meta (archived plugin-trusted-context). A token signed for another
// plugin or tool is foreign and is refused by the shared verifier. Task 1.6
// injects KEEL_BROWSER_PORT_URL/SECRET into the sidecar that must match this
// audience; it does not create a second identity source.
var browserPortAudience = plugincontext.Audience{PluginID: "lens", Tool: "browser"}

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

// newBrowserPortWiring builds the v1 handler over port. A nil verifier or port
// fails here instead of degrading to an anonymous or unsalted surface.
func newBrowserPortWiring(verifier *plugincontext.Verifier, port browserport.Port) (*browserPortWiring, error) {
	secret, err := plugincontext.NewServiceSecret()
	if err != nil {
		return nil, err
	}
	wire, err := browserport.NewWire(browserport.WireOptions{
		Port:     port,
		Secret:   []byte(secret),
		Verifier: verifier,
		Audience: browserPortAudience,
	})
	if err != nil {
		return nil, err
	}
	return &browserPortWiring{handler: wire, secret: secret}, nil
}

// newMockBrowserPortWiring binds the in-process mock adapter. It is the only
// adapter this build ships; a real adapter replaces the Port at assembly time
// without changing the route, secret or envelope contract.
func newMockBrowserPortWiring(verifier *plugincontext.Verifier) (*browserPortWiring, error) {
	return newBrowserPortWiring(verifier, browserport.NewMock(browserport.DefaultMockConfig()))
}
