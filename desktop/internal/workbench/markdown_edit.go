package workbench

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type markdownEditKernel interface {
	MarkdownEditPlan(context.Context, core.MarkdownEditRequest) ([]core.MarkdownEdit, error)
}

// A request belongs to one revision AND selection. Moving the caret need not edit the buffer.
type markdownRequest struct {
	input           editorview.LineEditInput
	snapshot        rope.Rope
	cut             markdownCut
	action          string
	crlf, bareSlash bool
}

type markdownEditing struct {
	doc                     *document
	view                    *editorview.View
	revision, anchor, caret int
	slash                   bool
	slashPending            bool
	menuVisible             bool
	trigger                 int
	selected                string
	hovered                 string
	revealChoice            bool
	items                   []core.MarkdownEdit
	request                 *markdownRequest
	effect                  *ui.EffectState[[]core.MarkdownEdit, *markdownRequest]
}

func (s *markdownEditing) current(d *document) bool {
	if s == nil || d == nil || s.doc != d || s.view != d.view || d.view.Revision() != s.revision {
		return false
	}
	anchor, caret := d.view.SelectionOffsets()
	return anchor == s.anchor && caret == s.caret
}

func editableMarkdown(d *document) bool {
	return d != nil && d.view != nil && !d.virtual && d.pageMode != pageOnly && !d.view.ReadOnly() && !d.view.HasExtraCarets() && isMarkdownDocument(d)
}

