//go:build vivahead && lithevisual

package settingswindow

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

// Render the Editor settings page before and after Restore Defaults resets the tab limit
// and closing policy, with an isolated settings owner.
func TestVisualEditorTabLimitRestoreDefaults(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	type call struct {
		limit  int
		policy string
	}
	for _, language := range []i18n.Language{i18n.English, i18n.Chinese} {
		for _, theme := range []string{"light", "dark"} {
			t.Run(theme+"-"+language.Code(), func(t *testing.T) {
				var calls []call
				w := newWindow(NewController(Options{
					Text:           func() *i18n.Messages { return i18n.For(language) },
					Language:       func() i18n.Language { return language },
					SystemLanguage: language,
					Dark:           func() bool { return theme == "dark" },
					SystemDark:     func() bool { return theme == "dark" },
					SetTabLimit: func(limit int, policy string) {
						calls = append(calls, call{limit: limit, policy: policy})
					},
				}), Values{
					Language:        language.Code(),
					Theme:           theme,
					EditorTabLimit:  0,
					EditorTabPolicy: core.TabPolicyOldest,
				})
				w.sess.page = pageEditor

				session, err := headless.Open(w.config(), nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)

				d := &windowDriver{t: t, w: w, driver: session.Driver()}
				d.pump()
				countLabel := i18n.Shared(language, "desktop.settings.editor.tabLimitCount")
				policyLabel := i18n.Shared(language, "desktop.settings.editor.tabPolicy")
				recentLabel := i18n.Shared(language, "desktop.settings.editor.tabPolicyRecent")
				scrollToEditorControl(t, d, policyLabel)
				if err := session.Advance(time.Second); err != nil {
					t.Fatal(err)
				}
				prefix := "tab-limit-reset-" + theme + "-" + language.Code()
				if err := session.Screenshot(filepath.Join(out, prefix+"-before.png")); err != nil {
					t.Fatal(err)
				}

				d.click(w.text.Settings.RestoreDefaults)
				d.pump()
				// Finish widget transitions on the virtual frame clock before recording pixels.
				if err := session.Advance(time.Second); err != nil {
					t.Fatal(err)
				}

				defaults := defaultTabLimit(t)
				want := []call{{limit: defaults.DefaultLimit, policy: defaults.DefaultPolicy}}
				if !slices.Equal(calls, want) {
					t.Fatalf("RestoreDefaults calls = %+v, want %+v", calls, want)
				}
				if w.sess.values.EditorTabLimit != defaults.DefaultLimit || w.sess.values.EditorTabPolicy != defaults.DefaultPolicy {
					t.Fatalf("stored values after restore = (%d, %q), want (%d, %q)",
						w.sess.values.EditorTabLimit, w.sess.values.EditorTabPolicy, defaults.DefaultLimit, defaults.DefaultPolicy)
				}
				if hit := d.hit(countLabel); hit.Role != gfx.RoleCombobox || hit.Value != strconv.Itoa(defaults.DefaultLimit) {
					t.Fatalf("restored limit control = %+v, want %d", hit, defaults.DefaultLimit)
				}
				if hit := d.hit(policyLabel); hit.Role != gfx.RoleCombobox || hit.Value != recentLabel || hit.Disabled {
					t.Fatalf("restored policy control = %+v, want enabled %q", hit, recentLabel)
				}

				if err := session.Screenshot(filepath.Join(out, prefix+"-after.png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
