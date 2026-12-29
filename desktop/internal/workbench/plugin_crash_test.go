//go:build cgo

package workbench

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/crashorigin"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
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
	// Terminals isolate by default, so a crash in Lithe's process happens when the user ran it in-process.
	if err := h.app.plugins.SetNativeExecution(installed, core.NativeExecutionInProcess); err != nil {
		t.Fatal(err)
	}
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
		if strings.Contains(crash.detail(i18n.Chinese), "独立进程") {
			t.Errorf("%s is told to run in the process it runs in", crash.Plugin)
		}
	}
}

// nativeExecution is what a plugin page knows of a plugin that can run in these modes, for which
// the user chose none.
func nativeExecution(crashesRepeatedly bool, modes ...core.NativeExecutionMode) pluginservice.NativeExecution {
	return pluginservice.NativeExecution{
		NativeExecutionOptions: core.NativeExecutionOptions{Modes: modes, Automatic: modes[0], CrashesRepeatedly: crashesRepeatedly},
		Choice:                 core.NativeExecutionAuto,
	}
}

// After repeated crashes the notice says what Lithe did about them, and choosing in-process or
// resuming the plugin on its page undoes that there without another visit.
func TestRepeatedCrashesAreAnsweredAndTheUserCanUndoIt(t *testing.T) {
	const id = "org.example.crashed"
	h := newSessionHarness(t, t.TempDir(), func(o *Options) { o.PluginKernel, o.PluginRoot = core.NewClient(), t.TempDir() })
	installTerminalPlugin(t, h.app, id, "Crashed")
	h.app.logSink = &crashedLog{crashes: []crashorigin.Crash{crashOf(id, "1.0.0")}}
	isolable := slices.Contains(nativeplugin.IsolableSurfaces(), "terminalProvider")
	protected := func() bool {
		facts := h.app.pluginFacts.Load()
		return facts != nil && len(*facts) == 1 && (*facts)[0].Execution.CrashesRepeatedly
	}
	for _, undo := range []func(){
		func() { h.app.setNativeExecution(id, core.NativeExecutionInProcess) },
		func() { h.app.resumeNative(id) },
	} {
		for day := range int64(2) {
			if err := pluginstate.RecordCrash(h.app.store, id, core.NativeCrash{Version: "1.0.0", AtMS: day * 24 * 60 * 60 * 1000}); err != nil {
				t.Fatal(err)
			}
		}
		crashes := h.app.pluginCrashes(t.Context(), h.app.plugins)
		if len(crashes) != 1 {
			t.Fatalf("crashes = %+v", crashes)
		}
		detail := crashes[0].detail(i18n.Chinese)
		if strings.Contains(detail, "已把它改到独立进程里运行") != isolable || strings.Contains(detail, "已暂停它的原生代码") == isolable {
			t.Errorf("isolable %v: detail = %q", isolable, detail)
		}
		h.app.refreshPluginState()
		h.await("the page to know of the crashes", protected)
		undo()
		h.await("the page to know that they no longer count", func() bool { return !protected() })
	}
}

func TestSetDefaultNativeExecutionRefreshesPluginFacts(t *testing.T) {
	if !slices.Contains(nativeplugin.IsolableSurfaces(), "terminalProvider") {
		t.Skip("this build cannot isolate terminal plugins")
	}
	const id = "org.example.defaultexec"
	h := newSessionHarness(t, t.TempDir(), func(o *Options) { o.PluginKernel, o.PluginRoot = core.NewClient(), t.TempDir() })
	installTerminalPlugin(t, h.app, id, "Terminal")
	h.app.refreshPluginState()
	hasAuto := func(want core.NativeExecutionMode) func() bool {
		return func() bool {
			facts := h.app.pluginFacts.Load()
			return facts != nil && len(*facts) == 1 && (*facts)[0].Execution.Automatic == want
		}
	}
	h.await("terminal plugin automatic isolated by default", hasAuto(core.NativeExecutionIsolated))

	h.app.setDefaultNativeExecution(core.NativeExecutionInProcess)
	h.await("global in-process default updates plugin automatic mode", hasAuto(core.NativeExecutionInProcess))
	if got := h.app.defaultNativeExecution(); got != core.NativeExecutionInProcess {
		t.Fatalf("defaultNativeExecution = %q, want inProcess", got)
	}

	h.app.setDefaultNativeExecution(core.NativeExecutionAuto)
	h.await("global automatic restores terminal automatic isolated", hasAuto(core.NativeExecutionIsolated))
	if got := h.app.defaultNativeExecution(); got != core.NativeExecutionAuto {
		t.Fatalf("defaultNativeExecution = %q, want auto", got)
	}
}

