//go:build vivahead && lithevisual

package agentchat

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
		{"15-model-popup-two", gfx.Size{Width: 420, Height: 896}},
		{"15-model-popup-one-short", gfx.Size{Width: 420, Height: 896}},
		{"15-model-popup-narrow", gfx.Size{Width: 284, Height: 896}},
		{"14-perm-mode-popup-narrow", gfx.Size{Width: 284, Height: 896}},
		{"16-usage-ctx-popup", gfx.Size{Width: 420, Height: 896}},
		{"17-usage-rate-popup", gfx.Size{Width: 420, Height: 896}},
		{"22-dormant-record", gfx.Size{Width: 420, Height: 896}},
	} {
		t.Run(scene.name, func(t *testing.T) {
			protoParityLooks(t, func(pp *protoParity) {
				conv := dockPopFixture(pp, scene.name)
				pp.show(conv, protoHostSidebar)
				if strings.HasSuffix(scene.name, "-narrow") {
					pp.frame()
				}
				switch scene.name {
				case "11-trigger-at":
					dockPopOpenFiles(pp)
					agentDockTrigger(pp, conv, "file")
				case "12-trigger-slash":
					agentDockTrigger(pp, conv, "command")
				case "13-trigger-dollar":
					agentDockTrigger(pp, conv, "resource")
				case "14-perm-mode-popup", "14-perm-mode-popup-narrow":
					conv.settingsOpen, conv.settingsFrom, conv.settingsPage = true, "mode", "mode"
				case "15-model-popup", "15-model-popup-two", "15-model-popup-one-short", "15-model-popup-narrow":
					conv.settingsOpen, conv.settingsFrom = true, "settings"
				}
				if strings.HasSuffix(scene.name, "-narrow") {
					pp.frame()
				}
				pp.fit(conv, protoHostSidebar, scene.size)
				pp.frame()
				dump := pp.capture("dock2-"+scene.name, conv, protoHostSidebar)
				switch scene.name {
				case "11-trigger-at", "12-trigger-slash", "13-trigger-dollar":
					assertDockTriggerValues(t, dump, pp.look.theme, scene.name)
				case "14-perm-mode-popup":
					assertDockPermissionValues(t, dump, pp.look.theme)
				case "14-perm-mode-popup-narrow":
					assertDockPopupWidth(t, dump, 244)
				case "15-model-popup":
					assertDockModelValues(t, dump, pp.look.theme)
				case "16-usage-ctx-popup", "17-usage-rate-popup":
					assertDockUsageValues(t, dump, pp.look.theme, scene.name)
				case "22-dormant-record":
					assertDockDormantValues(t, dump, pp.look.theme)
				case "15-model-popup-two":
					assertDockModelVariant(t, dump, []string{"Sonnet 4.6", "Opus 4.6"}, 99, 43.5)
				case "15-model-popup-one-short":
					assertDockModelVariant(t, dump, []string{"Sonnet 4.6"}, 38.5, 28.5)
				case "15-model-popup-narrow":
					assertDockPopupWidth(t, dump, 244)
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

func assertDockUsageValues(t *testing.T, dump protoDump, theme, scene string) {
	t.Helper()
	probe := "16-usage-ctx-popup-dark-dock.json"
	if scene == "17-usage-rate-popup" {
		probe = "17-usage-rate-popup-dark-dock.json"
	}
	popupLabel := "上下文窗口"
	if dump.Language == "en" {
		popupLabel = "Context window"
	}
	popup := findDockHitMatch(dump, func(hit protoHit) bool { return hit.Role == "group" && hit.Label == popupLabel })
	if popup == nil {
		t.Fatalf("%s usage popup missing", probe)
	}
	if !closeDock(popup.Rect.Width, 288) || !closeDock(popup.Rect.Height, 223) {
		t.Errorf("%s .usage-popup dimensions got %+v, want native 288×223", probe, popup.Rect)
	}
	// The popup is a .popover in prototype.html 1433–1438. The pinned hovercard paints a fixed
	// component surface at components/hover_card.go:157 and ui/hovercard/hovercard.go:317.
	radius := float32(8)
	surface := findDockBox(dump, func(box protoBox) bool {
		return box.Kind == "rect" && closeDock(box.Rect.X, popup.Rect.X) && closeDock(box.Rect.Y, popup.Rect.Y) &&
			closeDock(box.Rect.Width, 288) && closeDock(box.Rect.Height, 223)
	})
	if surface == nil || surface.Radius != radius {
		t.Errorf("%s usage popup border/radius got %#v, want Viva hovercard radius %.0f", probe, surface, radius)
	}
	inner := findDockBox(dump, func(box protoBox) bool {
		return box.Kind == "rect" && closeDock(box.Rect.X, popup.Rect.X+1) && closeDock(box.Rect.Y, popup.Rect.Y+1) &&
			closeDock(box.Rect.Width, 286) && closeDock(box.Rect.Height, 221)
	})
	if inner == nil {
		t.Errorf("%s usage popup inset surface missing", probe)
	}
	ctxBar := findDockBox(dump, func(b protoBox) bool {
		return b.Kind == "rect" && closeDock(b.Rect.Height, 6) && closeDock(b.Rect.Width, 264) && b.Radius == 99
	})
	if ctxBar == nil {
		t.Errorf("%s .ctx-bar expected 264×6 radius 99 per probe", probe)
	}
	if scene == "17-usage-rate-popup" {
		bar := findDockBox(dump, func(b protoBox) bool {
			return b.Kind == "rect" && closeDock(b.Rect.Height, 5) && closeDock(b.Rect.Width, 264) && b.Radius == 99
		})
		if bar == nil {
			t.Errorf("%s .progress-track expected 264×5 radius 99", probe)
		}
	}
	// Probe 16/17 has 288×251 popup bounds and 264px bars. Class C breakdown rows are excluded.
	_ = theme
}

func assertDockDormantValues(t *testing.T, dump protoDump, theme string) {
	t.Helper()
	probe := "22-dormant-record-" + theme + "-dock.json"
	borderColor := dumpThemeColor(theme, "rgb(75, 79, 90)", "rgb(200, 205, 216)")
	fillColor := dumpThemeColor(theme, "rgb(37, 39, 44)", "rgb(248, 249, 251)")
	// Scene 22, #composer-card and #composer-input (CSS 1181–1186, 1237–1245).
	// The clipped rounded shell emits shapes. Compare its vertical measurements to the field:
	// Viva AutoGrow has a 64pt floor (base/textarea.go:371, :857) and the grounding footer
	// lands separately, so neither the shell's absolute Y nor the prototype's 57.9px field height applies.
	prompt := findDockHitMatch(dump, func(hit protoHit) bool { return hit.Role == "textfield" })
	if prompt == nil {
		t.Fatalf("%s dormant composer field missing", probe)
	}
	if !closeDock(prompt.Rect.X, 13) || !closeDock(prompt.Rect.Width, 394) || !closeDock(prompt.Rect.Height, 64) {
		t.Errorf("%s dormant composer field geometry got %#v", probe, prompt)
	}
	border := findDockShape(dump, func(shape protoShape) bool {
		return shape.Color == borderColor && closeDock(shape.Rect.X, 12) && closeDock(shape.Rect.Y, prompt.Rect.Y-1) &&
			closeDock(shape.Rect.Width, 396) && closeDock(shape.Rect.Height-prompt.Rect.Height, 41)
	})
	fill := findDockShape(dump, func(shape protoShape) bool {
		return shape.Color == fillColor && closeDock(shape.Rect.X, 13) && closeDock(shape.Rect.Y, prompt.Rect.Y) &&
			closeDock(shape.Rect.Width, 394) && closeDock(shape.Rect.Height-prompt.Rect.Height, 39)
	})
	if agentPromptCardRadius != 13 || border == nil || fill == nil {
		t.Errorf("%s .composer-card radius/border/fill: radius=%d border=%#v fill=%#v", probe, agentPromptCardRadius, border, fill)
	}

	// Scene 22, #composer-input placeholder. The native text lines use Viva's font metrics.
	placeholder := findDockText(dump, func(text protoText) bool {
		return strings.HasPrefix(text.Text, "继续此历史会话") || strings.HasPrefix(text.Text, "Continue this session")
	})
	if placeholder == nil || !closeDock(placeholder.Rect.X-prompt.Rect.X, 11) || !closeDock(placeholder.Rect.Y-prompt.Rect.Y, 9) ||
		placeholder.Size != 13 || placeholder.Weight != "400" || placeholder.Cut ||
		placeholder.Color != dumpThemeColor(theme, "rgb(134, 138, 145)", "rgb(108, 112, 126)") {
		t.Errorf("%s dormant placeholder geometry/style got %#v", probe, placeholder)
	}

	// Scene 22, .composer-toolbar (CSS 1276–1280). The 28pt send button starts 4pt below
	// the field. The 26pt controls and 24pt meter are centered in the same 28pt row.
	attachLabel, sendLabel, meterLabel := "添加文件", "发送", "上下文窗口"
	if dump.Language == "en" {
		attachLabel, sendLabel, meterLabel = "Attach files", "Send", "Context window"
	}
	fieldBottom := prompt.Rect.Y + prompt.Rect.Height
	for _, control := range []struct {
		label                string
		x, dy, width, height float32
		disabled             bool
	}{
		{attachLabel, 21, 5, 26, 26, false},
		{"mode", 51, 5, 26, 26, false},
		// The shared model pill follows native font metrics (probe 166.9px, native 168.5pt).
		{"GPT-5.3 Codex · High", 81, 5, 168.5, 26, false},
		{meterLabel, 320.1, 6, 46.9, 24, false},
		{sendLabel, 371, 4, 28, 28, true},
	} {
		hit := findDockHit(dump, control.label)
		if hit == nil || !closeDock(hit.Rect.X, control.x) || !closeDock(hit.Rect.Y-fieldBottom, control.dy) ||
			!closeDock(hit.Rect.Width, control.width) || !closeDock(hit.Rect.Height, control.height) || hit.Disabled != control.disabled {
			t.Errorf("%s toolbar control %q geometry/state got %#v", probe, control.label, hit)
		}
	}

	// Scene 22, .model-pill-name, .model-pill-effort and #btn-usage-ctx span. Text boxes
	// use different line metrics in Viva, so check the centered position and glyph style.
	primary := dumpThemeColor(theme, "rgb(225, 227, 232)", "rgb(24, 26, 31)")
	muted := dumpThemeColor(theme, "rgb(111, 116, 127)", "rgb(134, 139, 152)")
	for _, label := range []struct {
		value, color, weight string
		x, size              float32
	}{
		{"GPT-5.3 Codex", primary, "500", 112, 11.5},
		{"High", muted, "500", 200.6, 10.5},
		{"19%", muted, "400", 343.1, 10.5},
	} {
		text := findDockText(dump, func(text protoText) bool {
			return text.Text == label.value && closeDock(text.Rect.Y+text.Rect.Height/2-fieldBottom, 18)
		})
		if text == nil || !closeDock(text.Rect.X, label.x) || text.Color != label.color ||
			text.Size != label.size || text.Weight != label.weight || text.Cut {
			t.Errorf("%s toolbar label %q geometry/style got %#v", probe, label.value, text)
		}
	}
}

func dumpThemeColor(theme, dark, light string) string {
	if theme == "light" {
		return light
	}
	return dark
}

func assertDockPopupWidth(t *testing.T, dump protoDump, want float32) {
	t.Helper()
	popup := findDockBox(dump, func(box protoBox) bool {
		return box.Kind == "rect" && box.Radius == 11 && closeDock(box.Rect.Width, want)
	})
	if popup == nil {
		t.Errorf("%s popup width: want %.1f", dump.Scene, want)
	}
}

func assertDockModelVariant(t *testing.T, dump protoDump, names []string, wantListHeight, wantRowHeight float32) {
	t.Helper()
	probe := "15-model-popup-dark-dock.json"
	search := findDockHit(dump, "搜索模型…")
	if dump.Language == "en" {
		search = findDockHit(dump, "Search models…")
	}
	if search == nil {
		t.Fatalf("%s search input missing", probe)
	}
	popup := findDockBox(dump, func(box protoBox) bool {
		return box.Kind == "rect" && box.Radius == 11 && closeDock(box.Rect.Width, agentPickerNarrowMax)
	})
	if popup == nil {
		t.Fatalf("%s popup missing", probe)
	}
	listY := search.Rect.Y + 24.5
	wantPopupHeight := float32(1 + 31.5 + wantListHeight + 82.5 + 1)
	if !closeDock(popup.Rect.Height, wantPopupHeight) {
		t.Errorf("%s popup height %.1f, want %.1f from list height %.1f", dump.Scene, popup.Rect.Height, wantPopupHeight, wantListHeight)
	}
	for i, name := range names {
		hit := findDockHit(dump, name)
		if hit == nil {
			t.Errorf("%s .pop-item %q missing", dump.Scene, name)
			continue
		}
		if !closeDock(hit.Rect.Height, wantRowHeight) {
			t.Errorf("%s .pop-item %q height got %.1f want %.1f", dump.Scene, name, hit.Rect.Height, wantRowHeight)
		}
		if i == 0 && !closeDock(hit.Rect.Y, listY+5) {
			t.Errorf("%s first row y got %.1f want %.1f", dump.Scene, hit.Rect.Y, listY+5)
		}
	}
}

func assertDockModelValues(t *testing.T, dump protoDump, theme string) {
	t.Helper()
	probe := "15-model-popup-dark-dock.json"
	// The rail of agents and its rule stand before the prototype's contents.
	const rail = agentPickerRailWidth + 1
	const inside = agentPickerNarrowMax - 2 - rail
	popup := findDockBox(dump, func(box protoBox) bool {
		return box.Kind == "rect" && box.Radius == 11 && closeDock(box.Rect.Width, agentPickerNarrowMax) && closeDock(box.Rect.Height, 286)
	})
	if popup == nil {
		t.Fatalf("%s #model-popup expected 340×286: got none", probe)
	}
	border, fill := "rgb(75, 79, 90)", "rgb(42, 45, 51)"
	if theme == "light" {
		border, fill = "rgb(200, 205, 216)", "rgb(255, 255, 255)"
	}
	if popup.Color != border || popup.Radius != 11 {
		t.Errorf("%s #model-popup surface: got %#v, want border %s radius 11", probe, popup, border)
	}
	inner := findDockBox(dump, func(box protoBox) bool {
		return box.Kind == "rect" && closeDock(box.Rect.X, popup.Rect.X+1) && closeDock(box.Rect.Y, popup.Rect.Y+1) &&
			closeDock(box.Rect.Width, agentPickerNarrowMax-2) && closeDock(box.Rect.Height, 284)
	})
	if inner == nil || inner.Color != fill {
		t.Errorf("%s #model-popup fill: got %#v, want %s", probe, inner, fill)
	}
	// Probe 15 `.pop-search` is as wide as the picker and 31.5 high. Its input x is popup+1+10+12+6 and is 16.5 high.
	search := findDockHit(dump, "搜索模型…")
	if dump.Language == "en" {
		search = findDockHit(dump, "Search models…")
	}
	if search == nil {
		t.Errorf("%s .pop-search field hit is missing", probe)
	} else if !closeDock(search.Rect.X, popup.Rect.X+rail+29) || !closeDock(search.Rect.Width, inside-20-12-6) || !closeDock(search.Rect.Height, 16.5) {
		t.Errorf("%s .pop-search input geometry: got %+v", probe, search.Rect)
	}
	searchRule := findDockBox(dump, func(box protoBox) bool {
		return box.Kind == "rect" && closeDock(box.Rect.X, popup.Rect.X+rail+1) && closeDock(box.Rect.Width, inside) &&
			closeDock(box.Rect.Height, 1) && search != nil && closeDock(box.Rect.Y, search.Rect.Y+16.5+7)
	})
	if searchRule == nil {
		t.Errorf("%s .pop-search bottom rule is missing", probe)
	}
	if search != nil && !closeDock(search.Rect.Height, 16.5) {
		t.Errorf("%s .pop-search input height: got %.2f, want 16.5", probe, search.Rect.Height)
	}
	// Probe 15 `.pop-list` follows the 31.5px search row and is 170 high with 5px padding.
	if searchRule == nil || search == nil {
		return
	}
	listY := searchRule.Rect.Y + 1
	listBottom := listY + 170
	if searchRule != nil && !closeDock(listY, search.Rect.Y+24.5) {
		t.Errorf("%s .pop-list y: got %.2f, want search y + 31.5", probe, listY)
	}
	modelNames := []string{"Sonnet 4.6", "Opus 4.6", "GPT-5.3 Codex", "Gemini 3.1 Pro"}
	for i, name := range modelNames {
		hit := findDockHit(dump, name)
		if hit == nil {
			t.Errorf("%s .pop-item %q is missing", probe, name)
			continue
		}
		wantY := listY + 5 + float32(i)*45.5
		viewportBottom := listBottom - 1.5 // Viva's scroll viewport ends at the adjacent effort rule.
		wantVisibleHeight := min(float32(43.5), max(viewportBottom-wantY, 0))
		if i == len(modelNames)-1 {
			wantVisibleHeight = 28.5 // the row's remaining bounds are clipped by the 170px list viewport.
		}
		if !closeDock(hit.Rect.X, popup.Rect.X+rail+6) || !closeDock(hit.Rect.Y, wantY) || !closeDock(hit.Rect.Width, inside-17) || !closeDock(hit.Rect.Height, wantVisibleHeight) {
			t.Errorf("%s .pop-item %q geometry (row content is 43.5px, clipped by list viewport): got %+v, visible height %v", probe, name, hit.Rect, wantVisibleHeight)
		}
		if i < 3 && !closeDock(hit.Rect.Height, 43.5) {
			t.Errorf("%s .pop-item %q row height: got %.2f, want 43.5", probe, name, hit.Rect.Height)
		}
		text := findDockText(dump, func(text protoText) bool {
			return text.Text == name && text.Rect.X >= popup.Rect.X+5 && text.Rect.Y >= listY && text.Rect.Y < listBottom
		})
		if text == nil {
			t.Errorf("%s .pop-item-title %q is missing", probe, name)
			continue
		}
		if text.Size != 12 || text.Weight != "500" || !closeDock(text.Rect.Height, 14.5) {
			t.Errorf("%s .pop-item-title %q typography: got size %v weight %s height %.2f", probe, name, text.Size, text.Weight, text.Rect.Height)
		}
		if dump.Language == "en" && i < 3 && text.Cut {
			t.Errorf("%s .pop-item-title %q is cut", probe, name)
		}
		if hit.Hint != "" {
			description := findDockText(dump, func(candidate protoText) bool {
				return candidate.Text == hit.Hint && closeDock(candidate.Rect.Y, text.Rect.Y+14.5) && candidate.Rect.X >= popup.Rect.X+5 && candidate.Rect.Y < listBottom
			})
			if description == nil {
				t.Errorf("%s model %q description line is missing below title", probe, name)
			} else if !closeDock(description.Rect.Height, 15) || !closeDock(description.Rect.Y, text.Rect.Y+14.5) {
				t.Errorf("%s model %q description geometry: got %+v", probe, name, description.Rect)
			}
		}
	}
	// Probe 15 gives a 170px viewport. The last row's hit target is clipped at its lower edge.
	// The effort box includes its 1px top rule; Viva paints the rule and body as adjacent boxes.
	effortRule := findDockBox(dump, func(box protoBox) bool {
		return box.Kind == "rect" && closeDock(box.Rect.X, popup.Rect.X+rail+1) && closeDock(box.Rect.Width, inside) && closeDock(box.Rect.Height, 1) && closeDock(box.Rect.Y, listBottom)
	})
	effortBody := findDockBox(dump, func(box protoBox) bool {
		return box.Kind == "rect" && closeDock(box.Rect.X, popup.Rect.X+rail+1) && closeDock(box.Rect.Width, inside) && closeDock(box.Rect.Height, 81.5) && closeDock(box.Rect.Y, listBottom+1)
	})
	if effortRule == nil || effortBody == nil {
		t.Errorf("%s .effort-box (rule and body) geometry: rule=%#v body=%#v", probe, effortRule, effortBody)
	}
	if effortRule != nil && (!closeDock(effortRule.Rect.Y, listBottom) || !closeDock(effortRule.Rect.Width, inside)) {
		t.Errorf("runs/dock2/probe/16-model-effort-dark.json .effort-box rule geometry: got %+v", effortRule.Rect)
	}
	if effortBody != nil && (!closeDock(effortBody.Rect.Height+1, 82.5) || !closeDock(effortBody.Rect.Width, inside)) {
		t.Errorf("runs/dock2/probe/16-model-effort-dark.json .effort-box body geometry: got %+v", effortBody.Rect)
	}
	heading := findDockText(dump, func(text protoText) bool {
		return text.Text == "推理深度 (Reasoning Effort)" || text.Text == "Reasoning Effort"
	})
	if heading == nil {
		t.Errorf("%s .effort-head heading is missing", probe)
		return
	}
	if !closeDock(heading.Rect.Y, effortBody.Rect.Y+9) || !closeDock(heading.Rect.Height, 16.5) {
		t.Errorf("runs/dock2/probe/16-model-effort-dark.json .effort-head geometry: got %+v", heading.Rect)
	}
	value := findDockText(dump, func(text protoText) bool {
		return text.Text == "High" && closeDock(text.Rect.Y, heading.Rect.Y) && text.Weight == "700"
	})
	valueColor := "rgb(116, 164, 255)"
	if theme == "light" {
		valueColor = "rgb(37, 90, 200)"
	}
	if !closeDock(heading.Rect.Y, listBottom+10) || heading.Size != 11 || heading.Weight != "400" || value == nil || !closeDock(value.Rect.X+value.Rect.Width, popup.Rect.X+popup.Rect.Width-12) || value.Size != 11 || value.Weight != "700" || value.Color != valueColor {
		t.Errorf("%s .effort-head/value geometry and type: heading=%#v value=%#v", probe, heading, value)
	}
	// Probe 16 `.effort-range` starts two points after the heading; its slider track is 16px high.
	rangeHit := findDockHitMatch(dump, func(hit protoHit) bool { return hit.Role == "slider" })
	if rangeHit == nil || !closeDock(rangeHit.Rect.X, heading.Rect.X+2) || !closeDock(rangeHit.Rect.Y, heading.Rect.Y+24.5) || !closeDock(rangeHit.Rect.Width, inside-24) || !closeDock(rangeHit.Rect.Height, 16) {
		t.Errorf("runs/dock2/probe/16-model-effort-dark.json .effort-range geometry: got %#v", rangeHit)
	}
	// The prototype's inline-block margin makes the ticks 2px wider than the range (V).
	ticks := []string{"Low", "Medium", "High", "Max"}
	for _, name := range ticks {
		tick := findDockText(dump, func(text protoText) bool { return text.Text == name && closeDock(text.Rect.Y, heading.Rect.Y+47.5) })
		if tick == nil {
			t.Errorf("runs/dock2/probe/16-model-effort-dark.json .effort-ticks label %q missing", name)
		} else if tick.Size != 10 || !closeDock(tick.Rect.Height, 15) {
			t.Errorf("runs/dock2/probe/16-model-effort-dark.json .effort-ticks label %q typography: got %+v", name, tick)
		}
	}
	firstTick := findDockText(dump, func(text protoText) bool { return text.Text == "Low" && closeDock(text.Rect.Y, heading.Rect.Y+47.5) })
	lastTick := findDockText(dump, func(text protoText) bool { return text.Text == "Max" && closeDock(text.Rect.Y, heading.Rect.Y+47.5) })
	if firstTick == nil || lastTick == nil || !closeDock(firstTick.Rect.X, heading.Rect.X) || !closeDock(lastTick.Rect.X+lastTick.Rect.Width, heading.Rect.X+inside-22) {
		t.Errorf("runs/dock2/probe/16-model-effort-dark.json .effort-ticks endpoints: first=%#v last=%#v", firstTick, lastTick)
	}
	if !closeDock(popup.Rect.Height, 286) || !closeDock(effortBody.Rect.Y+effortBody.Rect.Height+1, popup.Rect.Y+popup.Rect.Height) {
		t.Errorf("%s #model-popup total height: got %.2f", probe, popup.Rect.Height)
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
	// prototype.html 1512–1516 and 11/12/13-*-{dark,light}-dock.json, .pop-head:
	// 27.75 pt of content followed by a 1 pt borderSubtle bottom rule.
	wantRule := "rgb(47, 50, 56)"
	if theme == "light" {
		wantRule = "rgb(235, 238, 243)"
	}
	if inner != nil {
		rule := findDockBox(dump, func(box protoBox) bool {
			return box.Kind == "rect" && closeDock(box.Rect.Width, 322) && closeDock(box.Rect.Height, 1) &&
				closeDock(box.Rect.X, inner.Rect.X+1) && closeDock(box.Rect.Y, inner.Rect.Y+1+27.75)
		})
		if rule == nil || rule.Color != wantRule {
			t.Errorf("%s .pop-head height or bottom rule: got %#v, want 27.75pt and %s", probe, rule, wantRule)
		}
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
		wantDescription := "order-service/.../order · 已打开"
		if dump.Language == "en" {
			wantDescription = "order-service/.../order · Open"
		}
		description := findDockText(dump, func(text protoText) bool { return text.Text == wantDescription })
		if description == nil || !closeDock(description.Size, 11) || description.Weight != "400" {
			t.Errorf(".pop-item-sub from probe %s: got %#v, want %q", probe, description, wantDescription)
		}
		// prototype.html 4741–4753 and probe 11-trigger-at-dark-dock.json show a single .pop-head before the first candidate, with no section heading rows.
		if heading == nil || name == nil || description == nil || first == nil {
			t.Fatal("missing text for flat candidate order assertion")
		}
		firstCandidateY := name.Rect.Y
		candidateSubY := description.Rect.Y
		headerTexts := 0
		for _, text := range dump.Texts {
			if text.Text == triggerTitle(scene, dump.Language) || text.Text == "↑↓ · ↩/Tab · Esc" {
				headerTexts++
			}
		}
		// Overlay text is painted after the underlying conversation, so inspect only
		// the entries between the heading and candidate in paint order.
		headIndex, nameIndex := dockTextIndex(dump, heading), dockTextIndex(dump, name)
		if headIndex >= nameIndex {
			t.Fatal("popup title must paint before the first candidate")
		}
		for _, text := range dump.Texts[headIndex+1 : nameIndex] {
			insideFirstRow := text.Rect.X >= first.Rect.X && text.Rect.Y >= first.Rect.Y &&
				text.Rect.X+text.Rect.Width <= first.Rect.X+first.Rect.Width &&
				text.Rect.Y+text.Rect.Height <= first.Rect.Y+first.Rect.Height
			if text.Text != "↑↓ · ↩/Tab · Esc" && !insideFirstRow &&
				(text.Rect.X >= name.Rect.X || text.Rect.Y < first.Rect.Y) {
				t.Errorf("unexpected text row between .pop-head and first candidate: %q at %#v", text.Text, text.Rect)
			}
		}
		candidateHits := 0
		for _, hit := range dump.Hits {
			if hit.Label == "OrderCheckoutService.java" || hit.Label == "IdempotencyGuard.java" || hit.Label == "OrderCheckoutServiceTest.java" || hit.Label == "ReportExportRepository.java" {
				candidateHits++
			}
		}
		if headerTexts != 2 || firstCandidateY <= heading.Rect.Y+heading.Rect.Height || candidateSubY <= firstCandidateY || candidateHits != 4 {
			t.Errorf("one .pop-head must be followed directly by the first of four flat candidates, found %d header texts and %d candidate rows", headerTexts, candidateHits)
		}
	}
	assertDockTriggerBadges(t, dump, theme, scene, popup.Rect)
}

func assertDockTriggerBadges(t *testing.T, dump protoDump, theme, scene string, popup protoRect) {
	t.Helper()
	assertBadge := func(mark, fill, ink string) {
		t.Helper()
		badge := findDockText(dump, func(text protoText) bool {
			return text.Text == mark && text.Rect.X > popup.X && text.Rect.X < popup.X+40 &&
				text.Rect.Y > popup.Y && text.Rect.Y < popup.Y+popup.Height
		})
		if badge == nil || badge.Color != ink {
			t.Errorf("%s badge %q ink: got %#v, want %s", scene, mark, badge, ink)
		}
		if badge == nil {
			return
		}
		box := findDockBox(dump, func(box protoBox) bool {
			return box.Kind == "rect" && closeDock(box.Rect.Width, 15) && closeDock(box.Rect.Height, 15) &&
				closeDock(box.Rect.X+7.5, badge.Rect.X+badge.Rect.Width/2) && closeDock(box.Rect.Y+7.5, badge.Rect.Y+badge.Rect.Height/2)
		})
		if box == nil || box.Color != fill {
			t.Errorf("%s badge %q fill: got %#v, want %s", scene, mark, box, fill)
		}
	}
	switch scene {
	case "12-trigger-slash":
		// prototype.html 478–485 and 12-trigger-slash-{dark,light}-dock.json, first .file-badge.
		if theme == "dark" {
			assertBadge("/", "rgba(179, 174, 96, 0.2)", "rgb(212, 203, 106)")
		} else {
			assertBadge("/", "rgba(158, 136, 13, 0.14)", "rgb(138, 116, 6)")
		}
	case "13-trigger-dollar":
		// prototype.html 478–485 and 13-trigger-dollar-{dark,light}-dock.json, first skill and first MCP .file-badge.
		assertBadge("$", "rgba(199, 125, 187, 0.2)", "rgb(199, 125, 187)")
		if theme == "dark" {
			assertBadge("M", "rgba(86, 168, 245, 0.18)", "rgb(86, 168, 245)")
		} else {
			assertBadge("M", "rgba(53, 116, 240, 0.12)", "rgb(36, 92, 209)")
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
		return "@ 引用文件与选区"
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

func findDockShape(dump protoDump, match func(protoShape) bool) *protoShape {
	for i := range dump.Shapes {
		if match(dump.Shapes[i]) {
			return &dump.Shapes[i]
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

func findDockHitMatch(dump protoDump, match func(protoHit) bool) *protoHit {
	for i := range dump.Hits {
		if match(dump.Hits[i]) {
			return &dump.Hits[i]
		}
	}
	return nil
}

func closeDock(a, b float32) bool { return math.Abs(float64(a-b)) <= 1 }

func dockTextIndex(dump protoDump, text *protoText) int {
	for i := range dump.Texts {
		if &dump.Texts[i] == text {
			return i
		}
	}
	return -1
}

func assertDockPermissionValues(t *testing.T, dump protoDump, theme string) {
	t.Helper()
	probe := "14-perm-mode-popup-" + theme + "-dock.json"
	// Probe 14 .toolbar-popup: the .popover surface is 270px with an 11px radius and 1px strong border.
	popup := findDockBox(dump, func(box protoBox) bool { return box.Kind == "rect" && closeDock(box.Rect.Width, 270) })
	wantFill, wantBorder := "rgb(42, 45, 51)", "rgb(75, 79, 90)"
	if theme == "light" {
		wantFill, wantBorder = "rgb(255, 255, 255)", "rgb(200, 205, 216)"
	}
	if popup == nil || popup.Color != wantBorder {
		t.Errorf("%s permission popup border: got %#v, want %s", probe, popup, wantBorder)
	}
	if popup != nil {
		inner := findDockBox(dump, func(box protoBox) bool {
			return box.Kind == "rect" && closeDock(box.Rect.Width, 268) && closeDock(box.Rect.Height, popup.Rect.Height-2)
		})
		if inner == nil || inner.Color != wantFill {
			t.Errorf("%s permission popup fill: got %#v, want %s", probe, inner, wantFill)
		}
	}
	// CSS 1512–1536 and the probe file's .pop-head show a 28.8px heading above a 5px list inset.
	modeButton := findDockHit(dump, "mode")
	if popup != nil && (modeButton == nil || !closeDock(popup.Rect.X, modeButton.Rect.X)) {
		t.Errorf("%s Align Start: popup x %v, mode button %#v", probe, popup.Rect.X, modeButton)
	}
	// CSS 1512–1536 and the probe file show a 28.8px .pop-head, then a subtle rule at its bottom.
	if popup != nil {
		rule := findDockBox(dump, func(box protoBox) bool {
			return box.Kind == "rect" && closeDock(box.Rect.X, popup.Rect.X+1) && closeDock(box.Rect.Y, popup.Rect.Y+28.8) &&
				closeDock(box.Rect.Width, 268) && closeDock(box.Rect.Height, 1)
		})
		if rule == nil || rule.Color != "rgb(47, 50, 56)" && rule.Color != "rgb(235, 238, 243)" {
			t.Errorf("%s .pop-head bottom rule: got %#v", probe, rule)
		}
	}
	heading := findDockText(dump, func(text protoText) bool {
		return text.Text == "权限与审批策略" || text.Text == "Permission and approval policy"
	})
	if heading == nil || !closeDock(heading.Size, 10.5) || heading.Weight != "600" {
		t.Errorf("%s .pop-head: got %#v", probe, heading)
	}
	// CSS 1512–1536 and the probe file specify 258×45.5px rows, 7px 8px padding and 2px row gaps.
	first := findDockText(dump, func(text protoText) bool { return text.Text == "每次询问 (Ask first)" || text.Text == "Ask first" })
	if first == nil || !closeDock(first.Size, 12) || first.Weight != "500" {
		t.Errorf("%s first option title: got %#v", probe, first)
	}
	firstRow := findDockHit(dump, "每次询问 (Ask first)")
	if firstRow == nil {
		firstRow = findDockHit(dump, "Ask first")
	}
	if popup != nil && firstRow != nil {
		if !closeDock(popup.Rect.Height, 181.3) || !closeDock(firstRow.Rect.X, popup.Rect.X+6) || !closeDock(firstRow.Rect.Y, popup.Rect.Y+34.7) ||
			!closeDock(firstRow.Rect.Width, 258) || !closeDock(firstRow.Rect.Height, 45.5) {
			t.Errorf("%s first option row geometry: got %#v", probe, firstRow.Rect)
		}
		second, third := "自动批准编辑 (Auto Edit)", "完全托管 (Auto)"
		if dump.Language == "en" {
			second, third = "Auto Edit", "Auto"
		}
		for _, row := range []struct {
			label string
			y     float32
		}{{second, firstRow.Rect.Y + 47.5}, {third, firstRow.Rect.Y + 95}} {
			if rowHit := findDockHit(dump, row.label); rowHit != nil && !closeDock(rowHit.Rect.Y, row.y) {
				t.Errorf("%s row %q y: got %g want %g", probe, row.label, rowHit.Rect.Y, row.y)
			} else if rowHit == nil {
				t.Errorf("%s missing option row %q", probe, row.label)
			}
		}
		for _, label := range []struct{ native, english string }{
			{second, "Auto Edit"}, {third, "Auto"},
		} {
			hit := findDockHit(dump, label.native)
			if hit == nil || !strings.Contains(hit.Label, label.english) {
				t.Errorf("%s missing option label %q with English name %q: %#v", probe, label.native, label.english, hit)
			}
		}
		fill, ink := "rgba(53, 116, 240, 0.15)", "rgb(116, 164, 255)"
		if theme == "light" {
			fill, ink = "rgba(53, 116, 240, 0.1)", "rgb(37, 90, 200)"
		}
		selected := findDockBox(dump, func(box protoBox) bool {
			return box.Kind == "rect" && closeDock(box.Rect.X, firstRow.Rect.X) && closeDock(box.Rect.Y, firstRow.Rect.Y) &&
				closeDock(box.Rect.Width, firstRow.Rect.Width) && closeDock(box.Rect.Height, firstRow.Rect.Height)
		})
		if selected == nil || selected.Color != fill || first == nil || first.Color != ink {
			t.Errorf("%s selected option colors: fill %#v title %#v, want %s and %s", probe, selected, first, fill, ink)
		}
	}
	description := findDockText(dump, func(text protoText) bool {
		return strings.HasPrefix(text.Text, "写入文件与执行终端命令前均弹出授权卡片") || strings.HasPrefix(text.Text, "Prompts before writing files and running")
	})
	if description == nil || !closeDock(description.Size, 11) || description.Weight != "400" {
		t.Errorf("%s first option description: got %#v", probe, description)
	}
	if first != nil && description != nil && (!closeDock(first.Rect.X, firstRow.Rect.X+8) ||
		!closeDock(first.Rect.Y, firstRow.Rect.Y+7) || !closeDock(description.Rect.Y, first.Rect.Y+16.5)) {
		t.Errorf("%s first option text geometry: title %#v description %#v", probe, first.Rect, description.Rect)
	}
	rows := 0
	for _, hit := range dump.Hits {
		if hit.Label == "每次询问 (Ask first)" || hit.Label == "自动批准编辑 (Auto Edit)" || hit.Label == "完全托管 (Auto)" || hit.Label == "Ask first" || hit.Label == "Auto Edit" || hit.Label == "Auto" {
			rows++
			if hit.Role == "option" && hit.Label != "" && !closeDock(hit.Rect.Height, 45.5) {
				t.Errorf("%s option row %q height: got %g", probe, hit.Label, hit.Rect.Height)
			}
		}
	}
	if rows != 3 {
		t.Errorf("%s option row count: got %d, want 3", probe, rows)
	}
}
