// Package localipc provides filesystem support for local interprocess sockets.
package localipc

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ShortPath returns the Windows short spelling when the volume provides one.
func ShortPath(base string) string {
	if path, err := windows.UTF16PtrFromString(base); err == nil {
		buf := make([]uint16, 32768)
		if n, err := windows.GetShortPathName(path, &buf[0], uint32(len(buf))); err == nil && n > 0 && n < uint32(len(buf)) {
			return windows.UTF16ToString(buf[:n])
		}
	}
	return base
}

// MakePrivateDir protects a socket directory before either dialing or pruning.
// Windows ignores Mkdir's mode, so creation needs a non-inherited user ACL.
func MakePrivateDir(dir string) error {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString("O:" + user.User.Sid.String() + "D:P(A;OICI;FA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return err
	}
	path, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	attrs := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	if err := windows.CreateDirectory(path, &attrs); err != nil && err != windows.ERROR_ALREADY_EXISTS {
		return err
	}
	if err := CheckOwnedDir(dir); err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
}

// CheckOwnedDir rejects directories owned by a different user and reparse points.
func CheckOwnedDir(dir string) error {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	path, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	flags, err := windows.GetFileAttributes(path)
	if err != nil {
		return err
	}
	if flags&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || flags&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return fmt.Errorf("socket directory is not private")
	}
	existing, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	if existing == nil {
		return fmt.Errorf("socket directory has no owner")
	}
	owner, _, err := existing.Owner()
	if err != nil {
		return err
	}
	if owner == nil || !owner.Equals(user.User.Sid) {
		return fmt.Errorf("socket directory belongs to another user")
	}
	return nil
}
