package mediajobs

import (
	"os"
	"time"
)

// File-operation seams for the journal. Tests replace them to exercise
// transient Windows sharing failures on any platform; production always uses
// the os equivalents.
var (
	renameFile = os.Rename
	readFile   = os.ReadFile
)

const (
	// fsRetryAttempts bounds how many times one journal file operation is
	// tried. Five attempts with a 10-20ms backoff covers the short window in
	// which an antivirus scanner, indexer or concurrent reader holds a handle to
	// the file on Windows (ERROR_SHARING_VIOLATION / ERROR_ACCESS_DENIED).
	fsRetryAttempts  = 5
	fsRetryBaseDelay = 10 * time.Millisecond
	fsRetryMaxDelay  = 20 * time.Millisecond
)

// retryTransient calls fn until it succeeds, returns a non-transient error, or
// spends the attempt budget. Windows clears a sharing violation as soon as the
// competing handle closes, so a short bounded retry turns a scanner collision
// into a successful journal operation. Every other failure is returned from the
// first attempt: a missing directory or a read-only volume will not heal by
// waiting.
func retryTransient(fn func() error) error {
	delay := fsRetryBaseDelay
	var err error
	for attempt := 1; attempt <= fsRetryAttempts; attempt++ {
		err = fn()
		if err == nil {
			return nil
		}
		if !transientFSError(err) || attempt == fsRetryAttempts {
			return err
		}
		time.Sleep(delay)
		if delay < fsRetryMaxDelay {
			delay *= 2
			if delay > fsRetryMaxDelay {
				delay = fsRetryMaxDelay
			}
		}
	}
	return err
}

// transientFSError reports whether err is a Windows sharing/access-denied
// failure that a short wait can resolve. os.IsPermission covers
// ERROR_ACCESS_DENIED (and the portable permission error used by tests);
// isSharingViolation adds ERROR_SHARING_VIOLATION, which Go does not classify
// as fs.ErrPermission.
func transientFSError(err error) bool {
	if err == nil {
		return false
	}
	return os.IsPermission(err) || isSharingViolation(err)
}

// renameWithRetry atomically moves oldPath to newPath through the bounded
// transient retry.
func renameWithRetry(oldPath, newPath string) error {
	return retryTransient(func() error {
		return renameFile(oldPath, newPath)
	})
}

// readFileWithRetry reads path through the bounded transient retry. A journal
// reader can race the temp-file write and rename that produce the file, and on
// Windows that surfaces as a sharing violation instead of ErrNotExist.
func readFileWithRetry(path string) ([]byte, error) {
	var raw []byte
	err := retryTransient(func() error {
		data, err := readFile(path)
		if err != nil {
			return err
		}
		raw = data
		return nil
	})
	if err != nil {
		return nil, err
	}
	return raw, nil
}
