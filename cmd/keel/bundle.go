// Distribution assets. Three release variants share one code path:
//
//	keel        thin: the web client is embedded; the PostgreSQL runtime is
//	            downloaded on first use from the matching GitHub release,
//	            SHA-256 verified and extracted under $KEEL_HOME/runtime/<version>
//	keel-full   self-contained: the web client and pg.txz are both embedded
//	keel-lite   SQLite-only: the web client is embedded, PostgreSQL is never
//	            embedded and never downloaded
//
// A source checkout builds with only assets/README.txt and the non-gzip
// client.tar.gz placeholder; `keel start` then falls back to an external
// PostgreSQL and web/dist. The release workflow (and
// scripts/package-self-contained.sh) fills assets/web.tar.gz plus, for the full
// variant only, pgassets/pg.txz; a native release also replaces the client
// placeholder with the NSH .app tar.
//
// Assets are extracted once per version under $KEEL_HOME/runtime/<version> (or
// used in place from a .app's Contents/Resources), never from /tmp: the data
// directory and server binaries must survive a reboot and belong to the user.
// On Windows a non-ASCII KEEL_HOME uses an ASCII cache instead (runtimeRoot)
// because PostgreSQL's tools cannot bootstrap from a non-ASCII install path.
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/ulikunitz/xz"
)

//go:embed assets
var embeddedAssets embed.FS

// bundledAssets is the test seam for the non-PostgreSQL assets. Tests replace
// it with an fstest.MapFS; production always reads embeddedAssets.
var bundledAssets fs.FS = embeddedAssets

const (
	embeddedPGRoot        = "pgassets/pg.txz"
	embeddedWebArchive    = "assets/web.tar.gz"
	embeddedClientArchive = "assets/client.tar.gz"
	embeddedIcon          = "assets/icon.png"
	embeddedReadme        = "assets/README.md"
	runtimeMarker         = ".ready"
	pgRuntimeMarker       = ".pg-ready"
	clientMarker          = ".client-ready"
	// The native client archive holds the contents of client/, i.e. a
	// top-level Keel.app. The runner name is overridable at resolve time so a
	// renamed NSH binary still launches.
	nativeClientBundle = "Keel.app"
	nativeClientRunner = "Keel"
	// pgRuntimeVersion must match the asset published by release.yml as
	// keel-pg-<version>-<os>-<arch>.txz.
	pgRuntimeVersion = "18.7.0"
	// A relocatable PostgreSQL 18 tree compresses to roughly 68 MiB; the limit
	// leaves room for a larger platform build without ever buffering it in RAM.
	maxPGRuntimeArchiveBytes = 256 << 20
)

func assetInfo(name string) (fs.FileInfo, bool) {
	info, err := fs.Stat(bundledAssets, name)
	if err != nil || info.IsDir() {
		return nil, false
	}
	return info, true
}

func hasEmbeddedWeb() bool {
	info, ok := assetInfo(embeddedWebArchive)
	return ok && info.Size() > 0
}

func embeddedWebSize() int64 {
	info, ok := assetInfo(embeddedWebArchive)
	if !ok {
		return 0
	}
	return info.Size()
}

// nativeClientSignature keys the extracted native client to the embedded
// archive. The source checkout and non-darwin release targets ship a non-gzip
// placeholder, so an empty signature means "this build has no native client".
func nativeClientSignature() string {
	data, err := fs.ReadFile(bundledAssets, embeddedClientArchive)
	if err != nil || !isNativeClientArchive(data) {
		return ""
	}
	sum := sha256.Sum256(data)
	return fmt.Sprintf("%x", sum)
}

func isNativeClientArchive(data []byte) bool {
	// gzip magic. The placeholder is plain text and must never reach
	// extractWebPayload.
	return len(data) > 2 && data[0] == 0x1f && data[1] == 0x8b
}

func hasEmbeddedNativeClient() bool {
	return nativeClientSignature() != ""
}

