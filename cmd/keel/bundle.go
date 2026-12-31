// Distribution assets for the single `keel` product binary. The release
// workflow fills assets/web.tar.gz (the compressed web client) and, per
// platform, assets/client.tar.gz (a gzip tar of Keel.app on darwin) or
// assets/client.zip (the NSH Windows app directory). It embeds no external
// database runtime: liustack/sqlite is the only engine (issue #749 removed
// PostgreSQL), and the local product starts a SQLite mount under KEEL_HOME.
//
// A source checkout builds with no runtime assets at all; `keel start` then
// falls back to web/dist and the local SQLite mount.
//
// Assets are extracted once per version under $KEEL_HOME/runtime/<version> (or
// used in place from a .app's Contents/Resources), never from /tmp: the data
// directory and server binaries must survive a reboot and belong to the user.
// On Windows a non-ASCII KEEL_HOME uses an ASCII cache instead (runtimeRoot)
// so native tooling never receives an ANSI-mangled runtime path.
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

//go:embed assets
var embeddedAssets embed.FS

// bundledAssets is the test seam for the packaged assets. Tests replace it with
// an fstest.MapFS; production always reads embeddedAssets.
var bundledAssets fs.FS = embeddedAssets

const (
	embeddedWebArchive           = "assets/web.tar.gz"
	embeddedClientArchive        = "assets/client.tar.gz"
	embeddedWindowsClientArchive = "assets/client.zip"
	embeddedIcon                 = "assets/icon.png"
	embeddedICNS                 = "assets/icon.icns"
	embeddedReadme               = "assets/README.md"
	runtimeMarker                = ".ready"
	clientMarker                 = ".client-ready"
	// The native client payload holds the contents of client/. macOS keeps the
	// NSH .app (a top-level Keel.app); Windows keeps the app directory with
	// Keel.exe at its root. The runner name is overridable at resolve time so a
	// renamed NSH binary still launches.
	nativeClientBundle        = "Keel.app"
	nativeClientRunner        = "Keel"
	nativeClientWindowsRunner = "Keel.exe"
	// assetStem is the only release asset and binary name. There are no
	// keel-full/keel-lite variants any more.
	assetStem = "keel"
)

// binaryName is the executable name inside a platform archive.
func binaryName() string {
	name := assetStem
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}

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

// nativeClientTarget describes the native client payload for one operating
// system. Only darwin and windows embed one; source builds and other release
// targets have no payload and keep the browser/TUI path.
type nativeClientTarget struct {
	goos    string
	archive string
	bundle  string // macOS .app directory; empty on Windows
	runner  string // preferred runner name inside the payload
}

func nativeClientTargetFor(goos string) (nativeClientTarget, bool) {
	switch goos {
	case "darwin":
		return nativeClientTarget{
			goos:    goos,
			archive: embeddedClientArchive,
			bundle:  nativeClientBundle,
			runner:  nativeClientRunner,
		}, true
	case "windows":
		return nativeClientTarget{
			goos:    goos,
			archive: embeddedWindowsClientArchive,
			runner:  nativeClientWindowsRunner,
		}, true
	default:
		return nativeClientTarget{}, false
	}
}

// nativeClientSignature keys the extracted native client to the embedded
// archive. A missing archive (source checkout) or a non-archive placeholder
// yields an empty signature, meaning "this build has no native client".
func nativeClientSignature() string {
	return nativeClientSignatureFor(runtime.GOOS)
}

func nativeClientSignatureFor(goos string) string {
	target, ok := nativeClientTargetFor(goos)
	if !ok {
		return ""
	}
	data, err := fs.ReadFile(bundledAssets, target.archive)
	if err != nil || !isNativeClientArchive(target.goos, data) {
		return ""
	}
	sum := sha256.Sum256(data)
	return fmt.Sprintf("%x", sum)
}

// isNativeClientArchive checks the OS archive's magic. The placeholder text
// used on platforms without a native client must never reach an extractor.
func isNativeClientArchive(goos string, data []byte) bool {
	switch goos {
	case "darwin":
		return len(data) > 2 && data[0] == 0x1f && data[1] == 0x8b
	case "windows":
		// A non-empty ZIP starts with PK\x03\x04; an empty one with PK\x05\x06
		// (which later fails the layout check with a readable error).
		return len(data) >= 4 && data[0] == 'P' && data[1] == 'K' &&
			((data[2] == 0x03 && data[3] == 0x04) || (data[2] == 0x05 && data[3] == 0x06))
	default:
		return false
	}
}

