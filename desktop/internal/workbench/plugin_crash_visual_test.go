//go:build vivahead && cgo

package workbench

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

func TestVisualPluginCrashNotice(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct {
		theme, language, name string
		execution             pluginservice.NativeExecution
	}{
		{"dark", "zh-Hans", "isolable", nativeExecution(false, core.NativeExecutionInProcess, core.NativeExecutionIsolated)},
		{"light", "en", "in-process-only", nativeExecution(false, core.NativeExecutionInProcess)},
		{"dark", "zh-Hans", "moved", nativeExecution(true, core.NativeExecutionInProcess, core.NativeExecutionIsolated)},
		{"light", "en", "paused", nativeExecution(true, core.NativeExecutionInProcess)},
	} {
		name := look.name + "-" + look.theme + "-" + look.language
		t.Run(name, func(t *testing.T) {
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, map[string]string{"theme": look.theme}); err != nil {
				t.Fatal(err)
			}
			root := filepath.Join(t.TempDir(), "Demo")
			if err := os.Mkdir(root, 0o700); err != nil {
				t.Fatal(err)
			}
			var session *headless.Session
			h := newHarnessWithDriver(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{look.language}}, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1280, 800
				var err error
				session, err = headless.Open(config, nil, headless.Options{Scale: 1})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			h.open(root)
			h.app.now = func() time.Time { return time.Date(2026, 1, 1, 10, 15, 0, 0, time.UTC) }
			h.app.notifyPluginCrashes([]pluginCrash{{Crash: crashOf("org.example.terminal", "1.4.0"), name: "Example Terminal", execution: look.execution}})
			h.settle()
			notice := h.app.notifications.list[0]
			if !h.shows(notice.text) || !h.showsControl(notice.actLabel) {
				t.Fatal("the notice did not pop up with its button")
			}
			if err := session.Screenshot(filepath.Join(out, "plugin-crash-toast-"+name+".png")); err != nil {
				t.Fatal(err)
			}
			h.app.overlay.toaster.Close(notice.toast)
			h.app.invalidator.Invalidate()
			h.settle()
			h.click(center(h.button(itemNotifications)))
			h.settle()
			if !h.showsWrapped(notice.detail) || !h.showsControl(notice.secondaryActLabel) {
				t.Fatal("the history does not show the whole notice")
			}
			if err := session.Screenshot(filepath.Join(out, "plugin-crash-history-"+name+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
