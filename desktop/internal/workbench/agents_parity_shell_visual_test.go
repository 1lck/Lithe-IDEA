//go:build vivahead && lithevisual

package workbench

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

func TestAgentProtoParityShell(t *testing.T) {
	scenes := []struct {
		name string
		host protoHost
		size gfx.Size
		set  func(*protoParity, *agentConversation)
	}{
		{name: "01-sidebar-default", host: protoHostSidebar, size: gfx.Size{Width: 420, Height: 896}},
		{name: "03-tab-host", host: protoHostTab, size: gfx.Size{Width: 1314, Height: 860}},
		{name: "04-tab-inspector", host: protoHostTab, size: gfx.Size{Width: 1314, Height: 860}, set: func(pp *protoParity, conv *agentConversation) {
			pp.h.app.agentInspectorOf(conv).open = true
		}},
		{name: "05-sidebar-inspector", host: protoHostSidebar, size: gfx.Size{Width: 420, Height: 896}, set: func(pp *protoParity, conv *agentConversation) {
			pp.h.app.agentInspectorOf(conv).open = true
		}},
		{name: "31-all-in-editor", host: protoHostSidebar, size: gfx.Size{Width: 420, Height: 896}, set: func(pp *protoParity, conv *agentConversation) {
			question, queue := agentShellOtherConversations(pp.catalog)
			question.transcript.ActiveTurn = 0
			queue.transcript.Interaction = &agents.InteractionState{Questions: []agents.QuestionRequest{{Request: "q-shell", Questions: []agents.Question{{ID: "confirm", Title: "Continue?"}}}}}
			pp.h.app.agentsView.conversations = []*agentConversation{conv, question, queue}
			for index, each := range pp.h.app.agentsView.conversations {
				each.tab = index + 1
			}
		}},
		{name: "32-overview-empty", host: protoHostTab, size: gfx.Size{Width: 1314, Height: 860}, set: func(_ *protoParity, conv *agentConversation) {
			conv.transcript.Files.Session = nil
			conv.transcript.Plan = nil
		}},
		{name: "33-overview-review-only", host: protoHostTab, size: gfx.Size{Width: 1314, Height: 860}, set: func(_ *protoParity, conv *agentConversation) {
			conv.transcript.Plan = nil
		}},
		{name: "06-switcher-popover", host: protoHostSidebar, size: gfx.Size{Width: 420, Height: 896}, set: func(pp *protoParity, _ *agentConversation) {
			pp.h.app.agentsView.menu = agentsMenuSwitch
		}},
		{name: "07-agent-picker", host: protoHostSidebar, size: gfx.Size{Width: 420, Height: 896}, set: func(pp *protoParity, _ *agentConversation) {
			pp.h.app.agentsView.menu = agentsMenuNew
		}},
		{name: "08-more-popover", host: protoHostSidebar, size: gfx.Size{Width: 420, Height: 896}, set: func(pp *protoParity, _ *agentConversation) {
			pp.h.app.agentsView.menu = agentsMenuMore
		}},
		{name: "09-history-view", host: protoHostSidebar, size: gfx.Size{Width: 420, Height: 896}, set: func(pp *protoParity, _ *agentConversation) {
			pp.h.app.agentsView.tab = agentsTabHistory
			pp.h.app.agentsView.history = agentShellHistory(pp.catalog, pp.h.app.now())
		}},
		{name: "09-tab-history-view", host: protoHostTab, size: gfx.Size{Width: 1314, Height: 860}, set: func(pp *protoParity, _ *agentConversation) {
			pp.h.app.agentsView.tab = agentsTabHistory
			pp.h.app.agentsView.history = agentShellHistory(pp.catalog, pp.h.app.now())
		}},
		{name: "10-history-filter", host: protoHostSidebar, size: gfx.Size{Width: 420, Height: 896}, set: func(pp *protoParity, _ *agentConversation) {
			pp.h.app.agentsView.tab = agentsTabHistory
			pp.h.app.agentsView.history = agentShellHistory(pp.catalog, pp.h.app.now())
			pp.h.app.agentsView.history.popup = agentPopupFilter
		}},
		{name: "20-attn-toast", host: protoHostSidebar, size: gfx.Size{Width: 420, Height: 896}, set: func(pp *protoParity, conv *agentConversation) {
			agentShellToast(pp, conv)
		}},
		{name: "21-new-empty-conv", host: protoHostSidebar, size: gfx.Size{Width: 420, Height: 896}, set: func(pp *protoParity, conv *agentConversation) {
			conv.title = "新对话"
			conv.transcript = agents.NewTranscript("ses_shell_empty", pp.catalog[0].PluginID, pp.catalog[0].AgentID)
		}},
		{name: "22-dormant-record", host: protoHostSidebar, size: gfx.Size{Width: 420, Height: 896}, set: func(pp *protoParity, conv *agentConversation) {
			pp.h.app.agentsView.tab = agentsTabHistory
			pp.h.app.agentsView.history = agentShellHistory(pp.catalog, pp.h.app.now())
			record := agentShellRecord(pp, pp.h.app.agentsView.history.sessions[1])
			pp.h.app.agentsView.history.record = record
		}},
		{name: "22-tab-dormant-record", host: protoHostTab, size: gfx.Size{Width: 1314, Height: 860}, set: func(pp *protoParity, conv *agentConversation) {
			conv.tab = 1
			pp.h.app.agentsView.tab = agentsTabHistory
			pp.h.app.agentsView.history = agentShellHistory(pp.catalog, pp.h.app.now())
			record := agentShellRecord(pp, pp.h.app.agentsView.history.sessions[1])
			record.conversation.tab = 1
			pp.h.app.agentsView.history.record = record
		}},
	}
	for _, scene := range scenes {
		scene := scene
		t.Run(scene.name, func(t *testing.T) {
			protoParityLooks(t, func(pp *protoParity) {
				conv := agentShellDefaultConversation(pp.catalog[0], pp.project)
				if scene.name == "03-tab-host" || scene.name == "04-tab-inspector" {
					question, queue := agentShellOtherConversations(pp.catalog)
					pp.h.app.agentsView.conversations = []*agentConversation{conv, question, queue}
				}
				if scene.name == "01-sidebar-default" || scene.name == "21-new-empty-conv" {
					agentShellHeaderSessions(pp)
					if scene.name == "21-new-empty-conv" {
						pp.h.app.agentsView.conversations = append(pp.h.app.agentsView.conversations, agentShellDefaultConversation(pp.catalog[1], pp.project))
					}
				}
				if scene.name == "06-switcher-popover" {
					question, queue := agentShellOtherConversations(pp.catalog)
					pp.h.app.agentsView.conversations = []*agentConversation{conv, question, queue}
				}
				if scene.name == "20-attn-toast" {
					question, _ := agentShellOtherConversations(pp.catalog)
					pp.h.app.agentsView.conversations = []*agentConversation{conv, question}
					pp.h.app.agentsView.current = 0
					pp.agentsWindow(true)
				} else {
					pp.show(conv, scene.host)
				}
				root := pp.fit(conv, scene.host, scene.size)
				if scene.set != nil {
					scene.set(pp, conv)
				}
				pp.frame()
				if scene.name == "09-history-view" || scene.name == "09-tab-history-view" || scene.name == "10-history-filter" || strings.HasPrefix(scene.name, "22-") {
					if scene.name == "09-history-view" {
						pp.h.driver.Move(root.X+16, root.Y+155)
						pp.frame()
					}
					if scene.name == "22-dormant-record" {
						pp.h.driver.Move(root.X+20, root.Y+58)
						pp.frame()
					}
					agentShellCaptureAtRoot(pp, "shell-"+scene.name, scene.host, root)
					if scene.name == "10-history-filter" {
						dump := protoDumpOf(pp.h.driver.Snapshot(), root)
						dump.Scene, dump.Host, dump.Theme, dump.Language = "shell-"+scene.name, string(scene.host), pp.look.theme, pp.look.language
						agentShellAssertPopover(pp.t, dump)
					}
					if scene.name == "09-history-view" || scene.name == "09-tab-history-view" {
						dump := protoDumpOf(pp.h.driver.Snapshot(), root)
						agentShellAssertHistory(pp.t, dump, scene.host)
						if scene.name == "09-history-view" {
							agentShellAssertHistoryHover(pp.t, dump, pp.h.app.agentTokens().surfaceHover)
						}
					}
					if strings.HasPrefix(scene.name, "22-") {
						dump := protoDumpOf(pp.h.driver.Snapshot(), root)
						dump.Scene, dump.Host, dump.Theme, dump.Language = "shell-"+scene.name, string(scene.host), pp.look.theme, pp.look.language
						agentShellAssertRecordBanner(pp.t, dump)
						if scene.name == "22-dormant-record" {
							agentShellAssertBannerText(pp.t, dump, "desktop.agents.record.readOnlyPreview")
						}
						if scene.name == "22-tab-dormant-record" {
							agentShellAssertNoRecordOpenAction(pp.t, dump)
						} else {
							agentShellAssertRecordBackHover(pp.t, dump, pp.h.app.agentTokens().textPrimary)
						}
					}
				} else {
					var dump protoDump
					if scene.name == "31-all-in-editor" {
						pp.h.driver.Move(root.X+50, root.Y+165)
						pp.frame()
						agentShellCaptureAtRoot(pp, "shell-"+scene.name, scene.host, root)
						dump = protoDumpOf(pp.h.driver.Snapshot(), root)
						dump.Scene, dump.Host, dump.Theme, dump.Language = "shell-"+scene.name, string(scene.host), pp.look.theme, pp.look.language
					} else if scene.name == "32-overview-empty" || scene.name == "33-overview-review-only" {
						dump = pp.capture("shell-"+scene.name, conv, scene.host)
						found := false
						for _, hit := range dump.Hits {
							if hit.Label == i18n.Shared(pp.h.app.language(), "desktop.agents.overview.sessionTitle") {
								found = true
								if scene.name == "32-overview-empty" {
									t.Error("overview card shown without changes or plan items")
								}
							}
						}
						if scene.name == "32-overview-empty" && found {
							t.Error("overview card should be absent")
						}
						if scene.name == "33-overview-review-only" {
							rows := 0
							for _, hit := range dump.Hits {
								if hit.Label == i18n.Shared(pp.h.app.language(), "desktop.agents.overview.reviewLabel") || hit.Label == i18n.Shared(pp.h.app.language(), "desktop.agents.overview.usageLabel") {
									rows++
								}
							}
							if rows != 2 {
								t.Errorf("review-only overview rows = %d, want review and usage", rows)
							}
						}
					} else {
						dump = pp.capture("shell-"+scene.name, conv, scene.host)
					}
					if scene.name == "31-all-in-editor" && pp.look.theme == "dark" && pp.look.language == "zh-Hans" {
						agentShellAssertEditorSessions(t, dump)
						agentShellAssertEditorSessionsHover(t, dump, pp.h.app.agentTokens().surface, pp.h.app.agentTokens().accentBorder)
						dockHit := protoHit{}
						for _, hit := range dump.Hits {
							if hit.Label == i18n.Shared(pp.h.app.language(), "desktop.agents.editorList.dockBack") {
								dockHit = hit
								break
							}
						}
						if dockHit.Rect.Width == 0 {
							t.Fatal("missing first editor card dock-back hit")
						}
						nextTab := pp.h.app.agentsView.nextTab
						if err := pp.h.driver.Click(root.X+dockHit.Rect.X+dockHit.Rect.Width/2, root.Y+dockHit.Rect.Y+dockHit.Rect.Height/2); err != nil {
							t.Fatalf("click first editor card dock-back button: %v", err)
						}
						pp.frame()
						if conv.tab != 0 {
							t.Errorf("dock-back click left first conversation in tab %d", conv.tab)
						}
						if pp.h.app.agentsView.nextTab != nextTab {
							t.Errorf("dock-back click changed next editor tab id from %d to %d", nextTab, pp.h.app.agentsView.nextTab)
						}
					}
					if scene.name == "01-sidebar-default" || scene.name == "21-new-empty-conv" {
						agentShellAssertHeader(pp.t, dump, pp.h.app.language(), 0)
					}
					if scene.name == "03-tab-host" || scene.name == "04-tab-inspector" {
						agentShellAssertTabHeader(pp.t, dump)
					}
					if scene.name == "04-tab-inspector" || scene.name == "05-sidebar-inspector" {
						agentShellAssertInspector(pp.t, dump)
					}
					if scene.name == "06-switcher-popover" || scene.name == "07-agent-picker" || scene.name == "08-more-popover" || scene.name == "10-history-filter" {
						agentShellAssertPopover(pp.t, dump)
					}
				}
			})
		})
	}
	for _, width := range []int{880, 1180} {
		width := width
		t.Run("30-inspector-"+itoaShell(width), func(t *testing.T) {
			protoParityLooks(t, func(pp *protoParity) {
				conv := agentShellDefaultConversation(pp.catalog[0], pp.project)
				pp.show(conv, protoHostSidebar)
				pp.fit(conv, protoHostSidebar, gfx.Size{Width: float32(width - 2), Height: 886})
				pp.h.app.agentInspectorOf(conv).open = true
				pp.frame()
				dump := pp.capture("shell-30-inspector-"+itoaShell(width), conv, protoHostSidebar)
				agentShellAssertInspector(t, dump)
			})
		})
	}
	for _, width := range []int{340, 420, 600, 880, 1180} {
		width := width
		t.Run("30-standalone-"+itoaShell(width), func(t *testing.T) {
			name := "30-standalone-" + itoaShell(width)
			protoParityLooks(t, func(pp *protoParity) {
				conv := agentShellDefaultConversation(pp.catalog[0], pp.project)
				agentShellHeaderSessions(pp)
				pp.show(conv, protoHostSidebar)
				pp.fit(conv, protoHostSidebar, gfx.Size{Width: float32(width - 2), Height: 886})
				dump := pp.capture("shell-"+name, conv, protoHostSidebar)
				agentShellAssertHeader(pp.t, dump, pp.h.app.language(), width)
				if width == 1180 {
					if pp.look.theme == "dark" && pp.look.language == "zh-Hans" {
						pp.h.driver.Move(dump.Root.X+1000, dump.Root.Y+105)
						pp.frame()
						dump = pp.capture("shell-"+name+"-hover", conv, protoHostSidebar)
						agentShellAssertOverviewHover(t, dump, pp.h.app.agentTokens().surfaceHover, pp.h.app.agentTokens().textPrimary)
					}
					agentShellAssertOverview(pp.t, dump, pp.h.app.language())
				}
			})
		})
	}
}