func hasEmbeddedNativeClient() bool {
	return nativeClientSignature() != ""
}

// nativeClientExecutable resolves the NSH runner inside a payload directory
// (the one containing Keel.app or Keel.exe). On macOS NSH names it Keel; on
// Windows Keel.exe. A renamed runner is found by scanning the expected
// directory, so repackaging does not silently fall back to the browser.
func nativeClientExecutable(payloadDir string) string {
	return nativeClientExecutableFor(runtime.GOOS, payloadDir)
}

func nativeClientExecutableFor(goos, payloadDir string) string {
	target, ok := nativeClientTargetFor(goos)
	if !ok || payloadDir == "" {
		return ""
	}
	if target.goos == "windows" {
		preferred := filepath.Join(payloadDir, target.runner)
		if isRegularFile(preferred) {
			return preferred
		}
		entries, err := os.ReadDir(payloadDir)
		if err != nil {
			return ""
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".exe") {
				continue
			}
			info, err := entry.Info()
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			return filepath.Join(payloadDir, entry.Name())
		}
		return ""
	}
	macOS := filepath.Join(payloadDir, target.bundle, "Contents", "MacOS")
	preferred := filepath.Join(macOS, target.runner)
	if isRegularFile(preferred) {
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

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func nativeClientPayloadDir(root string) string {
	return filepath.Join(root, "client")
}

// nativeClientAppPresent reports whether dir (the payload root, not the
// runtime root) contains the expected native layout.
func nativeClientAppPresent(dir string) bool {
	return nativeClientAppPresentFor(runtime.GOOS, dir)
}

func nativeClientAppPresentFor(goos, dir string) bool {
	target, ok := nativeClientTargetFor(goos)
	if !ok {
		return false
	}
	if target.goos == "windows" {
		// The marker, not a directory listing, is the reuse authority; still
		// require the runner so a partially removed tree re-extracts.
		return nativeClientExecutableFor(goos, dir) != ""
	}
	return isDir(filepath.Join(dir, target.bundle, "Contents", "MacOS"))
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
	// Native tooling on Windows passes its own executable and directory paths
	// through the ANSI code page. Keep the runtime cache on an ASCII path; the
	// SQLite database and tenant files stay under KEEL_HOME, which the mount
	// layer passes as UTF-8.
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
	if !isDir(filepath.Join(resources, "web")) {
		return "", false
	}
	// Resources are a snapshot from install time. A binary replaced by the
	// updater must not keep serving that snapshot: the marker binds the
	// directory to the embedded web/native-client signatures of THIS build.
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
// the new binary instead of serving the previous release's web/client tree.
func runtimeSignature() string {
	web := webSignature()
	client := nativeClientSignature()
	if web == "" && client == "" {
		return ""
	}
	return web + "|" + client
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

// hasInstallableAssets is the `keel install` gate: a desktop app needs the
// packaged web client. SQLite is compiled into the release binary; PostgreSQL
// is never a local runtime dependency.
func hasInstallableAssets() bool {
	return hasEmbeddedWeb()
}

// ensureWebRuntime extracts only the embedded web client. `keel serve` uses it
// so a release binary serves its packaged UI without preparing the native
// client.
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

// ensureRuntime makes the packaged assets available and returns the directory
// that holds `web/` and `client/`. It is idempotent and keyed per component, so
// a web update never re-extracts the native client and a failed web extraction
// never destroys an existing client. A source checkout (no embedded assets)
// returns "" and lets the caller fall back to web/dist.
func ensureRuntime(stderr io.Writer) (string, error) {
	if res, ok := installedResources(); ok {
		return res, nil
	}
	if !hasEmbeddedWeb() && !hasEmbeddedNativeClient() {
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
	if err := ensureNativeClient(root, stderr); err != nil {
		return "", err
	}
	if err := copyEmbeddedFile(embeddedIcon, filepath.Join(root, "icon.png")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if err := copyEmbeddedFile(embeddedICNS, filepath.Join(root, "icon.icns")); err != nil && !errors.Is(err, fs.ErrNotExist) {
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
		// A rollback-promotion warning is not an install failure: the new tree
		// is in place, so report it and keep going (the marker is what makes the
		// next start skip the extraction).
		if !isInstallSucceededWarning(err) {
			_ = os.RemoveAll(tmp)
			return err
		}
		writeInstallWarning(stderr, err)
	}
	if err := os.WriteFile(marker, []byte(want+"\n"), 0o600); err != nil {
		return err
	}
	if stderr != nil {
		fmt.Fprintf(stderr, "keel: web client extracted to %s (from %d embedded bytes)\n", webDir, embeddedWebSize())
	}
	return nil
}

// ensureNativeClient extracts the embedded NSH client once per payload. It is
// a no-op on targets without an embedded client (Linux, source builds).
func ensureNativeClient(root string, stderr io.Writer) error {
	return ensureNativeClientFor(runtime.GOOS, root, stderr)
}

func ensureNativeClientFor(goos, root string, stderr io.Writer) error {
	target, ok := nativeClientTargetFor(goos)
	if !ok {
		return nil
	}
	want := nativeClientSignatureFor(goos)
	if want == "" {
		return nil
	}
	marker := filepath.Join(root, clientMarker)
	if got, err := os.ReadFile(marker); err == nil && strings.TrimSpace(string(got)) == want && nativeClientAppPresentFor(goos, nativeClientPayloadDir(root)) {
		return nil
	}
	data, err := fs.ReadFile(bundledAssets, target.archive)
	if err != nil {
		return fmt.Errorf("open embedded native client archive: %w", err)
	}
	tmp := root + fmt.Sprintf(".client.tmp-%d", os.Getpid())
	_ = os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return err
	}
	if err := extractNativeClientPayload(target, data, tmp); err != nil {
		_ = os.RemoveAll(tmp)
		return fmt.Errorf("extract embedded native client: %w", err)
	}
	if !nativeClientAppPresentFor(goos, tmp) {
		_ = os.RemoveAll(tmp)
		return fmt.Errorf("embedded native client has no %s", nativeClientLayoutHint(target))
	}
	exe := nativeClientExecutableFor(goos, tmp)
	if exe == "" {
		_ = os.RemoveAll(tmp)
		return fmt.Errorf("embedded native client has no %s", nativeClientLayoutHint(target))
	}
	_ = os.Chmod(exe, 0o755)
	clientDir := nativeClientPayloadDir(root)
	if err := replaceDir(tmp, clientDir); err != nil {
		if !isInstallSucceededWarning(err) {
			_ = os.RemoveAll(tmp)
			return err
		}
		writeInstallWarning(stderr, err)
	}
	if err := os.WriteFile(marker, []byte(want+"\n"), 0o600); err != nil {
		return err
	}
	if stderr != nil {
		fmt.Fprintf(stderr, "keel: native client extracted to %s\n", clientDir)
	}
	return nil
}

func nativeClientLayoutHint(target nativeClientTarget) string {
	if target.goos == "windows" {
		return target.runner + " runner"
	}
	return target.bundle + "/Contents/MacOS layout"
}

func extractNativeClientPayload(target nativeClientTarget, data []byte, dst string) error {
	switch target.goos {
	case "darwin":
		return extractWebPayload(bytes.NewReader(data), dst)
	case "windows":
		return extractNativeClientZip(data, dst)
	default:
		return fmt.Errorf("no native client extractor for %s", target.goos)
	}
}

// extractNativeClientZip unpacks the NSH Windows app directory. ZIP names use
// forward slashes; backslashes and drive prefixes are refused because they are
// path separators or drive syntax on the target even though they are literal
// bytes in the archive.
func extractNativeClientZip(data []byte, dst string) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf("read embedded native client zip: %w", err)
	}
	for _, entry := range zr.File {
		name, err := safeZipEntryName(entry.Name)
		if err != nil {
			return err
		}
		mode := entry.Mode()
		if mode&os.ModeSymlink != 0 {
			return fmt.Errorf("native client zip has a symlink entry %q", entry.Name)
		}
		target := filepath.Join(dst, name)
		if entry.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if !mode.IsRegular() {
			return fmt.Errorf("native client zip has an unsupported entry %q", entry.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		perm := mode.Perm()
		if perm == 0 {
			perm = 0o644
		}
		rc, err := entry.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, perm)
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		closeErr := rc.Close()
		writeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		if writeErr != nil {
			return writeErr
		}
	}
	return nil
}

// safeZipEntryName rejects absolute, traversal, drive/UNC and empty names and
// returns the entry path relative to the extraction root.
func safeZipEntryName(name string) (string, error) {
	if name == "" {
		return "", fmt.Errorf("native client zip has an empty entry name")
	}
	if strings.ContainsAny(name, `\:`) {
		return "", fmt.Errorf("native client zip has an unsafe path %q", name)
	}
	if path.IsAbs(name) {
		return "", fmt.Errorf("native client zip has an unsafe path %q", name)
	}
	clean := path.Clean(name)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("native client zip has an unsafe path %q", name)
	}
	return filepath.FromSlash(clean), nil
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
			// Character/block devices and FIFOs are not part of a web build or a
			// native client payload; skipping them is safer than trying to
			// create them.
		}
	}
}

