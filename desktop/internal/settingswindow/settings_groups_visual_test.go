//go:build vivahead && lithevisual

package settingswindow

import (
	"context"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/headless"
)

// TestVisualSettingsGroups renders where the sidebar puts the Version Control, Build and Tools
// pages, with Version Control, Build and Tools expanded: the Version Control directory, the Git
// page, the Build directory, the Console page and the Trusted Locations page. Dark scenes are in
// Chinese, light ones in English. The loader is the tests' fake, so Trusted Locations is listed;
// only its own page loads it.
func TestVisualSettingsGroups(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture the settings groups")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	scenes := []struct {
		name string
		page pageID
	}{
		{"fonts", pageFonts},
		{"build-tree", pageBuild},
		{"version-control", pageVersionControl},
		{"git", pageGit},
		{"build", pageBuild},
		{"console", pageConsole},
		{"trusted-locations", pageTrustedLocations},
	}
	for _, look := range []struct {
		theme    string
		language i18n.Language
	}{{"dark", i18n.Chinese}, {"light", i18n.English}} {
		for _, scene := range scenes {
			t.Run(scene.name+"-"+look.theme, func(t *testing.T) {
				language := look.language
				loader := &fakeLocationsLoader{}
				loader.set("/Users/example/Projects")
				opts := Options{
					Text: func() *i18n.Messages { return i18n.For(language) }, Language: func() i18n.Language { return language },
					SystemLanguage: language, SystemDark: func() bool { return look.theme == "dark" },
					Toolchains: loader,
				}
				if scene.name == "build-tree" {
					client := core.NewClient()
					contributions := buildPageContributions(t, 3)
					opts.PluginSettings = newBuildFormSource(t, client, contributions)
					opts.SettingsNavigation = client.SettingsNavigation
					opts.SettingsPages = func(ctx context.Context, _ i18n.Language) ([]core.SettingsPage, error) {
						return client.SettingsPages(ctx, contributions, "")
					}
				}
				w := newWindow(NewController(opts), Values{Theme: look.theme, Language: language.Code()})
				w.sess.page = scene.page
				w.sess.open[pageAppearance] = false
				w.sess.open[pageEditor] = scene.page == pageFonts
				w.sess.open[pageVersionControl] = true
				w.sess.open[pageBuild] = true
				w.sess.open[pageTools] = true
				session, err := headless.Open(w.config(), nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)
				d := &windowDriver{t: t, w: w, driver: session.Driver()}
				if scene.name == "build-tree" {
					d.until("build tools", func() bool { return len(buildRows(w)) == 1 })
					d.clickHit(d.sidebarHit(kindTitle(language, "buildSystem")))
					d.until("expanded tools", func() bool { return len(buildRows(w)) == 4 })
					d.clickHit(d.sidebarHit(w.dynamic.pages[1].Title))
					d.until("selected tool settings", func() bool { return w.dynamicPage == w.dynamic.pages[1].Key && d.wrapped("Parallel jobs") })
				}
				if scene.page == pageTrustedLocations {
					l := w.toolchains.locations
					d.until("the trusted folders to load", func() bool { return l.loaded && !l.busy() })
				}
				d.pump()
				if err := session.Screenshot(filepath.Join(out, scene.name+"-"+look.theme+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
