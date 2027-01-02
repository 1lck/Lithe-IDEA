package workbench

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pacing"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type editorFindKey struct {
	query                             string
	version                           int
	matchCase, word, regex, selection bool
}

// editorFind holds only one document's bar and the result for an exact text revision.
// Matching and replacement planning belong to Core; text preparation runs on a worker.
type editorFind struct {
	open, replace, focus, refocus, pending bool
	query, replacement                     ui.Field
	matchCase, word, regex, selection      bool
	scope                                  *core.EditorByteRange
	key                                    editorFindKey
	computed                               bool
	matches                                []core.EditorByteRange
	controls                               []gfx.ID
	current                                int
	truncated                              bool
	failure                                string
	generation                             uint64
	cancel                                 context.CancelFunc
	timer                                  *time.Timer
	after                                  *core.EditorByteRange
	backwards                              bool
	// A negative debounce lets tests drive completion without elapsed-time synchronization.
	debounce time.Duration
	// pace is how long a search of the document takes, which is how long typing waits for it.
	pace pacing.Pace
	// reveal is set by opening the bar, changing the query or its options, and completing a
	// replacement: the next result then selects its match. A result produced only because the
	// document text changed refreshes highlights and the count and leaves the editor selection
	// alone, so typing or pasting with the bar open does not move the caret (#2793). Such a
	// result sets unvisited instead: current is the first match at or after the caret but is
	// not selected, so the next Next lands on it rather than one past it.
	reveal, unvisited bool
}

type editorFindKernel interface {
	FindEditorText(context.Context, []byte, core.EditorFindRequest) (core.EditorFindResult, error)
}

type editorFindChunkKernel interface {
	FindEditorTextChunks(context.Context, core.EditorTextSource, core.EditorFindRequest) (core.EditorFindResult, error)
}

// editorFindSource adapts native storage only; Core decides what to read and match.
type editorFindSource struct{ rope.Rope }

func (s editorFindSource) ReadAt(offset int, buffer []byte) int {
	n := 0
	s.Chunks(offset, offset+len(buffer), func(chunk string) bool {
		n += copy(buffer[n:], chunk)
		return n < len(buffer)
	})
	return n
}

func (a *App) openEditorFind(replace bool, surface actionSurface) {
	p := a.project
	if p == nil {
		return
	}
	d := p.selectedDocument(p.docs.group)
	if d == nil || d.view.IsComposing() {
		return
	}
	if v := d.custom.view; v != nil {
		// The find bar works on the text editor; a plugin's editor has its own, if any.
		if v.native != nil {
			a.beginNativeFind(v)
		} else if v.process != nil {
			v.process.body.OpenFind(replace)
		}
		return
	}
	f := &d.find
	start, end := d.view.Selection()
	isCurrentMatch := f.open && f.computed && !f.pending && f.key.version == d.view.Revision() &&
		f.current >= 0 && f.current < len(f.matches) &&
		start == f.matches[f.current].Start && end == f.matches[f.current].End
	if end > start && !isCurrentMatch {
		f.scope = &core.EditorByteRange{Start: start, End: end}
		if end-start <= searchSelectionMaxBytes {
			if selected := d.view.SelectedText(); !strings.ContainsAny(selected, "\r\n") {
				f.query.SetText(selected)
			}
		}
	}
	f.query.Select(0, utf8.RuneCountInString(f.query.Text()))
	f.after, f.backwards = nil, false
	f.open, f.replace, f.focus, f.refocus = true, replace, true, false
	f.computed, f.reveal = false, true
	a.performed("editor.find.open", surface)
	a.invalidator.Invalidate()
}

func (a *App) closeEditorFind(d *document) {
	f := &d.find
	f.generation++
	if f.cancel != nil {
		f.cancel()
		f.cancel = nil
	}
	if f.timer != nil {
		f.timer.Stop()
		f.timer = nil
	}
	f.open, f.pending, f.computed, f.reveal, f.unvisited = false, false, false, false, false
	f.matches = nil
	f.controls = nil
	f.refocus = true
	d.view.ClearSearchMatches()
	a.focusDocument(d.id)
}

