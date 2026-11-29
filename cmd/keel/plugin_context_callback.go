package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/plugincontext"
	"github.com/jixoai/keel/internal/store"
)

// Plugin-context verification callback (change plugin-trusted-context).
//
// A sidecar that does not hold the envelope signing key proves a token through
// this host callback instead: POST /v1/plugin-context/verify with the bearer
// service secret. The listener is a dedicated loopback-only HTTP server, started
// before the plugin manager boots (so the URL and secret can be injected into a
// manifest-declared sidecar environment) and shut down with the product layer.
//
// Its audit sink writes to the real plugin_audit store — the same table
// GET /v1/plugins/audit reads — with the plugin id, tool, tool call id, trusted
// principal ids, result and typed reason. It never stores the token, envelope or
// signature.

const (
	pluginContextCallbackPath = "/v1/plugin-context/verify"
	// pluginContextCallbackAddr binds loopback and lets the kernel pick a free
	// port. The URL is handed to sidecars through the environment, never chosen
	// by a manifest.
	pluginContextCallbackAddr = "127.0.0.1:0"
	// PluginContextAuditAction is the plugin_audit action of a callback
	// decision. It is separate from "invoke": the callback answers "who is this
	// token", not "run this tool".
	PluginContextAuditAction = "verify"
	// PluginContextAuditPluginID is the reserved audit subject for refusals that
	// never verified a plugin (non-loopback, wrong service secret, malformed
	// body/token, replay, signature/audience failure). The store requires a
	// non-empty plugin id and the row must still be queryable.
	PluginContextAuditPluginID = "keel.plugin-context"
)

// pluginContextAuditWriter is the real store seam (*store.Store satisfies it).
type pluginContextAuditWriter interface {
	AppendPluginAudit(ctx context.Context, entry store.PluginAuditEntry) (store.PluginAuditEntry, error)
}

// pluginContextCallback is the lifecycle handle of the loopback listener.
type pluginContextCallback struct {
	server   *http.Server
	listener net.Listener
	url      string
	secret   string
}

// URL is the loopback endpoint injected as KEEL_PLUGIN_CONTEXT_URL.
func (c *pluginContextCallback) URL() string {
	if c == nil {
		return ""
	}
	return c.url
}

// Secret is the bearer secret injected as KEEL_PLUGIN_CONTEXT_SECRET.
func (c *pluginContextCallback) Secret() string {
	if c == nil {
		return ""
	}
	return c.secret
}

// Close stops the callback listener. It runs last in the product layer's
// reverse shutdown order, after the supervised sidecar processes are gone.
func (c *pluginContextCallback) Close(ctx context.Context) {
	if c == nil {
		return
	}
	if c.server != nil {
		if err := c.server.Shutdown(ctx); err != nil {
			slog.Default().Warn("plugin-context callback shutdown", "err", err)
		}
	}
	if c.listener != nil {
		_ = c.listener.Close()
	}
}

// startPluginContextCallback binds the loopback listener and starts serving.
// The verifier shares the signer's nonce registry, so a token the callback
// successfully verified once can never be verified again.
func startPluginContextCallback(signer *plugincontext.Signer, envelopeSecret []byte, registry *plugincontext.KeyRegistry, tenantID uuid.UUID, writer pluginContextAuditWriter, log *slog.Logger) (*pluginContextCallback, error) {
	if signer == nil || registry == nil {
		return nil, errors.New("plugin-context callback: the signer and permission registry are required")
	}
	if writer == nil {
		return nil, errors.New("plugin-context callback: the plugin audit store is required")
	}
	serviceSecret, err := plugincontext.NewServiceSecret()
	if err != nil {
		return nil, err
	}
	verifier, err := plugincontext.NewVerifier(plugincontext.VerifierOptions{
		Secret:   envelopeSecret,
		Registry: registry,
		Replay:   signer.Replay(),
	})
	if err != nil {
		return nil, fmt.Errorf("plugin-context callback verifier: %w", err)
	}
	service, err := plugincontext.NewVerificationService(plugincontext.VerificationOptions{
		Verifier:      verifier,
		ServiceSecret: serviceSecret,
		Audit:         pluginContextAuditSink(writer, tenantID, log),
	})
	if err != nil {
		return nil, fmt.Errorf("plugin-context callback service: %w", err)
	}
	mux := http.NewServeMux()
	// Register the path without a method so the service's handler can audit a
	// non-POST probe before returning 405. A method-scoped registration would be
	// answered by ServeMux itself and leave no audit row.
	mux.Handle(pluginContextCallbackPath, service.Handler())
	server := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    8 << 10,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	listener, err := net.Listen("tcp", pluginContextCallbackAddr)
	if err != nil {
		return nil, fmt.Errorf("plugin-context callback listen %s: %w", pluginContextCallbackAddr, err)
	}
	callback := &pluginContextCallback{
		server:   server,
		listener: listener,
		url:      "http://" + listener.Addr().String() + pluginContextCallbackPath,
		secret:   serviceSecret,
	}
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("plugin-context callback serve", "err", err)
		}
	}()
	log.Info("plugin-context callback listening", "url", callback.url)
	return callback, nil
}

// pluginContextAuditSink writes one verify decision to plugin_audit. It runs on
// the callback handler goroutine; a store failure is logged (the decision is
// already made) and never echoes token material.
func pluginContextAuditSink(writer pluginContextAuditWriter, tenantID uuid.UUID, log *slog.Logger) func(plugincontext.VerificationAudit) {
	return func(audit plugincontext.VerificationAudit) {
		at := audit.At
		if at.IsZero() {
			at = time.Now().UTC()
		}
		result := store.PluginResultOK
		if audit.Result != plugincontext.VerifyResultOK {
			result = store.PluginResultRefused
		}
		// Only a verified token attributes the row to a real plugin. Anything
		// before that point is the reserved host subject; the caller/token
		// claims are recorded separately below.
		pluginID := audit.PluginID
		if pluginID == "" {
			pluginID = PluginContextAuditPluginID
		}
		detail := map[string]any{
			"tokenId":             audit.TokenID,
			"pluginId":            audit.PluginID,
			"tool":                audit.Tool,
			"toolCallId":          audit.ToolCallID,
			"claimedPluginId":     audit.ClaimedPluginID,
			"claimedTool":         audit.ClaimedTool,
			"claimedToolCallId":   audit.ClaimedToolCallID,
			"requestedPluginId":   audit.RequestedPluginID,
			"requestedTool":       audit.RequestedTool,
			"requestedToolCallId": audit.RequestedToolCallID,
			"tenantId":            audit.TenantID,
			"botId":               audit.BotID,
			"accountId":           audit.AccountID,
			"sessionId":           audit.SessionID,
		}
		if audit.Reason != "" {
			detail["reason"] = string(audit.Reason)
		}
		raw, err := json.Marshal(detail)
		if err != nil {
			raw = json.RawMessage(`{}`)
		}
		entry := store.PluginAuditEntry{
			TS:       at,
			TenantID: tenantID,
			Actor:    "plugin-context",
			PluginID: pluginID,
			Action:   PluginContextAuditAction,
			Result:   result,
			Detail:   raw,
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := writer.AppendPluginAudit(ctx, entry); err != nil {
			log.Error("plugin-context callback audit write failed", "plugin", pluginID,
				"tool", audit.Tool, "toolCallId", audit.ToolCallID, "err", err)
		}
	}
}
