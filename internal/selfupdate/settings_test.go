package selfupdate

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSettingsRoundTrip(t *testing.T) {
	home := t.TempDir()
	want := Settings{
		MirrorURL:   "https://gh-proxy.com",
		ManifestURL: "https://example.com/keel/latest.json",
		Channel:     "alpha",
	}
	if err := SaveSettings(home, want); err != nil {
		t.Fatal(err)
	}
	path := SettingsPath(home)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("settings mode=%o want 600", info.Mode().Perm())
	}
	got, err := LoadSettings(home)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("settings=%+v want %+v", got, want)
	}
	// Overwrite is atomic and leaves no temporary file behind.
	if err := SaveSettings(home, Settings{MirrorURL: "https://mirror.example/?url={url}"}); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(home)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".update-") {
			t.Fatalf("temporary file left behind: %s", entry.Name())
		}
	}
	got, err = LoadSettings(home)
	if err != nil {
		t.Fatal(err)
	}
	if got.MirrorURL != "https://mirror.example/?url={url}" || got.ManifestURL != "" || got.Channel != "" {
		t.Fatalf("overwritten settings=%+v", got)
	}
}

func TestLoadSettingsMissingIsZero(t *testing.T) {
	got, err := LoadSettings(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if got != (Settings{}) {
		t.Fatalf("missing settings=%+v", got)
	}
}

func TestSaveSettingsRejectsInsecureURLs(t *testing.T) {
	home := t.TempDir()
	for _, settings := range []Settings{
		{MirrorURL: "http://mirror.example"},
		{ManifestURL: "http://example.com/releases"},
		{MirrorURL: "not a url"},
		{Channel: "nightly"},
	} {
		if err := SaveSettings(home, settings); err == nil {
			t.Fatalf("accepted invalid settings %+v", settings)
		}
	}
	if _, err := os.Stat(filepath.Join(home, settingsFileName)); !os.IsNotExist(err) {
		t.Fatal("an invalid settings write created the file")
	}
}

func TestHomeHonorsKEELHOME(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	if got := Home(); got != home {
		t.Fatalf("Home()=%q want %q", got, home)
	}
	if got := SettingsPath(""); got != filepath.Join(home, settingsFileName) {
		t.Fatalf("SettingsPath=%q", got)
	}
}

func TestEffectiveURLPrecedence(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	t.Setenv("KEEL_UPDATE_MIRROR", "https://env-mirror.example")
	t.Setenv("KEEL_UPDATE_MANIFEST", "https://env.example/latest.json")
	if err := SaveSettings(home, Settings{
		MirrorURL:   "https://persisted-mirror.example",
		ManifestURL: "https://persisted.example/latest.json",
	}); err != nil {
		t.Fatal(err)
	}
	persisted := New(Options{CurrentVersion: "0.1.0"})
	if persisted.EffectiveMirrorURL() != "https://persisted-mirror.example" {
		t.Fatalf("mirror=%q", persisted.EffectiveMirrorURL())
	}
	if persisted.EffectiveManifestURL() != "https://persisted.example/latest.json" {
		t.Fatalf("manifest=%q", persisted.EffectiveManifestURL())
	}
	explicit := New(Options{
		CurrentVersion: "0.1.0",
		MirrorURL:      "https://flag-mirror.example",
		ManifestURL:    "https://flag.example/latest.json",
	})
	if explicit.EffectiveMirrorURL() != "https://flag-mirror.example" {
		t.Fatalf("explicit mirror=%q", explicit.EffectiveMirrorURL())
	}
	if explicit.EffectiveManifestURL() != "https://flag.example/latest.json" {
		t.Fatalf("explicit manifest=%q", explicit.EffectiveManifestURL())
	}
	if err := os.Remove(SettingsPath(home)); err != nil {
		t.Fatal(err)
	}
	envOnly := New(Options{CurrentVersion: "0.1.0"})
	if envOnly.EffectiveMirrorURL() != "https://env-mirror.example" {
		t.Fatalf("env mirror=%q", envOnly.EffectiveMirrorURL())
	}
	if envOnly.EffectiveManifestURL() != "https://env.example/latest.json" {
		t.Fatalf("env manifest=%q", envOnly.EffectiveManifestURL())
	}

	// The thin runtime downloader's names are aliases: KEEL_DOWNLOAD_MIRROR
	// wins over KEEL_GH_PROXY when KEEL_UPDATE_MIRROR is unset.
	t.Setenv("KEEL_UPDATE_MIRROR", "")
	t.Setenv("KEEL_DOWNLOAD_MIRROR", "https://download-mirror.example")
	t.Setenv("KEEL_GH_PROXY", "https://gh-proxy.example")
	alias := New(Options{CurrentVersion: "0.1.0"})
	if alias.EffectiveMirrorURL() != "https://download-mirror.example" {
		t.Fatalf("download alias mirror=%q", alias.EffectiveMirrorURL())
	}
	t.Setenv("KEEL_DOWNLOAD_MIRROR", "")
	ghProxy := New(Options{CurrentVersion: "0.1.0"})
	if ghProxy.EffectiveMirrorURL() != "https://gh-proxy.example" {
		t.Fatalf("gh-proxy alias mirror=%q", ghProxy.EffectiveMirrorURL())
	}
}