func agentShellAssertOverviewHover(t *testing.T, dump protoDump, fill, ink gfx.Color) {
	t.Helper()
	// prototype.html CSS L735, .overview-row:hover; 30-1180-dark-overview-detail.json.
	row := protoRect{X: 993, Y: 94.8, Width: 156, Height: 26}
	found := false
	for _, box := range dump.Boxes {
		if box.Kind == "rect" && agentShellRectNear(box.Rect, row, 1) && box.Color == protoColor(fill) {
			found = true
		}
	}
	if !found {
		t.Errorf("hover fill missing on first overview row, want %s", protoColor(fill))
	}
	labelFound := false
	for _, text := range dump.Texts {
		if text.Text == "审阅变更" && text.Color != protoColor(ink) {
			t.Errorf("hover label color = %s, want %s", text.Color, protoColor(ink))
		}
		if text.Text == "审阅变更" {
			labelFound = true
		}
	}
	if !labelFound {
		t.Error("missing hovered overview review label")
	}
}

func agentShellAssertPopover(t *testing.T, dump protoDump) {
	t.Helper()
	// Prototype geometry literals come from the named dark probes and prototype.html CSS 1433–1450.
	want := map[string]protoRect{
		"06-switcher-popover": {X: 8, Y: 38, Width: 352, Height: 227.5},
		"07-agent-picker":     {X: 74, Y: 38, Width: 372, Height: 208.25},
		"08-more-popover":     {X: 184, Y: 38, Width: 228, Height: 151},
		"10-history-filter":   {X: 152, Y: 76, Width: 256, Height: 187},
	}
	scene := strings.TrimPrefix(dump.Scene, "shell-")
	popover, ok := want[scene]
	if !ok {
		t.Fatalf("no popover geometry for %q", dump.Scene)
	}
	regionFound := false
	for _, hit := range dump.Hits {
		if hit.Role == "region" && agentShellRectNear(protoRect{X: hit.Rect.X, Y: hit.Rect.Y, Width: hit.Rect.Width, Height: hit.Rect.Height}, popover, 1) {
			regionFound = true
		}
	}
	if !regionFound {
		regionProbe := "06-dark.json"
		if scene == "07-agent-picker" {
			regionProbe = "07-dark.json"
		}
		if scene == "10-history-filter" {
			regionProbe = "10-dark.json"
		}
		if scene != "07-agent-picker" {
			t.Errorf("%s popover region missing or misplaced, want %+v from %s", scene, popover, regionProbe)
		}
	}
	if scene == "06-switcher-popover" {
		lang := languageFromShellDump(dump)
		newLabel := i18n.Shared(lang, "desktop.agents.new")
		historyLabel := i18n.Shared(lang, "desktop.agents.history")
		newHit, historyHit := agentShellHitBelow(dump, newLabel, 200), agentShellHitBelow(dump, historyLabel, 200)
		if newHit.Rect.Height == 0 || historyHit.Rect.Height == 0 {
			t.Errorf("switcher footer hits missing: new=%+v history=%+v", newHit.Rect, historyHit.Rect)
		}
		if _, found := agentShellTextByValue(dump, newLabel); !found {
			t.Errorf("switcher footer text %q is not rendered", newLabel)
		}
		if _, found := agentShellTextByValue(dump, historyLabel); !found {
			t.Errorf("switcher footer text %q is not rendered", historyLabel)
		}
		if dump.Theme != "dark" || dump.Language != "zh-Hans" {
			return
		}
		checks := []struct {
			label string
			want  protoRect
		}{
			{i18n.Shared(lang, "desktop.agents.switcher.search"), protoRect{X: 39, Y: 45, Width: 309, Height: 24}},
			{newLabel, protoRect{X: 15, Y: 230.5, Width: 273.9, Height: 28}},
			{historyLabel, protoRect{X: 292.9, Y: 230.5, Width: 60.1, Height: 28}},
		}
		for _, check := range checks {
			hit := agentShellHitByLabel(dump, check.label)
			if check.label == i18n.Shared(lang, "desktop.agents.new") || check.label == i18n.Shared(lang, "desktop.agents.history") {
				hit = agentShellHitBelow(dump, check.label, 200)
			}
			if hit.Rect.Height == 0 {
				t.Errorf("missing switcher control %q", check.label)
				continue
			}
			if math.Abs(float64(hit.Rect.Y-check.want.Y)) > 1 || math.Abs(float64(hit.Rect.Height-check.want.Height)) > 1 {
				t.Errorf("switcher control %q rect=%+v, want %+v from 06-dark.json", check.label, hit.Rect, check.want)
			}
			if check.label == i18n.Shared(lang, "desktop.agents.new") && math.Abs(float64(hit.Rect.X-check.want.X)) > 1 {
				t.Errorf("switcher new action x=%.2f, want %.1f from 06-dark.json", hit.Rect.X, check.want.X)
			}
			if check.label == i18n.Shared(lang, "desktop.agents.history") && math.Abs(float64(hit.Rect.X+hit.Rect.Width-353)) > 1 {
				t.Errorf("switcher history action right edge=%.2f, want 353 from 06-dark.json", hit.Rect.X+hit.Rect.Width)
			}
		}
		for _, check := range []struct {
			text string
			want protoRect
		}{
			{"重构订单幂等校验", protoRect{X: 47, Y: 85, Width: 245.5, Height: 16.5}},
			{"排查 HikariCP 连接池泄漏", protoRect{X: 47, Y: 132.5, Width: 245.5, Height: 16.5}},
		} {
			text, found := agentShellTextByValue(dump, check.text)
			if !found {
				t.Errorf("missing switcher session title %q", check.text)
				continue
			}
			if math.Abs(float64(text.Rect.X-check.want.X)) > 1 || math.Abs(float64(text.Rect.Y-check.want.Y)) > 1 || math.Abs(float64(text.Rect.Height-check.want.Height)) > 1 {
				t.Errorf("switcher title %q rect=%+v, want x=%.1f y=%.1f h=%.1f from 06-dark.json", check.text, text.Rect, check.want.X, check.want.Y, check.want.Height)
			}
		}
	}
	if scene == "07-agent-picker" {
		agentShellAssertPicker(t, dump)
	}
	if scene == "08-more-popover" {
		lang := languageFromShellDump(dump)
		for _, check := range []struct {
			label string
			want  protoRect
		}{
			{i18n.SharedFormat(lang, "desktop.agents.openTerminal", map[string]string{"agent": "Sample Agent"}), protoRect{X: 190, Y: 44, Width: 216, Height: 30.5}},
			{i18n.Shared(lang, "desktop.agents.manage"), protoRect{X: 190, Y: 76.5, Width: 216, Height: 30.5}},
			{i18n.Shared(lang, "desktop.agents.closeSession"), protoRect{X: 190, Y: 152.5, Width: 216, Height: 30.5}},
		} {
			hit := agentShellHitByLabel(dump, check.label)
			if hit.Rect.Height == 0 {
				t.Errorf("missing More popover action %q", check.label)
				continue
			}
			if !agentShellRectNear(hit.Rect, check.want, 1) {
				t.Errorf("More action %q rect=%+v, want %+v from 08-dark.json", check.label, hit.Rect, check.want)
			}
		}
	}
	if scene == "10-history-filter" {
		lang := languageFromShellDump(dump)
		workspace := i18n.Shared(lang, "desktop.agents.history.scopeWorkspace")
		project := i18n.Shared(lang, "desktop.agents.history.filter.scopeProject")
		all := i18n.Shared(lang, "desktop.agents.history.scopeAll")
		reset := i18n.Shared(lang, "desktop.agents.history.filter.reset")
		for _, label := range []string{workspace, project, all, reset} {
			if _, found := agentShellTextByValue(dump, label); !found {
				t.Errorf("history filter label %q is not rendered", label)
			}
		}
		if dump.Theme != "dark" || dump.Language != "zh-Hans" {
			return
		}
		for _, check := range []struct {
			label string
			role  string
			want  protoRect
		}{
			{workspace, "button", protoRect{X: 163, Y: 136.5, Width: 51, Height: 24}},
			{project, "button", protoRect{X: 218, Y: 136.5, Width: 62, Height: 24}},
			{all, "button", protoRect{X: 284, Y: 136.5, Width: 40, Height: 24}},
			{reset, "button", protoRect{X: 337, Y: 230, Width: 60, Height: 22}},
		} {
			found := false
			for _, hit := range dump.Hits {
				if hit.Label != check.label || hit.Role != check.role {
					continue
				}
				found = true
				if !agentShellRectNear(hit.Rect, check.want, 1) {
					t.Errorf("filter control %q rect=%+v, want %+v from 10-dark.json", check.label, hit.Rect, check.want)
				}
				break
			}
			if !found {
				t.Errorf("missing history filter control %q", check.label)
			}
		}
		buttonRects := make([]protoRect, 0, 4)
		for _, hit := range dump.Hits {
			if hit.Role == "button" && (hit.Label == workspace || hit.Label == project || hit.Label == all || hit.Label == reset) {
				buttonRects = append(buttonRects, hit.Rect)
			}
		}
		for _, label := range []string{workspace, project, all, reset} {
			text, textFound := agentShellTextByValue(dump, label)
			var parent protoRect
			for _, hit := range dump.Hits {
				if hit.Role == "button" && hit.Label == label {
					parent = hit.Rect
					break
				}
			}
			if !textFound || text.Cut || text.Rect.X < parent.X+8 || text.Rect.X+text.Rect.Width > parent.X+parent.Width-8 ||
				text.Rect.Y < parent.Y+1 || text.Rect.Y+text.Rect.Height > parent.Y+parent.Height-1 {
				t.Errorf("filter label %q text=%+v found=%t is missing, truncated, or outside button %+v", label, text, textFound, parent)
			}
		}
		if dump.Language == "en" {
			for index, rect := range buttonRects {
				if rect.Width <= 0 || rect.Height != 24 || index > 0 && rect.X < buttonRects[index-1].X+buttonRects[index-1].Width {
					t.Errorf("English filter button %d has invalid or overlapping rect %+v", index, rect)
				}
			}
			return
		}
		for _, title := range []string{i18n.Shared(lang, "desktop.agents.history.filter.title"), i18n.Shared(lang, "desktop.agents.history.filter.agentHeading")} {
			text, found := agentShellTextByValue(dump, title)
			if !found {
				t.Errorf("missing history filter heading %q", title)
				continue
			}
			wantY := float32(87)
			if title != i18n.Shared(lang, "desktop.agents.history.filter.title") {
				wantY = 170.5
			}
			if text.Rect.X < 150 || math.Abs(float64(text.Rect.Y-wantY)) > 1 {
				t.Errorf("filter heading %q rect=%+v, want x>=150 y=%.1f from 10-dark.json", title, text.Rect, wantY)
			}
		}
		scopeHeading := i18n.Shared(lang, "desktop.agents.history.filterScopeShort")
		text, found := agentShellTextByValue(dump, scopeHeading)
		if !found {
			t.Errorf("missing history filter heading %q", scopeHeading)
		} else if text.Rect.X < 150 || math.Abs(float64(text.Rect.Y-115)) > 1 {
			t.Errorf("history filter heading %q rect=%+v, want x>=150 y=115 from 10-dark.json", scopeHeading, text.Rect)
		}
	}
}

