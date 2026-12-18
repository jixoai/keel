package deskcu

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Contract environment names (docs/cu-contract.md sections 2.2, 3 and 11.1).
// They are the Keel client's own CU names; none of them is a Desk engine token,
// relay key or Keel provider key.
const (
	EnvEndpoint       = "DESK_CU_ENDPOINT"
	EnvToken          = "DESK_CU_TOKEN"
	EnvTokenFile      = "DESK_CU_TOKEN_FILE"
	EnvTaskID         = "DESK_CU_TASK_ID"
	EnvRequestTimeout = "DESK_CU_REQUEST_TIMEOUT_MS"
)

// DefaultTokenFileName is the file Keel writes inside its own user-level config
// directory when DESK_CU_TOKEN_FILE is unset.
const DefaultTokenFileName = "keel-token.json"

// maxTokenDocumentBytes bounds the on-disk token document. A token file is a
// few hundred bytes; a larger file is not a token Keel wrote.
const maxTokenDocumentBytes = 64 << 10

// Token is the one-time pairing/rotation response (contract section 3.2). The
// secret is returned exactly once by Desk and is never logged, echoed in an
// error or placed in a CU command object.
type Token struct {
	ID        string   `json:"id"`
	Secret    string   `json:"secret"`
	Scopes    []string `json:"scopes,omitempty"`
	CreatedAt string   `json:"created_at,omitempty"`
	// BaseURL is the endpoint Desk reported with the token. It is kept so a
	// rotation can reach the same service even after endpoint.json is rewritten.
	BaseURL string `json:"base_url,omitempty"`
}

// String redacts the one-time secret so a stray %v/%+v log cannot print it.
func (t Token) String() string {
	return fmt.Sprintf("deskcu.Token{ID:%q Scopes:%v Secret:<redacted>}", t.ID, t.Scopes)
}

// StoredToken is the persisted form. Secret is the only credential; the other
// fields are metadata a status command may print.
type StoredToken struct {
	Secret    string
	ID        string
	Scopes    []string
	BaseURL   string
	CreatedAt string
}

// String redacts the secret so an accidental %v/%+v log cannot leak it.
func (t StoredToken) String() string {
	return fmt.Sprintf("deskcu.StoredToken{ID:%q Scopes:%v Secret:<redacted>}", t.ID, t.Scopes)
}

// tokenDocument is the on-disk JSON. The `token` key is the established shape
// the existing EnvironmentToken reader used; the extra keys are additive.
type tokenDocument struct {
	Token     string   `json:"token"`
	TokenID   string   `json:"token_id,omitempty"`
	Scopes    []string `json:"scopes,omitempty"`
	BaseURL   string   `json:"base_url,omitempty"`
	CreatedAt string   `json:"created_at,omitempty"`
}

// TokenPath resolves DESK_CU_TOKEN_FILE, then
// <configDir>/fde2e-desk/cu/keel-token.json. The path is not a secret.
func TokenPath() (string, error) {
	if value := strings.TrimSpace(os.Getenv(EnvTokenFile)); value != "" {
		return value, nil
	}
	configDir := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME"))
	if configDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		configDir = filepath.Join(home, ".config")
	}
	return filepath.Join(configDir, "fde2e-desk", "cu", DefaultTokenFileName), nil
}

// LoadStoredToken reads Keel's own paired token. A missing, unreadable or
// malformed file is ErrAuthMissing (fail closed), never an empty credential.
func LoadStoredToken() (StoredToken, error) {
	path, err := TokenPath()
	if err != nil {
		return StoredToken{}, ErrAuthMissing
	}
	file, err := os.Open(path)
	if err != nil {
		return StoredToken{}, ErrAuthMissing
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxTokenDocumentBytes+1))
	if err != nil || len(raw) > maxTokenDocumentBytes {
		return StoredToken{}, ErrAuthMissing
	}
	var document tokenDocument
	if err := json.Unmarshal(raw, &document); err != nil {
		return StoredToken{}, ErrAuthMissing
	}
	secret := strings.TrimSpace(document.Token)
	if secret == "" {
		return StoredToken{}, ErrAuthMissing
	}
	return StoredToken{
		Secret:    secret,
		ID:        strings.TrimSpace(document.TokenID),
		Scopes:    append([]string(nil), document.Scopes...),
		BaseURL:   strings.TrimSpace(document.BaseURL),
		CreatedAt: strings.TrimSpace(document.CreatedAt),
	}, nil
}

