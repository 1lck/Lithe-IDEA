package credentials

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

func profileSecurity() (*windows.SECURITY_DESCRIPTOR, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	sid := user.User.Sid.String()
	return windows.SecurityDescriptorFromString("O:" + sid + "D:P(A;;FA;;;" + sid + ")")
}

// Supply a protected DACL at creation, never an inherited ACL on a shared checkout.
func createProfileFile(dir string) (*os.File, error) {
	sd, err := profileSecurity()
	if err != nil {
		return nil, err
	}
	name := filepath.Join(dir, ".credential-"+rand.Text())
	path, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	h, err := windows.CreateFile(path, windows.GENERIC_WRITE|windows.READ_CONTROL, 0, &sa, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), name), nil
}

// Check the actual handle before writing: some filesystems ignore the descriptor.
func secureProfileFile(file *os.File) error {
	want, err := profileSecurity()
	if err != nil {
		return err
	}
	got, err := windows.GetSecurityInfo(windows.Handle(file.Fd()), windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	if expected := want.String(); expected == "" || got.String() != expected {
		return errors.New("cannot confirm owner-only sandbox storage")
	}
	return nil
}