// nativeClientExecutable resolves the NSH runner inside a payload directory
// (the one containing Keel.app). NSH names it Keel; if the packaging step
// renames it, the runner is found by scanning Contents/MacOS.
func nativeClientExecutable(payloadDir string) string {
	if payloadDir == "" {
		return ""
	}
	macOS := filepath.Join(payloadDir, nativeClientBundle, "Contents", "MacOS")
	preferred := filepath.Join(macOS, nativeClientRunner)
	if info, err := os.Stat(preferred); err == nil && info.Mode().IsRegular() {
		return preferred
	}
	entries, err := os.ReadDir(macOS)
	if err != nil {
		return ""
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		return filepath.Join(macOS, entry.Name())
	}
	return ""
}

func nativeClientPayloadDir(root string) string {
	return filepath.Join(root, "client")
}

// nativeClientAppPresent reports whether dir (the payload root, not the
// runtime root) contains the expected .app layout.
func nativeClientAppPresent(dir string) bool {
	return isDir(filepath.Join(dir, nativeClientBundle, "Contents", "MacOS"))
}

func keelHome() string {
	if home := strings.TrimSpace(os.Getenv("KEEL_HOME")); home != "" {
		return home
	}
	if dir, err := os.UserHomeDir(); err == nil {
		return filepath.Join(dir, ".keel")
	}
	return ""
}

func runtimeRoot() string {
	home := keelHome()
	if home == "" {
		return ""
	}
	root := filepath.Join(home, "runtime", version)
	if runtime.GOOS != "windows" || isASCII(root) {
		return root
	}
	// PostgreSQL's Windows tools pass their own executable and directory paths
	// through the ANSI code page. A non-ASCII runtime path makes initdb's
	// postgres bootstrap child fail with "invalid byte sequence for encoding
	// UTF8". Keep the runtime cache on an ASCII path; the database, password
	// file and logs stay under KEEL_HOME (those paths work when the runtime
	// itself is ASCII).
	if cache, err := os.UserCacheDir(); err == nil {
		fallback := filepath.Join(cache, "Keel", "runtime", version)
		if isASCII(fallback) {
			return fallback
		}
	}
	return root
}

// isASCII reports whether every byte is ASCII. It is deliberately byte-based:
// the question is whether the Windows ANSI code page can round-trip the path,
// not whether the string is valid UTF-8.
func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// installedResources returns the .app Resources directory when the running
// binary is the one inside a generated macOS app.
func installedResources() (string, bool) {
	exe, err := os.Executable()
	if err != nil {
		return "", false
	}
	return installedResourcesAt(exe)
}

// installedResourcesAt is the path-only form: `exe` is
// .../Keel.app/Contents/MacOS/keel, so Resources is its sibling under
// Contents. Keeping this separate lets the install-layout test exercise the
// real bundle tree without replacing the test process executable.
func installedResourcesAt(exe string) (string, bool) {
	macOS := filepath.Dir(exe)
	if filepath.Base(macOS) != "MacOS" {
		return "", false
	}
	resources := filepath.Join(filepath.Dir(macOS), "Resources")
	if !isDir(filepath.Join(resources, "pg")) || !isDir(filepath.Join(resources, "web")) {
		return "", false
	}
	// Resources are a snapshot from install time. A binary replaced by the
	// updater must not keep serving that snapshot: the marker binds the
	// directory to the embedded web/PostgreSQL signatures of THIS build.
	want := runtimeSignature()
	if want == "" {
		return "", false
	}
	got, err := os.ReadFile(filepath.Join(resources, ".keel-runtime"))
	if err != nil || strings.TrimSpace(string(got)) != want {
		return "", false
	}
	return resources, true
}

// runtimeSignature binds an installed Resources tree to the asset payloads of
// this binary. A mismatch makes ensureRuntime/ensureWebRuntime re-extract from
// the new binary instead of serving the previous release's web/PG/client tree.
func runtimeSignature() string {
	web := webSignature()
	pg := pgSignature()
	client := nativeClientSignature()
	if web == "" && pg == "" && client == "" {
		return ""
	}
	return web + "|" + pg + "|" + client
}

func executableDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Dir(exe)
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// pgSearchDirs is the order `pgTool` tries before PATH: an explicit
// KEEL_PG_DIR, the installed app's Resources, a pg/ beside the binary, then the
// extracted runtime of this version.
func pgSearchDirs() []string {
	var dirs []string
	if env := strings.TrimSpace(os.Getenv("KEEL_PG_DIR")); env != "" {
		dirs = append(dirs, filepath.Join(env, "bin"), env)
	}
	if res, ok := installedResources(); ok {
		dirs = append(dirs, filepath.Join(res, "pg", "bin"))
	}
	if dir := executableDir(); dir != "" {
		dirs = append(dirs, filepath.Join(dir, "pg", "bin"))
	}
	if root := runtimeRoot(); root != "" {
		dirs = append(dirs, filepath.Join(root, "pg", "bin"))
	}
	return dirs
}

func bundledWebDir() string {
	if res, ok := installedResources(); ok {
		return filepath.Join(res, "web")
	}
	if dir := executableDir(); dir != "" && isDir(filepath.Join(dir, "web")) {
		return filepath.Join(dir, "web")
	}
	if root := runtimeRoot(); root != "" && isDir(filepath.Join(root, "web")) {
		return filepath.Join(root, "web")
	}
	return ""
}

// defaultWebDir is the serve flag's default: an explicit env var, the installed
// app's web, the runtime's web, then the repository's development build.
func defaultWebDir() string {
	if dir := strings.TrimSpace(os.Getenv("KEEL_SERVE_WEB_DIR")); dir != "" {
		return dir
	}
	if dir := bundledWebDir(); dir != "" {
		return dir
	}
	return defaultServeWebDir
}

// webSignature keys the extracted web tree to this binary's embedded archive.
// A rebuild over a running install re-extracts once.
func webSignature() string {
	if !hasEmbeddedWeb() {
		return ""
	}
	return fmt.Sprintf("%s web %d", version, embeddedWebSize())
}

// pgSignature keys the extracted PostgreSQL tree to its source: an embedded
// archive or the exact release asset the thin variant downloads.
func pgSignature() string {
	switch {
	case hasEmbeddedPG():
		return fmt.Sprintf("%s pg-embedded %d", version, embeddedPGSize())
	case currentRuntimeVariant().downloadsPostgres():
		return fmt.Sprintf("%s pg-download %s %s/%s", version, pgRuntimeVersion, runtime.GOOS, runtime.GOARCH)
	default:
		return ""
	}
}

// usesBundledRuntime reports whether this binary has any bundled asset or a
// download source, i.e. whether `keel start` should prepare the runtime.
func usesBundledRuntime() bool {
	return hasEmbeddedPG() || hasEmbeddedWeb() || hasEmbeddedNativeClient() || currentRuntimeVariant().downloadsPostgres()
}

// supportsLocalPostgres reports whether this binary can provide the local
// PostgreSQL runtime (embedded or downloaded). Lite and source builds cannot.
func supportsLocalPostgres() bool {
	return currentRuntimeVariant().supportsPostgres() || hasEmbeddedPG()
}

