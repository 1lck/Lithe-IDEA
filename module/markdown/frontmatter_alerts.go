package main

import (
	"io"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
	"gopkg.in/yaml.v3"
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

// parseLeadingFrontMatter detects and validates closed leading YAML Front Matter at byte 0
// (allowing UTF-8 BOM and LF/CRLF). Unclosed leading "---", body thematic breaks, invalid YAML,
// and non-mapping YAML (such as comment-only Markdown headings or plain prose between "---")
// return nil so the complete original source is rendered as regular Markdown.
func parseLeadingFrontMatter(source string) *frontMatterBlock {
	from := 0
	if strings.HasPrefix(source, utf8BOM) {
		from = len(utf8BOM)
	}
	first, rest, found := strings.Cut(source[from:], "\n")
	if !found || !isYAMLOpen(strings.TrimSuffix(first, "\r")) {
		return nil
	}
	bodyStart := len(source) - len(rest)
	for rest != "" {
		end := len(source) - len(rest)
		line, tail, _ := strings.Cut(rest, "\n")
		rest = tail
		if !isYAMLClose(strings.TrimSuffix(line, "\r")) {
			continue
		}
		raw := strings.TrimSuffix(strings.ReplaceAll(source[bodyStart:end], "\r\n", "\n"), "\n")
		entries, ok := parseValidatedYAMLFrontMatter(raw)
		if !ok {
			return nil
		}
		return &frontMatterBlock{
			Start:   0,
			End:     len(source) - len(rest),
			Raw:     raw,
			Entries: entries,
		}
	}
	return nil
}

func parseValidatedYAMLFrontMatter(raw string) ([]frontMatterEntry, bool) {
	if strings.TrimSpace(raw) == "" {
		return nil, true
	}
	dec := yaml.NewDecoder(strings.NewReader(raw))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		return nil, false
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, false
	}
	// Reject trailing YAML documents inside the front matter block.
	var extra yaml.Node
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, false
	}
	return extractFrontMatterEntries(doc.Content[0]), true
}

func extractFrontMatterEntries(mapping *yaml.Node) []frontMatterEntry {
	entries := make([]frontMatterEntry, 0, len(mapping.Content)/2)
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		key := strings.TrimSpace(formatYAMLNode(mapping.Content[i], 0))
		if key == "" {
			continue
		}
		val := strings.TrimSpace(formatYAMLNode(mapping.Content[i+1], 0))
		entries = append(entries, frontMatterEntry{Key: key, Value: val})
	}
	return entries
}

func formatYAMLNode(node *yaml.Node, depth int) string {
	if node == nil || depth > 8 {
		return ""
	}
	switch node.Kind {
	case yaml.AliasNode:
		return formatYAMLNode(node.Alias, depth+1)
	case yaml.ScalarNode:
		if node.Tag == "!!null" && node.Value == "" {
			return ""
		}
		return strings.Join(strings.Fields(node.Value), " ")
	case yaml.SequenceNode:
		parts := make([]string, 0, len(node.Content))
		for _, item := range node.Content {
			if s := formatYAMLNode(item, depth+1); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, ", ")
	case yaml.MappingNode:
		parts := make([]string, 0, len(node.Content)/2)
		for i := 0; i+1 < len(node.Content); i += 2 {
			k := formatYAMLNode(node.Content[i], depth+1)
			v := formatYAMLNode(node.Content[i+1], depth+1)
			if k != "" {
				if v != "" {
					parts = append(parts, k+": "+v)
				} else {
					parts = append(parts, k)
				}
			}
		}
		return strings.Join(parts, ", ")
	default:
		return ""
	}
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
	return listPrefix.MatchString(trimmed)
}

func alertTableBoundary(header, separator string) bool {
	separator = strings.TrimSuffix(separator, "\r")
	if !strings.Contains(separator, "|") || strings.Trim(separator, " \t:|-") != "" {
		return false
	}
	var pair markdown.Document
	pair.Parse(header + "\n" + separator)
	return len(pair.Blocks) == 1 && pair.Blocks[0].Kind == markdown.Table
}

