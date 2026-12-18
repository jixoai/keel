// Pairing client for the Desk local CU API (docs/cu-contract.md section 3).
//
// The user runs `desk cu pair --for keel ...` on the same machine; Desk shows a
// one-time Crockford Base32 code. Keel claims it here, stores the returned
// secret in its own user-level token file, and can later rotate or revoke it.
// Nothing in this file logs, prints or returns a token secret except the
// caller-visible Token value itself.

package deskcu

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// DefaultKeelScopes is the full scope set Desk offers Keel (contract section
// 3.3). A user may narrow it at pair time; claim can never widen it.
var DefaultKeelScopes = []string{"cu.observe", "cu.act", "cu.events", "cu.profile.read", "cu.profile.write"}

var knownScopes = map[string]bool{
	"cu.observe":       true,
	"cu.act":           true,
	"cu.events":        true,
	"cu.profile.read":  true,
	"cu.profile.write": true,
}

// ErrInvalidPairingCode is a local shape rejection. Desk deliberately folds
// expiry/used/wrong into one server-side invalid_pairing_code; Keel does not
// add detail either.
var ErrInvalidPairingCode = errors.New("deskcu: invalid pairing code")

// PairingClient talks to the unauthenticated claim endpoint and the
// current-token rotate/revoke endpoints.
type PairingClient struct {
	baseURL       string
	client        *http.Client
	clientName    string
	clientVersion string
}

// PairingOptions configures a PairingClient.
type PairingOptions struct {
	BaseURL       string
	HTTPClient    *http.Client
	ClientVersion string
}

// NewPairingClient validates the loopback base URL before any request.
func NewPairingClient(options PairingOptions) (*PairingClient, error) {
	baseURL, err := ValidateBaseURL(options.BaseURL)
	if err != nil {
		return nil, err
	}
	client := options.HTTPClient
	if client == nil {
		client = &http.Client{
			Timeout: defaultTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return errors.New("deskcu: redirects are not allowed")
			},
		}
	}
	version := strings.TrimSpace(options.ClientVersion)
	if version == "" {
		version = "unknown"
	}
	return &PairingClient{baseURL: baseURL, client: client, clientName: "keel", clientVersion: version}, nil
}

// NewPairingClientFromEnvironment discovers the endpoint like the profile
// client (DESK_CU_ENDPOINT, then endpoint.json).
func NewPairingClientFromEnvironment() (*PairingClient, error) {
	baseURL, err := DiscoverEndpoint()
	if err != nil {
		return nil, err
	}
	return NewPairingClient(PairingOptions{BaseURL: baseURL})
}

// Health reads GET /cu/v1/health (no bearer).
func (c *PairingClient) Health(ctx context.Context) error {
	_, err := c.do(ctx, http.MethodGet, "/cu/v1/health", nil, "")
	return err
}

// Identity verifies that an endpoint answers as the Desk CU service on the
// unauthenticated health surface. It is used before rotate/revoke and when an
// ambiguous 401 must be attributed: a stale port or another loopback service is
// not Desk, so Keel must not report "revoked" for it.
func (c *PairingClient) Identity(ctx context.Context) error {
	raw, err := c.do(ctx, http.MethodGet, "/cu/v1/health", nil, "")
	if err != nil {
		return err
	}
	var document struct {
		OK              bool   `json:"ok"`
		ContractVersion int    `json:"contract_version"`
		ServerVersion   string `json:"server_version"`
		Auth            string `json:"auth"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		return &APIError{Code: "desk_identity_mismatch", Message: "the endpoint did not answer with a Desk CU health document"}
	}
	if !document.OK || document.ContractVersion != ContractVersion ||
		strings.TrimSpace(document.ServerVersion) == "" || strings.TrimSpace(document.Auth) == "" {
		return &APIError{Code: "desk_identity_mismatch", Message: "the endpoint did not answer as a Desk CU service"}
	}
	return nil
}

// Claim exchanges a one-time pairing code for a token. The code is normalized
// locally; an alphabetic O/I/L is read as the Crockford digit it stands for.
func (c *PairingClient) Claim(ctx context.Context, code string, scopes []string) (Token, error) {
	normalized, err := NormalizePairingCode(code)
	if err != nil {
		return Token{}, err
	}
	normalizedScopes, err := NormalizeScopes(scopes)
	if err != nil {
		return Token{}, err
	}
	body := struct {
		Code   string `json:"code"`
		Client struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"client"`
		Scopes []string `json:"scopes"`
	}{Code: normalized, Scopes: normalizedScopes}
	body.Client.Name = c.clientName
	body.Client.Version = c.clientVersion

	raw, err := c.do(ctx, http.MethodPost, "/cu/v1/pair/claim", body, "")
	if err != nil {
		return Token{}, err
	}
	return decodeTokenResponse(raw, c.baseURL)
}

// Rotate atomically replaces the current token. The stored file is not touched
// here; the caller persists the returned token with SaveToken.
func (c *PairingClient) Rotate(ctx context.Context, secret string) (Token, error) {
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return Token{}, ErrAuthMissing
	}
	raw, err := c.do(ctx, http.MethodPost, "/cu/v1/auth/rotate", nil, secret)
	if err != nil {
		return Token{}, err
	}
	return decodeTokenResponse(raw, c.baseURL)
}

