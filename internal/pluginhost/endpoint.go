package pluginhost

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/jixoai/keel/internal/pluginregistry"
)

const (
	rendezvousFileName = "plugin.json"
	tokenFileName      = "token"
	socketFileName     = "plugin.sock"
	lockFileName       = "plugin.lock"

	// maxUnixSocketPath leaves room for the trailing NUL on the strictest
	// supported Unix (macOS allows 104 bytes including the terminator).
	maxUnixSocketPath = 100
)

// Endpoint is a resolved local transport address. Network is "unix" on Unix
// and "tcp" on Windows; Address is the socket path or 127.0.0.1:port.
type Endpoint struct {
	Network string `json:"network"`
	Address string `json:"address"`
}

// IsZero reports whether the endpoint is unset.
func (e Endpoint) IsZero() bool { return e.Network == "" || e.Address == "" }

// String renders the endpoint for errors.
func (e Endpoint) String() string {
	if e.IsZero() {
		return "<no endpoint>"
	}
	return e.Network + "://" + e.Address
}

// Validate refuses an endpoint this package cannot dial/listen on. TCP
// endpoints must be loopback: the plugin protocol is local and must not send
// its token to a remote host.
func (e Endpoint) Validate() error {
	switch e.Network {
	case "unix":
	case "tcp":
		host, _, err := net.SplitHostPort(e.Address)
		if err != nil {
			return fmt.Errorf("pluginhost: tcp endpoint %q is not host:port: %w", e.Address, err)
		}
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() {
			return fmt.Errorf("pluginhost: tcp endpoint %q is not loopback", e.Address)
		}
	default:
		return fmt.Errorf("pluginhost: endpoint network %q is not unix or tcp", e.Network)
	}
	if strings.TrimSpace(e.Address) == "" {
		return fmt.Errorf("pluginhost: endpoint %q has no address", e.Network)
	}
	return nil
}

// rendezvousRecord is the private description a plugin publishes. RunID is the
// per-launch nonce; cleanup and adoption compare it so one process never
// deletes or adopts another process's endpoint.
type rendezvousRecord struct {
	Endpoint Endpoint `json:"endpoint"`
	RunID    string   `json:"run_id"`
	PID      int      `json:"pid"`
}

func pluginDir(stateDir, pluginID string) string {
	return filepath.Join(stateDir, pluginID)
}

func rendezvousPath(stateDir, pluginID string) string {
	return filepath.Join(pluginDir(stateDir, pluginID), rendezvousFileName)
}

func tokenPath(stateDir, pluginID string) string {
	return filepath.Join(pluginDir(stateDir, pluginID), tokenFileName)
}

func lockPath(stateDir, pluginID string) string {
	return filepath.Join(pluginDir(stateDir, pluginID), lockFileName)
}

// PluginDir returns the private state directory for one plugin. It is the
// stable path a daemon-owned supervisor and a dial-only kernel session both
// derive from the same StateDir + manifest id.
func PluginDir(stateDir, pluginID string) (string, error) {
	if strings.TrimSpace(stateDir) == "" {
		return "", errors.New("pluginhost: a state directory is required")
	}
	if err := pluginregistry.ValidateID(pluginID); err != nil {
		return "", err
	}
	return pluginDir(stateDir, pluginID), nil
}

// RendezvousFile returns the endpoint file a plugin publishes.
func RendezvousFile(stateDir, pluginID string) (string, error) {
	dir, err := PluginDir(stateDir, pluginID)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, rendezvousFileName), nil
}

// TokenFile returns the per-launch token file for one plugin.
func TokenFile(stateDir, pluginID string) (string, error) {
	dir, err := PluginDir(stateDir, pluginID)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, tokenFileName), nil
}

// ReadRendezvous reads the endpoint a plugin published.
func ReadRendezvous(path string) (Endpoint, error) {
	record, err := readRendezvousRecord(path)
	if err != nil {
		return Endpoint{}, err
	}
	return record.Endpoint, nil
}

// ReadPluginEndpoint reads the endpoint for a plugin id under stateDir.
func ReadPluginEndpoint(stateDir, pluginID string) (Endpoint, error) {
	path, err := RendezvousFile(stateDir, pluginID)
	if err != nil {
		return Endpoint{}, err
	}
	return ReadRendezvous(path)
}

// ReadPluginToken reads the per-launch token for a plugin id under stateDir.
// It is exported for a daemon-owned supervisor; the token is not a substitute
// for the state-directory permissions.
func ReadPluginToken(stateDir, pluginID string) (string, error) {
	path, err := TokenFile(stateDir, pluginID)
	if err != nil {
		return "", err
	}
	return readToken(path)
}

func readRendezvousRecord(path string) (rendezvousRecord, error) {
	data, err := readFileNoSymlink(path)
	if err != nil {
		return rendezvousRecord{}, fmt.Errorf("pluginhost: read rendezvous: %w", err)
	}
	var record rendezvousRecord
	if err := json.Unmarshal(data, &record); err != nil {
		return rendezvousRecord{}, fmt.Errorf("pluginhost: decode rendezvous: %w", err)
	}
	if err := record.Endpoint.Validate(); err != nil {
		return rendezvousRecord{}, err
	}
	if record.RunID == "" {
		return rendezvousRecord{}, errors.New("pluginhost: rendezvous has no run id")
	}
	if record.PID <= 0 {
		return rendezvousRecord{}, errors.New("pluginhost: rendezvous has no process id")
	}
	return record, nil
}