// Test seams for the runtime directory swap. Production uses the OS rename,
// the platform holder scan and the retry policy below; tests inject a failing
// rename (a fake Windows lock) without needing a real Windows machine.
var (
	renameDir         = os.Rename
	renameDirAttempts = 8
	renameDirDelay    = 250 * time.Millisecond
	// runtimeDirHolders names the processes that hold a directory open. On
	// Windows it is the pid + image path diagnostic; on other platforms a
	// rename never fails because a file is open, so it reports nothing.
	runtimeDirHolders = holdersOfRuntimeDir
	// isRuntimeLockErr decides whether a rename failure is worth retrying.
	isRuntimeLockErr = platformRuntimeLockErr
)

// runtimeLockedError is the diagnosable form of "the old runtime could not be
// moved aside". It names the directory, the rename target and, where the
// platform can tell, the process holding the file. The old tree is left in
// place (never deleted) so the caller can retry or roll back.
type runtimeLockedError struct {
	Path    string
	Target  string
	Err     error
	Holders []runtimeDirHolder
}

func (e *runtimeLockedError) Error() string {
	detail := ""
	if len(e.Holders) > 0 {
		parts := make([]string, 0, len(e.Holders))
		for _, holder := range e.Holders {
			parts = append(parts, fmt.Sprintf("pid %d holds %s", holder.PID, holder.Path))
		}
		detail = "; " + strings.Join(parts, ", ")
	}
	return fmt.Sprintf("move old runtime aside: rename %s to %s: %v%s", e.Path, e.Target, e.Err, detail)
}

