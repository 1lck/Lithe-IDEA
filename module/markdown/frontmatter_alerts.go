package main

import (
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
)

const utf8BOM = "\uFEFF"

type frontMatterEntry struct {
	Key   string
	Value string
}

type frontMatterBlock struct {
	Start   int
	End     int
	Raw     string
	Entries []frontMatterEntry
}

type alertBlock struct {
	Kind        string
	Start       int
	End         int
	MarkerStart int
	MarkerEnd   int
}

type alertGroup struct {
	kind       string
	firstBlock int
	lastBlock  int
}

type lineSlice struct {
	start      int
	contentEnd int
	next       int
	text       string
}

func splitSourceLines(source string, from int) []lineSlice {
	var lines []lineSlice
	i := from
	for i < len(source) {
		start := i
		for i < len(source) && source[i] != '\n' {
			i++
		}
		next := i
		if next < len(source) {
			next++
		}
		contentEnd := i
		if contentEnd > start && source[contentEnd-1] == '\r' {
			contentEnd--
		}
		lines = append(lines, lineSlice{
			start:      start,
			contentEnd: contentEnd,
			next:       next,
			text:       source[start:contentEnd],
		})
		i = next
	}
	return lines
}

func isYAMLOpen(line string) bool {
	return strings.HasPrefix(line, "---") && strings.Trim(line[3:], " \t") == ""
}

func isYAMLClose(line string) bool {
	return (strings.HasPrefix(line, "---") || strings.HasPrefix(line, "...")) && strings.Trim(line[3:], " \t") == ""
}

func unquoteYAML(s string) string {
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		return s[1 : len(s)-1]
	}
	return s
}

// parseLeadingFrontMatter detects closed leading YAML Front Matter at byte 0 (allowing UTF-8 BOM
// and LF/CRLF). Unclosed leading "---" and thematic breaks inside the body return nil.
func parseLeadingFrontMatter(source string) *frontMatterBlock {
	from := 0
	if strings.HasPrefix(source, utf8BOM) {
		from = len(utf8BOM)
	}
	lines := splitSourceLines(source, from)
	if len(lines) == 0 || !isYAMLOpen(lines[0].text) {
		return nil
	}
	for idx := 1; idx < len(lines); idx++ {
		if !isYAMLClose(lines[idx].text) {
			continue
		}
		body := lines[1:idx]
		rawParts := make([]string, len(body))
		for i, l := range body {
			rawParts[i] = l.text
		}
		return &frontMatterBlock{
			Start:   0,
			End:     lines[idx].next,
			Raw:     strings.Join(rawParts, "\n"),
			Entries: parseFrontMatterEntries(body),
		}
	}
	return nil
}

func parseFrontMatterEntries(lines []lineSlice) []frontMatterEntry {
	var entries []frontMatterEntry
	for i := 0; i < len(lines); {
		raw := lines[i].text
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(raw, " ") || strings.HasPrefix(raw, "\t") {
			i++
			continue
		}
		k, v, ok := strings.Cut(raw, ":")
		k = strings.TrimSpace(k)
		if !ok || k == "" {
			i++
			continue
		}
		val := unquoteYAML(strings.TrimSpace(v))
		var extras []string
		j := i + 1
		for j < len(lines) {
			nr := lines[j].text
			nt := strings.TrimSpace(nr)
			if nt == "" {
				j++
				continue
			}
			if !strings.HasPrefix(nr, " ") && !strings.HasPrefix(nr, "\t") {
				break
			}
			if !strings.HasPrefix(nt, "#") {
				item := strings.TrimSpace(strings.TrimPrefix(nt, "- "))
				if item != "" {
					extras = append(extras, unquoteYAML(item))
				}
			}
			j++
		}
		if len(extras) > 0 {
			joined := strings.Join(extras, ", ")
			if val == "" || val == "|" || val == ">" || val == "|-" || val == ">-" || val == "|+" || val == ">+" {
				val = joined
			} else {
				val += " " + joined
			}
		}
		entries = append(entries, frontMatterEntry{Key: k, Value: val})
		i = j
	}
	return entries
}

func stripQuotePrefix(line string) (string, bool) {
	i := 0
	for i < len(line) && i < 3 && line[i] == ' ' {
		i++
	}
	if i >= len(line) || line[i] != '>' {
		return "", false
	}
	i++
	if i < len(line) && line[i] == ' ' {
		i++
	}
	return line[i:], true
}

