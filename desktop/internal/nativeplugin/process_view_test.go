//go:build cgo

package nativeplugin

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/capi"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

// viewPage shows a view as the workbench does.
type viewPage struct {
	OpenedView
	t        testing.TB
	h        *headless.Session
	restarts int
	err      error
	failed   chan error // the backend's
	slow     chan struct{}
	release  chan struct{}
	stopped  chan struct{}
	hidden   bool
	before   func()
	ticks    atomic.Int32
	followed atomic.Int32
}

func isolated(t testing.TB) Execution {
	t.Helper()
	executable, err := os.Executable()
	checkTerminal(t, err)
	return Execution{Mode: Isolated, Executable: executable}
}

func viewOptions(t testing.TB, flags ...string) Options {
	o := compileNative(t, t.TempDir(), "process_view", flags...)
	o.Surface, o.Locale, o.EditorTitle = "toolWindow:test", "zh-CN", "Tab 标题"
	return o
}

func openViewPage(t testing.TB, o Options) *viewPage {
	t.Helper()
	p := &viewPage{t: t, failed: make(chan error, 100), slow: make(chan struct{}, 1), release: make(chan struct{}, 1), stopped: make(chan struct{}, 100)}
	o.Failed = func(err error) { p.failed <- err }
	invoke := o.Invoke
	o.Invoke = func(ctx context.Context, function string, params json.RawMessage) (json.RawMessage, error) {
		switch function {
		case "slow":
			select {
			case p.slow <- struct{}{}:
			default:
			}
			select {
			case <-p.release:
				if invoke != nil {
					return invoke(ctx, function, params)
				}
				return json.RawMessage(`"slow"`), nil
			case <-ctx.Done():
				p.stopped <- struct{}{}
				return nil, ctx.Err()
			}
		case "fail":
			return nil, errors.New("backend failed")
		case "tick":
			p.ticks.Add(1)
		case "follow":
			p.followed.Add(1)
		}
		return json.RawMessage(`{"function":"` + function + `","params":` + string(params) + `}`), nil
	}
	v, err := OpenView(t.Context(), o)
	checkTerminal(t, err)
	p.OpenedView = v
	t.Cleanup(func() { checkTerminal(t, v.Close()) })
	page := ui.NewPage(ui.PageConfig{View: func() { ui.Column().Fill().Children(p.view) }})
	p.h, err = headless.Open(desktop.Configure(page, app.Config{Title: "Native", Width: 480, Height: 360}), nil, headless.Options{Strict: true})
	checkTerminal(t, err)
	t.Cleanup(p.h.Close)
	return p
}

func (p *viewPage) view() {
	if p.before != nil {
		p.before()
	}
	if p.err != nil || p.hidden {
		return
	}
	err := p.View()
	if _, ok := errors.AsType[*RestartedError](err); ok {
		p.restarts++
	} else {
		p.err = err
	}
}

func (p *viewPage) process() *viewProcess { return p.OpenedView.(*viewProcess) }

func (p *viewPage) click(label string) {
	p.t.Helper()
	if err := p.h.ClickLabel(label); err != nil {
		p.t.Fatalf("%T: %v; %q", p.OpenedView, err, p.h.Texts())
	}
}

func (p *viewPage) until(what string, done func() bool) {
	p.t.Helper()
	// test-stability: allow(go-real-sleep) reason: polls a real process and has a deadline.
	for limit := time.Now().Add(10 * time.Second); !done(); time.Sleep(2 * time.Millisecond) {
		if p.err != nil || time.Now().After(limit) {
			p.t.Fatalf("no %s; %q, restarts %d, %v, viva: %v", what, p.h.Texts(), p.restarts, p.err, capi.LastError())
		}
		checkTerminal(p.t, p.h.Frame())
	}
}

func (p *viewPage) untilError() {
	p.t.Helper()
	for limit := time.Now().Add(5 * time.Second); p.err == nil; {
		if time.Now().After(limit) {
			p.t.Fatal("it went on")
		}
		checkTerminal(p.t, p.h.Frame())
	}
}

