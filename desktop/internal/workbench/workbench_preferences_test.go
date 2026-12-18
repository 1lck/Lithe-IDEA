package workbench

import (
	"context"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
)

// A stored value outside the UI choices must affect both runtime and edits
// through Core. Reading it must not repair the settings file as a side effect.
func TestWorkbenchPreferencesResolveStoredValuesAndPersistEdits(t *testing.T) {
	client := core.NewClient()
	h := newHarness(t, client)
	a := h.app
	a.settings.GitLogLimit, a.settings.GitLogMergedLimit = -10, 123456
	a.settings.TerminalScrollback = 999999
	a.settings.TerminalCursorShape, a.settings.TerminalCursorThickness = "future", "thin"
	a.settings.AgentAlertsMode = "future"
	stored := a.storedWorkbenchPreferences()
	want, err := client.ResolveWorkbenchPreferences(context.Background(), stored)
	if err != nil {
		t.Fatal(err)
	}
	if a.gitLogLimit() != want.GitLogLimit.Min || a.gitLogMergedLimit() != want.GitLogMergedLimit.Max ||
		a.terminalScrollback() != want.TerminalScrollback.Max || a.agentAlertsMode() != want.AgentAlertsMode.Default {
		t.Fatalf("runtime preferences = %+v, want %+v", a.workbenchPreferences(), want)
	}
	if got := a.storedWorkbenchPreferences(); got != stored {
		t.Fatalf("reading preferences rewrote %+v as %+v", stored, got)
	}
	a.setTerminalScrollback(-5)
	if a.terminalScrollback() != want.TerminalScrollback.Min || a.settings.TerminalScrollback != want.TerminalScrollback.Min {
		t.Fatalf("stored scrollback = %d, runtime = %d", a.settings.TerminalScrollback, a.terminalScrollback())
	}
	a.setTerminalScrollback(want.TerminalScrollback.Default)
	a.setGitLogLimits(want.GitLogLimit.Default, want.GitLogMergedLimit.Default)
	if a.settings.TerminalScrollback != 0 || a.settings.GitLogLimit != 0 || a.settings.GitLogMergedLimit != 0 {
		t.Fatalf("numeric defaults not cleared: %+v", a.storedWorkbenchPreferences())
	}
	a.setTerminalCursor("bar", "future")
	if a.settings.TerminalCursorShape != "bar" || a.settings.TerminalCursorThickness != want.TerminalCursorThickness.Default {
		t.Fatalf("cursor = %q/%q", a.settings.TerminalCursorShape, a.settings.TerminalCursorThickness)
	}
	// Restoring the default clears an unknown stored value on disk instead of returning early.
	a.setAgentAlertsMode(want.AgentAlertsMode.Default)
	if a.agentAlertsMode() != want.AgentAlertsMode.Default || a.settings.AgentAlertsMode != want.AgentAlertsMode.Default {
		t.Fatalf("resetting unknown alert mode left stored=%q runtime=%q", a.settings.AgentAlertsMode, a.agentAlertsMode())
	}
	a.setAgentAlertsMode(settingswindow.AgentAlertsToast)
	a.setAgentAlertsMode("future")
	if a.agentAlertsMode() != want.AgentAlertsMode.Default || a.settings.AgentAlertsMode != want.AgentAlertsMode.Default {
		t.Fatalf("alert mode = %q, stored %q", a.agentAlertsMode(), a.settings.AgentAlertsMode)
	}
	h.await("workbench preferences persisted", func() bool {
		var saved settings
		found, err := h.store.Load(settingsFile, &saved)
		return err == nil && found &&
			saved.TerminalScrollback == 0 &&
			saved.GitLogLimit == 0 &&
			saved.GitLogMergedLimit == 0 &&
			saved.TerminalCursorShape == "bar" &&
			saved.TerminalCursorThickness == want.TerminalCursorThickness.Default &&
			saved.AgentAlertsMode == want.AgentAlertsMode.Default
	})
}