func (e *runtimeLockedError) Unwrap() error { return e.Err }

// runtimeDirHolder is one process keeping a file under the runtime directory
// open. Path is the held file (an image path on Windows); PID is its process.
type runtimeDirHolder struct {
	PID  int
	Path string
}

// replaceDir installs src as dst without destroying the old tree before the
// new one is known to be renameable. The replaced tree is moved aside first
// (Windows cannot rename over an existing directory); it stays at
// <dst>.previous for rollback, and a failed install rename restores it. A
// running file lock is retried briefly (a client may still be exiting); a
// persistent one is reported with the holding pids and leaves both trees in
// place. See moveAsideDir.
func replaceDir(src, dst string) error {
	backup, err := moveAsideDir(dst)
	if err != nil {
		return err
	}
	if err := renameDir(src, dst); err != nil {
		if backup != "" {
			if restoreErr := renameDir(backup, dst); restoreErr != nil {
				return fmt.Errorf("install runtime: %w (the previous runtime is still at %s; restoring it failed: %v; free that path and move it back, or close the process named above and run `keel start` again)",
					err, backup, restoreErr)
			}
		}
		return fmt.Errorf("install runtime: %w", err)
	}
	if backup == "" {
		return nil
	}
	// The new tree is installed, so the previous generation is the rollback
	// target: promote it to <dst>.previous, replacing the older generation
	// only now (it was kept untouched while the install could still fail).
	//
	// A failure here is NOT an install failure: the new tree is already in
	// place and correct, and turning a rollback-bookkeeping problem into a
	// "install failed" exit would leave the runtime marker unwritten and send
	// the reader chasing a working install. The older generation is reported
	// through the returned warning instead, and the backup stays where it is.
	previous := dst + ".previous"
	var warning error
	if err := os.RemoveAll(previous); err != nil {
		warning = fmt.Errorf("installed %s, but the previous rollback tree %s could not be replaced: %w (the earlier runtime is still at %s)",
			dst, previous, err, backup)
	} else if err := renameDir(backup, previous); err != nil {
		warning = fmt.Errorf("installed %s, but the rollback tree %s could not be moved to %s: %w (the earlier runtime is still at %s)",
			dst, backup, previous, err, backup)
	}
	return warning
}

