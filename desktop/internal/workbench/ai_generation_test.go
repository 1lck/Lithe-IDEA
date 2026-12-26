package workbench

import (
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

func TestInlineEditRequiresConfiguredWorkspaceExport(t *testing.T) {
	const id = "dev.lithe.test.generator"
	a := &App{plugins: &pluginservice.Service{}, inlineGenerators: map[string]bool{id: true}}
	if a.inlineEditReady() {
		t.Fatal("an unselected export enabled inline editing")
	}
	a.settings.AIGeneration.InlineEditPluginID = id
	if !a.inlineEditReady() {
		t.Fatal("configured workspace export is unavailable")
	}
	a.plugins = nil
	if a.inlineEditReady() {
		t.Fatal("an export without a plugin service must not be offered")
	}
}

func TestInlineEditSettingsPreserveUnownedMigrationData(t *testing.T) {
	const first, second = "dev.lithe.test.first", "dev.lithe.test.second"
	prefs := store.At(t.TempDir())
	// Save replaces the whole fixture. Keep the explicit appearance so a
	// headless window never has to query the native UI thread.
	old := map[string]any{
		"theme":                  themeDark,
		"aiGeneration":           map[string]string{"provider": "global:fixture", "model": "old"},
		"agentSessionsMcpSearch": true, "providerKeyStorage": "keychain",
	}
	if err := prefs.Save(settingsFile, old); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithOptions(t, Options{Kernel: core.NewClient(), Store: prefs})
	h.app.inlineGenerators = map[string]bool{second: true, first: true}
	h.app.publishInlineChoices()
	opts := h.app.settingsWindowOptions()
	if opts.AIGeneration().InlineEditPluginID != "" || !slices.Equal(opts.InlineGenerators(), []string{first, second}) {
		t.Fatal("old provider settings chose a plugin or changed the available exports")
	}
	opts.SetAIGeneration(settingswindow.AIGenerationSettings{InlineEditPluginID: second})
	h.await("selection published", func() bool { return opts.AIGeneration().InlineEditPluginID == second })
	h.settle()
	var saved struct {
		Generation map[string]string `json:"aiGeneration"`
		Search     bool              `json:"agentSessionsMcpSearch"`
		Storage    string            `json:"providerKeyStorage"`
	}
	if found, err := prefs.Load(settingsFile, &saved); err != nil || !found {
		t.Fatalf("saved preferences: found=%v err=%v", found, err)
	}
	if saved.Generation["inlineEditPluginID"] != second || saved.Generation["provider"] != "global:fixture" || saved.Generation["model"] != "old" || !saved.Search || saved.Storage != "keychain" {
		t.Fatalf("settings did not round trip: %+v", saved)
	}
}
