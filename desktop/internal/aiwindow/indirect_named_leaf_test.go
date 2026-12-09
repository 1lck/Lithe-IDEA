package aiwindow

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/uistyle"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

// paintWithTrailingText renders body followed immediately by an unnamed Text element in the same
// frame. Under -tags dev, any Part or Key passed to a leaf (Wrap, Icon, Text) leaves nextSet
// pending and triggers Viva's unusedName check on the trailing element.
func paintWithTrailingText(t *testing.T, page Page, prepare func(w *window), body func(w *window, c ui.C)) *app.Driver {
	t.Helper()
	w, log := openScenario(t, i18n.English, false, page)
	w.model.start()
	settle(t, w.model)
	if prepare != nil {
		prepare(w)
	}
	w.look()
	p := ui.NewPage(ui.PageConfig{
		View: func(c ui.C) {
			ui.Column(c).Fill().Children(func() {
				body(w, c)
				ui.Text(c, "after")
			})
		},
		Theme:       &w.theme,
		Background:  &w.background,
		Invalidator: &w.inv,
		BarStyle:    uistyle.Bars,
	})
	w.page = p
	config := ui.Configure(p, app.Config{
		Title:       "test",
		Width:       windowWidth,
		Height:      windowHeight,
		Invalidator: &w.inv,
		OnWake:      w.model.drain,
	})
	driver, err := app.NewDriver(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	if len(log.failures) != 0 {
		t.Fatalf("failures %v", log.failures)
	}
	return driver
}

// Opening the Usage page's agent filter menu draws each agent's icon through agentIcon inside
// menuRow right before the unnamed row label: passing Part("icon") to agentIcon panics in -tags
// dev (usage_controls_view.go:478).
func TestUsageAgentsFilterMenuPaintsInDevMode(t *testing.T) {
	w, driver, log := paintedWindow(t, PageUsage)
	w.controls.menu = menuAgents
	paint(t, driver)

	for _, name := range []string{"Alpha Agent", "Beta Agent"} {
		if !paints(driver, name) {
			t.Errorf("agents filter menu does not paint %q", name)
		}
	}
	if len(log.failures) != 0 {
		t.Fatalf("failures %v", log.failures)
	}
}

// Drawing unreadable document-directory notes on the Library subagents tab uses aside without
// passing a Key per agent (documents_view.go:376), so neither a subsequent unreadable note nor a
// trailing element trips Viva's unusedName check in -tags dev.
func TestDocumentsUnreadableAsidePaintsInDevMode(t *testing.T) {
	markUnreadable := func(m *Model, count int) {
		source := m.opts.Source.(*fakeSource)
		source.mu.Lock()
		for i := 0; i < count && i < len(source.library.Agents); i++ {
			source.library.Agents[i].Subagents = &agents.AgentDocuments{
				Path:  testHome + "/." + source.library.Agents[i].AgentID + "/agents",
				Error: "agentLibrary.unreadable",
			}
		}
		source.mu.Unlock()
		m.loadLibrary()
		settle(t, m)
	}

	t.Run("production-window", func(t *testing.T) {
		w, driver, log := paintedWindow(t, PageLibrary)
		markUnreadable(w.model, 2)
		w.model.showLibraryTab(librarySubagents)
		paint(t, driver)

		want := i18n.SharedFormat(i18n.English, "desktop.aiWindow.library.documents.unreadable", map[string]string{
			"agent": "Alpha Agent",
			"path":  "~/.alpha/agents",
		})
		if !paints(driver, want) {
			t.Errorf("subagents tab does not paint %q", want)
		}
		if len(log.failures) != 0 {
			t.Fatalf("failures %v", log.failures)
		}
	})

	t.Run("trailing-element", func(t *testing.T) {
		driver := paintWithTrailingText(t, PageLibrary, func(w *window) {
			markUnreadable(w.model, 1)
			w.model.library.view.Found.Subagents = nil
			w.model.showLibraryTab(librarySubagents)
		}, func(w *window, c ui.C) {
			w.foundDocuments(c, agents.CategorySubagents)
		})

		want := i18n.SharedFormat(i18n.English, "desktop.aiWindow.library.documents.unreadable", map[string]string{
			"agent": "Alpha Agent",
			"path":  "~/.alpha/agents",
		})
		if !paints(driver, want) {
			t.Errorf("foundDocuments does not paint %q", want)
		}
	})
}

// Drawing the three plan asides (unread agents, naming hint, empty plan contents) uses aside
// without Part names (plans_view.go:84, 157, 192), so trailing elements do not panic in -tags dev.
func TestPlansAsidesPaintWithoutLeakingLeafNamesInDevMode(t *testing.T) {
	emptyPlan := agents.Plan{ID: "empty-plan", Name: "Empty"}
	cases := []struct {
		name    string
		want    string
		prepare func(w *window)
		body    func(w *window, c ui.C)
	}{
		{
			name: "unread",
			want: i18n.SharedFormat(i18n.English, "desktop.aiWindow.plans.unread", map[string]string{
				"agents": "Alpha Agent",
			}),
			prepare: func(w *window) {
				w.model.plans.unread = []agents.PlanItem{{Agent: alphaKey, Reason: "agentProviders.readFailed"}}
			},
			body: func(w *window, c ui.C) {
				w.plansSection(c.Part("plans"))
			},
		},
		{
			name: "hint",
			want: i18n.Shared(i18n.English, "desktop.aiWindow.plans.nameHint"),
			prepare: func(w *window) {
				w.model.startNaming()
				// Keep plans.problem empty so this test isolates plans_view.go:157 rather than
				// triggering the separate named-leaf on plans_view.go:155 tracked in #2736.
				w.model.plans.problem = ""
			},
			body: func(w *window, c ui.C) {
				w.planNameField(c.Part("naming"))
			},
		},
		{
			name: "none",
			want: i18n.Shared(i18n.English, "desktop.aiWindow.plans.nothingKept"),
			prepare: func(w *window) {
				w.model.plans.list = append(w.model.plans.list, emptyPlan)
				w.model.plans.open = emptyPlan.ID
			},
			body: func(w *window, c ui.C) {
				w.planDetail(c.Part("detail"), emptyPlan)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, driver, log := paintedWindow(t, PageAgents)
			tc.prepare(w)
			paint(t, driver)
			if !paints(driver, tc.want) {
				t.Errorf("Agents page does not paint %q", tc.want)
			}
			if len(log.failures) != 0 {
				t.Fatalf("failures %v", log.failures)
			}

			trailing := paintWithTrailingText(t, PageAgents, tc.prepare, tc.body)
			if !paints(trailing, tc.want) {
				t.Errorf("%s body does not paint %q", tc.name, tc.want)
			}
		})
	}
}
