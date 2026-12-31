// Package selfupdate owns Keel's self-update protocol for the current Go
// binary: release discovery (GitHub release page, GitHub API JSON or a custom
// manifest), optional mirror rewriting, SHA-256 verification, atomic staging
// and replacement, macOS .app re-signing and an optional relaunch request.
//
// It is deliberately independent of the CLI and the HTTP product layer so the
// `keel update` command and the Settings → About UI run the same code: there
// is exactly one download, checksum, extraction and replacement path.
package selfupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// DefaultManifestURL is the public release page, not the GitHub API: the API
// allows only 60 unauthenticated requests per IP per hour, which breaks
// updates for users behind shared NAT. The page redirects to the tag page; the
// updater reads the tag from that redirect and downloads assets directly.
const DefaultManifestURL = "https://github.com/jixoai/keel/releases/latest"

// productAssetStem is the only release asset: the single `keel` binary per
// platform. keel-full/keel-lite are retired.
const productAssetStem = "keel"

// ErrLegacyVariant reports a pre-mount keel-full/keel-lite installation. Those
// binaries cannot be updated into a single-keel install because the release no
// longer publishes a matching asset; the operator must reinstall.
var ErrLegacyVariant = errors.New("legacy keel variant installation")

const (
	// maxManifestBytes bounds a release document. Release notes can be large,
	// but a manifest is not an archive.
	maxManifestBytes = 8 << 20
	// maxArchiveBytes bounds one update archive. This is a product binary with
	// an embedded runtime, not arbitrary media.
	maxArchiveBytes = 512 << 20
	// maxNotesBytes bounds the notes carried into the settings API.
	maxNotesBytes = 64 << 10
)

// Asset is one downloadable release file.
type Asset struct {
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
	Size int64  `json:"size,omitempty"`
}

// Progress is one download progress observation. Total is zero when the server
// did not report a length.
type Progress struct {
	Received int64 `json:"received"`
	Total    int64 `json:"total,omitempty"`
	Percent  int   `json:"percent"`
}

// Result is the outcome of Check or Apply. The fields are the client contract:
// current/latest/notes/assets/canInstall plus the apply state, the channel it
// followed and whether latest is a prerelease.
type Result struct {
	Current         string  `json:"current"`
	Latest          string  `json:"latest,omitempty"`
	Channel         string  `json:"channel"`
	Prerelease      bool    `json:"prerelease,omitempty"`
	Notes           string  `json:"notes,omitempty"`
	Assets          []Asset `json:"assets,omitempty"`
	CanInstall      bool    `json:"canInstall"`
	UpdateAvailable bool    `json:"updateAvailable"`
	Comparison      int     `json:"-"` // -1 current newer, 0 equal, 1 latest newer
	AssetName       string  `json:"assetName,omitempty"`
	AssetStem       string  `json:"assetStem,omitempty"`
	AssetSize       int64   `json:"assetSize,omitempty"`
	AssetURL        string  `json:"-"`
	ChecksumURL     string  `json:"-"`
	ChecksumSHA256  string  `json:"-"` // from a strict release manifest; beats ChecksumURL
	Staged          bool    `json:"staged,omitempty"`
	Installed       bool    `json:"installed,omitempty"`
	RestartRequired bool    `json:"restartRequired,omitempty"`
}

// Stage lets a hosting UI follow Apply through its phases. It is not part of
// the persisted result.
type Stage string

const (
	StageDownloading Stage = "downloading"
	StageVerifying   Stage = "verifying"
	StageStaging     Stage = "staging"
	StageInstalling  Stage = "installing"
	StageRestart     Stage = "restart-required"
)

