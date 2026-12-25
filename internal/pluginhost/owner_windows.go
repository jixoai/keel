//go:build windows

package pluginhost

import "os"

// checkDirOwner leaves ACL validation to the installer on Windows; the token
// remains the effective local authentication.
func checkDirOwner(os.FileInfo) error { return nil }