// ensureWebRuntime extracts only the embedded web client. `keel serve` uses it
// so a release binary serves its packaged UI without forcing a PostgreSQL
// download for deployments that use an external DSN.
func ensureWebRuntime(stderr io.Writer) (string, error) {
	if res, ok := installedResources(); ok {
		return res, nil
	}
	if webSignature() == "" {
		return "", nil
	}
	root := runtimeRoot()
	if root == "" {
		return "", errors.New("cannot resolve KEEL_HOME for the runtime")
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	if err := ensureEmbeddedWeb(root, stderr); err != nil {
		return "", err
	}
	return root, nil
}

// ensureRuntime makes the bundled assets available and returns the directory
// that holds `pg/` and `web/`. It is idempotent and keyed per component, so a
// web update never re-downloads PostgreSQL and a failed web extraction never
// destroys an existing database runtime.
func ensureRuntime(stderr io.Writer) (string, error) {
	if res, ok := installedResources(); ok {
		return res, nil
	}
	if !usesBundledRuntime() {
		return "", errors.New("this build has no bundled runtime; run `keel db start` with the local PostgreSQL tools on PATH")
	}
	root := runtimeRoot()
	if root == "" {
		return "", errors.New("cannot resolve KEEL_HOME for the runtime")
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	if err := ensureEmbeddedWeb(root, stderr); err != nil {
		return "", err
	}
	if err := ensurePGRuntime(root, stderr); err != nil {
		return "", err
	}
	if err := ensureNativeClient(root, stderr); err != nil {
		return "", err
	}
	if err := copyEmbeddedFile(embeddedIcon, filepath.Join(root, "icon.png")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if err := copyEmbeddedFile(embeddedReadme, filepath.Join(root, "README.md")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	return root, nil
}

func ensureEmbeddedWeb(root string, stderr io.Writer) error {
	want := webSignature()
	if want == "" {
		return nil
	}
	marker := filepath.Join(root, runtimeMarker)
	if got, err := os.ReadFile(marker); err == nil && strings.TrimSpace(string(got)) == want && isDir(filepath.Join(root, "web")) {
		return nil
	}
	f, err := bundledAssets.Open(embeddedWebArchive)
	if err != nil {
		return fmt.Errorf("open embedded web archive: %w", err)
	}
	defer f.Close()

	tmp := root + fmt.Sprintf(".web.tmp-%d", os.Getpid())
	_ = os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return err
	}
	if err := extractWebPayload(f, tmp); err != nil {
		_ = os.RemoveAll(tmp)
		return fmt.Errorf("extract embedded web client: %w", err)
	}
	webDir := filepath.Join(root, "web")
	if err := replaceDir(tmp, webDir); err != nil {
		_ = os.RemoveAll(tmp)
		return err
	}
	if err := os.WriteFile(marker, []byte(want+"\n"), 0o600); err != nil {
		return err
	}
	if stderr != nil {
		fmt.Fprintf(stderr, "keel: web client extracted to %s (from %d embedded bytes)\n", webDir, embeddedWebSize())
	}
	return nil
}

func ensurePGRuntime(root string, stderr io.Writer) error {
	want := pgSignature()
	if want == "" {
		return nil
	}
	marker := filepath.Join(root, pgRuntimeMarker)
	if got, err := os.ReadFile(marker); err == nil && strings.TrimSpace(string(got)) == want && pgRuntimePresent(root) {
		return nil
	}
	// Reuse a tree another build already extracted for this version (for
	// example a self-contained binary replaced by the thin one).
	if pgRuntimePresent(root) {
		return os.WriteFile(marker, []byte(want+"\n"), 0o600)
	}
	if hasEmbeddedPG() {
		if err := extractEmbeddedPostgres(root); err != nil {
			return err
		}
		if stderr != nil {
			fmt.Fprintf(stderr, "keel: PostgreSQL runtime extracted to %s\n", filepath.Join(root, "pg"))
		}
	} else if currentRuntimeVariant().downloadsPostgres() {
		if err := downloadPGRuntime(root, stderr); err != nil {
			return err
		}
	} else {
		return nil
	}
	if err := os.WriteFile(marker, []byte(want+"\n"), 0o600); err != nil {
		return err
	}
	return nil
}

func pgRuntimePresent(root string) bool {
	return findPGTool(filepath.Join(root, "pg", "bin"), "initdb") != ""
}

// ensureNativeClient extracts the embedded NSH .app once per payload. It is a
// no-op on non-darwin (the release embeds a placeholder there) and on source
// builds, where the archive is not gzip.
func ensureNativeClient(root string, stderr io.Writer) error {
	if runtime.GOOS != "darwin" {
		return nil
	}
	want := nativeClientSignature()
	if want == "" {
		return nil
	}
	marker := filepath.Join(root, clientMarker)
	if got, err := os.ReadFile(marker); err == nil && strings.TrimSpace(string(got)) == want && nativeClientAppPresent(nativeClientPayloadDir(root)) {
		return nil
	}
	data, err := fs.ReadFile(bundledAssets, embeddedClientArchive)
	if err != nil {
		return fmt.Errorf("open embedded native client archive: %w", err)
	}
	tmp := root + fmt.Sprintf(".client.tmp-%d", os.Getpid())
	_ = os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return err
	}
	if err := extractWebPayload(bytes.NewReader(data), tmp); err != nil {
		_ = os.RemoveAll(tmp)
		return fmt.Errorf("extract embedded native client: %w", err)
	}
	if !nativeClientAppPresent(tmp) {
		_ = os.RemoveAll(tmp)
		return fmt.Errorf("embedded native client has no %s/Contents/MacOS layout", nativeClientBundle)
	}
	if exe := nativeClientExecutable(tmp); exe != "" {
		_ = os.Chmod(exe, 0o755)
	}
	clientDir := nativeClientPayloadDir(root)
	if err := replaceDir(tmp, clientDir); err != nil {
		_ = os.RemoveAll(tmp)
		return err
	}
	if err := os.WriteFile(marker, []byte(want+"\n"), 0o600); err != nil {
		return err
	}
	if stderr != nil {
		fmt.Fprintf(stderr, "keel: native client extracted to %s\n", clientDir)
	}
	return nil
}

func extractEmbeddedPostgres(root string) error {
	tmp := root + fmt.Sprintf(".pg.tmp-%d", os.Getpid())
	_ = os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return err
	}
	if err := extractPostgres(filepath.Join(tmp, "pg")); err != nil {
		_ = os.RemoveAll(tmp)
		return err
	}
	if err := replaceDir(filepath.Join(tmp, "pg"), filepath.Join(root, "pg")); err != nil {
		_ = os.RemoveAll(tmp)
		return err
	}
	_ = os.RemoveAll(tmp)
	return nil
}

// pgRuntimeAssetName is the separately published PostgreSQL archive the thin
// variant downloads. It is published for every release target by release.yml.
func pgRuntimeAssetName() (string, error) {
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "darwin/arm64", "darwin/amd64", "linux/amd64", "linux/arm64", "windows/amd64":
	default:
		return "", fmt.Errorf("no PostgreSQL runtime is published for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	return fmt.Sprintf("keel-pg-%s-%s-%s.txz", pgRuntimeVersion, runtime.GOOS, runtime.GOARCH), nil
}

func downloadPGRuntime(root string, stderr io.Writer) error {
	asset, err := pgRuntimeAssetName()
	if err != nil {
		return err
	}
	tag := "v" + version
	sumsURL := releaseAssetURLFor(tag, "SHA256SUMS.txt")
	assetURL := releaseAssetURLFor(tag, asset)
	if stderr != nil {
		fmt.Fprintf(stderr, "keel: downloading PostgreSQL %s runtime %s\n", pgRuntimeVersion, asset)
	}
	if err := downloadPGRuntimeFrom(root, asset, assetURL, sumsURL); err != nil {
		return err
	}
	if stderr != nil {
		fmt.Fprintf(stderr, "keel: PostgreSQL runtime ready at %s\n", filepath.Join(root, "pg"))
	}
	return nil
}

// downloadPGRuntimeFrom is the network-facing half, separated from the release
// URL construction so a test can point it at an httptest server.
func downloadPGRuntimeFrom(root, asset, assetURL, sumsURL string) error {
	sums, err := fetch(sumsURL)
	if err != nil {
		return fmt.Errorf("download PostgreSQL checksums: %w (set KEEL_DOWNLOAD_MIRROR or KEEL_GH_PROXY to use a mirror)", err)
	}
	want, err := checksumFor(string(sums), asset)
	if err != nil {
		return fmt.Errorf("release checksums: %w", err)
	}

	tmp := root + fmt.Sprintf(".pg.tmp-%d", os.Getpid())
	_ = os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return err
	}
	archive := filepath.Join(tmp, asset)
	if _, err := downloadToFile(assetURL, archive, maxPGRuntimeArchiveBytes); err != nil {
		_ = os.RemoveAll(tmp)
		return fmt.Errorf("download PostgreSQL runtime: %w (set KEEL_DOWNLOAD_MIRROR or KEEL_GH_PROXY to use a mirror)", err)
	}
	got, err := fileSHA256(archive)
	if err != nil {
		_ = os.RemoveAll(tmp)
		return err
	}
	if got != want {
		_ = os.RemoveAll(tmp)
		return fmt.Errorf("checksum mismatch for %s: got %s, want %s", asset, got, want)
	}
	f, err := os.Open(archive)
	if err != nil {
		_ = os.RemoveAll(tmp)
		return err
	}
	xr, err := xz.NewReader(f)
	if err != nil {
		_ = f.Close()
		_ = os.RemoveAll(tmp)
		return fmt.Errorf("read PostgreSQL runtime archive: %w", err)
	}
	if err := extractTar(xr, filepath.Join(tmp, "pg")); err != nil {
		_ = f.Close()
		_ = os.RemoveAll(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.RemoveAll(tmp)
		return err
	}
	if err := replaceDir(filepath.Join(tmp, "pg"), filepath.Join(root, "pg")); err != nil {
		_ = os.RemoveAll(tmp)
		return err
	}
	_ = os.RemoveAll(tmp)
	return nil
}

func extractPostgres(dst string) error {
	f, err := openEmbeddedPG()
	if err != nil {
		return err
	}
	defer f.Close()
	xr, err := xz.NewReader(f)
	if err != nil {
		return fmt.Errorf("read bundled PostgreSQL: %w", err)
	}
	return extractTar(xr, dst)
}

func extractWebPayload(r io.Reader, dst string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return fmt.Errorf("read embedded web archive: %w", err)
	}
	defer gz.Close()
	return extractTar(gz, dst)
}

func extractTar(r io.Reader, dst string) error {
	tr := tar.NewReader(r)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read archive: %w", err)
		}
		name := filepath.Clean(hdr.Name)
		if name == "." || name == "" {
			continue
		}
		if filepath.IsAbs(name) || strings.HasPrefix(name, ".."+string(os.PathSeparator)) || name == ".." {
			return fmt.Errorf("archive has an unsafe path %q", hdr.Name)
		}
		target := filepath.Join(dst, name)
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, hdr.FileInfo().Mode().Perm())
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				_ = out.Close()
				return err
			}
			if err := out.Close(); err != nil {
				return err
			}
		case tar.TypeSymlink:
			if !safeArchiveLink(dst, hdr.Linkname) {
				return fmt.Errorf("archive has an unsafe symlink target %q", hdr.Linkname)
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.Remove(target)
			if err := os.Symlink(hdr.Linkname, target); err != nil {
				return err
			}
		case tar.TypeLink:
			link := filepath.Clean(hdr.Linkname)
			if filepath.IsAbs(link) || link == ".." || strings.HasPrefix(link, ".."+string(os.PathSeparator)) {
				return fmt.Errorf("archive has an unsafe hardlink target %q", hdr.Linkname)
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			if err := os.Link(filepath.Join(dst, link), target); err != nil {
				return err
			}
		default:
			// Character/block devices and FIFOs are not part of a PostgreSQL
			// runtime or a web build; skipping them is safer than trying to
			// create them.
		}
	}
}

