//go:build vivahead && lithevisual

package settingswindow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/headless"
)

// TestVisualToolWindowShortcuts renders the Keymap page filtered to the Tool Windows
// actions, showing the IDEA default chords and the actions without defaults.
func TestVisualToolWindowShortcuts(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture the tool window shortcuts")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct {
		theme    string
		language i18n.Language
	}{
		{"dark", i18n.Chinese},
		{"light", i18n.English},
		{"light", i18n.Chinese},
		{"dark", i18n.English},
	} {
		name := "tool-window-shortcuts-" + look.language.Code() + "-" + look.theme
		t.Run(name, func(t *testing.T) {
			w := newWindow(NewController(Options{
				Text: func() *i18n.Messages { return i18n.For(look.language) }, Language: func() i18n.Language { return look.language },
				SystemLanguage: look.language, SystemDark: func() bool { return look.theme == "dark" },
			}), Values{Theme: look.theme, Language: look.language.Code()})
			w.sess.page = pageKeymap
			w.keymap.query.SetText(i18n.Shared(look.language, "desktop.command.groupToolWindows"))
			session, err := headless.Open(w.config(), nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(session.Close)
			d := &windowDriver{t: t, w: w, driver: session.Driver()}
			d.pump()
			action, ok := shortcuts.Find("tool.project")
			if !ok {
				t.Fatal("tool.project is not in the shortcut catalog")
			}
			if !d.has(action.Title(w.text)) {
				t.Fatalf("filter %q hid every tool window action", w.keymap.query.Text())
			}
			if err := session.Screenshot(filepath.Join(out, name+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