// Revoke invalidates the current token. The caller decides when to clear the
// local file (only after a successful revoke).
func (c *PairingClient) Revoke(ctx context.Context, secret string) error {
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return ErrAuthMissing
	}
	raw, err := c.do(ctx, http.MethodPost, "/cu/v1/auth/revoke", nil, secret)
	if err != nil {
		return err
	}
	var envelope struct {
		OK      bool `json:"ok"`
		Revoked bool `json:"revoked"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return &APIError{Code: "invalid_response", Message: "decode revoke response failed"}
	}
	if !envelope.OK || !envelope.Revoked {
		return &APIError{Code: "desk_error", Message: "Desk did not confirm the revoke"}
	}
	return nil
}

func decodeTokenResponse(raw []byte, fallbackBaseURL string) (Token, error) {
	var envelope struct {
		OK      bool   `json:"ok"`
		Token   Token  `json:"token"`
		BaseURL string `json:"base_url"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return Token{}, &APIError{Code: "invalid_response", Message: "decode token response failed"}
	}
	envelope.Token.Secret = strings.TrimSpace(envelope.Token.Secret)
	if !envelope.OK || envelope.Token.Secret == "" {
		// Never echo the response body: it may contain a secret on a
		// non-conforming server.
		return Token{}, &APIError{Code: "invalid_response", Message: "Desk returned no usable token"}
	}
	envelope.Token.ID = strings.TrimSpace(envelope.Token.ID)
	envelope.Token.BaseURL = strings.TrimSpace(envelope.BaseURL)
	if envelope.Token.BaseURL == "" {
		envelope.Token.BaseURL = fallbackBaseURL
	}
	return envelope.Token, nil
}

func (c *PairingClient) do(ctx context.Context, method, path string, body any, bearer string) ([]byte, error) {
	var payload []byte
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, &APIError{Code: "invalid_argument", Message: "encode request"}
		}
		payload = encoded
	}
	request, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(payload))
	if err != nil {
		return nil, &APIError{Code: "desk_unavailable", Message: "build request"}
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Desk-CU-Contract", strconv.Itoa(ContractVersion))
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		// The secret lives only in this header. No error path formats it.
		request.Header.Set("Authorization", "Bearer "+bearer)
	}
	response, err := c.client.Do(request)
	if err != nil {
		return nil, &APIError{Code: "desk_unavailable", Message: "request failed"}
	}
	defer response.Body.Close()
	raw, readErr := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if readErr != nil {
		return nil, &APIError{Code: "desk_unavailable", Status: response.StatusCode, Message: "read response failed"}
	}
	if len(raw) > maxResponseBytes {
		return nil, &APIError{Code: "response_too_large", Status: response.StatusCode, Message: "response exceeds the 8 MiB contract limit"}
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, applyRetryAfter(decodeError(response.StatusCode, raw), response.Header)
	}
	var envelope struct {
		OK bool `json:"ok"`
	}
	if err := json.Unmarshal(raw, &envelope); err == nil && !envelope.OK {
		return nil, applyRetryAfter(decodeError(response.StatusCode, raw), response.Header)
	}
	return raw, nil
}

// NormalizePairingCode accepts the displayed XXXX-XXXX form and a bare code,
// case-insensitively, mapping Crockford's letter aliases (O->0, I/L->1). It
// returns the canonical UPPER-CASE XXXX-XXXX spelling.
func NormalizePairingCode(raw string) (string, error) {
	compact := make([]rune, 0, 8)
	for _, char := range strings.ToUpper(strings.TrimSpace(raw)) {
		switch {
		case char == '-' || char == ' ':
			continue
		case char == 'O':
			char = '0'
		case char == 'I' || char == 'L':
			char = '1'
		}
		if !strings.ContainsRune("0123456789ABCDEFGHJKMNPQRSTVWXYZ", char) {
			return "", ErrInvalidPairingCode
		}
		compact = append(compact, char)
	}
	if len(compact) != 8 {
		return "", ErrInvalidPairingCode
	}
	return string(compact[:4]) + "-" + string(compact[4:]), nil
}

// NormalizeScopes deduplicates and validates a requested scope set. It does not
// widen a pairing code's grant; Desk enforces the subset rule server-side.
func NormalizeScopes(scopes []string) ([]string, error) {
	if len(scopes) == 0 {
		return append([]string(nil), DefaultKeelScopes...), nil
	}
	seen := make(map[string]bool, len(scopes))
	out := make([]string, 0, len(scopes))
	for _, raw := range scopes {
		scope := strings.TrimSpace(raw)
		if scope == "" {
			continue
		}
		if !knownScopes[scope] {
			return nil, fmt.Errorf("deskcu: unknown CU scope %q", scope)
		}
		if seen[scope] {
			continue
		}
		seen[scope] = true
		out = append(out, scope)
	}
	if len(out) == 0 {
		return nil, errors.New("deskcu: no CU scopes requested")
	}
	return out, nil
}

// ScopeString renders a scope list for a human-readable status line.
func ScopeString(scopes []string) string {
	if len(scopes) == 0 {
		return "none"
	}
	return strings.Join(scopes, ",")
}
