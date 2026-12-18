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

// DefaultTokenFileName is the raw bearer-secret file Keel writes inside its own
// user-level config directory when DESK_CU_TOKEN_FILE is unset. Contract
// section 11.1 defines DESK_CU_TOKEN_FILE as a file "containing the Bearer
// token": the file content is the secret itself, never a JSON wrapper.
const DefaultTokenFileName = "keel-token"

// DefaultMetadataFileName is Keel's own sidecar metadata (token id, scopes,
// base URL). It lives beside the default secret file and is never the file
// handed to the adapter.
const DefaultMetadataFileName = "keel-token.meta.json"

// maxTokenDocumentBytes bounds the raw secret / metadata files. A token is a
// few hundred bytes; a larger file is not something Keel wrote.
const maxTokenDocumentBytes = 64 << 10

// ErrRelativeTokenPath is a fail-closed configuration error. It wraps
// ErrAuthMissing so every existing auth-missing classifier still treats the
// deployment as unpaired, while a caller can explain the actual cause.
var ErrRelativeTokenPath = fmt.Errorf("%w: the token file path must be absolute", ErrAuthMissing)

// ErrTokenUnreadable distinguishes an existing but unreadable token file from
// a missing one. It also wraps ErrAuthMissing.
var ErrTokenUnreadable = fmt.Errorf("%w: the token file is unreadable", ErrAuthMissing)

// ErrTokenMalformed distinguishes a token file whose content is not a raw
// bearer secret (for example an old JSON document). It also wraps
// ErrAuthMissing.
var ErrTokenMalformed = fmt.Errorf("%w: the token file does not contain a raw bearer token", ErrAuthMissing)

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

// GoString covers %#v, which bypasses String.
func (t Token) GoString() string {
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

// GoString covers %#v, which bypasses String.
func (t StoredToken) GoString() string {
	return fmt.Sprintf("deskcu.StoredToken{ID:%q Scopes:%v Secret:<redacted>}", t.ID, t.Scopes)
}

// tokenMetadata is Keel's private sidecar document. It is deliberately separate
// from the raw bearer-secret file the adapter reads.
type tokenMetadata struct {
	TokenID    string   `json:"token_id,omitempty"`
	Scopes     []string `json:"scopes,omitempty"`
	BaseURL    string   `json:"base_url,omitempty"`
	CreatedAt  string   `json:"created_at,omitempty"`
	SecretFile string   `json:"secret_file"`
}

// TokenPath resolves DESK_CU_TOKEN_FILE, then
// <configDir>/fde2e-desk/cu/keel-token. The file contains the raw Bearer
// secret. The path itself is not a secret.
func TokenPath() (string, error) {
	if value := strings.TrimSpace(os.Getenv(EnvTokenFile)); value != "" {
		if !filepath.IsAbs(value) {
			return "", ErrRelativeTokenPath
		}
		return filepath.Clean(value), nil
	}
	configDir, err := keelConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(configDir, "fde2e-desk", "cu", DefaultTokenFileName), nil
}

// MetadataPath is Keel's own token metadata file. It is independent of
// DESK_CU_TOKEN_FILE so an external token path (for example under ProgramData)
// never acquires a JSON sibling.
func MetadataPath() (string, error) {
	configDir, err := keelConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(configDir, "fde2e-desk", "cu", DefaultMetadataFileName), nil
}

func keelConfigDir() (string, error) {
	if value := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); value != "" {
		return value, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config"), nil
}

// LoadStoredToken reads the raw bearer secret from DESK_CU_TOKEN_FILE (or
// Keel's default file) and, when present, Keel's separate metadata document.
// A missing file is ErrAuthMissing; unreadable and malformed content keep their
// own typed errors (both wrap ErrAuthMissing). The adapter's contract treats
// file content as the bearer secret, so a JSON document is refused rather than
// forwarded as a nonsense token.
func LoadStoredToken() (StoredToken, error) {
	path, err := TokenPath()
	if err != nil {
		return StoredToken{}, err
	}
	// Reading through a symlink would allow a different file to become the
	// bearer secret after configuration. Refuse it; the writer never creates
	// one.
	if info, statErr := os.Lstat(path); statErr == nil && isLinkLike(path, info) {
		return StoredToken{}, fmt.Errorf("%w: the token file is a symlink", ErrTokenUnreadable)
	}
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return StoredToken{}, ErrAuthMissing
	}
	if err != nil {
		return StoredToken{}, fmt.Errorf("%w: open failed", ErrTokenUnreadable)
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxTokenDocumentBytes+1))
	if err != nil {
		return StoredToken{}, fmt.Errorf("%w: read failed", ErrTokenUnreadable)
	}
	if len(raw) > maxTokenDocumentBytes {
		return StoredToken{}, ErrTokenMalformed
	}
	secret := strings.TrimSpace(string(raw))
	if secret == "" || strings.HasPrefix(secret, "{") {
		return StoredToken{}, ErrTokenMalformed
	}
	stored := StoredToken{Secret: secret}
	// Metadata is an optional cache. A missing or malformed metadata file does
	// not make the raw token unusable.
	if metadataPath, err := MetadataPath(); err == nil {
		if metadataRaw, readErr := os.ReadFile(metadataPath); readErr == nil && len(metadataRaw) <= maxTokenDocumentBytes {
			var document tokenMetadata
			if json.Unmarshal(metadataRaw, &document) == nil && document.SecretFile == path {
				stored.ID = strings.TrimSpace(document.TokenID)
				stored.Scopes = append([]string(nil), document.Scopes...)
				stored.BaseURL = strings.TrimSpace(document.BaseURL)
				stored.CreatedAt = strings.TrimSpace(document.CreatedAt)
			}
		}
	}
	return stored, nil
}

