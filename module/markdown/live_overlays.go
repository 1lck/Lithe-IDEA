// Live-preview block overlays: interactive task checkboxes, floating code block
// language/copy/fullscreen bar, and clickable GitHub Alert type switcher.

package main

import (
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
)

var alertKindsOrder = [...]string{"note", "tip", "important", "warning", "caution"}

func (w *previewWindow) declareLiveBlockDecorations(look windowLook) {
	v := w.sourceView
	l := w.live
	if w.mode != modePreview || v == nil || l == nil || w.liveTooLarge() || w.sourceArea.Width < 180 {
		return
	}
	firstVis, lastVis, ok := v.VisibleLineRange()
	if !ok {
		return
	}
	textLeft := v.TextLeft()
	if textLeft <= 0 {
		return
	}
	src := v.TextSnapshot()
	lines := src.LineCount()
	c := look.Colors
	startIdx := l.lowerBound(firstVis)
	for i := startIdx; i < len(l.blocks); i++ {
		b := l.blocks[i]
		if b.first > lastVis {
			break
		}
		if b.first < w.fmLines || b.first >= lines || !v.DocBlockRendered(b.first) {
			continue
		}
		top := v.LineTop(b.first)
		if top < w.sourceArea.Y-4 || top > w.sourceArea.Bottom()-18 {
			continue
		}
		switch b.kind {
		case markdown.Item:
			if p, ok := v.DocProjectionAt(b.first).(*inlineProjection); ok && p.task && p.prefixRevealed() {
				continue
			}
			w.declareLiveTaskCheckbox(b, top, textLeft, src, look)
		case markdown.Code:
			w.declareLiveCodeOverlay(b, top, src, look)
		default:
			rawFirst := strings.TrimSuffix(src.Line(b.first), "\r")
			if kind, isAlert := parseAlertTag(rawFirst); isAlert && !w.isReadOnly() {
				w.declareLiveAlertBadge(b.first, kind, top, c)
			}
		}
	}
}

func (w *previewWindow) declareLiveTaskCheckbox(b liveBlock, top, textLeft float32, src interface {
	Line(int) string
}, look windowLook) {
	raw := strings.TrimSuffix(src.Line(b.first), "\r")
	m := taskLineRe.FindStringSubmatchIndex(raw)
	if m == nil {
		return
	}
	checked := raw[m[4]:m[5]] == "x" || raw[m[4]:m[5]] == "X"
	ro := w.isReadOnly()
	quoteDepth := countLeadingQuotes(raw)
	c := look.Colors
	// Cover the rendered bullet dot cleanly without colliding with item text.
	x := textLeft + 8 + float32(b.level)*14 + float32(quoteDepth)*14
	y := top + 1
	if x+20 > w.sourceArea.Right() {
		return
	}
	boxRect := ui.Rect{X: x, Y: y, Width: 20, Height: 20}
	ui.Key("live-task-" + strconv.Itoa(b.first))
	ui.Overlay(ui.OverlaySpec{Band: ui.LayerPaneChrome, Bounds: boxRect}).Background(c.Editor).Children(func() {
		label := tr(w.lang, "block.toggleTask")
		tip := tr(w.lang, "block.taskUnchecked")
		if checked {
			tip = tr(w.lang, "block.taskChecked")
		}
		if ro {
			label = tr(w.lang, "block.toggleTaskReadOnly")
			tip = label
		}
		ui.Row().Fill().Center().Children(func() {
			btn := ui.ButtonBase(label).Size(15, 15).Center().Radius(4).Disabled(ro).
				Focus(ui.Look{}.Ring(2, c.Accent)).
				Tooltip(tip)
			if !ro {
				btn = btn.Hover(ui.Look{}.Background(c.Hover))
			}
			if checked {
				btn = btn.Background(c.Accent)
			} else {
				btn = btn.Background(c.Editor).Border(1.2, c.Subtle)
			}
			btn.Children(func() {
				if checked {
					ui.Icon(icons.Check).Size(11, 11).Color(c.Editor)
				}
			})
			if !ro && btn.Clicked() {
				w.toggleTaskOnLine(b.first)
			}
		})
	})
}

func countLeadingQuotes(raw string) int {
	depth := 0
	s := strings.TrimLeft(raw, " \t")
	for strings.HasPrefix(s, ">") {
		depth++
		s = strings.TrimLeft(s[1:], " \t")
	}
	return depth
}