func (p *viewPage) untilText(text string) {
	p.t.Helper()
	p.until(text, func() bool { return slices.Contains(p.h.Texts(), text) })
}

func setHangLimit(t *testing.T, limit time.Duration) {
	last := processHangLimit
	t.Cleanup(func() { processHangLimit = last })
	processHangLimit = limit
}

// The process keeps the rules of lithe_native.h itself, as the library must learn at once
// whether its call was taken.
func TestViewProcessCalls(t *testing.T) {
	lockSettingsTest(t)
	setHangLimit(t, 2*time.Second)
	o := viewOptions(t)
	o.Execution = isolated(t)
	p := openViewPage(t, o)
	p.click("Slow")
	p.click("Again")
	p.untilText("refused 100: 5")                       // duplicate
	time.Sleep(processHangLimit + 100*time.Millisecond) // test-stability: allow(go-real-sleep) reason: longer than a stuck library would get.
	if p.click("Fail"); p.restarts != 0 {               // a slow backend is not a stuck library
		t.Fatal("the process was replaced")
	}
	p.untilText("answer 1 to 101: 4 ")
	if err := receive(t, p.failed); !strings.Contains(err.Error(), "backend failed") {
		t.Fatal(err)
	}
	p.click("Stop")
	p.untilText("cancelled: 0")
	receive(t, p.stopped)
	p.click("Stop")
	p.untilText("cancelled: 3") // unavailable
	p.until("its place", func() bool {
		p.click("Again")
		p.release <- struct{}{}
		return !slices.Contains(p.h.Texts(), "refused 100: 5")
	})
	p.untilText(`answer 2 to 100: 0 "slow"`)

	p.click("Slow")
	link := p.process().link
	p.until("call", func() bool { return len(p.release) == 0 })
	checkTerminal(t, p.Close())
	waitClosed(t, "the process to end", link.dead)
	if p.View() == nil || p.Find() || !link.command.ProcessState.Success() {
		t.Fatal("still open, or the library could not stop: ", link.command.ProcessState)
	}

	o.MaxPending = 1
	p = openViewPage(t, o)
	p.untilText("toolWindow:test, zh-CN, 1 calls, Tab 标题")
	p.click("Slow")
	p.click("Reload")
	p.untilText("refused 1: 2") // busy
	checkTerminal(t, p.Close())
	receive(t, p.stopped)

	old := viewOptions(t, "-DONE_CALL", "-DNO_FIND")
	old.Execution = o.Execution
	p = openViewPage(t, old)
	p.untilText("toolWindow:test, zh-CN, Tab 标题")
	p.click("Slow")
	p.click("Again")
	p.untilText("refused 100: 2")
	if p.Find() {
		t.Fatal("found without a hook")
	}
}

func TestViewProcessCrash(t *testing.T) {
	lockSettingsTest(t)
	setHangLimit(t, 2*time.Second)
	o := viewOptions(t)
	o.Execution = isolated(t)
	p := openViewPage(t, o)
	for i, order := range []string{"Crash", "Hang"} {
		p.click("Focus")
		p.untilText("|")
		checkTerminal(t, p.h.Type("abc"))
		p.untilText("abc|")
		p.click("Slow")
		link := p.process().link
		p.click(order)
		p.until("restart", func() bool {
			if !slices.Contains(p.h.Texts(), "Package 0") {
				t.Fatalf("the view went away: %q", p.h.Texts())
			}
			return p.restarts == i+1 && !slices.Contains(p.h.Texts(), "abc")
		})
		waitClosed(t, "the process to end", link.dead)
		receive(t, p.stopped) // nobody would hear the answer
		p.click("Reload")     // the new process has to work, and must not get the order again
		p.untilText(`answer 1 to 1: 0 {"function":"list","params":{"page":1}}`)
	}
	p.click("Crash")
	p.untilError()
	if p.restarts != 2 || !strings.HasSuffix(p.err.Error(), segfaultEnd) || p.View() == nil {
		t.Fatal(p.restarts, p.err)
	}
}

