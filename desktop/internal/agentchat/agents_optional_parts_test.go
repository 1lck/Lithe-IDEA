package agentchat

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

// A prompt of attachments alone shows when it was sent, without a button that copies its text.
func TestAgentPromptFooterWithoutText(t *testing.T) {
	imgDir := t.TempDir()
	imgPath := filepath.Join(imgDir, "shot.png")
	if err := os.WriteFile(imgPath, attachmentPNG(t, 40, 30), 0o600); err != nil {
		t.Fatal(err)
	}
	conversation := sampleAgentConversation()
	conversation.transcript.Entries = []agents.Entry{{
		Serial:      1,
		Turn:        1,
		Kind:        agents.EntryUser,
		Attachments: []string{imgPath},
	}}
	started := time.Date(2026, 12, 14, 9, 30, 0, 0, time.Local)
	conversation.turnTimes = map[uint64]agentTurnTime{
		1: {started: started},
	}

	h := showAgentConversation(t, conversation)
	if !h.shows(agentClockTime(h.app.now(), started)) {
		t.Fatal("expected turn timestamp beside empty-text user prompt")
	}
	copyPromptLabel := i18n.Shared(h.window.lang, "desktop.agents.copyPrompt")
	if _, ok := h.findPageHit(copyPromptLabel); ok {
		t.Fatal("Copy Prompt button should be hidden when entry.Text is empty")
	}

	// Non-empty user prompt shows Copy Prompt button cleanly.
	h.window.post(func() {
		conversation.transcript.Entries = append(conversation.transcript.Entries, agents.Entry{
			Serial: 2,
			Turn:   2,
			Kind:   agents.EntryUser,
			Text:   "Hello agent",
		})
		conversation.turnTimes[2] = agentTurnTime{started: started.Add(time.Minute)}
	})
	h.settle()
	if _, ok := h.findPageHit(copyPromptLabel); !ok {
		t.Fatal("Copy Prompt button should appear when entry.Text is non-empty")
	}
}

// The plan above the prompt comes and goes without the attachments becoming other controls.
func TestAgentAttachmentsKeepTheirIdentityBesideThePlan(t *testing.T) {
	imgDir := t.TempDir()
	imgPath := filepath.Join(imgDir, "pic.png")
	if err := os.WriteFile(imgPath, attachmentPNG(t, 40, 30), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, dormant := range []bool{false, true} {
		name := "active"
		if dormant {
			name = "dormant"
		}
		t.Run(name, func(t *testing.T) {
			conversation := sampleAgentConversation()
			conversation.agent.Modes = []string{"native"}
			conversation.attachments = []string{imgPath}
			if dormant {
				conversation.transcript.AgentSessionID = "recorded-1"
				conversation.transcript.Exit = &agents.Exit{Reason: "exited"}
			}
			h := showAgentConversation(t, conversation)
			h.window.post(func() {
				if h.app.agentsView.thumbs.byPath == nil {
					h.app.agentsView.thumbs.byPath = map[string]*agentThumb{}
				}
				h.app.agentsView.thumbs.byPath[imgPath] = &agentThumb{kind: agentThumbImage}
			})
			h.settle()

			lang := h.window.lang
			planTitle := i18n.Shared(lang, "desktop.agents.dock.planTitle")
			promptLabel := i18n.Shared(lang, "desktop.agents.promptLabel")
			if _, ok := h.findPageHit(promptLabel); !ok {
				t.Fatal("prompt input missing with empty plan and image attachment")
			}
			attachBefore := h.pageHit("@pic.png")

			// Toggle Plan on -> plan cap renders while attachments keep identity; toggle Plan off -> prompt & attach stay functional and keep identity.
			h.window.post(func() {
				conversation.transcript.Plan = []agents.PlanEntry{{Content: "Step one", Status: "inProgress"}}
			})
			h.settle()
			if !h.shows(planTitle) {
				t.Fatal("expected plan cap when Plan is non-empty")
			}
			attachDuringPlan := h.pageHit("@pic.png")
			if attachDuringPlan.ID != attachBefore.ID {
				t.Fatalf("attachment identity shifted while Plan shown: before=%+v during=%+v (Part(\"plan\") leaked into attachments container)", attachBefore.ID, attachDuringPlan.ID)
			}
			h.window.post(func() {
				conversation.transcript.Plan = nil
			})
			h.settle()
			if h.shows(planTitle) {
				t.Fatal("plan cap should hide when Plan is cleared")
			}
			attachCleared := h.pageHit("@pic.png")
			if attachCleared.ID != attachBefore.ID {
				t.Fatalf("attachment identity shifted after Plan cleared: before=%+v cleared=%+v", attachBefore.ID, attachCleared.ID)
			}
			h.clickNamed(promptLabel)
			h.settle()
		})
	}
}

// An empty History offers the settings only when some agent keeps sessions Lithe could read. The
// button comes and goes without leaving its name to the control declared after the list, which a
// build with -tags dev panics on.
func TestAgentHistoryOffersSettingsOnlyWithAReadableAgent(t *testing.T) {
	h := newHarness(t, windowOptions{})
	p := h.open(t.TempDir())
	after := 0
	page := ui.NewPage(ui.PageConfig{Theme: &h.window.theme, View: func() {
		ui.Column().Fill().Children(func() {
			h.app.agentsHistoryPanel(p)
			ui.Text("after")
			ui.Row().Children(func() {
				ui.Part("after")
				if ui.Button("After").Clicked() {
					ui.After(func() { after++ })
				}
			})
		})
	}})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Width: 1000, Height: 700}), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	list := &harness{t: t, app: h.app, window: h.window, driver: driver}

	settings := h.shared("desktop.agents.history.openSettings")
	readable := []agents.CatalogAgent{{PluginID: "dev.lithe.test.agent", AgentID: "sample", DisplayName: "Sample", ReadsSessions: true}}
	for i, catalog := range [][]agents.CatalogAgent{nil, readable, nil} {
		h.app.agentsView.catalog = catalog
		if err := driver.Paint(); err != nil {
			t.Fatal(err)
		}
		if _, offered := list.findPageHit(settings); offered != (catalog != nil) {
			t.Fatalf("with %d agents the settings are offered: %v", len(catalog), offered)
		}
		list.sendClick(center(list.pageHit("After").Bounds))
		if after != i+1 {
			t.Fatalf("clicks of the control after the list = %d, want %d", after, i+1)
		}
	}
}
