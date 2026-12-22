package nativeplugin

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const libraryExt = ".dll"

// snapshotRoots keeps the default temp directory; Windows does not restrict
// LoadLibraryEx by mount flags.
func snapshotRoots() []string { return []string{os.TempDir()} }

// loadGate serializes snapshot creation. Sweep once for each temporary root
// before staging its first image, even on systems that now allow direct unlink.
var sweptSnapshotRoot string

func snapshotExecutable(dir string) error {
	root := filepath.Dir(dir)
	if root != sweptSnapshotRoot {
		if err := sweepRetiredSnapshots(root); err != nil {
			return err
		}
		sweptSnapshotRoot = root
	}
	return nil
}

func openSource(root, name string) (*os.File, error) {
	local, err := filepath.Localize(name)
	if err != nil {
		return nil, err
	}
	path, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return nil, err
	}
	dir, err := windows.CreateFile(path, windows.FILE_TRAVERSE|windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(dir)
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(dir, &info); err != nil {
		return nil, err
	}
	if info.FileAttributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) != windows.FILE_ATTRIBUTE_DIRECTORY {
		return nil, errors.New("invalid package directory")
	}
	// Resolve the whole relative path from the open package handle, refusing
	// junctions and symlinks in intermediate directories as well as the leaf.
	rel, err := windows.NewNTUnicodeString(local)
	if err != nil {
		return nil, err
	}
	oa := windows.OBJECT_ATTRIBUTES{RootDirectory: dir, ObjectName: rel, Attributes: windows.OBJ_CASE_INSENSITIVE | windows.OBJ_DONT_REPARSE}
	oa.Length = uint32(unsafe.Sizeof(oa))
	var file windows.Handle
	err = windows.NtCreateFile(&file, windows.FILE_GENERIC_READ, &oa, new(windows.IO_STATUS_BLOCK), nil, 0,
		windows.FILE_SHARE_READ, windows.FILE_OPEN, windows.FILE_NON_DIRECTORY_FILE|windows.FILE_SYNCHRONOUS_IO_NONALERT, 0, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(file), local), nil
}

func openLibrary(name string) (uintptr, error) {
	h, err := windows.LoadLibraryEx(name, 0, windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
	return uintptr(h), err
}

func symbol(handle uintptr, name string) (uintptr, error) {
	return windows.GetProcAddress(windows.Handle(handle), name)
}

// Windows may refuse both ordinary and POSIX deletion while an image section
// is mapped. Failed verification and failed LoadLibraryEx never qualify for
// retirement, and every other cleanup error still fails the load.
func removeSnapshot(name string, mapped bool) error {
	if err := os.Remove(name); err == nil || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	path, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(path, windows.DELETE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, 0, 0)
	if err == nil {
		flags := uint32(windows.FILE_DISPOSITION_DELETE | windows.FILE_DISPOSITION_POSIX_SEMANTICS)
		err = windows.SetFileInformationByHandle(h, windows.FileDispositionInfoEx, (*byte)(unsafe.Pointer(&flags)), uint32(unsafe.Sizeof(flags)))
		if closeErr := windows.CloseHandle(h); closeErr != nil {
			return errors.Join(err, closeErr)
		}
	}
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err := retireMappedSnapshot(name, mapped, err); err != nil {
		return err
	}
	totals.DeferredSnapshots++
	return nil
}

const retiredPrefix = "lithe-native-retired-"

var retiredName = regexp.MustCompile(`^` + retiredPrefix + `[0-9a-f]{64}-[0-9]{1,10}\.tmp$`)

func imageInUse(err error) bool {
	return errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_SHARING_VIOLATION)
}

// Move only this verified image out of its staging directory. The digest and
// CreateTemp suffix stay unique; never replace, copy or reload a retired file.
func retireMappedSnapshot(name string, mapped bool, cause error) error {
	if !mapped || !imageInUse(cause) {
		return cause
	}
	base := retiredPrefix + strings.TrimSuffix(filepath.Base(name), libraryExt) + ".tmp"
	if !retiredName.MatchString(base) {
		return cause
	}
	from, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return errors.Join(cause, err)
	}
	to, err := windows.UTF16PtrFromString(filepath.Join(filepath.Dir(filepath.Dir(name)), base))
	if err != nil {
		return errors.Join(cause, err)
	}
	if err := windows.MoveFileEx(from, to, 0); err != nil {
		return errors.Join(cause, err)
	}
	return nil
}

// Only the OS can tell when another host has released its image. Limit work
// per sweep and never follow links, enter directories or remove a live DLL.
func sweepRetiredSnapshots(root string) (err error) {
	pattern, err := windows.UTF16PtrFromString(filepath.Join(root, retiredPrefix+"*.tmp"))
	if err != nil {
		return err
	}
	var data windows.Win32finddata
	find, err := windows.FindFirstFile(pattern, &data)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, windows.FindClose(find)) }()
	for range 2 * maxImages {
		name := windows.UTF16ToString(data.FileName[:])
		if data.FileAttributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) == 0 && retiredName.MatchString(name) {
			path, err := windows.UTF16PtrFromString(filepath.Join(root, name))
			if err != nil {
				return err
			}
			// A concurrent host may still use the image or have removed it first.
			if err := windows.DeleteFile(path); err != nil && !imageInUse(err) && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		if err := windows.FindNextFile(find, &data); errors.Is(err, windows.ERROR_NO_MORE_FILES) {
			return nil
		} else if err != nil {
			return err
		}
	}
	return nil
}