// SaveToken persists a freshly issued token atomically with user-only access.
// The directory and file are private (0700/0600 on Unix; an equivalent
// current-user-only DACL on Windows).
func SaveToken(token Token) error {
	secret := strings.TrimSpace(token.Secret)
	if secret == "" {
		return errors.New("deskcu: refusing to store an empty token")
	}
	path, err := TokenPath()
	if err != nil {
		return err
	}
	document := tokenDocument{
		Token:     secret,
		TokenID:   strings.TrimSpace(token.ID),
		Scopes:    append([]string(nil), token.Scopes...),
		BaseURL:   strings.TrimSpace(token.BaseURL),
		CreatedAt: strings.TrimSpace(token.CreatedAt),
	}
	raw, err := json.Marshal(document)
	if err != nil {
		return fmt.Errorf("deskcu: encode token document: %w", err)
	}
	return writePrivateFile(path, raw)
}

// ClearStoredToken removes Keel's paired token. A missing file is success.
func ClearStoredToken() error {
	path, err := TokenPath()
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("deskcu: remove token file: %w", err)
	}
	return nil
}

// AdapterEnvironment resolves the CU adapter environment Keel injects into the
// keel.computer-use sidecar. It never contains the token value (only the token
// file path), and it never forwards DESK_CU_TOKEN: the direct-token form is a
// test-only escape hatch an operator may opt into via KEEL_CU_ENV_ALLOW.
func AdapterEnvironment() map[string]string {
	values := map[string]string{}
	if value := strings.TrimSpace(os.Getenv(EnvEndpoint)); value != "" {
		values[EnvEndpoint] = value
	}
	if path, err := TokenPath(); err == nil && path != "" {
		values[EnvTokenFile] = path
	}
	if value := strings.TrimSpace(os.Getenv(EnvTaskID)); value != "" {
		values[EnvTaskID] = value
	}
	if value := strings.TrimSpace(os.Getenv(EnvRequestTimeout)); value != "" {
		values[EnvRequestTimeout] = value
	}
	return values
}

// writePrivateFile writes raw to path through a same-directory temporary file,
// applies user-only access, and renames it into place. A reader therefore sees
// either the previous token or the new one, never a partial document.
func writePrivateFile(path string, raw []byte) error {
	dir := filepath.Dir(path)
	if err := ensurePrivateDir(dir); err != nil {
		return err
	}
	// Refuse a symlinked target: writing through it would escape the private
	// directory Keel just secured.
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("deskcu: refusing to write a symlinked token file")
	}
	temp, err := os.CreateTemp(dir, ".keel-token-*")
	if err != nil {
		return fmt.Errorf("deskcu: create token file: %w", err)
	}
	tempPath := temp.Name()
	cleanup := func() {
		_ = temp.Close()
		_ = os.Remove(tempPath)
	}
	if _, err := temp.Write(raw); err != nil {
		cleanup()
		return fmt.Errorf("deskcu: write token file: %w", err)
	}
	if err := temp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("deskcu: sync token file: %w", err)
	}
	if err := temp.Close(); err != nil {
		_ = os.Remove(tempPath)
		return fmt.Errorf("deskcu: close token file: %w", err)
	}
	if err := securePrivatePath(tempPath, false); err != nil {
		_ = os.Remove(tempPath)
		return err
	}
	if err := os.Rename(tempPath, path); err != nil {
		_ = os.Remove(tempPath)
		return fmt.Errorf("deskcu: install token file: %w", err)
	}
	// The rename target keeps the temp file's security descriptor/mode, but
	// reapply after the move so a platform that resets it on rename still ends
	// private.
	if err := securePrivatePath(path, false); err != nil {
		// The final ACL check runs after the rename. If it fails the file is
		// already in place; remove it rather than leave a possibly
		// group/world-readable token behind. The user can re-pair.
		_ = os.Remove(path)
		return err
	}
	return nil
}

func ensurePrivateDir(path string) error {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return fmt.Errorf("deskcu: create token directory: %w", err)
	}
	return securePrivatePath(path, true)
}
