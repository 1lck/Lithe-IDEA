package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// Changing readSessions while a conversation is running delivers settings/didChange
// to the live module process: recorded sessions appear and disappear on the fly
// without restarting the module or interrupting the open conversation.
func TestLiveSettingsUpdateKeepsConversationAlive(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "sessions"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "sessions", "one.jsonl"), []byte(`"`+sessionTitle+"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(agentHome, home)

	lithe, root, _ := startChat(t)
	moduleID := lithe.module["id"].(string)

	chat := lithe.conversations(root)
	chat.click("New Sample Agent conversation")
	chat.prompt("does it work")
	chat.click("✓ Allow")
	chat.until("the first answer", func() bool { return chat.shows("You asked: does it work. The tests pass.") })

	mgmt := lithe.open(openFunction, pluginservice.ProcessViewSurface{WindowID: managementWindow}, "", 1180, 760)
	mgmt.until("the management window", func() bool { return len(mgmt.driver.Snapshot().Labels) > 0 })
	if mgmt.shows(sessionTitle) {
		t.Fatal("recorded session appeared while readSessions is false")
	}

	before := lithe.service.Host.Running(moduleID)
	if before == nil {
		t.Fatal("module backend is not running")
	}
	sessionID := before.Session.ID

	saveReadSessions := func(enabled bool) {
		t.Helper()
		editor, err := lithe.service.LoadSettingsEditor(lithe.ctx, moduleID, root, "")
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(enabled)
		if err != nil {
			t.Fatal(err)
		}
		saved, err := lithe.service.SaveSettingsEditor(lithe.ctx, editor, "global", []core.PluginSettingEdit{{ID: "readSessions", Value: raw}}, nil)
		if err != nil || !saved.Committed {
			t.Fatalf("save readSessions=%v: committed=%v err=%v", enabled, saved.Committed, err)
		}
		delivery, err := lithe.service.PlanSettingsDelivery(lithe.ctx, editor, "global", saved.Effects, root)
		if err != nil {
			t.Fatal(err)
		}
		if !delivery.Refresh || !delivery.NotifyBackend {
			t.Fatalf("delivery for readSessions=%v = %+v, want refresh=true notifyBackend=true", enabled, delivery)
		}
		sent, err := lithe.service.NotifyBackendSettings(lithe.ctx, editor.SettingsOwner(), root)
		if err != nil || !sent {
			t.Fatalf("NotifyBackendSettings(%v): sent=%v err=%v", enabled, sent, err)
		}
	}

	// Turning readSessions on updates the running module without restarting it.
	saveReadSessions(true)
	mgmt.until("recorded session after enabling readSessions", func() bool { return mgmt.shows(sessionTitle) })

	if after := lithe.service.Host.Running(moduleID); after == nil || after.Session.ID != sessionID {
		t.Fatalf("backend session changed after enabling readSessions: got %v, want %s", after, sessionID)
	}

	// The existing conversation keeps running on the same session.
	chat.prompt("still alive")
	chat.until("the follow-up answer", func() bool { return chat.shows("You asked: still alive") })

	// Turning readSessions off forgets cached records live, still without restarting.
	saveReadSessions(false)
	mgmt.until("recorded session hidden after disabling readSessions", func() bool { return !mgmt.shows(sessionTitle) })

	if after := lithe.service.Host.Running(moduleID); after == nil || after.Session.ID != sessionID {
		t.Fatalf("backend session changed after disabling readSessions: got %v, want %s", after, sessionID)
	}
}
