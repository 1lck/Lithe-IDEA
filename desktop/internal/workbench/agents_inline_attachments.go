package workbench

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fileicons"
	"github.com/vivaui/viva/base"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

// Labels are presentation identities of attached paths. Core still determines
// whether their literal occurrences are complete file tokens.
func agentMentionLabel(p *project, path string, mentions []agentFileMention) string {
	escape := strings.NewReplacer("%", "%25", " ", "%20", "\t", "%09", "\n", "%0A", "\r", "%0D")
	label := escape.Replace(filepath.Base(path))
	for _, mention := range mentions {
		if mention.path == path {
			return mention.label
		}
		if mention.label == label {
			label = escape.Replace(filepath.ToSlash(agentShownPath(p, path)))
		}
	}
	return label
}

// The read-only prompt uses the shared rich-text view with literal text spans,
// so a typed Markdown link is never mistaken for an attachment. Core validates
// the token ranges in the background before any file becomes clickable.
func (a *App) agentUserText(c ui.C, p *project, conversation *agentConversation, entry agents.Entry) {
	md := a.agentTextOf(conversation, entry.Serial)
	paths := make([]string, 0, len(entry.Attachments))
	size := a.theme.Metrics.FontSizeM
	if conversation.tab != 0 {
		size += 0.5
	}
	key := entry.Text + "\x00" + strconv.FormatFloat(float64(size), 'f', -1, 32)
	for _, path := range entry.Attachments {
		preview, want := a.agentsView.thumbs.preview(path)
		if want {
			a.loadThumb(path)
		}
		key += "\x00" + path + "\x00" + strconv.Itoa(int(preview.kind))
		if preview.kind != agentThumbImage && preview.kind != agentThumbLoading {
			paths = append(paths, path)
		}
	}
	if entry.Text == "" && len(paths) == 0 {
		return
	}
	if md.userKey != key {
		md.userKey = key
		md.cancelUserLinks()
		gen := md.userGen
		// Show literal text while the bounded Core request is in flight.
		md.doc.Reset()
		appendAgentUserParagraph(&md.doc, []markdown.Span{{Text: entry.Text}})
		md.revision++
		md.userPaths = paths
		md.userWidth = 0
		for _, line := range strings.Split(entry.Text, "\n") {
			md.userWidth = max(md.userWidth, c.Canvas().TextWidth(line, size)+2)
		}
		for _, path := range paths {
			md.userWidth = max(md.userWidth, c.Canvas().TextWidth("@"+filepath.Base(path), size)+2)
		}
		kernel := a.agentKernel
		md.userCancel = a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
			spans, err := agentUserAttachmentSpans(ctx, kernel, p, entry.Text, paths)
			return func(a *App) {
				if gen != md.userGen {
					return
				}
				md.userCancel = nil
				if err != nil {
					if ctx.Err() != nil {
						// log-exempt: 用户取消：关闭会话或切换项目使本次链接呈现失效。
						return
					}
					a.backgroundFailedIn(ctx, "agents_composer", err)
					return
				}
				md.doc.Reset()
				appendAgentUserParagraph(&md.doc, spans)
				md.revision++
			}
		})
	}
	a.agentMarkdownBlock(c, md, false)
}

func appendAgentUserParagraph(doc *markdown.Document, spans []markdown.Span) {
	var lines []markdown.Span
	for _, span := range spans {
		for i, line := range strings.Split(span.Text, "\n") {
			if i > 0 {
				lines = append(lines, markdown.Span{Text: markdown.Newline})
			}
			if line != "" {
				part := span
				part.Text = line
				lines = append(lines, part)
			}
		}
	}
	doc.AppendParagraph(0, 0, lines)
}

