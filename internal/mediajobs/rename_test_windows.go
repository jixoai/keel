//go:build windows

package mediajobs

import "golang.org/x/sys/windows"

// transientRenameErrorForTest is a real Windows sharing violation: another
// process holds the destination open without FILE_SHARE_DELETE. Windows CI runs
// the retry loop against the same errno the production predicate matches.
var transientRenameErrorForTest error = windows.ERROR_SHARING_VIOLATION
