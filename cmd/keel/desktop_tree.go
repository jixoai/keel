// Desktop tree: the platform object that bounds the tray client subtree.
//
// The tray client is one process, but its WebView2/renderer helpers on Windows
// are grandchildren the host never sees. The tree gives the exit supervisor one
// handle to bind the client to after launch and one handle to force-terminate
// when the ordered stop overruns. A platform without such an object (Unix,
// where the child leads its own process group) returns a nil tree.
package main

import "os/exec"

// desktopTree is the process-tree binding for the launched native client.
type desktopTree interface {
	// assign binds the launched client (and whatever it creates later) to the
	// tree. It runs right after the client's Start.
	assign(*exec.Cmd) error
	// terminate ends every process in the tree.
	terminate()
	// close releases the tree. On Windows this alone terminates every remaining
	// member (KILL_ON_JOB_CLOSE), so a host crash cannot leave the product
	// running.
	close()
}

// newDesktopTree returns the platform tree, or nil when the platform has none.
// A failure is a degraded force path (the supervisor logs it and falls back to
// terminateChild's process group), not a startup failure.
func newDesktopTree() (desktopTree, error) {
	return platformDesktopTree()
}
