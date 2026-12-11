//go:build vivahead && lithevisual

package workbench

import (
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func TestAgentStreamPrototypeParity(t *testing.T) {
	t.Run("01-sidebar-default", func(t *testing.T) {
		protoParityLooks(t, func(pp *protoParity) {
			conversation := agentStreamIdem(pp, false)
			agentStreamShow(pp, conversation, protoHostSidebar, gfx.Size{Width: 420, Height: 896})
			conversation.list.ScrollTo(0, ui.ListStart)
			dump := pp.capture("stream-01-sidebar-default", conversation, protoHostSidebar)
			assertStreamWorkedAndThought(pp, dump)
			assertStreamProseAndCode(pp, dump)
			bubble := assertStreamUserTurn(pp, dump)
			assertStreamUserFooter(pp, conversation, dump, protoHostSidebar, bubble)
			thoughtRow := streamThoughtRowIndex(conversation)
			conversation.list.ScrollTo(thoughtRow, ui.ListCenter)
			for range 4 {
				pp.frame()
			}
			railDump := pp.capture("stream-01-sidebar-rail", conversation, protoHostSidebar)
			assertStreamRail(pp, railDump)
		})
	})
	protoParityLooks(t, func(pp *protoParity) {
		conversation := agentStreamIdem(pp, false)
		agentStreamShow(pp, conversation, protoHostTab, gfx.Size{Width: 1314, Height: 860})
		pp.h.app.agentsView.railHidden = true
		conversation.list.ScrollTo(0, ui.ListStart)
		dump := pp.capture("stream-03-tab-host", conversation, protoHostTab)
		bubble := assertStreamUserTab(pp, dump)
		assertStreamUserFooter(pp, conversation, dump, protoHostTab, bubble)
	})
	protoParityLooks(t, func(pp *protoParity) {
		conversation := agentStreamIdem(pp, false)
		var serial uint64
		for _, entry := range conversation.transcript.Entries {
			if entry.Kind == agents.EntryThought && entry.Turn == 2 {
				serial = entry.Serial
				break
			}
		}
		if serial == 0 {
			t.Fatal("turn 2 thought entry is missing")
		}
		conversation.expanded[serial] = true
		agentStreamShow(pp, conversation, protoHostSidebar, gfx.Size{Width: 420, Height: 896})
		conversation.list.ScrollTo(streamThoughtRowIndex(conversation), ui.ListCenter)
		for range 4 {
			pp.frame()
		}
		dump := pp.capture("stream-41-sidebar-thought-open", conversation, protoHostSidebar)
		assertStreamThoughtOpen(pp, dump)
	})
}

func streamThoughtRowIndex(conversation *agentConversation) int {
	for i, row := range conversation.rows {
		if row.kind == agentRowThought && row.turn == 2 {
			return i
		}
	}
	return -1
}

func assertStreamProseAndCode(pp *protoParity, dump protoDump) {
	t := pp.t
	t.Helper()
	// 01-sidebar-default-{dark,light}-stream.json: first .assistant-prose p is x=22, y=202, w=377, h=105.3.
	line := streamTextPrefix(t, dump, "当前")
	assertStreamNear(t, "assistant prose x", line.Rect.X, 22)
	assertStreamNear(t, "assistant prose y", line.Rect.Y, 202)
	var proseHit protoRect
	for _, hit := range dump.Hits {
		if hit.Role == "group" && strings.HasPrefix(hit.Label, "当前") {
			proseHit = hit.Rect
			break
		}
	}
	if proseHit.Width == 0 {
		t.Fatal("assistant prose group hit is missing")
	}
	assertStreamNear(t, "assistant prose width", proseHit.Width, 377)
	assertStreamNear(t, "assistant prose font size", line.Size, 13)
	assertStreamNear(t, "assistant prose line height", line.Rect.Height, 21.06)
	wantText := "rgb(225, 227, 232)"
	if pp.look.theme == "light" {
		wantText = "rgb(24, 26, 31)"
	}
	if line.Weight != "400" || line.Color != wantText || line.Cut {
		t.Errorf("assistant prose weight/color/cut = %s/%q/%v, want 400/%q/false", line.Weight, line.Color, line.Cut, wantText)
	}
	// 01-sidebar-default-{dark,light}-stream.json: first .assistant-prose .inline-code is x=51.7, y=203, radius=4, surface fill.
	var inline protoBox
	for _, box := range dump.Boxes {
		if box.Rect.Y >= 202 && box.Rect.Y < 223 && box.Rect.X > 45 && box.Rect.X < 60 {
			inline = box
			break
		}
	}
	if inline.Rect.Width == 0 {
		t.Fatal("inline code decoration is missing")
	}
	assertStreamNear(t, "inline code x", inline.Rect.X, 51.7)
	assertStreamNear(t, "inline code y", inline.Rect.Y, 203)
	if inline.Radius != 4 {
		t.Errorf("inline code radius = %g, want 4", inline.Radius)
	}
	// Viva determines inline-code padding, border and height in its Markdown layout (components/markdown.go:1928-1929, 2011).
	wantSurface := "rgb(43, 46, 51)"
	if pp.look.theme == "light" {
		wantSurface = "rgb(241, 243, 246)"
	}
	if inline.Color != wantSurface {
		t.Errorf("inline code fill = %s, want surface %s", inline.Color, wantSurface)
	}
	// 01-sidebar-default-{dark,light}-stream.json: first .code-snippet is x=22, y=316.3, w=377, radius=8, border/elevated fill.
	wantCodeFill, wantCodeBorder := "rgb(37, 39, 44)", "rgb(57, 60, 68)"
	if pp.look.theme == "light" {
		wantCodeFill, wantCodeBorder = "rgb(248, 249, 251)", "rgb(223, 226, 232)"
	}
	var code, fill protoBox
	for _, box := range dump.Boxes {
		if math.Abs(float64(box.Rect.X-22)) <= 1 && math.Abs(float64(box.Rect.Y-316.3)) <= 1.5 && math.Abs(float64(box.Rect.Width-377)) <= 1 && box.Color == wantCodeBorder {
			code = box
		}
		if math.Abs(float64(box.Rect.X-23)) <= 1 && math.Abs(float64(box.Rect.Y-317.3)) <= 1.5 && math.Abs(float64(box.Rect.Width-375)) <= 1 && box.Color == wantCodeFill {
			fill = box
		}
	}
	if code.Rect.Width == 0 || fill.Rect.Width == 0 {
		t.Fatalf("fenced code card border/fill missing (want %s and %s); border=%+v fill=%+v", wantCodeBorder, wantCodeFill, code, fill)
	}
	assertStreamNear(t, "code card x", code.Rect.X, 22)
	assertStreamNear(t, "code card y", code.Rect.Y, 316.3)
	assertStreamNear(t, "code card width", code.Rect.Width, 377)
	if code.Radius != 8 {
		t.Errorf("code card radius = %g, want 8", code.Radius)
	}
}

func assertStreamWorkedAndThought(pp *protoParity, dump protoDump) {
	t := pp.t
	t.Helper()
	// The first .worked-header and .worked-sub from 01-sidebar-default-dark-stream.json.
	summaryText := "已思考、探索文件"
	if pp.look.language == "en" {
		summaryText = "Thought, explored files"
	}
	var worked protoRect
	for _, hit := range dump.Hits {
		if strings.Contains(hit.Label, "38") {
			worked = hit.Rect
			break
		}
	}
	if worked.Width == 0 {
		t.Fatal("worked heading is missing")
	}
	assertStreamNear(t, "worked heading x", worked.X, 15)
	assertStreamNear(t, "worked heading width", worked.Width, 384)
	assertStreamNear(t, "worked heading height", worked.Height, 40.5)
	var title, summary protoText
	for _, text := range dump.Texts {
		if title.Text == "" && (strings.HasPrefix(text.Text, "用时") || strings.HasPrefix(text.Text, "Worked for")) {
			title = text
		}
		if summary.Text == "" && text.Text == summaryText {
			summary = text
		}
	}
	if title.Text == "" || summary.Text == "" {
		t.Fatal("worked title or summary is missing")
	}
	assertStreamNear(t, "worked title x", title.Rect.X, 22)
	assertStreamNear(t, "worked title y", title.Rect.Y, 156.5)
	assertStreamNear(t, "worked summary x", summary.Rect.X, 22)
	assertStreamNear(t, "worked summary y", summary.Rect.Y, 174)
}

func assertStreamRail(pp *protoParity, dump protoDump) {
	t := pp.t
	t.Helper()
	var pieces []protoRect
	for _, box := range dump.Boxes {
		if math.Abs(float64(box.Rect.X-22)) < 1 && math.Abs(float64(box.Rect.Width-1.5)) < 1 && box.Color == protoColor(pp.h.app.agentTokens().borderSubtle) {
			pieces = append(pieces, box.Rect)
		}
	}
	if len(pieces) == 0 {
		t.Fatal("worked rail rule pieces are missing")
	}
	sort.Slice(pieces, func(i, j int) bool { return pieces[i].Y < pieces[j].Y })
	var trigger protoHit
	for _, hit := range dump.Hits {
		if hit.Label == i18n.Shared(pp.h.app.language(), "desktop.agents.thinking") {
			trigger = hit
			break
		}
	}
	if trigger.Rect.Width == 0 {
		t.Fatal("thought trigger hit is missing")
	}
	// 01-sidebar-default-dark-stream.json `.thought-trigger`.
	assertStreamNear(t, "thought trigger x", trigger.Rect.X, 27.5)
	if pp.look.language == "zh-Hans" {
		assertStreamNear(t, "thought trigger width", trigger.Rect.Width, 89.5)
	} else {
		label := streamTextPrefix(t, dump, "Thought process")
		assertStreamNear(t, "English thought trigger content width", trigger.Rect.Width-label.Rect.Width, 41.5)
	}
	assertStreamNear(t, "thought trigger height", trigger.Rect.Height, 22.5)
	var triggerLabel protoText
	for _, text := range dump.Texts {
		if text.Text == trigger.Label {
			triggerLabel = text
			break
		}
	}
	if triggerLabel.Text == "" {
		t.Fatal("thought trigger label is missing")
	}
	// Probe 01 `.thought-trigger` label starts after the icon, 5 pt gap and horizontal padding.
	assertStreamNear(t, "thought trigger label x", triggerLabel.Rect.X, 48)
	assertStreamNear(t, "worked rail first y", pieces[0].Y, trigger.Rect.Y)
	for i := 1; i < len(pieces); i++ {
		assertStreamNear(t, "worked rail segment continuity", pieces[i].Y, pieces[i-1].Y+pieces[i-1].Height)
	}
}

func assertStreamThoughtOpen(pp *protoParity, dump protoDump) {
	t := pp.t
	t.Helper()
	// 41-sidebar-thought-open-dark-stream.json `.thought-body`.
	var border, fill protoBox
	var trigger protoHit
	for _, hit := range dump.Hits {
		if hit.Label == i18n.Shared(pp.h.app.language(), "desktop.agents.thinking") {
			trigger = hit
			break
		}
	}
	if trigger.Rect.Width == 0 {
		t.Fatal("expanded thought trigger hit is missing")
	}
	// Scene 41's native Y follows the rows present in this branch; probe x/size are stable.
	assertStreamNear(t, "thought trigger x", trigger.Rect.X, 27.5)
	if pp.look.language == "zh-Hans" {
		assertStreamNear(t, "thought trigger width", trigger.Rect.Width, 89.5)
	} else {
		label := streamTextPrefix(t, dump, "Thought process")
		assertStreamNear(t, "English thought trigger content width", trigger.Rect.Width-label.Rect.Width, 41.5)
	}
	assertStreamNear(t, "thought trigger height", trigger.Rect.Height, 22.5)
	var bodyRect protoRect
	for _, box := range dump.Boxes {
		if box.Kind == "rect" && math.Abs(float64(box.Rect.X-33.5)) < 1 && math.Abs(float64(box.Rect.Y-(trigger.Rect.Y+trigger.Rect.Height+4))) < 1 {
			bodyRect = box.Rect
			border = box
		}
		if box.Kind == "rect" && math.Abs(float64(box.Rect.X-34.5)) < 1 && math.Abs(float64(box.Rect.Y-(trigger.Rect.Y+trigger.Rect.Height+5))) < 1 && box.Color == protoColor(pp.h.app.agentTokens().elevated) {
			fill = box
		}
	}
	if bodyRect.Width == 0 {
		t.Fatal("expanded thought body border is missing")
	}
	assertStreamNear(t, "thought body x", bodyRect.X, 33.5)
	assertStreamNear(t, "thought body y", bodyRect.Y, trigger.Rect.Y+trigger.Rect.Height+4)
	assertStreamNear(t, "thought body width", bodyRect.Width, 365.5)
	assertStreamNear(t, "thought body height", bodyRect.Height, 111)
	if border.Color != protoColor(pp.h.app.agentTokens().borderSubtle) || border.Radius != agentRadiusMD || fill.Rect.Width == 0 {
		t.Errorf("thought body border/fill/radius = %q/%q/%g", border.Color, fill.Color, border.Radius)
	}
	var paragraph protoText
	for _, text := range dump.Texts {
		if strings.HasPrefix(text.Text, "1. 键空间改为") {
			paragraph = text
			break
		}
	}
	if paragraph.Text == "" {
		t.Fatal("expanded thought paragraph is missing")
	}
	assertStreamNear(t, "thought paragraph x", paragraph.Rect.X, 44.5)
	assertStreamNear(t, "thought paragraph y", paragraph.Rect.Y, bodyRect.Y+9)
	assertStreamNear(t, "thought paragraph line height", paragraph.Rect.Height, agentThoughtLine)
	var railPieces []protoRect
	for _, box := range dump.Boxes {
		if math.Abs(float64(box.Rect.X-22)) < 0.2 && math.Abs(float64(box.Rect.Width-1.5)) < 0.2 && box.Color == protoColor(pp.h.app.agentTokens().borderSubtle) {
			railPieces = append(railPieces, box.Rect)
		}
	}
	if len(railPieces) == 0 {
		t.Fatal("expanded thought rail rule is missing")
	}
	sort.Slice(railPieces, func(i, j int) bool { return railPieces[i].Y < railPieces[j].Y })
	assertStreamNear(t, "open thought rail starts at trigger", railPieces[0].Y, trigger.Rect.Y)
	for i := 1; i < len(railPieces); i++ {
		assertStreamNear(t, "open thought rail segment continuity", railPieces[i].Y, railPieces[i-1].Y+railPieces[i-1].Height)
	}
	railEnd := railPieces[len(railPieces)-1].Y + railPieces[len(railPieces)-1].Height
	if railEnd < bodyRect.Y+bodyRect.Height {
		t.Errorf("open thought rail ends at %g before thought body bottom %g", railEnd, bodyRect.Y+bodyRect.Height)
	}
}

func assertStreamUserTurn(pp *protoParity, dump protoDump) protoRect {
	t := pp.t
	t.Helper()
	// 01-sidebar-default-{dark,light}-stream.json: first .turn-user-wrap and .turn-user rects.
	var bubble protoRect
	var border, fill protoBox
	for _, box := range dump.Boxes {
		if math.Abs(float64(box.Rect.X-67.2)) > 2 || math.Abs(float64(box.Rect.Y-54)) > 2 {
			continue
		}
		if box.Rect.Width < 328 || box.Rect.Width > 333 {
			continue
		}
		if box.Rect.Height < 57 || box.Rect.Height > 62 {
			continue
		}
		if border.Rect.Width == 0 {
			border = box
			bubble = box.Rect
		} else {
			fill = box
			break
		}
	}
	if bubble.Width == 0 {
		t.Fatalf("%s capture is missing the user bubble", dump.Scene)
	}
	assertStreamNear(t, "user bubble x", bubble.X, 67.2)
	assertStreamNear(t, "user bubble y", bubble.Y, 54)
	assertStreamNear(t, "user bubble width", bubble.Width, 331.8)
	assertStreamNear(t, "user bubble height", bubble.Height, 60.5)
	wantBorder, wantFill, wantText := "rgb(47, 50, 56)", "rgb(49, 52, 59)", "rgb(225, 227, 232)"
	if pp.look.theme == "light" {
		wantBorder, wantFill, wantText = "rgb(235, 238, 243)", "rgb(236, 239, 244)", "rgb(24, 26, 31)"
	}
	if border.Color != wantBorder || fill.Color != wantFill {
		t.Errorf("user bubble border/fill = %q/%q, want %q/%q", border.Color, fill.Color, wantBorder, wantFill)
	}
	if border.Radius != 12 {
		t.Errorf("user bubble outer radius = %g, want 12", border.Radius)
	}
	text := streamTextPrefix(t, dump, "为什么高并发")
	assertStreamNear(t, "user text font size", text.Size, 13)
	assertStreamNear(t, "user text line height", text.Rect.Height, 20.28)
	if text.Weight != "400" || text.Color != wantText || text.Cut {
		t.Errorf("user text weight/color/cut = %s/%q/%v, want 400/%q/false", text.Weight, text.Color, text.Cut, wantText)
	}
	for _, span := range dump.Texts {
		if span.Text != "@OrderCheckoutService.java#L42-52" {
			continue
		}
		// Sent mention in `.turn-user-text .inline-mention`, `01-sidebar-default-dark-stream.json`.
		if span.Color != protoColor(pp.h.app.agentTokens().accentText) {
			t.Errorf("sent mention color = %q, want accentText %q", span.Color, protoColor(pp.h.app.agentTokens().accentText))
		}
		if !span.Mono {
			t.Error("sent mention is not monospace")
		}
		return bubble
	}
	t.Error("sent prompt mention is missing")
	return bubble
}

func assertStreamUserFooter(pp *protoParity, conversation *agentConversation, dump protoDump, host protoHost, bubble protoRect) {
	t := pp.t
	t.Helper()
	label := i18n.Shared(pp.h.app.language(), "desktop.agents.copyPrompt")
	base := filepath.Join(pp.out, dump.Scene+"-"+pp.look.theme+"-"+pp.look.language)
	if pp.pixelsUniform(base+".png", dump.Root, bubble) {
		t.Error("user bubble screenshot is uniform, indicating the screenshot mapping is wrong")
	}
	var restingCopy protoRect
	var restingTime protoText
	for _, hit := range dump.Hits {
		if hit.Role == "button" && hit.Label == label {
			restingCopy = hit.Rect
			break
		}
	}
	for _, text := range dump.Texts {
		if text.Text == "14:18" {
			restingTime = text
			break
		}
	}
	if restingCopy.Width == 0 || restingTime.Text == "" {
		t.Fatal("resting prompt footer geometry is missing from snapshot")
	}
	footer := protoRect{X: restingCopy.X, Y: restingCopy.Y, Width: restingTime.Rect.X + restingTime.Rect.Width - restingCopy.X, Height: restingCopy.Height}
	if !pp.pixelsUniform(base+".png", dump.Root, footer) {
		t.Error("prompt footer screenshot is not uniform at rest")
	}
	// Move into the bubble itself, away from both the footer hit and the selection area.
	frame := pp.h.driver.Frame()
	if err := pp.h.driver.Move(frame.X+dump.Root.X+bubble.X+bubble.Width/2, frame.Y+dump.Root.Y+bubble.Y+3); err != nil {
		t.Fatal(err)
	}
	hoverScene := "stream-01-sidebar-footer-hover"
	hovered := pp.capture(hoverScene, conversation, host)
	// prototype.html:746 sets the hovered `.turn-user` border to var(--ide-border).
	want := "rgb(57, 60, 68)"
	if pp.look.theme == "light" {
		want = "rgb(223, 226, 232)"
	}
	var border string
	for _, box := range hovered.Boxes {
		if box.Rect == bubble {
			border = box.Color
			break
		}
	}
	if border != want {
		t.Errorf("hovered user bubble border = %q, want %s", border, want)
	}
	hoverBase := filepath.Join(pp.out, hoverScene+"-"+pp.look.theme+"-"+pp.look.language)
	if pp.pixelsUniform(hoverBase+".png", hovered.Root, footer) {
		t.Error("prompt footer screenshot remains uniform after hover")
	}
	// The first `.turn-user-foot` and `.foot-action` in 01-sidebar-default-dark-stream.json
	// and 03-tab-host-dark-stream.json (prototype.html:778–782, 1063–1068).
	var copy protoRect
	for _, hit := range hovered.Hits {
		if hit.Role == "button" && hit.Label == label {
			copy = hit.Rect
			break
		}
	}
	var timeText, copyText protoText
	for _, text := range hovered.Texts {
		if text.Text == label && copyText.Text == "" {
			copyText = text
		}
		if text.Text == "14:18" {
			timeText = text
			break
		}
	}
	if copy.Width == 0 || copyText.Text == "" || timeText.Text == "" {
		t.Fatalf("prompt footer is missing its copy action or time on hover: hit=%+v copy=%+v time=%+v", copy, copyText, timeText)
	}
	if pp.look.language == "zh-Hans" {
		assertStreamNear(t, "prompt copy button width", copy.Width, 56)
	} else if copyText.Cut {
		t.Error("English prompt copy label is clipped")
	}
	assertStreamNear(t, "prompt copy button horizontal padding", copy.Width-copyText.Width, 12)
	assertStreamNear(t, "prompt footer internal gap", timeText.Rect.X-copy.X-copy.Width, 8)
	// In both probes, .turn-user-foot ends flush with .turn-user, with 2 pt trailing padding.
	footWidth := copy.Width + 8 + timeText.Width + 2
	assertStreamNear(t, "prompt footer x", copy.X, bubble.X+bubble.Width-footWidth)
	// 01-sidebar-default-dark-stream.json and 03-tab-host-dark-stream.json:
	// .turn-user-foot y is .turn-user bottom plus the 4 pt column gap (118.5 and 110.3).
	assertStreamNear(t, "prompt footer gap below bubble", copy.Y-bubble.Y-bubble.Height, 4)
	assertStreamNear(t, "prompt copy button height", copy.Height, 22)
	assertStreamNear(t, "prompt time size", timeText.Size, 10.5)
	assertStreamNear(t, "prompt copy label size", copyText.Size, 11)
}

func assertStreamUserTab(pp *protoParity, dump protoDump) protoRect {
	t := pp.t
	t.Helper()
	var bubble protoRect
	for _, box := range dump.Boxes {
		if box.Radius == 12 && box.Color == protoColor(pp.h.app.agentTokens().borderSubtle) {
			bubble = box.Rect
			break
		}
	}
	if bubble.Width == 0 {
		t.Fatal("tab user bubble is missing")
	}
	// `.turn-user` in 03-tab-host-dark-stream.json has a single 20.28 pt line and
	// is 40.3 pt tall. The system font determines the hugging width in this host.
	assertStreamNear(t, "tab user bubble height", bubble.Height, 40.3)
	assertStreamNear(t, "tab user bubble right", bubble.X+bubble.Width, 1075.5)
	text := streamTextPrefix(t, dump, "为什么高并发")
	assertStreamNear(t, "tab user bubble line height", text.Rect.Height, 20.28)
	assertStreamNear(t, "tab user bubble left inset", text.Rect.X-bubble.X, 13)
	return bubble
}

func TestAgentStreamPrototypeContainerValues(t *testing.T) {
	for _, test := range []struct {
		name                                                    string
		layout                                                  agentLayout
		wantWidth, wantLeft, wantRight                          float32
		wantTop, wantRightPad, wantBottom, wantLeftPad, wantGap float32
	}{
		{"narrow", agentLayoutNarrow, 0, 0, 0, 14, 14, 26, 22, 18}, // Probe `.agent-stream` at 340px.
		{"medium", agentLayoutMedium, 0, 0, 0, 16, 20, 26, 28, 18}, // Probe `.agent-stream` at 600px.
		{"tab", agentLayoutTab, 820, 0, 0, 22, 32, 30, 36, 20},     // 30-standalone-880-dark-stream.json: comfortable .stream-inner cap.
		{"wide", agentLayoutWide, 840, 0, 0, 22, 32, 30, 36, 20},   // Probe `.stream-inner` at 1180px.
	} {
		t.Run(test.name, func(t *testing.T) {
			width, left, right := agentStreamBounds(test.layout)
			if width != test.wantWidth || left != test.wantLeft || right != test.wantRight {
				t.Fatalf("stream bounds = %g, %g, %g, want %g, %g, %g", width, left, right, test.wantWidth, test.wantLeft, test.wantRight)
			}
			top, rightPad, bottom, leftPad, gap := agentStreamSpacing(test.layout)
			if top != test.wantTop || rightPad != test.wantRightPad || bottom != test.wantBottom || leftPad != test.wantLeftPad || gap != test.wantGap {
				t.Fatalf("stream spacing = %g, %g, %g, %g, %g", top, rightPad, bottom, leftPad, gap)
			}
		})
	}
}

func agentStreamShow(pp *protoParity, conversation *agentConversation, host protoHost, size gfx.Size) {
	pp.t.Helper()
	pp.h.app.now = func() time.Time { return agentStreamClock }
	pp.show(conversation, host)
	pp.fit(conversation, host, size)
}

func TestAgentStreamPrototypeScene03(t *testing.T) {
	protoParityLooks(t, func(pp *protoParity) {
		conversation := agentStreamIdem(pp, false)
		agentStreamShow(pp, conversation, protoHostTab, gfx.Size{Width: 1314, Height: 860})
		pp.h.app.agentsView.railHidden = true
		conversation.list.ScrollTo(0, ui.ListStart)
		pp.frame()
		dump := pp.capture("stream-03-tab-host", conversation, protoHostTab)
		// 03-tab-host-dark-stream.json: .turn-user-wrap and .assistant-prose p x,
		// .stream-inner width, and the gap between .stream-inner>section rects.
		assertStreamGeometry(pp, dump, 235.5, 840, 20) // 03-tab-host-dark-stream.json: .stream-inner and section gap.
	})
}

func assertStreamGeometry(pp *protoParity, dump protoDump, columnX, contentWidth, turnGap float32) {
	t := pp.t
	t.Helper()
	lang := pp.h.app.language()
	var users []protoRect
	var footer protoRect
	for _, hit := range dump.Hits {
		switch {
		case hit.Role == "group" && hit.Label == i18n.Shared(lang, "desktop.agents.you"):
			users = append(users, hit.Rect)
		case hit.Role == "button" && hit.Label == i18n.Shared(lang, "desktop.agents.copyReply") && footer.Height == 0:
			footer = hit.Rect
		}
	}
	if len(users) < 2 || footer.Height == 0 {
		t.Fatalf("%s: expected two user rows and the first turn's footer, found %d user rows and footer %+v", dump.Scene, len(users), footer)
	}
	prose := streamTextPrefix(t, dump, "当前")
	assertStreamNear(t, "user turn left edge", users[0].X, columnX)       // Probe .turn-user-wrap x.
	assertStreamNear(t, "first assistant prose x", prose.Rect.X, columnX) // Probe .assistant-prose p x.
	for _, hit := range dump.Hits {
		if hit.Role == "group" && strings.HasPrefix(hit.Label, "当前") {
			assertStreamNear(t, "stream content width", hit.Rect.Width, contentWidth)
			break
		}
	}
	assertStreamNear(t, "between-turn gap", users[1].Y-footer.Y-footer.Height, turnGap)
}

func streamTextPrefix(t *testing.T, dump protoDump, prefix string) protoText {
	t.Helper()
	for _, candidate := range dump.Texts {
		if strings.HasPrefix(candidate.Text, prefix) {
			return candidate
		}
	}
	t.Fatalf("%s capture is missing text beginning %q", dump.Scene, prefix)
	return protoText{}
}

func assertStreamNear(t *testing.T, name string, got, want float32) {
	t.Helper()
	if math.Abs(float64(got-want)) > 1 {
		t.Errorf("%s = %.2f, want %.2f ±1 pt", name, got, want)
	}
}

func TestAgentStreamPrototypeScenes18And26(t *testing.T) {
	t.Run("18-conv-questions", func(t *testing.T) {
		protoParityLooks(t, func(pp *protoParity) {
			conversation := agentStreamHikari(pp)
			agentStreamShow(pp, conversation, protoHostSidebar, gfx.Size{Width: 420, Height: 896})
			dump := pp.capture("stream-18-conv-questions", conversation, protoHostSidebar)
			// 18-conv-questions-{dark,light}-stream.json: .stream-inner x=22 and w=377
			// when overflowing. The sidebar retains 384 pt when its content fits (scene 19).
			width := float32(384)
			if conversation.streamGutter {
				width = 377
			}
			assertStreamSceneColumn(pp, dump, 22, width, conversation.streamGutter) // 18-conv-questions-{dark,light}-stream.json: .stream-inner x=22, w=377 when overflowing, otherwise w=384.
		})
	})
	t.Run("26-tab-conv-questions", func(t *testing.T) {
		protoParityLooks(t, func(pp *protoParity) {
			conversation := agentStreamHikari(pp)
			agentStreamShow(pp, conversation, protoHostTab, gfx.Size{Width: 1314, Height: 860})
			pp.h.app.agentsView.railHidden = true
			pp.frame()
			conversation.list.ScrollTo(0, ui.ListStart)
			dump := pp.capture("stream-26-tab-conv-questions", conversation, protoHostTab)
			streamX := float32(239)
			if conversation.streamGutter {
				streamX = 235.5
			}
			assertStreamTabTurn(pp, dump, streamX, 22, 840) // 26-tab-conv-questions-dark-stream.json: .stream-inner and its 22 pt top inset.
		})
	})
}

func TestAgentStreamPrototypeScenes19And25(t *testing.T) {
	t.Run("19-conv-queue-working", func(t *testing.T) {
		protoParityLooks(t, func(pp *protoParity) {
			conversation := agentStreamQueue(pp)
			agentStreamShow(pp, conversation, protoHostSidebar, gfx.Size{Width: 420, Height: 896})
			dump := pp.capture("stream-19-conv-queue-working", conversation, protoHostSidebar)
			assertStreamSceneColumn(pp, dump, 22, 384, conversation.streamGutter) // 19-conv-queue-working-{dark,light}-stream.json: .stream-inner x and width.
			assertStreamFilePill(pp, dump)
		})
	})
	t.Run("25-tab-conv-queue", func(t *testing.T) {
		protoParityLooks(t, func(pp *protoParity) {
			conversation := agentStreamQueue(pp)
			agentStreamShow(pp, conversation, protoHostTab, gfx.Size{Width: 1314, Height: 860})
			pp.h.app.agentsView.railHidden = true
			pp.frame()
			conversation.list.ScrollTo(0, ui.ListStart)
			dump := pp.capture("stream-25-tab-conv-queue", conversation, protoHostTab)
			assertStreamTabTurn(pp, dump, 239, 22, 840) // 25-tab-conv-queue-dark-stream.json: .stream-inner and its 22 pt top inset.
		})
	})
}

func assertStreamFilePill(pp *protoParity, dump protoDump) {
	t := pp.t
	t.Helper()
	// 19-conv-queue-working-{dark,light}-stream.json: first .file-pill, x=75.5 and h=22.
	const name = "ReportExportRepository.java"
	for _, hit := range dump.Hits {
		if hit.Label != name {
			continue
		}
		if pp.look.language == "zh-Hans" {
			assertStreamNear(t, "file pill x", hit.Rect.X, 75.5)
		}
		assertStreamNear(t, "file pill height", hit.Rect.Height, 22)
		wantBorder, wantFill, wantInk := "rgb(47, 50, 56)", "rgb(43, 46, 51)", "rgb(225, 227, 232)"
		if pp.look.theme == "light" {
			wantBorder, wantFill, wantInk = "rgb(235, 238, 243)", "rgb(241, 243, 246)", "rgb(24, 26, 31)"
		}
		var border, fill bool
		for _, box := range dump.Boxes {
			if box.Color == wantBorder && box.Radius == 4 && box.Rect.Height == hit.Rect.Height && math.Abs(float64(box.Rect.X-hit.Rect.X)) <= 1 && math.Abs(float64(box.Rect.Y-hit.Rect.Y)) <= 1 {
				border = true
			}
			if box.Color == wantFill && box.Rect.Height == hit.Rect.Height-2 && math.Abs(float64(box.Rect.X-hit.Rect.X-1)) <= 1 && math.Abs(float64(box.Rect.Y-hit.Rect.Y-1)) <= 1 {
				fill = true
			}
		}
		if !border || !fill {
			t.Errorf("file pill border or fill missing (want %s and %s)", wantBorder, wantFill)
		}
		text := streamTextPrefix(t, dump, name)
		if text.Size != 11 || !text.Mono || text.Weight != "400" || text.Color != wantInk || text.Cut {
			t.Errorf("file pill name: %+v, want 11 pt regular mono, %s and no clipping", text, wantInk)
		}
		return
	}
	t.Fatal("scene 19 file pill is missing")
}

func TestAgentTranscriptScrollbarGutter(t *testing.T) {
	pp := newProtoParity(t, protoLooks[0], t.TempDir())
	conversation := agentStreamEmpty(pp)
	// Keep the viewport and conversation fixed, and triple the number of identical rows.
	text := strings.Repeat("One line with enough words to reach the prompt bubble width. ", 6)
	for turn := uint64(1); turn <= 6; turn++ {
		agentStreamBegin(conversation, turn, 25, text)
	}
	transcript := conversation.transcript
	tall := transcript.Entries
	short := tall[:len(tall)/3]
	transcript.Entries = short
	agentStreamShow(pp, conversation, protoHostSidebar, gfx.Size{Width: 420, Height: 896})
	for _, state := range []struct {
		name   string
		gutter bool
		width  float32
	}{{"fits", false, 384}, {"overflows", true, 377}, {"fits again", false, 384}} {
		t.Run(state.name, func(t *testing.T) {
			if state.gutter {
				transcript.Entries = tall
			} else {
				transcript.Entries = short
			}
			conversation.layRows()
			conversation.list.ScrollTo(0, ui.ListStart)
			for range 4 {
				pp.frame()
			}
			if conversation.streamGutter != state.gutter {
				t.Fatalf("stream gutter = %v, want %v (rows=%d scroll=%+v)", conversation.streamGutter, state.gutter, len(conversation.rows), conversation.transcriptBox.ScrollState())
			}
			dump := protoDumpOf(pp.h.driver.Snapshot(), pp.root(conversation, protoHostSidebar))
			assertStreamSceneColumn(pp, dump, 22, state.width, conversation.streamGutter)
		})
	}
}

func assertStreamSceneColumn(pp *protoParity, dump protoDump, columnX, contentWidth float32, gutter bool) {
	t := pp.t
	t.Helper()
	var viewport protoRect
	for _, hit := range dump.Hits {
		if hit.Role == "listbox" && hit.Label == i18n.Shared(pp.h.app.language(), "desktop.agents.transcript") {
			viewport = hit.Rect
		}
	}
	if viewport.Width == 0 {
		t.Fatalf("%s capture is missing the transcript viewport", dump.Scene)
	}
	assertStreamNear(t, "stream column x", viewport.X+22, columnX)
	streamGutter := float32(0)
	if gutter {
		streamGutter = 7
	}
	assertStreamNear(t, "stream column width", viewport.Width-22-14-streamGutter, contentWidth)
}

func TestAgentStreamPrototypeScenes21And22(t *testing.T) {
	t.Run("21-new-empty-conv", func(t *testing.T) {
		protoParityLooks(t, func(pp *protoParity) {
			conversation := agentStreamEmpty(pp)
			agentStreamShow(pp, conversation, protoHostSidebar, gfx.Size{Width: 420, Height: 896})
			dump := pp.capture("stream-21-new-empty-conv", conversation, protoHostSidebar)
			assertStreamEmptyColumn(pp, dump)                                  // 21-new-empty-conv-dark-stream.json: .stream-inner x=22, w=384.
			assertStreamSceneText(pp, dump, "New conversation", 10.75, 107.09) // 21-new-empty-conv-dark-stream.json: header title in .agent-header.
			assertStreamEmptyAgent(pp, dump, conversation.agent.DisplayName)
		})
	})
	t.Run("22-dormant-record", func(t *testing.T) {
		protoParityLooks(t, func(pp *protoParity) {
			conversation := agentStreamHistory(pp)
			agentStreamShow(pp, conversation, protoHostSidebar, gfx.Size{Width: 420, Height: 896})
			root := pp.root(conversation, protoHostSidebar)
			record := conversation.history
			record.agent, record.pluginID, record.agentID = conversation.agent.Key(), conversation.agent.PluginID, conversation.agent.AgentID
			pp.h.app.agentsView.history.record = record
			pp.h.app.agentsView.tab = agentsTabHistory
			pp.frame()
			base := filepath.Join(pp.out, "stream-22-dormant-record-"+pp.look.theme+"-"+pp.look.language)
			if err := pp.session.Screenshot(base + ".png"); err != nil {
				pp.t.Fatal(err)
			}
			dump := protoDumpOf(pp.h.driver.Snapshot(), root)
			assertStreamColumn(pp, dump, 22, 384) // 22-dormant-record-dark-stream.json: .stream-inner x and width.
		})
	})
}

func assertStreamEmptyColumn(pp *protoParity, dump protoDump) {
	t := pp.t
	t.Helper()
	var name protoRect
	var badge protoRect
	for _, text := range dump.Texts {
		if text.Text == pp.catalog[0].DisplayName && text.Rect.Y < 200 {
			name = text.Rect
		}
	}
	for _, box := range dump.Boxes {
		if box.Rect.Width == 28 && box.Rect.Height == 28 && box.Radius == 7 {
			badge = box.Rect
		}
	}
	if name.Width == 0 || badge.Width == 0 {
		t.Fatalf("%s: missing catalog-backed empty stream", dump.Scene)
	}
	// Scene 21 `.stream-inner` is x=22, w=384. Its 6 pt horizontal and 28 pt top padding
	// places the ready panel badge at x=28, y=82. This branch's header is 12.5 pt shorter.
	assertStreamNear(t, "empty stream x", badge.X-6, 22)
	assertStreamNear(t, "empty ready badge y", badge.Y, 82)
	assertStreamNear(t, "empty agent name x", name.X, 66)
	assertStreamNear(t, "empty agent name y", name.Y, 84.5)
}

func assertStreamEmptyAgent(pp *protoParity, dump protoDump, agentName string) {
	t := pp.t
	t.Helper()
	var name protoRect
	for _, text := range dump.Texts {
		if text.Text == agentName && text.Rect.Y < 200 {
			name = text.Rect
		}
	}
	if name.Width == 0 {
		t.Fatalf("%s: missing catalog-backed empty agent identity", dump.Scene)
	}
}

func assertStreamTabTurn(pp *protoParity, dump protoDump, columnX, turnY, width float32) {
	t := pp.t
	t.Helper()
	var user protoRect
	var viewport protoRect
	for _, hit := range dump.Hits {
		if hit.Role == "group" && hit.Label == i18n.Shared(pp.h.app.language(), "desktop.agents.you") {
			user = hit.Rect
		}
		if hit.Role == "listbox" && hit.Label == i18n.Shared(pp.h.app.language(), "desktop.agents.transcript") {
			viewport = hit.Rect
		}
	}
	if user.Width == 0 || viewport.Height == 0 {
		t.Fatalf("%s: missing tab stream prompt", dump.Scene)
	}
	assertStreamNear(t, "tab stream x", user.X, columnX)
	assertStreamNear(t, "tab stream top inset", user.Y-viewport.Y, turnY)
	assertStreamNear(t, "tab stream width", user.Width, width)
}

func assertStreamSceneText(pp *protoParity, dump protoDump, prefix string, y, width float32) {
	t := pp.t
	t.Helper()
	text := streamTextPrefix(t, dump, prefix)
	assertStreamNear(t, "scene text y", text.Rect.Y, y)
	assertStreamNear(t, "scene text width", text.Rect.Width, width)
}

func assertStreamColumn(pp *protoParity, dump protoDump, columnX, contentWidth float32) {
	t := pp.t
	t.Helper()
	var user protoRect
	var viewport protoRect
	for _, hit := range dump.Hits {
		if hit.Role == "listbox" {
			viewport = hit.Rect
		}
		if hit.Role == "group" && hit.Label == i18n.Shared(pp.h.app.language(), "desktop.agents.you") {
			user = hit.Rect
			break
		}
	}
	if user.Width == 0 {
		t.Fatalf("%s capture is missing the user turn", dump.Scene)
	}
	assertStreamNear(t, "stream column x", user.X, columnX)
	// The list viewport is the native equivalent of .agent-stream. Its browser-style content
	// width excludes the 22/14 pt stream padding; the native scrollbar gutter is separate.
	assertStreamNear(t, "record stream content width", viewport.Width-22-14, contentWidth)
}

func TestAgentStreamPrototypeScenes30And40(t *testing.T) {
	for _, width := range []int{340, 420, 600, 880, 1180} {
		width := width
		t.Run(fmt.Sprintf("30-standalone-%d", width), func(t *testing.T) {
			protoParityLooks(t, func(pp *protoParity) {
				conversation := agentStreamIdem(pp, false)
				size := gfx.Size{Width: float32(width - 2), Height: 886}
				agentStreamShow(pp, conversation, protoHostSidebar, size)
				conversation.list.ScrollTo(0, ui.ListStart)
				pp.frame()
				dump := pp.capture(fmt.Sprintf("stream-30-standalone-%d", width), conversation, protoHostSidebar)
				// Each dark-stream.json probe supplies .turn-user-wrap and .assistant-prose p x,
				// .stream-inner width, and the gap between .stream-inner>section rects.
				switch width {
				case 340:
					assertStreamGeometry(pp, dump, 22, 295, 18) // 30-standalone-340-dark-stream.json: .stream-inner and section gap.
				case 420:
					assertStreamGeometry(pp, dump, 22, 375, 18) // 30-standalone-420-dark-stream.json: .stream-inner and section gap.
				case 600:
					assertStreamGeometry(pp, dump, 28, 543, 18) // 30-standalone-600-dark-stream.json: .stream-inner and section gap.
				case 880:
					assertStreamGeometry(pp, dump, 36, 803, 20) // 30-standalone-880-dark-stream.json: .stream-inner and section gap.
				case 1180:
					assertStreamGeometry(pp, dump, 167.5, 840, 20) // 30-standalone-1180-dark-stream.json: .stream-inner and section gap.
				}
			})
		})
	}
	for _, position := range []struct {
		name string
		part float32
	}{{"0", 0}, {"0.5", 0.5}} {
		position := position
		t.Run("40-sidebar-scroll-"+position.name, func(t *testing.T) {
			protoParityLooks(t, func(pp *protoParity) {
				if pp.look.theme != "dark" {
					pp.t.Skip("the prototype specifies dark only for scene 40")
				}
				conversation := agentStreamIdem(pp, false)
				agentStreamShow(pp, conversation, protoHostSidebar, gfx.Size{Width: 420, Height: 896})
				area := conversation.transcriptBox
				state := area.ScrollState()
				state.ScrollTo(position.part * state.Max())
				pp.frame()
				pp.capture("stream-40-sidebar-scroll-"+position.name, conversation, protoHostSidebar)
			})
		})
	}
}