// The viewport tokenizer may estimate its start state on a distant jump. Use the
// preview's fence-aware cuts instead. Never scan a large document for a toolbar.
func (r *markdownRequest) plan(ctx context.Context, k markdownEditKernel) ([]core.MarkdownEdit, error) {
	ctx, cancel := context.WithTimeout(ctx, kernelCallTimeout)
	defer cancel()
	if r.bareSlash {
		timer := time.NewTimer(150 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	in := r.input
	cut := r.cut
	if cut.offset == 0 && in.StartByte() >= 2*markdownCutSpan {
		if in.StartByte() > markdownPreviewMaxBytes {
			return nil, nil
		}
		prefix := r.snapshot.Delete(in.StartByte(), r.snapshot.Len())
		cuts, err := scanMarkdownCuts(ctx, prefix)
		if err != nil {
			return nil, err
		}
		cut = cuts.cuts[len(cuts.cuts)-1]
	}
	if in.StartByte()-cut.offset > 2*markdownCutSpan {
		return nil, nil
	}
	prefix, _ := r.snapshot.Substring(cut.offset, in.StartByte())
	if cut.fence != "" {
		prefix = cut.fence + "\n" + prefix
	}
	return k.MarkdownEditPlan(ctx, core.MarkdownEditRequest{
		Source: in.Source, Prefix: prefix, Action: r.action, CRLF: r.crlf,
		SelectionStart: in.SelectionStart, SelectionLength: in.SelectionLength,
	})
}

func (a *App) startMarkdownEdit(d *document, action string, trigger int) {
	kernel, ok := a.kernel.(markdownEditKernel)
	if !ok || !editableMarkdown(d) || d.view.IsComposing() {
		a.markdownEditing = nil
		return
	}
	in, ok := d.view.LineEditInput()
	if !ok {
		a.markdownEditing = nil
		return
	}
	anchor, caret := d.view.SelectionOffsets()
	req := &markdownRequest{input: in, snapshot: d.view.TextSnapshot(), action: action, crlf: d.view.LineEnding() == "crlf", bareSlash: action == "slash" && caret == trigger+1}
	if d.markdown != nil {
		m := &d.markdown.win
		if m.revision == d.view.Revision() && m.path == d.path && len(m.cuts.cuts) > 0 {
			window := m.cuts.window(in.StartByte())
			req.cut = markdownCut{offset: window.from, fence: window.fence}
		}
	}
	s := a.markdownEditing
	if s == nil || s.doc != d || s.view != d.view {
		s = &markdownEditing{doc: d, view: d.view}
		s.effect = ui.NewEffectKeyed(func(ctx context.Context, r *markdownRequest) ([]core.MarkdownEdit, error) { return r.plan(ctx, kernel) }).Sequential()
		a.markdownEditing = s
	}
	s.revision, s.anchor, s.caret = d.view.Revision(), anchor, caret
	s.request, s.items, s.menuVisible = req, nil, false
	s.slash, s.trigger = action == "slash", trigger
	s.slashPending = s.slash
	if s.slash && s.request.bareSlash {
		s.selected = ""
		s.hovered = ""
	}
}

// Only direct typing starts a query. A composition may refine one already open.
func (a *App) markdownText(d *document, event app.TextEvent, composing bool, anchor, caret, revision int) {
	s := a.markdownEditing
	if event.Kind == app.TextSetMarked || event.Kind == app.TextUnmark || event.Kind == app.TextCancelComposition {
		return
	}
	if event.Kind != app.TextInsert || d.view.Revision() == revision || !editableMarkdown(d) {
		a.markdownEditing = nil
		return
	}
	if s != nil && s.doc == d && s.slash && anchor == caret && s.caret == caret && s.revision == revision && !strings.ContainsAny(event.Text, "/\\:\n\r\t ") {
		a.startMarkdownEdit(d, "slash", s.trigger)
	} else if !composing && event.Text == "/" && anchor == caret {
		a.startMarkdownEdit(d, "slash", caret)
	} else {
		a.markdownEditing = nil
	}
}

func (a *App) markdownKey(d *document, e gfx.KeyEvent) bool {
	s := a.markdownEditing
	if !s.current(d) || e.Release || e.Modifiers != 0 || d.view.IsComposing() || !editableMarkdown(d) {
		return false
	}
	// Escape can cancel a query before its first frame, including the bare
	// slash delay. Completed hidden or empty results own no keys.
	if !s.menuVisible && !(s.slashPending && e.Key == gfx.KeyEscape) {
		return false
	}
	switch e.Key {
	case gfx.KeyEscape:
		a.markdownEditing = nil
	case gfx.KeyDown, gfx.KeyUp:
		index := s.index(s.selected)
		if index < 0 {
			index = s.index(s.hovered)
		}
		if e.Key == gfx.KeyDown {
			index = (index + 1) % len(s.items)
		} else if index <= 0 {
			index = len(s.items) - 1
		} else {
			index--
		}
		s.selected = s.items[index].Action
		s.hovered = ""
		s.revealChoice = true
	case gfx.KeyEnter:
		if i := s.index(s.selected); i >= 0 {
			a.applyMarkdownEdit(s, s.items[i])
		} else {
			a.markdownEditing = nil
			return false
		}
	default:
		return false
	}
	return true
}

func (s *markdownEditing) index(action string) int {
	for i, item := range s.items {
		if item.Action == action {
			return i
		}
	}
	return -1
}

func (a *App) applyMarkdownEdit(s *markdownEditing, edit core.MarkdownEdit) {
	d := s.doc
	if a.markdownEditing != s || !s.current(d) || !editableMarkdown(d) || d.view.IsComposing() ||
		a.project == nil || a.project.selectedDocument(a.project.docs.group) != d || a.windowInactive {
		return
	}
	a.markdownEditing = nil
	in := s.request.input
	var applied bool
	if edit.SelectOnly {
		applied = d.view.SelectLineRange(in, edit.SelectionStart, edit.SelectionLength)
	} else {
		applied = d.view.ApplyLineEdit(in, edit.ReplacedStart, edit.ReplacedLength, edit.Text, edit.SelectionStart, edit.SelectionLength)
	}
	// The window thread already checked the view, revision and selection above.
	// A rejected range here is an invalid plan, not a stale response.
	if !applied {
		a.markdownEditFailed(errors.New("invalid Markdown edit range"))
		return
	}
	if s.slash {
		a.performed("markdown.insert."+edit.Action, surfaceMenu)
	}
	a.focusDocument(d.id)
	a.invalidator.Invalidate()
}

func (a *App) markdownEditFailed(err error) {
	a.operationFailed("markdown_edit", err)
	a.notifyError(i18n.Shared(a.language(), "desktop.markdown.editFailed"))
}

// The page owns and cancels the effect on focus loss, tab changes and window close.
func (a *App) markdownPopup() {
	p := a.project
	d := p.selectedDocument(p.docs.group)
	if d == nil || ui.Canvas().Focused() != d.hit || a.windowInactive || d.lens != nil || !editableMarkdown(d) {
		a.markdownEditing = nil
		return
	}
	s := a.markdownEditing
	if !s.current(d) {
		a.markdownEditing = nil
		if a.settings.HideMarkdownFloatingBar && !a.settings.MarkdownToolbar {
			return
		}
		if _, ok := d.view.SelectionBounds(); !ok {
			return
		}
		a.startMarkdownEdit(d, "format", 0)
		s = a.markdownEditing
		if s == nil {
			return
		}
	}
	if d.view.IsComposing() && !s.slash {
		a.markdownEditing = nil
		return
	}
	ui.Effect(s.effect, s.request)
	if edits, err, ready := s.effect.Take(); ready {
		s.slashPending = false
		if err != nil {
			a.markdownEditFailed(err)
			return
		}
		if s.request.action != "format" && !s.slash {
			if len(edits) == 1 {
				a.applyMarkdownEdit(s, edits[0])
			}
			return
		}
		s.items = edits
		s.revealChoice = s.slash
		s.hovered = ""
		if s.index(s.selected) < 0 {
			s.selected = ""
		}
		a.invalidator.Invalidate()
	}
	if s.slash {
		// Only the rendered menu owns keys. A resize can hide it without
		// changing the revision, selection or the list of matches.
		wasVisible := s.menuVisible
		s.menuVisible = len(s.items) > 0 && !d.view.IsComposing() && a.markdownChoices(s)
		if s.menuVisible && !wasVisible {
			a.stopAutoCompletion()
			a.closeSemanticCompletion()
		} else if !s.menuVisible && wasVisible {
			s.selected, s.hovered, s.revealChoice = "", "", true
		}
	} else if len(s.items) > 0 && !a.settings.HideMarkdownFloatingBar {
		a.markdownFloatingBar(s)
	}
}
