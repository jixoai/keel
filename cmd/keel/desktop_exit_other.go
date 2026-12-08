//go:build !windows

package main

// A platform without a kernel-enforced process tree: the native client already
// leads its own process group (prepareChildProcess), and terminateChild /
// forceKillChild address that group. The host's own exit is bounded by the
// supervisor's grace timer rather than by the OS.
func platformDesktopTree() (desktopTree, error) { return nil, nil }
