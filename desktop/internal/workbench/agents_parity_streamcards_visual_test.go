//go:build vivahead && lithevisual

package workbench

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func TestAgentStreamCardsPrototypeDiff(t *testing.T) {
	protoParityLooks(t, func(pp *protoParity) {
		conversation := agentStreamCardsScene(pp)
		agentStreamShow(pp, conversation, protoHostSidebar, gfx.Size{Width: 420, Height: 896})
		serial := conversation.transcript.ToolCall(2, "e-guard").Serial
		streamCardsScrollToDiff(conversation, serial)
		dump := pp.capture("stream2-01-diff", conversation, protoHostSidebar)
		var filename protoText
		var card, header protoRect
		var badge protoBox
		var hunk protoText
		var hunkBar protoBox
		var addedCount, removedCount protoText
		var firstLineNumber protoText
		for _, text := range dump.Texts {
			if text.Text != "IdempotencyGuard.java" || text.Size != 11.5 || !text.Mono || text.Rect.Y < 100 {
				continue
			}
			filename = text
			break
		}
		for _, shape := range dump.Shapes {
			if filename.Size > 0 && shape.Rect.Width > 300 && shape.Rect.Width < 400 && shape.Rect.Y <= filename.Rect.Y && shape.Rect.Y+shape.Rect.Height >= filename.Rect.Y+filename.Rect.Height {
				if card.Width == 0 || shape.Rect.Height > card.Height {
					card = shape.Rect
				}
			}
		}
		for _, shape := range dump.Shapes {
			if card.Width > 0 && shape.Rect.Width > 300 && shape.Rect.Height == 35 && shape.Rect.Y <= filename.Rect.Y && shape.Rect.Y+shape.Rect.Height >= filename.Rect.Y+filename.Rect.Height {
				header = shape.Rect
			}
		}
		card.X--
		card.Y--
		for _, box := range dump.Boxes {
			if box.Rect.Width == 15 && box.Rect.Height == 15 && box.Rect.Y > card.Y && box.Rect.Y < card.Y+header.Height && box.Rect.X < filename.Rect.X {
				if badge.Rect.Width == 0 {
					badge = box
				}
			}
		}
		for _, text := range dump.Texts {
			if strings.HasPrefix(text.Text, "@@ -20,8") && text.Size == 10.5 {
				hunk = text
			}
			if filename.Size > 0 && text.Text == "+38" && text.Size == 11 && text.Rect.Y > filename.Rect.Y-5 && text.Rect.Y < filename.Rect.Y+20 {
				addedCount = text
			}
			if filename.Size > 0 && text.Text == "-6" && text.Size == 11 && text.Rect.Y > filename.Rect.Y-5 && text.Rect.Y < filename.Rect.Y+20 {
				removedCount = text
			}
		}
		for _, box := range dump.Boxes {
			if box.Rect.Y >= hunk.Rect.Y && box.Rect.Y < hunk.Rect.Y+25 && box.Rect.X >= card.X && box.Rect.X+box.Rect.Width <= card.X+card.Width && box.Rect.Height > 20 {
				hunkBar = box
			}
		}
		var numberRule protoBox
		for _, box := range dump.Boxes {
			if box.Rect.Width == 1 && box.Rect.Height >= 17.5 && box.Rect.Height <= 18 && box.Rect.Y >= hunk.Rect.Y+20 && box.Rect.Y < hunk.Rect.Y+30 && box.Rect.X < card.X+40 {
				numberRule = box
			}
		}
		var firstHunkNumbers []protoText
		for _, text := range dump.Texts {
			if (text.Text == "20" || text.Text == "21" || text.Text == "22" || text.Text == "23") && text.Mono && text.Size == 11.5 && text.Rect.Y > hunk.Rect.Y+20 && text.Rect.Y < hunk.Rect.Y+120 {
				firstHunkNumbers = append(firstHunkNumbers, text)
			}
		}
		slices.SortFunc(firstHunkNumbers, func(left, right protoText) int {
			if left.Rect.Y < right.Rect.Y {
				return -1
			}
			if left.Rect.Y > right.Rect.Y {
				return 1
			}
			return 0
		})
		if len(firstHunkNumbers) > 0 {
			firstLineNumber = firstHunkNumbers[0]
		}
		if filename.Text == "" || hunk.Text == "" || addedCount.Text == "" || removedCount.Text == "" || card.Width == 0 || header.Height == 0 {
			t.Fatalf("%s: missing diff card geometry filename=%+v hunk=%+v card=%+v header=%+v", dump.Scene, filename, hunk, card, header)
		}
		assertStreamNear(t, "header height", header.Height, 35)        // Probe 01-diff-sidebar-420-dark-stream2.json `.diff-header`.
		assertStreamNear(t, "badge x offset", badge.Rect.X-card.X, 28) // Probe 01-diff-sidebar-420-dark-stream2.json `.file-badge`.
		assertStreamNear(t, "badge width", badge.Rect.Width, 15)
		assertStreamNear(t, "badge height", badge.Rect.Height, 15)
		assertStreamNear(t, "filename x offset", filename.Rect.X-card.X, 49)                                   // Probe 01-diff-sidebar-420-dark-stream2.json `.diff-filename`.
		assertStreamNear(t, "added count x", addedCount.Rect.X, filename.Rect.X+filename.Rect.Width+6)         // Probe `.diff-stats`.
		assertStreamNear(t, "deleted count x", removedCount.Rect.X, addedCount.Rect.X+addedCount.Rect.Width+4) // Probe `.diff-stats`.
		assertStreamNear(t, "diff hunk text y", hunk.Rect.Y-card.Y, 39)
		if hunkBar.Rect.Width == 0 {
			t.Fatal("diff hunk fill missing")
		}
		assertStreamNear(t, "hunk bar x offset", hunkBar.Rect.X-card.X, 1) // Probe 01-diff-sidebar-420-dark-stream2.json `.diff-hunk-bar`.
		assertStreamNear(t, "hunk bar y offset", hunkBar.Rect.Y-card.Y, 36)
		assertStreamNear(t, "hunk bar width", hunkBar.Rect.Width, card.Width-2)
		assertStreamNear(t, "hunk bar height", hunkBar.Rect.Height, 23.2)
		assertStreamNear(t, "first unified row top", firstLineNumber.Rect.Y-card.Y, 59.2) // Probe 01-diff-sidebar-420-dark-stream2.json `.diff-unified tr`.
		if len(firstHunkNumbers) < 5 {
			t.Fatalf("first hunk has %d line number texts, want 5", len(firstHunkNumbers))
		}
		for index := 1; index < 5; index++ {
			assertStreamNear(t, fmt.Sprintf("unified row pitch %d", index), firstHunkNumbers[index].Rect.Y-firstHunkNumbers[index-1].Rect.Y, 17.7) // Probe 01-diff-sidebar-420-dark-stream2.json `.diff-unified .ln`.
		}
		assertStreamNear(t, "line number right rule offset", numberRule.Rect.X-card.X, 27.3) // Probe 01-diff-sidebar-420-dark-stream2.json `.diff-unified .ln` including 1pt rule.
		if filename.Weight != "500" || !filename.Mono || filename.Cut {
			t.Errorf("diff filename = %+v", filename)
		}
		var longestCode protoText
		for _, text := range dump.Texts {
			if strings.Contains(text.Text, `PREFIX = "idem:order:"`) && text.Rect.Y > hunk.Rect.Y && text.Rect.Y < hunk.Rect.Y+120 {
				longestCode = text
				break
			}
		}
		if longestCode.Text == "" {
			t.Fatal("longest unified diff line missing")
		}
		assertStreamNear(t, "longest unified code box width equals measured text width", longestCode.Rect.Width, longestCode.Width) // Native capture measurement; the box and glyph width both measured 369pt.
		assertStreamNear(t, "prefix code text x offset", longestCode.Rect.X-card.X, 46.7)                                           // Probe `.diff-unified .sig` and CSS 1016 in 01-diff-sidebar-420-dark-stream2.json.
		if longestCode.Cut {
			t.Errorf("longest unified line is clipped: %+v", longestCode)
		}
		if strings.Count(longestCode.Text, "\n") != 0 {
			t.Errorf("longest unified line wrapped: %+v", longestCode)
		}
		if hunk.Size != 10.5 || hunk.Weight != "400" || !hunk.Mono {
			t.Errorf("diff hunk = %+v", hunk)
		}
		if addedCount.Color != protoColor(pp.h.app.agentTokens().successText) || removedCount.Color != protoColor(pp.h.app.agentTokens().dangerText) {
			t.Errorf("stats colors = %q / %q", addedCount.Color, removedCount.Color)
		}
		streamCardsAssertChangedFilesAndFooter(t, dump, pp.h.app.language())

		for _, hit := range dump.Hits {
			if hit.Label == i18n.Shared(pp.h.app.language(), "desktop.agents.stream2.diffToggle") && hit.Rect.Y > card.Y && hit.Rect.Y < card.Y+header.Height {
				if err := pp.h.driver.Click(dump.Root.X+hit.Rect.X+hit.Rect.Width/2, dump.Root.Y+hit.Rect.Y+hit.Rect.Height/2); err != nil {
					t.Fatal(err)
				}
				pp.frame()
				if len(conversation.diffCollapsed) == 0 || !conversation.diffCollapsed[serial] {
					t.Fatal("diff header click did not fold the card")
				}
				collapsedDump := pp.capture("stream2-01-diff-collapsed", conversation, protoHostSidebar)
				var collapsedCard protoRect
				for _, shape := range collapsedDump.Shapes {
					if shape.Rect.Width > 350 && shape.Rect.Width < 400 && shape.Rect.Height > 36 && shape.Rect.Height < 38 && shape.Rect.Y > 150 && shape.Rect.Y < 250 {
						collapsedCard = shape.Rect
					}
				}
				assertStreamNear(t, "collapsed card height", collapsedCard.Height, 37) // Probe 01-diff-sidebar-420-dark-stream2.json `.diff-card.collapsed`.
				for _, text := range collapsedDump.Texts {
					if strings.HasPrefix(text.Text, "@@ -20,8") {
						t.Fatal("collapsed diff card still shows its hunk body")
					}
				}
				delete(conversation.diffCollapsed, serial)
				pp.frame()
				if conversation.diffCollapsed[serial] {
					t.Fatal("diff card remained collapsed after restoring expanded state")
				}
				break
			}
		}
		if conversation.diffCollapsed[serial] {
			t.Fatal("diff card remained collapsed after restoring expanded state")
		}
		if conversation.expandedDiff[serial] {
			t.Fatal("diff-card state altered permission preview state")
		}
		conversation.expandedDiff[serial] = true
		conversation.diffCollapsed[serial] = false
		pp.frame()
		if !conversation.expandedDiff[serial] {
			t.Fatal("permission preview state was not preserved")
		}
	})
}