func agentShellAssertPicker(t *testing.T, dump protoDump) {
	t.Helper()
	lang := languageFromShellDump(dump)
	// Prototype selectors and literals come from CSS 1452–1499 and 07-dark.json.
	// Using ui.Scroll with MaxHeight(260) preserves full list padding (5*2) and row gap (2)
	// so the second 46.5pt row is not clipped into the 37pt footer (208.25 = 196.25 + 12).
	popover := protoRect{Width: 372, Height: 208.25}
	for _, hit := range dump.Hits {
		if hit.Role == "region" && math.Abs(float64(hit.Rect.Width-372)) <= 1 {
			popover = hit.Rect
			break
		}
	}
	if math.Abs(float64(popover.Width-372)) > 1 || math.Abs(float64(popover.Height-208.25)) > 1 || math.Abs(float64(popover.Y-38)) > 1 || popover.X+popover.Width > 412 {
		t.Errorf("picker panel rect=%+v, want width=372 height=208.25 y=38 and right edge <=412", popover)
	}
	searchLabel := i18n.Shared(lang, "desktop.agents.picker.searchLabel")
	search := agentShellHitByLabel(dump, searchLabel)
	if search.Rect.Width == 0 {
		t.Errorf("picker search field %q missing", searchLabel)
	} else if !agentShellRectNear(search.Rect, protoRect{X: popover.X + 31, Y: popover.Y + 38.25, Width: 329, Height: 16.5}, 1) {
		t.Errorf("picker search field rect = %+v, want panel-relative x=31 y=38.25 w=329 h=16.5", search.Rect)
	}

	agentRows := make([]protoHit, 0, 2)
	for _, hit := range dump.Hits {
		if hit.Role == "button" && (hit.Label == "Sample Agent" || hit.Label == "Other Agent") {
			agentRows = append(agentRows, hit)
		}
	}
	if len(agentRows) != 2 {
		t.Errorf("picker agent rows = %d, want two fixture rows", len(agentRows))
	}
	for index, hit := range agentRows {
		want := protoRect{X: popover.X + 7, Y: popover.Y + 68.25 + float32(index)*48.5, Width: 358, Height: 46.5}
		if !agentShellRectNear(hit.Rect, want, 1) {
			t.Errorf("picker row %d rect = %+v, want %+v from 07-dark.json .picker-row", index, hit.Rect, want)
		}
		titleFound := false
		for _, text := range dump.Texts {
			if text.Text == hit.Label && math.Abs(float64(text.Rect.X-(popover.X+40))) <= 1 && math.Abs(float64(text.Rect.Y-(want.Y+4.75))) <= 1 {
				titleFound = true
			}
		}
		if !titleFound {
			t.Errorf("picker row %q has no title text at panel-relative x=46, y=%.1f", hit.Label, want.Y+4.75)
		}
	}

	footerFound := false
	installedCount := i18n.SharedFormat(lang, "desktop.agents.picker.installedCount", map[string]string{"count": "2"})
	for _, text := range dump.Texts {
		if text.Text == installedCount {
			footerFound = math.Abs(float64(text.Rect.Y-(popover.Y+178.75))) <= 1
		}
	}
	if !footerFound {
		t.Error("picker installed-count footer text missing near y=216.75")
	}
	market := i18n.Shared(lang, "desktop.agents.openMarketplace")
	if _, found := agentShellTextByValue(dump, market); !found {
		t.Errorf("picker footer action %q is not rendered", market)
	}
}

