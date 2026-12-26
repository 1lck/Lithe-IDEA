//go:build vivahead && lithevisual

package logwindow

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
				f := newExportFixture(t)
				fillRecords(f.model, 40)
				f.model.follows = false
				w := newWindow(NewController(WindowOptions{
					Text:       func() *i18n.Messages { return i18n.For(lang) },
					Dark:       func() bool { return dark },
					Appearance: func() *appearance.Snapshot { return published.Look(dark) },
				}), f.model)
				f.model.opts.Wake = w.inv.Invalidate
				cfg := w.config()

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
					if err := session.Screenshot(filepath.Join(out, "theme-logwindow-"+scene+"-"+mode+"-"+lang.Code()+".png")); err != nil {
						t.Fatal(err)
					}
				}
				capture("before")
				published = pub
				capture("after")
			})
		}
	}
}