// A paragraph can continue a quote without its own marker. Only walk
// backwards for a recognized tag, stopping at the first block boundary.
func continuesQuote(at int, lineAt func(int) string, inFence func(int) bool) bool {
	for i := at - 1; i >= 0; i-- {
		line := strings.TrimSuffix(lineAt(i), "\r")
		if rest, ok := stripQuotePrefix(line); ok {
			return i == at-1 || (!inFence(i) && strings.TrimSpace(rest) != "" && !isLazyContinuationBreaker(rest))
		}
		if strings.TrimSpace(line) == "" || isLazyContinuationBreaker(line) {
			return false
		}
		// A table doesn't need a blank line before the next quote. Ask
		// the same parser about a possible separator, not ordinary pipes.
		if i > 0 && alertTableBoundary(lineAt(i-1), line) {
			return false
		}
	}
	return false
}

// scanGitHubAlerts finds the five GitHub Alert blockquotes outside fenced code blocks.
func scanGitHubAlerts(source string, fences []fenceBlock) []alertBlock {
	lines := splitSourceLines(source, 0)
	var alerts []alertBlock
	var previous fenceBlock
	inFence := func(i int) bool {
		return lines[i].start >= previous.Start && lines[i].start < previous.End
	}
	for i := 0; i < len(lines); {
		line := lines[i]
		for len(fences) > 0 && line.start >= fences[0].End {
			previous, fences = fences[0], fences[1:]
		}
		if len(fences) > 0 && line.start >= fences[0].Start {
			i++
			continue
		}
		if kind, ok := parseAlertTag(line.text); ok && !continuesQuote(i, func(n int) string { return lines[n].text }, inFence) {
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
					if j+1 < len(lines) && alertTableBoundary(nl.text, lines[j+1].text) {
						break
					}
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
		return iconWarning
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
		fill = gfx.RGBA(0x2e, 0x9b, 0x75, 0.08)
	case "important":
		fill = gfx.RGBA(0x8a, 0x63, 0xd2, 0.08)
	case "warning":
		fill = gfx.RGBA(0xc8, 0x87, 0x23, 0.09)
	case "caution":
		fill = gfx.RGBA(0xd4, 0x55, 0x55, 0.09)
	default:
		fill = gfx.RGBA(0x4d, 0x83, 0xd1, 0.08)
	}
	// Keep the pale fill, but give the small title and icon enough contrast on it.
	return fill.WithAlpha(1).Mix(defaultPalette(false).Text, 0.38), fill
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
		w.source = strings.TrimPrefix(w.rawSource, utf8BOM)
		w.fmOffset = len(w.rawSource) - len(w.source)
	}
	if !w.fmUserToggled {
		w.fmExpanded = w.m.settings.get().FrontMatterExpanded
	}
}

func (w *previewWindow) applyAlertBlocks() {
	w.alerts = nil
	w.alertGroups = w.alertGroups[:0]
	if strings.Contains(w.source, "[!") {
		// Only parsed code blocks hide examples. A table cell can start with a fence marker.
		w.alerts = scanGitHubAlerts(w.source, parsedFences(w.source, &w.parsed))
	}
	if len(w.alerts) == 0 || len(w.doc.Blocks) == 0 {
		return
	}
	// Alerts and blocks are in source order; never rescan earlier blocks.
	next := 0
	for _, al := range w.alerts {
		first, last := -1, -1
		for next < len(w.doc.Blocks) && w.doc.Blocks[next].Start < al.End {
			i := next
			next++
			b := &w.doc.Blocks[i]
			if b.Quote <= 0 || b.End <= al.Start {
				continue
			}
			if first < 0 {
				first = i
			}
			last = i
		}
		if first < 0 {
			continue
		}
		w.formatAlertTitle(w.doc.Spans(&w.doc.Blocks[first]), al.Kind)
		w.alertGroups = append(w.alertGroups, alertGroup{kind: al.Kind, firstBlock: first, lastBlock: last})
	}
}

func (w *previewWindow) formatAlertTitle(spans []markdown.Span, kind string) {
	if len(spans) > 0 && strings.EqualFold(strings.TrimSpace(spans[0].Text), "[!"+kind+"]") {
		spans[0].Text = alertDisplayLabel(w.lang, kind)
		spans[0].Style |= markdown.Bold | alertStyle
	}
}

// A collapsed card and the space around it, until the card is measured.
const frontMatterHeight = 50

func (w *previewWindow) frontMatterInFlow() bool {
	return w.mode == modePreview && w.frontMatter != nil && w.sourceView != nil && !w.liveTooLarge()
}

func (w *previewWindow) flowFrontMatterHeight() float32 {
	if !w.frontMatterInFlow() {
		return 0
	}
	if w.fmHeight == 0 {
		return frontMatterHeight
	}
	return w.fmHeight
}