func streamCardsAssertChangedFilesAndFooter(t *testing.T, dump protoDump, language i18n.Language) {
	t.Helper()
	paths := []string{
		"order-service/src/main/java/com/acme/order/idempotency/IdempotencyGuard.java",
		"order-service/src/main/java/com/acme/order/OrderCheckoutService.java",
		"order-service/src/test/java/com/acme/order/OrderCheckoutServiceTest.java",
	}
	var card protoRect
	for _, box := range dump.Boxes {
		if box.Rect.Width > 370 && box.Rect.Height > 120 && box.Radius == agentRadiusMD {
			card = box.Rect
			break
		}
	}
	if card.Width == 0 {
		t.Fatal("changed-files card fill missing")
	}
	assertStreamNear(t, "changed-files card width", card.Width, 377) // Probe `.changed-summary-card`, 01-diff-sidebar-420-dark-stream2.json.
	assertStreamNear(t, "changed-files card height", card.Height, 124.8)
	var rows []protoHit
	for _, path := range paths {
		found := false
		for _, hit := range dump.Hits {
			if hit.Label == path {
				rows = append(rows, hit)
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("changed-files row hit missing for %q", path)
		}
	}
	for index, row := range rows {
		assertStreamNear(t, fmt.Sprintf("changed-files row %d x offset", index), row.Rect.X-card.X, 1) // Probe `.changed-summary-row`, 01-diff-sidebar-420-dark-stream2.json.
		assertStreamNear(t, fmt.Sprintf("changed-files row %d y offset", index), row.Rect.Y-card.Y, 36+29.25*float32(index))
		assertStreamNear(t, fmt.Sprintf("changed-files row %d width", index), row.Rect.Width, 375)
		assertStreamNear(t, fmt.Sprintf("changed-files row %d height", index), row.Rect.Height, 29.25)
		var badge, pathText protoRect
		for _, box := range dump.Boxes {
			if box.Rect.Width == 15 && box.Rect.Height == 15 && box.Rect.Y+box.Rect.Height/2 >= row.Rect.Y && box.Rect.Y+box.Rect.Height/2 <= row.Rect.Y+row.Rect.Height {
				badge = box.Rect
				break
			}
		}
		for _, text := range dump.Texts {
			if strings.Contains(text.Text, "order-service/src/") && text.Rect.Y >= row.Rect.Y && text.Rect.Y < row.Rect.Y+row.Rect.Height {
				pathText = text.Rect
				break
			}
		}
		if badge.Width == 0 || pathText.Width == 0 {
			t.Fatalf("changed-files row %d badge/path missing", index)
		}
		assertStreamNear(t, fmt.Sprintf("changed-files row %d badge x", index), badge.X-row.Rect.X, 10)
		assertStreamNear(t, fmt.Sprintf("changed-files row %d path x", index), pathText.X-row.Rect.X, 31)
	}
	copyLabel := i18n.Shared(language, "desktop.agents.copyReply")
	regenLabel := i18n.Shared(language, "desktop.agents.stream2.regenerateAction")
	var copyHit, regenHit protoHit
	var copyText protoText
	for _, hit := range dump.Hits {
		if hit.Label == copyLabel && hit.Rect.Y > card.Y+card.Height {
			copyHit = hit
		}
		if hit.Label == regenLabel && hit.Rect.Y > card.Y+card.Height {
			regenHit = hit
		}
	}
	for _, text := range dump.Texts {
		if text.Text == copyLabel && copyHit.Rect.Y > 0 && text.Rect.Y >= copyHit.Rect.Y && text.Rect.Y < copyHit.Rect.Y+copyHit.Rect.Height {
			copyText = text
		}
	}
	if copyHit.Rect.Height == 0 || regenHit.Rect.Height == 0 {
		t.Fatalf("turn footer actions missing copy=%+v regenerate=%+v", copyHit, regenHit)
	}
	assertStreamNear(t, "copy action height", copyHit.Rect.Height, 22) // Probe `.foot-action`, 01-diff-sidebar-420-footer-dark-stream2.json.
	assertStreamNear(t, "copy label inset", copyText.Rect.X-copyHit.Rect.X, 6)
	assertStreamNear(t, "regenerate action gap", regenHit.Rect.X-(copyHit.Rect.X+copyHit.Rect.Width), 4)
	var footer protoRect
	for _, box := range dump.Boxes {
		if box.Rect.Width > 370 && box.Rect.Height == 24 && box.Rect.Y > card.Y+card.Height && box.Rect.Y < card.Y+card.Height+30 {
			footer = box.Rect
		}
	}
	if footer.Height == 0 {
		// The footer row has no fill primitive, so its action hit is its measured top edge.
		footer.Y, footer.Height = copyHit.Rect.Y, 24
	}
	assertStreamNear(t, "turn footer top gap", footer.Y-(card.Y+card.Height), 9) // Probe `.turn-footer`, footer probe `01-diff-sidebar-420-footer-dark-stream2.json`.
}

func streamCardsScrollToDiff(conversation *agentConversation, serial uint64) {
	for i, row := range conversation.rows {
		if row.kind == agentRowTool && conversation.transcript.Entries[row.entry].Serial == serial {
			conversation.list.ScrollTo(i, ui.ListStart)
			return
		}
	}
}

func TestAgentStreamCardsPrototypeDiffWidths(t *testing.T) {
	protoParityLooks(t, func(pp *protoParity) {
		for _, width := range []float32{340, 420, 600, 880, 1180} {
			conversation := agentStreamCardsScene(pp)
			size := gfx.Size{Width: width - 2, Height: 886}
			host := protoHostSidebar
			agentStreamShow(pp, conversation, host, size)
			for i, row := range conversation.rows {
				if row.kind == agentRowTool && conversation.transcript.Entries[row.entry].Serial == conversation.transcript.ToolCall(2, "e-guard").Serial {
					conversation.list.ScrollTo(i, ui.ListStart)
					break
				}
			}
			dump := pp.capture(fmt.Sprintf("stream2-30-diff-%g", width), conversation, host)
			hasMode := false
			for _, text := range dump.Texts {
				if text.Text == "Unified" || text.Text == "统一" {
					hasMode = true
				}
			}
			wantMode := width >= 740 // Scene 30 probes and prototype CSS 1576 switch to split at 740px.
			if hasMode != wantMode {
				t.Errorf("native width %g diff mode controls present = %v, want %v", width, hasMode, wantMode)
			}
			if width == 880 {
				serial := conversation.transcript.ToolCall(2, "e-guard").Serial
				var modeBox protoBox
				var leftCode, rightNumber, wrappedRow protoRect
				var tryLock protoText
				for _, box := range dump.Boxes {
					if box.Rect.Width > 60 && box.Rect.Width < 100 && box.Rect.Height == 23 && box.Radius == 5 {
						modeBox = box
					}
				}
				for _, box := range dump.Boxes {
					if box.Rect.Width == 1 && box.Rect.X > 450 && box.Rect.Y > 150 && box.Rect.Y < 230 && box.Rect.Height >= 17.5 {
						rightNumber = protoRect{X: box.Rect.X - 31, Y: box.Rect.Y, Width: 32, Height: box.Rect.Height}
					}
					if box.Rect.Width > 350 && box.Rect.Height > 30 && box.Rect.Y > 190 && box.Rect.Y < 230 {
						wrappedRow = box.Rect
					}
				}
				for _, text := range dump.Texts {
					if strings.Contains(text.Text, "tryLock") && text.Rect.Y > 170 && text.Rect.Y < 240 {
						tryLock = text
					}
					if strings.Contains(text.Text, "public class IdempotencyGuard") && text.Rect.X < 200 && text.Rect.Y > 160 && text.Rect.Y < 200 {
						leftCode = text.Rect
					}
				}
				if modeBox.Rect.Width == 0 || tryLock.Text == "" || leftCode.Width == 0 || rightNumber.Width == 0 || wrappedRow.Height == 0 {
					t.Fatalf("880 split geometry missing mode=%+v leftCode=%+v rightNumber=%+v row=%+v tryLock=%+v", modeBox, leftCode, rightNumber, wrappedRow, tryLock)
				}
				if pp.look.language == "zh-Hans" {
					assertStreamNear(t, "wide mode toggle width", modeBox.Rect.Width, 70) // Probe 01-diff-standalone-880-dark-stream2.json `.diff-mode-toggle`.
				}
				assertStreamNear(t, "wide mode toggle height", modeBox.Rect.Height, 23)                                       // Probe 01-diff-standalone-880-dark-stream2.json `.diff-mode-toggle`.
				assertStreamNear(t, "split number cell width", rightNumber.Width, 32)                                         // Probe 01-diff-standalone-880-dark-stream2.json `.diff-split .ln`.
				assertStreamNear(t, "right number cell begins at left code edge", rightNumber.X, leftCode.X+leftCode.Width+7) // Probe 01-diff-standalone-880-dark-stream2.json `.split-mid` and cell padding.
				assertStreamNear(t, "wrapped tryLock row height", wrappedRow.Height, 35.4)                                    // Probe 01-diff-standalone-880-dark-stream2.json `.diff-split tr`.
				for _, hit := range dump.Hits {
					if hit.Label == i18n.Shared(pp.h.app.language(), "desktop.agents.diff.unified") {
						if err := pp.h.driver.Click(dump.Root.X+hit.Rect.X+hit.Rect.Width/2, dump.Root.Y+hit.Rect.Y+hit.Rect.Height/2); err != nil {
							t.Fatal(err)
						}
						pp.frame()
						if conversation.diffCollapsed[serial] || !conversation.diffUnified[serial] {
							t.Fatal("unified mode click changed collapse state or failed to select unified mode")
						}
						return
					}
				}
				t.Fatal("unified mode button missing at 880px")
			}
		}
	})
}

func TestAgentStreamCardsPrototypeNavigatorAndScroll(t *testing.T) {
	for _, position := range []struct {
		name string
		part float32
	}{{"0", 0}, {"0.5", 0.5}} {
		position := position
		t.Run(position.name, func(t *testing.T) {
			protoParityLooks(t, func(pp *protoParity) {
				if pp.look.theme != "dark" {
					pp.t.Skip("scene 40 specifies dark theme")
				}
				conversation := agentStreamIdem(pp, false)
				agentStreamShow(pp, conversation, protoHostSidebar, gfx.Size{Width: 420, Height: 896})
				state := conversation.transcriptBox.ScrollState()
				state.ScrollTo(position.part * state.Max())
				pp.frame()
				dump := pp.capture("stream2-40-scroll-"+position.name, conversation, protoHostSidebar)
				var navigator, pill protoHit
				for _, hit := range dump.Hits {
					if hit.Label == i18n.Shared(pp.h.app.language(), "desktop.agents.scrollToEnd") {
						pill = hit
					}
					if hit.Role == "button" && strings.Contains(hit.Label, "为什么高并发重试") {
						navigator = hit
					}
				}
				if pill.Label == "" {
					t.Fatal("scroll pill missing at scroll fraction 0.5")
				}
				if pill.Label != "" {
					assertStreamNear(t, "scroll pill width", pill.Rect.Width, 28) // Scene 40 `.scroll-bottom-btn` probe.
					assertStreamNear(t, "scroll pill height", pill.Rect.Height, 28)
					area := conversation.transcriptBox.Rect()
					area.X -= dump.Root.X
					area.Y -= dump.Root.Y
					assertStreamNear(t, "scroll pill right inset", area.X+area.Width-(pill.Rect.X+pill.Rect.Width), 16)    // Probe 40-sidebar-scroll-0.5-dark-stream.json `.scroll-bottom-btn`.
					assertStreamNear(t, "scroll pill bottom inset", area.Y+area.Height-(pill.Rect.Y+pill.Rect.Height), 12) // Probe 40-sidebar-scroll-0.5-dark-stream.json `.scroll-bottom-btn`.
					if position.part > 0 {
						if err := pp.h.driver.Move(pill.Rect.X+dump.Root.X+14, pill.Rect.Y+dump.Root.Y+14); err != nil {
							t.Fatal(err)
						}
						hoverDump := pp.capture("stream2-40-scroll-hover", conversation, protoHostSidebar)
						var border, fill protoBox
						for _, box := range hoverDump.Boxes {
							if box.Kind == "rect" && box.Rect == pill.Rect && box.Radius == 14 {
								border = box
							}
							if box.Rect.X == pill.Rect.X+1 && box.Rect.Y == pill.Rect.Y+1 && box.Rect.Width == 26 && box.Rect.Height == 26 {
								fill = box
							}
						}
						if border.Color != protoColor(pp.h.app.agentTokens().accent) {
							t.Errorf("hover scroll border = %q, want accent %q", border.Color, protoColor(pp.h.app.agentTokens().accent))
						}
						if fill.Color != protoColor(pp.h.app.agentTokens().popover) {
							t.Errorf("hover scroll fill = %q, want popover %q", fill.Color, protoColor(pp.h.app.agentTokens().popover))
						}
					}
				}
				if navigator.Label == "" {
					t.Fatal("prompt navigator button missing")
				}
				navTop, navBottom := navigator.Rect.Y, navigator.Rect.Y+navigator.Rect.Height
				for _, hit := range dump.Hits {
					if hit.Role == "button" && hit.Rect.X >= 8 && hit.Rect.X <= 15 && hit.Rect.Width <= 14 {
						navTop = min(navTop, hit.Rect.Y)
						navBottom = max(navBottom, hit.Rect.Y+hit.Rect.Height)
					}
				}
				area := conversation.transcriptBox.Rect()
				assertStreamNear(t, "prompt navigator group center", (navTop+navBottom)/2+dump.Root.Y, area.Y+area.Height/2) // Probe `.prompt-nav`, CSS 675.
				var firstDot protoHit
				var currentDot protoHit
				for _, hit := range dump.Hits {
					if hit.Role == "button" && hit.Rect.Width == 6 && hit.Rect.Height == 6 && hit.Rect.X >= 8 && hit.Rect.X <= 15 {
						firstDot = hit
					}
					if hit.Role == "button" && hit.Rect.Width == 6 && hit.Rect.Height == 14 && hit.Rect.X >= 8 && hit.Rect.X <= 15 {
						currentDot = hit
					}
				}
				if firstDot.Label == "" {
					t.Fatal("first navigator dot missing")
				}
				if position.part == 0 {
					assertStreamNear(t, "first navigator dot width", firstDot.Rect.Width, 6) // Probe 40-sidebar-scroll-0.5-dark-stream.json `.prompt-dot-wrap`.
					assertStreamNear(t, "first navigator dot height", firstDot.Rect.Height, 6)
					if currentDot.Label == "" {
						t.Fatal("current navigator dot missing")
					}
					assertStreamNear(t, "current navigator dot width", currentDot.Rect.Width, 6)
					assertStreamNear(t, "current navigator dot height", currentDot.Rect.Height, 14) // Probe `.prompt-dot-wrap`, scene 40 dark.
				}
				for _, box := range dump.Boxes {
					if box.Rect == firstDot.Rect && box.Radius == 3 {
						if box.Color != protoColor(pp.h.app.agentTokens().borderStrong) {
							t.Errorf("first navigator dot color = %q, want borderStrong %q", box.Color, protoColor(pp.h.app.agentTokens().borderStrong))
						}
					}
					if box.Rect.X == navigator.Rect.X && box.Rect.Width == 6 && box.Rect.Height == 14 && box.Radius == 3 {
						if box.Color != protoColor(pp.h.app.agentTokens().accent) {
							t.Errorf("current navigator dot color = %q, want accent %q", box.Color, protoColor(pp.h.app.agentTokens().accent))
						}
					}
				}
				if err := pp.h.driver.Move(firstDot.Rect.X+dump.Root.X+3, firstDot.Rect.Y+dump.Root.Y+3); err != nil {
					t.Fatal(err)
				}
				preview := pp.capture("stream2-40-prompt-preview", conversation, protoHostSidebar)
				previewFound := false
				for _, box := range preview.Boxes {
					if box.Rect.Width >= 239 && box.Rect.Width <= 241 && box.Radius == agentRadiusMD {
						previewFound = true
						assertStreamNear(t, "navigator preview width", box.Rect.Width, 240) // Probe `.prompt-dot-preview`, prototype CSS 692.
					}
				}
				if !previewFound {
					t.Error("prompt navigator preview card width 240 missing")
				}
			})
		})
	}
}