func (w *previewWindow) declareLiveCodeOverlay(b liveBlock, top float32, src interface {
	Line(int) string
	LineCount() int
}, look windowLook) {
	rawFirst := strings.TrimSuffix(src.Line(b.first), "\r")
	_, _, info, _, ok := parseFenceLine(rawFirst)
	if !ok {
		return
	}
	rawLang := ""
	if fields := strings.Fields(info); len(fields) > 0 {
		rawLang = fields[0]
	}
	lang := trimCodeDisplayLanguage(rawLang, tr(w.lang, "code.plain"))
	switch strings.ToLower(rawLang) {
	case "mermaid", "math", "tex", "latex":
		return
	}
	bodyLast := min(b.last, src.LineCount()-1)
	var body strings.Builder
	for ln := b.first + 1; ln < bodyLast; ln++ {
		if body.Len() > 0 {
			body.WriteByte('\n')
		}
		body.WriteString(strings.TrimSuffix(src.Line(ln), "\r"))
	}
	codeText := body.String()
	c := look.Colors
	const pillW float32 = 136
	x := w.sourceArea.Right() - pillW - 18
	y := top + 10
	if x < w.sourceArea.X+24 || y+24 > w.sourceArea.Bottom() {
		return
	}
	ui.Key("live-code-" + strconv.Itoa(b.first))
	ui.Overlay(ui.OverlaySpec{Band: ui.LayerPaneChrome, Bounds: ui.Rect{X: x, Y: y, Width: pillW, Height: 24}}).
		Radius(5).Background(c.Panel).Border(1, c.Line).PadSides(0, 4, 0, 7).Children(func() {
		ui.Row().Fill().Gap(2).Items(ui.Center).Children(func() {
			ui.Text(lang).Mono().FontSize(11).Color(c.Subtle).Ellipsis().Grow(1).Shrink(1)
			infoBlock := codeBlockInfo{
				key:      codeBlockKey{start: b.first, ordinal: 0},
				language: rawLang,
				text:     codeText,
			}
			if w.codeButton("live-copy", tr(w.lang, "code.copy"), icons.Copy, false, codeText == "", look).Clicked() {
				w.copyCodeBlock(infoBlock)
			}
			if w.codeButton("live-full", tr(w.lang, "code.fullscreen"), icons.ExternalLink, false, false, look).Clicked() {
				w.openCodeFullscreen(infoBlock)
			}
		})
	})
}

func (w *previewWindow) declareLiveAlertBadge(line int, kind string, top float32, c palette) {
	accent, fill := alertPalette(kind, c.Dark)
	border := c.Editor.Mix(accent, 0.28)
	const badgeW float32 = 96
	x := w.sourceArea.Right() - badgeW - 18
	y := top + 8
	if x < w.sourceArea.X+24 || y+22 > w.sourceArea.Bottom() {
		return
	}
	label := tr(w.lang, "alert.changeKind")
	ui.Key("live-alert-" + strconv.Itoa(line))
	ui.Overlay(ui.OverlaySpec{Band: ui.LayerPaneChrome, Bounds: ui.Rect{X: x, Y: y, Width: badgeW, Height: 22}}).Children(func() {
		btn := ui.ButtonBase(label).Fill().PadX(7).Radius(5).Background(fill).Border(1, border).
			Hover(ui.Look{}.Background(c.Hover)).
			Focus(ui.Look{}.Ring(2, c.Accent)).
			Tooltip(label)
		btn.Children(func() {
			ui.Row().Fill().Gap(4).Items(ui.Center).Children(func() {
				ui.Icon(alertIcon(kind)).Size(12, 12).Color(accent)
				ui.Text(alertDisplayLabel(w.lang, kind)).FontSize(11).Weight(gfx.WeightMedium).Color(accent).Ellipsis().Grow(1).Shrink(1)
				ui.Icon(icons.ChevronDown).Size(11, 11).Color(accent)
			})
		})
		if btn.Clicked() {
			w.cycleAlertKindOnLine(line, kind)
		}
	})
}

func (w *previewWindow) cycleAlertKindOnLine(line int, currentKind string) bool {
	v := w.sourceView
	if v == nil || w.isReadOnly() {
		return false
	}
	src := v.TextSnapshot()
	if line < 0 || line >= src.LineCount() {
		return false
	}
	nextKind := alertKindsOrder[0]
	for i, k := range alertKindsOrder {
		if k == currentKind {
			nextKind = alertKindsOrder[(i+1)%len(alertKindsOrder)]
			break
		}
	}
	raw := strings.TrimSuffix(src.Line(line), "\r")
	open := strings.Index(raw, "[!")
	closeIdx := strings.IndexByte(raw, ']')
	if open < 0 || closeIdx <= open+2 {
		return false
	}
	from := src.LineStart(line) + open + 2
	to := src.LineStart(line) + closeIdx
	upper := strings.ToUpper(nextKind)
	return w.replaceSource(from, to, upper, from+len(upper), from+len(upper))
}
