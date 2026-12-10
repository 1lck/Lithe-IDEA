//go:build vivahead && lithevisual

package workbench

import (
	"math"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestAgentDockPopPrototypeValues(t *testing.T) {
	for _, scene := range []struct {
		name string
		size gfx.Size
	}{
		{"11-trigger-at", gfx.Size{Width: 420, Height: 896}},
		{"12-trigger-slash", gfx.Size{Width: 420, Height: 896}},
		{"13-trigger-dollar", gfx.Size{Width: 420, Height: 896}},
		{"14-perm-mode-popup", gfx.Size{Width: 420, Height: 896}},
		{"15-model-popup", gfx.Size{Width: 420, Height: 896}},
		{"16-usage-ctx-popup", gfx.Size{Width: 420, Height: 896}},
		{"17-usage-rate-popup", gfx.Size{Width: 420, Height: 896}},
		{"22-dormant-record", gfx.Size{Width: 420, Height: 896}},
	} {
		t.Run(scene.name, func(t *testing.T) {
			protoParityLooks(t, func(pp *protoParity) {
				conv := dockPopFixture(pp, scene.name)
				pp.show(conv, protoHostSidebar)
				switch scene.name {
				case "11-trigger-at":
					dockPopOpenFiles(pp)
					agentDockTrigger(pp, conv, "file")
				case "12-trigger-slash":
					agentDockTrigger(pp, conv, "command")
				case "13-trigger-dollar":
					agentDockTrigger(pp, conv, "resource")
				case "14-perm-mode-popup":
					conv.settingsOpen, conv.settingsFrom, conv.settingsPage = true, "mode", "mode"
				case "15-model-popup":
					conv.settingsOpen, conv.settingsFrom = true, "settings"
				}
				pp.fit(conv, protoHostSidebar, scene.size)
				dump := pp.capture("dock2-"+scene.name, conv, protoHostSidebar)
				if scene.name >= "11-trigger-at" && scene.name <= "13-trigger-dollar" {
					assertDockTriggerValues(t, dump, pp.look.theme, scene.name)
				}
				if dump.Language == "en" {
					for _, text := range dump.Texts {
						if text.Cut {
							t.Errorf("%s contains cut English text %q", scene.name, text.Text)
						}
					}
				}
			})
		})
	}
}

func assertDockTriggerValues(t *testing.T, dump protoDump, theme, scene string) {
	t.Helper()
	probe := scene + "-" + theme + "-dock.json"
	popup := findDockBox(dump, func(box protoBox) bool { return box.Kind == "rect" && closeDock(box.Rect.Width, 326) })
	if popup == nil {
		t.Fatalf("%s: probe %s #trigger-popup width 326px; no native 326pt popup surface", scene, probe)
	}
	// Probe files 11-trigger-at-{dark,light}-dock.json, #trigger-popup rect and style.
	wantFill := "rgb(42, 45, 51)"
	wantBorder := "rgb(75, 79, 90)"
	if theme == "light" {
		wantFill, wantBorder = "rgb(255, 255, 255)", "rgb(200, 205, 216)"
	}
	if popup.Color != wantBorder {
		t.Errorf("%s #trigger-popup border: got %s want %s", scene, popup.Color, wantBorder)
	}
	inner := findDockBox(dump, func(box protoBox) bool {
		return box.Kind == "rect" && closeDock(box.Rect.Width, 324) && closeDock(box.Rect.Height, 217)
	})
	if inner == nil || inner.Color != wantFill {
		t.Errorf("%s #trigger-popup fill: got %#v want %s", scene, inner, wantFill)
	}
	// Probe file 11-trigger-at-dark-dock.json, .pop-head rect and computed 10.5px/600 text.
	heading := findDockText(dump, func(text protoText) bool { return text.Text == triggerTitle(scene, dump.Language) })
	if heading == nil || !closeDock(heading.Size, 10.5) || heading.Weight != "600" {
		t.Errorf("%s .pop-head typography: got %#v", scene, heading)
	}
	// Probe files 11-trigger-at-dark-dock.json, .pop-item first row rect 314x43.5 and padding 7px 8px.
	candidate := "OrderCheckoutService.java"
	if scene == "12-trigger-slash" {
		candidate = "/review"
	}
	if scene == "13-trigger-dollar" {
		candidate = "$check-changes"
	}
	first := findDockHit(dump, candidate)
	if first == nil || !closeDock(first.Rect.Width, 312) || !closeDock(first.Rect.Height, 43.5) {
		t.Errorf("%s .pop-item first row: got %#v", scene, first)
	}
	// Probe file 11-trigger-at-dark-dock.json, .pop-item-title 12px/500 and .pop-item-sub 11px/400.
	name := findDockText(dump, func(text protoText) bool { return text.Text == candidate })
	if name == nil || !closeDock(name.Size, 12) || name.Weight != "500" {
		t.Errorf("%s .pop-item-title typography: got %#v", scene, name)
	}
	if scene == "11-trigger-at" {
		description := findDockText(dump, func(text protoText) bool { return strings.Contains(text.Text, "order-service/.../order") })
		wantDescription := "order-service/.../order · 已打开"
		if dump.Language == "en" {
			wantDescription = "order-service/.../order · Open"
		}
		description = findDockText(dump, func(text protoText) bool { return text.Text == wantDescription })
		if description == nil || !closeDock(description.Size, 11) || description.Weight != "400" {
			t.Errorf(".pop-item-sub from probe %s: got %#v, want %q", probe, description, wantDescription)
		}
		// prototype.html 4741–4753 and probe 11-trigger-at-dark-dock.json show a single .pop-head before the first candidate, with no section heading rows.
		firstCandidateY := first.Rect.Y
		candidateSubY := description.Rect.Y
		firstCandidateY = name.Rect.Y
		headerTexts := 0
		for _, text := range dump.Texts {
			if text.Text == triggerTitle(scene, dump.Language) || text.Text == "↑↓ · ↩/Tab · Esc" {
				headerTexts++
			}
		}
		candidateHits := 0
		for _, hit := range dump.Hits {
			if hit.Label == "OrderCheckoutService.java" || hit.Label == "IdempotencyGuard.java" || hit.Label == "OrderCheckoutServiceTest.java" || hit.Label == "ReportExportRepository.java" {
				candidateHits++
			}
		}
		if heading == nil || headerTexts != 2 || firstCandidateY <= heading.Rect.Y+heading.Rect.Height || candidateSubY <= firstCandidateY || candidateHits != 4 {
			t.Errorf("one .pop-head must be followed directly by the first of four flat candidates, found %d header texts and %d candidate rows", headerTexts, candidateHits)
		}
	}
}

func triggerTitle(scene, language string) string {
	if language == "en" {
		switch scene {
		case "11-trigger-at":
			return "@ Files and selections"
		case "12-trigger-slash":
			return "/ Commands"
		default:
			return "$ Skills and MCP tools"
		}
	}
	switch scene {
	case "11-trigger-at":
		if scene == "11-trigger-at" {
			return "@ 引用文件与选区"
		}
		if scene == "12-trigger-slash" {
			return "/ 快捷指令"
		}
		return "$ 技能与 MCP 工具"
	case "12-trigger-slash":
		return "/ 快捷指令"
	default:
		return "$ 技能与 MCP 工具"
	}
}

func findDockBox(dump protoDump, match func(protoBox) bool) *protoBox {
	for i := range dump.Boxes {
		if match(dump.Boxes[i]) {
			return &dump.Boxes[i]
		}
	}
	return nil
}

func findDockText(dump protoDump, match func(protoText) bool) *protoText {
	for i := range dump.Texts {
		if match(dump.Texts[i]) {
			return &dump.Texts[i]
		}
	}
	return nil
}

func findDockHit(dump protoDump, label string) *protoHit {
	for i := range dump.Hits {
		if dump.Hits[i].Label == label {
			return &dump.Hits[i]
		}
	}
	return nil
}

func closeDock(a, b float32) bool { return math.Abs(float64(a-b)) <= 1 }