// Options configures one updater. ManifestURL and MirrorURL are explicit
// overrides (CLI flags). When empty, the persisted settings, then the
// environment aliases, then the defaults apply:
//
//	manifest: KEEL_UPDATE_MANIFEST
//	mirror:   KEEL_UPDATE_MIRROR, KEEL_DOWNLOAD_MIRROR, KEEL_GH_PROXY
//	channel:  KEEL_UPDATE_CHANNEL
//
// The mirror aliases are the thin runtime downloader's names, so one setting
// accelerates both the product update and the PostgreSQL runtime download.
// Mirrors rewrite GitHub hosts only.
type Options struct {
	// CurrentVersion is the running product version ("0.7.1").
	CurrentVersion string
	// ManifestURL overrides the persisted/environment/default manifest.
	ManifestURL string
	// MirrorURL overrides the persisted/environment/default mirror.
	MirrorURL string
	// Channel overrides the persisted/environment channel ("stable" or
	// "alpha"). Empty follows the persisted setting, then KEEL_UPDATE_CHANNEL,
	// then stable.
	Channel string
	// Force reinstalls the latest release even when the version matches.
	Force bool
	// Progress receives download progress. It may be called from the download
	// goroutine.
	Progress func(Progress)
	// OnStage receives Apply's phase transitions.
	OnStage func(Stage)
	// Home is the install state directory; empty resolves Home().
	Home string
	// GOOS and GOARCH select the release asset; empty use the runtime.
	GOOS   string
	GOARCH string
	// AssetStem is retained for API compatibility but the product ships one
	// asset stem, "keel". The legacy "keel-full"/"keel-lite" values (or a
	// running executable with one of those names) make Check fail with a
	// reinstall instruction instead of silently replacing a variant binary.
	AssetStem string
	// Client is the HTTP client (tests inject one); nil uses a client without
	// an overall timeout (contexts bound metadata requests; an asset download
	// is bounded by the caller).
	Client *http.Client
	// Executable resolves the running binary; nil uses os.Executable.
	Executable func() (string, error)
	// RequestRelaunch starts a detached helper after a successful replace. The
	// CLI leaves this false (it prints "restart keel"); the local UI sets it.
	RequestRelaunch bool
	// RelaunchArgs are the arguments the helper passes to the new binary.
	// Empty means "start".
	RelaunchArgs []string
	// OnRelaunch is called after the helper is started. The serve host uses it
	// to begin a graceful shutdown so the helper can replace this process.
	OnRelaunch func()
}

// Updater is one configured self-updater. It is safe to reuse sequentially; a
// Manager serializes access.
type Updater struct {
	opts        Options
	settings    Settings
	settingsErr error

	manifestURL   string
	mirrorURL     string
	channel       Channel
	channelErr    error
	goos          string
	goarch        string
	assetStem     string
	legacyVariant string
	client        *http.Client
}

type releaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

type releaseDoc struct {
	TagName      string         `json:"tag_name"`
	Name         string         `json:"name"`
	Body         string         `json:"body"`
	Notes        string         `json:"notes"`
	HTMLURL      string         `json:"html_url"`
	Assets       []releaseAsset `json:"assets"`
	DownloadBase string         `json:"-"`
	Repo         string         `json:"-"`
	// Digests maps an asset name to the SHA-256 a strict release manifest
	// declared. When the manifest names the selected asset it is the canonical
	// checksum and SHA256SUMS.txt is not fetched.
	Digests map[string]string `json:"-"`
}

// New builds an updater and resolves the effective manifest, mirror and
// platform. Persisted settings are best effort: an unreadable settings file
// never blocks a check (the manager surfaces the error in its status).
func New(opts Options) *Updater {
	u := &Updater{opts: opts}
	if strings.TrimSpace(u.opts.Home) == "" {
		u.opts.Home = Home()
	}
	if u.opts.GOOS == "" {
		u.opts.GOOS = runtime.GOOS
	}
	if u.opts.GOARCH == "" {
		u.opts.GOARCH = runtime.GOARCH
	}
	u.goos, u.goarch = u.opts.GOOS, u.opts.GOARCH
	u.client = u.opts.Client
	if u.client == nil {
		u.client = &http.Client{}
	}
	if u.opts.Executable == nil {
		u.opts.Executable = os.Executable
	}
	// The product publishes one `keel` asset. A legacy variant installation is
	// detected only to refuse it with a readable reinstall instruction; it is
	// never mapped onto the new asset.
	u.assetStem = productAssetStem
	if legacy := legacyVariantOf(u.opts.AssetStem); legacy != "" {
		u.legacyVariant = legacy
	} else if exe, err := u.opts.Executable(); err == nil {
		u.legacyVariant = legacyVariantOf(strings.TrimSuffix(filepath.Base(exe), filepath.Ext(exe)))
	}
	settings, err := LoadSettings(u.opts.Home)
	if err != nil {
		u.settingsErr = err
	}
	u.applySettings(settings)
	return u
}

