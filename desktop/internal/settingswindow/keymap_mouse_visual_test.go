//go:build vivahead && lithevisual

package settingswindow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/keymap"
)

// TestVisualKeymapMouse renders the Keymap page with the built-in mouse gestures, a user's
// mouse chords, and the reason a button alone is refused while recording.
func TestVisualKeymapMouse(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture the keymap mouse chords")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	closeTab, _ := shortcuts.Find(shortcuts.CloseTab)
	keys := shortcuts.Overrides{}.
		With(shortcuts.CloseTab, append(append([]keymap.Chord(nil), closeTab.Defaults...), keymap.Chord{Modifiers: gfx.ModifierControl, Button: gfx.PointerButtonMiddle})).
		With(shortcuts.NavigateBack, []keymap.Chord{{Modifiers: gfx.ModifierShift, Button: gfx.PointerButtonBack}})
	for _, test := range []struct {
		language i18n.Language
		theme    string
		query    string
		label    string
	}{
		{i18n.Chinese, "dark", "鼠标", "buttons"},
		{i18n.English, "light", "mouse", "side"},
		{i18n.English, "light", "middle", "middle"},
	} {
		name := test.language.Code() + "-" + test.theme + "-" + test.label
		t.Run(name, func(t *testing.T) {
			w := newWindow(NewController(Options{
				Text: func() *i18n.Messages { return i18n.For(test.language) }, Language: func() i18n.Language { return test.language },
				SystemLanguage: test.language, SystemDark: func() bool { return test.theme == "dark" },
				SetKeymap: func(shortcuts.Overrides) {},
			}), Values{Theme: test.theme, Language: test.language.Code(), Keymap: keys})
			w.sess.page = pageKeymap
			w.keymap.query.SetText(test.query)
			session, err := headless.Open(w.config(), nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(session.Close)
			d := &windowDriver{t: t, w: w, driver: session.Driver()}
			d.pump()
			if err := session.Screenshot(filepath.Join(out, "keymap-mouse-"+name+".png")); err != nil {
				t.Fatal(err)
			}
			if test.label != "buttons" {
				return
			}
			forward, _ := shortcuts.Find(shortcuts.NavigateForward)
			d.clickHit(d.rowControl(forward, w.text.Keymap.Add))
			d.pump()
			d.pressOn(d.rowControl(forward, w.text.Keymap.Recording), gfx.PointerButtonForward, 0)
			if err := session.Screenshot(filepath.Join(out, "keymap-mouse-"+name+"-refused.png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
