package nativeplugin

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/vivaui/viva/capi"
)

// Integration test for native packages. Use the host's snapshot loader
// and Viva's ABI handshake without starting a renderer or a backend.
func TestDependenciesNativeExports(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	root := os.Getenv("PANEL_PACKAGE")
	data, err := os.ReadFile(filepath.Join(root, "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		ID string
		UI struct {
			ToolWindows []struct {
				ID         string
				NativeView struct {
					Library, SHA256 string
					MaxPending      uint32
				}
			}
		}
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	w := manifest.UI.ToolWindows[0]
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	s, err := Open(ctx, Options{
		Execution:  Execution{Mode: InProcess},
		Package:    root,
		Library:    w.NativeView.Library,
		SHA256:     w.NativeView.SHA256,
		MaxPending: w.NativeView.MaxPending,
		PluginID:   manifest.ID,
		Surface:    "toolWindow:" + w.ID,
		Locale:     "en-US",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	}()
	if !s.module.multi || s.module.bind == 0 {
		t.Fatal("loader did not resolve lithe_native_bind_v2")
	}
	s.slot, err = capi.Mount(s.module.open)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.bridge.bind(s.module.bind, s.slot.InstancePointer(), s.slot.Owner()); err != nil {
		t.Fatal(err)
	}
}
