//go:build windows

package deskcu

import (
	"fmt"
	"os"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// isLinkLike reports a symlink or any other reparse point (junction, mount
// point). Following one would escape the directory Keel checked.
func isLinkLike(path string, info os.FileInfo) bool {
	if info != nil && info.Mode()&os.ModeSymlink != 0 {
		return true
	}
	pointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	attributes, err := windows.GetFileAttributes(pointer)
	if err != nil {
		return false
	}
	return attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

// verifyPrivatePath checks (without changing anything) that the DACL is
// protected and grants only the current user. The read path uses it so status
// cannot report a pairing for a file another account can read. The owner's
// implicit rights are not part of the DACL; Keel writes the file itself.
func verifyPrivatePath(path string, directory bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("deskcu: inspect token path: %w", err)
	}
	if isLinkLike(path, info) {
		return fmt.Errorf("deskcu: token path is a symlink or reparse point")
	}
	if directory {
		if !info.IsDir() {
			return fmt.Errorf("deskcu: token path is not a directory")
		}
	} else if !info.Mode().IsRegular() {
		return fmt.Errorf("deskcu: token path is not a regular file")
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return fmt.Errorf("deskcu: read token DACL: %w", err)
	}
	if sd == nil {
		return fmt.Errorf("deskcu: token path has no security descriptor")
	}
	control, _, err := sd.Control()
	if err != nil {
		return fmt.Errorf("deskcu: read token DACL control: %w", err)
	}
	if control&windows.SE_DACL_PROTECTED == 0 {
		return fmt.Errorf("deskcu: token DACL is not protected from inheritance")
	}
	dacl, defaulted, err := sd.DACL()
	if err != nil || dacl == nil || defaulted {
		return fmt.Errorf("deskcu: token path has no explicit DACL")
	}
	if dacl.AceCount != 1 {
		return fmt.Errorf("deskcu: token DACL has %d entries, want exactly the current user", dacl.AceCount)
	}
	var ace *windows.ACCESS_ALLOWED_ACE
	if err := windows.GetAce(dacl, 0, &ace); err != nil || ace == nil {
		return fmt.Errorf("deskcu: read token DACL entry: %w", err)
	}
	if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
		return fmt.Errorf("deskcu: token DACL entry is not an allow entry")
	}
	sid := (*windows.SID)(unsafe.Pointer(uintptr(unsafe.Pointer(ace)) + unsafe.Offsetof(ace.SidStart)))
	token, err := windows.OpenCurrentProcessToken()
	if err != nil {
		return fmt.Errorf("deskcu: open process token: %w", err)
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil {
		return fmt.Errorf("deskcu: resolve current user: %w", err)
	}
	if !sid.Equals(user.User.Sid) {
		return fmt.Errorf("deskcu: token DACL does not belong to the current user")
	}
	return nil
}

// securePrivatePath replaces the DACL with one entry granting the current user
// full control, and marks it protected so inherited group/world ACEs cannot
// re-enter. This is the Windows equivalent of the Unix 0700/0600 rule the
// contract asks for (docs/cu-contract.md section 3.4).
func securePrivatePath(path string, directory bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("deskcu: inspect token path: %w", err)
	}
	if isLinkLike(path, info) {
		return fmt.Errorf("deskcu: refusing a symlinked token path")
	}
	token, err := windows.OpenCurrentProcessToken()
	if err != nil {
		return fmt.Errorf("deskcu: open process token: %w", err)
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil {
		return fmt.Errorf("deskcu: resolve current user: %w", err)
	}
	var pinner runtime.Pinner
	pinner.Pin(user.User.Sid)
	defer pinner.Unpin()

	inheritance := uint32(windows.NO_INHERITANCE)
	if directory {
		inheritance = windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT
	}
	entries := []windows.EXPLICIT_ACCESS{{
		AccessPermissions: windows.GENERIC_ALL,
		AccessMode:        windows.GRANT_ACCESS,
		Inheritance:       inheritance,
		Trustee: windows.TRUSTEE{
			TrusteeForm:  windows.TRUSTEE_IS_SID,
			TrusteeType:  windows.TRUSTEE_IS_USER,
			TrusteeValue: windows.TrusteeValueFromSID(user.User.Sid),
		},
	}}
	acl, err := windows.ACLFromEntries(entries, nil)
	if err != nil {
		return fmt.Errorf("deskcu: build token ACL: %w", err)
	}
	if err := windows.SetNamedSecurityInfo(
		path,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, acl, nil,
	); err != nil {
		return fmt.Errorf("deskcu: apply token ACL: %w", err)
	}
	return nil
}