// SaveToken writes the raw bearer secret atomically with user-only access, then
// writes Keel's metadata to its own file. The metadata write is best-effort: a
// deployment whose config directory is read-only can still use the token, and a
// later read simply reports no metadata.
func SaveToken(token Token) error {
	secret := strings.TrimSpace(token.Secret)
	if secret == "" {
		return errors.New("deskcu: refusing to store an empty token")
	}
	secretPath, err := TokenPath()
	if err != nil {
		return err
	}
	if err := writePrivateFile(secretPath, []byte(secret)); err != nil {
		return err
	}
	metadataPath, err := MetadataPath()
	if err != nil {
		return nil
	}
	if metadataPath == secretPath {
		// A deployment that points DESK_CU_TOKEN_FILE at Keel's metadata name
		// would make the adapter read a JSON document. Keep the raw secret and
		// skip metadata instead of corrupting it.
		return nil
	}
	document := tokenMetadata{
		TokenID:    strings.TrimSpace(token.ID),
		Scopes:     append([]string(nil), token.Scopes...),
		BaseURL:    strings.TrimSpace(token.BaseURL),
		CreatedAt:  strings.TrimSpace(token.CreatedAt),
		SecretFile: secretPath,
	}
	if raw, err := json.Marshal(document); err == nil {
		_ = writePrivateFile(metadataPath, raw)
	}
	return nil
}

// ClearStoredToken removes the raw secret and Keel's metadata. A missing file is
// success. A failed secret removal is returned; metadata cleanup is best-effort.
func ClearStoredToken() error {
	if path, err := TokenPath(); err == nil {
		if removeErr := os.Remove(path); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			return fmt.Errorf("deskcu: remove token file: %w", removeErr)
		}
	}
	if path, err := MetadataPath(); err == nil {
		_ = os.Remove(path)
	}
	return nil
}

// AdapterEnvironment resolves the CU adapter environment Keel injects into the
// keel.computer-use sidecar. DESK_CU_TOKEN_FILE points at the raw bearer-secret
// file (contract section 11.1), never at Keel's metadata. The token value is
// never in the environment.
//
// DESK_CU_TOKEN is not forwarded: the host environment filter only passes names
// the plugin manifest declares, and this manifest intentionally does not
// declare the direct token name. Direct-token use is a standalone sidecar test
// path, not a Keel deployment option.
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
// applies user-only access to the file itself, and renames it into place. A
// reader therefore sees either the previous content or the new content, never a
// partial document.
//
// It never changes the permissions/ACL of an existing parent directory:
// DESK_CU_TOKEN_FILE may point into ProgramData or another administrator-owned
// location. Only directories this call creates are made private.
func writePrivateFile(path string, raw []byte) error {
	if !filepath.IsAbs(path) {
		return ErrRelativeTokenPath
	}
	path = filepath.Clean(path)
	if err := ensureParentDirs(filepath.Dir(path)); err != nil {
		return err
	}
	// Refuse a symlinked target: writing through it would escape the directory
	// this call just checked.
	if info, err := os.Lstat(path); err == nil {
		if isLinkLike(path, info) {
			return fmt.Errorf("deskcu: refusing to write a symlinked token file")
		}
		if info.IsDir() {
			return fmt.Errorf("deskcu: token file path is a directory")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("deskcu: inspect token file: %w", err)
	}
	dir := filepath.Dir(path)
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
		// The final access check runs after the rename. If it fails the file is
		// already in place; remove it rather than leave a possibly
		// group/world-readable token behind. The user can re-pair.
		_ = os.Remove(path)
		return err
	}
	return nil
}

// ensureParentDirs creates every missing path component with 0700 (and a
// current-user-only DACL on Windows). Existing components are only inspected
// and symlink/reparse-checked, never chmod'ed or re-ACL'ed.
func ensureParentDirs(dir string) error {
	if !filepath.IsAbs(dir) {
		return ErrRelativeTokenPath
	}
	volume := filepath.VolumeName(dir)
	root := volume + string(os.PathSeparator)
	if volume == "" {
		root = string(os.PathSeparator)
	}
	rest := strings.TrimPrefix(filepath.Clean(dir), root)
	current := root
	for _, part := range strings.Split(rest, string(os.PathSeparator)) {
		if part == "" {
			continue
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			if err := os.Mkdir(current, 0o700); err != nil {
				return fmt.Errorf("deskcu: create token directory: %w", err)
			}
			if err := securePrivatePath(current, true); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return fmt.Errorf("deskcu: inspect token directory: %w", err)
		}
		if isLinkLike(current, info) {
			return fmt.Errorf("deskcu: refusing a symlinked token path component")
		}
		if !info.IsDir() {
			return fmt.Errorf("deskcu: token path component is not a directory")
		}
		// Existing directory: never change its permissions/ACL.
	}
	return nil
}