func parseAlertTag(line string) (string, bool) {
	rest, ok := stripQuotePrefix(line)
	if !ok {
		return "", false
	}
	t := strings.Trim(rest, " \t")
	if !strings.HasPrefix(t, "[!") || !strings.HasSuffix(t, "]") {
		return "", false
	}
	tag := strings.ToLower(t[2 : len(t)-1])
	switch tag {
	case "note", "tip", "important", "warning", "caution":
		return tag, true
	}
	return "", false
}

func isLazyContinuationBreaker(line string) bool {
	trimmed := strings.TrimLeft(line, " ")
	indent := len(line) - len(trimmed)
	if trimmed == "" || indent >= 4 || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ">") {
		return true
	}
	if _, _, _, _, ok := parseFenceLine(line); ok {
		return true
	}
	if (strings.HasPrefix(trimmed, "---") || strings.HasPrefix(trimmed, "***") || strings.HasPrefix(trimmed, "___")) &&
		strings.Trim(trimmed, "-*_ \t") == "" {
		return true
	}
	return strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* ") || strings.HasPrefix(trimmed, "+ ")
}

// scanGitHubAlerts finds the five GitHub Alert blockquotes outside fenced code blocks.
func scanGitHubAlerts(source string) []alertBlock {
	lines := splitSourceLines(source, 0)
	var alerts []alertBlock
	var active *fenceSpec

	for i := 0; i < len(lines); {
		line := lines[i]
		marker, length, rest, quoted, isFence := parseFenceLine(line.text)
		if active != nil {
			if active.quoted && !quoted {
				active = nil
			} else if isFence && marker == active.marker && length >= active.length && strings.Trim(rest, " \t") == "" {
				active = nil
				i++
				continue
			} else {
				i++
				continue
			}
		}
		if isFence && (marker != '`' || strings.IndexByte(rest, '`') < 0) {
			active = &fenceSpec{marker: marker, length: length, quoted: quoted}
			i++
			continue
		}
		prevQuoted := false
		if i > 0 {
			_, prevQuoted = stripQuotePrefix(lines[i-1].text)
		}
		if !prevQuoted {
			if kind, ok := parseAlertTag(line.text); ok {
				start := line.start
				end := line.contentEnd
				var alertFence *fenceSpec
				j := i + 1
				for j < len(lines) {
					nl := lines[j]
					if _, q := stripQuotePrefix(nl.text); q {
						m, l, r, qf, okf := parseFenceLine(nl.text)
						if alertFence != nil {
							if okf && m == alertFence.marker && l >= alertFence.length && strings.Trim(r, " \t") == "" {
								alertFence = nil
							}
						} else if okf && (m != '`' || strings.IndexByte(r, '`') < 0) {
							alertFence = &fenceSpec{marker: m, length: l, quoted: qf}
						}
						end = nl.contentEnd
						j++
					} else if alertFence == nil && strings.TrimSpace(nl.text) != "" && !isLazyContinuationBreaker(nl.text) {
						end = nl.contentEnd
						j++
					} else {
						break
					}
				}
				alerts = append(alerts, alertBlock{
					Kind:        kind,
					Start:       start,
					End:         end,
					MarkerStart: line.start,
					MarkerEnd:   line.next,
				})
				i = j
				continue
			}
		}
		i++
	}
	return alerts
}

func alertDisplayLabel(lang i18n.Language, kind string) string {
	switch kind {
	case "note":
		return tr(lang, "alert.note")
	case "tip":
		return tr(lang, "alert.tip")
	case "important":
		return tr(lang, "alert.important")
	case "warning":
		return tr(lang, "alert.warning")
	case "caution":
		return tr(lang, "alert.caution")
	default:
		return strings.ToUpper(kind)
	}
}

func alertIcon(kind string) gfx.Icon {
	switch kind {
	case "tip":
		return icons.Sparkles
	case "important":
		return icons.MessageSquare
	case "warning":
		return icons.CircleAlert
	case "caution":
		return icons.CircleX
	default:
		return icons.Info
	}
}