// macOS takes long to examine a library it has not seen, so all processes load one copy.
// It is what was approved each time, whatever happened to it since.
func TestProcessesShareTheLibrary(t *testing.T) {
	lockSettingsTest(t)
	o := viewOptions(t, "-DTEST_NAME=shared")
	o.Execution = isolated(t)
	cache := t.TempDir()
	t.Setenv("LOCALAPPDATA", cache)
	t.Setenv("TMPDIR", cache)
	loaded := func() (*viewPage, string) {
		t.Helper()
		p := openViewPage(t, o)
		p.untilText("Package 0")
		stagedLibraries.Lock()
		name := stagedLibraries.names[o.SHA256]
		stagedLibraries.Unlock()
		return p, name
	}
	p1, first := loaded()
	p2, again := loaded()
	if first == "" || again != first {
		t.Fatalf("loaded %q and then %q", first, again)
	}
	// Windows denies deleting a mapped DLL while a process still holds it.
	l1, l2 := p1.process().link, p2.process().link
	checkTerminal(t, p1.Close())
	checkTerminal(t, p2.Close())
	waitClosed(t, "first process to end", l1.dead)
	waitClosed(t, "second process to end", l2.dead)
	changeReleasedSnapshot(t, func() error { return os.Remove(first) })
	p3, second := loaded()
	if second == first {
		t.Fatal("loaded a file that is gone")
	}
	l3 := p3.process().link
	renamed := second + ".last"
	checkTerminal(t, os.Rename(second, renamed)) // a process still has it
	t.Cleanup(func() {
		checkTerminal(t, p3.Close())
		waitClosed(t, "renamed library process to end", l3.dead)
		changeReleasedSnapshot(t, func() error { return removeSnapshot(renamed) })
	})
	checkTerminal(t, os.WriteFile(second, []byte("changed"), 0o600))
	p4, third := loaded()
	l4 := p4.process().link
	t.Cleanup(func() {
		checkTerminal(t, p4.Close())
		waitClosed(t, "replacement library process to end", l4.dead)
		changeReleasedSnapshot(t, func() error { return removeSnapshot(third) })
	})
	if third == second {
		t.Fatal("loaded a changed file")
	}
	checkTerminal(t, os.WriteFile(filepath.Join(o.Package, o.Library), []byte("changed"), 0o600))
	if v, err := OpenView(t.Context(), o); err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatal(v, err)
	}
}

func TestViewProcessErrors(t *testing.T) {
	lockSettingsTest(t)
	for _, tc := range []struct{ name, flag, surface, title, document, step, cause string }{
		{name: "entry", flag: "-DNO_ENTRY", step: "entry"},
		{name: "crash", flag: "-DCRASH_OPEN", step: "initialize", cause: segfaultEnd},
		{name: "open", flag: "-DREFUSE_OPEN", step: "mount"},
		{name: "bind", surface: "toolWindow:refused", step: "bind"},
		{name: "title", title: "refused", step: "editor title"},
		{name: "document", surface: "customEditor:test", document: `{"path":"refused.md"}`, step: "editor document"},
		{name: "no-document", flag: "-DNO_DOCUMENT", surface: "customEditor:test", document: `{"path":"a.md"}`, step: "editor document"},
		{name: "untold", surface: "customEditor:test", step: "initialize", cause: "invalid plugin or surface"},
		{name: "kind", surface: "terminalProvider:test", step: "initialize", cause: "invalid plugin or surface"},
	} {
		flags := []string{"-DTEST_NAME=" + tc.name}
		if tc.flag != "" {
			flags = append(flags, tc.flag)
		}
		o := viewOptions(t, flags...)
		o.Execution = isolated(t)
		if tc.surface != "" {
			o.Surface = tc.surface
		}
		if tc.title != "" {
			o.EditorTitle = tc.title
		}
		o.EditorDocument = tc.document
		v, err := OpenView(t.Context(), o)
		if v != nil || err == nil || InitializationStep(err) != tc.step || !strings.Contains(err.Error(), tc.cause) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}

	o := viewOptions(t, "-DUNSUPPORTED")
	o.Execution = isolated(t)
	p := openViewPage(t, o)
	p.click("Reload")
	p.untilError()
	if e, ok := errors.AsType[*UnsupportedError](p.err); !ok || e.Operation != vivaCustomLayout {
		t.Fatal(p.err)
	}

	o = viewOptions(t)
	o.Execution = isolated(t)
	ctx, cancel := context.WithCancel(t.Context())
	v, err := OpenView(ctx, o)
	checkTerminal(t, err)
	cancel()
	if err := v.View(); !errors.Is(err, context.Canceled) || !errors.Is(v.View(), errSessionClosed) || v.Close() != nil {
		t.Fatal(err)
	}
}

