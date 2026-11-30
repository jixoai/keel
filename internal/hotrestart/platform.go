package hotrestart

// ListenerFDSupported reports whether this build can transfer a listening
// socket descriptor with SCM_RIGHTS.
func ListenerFDSupported() bool { return listenerFDSupported }

// Strategy names the listener handoff mechanism compiled into this build:
// "unix-fd" or "bounded-rebind".
func Strategy() string { return platformStrategy }
