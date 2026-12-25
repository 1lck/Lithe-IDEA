//go:build windows

package nativeroot

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	errReparsePoint = errors.New("nativeroot: path contains an on-disk reparse point")
	errInvalidPath  = errors.New("nativeroot: invalid relative path")
)

type rootOps interface {
	Stat(name string) (os.FileInfo, error)
	Lstat(name string) (os.FileInfo, error)
	OpenFile(name string, flag int, perm os.FileMode) (*os.File, error)
	Mkdir(name string, perm os.FileMode) error
	MkdirAll(name string, perm os.FileMode) error
	Remove(name string) error
	RemoveAll(name string) error
	Rename(oldname, newname string) error
	Link(oldname, newname string) error
}

// Root confines filesystem operations to a single directory tree on Windows.
type Root struct {
	root     *os.Root
	dir      string
	rootInfo os.FileInfo
	ops      rootOps
}

func openRoot(dir string) (*Root, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	absDir := filepath.Clean(dir)
	if !filepath.IsAbs(absDir) {
		if resolved, absErr := filepath.Abs(absDir); absErr == nil {
			absDir = resolved
		}
	}
	info, infoErr := statByHandle(absDir, ".", false)
	if infoErr != nil {
		return nil, errors.Join(infoErr, root.Close())
	}
	return &Root{root: root, dir: absDir, rootInfo: info, ops: root}, nil
}

func (r *Root) verifyRootIdentity(origErr error) error {
	current, err := statByHandle(r.dir, ".", false)
	if err != nil {
		return origErr
	}
	if !os.SameFile(r.rootInfo, current) {
		return origErr
	}
	return nil
}

// isMinifilterReparseLoop reports whether err is the syscall.ELOOP returned by
// Go's os.Root when Windows rejects a filesystem minifilter's STATUS_REPARSE
// redirect because os.Root passed OBJ_DONT_REPARSE on NtCreateFile.
func isMinifilterReparseLoop(err error) bool {
	return errors.Is(err, syscall.ELOOP)
}

func (r *Root) Stat(name string) (os.FileInfo, error) {
	info, err := r.ops.Stat(name)
	if err == nil || !isMinifilterReparseLoop(err) {
		return info, err
	}
	return r.statFallback("stat", name, err)
}

func (r *Root) Lstat(name string) (os.FileInfo, error) {
	info, err := r.ops.Lstat(name)
	if err == nil || !isMinifilterReparseLoop(err) {
		return info, err
	}
	return r.statFallback("lstat", name, err)
}

func (r *Root) OpenFile(name string, flag int, perm os.FileMode) (*os.File, error) {
	file, err := r.ops.OpenFile(name, flag, perm)
	if err == nil || !isMinifilterReparseLoop(err) {
		return file, err
	}
	return r.openFileFallback(name, flag, perm, err)
}

func (r *Root) Mkdir(name string, perm os.FileMode) error {
	err := r.ops.Mkdir(name, perm)
	if err == nil || !isMinifilterReparseLoop(err) {
		return err
	}
	return r.mkdirFallback(name, perm, err)
}

func (r *Root) MkdirAll(name string, perm os.FileMode) error {
	err := r.ops.MkdirAll(name, perm)
	if err == nil {
		return nil
	}
	if isMinifilterReparseLoop(err) {
		return r.mkdirAllFallback(name, perm, err)
	}
	if errors.Is(err, os.ErrExist) {
		// Go's os.Root.MkdirAll verifies an existing leaf via lstatat after mkdirat
		// returns EEXIST. When a Windows minifilter intercepts that lstatat with
		// STATUS_REPARSE under OBJ_DONT_REPARSE, lstatat fails with ELOOP and
		// rootMkdirAll discards it, returning the original EEXIST. Only fall back
		// after confirming the underlying Lstat actually hits ELOOP.
		if _, segments, _, resolveErr := resolvePath(r.dir, name); resolveErr == nil {
			probe := "."
			if len(segments) > 0 {
				probe = filepath.Join(segments...)
			}
			if _, statErr := r.ops.Lstat(probe); isMinifilterReparseLoop(statErr) {
				return r.mkdirAllFallback(name, perm, err)
			}
		}
	}
	return err
}

func (r *Root) Remove(name string) error {
	err := r.ops.Remove(name)
	if err == nil || !isMinifilterReparseLoop(err) {
		return err
	}
	return r.removeFallback(name, err)
}

