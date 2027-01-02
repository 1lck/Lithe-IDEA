package settingswindow

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

func TestGenerationOffersOnlyConfiguredWorkspaceExports(t *testing.T) {
	const first, second = "dev.lithe.test.first", "dev.lithe.test.second"
	var stored AIGenerationSettings
	var writes int
	ids := []string{first, second}
	w := newWindow(NewController(Options{
		AIGeneration:     func() AIGenerationSettings { return stored },
		InlineGenerators: func() []string { return ids },
		SetAIGeneration: func(value AIGenerationSettings) {
			stored = value
			writes++
		},
	}), Values{})
	w.sess.page = pageAIGeneration
	d := openWindow(t, w)
	label := w.text.Keymap.InlineEdit
	none := i18n.Shared(w.marketLanguage(), "native.none")
	if !d.text(none) || writes != 0 {
		t.Fatal("opening settings picked a plugin")
	}
	d.click(label)
	d.click(second)
	if stored.InlineEditPluginID != second || writes != 1 {
		t.Fatalf("selection = %+v, writes = %d", stored, writes)
	}
	ids = []string{first}
	w.inv.Invalidate()
	d.pump()
	missing := i18n.SharedFormat(w.marketLanguage(), "desktop.settings.aiGeneration.providerUnavailable", map[string]string{"name": second})
	if !d.text(missing) || writes != 1 {
		t.Fatal("an unavailable selection must be kept, not replaced")
	}
	d.click(label)
	d.click(none)
	if stored.InlineEditPluginID != "" || writes != 2 {
		t.Fatalf("cleared = %+v, writes = %d", stored, writes)
	}
}

func TestAgentPageCannotReopenFromOldSettings(t *testing.T) {
	if pageNamed("agents") != noPage || pageNamed("ideAPI") != noPage || pageNamed("aiGeneration") != pageAIGeneration {
		t.Fatal("retired session and connection pages or surviving generation page mapped incorrectly")
	}
}
