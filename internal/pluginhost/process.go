package pluginhost

// ProcessAlive reports whether pid currently exists. It is a best-effort
// ownership check, not a guarantee against PID reuse. A daemon recovering from
// ErrProcessAlive should kill the retained Status().PID and then wait for this
// to return false.
func ProcessAlive(pid int) bool { return processAlive(pid) }

// KillProcess force-terminates pid. The caller must be the daemon that retained
// the PID from a failed attached Stop; killing an arbitrary or reused PID is
// unsafe. It is deliberately a primitive, not a Supervisor method: an attached
// supervisor no longer owns the process after releasing the lock.
func KillProcess(pid int) error { return killProcessID(pid) }