// Settings returns the loaded per-install settings.
func (u *Updater) Settings() Settings { return u.settings }

// SettingsError reports why persisted settings could not be read, if any.
func (u *Updater) SettingsError() error { return u.settingsErr }

// SetSettings replaces the in-memory settings (the manager persists them first).
func (u *Updater) SetSettings(settings Settings) error {
	if err := settings.Validate(); err != nil {
		return err
	}
	u.applySettings(settings)
	u.settingsErr = nil
	return nil
}

func (u *Updater) applySettings(settings Settings) {
	u.settings = settings
	u.manifestURL = firstNonEmpty(
		strings.TrimSpace(u.opts.ManifestURL),
		strings.TrimSpace(settings.ManifestURL),
		strings.TrimSpace(os.Getenv("KEEL_UPDATE_MANIFEST")),
		DefaultManifestURL,
	)
	u.mirrorURL = firstNonEmpty(
		strings.TrimSpace(u.opts.MirrorURL),
		strings.TrimSpace(settings.MirrorURL),
		strings.TrimSpace(os.Getenv("KEEL_UPDATE_MIRROR")),
		strings.TrimSpace(os.Getenv("KEEL_DOWNLOAD_MIRROR")),
		strings.TrimSpace(os.Getenv("KEEL_GH_PROXY")),
	)
	rawChannel := firstNonEmpty(
		strings.TrimSpace(u.opts.Channel),
		strings.TrimSpace(settings.Channel),
		strings.TrimSpace(os.Getenv("KEEL_UPDATE_CHANNEL")),
	)
	channel, err := NormalizeChannel(rawChannel)
	u.channel = ChannelStable
	u.channelErr = nil
	if err != nil {
		// Fail the check instead of silently staying on a lane the owner did
		// not ask for; keep stable as the in-memory default while the error is
		// surfaced.
		u.channelErr = err
		return
	}
	u.channel = channel
}

// EffectiveManifestURL is the URL a check would request before mirror
// rewriting.
func (u *Updater) EffectiveManifestURL() string { return u.manifestURL }

// EffectiveMirrorURL is the configured mirror (empty means direct).
func (u *Updater) EffectiveMirrorURL() string { return u.mirrorURL }

// EffectiveChannel is the channel a check would follow.
func (u *Updater) EffectiveChannel() Channel { return u.channel }

// Check discovers the latest release and reports whether this build can
// install it. It performs no download. The channel selects the lane: stable
// follows the latest vX.Y.Z release (never a prerelease), alpha follows the
// newest vX.Y.Z-alpha.N prerelease in the repository.
func (u *Updater) Check(ctx context.Context) (Result, error) {
	if u.legacyVariant != "" {
		return Result{}, fmt.Errorf("%w: %s is not a single-binary release; reinstall from the keel archive", ErrLegacyVariant, u.legacyVariant)
	}
	if u.channelErr != nil {
		return Result{Current: strings.TrimPrefix(strings.TrimSpace(u.opts.CurrentVersion), "v")}, u.channelErr
	}
	result := Result{
		Current: strings.TrimPrefix(strings.TrimSpace(u.opts.CurrentVersion), "v"),
		Channel: string(u.channel),
	}
	if err := ValidateManifestURL(u.manifestURL); err != nil {
		return result, err
	}
	if u.channel == ChannelAlpha {
		return u.checkAlpha(ctx, result)
	}
	doc, finalURL, err := u.fetchRelease(ctx)
	if err != nil {
		return result, err
	}
	latest := strings.TrimPrefix(strings.TrimSpace(doc.TagName), "v")
	if latest == "" {
		return result, errors.New("selfupdate: the release document has no tag_name")
	}
	if isPrereleaseTag(latest) {
		// The stable channel never installs a prerelease. GitHub's
		// /releases/latest already excludes them; a custom manifest or API
		// document that names one is reported as not-an-update, never
		// installed as a stable release.
		result.Latest = latest
		result.Prerelease = true
		result.Comparison = 0
		result.UpdateAvailable = false
		result.CanInstall = false
		return result, nil
	}
	result.Latest = latest
	result.Notes = u.releaseNotes(ctx, doc, finalURL)

	comparison, err := compareStableVersions(latest, u.opts.CurrentVersion)
	if err != nil {
		return result, err
	}
	result.Comparison = comparison
	if comparison < 0 {
		// A newer local build is not a downgrade target.
		return result, nil
	}
	result.UpdateAvailable = comparison > 0 || u.opts.Force
	fillReleaseResult(&result, doc, u)
	return result, nil
}