func agentShellTextByValue(dump protoDump, value string) (protoText, bool) {
	for _, text := range dump.Texts {
		if text.Text == value {
			return text, true
		}
	}
	return protoText{}, false
}

func languageFromShellDump(dump protoDump) i18n.Language {
	if dump.Language == "en" {
		return i18n.English
	}
	return i18n.Chinese
}

func agentShellHitByLabel(dump protoDump, label string) protoHit {
	for _, hit := range dump.Hits {
		if hit.Label == label {
			return hit
		}
	}
	return protoHit{}
}

func agentShellHitBelow(dump protoDump, label string, y float32) protoHit {
	for _, hit := range dump.Hits {
		if hit.Label == label && hit.Rect.Y >= y {
			return hit
		}
	}
	return protoHit{}
}

func agentShellAssertOverview(t *testing.T, dump protoDump, lang i18n.Language) {
	t.Helper()
	for _, hit := range dump.Hits {
		if hit.Label == i18n.Shared(lang, "desktop.agents.overview.sessionTitle") {
			// prototype.html CSS L719, .overview-float; 30-1180-dark.json.
			agentShellNear(t, "overview x", hit.Rect.X, 982)
			agentShellNear(t, "overview y", hit.Rect.Y, 60)
			agentShellNear(t, "overview width", hit.Rect.Width, 178)
			agentShellNear(t, "overview height", hit.Rect.Height, 135.75)
			titleFound := false
			for _, text := range dump.Texts {
				if text.Text == hit.Label {
					titleFound = true
					agentShellNear(t, "overview title x", text.Rect.X, 993)
					agentShellNear(t, "overview title y", text.Rect.Y, 71)
					agentShellNear(t, "overview title font size", text.Size, 10.5)
				}
			}
			if !titleFound {
				t.Errorf("missing overview title text %q", hit.Label)
			}
			rows := []struct {
				label, value string
				y            float32
			}{{i18n.Shared(lang, "desktop.agents.overview.reviewLabel"), i18n.SharedFormat(lang, "desktop.agents.overview.reviewValue", map[string]string{"count": "3"}), 94.8},
				{i18n.Shared(lang, "desktop.agents.overview.planLabel"), i18n.SharedFormat(lang, "desktop.agents.overview.planValue", map[string]string{"done": "3", "total": "4"}), 126.8},
				{i18n.Shared(lang, "desktop.agents.overview.usageLabel"), i18n.SharedFormat(lang, "desktop.agents.overview.usageValue", map[string]string{"percent": "38"}), 158.8}}
			for _, row := range rows {
				found := false
				for _, rowHit := range dump.Hits {
					if rowHit.Label == row.label && rowHit.Rect.X > 900 {
						found = true
						agentShellNear(t, row.label+" x", rowHit.Rect.X, 993)
						agentShellNear(t, row.label+" y", rowHit.Rect.Y, row.y)
						agentShellNear(t, row.label+" width", rowHit.Rect.Width, 156)
						agentShellNear(t, row.label+" height", rowHit.Rect.Height, 26)
					}
				}
				if !found {
					t.Errorf("missing overview row hit %q", row.label)
				}
				valueFound := false
				for _, text := range dump.Texts {
					if text.Text == row.value && text.Mono && text.Rect.X >= 1080 && text.Rect.X+text.Rect.Width <= 1144 &&
						text.Rect.Y > row.y-2 && text.Rect.Y < row.y+28 {
						valueFound = true
						agentShellNear(t, row.label+" value right", text.Rect.X+text.Rect.Width, 1143)
					}
				}
				if !valueFound {
					t.Errorf("missing overview value %q", row.value)
				}
			}
			for _, box := range dump.Boxes {
				if box.Kind == "rect" && box.Rect.X >= 993 && box.Rect.X < 1149 && box.Rect.Y >= 94 && box.Rect.Y < 185 &&
					box.Rect.Width <= 20 && box.Rect.Height <= 20 {
					t.Errorf("unexpected icon box inside overview row: %+v", box.Rect)
				}
			}
			return
		}
	}
	t.Fatal("missing floating overview hit")
}

