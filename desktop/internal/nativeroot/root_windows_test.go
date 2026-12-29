//go:build windows

package nativeroot

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// Simulate the minifilter at the NT boundary, not after path resolution. Each
// retry must open exactly the same component relative to the same live handle.
func simulateMinifilter(t *testing.T, root *Root) {
	t.Helper()
	var blocked windows.OBJECT_ATTRIBUTES
	var retries int
	root.create = func(oa *windows.OBJECT_ATTRIBUTES, access, disposition, options uint32) (windows.Handle, error) {
		name := oa.ObjectName.String()
		if oa.RootDirectory == 0 || name == "" || strings.ContainsAny(name, `\/:`) || options&windows.FILE_OPEN_REPARSE_POINT == 0 {
			t.Fatalf("unsafe relative open: parent=%v name=%q options=%x", oa.RootDirectory, name, options)
		}
		if oa.Attributes&windows.OBJ_DONT_REPARSE != 0 {
			blocked = *oa
			return 0, windows.STATUS_REPARSE_POINT_ENCOUNTERED
		}
		if blocked.RootDirectory != oa.RootDirectory || blocked.ObjectName.String() != name {
			t.Fatalf("retry changed parent or name for %q", name)
		}
		blocked = windows.OBJECT_ATTRIBUTES{}
		retries++
		return ntCreate(oa, access, disposition, options)
	}
	t.Cleanup(func() {
		if retries == 0 {
			t.Error("no minifilter retry exercised")
		}
	})
}

func createJunction(t *testing.T, linkPath, targetPath string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "cmd.exe", "/d", "/c", "mklink", "/J", linkPath, targetPath)
	cmd.WaitDelay = 2 * time.Second
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("mklink /J %q -> %q: %v (%s)", linkPath, targetPath, errors.Join(err, ctx.Err()), out)
	}
}

func TestWindowsMinifilterReparseLoopReadsAndWritesRegularFiles(t *testing.T) {
	dir := t.TempDir()
	root := openTestRoot(t, dir)
	simulateMinifilter(t, root)
	checkSnapshot(t, dir, root)
	if err := root.MkdirAll(`remote/配置`, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, `remote\配置\temp`), []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := root.Rename(`remote/配置/temp`, `remote\配置\列表🔑.json`); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, `remote\配置\列表🔑.json`)); err != nil || string(data) != "ok" {
		t.Fatalf("Unicode rename = %q, %v", data, err)
	}
}

func TestWindowsMinifilterStatDotCapturesEagerIdentity(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "prefs")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	root, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	before, statErr := root.Stat(".")
	if err := errors.Join(statErr, root.Close()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, dir+"-retired"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	after, err := openTestRoot(t, dir).Stat(".")
	if err != nil || os.SameFile(before, after) {
		t.Fatalf("Stat(.) did not distinguish the replacement: %v", err)
	}
	if _, err := root.Stat("."); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("closed Stat = %v", err)
	}
	requireOpenError(t, root, "new", os.O_CREATE|os.O_EXCL|os.O_RDWR, os.ErrClosed)
	if err := root.MkdirAll(".", 0o700); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("closed MkdirAll = %v", err)
	}
}

