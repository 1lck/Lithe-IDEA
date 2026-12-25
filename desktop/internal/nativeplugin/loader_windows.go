package nativeplugin

import (
	"errors"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

const libraryExt = ".dll"

// Only this loader owns the cache. Never enumerate the shared temp directory,
// including for snapshots made by older versions without an ownership record.
func snapshotRoots() ([]string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(cache) {
		return nil, errors.New("native snapshot cache must be absolute")
	}
	// A junction in either app-owned component could redirect staging and
	// cleanup outside the cache. Missing components are created by snapshotDir.
	for _, part := range []string{"Lithe", "native-snapshots"} {
		cache = filepath.Join(cache, part)
		info, err := os.Lstat(cache)
		// log-exempt: 预期的缺失：首次加载前缓存目录尚未创建。
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, errors.New("native snapshot cache must be a real directory")
		}
	}
	return []string{cache}, nil
}

func snapshotExecutable(string) error { return nil }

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

// GetProcAddress can follow a forwarded export into a different DLL.
func (m module) ownsSymbols(addresses ...uintptr) bool {
	for _, addr := range addresses {
		var info windows.MemoryBasicInformation
		if err := windows.VirtualQuery(addr, &info, unsafe.Sizeof(info)); err != nil || info.AllocationBase != m.handle ||
			info.State != windows.MEM_COMMIT || info.Protect&(windows.PAGE_NOACCESS|windows.PAGE_GUARD) != 0 {
			return false
		}
	}
	return true
}

// Windows denies both normal and POSIX deletion of a file while it is mapped as
// an image, and images are never unloaded. Such a snapshot has to outlive the
// process; sweepSnapshots collects it later.
const retainMappedSnapshot = true

// removeSnapshot deletes a snapshot that was never mapped, such as one that
// failed verification.
func removeSnapshot(name string) error {
	if err := os.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Only this user can write to the cache.
func ownSnapshotDir(os.FileInfo) bool { return true }

// Go preempts threads on Windows without signals, so a library cannot disturb it.
func restorePreemption() error { return nil }
