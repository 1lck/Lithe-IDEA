package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const maxImportBytes = 16 << 20

var errImportPath = errors.New("unsafe migration path")

// Open each directory separately. Root confines even a racing path change;
// Lstat also rejects links that would have stayed inside the root.
func importDirectory(parent *os.Root, name string, create bool) (*os.Root, error) {
	info, err := parent.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) && create {
		if err := parent.Mkdir(name, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		info, err = parent.Lstat(name)
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errImportPath
	}
	return parent.OpenRoot(name)
}

// The system configuration directory is the trust boundary, not a workspace,
// a path from settings.json, or an arbitrary -state supplied on the command line.
func importRoot(base, dir string, create bool) (*os.Root, error) {
	rel, err := filepath.Rel(base, dir)
	if err != nil || !filepath.IsAbs(base) || !filepath.IsLocal(rel) || rel == "." || filepath.Clean(dir) != dir {
		return nil, errImportPath
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		next, openErr := importDirectory(root, part, create)
		root.Close()
		if openErr != nil {
			return nil, openErr
		}
		root = next
	}
	return root, nil
}

// nil means absent. An empty, oversized or non-regular file is not absence.
func importRead(root *os.Root, name string, limit int64) ([]byte, error) {
	if root == nil {
		return nil, nil
	}
	info, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errImportPath
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, errImportPath
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if int64(len(data)) > limit {
		return nil, errImportPath
	}
	return data, err
}

// Publish complete private files only. A new file never replaces an existing
// one; a merge rechecks the original under the inter-process import lock.
func importWrite(root *os.Root, name string, before, data []byte) (err error) {
	if len(data) > maxImportBytes {
		return errImportPath
	}
	var nonce [12]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	temp := ".import-" + hex.EncodeToString(nonce[:])
	file, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if temp != "" {
			err = errors.Join(err, root.Remove(temp))
		}
	}()
	if _, err = file.Write(data); err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	if before == nil {
		return root.Link(temp, name)
	}
	current, err := importRead(root, name, maxImportBytes)
	if err != nil || !bytes.Equal(current, before) {
		return errImportPath
	}
	if err := root.Rename(temp, name); err != nil {
		return err
	}
	temp = ""
	return nil
}
