//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"
)

func dockPopFixture(pp *protoParity, scene string) *agentConversation {
	switch scene {
	case "16-usage-ctx-popup", "17-usage-rate-popup":
		conv := agentDockDefaultFixture(pp)
		agentDockAddRate(conv)
		conv.contextOpen = true
		return conv
	case "22-dormant-record":
		return agentDockDormantFixture(pp)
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
	}
}

func TestAgentDockPopPrototypeFixtures(t *testing.T) {
	for _, scene := range []string{"11-trigger-at", "12-trigger-slash", "13-trigger-dollar", "14-perm-mode-popup", "15-model-popup", "16-usage-ctx-popup", "17-usage-rate-popup", "22-dormant-record"} {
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
