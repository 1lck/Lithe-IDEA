//go:build cgo

package workbench

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/crashorigin"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
)

// crashedLog is the client's log after a start that found sessions a plugin had crashed.
type crashedLog struct {
	treeRecordingLog
	crashes []crashorigin.Crash
}

func (l *crashedLog) PluginCrashes() []crashorigin.Crash { return l.crashes }

func crashOf(id, version string) crashorigin.Crash {
	cause := uint32(11) // SIGSEGV
	if runtime.GOOS == "windows" {
		cause = 0xC0000005
	}
	return crashorigin.Crash{Library: crashorigin.Library{Plugin: id, Version: version, File: "lib/display.so"}, Cause: cause, Offset: 4096}
}

// The notice names the plugin, says what to do about it, and is in the tab the user gets to see,
// also when the start restores another one than the first.
func TestPluginThatCrashedLitheIsNamedAtTheStart(t *testing.T) {
	const installed, removed = "org.example.crashed", "org.example.removed"
	prefs, root := t.TempDir(), t.TempDir()
	alpha, beta := filepath.Join(root, "alpha"), filepath.Join(root, "beta")
	for _, dir := range []string{alpha, beta} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	h := newSessionHarness(t, prefs, nil)
	h.open(alpha)
	h.app.openProject(beta)
	h.settleTabs()
	closeWindowViaRequest(t, h)

	logs := &crashedLog{crashes: []crashorigin.Crash{crashOf(removed, ""), crashOf(installed, "1.0.0"), crashOf(installed, "1.0.0")}}
	h = newSessionHarness(t, prefs, func(o *Options) { o.PluginKernel, o.PluginRoot = core.NewClient(), t.TempDir() })
	installTerminalPlugin(t, h.app, installed, "Crashed")
	h.app.logSink = logs
	h.app.startPluginInventory()
	h.await("both projects", func() bool {
		s := h.app.sessions
		return len(s.list) == 2 && s.list[0].project != nil && s.list[1].project != nil
	})
	h.settleTabs()

	shown := h.app.sessions.active
	if shown == h.app || !sameProjectRoot(shown.project.root, beta) {
		t.Fatalf("active project = %q, want beta", shown.project.root)
	}
	if left := h.app.notifications.list; len(left) != 0 {
		t.Errorf("the hidden tab kept %q", left[0].text)
	}
	list := shown.notifications.list
	if len(list) != 2 {
		t.Fatalf("%d notices, want one for each plugin", len(list))
	}
	known, unknown := list[0], list[1]
	if known.count != 2 || !strings.HasSuffix(known.text, "导致 Lithe 上次崩溃退出") || known.actLabel != "查看插件" || known.secondaryActLabel != "查看日志" {
		t.Errorf("installed plugin: %+v", known)
	}
	if cause := crashOf(installed, "").CauseName(); !strings.Contains(known.detail, "display.so 1.0.0，"+cause) {
		t.Errorf("detail = %q", known.detail)
	}
	if isolable := slices.Contains(nativeplugin.IsolableSurfaces(), "terminalProvider"); strings.Contains(known.detail, "独立进程") != isolable {
		t.Errorf("isolable %v: detail = %q", isolable, known.detail)
	}
	if !strings.Contains(unknown.text, removed) || unknown.actLabel != "查看日志" || unknown.secondaryAct != nil || strings.Contains(unknown.detail, "独立进程") {
		t.Errorf("removed plugin: %+v", unknown)
	}
	if !h.shows(known.text) {
		t.Error("the notice did not pop up")
	}

	// A plugin that already runs in a process of its own is not told to move there.
	if err := h.app.plugins.SetNativeExecution(installed, core.NativeExecutionIsolated); err != nil {
		t.Fatal(err)
	}
	for _, crash := range h.app.pluginCrashes(t.Context(), h.app.plugins) {
		if crash.isolable {
			t.Errorf("%s is told to run in the process it runs in", crash.Plugin)
		}
	}
}
