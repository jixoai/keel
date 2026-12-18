package deskcu

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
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
// base URL, secret digest). It lives beside the default secret file and is
// never the file handed to the adapter.
const DefaultMetadataFileName = "keel-token.meta.json"

// maxTokenDocumentBytes bounds the raw secret / metadata files. A token is a
// few hundred bytes; a larger file is not something Keel wrote.
const maxTokenDocumentBytes = 64 << 10

// Token shape mirrors the Desk adapter's raw-token validation (adapter.go
// validateRawToken): 8..512 characters, no JSON prefix, and only the URL-safe
// base62/base64-ish characters a Bearer secret can contain.
const (
	minRawTokenLength = 8
	maxRawTokenLength = 512
)

// Private temp artifacts. The directory is created before the secret file so
// the file inherits a user-only DACL at creation on Windows; the older file
// prefix is still cleaned up from previous builds.
const (
	tempDirPrefix     = ".keel-cu-tmp-"
	tempFilePrefix    = ".keel-token-"
	staleTempMaxAge   = time.Hour
	tokenAllowedChars = "-._~+/="
)

// ErrRelativeTokenPath is a fail-closed configuration error. It wraps
// ErrAuthMissing so every existing auth-missing classifier still treats the
// deployment as unpaired, while a caller can explain the actual cause.
var ErrRelativeTokenPath = fmt.Errorf("%w: the configured directory/token path must be absolute", ErrAuthMissing)

// ErrTokenUnreadable distinguishes an existing but unreadable token file from
// a missing one. It also wraps ErrAuthMissing.
var ErrTokenUnreadable = fmt.Errorf("%w: the token file is unreadable", ErrAuthMissing)

// ErrTokenMalformed distinguishes a token file whose content is not a raw
// bearer secret (for example an old JSON document). It also wraps
// ErrAuthMissing.
var ErrTokenMalformed = fmt.Errorf("%w: the token file does not contain a raw bearer token", ErrAuthMissing)

// ErrTokenNotPrivate means the token file exists but is readable by another
// principal (Unix mode or Windows DACL). It also wraps ErrTokenUnreadable.
var ErrTokenNotPrivate = fmt.Errorf("%w: the token file is not private", ErrTokenUnreadable)

// ErrTokenMetadata is returned after the raw secret was stored successfully but
// the metadata file could not be written. The token remains usable; the caller
// should surface the warning and re-pair only if it needs id/scopes metadata.
var ErrTokenMetadata = errors.New("deskcu: the token was stored but its metadata could not be written")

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
	// MetadataAvailable reports that the separate metadata file matched this
	// secret. False still means the raw token is usable (the adapter only needs
	// the secret file).
	MetadataAvailable bool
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
// from the raw bearer-secret file the adapter reads. SecretSHA256 binds the
// metadata to one secret, so a failed/mismatched write can never supply a stale
// base URL or id for a different token.
type tokenMetadata struct {
	TokenID      string   `json:"token_id,omitempty"`
	Scopes       []string `json:"scopes,omitempty"`
	BaseURL      string   `json:"base_url,omitempty"`
	CreatedAt    string   `json:"created_at,omitempty"`
	SecretFile   string   `json:"secret_file"`
	SecretSHA256 string   `json:"secret_sha256"`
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
		if !filepath.IsAbs(value) {
			return "", ErrRelativeTokenPath
		}
		return filepath.Clean(value), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(home) {
		return "", ErrRelativeTokenPath
	}
	return filepath.Join(home, ".config"), nil
}

