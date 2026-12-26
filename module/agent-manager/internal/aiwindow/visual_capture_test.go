//go:build vivahead && lithevisual

package aiwindow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/headless"
)

// TestVisualAIWindow renders the production window over the synthetic data, in both palettes and
// both languages, for each of pageScenarios that is captured. Opt in with
// -tags 'vivahead lithevisual' and LITHE_VISUAL_OUTPUT_DIR.
func TestVisualAIWindow(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture the AI management window")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, language := range []i18n.Language{i18n.Chinese, i18n.English} {
		for _, theme := range []string{"dark", "light"} {
			for _, scenario := range pageScenarios() {
				if !scenario.captured {
					continue
				}
				t.Run(scenario.id+"-"+theme+"-"+language.Code(), func(t *testing.T) {
					w, log := openScenario(t, language, theme == "dark", scenario.page)
					session, err := headless.Open(w.config(), nil, headless.Options{})
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(session.Close)
					settle(t, w.model)
					if scenario.setUp != nil {
						scenario.setUp(w.model)
						settle(t, w.model)
					}
					if err := session.Frame(); err != nil {
						t.Fatal(err)
					}
					if err := session.Rest(); err != nil {
						t.Fatal(err)
					}
					if len(log.failures) != 0 {
						t.Fatalf("calls failed: %v", log.failures)
					}
					name := "ai-window-" + scenario.id + "-" + theme + "-" + language.Code() + ".png"
					if err := session.Screenshot(filepath.Join(out, name)); err != nil {
						t.Fatal(err)
					}
				})
			}
		}
	}
}

// TestVisualAIWindowUsagePopups renders the pop-ups of the Usage page's controls over the synthetic
// data: the menu of the model filter, open over the names the period used, and the calendar of the
// first day of a custom range. Opt in like TestVisualAIWindow.
func TestVisualAIWindowUsagePopups(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture the AI management window")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	popups := []struct {
		id    string
		setUp func(m *Model)
		// control is the selector of what a click on opens the pop-up from.
		control func(language i18n.Language) string
	}{
		// The filter button is told from the chart's split tab of the same name by its identity.
		{"usage-model-menu", nil, func(i18n.Language) string { return "id:models" }},
		{"usage-calendar", func(m *Model) { m.setCustomRange(novDay(24), novDay(27)) }, func(i18n.Language) string { return "button:2026-11-24" }},
	}
	for _, language := range []i18n.Language{i18n.Chinese, i18n.English} {
		for _, theme := range []string{"dark", "light"} {
			for _, popup := range popups {
				t.Run(popup.id+"-"+theme+"-"+language.Code(), func(t *testing.T) {
					w, log := openScenario(t, language, theme == "dark", PageUsage)
					session, err := headless.Open(w.config(), nil, headless.Options{})
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(session.Close)
					settle(t, w.model)
					if popup.setUp != nil {
						popup.setUp(w.model)
						settle(t, w.model)
					}
					if err := session.Frame(); err != nil {
						t.Fatal(err)
					}
					if err := session.ClickLabel(popup.control(language)); err != nil {
						t.Fatal(err)
					}
					settle(t, w.model)
					if err := session.Frame(); err != nil {
						t.Fatal(err)
					}
					if err := session.Rest(); err != nil {
						t.Fatal(err)
					}
					if len(log.failures) != 0 {
						t.Fatalf("calls failed: %v", log.failures)
					}
					name := "ai-window-" + popup.id + "-" + theme + "-" + language.Code() + ".png"
					if err := session.Screenshot(filepath.Join(out, name)); err != nil {
						t.Fatal(err)
					}
				})
			}
		}
	}
}

// TestVisualAIWindowUsageChartHover renders the tooltip of a bar of the chart of tokens by day:
// the pointer rests on the chart's last bar. Opt in like TestVisualAIWindow.
func TestVisualAIWindowUsageChartHover(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture the AI management window")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, language := range []i18n.Language{i18n.Chinese, i18n.English} {
		for _, theme := range []string{"dark", "light"} {
			t.Run(theme+"-"+language.Code(), func(t *testing.T) {
				w, _ := openScenario(t, language, theme == "dark", PageUsage)
				session, err := headless.Open(w.config(), nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)
				settle(t, w.model)
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
				title := i18n.Shared(language, "desktop.aiWindow.usage.tokens") + " · " + i18n.Shared(language, "desktop.aiWindow.usage.granularityDay")
				hit, ok := session.Hit(title)
				if !ok {
					t.Fatalf("no chart named %q", title)
				}
				// The last bar is at the right end of the plot, a little in from the edge.
				x := hit.Bounds.X + hit.Bounds.Width*0.90
				y := hit.Bounds.Y + hit.Bounds.Height*0.8
				if err := session.Move(x, y); err != nil {
					t.Fatal(err)
				}
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
				if err := session.Rest(); err != nil {
					t.Fatal(err)
				}
				name := "ai-window-usage-chart-hover-" + theme + "-" + language.Code() + ".png"
				if err := session.Screenshot(filepath.Join(out, name)); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

// TestVisualAIWindowShell renders the window's sidebar over the Library, whose categories and
// counts are the most the sidebar holds, in each state shellStates names, and with the pointer on
// a page's row. Opt in like TestVisualAIWindow.
func TestVisualAIWindowShell(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture the AI management window")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	states := append(shellStates[:len(shellStates):len(shellStates)], struct {
		id     string
		width  float32
		hidden bool
	}{"shell-hover", 0, false})
	for _, language := range []i18n.Language{i18n.Chinese, i18n.English} {
		for _, theme := range []string{"dark", "light"} {
			for _, state := range states {
				t.Run(state.id+"-"+theme+"-"+language.Code(), func(t *testing.T) {
					w, log := openScenario(t, language, theme == "dark", PageLibrary)
					w.side.split.Pos = state.width
					session, err := headless.Open(w.config(), nil, headless.Options{})
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(session.Close)
					settle(t, w.model)
					w.model.showLibraryTab(librarySkills)
					settle(t, w.model)
					if err := session.Frame(); err != nil {
						t.Fatal(err)
					}
					if state.hidden {
						chord := sidebarChord()
						if err := session.Driver().Chord(chord.Modifiers, chord.Name()); err != nil {
							t.Fatal(err)
						}
						if err := session.Frame(); err != nil {
							t.Fatal(err)
						}
						if !w.side.hidden {
							t.Fatal("the sidebar is still visible after its shortcut")
						}
					}
					if state.id == "shell-hover" {
						row, ok := session.Hit(i18n.Shared(language, "desktop.aiWindow.providers"))
						if !ok {
							t.Fatal("no row for the Providers page")
						}
						if err := session.Move(row.Bounds.X+row.Bounds.Width/2, row.Bounds.Y+row.Bounds.Height/2); err != nil {
							t.Fatal(err)
						}
						if err := session.Frame(); err != nil {
							t.Fatal(err)
						}
					}
					if err := session.Rest(); err != nil {
						t.Fatal(err)
					}
					if len(log.failures) != 0 {
						t.Fatalf("calls failed: %v", log.failures)
					}
					name := "ai-window-" + state.id + "-" + theme + "-" + language.Code() + ".png"
					if err := session.Screenshot(filepath.Join(out, name)); err != nil {
						t.Fatal(err)
					}
				})
			}
		}
	}
}
