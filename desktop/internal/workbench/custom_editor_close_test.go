package workbench

import (
	"context"
	"os"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

type queuedCloseEditor struct {
	*delayedEditor
	pending bool
}

func (e *queuedCloseEditor) EditorInputPending() bool { return e.pending }

// Hold the read after the first successful save. The view is still interactive
// while the window waits for the file, before any new request reaches the host.
func TestNativeCustomEditorInputDuringCloseCheck(t *testing.T) {
	for _, action := range []string{"edit", "composition", "external"} {
		t.Run(action, func(t *testing.T) {
			h, d, editor := openDelayedEditor(t)
			a, p := h.app, h.app.project
			v := d.custom.view
			view := &queuedCloseEditor{delayedEditor: editor}
			v.native.native = view
			h.await("idle file watcher", func() bool { return !d.checking && !d.checkPending })
			read, path := a.documentReader, d.path
			release := make(chan struct{})
			defer func() {
				a.documentReader = read
				view.pending = false
				v.input.composing = false
				select {
				case <-release:
				default:
					close(release)
				}
			}()
			a.documentReader = func(name string) ([]byte, error) {
				if name == path {
					select {
					case <-release:
					case <-t.Context().Done():
						return nil, t.Context().Err()
					}
					if action == "external" {
						return []byte("outside\n"), nil
					}
				}
				return read(name)
			}
			var calls int
			var closed bool
			a.saveBeforeClose(p, d, func(ok bool) { calls++; closed = ok })
			editor.reply <- nil
			h.await("close-time check", func() bool { return editor.released && d.checking && len(d.checkWaiters) > 0 })
			a.documentReader = read
			if action == "composition" {
				if err := h.driver.Compose("ni"); err != nil {
					t.Fatal(err)
				}
				if !v.composing() {
					t.Fatal("missing active native composition")
				}
			} else {
				if err := h.driver.Type("new "); err != nil {
					t.Fatal(err)
				}
				view.pending = true
			}
			close(release)
			h.await("checking new input before close", func() bool { return calls > 0 || editor.calls > 1 })
			if action == "composition" {
				if err := h.driver.CancelComposition(); err != nil {
					t.Fatal(err)
				}
			}
			if action != "edit" {
				if calls != 1 || closed || (action == "external" && !d.conflicted) {
					t.Fatalf("calls=%d closed=%v conflicted=%v", calls, closed, d.conflicted)
				}
				return
			}
			if calls != 0 || editor.calls != 2 || editor.released {
				t.Fatalf("unconfirmed close: calls=%d saves=%d released=%v", calls, editor.calls, editor.released)
			}
			if failure := writeBackEditor(t, h, d, d.view.Revision(), "new "); failure != nil {
				t.Fatal(failure)
			}
			view.pending = false
			editor.reply <- nil
			h.await("close after writeback", func() bool { return calls > 0 })
			if data, err := os.ReadFile(d.path); err != nil || string(data) != "new # Title\n" || calls != 1 || !closed || d.dirty() {
				t.Fatalf("disk=%q err=%v callbacks=%d closed=%v dirty=%v", data, err, calls, closed, d.dirty())
			}
		})
	}
}

func TestNativeCustomEditorProjectRechecksVerifiedTab(t *testing.T) {
	h, d, editor := openDelayedEditor(t)
	a, p := h.app, h.app.project
	h.await("idle file watcher", func() bool { return !d.checking && !d.checkPending })
	verified := map[int]int{d.id: d.view.Revision()}
	view := &queuedCloseEditor{delayedEditor: editor, pending: true}
	d.custom.view.native.native = view
	defer func() { view.pending = false }()
	var calls int
	var closed bool
	a.saveProjectPass(p, verified, func(ok bool) { calls++; closed = ok })
	if calls != 0 || editor.calls != 1 {
		t.Fatalf("project skipped a verified tab with later input: replies=%d saves=%d", calls, editor.calls)
	}
	if failure := writeBackEditor(t, h, d, d.view.Revision(), "late "); failure != nil {
		t.Fatal(failure)
	}
	view.pending = false
	editor.reply <- nil
	h.await("project close", func() bool { return calls > 0 })
	if data, err := os.ReadFile(d.path); err != nil || string(data) != "late # Title\n" || calls != 1 || !closed {
		t.Fatalf("disk=%q err=%v callbacks=%d closed=%v", data, err, calls, closed)
	}
}

func TestNativeCustomEditorPluginCloseCannotWaitForItsOwnReply(t *testing.T) {
	h, d, editor := openDelayedEditor(t)
	p := h.app.project
	view := &queuedCloseEditor{delayedEditor: editor, pending: true}
	d.custom.view.native.native = view
	defer func() { view.pending = false }()
	w, root, id := pluginWorkbench{app: h.app}, p.root, documentPublicID(d)
	_, err := callOnWindow(h, "close with native callback", func(ctx context.Context) (struct{}, error) {
		return struct{}{}, w.CloseDocument(ctx, root, id)
	})
	if hostErrorCode(err) != pluginservice.CodeBusy || p.docs.find(d.id) != d || editor.calls != 0 {
		t.Fatalf("close while plugin is awaiting a reply: %v, saves=%d", err, editor.calls)
	}
	view.pending = false
	_, err = callOnWindow(h, "close after callback", func(ctx context.Context) (struct{}, error) {
		return struct{}{}, w.CloseDocument(ctx, root, id)
	})
	if err != nil || p.docs.find(d.id) != nil {
		t.Fatalf("close after callback: %v", err)
	}
}

func TestNativeCustomEditorTabLimitPreservesQueuedInput(t *testing.T) {
	h, d, editor := openDelayedEditor(t)
	p := h.app.project
	view := &queuedCloseEditor{delayedEditor: editor, pending: true}
	d.custom.view.native.native = view
	defer func() { view.pending = false }()
	writeTreeFiles(t, p.root, "b.txt")
	keep := openTabLimitDoc(t, h, p, p.root, "b.txt")
	limit := 1
	h.app.settings.EditorTabLimit = &limit
	h.app.enforceTabLimit(p, keep)
	if p.docs.find(d.id) != d {
		t.Fatal("tab limit evicted an editor with queued input")
	}
	view.pending = false
	h.app.enforceTabLimit(p, keep)
	if p.docs.find(d.id) != nil {
		t.Fatal("tab limit did not evict the now-idle editor")
	}
}

func TestNativeCustomEditorPluginTrashKeepsPendingInput(t *testing.T) {
	trashed := stubTreeTrash(t)
	h, d, editor := openDelayedEditor(t)
	p := h.app.project
	view := &queuedCloseEditor{delayedEditor: editor, pending: true}
	d.custom.view.native.native = view
	defer func() { view.pending = false }()
	w := pluginWorkbench{app: h.app}
	err := changeOnWindow(h, "trash during native input", func(ctx context.Context) error {
		return w.TrashEntry(ctx, p.root, "a.md")
	})
	if hostErrorCode(err) != pluginservice.CodeBusy || len(*trashed) != 0 || p.docs.find(d.id) != d || editor.calls != 0 {
		t.Fatalf("trash with input in flight: err=%v trashed=%v saves=%d", err, *trashed, editor.calls)
	}
	if data, err := os.ReadFile(d.path); err != nil || string(data) != "# Title\n" {
		t.Fatalf("disk=%q err=%v", data, err)
	}
}

// Post the new input ahead of the disk result, after the plugin's
// initial save has finished. Only the user may start a new interactive save.
func TestNativeCustomEditorPluginCloseDuringDiskCheck(t *testing.T) {
	for _, step := range []string{"queued", "applied"} {
		t.Run(step, func(t *testing.T) {
			h, d, editor := openDelayedEditor(t)
			a, p := h.app, h.app.project
			view := &queuedCloseEditor{delayedEditor: editor}
			d.custom.view.native.native = view
			h.await("idle file watcher", func() bool { return !d.checking && !d.checkPending })
			read, path := a.documentReader, d.path
			defer func() {
				a.documentReader = read
				view.pending = false
			}()
			injected := false
			a.documentReader = func(name string) ([]byte, error) {
				if name == path {
					a.post(func(*App) {
						if injected || len(d.checkWaiters) == 0 {
							return
						}
						injected = true
						if step == "queued" {
							view.pending = true
						} else {
							insertFirst(t, d, "late ")
						}
					})
				}
				return read(name)
			}
			w, root, id := pluginWorkbench{app: a}, p.root, documentPublicID(d)
			// If an interactive save is started by mistake it can complete,
			// so the test fails on the result instead of a timeout.
			editor.reply <- nil
			err := changeOnWindow(h, "close during native input", func(ctx context.Context) error {
				return w.CloseDocument(ctx, root, id)
			})
			if !injected || hostErrorCode(err) != pluginservice.CodeBusy || p.docs.find(d.id) != d || editor.calls != 0 || len(a.prompts.queue) != 0 {
				t.Fatalf("injected=%v err=%v saves=%d prompts=%d", injected, err, editor.calls, len(a.prompts.queue))
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != "# Title\n" || !d.hasUnsettledEdits() {
				t.Fatalf("disk=%q err=%v pending=%v", data, err, d.hasUnsettledEdits())
			}
		})
	}
}