func agentShellAssertEditorSessions(t *testing.T, dump protoDump) {
	t.Helper()
	find := func(want string) protoText {
		for _, item := range dump.Texts {
			if item.Text == want {
				return item
			}
		}
		t.Errorf("missing editor overview text %q", want)
		return protoText{}
	}
	// probe 31-all-in-editor-dark.json and prototype CSS 1392–1403.
	heading := find("当前打开的会话都在编辑器标签页中")
	agentShellNear(t, "editor heading x", heading.Rect.X, 36)
	agentShellNear(t, "editor heading y", heading.Rect.Y, 74)
	agentShellNear(t, "editor heading height", heading.Rect.Height, 19.5)
	hint := protoText{}
	for _, item := range dump.Texts {
		if strings.HasPrefix(item.Text, "点击卡片可跳转到对应标签页") {
			hint = item
			break
		}
	}
	if hint.Text == "" {
		t.Error("missing editor overview hint")
	}
	agentShellNear(t, "editor hint x", hint.Rect.X, 36)
	agentShellNear(t, "editor hint y", hint.Rect.Y, 99.5)
	// Probe 31-all-in-editor-dark.json, prototype CSS 1392–1403.
	titles := []string{"重构订单幂等校验", "排查 HikariCP 连接池泄漏", "优化订单导出分页与索引"}
	cardYs := []float32{147.5, 216.75, 286}
	cards := make([]protoHit, len(titles))
	for index, title := range titles {
		found := false
		for _, hit := range dump.Hits {
			if hit.Label == title {
				cards[index] = hit
				found = true
				break
			}
		}
		if !found {
			t.Errorf("missing editor card %q", title)
		}
		agentShellNear(t, fmt.Sprintf("editor card %d x", index), cards[index].Rect.X, 36)
		agentShellNear(t, fmt.Sprintf("editor card %d y", index), cards[index].Rect.Y, cardYs[index])
		agentShellNear(t, fmt.Sprintf("editor card %d width", index), cards[index].Rect.Width, 356)
		agentShellNear(t, fmt.Sprintf("editor card %d height", index), cards[index].Rect.Height, 57.25)
	}
	for index, title := range titles {
		found := false
		var titleText protoText
		for _, item := range dump.Texts {
			if item.Text == title {
				found = true
				titleText = item
				wantX := float32(74)
				if index == 2 {
					wantX = 69
				}
				agentShellNear(t, fmt.Sprintf("editor title %d x", index), item.Rect.X, wantX)
				agentShellNear(t, fmt.Sprintf("editor title %d y", index), item.Rect.Y, cards[index].Rect.Y+11)
			}
		}
		if !found {
			t.Errorf("missing editor title %q", title)
		}
		subFound := false
		for _, item := range dump.Texts {
			if strings.Contains(item.Text, " · ") && math.Abs(float64(item.Rect.Y-(titleText.Rect.Y+18.75))) <= 1 {
				subFound = true
				agentShellNear(t, fmt.Sprintf("editor subtitle %d y", index), item.Rect.Y, titleText.Rect.Y+18.75)
			}
		}
		if !subFound {
			t.Errorf("missing editor subtitle for %q", title)
		}
	}
	badgeFound := false
	for _, box := range dump.Boxes {
		if box.Kind == "rect" && agentShellRectNear(box.Rect, protoRect{X: 48, Y: 167.5, Width: 17, Height: 17}, 1) {
			badgeFound = true
		}
	}
	if !badgeFound {
		t.Error("missing first editor card's 17 by 17 agent badge")
	}
	dockFound, newFound := false, false
	for _, hit := range dump.Hits {
		if hit.Label == i18n.Shared(i18n.Chinese, "desktop.agents.editorList.dockBack") {
			dockFound = true
			agentShellNear(t, "dock button x", hit.Rect.X, 354)
			agentShellNear(t, "dock button width", hit.Rect.Width, 26)
			agentShellNear(t, "dock button height", hit.Rect.Height, 26)
		}
		if hit.Label == i18n.Shared(i18n.Chinese, "desktop.agents.editorList.newInSidebar") {
			newFound = true
			agentShellNear(t, "new button x", hit.Rect.X, 36)
			agentShellNear(t, "new button y", hit.Rect.Y, 359.25)
			agentShellNear(t, "new button width", hit.Rect.Width, 356)
			agentShellNear(t, "new button height", hit.Rect.Height, 27)
		}
	}
	if !dockFound {
		t.Error("missing editor-list dock-back hit")
	}
	if !newFound {
		t.Error("missing editor-list new-session hit")
	}
}

func agentShellAssertEditorSessionsHover(t *testing.T, dump protoDump, fill, border gfx.Color) {
	t.Helper()
	// Probe 31-all-in-editor-dark.json, prototype CSS 1403, first .editor-sess-card:hover.
	outer := protoRect{X: 36, Y: 147.5, Width: 356, Height: 57.5}
	inner := protoRect{X: 37, Y: 148.5, Width: 354, Height: 55.5}
	foundFill, foundBorder := false, false
	for _, box := range dump.Boxes {
		if box.Kind != "rect" {
			continue
		}
		if agentShellRectNear(box.Rect, inner, 1) && box.Color == protoColor(fill) {
			foundFill = true
		}
		if agentShellRectNear(box.Rect, outer, 1) && box.Color == protoColor(border) {
			foundBorder = true
		}
	}
	if !foundFill {
		t.Errorf("hovered editor card fill missing, want %s", protoColor(fill))
	}
	if !foundBorder {
		t.Errorf("hovered editor card border missing, want %s", protoColor(border))
	}
}

func agentShellAssertNoRecordOpenAction(t *testing.T, dump protoDump) {
	t.Helper()
	lang := i18n.English
	if dump.Language == "zh-Hans" {
		lang = i18n.Chinese
	}
	openLabel := i18n.Shared(lang, "desktop.agents.openInEditor")
	openText := i18n.Shared(lang, "desktop.agents.record.openTab")
	for _, hit := range dump.Hits {
		insideBanner := hit.Rect.Y >= 44 && hit.Rect.Y+hit.Rect.Height <= 81
		if hit.Label == openLabel && insideBanner {
			t.Errorf("tab-host record banner has open action hit %q in rect %+v", hit.Label, hit.Rect)
		}
	}
	for _, text := range dump.Texts {
		if text.Text == openText {
			t.Errorf("tab-host record banner has open action text %q", text.Text)
		}
	}
}

func agentShellAssertHistoryHover(t *testing.T, dump protoDump, hover gfx.Color) {
	t.Helper()
	for _, box := range dump.Boxes {
		if box.Kind == "rect" && math.Abs(float64(box.Rect.X-8)) <= 1 && math.Abs(float64(box.Rect.Y-147)) <= 1 &&
			math.Abs(float64(box.Rect.Width-404)) <= 1 && math.Abs(float64(box.Rect.Height-55.75)) <= 1 && box.Color == protoColor(hover) {
			return
		}
	}
	t.Errorf("history row hover fill for (8,147,404,55.75) missing %s", protoColor(hover))
}

func agentShellAssertRecordBanner(t *testing.T, dump protoDump) {
	t.Helper()
	labels := map[string]*protoHit{}
	for i := range dump.Hits {
		hit := &dump.Hits[i]
		labels[hit.Label] = hit
	}
	back := labels[i18n.Shared(i18n.Chinese, "desktop.agents.record.bannerBack")]
	if back == nil {
		back = labels[i18n.Shared(i18n.English, "desktop.agents.record.bannerBack")]
	}
	open := labels[i18n.Shared(i18n.Chinese, "desktop.agents.openInEditor")]
	if open == nil {
		open = labels[i18n.Shared(i18n.English, "desktop.agents.openInEditor")]
	}
	if back == nil || (dump.Host != string(protoHostTab) && open == nil) {
		t.Fatalf("record banner actions missing: back=%v open=%v", back, open)
	}
	// prototype.html L1386, .record-banner; runs/shell/probe/22-dark.json.
	wantBackY := float32(47)
	if dump.Host == string(protoHostTab) {
		wantBackY = 51
	}
	if math.Abs(float64(back.Rect.X-12)) > 1 || math.Abs(float64(back.Rect.Y-wantBackY)) > 1 || math.Abs(float64(back.Rect.Height-22)) > 1 {
		t.Errorf("record back button rect = %+v, want x=12 y=%.0f h=22", back.Rect, wantBackY)
	}
	if open != nil && math.Abs(float64(open.Rect.X+open.Rect.Width-408)) > 1 {
		t.Errorf("record open button right edge = %.2f, want 408", open.Rect.X+open.Rect.Width)
	}
	var banner, pill, stream bool
	bannerY := float32(40)
	streamY := float32(77)
	if dump.Host == string(protoHostTab) {
		bannerY, streamY = 44, 81
	}
	for _, box := range dump.Boxes {
		// prototype.html CSS 1386, .record-banner; runs/shell/probe/22-dark.json.
		banner = banner || math.Abs(float64(box.Rect.Y-bannerY)) <= 1 && math.Abs(float64(box.Rect.Height-37)) <= 1
		// prototype.html record status pill in the banner; runs/shell/probe/22-dark.json.
		pill = pill || math.Abs(float64(box.Rect.Height-20)) <= 1
	}
	for _, hit := range dump.Hits {
		stream = stream || hit.Role == "listbox" && (hit.Label == i18n.Shared(i18n.Chinese, "desktop.agents.transcript") || hit.Label == i18n.Shared(i18n.English, "desktop.agents.transcript")) && hit.Rect.Y >= streamY
	}
	if !banner || !pill || !stream {
		t.Errorf("banner=%v pill=%v transcriptStartsAtOrBelow77=%v", banner, pill, stream)
	}
}

