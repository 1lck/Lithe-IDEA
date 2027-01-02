package nativeplugin

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackagetest"
)

func options(t testing.TB, root, name string) Options {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	return Options{Execution: Execution{Mode: InProcess}, Package: root, Library: name, SHA256: fmt.Sprintf("%x", sha256.Sum256(data)), PluginID: "dev.lithe.test.native", Surface: "toolWindow:test", Locale: "zh-CN"}
}

func TestRejectInvalidSource(t *testing.T) {
	dir := t.TempDir()
	name := "test" + libraryExt
	if err := os.WriteFile(filepath.Join(dir, name), []byte("not an image"), 0600); err != nil {
		t.Fatal(err)
	}
	o := options(t, dir, name)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Open(ctx, o); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled open: %v", err)
	}
	for _, bad := range []string{"", "../" + name, "./" + name, "dir//" + name, "dir/../" + name, "dir\\" + name, "C:" + name, "/" + name, " " + name, "bad\x00" + name, name + ".txt"} {
		badOpts := o
		badOpts.Library = bad
		if _, err := Open(t.Context(), badOpts); err == nil || !strings.Contains(err.Error(), "path") {
			t.Errorf("path %q: %v", bad, err)
		}
	}
	badLimit := o
	badLimit.MaxPending = 257
	if _, err := Open(t.Context(), badLimit); err == nil || !strings.Contains(err.Error(), "maxPending") {
		t.Fatalf("expected invalid maxPending before loading the image: %v", err)
	}
	for _, digest := range []string{"", strings.ToUpper(o.SHA256), strings.Repeat("z", 64), strings.Repeat("0", 64)} {
		badOpts := o
		badOpts.SHA256 = digest
		if _, err := Open(t.Context(), badOpts); err == nil || !strings.Contains(err.Error(), "SHA-256") {
			t.Errorf("digest %q: %v", digest, err)
		}
	}
	if _, err := Open(t.Context(), o); err == nil {
		t.Fatal("loaded invalid dynamic library")
	}
	if err := os.Mkdir(filepath.Join(dir, "folder"+libraryExt), 0700); err != nil {
		t.Fatal(err)
	}
	o.Library = "folder" + libraryExt
	if _, err := Open(t.Context(), o); err == nil || strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("directory must be rejected before hashing: %v", err)
	}
}

func TestLoaderLimits(t *testing.T) {
	s := LoaderStats{MappedFileBytes: maxMappedFileBytes - 42}
	if !s.admits(42) || s.admits(43) {
		t.Fatal("wrong cumulative mapped file byte limit")
	}
	if (LoaderStats{Mappings: maxImages}).admits(1) || (LoaderStats{LoadAttempts: maxLoadAttempts}).admits(1) {
		t.Fatal("allowed an unbounded mapping or failure cache")
	}
}

// writeLibrary puts one package file in place and reports its digest.
func writeLibrary(t testing.TB, root, name string, data []byte) string {
	t.Helper()
	target := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func TestRejectInvalidDependencyDeclarations(t *testing.T) {
	dir := t.TempDir()
	name := "entry" + libraryExt
	writeLibrary(t, dir, name, []byte("not an image"))
	o := options(t, dir, name)
	valid := Dependency{Library: "lib/helper" + libraryExt, SHA256: strings.Repeat("a", 64)}
	many := make([]Dependency, maxDependencies+1)
	for i := range many {
		many[i] = Dependency{Library: fmt.Sprintf("lib/helper%d%s", i, libraryExt), SHA256: valid.SHA256}
	}
	for _, tc := range []struct {
		name, want   string
		dependencies []Dependency
	}{
		{"empty path", "path", []Dependency{{Library: "", SHA256: valid.SHA256}}},
		{"escaping path", "path", []Dependency{{Library: "../helper" + libraryExt, SHA256: valid.SHA256}}},
		{"backslash", "path", []Dependency{{Library: `lib\helper` + libraryExt, SHA256: valid.SHA256}}},
		{"foreign suffix", "path", []Dependency{{Library: "lib/helper.txt", SHA256: valid.SHA256}}},
		{"missing digest", "SHA-256", []Dependency{{Library: valid.Library, SHA256: ""}}},
		{"uppercase digest", "SHA-256", []Dependency{{Library: valid.Library, SHA256: strings.ToUpper(valid.SHA256)}}},
		{"entry library", "entry library itself", []Dependency{{Library: name, SHA256: o.SHA256}}},
		{"case alias of entry", "entry library itself", []Dependency{{Library: "ENTRY" + libraryExt, SHA256: o.SHA256}}},
		{"repeated path", "repeated path", []Dependency{valid, valid}},
		{"repeated file name", "repeated file name", []Dependency{valid, {Library: "other/HELPER" + libraryExt, SHA256: valid.SHA256}}},
		{"too many", "too many", many},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := o
			bad.Dependencies = tc.dependencies
			before := Stats()
			if _, err := Open(t.Context(), bad); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
			if after := Stats(); after != before {
				t.Fatalf("a rejected declaration still staged or mapped: %+v -> %+v", before, after)
			}
		})
	}
}

