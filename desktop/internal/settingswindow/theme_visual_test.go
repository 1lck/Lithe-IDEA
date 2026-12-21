//go:build vivahead && lithevisual

package settingswindow

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/appearance"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/headless"
)

func TestVisualCustomTheme(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	for _, lang := range []i18n.Language{i18n.Chinese, i18n.English} {
		for _, mode := range []string{"light", "dark"} {
			t.Run(mode+"-"+lang.Code(), func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				dark := mode == "dark"
				config := core.ThemeConfig{LightTheme: "mist", DarkTheme: "midnight"}
				catalog, err := core.NewClient().ResolveTheme(ctx, core.ThemeInput{Mode: mode, Config: config})
				if err != nil {
					t.Fatal(err)
				}
				var published *appearance.Publication
				pub := &appearance.Publication{Catalog: catalog, Saved: config, Directory: "themes"}
				pub.Light, err = appearance.Compile(catalog.Light)
				if err != nil {
					t.Fatal(err)
				}
				pub.Dark, err = appearance.Compile(catalog.Dark)
				if err != nil {
					t.Fatal(err)
				}
				w := newWindow(NewController(Options{
					Text: func() *i18n.Messages { return i18n.For(lang) }, Language: func() i18n.Language { return lang },
					SystemLanguage: lang, SystemDark: func() bool { return dark },
					Themes:    func() *appearance.Publication { return published },
					EditTheme: func(appearance.Edit) { t.Error("opening settings wrote the theme") },
				}), Values{Theme: mode, Language: lang.Code()})
				w.sess.page = pageGeneral
				w.generalTab = generalTabAppearance
				cfg := w.config()
				cfg.Width, cfg.Height = 1120, 930
				session, err := headless.Open(cfg, nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)

				capture := func(scene string) {
					t.Helper()
					if err := session.Frame(); err != nil {
						t.Fatal(err)
					}
					if err := session.Rest(); err != nil {
						t.Fatal(err)
					}
					if w.appearance != published.Look(dark) {
						t.Fatal("window failed to adopt the resolved palette")
					}
					if err := session.Screenshot(filepath.Join(out, "theme-settingswindow-"+scene+"-"+mode+"-"+lang.Code()+".png")); err != nil {
						t.Fatal(err)
					}
				}
				capture("before")
				published = pub
				capture("after")
				w.sess.page = pageEditor
				capture("syntax")

				// A missing saved ID leaves the fallback card available to click.
				w.sess.page = pageGeneral
				w.generalTab = generalTabAppearance
				missing := core.ThemeConfig{LightTheme: "custom:missing", DarkTheme: "custom:missing"}
				published = themeTestPublication(t, core.ThemeInput{Mode: mode, Config: missing})
				capture("missing")
				published = themeTestPublication(t, core.ThemeInput{Mode: mode})
				capture("restored")

				// An invalid candidate must leave the open, high-contrast
				// window readable and expose an actionable source path.
				config.HighContrast = true
				contrast, err := core.NewClient().ResolveTheme(ctx, core.ThemeInput{Mode: mode, Config: config, Files: map[string]string{"draft": "{"}})
				if err != nil {
					t.Fatal(err)
				}
				next := &appearance.Publication{Catalog: contrast, Saved: config, Directory: "themes"}
				next.Light, err = appearance.Compile(contrast.Light)
				if err != nil {
					t.Fatal(err)
				}
				next.Dark, err = appearance.Compile(contrast.Dark)
				if err != nil {
					t.Fatal(err)
				}
				published = next
				capture("contrast")
				if w.themeEditor.otherProblem != "custom:draft" {
					t.Fatal("inactive document diagnostic missing")
				}
			})
		}
	}
}
