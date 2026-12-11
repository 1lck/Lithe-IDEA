package workbench

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

// Only presentation state lives here. Core owns token boundaries, suggestions,
// insertion text and reference reconciliation. File paths use the existing
// workspace finder; links belong to this draft and never enter diagnostics.
// Note: 输入引用与异步边界见 .agents/notes/implemented/architecture/2026-11-30-agent-turn-interaction-and-delivery.md。
type agentComposerState struct {
	fieldID                    gfx.ID
	input                      app.TextInput
	editor                     *text.Editor
	open, loading, initialized bool
	focused, composing         bool
	text                       string
	cursor                     int
	session                    string
	reported                   []agents.ComposerItem
	attached                   []string
	gen                        uint64
	cancel                     context.CancelFunc
	dismissed                  bool
	dismissedCursor            int
	analysis                   agents.ComposerAnalysis
	items                      []agents.ComposerSuggestion
	active                     int
	list                       ui.ListState
	files                      agentFileSearchState
	mentions                   []agentFileMention
	pendingFiles               []string
	rows                       []agentComposerRow
	err                        string
	spansText                  string
	spans                      [][2]int
	spanPaths                  map[int]string
	shellWidth                 float32
	shellDraw                  func(*ui.DrawContext)
}

type agentFileMention struct {
	path, label string
}

type agentComposerRow struct {
	heading string
	item    *agents.ComposerSuggestion
	path    string
}

func (a *App) dismissAgentComposer(conversation *agentConversation) {
	st := &conversation.composer
	if st.cancel != nil {
		st.cancel()
		st.cancel = nil
	}
	if st.files.cancel != nil {
		st.files.cancel()
		st.files.cancel = nil
	}
	st.files.gen++
	st.files.loading = false
	st.gen++
	st.open, st.loading, st.dismissed = false, false, true
	st.dismissedCursor = st.cursor
}

// composerInput keeps Viva's editor, shaping, undo and IME. TextEvent.Apply is
// the framework's native editing adapter; only acceptance of an open candidate
// intercepts an unmodified newline. A composition always retains the key.
func (a *App) composerInput(conversation *agentConversation, original *app.TextInput) *app.TextInput {
	st := &conversation.composer
	if original == nil || original.Editor == nil {
		return original
	}
	st.editor = original.Editor
	st.input = *original
	if !st.open {
		return original
	}
	st.input.NavigationKeys = true
	st.input.Editor = nil
	st.input.State = agentComposerTextState(st.editor)
	st.input.OnEvent = func(event app.TextEvent) (app.TextState, error) {
		if event.Kind == app.TextCommandEvent && event.Command == app.TextInsertNewline && !st.editor.CompositionActive() && st.open {
			a.acceptAgentComposer(a.project, conversation)
		} else {
			event.Apply(st.editor)
		}
		state := agentComposerTextState(st.editor)
		state.Redraw = true
		return state, nil
	}
	return &st.input
}

func agentComposerTextState(editor *text.Editor) app.TextState {
	selection := editor.Selection()
	composition, composing := editor.Composition()
	return app.TextState{
		Value: editor.String(), Selection: app.TextRange{Start: selection.Start, End: selection.End},
		SelectionReversed: editor.Caret() == selection.Start && selection.Start != selection.End,
		Composition:       app.TextRange{Start: composition.Start, End: composition.End}, Composing: composing,
		TentativeComposition: editor.TentativeCompositionEnabled(), CompositionIdentity: editor.TentativeCompositionIdentity(),
	}
}

func (a *App) agentComposerConversation(id gfx.ID) *agentConversation {
	if id.IsZero() {
		return nil
	}
	for _, conversation := range a.agentsView.conversations {
		if conversation.composer.fieldID == id {
			return conversation
		}
	}
	if record := a.agentsView.history.record; record != nil && record.conversation.composer.fieldID == id {
		return record.conversation
	}
	return nil
}