// declareFlowFrontMatter puts the card in the space reserved above the first
// block, where it scrolls away with the text.
func (w *previewWindow) declareFlowFrontMatter(look windowLook) {
	if !w.frontMatterInFlow() {
		return
	}
	_, scroll := w.sourceView.ScrollOffset()
	if scroll > w.flowFrontMatterHeight() && w.fmEditKey == "" && !w.fmAdding {
		return
	}
	layout := resolveLayout(w.m.settings.get(), float64(w.sourceArea.Width), float64(previewPadding), 0, "")
	ui.Part("flow-front-matter")
	ui.Column().Absolute().Left(0).Top(-scroll).Width(w.sourceArea.Width).Draw(func(dc *ui.DrawContext) {
		if dc.Rect.Height > 0 && dc.Rect.Height != w.fmHeight {
			w.fmHeight = dc.Rect.Height
			dc.Canvas.RequestFrame()
		}
	}).Children(func() {
		w.declareFrontMatterCard(look, float32(layout.MaxWidth))
	})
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
	outer := ui.Row().FillWidth().Shrink(0).PadSides(12, 52, 4, max(previewPadding, blockGutterReserve))
	if maxWidth > 0 {
		outer = outer.Justify(ui.Center)
	}
	outer.Children(func() {
		card := ui.Column().FillWidth().Radius(8).Background(look.Colors.Panel).Border(1, look.Colors.Line).Clip()
		if maxWidth > 0 {
			card = card.MaxWidth(maxWidth)
		}
		card.Children(func() {
			ui.Row().FillWidth().Height(32).PadSides(0, 6, 0, 2).Items(ui.Center).Gap(4).Children(func() {
				header := ui.ButtonBase(toggleLabel).Grow(1).Shrink(1).Height(28).PadX(8).Radius(6).
					Hover(ui.Look{}.Background(look.Colors.Hover)).
					Pressed(ui.Look{}.Background(look.Colors.Active)).
					Focus(ui.Look{}.Ring(2, look.Colors.Accent)).Tooltip(toggleLabel)
				header.Children(func() {
					ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
						ui.Icon(chevron).Size(14, 14).Color(look.Colors.Subtle)
						ui.Icon(icons.Tag).Size(13, 13).Color(look.Colors.Subtle)
						ui.Text(tr(w.lang, "fm.title")).FontSize(12.5).Weight(gfx.WeightMedium).Color(look.Colors.Text).Shrink(0)
						ui.Text(countText).FontSize(11.5).Color(look.Colors.Subtle).Shrink(0)
						if !expanded && len(fm.Entries) > 0 {
							chipBg := look.Colors.Editor
							for i := 0; i < min(len(fm.Entries), 2); i++ {
								e := fm.Entries[i]
								if e.Value == "" {
									continue
								}
								ui.Key("fm-chip-" + strconv.Itoa(i))
								ui.Row().Height(20).PadX(7).Radius(4).Background(chipBg).Border(1, look.Colors.Line).Items(ui.Center).Shrink(1).Children(func() {
									ui.Text(e.Key + ": " + e.Value).FontSize(11).Color(look.Colors.Subtle).Ellipsis()
								})
							}
						}
					})
				})
				if header.Clicked() {
					w.fmExpanded = !expanded
					w.fmUserToggled = true
					w.wakes.Invalidate()
				}
				if !w.readOnly && expanded {
					editLabel := tr(w.lang, "fm.editSource")
					ui.Part("fm-edit-source")
					editBtn := ui.ButtonBase(editLabel).Height(24).PadX(8).Shrink(0).Center().Radius(4).
						Hover(ui.Look{}.Background(look.Colors.Hover)).
						Pressed(ui.Look{}.Background(look.Colors.Active)).
						Focus(ui.Look{}.Ring(2, look.Colors.Accent)).Tooltip(editLabel)
					editBtn.Children(func() {
						ui.Row().Items(ui.Center).Gap(4).Children(func() {
							ui.Icon(icons.FileCode).Size(12, 12).Color(look.Colors.Subtle)
							ui.Text(editLabel).FontSize(11.5).Color(look.Colors.Subtle)
						})
					})
					if editBtn.Clicked() {
						v := w.ensureSourceEditor()
						v.SetHiddenPrefixLines(0)
						v.UnfoldAll()
						v.GoToLine(2)
						w.focusSource = true
						w.wakes.Invalidate()
					}
				}
			})
			if expanded {
				ui.Row().FillWidth().Height(1).Background(look.Colors.Line)
				ui.Column().FillWidth().Background(look.Colors.Editor).PadSides(8, 12, 10, 12).Gap(6).Children(func() {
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
						ui.Row().FillWidth().Gap(10).Items(ui.Center).Children(func() {
							ui.Text(entry.Key).FontSize(12).Weight(gfx.WeightMedium).Color(look.Colors.Subtle).Width(124).Shrink(0).Ellipsis()
							if !w.readOnly && w.fmEditKey == entry.Key {
								ui.Part("fm-val-input")
								field := ui.TextField(&w.fmEditVal, entry.Key, tr(w.lang, "fm.valuePlaceholder")).Grow(1).Height(24).AutoFocus()
								apply := field.Submitted()
								saveLabel := tr(w.lang, "fm.apply")
								ui.Part("fm-val-save")
								saveBtn := ui.ButtonBase(saveLabel).Height(24).PadX(8).Shrink(0).Center().Radius(4).
									Background(look.Colors.Selection).
									Hover(ui.Look{}.Background(look.Colors.Hover))
								saveBtn.Children(func() { ui.Text(saveLabel).FontSize(11.5).Weight(gfx.WeightMedium).Color(look.Colors.Text) })
								if saveBtn.Clicked() {
									apply = true
								}
								if apply {
									val := strings.TrimSpace(w.fmEditVal.Text())
									w.fmEditKey = ""
									w.updateFrontMatterProperty(entry.Key, val)
								}
								return
							}
							if w.readOnly {
								ui.Text(entry.Value).FontSize(12).Color(look.Colors.Text).Grow(1).Shrink(1)
								return
							}
							ui.Part("fm-val-" + strconv.Itoa(i))
							valBtn := ui.ButtonBase(entry.Key + ": " + entry.Value).Grow(1).Shrink(1).Height(24).PadX(6).Radius(4).
								Hover(ui.Look{}.Background(look.Colors.Hover)).
								Focus(ui.Look{}.Ring(2, look.Colors.Accent))
							valBtn.Children(func() {
								ui.Row().FillWidth().Items(ui.Center).Children(func() {
									ui.Text(entry.Value).FontSize(12).Color(look.Colors.Text).Ellipsis().Grow(1).Shrink(1)
								})
							})
							if valBtn.Clicked() {
								w.fmAdding = false
								w.fmEditKey = entry.Key
								w.fmEditVal.SetText(entry.Value)
								w.wakes.Invalidate()
							}
						})
					}
					if !w.readOnly {
						if w.fmAdding {
							ui.Row().FillWidth().Gap(6).Items(ui.Center).PadSides(4, 0, 0, 0).Children(func() {
								ui.Part("fm-new-key")
								kField := ui.TextField(&w.fmNewKey, tr(w.lang, "fm.keyPlaceholder"), tr(w.lang, "fm.keyPlaceholder")).Width(124).Height(24).AutoFocus()
								ui.Part("fm-new-val")
								vField := ui.TextField(&w.fmNewVal, tr(w.lang, "fm.valuePlaceholder"), tr(w.lang, "fm.valuePlaceholder")).Grow(1).Height(24)
								apply := kField.Submitted() || vField.Submitted()
								saveLabel := tr(w.lang, "fm.apply")
								ui.Part("fm-new-save")
								saveBtn := ui.ButtonBase(saveLabel).Height(24).PadX(8).Shrink(0).Center().Radius(4).
									Background(look.Colors.Selection).
									Hover(ui.Look{}.Background(look.Colors.Hover))
								saveBtn.Children(func() { ui.Text(saveLabel).FontSize(11.5).Weight(gfx.WeightMedium).Color(look.Colors.Text) })
								if saveBtn.Clicked() {
									apply = true
								}
								if apply {
									k := strings.TrimSpace(w.fmNewKey.Text())
									v := strings.TrimSpace(w.fmNewVal.Text())
									w.fmAdding = false
									if k != "" {
										w.updateFrontMatterProperty(k, v)
									}
									w.wakes.Invalidate()
								}
							})
						} else {
							addLabel := tr(w.lang, "fm.addProperty")
							ui.Row().FillWidth().Items(ui.Start).PadSides(2, 0, 0, 0).Children(func() {
								ui.Part("fm-add-prop")
								addBtn := ui.ButtonBase(addLabel).Height(24).PadX(6).Shrink(0).Radius(4).
									Hover(ui.Look{}.Background(look.Colors.Hover)).
									Focus(ui.Look{}.Ring(2, look.Colors.Accent))
								addBtn.Children(func() {
									ui.Row().Items(ui.Center).Gap(5).Children(func() {
										ui.Icon(icons.Plus).Size(12, 12).Color(look.Colors.Subtle)
										ui.Text(addLabel).FontSize(11.5).Color(look.Colors.Subtle)
									})
								})
								if addBtn.Clicked() {
									w.fmEditKey = ""
									w.fmAdding = true
									w.fmNewKey.SetText("")
									w.fmNewVal.SetText("")
									w.wakes.Invalidate()
								}
							})
						}
					}
				})
			}
		})
	})
}