func (r *Root) RemoveAll(name string) error {
	err := r.ops.RemoveAll(name)
	if err == nil || !isMinifilterReparseLoop(err) {
		return err
	}
	return r.removeAllFallback(name, err)
}

func (r *Root) Rename(oldname, newname string) error {
	err := r.ops.Rename(oldname, newname)
	if err == nil || !isMinifilterReparseLoop(err) {
		return err
	}
	return r.renameFallback(oldname, newname, err)
}

func (r *Root) Link(oldname, newname string) error {
	err := r.ops.Link(oldname, newname)
	if err == nil || !isMinifilterReparseLoop(err) {
		return err
	}
	return r.linkFallback(oldname, newname, err)
}

func (r *Root) statFallback(op, name string, origErr error) (os.FileInfo, error) {
	abs, segments, trailingSep, err := resolvePath(r.dir, name)
	if err != nil {
		return nil, origErr
	}
	if len(segments) == 0 {
		info, statErr := statByHandle(r.dir, ".", false)
		if statErr != nil {
			if errors.Is(statErr, errReparsePoint) {
				return nil, origErr
			}
			return nil, &os.PathError{Op: op, Path: name, Err: statErr}
		}
		if !os.SameFile(r.rootInfo, info) {
			return nil, origErr
		}
		return info, nil
	}
	if err := r.verifyRootIdentity(origErr); err != nil {
		return nil, err
	}
	exists, isDir, checkErr := verifyExistingPathNoReparse(r.dir, segments)
	if checkErr != nil {
		if errors.Is(checkErr, errReparsePoint) {
			return nil, origErr
		}
		return nil, &os.PathError{Op: op, Path: name, Err: checkErr}
	}
	if !exists {
		return nil, &os.PathError{Op: op, Path: name, Err: os.ErrNotExist}
	}
	if trailingSep && !isDir {
		return nil, &os.PathError{Op: op, Path: name, Err: syscall.ENOTDIR}
	}
	info, statErr := statByHandle(abs, name, true)
	if statErr != nil {
		if errors.Is(statErr, errReparsePoint) {
			return nil, origErr
		}
		return nil, &os.PathError{Op: op, Path: name, Err: statErr}
	}
	if _, _, recheckErr := verifyExistingPathNoReparse(r.dir, segments); recheckErr != nil {
		if errors.Is(recheckErr, errReparsePoint) {
			return nil, origErr
		}
		return nil, &os.PathError{Op: op, Path: name, Err: recheckErr}
	}
	return info, nil
}

func (r *Root) openFileFallback(name string, flag int, perm os.FileMode, origErr error) (*os.File, error) {
	abs, segments, trailingSep, err := resolvePath(r.dir, name)
	if err != nil {
		return nil, origErr
	}
	if err := r.verifyRootIdentity(origErr); err != nil {
		return nil, err
	}
	if len(segments) == 0 {
		return os.OpenFile(r.dir, flag, perm)
	}
	exists, isDir, checkErr := verifyExistingPathNoReparse(r.dir, segments)
	if checkErr != nil {
		if errors.Is(checkErr, errReparsePoint) {
			return nil, origErr
		}
		return nil, &os.PathError{Op: "open", Path: name, Err: checkErr}
	}
	if !exists && flag&os.O_CREATE == 0 {
		return nil, &os.PathError{Op: "open", Path: name, Err: os.ErrNotExist}
	}
	if exists && trailingSep && !isDir {
		return nil, &os.PathError{Op: "open", Path: name, Err: syscall.ENOTDIR}
	}
	file, openErr := os.OpenFile(abs, flag, perm)
	if openErr != nil {
		return nil, openErr
	}
	hasReparse, attrErr := handleHasReparsePoint(file)
	if attrErr != nil || hasReparse {
		closeErr := file.Close()
		if attrErr != nil {
			return nil, errors.Join(attrErr, closeErr)
		}
		return nil, errors.Join(origErr, closeErr)
	}
	if _, _, recheckErr := verifyExistingPathNoReparse(r.dir, segments); recheckErr != nil {
		closeErr := file.Close()
		if errors.Is(recheckErr, errReparsePoint) {
			return nil, errors.Join(origErr, closeErr)
		}
		return nil, errors.Join(&os.PathError{Op: "open", Path: name, Err: recheckErr}, closeErr)
	}
	return file, nil
}