// fillReleaseResult selects the asset, checksum and asset list for the
// discovered tag and applies the installability rule shared by both channels.
func fillReleaseResult(result *Result, doc releaseDoc, u *Updater) *Result {
	latest := result.Latest
	assetName, _ := u.assetName(latest)
	result.AssetName = assetName
	result.AssetStem = u.assetStem
	if assetURL, ok := u.releaseAssetURL(doc, assetName); ok {
		result.AssetURL = assetURL
		if size := u.assetSize(doc, assetName); size > 0 {
			result.AssetSize = size
		}
		if digest := doc.Digests[assetName]; digest != "" {
			result.ChecksumSHA256 = digest
		}
		if _, ok := u.releaseAssetURL(doc, "SHA256SUMS.txt"); ok || result.ChecksumSHA256 != "" {
			result.ChecksumURL, _ = u.releaseAssetURL(doc, "SHA256SUMS.txt")
			result.CanInstall = result.UpdateAvailable
		}
	}
	if !result.UpdateAvailable {
		result.CanInstall = false
	}
	result.Assets = u.assetList(doc, assetName)
	return result
}

// Apply performs Check, then downloads, verifies, stages and replaces the
// binary. When RequestRelaunch is set it starts a detached helper that waits
// for this process to exit and then starts the new version.
func (u *Updater) Apply(ctx context.Context) (Result, error) {
	result, err := u.Check(ctx)
	if err != nil {
		return result, err
	}
	if !result.UpdateAvailable {
		return result, nil
	}
	if !result.CanInstall || result.AssetURL == "" || (result.ChecksumURL == "" && result.ChecksumSHA256 == "") {
		return result, fmt.Errorf("selfupdate: release %s has no installable asset for %s/%s", result.Latest, u.goos, u.goarch)
	}

	u.notifyStage(StageVerifying)
	want := result.ChecksumSHA256
	if want == "" {
		sums, err := u.getBytes(ctx, result.ChecksumURL, maxManifestBytes)
		if err != nil {
			return result, fmt.Errorf("selfupdate: download checksums: %w", err)
		}
		want, err = checksumFor(string(sums), result.AssetName)
		if err != nil {
			return result, err
		}
	}

	u.notifyStage(StageDownloading)
	archivePath, got, err := u.downloadAsset(ctx, result.AssetURL, result.AssetSize)
	if err != nil {
		return result, err
	}
	defer os.Remove(archivePath)
	if !strings.EqualFold(got, want) {
		return result, fmt.Errorf("selfupdate: checksum mismatch for %s", result.AssetName)
	}

	u.notifyStage(StageStaging)
	exe, err := u.opts.Executable()
	if err != nil {
		return result, err
	}
	binaryName := u.binaryName()
	binaryPath := filepath.Join(filepath.Dir(archivePath), binaryName)
	_, archiveKind := u.assetName(result.Latest)
	if err := extractUpdateBinary(archivePath, archiveKind, binaryPath, binaryName); err != nil {
		return result, err
	}
	if err := os.Chmod(binaryPath, 0o755); err != nil {
		return result, err
	}
	if err := verifyStagedBinary(ctx, binaryPath, result.Latest); err != nil {
		return result, err
	}

	// Stage next to the target, not in TMPDIR: rename(2) is only atomic within
	// one filesystem, and /tmp is commonly a different mount on Linux. On
	// Windows the detached helper consumes the staged file after this process
	// exits, so it is not removed here.
	staged := exe + ".new"
	if u.goos != "windows" {
		defer os.Remove(staged)
	}
	if err := copyStagedBinary(binaryPath, staged); err != nil {
		return result, err
	}
	result.Staged = true

	u.notifyStage(StageInstalling)
	if err := applyUpdate(staged, exe, u.goos); err != nil {
		return result, err
	}
	result.Installed = true
	result.RestartRequired = true
	u.notifyStage(StageRestart)

	if u.opts.RequestRelaunch {
		if err := requestRelaunch(exe, os.Getpid(), u.opts.RelaunchArgs); err != nil {
			return result, fmt.Errorf("selfupdate: update installed but relaunch failed: %w", err)
		}
		if u.opts.OnRelaunch != nil {
			// Give the HTTP response a chance to leave before the host begins
			// its graceful shutdown.
			go func() {
				time.Sleep(750 * time.Millisecond)
				u.opts.OnRelaunch()
			}()
		}
	}
	return result, nil
}

