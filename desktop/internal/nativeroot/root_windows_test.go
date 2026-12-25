//go:build windows

package nativeroot

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
)

// minifilterLoopOps simulates a Windows filesystem minifilter (such as Sangfor
// UEM secure workspace) that redirects paths via STATUS_REPARSE in PreCreate.
// Go's os.Root passes OBJ_DONT_REPARSE on relative NtCreateFile calls, causing
// the Object Manager to return STATUS_REPARSE_POINT_ENCOUNTERED, which Go maps
// to syscall.ELOOP ("too many levels of symbolic links") when no on-disk NTFS
// reparse buffer exists.
type minifilterLoopOps struct{}

func (minifilterLoopOps) Stat(name string) (os.FileInfo, error) {
	return nil, &os.PathError{Op: "statat", Path: name, Err: syscall.ELOOP}
}

func (minifilterLoopOps) Lstat(name string) (os.FileInfo, error) {
	return nil, &os.PathError{Op: "statat", Path: name, Err: syscall.ELOOP}
}

func (minifilterLoopOps) OpenFile(name string, flag int, perm os.FileMode) (*os.File, error) {
	return nil, &os.PathError{Op: "openat", Path: name, Err: syscall.ELOOP}
}

func (minifilterLoopOps) Mkdir(name string, perm os.FileMode) error {
	return &os.PathError{Op: "mkdirat", Path: name, Err: syscall.ELOOP}
}

func (minifilterLoopOps) MkdirAll(name string, perm os.FileMode) error {
	return &os.PathError{Op: "openat", Path: name, Err: syscall.ELOOP}
}

func (minifilterLoopOps) Remove(name string) error {
	return &os.PathError{Op: "removeat", Path: name, Err: syscall.ELOOP}
}

func (minifilterLoopOps) RemoveAll(name string) error {
	return &os.PathError{Op: "RemoveAll", Path: name, Err: syscall.ELOOP}
}

func (minifilterLoopOps) Rename(oldname, newname string) error {
	return &os.LinkError{Op: "renameat", Old: oldname, New: newname, Err: syscall.ELOOP}
}

func (minifilterLoopOps) Link(oldname, newname string) error {
	return &os.LinkError{Op: "linkat", Old: oldname, New: newname, Err: syscall.ELOOP}
}

func openWithSimulatedMinifilterLoop(t *testing.T, dir string) *Root {
	t.Helper()
	root, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	root.ops = minifilterLoopOps{}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Errorf("close root: %v", err)
		}
	})
	return root
}

func createJunction(t *testing.T, linkPath, targetPath string) {
	t.Helper()
	cmd := exec.Command("cmd", "/c", "mklink", "/J", linkPath, targetPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("mklink /J %s -> %s failed: %v (%s)", linkPath, targetPath, err, out)
	}
}

