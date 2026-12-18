package mediajobs

import (
	"os"
	"time"
)

// renameFile is the rename seam for atomic journal commits. Tests replace it to
// exercise transient Windows failures on any platform; production always uses
// os.Rename.
var renameFile = os.Rename

const (
	// renameAttempts bounds how many times an atomic journal rename is tried.
	// Five attempts with a 10-20ms backoff covers the short window in which an
	// antivirus scanner, indexer or another reader holds a handle to the
	// destination file on Windows.
	renameAttempts  = 5
	renameBaseDelay = 10 * time.Millisecond
	renameMaxDelay  = 20 * time.Millisecond
)

// renameWithRetry atomically moves oldPath to newPath, retrying only rename
// failures that Windows reports while another process holds a handle to the
// destination (sharing violation / access denied). Those failures clear once
// the competing handle closes, so a bounded retry turns a transient scanner
// collision into a successful commit instead of a failed job write. Every other
// failure is returned immediately: a missing directory or a read-only volume
// will not heal by waiting.
func renameWithRetry(oldPath, newPath string) error {
	delay := renameBaseDelay
	var err error
	for attempt := 1; attempt <= renameAttempts; attempt++ {
		err = renameFile(oldPath, newPath)
		if err == nil {
			return nil
		}
		if !transientRenameError(err) || attempt == renameAttempts {
			return err
		}
		time.Sleep(delay)
		if delay < renameMaxDelay {
			delay *= 2
			if delay > renameMaxDelay {
				delay = renameMaxDelay
			}
		}
	}
	return err
}

// transientRenameError reports whether err is a Windows sharing/access-denied
// failure that a short wait can resolve. os.IsPermission covers
// ERROR_ACCESS_DENIED (and the portable permission error used by tests);
// isSharingViolation adds ERROR_SHARING_VIOLATION, which Go does not classify
// as fs.ErrPermission.
func transientRenameError(err error) bool {
	if err == nil {
		return false
	}
	return os.IsPermission(err) || isSharingViolation(err)
}
