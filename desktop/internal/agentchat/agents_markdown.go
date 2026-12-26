package agentchat

import (
	"context"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/markdowncode"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	vivatext "github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

// An agent's reply is Markdown. The Agent tool window draws it natively with Viva's
// MarkdownView, as the hover popup and the update notes draw theirs, and never in a web view:
// headings, lists, bold and italic, rules, tables, quotes, inline code on a tinted pill, fenced
// blocks in the editor's font with the editor's grammars and links that open on a click.
//
// The view is laid out once per width and text, in the layout pass (a reply's height depends on
// the width the list gives it), and painted every frame. While a reply streams in, each new
// piece re-parses and lays out the text again; the code blocks are colored once the reply is
// complete, away from the window thread, from the same grammars the hover uses.
//
// The text can be selected with the pointer (a drag, a double click for a word, a triple click
// for a line) and copied with ⌘C; ⌘A selects the whole reply. A press clears the selection
// of the other replies of the conversation. A click on a web link opens the browser; a link to a
// file inside the project opens the file in the editor, at the line the link names. Nothing of
// the reply is logged.

// agentMarkdown is one reply of a conversation, drawn by a MarkdownView. It belongs to the
// window thread.
type agentMarkdown struct {
	owner *Conversation
	// source is the reply's Markdown; revision counts its changes, from 1.
	source   string
	revision uint64
	doc      markdown.Document
	view     components.MarkdownView
	style    components.MarkdownStyle
	input    ui.Handlers
	draw     func(*ui.DrawContext)
	sizer    agentMarkdownSizer
	// canvas is the canvas of the paint that declared the view, which the layout pass measures
	// with.
	canvas *gfx.Canvas
	// laid says what the view was laid out for; width is the width the layout pass gave the view
	// last and height the text's height there.
	laid          agentMarkdownKey
	width, height float32
	// label is the rendered text: the control's accessible name and what a word or a line is
	// found in.
	label string
	id    gfx.ID
	// selection is the selected part of label.
	selection ui.TextRange
	// pressed is set while the primary button is down on the view; moved once it dragged.
	pressed, moved bool
	press          gfx.Point
	clicks         int
	// link is the link the press landed on, -1 for none.
	link int
	// tokens are the highlighted lines of the code blocks; highlighted is the revision they, or
	// the highlight on its way, are for.
	tokens      markdowncode.Tokens
	highlighted uint64
	// bare draws code blocks without their fill and border, for a view on a card of its own: the
	// command of a step.
	bare bool
	// User text is built from literal spans. Its links can open only the
	// attachments the user supplied, including paths outside the workspace.
	userPaths  []string
	userKey    string
	userGen    uint64
	userCancel context.CancelFunc
	userWidth  float32
}

func (md *agentMarkdown) cancelUserLinks() {
	md.userGen++
	if md.userCancel != nil {
		md.userCancel()
		md.userCancel = nil
	}
}

const (
	// agentProseFontSize and agentProseLineHeight match `.assistant-prose` (prototype.html:940, 13px * 1.62).
	agentProseFontSize   = 13
	agentProseLineHeight = 21.06
	// agentCodeCopyMargin is the space between a code block's copy button and the block's top
	// and right edges.
	agentCodeCopyMargin = 5
	// agentCodeCopyInset keeps the right side of a code block's lines clear of its copy button.
	agentCodeCopyInset = 20 + 2*agentCodeCopyMargin
	// agentCodeActionsInset keeps the right side of a reply's code block lines clear of its
	// Insert and Copy buttons.
	agentCodeActionsInset = 2*24 + 2 + 2*agentCodeCopyMargin
)

// agentMarkdownKey is what a layout of a reply depends on.
type agentMarkdownKey struct {
	width, size, lineHeight float32
	face                    gfx.MonoFace
	palette, revision       uint64
	tokens                  bool
	// bare changes the room the code blocks keep for their buttons.
	bare bool
}

// agentMarkdownSizer gives a reply the width of its row and takes the height of its text there.
type agentMarkdownSizer struct {
	a  *Chat
	md *agentMarkdown
}

func (s *agentMarkdownSizer) MeasureWidth(*ui.LayoutContext) float32 { return s.md.userWidth }

func (s *agentMarkdownSizer) PlaceWidth(ctx *ui.LayoutContext, bounds ui.Rect) {
	md := s.md
	if bounds.Width != md.width {
		md.width = bounds.Width
		s.a.layoutAgentMarkdown(md)
	}
	if ctx.Count() > 0 {
		ctx.SetX(0, bounds.X)
		ctx.SetWidth(0, bounds.Width)
	}
	// The copy button of code block i is child i+1, in the block's top right corner. A button
	// declared for a block the text no longer has takes no room.
	codes := md.view.Codes()
	for i := 1; i < ctx.Count(); i++ {
		if i > len(codes) {
			ctx.SetWidth(i, 0)
			continue
		}
		code := codes[i-1].Bounds
		ctx.SetWidth(i, ctx.Width(i))
		ctx.SetX(i, bounds.X+code.X+code.Width-ctx.Width(i)-agentCodeCopyMargin)
	}
}

func (s *agentMarkdownSizer) MeasureHeight(*ui.LayoutContext) float32 { return s.md.height }

func (s *agentMarkdownSizer) PlaceHeight(ctx *ui.LayoutContext, bounds ui.Rect) {
	if ctx.Count() > 0 {
		ctx.SetY(0, bounds.Y)
		ctx.SetHeight(0, bounds.Height)
	}
	codes := s.md.view.Codes()
	for i := 1; i < ctx.Count(); i++ {
		if i > len(codes) {
			ctx.SetHeight(i, 0)
			continue
		}
		ctx.SetY(i, bounds.Y+codes[i-1].Bounds.Y+agentCodeCopyMargin)
		ctx.SetHeight(i, ctx.Height(i))
	}
}

// agentMarkdownOf is the view of a reply, made the first time the reply is drawn and kept, by
// the entry's serial, while the transcript keeps the entry.
func (a *Chat) agentMarkdownOf(conversation *Conversation, serial uint64, source string) *agentMarkdown {
	md := a.agentTextOf(conversation, serial)
	md.setSource(source)
	return md
}

// agentTextOf shares the view and input lifecycle with literal user text,
// without parsing it as an agent's Markdown reply first.
func (a *Chat) agentTextOf(conversation *Conversation, serial uint64) *agentMarkdown {
	if conversation.markdown == nil {
		conversation.markdown = map[uint64]*agentMarkdown{}
	}
	md := conversation.markdown[serial]
	if md == nil {
		md = a.newAgentMarkdown(conversation)
		conversation.markdown[serial] = md
	}
	return md
}

// newAgentMarkdown makes the view of a reply of conversation, with its handlers.
func (a *Chat) newAgentMarkdown(conversation *Conversation) *agentMarkdown {
	md := &agentMarkdown{owner: conversation, link: -1}
	md.sizer = agentMarkdownSizer{a: a, md: md}
	md.style.Highlight = func(info, line string, dst []components.MarkdownCodeRun) []components.MarkdownCodeRun {
		return a.codePalette().Runs(md.tokens, "", info, line, dst)
	}
	md.input = ui.Handlers{Role: gfx.RoleGroup, Pointer: func(event gfx.PointerEvent) gfx.EventResult {
		return a.agentMarkdownPointer(md, event)
	}}
	md.draw = func(dc *ui.DrawContext) { a.paintAgentMarkdown(dc, md) }
	return md
}

// setSource takes the reply's current text, parsing it when it changed.
func (md *agentMarkdown) setSource(source string) {
	if source == md.source && md.revision > 0 {
		return
	}
	md.source = source
	md.revision++
	md.doc.Parse(source)
}

// agentMarkdownBlock declares the reply, as wide as the row and as tall as its text. A
// complete reply has its code blocks colored at the end of the paint.
func (a *Chat) agentMarkdownBlock(md *agentMarkdown, complete bool) {
	md.canvas = ui.Canvas()
	if md.width > 0 {
		// The text, the theme or the colors may have changed at the width the row already has.
		a.layoutAgentMarkdown(md)
	}
	var control ui.Box
	lang := a.language()
	ui.CustomLayout(&md.sizer).FillWidth().Children(func() {
		ui.Part("markdown")
		md.id = ui.ID()
		ui.Part("markdown")
		control = ui.Control(md.label, &md.input).
			HitWith(md.id, md.label, gfx.HitOptions{Role: gfx.RoleGroup, Cursor: gfx.PointerCursorText}).
			Draw(md.draw)
		copyLabel := i18n.Shared(lang, "desktop.agents.copyCode")
		if md.bare {
			for i, code := range md.view.Codes() {
				ui.KeyInt(i)
				if a.agentActionButton(copyLabel, icons.Copy, false, "", false) {
					text := code.Text
					ui.After(func() { a.copyAgentText(text) })
				}
			}
		} else {
			// Each block's buttons share one row, so the sizer still places one child per block.
			insertLabel := i18n.Shared(lang, "desktop.agents.insertCode")
			cannotInsert := !a.host.CanInsertCode(a.project())
			for i, code := range md.view.Codes() {
				text := code.Text
				ui.KeyInt(i)
				ui.Row().Gap(2).Items(ui.Center).Children(func() {
					ui.Part("insert")
					if a.agentActionButton(insertLabel, icons.ArrowDownToLine, false, "", cannotInsert) {
						ui.After(func() { a.host.InsertCode(a.project(), text) })
					}
					ui.Part("copy")
					if a.agentActionButton(copyLabel, icons.Copy, false, "", false) {
						ui.After(func() { a.copyAgentText(text) })
					}
				})
			}
		}
	})
	if control.Shortcut(ui.Primary, "c") {
		if text := md.view.SelectedText(md.selection); text != "" {
			ui.After(func() { a.copyAgentText(text) })
		}
	}
	if control.Shortcut(ui.Primary, "a") {
		md.selection = ui.TextRange{Focus: md.view.TextLen()}
	}
	if complete && md.highlighted != md.revision {
		a.agentsView.highlights = append(a.agentsView.highlights, md)
	}
}

// layoutAgentMarkdown lays the reply out at the width its row gave it, in the window's body font,
// half a point larger and more widely spaced in an editor tab, with code in the editor's, when
// anything it depends on changed.
func (a *Chat) layoutAgentMarkdown(md *agentMarkdown) {
	if md.canvas == nil || md.width <= 0 {
		return
	}
	palette := a.codePalette()
	key := agentMarkdownKey{
		width: md.width, size: agentProseFontSize, lineHeight: agentProseLineHeight,
		face: a.look.Mono, palette: palette.Version, revision: md.revision, tokens: md.tokens != nil,
		bare: md.bare,
	}
	if md.laid == key {
		return
	}
	md.laid = key
	// A bare block (a step's command) keeps only its Copy button; a reply's blocks keep Insert
	// and Copy.
	md.style.CodeInset = agentCodeActionsInset
	if md.bare {
		md.style.CodeInset = agentCodeCopyInset
	}
	md.style.Size = key.size
	md.style.LineHeight = key.lineHeight
	md.style.MonoFace = key.face
	md.height = md.view.Layout(md.canvas, md.style, &md.doc, md.width)
	md.label = md.view.SelectedText(ui.TextRange{Focus: md.view.TextLen()})
	if end := len(md.label); md.selection.Anchor > end || md.selection.Focus > end {
		md.selection = ui.TextRange{}
	}
}

// agentMarkdownLook colors a reply: code blocks on a card with a faint border, inline code on the
// raised surface, links in the accent's text color and code in the editor's colors.
func (a *Chat) agentMarkdownLook() components.MarkdownLook {
	look := components.MarkdownLookFor(a.theme)
	tokens := a.agentTokens()
	look.Text, look.Muted, look.Link = tokens.textPrimary, tokens.textMuted, tokens.accentText
	look.CodeFill = tokens.elevated
	look.Line = tokens.border
	look.InlineCodeFill = tokens.surface
	look.Selection = tokens.editorSelBg
	look.Radius = agentRadiusMD
	look.Code = a.codePalette().Colors
	return look
}

// paintAgentMarkdown draws the reply where the layout put its control, with its selection and
// the hit regions of its links.
func (a *Chat) paintAgentMarkdown(dc *ui.DrawContext, md *agentMarkdown) {
	look := a.agentMarkdownLook()
	if md.bare {
		look.CodeFill, look.Line = gfx.Color{}, gfx.Color{}
	}
	md.view.Paint(dc.Canvas, components.MarkdownPaint{
		Look: look, X: dc.Rect.X, Y: dc.Rect.Y,
		Links: md.input.Parts(), Selection: md.selection,
	})
}

// agentMarkdownPointer selects the reply's text with the primary button and opens the link a
// click lands on.
func (a *Chat) agentMarkdownPointer(md *agentMarkdown, event gfx.PointerEvent) gfx.EventResult {
	at := gfx.Point{X: event.X, Y: event.Y}
	switch event.Kind {
	case gfx.PointerDown:
		if event.Button != gfx.PointerButtonPrimary {
			return gfx.EventResult{}
		}
		md.claimSelection()
		md.pressed, md.moved, md.press, md.clicks, md.link = true, false, at, max(event.ClickCount, 1), -1
		if index, ok := event.Target.In(md.input.Parts()); ok {
			md.link = index
		}
		took := gfx.EventResult{Handled: true, Repaint: true, Focus: md.id}
		offset, ok := md.view.OffsetAt(at)
		if !ok {
			md.selection = ui.TextRange{}
			return took
		}
		switch {
		case md.clicks >= 3:
			md.selection = lineRangeAt(md.label, offset)
		case md.clicks == 2:
			md.selection = wordRangeAt(md.label, offset)
		case event.Modifiers&gfx.ModifierShift != 0:
			md.selection.Focus = offset
			md.moved = true
		default:
			md.selection = ui.TextRange{Anchor: offset, Focus: offset}
		}
		return took
	case gfx.PointerMove:
		if !md.pressed {
			return gfx.EventResult{}
		}
		if !md.moved && math.Abs(float64(at.X-md.press.X)) < 3 && math.Abs(float64(at.Y-md.press.Y)) < 3 {
			return gfx.EventResult{Handled: true}
		}
		md.moved = true
		if offset, ok := md.view.OffsetAt(at); ok {
			md.selection.Focus = offset
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.PointerUp:
		if !md.pressed {
			return gfx.EventResult{}
		}
		md.pressed = false
		if !md.moved && md.clicks == 1 && md.link >= 0 {
			if index, ok := event.Target.In(md.input.Parts()); ok && index == md.link {
				destination := md.view.Link(index)
				if len(md.userPaths) > 0 {
					a.openAgentAttachment(md.userPaths, destination)
				} else {
					a.openAgentLink(md.owner, destination)
				}
			}
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return gfx.EventResult{}
}

// claimSelection makes this reply the conversation's selected one, clearing the selection of
// the reply that had it.
func (md *agentMarkdown) claimSelection() {
	owner := md.owner
	if owner == nil {
		return
	}
	if previous := owner.selected; previous != nil && previous != md {
		previous.selection = ui.TextRange{}
	}
	owner.selected = md
}

// wordRangeAt is the word, or the run of spaces or punctuation, around a byte offset of text.
func wordRangeAt(text string, offset int) ui.TextRange {
	offset = min(max(offset, 0), len(text))
	for offset > 0 && offset < len(text) && !utf8.RuneStart(text[offset]) {
		offset--
	}
	word := vivatext.WordRange(text, utf8.RuneCountInString(text[:offset]))
	return ui.TextRange{Anchor: runeByteOffset(text, word.Start), Focus: runeByteOffset(text, word.End)}
}

// lineRangeAt is the line of text around a byte offset, without its line break.
func lineRangeAt(text string, offset int) ui.TextRange {
	offset = min(max(offset, 0), len(text))
	start := strings.LastIndexByte(text[:offset], '\n') + 1
	end := len(text)
	if at := strings.IndexByte(text[offset:], '\n'); at >= 0 {
		end = offset + at
	}
	return ui.TextRange{Anchor: start, Focus: end}
}

// runeByteOffset is the byte offset of the rune with index runes in text, its length past the end.
func runeByteOffset(text string, runes int) int {
	if runes <= 0 {
		return 0
	}
	n := 0
	for offset := range text {
		if n == runes {
			return offset
		}
		n++
	}
	return len(text)
}

// copyAgentText puts text of a conversation on the clipboard.
func (a *Chat) copyAgentText(text string) {
	a.copyAgentHistoryText(text)
}

// endAgentChatFrame starts the work the conversation's paint asked for: coloring the code
// blocks of the replies that are complete, and comparing the file changes of the tool calls
// shown (agents_diff.go). The paint only notes them, as an After runs only after a paint that
// delivers an event, and a reply that completes or scrolls into view comes with none.
func (a *Chat) endAgentChatFrame() {
	v := &a.agentsView
	queued := v.highlights
	v.highlights = v.highlights[:0]
	for _, md := range queued {
		a.highlightAgentMarkdown(md)
	}
	a.flushAgentDiffs()
}

// highlightAgentMarkdown colors the reply's code blocks away from the window thread with the
// editor's grammars; the tokens reach the reply while its text is still the one they are for.
func (a *Chat) highlightAgentMarkdown(md *agentMarkdown) {
	if md.highlighted == md.revision {
		return
	}
	md.highlighted = md.revision
	blocks := markdowncode.Blocks(&md.doc, "")
	if len(blocks) == 0 {
		return
	}
	registry, revision := a.host.Grammars(), md.revision
	a.background(a.project(), 0, func(ctx context.Context) func(*Chat) {
		tokens := markdowncode.Highlight(ctx, registry, blocks)
		return func(*Chat) {
			if md.revision == revision {
				md.tokens = tokens
			}
		}
	})
}

// openAgentLink follows a link of a reply of owner: a web address opens in the browser, a file
// inside the open project opens in the editor at the line the link names. A relative path is
// relative to where the agent worked, which for a recorded session is its recorded folder.
// Anything else is ignored: the reply is the agent's, so it opens neither other schemes nor
// files outside the project.
func (a *Chat) openAgentLink(owner *Conversation, destination string) {
	if parsed, err := url.Parse(destination); err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != "" {
		a.performed("agents.link", SurfaceButton)
		if err := a.host.OpenURL(parsed.String()); err != nil {
			a.operationFailed("open_url", err)
		}
		return
	}
	p := a.project()
	if p == nil || p.Remote {
		return
	}
	if path, line, ok := agentLinkTarget(p.Root, owner, destination); ok {
		a.openAgentFile(p, path, line)
	}
}

// agentLinkTarget resolves a file link of a reply of owner, relative to the folder the agent
// worked in, to a file inside the project at root and the line it names.
func agentLinkTarget(root string, owner *Conversation, destination string) (string, int, bool) {
	base := root
	if owner != nil && owner.history != nil && owner.history.cwd != "" {
		base = owner.history.cwd
	}
	path, line, ok := agentLinkFile(base, destination)
	if !ok || !within(root, path) {
		return "", 0, false
	}
	return path, line, true
}

// openAgentFile opens a file an agent named, inside the open local project, at the one-based
// line, when it is a regular file; it is checked away from the window thread.
func (a *Chat) openAgentFile(p *Project, path string, line int) {
	if p == nil || p.Remote || !within(p.Root, path) {
		return
	}
	a.background(p, hostCallTimeout, func(context.Context) func(*Chat) {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		return func(a *Chat) {
			a.performed("agents.openFile", SurfaceButton)
			a.host.OpenFile(p, path, line)
		}
	})
}

// agentLinkFile resolves a link of a reply to a file below root and the one-based line it names:
// a path, absolute or relative to root, or a file URL, with an optional ":12", ":12:5" or "#L12"
// after it.
func agentLinkFile(root, destination string) (string, int, bool) {
	if root == "" || destination == "" {
		return "", 0, false
	}
	target := destination
	// A bare "main.go:3" parses as the URL scheme "main.go"; a scheme followed by a line
	// number is a file and its line.
	if parsed, err := url.Parse(destination); err == nil && parsed.Scheme != "" && !lineSuffix(parsed.Opaque) {
		if parsed.Scheme != "file" || (parsed.Host != "" && parsed.Host != "localhost") {
			return "", 0, false
		}
		target = parsed.Path
		if parsed.Fragment != "" {
			target += "#" + parsed.Fragment
		}
	} else if unescaped, err := url.PathUnescape(destination); err == nil {
		target = unescaped
	}
	line := 0
	if at := strings.LastIndex(target, "#L"); at >= 0 {
		if n, ok := leadingNumber(target[at+2:]); ok {
			line = n
		}
		target = target[:at]
	}
	if line == 0 {
		target, line = cutLineSuffix(target)
	}
	if target == "" {
		return "", 0, false
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(root, filepath.FromSlash(target))
	}
	target = filepath.Clean(target)
	if !within(root, target) {
		return "", 0, false
	}
	return target, line, true
}

// lineSuffix reports whether s is "12" or "12:5".
func lineSuffix(s string) bool {
	line, column, cut := strings.Cut(s, ":")
	return digits(line) && (!cut || digits(column))
}

func digits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

// cutLineSuffix takes a ":line" or ":line:column" off the end of a path.
func cutLineSuffix(path string) (string, int) {
	head, last, ok := cutLastColon(path)
	if !ok {
		return path, 0
	}
	n, err := strconv.Atoi(last)
	if err != nil || n <= 0 {
		return path, 0
	}
	if before, previous, ok := cutLastColon(head); ok {
		if line, err := strconv.Atoi(previous); err == nil && line > 0 {
			return before, line
		}
	}
	return head, n
}

// cutLastColon splits s at its last colon.
func cutLastColon(s string) (string, string, bool) {
	at := strings.LastIndexByte(s, ':')
	if at < 0 {
		return s, "", false
	}
	return s[:at], s[at+1:], true
}

// leadingNumber is the positive number s starts with.
func leadingNumber(s string) (int, bool) {
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	n, err := strconv.Atoi(s[:end])
	return n, err == nil && n > 0
}

// within reports whether path is inside the directory dir.
func within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
