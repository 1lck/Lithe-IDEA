//go:build vivahead && lithevisual

package pluginwindow

import (
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/processguesttest"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
)

func TestMain(m *testing.M) {
	if processguesttest.Run() {
		return
	}
	os.Exit(m.Run())
}

// process is a tab whose plugin draws with a real process.
type process struct{ t *testing.T }

func (p process) OpenProcessView(context.Context, pluginservice.ProcessViewRequest) (io.ReadWriteCloser, error) {
	directory, err := os.MkdirTemp("", "lithe-window-")
	if err != nil {
		return nil, err
	}
	p.t.Cleanup(func() { _ = os.RemoveAll(directory) })
	listener, err := net.Listen("unix", filepath.Join(directory, "s"))
	if err != nil {
		return nil, err
	}
	defer func() { _ = listener.Close() }()
	if _, err := processguesttest.Start(p.t, os.Args[0], listener.Addr().String(), 200); err != nil {
		return nil, err
	}
	return listener.Accept()
}

func (process) Restart(string) {}

// TestVisualPluginWindow captures a window of the application that a plugin draws.
func TestVisualPluginWindow(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	look := &Look{Theme: ui.DarkTheme(), Palette: pluginview.Palette{Dark: true, Text: gfx.RGB24(0xDFE1E5), TextSecondary: gfx.RGB24(0x9DA0A8)}, Background: gfx.RGB24(0x1E1F22), TitleBar: gfx.RGB24(0x2B2D30)}
	ctrl := NewController(Options{
		Language: func() i18n.Language { return i18n.English }, Look: func() *Look { return look },
		ViewFailed: func(_ context.Context, err error) { t.Error(err) },
		Failed:     func(operation string, err error) { t.Errorf("%s: %v", operation, err) },
	})
	w := newWindow(ctrl, manager, process{t})
	session, err := headless.Open(w.config(), nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		session.Close()
		w.end()
		ctrl.Wait()
	}()
	driver := session.Driver()
	deadline := time.After(20 * time.Second)
	for shown := false; !shown; {
		select {
		case <-driver.Wakes():
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
		case <-deadline:
			t.Fatal("the plugin drew nothing")
		}
		for _, label := range driver.Snapshot().Labels {
			shown = shown || strings.Contains(label.Value, "Amber 100")
		}
	}
	if err := session.Screenshot(filepath.Join(out, "plugin-window.png")); err != nil {
		t.Fatal(err)
	}
}