func (a *App) closeEditorFindOnEscape(target gfx.ID) bool {
	if a.project == nil || target.IsZero() {
		return false
	}
	for _, d := range a.project.docs.list {
		if d.find.open && a.project.selectedDocument(d.group) == d && slices.Contains(d.find.controls, target) {
			a.closeEditorFind(d)
			return true
		}
	}
	return false
}

func (a *App) refreshEditorFind(p *project, d *document) {
	f := &d.find
	key := editorFindKey{f.query.Text(), d.view.Revision(), f.matchCase, f.word, f.regex, f.selection}
	if f.computed && key == f.key {
		return
	}
	// Only a change other than the document revision asks the result to select its match.
	if previous := f.key; previous.query != key.query || previous.matchCase != key.matchCase ||
		previous.word != key.word || previous.regex != key.regex || previous.selection != key.selection {
		f.reveal = true
	}
	f.key, f.computed = key, true
	f.generation++
	if f.cancel != nil {
		f.cancel()
		f.cancel = nil
	}
	if f.timer != nil {
		f.timer.Stop()
		f.timer = nil
	}
	f.matches = nil
	d.view.ClearSearchMatches()
	if key.query == "" {
		f.pending, f.failure = false, ""
		return
	}
	f.pending = true
	gen := f.generation
	start := func() { a.runEditorFind(p, d, nil, nil) }
	if f.debounce < 0 {
		start()
		return
	}
	delay := f.debounce
	if delay == 0 {
		delay = f.pace.Wait(80 * time.Millisecond)
	}
	f.timer = time.AfterFunc(delay, func() {
		a.post(func(a *App) {
			if a.project == p && p.docs.find(d.id) == d && f.open && f.generation == gen {
				f.timer = nil
				start()
			}
		})
	})
}

// runEditorFind snapshots the native rope in O(1). No source flattening, matching,
// replacement expansion or whole-document layout happens on the window thread.
func (a *App) runEditorFind(p *project, d *document, replacement *string, replaceStart *int) {
	kernel, ok := a.kernel.(editorFindKernel)
	if !ok {
		return
	}
	f := &d.find
	if f.cancel != nil {
		f.cancel()
	}
	ctx, cancel := context.WithTimeout(a.operationContext(p.ctx), kernelCallTimeout)
	f.cancel = cancel
	f.generation++
	gen := f.generation
	f.pending = true
	before := d.view.TextSnapshot()
	baseline := d.view.SavedSnapshot()
	large := d.large
	wrapColumns := d.view.WrapColumns()
	_, caret := d.view.SelectionOffsets()
	input := core.EditorFindRequest{Query: f.query.Text(), CaseSensitive: f.matchCase, WholeWord: f.word, Regex: f.regex, Caret: caret, Replacement: replacement, ReplaceStart: replaceStart}
	if large {
		input.After, input.Backwards = f.after, f.backwards
		f.after, f.backwards = nil, false
	}
	if f.selection {
		input.Range = f.scope
	}
	a.background(p, kernelCallTimeout, func(context.Context) func(*App) {
		defer cancel()
		var result core.EditorFindResult
		var err error
		began := time.Now()
		if large {
			if chunkKernel, ok := kernel.(editorFindChunkKernel); ok {
				result, err = chunkKernel.FindEditorTextChunks(ctx, editorFindSource{before}, input)
			} else {
				err = &core.Error{Command: "editor.find", Code: core.CodeNotSupported, Details: "missing_document_reader"}
			}
		} else {
			result, err = kernel.FindEditorText(ctx, before.Bytes(), input)
		}
		if replacement == nil {
			f.pace.Took(time.Since(began), err == nil)
		}
		var prepared editorview.PreparedEdit
		if err == nil && replacement != nil && len(result.Edits) > 0 {
			edits := make([]editorview.TextEdit, len(result.Edits))
			for i, e := range result.Edits {
				edits[i] = editorview.TextEdit{Range: editorview.Range{Start: e.Start, End: e.End}, Text: e.Text}
			}
			if large {
				prepared, err = editorview.PrepareSingleEdit(before, baseline, edits[0], wrapColumns)
			} else {
				prepared, err = editorview.PrepareEdits(before, baseline, edits)
			}
		}
		return func(a *App) { a.applyEditorFind(p, d, before, gen, replacement != nil, result, prepared, err) }
	})
}