func (a *App) agentComposerKey(event gfx.KeyEvent) gfx.EventResult {
	conversation := a.agentComposerConversation(event.Target)
	if conversation == nil || event.Release {
		return gfx.EventResult{}
	}
	st := &conversation.composer
	if !st.open || st.editor == nil || st.editor.CompositionActive() {
		return gfx.EventResult{}
	}
	if event.Key == gfx.KeyEnter && event.Modifiers&(gfx.ModifierMeta|gfx.ModifierControl) != 0 {
		a.dismissAgentComposer(conversation)
		switch {
		case conversation.transcript.Live() && conversation.canSendPrompt():
			a.sendPrompt(a.project, conversation, surfaceShortcut)
		case conversation.transcript.Live() && conversation.canInput("steer"):
			a.sendAgentInput(a.project, conversation, "steer", surfaceShortcut)
		case conversation.transcript.Live() && conversation.canInput("queue"):
			a.sendAgentInput(a.project, conversation, "queue", surfaceShortcut)
		case !conversation.transcript.Live():
			a.continueConversation(a.project, conversation, surfaceShortcut)
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if event.Modifiers != 0 {
		return gfx.EventResult{}
	}
	switch event.Key {
	case gfx.KeyEscape:
		a.dismissAgentComposer(conversation)
	case gfx.KeyUp, gfx.KeyDown:
		if len(st.rows) > 0 {
			delta := 1
			if event.Key == gfx.KeyUp {
				delta = -1
			}
			for range len(st.rows) {
				st.active = (st.active + delta + len(st.rows)) % len(st.rows)
				if st.rows[st.active].heading == "" {
					break
				}
			}
			st.list.ScrollIntoView(st.active)
		}
	case gfx.KeyEnter, gfx.KeyTab:
		a.acceptAgentComposer(a.project, conversation)
	default:
		return gfx.EventResult{}
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

// No I/O or token scans run during paint. Each draft/caret/session change gets
// one cancellable request; the generation and snapshot reject stale answers.
func (a *App) updateAgentComposer(p *project, conversation *agentConversation, field ui.Box) {
	st := &conversation.composer
	st.fieldID = field.N().ID
	input := a.root.TextInput(app.TextInputContext{ID: st.fieldID})
	if input == nil || input.Editor == nil {
		return
	}
	editor := input.Editor
	st.editor = editor
	focused, composing := field.State().Focused, editor.CompositionActive()
	cursor := editor.ByteOffset(editor.Caret())
	draft := conversation.prompt
	session := ""
	if conversation.transcript.Live() {
		session = conversation.transcript.Session
	}
	reported := conversation.transcript.ComposerItems
	reportedChanged := (st.reported == nil) != (reported == nil) || !slices.Equal(st.reported, reported)
	attachmentsChanged := !slices.Equal(st.attached, conversation.attachments)
	if st.initialized && st.text == draft && st.cursor == cursor && st.session == session && st.focused == focused && st.composing == composing && !reportedChanged && !attachmentsChanged {
		return
	}
	textChanged := st.text != draft
	st.initialized, st.text, st.cursor, st.session = true, draft, cursor, session
	st.focused, st.composing = focused, composing
	st.reported, st.attached = slices.Clone(reported), slices.Clone(conversation.attachments)
	if textChanged {
		st.dismissed = false
	}
	if st.cancel != nil {
		st.cancel()
	}
	if st.files.cancel != nil {
		st.files.cancel()
		st.files.cancel = nil
		st.files.gen++
		st.files.loading = false
	}
	st.files.results, st.files.err = nil, ""
	st.gen++
	gen := st.gen
	st.loading, st.items, st.rows, st.err = true, nil, nil, ""
	st.open = st.open && focused && !composing && !st.dismissed
	// Empty drafts need no library I/O, while deleting all mentions still reconciles.
	if draft == "" && len(st.mentions) == 0 && len(conversation.references) == 0 {
		st.open, st.loading = false, false
		return
	}
	if composing {
		st.loading = false
		return
	}
	request := agents.ComposerSuggestRequest{Text: draft, Cursor: cursor, Session: session, Limit: 50}
	if session == "" {
		request.Agent = conversation.agent.Key()
	}
	mentions, attached := slices.Clone(st.mentions), slices.Clone(conversation.attachments)
	references := slices.Clone(conversation.references)
	dismissed, dismissedCursor := st.dismissed, st.dismissedCursor
	kernel := a.agentKernel
	st.cancel = a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		var result agents.ComposerSuggestResult
		var err error
		if focused {
			result, err = kernel.ComposerSuggest(ctx, request)
		} else {
			result.Analysis, err = kernel.ComposerAnalyze(ctx, draft, cursor)
		}
		if err != nil && ctx.Err() == nil {
			// Keep a failed read visible only when Core still identifies an
			// active token; never infer a trigger locally from the draft.
			if analysis, analysisErr := kernel.ComposerAnalyze(ctx, draft, cursor); analysisErr == nil {
				result.Analysis = analysis
			} else {
				err = errors.Join(err, analysisErr)
			}
		}
		if err == nil && dismissed {
			var previous agents.ComposerAnalysis
			previous, err = kernel.ComposerAnalyze(ctx, draft, dismissedCursor)
			if err == nil {
				// Core identifies the same token even when the caret moves
				// inside it; Escape lasts until editing or leaving that token.
				dismissed = previous.Active && result.Analysis.Active && previous.ReplaceStart == result.Analysis.ReplaceStart && previous.ReplaceEnd == result.Analysis.ReplaceEnd
			}
		}
		links, paths, updated := mentions, slices.Clone(attached), draft
		if err == nil && len(mentions) > 0 {
			links, paths, updated, err = reconcileAgentFileMentions(ctx, kernel, draft, paths, mentions)
		}
		if err == nil && len(references) > 0 {
			references, err = kernel.ComposerReconcile(ctx, updated, references)
		}
		var spans [][2]int
		spanPaths := map[int]string{}
		if err == nil {
			for _, link := range links {
				var found [][2]int
				found, err = agentMentionRanges(ctx, kernel, updated, link.label)
				if err != nil {
					break
				}
				spans = append(spans, found...)
				for _, span := range found {
					spanPaths[span[0]] = link.path
				}
			}
		}
		return func(a *App) {
			if gen != st.gen || conversation.prompt != draft || !slices.Equal(conversation.attachments, attached) {
				return
			}
			st.loading, st.cancel = false, nil
			st.dismissed = dismissed
			if err != nil {
				// log-exempt: 用户取消：后续输入、切换项目或关闭会话使本次候选查询失效。
				if errors.Is(err, context.Canceled) {
					return
				}
				a.backgroundFailed("agents_composer", err)
				st.err = i18n.Shared(a.language(), "desktop.agents.composer.unavailable")
				st.analysis = result.Analysis
				st.open = result.Analysis.Active && st.focused && !st.dismissed
				return
			}
			conversation.prompt, conversation.attachments, conversation.references, st.mentions = updated, paths, references, links
			st.spansText, st.spans, st.spanPaths = updated, spans, spanPaths
			st.analysis, st.items = result.Analysis, result.Items
			st.open = result.Analysis.Active && st.focused && !st.dismissed && updated == draft
			st.active = 0
			if st.open && result.Analysis.TriggerKind != nil && *result.Analysis.TriggerKind == "file" {
				st.files.query = result.Analysis.Query
				a.triggerAgentFileSearch(p, &st.files)
			}
			st.list.ScrollTo(0, ui.ListStart)
		}
	})
}

// Resolve the presence of known labels through Core's complete-token analysis.
// Go finds only literal occurrences; it never decides trigger boundaries.
func agentMentionRanges(ctx context.Context, kernel *agents.Client, draft, label string) ([][2]int, error) {
	var spans [][2]int
	token := "@" + label
	for offset := 0; offset < len(draft); {
		at := strings.Index(draft[offset:], token)
		if at < 0 {
			break
		}
		at += offset
		end := at + len(token)
		analysis, err := kernel.ComposerAnalyze(ctx, draft, end)
		if err != nil {
			return nil, err
		}
		if analysis.Active && analysis.TriggerKind != nil && *analysis.TriggerKind == "file" && analysis.ReplaceStart == at && analysis.ReplaceEnd == end {
			spans = append(spans, [2]int{at, end})
		}
		offset = end
	}
	return spans, nil
}

func reconcileAgentFileMentions(ctx context.Context, kernel *agents.Client, draft string, attached []string, mentions []agentFileMention) ([]agentFileMention, []string, string, error) {
	var links []agentFileMention
	for _, mention := range mentions {
		spans, err := agentMentionRanges(ctx, kernel, draft, mention.label)
		if err != nil {
			return nil, nil, "", err
		}
		if !slices.Contains(attached, mention.path) {
			for i := len(spans) - 1; i >= 0; i-- {
				draft = draft[:spans[i][0]] + draft[spans[i][1]:]
			}
		} else if len(spans) > 0 {
			links = append(links, mention)
		}
	}
	// A file can be mentioned at several selected ranges. Deleting one range
	// detaches the path only after the last linked token has gone.
	for _, mention := range mentions {
		if !slices.ContainsFunc(links, func(link agentFileMention) bool { return link.path == mention.path }) {
			attached = slices.DeleteFunc(attached, func(path string) bool { return path == mention.path })
		}
	}
	return links, attached, draft, nil
}

func (a *App) acceptAgentComposer(p *project, conversation *agentConversation) {
	st := &conversation.composer
	if !st.open || st.loading || st.active < 0 || st.active >= len(st.rows) || st.editor == nil {
		return
	}
	if st.editor.String() != st.text || st.editor.ByteOffset(st.editor.Caret()) != st.cursor {
		return
	}
	row := st.rows[st.active]
	if row.heading != "" {
		return
	}
	insertion := ""
	if row.item != nil {
		if len(conversation.references) >= 64 {
			a.operationRejected("agents_composer", "too_many_references")
			a.notify(i18n.Shared(a.language(), "desktop.agents.composer.referencesFull"))
			return
		}
		insertion = row.item.InsertText
		conversation.references = append(conversation.references, agents.ComposerReference{Kind: row.item.Kind, ID: row.item.ID, Name: row.item.Name})
	} else if row.path != "" {
		a.addAgentAttachments(conversation, []string{row.path}, true)
		if !slices.Contains(conversation.attachments, row.path) {
			return
		}
		// The attachment retains its absolute path; labels escape filename
		// whitespace because Core treats whitespace as a token boundary.
		label := agentMentionLabel(p, row.path, st.mentions)
		insertion = "@" + label + " "
		if !slices.ContainsFunc(st.mentions, func(link agentFileMention) bool { return link.path == row.path }) {
			st.mentions = append(st.mentions, agentFileMention{row.path, label})
		}
	}
	start, end := st.analysis.ReplaceStart, st.analysis.ReplaceEnd
	st.editor.SetSelection(text.Range{Start: st.editor.RuneIndex(start), End: st.editor.RuneIndex(end)})
	st.editor.Insert(insertion)
	conversation.prompt = st.editor.String()
	a.performed("agents.composer.pick", surfaceButton)
	a.dismissAgentComposer(conversation)
	a.invalidator.Invalidate()
}

func (a *App) agentComposerPopover(c ui.C, p *project, conversation *agentConversation, shell, field ui.Box, wide bool) {
	st := &conversation.composer
	if st.shellDraw == nil {
		// Box.Rect is zero before f.End() lays out the frame; record the shell's laid-out width on Draw.
		st.shellDraw = func(d *ui.DrawContext) {
			if d.Rect.Width > 0 && d.Rect.Width != st.shellWidth {
				st.shellWidth = d.Rect.Width
				if st.open {
					a.invalidator.Invalidate()
				}
			}
		}
	}
	shell.Draw(st.shellDraw)
	a.updateAgentComposer(p, conversation, field)
	if !st.open || st.analysis.TriggerKind == nil {
		return
	}
	lang, tones := a.language(), a.agentTones()
	kind := *st.analysis.TriggerKind
	title := i18n.Shared(lang, "desktop.agents.composer.commands")
	st.rows = st.rows[:0]
	section := func(heading string) { st.rows = append(st.rows, agentComposerRow{heading: heading}) }
	if kind == "file" {
		title = i18n.Shared(lang, "desktop.agents.composer.files")
		open := agentContextOpenFiles(p, st.analysis.Query)
		if len(open) > 0 {
			section(i18n.Shared(lang, "desktop.agents.context.openFiles"))
			for _, path := range open {
				st.rows = append(st.rows, agentComposerRow{path: path})
			}
		}
		var workspace []string
		for _, path := range st.files.results {
			if !slices.Contains(open, path) {
				workspace = append(workspace, path)
			}
		}
		if len(workspace) > 0 {
			section(i18n.Shared(lang, "desktop.agents.context.workspaceFiles"))
			for _, path := range workspace {
				st.rows = append(st.rows, agentComposerRow{path: path})
			}
		}
	} else if kind == "resource" {
		title = i18n.Shared(lang, "desktop.agents.composer.resources")
		for _, group := range []string{"skill", "mcp"} {
			first := true
			for i := range st.items {
				if st.items[i].Kind != group {
					continue
				}
				if first {
					heading := i18n.Shared(lang, "desktop.agents.composer.skills")
					if group == "mcp" {
						heading = i18n.Shared(lang, "desktop.agents.composer.mcp")
					}
					section(heading)
					first = false
				}
				st.rows = append(st.rows, agentComposerRow{item: &st.items[i]})
			}
		}
	} else {
		for i := range st.items {
			st.rows = append(st.rows, agentComposerRow{item: &st.items[i]})
		}
	}
	if len(st.rows) > 0 {
		st.active = min(st.active, len(st.rows)-1)
		if st.rows[st.active].heading != "" {
			st.active++
		}
	}
	width := st.shellWidth
	if width <= 0 {
		width = 300
	}
	if wide {
		width = min(width, 460)
	}
	spec := ui.PopoverSpec{Side: components.PopoverTop, Align: ui.Start, Offset: 6, Width: width, Radius: 8, Padding: 1, Instant: true, KeepOpenOnAnchor: true}
	// Popover owns the single border and shadow. Scope its palette to the
	// composer tones instead of nesting a second outlined popup surface.
	palette := c.Theme()
	fill, border := palette.Popover, palette.Border
	palette.Popover, palette.Border = a.colors.Editor, tones.lineStrong
	defer func() { palette.Popover, palette.Border = fill, border }()
	ui.Popover(c, shell, &st.open, spec, func() {
		ui.Column(c).FillWidth().Background(a.colors.Editor).Radius(7).Clip().Children(func() {
			ui.Row(c).FillWidth().Height(26).PadX(8).Gap(8).Items(ui.Center).Background(tones.surface1).Children(func() {
				ui.Text(c, title).FontSize(agentMetaFontSize).Weight(gfx.WeightMedium).Color(a.colors.Text).Ellipsis().Shrink(1).MinWidth(0)
				ui.Spacer(c)
				ui.Text(c, i18n.Shared(lang, "desktop.agents.composer.keys")).FontSize(agentMetaFontSize).Color(tones.muted).Shrink(0)
			})
			ui.Divider(c).Background(tones.line)
			if len(st.rows) > 0 {
				st.list.Header = func(i int) bool { return st.rows[i].heading != "" }
				// Viva List provides viewport-only row creation and visible scrollbars.
				height := float32(8)
				for i := range st.rows {
					// Before layout Viva returns an estimate; later paints use
					// measured row heights so compact lists have no blank tail.
					height += st.list.RowHeightAt(i) + 2
				}
				ui.List(c.Part("candidates"), &st.list, len(st.rows), func(row ui.ListRow) {
					value := st.rows[row.Index]
					if value.heading != "" {
						row.Element.Height(22).PadSides(4, 8, 2, 8).Background(a.colors.Editor).Children(func() {
							ui.Text(row.C, value.heading).FontSize(agentMetaFontSize).Weight(gfx.WeightMedium).Color(a.colors.Subtle)
						})
						return
					}
					a.agentComposerCandidate(row.C, p, conversation, row.Element, row.Index, value)
				}).Scrollbars().FillWidth().Pad(4).Gap(2).Height(min(height, 248)).MaxHeight(248)
			} else {
				ui.Row(c).FillWidth().Pad(8).Gap(6).Items(ui.Center).Children(func() {
					status := i18n.Shared(lang, "desktop.agents.composer.noMatches")
					if st.loading || st.files.loading {
						ui.Spinner(c).Size(10, 10)
						status = i18n.Shared(lang, "desktop.agents.context.searching")
					}
					if st.files.err != "" {
						status = st.files.err
					}
					if st.err != "" {
						status = st.err
					}
					ui.Text(c, status).FontSize(agentMetaFontSize).Color(a.colors.Subtle)
				})
			}
		})
	})
	if !st.open {
		a.dismissAgentComposer(conversation)
	}
}

func (a *App) agentComposerCandidate(c ui.C, p *project, conversation *agentConversation, row ui.Box, index int, value agentComposerRow) {
	st, tones := &conversation.composer, a.agentTones()
	name, detail, description, source, chip := "", "", "", "", "/"
	var spans [][2]int
	if value.item != nil {
		item := value.item
		name, detail, description, source, spans = item.Name, item.ArgumentHint, item.Description, item.Source, item.MatchSpans
		if item.Kind != "command" {
			chip = "$"
		}
	} else {
		name = filepath.Base(value.path)
		detail = filepath.ToSlash(filepath.Dir(agentShownPath(p, value.path)))
		if detail == "." {
			detail = ""
		}
	}
	row = row.MinHeight(32).PadSides(5, 8, 5, 8).Gap(8).Radius(6).Items(ui.Center).Hover(ui.Look{}.Background(tones.hover))
	nameColor := a.colors.Text
	if st.active == index {
		row = row.Background(tones.accentSoft)
		nameColor = tones.accentText
	}
	row.HitWith(row.N().ID, name, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand, SkipFocus: true})
	row.Children(func() {
		ui.Row(c).Size(20, 20).Shrink(0).Radius(4).Background(tones.surface2).Items(ui.Center).Justify(ui.Center).Children(func() {
			if value.path != "" {
				if tag, fill, ink, ok := a.agentFileBadge(name); ok {
					ui.Text(c, tag).FontSize(9).Color(ink).Background(fill)
				} else {
					ui.Icon(c, icons.FileCode).Size(14, 14).Color(a.colors.Subtle)
				}
			} else if value.item.Kind == "mcp" {
				ui.Icon(c, icons.Wrench).Size(13, 13).Color(a.colors.Subtle)
			} else {
				ui.Text(c, chip).Mono().FontSize(agentCommandFontSize).Color(tones.accentText)
			}
		})
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
				ui.Row(c).Shrink(1).MinWidth(0).Children(func() {
					at := 0
					for _, span := range spans {
						if span[0] > at {
							ui.Text(c, name[at:span[0]]).FontSize(agentCommandFontSize).Weight(gfx.WeightMedium).Color(nameColor)
						}
						ui.Text(c, name[span[0]:span[1]]).FontSize(agentCommandFontSize).Weight(gfx.WeightSemibold).Color(tones.accentText)
						at = span[1]
					}
					if at < len(name) {
						ui.Text(c, name[at:]).FontSize(agentCommandFontSize).Weight(gfx.WeightMedium).Color(nameColor).Ellipsis()
					}
				})
				if detail != "" {
					ui.Text(c, detail).FontSize(agentMetaFontSize).Color(tones.muted).Ellipsis().Shrink(1).MinWidth(0)
				}
			})
			if description != "" {
				ui.Text(c, description).FontSize(11).Color(a.colors.Subtle).Ellipsis().FillWidth()
			}
		})
		if source != "" {
			ui.Text(c, source).FontSize(10).Color(a.colors.Subtle).Background(tones.surface2).Radius(4).PadX(5).PadY(2).Shrink(0)
		}
		if value.path != "" && slices.Contains(conversation.attachments, value.path) {
			ui.Icon(c, icons.Check).Size(12, 12).Color(tones.accentText).Shrink(0)
		}
	})
	if canvas := c.Canvas(); canvas != nil {
		if event, ok := canvas.PointerOn(row.N().ID); ok && event.Kind == gfx.PointerMove && st.active != index {
			c.After(func() { st.active = index })
		}
	}
	if row.Clicked() {
		c.After(func() { st.active = index; a.acceptAgentComposer(p, conversation) })
	}
}