func agentShellAssertRecordBackHover(t *testing.T, dump protoDump, textPrimary gfx.Color) {
	t.Helper()
	lang := i18n.English
	if dump.Language == "zh-Hans" {
		lang = i18n.Chinese
	}
	wantText := i18n.Shared(lang, "desktop.agents.record.bannerBack")
	wantColor := protoColor(textPrimary)
	for _, text := range dump.Texts {
		if text.Text == wantText {
			if text.Color != wantColor {
				t.Errorf("hovered record back text color = %s, want %s", text.Color, wantColor)
			}
			return
		}
	}
	t.Errorf("record back text %q missing after hover", wantText)
}

func TestAgentRecordBannerWarmingText(t *testing.T) {
	protoParityLooks(t, func(pp *protoParity) {
		conv := agentShellDefaultConversation(pp.catalog[0], pp.project)
		pp.show(conv, protoHostSidebar)
		root := pp.fit(conv, protoHostSidebar, gfx.Size{Width: 420, Height: 896})
		pp.h.app.agentsView.tab = agentsTabHistory
		pp.h.app.agentsView.history = agentShellHistory(pp.catalog, pp.h.app.now())
		record := agentShellWarmingRecord(pp, pp.h.app.agentsView.history.sessions[1])
		pp.h.app.agentsView.history.record = record
		pp.h.app.settings.Language = pp.look.language
		pp.frame()
		dump := protoDumpOf(pp.h.driver.Snapshot(), root)
		dump.Scene, dump.Host, dump.Theme, dump.Language = "shell-22-dormant-record", string(protoHostSidebar), pp.look.theme, pp.look.language
		agentShellAssertBannerText(pp.t, dump, "desktop.agents.record.warmingBanner")
	})
}

func agentShellAssertBannerText(t *testing.T, dump protoDump, statusKey string) {
	t.Helper()
	lang := i18n.English
	if dump.Language == "zh-Hans" {
		lang = i18n.Chinese
	}
	wanted := map[string]bool{
		i18n.Shared(lang, "desktop.agents.record.bannerBack"): false,
		i18n.Shared(lang, statusKey):                          false,
		i18n.Shared(lang, "desktop.agents.record.openTab"):    false,
	}
	for _, text := range dump.Texts {
		if _, ok := wanted[text.Text]; ok {
			if text.Cut {
				t.Errorf("record banner text %q is cut", text.Text)
			}
			wanted[text.Text] = true
		}
	}
	for text, found := range wanted {
		if !found {
			t.Errorf("complete record banner text %q is missing", text)
		}
	}
}

func TestAgentShellDockedInspectorResize(t *testing.T) {
	for _, tc := range []struct {
		host protoHost
		size gfx.Size
	}{
		{protoHostSidebar, gfx.Size{Width: 1178, Height: 886}},
		{protoHostTab, gfx.Size{Width: 1314, Height: 860}},
	} {
		t.Run(string(tc.host), func(t *testing.T) {
			protoParityLooks(t, func(pp *protoParity) {
				conv := agentShellDefaultConversation(pp.catalog[0], pp.project)
				pp.show(conv, tc.host)
				root := pp.fit(conv, tc.host, tc.size)
				pp.h.app.agentInspectorOf(conv).open = true
				pp.frame()
				lang := pp.h.app.language()
				read := func() (panel, chat, split protoRect) {
					dump := protoDumpOf(pp.h.driver.Snapshot(), root)
					for _, hit := range dump.Hits {
						switch {
						case hit.Label == i18n.Shared(lang, "desktop.agents.inspector.title") && hit.Rect.Height > 100:
							panel = hit.Rect
						case hit.Role == "slider" && hit.Label == pp.h.app.text.Panel.Resize && hit.Rect.X > 0 && hit.Rect.X < root.Width-200:
							if panel.Width == 0 || math.Abs(float64(panel.X-hit.Rect.X-hit.Rect.Width)) < math.Abs(float64(panel.X-split.X-split.Width)) {
								split = hit.Rect
							}
						}
					}
					chat = protoRect{Width: split.X}
					if panel.Width == 0 || chat.Width == 0 || split.Width == 0 {
						pp.t.Fatalf("missing panel, chat or splitter: %v, %v, %v", panel, chat, split)
					}
					return
				}
				panel, chat, split := read()
				// 04-dark.json and 30-inspector-1180-dark.json, .inspector-panel.
				agentShellNear(pp.t, "default docked width", panel.Width, 288)
				from := gfx.Point{X: root.X + split.X + split.Width/2, Y: root.Y + split.Y + split.Height/2}
				pp.h.drag(from, gfx.Point{X: from.X - 40, Y: from.Y})
				pp.frame()
				resized, narrowed, _ := read()
				agentShellNear(pp.t, "docked width after drag", resized.Width, 328)
				agentShellNear(pp.t, "chat width after drag", narrowed.Width, chat.Width-40)
				focus := gfx.Point{X: from.X - 40, Y: from.Y}
				pp.h.sendClick(focus)
				if err := pp.h.driver.Key(gfx.KeyRight, 0); err != nil {
					pp.t.Fatal(err)
				}
				pp.frame()
				keyWidth, keyChat, _ := read()
				if keyWidth.Width == resized.Width {
					pp.t.Errorf("Right on focused splitter left width unchanged at %g", keyWidth.Width)
				}
				agentShellNear(pp.t, "chat width after arrow key", keyChat.Width, narrowed.Width-(keyWidth.Width-resized.Width))
			})
		})
	}
}

func agentShellAssertInspector(t *testing.T, dump protoDump) {
	t.Helper()
	language := i18n.Chinese
	if dump.Language == "en" {
		language = i18n.English
	}
	label := i18n.Shared(language, "desktop.agents.inspector.title")
	var panel *protoHit
	for i := range dump.Hits {
		if dump.Hits[i].Label == label && dump.Hits[i].Rect.Height > 100 || dump.Scene == "shell-05-sidebar-inspector" && dump.Hits[i].Label == i18n.Shared(language, "desktop.agents.inspector.hide") && dump.Hits[i].Rect.Width == 300 {
			panel = &dump.Hits[i]
			break
		}
	}
	if panel == nil {
		t.Fatal("missing inspector panel hit region")
	}
	want := protoRect{X: 120, Y: 40, Width: 300, Height: 856}
	if dump.Scene == "shell-04-tab-inspector" {
		// 04-dark.json, .inspector-panel.open docked by the >=1080px container rule.
		want = protoRect{X: 1026, Y: 44, Width: 288, Height: 816}
	} else if dump.Scene == "shell-30-inspector-1180" {
		// 30-inspector-1180-dark.json, standalone .inspector-panel docked at root width 1178.
		want = protoRect{X: 890, Y: 44, Width: 288, Height: 842}
	} else if dump.Scene == "shell-30-inspector-880" {
		// 30-inspector-880-dark.json, standalone .inspector-panel over root width 878.
		want = protoRect{X: 578, Y: 44, Width: 300, Height: 842}
	} else {
		// 05-dark.json, .inspector-panel.open overlay at the 420px Agent root.
	}
	agentShellNear(t, "inspector x", panel.Rect.X, want.X)
	agentShellNear(t, "inspector y", panel.Rect.Y, want.Y)
	agentShellNear(t, "inspector width", panel.Rect.Width, want.Width)
	agentShellNear(t, "inspector height", panel.Rect.Height, want.Height)
	if dump.Scene == "shell-05-sidebar-inspector" {
		backdrops := 0
		panels := 0
		backdropShapes := 0
		for _, hit := range dump.Hits {
			if hit.Label == i18n.Shared(language, "desktop.agents.inspector.hide") && hit.Rect.Width == dump.Root.Width {
				backdrops++
			}
			if hit.Label == label && hit.Rect.Height > 100 {
				panels++
			}
		}
		for _, shape := range dump.Shapes {
			if shape.Color == "rgba(0, 0, 0, 0.34)" && shape.Rect.Y >= 40 && shape.Rect.Height > 100 {
				backdropShapes++
			}
		}
		if backdrops != 1 || panels != 1 || backdropShapes != 1 {
			t.Errorf("inspector layers = %d backdrop hits, %d panels, %d backdrop shapes, want 1 each", backdrops, panels, backdropShapes)
		}
	}
	if dump.Scene == "shell-04-tab-inspector" || dump.Scene == "shell-05-sidebar-inspector" {
		wantFill, wantBorder := "rgb(37, 39, 43)", "rgb(57, 60, 68)"
		if dump.Theme == "light" {
			wantFill, wantBorder = "rgb(246, 247, 249)", "rgb(223, 226, 232)"
		}
		fill, border := false, false
		for _, shape := range dump.Shapes {
			if shape.Color == wantFill && math.Abs(float64(shape.Rect.X-panel.Rect.X)) <= 1 && math.Abs(float64(shape.Rect.Width-panel.Rect.Width)) <= 1 {
				fill = true
			}
		}
		for _, box := range dump.Boxes {
			if box.Color == wantBorder && math.Abs(float64(box.Rect.X-panel.Rect.X)) <= 1 && box.Rect.Width <= 1.1 && math.Abs(float64(box.Rect.Height-panel.Rect.Height)) <= 1 {
				border = true
			}
		}
		if dump.Scene == "shell-05-sidebar-inspector" {
			for _, box := range dump.Boxes {
				if box.Color == wantBorder && math.Abs(float64(box.Rect.X-panel.Rect.X)) <= 1 && box.Rect.Width <= 1.1 && math.Abs(float64(box.Rect.Height-panel.Rect.Height)) <= 1 {
					border = true
				}
			}
		}
		if !fill || !border {
			t.Errorf("inspector fill/border present = %v/%v, want %s and %s", fill, border, wantFill, wantBorder)
		}
		overlay := dump.Scene == "shell-05-sidebar-inspector"
		shadowCount, ringCount := 0, 0
		// 05-dark.json and 05-light.json, .inspector-panel box-shadow.
		shadowToken := agentShadow{OffsetY: 14, Blur: 36, Color: gfx.RGBA(0, 0, 0, 0.54), Ring: gfx.RGBA(255, 255, 255, 0.06)}
		if dump.Theme == "light" {
			shadowToken = agentShadow{OffsetY: 12, Blur: 32, Color: gfx.RGBA(15, 23, 42, 0.14), Ring: gfx.RGBA(15, 23, 42, 0.06)}
		}
		wantShadowValue := fmt.Sprintf("0 %g %g 0 %s", shadowToken.OffsetY, shadowToken.Blur, protoColor(shadowToken.Color))
		for _, box := range dump.Boxes {
			if box.Kind == "shadow" && math.Abs(float64(box.Rect.X-panel.Rect.X)) <= 1 && math.Abs(float64(box.Rect.Width-panel.Rect.Width)) <= 1 {
				shadowCount++
				if box.Radius != 0 || box.Shadow != wantShadowValue {
					t.Errorf("overlay shadow radius/value = %g/%q, want 0/%q", box.Radius, box.Shadow, wantShadowValue)
				}
			}
		}
		// Canvas fills clipped at the root edge are reported as triangles.
		for _, shape := range dump.Shapes {
			if shape.Color == protoColor(shadowToken.Ring) && shape.Rect.X == panel.Rect.X-1 &&
				shape.Rect.Width == panel.Rect.Width+1 && shape.Rect.Height >= panel.Rect.Height {
				ringCount++
			}
		}
		if overlay && shadowCount != 1 || !overlay && shadowCount != 0 {
			t.Errorf("inspector shadow count = %d, want overlay=%v", shadowCount, overlay)
		}
		if overlay && ringCount != 1 || !overlay && ringCount != 0 {
			t.Errorf("inspector shadow ring count = %d, want overlay=%v", ringCount, overlay)
		}
	}
}

