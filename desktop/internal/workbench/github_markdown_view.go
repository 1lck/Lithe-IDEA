package workbench

import (
	"context"
	"math"
	"net/url"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/markdownhtml"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
)

// pullRequestMarkdown keeps the native renderer's document and width-dependent
// layout with one response. Visible content is prepared once in the background;
// repainting and scrolling reuse it and paint only the visible Markdown rows.
type pullRequestMarkdown struct {
	source    string
	doc       markdown.Document
	view      components.MarkdownView
	style     components.MarkdownStyle
	input     ui.Handlers
	draw      func(*ui.DrawContext)
	sizer     pullRequestMarkdownSizer
	canvas    *gfx.Canvas
	width     float32
	height    float32
	laid      bool
	selection ui.TextRange
	pressed   bool
	moved     bool
	press     gfx.Point
	link      int
	id        gfx.ID
	ready     bool
	pending   bool
	closed    bool
	cancel    context.CancelFunc
	palette   uint64
	tokens    map[hoverCodeKey][]syntax.Token
	highlight func(string, string, []components.MarkdownCodeRun) []components.MarkdownCodeRun
}

func newPullRequestMarkdown(source string) *pullRequestMarkdown {
	text := &pullRequestMarkdown{source: source, link: -1}
	return text
}

// Parsing and code tokenization use the same Core dialect and editor grammars as
// document previews. Only immutable input crosses the background boundary.
func (a *App) preparePullRequestMarkdown(text *pullRequestMarkdown) {
	if text.ready || text.pending || text.closed || text.source == "" {
		return
	}
	text.pending = true
	a.githubMarkdownQueue = append(a.githubMarkdownQueue, text)
}

// A paint with no input event must also render newly visible content. Viva's
// c.After is input-only, so start queued work at the normal end-of-frame hook.
func (a *App) endGitHubMarkdownFrame() {
	queued := a.githubMarkdownQueue
	a.githubMarkdownQueue = nil
	for _, text := range queued {
		a.renderPullRequestMarkdown(text)
	}
}

func (a *App) renderPullRequestMarkdown(text *pullRequestMarkdown) {
	if text.closed {
		return
	}
	p, source := a.project, text.source
	kernel, ok := a.kernel.(interface {
		RenderMarkdown(context.Context, string) (string, error)
	})
	registry := a.syntaxRegistry()
	text.cancel = a.background(p, markdownRenderTimeout, func(ctx context.Context) func(*App) {
		var doc markdown.Document
		if ok {
			html, err := kernel.RenderMarkdown(ctx, source)
			a.githubOperationFailedIn(ctx, "github_markdown_render", err)
			if err == nil {
				markdownhtml.ApplyHTML(&doc, html)
			} else {
				doc.Parse(source)
			}
		} else {
			doc.Parse(source)
		}
		tokens := hoverCodeTokens(ctx, registry, markdownCodeBlocks(&doc, ""))
		return func(a *App) {
			text.pending, text.ready = false, true
			text.cancel = nil
			if text.closed {
				return
			}
			text.doc, text.tokens, text.laid = doc, tokens, false
		}
	})
}

func (text *pullRequestMarkdown) close() {
	if text != nil {
		text.closed = true
		if text.cancel != nil {
			text.cancel()
		}
	}
}

type pullRequestMarkdownSizer struct{ text *pullRequestMarkdown }

func (s *pullRequestMarkdownSizer) MeasureWidth(*ui.LayoutContext) float32 { return 0 }
func (s *pullRequestMarkdownSizer) PlaceWidth(ctx *ui.LayoutContext, bounds ui.Rect) {
	t := s.text
	if t.width != bounds.Width || !t.laid {
		t.width, t.laid = bounds.Width, true
		t.height = t.view.Layout(t.canvas, t.style, &t.doc, max(bounds.Width, 1))
	}
	ctx.SetX(0, bounds.X)
	ctx.SetWidth(0, bounds.Width)
}
func (s *pullRequestMarkdownSizer) MeasureHeight(*ui.LayoutContext) float32 {
	return s.text.height
}
func (s *pullRequestMarkdownSizer) PlaceHeight(ctx *ui.LayoutContext, bounds ui.Rect) {
	ctx.SetY(0, bounds.Y)
	ctx.SetHeight(0, bounds.Height)
}