func TestDependencyBytesVerifiedBeforeLoading(t *testing.T) {
	dir := t.TempDir()
	name := "entry" + libraryExt
	writeLibrary(t, dir, name, []byte("not an image"))
	o := options(t, dir, name)
	o.Dependencies = []Dependency{{Library: "lib/helper" + libraryExt, SHA256: strings.Repeat("a", 64)}}
	writeLibrary(t, dir, "lib/helper"+libraryExt, []byte("unverified dependency bytes"))
	staging := t.TempDir()
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(key, staging)
	}
	before := Stats()
	if _, err := Open(t.Context(), o); err == nil || !strings.Contains(err.Error(), "native dependency SHA-256 mismatch") {
		t.Fatalf("loaded an entry library with unverified dependencies: %v", err)
	}
	// A dependency the package no longer holds is not a launch failure either:
	// nothing may reach the OS loader with an unresolved import.
	missing := o
	missing.Dependencies = []Dependency{{Library: "lib/gone" + libraryExt, SHA256: strings.Repeat("a", 64)}}
	if _, err := Open(t.Context(), missing); err == nil || errors.Is(err, ErrLaunch) {
		t.Fatalf("missing dependency reported as a launch: %v", err)
	}
	after := Stats()
	if after.LoadAttempts != before.LoadAttempts || after.Mappings != before.Mappings || after.MappedFileBytes != before.MappedFileBytes ||
		after.CleanupFailures != before.CleanupFailures {
		t.Fatalf("unverified dependencies reached the loader: %+v -> %+v", before, after)
	}
	if files, err := os.ReadDir(staging); err != nil || len(files) != 0 {
		t.Fatalf("staged images left on disk: %v, %v", files, err)
	}
}

// TestDependencyNameNotOwnedBeforeLoader guards #3324 review P1: a load that fails
// during staging (a later dependency digest mismatch) or is cancelled before the OS
// loader runs must not permanently own the dependency file names it staged. Uses
// synthetic bytes and unique names so it never collides with a real mapped image.
func TestDependencyNameNotOwnedBeforeLoader(t *testing.T) {
	dir := t.TempDir()
	staging := t.TempDir()
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(key, staging)
	}
	entry := "rollback-entry" + libraryExt
	writeLibrary(t, dir, entry, []byte("synthetic entry"))
	o := options(t, dir, entry)
	helper := "rollback-helper" + libraryExt
	helperDigest := writeLibrary(t, dir, helper, []byte("helper bytes"))
	extra := "rollback-extra" + libraryExt
	writeLibrary(t, dir, extra, []byte("extra bytes"))

	// A second dependency whose digest mismatches fails during staging, before the
	// OS loader is called.
	bad := o
	bad.Dependencies = []Dependency{
		{Library: helper, SHA256: helperDigest},
		{Library: extra, SHA256: strings.Repeat("0", 64)},
	}
	if _, err := Open(t.Context(), bad); err == nil || !strings.Contains(err.Error(), "native dependency SHA-256 mismatch") {
		t.Fatalf("multi-dependency staging failure: %v", err)
	}
	if files, err := os.ReadDir(staging); err != nil || len(files) != 0 {
		t.Fatalf("failed staging left images: %v, %v", files, err)
	}

	// Cancellation before the loader must not own the names either.
	cancelled, cancelNow := context.WithCancel(t.Context())
	cancelNow()
	if _, err := Open(cancelled, bad); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled open: %v", err)
	}

	// The helper name was staged but never mapped: declaring it again with other
	// bytes must reach verification (SHA mismatch), not be refused as already owned.
	retry := o
	retry.Dependencies = []Dependency{{Library: helper, SHA256: strings.Repeat("1", 64)}}
	_, err := Open(t.Context(), retry)
	if err == nil || !strings.Contains(err.Error(), "native dependency SHA-256 mismatch") {
		t.Fatalf("dependency name permanently owned before the loader ran: %v", err)
	}
}

