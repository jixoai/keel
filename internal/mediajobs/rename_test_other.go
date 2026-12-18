//go:build !windows

package mediajobs

import (
	"io/fs"
	"os"
)

// transientRenameErrorForTest stands in for ERROR_SHARING_VIOLATION where the
// Windows errno does not exist. An access-denied error is the platform-portable
// member of the retryable class: os.IsPermission reports it on every OS.
var transientRenameErrorForTest error = &os.PathError{
	Op:   "rename",
	Path: "job.json",
	Err:  fs.ErrPermission,
}