// A custom editor is told its document before its first frame, in either place it runs.
func TestCustomEditorIsToldItsDocument(t *testing.T) {
	lockSettingsTest(t)
	o := viewOptions(t)
	o.Surface, o.EditorTitle, o.EditorDocument = "customEditor:test", "", `{"documentID":"d1","path":"a.md"}`
	for _, execution := range []Execution{{Mode: InProcess}, isolated(t)} {
		o.Execution = execution
		openViewPage(t, o).untilText("customEditor:test, zh-CN, 64 calls, " + o.EditorDocument)
	}
	o.Execution, o.EditorDocument = Execution{Mode: InProcess}, `{"path":"refused.md"}`
	v, err := OpenView(t.Context(), o)
	if err == nil {
		err = errors.Join(v.View(), v.Close())
	}
	if err == nil || InitializationStep(err) != "editor document" {
		t.Fatal(err)
	}
}

// B is already in the editor when Save is pressed, but only A's completion
// can submit it. C is independent and must wait for the window's snapshot.
func TestCustomEditorSaveOrdersNativeCalls(t *testing.T) {
	lockSettingsTest(t)
	o := viewOptions(t, "-DEDITOR_INPUT")
	o.Surface, o.EditorTitle, o.EditorDocument = "customEditor:test", "", `{"documentID":"d1","path":"a.md"}`
	for _, execution := range []Execution{{Mode: InProcess}, isolated(t)} {
		o.Execution = execution
		window := make(chan func(), 1)
		o.Post = func(f func()) { window <- f }
		p := openViewPage(t, o)
		p.untilText("customEditor:test, zh-CN, 64 calls, " + o.EditorDocument)
		p.click("Focus")
		p.untilText("|")
		checkTerminal(t, p.h.Type("A"))
		receive(t, p.slow)
		checkTerminal(t, p.h.Type("B"))
		ready, release := p.OpenedView.(EditorView).BeginEditorSave()
		t.Cleanup(release)
		checkTerminal(t, p.h.Type("C"))
		p.untilText("ABC|")
		waiting := func(input string) {
			t.Helper()
			select {
			case err := <-ready:
				t.Fatalf("mode %d: save overtook %s: %v", execution.Mode, input, err)
			default:
			}
			if len(p.failed) != 0 {
				t.Fatalf("mode %d: C ran before the snapshot", execution.Mode)
			}
		}
		waiting("A")
		p.hidden = true
		p.release <- struct{}{}
		if execution.Mode == InProcess {
			receive(t, window)()
		}
		select {
		case <-p.slow:
		case err := <-ready:
			t.Fatalf("mode %d: save finished before B started: %v", execution.Mode, err)
		case <-time.After(5 * time.Second):
			t.Fatalf("mode %d: A's callback did not dispatch B", execution.Mode)
		}
		waiting("B")
		p.release <- struct{}{}
		if execution.Mode == InProcess {
			receive(t, window)()
		}
		// Both modes must deliver replies while another tab owns the frame.
		if err := receive(t, ready); err != nil {
			t.Fatalf("mode %d: later failure reached the save: %v", execution.Mode, err)
		}
		if len(p.failed) != 0 {
			t.Fatal("later call ran before the save snapshot")
		}
		p.hidden = false
		p.untilText(`answer 2 to 102: 0 "slow"`)
		release()
		if err := receive(t, p.failed); !strings.Contains(err.Error(), "backend failed") {
			t.Fatal(err)
		}
		p.untilText("answer 3 to 101: 4 ")
	}
}

