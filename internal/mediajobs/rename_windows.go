//go:build windows

package mediajobs

import (
	"errors"
	"syscall"

	"golang.org/x/sys/windows"
)

// isSharingViolation reports the Windows sharing failure that happens while
// another process (antivirus scanner, indexer, concurrent journal reader) holds
// the file open without FILE_SHARE_DELETE. It applies to both reads and
// renames. Go's syscall package does not map ERROR_SHARING_VIOLATION to
// fs.ErrPermission (and Go 1.27's syscall no longer exports the constant), so it
// is matched through x/sys/windows, which is already a direct dependency.
// ERROR_ACCESS_DENIED is already covered by os.IsPermission and is listed here
// to keep the retry class in one place.
func isSharingViolation(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) ||
		errors.Is(err, syscall.ERROR_ACCESS_DENIED)
}