func (u *Updater) notifyStage(stage Stage) {
	if u.opts.OnStage != nil {
		u.opts.OnStage(stage)
	}
}

func (u *Updater) assetName(ver string) (name, kind string) {
	name = fmt.Sprintf("%s-%s-%s-%s", u.assetStem, ver, u.goos, u.goarch)
	if u.goos == "windows" {
		return name + ".zip", "zip"
	}
	return name + ".tar.gz", "tar.gz"
}

func (u *Updater) binaryName() string {
	name := u.assetStem
	if u.goos == "windows" {
		name += ".exe"
	}
	return name
}

// legacyVariantOf names a retired variant, if value is one. It never maps a
// legacy value onto the new stem.
func legacyVariantOf(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "keel-full", "full":
		return "keel-full"
	case "keel-lite", "lite":
		return "keel-lite"
	default:
		return ""
	}
}

func (u *Updater) assetSize(doc releaseDoc, name string) int64 {
	for _, asset := range doc.Assets {
		if asset.Name == name {
			return asset.Size
		}
	}
	return 0
}

func (u *Updater) assetList(doc releaseDoc, selected string) []Asset {
	seen := map[string]bool{}
	out := make([]Asset, 0, len(doc.Assets)+2)
	add := func(name, rawURL string, size int64) {
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		out = append(out, Asset{Name: name, URL: rawURL, Size: size})
	}
	for _, asset := range doc.Assets {
		add(asset.Name, asset.BrowserDownloadURL, asset.Size)
	}
	if len(out) == 0 || !seen[selected] {
		if rawURL, ok := u.releaseAssetURL(doc, selected); ok {
			add(selected, rawURL, 0)
		}
		if rawURL, ok := u.releaseAssetURL(doc, "SHA256SUMS.txt"); ok {
			add("SHA256SUMS.txt", rawURL, 0)
		}
	}
	return out
}

func (u *Updater) fetchRelease(ctx context.Context) (releaseDoc, *url.URL, error) {
	// A strict JSON manifest is the canonical fact when the base serves one.
	// The canonical release page has a `latest.json` sibling; a self-hosted
	// release server is asked for the same derivation. A manifest that is
	// present but invalid fails the check here instead of degrading to a page
	// guess. No manifest (404, HTML, transport error) is not a failure: the
	// page still answers below.
	if candidate, ok := latestManifestURL(u.manifestURL); ok {
		doc, finalURL, found, err := u.optionalDiscovery(ctx, candidate)
		if err != nil {
			return releaseDoc{}, nil, err
		}
		if found {
			return doc, finalURL, nil
		}
	}
	resp, body, err := u.getBytesResponse(ctx, u.manifestURL, maxManifestBytes, true)
	if err != nil {
		return releaseDoc{}, nil, fmt.Errorf("selfupdate: fetch release: %w", err)
	}
	doc, ok, reason, err := u.releaseDocFromResponse(body, resp.Request.URL)
	if err != nil {
		return releaseDoc{}, nil, err
	}
	if !ok {
		return releaseDoc{}, nil, fmt.Errorf("selfupdate: cannot read a release tag from %s: %s",
			redactURL(resp.Request.URL.String()), reason)
	}
	return doc, resp.Request.URL, nil
}

