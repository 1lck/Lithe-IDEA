package configfile

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// The compatibility path must keep the same creation, verification and atomic
// publication contract, even when the preference root did not exist at capture.
func TestMinifilterSnapshotPublication(t *testing.T) {
	ctx := t.Context()
	root := filepath.Join(t.TempDir(), "prefs")
	const name = "remote/connections.json"
	capture := func() Snapshot {
		t.Helper()
		s, err := CaptureWithMinifilterFallback(ctx, root, name, 4096)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	initial := capture()
	if err := initial.Verify(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("read or verification created preference root: %v", err)
	}
	publish := func(s Snapshot, content string) {
		t.Helper()
		ok, err := s.Replace(ctx, []byte(content), func() error { return s.Verify(ctx) })
		if !ok || err != nil {
			t.Fatalf("publish %q: committed=%v, err=%v", content, ok, err)
		}
	}
	publish(initial, "first")
	previous := capture()
	publish(previous, "second")
	if ok, err := previous.Remove(ctx, nil); ok || !errors.Is(err, ErrConflict) {
		t.Fatalf("stale deletion: committed=%v, err=%v", ok, err)
	}
	current := capture()
	if got := string(current.Bytes()); got != "second" {
		t.Fatalf("read after stale deletion = %q", got)
	}
	if ok, err := current.Remove(ctx, nil); !ok || err != nil {
		t.Fatalf("remove: committed=%v, err=%v", ok, err)
	}
	if capture().Exists() {
		t.Fatal("removed file still exists")
	}
	assertNoTemporaryFiles(t, root)
}
