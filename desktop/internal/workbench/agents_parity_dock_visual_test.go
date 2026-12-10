//go:build vivahead && lithevisual

package workbench

import (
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
				if scene.name == "01-sidebar-default" || scene.name == "21-new-empty-conv" {
					assertDockComposerParity(t, dump, scene.name)
				}
			})
		})
	}
}

func assertDockComposerParity(t *testing.T, dump protoDump, scene string) {
	t.Helper()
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
	if modelButton.Rect.X != 81 || modelButton.Rect.Y != 835 || modelButton.Rect.Width < probeModelWidth-2 || modelButton.Rect.Width > probeModelWidth+2 || modelButton.Rect.Height != 26 {
		t.Errorf(".model-pill from %s-dark-dock.json: got rect=%+v, want x=81 y=835 width near %v height=26", probeName, modelButton.Rect, probeModelWidth)
	}
	// #composer-input geometry comes from <scene>-dark-dock.json. Viva's textarea minimum is 64 pt.
	if prompt.Rect.X != 13 || prompt.Rect.Y != 766 || prompt.Rect.Width != 394 || prompt.Rect.Height != 64 {
		t.Errorf("#composer-input from %s-dark-dock.json: got rect=%+v, want x=13 y=766 width=394 height=64", probeName, prompt.Rect)
	}
	if dump.Language == "en" {
		for _, text := range dump.Texts {
			if text.Rect.Y >= prompt.Rect.Y && text.Rect.Y < prompt.Rect.Y+prompt.Rect.Height && text.Cut {
				t.Errorf("#composer-input from %s-dark-en-dock.json: English text %q is cut", probeName, text.Text)
			}
		}
	}
}
