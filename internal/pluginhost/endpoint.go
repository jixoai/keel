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
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	rendezvousFileName = "plugin.json"
	tokenFileName      = "token"
	socketFileName     = "plugin.sock"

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

func pluginDir(stateDir, pluginID string) string {
	return filepath.Join(stateDir, pluginID)
}

func rendezvousPath(stateDir, pluginID string) string {
	return filepath.Join(pluginDir(stateDir, pluginID), rendezvousFileName)
}

func tokenPath(stateDir, pluginID string) string {
	return filepath.Join(pluginDir(stateDir, pluginID), tokenFileName)
}

// ReadRendezvous reads the endpoint a plugin published.
func ReadRendezvous(path string) (Endpoint, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Endpoint{}, fmt.Errorf("pluginhost: read rendezvous: %w", err)
	}
	var endpoint Endpoint
	if err := json.Unmarshal(data, &endpoint); err != nil {
		return Endpoint{}, fmt.Errorf("pluginhost: decode rendezvous: %w", err)
	}
	if err := endpoint.Validate(); err != nil {
		return Endpoint{}, err
	}
	return endpoint, nil
}

func writeRendezvous(path string, endpoint Endpoint) error {
	if err := endpoint.Validate(); err != nil {
		return err
	}
	data, err := json.Marshal(endpoint)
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
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, Endpoint{}, "", fmt.Errorf("pluginhost: create plugin state dir: %w", err)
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
	if err := os.Remove(socket); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, Endpoint{}, "", fmt.Errorf("pluginhost: remove stale socket: %w", err)
	}
	listener, err := net.Listen("unix", socket)
	if err != nil {
		return nil, Endpoint{}, "", fmt.Errorf("pluginhost: listen on unix socket: %w", err)
	}
	if err := os.Chmod(socket, 0o600); err != nil {
		_ = listener.Close()
		_ = os.Remove(socket)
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
	data, err := os.ReadFile(path)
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

func removeRendezvousIfCurrent(path string, endpoint Endpoint) {
	current, err := ReadRendezvous(path)
	if err != nil || current != endpoint {
		return
	}
	_ = os.Remove(path)
}

func shortHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:8])
}