func TestDependencyFileNameOwnedByAnotherImage(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	staging := t.TempDir()
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(key, staging)
	}
	library := "owned-helper" + libraryExt
	writeLibrary(t, first, "first"+libraryExt, []byte("first image"))
	o := options(t, first, "first"+libraryExt)
	o.Dependencies = []Dependency{{Library: library, SHA256: writeLibrary(t, first, library, []byte("first dependency"))}}
	writeLibrary(t, second, "second"+libraryExt, []byte("second image"))
	other := options(t, second, "second"+libraryExt)
	other.Dependencies = []Dependency{{Library: library, SHA256: writeLibrary(t, second, library, []byte("second dependency"))}}
	// The first image verifies and stages its dependency before the OS loader
	// refuses the synthetic image, so the process now owns that file name.
	if _, err := Open(t.Context(), o); !errors.Is(err, ErrLaunch) {
		t.Fatalf("first image: %v", err)
	}
	before := Stats()
	if _, err := Open(t.Context(), other); err == nil || !strings.Contains(err.Error(), "already occupies this dependency file name") {
		t.Fatalf("second image reused a mapped dependency file name: %v", err)
	}
	if after := Stats(); after.LoadAttempts != before.LoadAttempts || after.Mappings != before.Mappings {
		t.Fatalf("conflicting dependency reached the loader: %+v -> %+v", before, after)
	}
	if files, err := os.ReadDir(staging); err != nil || len(files) != 0 {
		t.Fatalf("staged images left on disk: %v, %v", files, err)
	}
}

