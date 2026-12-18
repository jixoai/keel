//go:build !windows

package mediajobs

// isSharingViolation has no non-Windows equivalent: a rename either succeeds or
// fails for a durable reason, so nothing here is retried. The retry loop is
// still exercised on these platforms through os.IsPermission and the injected
// rename seam.
func isSharingViolation(error) bool {
	return false
}
