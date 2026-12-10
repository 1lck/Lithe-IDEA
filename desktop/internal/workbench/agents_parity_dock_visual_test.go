//go:build vivahead && lithevisual

package workbench

import (
	"math"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestAgentProtoParityDock(t *testing.T) {
	sidebar := gfx.Size{Width: 420, Height: 896}
	tab := gfx.Size{Width: 1314, Height: 860}
	openUsage := func(_ *protoParity, conv *agentConversation) {
		agentDockAddRate(conv)
		conv.contextOpen = true
	}
	for _, scene := range []struct {
		name  string
		host  protoHost
		size  gfx.Size
		build func(pp *protoParity) *agentConversation
		setup func(pp *protoParity)
		open  func(pp *protoParity, conv *agentConversation)
	}{
		{"01-sidebar-default", protoHostSidebar, sidebar, agentDockDefaultFixture, nil, nil},
		{"02-sidebar-perm-diff-expanded", protoHostSidebar, sidebar, func(pp *protoParity) *agentConversation { return agentDockOrderFixture(pp, true) }, nil, nil},
		{"03-tab-host", protoHostTab, tab, agentDockDefaultFixture, nil, nil},
		{"11-trigger-at", protoHostSidebar, sidebar, agentDockDefaultFixture, nil, func(pp *protoParity, conv *agentConversation) { agentDockTrigger(pp, conv, "file") }},
		{"12-trigger-slash", protoHostSidebar, sidebar, agentDockDefaultFixture, nil, func(pp *protoParity, conv *agentConversation) { agentDockTrigger(pp, conv, "command") }},
		{"13-trigger-dollar", protoHostSidebar, sidebar, agentDockDefaultFixture, nil, func(pp *protoParity, conv *agentConversation) { agentDockTrigger(pp, conv, "resource") }},
		{"14-perm-mode-popup", protoHostSidebar, sidebar, agentDockDefaultFixture, nil, func(_ *protoParity, conv *agentConversation) {
			conv.settingsOpen, conv.settingsFrom, conv.settingsPage = true, "mode", "mode"
		}},
		{"15-model-popup", protoHostSidebar, sidebar, agentDockDefaultFixture, nil, func(_ *protoParity, conv *agentConversation) {
			conv.settingsOpen, conv.settingsFrom = true, "settings"
		}},
		{"16-usage-ctx-popup", protoHostSidebar, sidebar, agentDockDefaultFixture, nil, openUsage},
		{"17-usage-rate-popup", protoHostSidebar, sidebar, agentDockDefaultFixture, nil, openUsage},
		{"18-conv-questions", protoHostSidebar, sidebar, agentDockQuestionFixture, nil, nil},
		{"19-conv-queue-working", protoHostSidebar, sidebar, agentDockQueueFixture, nil, nil},
		{"21-new-empty-conv", protoHostSidebar, sidebar, agentDockEmptyFixture, nil, nil},
		{"22-dormant-record", protoHostSidebar, sidebar, agentDockDormantFixture, nil, nil},
		{"23-plan-cap-open", protoHostSidebar, sidebar, agentDockDefaultFixture, nil, func(_ *protoParity, conv *agentConversation) { conv.planOpen = true }},
		{"24-attachment", protoHostSidebar, sidebar, agentDockDefaultFixture, nil, agentDockAttachImage},
		{"25-tab-conv-queue", protoHostTab, tab, agentDockQueueFixture, nil, nil},
		{"26-tab-conv-questions", protoHostTab, tab, agentDockQuestionFixture, nil, nil},
		// Standalone sizes use the measured agentRoot, which excludes the browser host's frame.
		{"30-standalone-340", protoHostSidebar, gfx.Size{Width: 338, Height: 886}, agentDockDefaultFixture, nil, nil},
		{"30-standalone-420", protoHostSidebar, gfx.Size{Width: 418, Height: 886}, agentDockDefaultFixture, nil, nil},
		{"30-standalone-600", protoHostSidebar, gfx.Size{Width: 598, Height: 886}, agentDockDefaultFixture, nil, nil},
		{"30-standalone-880", protoHostSidebar, gfx.Size{Width: 878, Height: 886}, agentDockDefaultFixture, nil, nil},
		{"30-standalone-1180", protoHostSidebar, gfx.Size{Width: 1178, Height: 886}, agentDockDefaultFixture, nil, nil},
	} {
		t.Run(scene.name, func(t *testing.T) {
			protoParityLooks(t, func(pp *protoParity) {
				conv := scene.build(pp)
				pp.show(conv, scene.host)
				if scene.setup != nil {
					scene.setup(pp)
				}
				if scene.setup == nil {
					pp.fit(conv, scene.host, scene.size)
				}
				if scene.open != nil {
					scene.open(pp, conv)
				}
				dump := pp.capture("dock-"+scene.name, conv, scene.host)
				assertDockComposerParity(t, dump, scene.name)
			})
		})
	}
}

func assertDockComposerParity(t *testing.T, dump protoDump, scene string) {
	t.Helper()
	assertDockButtonsParity(t, dump, scene)
	if scene == "01-sidebar-default" || scene == "03-tab-host" || scene == "21-new-empty-conv" || strings.HasPrefix(scene, "30-standalone-") {
		assertDockBoundsParity(t, dump, scene)
	}
	if scene != "01-sidebar-default" && scene != "21-new-empty-conv" {
		return
	}
	var model protoText
	var effort protoText
	var modelButton protoHit
	var prompt protoHit
	modelName := "Sonnet 4.6"
	probeModelWidth := float32(142.812)
	if scene == "21-new-empty-conv" {
		modelName = "GPT-5.3 Codex"
		probeModelWidth = 166.852
	}
	modelFound := false
	effortFound := false
	modelButtonFound := false
	promptFound := false
	for _, text := range dump.Texts {
		if text.Text == modelName {
			model, modelFound = text, true
		}
		if text.Text == "High" {
			effort, effortFound = text, true
		}
	}
	for _, hit := range dump.Hits {
		if hit.Label == modelName+" · High" {
			modelButton, modelButtonFound = hit, true
		}
		if hit.Role == "textfield" {
			prompt, promptFound = hit, true
		}
	}

	probeName := "01-sidebar-default"
	if scene == "21-new-empty-conv" {
		probeName = "21-new-empty-conv"
	}
	if !modelFound {
		t.Fatalf(".model-pill-name from %s-dark-dock.json: %s text was not captured", probeName, modelName)
	}
	if !effortFound {
		t.Fatalf(".model-pill-effort from %s-dark-dock.json: High text was not captured", probeName)
	}
	if !modelButtonFound {
		t.Fatalf(".model-pill from %s-dark-dock.json: settings button was not captured", probeName)
	}
	if !promptFound {
		t.Fatalf("#composer-input from %s-dark-dock.json: textarea hit was not captured", probeName)
	}

	modelColor, effortColor := "rgb(225, 227, 232)", "rgb(111, 116, 127)"
	if dump.Theme == "light" {
		modelColor, effortColor = "rgb(24, 26, 31)", "rgb(134, 139, 152)"
	}
	// .model-pill-name values come from <scene>-dark-dock.json.
	if model.Size != 11.5 || model.Weight != "500" || model.Color != modelColor || model.Cut {
		t.Errorf(".model-pill-name from %s-%s-dock.json: got text=%q size=%v weight=%s color=%s cut=%t, want %q at 11.5px/500 %s cut=false", probeName, dump.Theme, model.Text, model.Size, model.Weight, model.Color, model.Cut, modelName, modelColor)
	}
	// .model-pill-effort values come from <scene>-dark-dock.json.
	if effort.Size != 10.5 || effort.Weight != "500" || effort.Color != effortColor || effort.Cut {
		t.Errorf(".model-pill-effort from %s-%s-dock.json: got size=%v weight=%s color=%s cut=%t, want 10.5px/500 %s cut=false", probeName, dump.Theme, effort.Size, effort.Weight, effort.Color, effort.Cut, effortColor)
	}
	// .model-pill geometry comes from <scene>-dark-dock.json. The allowed width delta is the model text-width delta.
	card := dockComposerRect(t, dump, probeCardWidth(scene))
	if math.Abs(float64(modelButton.Rect.X-81)) > 1 || math.Abs(float64(modelButton.Rect.Width-probeModelWidth)) > 2 || modelButton.Rect.Height != 26 || math.Abs(float64(card.Y+card.Height-(modelButton.Rect.Y+modelButton.Rect.Height)-9)) > 1 {
		t.Errorf(".model-pill from %s-dark-dock.json: got rect=%+v and card=%+v, want x=81 width near %v and 9 pt bottom inset", probeName, modelButton.Rect, card, probeModelWidth)
	}
	// #composer-input x and width come from <scene>-dark-dock.json. Its height and y are shifted by Viva's 64 pt textarea floor, so compare the stable 32 pt plan-cap offset from .composer-card.
	promptTopMatches := scene != "01-sidebar-default" || math.Abs(float64(prompt.Rect.Y-card.Y-32)) <= 1
	if math.Abs(float64(prompt.Rect.X-13)) > 1 || math.Abs(float64(prompt.Rect.Width-394)) > 1 || !promptTopMatches {
		t.Errorf("#composer-input from %s-dark-dock.json: got rect=%+v and card=%+v, want x=13 width=394 and 32 pt top inset", probeName, prompt.Rect, card)
	}
	if dump.Language == "en" {
		for _, text := range dump.Texts {
			if text.Rect.Y >= prompt.Rect.Y && text.Rect.Y < prompt.Rect.Y+prompt.Rect.Height && text.Cut {
				t.Errorf("#composer-input from %s-dark-en-dock.json: English text %q is cut", probeName, text.Text)
			}
		}
	}
}

func assertDockButtonsParity(t *testing.T, dump protoDump, scene string) {
	t.Helper()
	if scene != "01-sidebar-default" && scene != "19-conv-queue-working" && scene != "21-new-empty-conv" && scene != "25-tab-conv-queue" {
		return
	}
	var label string
	if scene == "19-conv-queue-working" || scene == "25-tab-conv-queue" {
		label = "停止"
	} else {
		label = "发送"
	}
	probe := "01-sidebar-default"
	if scene == "21-new-empty-conv" {
		probe = scene
	}
	if scene == "19-conv-queue-working" || scene == "25-tab-conv-queue" {
		probe = scene
	}
	var button protoRect
	for _, hit := range dump.Hits {
		if hit.Label == label || (dump.Language == "en" && ((label == "发送" && hit.Label == "Send") || (label == "停止" && hit.Label == "Stop"))) {
			button = hit.Rect
			break
		}
	}
	// .send-round-btn:enabled and .stop-round-btn dimensions come from the scene's dark dock probe.
	if button.Width != 28 || button.Height != 28 {
		t.Errorf("round button from %s-dark-dock.json: got size=%vx%v, want 28x28", probe, button.Width, button.Height)
	}
}

func probeCardWidth(scene string) float32 {
	switch scene {
	case "01-sidebar-default", "21-new-empty-conv":
		return 396
	case "03-tab-host", "30-standalone-1180":
		return 840
	case "30-standalone-600":
		return 562
	case "30-standalone-880":
		return 820
	default:
		return 0
	}
}

func assertDockBoundsParity(t *testing.T, dump protoDump, scene string) {
	t.Helper()
	width := probeCardWidth(scene)
	if width == 0 {
		return
	}
	card := dockComposerRect(t, dump, width)
	if math.Abs(float64(card.Width-width)) > 1 {
		t.Errorf(".composer-card from %s-dark-dock.json: got width=%v, want %v", scene, card.Width, width)
	}
	if scene == "30-standalone-880" && math.Abs(float64(card.X-29)) > 1 {
		t.Errorf(".composer-card from 30-standalone-880-dark-dock.json: got x=%v, want 29", card.X)
	}
	if scene == "30-standalone-1180" && math.Abs(float64(card.X-169)) > 1 {
		t.Errorf(".composer-card from 30-standalone-1180-dark-dock.json: got x=%v, want 169", card.X)
	}
	if scene == "01-sidebar-default" {
		footerY := float32(0)
		for _, text := range dump.Texts {
			if text.Text == "Sample Agent" {
				footerY = text.Rect.Y
				break
			}
		}
		if footerY == 0 || math.Abs(float64(footerY-(card.Y+card.Height)-7)) > 1.5 {
			t.Errorf(".composer-grounding from 01-sidebar-default-dark-dock.json: footer y=%v card=%+v, want the 7 pt .composer-grounding gap after accounting for its 2 pt line-box offset", footerY, card)
		}
	}
}

func dockComposerRect(t *testing.T, dump protoDump, width float32) protoRect {
	t.Helper()
	for _, shape := range dump.Shapes {
		if math.Abs(float64(shape.Rect.Width-width)) <= 1 && shape.Rect.Y > 500 && shape.Rect.Y < 900 {
			return shape.Rect
		}
	}
	t.Fatalf(".composer-card from native capture: no border shape near %v pt width", width)
	return protoRect{}
}