func TestCustomEditorSaveCallbackRetry(t *testing.T) {
	lockSettingsTest(t)
	o := viewOptions(t, "-DEDITOR_RETRY")
	o.Surface, o.EditorTitle, o.EditorDocument = "customEditor:test", "", `{"documentID":"d1","path":"a.md"}`
	for _, execution := range []Execution{{Mode: InProcess}, isolated(t)} {
		for _, observe := range []bool{true, false} {
			o.Execution = execution
			failures := make(chan error, 3)
			o.EditorFailed = nil
			if observe {
				o.EditorFailed = func(err error) { failures <- err }
			}
			o.Invoke = func(_ context.Context, _ string, params json.RawMessage) (json.RawMessage, error) {
				if string(params) == "[]" {
					return nil, errors.Join(errors.New("private detail"), context.DeadlineExceeded)
				}
				return json.RawMessage("true"), nil
			}
			p := openViewPage(t, o)
			p.untilText("customEditor:test, zh-CN, 64 calls, " + o.EditorDocument)
			p.click("Fail")
			p.untilText("answer 1 to 101: 4 ")
			if observe && (len(failures) != 1 || receive(t, failures) != errEditorCall) {
				t.Fatalf("mode %d: delivered failure was invisible before save", execution.Mode)
			}

			p.click("Slow")
			receive(t, p.slow)
			ready, release := p.OpenedView.(EditorView).BeginEditorSave()
			t.Cleanup(release)
			p.release <- struct{}{}
			p.untilText("answer 2 to 100: 4 ")
			receive(t, p.slow)
			if observe && (len(failures) != 1 || receive(t, failures) != context.DeadlineExceeded) {
				t.Fatalf("mode %d: retry overtook failure notification", execution.Mode)
			}
			select {
			case err := <-ready:
				t.Fatalf("mode %d: save overtook retry: %v", execution.Mode, err)
			default:
			}
			p.release <- struct{}{}
			p.untilText("answer 3 to 102: 0 true")
			var want error
			if !observe {
				want = context.DeadlineExceeded
			}
			if len(failures) != 0 {
				t.Fatalf("mode %d: repeated failure after successful retry", execution.Mode)
			}
			if err := receive(t, ready); err != want {
				t.Fatalf("mode %d, observe %t: save returned %v, want %v", execution.Mode, observe, err, want)
			}
			release()
		}
	}
}

func TestCustomEditorSaveDrainsSubmitBeforeNextFrame(t *testing.T) {
	lockSettingsTest(t)
	for _, unsupported := range []bool{false, true} {
		flags := []string{"-DEDITOR_SUBMIT"}
		if unsupported {
			flags = append(flags, "-DUNSUPPORTED")
		}
		o := viewOptions(t, flags...)
		o.Surface, o.EditorTitle, o.EditorDocument = "customEditor:test", "", `{"documentID":"d1","path":"a.md"}`
		o.Execution = isolated(t)
		p := openViewPage(t, o)
		p.untilText("customEditor:test, zh-CN, 64 calls, " + o.EditorDocument)
		p.click("Focus")
		p.untilText("|")
		checkTerminal(t, p.h.Type("edit"))
		p.untilText("edit|")

		// Key may repaint synchronously. Switch tabs before that repaint
		// can forward the submit to the helper through View.
		edits := capi.Stats().EditCallbacks
		p.before = func() { p.hidden = capi.Stats().EditCallbacks != edits }
		checkTerminal(t, p.h.Driver().Key(gfx.KeyEnter, 0))
		if capi.Stats().EditCallbacks == edits {
			t.Fatal("Enter did not submit the field")
		}
		if !p.process().EditorInputPending() {
			t.Fatal("hidden page lost the submit before the next frame")
		}
		ready, release := p.process().BeginEditorSave()
		t.Cleanup(release)
		p.hidden = true
		select {
		case <-p.slow:
		case err := <-ready:
			t.Fatalf("save overtook submit: %v", err)
		case <-time.After(5 * time.Second):
			t.Fatal("submit did not dispatch the edit")
		}
		select {
		case err := <-ready:
			t.Fatalf("save overtook the pending edit: %v", err)
		default:
		}
		p.release <- struct{}{}
		err := receive(t, ready)
		release()
		if unsupported {
			if e, ok := errors.AsType[*UnsupportedError](err); !ok || e.Operation != vivaCustomLayout {
				t.Fatalf("save missed the failed redraw: %v", err)
			}
		} else {
			checkTerminal(t, err)
			if p.process().EditorInputPending() {
				t.Fatal("hidden page still holds the acknowledged submit")
			}
		}
	}
}

