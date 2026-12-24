//go:build cgo

package settingswindow

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
	"github.com/vivaui/viva/capi"
)

// Unlike the in-process control fixture, the button and the readback here
// come from a shared library drawing through the native Viva settings ABI.
func TestTerminalSettingsNativeViewEditsAndCloses(t *testing.T) {
	root := t.TempDir()
	provider := testTerminalProvider()
	provider.ProviderID = provider.PluginID + ".main"
	ext := map[string]string{"darwin": ".dylib", "windows": ".dll", "linux": ".so"}[runtime.GOOS]
	name := contractfixture.TerminalLibrary(t, root, provider.PluginID, ext, "-DSETTINGS_EDIT")
	data, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	before := capi.Stats().ActiveInstances
	var history []int
	w := newWindow(NewController(Options{
		TerminalProviders: func(context.Context) ([]TerminalProviderInfo, error) { return []TerminalProviderInfo{provider}, nil },
		OpenTerminalSettings: func(ctx context.Context, id, key string, update func(json.RawMessage) error, wake func()) (TerminalSettingsSession, error) {
			if id != provider.PluginID || key != provider.ProviderID {
				return nil, fmt.Errorf("unexpected provider %s/%s", id, key)
			}
			s, err := nativeplugin.OpenTerminalSettings(ctx, nativeplugin.TerminalSettingsOptions{
				PluginID: id, Package: root, Library: name, SHA256: digest, Wake: wake,
				Execution: nativeplugin.Execution{Mode: nativeplugin.InProcess},
				Update: func(patch json.RawMessage) nativeplugin.TerminalStatus {
					if err := update(patch); err != nil {
						return nativeplugin.TerminalInvalid
					}
					return nativeplugin.TerminalOK
				},
			})
			if err != nil {
				return nil, err
			}
			return s, nil
		},
		SetTerminalScrollback: func(n int) { history = append(history, n) },
		SettingsError:         func(op string, err error) { t.Errorf("%s: %v", op, err) },
	}), Values{Window: WindowState{Page: "terminal"}, TerminalScrollback: 4000})
	d := openWindow(t, w)
	d.until("native button", func() bool { return d.has("Set history") })
	if len(history) != 0 || d.text("Updated") {
		t.Fatal("opening applied a change")
	}
	d.click("Set history")
	d.until("native readback", func() bool { return d.text("Updated") })
	if !slices.Equal(history, []int{2000}) {
		t.Fatalf("writes=%v", history)
	}
	d.driver.Close()
	if got := capi.Stats().ActiveInstances; got != before {
		t.Fatalf("active native instances: got %d, want %d", got, before)
	}
}