// LoadStoredToken reads the raw bearer secret from DESK_CU_TOKEN_FILE (or
// Keel's default file) and, when present, Keel's separate metadata document.
// A missing file is ErrAuthMissing; unreadable, non-private and malformed
// content keep their own typed errors (all wrap ErrAuthMissing). The adapter's
// contract treats file content as the bearer secret, so a JSON document is
// refused rather than forwarded as a nonsense token.
func LoadStoredToken() (StoredToken, error) {
	path, err := TokenPath()
	if err != nil {
		return StoredToken{}, err
	}
	// Align the read path with the write path: a symlinked component could
	// substitute another file after configuration.
	if err := rejectSymlinkComponents(path); err != nil {
		return StoredToken{}, fmt.Errorf("%w: %v", ErrTokenUnreadable, err)
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return StoredToken{}, ErrAuthMissing
	}
	if err != nil {
		return StoredToken{}, fmt.Errorf("%w: inspect failed", ErrTokenUnreadable)
	}
	if isLinkLike(path, info) {
		return StoredToken{}, fmt.Errorf("%w: the token file is a symlink", ErrTokenUnreadable)
	}
	if !info.Mode().IsRegular() {
		// A FIFO/device could block or stream an attacker-controlled secret.
		return StoredToken{}, fmt.Errorf("%w: the token path is not a regular file", ErrTokenUnreadable)
	}
	if err := verifyPrivatePath(path, false); err != nil {
		return StoredToken{}, fmt.Errorf("%w: %v", ErrTokenNotPrivate, err)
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
	if err := validateRawToken(secret); err != nil {
		return StoredToken{}, fmt.Errorf("%w: %v", ErrTokenMalformed, err)
	}
	stored := StoredToken{Secret: secret}
	// Metadata is an optional cache. A missing, unreadable, mismatched or
	// malformed metadata file does not make the raw token unusable.
	if metadataPath, err := MetadataPath(); err == nil {
		if document, ok := readMetadata(metadataPath); ok &&
			document.SecretFile == path &&
			document.SecretSHA256 == secretDigest(secret) {
			stored.ID = strings.TrimSpace(document.TokenID)
			stored.Scopes = append([]string(nil), document.Scopes...)
			stored.BaseURL = strings.TrimSpace(document.BaseURL)
			stored.CreatedAt = strings.TrimSpace(document.CreatedAt)
			stored.MetadataAvailable = true
		}
	}
	return stored, nil
}

// SaveToken validates and writes the raw bearer secret atomically with
// user-only access, then writes Keel's metadata to its own file. The metadata
// write is best-effort but not silent: on failure SaveToken returns
// ErrTokenMetadata after removing any stale metadata, and the raw secret
// remains usable.
func SaveToken(token Token) error {
	secretPath, err := TokenPath()
	if err != nil {
		return err
	}
	secret := strings.TrimSpace(token.Secret)
	if err := validateRawToken(secret); err != nil {
		return fmt.Errorf("deskcu: refusing to store an invalid token: %w", err)
	}
	if err := writePrivateFile(secretPath, []byte(secret)); err != nil {
		return err
	}
	metadataPath, err := MetadataPath()
	if err != nil || metadataPath == secretPath {
		return ErrTokenMetadata
	}
	document := tokenMetadata{
		TokenID:      strings.TrimSpace(token.ID),
		Scopes:       append([]string(nil), token.Scopes...),
		BaseURL:      strings.TrimSpace(token.BaseURL),
		CreatedAt:    strings.TrimSpace(token.CreatedAt),
		SecretFile:   secretPath,
		SecretSHA256: secretDigest(secret),
	}
	raw, err := json.Marshal(document)
	if err != nil {
		_ = os.Remove(metadataPath)
		return ErrTokenMetadata
	}
	if err := writePrivateFile(metadataPath, raw); err != nil {
		// Never leave old metadata that could describe a different secret.
		_ = os.Remove(metadataPath)
		return ErrTokenMetadata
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
// DESK_CU_ENDPOINT is injected only when this process has it explicitly; the
// normal flow leaves it unset so the adapter reads endpoint.json. DESK_CU_TOKEN
// is not forwarded: the host environment filter only passes names the plugin
// manifest declares, and this manifest intentionally does not declare the
// direct token name. Direct-token use is a standalone sidecar test path.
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

// validateRawToken mirrors the Desk adapter's raw-token validation so Keel's
// status/save path never reports a pairing the adapter will reject.
func validateRawToken(token string) error {
	if len(token) < minRawTokenLength || len(token) > maxRawTokenLength {
		return fmt.Errorf("the CU token must be %d..%d characters", minRawTokenLength, maxRawTokenLength)
	}
	if strings.HasPrefix(token, "{") || strings.HasPrefix(token, "[") {
		return errors.New("the CU token file must contain the raw Bearer secret, not JSON")
	}
	for _, char := range token {
		switch {
		case char >= 'a' && char <= 'z':
		case char >= 'A' && char <= 'Z':
		case char >= '0' && char <= '9':
		case strings.ContainsRune(tokenAllowedChars, char):
		default:
			return errors.New("the CU token has an unexpected character; DESK_CU_TOKEN_FILE must be a raw Bearer secret")
		}
	}
	return nil
}

func secretDigest(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

func readMetadata(path string) (tokenMetadata, bool) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || isLinkLike(path, info) {
		return tokenMetadata{}, false
	}
	file, err := os.Open(path)
	if err != nil {
		return tokenMetadata{}, false
	}
	defer file.Close()
	// Bound before reading: os.ReadFile grows with whatever the file contains.
	raw, err := io.ReadAll(io.LimitReader(file, maxTokenDocumentBytes+1))
	if err != nil || len(raw) > maxTokenDocumentBytes {
		return tokenMetadata{}, false
	}
	var document tokenMetadata
	if err := json.Unmarshal(raw, &document); err != nil {
		return tokenMetadata{}, false
	}
	return document, true
}

// writePrivateFile writes raw to path through a private same-parent temporary
// directory. The directory is made user-only before the secret file is created,
// so on Windows the file inherits a current-user-only DACL at creation; the
// file is also secured before the first secret byte is written. Files created by
// older builds directly in the parent are cleaned up when they are stale.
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
	if err := rejectSymlinkComponents(path); err != nil {
		return fmt.Errorf("deskcu: refusing a symlinked token path: %w", err)
	}
	if info, err := os.Lstat(path); err == nil {
		if isLinkLike(path, info) {
			return fmt.Errorf("deskcu: refusing to write a symlinked token file")
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("deskcu: token file path is not a regular file")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("deskcu: inspect token file: %w", err)
	}

	dir := filepath.Dir(path)
	cleanupStaleTemps(dir)
	tempDir, err := os.MkdirTemp(dir, tempDirPrefix)
	if err != nil {
		return fmt.Errorf("deskcu: create private token temp directory: %w", err)
	}
	defer os.RemoveAll(tempDir)
	// Secure the empty directory before creating the secret file: on Windows a
	// child file then inherits this DACL at creation, closing the readable
	// window on a broad parent (ProgramData, Users\Public, ...).
	if err := securePrivatePath(tempDir, true); err != nil {
		return err
	}
	temp, err := os.CreateTemp(tempDir, tempFilePrefix)
	if err != nil {
		return fmt.Errorf("deskcu: create token temp file: %w", err)
	}
	tempPath := temp.Name()
	cleanup := func() {
		_ = temp.Close()
		_ = os.Remove(tempPath)
	}
	// Secure before writing any secret byte. If this fails, no secret exists in
	// the temporary file and the directory cleanup removes it.
	if err := securePrivatePath(tempPath, false); err != nil {
		cleanup()
		return err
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

// cleanupStaleTemps removes old private-temp directories and the direct
// .keel-token-* files older builds created in the parent. It is best-effort and
// never follows a symlink.
func cleanupStaleTemps(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-staleTempMaxAge)
	for _, entry := range entries {
		name := entry.Name()
		isDirTemp := strings.HasPrefix(name, tempDirPrefix)
		isFileTemp := strings.HasPrefix(name, tempFilePrefix)
		if !isDirTemp && !isFileTemp {
			continue
		}
		info, err := entry.Info()
		if err != nil || info.ModTime().After(cutoff) {
			continue
		}
		path := filepath.Join(dir, name)
		if isLinkLike(path, info) {
			continue
		}
		if isDirTemp && info.IsDir() {
			_ = os.RemoveAll(path)
			continue
		}
		if isFileTemp && info.Mode().IsRegular() {
			_ = os.Remove(path)
		}
	}
}

// ensureParentDirs creates every missing path component with 0700 (and a
// current-user-only DACL on Windows). Existing components are only inspected
// and symlink/reparse-checked, never chmod'ed or re-ACL'ed.
func ensureParentDirs(dir string) error {
	if !filepath.IsAbs(dir) {
		return ErrRelativeTokenPath
	}
	dir = filepath.Clean(dir)
	volume := filepath.VolumeName(dir)
	root := volume + string(os.PathSeparator)
	if volume == "" {
		root = string(os.PathSeparator)
	}
	rest := strings.TrimPrefix(dir, root)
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

// rejectSymlinkComponents rejects an existing symlink/reparse component in the
// read path. It stops at the first missing component (nothing deeper exists).
func rejectSymlinkComponents(path string) error {
	if !filepath.IsAbs(path) {
		return ErrRelativeTokenPath
	}
	path = filepath.Clean(path)
	volume := filepath.VolumeName(path)
	root := volume + string(os.PathSeparator)
	if volume == "" {
		root = string(os.PathSeparator)
	}
	rest := strings.TrimPrefix(path, root)
	current := root
	for _, part := range strings.Split(rest, string(os.PathSeparator)) {
		if part == "" {
			continue
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if isLinkLike(current, info) {
			return fmt.Errorf("refusing a symlinked path component")
		}
	}
	return nil
}