func TestWindowsSnapshotKeepsOpenedRootWhenAliasChanges(t *testing.T) {
	parent, original, replacement := t.TempDir(), t.TempDir(), t.TempDir()
	for _, dir := range []string{original, replacement} {
		if err := os.Mkdir(filepath.Join(dir, "prefs"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	alias := filepath.Join(parent, "alias")
	createJunction(t, alias, original)
	root := openTestRoot(t, filepath.Join(alias, "prefs"))
	simulateMinifilter(t, root)
	// Only the ancestor alias changes. No operation may resolve the root again.
	if err := os.Remove(alias); err != nil {
		t.Fatal(err)
	}
	createJunction(t, alias, replacement)
	checkSnapshot(t, filepath.Join(original, "prefs"), root)
	if _, err := os.Stat(filepath.Join(replacement, "prefs", "remote")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("replacement root touched: %v", err)
	}
}

func TestWindowsMinifilterFallbackRejectsJunctionsAndEscapes(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	secret := filepath.Join(outside, "secret.json")
	if err := os.WriteFile(secret, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "temp"), []byte("temp"), 0o600); err != nil {
		t.Fatal(err)
	}
	junction := filepath.Join(dir, "remote")
	createJunction(t, junction, outside)
	if alias, err := Open(junction); alias != nil {
		t.Fatalf("opened a junction as root: %v", errors.Join(err, alias.Close()))
	} else if !errors.Is(err, syscall.ELOOP) {
		t.Fatalf("Open(junction) = %v", err)
	}
	root := openTestRoot(t, dir)
	simulateMinifilter(t, root)
	const name = `remote\secret.json`
	if _, err := root.Lstat(name); !errors.Is(err, syscall.ELOOP) {
		t.Fatalf("Lstat through junction = %v", err)
	}
	requireOpenError(t, root, name, os.O_RDWR, syscall.ELOOP)
	requireOpenError(t, root, "remote/escape.tmp", os.O_CREATE|os.O_EXCL|os.O_RDWR, syscall.ELOOP)
	if err := root.MkdirAll("remote/child", 0o700); !errors.Is(err, syscall.ELOOP) {
		t.Fatalf("MkdirAll through junction = %v", err)
	}
	if err := root.Remove(name); !errors.Is(err, syscall.ELOOP) {
		t.Fatalf("Remove through junction = %v", err)
	}
	if err := root.Rename(name, "remote/stolen"); !errors.Is(err, syscall.ELOOP) {
		t.Fatalf("Rename through junction = %v", err)
	}
	if err := root.Rename("temp", "remote"); err == nil {
		t.Fatal("replaced a junction")
	}
	if err := root.Remove("remote"); err == nil {
		t.Fatal("removed a junction")
	}
	if data, err := os.ReadFile(secret); err != nil || string(data) != "secret" {
		t.Fatalf("outside file altered: %q, %v", data, err)
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 1 {
		t.Fatalf("unexpected outside entries: %v, %v", entries, err)
	}
}

func TestWindowsSnapshotRejectsAmbiguousNamesBeforeCreation(t *testing.T) {
	dir := t.TempDir()
	root := openTestRoot(t, dir)
	for _, bad := range []string{"", "../outside", `C:drive`, `\rooted`, `\\host\share`, `a\..\b`, `a\.\b`,
		`a\\b`, `a/`, `a\b:stream`, "NUL", "COM1.txt", "a?b", "a*b", "a.", "a ", "a\x00b", "a\xff", "a/" + strings.Repeat("x", 256)} {
		if _, err := root.Lstat(bad); !errors.Is(err, os.ErrInvalid) {
			t.Fatalf("Lstat(%q) = %v", bad, err)
		}
		requireOpenError(t, root, bad, os.O_CREATE|os.O_EXCL|os.O_RDWR, os.ErrInvalid)
		if err := root.MkdirAll(bad, 0o700); !errors.Is(err, os.ErrInvalid) {
			t.Fatalf("MkdirAll(%q) = %v", bad, err)
		}
	}
	if err := root.MkdirAll("remote", 0o777); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("unsupported mode = %v", err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("invalid requests created entries: %v, %v", entries, err)
	}
}

func TestWindowsMinifilterMkdirAllEExistWithLstatELOOP(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "remote", "nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	root := openTestRoot(t, dir)
	var probes int
	root.create = func(oa *windows.OBJECT_ATTRIBUTES, access, disposition, options uint32) (windows.Handle, error) {
		// Let mkdir return the real collision. Only the subsequent no-follow
		// lookup of the existing directory hits the minifilter.
		if disposition == windows.FILE_OPEN && oa.Attributes&windows.OBJ_DONT_REPARSE != 0 {
			probes++
			return 0, windows.STATUS_REPARSE_POINT_ENCOUNTERED
		}
		return ntCreate(oa, access, disposition, options)
	}
	for _, target := range []string{".", "remote", `remote\nested`} {
		if err := root.MkdirAll(target, 0o700); err != nil {
			t.Fatalf("MkdirAll(%q): %v", target, err)
		}
	}
	if probes == 0 {
		t.Fatal("no existing-directory lookup reached the filter")
	}
	if err := root.MkdirAll("file", 0o700); !errors.Is(err, os.ErrExist) {
		t.Fatalf("MkdirAll on regular file = %v", err)
	}
	if err := root.MkdirAll("file/sub", 0o700); !errors.Is(err, syscall.ENOTDIR) {
		t.Fatalf("MkdirAll under regular file = %v", err)
	}
}

func TestWindowsSnapshotOrdinaryErrorsNeverRelaxLookup(t *testing.T) {
	root := openTestRoot(t, t.TempDir())
	root.create = func(oa *windows.OBJECT_ATTRIBUTES, access, disposition, options uint32) (windows.Handle, error) {
		if oa.Attributes&windows.OBJ_DONT_REPARSE == 0 {
			t.Fatal("ordinary error retried without OBJ_DONT_REPARSE")
		}
		if disposition == windows.FILE_CREATE {
			return 0, windows.STATUS_OBJECT_NAME_COLLISION
		}
		return 0, windows.STATUS_ACCESS_DENIED
	}
	requireOpenError(t, root, "config", os.O_RDONLY, os.ErrPermission)
	requireOpenError(t, root, "config", os.O_CREATE|os.O_EXCL|os.O_RDWR, os.ErrExist)
	if _, err := root.Lstat("config"); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("Lstat = %v", err)
	}
	if err := root.Remove("config"); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("Remove = %v", err)
	}
	if err := root.Rename("config", "new"); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("Rename = %v", err)
	}
	if err := root.MkdirAll("remote", 0o700); !errors.Is(err, os.ErrExist) || !errors.Is(err, os.ErrPermission) {
		t.Fatalf("MkdirAll lost collision or probe failure: %v", err)
	}
}
