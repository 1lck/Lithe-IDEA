package settingswindow

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
)

// The Git page's background fetch switch starts off and explains itself behind an ⓘ; turning it
// on hands it to the settings owner with Core's default interval, which the interval row marks,
// and Restore Defaults turns it off.
func TestGitPageAutoFetchSwitch(t *testing.T) {
	type change struct {
		on       bool
		interval int
	}
	var changes []change
	w := newWindow(NewController(Options{
		Language:        func() i18n.Language { return i18n.English },
		SetGitAutoFetch: func(on bool, interval int) { changes = append(changes, change{on, interval}) },
	}), Values{GitAutoFetchDefault: 300, GitAutoFetchChoices: []int{60, 180, 300, 600, 900, 1800, 3600}})
	w.sess.page = pageGit
	d := openWindow(t, w, func(config *app.Config) { config.Height = 2400 })
	for _, help := range []string{"desktop.git.settings.autoFetchHelp", "desktop.git.settings.autoFetchIntervalHelp"} {
		if trigger := d.hintHit(i18n.Shared(i18n.English, help)); trigger.Label != i18n.Shared(i18n.English, "native.moreInformation") {
			t.Fatalf("%s is not behind an ⓘ: %+v", help, trigger)
		}
	}

	d.click(i18n.Shared(i18n.English, "desktop.git.settings.autoFetch"))
	if len(changes) != 1 || changes[0] != (change{true, 0}) || !w.sess.values.GitAutoFetch {
		t.Fatalf("changes %v, want the switch turned on with the default interval", changes)
	}
	d.pump()
	d.click(w.text.Settings.RestoreDefaults)
	if len(changes) != 2 || changes[1] != (change{false, 0}) || w.sess.values.GitAutoFetch {
		t.Fatalf("changes %v, want Restore Defaults to turn the switch off", changes)
	}
}

// An interval reads in minutes or hours, one of each in the singular, and the default is marked.
func TestAutoFetchIntervalText(t *testing.T) {
	for seconds, want := range map[int]string{60: "1 minute", 300: "5 minutes", 3600: "1 hour", 7200: "2 hours", 90: "90 seconds"} {
		if got := autoFetchIntervalText(i18n.English, seconds); got != want {
			t.Errorf("%d seconds = %q, want %q", seconds, got, want)
		}
	}
	if got := autoFetchIntervalText(i18n.Chinese, 300); got != "5 分钟" {
		t.Errorf("Chinese 300 seconds = %q", got)
	}
}