func itoaShell(value int) string { return strconv.Itoa(value) }

func agentShellHeaderSessions(pp *protoParity) {
	question, queue := agentShellOtherConversations(pp.catalog)
	pp.h.app.agentsView.conversations = []*agentConversation{question, queue}
}

func agentShellNear(t *testing.T, label string, got, want float32) {
	t.Helper()
	if math.Abs(float64(got-want)) > 1 {
		t.Errorf("%s = %.2f, want %.2f ± 1", label, got, want)
	}
}

func agentShellAssertHeader(t *testing.T, dump protoDump, lang i18n.Language, width int) {
	t.Helper()
	hits := make(map[string]protoHit)
	for _, hit := range dump.Hits {
		if hit.Role == "button" && hit.Rect.Y >= 0 && hit.Rect.Y < 20 {
			hits[hit.Label] = hit
		}
	}
	titleText := "重构订单幂等校验"
	if dump.Scene == "shell-21-new-empty-conv" {
		titleText = "新对话"
	}
	switcher, ok := hits[titleText]
	if !ok {
		t.Fatal("missing switcher hit")
	}
	// 01-dark.json and 30-{340,420,600,880,1180}-dark.json, .switcher-pill.
	// The shared shell header constrains this control before the Agent root can use its width.
	want := protoRect{X: 10, Y: 5.5, Width: 193, Height: 28}
	switch width {
	case 340:
		want.Width = 145
	case 600:
		want.X = 14
	case 880, 1180:
		want.X, want.Y, want.Width = 18, 7.5, 223
	}
	if titleText == "新对话" {
		// 21-dark.json, .switcher-pill.
		want.Width = 130.5
	}
	// Header origin and available width differ because shellPanel owns an extra hide button.
	agentShellNear(t, "switcher height", switcher.Rect.Height, want.Height)
	if width >= 740 {
		// 30-880-dark.json, .kbd-hint: 24pt wide plus the 6pt switcher gap. The shortcut
		// is not drawn natively because Primary+K belongs to the editor inline-edit action.
		want.Width -= 30
	}
	// The shared shell's native-only hide button consumes header width. Its required removal or
	// relocation is recorded as outside ownership, so width is compared only where it has room.
	if width >= 740 {
		agentShellNear(t, "switcher width", switcher.Rect.Width, want.Width)
	}
	primary, secondary := "rgb(225, 227, 232)", "rgb(158, 162, 172)"
	if dump.Theme == "light" {
		// 01-light.json, .switcher-pill and .hdr-btn.
		primary, secondary = "rgb(24, 26, 31)", "rgb(88, 93, 107)"
	}
	texts := make(map[string]protoText)
	var title protoText
	var titleFound bool
	for _, text := range dump.Texts {
		if text.Rect.Y < 0 || text.Rect.Y >= 30 {
			continue
		}
		texts[text.Text] = text
		trimmed := strings.TrimSuffix(text.Text, "…")
		if !titleFound && (text.Text == titleText || trimmed != "" && strings.HasPrefix(titleText, trimmed)) {
			title, titleFound = text, true
		}
	}
	if !titleFound && width == 340 && titleText == "重构订单幂等校验" {
		// 30-340-dark.json, .switcher-title. The native header's extra Hide control leaves
		// only enough room to paint an ellipsis, while the prototype's switcher still has 52pt.
		for _, text := range dump.Texts {
			if text.Text == "…" && text.Rect.Y >= 0 && text.Rect.Y < 30 {
				title, titleFound = text, true
				break
			}
		}
	}
	if !titleFound {
		t.Fatal("missing switcher title")
	}
	// 01-dark.json, .switcher-title: x=41 with the pill at x=10, 100pt glyph width.
	agentShellNear(t, "switcher title inset", title.Rect.X-switcher.Rect.X, 31)
	if width >= 740 && titleText != "新对话" {
		// 30-880-dark.json, .switcher-title, glyph width 100pt.
		agentShellNear(t, "switcher title width", title.Width, 100)
	}
	if title.Text != "…" && (title.Size != 12.5 || title.Weight != "600" || title.Color != primary) || title.Text != "…" && dump.Language == "en" && width != 340 && title.Cut {
		t.Errorf("switcher title appearance: %+v", title)
	}
	for _, key := range []string{"history", "new", "inspector.title", "openInEditor", "more"} {
		label := i18n.Shared(lang, "desktop.agents."+key)
		button, ok := hits[label]
		if !ok {
			t.Errorf("missing header button %q", label)
			continue
		}
		// 01-dark.json, .hdr-btn: 26pt tall, icon-only buttons at least 26pt wide.
		agentShellNear(t, label+" hit height", button.Rect.Height, 26)
		if button.Rect.Width < 26 {
			t.Errorf("%q hit width = %.2f, want at least 26", label, button.Rect.Width)
		}
		if key != "history" && key != "new" && key != "openInEditor" {
			continue
		}
		if key == "openInEditor" {
			label = i18n.Shared(lang, "desktop.agents.header.openTab")
		}
		text, painted := texts[label]
		if painted != (width >= 740) {
			t.Errorf("%q painted = %t at width %d", label, painted, width)
			continue
		}
		if !painted {
			continue
		}
		if text.Rect.X < button.Rect.X || text.Rect.X+text.Rect.Width > button.Rect.X+button.Rect.Width || text.Rect.Y < button.Rect.Y || text.Rect.Y+text.Rect.Height > button.Rect.Y+button.Rect.Height {
			t.Errorf("%q text rect %+v outside hit %+v", label, text.Rect, button.Rect)
		}
		// 30-880-dark.json, .hdr-label: History x=587 minus .hdr-btn x=559, New x=650
		// minus its button x=622. At 1180 the text and buttons both move 300pt.
		// Use the button origin because the shell appends its own hide button and the
		// standalone prototype docks at this width while the tool window opens a tab.
		inset := float32(28)
		if key == "openInEditor" {
			inset = 27 // 13pt icon rather than 14pt.
		}
		agentShellNear(t, label+" label inset", text.Rect.X-button.Rect.X, inset)
		agentShellNear(t, label+" label font size", text.Size, 11.5)
		if text.Weight != "500" || text.Color != secondary || text.Cut {
			t.Errorf("%q label appearance: %+v", label, text)
		}
		if key == "history" && dump.Language == "zh-Hans" {
			agentShellNear(t, label+" label width", text.Width, 23)
		}
	}
}