// replaceDir installs src as dst without destroying the old tree before the
// new one is known to be renameable. Windows cannot rename over an existing
// directory, so the old tree is moved aside first; a failed install restores
// it. A running file lock (Windows PostgreSQL binaries) leaves the old tree in
// place and returns the error instead of deleting it.
func replaceDir(src, dst string) error {
	backup := fmt.Sprintf("%s.old-%d", dst, os.Getpid())
	_ = os.RemoveAll(backup)
	moved := false
	if _, err := os.Stat(dst); err == nil {
		if err := os.Rename(dst, backup); err != nil {
			return fmt.Errorf("move old runtime aside: %w", err)
		}
		moved = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Rename(src, dst); err != nil {
		if moved {
			_ = os.Rename(backup, dst)
		}
		return fmt.Errorf("install runtime: %w", err)
	}
	if moved {
		_ = os.RemoveAll(backup)
	}
	return nil
}

func safeArchiveLink(dst, link string) bool {
	if filepath.IsAbs(link) || strings.HasPrefix(link, "/") || strings.HasPrefix(link, `\`) {
		return false
	}
	target := filepath.Clean(filepath.Join(dst, link))
	rel, err := filepath.Rel(dst, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

func copyEmbeddedFile(name, dst string) error {
	data, err := fs.ReadFile(bundledAssets, name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o644)
}

// copyTree copies a directory tree (used when an installed app is made from a
// runtime that was already extracted).
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if entry.Type()&os.ModeSymlink != 0 {
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			_ = os.Remove(target)
			return os.Symlink(link, target)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode().Perm())
	})
}