func TestCustomEditorPendingUntilHelperCompletion(t *testing.T) {
	lockSettingsTest(t)
	o := viewOptions(t, "-DEDITOR_INPUT")
	o.Surface, o.EditorTitle, o.EditorDocument = "customEditor:test", "", `{"documentID":"d1","path":"a.md"}`
	o.Execution = isolated(t)
	returned := make(chan context.Context, 2)
	o.Invoke = func(ctx context.Context, _ string, _ json.RawMessage) (json.RawMessage, error) {
		returned <- ctx
		return json.RawMessage("null"), nil
	}
	p := openViewPage(t, o)
	p.untilText("Package 0")
	p.click("Focus")
	p.untilText("|")
	checkTerminal(t, p.h.Type("A"))
	receive(t, p.slow)
	checkTerminal(t, p.h.Type("B"))
	p.untilText("AB|")

	// Leave a fresh page unconsumed so the helper cannot deliver A until Save.
	v := p.process()
	p.hidden = true
	if _, ok := v.link.ask(5*time.Second, true, procNotify, appendWords(nil, 1, 0), []byte("x")); !ok {
		t.Fatal("helper did not publish the hidden page")
	}
	p.release <- struct{}{}
	waitClosed(t, "A to leave backend admission", receive(t, returned).Done())
	if len(v.held) != 0 || !v.EditorInputPending() {
		t.Fatal("replacement would lose B queued behind A's completion")
	}
	ready, release := v.BeginEditorSave()
	defer release()
	receive(t, p.slow)
	p.release <- struct{}{}
	checkTerminal(t, receive(t, ready))
	release()
	if v.EditorInputPending() {
		t.Fatal("completed callbacks still prevent replacement")
	}
}

