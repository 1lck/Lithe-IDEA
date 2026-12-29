//go:build windows

package nativeroot

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Note: Windows 连接列表的兼容范围见 .agents/notes/implemented/bug-fix/2026-12-25-windows-minifilter-reparse-nativeroot.md
// Root uses one directory handle for both strict and minifilter opens. os.Root
// does not expose its handle; opening the directory a second time by name could
// bind the two paths to different directories.
type Root struct {
	mu     sync.Mutex // protects the borrowed directory handle against Close
	dir    *os.File
	create func(*windows.OBJECT_ATTRIBUTES, uint32, uint32, uint32) (windows.Handle, error)
}

func openRoot(dir string) (*Root, error) {
	// Go handles long paths and opens read-only directories with backup
	// semantics and without delete sharing. Do not follow a junction at dir.
	f, err := os.OpenFile(dir, os.O_RDONLY|windows.O_FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, err
	}
	if err := checkHandle(windows.Handle(f.Fd()), true); err != nil {
		return nil, errors.Join(&os.PathError{Op: "open", Path: dir, Err: err}, f.Close())
	}
	return &Root{dir: f, create: ntCreate}, nil
}

func (r *Root) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.dir == nil {
		return os.ErrClosed
	}
	err := r.dir.Close()
	r.dir = nil
	return err
}

func (r *Root) Stat(name string) (os.FileInfo, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.dir == nil {
		return nil, os.ErrClosed
	}
	if name != "." {
		return nil, &os.PathError{Op: "stat", Path: name, Err: os.ErrInvalid}
	}
	return r.dir.Stat()
}