func (u *Updater) releaseNotes(ctx context.Context, doc releaseDoc, finalURL *url.URL) string {
	if notes := notesOf(doc); notes != "" {
		return notes
	}
	repo := doc.Repo
	if repo == "" {
		repo = repoFromURL(finalURL)
	}
	if repo == "" {
		return ""
	}
	// Only GitHub serves this structured notes endpoint, and a custom host
	// with a custom manifest supplies its notes itself. This keeps a test or a
	// self-hosted release server from making an external request.
	if !isGitHubHost(finalURL) && !isGitHubHost(mustParseURL(u.manifestURL)) {
		return ""
	}
	tag := strings.TrimSpace(doc.TagName)
	if tag == "" {
		return ""
	}
	// GitHub's release API is the only structured source for notes behind a
	// release page. It is best effort: a rate limit or an offline host must
	// not fail the check, and a custom manifest with its own notes never asks.
	notesCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	endpoint := "https://api.github.com/repos/" + repo + "/releases/tags/" + url.PathEscape(tag)
	body, err := u.getBytesDirect(notesCtx, endpoint, maxManifestBytes)
	if err != nil {
		return ""
	}
	var apiDoc releaseDoc
	if json.Unmarshal(body, &apiDoc) != nil {
		return ""
	}
	return notesOf(apiDoc)
}

func notesOf(doc releaseDoc) string {
	notes := strings.TrimSpace(doc.Notes)
	if notes == "" {
		notes = strings.TrimSpace(doc.Body)
	}
	if len(notes) > maxNotesBytes {
		notes = strings.ToValidUTF8(notes[:maxNotesBytes], "") + "\n…"
	}
	return notes
}

func releaseFromURL(u *url.URL) (tag, base string, ok bool) {
	if u == nil {
		return "", "", false
	}
	const marker = "/releases/tag/"
	i := strings.Index(u.Path, marker)
	if i < 0 {
		return "", "", false
	}
	tag = strings.TrimSuffix(strings.TrimPrefix(u.Path[i:], marker), "/")
	if tag == "" {
		return "", "", false
	}
	base = u.Scheme + "://" + u.Host + strings.TrimSuffix(u.Path[:i], "/") + "/releases/download/" + tag
	return tag, base, true
}

// releaseBaseFromManifest derives the canonical download base from the
// configured manifest URL, before a mirror prefix. That keeps asset requests
// rewritable exactly once even when the manifest redirect lands on a proxy.
func releaseBaseFromManifest(manifest, tag string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(manifest))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", false
	}
	marker := "/releases/"
	i := strings.Index(u.Path, marker)
	if i < 0 {
		return "", false
	}
	base := u.Scheme + "://" + u.Host + strings.TrimSuffix(u.Path[:i], "/") + "/releases/download/" + tag
	return base, true
}

