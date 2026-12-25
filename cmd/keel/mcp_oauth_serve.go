package main

// MCP OAuth sign-in endpoints for `keel serve`.
//
// The HTTP surface (POST /v1/mcp/servers/{name}/signin, GET|POST
// /v1/mcp/callback) is shared with cmd/runtime; this file is the serve graph's
// binding. It is enabled only when the deployment explicitly configures all
// three facts a browser sign-in needs: KEEL_SECRET_KEY (the encryption key),
// an https callback URL, and KEEL_ADMIN_KEY (the operator secret that starts a
// sign-in). Otherwise the routes answer the existing 503
// "MCP OAuth is not configured", which is the truthful capability state.
//
// Credentials and pending steps are tenant-scoped and persist through the same
// store API on PostgreSQL and SQLite (tenant schema v13). On SQLite the refresh
// lock is in-process (single-process profile), so this wiring does not claim
// cross-process exclusivity; it never fakes a capability the backend lacks.

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strings"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/httpapi"
	"github.com/jixoai/keel/internal/mcp"
	"github.com/jixoai/keel/internal/mcp/oauth"
	"github.com/jixoai/keel/internal/store"
)

// isLoopbackHostname reports whether host is an explicit loopback name. It is
// the same check cmd/runtime applies to its OAuth callback URL.
func isLoopbackHostname(host string) bool {
	switch strings.Trim(host, "[]") {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
}

// serveMCPOAuth builds the MCP OAuth endpoint configuration, or nil when the
// deployment has not configured it. boxes that cannot be served are logged and
// leave the routes at their 503, never a half-wired sign-in.
func serveMCPOAuth(st *store.Store, tenantID uuid.UUID, entries []mcp.ServerEntry, box *store.SecretBox, reconnect func(context.Context, string) error, log *slog.Logger) *httpapi.MCPOAuth {
	if st == nil || box == nil || tenantID == uuid.Nil || len(entries) == 0 {
		return nil
	}
	callbackURL := strings.TrimSpace(os.Getenv("KEEL_MCP_OAUTH_CALLBACK_URL"))
	adminKey := strings.TrimSpace(os.Getenv("KEEL_ADMIN_KEY"))
	if callbackURL == "" || adminKey == "" {
		return nil
	}
	allowLoopback := os.Getenv("KEEL_MCP_OAUTH_ALLOW_LOOPBACK") == "1"
	parsed, err := url.Parse(callbackURL)
	if err != nil || parsed.Host == "" ||
		!(parsed.Scheme == "https" || (parsed.Scheme == "http" && allowLoopback && isLoopbackHostname(parsed.Hostname()))) {
		log.Error("mcp oauth endpoints disabled", "reason", "KEEL_MCP_OAUTH_CALLBACK_URL must be an https URL (http only for an explicit loopback helper)")
		return nil
	}
	metadataBase := strings.TrimSpace(os.Getenv("KEEL_MCP_OAUTH_METADATA_BASE_URL"))
	redirectURLs := []string{callbackURL}
	documents := oauth.DocumentsFromSettings(oauth.Settings{
		CallbackURL:          callbackURL,
		MetadataBaseURL:      metadataBase,
		MetadataRedirectURLs: redirectURLs,
	})
	allowedHosts := make([]string, 0, 2)
	for _, host := range strings.Split(os.Getenv("KEEL_MCP_OAUTH_ALLOWED_HOSTS"), ",") {
		if trimmed := strings.TrimSpace(host); trimmed != "" {
			allowedHosts = append(allowedHosts, trimmed)
		}
	}
	byName := make(map[string]mcp.ServerEntry, len(entries))
	for _, entry := range entries {
		byName[entry.Name] = entry
	}
	httpClient := oauth.NewHTTPClient(oauth.HTTPClientOptions{AllowLoopback: allowLoopback})
	return &httpapi.MCPOAuth{
		Servers: func(requestTenant uuid.UUID, name string) (httpapi.MCPOAuthServer, error) {
			if requestTenant != tenantID {
				return httpapi.MCPOAuthServer{}, fmt.Errorf("unknown MCP server %q for tenant %s", name, requestTenant)
			}
			entry, ok := byName[name]
			if !ok {
				return httpapi.MCPOAuthServer{}, fmt.Errorf("unknown MCP server %q", name)
			}
			serverURL := mcp.ServerField(entry.Config, "url")
			if serverURL == "" || entry.Config["oauth"] == nil {
				return httpapi.MCPOAuthServer{}, fmt.Errorf("MCP server %q has no OAuth configuration", name)
			}
			return httpapi.MCPOAuthServer{
				URL:      serverURL,
				Settings: mcp.OAuthSettingsFromConfig(entry.Config, metadataBase, redirectURLs),
			}, nil
		},
		NewStore: func(requestTenant uuid.UUID, name string) *oauth.PostgresStore {
			return oauth.NewPostgresStore(st, box, requestTenant, name)
		},
		HTTPClient:              httpClient,
		CallbackURL:             callbackURL,
		ClientMetadataDocuments: documents,
		ClientName:              "keel",
		AllowLoopbackRedirect:   allowLoopback,
		AllowedHosts:            allowedHosts,
		AdminKey:                adminKey,
		Reconnect: func(ctx context.Context, tenant uuid.UUID, name string) error {
			if tenant != tenantID {
				return fmt.Errorf("no MCP manager for tenant %s", tenant)
			}
			return reconnect(ctx, name)
		},
	}
}