func TestFailedImageNotRestaged(t *testing.T) {
	dir := t.TempDir()
	name := "bad" + libraryExt
	file := filepath.Join(dir, name)
	if err := os.WriteFile(file, []byte("invalid image for repeated load"), 0600); err != nil {
		t.Fatal(err)
	}
	o := options(t, dir, name)
	staging := t.TempDir()
	for _, key := range []string{"TMPDIR", "TMP", "TEMP", "LOCALAPPDATA"} {
		t.Setenv(key, staging)
	}
	if runtime.GOOS == "windows" {
		staging = filepath.Join(staging, "Lithe", "native-snapshots")
		if err := os.MkdirAll(staging, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	var mapped []string
	previous := Mapping
	Mapping = func(Options) func(string) { return func(file string) { mapped = append(mapped, file) } }
	t.Cleanup(func() { Mapping = previous })
	before := Stats()
	if _, err := Open(t.Context(), o); !errors.Is(err, ErrLaunch) {
		t.Fatalf("first attempt: %v", err)
	}
	if n := Stats().LoadAttempts - before.LoadAttempts; uint64(len(mapped)) != uint64(n) || strings.Join(mapped, "") != "" {
		t.Fatalf("%d attempts ended with the mapped files %q", n, mapped)
	}
	if files, err := os.ReadDir(staging); err != nil || len(files) != 0 {
		t.Fatalf("snapshot left on disk: %v, %v", files, err)
	}
	// A verified rejection must not need another writable staging directory.
	for _, key := range []string{"TMPDIR", "TMP", "TEMP", "LOCALAPPDATA"} {
		t.Setenv(key, file)
	}
	if _, err := Open(t.Context(), o); !errors.Is(err, ErrLaunch) {
		t.Fatalf("repeated attempt: %v", err)
	}
	if err := os.WriteFile(file, []byte("changed image for repeated load"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(t.Context(), o); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("negative hit skipped verification: %v", err)
	}
	after := Stats()
	if after.Checks-before.Checks != 3 || after.LoadAttempts-before.LoadAttempts > 1 || after.Snapshots-before.Snapshots > 1 ||
		after.Mappings != before.Mappings || after.MappedFileBytes != before.MappedFileBytes || after.CleanupFailures != before.CleanupFailures {
		t.Fatalf("unexpected staging or mapping: %+v -> %+v", before, after)
	}
}

func TestSnapshotDirSkipsNoexecRoot(t *testing.T) {
	blocked, usable := t.TempDir(), t.TempDir()
	executable := func(dir string) error {
		if strings.HasPrefix(dir, blocked+string(os.PathSeparator)) {
			return errors.New("noexec")
		}
		return nil
	}
	dir, err := snapshotDir([]string{blocked, usable}, executable)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Remove(dir); err != nil {
			t.Error(err)
		}
	})
	if !strings.HasPrefix(dir, usable+string(os.PathSeparator)) {
		t.Fatalf("snapshot %q not under usable root %q", dir, usable)
	}
	if entries, err := os.ReadDir(blocked); err != nil || len(entries) != 0 {
		t.Fatalf("noexec root kept %v, %v", entries, err)
	}
}

func TestSnapshotDirFailsWhenNoRootUsable(t *testing.T) {
	root := t.TempDir()
	noexec := func(string) error { return errors.New("noexec") }
	if dir, err := snapshotDir([]string{root}, noexec); err == nil || dir != "" {
		t.Fatalf("snapshot %q, %v", dir, err)
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Fatalf("failed snapshot kept %v, %v", entries, err)
	}
	if dir, err := snapshotDir(nil, func(string) error { return nil }); err == nil || dir != "" {
		t.Fatalf("empty roots: snapshot %q, %v", dir, err)
	}
	file := filepath.Join(root, "not-a-directory")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if dir, err := snapshotDir([]string{file}, func(string) error { return nil }); err == nil || dir != "" {
		t.Fatalf("file root: snapshot %q, %v", dir, err)
	}
}

func TestRejectSymlinkComponents(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "lib"), 0700); err != nil {
		t.Fatal(err)
	}
	name := "test" + libraryExt
	if err := os.WriteFile(filepath.Join(dir, "lib", name), []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"lib", filepath.Join("lib", name)} {
		if err := os.Symlink(filepath.Join(dir, target), filepath.Join(dir, "link"+filepath.Base(target))); err != nil {
			t.Skipf("symlinks not available: %v", err)
		}
	}
	for _, rel := range []string{"linklib/" + name, "link" + name} {
		if f, err := openSource(dir, rel); err == nil {
			f.Close()
			t.Errorf("followed %q", rel)
		}
	}
}

func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for callback")
		var zero T
		return zero
	}
}

func TestBridgePendingLimit(t *testing.T) {
	const owner = ^uint64(2)
	for _, tc := range []struct {
		name       string
		multi      bool
		configured uint32
		want       int
	}{
		{"default", true, 0, 64},
		{"one", true, 1, 1},
		{"smaller", true, 7, 7},
		{"larger", true, 96, 96},
		{"maximum", true, 256, 256},
		{"v1", false, 256, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wakes := 0
			b := newBridge(t.Context(), Options{
				MaxPending: tc.configured,
				Invoke: func(_ context.Context, _ string, data json.RawMessage) (json.RawMessage, error) {
					return data, nil
				},
				Wake: func() { wakes++ },
			}, tc.multi)
			defer b.retire()
			bindings.Store(owner, b)
			defer bindings.Delete(owner)
			reserve := func(id int, want uintptr) *call {
				t.Helper()
				c, status := b.reserve(uint64(id), 1)
				if status != want {
					t.Fatalf("reserve %d: got %d, want %d", id, status, want)
				}
				return c
			}
			var calls []*call
			for id := 1; id <= tc.want; id++ {
				calls = append(calls, reserve(id, ok))
			}
			reserve(tc.want+1, busy)
			// Complete in reverse order before any UI frame can claim a slot.
			for i := len(calls) - 1; i >= 0; i-- {
				b.run(calls[i], "test", json.RawMessage("true"))
			}
			reserve(tc.want+1, busy)
			if tc.multi {
				reserve(1, duplicate)
			} else {
				reserve(1, busy)
				if cancelRequest(owner, 1) != unavailable {
					t.Fatal("v1 accepted cancellation")
				}
			}
			for i := len(calls) - 1; i >= 0; i-- {
				if wakes != len(calls)-i || b.take() != calls[i] {
					t.Fatalf("wrong wake count or completion order at id %d: wakes=%d", i+1, wakes)
				}
				// Only the claimed ID is reusable; keep the replacement running.
				reserve(i+1, ok)
				reserve(tc.want+1, busy)
				b.wakePending()
			}
			if wakes != tc.want || b.take() != nil {
				t.Fatalf("unexpected extra frame or reply: wakes=%d", wakes)
			}
		})
	}
}

