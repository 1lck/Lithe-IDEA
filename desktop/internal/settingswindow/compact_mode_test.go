package settingswindow

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

func TestCompactModeAppearanceSwitch(t *testing.T) {
	var changes []bool
	w := newWindow(NewController(Options{
		SetCompactMode: func(compact bool) { changes = append(changes, compact) },
	}), Values{Language: "en"})
	w.sess.page = pageGeneral
	d := openWindow(t, w)
	d.pump()
	switchLabel := i18n.Shared(i18n.English, "desktop.settings.compactMode")
	for i, label := range []string{switchLabel, switchLabel, switchLabel, i18n.For(i18n.English).Settings.RestoreDefaults} {
		want := i%2 == 0
		d.click(label)
		d.pump()
		if len(changes) != i+1 || changes[i] != want || w.sess.values.CompactMode != want {
			t.Fatalf("compact mode changes = %v, want %v on click %d", changes, want, i+1)
		}
	}
}