// installSucceededWarning marks a replaceDir error that describes a problem
// AFTER the new tree was installed (rollback bookkeeping). Its message always
// begins with "installed "; the new runtime is usable and the caller must not
// treat it as a failed install.
const installSucceededWarning = "installed "

// isInstallSucceededWarning reports whether err is a post-install warning.
func isInstallSucceededWarning(err error) bool {
	return err != nil && strings.HasPrefix(err.Error(), installSucceededWarning)
}

// writeInstallWarning reports a non-fatal install warning when a writer exists.
func writeInstallWarning(stderr io.Writer, err error) {
	if stderr == nil || err == nil {
		return
	}
	fmt.Fprintf(stderr, "keel: warning: %v\n", err)
}

// moveAsideDir renames dst out of the way so the new tree can take its place.
// It returns the path the old tree now lives at ("" when dst does not exist).
//
// It never deletes anything: the previous generation at <dst>.previous is a
// separate tree that replaceDir promotes only after the new tree is installed,
// and the moved tree itself is the backup replaceDir restores on failure. The
// target is a unique per-process name, never <dst>.previous: renaming onto an
// existing non-empty directory fails with ENOTEMPTY/EEXIST on every platform,
// and that failure would masquerade as a file lock.
//
// The rename is retried only when the platform reports a file lock: a native
// client that is still exiting keeps the directory open for a moment, and the
// bounded retry rides that out. On final failure the error names the directory,
// the rename target and the holding processes, and the old tree is untouched.
func moveAsideDir(dst string) (string, error) {
	if _, err := os.Stat(dst); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	// Pick a name that does not exist yet. The pid alone is almost always free,
	// but a recycled pid (or a leftover from an interrupted run of the same
	// number) must not make the move fail as if the tree were locked: an
	// existing target is not a lock, so the name is retried with a counter.
	base := fmt.Sprintf("%s.old-%d", dst, os.Getpid())
	fallback := base
	for i := 1; ; i++ {
		_, err := os.Lstat(fallback)
		if errors.Is(err, os.ErrNotExist) {
			break
		}
		if err != nil {
			// Not "absent" and not "occupied": the errno is real (permission,
			// I/O, a path component that is not a directory) and no amount of
			// renaming will fix it. Report it instead of spinning.
			return "", fmt.Errorf("move old runtime aside: probe %s: %w", fallback, err)
		}
		if i > 1000 {
			return "", fmt.Errorf("move old runtime aside: no free temporary name near %s (1000 names are all occupied)", base)
		}
		fallback = fmt.Sprintf("%s-%d", base, i)
	}
	var lastErr error
	for attempt := 1; attempt <= renameDirAttempts; attempt++ {
		err := renameDir(dst, fallback)
		if err == nil {
			// Sweep leftovers from interrupted upgrades of OTHER pids. A
			// leftover of this pid cannot exist (the rename above just
			// consumed its name), and the tree we just moved is excluded
			// explicitly so a glob pattern can never re-delete it.
			_ = sweepStaleMovedTrees(dst, fallback)
			return fallback, nil
		}
		lastErr = err
		if !isRuntimeLockErr(err) || attempt == renameDirAttempts {
			break
		}
		time.Sleep(renameDirDelay)
	}
	return "", &runtimeLockedError{
		Path:    dst,
		Target:  fallback,
		Err:     lastErr,
		Holders: runtimeDirHolders(dst),
	}
}

// sweepStaleMovedTrees removes per-pid backups left by an interrupted upgrade
// that are not the tree just moved. Those have no marker and cannot be
// promoted, so they are garbage; the live backup is never a candidate.
func sweepStaleMovedTrees(dst, keep string) error {
	leftovers, err := filepath.Glob(dst + ".old-*")
	if err != nil {
		return err
	}
	for _, leftover := range leftovers {
		if leftover == keep {
			continue
		}
		_ = os.RemoveAll(leftover)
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