func TestBridgeCancelRunningKeepsReservation(t *testing.T) {
	const owner = ^uint64(3)
	var b *bridge
	b = newBridge(t.Context(), Options{
		MaxPending: 1,
		Invoke: func(ctx context.Context, _ string, data json.RawMessage) (json.RawMessage, error) {
			if cancelRequest(owner, 1) != ok || ctx.Err() != context.Canceled || cancelRequest(owner, 1) != unavailable {
				t.Fatal("expected one cancellation")
			}
			if _, status := b.reserve(1, 1); status != duplicate {
				t.Fatal("cancel released a running ID")
			}
			if _, status := b.reserve(2, 1); status != busy {
				t.Fatal("cancel released a running slot")
			}
			return data, nil
		},
		Wake: func() { t.Error("cancelled result scheduled a frame") },
	}, true)
	defer b.retire()
	bindings.Store(owner, b)
	defer bindings.Delete(owner)
	c, status := b.reserve(1, 1)
	if status != ok {
		t.Fatal(status)
	}
	b.run(c, "test", json.RawMessage("true"))
	if _, status := b.reserve(1, 1); status != ok || b.take() != nil {
		t.Fatal("cancelled worker did not release its slot cleanly")
	}
}

func TestBridgeQueuedReplies(t *testing.T) {
	const owner = ^uint64(1)
	wakes := 0
	b := newBridge(t.Context(), Options{
		MaxPending: 2,
		Invoke: func(_ context.Context, _ string, data json.RawMessage) (json.RawMessage, error) {
			return data, nil
		},
		Wake: func() { wakes++ },
	}, true)
	defer b.retire()
	bindings.Store(owner, b)
	defer bindings.Delete(owner)
	reserve := func(id uint64) *call {
		t.Helper()
		c, status := b.reserve(id, 1)
		if status != ok {
			t.Fatalf("reserve %d: %d", id, status)
		}
		return c
	}
	// Drive workers synchronously so both results precede the first frame.
	first, second := reserve(1), reserve(2)
	b.run(second, "test", json.RawMessage("2"))
	b.run(first, "test", json.RawMessage("1"))
	if _, status := b.reserve(1, 1); status != duplicate {
		t.Fatal("queued id was reused")
	}
	if _, status := b.reserve(3, 1); status != busy {
		t.Fatal("queued replies escaped admission limit")
	}
	if wakes != 1 || b.take() != second || cancelRequest(owner, 2) != unavailable {
		t.Fatal("expected one wake and a single claimed reply")
	}
	b.wakePending()
	if wakes != 2 || b.take() != first {
		t.Fatal("lost wake for the remaining reply")
	}
	b.wakePending()
	if wakes != 2 {
		t.Fatal("idle redraw")
	}
	// A worker finishing after the empty check must schedule a new frame.
	b.run(reserve(1), "test", json.RawMessage("true"))
	if wakes != 3 || cancelRequest(owner, 1) != ok || b.take() != nil {
		t.Fatal("late arrival was lost or delivered despite cancellation")
	}
	b.run(reserve(1), "test", json.RawMessage("true"))
	b.retire()
	if b.take() != nil || b.pending != nil || b.ready != nil {
		t.Fatal("retired bridge retained queued payloads")
	}
}

func TestBridgeEditorSaveWaitsForQueuedReply(t *testing.T) {
	b := newBridge(t.Context(), Options{
		Invoke: func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
			return json.RawMessage("true"), nil
		},
	}, true)
	defer b.retire()
	c, status := b.reserve(1, 1)
	if status != ok {
		t.Fatal(status)
	}
	b.run(c, "edit", json.RawMessage("[]")) // returned before Save, not yet delivered
	ready, release := b.beginEditorSave(nil, nil)
	defer release()
	select {
	case err := <-ready:
		t.Fatalf("save overtook the queued callback: %v", err)
	default:
	}
	if b.cancelCall(1) != ok || b.take() != nil {
		t.Fatal("queued reply was not cancelled")
	}
	if err := receive(t, ready); err == nil {
		t.Fatal("save ignored the cancelled edit")
	}
}