// agentShellCaptureAtRoot handles views that replace the conversation frame, such as History.

func agentShellAssertTabHeader(t *testing.T, dump protoDump) {
	t.Helper()
	// 03-dark.json and 04-dark.json, .agent-header: height 44px and 18px side padding.
	for _, want := range []struct {
		label string
		rect  protoRect
	}{
		{label: "switcher", rect: protoRect{X: 18, Y: 7.5, Width: 193, Height: 28}},
	} {
		var got *protoHit
		for i := range dump.Hits {
			if dump.Hits[i].Role == "button" && dump.Hits[i].Label == "重构订单幂等校验" && dump.Hits[i].Rect.Y < 20 {
				got = &dump.Hits[i]
				break
			}
		}
		if got == nil {
			t.Fatalf("missing tab %s", want.label)
		}
		agentShellNear(t, "tab switcher x", got.Rect.X, want.rect.X)
		agentShellNear(t, "tab switcher y", got.Rect.Y, want.rect.Y)
		agentShellNear(t, "tab switcher width", got.Rect.Width, want.rect.Width)
		agentShellNear(t, "tab switcher height", got.Rect.Height, want.rect.Height)
	}
	// 03-dark.json, .agent-header and .agent-body-wrap. The header is 44px and body starts at y=44.
	if dump.Root.Width != 1314 || dump.Root.Height != 860 {
		t.Errorf("tab root = %+v", dump.Root)
	}
	if dump.Scene == "shell-03-tab-host" {
		for _, hit := range dump.Hits {
			if hit.Role == "button" && hit.Rect.Y >= 44 && (hit.Label == "会话列表 (1)" || hit.Label == "历史") {
				t.Errorf("session rail remains in tab host: %+v", hit)
			}
		}
	}
}

func agentShellCaptureAtRoot(pp *protoParity, scene string, host protoHost, root gfx.Rect) {
	pp.t.Helper()
	pp.frame()
	base := filepath.Join(pp.out, scene+"-"+pp.look.theme+"-"+pp.look.language)
	if err := pp.session.Screenshot(base + ".png"); err != nil {
		pp.t.Fatal(err)
	}
	dump := protoDumpOf(pp.h.driver.Snapshot(), root)
	dump.Scene, dump.Host, dump.Theme, dump.Language = scene, string(host), pp.look.theme, pp.look.language
	data, err := json.MarshalIndent(dump, "", "  ")
	if err != nil {
		pp.t.Fatal(err)
	}
	if err := os.WriteFile(base+".json", data, 0o644); err != nil {
		pp.t.Fatal(err)
	}
}

func agentShellAssertHistory(t *testing.T, dump protoDump, host protoHost) {
	t.Helper()
	var search, group, session *protoHit
	for i := range dump.Hits {
		hit := &dump.Hits[i]
		switch {
		case hit.Role == "textfield":
			search = hit
		case hit.Role == "option" && hit.Hint != "":
			if group == nil || hit.Rect.Y < group.Rect.Y {
				group = hit
			}
		case hit.Role == "option" && hit.Rect.Height > 40:
			if session == nil || hit.Rect.Y < session.Rect.Y {
				session = hit
			}
		}
	}
	if search == nil || group == nil || session == nil {
		t.Fatalf("missing history content bounds: search=%v group=%v session=%v", search, group, session)
	}
	wantSearch := protoRect{X: 12, Y: 82, Width: 396, Height: 30}
	wantGroupY, wantGroupHeight := float32(122), float32(25)
	wantSession := protoRect{X: 8, Y: 147, Width: 404, Height: 55.75}
	if host == protoHostTab {
		wantSearch = protoRect{X: 12, Y: 86, Width: 1290, Height: 30}
	}
	// prototype.html L1365, .history-search-box; 09-dark.json and 09-tab-content-dark.json.
	if !agentShellRectNear(search.Rect, wantSearch, 1) {
		t.Errorf("history search rect = %+v, want %+v", search.Rect, wantSearch)
	}
	var title, subagent *protoText
	var rowTexts []protoText
	for i := range dump.Texts {
		text := &dump.Texts[i]
		if text.Rect.Y >= session.Rect.Y+20 && text.Rect.Y < session.Rect.Y+55 {
			rowTexts = append(rowTexts, *text)
		}
		if host != protoHostTab && text.Size == 12.5 && text.Weight == "500" && text.Rect.Y >= session.Rect.Y && (title == nil || text.Rect.Y < title.Rect.Y) {
			title = text
		}
		if text.Size == 10.5 && (subagent == nil || text.Rect.Y < subagent.Rect.Y) {
			subagent = text
		}
	}
	if host == protoHostTab {
		return
	}
	// prototype.html L1374, .history-group-head; 09-dark.json.
	if math.Abs(float64(group.Rect.Y-wantGroupY)) > 1 || math.Abs(float64(group.Rect.Height-wantGroupHeight)) > 1 {
		t.Errorf("history group head rect = %+v, want y=%v height=%v", group.Rect, wantGroupY, wantGroupHeight)
	}
	// prototype.html L1380, .history-item; 09-dark.json.
	if !agentShellRectNear(session.Rect, wantSession, 1) {
		t.Errorf("history session rect = %+v, want %+v", session.Rect, wantSession)
	}
	if title == nil || math.Abs(float64(title.Rect.X-17)) > 1 || math.Abs(float64(title.Rect.Y-153.63)) > 1 {
		t.Errorf("history title = %v, want x=17 y=153.63", title)
	}
	if subagent == nil || math.Abs(float64(subagent.Rect.Height-18)) > 1 {
		t.Errorf("first history subagent toggle text = %v, want height 18", subagent)
	}
	// prototype.html L4278-L4289 and CSS L1384; 09-dark.json. With this Sample Agent fixture,
	// the left-packed count follows its name by 6pt and the toggle follows the count by 6pt.
	var name, count, age *protoText
	for i := range rowTexts {
		text := &rowTexts[i]
		switch {
		case strings.Contains(text.Text, "Sample Agent"):
			name = text
		case strings.Contains(text.Text, "条消息") || strings.Contains(text.Text, " messages"):
			count = text
		case strings.HasPrefix(text.Text, "· ") && text != count && text.Size == 11:
			age = text
		}
	}
	var pillBox *protoBox
	if subagent != nil {
		for i := range dump.Boxes {
			box := &dump.Boxes[i]
			if box.Kind == "rect" && box.Rect.X <= subagent.Rect.X && box.Rect.X+box.Rect.Width >= subagent.Rect.X+subagent.Rect.Width &&
				math.Abs(float64(box.Rect.Height-18)) <= 1 {
				pillBox = box
				break
			}
		}
	}
	if name == nil || count == nil || age == nil || pillBox == nil {
		t.Errorf("history metadata missing name/count/age/pill: %v %v %v %v", name, count, age, pillBox)
	} else {
		if math.Abs(float64(count.Rect.X-(name.Rect.X+name.Rect.Width+6))) > 1 {
			t.Errorf("history count x=%.2f, want agent-name right + 6", count.Rect.X)
		}
		if math.Abs(float64(pillBox.Rect.X-(count.Rect.X+count.Rect.Width+6))) > 1 {
			t.Errorf("history subagent pill x=%.2f, want count right + 6", pillBox.Rect.X)
		}
		if math.Abs(float64(age.Rect.X-(pillBox.Rect.X+pillBox.Rect.Width+6))) > 1 {
			t.Errorf("history age x=%.2f, want pill right + 6", age.Rect.X)
		}
	}
}

func agentShellRectNear(got, want protoRect, tolerance float64) bool {
	return math.Abs(float64(got.X-want.X)) <= tolerance && math.Abs(float64(got.Y-want.Y)) <= tolerance &&
		math.Abs(float64(got.Width-want.Width)) <= tolerance && math.Abs(float64(got.Height-want.Height)) <= tolerance
}