type pausedExecutionOptions struct {
	*core.Client
	pause           atomic.Bool
	started, resume chan struct{}
}

func (k *pausedExecutionOptions) NativeExecutionOptions(ctx context.Context, request core.NativeExecutionOptionsRequest) (core.NativeExecutionOptions, error) {
	if k.pause.Swap(false) {
		close(k.started)
		select {
		case <-k.resume:
		case <-ctx.Done():
			return core.NativeExecutionOptions{}, ctx.Err()
		}
	}
	return k.Client.NativeExecutionOptions(ctx, request)
}

func TestAppSettingsPublicationSharesNativeExecutionChoices(t *testing.T) {
	if !slices.Contains(nativeplugin.IsolableSurfaces(), "terminalProvider") {
		t.Skip("this build cannot isolate terminal plugins")
	}
	const id = "org.example.execution"
	dir, root := t.TempDir(), t.TempDir()
	first := newSessionHarness(t, dir, func(o *Options) { o.PluginKernel, o.PluginRoot = core.NewClient(), root })
	installTerminalPlugin(t, first.app, id, "Terminal")
	kernel := &pausedExecutionOptions{Client: core.NewClient(), started: make(chan struct{}), resume: make(chan struct{})}
	release := sync.OnceFunc(func() { close(kernel.resume) })
	second := newSessionHarness(t, dir, func(o *Options) { o.PluginKernel, o.PluginRoot = kernel, root })
	defer release()

	shows := func(h *harness, global, choice, automatic core.NativeExecutionMode) bool {
		facts := h.app.pluginFacts.Load()
		if facts == nil || len(*facts) != 1 || h.app.defaultNativeExecution() != global {
			return false
		}
		execution := (*facts)[0].Execution
		return execution.Choice == choice && execution.Automatic == automatic
	}
	const auto, isolated, inProcess = core.NativeExecutionAuto, core.NativeExecutionIsolated, core.NativeExecutionInProcess
	windows := []*harness{first, second}
	for _, h := range windows {
		h.app.refreshPluginState()
		h.await("initial terminal execution", func() bool { return shows(h, auto, auto, isolated) })
	}

	// Hold a reply based on the old default while another window changes it.
	kernel.pause.Store(true)
	second.app.refreshPluginState()
	awaitChannel(t, kernel.started, "old native execution query")
	first.app.setDefaultNativeExecution(inProcess)
	for _, h := range windows {
		h.await("shared in-process default", func() bool { return shows(h, inProcess, auto, inProcess) })
	}
	release()
	second.settle()
	if !shows(second, inProcess, auto, inProcess) {
		t.Fatal("late plugin listing replaced the new default")
	}

	second.app.setNativeExecution(id, isolated)
	for _, h := range windows {
		h.await("shared plugin override", func() bool { return shows(h, inProcess, isolated, inProcess) })
	}
	if err := pluginstate.SetDefaultExecution(first.app.store, auto); err != nil {
		t.Fatal(err)
	}
	for _, h := range windows {
		h.await("external default change leaves plugin override intact", func() bool { return shows(h, auto, isolated, isolated) })
	}
}