func TestBridgeEditorFailureDoesNotMaskCancellation(t *testing.T) {
	var observed error
	b := newBridge(t.Context(), Options{
		Invoke: func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
			return nil, context.DeadlineExceeded
		},
		EditorFailed: func(err error) { observed = err },
	}, true)
	defer b.retire()
	c, status := b.reserve(1, 1)
	if status != ok {
		t.Fatal(status)
	}
	b.run(c, "edit", json.RawMessage("[]"))
	if observed != context.DeadlineExceeded {
		t.Fatalf("missing timeout before save: %v", observed)
	}
	ready, release := b.beginEditorSave(nil, nil)
	defer release()
	if b.cancelCall(1) != ok {
		t.Fatal("could not cancel the queued completion")
	}
	if err := receive(t, ready); err != errEditorCall {
		t.Fatalf("expected cancellation independently of the observed timeout, got %v", err)
	}
}

func TestBridgeRejectsInvalidOrRetiredRequests(t *testing.T) {
	const owner = ^uint64(0)
	failure := errors.New("backend error")
	reported := make(chan error, 1)
	wake := make(chan struct{}, 1)
	b := newBridge(t.Context(), Options{Invoke: func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
		return nil, failure
	}, Failed: func(err error) { reported <- err }, Wake: func() { wake <- struct{}{} }}, false)
	defer b.retire()
	bindings.Store(owner, b)
	defer bindings.Delete(owner)
	fn, data := []byte("call"), []byte("{}")
	call := func(n uint32) uintptr { return request(owner, 1, &fn[0], 4, &data[0], n, 1) }
	for _, n := range []uint32{0, 1, maxParams + 1} {
		if call(n) != invalid {
			t.Fatalf("accepted invalid length or JSON: %d", n)
		}
	}
	if call(2) != ok || call(2) != busy {
		t.Fatal("expected one outstanding request")
	}
	if err := receive(t, reported); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	receive(t, wake)
	if r := b.take(); r == nil || r.status != failed || r.data != nil {
		t.Fatalf("unexpected error reply: %+v", r)
	}
	b.cancel()
	if call(2) != unavailable {
		t.Fatal("accepted request after cancellation")
	}
}