func repoFromURL(u *url.URL) string {
	if u == nil {
		return ""
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 4 {
		return ""
	}
	for i := 2; i+1 < len(parts); i++ {
		if parts[i] == "releases" {
			return parts[i-2] + "/" + parts[i-1]
		}
	}
	return ""
}

func mustParseURL(raw string) *url.URL {
	u, _ := url.Parse(strings.TrimSpace(raw))
	return u
}

func isGitHubHost(u *url.URL) bool {
	if u == nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "github.com" || host == "api.github.com"
}

func (u *Updater) releaseAssetURL(doc releaseDoc, name string) (string, bool) {
	// A strict manifest declares its assets and their URLs. Testing only those
	// keeps a missing SHA256SUMS.txt from turning into a fabricated 404 URL.
	declaredOnly := doc.Digests != nil
	if asset, ok := assetByName(doc, name); ok && strings.TrimSpace(asset.BrowserDownloadURL) != "" {
		return asset.BrowserDownloadURL, true
	}
	if declaredOnly {
		return "", false
	}
	if doc.DownloadBase != "" {
		return strings.TrimSuffix(doc.DownloadBase, "/") + "/" + name, true
	}
	return "", false
}

func assetByName(doc releaseDoc, name string) (releaseAsset, bool) {
	for _, asset := range doc.Assets {
		if asset.Name == name {
			return asset, true
		}
	}
	return releaseAsset{}, false
}

func (u *Updater) getBytes(ctx context.Context, raw string, limit int64) ([]byte, error) {
	_, body, err := u.getBytesResponse(ctx, raw, limit, true)
	return body, err
}

func (u *Updater) getBytesDirect(ctx context.Context, raw string, limit int64) ([]byte, error) {
	_, body, err := u.getBytesResponse(ctx, raw, limit, false)
	return body, err
}

func (u *Updater) getBytesResponse(ctx context.Context, raw string, limit int64, useMirror bool) (*http.Response, []byte, error) {
	requestURL := raw
	if useMirror {
		rewritten, err := RewriteURL(raw, u.mirrorURL)
		if err != nil {
			return nil, nil, err
		}
		requestURL = rewritten
	}
	if err := ValidateDownloadURL(requestURL); err != nil {
		return nil, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", u.userAgent())
	resp, err := u.client.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", redactURL(raw), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, nil, fmt.Errorf("%s: %s", redactURL(raw), resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, nil, err
	}
	if int64(len(body)) > limit {
		return nil, nil, fmt.Errorf("selfupdate: response from %s exceeds %d bytes", redactURL(raw), limit)
	}
	return resp, body, nil
}

func (u *Updater) userAgent() string {
	version := strings.TrimSpace(u.opts.CurrentVersion)
	if version == "" {
		return "keel/selfupdate"
	}
	return "keel/" + version
}

func (u *Updater) downloadAsset(ctx context.Context, raw string, expectedSize int64) (string, string, error) {
	requestURL, err := RewriteURL(raw, u.mirrorURL)
	if err != nil {
		return "", "", err
	}
	if err := ValidateDownloadURL(requestURL); err != nil {
		return "", "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", u.userAgent())
	resp, err := u.client.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("selfupdate: download: %s: %w", redactURL(raw), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("selfupdate: download: %s: %s", redactURL(raw), resp.Status)
	}
	total := resp.ContentLength
	if total <= 0 {
		total = expectedSize
	}

	tmp, err := os.CreateTemp("", "keel-update-*.archive")
	if err != nil {
		return "", "", err
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()

	hash := sha256.New()
	writer := &progressWriter{
		dst:   io.MultiWriter(tmp, hash),
		total: total,
		report: func(received int64) {
			if u.opts.Progress == nil {
				return
			}
			u.opts.Progress(Progress{
				Received: received,
				Total:    total,
				Percent:  percentOf(received, total),
			})
		},
	}
	n, err := io.Copy(writer, io.LimitReader(resp.Body, maxArchiveBytes+1))
	if err != nil {
		return "", "", fmt.Errorf("selfupdate: download: %w", err)
	}
	if n > maxArchiveBytes {
		return "", "", fmt.Errorf("selfupdate: update archive exceeds %d bytes", maxArchiveBytes)
	}
	writer.flush(n)
	if err := tmp.Sync(); err != nil {
		return "", "", err
	}
	if err := tmp.Close(); err != nil {
		return "", "", err
	}
	ok = true
	return tmpName, hex.EncodeToString(hash.Sum(nil)), nil
}

func percentOf(received, total int64) int {
	if total <= 0 {
		return 0
	}
	percent := int(received * 100 / total)
	if percent < 0 {
		return 0
	}
	if percent > 100 {
		return 100
	}
	return percent
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func checksumFor(sums, name string) (string, error) {
	for _, line := range strings.Split(sums, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		file := strings.TrimPrefix(fields[1], "*")
		if file == name {
			if len(fields[0]) != sha256.Size*2 {
				return "", fmt.Errorf("selfupdate: invalid checksum for %s", name)
			}
			return strings.ToLower(fields[0]), nil
		}
	}
	return "", fmt.Errorf("selfupdate: SHA256SUMS.txt has no entry for %s", name)
}

func compareVersions(a, b string) (int, error) {
	pa, err := versionNumbers(a)
	if err != nil {
		return 0, err
	}
	pb, err := versionNumbers(b)
	if err != nil {
		return 0, err
	}
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x < y {
			return -1, nil
		}
		if x > y {
			return 1, nil
		}
	}
	return 0, nil
}

func versionNumbers(v string) ([]int, error) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	nums := make([]int, 0, len(parts))
	for _, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil {
			return nil, fmt.Errorf("selfupdate: invalid version %q", v)
		}
		nums = append(nums, n)
	}
	return nums, nil
}
