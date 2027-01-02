package workbench

import (
	"context"
	"errors"
	"slices"
	"time"
	"weak"

	"github.com/1lck/Lithe-IDEA/desktop/internal/documentio"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// A view can contain a search box, filters and several editing controls.
// Field changes cannot tell the host which document a plugin will edit.
type nativeEditorInput struct {
	writes            editorWriteSource
	composing, failed bool
	unconfirmed       bool // rejected document edits must be resubmitted, even across a retry
	autoFocus         gfx.ID
	find              gfx.ID
}

type editorWriteSource interface {
	Pending() bool
	Wait(context.Context) error
	Confirm(context.Context) bool
	Reject(error)
	Rejection() uint64
	DiscardRejected(uint64) bool
	End()
}

// A view may paint its search box several frames after handling Find.
// Stop looking on the next user action. The view must actually acquire
// the focus it requested before that field may bypass the IME guard.
type nativeEditorFind struct {
	view         weak.Pointer[customEditorView]
	from, target gfx.ID
	until        time.Time
}

func (a *App) beginNativeFind(v *customEditorView) {
	a.nativeFind = nil
	if v.native.native.Find() {
		a.nativeFind = &nativeEditorFind{view: weak.Make(v), from: v.focus, until: a.now().Add(250 * time.Millisecond)}
	}
}

func (a *App) noteNativeFindFocus(v *customEditorView, canvas *gfx.Canvas, hits []gfx.Hit) {
	f := a.nativeFind
	if f == nil || f.view.Value() != v {
		return
	}
	if !a.now().Before(f.until) {
		a.nativeFind = nil
		return
	}
	if v.focus != f.from {
		if !v.focus.IsZero() && v.focus == f.target {
			v.input.find = v.focus
		}
		a.nativeFind = nil
		return
	}
	// AutoFocus is declared on every paint even after the user moved
	// elsewhere. Only a new declaration or an explicit request is relevant.
	target := canvas.FocusOnce()
	if target.IsZero() && canvas.FocusRequest() != v.input.autoFocus {
		target = canvas.FocusRequest()
	}
	if target.IsZero() || target == f.from {
		return
	}
	if slices.ContainsFunc(hits, func(hit gfx.Hit) bool { return hit.ID == target }) {
		f.target = target
	}
}

func (a *App) noteNativeEditorInput(v *customEditorView, canvas *gfx.Canvas, hits []gfx.Hit) {
	in := &v.input
	in.composing = false
	if !in.find.IsZero() && !slices.ContainsFunc(hits, func(hit gfx.Hit) bool { return hit.ID == in.find }) {
		in.find = gfx.ID{}
	}
	a.noteNativeFindFocus(v, canvas, hits)
	in.autoFocus = canvas.FocusRequest()
	if v.focus.IsZero() || v.focus == in.find {
		return
	}
	if field := a.root.TextInput(app.TextInputContext{ID: v.focus}); field != nil {
		in.composing = field.State.Composing
		if field.Editor != nil {
			in.composing = field.Editor.CompositionActive()
		}
		if in.composing && a.nativeFind != nil && a.nativeFind.view.Value() == v {
			a.nativeFind = nil
		}
	}
}

func (v *customEditorView) pendingInput() bool {
	return v != nil && (v.input.failed || v.input.unconfirmed || v.save != nil || (v.input.writes != nil && v.input.writes.Pending()))
}

func (v *customEditorView) composing() bool { return v != nil && v.input.composing }

func (v *customEditorView) busy() bool {
	return v.pendingInput() || v.composing()
}

// Only an in-flight request or an active composition may settle without
// another edit. A refusal needs new input or an explicit user decision.
func (v *customEditorView) canRetryAutoSave() bool {
	in := &v.input
	return v.save == nil && !in.failed && !in.unconfirmed && (in.writes == nil || in.writes.Rejection() == 0)
}

func (v *customEditorView) nativeInputPending() bool {
	if v == nil || v.native == nil {
		return false
	}
	// Sample the native queue first. A call can hand off a write or
	// record a rejection before disappearing from that queue.
	editor, ok := v.native.native.(interface{ EditorInputPending() bool })
	return ok && editor.EditorInputPending()
}

// A check can finish long after the save snapshot. Input received in
// between must survive a close or a reload, even on a still-clean buffer.
func (d *document) hasUnsettledEdits() bool {
	return d.custom.view.nativeInputPending() || d.dirty() || d.view.IsComposing() || d.custom.view.composing()
}

var (
	errEditorConflict = errors.New("custom editor writeback conflict")
	errEditorRejected = errors.New("custom editor writeback rejected")
	errNativeReply    = errors.New("native editor did not confirm its input")
)

// The view keeps subsequent native calls out of the backend until the
// window has taken the snapshot. A repeated Save requests a fresh boundary.
type customEditorSave struct {
	revision int
	prior    chan struct{}
	again    bool
	mode     saveMode
	consent  *documentio.HardLinkConsent
	stop     func()
}

func (v *customEditorView) cancelSave() {
	if v != nil && v.save != nil {
		v.save.stop()
		v.save = nil
	}
}

// View callbacks can dispatch more edits. Wait for them first and only
// then take the backend's snapshot, without blocking the window.
func waitEditorSave(ctx context.Context, ready <-chan error, writes func(context.Context) error, prior <-chan struct{}) error {
	if ready != nil {
		select {
		case err := <-ready:
			if err != nil {
				return errors.Join(errNativeReply, err)
			}
		case <-ctx.Done():
			return errors.Join(errNativeReply, ctx.Err())
		}
	}
	if writes != nil {
		if err := writes(ctx); err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				return err
			}
			return errEditorRejected
		}
	}
	if prior != nil {
		select {
		case <-prior:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return ctx.Err()
}

func (a *App) saveCustomEditor(p *project, d *document, v *customEditorView, mode saveMode, consent *documentio.HardLinkConsent) {
	if v.composing() || d.view.IsComposing() {
		a.customEditorSaveFailed(d, errComposing)
		return
	}
	if v.save != nil {
		v.save.again = true
		if mode == saveUser {
			v.save.mode = saveUser
			if consent != nil {
				v.save.consent = consent
			}
		}
		return
	}
	var wait func(context.Context) error
	if v.input.writes != nil {
		wait = v.input.writes.Wait
	}
	ready, release := v.native.native.BeginEditorSave()
	d.cancelAutoSave()
	d.saveAgain = false
	s := &customEditorSave{revision: d.view.Revision(), mode: mode, consent: consent}
	if d.saving {
		s.prior = make(chan struct{})
	}
	path, prior := d.path, s.prior
	v.save = s
	cancel := a.background(p, pluginhost.RequestTimeout, func(ctx context.Context) func(*App) {
		err := waitEditorSave(ctx, ready, wait, prior)
		return func(a *App) {
			if v.save != s {
				return
			}
			if p.docs.find(d.id) != d || d.custom.view != v {
				v.cancelSave()
				return
			}
			d.cancelAutoSave()
			switch {
			case err != nil:
				// A failed native call may never dispatch an edit. An
				// empty native batch on the next save cannot confirm it.
				if errors.Is(err, errNativeReply) {
					v.input.unconfirmed = true
					if v.input.writes != nil {
						v.input.writes.Reject(err)
					}
				}
				a.customEditorSaveFailed(d, err)
			case d.path != path || d.view.Revision() != s.revision || d.conflicted || d.saving || d.recoveredConflict:
				a.customEditorSaveFailed(d, errEditorConflict)
			case v.composing() || d.view.IsComposing():
				a.customEditorSaveFailed(d, errComposing)
			case s.again:
				v.cancelSave()
				a.saveCustomEditor(p, d, v, s.mode, s.consent)
			case v.input.unconfirmed || v.input.writes != nil && v.input.writes.Pending():
				a.customEditorSaveFailed(d, errEditorConflict)
			default:
				// Keep later callbacks out until the snapshot is captured.
				v.save = nil
				v.input.failed = false
				defer s.stop()
				if d.dirtySnapshot() {
					a.saveAfterEditor(p, d.id, s.mode, true, s.consent)
				} else {
					a.finishDocumentSave(d, nil)
				}
			}
		}
	})
	s.stop = func() {
		cancel()
		if release != nil {
			release()
		}
	}
}

// Only the editor's own version-checked writes may advance a pending save.
// An equal replacement does not acknowledge any other in-flight edit.
func (a *App) nativeEditorEdit(ctx context.Context, d *document, plugin string, before int, applied bool) {
	v := d.custom.view
	if v == nil || v.native == nil {
		return
	}
	if plugin == v.editor.View.PluginID {
		// A retry with no edits is not evidence that the host has the
		// rejected input. Only a version-checked change can confirm it.
		if !applied {
			v.input.unconfirmed = true
		} else if before != d.view.Revision() && (v.input.writes == nil || v.input.writes.Confirm(ctx)) {
			v.input.unconfirmed = false
		}
	}
	if v.save == nil {
		return
	}
	if plugin != v.editor.View.PluginID {
		if applied && before != d.view.Revision() {
			a.customEditorSaveFailed(d, errEditorConflict)
		}
		return
	}
	if !applied || v.save.revision != before {
		a.customEditorSaveFailed(d, errEditorConflict)
		return
	}
	v.save.revision = d.view.Revision()
}

func (a *App) customEditorSaveFailed(d *document, err error) {
	if v := d.custom.view; v != nil && d.custom.detachedInput == nil {
		v.cancelSave()
		// A late writeback may dirty the host buffer, but it must not
		// silently retry a save we just told the user had failed.
		if !errors.Is(err, errComposing) {
			v.input.failed = true
		}
	}
	d.cancelAutoSave()
	a.emit(documentFailedLevel, documentEventSaveFailed, documentSaveFields(d.id, d.view.Revision(), err))
	reason := i18n.Shared(a.language(), "desktop.nativeView.failed")
	switch {
	case errors.Is(err, errEditorConflict), errors.Is(err, errEditorRejected):
		reason = i18n.Shared(a.language(), "desktop.customEditor.saveConflict")
	case errors.Is(err, context.DeadlineExceeded):
		reason = i18n.Shared(a.language(), "desktop.customEditor.saveTimeout")
	case errors.Is(err, errComposing):
		reason = i18n.Shared(a.language(), "editor.completeInputBeforeSaving")
	}
	message := a.text.Editor.SaveFailed(d.name, reason)
	if !a.offerEditorRecovery(d, message) {
		a.notifyError(message)
	}
	a.finishDocumentSave(d, err)
}

// A failed native request might have been a search, or it might have
// contained the only copy of an edit. Let the user explicitly keep the
// host's text. Never write or close a document from an old notification.
func (a *App) offerEditorRecovery(d *document, message string) bool {
	v, token := d.custom.view, d.custom.detachedInput
	var generation uint64
	if token == nil && v != nil && v.input.writes != nil {
		generation = v.input.writes.Rejection()
	}
	if token == nil && generation == 0 {
		return false
	}
	view, id, revision := weak.Make(v), d.id, d.view.Revision()
	a.notifyOperationAction(message, "", i18n.Shared(a.language(), "desktop.customEditor.discardUnconfirmed"), func(a *App) {
		if a.project == nil {
			return
		}
		d := a.project.docs.find(id)
		if d == nil || d.custom.detachedInput != token || d.view.Revision() != revision || d.saving || d.view.IsComposing() {
			return
		}
		if token != nil {
			d.custom.detachedInput = nil
			return
		}
		v := view.Value()
		if v == nil || d.custom.view != v || v.save != nil || v.composing() || v.input.writes == nil ||
			!v.input.writes.DiscardRejected(generation) {
			return
		}
		v.input.unconfirmed, v.input.failed = false, false
	})
	return true
}
