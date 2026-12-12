package settingswindow

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
)

// The Git page's switch that updates a rejected push without asking starts off, explains itself
// behind an ⓘ, hands each change to the settings owner at once, and Restore Defaults turns it off.
func TestGitPageAutoUpdateRejectedPushSwitch(t *testing.T) {
	var changes []bool
	w := newWindow(NewController(Options{
		Language:                  func() i18n.Language { return i18n.English },
		SetAutoUpdateRejectedPush: func(value bool) { changes = append(changes, value) },
	}), Values{})
	w.sess.page = pageGit
	d := openWindow(t, w, func(config *app.Config) { config.Height = 1800 })
	title := i18n.Shared(i18n.English, "desktop.git.settings.autoUpdateRejectedPush")
	if trigger := d.hintHit(i18n.Shared(i18n.English, "desktop.git.settings.autoUpdateRejectedPushHelp")); trigger.Label != i18n.Shared(i18n.English, "native.moreInformation") {
		t.Fatalf("the switch's help is not behind an ⓘ: %+v", trigger)
	}

	d.click(title)
	if len(changes) != 1 || !changes[0] || !w.sess.values.AutoUpdateRejectedPush {
		t.Fatalf("changes %v, window %v, want the switch turned on and handed on", changes, w.sess.values.AutoUpdateRejectedPush)
	}
	d.pump()
	d.click(title)
	if len(changes) != 2 || changes[1] || w.sess.values.AutoUpdateRejectedPush {
		t.Fatalf("changes %v, window %v, want the switch turned off again", changes, w.sess.values.AutoUpdateRejectedPush)
	}

	d.pump()
	d.click(title)
	d.pump()
	d.click(w.text.Settings.RestoreDefaults)
	if len(changes) != 4 || changes[3] || w.sess.values.AutoUpdateRejectedPush {
		t.Fatalf("changes %v, window %v, want Restore Defaults to turn the switch off", changes, w.sess.values.AutoUpdateRejectedPush)
	}
}