func TestSweepSnapshotsRemovesOnlyStaleSnapshots(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	library := strings.Repeat("ab", 32) + "-1" + libraryExt
	add := func(dir string, age time.Duration, files ...string) {
		t.Helper()
		path := filepath.Join(root, dir)
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		for _, name := range files {
			file := filepath.Join(path, name)
			if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			if name == library {
				if err := markSnapshot(file); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := os.Chtimes(path, now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	add("lithe-native-11", 2*time.Hour)
	add("lithe-native-12", time.Minute, library)
	add("lithe-native-13", 2*time.Hour, "notes.txt")
	add("lithe-native-14", 2*time.Hour, library, "notes.txt")
	add("unrelated", 2*time.Hour, library)
	// Use the same generators as load so a toolchain change cannot silently
	// leave all real snapshots behind.
	dir, err := snapshotDir([]string{root}, func(string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.CreateTemp(dir, strings.Repeat("ab", 32)+"-*"+libraryExt)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := markSnapshot(file.Name()); err != nil {
		t.Fatal(err)
	}
	old := now.Add(-2 * time.Hour)
	if err := os.Chtimes(dir, old, old); err != nil {
		t.Fatal(err)
	}
	if err := sweepSnapshots([]string{filepath.Join(root, "missing"), root}, now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	var left []string
	for _, entry := range entries {
		left = append(left, entry.Name())
	}
	if got := strings.Join(left, " "); got != "lithe-native-11 lithe-native-12 lithe-native-13 lithe-native-14 unrelated" {
		t.Fatalf("left %q", got)
	}
}

// Even inside the cache, neither a plausible name nor an unrelated marker suffices.
func TestSweepSnapshotsPreservesLookalikes(t *testing.T) {
	root := t.TempDir()
	digest := strings.Repeat("ab", 32)
	cutoff := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	cases := []struct{ dir, file string }{
		{"lithe-native-logs", ""},
		{"lithe-native-20261223", ""},
		{"lithe-native-42", digest + "-123" + libraryExt},
		{"lithe-native-other", digest + "-7" + libraryExt},
		{"lithe-native-1", digest + "-backup" + libraryExt},
		{"lithe-native-2", digest + "-" + libraryExt},
		{"lithe-native-3", strings.ToUpper(digest) + "-8" + libraryExt},
		{"lithe-native-4", digest + "-8.tmp" + libraryExt},
		{"lithe-native-5", digest + "-8" + libraryExt},
		{"lithe-native-6", digest + "-8" + libraryExt},
	}
	for _, tc := range cases {
		dir := filepath.Join(root, tc.dir)
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if tc.file != "" {
			name := filepath.Join(dir, tc.file)
			if err := os.WriteFile(name, []byte("unrelated"), 0o600); err != nil {
				t.Fatal(err)
			}
			switch tc.dir {
			case "lithe-native-42": // Exact filename, no marker.
			case "lithe-native-5":
				if err := markSnapshot(filepath.Join(dir, digest+"-9"+libraryExt)); err != nil {
					t.Fatal(err)
				}
			case "lithe-native-6":
				if err := os.WriteFile(name+snapshotMarker, []byte("unrelated"), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := markSnapshot(name); !errors.Is(err, os.ErrExist) {
					t.Fatalf("marker creation must be exclusive: %v", err)
				}
			default:
				if err := markSnapshot(name); err != nil {
					t.Fatal(err)
				}
			}
		}
		old := cutoff.Add(-2 * time.Hour)
		if err := os.Chtimes(dir, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if err := sweepSnapshots([]string{root}, cutoff); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		if _, err := os.Lstat(filepath.Join(root, tc.dir, tc.file)); err != nil {
			t.Errorf("sweep did not preserve %s/%s: %v", tc.dir, tc.file, err)
		}
	}
}

// Exercise the platform's actual staging and startup paths in an installed copy.
// The copy redirects its user cache; also isolate the shared temp directory.
func TestSnapshotsLeaveInstalledPackageUnchanged(t *testing.T) {
	if !installedpackagetest.Run(t) {
		return
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	temp := filepath.Join(cache, "temp")
	if err := os.MkdirAll(temp, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"TMPDIR", "TMP", "TEMP", "XDG_RUNTIME_DIR"} {
		t.Setenv(key, temp)
	}
	roots, err := snapshotRoots()
	if err != nil {
		t.Fatal(err)
	}
	dir, err := snapshotDir(roots, snapshotExecutable)
	if err != nil {
		t.Fatal(err)
	}
	installedpackagetest.Outside(t, dir)
	old := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	// In a temp directory that others can use, a name alone proves nothing.
	legacy := filepath.Join(temp, "lithe-native-42")
	if err := os.Mkdir(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(legacy, 0o755); err != nil {
			t.Fatal(err)
		}
	} else if filepath.Dir(dir) != filepath.Join(cache, "Lithe", "native-snapshots") {
		t.Fatalf("unexpected native cache %s", dir)
	}
	for _, path := range []string{dir, legacy} {
		name := filepath.Join(path, strings.Repeat("ab", 32)+"-1"+libraryExt)
		if err := os.WriteFile(name, []byte("fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := markSnapshot(name); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if err := SweepSnapshots(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale cache entry not removed: %v", err)
	}
	if files, err := os.ReadDir(legacy); err != nil || len(files) != 2 {
		t.Fatalf("shared temp changed: %v, %v", files, err)
	}
}

func TestSweepSnapshotsIgnoresLinkedDirectories(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	dir := filepath.Join(outside, "lithe-native-1")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, strings.Repeat("a", 64)+"-1"+libraryExt)
	if err := os.WriteFile(name, []byte("unrelated"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := markSnapshot(name); err != nil {
		t.Fatal(err)
	}
	old := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(dir, old, old); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "cache")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlinks not available: %v", err)
	}
	if err := os.Symlink(dir, filepath.Join(root, "lithe-native-2")); err != nil {
		t.Fatal(err)
	}
	if err := sweepSnapshots([]string{link, root}, old.Add(snapshotStaleAge)); err != nil {
		t.Fatal(err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 2 {
		t.Fatalf("sweep followed a directory link: %v, %v", files, err)
	}
}

// TestSweepSnapshotReclaimsRecordedDependencies is the regression for a snapshot that staged
// declared dependencies: the marker records every staged file, so a later start reclaims the
// whole private directory instead of leaving the dependencies behind.
func TestSweepSnapshotReclaimsRecordedDependencies(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, snapshotPrefix+"1")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	image := strings.Repeat("ab", sha256.Size) + "-1" + libraryExt
	dependency := "lithe-test-dependency" + libraryExt
	for _, name := range []string{image, dependency} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := markSnapshot(filepath.Join(dir, image), filepath.Join(dir, dependency)); err != nil {
		t.Fatal(err)
	}
	if err := sweepSnapshot(dir, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("snapshot directory survived the sweep: %v", err)
	}
}

// Removing a DLL may fail after earlier removals succeeded. A second
// sweep must reclaim the exact remaining prefix, without accepting a
// directory that gained files or lost its identifying entry image.
func TestSweepSnapshotRetriesPartialDependencyRemoval(t *testing.T) {
	for _, tc := range []struct {
		name, missing string
		extra         bool
	}{
		{"partial", "last", false},
		{"foreign", "last", true},
		{"gap", "first", false},
		{"entry", "entry", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), snapshotPrefix+"1")
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			entry := filepath.Join(dir, strings.Repeat("ab", sha256.Size)+"-1"+libraryExt)
			first := filepath.Join(dir, "first"+libraryExt)
			last := filepath.Join(dir, "last"+libraryExt)
			for _, name := range []string{entry, first, last} {
				if err := os.WriteFile(name, []byte("fixture"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := markSnapshot(entry, first, last); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(map[string]string{"entry": entry, "first": first, "last": last}[tc.missing]); err != nil {
				t.Fatal(err)
			}
			remaining := 3 // Two libraries and the marker.
			if tc.extra {
				remaining++
				if err := os.WriteFile(filepath.Join(dir, "extra"+libraryExt), []byte("foreign"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := sweepSnapshot(dir, time.Now().Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
			files, err := os.ReadDir(dir)
			if tc.name == "partial" {
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("partial sweep left recorded libraries: %v, %v", files, err)
				}
			} else if err != nil || len(files) != remaining {
				t.Fatalf("modified unrecognized directory: %v, %v", files, err)
			}
		})
	}
}

// TestSweepSnapshotKeepsUnrecordedFiles leaves a directory whose contents do not match its
// record alone: a file the marker does not name is not evidence of this snapshot's ownership.
func TestSweepSnapshotKeepsUnrecordedFiles(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, snapshotPrefix+"2")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	image := strings.Repeat("cd", sha256.Size) + "-1" + libraryExt
	for _, name := range []string{image, "unrelated" + libraryExt} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := markSnapshot(filepath.Join(dir, image)); err != nil {
		t.Fatal(err)
	}
	if err := sweepSnapshot(dir, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{image, "unrelated" + libraryExt, image + snapshotMarker} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("sweep removed %s: %v", name, err)
		}
	}
}

// TestSweepSnapshotReclaimsLegacyEmptyMarker keeps reclaiming the empty marker older builds
// wrote beside a single image.
func TestSweepSnapshotReclaimsLegacyEmptyMarker(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, snapshotPrefix+"3")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	image := strings.Repeat("ef", sha256.Size) + "-1" + libraryExt
	if err := os.WriteFile(filepath.Join(dir, image), []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, image+snapshotMarker), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := sweepSnapshot(dir, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("legacy snapshot directory survived the sweep: %v", err)
	}
}

// A repeated entry can make the count look right while an unrelated file
// occupies the slot of the missing dependency. Do not remove even the entry.
func TestSweepSnapshotRejectsMalformedRecord(t *testing.T) {
	dir := t.TempDir()
	image := strings.Repeat("cd", sha256.Size) + "-1" + libraryExt
	marker := image + snapshotMarker
	for name, body := range map[string]string{
		image:                  "image",
		"foreign" + libraryExt: "other",
		marker:                 image + "\n" + image + "\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := sweepSnapshot(dir, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 3 {
		t.Fatalf("modified an unrecognized snapshot: %v, %v", files, err)
	}
}
