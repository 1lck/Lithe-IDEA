//go:build !windows

package pluginservice

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestKeymapImportSnapshotRejectsFIFO(t *testing.T) {
	ctx := t.Context()
	plan, err := core.NewClient().PlanKeymapImportSources(ctx, json.RawMessage(keymapImportFixtureManifest), "fixture")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(root, "bindings.json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := captureKeymapSnapshot(ctx, root, plan); !errors.Is(err, ErrKeymapImportSourceChanged) {
		t.Fatalf("FIFO capture err = %v, want ErrKeymapImportSourceChanged", err)
	}
}