// Validate all components before creating even the first directory. Do not
// clean away dot components, trailing separators or Win32 aliases before NT I/O.
func components(name string) ([]string, error) {
	if !utf8.ValidString(name) || !filepath.IsLocal(name) || strings.ContainsAny(name, `<>:"|?*`) {
		return nil, os.ErrInvalid
	}
	parts := strings.Split(filepath.FromSlash(name), `\`)
	for _, part := range parts {
		if part == "" || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
			return nil, os.ErrInvalid
		}
		base, _, _ := strings.Cut(part, ".")
		if base != "" && !filepath.IsLocal(strings.TrimRight(base, " ")) {
			return nil, os.ErrInvalid
		}
		units := 0
		for _, c := range part {
			units += utf16.RuneLen(c)
			if c < ' ' || units > 255 {
				return nil, os.ErrInvalid
			}
		}
	}
	return parts, nil
}

func ntError(err error) error {
	status, ok := err.(windows.NTStatus)
	if !ok {
		return err
	}
	switch status {
	case windows.STATUS_REPARSE_POINT_ENCOUNTERED:
		return syscall.ELOOP
	case windows.STATUS_OBJECT_NAME_COLLISION:
		return syscall.EEXIST
	case windows.STATUS_NOT_A_DIRECTORY:
		return syscall.ENOTDIR
	case windows.STATUS_FILE_IS_A_DIRECTORY:
		return syscall.EISDIR
	}
	return status.Errno()
}

func ntCreate(oa *windows.OBJECT_ATTRIBUTES, access, disposition, options uint32) (windows.Handle, error) {
	share := uint32(windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE)
	if options&windows.FILE_DIRECTORY_FILE == 0 {
		share |= windows.FILE_SHARE_DELETE
	}
	var h windows.Handle
	err := windows.NtCreateFile(&h, access|windows.SYNCHRONIZE, oa, new(windows.IO_STATUS_BLOCK), nil,
		windows.FILE_ATTRIBUTE_NORMAL, share, disposition, options, 0, 0)
	return h, err
}

func checkHandle(h windows.Handle, directory bool) error {
	kind, err := windows.GetFileType(h)
	if err != nil {
		return err
	}
	if kind != windows.FILE_TYPE_DISK {
		return os.ErrInvalid
	}
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return err
	}
	attrs := info.FileAttributes
	if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return syscall.ELOOP
	}
	if attrs&windows.FILE_ATTRIBUTE_DEVICE != 0 {
		return os.ErrInvalid
	}
	if directory && attrs&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return syscall.ENOTDIR
	}
	if !directory && attrs&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
		return syscall.EISDIR
	}
	return nil
}

// FILE_OPEN_REPARSE_POINT protects only the final component. Pass exactly one
// validated name, and never retry an error from checking the returned handle.
func (r *Root) child(parent windows.Handle, name string, access, disposition, kind uint32) (windows.Handle, error) {
	component, err := windows.NewNTUnicodeString(name)
	if err != nil {
		return 0, err
	}
	oa := windows.OBJECT_ATTRIBUTES{
		RootDirectory: parent,
		ObjectName:    component,
		Attributes:    windows.OBJ_CASE_INSENSITIVE | windows.OBJ_DONT_REPARSE,
	}
	oa.Length = uint32(unsafe.Sizeof(oa))
	options := kind | windows.FILE_OPEN_REPARSE_POINT | windows.FILE_SYNCHRONOUS_IO_NONALERT
	h, err := r.create(&oa, access, disposition, options)
	if err == windows.STATUS_REPARSE_POINT_ENCOUNTERED {
		oa.Attributes &^= windows.OBJ_DONT_REPARSE
		h, err = r.create(&oa, access, disposition, options)
	}
	if err != nil {
		return 0, ntError(err)
	}
	if err := checkHandle(h, kind == windows.FILE_DIRECTORY_FILE); err != nil {
		return 0, errors.Join(err, windows.CloseHandle(h))
	}
	return h, nil
}

// Hold all parents without delete sharing through the final operation. In
// particular, Rename must not walk the destination's parent a second time.
func (r *Root) walk(dirs []string, mkdir bool, visit func(windows.Handle) error) (err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.dir == nil {
		return os.ErrClosed
	}
	parent := windows.Handle(r.dir.Fd())
	const access = windows.FILE_GENERIC_READ | windows.FILE_TRAVERSE
	for i, name := range dirs {
		disposition := uint32(windows.FILE_OPEN)
		if mkdir {
			disposition = windows.FILE_CREATE
		}
		h, openErr := r.child(parent, name, access, disposition, windows.FILE_DIRECTORY_FILE)
		if mkdir && errors.Is(openErr, syscall.EEXIST) {
			// Go's MkdirAll can hide ELOOP from the follow-up Lstat behind
			// EEXIST. Probe the existing entry directly, with the same strict
			// first lookup as Lstat. A collision alone never relaxes lookup.
			collision := openErr
			h, openErr = r.child(parent, name, access, windows.FILE_OPEN, windows.FILE_DIRECTORY_FILE)
			if openErr != nil && i == len(dirs)-1 {
				return errors.Join(collision, openErr)
			}
		}
		if openErr != nil {
			return openErr
		}
		defer func() { err = errors.Join(err, windows.CloseHandle(h)) }()
		parent = h
	}
	if visit == nil {
		return nil
	}
	return visit(parent)
}

func (r *Root) MkdirAll(name string, perm os.FileMode) error {
	if perm != 0o700 {
		return &os.PathError{Op: "mkdir", Path: name, Err: os.ErrInvalid}
	}
	if name == "." {
		_, err := r.Stat(name)
		return err
	}
	parts, err := components(name)
	if err == nil {
		err = r.walk(parts, true, nil)
	}
	if err != nil {
		return &os.PathError{Op: "mkdir", Path: name, Err: err}
	}
	return nil
}

func (r *Root) openFile(name string, access, disposition uint32) (*os.File, error) {
	parts, err := components(name)
	if err != nil {
		return nil, err
	}
	var f *os.File
	last := len(parts) - 1
	err = r.walk(parts[:last], false, func(parent windows.Handle) error {
		h, err := r.child(parent, parts[last], access, disposition, windows.FILE_NON_DIRECTORY_FILE)
		if err != nil {
			return err
		}
		f = os.NewFile(uintptr(h), name)
		return nil
	})
	if err != nil && f != nil {
		return nil, errors.Join(err, f.Close())
	}
	return f, err
}

func (r *Root) Lstat(name string) (os.FileInfo, error) {
	f, err := r.openFile(name, windows.FILE_READ_ATTRIBUTES, windows.FILE_OPEN)
	if err != nil {
		return nil, &os.PathError{Op: "lstat", Path: name, Err: err}
	}
	info, err := f.Stat()
	return info, errors.Join(err, f.Close())
}

func (r *Root) OpenFile(name string, flag int, perm os.FileMode) (*os.File, error) {
	if !validOpen(flag, perm) {
		return nil, &os.PathError{Op: "open", Path: name, Err: os.ErrInvalid}
	}
	access, disposition := uint32(windows.FILE_GENERIC_READ), uint32(windows.FILE_OPEN)
	if flag&os.O_RDWR != 0 {
		access |= windows.FILE_GENERIC_WRITE
	}
	if flag == createTemp {
		disposition = windows.FILE_CREATE
	}
	f, err := r.openFile(name, access, disposition)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: name, Err: err}
	}
	return f, nil
}

const deleteAccess = windows.DELETE | windows.FILE_READ_ATTRIBUTES

func (r *Root) Remove(name string) error {
	f, err := r.openFile(name, deleteAccess, windows.FILE_OPEN)
	if err == nil {
		deleteFile := byte(1) // FILE_DISPOSITION_INFORMATION.DeleteFile
		err = windows.NtSetInformationFile(windows.Handle(f.Fd()), new(windows.IO_STATUS_BLOCK),
			&deleteFile, 1, windows.FileDispositionInformation)
		err = errors.Join(ntError(err), f.Close())
	}
	if err != nil {
		return &os.PathError{Op: "remove", Path: name, Err: err}
	}
	return nil
}

func (r *Root) Rename(oldname, newname string) error {
	oldParts, err := components(oldname)
	if err == nil {
		_, err = components(newname)
	}
	if err == nil && !sameParent(oldname, newname) {
		err = os.ErrInvalid
	}
	if err == nil {
		last := len(oldParts) - 1
		err = r.walk(oldParts[:last], false, func(parent windows.Handle) error {
			return r.renameAt(parent, oldParts[last], filepath.Base(newname))
		})
	}
	if err != nil {
		return &os.LinkError{Op: "rename", Old: oldname, New: newname, Err: err}
	}
	return nil
}

func (r *Root) renameAt(parent windows.Handle, oldname, newname string) (err error) {
	source, err := r.child(parent, oldname, deleteAccess, windows.FILE_OPEN, windows.FILE_NON_DIRECTORY_FILE)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, windows.CloseHandle(source)) }()

	// Match Go's FILE_RENAME_INFORMATION_EX layout, including native HANDLE
	// alignment. Length counts UTF-16 bytes, excluding the terminator.
	var info struct {
		Flags          uint32
		RootDirectory  windows.Handle
		FileNameLength uint32
		FileName       [windows.MAX_PATH]uint16
	}
	name, err := windows.UTF16FromString(newname)
	if err != nil {
		return err
	}
	info.RootDirectory = parent
	info.FileNameLength = uint32((len(name) - 1) * 2)
	copy(info.FileName[:], name)

	// Both information classes take the same pinned parent and single leaf.
	// Unlike a path-based retry, neither needs to resolve the directory again.
	rename := func(class uint32) error {
		return windows.NtSetInformationFile(source, new(windows.IO_STATUS_BLOCK),
			(*byte)(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), class)
	}
	target, lookupErr := r.child(parent, newname, windows.FILE_READ_ATTRIBUTES, windows.FILE_OPEN, windows.FILE_NON_DIRECTORY_FILE)
	if errors.Is(lookupErr, os.ErrNotExist) {
		// If another writer creates the target now, do not overwrite it.
		return ntError(rename(windows.FileRenameInformation))
	}
	if lookupErr != nil {
		return lookupErr
	}
	const fileRenameInformationEx = 65 // not exported by x/sys/windows v0.51.0
	info.Flags = windows.FILE_RENAME_REPLACE_IF_EXISTS | windows.FILE_RENAME_POSIX_SEMANTICS
	renameErr := rename(fileRenameInformationEx)
	closeErr := windows.CloseHandle(target)
	if closeErr != nil {
		return errors.Join(ntError(renameErr), closeErr)
	}
	switch renameErr {
	case windows.STATUS_INVALID_INFO_CLASS, windows.STATUS_NOT_SUPPORTED, windows.STATUS_INVALID_PARAMETER:
		// Older volumes lack POSIX replace and require the target to be closed.
		info.Flags = windows.FILE_RENAME_REPLACE_IF_EXISTS
		return ntError(rename(windows.FileRenameInformation))
	default:
		return ntError(renameErr)
	}
}
