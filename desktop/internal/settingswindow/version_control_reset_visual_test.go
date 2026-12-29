//go:build vivahead && lithevisual

package settingswindow

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

// Render the Version Control > Git settings page before and after Restore Defaults resets
// the four workspace and commit switches, with an isolated settings owner.
func TestVisualGitWorkspaceSwitchesRestoreDefaults(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	for _, language := range []i18n.Language{i18n.English, i18n.Chinese} {
		for _, theme := range []string{"light", "dark"} {
			t.Run(theme+"-"+language.Code(), func(t *testing.T) {
				var gutterCalls, blameCalls, changeListsCalls, parentReferencesCalls []bool
				w := newWindow(NewController(Options{
					Text:           func() *i18n.Messages { return i18n.For(language) },
					Language:       func() i18n.Language { return language },
					SystemLanguage: language,
					Dark:           func() bool { return theme == "dark" },
					SystemDark:     func() bool { return theme == "dark" },
					SetHideGitGutter: func(value bool) {
						gutterCalls = append(gutterCalls, value)
					},
					SetInlineGitBlame: func(value bool) {
						blameCalls = append(blameCalls, value)
					},
					SetHideChangeLists: func(value bool) {
						changeListsCalls = append(changeListsCalls, value)
					},
					SetHideParentReferences: func(value bool) {
						parentReferencesCalls = append(parentReferencesCalls, value)
					},
				}), Values{
					Language:             language.Code(),
					Theme:                theme,
					HideGitGutter:        true,
					InlineGitBlame:       true,
					HideChangeLists:      true,
					HideParentReferences: true,
				})
				w.sess.page = pageGit

				session, err := headless.Open(w.config(), nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)

				d := &windowDriver{t: t, w: w, driver: session.Driver()}
				d.pump()

				gutterTitle := i18n.Shared(language, "desktop.git.settings.gutter")
				blameTitle := i18n.Shared(language, "desktop.git.settings.blame")
				changeListsTitle := i18n.Shared(language, "desktop.git.settings.changeLists")
				parentsTitle := i18n.Shared(language, "desktop.git.settings.parentReferences")

				// Scroll until all four switches in the Editor and Commit View card sit cleanly
				// inside the 1270x700 viewport above the footer.
				for range 20 {
					if hit, ok := d.find(parentsTitle); ok && hit.Bounds.Y+hit.Bounds.Height < 620 {
						break
					}
					if err := d.driver.Scroll(gfx.ScrollEvent{X: 700, Y: 400, DeltaY: 180, Precise: true}); err != nil {
						t.Fatal(err)
					}
					d.pump()
				}
				for _, tc := range []struct {
					title   string
					checked bool
				}{
					{title: gutterTitle, checked: false},
					{title: blameTitle, checked: true},
					{title: changeListsTitle, checked: false},
					{title: parentsTitle, checked: false},
				} {
					if hit := d.hit(tc.title); hit.Role != gfx.RoleSwitch || hit.Checked != tc.checked || hit.Bounds.Y+hit.Bounds.Height >= 650 {
						t.Fatalf("before restore %q = %+v, want RoleSwitch checked=%v in viewport", tc.title, hit, tc.checked)
					}
				}
				if err := session.Advance(time.Second); err != nil {
					t.Fatal(err)
				}

				prefix := "git-switches-reset-" + theme + "-" + language.Code()
				if err := session.Screenshot(filepath.Join(out, prefix+"-before.png")); err != nil {
					t.Fatal(err)
				}

				d.click(w.text.Settings.RestoreDefaults)
				d.pump()
				// Finish widget transitions on the virtual frame clock before recording pixels.
				if err := session.Advance(time.Second); err != nil {
					t.Fatal(err)
				}

				for name, got := range map[string][]bool{
					"gutter":           gutterCalls,
					"blame":            blameCalls,
					"changeLists":      changeListsCalls,
					"parentReferences": parentReferencesCalls,
				} {
					if !slices.Equal(got, []bool{false}) {
						t.Fatalf("RestoreDefaults %s calls = %v, want [false]", name, got)
					}
				}
				if w.sess.values.HideGitGutter || w.sess.values.InlineGitBlame || w.sess.values.HideChangeLists || w.sess.values.HideParentReferences {
					t.Fatalf("stored values after restore = (%v, %v, %v, %v), want all false",
						w.sess.values.HideGitGutter, w.sess.values.InlineGitBlame, w.sess.values.HideChangeLists, w.sess.values.HideParentReferences)
				}
				for _, tc := range []struct {
					title   string
					checked bool
				}{
					{title: gutterTitle, checked: true},
					{title: blameTitle, checked: false},
					{title: changeListsTitle, checked: true},
					{title: parentsTitle, checked: true},
				} {
					if hit := d.hit(tc.title); hit.Role != gfx.RoleSwitch || hit.Checked != tc.checked {
						t.Fatalf("after restore %q = %+v, want RoleSwitch checked=%v", tc.title, hit, tc.checked)
					}
				}

				if err := session.Screenshot(filepath.Join(out, prefix+"-after.png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