func (r *Root) mkdirFallback(name string, perm os.FileMode, origErr error) error {
	abs, segments, _, err := resolvePath(r.dir, name)
	if err != nil {
		return origErr
	}
	if err := r.verifyRootIdentity(origErr); err != nil {
		return err
	}
	if len(segments) == 0 {
		return &os.PathError{Op: "mkdir", Path: name, Err: os.ErrExist}
	}
	if len(segments) > 1 {
		parentExists, parentDir, checkErr := verifyExistingPathNoReparse(r.dir, segments[:len(segments)-1])
		if checkErr != nil {
			if errors.Is(checkErr, errReparsePoint) {
				return origErr
			}
			return &os.PathError{Op: "mkdir", Path: name, Err: checkErr}
		}
		if !parentExists {
			return &os.PathError{Op: "mkdir", Path: name, Err: os.ErrNotExist}
		}
		if !parentDir {
			return &os.PathError{Op: "mkdir", Path: name, Err: syscall.ENOTDIR}
		}
	}
	attrs, attrErr := fileAttributes(abs)
	if attrErr == nil {
		if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return origErr
		}
		return &os.PathError{Op: "mkdir", Path: name, Err: os.ErrExist}
	}
	if !errors.Is(attrErr, os.ErrNotExist) {
		return &os.PathError{Op: "mkdir", Path: name, Err: attrErr}
	}
	return os.Mkdir(abs, perm)
}

func (r *Root) mkdirAllFallback(name string, perm os.FileMode, origErr error) error {
	_, segments, _, err := resolvePath(r.dir, name)
	if err != nil {
		return origErr
	}
	if err := r.verifyRootIdentity(origErr); err != nil {
		return err
	}
	if len(segments) == 0 {
		return nil
	}
	cur := r.dir
	for i, seg := range segments {
		cur = filepath.Join(cur, seg)
		attrs, attrErr := fileAttributes(cur)
		if attrErr == nil {
			if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
				return origErr
			}
			if attrs&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
				if i == len(segments)-1 && errors.Is(origErr, os.ErrExist) {
					return origErr
				}
				return &os.PathError{Op: "mkdir", Path: name, Err: syscall.ENOTDIR}
			}
			continue
		}
		if !errors.Is(attrErr, os.ErrNotExist) {
			return &os.PathError{Op: "mkdir", Path: name, Err: attrErr}
		}
		if mkErr := os.Mkdir(cur, perm); mkErr != nil && !errors.Is(mkErr, os.ErrExist) {
			return mkErr
		}
		attrs, attrErr = fileAttributes(cur)
		if attrErr != nil {
			return &os.PathError{Op: "mkdir", Path: name, Err: attrErr}
		}
		if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return origErr
		}
		if attrs&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
			if i == len(segments)-1 && errors.Is(origErr, os.ErrExist) {
				return origErr
			}
			return &os.PathError{Op: "mkdir", Path: name, Err: syscall.ENOTDIR}
		}
	}
	return nil
}

func (r *Root) removeFallback(name string, origErr error) error {
	abs, segments, _, err := resolvePath(r.dir, name)
	if err != nil {
		return origErr
	}
	if err := r.verifyRootIdentity(origErr); err != nil {
		return err
	}
	if len(segments) == 0 {
		return &os.PathError{Op: "remove", Path: name, Err: syscall.EINVAL}
	}
	exists, _, checkErr := verifyExistingPathNoReparse(r.dir, segments)
	if checkErr != nil {
		if errors.Is(checkErr, errReparsePoint) {
			return origErr
		}
		return &os.PathError{Op: "remove", Path: name, Err: checkErr}
	}
	if !exists {
		return &os.PathError{Op: "remove", Path: name, Err: os.ErrNotExist}
	}
	return os.Remove(abs)
}

func (r *Root) removeAllFallback(name string, origErr error) error {
	abs, segments, _, err := resolvePath(r.dir, name)
	if err != nil {
		return origErr
	}
	if err := r.verifyRootIdentity(origErr); err != nil {
		return err
	}
	if len(segments) == 0 {
		return &os.PathError{Op: "RemoveAll", Path: name, Err: syscall.EINVAL}
	}
	exists, isDir, checkErr := verifyExistingPathNoReparse(r.dir, segments)
	if checkErr != nil {
		if errors.Is(checkErr, errReparsePoint) {
			return origErr
		}
		return &os.PathError{Op: "RemoveAll", Path: name, Err: checkErr}
	}
	if !exists {
		return nil
	}
	if !isDir {
		return removeOneEntry(abs, false)
	}
	return removeAllNoFollow(abs)
}

