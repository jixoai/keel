//go:build !windows

package mediajobs

// isSharingViolation has no non-Windows equivalent: a read or rename either
// succeeds or fails for a durable reason, so nothing here is retried. The retry
// loops are still exercised on these platforms through os.IsPermission and the
// injected read/rename seams.
func isSharingViolation(error) bool {
	return false
}
