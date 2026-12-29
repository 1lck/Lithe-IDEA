package sessions

import (
	"os"

	"golang.org/x/sys/windows"
)

// identityOf tells the file apart from every other, and is false for one with several names.
func identityOf(file *os.File) (fileIdentity, bool) {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(file.Fd()), &info); err != nil || info.NumberOfLinks != 1 {
		return fileIdentity{}, false
	}
	return fileIdentity{uint64(info.VolumeSerialNumber), uint64(info.FileIndexHigh)<<32 | uint64(info.FileIndexLow)}, true
}