func (r *Root) renameFallback(oldname, newname string, origErr error) error {
	oldAbs, oldSegs, _, err := resolvePath(r.dir, oldname)
	if err != nil || len(oldSegs) == 0 {
		return origErr
	}
	newAbs, newSegs, _, err := resolvePath(r.dir, newname)
	if err != nil || len(newSegs) == 0 {
		return origErr
	}
	if err := r.verifyRootIdentity(origErr); err != nil {
		return err
	}
	oldExists, _, oldCheckErr := verifyExistingPathNoReparse(r.dir, oldSegs)
	if oldCheckErr != nil {
		if errors.Is(oldCheckErr, errReparsePoint) {
			return origErr
		}
		return &os.LinkError{Op: "rename", Old: oldname, New: newname, Err: oldCheckErr}
	}
	if !oldExists {
		return &os.LinkError{Op: "rename", Old: oldname, New: newname, Err: os.ErrNotExist}
	}
	if _, _, newCheckErr := verifyExistingPathNoReparse(r.dir, newSegs); newCheckErr != nil {
		if errors.Is(newCheckErr, errReparsePoint) {
			return origErr
		}
		return &os.LinkError{Op: "rename", Old: oldname, New: newname, Err: newCheckErr}
	}
	return os.Rename(oldAbs, newAbs)
}

func (r *Root) linkFallback(oldname, newname string, origErr error) error {
	oldAbs, oldSegs, _, err := resolvePath(r.dir, oldname)
	if err != nil || len(oldSegs) == 0 {
		return origErr
	}
	newAbs, newSegs, _, err := resolvePath(r.dir, newname)
	if err != nil || len(newSegs) == 0 {
		return origErr
	}
	if err := r.verifyRootIdentity(origErr); err != nil {
		return err
	}
	oldExists, _, oldCheckErr := verifyExistingPathNoReparse(r.dir, oldSegs)
	if oldCheckErr != nil {
		if errors.Is(oldCheckErr, errReparsePoint) {
			return origErr
		}
		return &os.LinkError{Op: "link", Old: oldname, New: newname, Err: oldCheckErr}
	}
	if !oldExists {
		return &os.LinkError{Op: "link", Old: oldname, New: newname, Err: os.ErrNotExist}
	}
	if _, _, newCheckErr := verifyExistingPathNoReparse(r.dir, newSegs); newCheckErr != nil {
		if errors.Is(newCheckErr, errReparsePoint) {
			return origErr
		}
		return &os.LinkError{Op: "link", Old: oldname, New: newname, Err: newCheckErr}
	}
	return os.Link(oldAbs, newAbs)
}

