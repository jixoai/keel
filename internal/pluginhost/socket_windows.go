//go:build windows

package pluginhost

// Windows uses loopback TCP, not Unix sockets; there is no socket file to
// clean up.
func removeSocketIfStale(string) error { return nil }