func agentUserAttachmentSpans(ctx context.Context, kernel *agents.Client, p *project, value string, paths []string) ([]markdown.Span, error) {
	type link struct {
		start, end int
		path       string
	}
	var links []link
	var missing []markdown.Span
	var mentions []agentFileMention
	for _, path := range paths {
		label := agentMentionLabel(p, path, mentions)
		mentions = append(mentions, agentFileMention{path, label})
		found, err := agentSentMentionRanges(ctx, kernel, value, label)
		if err != nil {
			return nil, err
		}
		// Older prompts used the project-relative label on attachment chips.
		if len(found) == 0 {
			relative := agentMentionLabel(p, path, []agentFileMention{{label: label}})
			found, err = agentSentMentionRanges(ctx, kernel, value, relative)
			if err != nil {
				return nil, err
			}
		}
		if len(found) == 0 {
			missing = append(missing, markdown.Span{Text: "@" + label, Link: path})
		}
		for _, span := range found {
			links = append(links, link{span[0], span[1], path})
		}
	}
	slices.SortFunc(links, func(a, b link) int { return a.start - b.start })
	var spans []markdown.Span
	from := 0
	for _, link := range links {
		if link.start < from {
			continue
		}
		spans = append(spans, markdown.Span{Text: value[from:link.start]}, markdown.Span{Text: value[link.start:link.end], Link: link.path})
		from = link.end
	}
	spans = append(spans, markdown.Span{Text: value[from:]})
	for _, link := range missing {
		if value != "" || len(spans) > 1 {
			spans = append(spans, markdown.Span{Text: " "})
		}
		spans = append(spans, link)
	}
	return spans, nil
}

// Selection references use the same path with the editor's #L suffix. Core
// supplies their full byte range; this view only associates that display label
// with a path already authorized by the attachment list.
func agentSentMentionRanges(ctx context.Context, kernel *agents.Client, value, label string) ([][2]int, error) {
	found, err := agentMentionRanges(ctx, kernel, value, label)
	if err != nil {
		return nil, err
	}
	token := "@" + label + "#L"
	for offset := 0; offset < len(value); {
		at := strings.Index(value[offset:], token)
		if at < 0 {
			break
		}
		at += offset
		analysis, err := kernel.ComposerAnalyze(ctx, value, at+len(token))
		if err != nil {
			return nil, err
		}
		if analysis.Active && analysis.TriggerKind != nil && *analysis.TriggerKind == "file" && analysis.ReplaceStart == at {
			found = append(found, [2]int{at, analysis.ReplaceEnd})
		}
		offset = at + len(token)
	}
	return found, nil
}

func (a *App) openAgentAttachment(paths []string, path string) {
	p := a.project
	if p == nil || p.remote != nil || !slices.Contains(paths, path) {
		return
	}
	a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		info, err := os.Stat(path)
		if err != nil {
			return func(a *App) { a.backgroundFailedIn(ctx, "agents_composer", err) }
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		return func(a *App) {
			a.performed("agents.openFile", surfaceButton)
			a.openFileAt(p, path, 0)
		}
	})
}

func (a *App) inlineAgentAttachment(conversation *agentConversation, path string) bool {
	if conversation == nil || !slices.Contains(conversation.attachments, path) ||
		slices.ContainsFunc(conversation.composer.mentions, func(mention agentFileMention) bool { return mention.path == path }) {
		return true
	}
	if editor := conversation.composer.editor; editor != nil && editor.CompositionActive() {
		return false
	}
	label := agentMentionLabel(a.project, path, conversation.composer.mentions)
	conversation.composer.mentions = append(conversation.composer.mentions, agentFileMention{path, label})
	separator := ""
	if conversation.prompt != "" && !strings.HasSuffix(conversation.prompt, " ") && !strings.HasSuffix(conversation.prompt, "\n") {
		separator = " "
	}
	addition := separator + "@" + label + " "
	if editor := conversation.composer.editor; editor != nil && editor.String() == conversation.prompt && !editor.CompositionActive() {
		editor.SetSelection(text.Range{Start: editor.RuneCount(), End: editor.RuneCount()})
		editor.Insert(addition)
		conversation.prompt = editor.String()
	} else {
		conversation.prompt += addition
	}
	return true
}

// Restored and handoff drafts can predate inline mentions. Prepare them before
// declaring the editor, and let the same bounded preview read classify images.
func (a *App) prepareAgentAttachments(conversation *agentConversation) {
	for _, path := range conversation.attachments {
		if slices.ContainsFunc(conversation.composer.mentions, func(mention agentFileMention) bool { return mention.path == path }) {
			continue
		}
		preview, want := a.agentsView.thumbs.preview(path)
		if preview.kind != agentThumbImage {
			if !slices.Contains(conversation.composer.pendingFiles, path) {
				conversation.composer.pendingFiles = append(conversation.composer.pendingFiles, path)
			}
		}
		if want {
			a.loadThumb(path)
		}
	}
	a.flushAgentAttachments(conversation)
}