func alertPalette(kind string, dark bool) (accent, fill gfx.Color) {
	if dark {
		switch kind {
		case "tip":
			return gfx.RGB(0x63, 0xc4, 0x9f), gfx.RGBA(0x63, 0xc4, 0x9f, 0.11)
		case "important":
			return gfx.RGB(0xa9, 0x87, 0xeb), gfx.RGBA(0xa9, 0x87, 0xeb, 0.12)
		case "warning":
			return gfx.RGB(0xdd, 0xb0, 0x5d), gfx.RGBA(0xdd, 0xb0, 0x5d, 0.12)
		case "caution":
			return gfx.RGB(0xe2, 0x78, 0x78), gfx.RGBA(0xe2, 0x78, 0x78, 0.12)
		default:
			return gfx.RGB(0x73, 0xa5, 0xef), gfx.RGBA(0x73, 0xa5, 0xef, 0.11)
		}
	}
	switch kind {
	case "tip":
		return gfx.RGB(0x2e, 0x9b, 0x75), gfx.RGBA(0x2e, 0x9b, 0x75, 0.08)
	case "important":
		return gfx.RGB(0x8a, 0x63, 0xd2), gfx.RGBA(0x8a, 0x63, 0xd2, 0.08)
	case "warning":
		return gfx.RGB(0xc8, 0x87, 0x23), gfx.RGBA(0xc8, 0x87, 0x23, 0.09)
	case "caution":
		return gfx.RGB(0xd4, 0x55, 0x55), gfx.RGBA(0xd4, 0x55, 0x55, 0.09)
	default:
		return gfx.RGB(0x4d, 0x83, 0xd1), gfx.RGBA(0x4d, 0x83, 0xd1, 0.08)
	}
}

func (w *previewWindow) applyFrontMatterAndAlerts() {
	w.frontMatter = parseLeadingFrontMatter(w.rawSource)
	w.fmOffset = 0
	w.fmLines = 0
	if w.frontMatter != nil && w.frontMatter.End > 0 && w.frontMatter.End <= len(w.rawSource) {
		w.fmOffset = w.frontMatter.End
		w.fmLines = strings.Count(w.rawSource[:w.frontMatter.End], "\n")
		w.source = w.rawSource[w.frontMatter.End:]
	} else {
		w.source = w.rawSource
	}
	if !w.fmUserToggled {
		w.fmExpanded = w.m.settings.get().FrontMatterExpanded
	}
}

func (w *previewWindow) applyAlertBlocks() {
	w.alerts = scanGitHubAlerts(w.source)
	w.alertGroups = w.alertGroups[:0]
	if len(w.alerts) == 0 || len(w.doc.Blocks) == 0 {
		return
	}
	for _, al := range w.alerts {
		first, last := -1, -1
		for i := range w.doc.Blocks {
			b := &w.doc.Blocks[i]
			if b.Quote <= 0 || b.End <= al.Start {
				continue
			}
			if b.Start >= al.End {
				break
			}
			if first < 0 {
				first = i
			}
			last = i
		}
		if first < 0 {
			continue
		}
		spans := w.doc.Spans(&w.doc.Blocks[first])
		if len(spans) > 0 {
			marker := "[!" + strings.ToUpper(al.Kind) + "]"
			if strings.EqualFold(strings.TrimSpace(spans[0].Text), marker) {
				spans[0].Text = "\u200b\u2003\u2003" + alertDisplayLabel(w.lang, al.Kind)
				spans[0].Style |= markdown.Bold
			}
		}
		w.alertGroups = append(w.alertGroups, alertGroup{kind: al.Kind, firstBlock: first, lastBlock: last})
	}
}