func (a *App) applyEditorFind(p *project, d *document, before rope.Rope, gen uint64, replacing bool, result core.EditorFindResult, prepared editorview.PreparedEdit, err error) {
	f := &d.find
	if a.project != p || p.docs.find(d.id) != d || !f.open || f.generation != gen {
		return
	}
	f.pending = false
	if !d.view.TextSnapshot().Same(before) {
		f.computed = false
		if replacing {
			a.notifyInfo(i18n.Shared(a.language(), "desktop.editorFind.stale"))
		}
		return
	}
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		} // log-exempt: 用户取消：关闭或更新查询取消旧匹配。
		code := "failed"
		var failure *core.Error
		if errors.As(err, &failure) {
			code = failure.Details
		}
		if code != f.failure {
			a.operationFailed("editor_find", err)
		}
		f.failure = code
		f.reveal = false
		return
	}
	f.failure = ""
	if replacing {
		if len(result.Edits) > 0 {
			if !d.view.ApplyPreparedEdit(prepared) {
				f.computed = false
				a.notifyInfo(i18n.Shared(a.language(), "desktop.editorFind.stale"))
				return
			}
		}
		if result.Range != nil {
			f.scope = result.Range
		}
		f.computed, f.reveal = false, true
		a.notifyInfo(i18n.SharedFormat(a.language(), "desktop.editorFind.replaced", map[string]string{"count": strconv.Itoa(len(result.Edits))}))
		return
	}
	f.matches, f.truncated = result.Matches, result.Truncated
	f.current = 0
	if result.Selected != nil {
		f.current = *result.Selected
	}
	ranges := make([]editorview.Range, len(result.Matches))
	for i, r := range result.Matches {
		ranges[i] = editorview.Range{Start: r.Start, End: r.End}
	}
	d.view.SetSearchMatches(ranges)
	if f.reveal {
		f.reveal = false
		a.stepEditorFind(d, 0)
		return
	}
	// The selection stays. When it is exactly a nonempty match, such as one restored by Undo,
	// that match is current as if visited, so Replace current changes what the editor shows
	// selected. Otherwise current, Core's match after the caret, is not yet visited; a bare caret
	// on a zero-width match has not visited it either.
	f.unvisited = true
	if n := len(f.matches); n > 0 {
		anchor, active := d.view.SelectionOffsets()
		start, end := min(anchor, active), max(anchor, active)
		for _, i := range []int{f.current, (f.current - 1 + n) % n} {
			if m := f.matches[i]; start < end && m.Start == start && m.End == end {
				f.current, f.unvisited = i, false
				break
			}
		}
	}
}

func (a *App) stepEditorFind(d *document, by int) {
	f := &d.find
	if len(f.matches) == 0 || f.pending {
		return
	}
	if f.unvisited && by > 0 {
		by--
	}
	f.unvisited = false
	if d.large && by != 0 {
		match := f.matches[f.current]
		f.after, f.backwards = &match, by < 0
		// The large-document step is a new search whose result must select its match.
		f.reveal = true
		a.runEditorFind(a.project, d, nil, nil)
		return
	}
	f.current = (f.current + by + len(f.matches)) % len(f.matches)
	match := f.matches[f.current]
	d.view.SetSelection(match.Start, match.End)
}

