// Per-install update settings.
//
// The settings file lives beside the rest of the local install state
// ($KEEL_HOME/update.json). It stores only what the owner chose: a mirror, an
// update channel and, optionally, a custom manifest URL. It never stores a
// credential; a mirror or manifest URL that carries a token is the operator's
// choice and is written with 0600, never logged.
package selfupdate

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const settingsFileName = "update.json"

// Settings is the persisted per-install update configuration.
type Settings struct {
	// MirrorURL is a gh-proxy style prefix or a {url} template. Empty means
	// direct access.
	MirrorURL string `json:"mirrorUrl,omitempty"`
	// ManifestURL is a release page, GitHub API JSON or custom manifest.
	// Empty means DefaultManifestURL.
	ManifestURL string `json:"manifestUrl,omitempty"`
	// Channel is "stable" (default) or "alpha". Empty means stable.
	Channel string `json:"channel,omitempty"`
}

// Validate checks the persisted values with the same policy requests use.
func (s Settings) Validate() error {
	if err := ValidateMirrorURL(s.MirrorURL); err != nil {
		return err
	}
	if err := ValidateChannel(s.Channel); err != nil {
		return err
	}
	return ValidateManifestURL(s.ManifestURL)
}

// Home returns the install state directory: KEEL_HOME, else ~/.keel. It is
// deliberately the same resolution the binary's runtime extraction uses.
func Home() string {
	if home := strings.TrimSpace(os.Getenv("KEEL_HOME")); home != "" {
		return home
	}
	if dir, err := os.UserHomeDir(); err == nil {
		return filepath.Join(dir, ".keel")
	}
	return ""
}

// SettingsPath returns the settings file path for a home directory. An empty
// home resolves Home().
func SettingsPath(home string) string {
	if strings.TrimSpace(home) == "" {
		home = Home()
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, settingsFileName)
}

// LoadSettings reads the per-install settings. A missing file is the zero
// value; any other read or parse error is returned so the caller can decide
// whether to surface it (the updater treats it as "no settings").
func LoadSettings(home string) (Settings, error) {
	path := SettingsPath(home)
	if path == "" {
		return Settings{}, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Settings{}, nil
	}
	if err != nil {
		return Settings{}, err
	}
	var settings Settings
	if err := json.Unmarshal(data, &settings); err != nil {
		return Settings{}, fmt.Errorf("selfupdate: parse %s: %w", path, err)
	}
	settings.MirrorURL = strings.TrimSpace(settings.MirrorURL)
	settings.ManifestURL = strings.TrimSpace(settings.ManifestURL)
	settings.Channel = canonicalChannel(settings.Channel)
	if err := settings.Validate(); err != nil {
		// Return the syntactically parsed channel so an invalid persisted
		// channel fails the check closed (the spec requires an unknown channel
		// to fail rather than silently become stable), while the transport
		// fields stay at their defaults for any other validation error.
		return Settings{Channel: settings.Channel}, err
	}
	return settings, nil
}

// SaveSettings persists the settings atomically with 0600 permissions.
func SaveSettings(home string, settings Settings) error {
	if err := settings.Validate(); err != nil {
		return err
	}
	path := SettingsPath(home)
	if path == "" {
		return errors.New("selfupdate: cannot resolve KEEL_HOME for update settings")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	settings.MirrorURL = strings.TrimSpace(settings.MirrorURL)
	settings.ManifestURL = strings.TrimSpace(settings.ManifestURL)
	settings.Channel = canonicalChannel(settings.Channel)
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(dir, ".update-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		// Windows refuses a rename over an existing file in some conditions;
		// the settings file is not a concurrent-write target, so a remove and
		// rename is an acceptable fallback there.
		if removeErr := os.Remove(path); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			return err
		}
		if renameErr := os.Rename(tmpName, path); renameErr != nil {
			return renameErr
		}
	}
	return nil
}
