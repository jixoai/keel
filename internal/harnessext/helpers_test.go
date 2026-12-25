package harnessext

// Small helpers shared by test files that build on both Unix and Windows.
// Sidecar process fixtures remain in the !windows test files.

func testKeelVersion() string { return "0.1.0" }

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
