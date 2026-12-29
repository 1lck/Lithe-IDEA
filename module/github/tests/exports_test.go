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

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func options(t *testing.T, locale string) Options {
	t.Helper()
	root := os.Getenv("GITHUB_PANEL_PACKAGE")
	data, err := os.ReadFile(filepath.Join(root, "plugin.json"))
	check(t, err)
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
	check(t, json.Unmarshal(data, &manifest))
	w := manifest.UI.ToolWindows[0]
	return Options{Execution: Execution{Mode: InProcess}, Package: root, Library: w.NativeView.Library, SHA256: w.NativeView.SHA256,
		MaxPending: w.NativeView.MaxPending, PluginID: manifest.ID, Surface: "toolWindow:" + w.ID, Locale: locale}
}

// Integration test for native packages. Use the pinned host's snapshot loader
// and Viva's ABI handshake without starting a renderer or a backend.
func TestNativeExports(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	s, err := Open(ctx, options(t, "en-US"))
	check(t, err)
	defer func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	}()
	if s.module.notify == 0 {
		t.Fatal("loader did not resolve lithe_native_notify")
	}
	if !s.module.multi || s.module.bind == 0 {
		t.Fatal("loader did not resolve lithe_native_bind_v2")
	}
	s.slot, err = capi.Mount(s.module.open)
	check(t, err)
	check(t, s.bridge.bind(s.module.bind, s.slot.InstancePointer(), s.slot.Owner()))
}