func TestWindowsMinifilterReparseLoopReadsAndWritesRegularFiles(t *testing.T) {
	dir := t.TempDir()
	root := openWithSimulatedMinifilterLoop(t, dir)

	rel := filepath.Join("remote", "connections.json")

	// Missing file and missing intermediate directory must report os.ErrNotExist
	// without creating directories (Issue #3503: deleting the file still failed with ELOOP).
	if _, err := root.Lstat(rel); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Lstat missing file = %v; want os.ErrNotExist", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "remote")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Lstat created intermediate directory: %v", err)
	}

	// Create parent directory and publish a file via temp + rename (configfile workflow).
	if err := root.MkdirAll("remote", 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	tmp := filepath.Join("remote", ".lithe-config-test.tmp")
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatalf("OpenFile create temp: %v", err)
	}
	if _, err := f.Write([]byte(`{"connections":[]}`)); err != nil {
		_ = f.Close()
		t.Fatalf("Write temp: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("Close temp: %v", err)
	}
	if err := root.Rename(tmp, rel); err != nil {
		t.Fatalf("Rename: %v", err)
	}

	// Lstat + Open + SameFile + read must succeed.
	info, err := root.Lstat(rel)
	if err != nil {
		t.Fatalf("Lstat existing file: %v", err)
	}
	if !info.Mode().IsRegular() {
		t.Fatalf("Lstat mode = %v; want regular file", info.Mode())
	}
	rf, err := root.Open(rel)
	if err != nil {
		t.Fatalf("Open existing file: %v", err)
	}
	openedInfo, err := rf.Stat()
	if err != nil {
		_ = rf.Close()
		t.Fatalf("opened Stat: %v", err)
	}
	if !os.SameFile(info, openedInfo) {
		_ = rf.Close()
		t.Fatal("Lstat and Open FileInfo did not match SameFile")
	}
	data, err := io.ReadAll(rf)
	_ = rf.Close()
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if string(data) != `{"connections":[]}` {
		t.Fatalf("read = %q; want %q", data, `{"connections":[]}`)
	}

	// Hard link, remove, and RemoveAll must also work under minifilter ELOOP.
	linked := filepath.Join("remote", "connections.link")
	if err := root.Link(rel, linked); err != nil {
		t.Fatalf("Link: %v", err)
	}
	if err := root.Remove(linked); err != nil {
		t.Fatalf("Remove linked: %v", err)
	}
	if err := root.RemoveAll("remote"); err != nil {
		t.Fatalf("RemoveAll: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "remote")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("remote directory remained after RemoveAll: %v", err)
	}
}

func TestWindowsMinifilterStatDotCapturesEagerIdentity(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "prefs")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	root := openWithSimulatedMinifilterLoop(t, dir)
	before, err := root.Stat(".")
	if err != nil {
		t.Fatalf("Stat(.): %v", err)
	}
	if err := root.Close(); err != nil {
		t.Fatal(err)
	}
	// Replace directory at the same path; eager FileInfo must detect the change.
	if err := os.Rename(dir, dir+"-retired"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	afterRoot := openWithSimulatedMinifilterLoop(t, dir)
	after, err := afterRoot.Stat(".")
	if err != nil {
		t.Fatalf("Stat(.) after replace: %v", err)
	}
	if os.SameFile(before, after) {
		t.Fatal("Stat(.) failed to detect replaced directory (deferred file ID)")
	}
}

func TestWindowsMinifilterFallbackRejectsJunctionsAndEscapes(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "secret.json")
	if err := os.WriteFile(outsideFile, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	junction := filepath.Join(dir, "remote")
	createJunction(t, junction, outside)

	root := openWithSimulatedMinifilterLoop(t, dir)

	// Intermediate NTFS junction must STILL be rejected with ELOOP even in fallback.
	if _, err := root.Lstat(filepath.Join("remote", "secret.json")); !errors.Is(err, syscall.ELOOP) {
		t.Fatalf("Lstat through junction = %v; want ELOOP", err)
	}
	if _, err := root.Open(filepath.Join("remote", "secret.json")); !errors.Is(err, syscall.ELOOP) {
		t.Fatalf("Open through junction = %v; want ELOOP", err)
	}
	if _, err := root.OpenFile(filepath.Join("remote", "escape.tmp"), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600); !errors.Is(err, syscall.ELOOP) {
		t.Fatalf("OpenFile create through junction = %v; want ELOOP", err)
	}
	if err := root.MkdirAll(filepath.Join("remote", "nested"), 0o700); !errors.Is(err, syscall.ELOOP) {
		t.Fatalf("MkdirAll through junction = %v; want ELOOP", err)
	}
	if err := root.Remove(filepath.Join("remote", "secret.json")); !errors.Is(err, syscall.ELOOP) {
		t.Fatalf("Remove through junction = %v; want ELOOP", err)
	}
	if err := root.RemoveAll("remote"); !errors.Is(err, syscall.ELOOP) {
		t.Fatalf("RemoveAll on junction = %v; want ELOOP", err)
	}
	// Verify outside file was never created, modified, or removed.
	data, err := os.ReadFile(outsideFile)
	if err != nil || string(data) != "secret" {
		t.Fatalf("outside file altered: %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(outside, "escape.tmp")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("outside file created via junction: %v", err)
	}

	// Lexical escapes, alternate data streams, and reserved device names must be rejected.
	for _, bad := range []string{"../outside", `remote\file:stream`, "NUL", "a?b", ""} {
		if _, err := root.Lstat(bad); err == nil {
			t.Fatalf("Lstat(%q) succeeded; want error", bad)
		}
		if _, err := root.Open(bad); err == nil {
			t.Fatalf("Open(%q) succeeded; want error", bad)
		}
	}
}

func TestWindowsMinifilterRemoveAllDoesNotTraverseNestedJunction(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "keep.txt")
	if err := os.WriteFile(outsideFile, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dir, "state")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	createJunction(t, filepath.Join(sub, "escape"), outside)

	root := openWithSimulatedMinifilterLoop(t, dir)
	if err := root.RemoveAll("state"); err != nil {
		t.Fatalf("RemoveAll(state): %v", err)
	}
	data, err := os.ReadFile(outsideFile)
	if err != nil || string(data) != "keep" {
		t.Fatalf("outside file removed or changed through nested junction: %q, %v", data, err)
	}
}

func TestWindowsMinifilterOpenDotAndDirectoryListing(t *testing.T) {
	dir := t.TempDir()
	themes := filepath.Join(dir, "themes")
	if err := os.Mkdir(themes, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(themes, "dark.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	root := openWithSimulatedMinifilterLoop(t, dir)

	dot, err := root.Open(".")
	if err != nil {
		t.Fatalf("Open(.): %v", err)
	}
	dotInfo, err := dot.Stat()
	_ = dot.Close()
	if err != nil || !dotInfo.IsDir() {
		t.Fatalf("Open(.) Stat = %v, %v; want dir", dotInfo, err)
	}

	folder, err := root.Open("themes")
	if err != nil {
		t.Fatalf("Open(themes): %v", err)
	}
	names, err := folder.Readdirnames(-1)
	_ = folder.Close()
	if err != nil || len(names) != 1 || names[0] != "dark.json" {
		t.Fatalf("Readdirnames = %v, %v; want [dark.json]", names, err)
	}
}

func TestWindowsMinifilterRenameReplacesExistingAndRejectsSwappedRoot(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "prefs")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	realRoot, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer realRoot.Close()
	realDot, err := realRoot.Stat(".")
	if err != nil {
		t.Fatal(err)
	}

	root := openWithSimulatedMinifilterLoop(t, dir)
	fallbackDot, err := root.Stat(".")
	if err != nil {
		t.Fatalf("fallback Stat(.): %v", err)
	}
	if !os.SameFile(realDot, fallbackDot) {
		t.Fatal("fallback Stat(.) did not match os.Root.Stat(.) via SameFile")
	}

	// Replace an existing file via atomic temp + Rename.
	rel := filepath.Join("remote", "connections.json")
	if err := root.MkdirAll("remote", 0o700); err != nil {
		t.Fatal(err)
	}
	for _, content := range []string{`{"v":1}`, `{"v":2}`} {
		tmp := filepath.Join("remote", ".lithe-config-replace.tmp")
		f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
		if err != nil {
			t.Fatalf("OpenFile(%s): %v", content, err)
		}
		if _, err := f.Write([]byte(content)); err != nil {
			_ = f.Close()
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		if err := root.Rename(tmp, rel); err != nil {
			t.Fatalf("Rename(%s): %v", content, err)
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, rel))
	if err != nil || string(data) != `{"v":2}` {
		t.Fatalf("replaced file = %q, %v; want {\"v\":2}", data, err)
	}

	// Simulate a virtual/POSIX filesystem where the root directory path is
	// swapped to another directory or junction while the Root handle is open.
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "stolen.txt"), []byte("nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	swapped := filepath.Join(parent, "swapped-root")
	createJunction(t, swapped, outside)
	root.dir = swapped

	// An open Root whose directory path was swapped must refuse fallback operations.
	if _, err := root.Lstat("stolen.txt"); !errors.Is(err, syscall.ELOOP) {
		t.Fatalf("Lstat after root swap = %v; want ELOOP", err)
	}
	if _, err := root.Open("stolen.txt"); !errors.Is(err, syscall.ELOOP) {
		t.Fatalf("Open after root swap = %v; want ELOOP", err)
	}
}