func editorFindFailure(language i18n.Language, failure string) string {
	switch failure {
	case "invalid_pattern":
		return i18n.Shared(language, "desktop.editorFind.invalidPattern")
	case "source_too_large", "source_too_large_or_invalid":
		return i18n.Shared(language, "desktop.editorFind.tooLarge")
	case "too_many_matches":
		return i18n.Shared(language, "desktop.editorFind.tooMany")
	case "replacement_too_large":
		return i18n.Shared(language, "desktop.editorFind.replacementTooLarge")
	default:
		return i18n.Shared(language, "desktop.editorFind.failed")
	}
}

func (a *App) editorFindBar(p *project, d *document) {
	f := &d.find
	if !f.open {
		return
	}
	a.refreshEditorFind(p, d)
	f.controls = f.controls[:0]

	ui.Part("find" + strconv.Itoa(d.id))
	ui.Column().FillWidth().Shrink(0).PadX(8).PadY(5).Gap(4).Background(a.colors.Panel).Children(func() {
		ui.Row().FillWidth().Items(ui.Center).Gap(5).Children(func() {
			toggleLabel := i18n.Shared(a.language(), "desktop.editorFind.showReplace")
			toggleIcon := icons.ChevronRight
			if f.replace {
				toggleLabel = i18n.Shared(a.language(), "desktop.editorFind.hideReplace")
				toggleIcon = icons.ChevronDown
			}
			ui.Part("toggle-replace")
			toggle, toggled := a.gitToolButton(toggleLabel, toggleIcon, false, false)
			f.controls = append(f.controls, toggle.N().ID)
			if toggled {
				ui.After(func() {
					a.performed("editor.find.toggleReplace", surfaceButton)
					f.replace = !f.replace
				})
			}
			ui.Part("find-query")
			queryID := ui.ID()
			if f.focus {
				ui.Canvas().RequestFocus(queryID)
				f.focus = false
			}
			ui.TextField(&f.query, i18n.Shared(a.language(), "desktop.editorFind.find"), i18n.Shared(a.language(), "desktop.editorFind.find"), ui.WithID(queryID)).Icon(icons.Search).Grow(1).MinWidth(70).OnKey(func(event gfx.KeyEvent) gfx.EventResult {
				if event.Release {
					return gfx.EventResult{}
				}
				if event.Key == gfx.KeyEscape {
					a.closeEditorFind(d)
					return gfx.EventResult{Handled: true, Repaint: true}
				}
				if event.Key == gfx.KeyEnter {
					by := 1
					if event.Modifiers&gfx.ModifierShift != 0 {
						by = -1
					}
					a.stepEditorFind(d, by)
					return gfx.EventResult{Handled: true, Repaint: true}
				}
				return gfx.EventResult{}
			})
			current := 0
			if len(f.matches) > 0 {
				current = f.current + 1
			}
			if d.large {
				label := i18n.Shared(a.language(), "desktop.editorFind.largeNavigation")
				if !f.pending && len(f.matches) == 0 && f.query.Text() != "" && f.failure == "" {
					label = i18n.Shared(a.language(), "desktop.editorFind.noMatches")
				}
				ui.Text(label).FontSize(12).Color(a.colors.Subtle)
			} else {
				ui.Text(i18n.SharedFormat(a.language(), "desktop.editorFind.count", map[string]string{"current": strconv.Itoa(current), "total": strconv.Itoa(len(f.matches))})).FontSize(12).Color(a.colors.Subtle)
			}
			prev, prevClicked := a.gitToolButton(i18n.Shared(a.language(), "desktop.editorFind.previous"), icons.ArrowUp, false, f.pending || len(f.matches) == 0)
			f.controls = append(f.controls, prev.N().ID)
			if prevClicked {
				ui.After(func() { a.stepEditorFind(d, -1) })
			}
			next, nextClicked := a.gitToolButton(i18n.Shared(a.language(), "desktop.editorFind.next"), icons.ArrowDown, false, f.pending || len(f.matches) == 0)
			f.controls = append(f.controls, next.N().ID)
			if nextClicked {
				ui.After(func() { a.stepEditorFind(d, 1) })
			}
			closeBtn, closeClicked := a.gitToolButton(i18n.Shared(a.language(), "desktop.editorFind.close"), icons.X, false, false)
			f.controls = append(f.controls, closeBtn.N().ID)
			if closeClicked {
				ui.After(func() { a.closeEditorFind(d) })
			}
		})
		ui.Part("find-options")
		ui.Row().FillWidth().Items(ui.Center).Gap(18).Children(func() {
			for _, option := range []struct {
				key      string
				label    string
				value    *bool
				disabled bool
			}{{"case", i18n.Shared(a.language(), "desktop.editorFind.case"), &f.matchCase, false}, {"word", i18n.Shared(a.language(), "desktop.editorFind.word"), &f.word, false}, {"regex", i18n.Shared(a.language(), "desktop.editorFind.regex"), &f.regex, false}, {"selection", i18n.Shared(a.language(), "desktop.editorFind.selection"), &f.selection, f.scope == nil}} {
				ui.Part(option.key)
				cb := ui.Checkbox(option.value, option.label).Disabled(option.disabled)
				f.controls = append(f.controls, cb.N().ID)
			}
		})
		if f.replace {
			ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
				ui.Part("replacement")
				ui.TextField(&f.replacement, i18n.Shared(a.language(), "desktop.editorFind.replace"), i18n.Shared(a.language(), "desktop.editorFind.replace")).Grow(1).MinWidth(70).OnKey(func(event gfx.KeyEvent) gfx.EventResult {
					if event.Release {
						return gfx.EventResult{}
					}
					if event.Key == gfx.KeyEscape {
						a.closeEditorFind(d)
						return gfx.EventResult{Handled: true, Repaint: true}
					}
					return gfx.EventResult{}
				})
				disabled := d.view.ReadOnly() || d.view.IsComposing() || f.pending || len(f.matches) == 0 || f.failure != ""
				replaceOne := ui.Button(i18n.Shared(a.language(), "desktop.editorFind.replaceOne")).Outline().Small().Disabled(disabled)
				f.controls = append(f.controls, replaceOne.N().ID)
				if replaceOne.Clicked() {
					ui.After(func() {
						if f.unvisited {
							// After an edit nothing is selected yet: show the match first, as Next
							// would, and replace it on the next click.
							a.stepEditorFind(d, 0)
							return
						}
						r := f.replacement.Text()
						at := f.matches[f.current].Start
						a.performed("editor.find.replace", surfaceButton)
						a.runEditorFind(p, d, &r, &at)
					})
				}
				replaceAll := ui.Button(i18n.Shared(a.language(), "desktop.editorFind.replaceAll")).Outline().Small().Disabled(disabled || f.truncated || d.large)
				f.controls = append(f.controls, replaceAll.N().ID)
				if replaceAll.Clicked() {
					ui.After(func() {
						r := f.replacement.Text()
						a.performed("editor.find.replaceAll", surfaceButton)
						a.runEditorFind(p, d, &r, nil)
					})
				}
			})
			if d.large {
				ui.Wrap(i18n.Shared(a.language(), "desktop.editorFind.largeReplaceAllDisabled")).FontSize(12).Color(a.colors.Subtle)
			}
		}
		if f.failure != "" {
			ui.Wrap(editorFindFailure(a.language(), f.failure)).FontSize(12).Color(a.colors.Deleted)
		} else if f.pending {
			ui.Text(i18n.Shared(a.language(), "desktop.editorFind.loading")).FontSize(12).Color(a.colors.Subtle)
		} else if f.truncated {
			ui.Wrap(i18n.Shared(a.language(), "desktop.editorFind.tooMany")).FontSize(12).Color(a.colors.Subtle)
		}
	})
	ui.Divider()
}

func (f *editorFind) dispose() {
	f.generation++
	if f.cancel != nil {
		f.cancel()
		f.cancel = nil
	}
	if f.timer != nil {
		f.timer.Stop()
		f.timer = nil
	}
	f.open = false
	f.matches = nil
	f.controls = nil
}