func resolvePath(rootDir, name string) (abs string, segments []string, trailingSep bool, err error) {
	if name == "" || strings.ContainsAny(name, "?:") || strings.IndexByte(name, 0) >= 0 {
		return "", nil, false, errInvalidPath
	}
	trailingSep = strings.HasSuffix(name, "/") || strings.HasSuffix(name, `\`)
	cleaned := filepath.Clean(filepath.FromSlash(name))
	if cleaned == "." {
		return rootDir, nil, trailingSep, nil
	}
	if !filepath.IsLocal(cleaned) {
		return "", nil, false, errInvalidPath
	}
	parts := strings.Split(cleaned, `\`)
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			return "", nil, false, errInvalidPath
		}
	}
	abs = filepath.Join(rootDir, cleaned)
	rel, relErr := filepath.Rel(rootDir, abs)
	if relErr != nil || !filepath.IsLocal(rel) {
		return "", nil, false, errInvalidPath
	}
	return abs, parts, trailingSep, nil
}

// verifyExistingPathNoReparse inspects every existing segment strictly beneath
// rootDir and refuses any on-disk NTFS reparse point (symlink, junction, mount
// point). Missing segments are reported as exists=false, err=nil.
func verifyExistingPathNoReparse(rootDir string, segments []string) (exists bool, isDir bool, err error) {
	cur := rootDir
	for i, seg := range segments {
		cur = filepath.Join(cur, seg)
		attrs, attrErr := fileAttributes(cur)
		if errors.Is(attrErr, os.ErrNotExist) {
			return false, false, nil
		}
		if attrErr != nil {
			return false, false, attrErr
		}
		if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return false, false, errReparsePoint
		}
		dir := attrs&windows.FILE_ATTRIBUTE_DIRECTORY != 0
		if i < len(segments)-1 && !dir {
			return false, false, syscall.ENOTDIR
		}
		if i == len(segments)-1 {
			return true, dir, nil
		}
	}
	return false, false, nil
}

func fileAttributes(path string) (uint32, error) {
	p, err := windows.UTF16PtrFromString(fixLongPath(path))
	if err != nil {
		return 0, err
	}
	var fa windows.Win32FileAttributeData
	err = windows.GetFileAttributesEx(p, windows.GetFileExInfoStandard, (*byte)(unsafe.Pointer(&fa)))
	if err == windows.ERROR_SHARING_VIOLATION {
		var fd windows.Win32finddata
		sh, findErr := windows.FindFirstFile(p, &fd)
		if findErr != nil {
			return 0, findErr
		}
		// log-exempt: 关闭系统枚举句柄失败不影响已获取的文件属性。
		_ = windows.FindClose(sh)
		return fd.FileAttributes, nil
	}
	if err != nil {
		return 0, err
	}
	return fa.FileAttributes, nil
}

// statByHandle opens abs without OBJ_DONT_REPARSE so minifilters can complete
// STATUS_REPARSE redirection, and captures an eager handle-backed os.FileInfo.
func statByHandle(abs, displayName string, rejectReparse bool) (info os.FileInfo, err error) {
	p, err := windows.UTF16PtrFromString(fixLongPath(abs))
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(
		p,
		0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS,
		0,
	)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(h), displayName)
	defer func() { err = errors.Join(err, file.Close()) }()
	if rejectReparse {
		var bhfi windows.ByHandleFileInformation
		if err := windows.GetFileInformationByHandle(h, &bhfi); err != nil {
			return nil, err
		}
		if bhfi.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return nil, errReparsePoint
		}
	}
	return file.Stat()
}

func handleHasReparsePoint(file *os.File) (bool, error) {
	raw, err := file.SyscallConn()
	if err != nil {
		return false, err
	}
	var info windows.ByHandleFileInformation
	var nativeErr error
	if err := raw.Control(func(fd uintptr) {
		nativeErr = windows.GetFileInformationByHandle(windows.Handle(fd), &info)
	}); err != nil {
		return false, err
	}
	if nativeErr != nil {
		return false, nativeErr
	}
	return info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0, nil
}

func removeAllNoFollow(dir string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		child := filepath.Join(dir, entry.Name())
		attrs, attrErr := fileAttributes(child)
		if errors.Is(attrErr, os.ErrNotExist) {
			continue
		}
		if attrErr != nil {
			return attrErr
		}
		isReparse := attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
		if !isReparse && attrs&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
			if err := removeAllNoFollow(child); err != nil {
				return err
			}
			continue
		}
		if err := removeOneEntry(child, isReparse); err != nil {
			return err
		}
	}
	return removeOneEntry(dir, false)
}

func removeOneEntry(path string, isReparse bool) error {
	err := os.Remove(path)
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if !isReparse && errors.Is(err, os.ErrPermission) {
		if attrs, attrErr := fileAttributes(path); attrErr == nil &&
			attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 &&
			attrs&windows.FILE_ATTRIBUTE_READONLY != 0 {
			if p, ptrErr := windows.UTF16PtrFromString(fixLongPath(path)); ptrErr == nil {
				if setErr := windows.SetFileAttributes(p, attrs&^windows.FILE_ATTRIBUTE_READONLY); setErr == nil {
					retryErr := os.Remove(path)
					if retryErr == nil || errors.Is(retryErr, os.ErrNotExist) {
						return nil
					}
					return retryErr
				}
			}
		}
	}
	return err
}

func fixLongPath(path string) string {
	if len(path) < 248 || strings.HasPrefix(path, `\\?\`) || strings.HasPrefix(path, `\\.\`) {
		return path
	}
	if strings.HasPrefix(path, `\\`) {
		return `\\?\UNC\` + strings.TrimPrefix(path, `\\`)
	}
	return `\\?\` + path
}
