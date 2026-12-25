//go:build windows

package deskcu

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// grantEveryone adds Everyone full control to path in addition to the current
// user, producing the broad parent DACL the P1 review described. It needs no
// administrator rights: the test owns the directory it just created.
func grantEveryone(t *testing.T, path string) {
	t.Helper()
	world, err := windows.StringToSid("S-1-1-0")
	if err != nil {
		t.Fatal(err)
	}
	token, err := windows.OpenCurrentProcessToken()
	if err != nil {
		t.Fatal(err)
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	var pinner runtime.Pinner
	pinner.Pin(world)
	pinner.Pin(user.User.Sid)
	defer pinner.Unpin()
	entries := []windows.EXPLICIT_ACCESS{
		{
			AccessPermissions: windows.GENERIC_ALL,
			AccessMode:        windows.GRANT_ACCESS,
			Inheritance:       windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT,
			Trustee: windows.TRUSTEE{
				TrusteeForm: windows.TRUSTEE_IS_SID, TrusteeType: windows.TRUSTEE_IS_WELL_KNOWN_GROUP,
				TrusteeValue: windows.TrusteeValueFromSID(world),
			},
		},
		{
			AccessPermissions: windows.GENERIC_ALL,
			AccessMode:        windows.GRANT_ACCESS,
			Inheritance:       windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT,
			Trustee: windows.TRUSTEE{
				TrusteeForm: windows.TRUSTEE_IS_SID, TrusteeType: windows.TRUSTEE_IS_USER,
				TrusteeValue: windows.TrusteeValueFromSID(user.User.Sid),
			},
		},
	}
	acl, err := windows.ACLFromEntries(entries, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		t.Fatal(err)
	}
}

func daclHasWorld(t *testing.T, path string) bool {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil || sd == nil {
		t.Fatalf("read DACL %s: %v", path, err)
	}
	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil {
		t.Fatalf("read DACL entries %s: %v", path, err)
	}
	world, _ := windows.StringToSid("S-1-1-0")
	for index := uint32(0); index < uint32(dacl.AceCount); index++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, index, &ace); err != nil || ace == nil {
			continue
		}
		sid := (*windows.SID)(unsafePointerToSID(ace))
		if sid.Equals(world) {
			return true
		}
	}
	return false
}

func TestWindowsSecretIsPrivateUnderBroadParent(t *testing.T) {
	pinTokenHome(t)
	parent := filepath.Join(t.TempDir(), "public-ish")
	if err := os.Mkdir(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	grantEveryone(t, parent)
	if !daclHasWorld(t, parent) {
		t.Fatal("test setup did not produce a broad parent DACL")
	}
	path := filepath.Join(parent, "keel-token")
	t.Setenv(EnvTokenFile, path)
	secret := "dcu1_windows_broad_parent"
	if err := SaveToken(Token{Secret: secret}); err != nil {
		t.Fatal(err)
	}
	// The final file must be current-user-only even though its parent granted
	// Everyone access.
	if err := verifyPrivatePath(path, false); err != nil {
		t.Fatalf("final token DACL is not private: %v", err)
	}
	stored, err := LoadStoredToken()
	if err != nil || stored.Secret != secret {
		t.Fatalf("stored = %+v, err = %v", stored, err)
	}
	// No temp secret artifacts are left behind.
	entries, err := os.ReadDir(parent)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), tempDirPrefix) || strings.HasPrefix(entry.Name(), tempFilePrefix) {
			t.Fatalf("temporary artifact left behind: %s", entry.Name())
		}
	}
}

func TestWindowsReadRejectsBroadTokenDACL(t *testing.T) {
	pinTokenHome(t)
	parent := filepath.Join(t.TempDir(), "public-ish")
	if err := os.Mkdir(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(parent, "keel-token")
	t.Setenv(EnvTokenFile, path)
	if err := os.WriteFile(path, []byte("dcu1_readable_by_world"), 0o600); err != nil {
		t.Fatal(err)
	}
	grantEveryone(t, path)
	if _, err := LoadStoredToken(); !errors.Is(err, ErrTokenNotPrivate) {
		t.Fatalf("broad token DACL was accepted: %v", err)
	}
}

// unsafePointerToSID mirrors the ACE→SID offset used by verifyPrivatePath.
func unsafePointerToSID(ace *windows.ACCESS_ALLOWED_ACE) unsafe.Pointer {
	return unsafe.Add(unsafe.Pointer(ace), unsafe.Offsetof(ace.SidStart))
}