func (w *previewWindow) updateFrontMatterProperty(key, value string) bool {
	v := w.sourceView
	if v == nil || v.ReadOnly() || w.frontMatter == nil || w.fmLines < 2 {
		return false
	}
	key = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(key, "\r", ""), "\n", ""))
	if key == "" || strings.ContainsRune(key, ':') {
		return false
	}
	value = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(value, "\r", ""), "\n", ""))
	src := v.TextSnapshot()
	closingLine := -1
	for ln := 1; ln < min(w.fmLines, src.LineCount()); ln++ {
		raw := strings.TrimSuffix(src.Line(ln), "\r")
		if isYAMLClose(raw) {
			closingLine = ln
			break
		}
		colon := strings.IndexByte(raw, ':')
		if colon <= 0 {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(raw[:colon]), key) {
			// Guard multi-line YAML lists/maps (indented child lines below `key:`)
			// from being flattened into a single line: open raw YAML source instead.
			if strings.TrimSpace(raw[colon+1:]) == "" && ln+1 < w.fmLines {
				nextRaw := strings.TrimSuffix(src.Line(ln+1), "\r")
				if strings.HasPrefix(nextRaw, " ") || strings.HasPrefix(nextRaw, "\t") || strings.HasPrefix(strings.TrimSpace(nextRaw), "-") {
					v.SetHiddenPrefixLines(0)
					v.SetSelection(src.LineStart(ln), src.LineEnd(ln))
					w.focusSource = true
					return false
				}
			}
			from := src.LineStart(ln)
			to := trimCR(src, src.LineEnd(ln))
			nextLine := key + ": " + value
			if value == "" {
				nextLine = key + ":"
			}
			// Preserve caret in the visible document body instead of moving into hidden lines.
			anchor, caret := v.SelectionOffsets()
			delta := len(nextLine) - (to - from)
			newAnchor, newCaret := anchor, caret
			if newAnchor >= to {
				newAnchor += delta
			} else if newAnchor >= from {
				newAnchor = src.LineStart(min(w.fmLines, src.LineCount()-1)) + delta
			}
			if newCaret >= to {
				newCaret += delta
			} else if newCaret >= from {
				newCaret = src.LineStart(min(w.fmLines, src.LineCount()-1)) + delta
			}
			ok := w.replaceSource(from, to, nextLine, max(0, newAnchor), max(0, newCaret))
			if ok {
				w.syncPreview()
			}
			return ok
		}
	}
	if closingLine <= 0 {
		return false
	}
	insertAt := src.LineStart(closingLine)
	nl := w.newline()
	nextLine := key + ": " + value + nl
	if value == "" {
		nextLine = key + ":" + nl
	}
	ok := w.replaceSource(insertAt, insertAt, nextLine, insertAt+len(nextLine), insertAt+len(nextLine))
	if ok {
		w.syncPreview()
	}
	return ok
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
	borderMix := float32(0.22)
	if look.Colors.Dark {
		borderMix = 0.28
	}
	for _, g := range w.alertGroups {
		if g.firstBlock >= len(anchors) {
			continue
		}
		last := min(g.lastBlock, len(anchors)-1)
		top := originY + anchors[g.firstBlock].Top - 6
		bottom := originY + anchors[last].Bottom + 6
		if bottom <= dc.Rect.Y || top >= dc.Rect.Y+dc.Rect.Height {
			continue
		}
		accent, fill := alertPalette(g.kind, look.Colors.Dark)
		border := look.Colors.Editor.Mix(accent, borderMix)
		box := gfx.Rect{X: contentX, Y: top, Width: contentWidth, Height: max(bottom-top, 24)}
		// Rounded soft-bordered card (adapted from MarkStack callout.go; avoids colored left stripe).
		dc.Canvas.RoundedBorder(box, 8, 1, border, fill.Over(look.Colors.Editor))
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
