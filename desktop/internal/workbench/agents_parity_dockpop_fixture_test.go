//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"
)

func dockPopFixture(pp *protoParity, scene string) *agentConversation {
	switch scene {
	case "15-model-popup":
		conv := agentDockDefaultFixture(pp)
		if pp.look.language == "en" || pp.look.language == "en-US" {
			options := conv.transcript.Setting("model").Options
			options[0].Description = "Fast replies and quality refactoring"
			options[1].Description = "Complex design, concurrency, hard bugs"
			options[2].Description = "Deep reasoning and long debugging"
			options[3].Description = ""
		}
		return conv
	case "15-model-popup-narrow":
		conv := agentDockDefaultFixture(pp)
		model := conv.transcript.Setting("model")
		model.Options = model.Options[:3]
		if pp.look.language == "en" || pp.look.language == "en-US" {
			model.Options[0].Description = "Fast and reliable"
			model.Options[1].Description = "Complex tasks"
			model.Options[2].Description = "Deep reasoning"
		}
		return conv
	case "15-model-popup-two":
		conv := agentDockDefaultFixture(pp)
		model := conv.transcript.Setting("model")
		model.Options = model.Options[:2]
		model.CurrentValue = model.Options[0].Value
		return conv
	case "15-model-popup-one-short":
		conv := agentDockDefaultFixture(pp)
		model := conv.transcript.Setting("model")
		model.Options = model.Options[:1]
		model.Options[0].Description = ""
		model.CurrentValue = model.Options[0].Value
		return conv
	case "14-perm-mode-popup":
		conv := agentDockDefaultFixture(pp)
		if pp.look.language == "en" || pp.look.language == "en-US" {
			options := conv.transcript.Setting("mode").Options
			options[0].Name, options[0].Description = "Ask first", "Prompts before writing files and running terminal commands"
			options[1].Name, options[1].Description = "Auto Edit", "Applies edits automatically and asks before running commands"
			options[2].Name, options[2].Description = "Auto", "Reads, writes, and runs tests in the trusted workspace"
		}
		return conv
	case "16-usage-ctx-popup", "17-usage-rate-popup":
		conv := agentDockDefaultFixture(pp)
		agentDockAddRate(conv)
		conv.contextOpen = true
		return conv
	case "22-dormant-record":
		conv := agentDockDormantFixture(pp)
		conv.prompt = ""
		return conv
	default:
		return agentDockDefaultFixture(pp)
	}
}

func dockPopOpenFiles(pp *protoParity) {
	for _, relative := range []string{
		"order-service/src/main/java/order/OrderCheckoutService.java",
		"order-service/src/main/java/idempotency/IdempotencyGuard.java",
		"src/test/java/order/OrderCheckoutServiceTest.java",
	} {
		path := filepath.Join(pp.project, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			pp.t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			pp.t.Fatal(err)
		}
		pp.h.app.openFile(pp.h.app.project, path)
		pp.h.await("open fixture file "+relative, func() bool { return pp.h.app.project.docs.byPath(path) != nil })
	}
}

func TestAgentDockPopPrototypeFixtures(t *testing.T) {
	for _, scene := range []string{"11-trigger-at", "12-trigger-slash", "13-trigger-dollar", "14-perm-mode-popup", "15-model-popup", "15-model-popup-two", "15-model-popup-one-short", "16-usage-ctx-popup", "17-usage-rate-popup", "22-dormant-record"} {
		t.Run(scene, func(t *testing.T) {
			protoParityLooks(t, func(pp *protoParity) {
				conv := dockPopFixture(pp, scene)
				pp.show(conv, protoHostSidebar)
				switch scene {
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
				dump := pp.capture("dock2-"+scene, conv, protoHostSidebar)
				if len(dump.Texts) == 0 || len(dump.Boxes) == 0 {
					t.Fatalf("%s did not capture visible content and surfaces", scene)
				}
			})
		})
	}
}