// Preview reads finish independently. Insert in attachment order, after any
// native composition commits, so a slow image cannot reorder picked files or
// replace marked text. Pending paths keep Send disabled until this completes.
func (a *App) flushAgentAttachments(conversation *agentConversation) {
	for _, path := range conversation.attachments {
		if !slices.Contains(conversation.composer.pendingFiles, path) {
			continue
		}
		preview := a.agentsView.thumbs.byPath[path]
		if preview == nil || preview.kind == agentThumbLoading {
			return
		}
		if preview.kind != agentThumbImage && !a.inlineAgentAttachment(conversation, path) {
			return
		}
		conversation.composer.pendingFiles = slices.DeleteFunc(conversation.composer.pendingFiles, func(each string) bool { return each == path })
	}
}

// Viva exposes caller-owned line painting on its textarea snapshot. Only the
// paint changes: the editor's bytes, layout advances, selection, undo, paste and
// native IME remain the shared field's. The @ glyph's existing width holds the
// file icon, so no overlay or second editor can displace the caret.
func (a *App) agentInlinePrompt(field ui.Box, conversation *agentConversation, ink ...gfx.Color) {
	snapshots := base.WidgetsOf(field.GetF()).GetTextareas()
	snapshot := &snapshots[field.N().Aux]
	st := &conversation.composer
	if snapshot.Value != st.spansText || len(st.spans) == 0 || snapshot.CompositionEnd > snapshot.CompositionStart {
		return
	}
	layout, value := snapshot.Layout, snapshot.Value
	tokens := a.agentTokens()
	foreground := a.colors.Text
	if len(ink) > 0 {
		foreground = ink[0]
	}
	snapshot.PaintLine = func(canvas *gfx.Canvas, line string, bounds gfx.Rect, style gfx.TextStyle) {
		row := int(math.Round(float64((bounds.Y - layout.Content.Y + layout.Scroll) / layout.LineHeight)))
		if row < 0 || row >= len(layout.Rows) || style.Color != foreground {
			canvas.Label(line, bounds, style)
			return
		}
		start := layout.Rows[row].Start
		for _, span := range st.spans {
			from, to := max(span[0]-start, 0), min(span[1]-start, len(line))
			if from >= to || snapshot.SelectionStart < span[1] && snapshot.SelectionEnd > span[0] {
				continue
			}
			x := canvas.TextCaret(line, style.Size, style.Weight, from)
			end := canvas.TextCaret(line, style.Size, style.Weight, to)
			chip := gfx.Rect{X: bounds.X + x, Y: bounds.Y, Width: end - x, Height: bounds.Height}
			canvas.Rounded(chip, 5, tokens.accentSoft)
			canvas.RoundedOutline(chip, 5, 1, tokens.accentBorder)
		}
		canvas.Label(line, bounds, style)
		for _, span := range st.spans {
			from := span[0] - start
			if from < 0 || from >= len(line) || span[0] >= len(value) || snapshot.SelectionStart < span[1] && snapshot.SelectionEnd > span[0] {
				continue
			}
			x := canvas.TextCaret(line, style.Size, style.Weight, from)
			width := canvas.TextCaret(line, style.Size, style.Weight, from+1) - x
			icon := gfx.Rect{X: bounds.X + x, Y: bounds.Y + (bounds.Height-11)/2, Width: width, Height: 11}
			canvas.Fill(gfx.Rect{X: icon.X, Y: bounds.Y + 1, Width: width, Height: bounds.Height - 2}, tokens.accentSoft)
			canvas.DrawIcon(fileicons.ForFile(filepath.Base(st.spanPaths[span[0]]), a.colors.Dark), icon, a.colors.Subtle)
		}
		if layout.CaretShown {
			canvas.Fill(layout.Caret, foreground)
		}
	}
}
