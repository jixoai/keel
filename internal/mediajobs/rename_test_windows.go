//go:build windows

package mediajobs

import "golang.org/x/sys/windows"

// transientFSErrorForTest is a real Windows sharing violation: another process
// holds the file open without FILE_SHARE_DELETE. Windows CI runs the retry
// loops against the same errno the production predicate matches.
var transientFSErrorForTest error = windows.ERROR_SHARING_VIOLATION