func TestCustomEditorCrashBeforeInvoke(t *testing.T) {
	lockSettingsTest(t)
	o := viewOptions(t, "-DEDITOR_INPUT", "-DCRASH_BEFORE_INVOKE")
	o.Surface, o.EditorTitle, o.EditorDocument = "customEditor:test", "", `{"documentID":"d1","path":"a.md"}`
	o.Execution = isolated(t)
	writes := new(pluginbackend.Runner).BeginEditorSave(o.PluginID, "d1")
	defer writes.End()
	o.EditorFailed = writes.Reject
	p := openViewPage(t, o)
	p.untilText("Package 0")
	for i, input := range []string{"test", "A"} {
		p.click("Focus")
		p.untilText("|")
		checkTerminal(t, p.h.Type(input))
		if i == 0 {
			// An ordinary page acknowledged the text. The button itself
			// remains held when the helper dies, but isn't an edit.
			p.untilText("test|")
			p.click("Crash")
		}
		p.until("replacement editor", func() bool {
			return p.restarts == i+1 && p.process().link != nil && !p.process().renewed && slices.Contains(p.h.Texts(), "Package 0")
		})
		ready, release := p.process().BeginEditorSave()
		t.Cleanup(release)
		err := receive(t, ready)
		release()
		checkTerminal(t, err)
		if writes.Pending() != (i == 1) {
			t.Fatalf("after %q, unexpected rejection generation %d", input, writes.Rejection())
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := writes.Wait(ctx); !errors.Is(err, errEditorCall) {
		t.Fatalf("save after restart forgot the lost input: %v", err)
	}
	if !writes.DiscardRejected(writes.Rejection()) || writes.Pending() {
		t.Fatal("lost input still blocks close after explicit discard")
	}
}

func TestCustomEditorDrawFailureBeforeCompletion(t *testing.T) {
	o := viewOptions(t, "-DEDITOR_INPUT", "-DFAIL_DRAW_ON_NOTIFY")
	o.Surface, o.EditorTitle, o.EditorDocument = "customEditor:test", "", `{"documentID":"d1","path":"a.md"}`
	t.Run("inProcess", func(t *testing.T) {
		o.Execution = Execution{Mode: InProcess}
		checkEditorDrawFailure(t, o)
	})
	t.Run("isolated", func(t *testing.T) {
		o.Execution = isolated(t)
		checkEditorDrawFailure(t, o)
	})
}

func checkEditorDrawFailure(t *testing.T, o Options) {
	t.Helper()
	lockSettingsTest(t)
	writes := new(pluginbackend.Runner).BeginEditorSave(o.PluginID, "d1")
	defer writes.End()
	o.EditorFailed = writes.Reject
	p := openViewPage(t, o)
	p.untilText("Package 0")
	p.click("Focus")
	p.untilText("|")
	checkTerminal(t, p.h.Type("A"))
	receive(t, p.slow)
	// The page has acknowledged A, but its backend call is still blocked.
	p.untilText("A|")
	if !p.Notify("redraw", nil) {
		t.Fatal("redraw notification refused")
	}
	p.untilError()
	if o.Execution.Mode == Isolated {
		if !strings.Contains(p.err.Error(), "could not draw") {
			t.Fatalf("unexpected isolated view failure: %v", p.err)
		}
	} else if InitializationStep(p.err) != "draw failed" {
		t.Fatalf("unexpected view failure: %v", p.err)
	}
	receive(t, p.stopped)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for range 2 {
		if err := writes.Wait(ctx); !errors.Is(err, errEditorCall) || !writes.Pending() {
			t.Fatalf("save retry forgot the undelivered callback: %v", err)
		}
	}
	if !writes.DiscardRejected(writes.Rejection()) || writes.Pending() {
		t.Fatal("lost input still blocks close after explicit discard")
	}
}

func TestCustomEditorCrashBeforeSave(t *testing.T) {
	lockSettingsTest(t)
	o := viewOptions(t, "-DEDITOR_INPUT")
	o.Surface, o.EditorTitle, o.EditorDocument = "customEditor:test", "", `{"documentID":"d1","path":"a.md"}`
	o.Execution = isolated(t)
	writes := new(pluginbackend.Runner).BeginEditorSave(o.PluginID, "d1")
	defer writes.End()
	o.EditorFailed = writes.Reject
	p := openViewPage(t, o)
	p.untilText("Package 0")
	p.click("Focus")
	p.untilText("|")
	checkTerminal(t, p.h.Type("A"))
	receive(t, p.slow)
	p.untilText("A|")
	p.click("Crash")
	p.until("replacement editor", func() bool {
		return p.restarts == 1 && p.process().link != nil && !p.process().renewed && slices.Contains(p.h.Texts(), "Package 0")
	})
	ready, release := p.process().BeginEditorSave()
	defer release()
	checkTerminal(t, receive(t, ready))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := writes.Wait(ctx); !errors.Is(err, errEditorCall) || !writes.Pending() {
		t.Fatalf("save or close forgot the previous process's input: %v", err)
	}
	if !writes.DiscardRejected(writes.Rejection()) || writes.Pending() {
		t.Fatal("explicit discard did not clear the lost input")
	}
}

func TestCustomEditorSaveDoesNotCrossRestart(t *testing.T) {
	lockSettingsTest(t)
	o := viewOptions(t)
	o.Surface, o.EditorTitle, o.EditorDocument = "customEditor:test", "", `{"documentID":"d1","path":"a.md"}`
	o.Execution = isolated(t)
	p := openViewPage(t, o)
	const old = `answer 1 to 1: 0 {"function":"list","params":{"page":1}}`
	p.untilText("Package 0")
	p.click("Reload")
	p.untilText(old)
	p.click("Slow")
	receive(t, p.slow)
	ready, release := p.process().BeginEditorSave()
	defer release()
	p.click("Crash")
	if err := receive(t, ready); !errors.Is(err, context.Canceled) {
		t.Fatalf("save survived its process: %v", err)
	}
	p.until("replacement editor", func() bool {
		return p.restarts == 1 && !slices.Contains(p.h.Texts(), old) && slices.Contains(p.h.Texts(), "Package 0")
	})
	next, releaseNext := p.process().BeginEditorSave()
	defer releaseNext()
	release() // a late release belongs to the dead process
	checkTerminal(t, receive(t, next))
}

// Both in-process and isolated views deliver lithe_native_notify on the UI thread,
// coalesce notifications while hidden without waking or invoking the backend, and
// report false cleanly for libraries that do not export the optional hook.
func TestViewNotifyInProcessAndIsolated(t *testing.T) {
	lockSettingsTest(t)
	o := viewOptions(t)
	for _, tc := range []struct {
		name string
		exec Execution
	}{
		{"inProcess", Execution{Mode: InProcess}},
		{"isolated", isolated(t)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var wakes atomic.Int32
			opts := o
			opts.Execution = tc.exec
			opts.Wake = func() { wakes.Add(1) }
			loadedBefore := Stats()
			p := openViewPage(t, opts)
			p.untilText("toolWindow:test, zh-CN, 64 calls, Tab 标题")

			if !p.Notify("account", []byte(`{"rev":2}`)) {
				t.Fatal("Notify returned false for view exporting lithe_native_notify")
			}
			p.untilText(`notify 1 account: {"rev":2}`)

			if !p.Notify("auth", nil) {
				t.Fatal("Notify with nil payload returned false")
			}
			p.untilText("notify 2 auth: ")

			// Hide the view: repeated notifications coalesce by topic without waking
			// repeatedly or calling the backend until the view is drawn again.
			p.hidden = true
			checkTerminal(t, p.h.Frame())
			wakesBefore := wakes.Load()
			followedBefore := p.followed.Load()
			for i := 1; i <= 5; i++ {
				if !p.Notify("account", []byte(`{"rev":`+string(rune('0'+i))+`}`)) {
					t.Fatal("hidden account notify rejected")
				}
			}
			for range 3 {
				if !p.Notify("refresh", []byte(`{"seq":9}`)) {
					t.Fatal("hidden refresh notify rejected")
				}
			}
			if gotWakes := wakes.Load() - wakesBefore; gotWakes != 1 {
				t.Fatalf("hidden notifies triggered %d wakes, want 1", gotWakes)
			}
			checkTerminal(t, p.h.Frame())
			if p.followed.Load() != followedBefore {
				t.Fatalf("hidden view invoked backend (%d calls)", p.followed.Load()-followedBefore)
			}

			// Show the view again: coalesced "account" (rev:5) and "refresh" (seq:9)
			// arrive as 2 deliveries (notices 3 and 4) and trigger exactly one follow call.
			p.hidden = false
			// The backend may answer before the first frame is visible. Observe
			// the completed call and its triggering notification in the same frame.
			p.untilText(`answer 1 to 204: 0 {"function":"follow","params":[]}`)
			if got := p.followed.Load() - followedBefore; got != 1 {
				t.Fatalf("follow calls after unhide = %d, want 1", got)
			}
			if !slices.Contains(p.h.Texts(), `notify 4 refresh: {"seq":9} after draw 2`) {
				t.Fatal("the follow reply obscured the coalesced refresh notification")
			}

			if tc.exec.Mode == Isolated && Stats() != loadedBefore {
				t.Fatalf("isolated view loaded the library in the host process: before=%+v after=%+v", loadedBefore, Stats())
			}
		})
	}

	// Libraries without lithe_native_notify remain compatible and report false.
	plain := viewOptions(t, "-DNO_NOTIFY")
	for _, exec := range []Execution{{Mode: InProcess}, isolated(t)} {
		plain.Execution = exec
		p := openViewPage(t, plain)
		p.untilText("toolWindow:test, zh-CN, 64 calls, Tab 标题")
		if p.Notify("account", []byte(`{"rev":1}`)) {
			t.Fatalf("%v: Notify returned true without lithe_native_notify", exec.Mode)
		}
	}
}