func (a *App) drawPullRequestMarkdown(text *pullRequestMarkdown, label string) {
	if text == nil {
		return
	}
	a.preparePullRequestMarkdown(text)
	if !text.ready && text.source != "" {
		ui.Text(i18n.Shared(a.language(), "desktop.github.loading")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
		return
	}
	if text.draw == nil {
		text.sizer.text = text
		text.input = ui.Handlers{Role: gfx.RoleGroup, Pointer: func(event gfx.PointerEvent) gfx.EventResult {
			return a.pullRequestMarkdownPointer(text, event)
		}}
		text.draw = func(dc *ui.DrawContext) {
			clip := dc.Rect
			for _, parent := range dc.Canvas.Clips() {
				b := parent.Bounds
				x, y := max(clip.X, b.X), max(clip.Y, b.Y)
				clip = gfx.Rect{X: x, Y: y, Width: max(min(clip.X+clip.Width, b.X+b.Width)-x, 0), Height: max(min(clip.Y+clip.Height, b.Y+b.Height)-y, 0)}
			}
			if clip.Width <= 0 || clip.Height <= 0 {
				return
			}
			look := components.MarkdownLookFor(a.theme)
			look.Text, look.Link, look.Selection = a.colors.Text, a.colors.Accent, a.colors.Selection
			look.Code = a.hoverPalette().colors
			text.view.Paint(dc.Canvas, components.MarkdownPaint{
				Look: look, X: dc.Rect.X, Y: dc.Rect.Y, Clip: clip,
				Links: text.input.Parts(), Selection: text.selection,
			})
		}
		text.highlight = func(info, line string, dst []components.MarkdownCodeRun) []components.MarkdownCodeRun {
			return a.markdownCodeRuns(text.tokens, "", info, line, dst)
		}
	}
	style := components.MarkdownStyle{Size: a.theme.Metrics.FontSizeS, LineHeight: a.theme.Metrics.FontSizeS * 1.5, MonoFace: a.fonts.editor.face}
	style.Highlight = text.highlight
	palette := a.hoverPalette().version
	if text.palette != palette || text.style.Size != style.Size || text.style.LineHeight != style.LineHeight || text.style.MonoFace != style.MonoFace {
		text.style, text.laid = style, false
		text.palette = palette
	}
	ui.Part("body")
	text.canvas, text.id = ui.Canvas(), ui.ID()
	var control ui.Box
	ui.CustomLayout(&text.sizer).FillWidth().MinWidth(0).Children(func() {
		ui.Part("body")
		control = ui.Control(label, &text.input).
			HitWith(text.id, label, gfx.HitOptions{Role: gfx.RoleGroup, Cursor: gfx.PointerCursorText}).Draw(text.draw)
	})
	if control.Shortcut(ui.Primary, "a") {
		text.selection = ui.TextRange{Focus: text.view.TextLen()}
	}
	if control.Shortcut(ui.Primary, "c") {
		if selected := text.view.SelectedText(text.selection); selected != "" {
			ui.After(func() { a.copyMenuText(selected) })
		}
	}
}

func (a *App) pullRequestMarkdownPointer(text *pullRequestMarkdown, event gfx.PointerEvent) gfx.EventResult {
	at := gfx.Point{X: event.X, Y: event.Y}
	switch event.Kind {
	case gfx.PointerDown:
		if event.Button != gfx.PointerButtonPrimary {
			return gfx.EventResult{}
		}
		text.pressed, text.moved, text.press, text.link = true, false, at, -1
		if index, ok := event.Target.In(text.input.Parts()); ok {
			text.link = index
		}
		if offset, ok := text.view.OffsetAt(at); ok {
			switch {
			case event.ClickCount >= 3:
				text.selection = lineRangeAt(text.view.PlainText(), offset)
			case event.ClickCount == 2:
				text.selection = wordRangeAt(text.view.PlainText(), offset)
			case event.Modifiers&gfx.ModifierShift != 0:
				text.selection.Focus, text.moved = offset, true
			default:
				text.selection = ui.TextRange{Anchor: offset, Focus: offset}
			}
		}
		return gfx.EventResult{Handled: true, Repaint: true, Focus: text.id}
	case gfx.PointerMove:
		if !text.pressed {
			return gfx.EventResult{}
		}
		if math.Abs(float64(at.X-text.press.X)) >= 3 || math.Abs(float64(at.Y-text.press.Y)) >= 3 {
			text.moved = true
		}
		if text.moved {
			if offset, ok := text.view.OffsetAt(at); ok {
				text.selection.Focus = offset
			}
		}
		return gfx.EventResult{Handled: true, Repaint: text.moved}
	case gfx.PointerUp:
		if !text.pressed {
			return gfx.EventResult{}
		}
		text.pressed = false
		if !text.moved && event.ClickCount <= 1 && text.link >= 0 {
			if index, ok := event.Target.In(text.input.Parts()); ok && index == text.link {
				// GitHub bodies are remote content. Links can open web addresses,
				// never local files or arbitrary application URL schemes.
				if link, err := url.Parse(text.view.Link(index)); err == nil && (link.Scheme == "https" || link.Scheme == "http") && link.Host != "" {
					a.openPullRequestInBrowser(link.String())
				}
			}
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return gfx.EventResult{}
}

// The field remains the only draft source. Editing is view state owned by the
// same create form or PR tab, so navigation and rendering cannot replace input.
type pullRequestMarkdownDraft struct {
	editing bool
	preview *pullRequestMarkdown
}

func (a *App) pullRequestMarkdownToggle(draft *pullRequestMarkdownDraft, disabled func() bool) {
	label, icon := i18n.Shared(a.language(), "desktop.github.markdown.edit"), icons.Pencil
	if draft.editing {
		label, icon = i18n.Shared(a.language(), "desktop.github.markdown.preview"), icons.Eye
	}
	if _, hit := a.toolIconButton(label, icon, draft.editing, disabled != nil && disabled()); hit {
		ui.After(func() {
			if disabled != nil && disabled() {
				return
			}
			a.performed("github.markdown.mode", surfaceButton)
			draft.editing = !draft.editing
		})
	}
}

func (a *App) drawPullRequestMarkdownDraft(field *ui.Field, draft *pullRequestMarkdownDraft, label string, height float32, disabled bool) {
	if draft.editing {
		ui.Part("editor")
		ui.TextArea(field, label, label).FillWidth().Height(height).Disabled(disabled)
		return
	}
	source := field.Text()
	if draft.preview == nil || draft.preview.source != source {
		draft.preview.close()
		draft.preview = newPullRequestMarkdown(source)
	}
	ui.Part("preview")
	ui.Scroll().Scrollbars().FillWidth().Height(height).Children(func() {
		if source == "" {
			ui.Text(i18n.Shared(a.language(), "desktop.github.markdown.empty")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
			return
		}
		a.drawPullRequestMarkdown(draft.preview, label)
	})
}
