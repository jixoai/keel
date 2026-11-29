package plugincontext

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// Host-injected sidecar environment. A sidecar that wants to use the
// verification callback declares these *names* in its manifest `entry.env`; the
// host supplies the values (URL and per-process service secret). The manifest
// never chooses the URL or the secret, and the signing key is never injected.
const (
	// EnvCallbackURL is the loopback verification endpoint.
	EnvCallbackURL = "KEEL_PLUGIN_CONTEXT_URL"
	// EnvServiceSecret is the bearer secret of that endpoint. It is generated
	// per process and shared only with sidecars whose manifest declares it.
	EnvServiceSecret = "KEEL_PLUGIN_CONTEXT_SECRET"
)

// NewServiceSecret generates the per-process callback bearer secret.
func NewServiceSecret() (string, error) {
	buffer := make([]byte, 32)
	if _, err := rand.Read(buffer); err != nil {
		return "", fmt.Errorf("plugincontext: generate service secret: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buffer), nil
}

// Callback audit results.
const (
	// VerifyResultOK means the callback returned the signed principal.
	VerifyResultOK = "ok"
	// VerifyResultRefused means the callback refused the token.
	VerifyResultRefused = "refused"
)

// VerifyRequest is the callback body: one short-lived token plus the audience
// the caller claims. The audience is mandatory: a token is never exchanged for
// a principal without naming the plugin and tool it was signed for.
type VerifyRequest struct {
	Token      string `json:"token"`
	PluginID   string `json:"pluginId"`
	Tool       string `json:"tool"`
	ToolCallID string `json:"toolCallId,omitempty"`
}

// maxCallbackClaimBytes bounds the correlation ids a callback may put into an
// audit row. Real plugin/tool/call ids are far shorter; this only prevents a
// 64 KiB body from becoming a 64 KiB audit field.
const maxCallbackClaimBytes = 256

// Validate checks the callback request's shape.
func (r VerifyRequest) Validate() error {
	if strings.TrimSpace(r.Token) == "" {
		return fail(CodeMalformed, ErrMalformed, "the callback token is required")
	}
	if strings.TrimSpace(r.PluginID) == "" || strings.TrimSpace(r.Tool) == "" {
		return fail(CodeAudienceMismatch, ErrAudience, "the callback requires pluginId and tool")
	}
	for name, value := range map[string]string{
		"pluginId": r.PluginID, "tool": r.Tool, "toolCallId": r.ToolCallID,
	} {
		if len(value) > maxCallbackClaimBytes {
			return fail(CodeMalformed, ErrMalformed, "the callback %s exceeds %d bytes", name, maxCallbackClaimBytes)
		}
	}
	return nil
}

// VerifyResponse is the callback success body. It carries the principal the
// host signed and the envelope's audience; it never carries the token or the
// signature.
type VerifyResponse struct {
	Principal  Principal `json:"principal"`
	PluginID   string    `json:"pluginId"`
	Tool       string    `json:"tool"`
	ToolCallID string    `json:"toolCallId"`
	// ExpiresAt is the envelope expiry (Unix milliseconds).
	ExpiresAt int64 `json:"expiresAt"`
}

// VerificationAudit is one callback decision. It contains correlation ids and
// the typed reason only — never the token, envelope or signature.
type VerificationAudit struct {
	At        time.Time
	Result    string
	Reason    ErrorCode
	TokenID   string
	TenantID  string
	BotID     string
	AccountID string
	SessionID string
	// PluginID/Tool/ToolCallID are the VERIFIED audience: set only after the
	// signature and audience checks passed. A refusal leaves them empty, so an
	// unsigned or forged token can never choose the plugin an audit row is
	// attributed to.
	ToolCallID string
	PluginID   string
	Tool       string
	// Claimed* are the audience claims carried by the token (unverified). They
	// are recorded separately for correlation; never use them as authority.
	ClaimedPluginID   string
	ClaimedTool       string
	ClaimedToolCallID string
	// Requested* are the audience claims the caller asserted in the request
	// (authenticated by the service secret, but still a claim).
	RequestedPluginID   string
	RequestedTool       string
	RequestedToolCallID string
}

// VerificationOptions wires the callback seam.
type VerificationOptions struct {
	// Verifier is required. It must share the signer's nonce registry.
	Verifier *Verifier
	// ServiceSecret authenticates the sidecar on the HTTP handler. The internal
	// Verify seam does not use it. An empty secret makes the HTTP handler fail
	// closed (503).
	ServiceSecret string
	// Audit receives every decision. Nil records nothing; the handler still
	// refuses/accepts identically.
	Audit func(VerificationAudit)
	// Now is the clock (tests). Nil uses time.Now().UTC().
	Now func() time.Time
	// AllowNonLoopback disables the loopback-only request check. Production
	// deployments must keep it false and bind the listener to loopback.
	AllowNonLoopback bool
	// MaxBody bounds the HTTP request body. <= 0 uses 64 KiB.
	MaxBody int64
}

// VerificationService verifies a short-lived invocation token on behalf of a
// sidecar that does not hold the host key. Verification consumes the nonce, so
// the same token can be exchanged once. Every decision is audited.
type VerificationService struct {
	verifier         *Verifier
	serviceSecret    string
	audit            func(VerificationAudit)
	now              func() time.Time
	allowNonLoopback bool
	maxBody          int64
}

// NewVerificationService builds the callback seam.
func NewVerificationService(opts VerificationOptions) (*VerificationService, error) {
	if opts.Verifier == nil {
		return nil, errors.New("plugincontext: the verification service requires a verifier")
	}
	now := opts.Now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	maxBody := opts.MaxBody
	if maxBody <= 0 {
		maxBody = 64 << 10
	}
	return &VerificationService{
		verifier:         opts.Verifier,
		serviceSecret:    opts.ServiceSecret,
		audit:            opts.Audit,
		now:              now,
		allowNonLoopback: opts.AllowNonLoopback,
		maxBody:          maxBody,
	}, nil
}

// Verify is the internal seam: it validates the token, binds it to the
// requested plugin/tool/toolCallId, consumes the nonce and returns the signed
// principal. It is the same code path the HTTP handler uses.
func (s *VerificationService) Verify(_ context.Context, request VerifyRequest) (VerifyResponse, error) {
	if s == nil || s.verifier == nil {
		return VerifyResponse{}, fail(CodeMalformed, ErrMalformed, "the verification service is not configured")
	}
	audit := VerificationAudit{
		At:                  s.now(),
		Result:              VerifyResultRefused,
		RequestedPluginID:   boundedAuditClaim(request.PluginID),
		RequestedTool:       boundedAuditClaim(request.Tool),
		RequestedToolCallID: boundedAuditClaim(request.ToolCallID),
	}
	if err := request.Validate(); err != nil {
		s.record(audit, err)
		return VerifyResponse{}, err
	}
	envelope, err := ParseToken(request.Token)
	if err != nil {
		s.record(audit, err)
		return VerifyResponse{}, err
	}
	audit.TokenID = tokenID(request.Token)
	audit.ClaimedPluginID = boundedAuditClaim(envelope.PluginID)
	audit.ClaimedTool = boundedAuditClaim(envelope.Tool)
	audit.ClaimedToolCallID = boundedAuditClaim(envelope.ToolCallID)
	principal, err := s.verifier.VerifyAndConsume(envelope, Audience{
		PluginID:   request.PluginID,
		Tool:       request.Tool,
		ToolCallID: request.ToolCallID,
	})
	if err != nil {
		s.record(audit, err)
		return VerifyResponse{}, err
	}
	audit.Result = VerifyResultOK
	audit.PluginID = boundedAuditClaim(envelope.PluginID)
	audit.Tool = boundedAuditClaim(envelope.Tool)
	audit.ToolCallID = boundedAuditClaim(envelope.ToolCallID)
	audit.TenantID = boundedAuditClaim(principal.TenantID)
	audit.BotID = boundedAuditClaim(principal.BotID)
	audit.AccountID = boundedAuditClaim(principal.AccountID)
	audit.SessionID = boundedAuditClaim(principal.SessionID)
	s.record(audit, nil)
	return VerifyResponse{
		Principal:  principal,
		PluginID:   envelope.PluginID,
		Tool:       envelope.Tool,
		ToolCallID: envelope.ToolCallID,
		ExpiresAt:  envelope.Exp,
	}, nil
}

// Handler returns the HTTP callback a sidecar can call:
//
//	POST /v1/plugin-context/verify
//	Authorization: Bearer <service secret>
//	{"token":"...","pluginId":"...","tool":"...","toolCallId":"..."}
//
// The handler refuses non-loopback peers, requires the service secret, and
// never echoes the token. Mount it on a loopback-only listener; do not mount it
// on the product mux (that surface assumes an edge user principal).
func (s *VerificationService) Handler() http.Handler {
	return http.HandlerFunc(s.serveHTTP)
}

func (s *VerificationService) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.record(VerificationAudit{At: s.now(), Result: VerifyResultRefused},
			fail(CodeMalformed, ErrMalformed, "the callback is POST only"))
		w.Header().Set("Allow", http.MethodPost)
		writeError(w, http.StatusMethodNotAllowed, fail(CodeMalformed, ErrMalformed, "the callback is POST only"))
		return
	}
	if !s.allowNonLoopback && !isLoopbackRequest(r) {
		s.record(VerificationAudit{At: s.now(), Result: VerifyResultRefused},
			fail(CodeNotLoopback, ErrNotLoopback, "the callback peer is not loopback"))
		writeError(w, http.StatusForbidden, fail(CodeNotLoopback, ErrNotLoopback, "the callback is loopback-only"))
		return
	}
	if s.serviceSecret == "" {
		s.record(VerificationAudit{At: s.now(), Result: VerifyResultRefused},
			fail(CodeUnauthorized, ErrUnauthorized, "no service secret is configured"))
		writeError(w, http.StatusServiceUnavailable, fail(CodeUnauthorized, ErrUnauthorized, "no service secret is configured"))
		return
	}
	if !serviceSecretMatches(r, s.serviceSecret) {
		s.record(VerificationAudit{At: s.now(), Result: VerifyResultRefused},
			fail(CodeUnauthorized, ErrUnauthorized, "the service secret does not match"))
		writeError(w, http.StatusUnauthorized, fail(CodeUnauthorized, ErrUnauthorized, "not authorized"))
		return
	}
	body := http.MaxBytesReader(w, r.Body, s.maxBody)
	defer body.Close()
	decoder := json.NewDecoder(body)
	var request VerifyRequest
	if err := decoder.Decode(&request); err != nil {
		s.record(VerificationAudit{At: s.now(), Result: VerifyResultRefused},
			fail(CodeMalformed, ErrMalformed, "decode the callback body: %v", err))
		writeError(w, http.StatusBadRequest, fail(CodeMalformed, ErrMalformed, "the body is not a valid callback request"))
		return
	}
	if err := ensureEOF(decoder); err != nil {
		s.record(VerificationAudit{At: s.now(), Result: VerifyResultRefused},
			fail(CodeMalformed, ErrMalformed, "the callback body has trailing data"))
		writeError(w, http.StatusBadRequest, fail(CodeMalformed, ErrMalformed, "the body has trailing data"))
		return
	}
	response, err := s.Verify(r.Context(), request)
	if err != nil {
		writeError(w, callbackStatus(err), err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(response)
}

// record appends the audit row. It never receives a token or envelope.
func (s *VerificationService) record(audit VerificationAudit, err error) {
	if s == nil || s.audit == nil {
		return
	}
	if err != nil {
		audit.Result = VerifyResultRefused
		audit.Reason = CodeOf(err)
		if audit.Reason == "" {
			audit.Reason = CodeMalformed
		}
	}
	s.audit(audit)
}

func serviceSecretMatches(r *http.Request, secret string) bool {
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	const prefix = "bearer "
	if len(header) < len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return false
	}
	provided := strings.TrimSpace(header[len(prefix):])
	return subtle.ConstantTimeCompare([]byte(provided), []byte(secret)) == 1
}

func isLoopbackRequest(r *http.Request) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil {
		host = strings.TrimSpace(r.RemoteAddr)
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

func ensureEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); err == nil {
		return errors.New("trailing JSON value")
	} else if !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

func tokenID(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:8])
}

// boundedAuditClaim keeps an unverified or overlong correlation id from
// becoming an unbounded audit field. The suffix makes the truncation visible.
func boundedAuditClaim(value string) string {
	if len(value) <= maxCallbackClaimBytes {
		return value
	}
	return strings.ToValidUTF8(value[:maxCallbackClaimBytes], "") + "…"
}

// callbackStatus maps a typed verification error to an HTTP status.
func callbackStatus(err error) int {
	switch CodeOf(err) {
	case CodeMalformed:
		return http.StatusBadRequest
	case CodeSignatureMismatch, CodeExpired, CodeNotYetValid, CodeUnauthorized:
		return http.StatusUnauthorized
	case CodeReplay:
		return http.StatusConflict
	case CodeAudienceMismatch, CodeUnknownPermission, CodeTTLExceeded:
		return http.StatusForbidden
	default:
		return http.StatusBadRequest
	}
}

// writeError writes a typed error body. The detail is the typed code and a
// fixed message: an internal error string could echo provider input.
func writeError(w http.ResponseWriter, status int, err error) {
	code := string(CodeOf(err))
	if code == "" {
		code = string(CodeMalformed)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]string{"code": code, "message": fmt.Sprintf("plugin context verification refused (%s)", code)},
	})
}