func (w *previewWindow) declareFrontMatterCard(look windowLook, maxWidth float32) {
	fm := w.frontMatter
	if fm == nil {
		return
	}
	expanded := w.fmExpanded
	chevron := icons.ChevronRight
	toggleLabel := tr(w.lang, "fm.expand")
	if expanded {
		chevron = icons.ChevronDown
		toggleLabel = tr(w.lang, "fm.collapse")
	}
	countText := trFormat(w.lang, "fm.count", map[string]string{"count": strconv.Itoa(len(fm.Entries))})
	ui.Part("front-matter")
	outer := ui.Row().FillWidth().Shrink(0).PadSides(previewPadding, previewPadding, 0, previewPadding)
	if maxWidth > 0 {
		outer = outer.Justify(ui.Center)
	}
	outer.Children(func() {
		card := ui.Column().FillWidth().Radius(6).Background(look.Colors.Panel).Border(1, look.Colors.Line).Clip()
		if maxWidth > 0 {
			card = card.MaxWidth(maxWidth)
		}
		card.Children(func() {
			header := ui.ButtonBase(toggleLabel).FillWidth().Height(30).PadX(8).
				Hover(ui.Look{}.Background(look.Colors.Hover)).
				Pressed(ui.Look{}.Background(look.Colors.Active)).
				Focus(ui.Look{}.Ring(2, look.Colors.Accent)).Tooltip(toggleLabel)
			header.Children(func() {
				ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
					ui.Icon(chevron).Size(14, 14).Color(look.Colors.Subtle)
					ui.Icon(icons.Tag).Size(13, 13).Color(look.Colors.Subtle)
					ui.Text(tr(w.lang, "fm.title")).FontSize(12.5).Weight(gfx.WeightMedium).Color(look.Colors.Text)
					ui.Text(countText).FontSize(12).Color(look.Colors.Subtle)
				})
			})
			if header.Clicked() {
				w.fmExpanded = !expanded
				w.fmUserToggled = true
				w.wakes.Invalidate()
			}
			if expanded {
				ui.Row().FillWidth().Height(1).Background(look.Colors.Line)
				ui.Column().FillWidth().PadSides(6, 10, 8, 10).Gap(4).Children(func() {
					if len(fm.Entries) == 0 {
						raw := strings.TrimSpace(fm.Raw)
						if raw == "" {
							raw = tr(w.lang, "fm.empty")
						}
						ui.Text(raw).FontSize(12).Color(look.Colors.Subtle)
						return
					}
					for i, entry := range fm.Entries {
						ui.Key("fm-row-" + strconv.Itoa(i))
						ui.Row().FillWidth().Gap(8).Items(ui.Start).Children(func() {
							ui.Text(entry.Key).FontSize(12).Weight(gfx.WeightMedium).Color(look.Colors.Subtle).Width(132).Shrink(0).Ellipsis()
							ui.Text(entry.Value).FontSize(12).Color(look.Colors.Text).Grow(1).Shrink(1)
						})
					}
				})
			}
		})
	})
}

func (w *previewWindow) paintAlertFrames(dc *ui.DrawContext, look windowLook, contentX, contentWidth, originY float32) {
	if len(w.alertGroups) == 0 {
		return
	}
	anchors := w.view.Anchors()
	if len(anchors) == 0 {
		return
	}
	dc.Canvas.Clip(dc.Rect)
	defer dc.Canvas.Unclip()
	for _, g := range w.alertGroups {
		if g.firstBlock >= len(anchors) {
			continue
		}
		last := min(g.lastBlock, len(anchors)-1)
		top := originY + anchors[g.firstBlock].Top - 4
		bottom := originY + anchors[last].Bottom + 4
		if bottom <= dc.Rect.Y || top >= dc.Rect.Y+dc.Rect.Height {
			continue
		}
		accent, fill := alertPalette(g.kind, look.Colors.Dark)
		box := gfx.Rect{X: contentX, Y: top, Width: contentWidth, Height: max(bottom-top, 20)}
		dc.Canvas.Rounded(box, 6, fill)
		dc.Canvas.Rounded(gfx.Rect{X: contentX, Y: top, Width: 3.5, Height: box.Height}, 1.75, accent)
	}
}

func (w *previewWindow) paintAlertIcons(dc *ui.DrawContext, look windowLook, contentX, originY float32) {
	if len(w.alertGroups) == 0 {
		return
	}
	anchors := w.view.Anchors()
	if len(anchors) == 0 {
		return
	}
	dc.Canvas.Clip(dc.Rect)
	defer dc.Canvas.Unclip()
	for _, g := range w.alertGroups {
		if g.firstBlock >= len(anchors) {
			continue
		}
		y := originY + anchors[g.firstBlock].Top + 2
		if y+16 <= dc.Rect.Y || y >= dc.Rect.Y+dc.Rect.Height {
			continue
		}
		accent, _ := alertPalette(g.kind, look.Colors.Dark)
		dc.Canvas.DrawIcon(alertIcon(g.kind), gfx.Rect{X: contentX + 16, Y: y, Width: 14, Height: 14}, accent)
	}
}
