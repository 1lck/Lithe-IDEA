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
				pp.capture("dock-"+scene.name, conv, scene.host)
			})
		})
	}
}