func writeRendezvous(path string, endpoint Endpoint, runID string, pid int) error {
	if err := endpoint.Validate(); err != nil {
		return err
	}
	if runID == "" {
		return errors.New("pluginhost: rendezvous needs a run id")
	}
	if pid <= 0 {
		return errors.New("pluginhost: rendezvous needs a process id")
	}
	data, err := json.Marshal(rendezvousRecord{Endpoint: endpoint, RunID: runID, PID: pid})
	if err != nil {
		return fmt.Errorf("pluginhost: encode rendezvous: %w", err)
	}
	if err := writeFileAtomic(path, data, 0o600); err != nil {
		return fmt.Errorf("pluginhost: write rendezvous: %w", err)
	}
	return nil
}

// listenLocal binds the endpoint for this platform. The caller must close the
// listener and remove socketPath (when non-empty) on shutdown.
func listenLocal(rendezvous string) (net.Listener, Endpoint, string, error) {
	dir := filepath.Dir(rendezvous)
	if err := ensureSecureDir(dir); err != nil {
		return nil, Endpoint{}, "", err
	}
	if runtime.GOOS == "windows" {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, Endpoint{}, "", fmt.Errorf("pluginhost: listen on loopback: %w", err)
		}
		endpoint := Endpoint{Network: "tcp", Address: listener.Addr().String()}
		return listener, endpoint, "", nil
	}
	socket := filepath.Join(dir, socketFileName)
	if len(socket) > maxUnixSocketPath {
		// Unix socket paths are short; a deep test/temp state directory would
		// otherwise fail with "invalid argument". The rendezvous file still
		// carries the real path, so reconnect keeps working.
		socket = filepath.Join(os.TempDir(), "keel-"+shortHash(rendezvous)+".sock")
	}
	if err := removeSocketIfStale(socket); err != nil {
		return nil, Endpoint{}, "", err
	}
	listener, err := net.Listen("unix", socket)
	if err != nil {
		return nil, Endpoint{}, "", fmt.Errorf("pluginhost: listen on unix socket: %w", err)
	}
	if err := os.Chmod(socket, 0o600); err != nil {
		_ = listener.Close()
		_ = removeSocketIfStale(socket)
		return nil, Endpoint{}, "", fmt.Errorf("pluginhost: restrict unix socket: %w", err)
	}
	return listener, Endpoint{Network: "unix", Address: socket}, socket, nil
}

func dialEndpoint(ctx context.Context, endpoint Endpoint, timeout time.Duration) (net.Conn, error) {
	dialer := net.Dialer{Timeout: timeout}
	conn, err := dialer.DialContext(ctx, endpoint.Network, endpoint.Address)
	if err != nil {
		return nil, fmt.Errorf("pluginhost: dial %s: %w", endpoint, err)
	}
	return conn, nil
}

func newToken() (string, error) {
	buffer := make([]byte, 32)
	if _, err := rand.Read(buffer); err != nil {
		return "", fmt.Errorf("pluginhost: generate token: %w", err)
	}
	return hex.EncodeToString(buffer), nil
}

func newRunID() (string, error) {
	buffer := make([]byte, 16)
	if _, err := rand.Read(buffer); err != nil {
		return "", fmt.Errorf("pluginhost: generate run id: %w", err)
	}
	return hex.EncodeToString(buffer), nil
}

func writeToken(path, token string) error {
	if token == "" {
		return errors.New("pluginhost: empty token")
	}
	if err := writeFileAtomic(path, []byte(token+"\n"), 0o600); err != nil {
		return fmt.Errorf("pluginhost: write token: %w", err)
	}
	return nil
}

func readToken(path string) (string, error) {
	data, err := readFileNoSymlink(path)
	if err != nil {
		return "", fmt.Errorf("pluginhost: read token: %w", err)
	}
	token := strings.TrimSpace(string(data))
	if token == "" {
		return "", errors.New("pluginhost: token file is empty")
	}
	return token, nil
}

func tokenMatches(want, got string) bool {
	if want == "" || got == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(want), []byte(got)) == 1
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, ".keel-plugin-*")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	cleanup := func() {
		_ = temp.Close()
		_ = os.Remove(tempPath)
	}
	if err := temp.Chmod(perm); err != nil {
		cleanup()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := temp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := temp.Close(); err != nil {
		_ = os.Remove(tempPath)
		return err
	}
	if runtime.GOOS == "windows" {
		// Rename does not replace an existing file on Windows.
		_ = os.Remove(path)
	}
	if err := os.Rename(tempPath, path); err != nil {
		_ = os.Remove(tempPath)
		return err
	}
	return nil
}

func removeRendezvousIfCurrent(path string, endpoint Endpoint, runID string, pid int) {
	record, err := readRendezvousRecord(path)
	if err != nil || record.Endpoint != endpoint || record.RunID != runID || record.PID != pid {
		return
	}
	_ = os.Remove(path)
}

func removeTokenIfCurrent(path, token string) {
	if token == "" {
		return
	}
	current, err := readToken(path)
	if err != nil || current != token {
		return
	}
	_ = os.Remove(path)
}

func shortHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:8])
}

// pathWithin refuses a cleanup path outside dir.
func pathWithin(dir, path string) bool {
	relative, err := filepath.Rel(dir, path)
	if err != nil {
		return false
	}
	return relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}
