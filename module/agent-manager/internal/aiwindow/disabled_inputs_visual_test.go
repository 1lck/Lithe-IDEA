//go:build vivahead && lithevisual

package aiwindow

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/ai"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

func visualTextFieldHit(t *testing.T, session *headless.Session, label string) gfx.Hit {
	t.Helper()
	var hits []gfx.Hit
	for _, hit := range session.Driver().Snapshot().Hits {
		if hit.Label == label && hit.Role == gfx.RoleTextField {
			hits = append(hits, hit)
		}
	}
	if len(hits) != 1 {
		t.Fatalf("%q textfield hits = %d, want 1", label, len(hits))
	}
	return hits[0]
}

func captureInstructionsBusyTransition(
	t *testing.T,
	out string,
	prefix string,
	open func(*window),
	targetLabel func(i18n.Language) string,
	typing string,
) {
	t.Helper()
	for _, tc := range []struct {
		name     string
		theme    string
		language i18n.Language
	}{
		{name: "dark", theme: "dark", language: i18n.Chinese},
		{name: "light", theme: "light", language: i18n.English},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := newFakeSource()
			base.library = threeAgentLibrary()
			for _, key := range []string{alphaKey, betaKey, gammaKey} {
				setInstructionFile(&base.library, key, agents.InstructionsCurrent, 0, true)
			}
			src := newBlockingLibrarySource(base)
			w, _ := openScenarioOver(t, src, tc.language, tc.theme == "dark", PageLibrary)
			w.model.opts.Agents = threeAgentAgents
			w.model.showLibraryTab(libraryInstructions)

			config := w.config()
			config.Height = 960
			session, err := headless.Open(config, nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(session.Close)
			t.Cleanup(src.Release)

			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}
			settle(t, w.model)
			if open != nil {
				open(w)
			}
			w.inv.Invalidate()
			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}
			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}

			label := targetLabel(tc.language)
			hit := visualTextFieldHit(t, session, label)
			if err := session.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
				t.Fatal(err)
			}
			if err := session.Driver().Type(typing); err != nil {
				t.Fatal(err)
			}
			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}
			if got := session.Driver().Snapshot().Focused; got != hit.ID {
				t.Fatalf("idle focused ID = %v, want %v", got, hit.ID)
			}
			if err := session.Screenshot(filepath.Join(out, prefix+"-idle-"+tc.name+".png")); err != nil {
				t.Fatal(err)
			}

			src.blockSaves.Store(true)
			if _, err := session.Driver().ShortcutChord(aiPrimaryModifier(), 's'); err != nil {
				t.Fatal(err)
			}
			src.AwaitSaveStarted(t)
			w.inv.Invalidate()
			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}
			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}
			if !w.model.library.saving {
				t.Fatal("library model did not enter saving state")
			}
			if err := session.Screenshot(filepath.Join(out, prefix+"-busy-"+tc.name+".png")); err != nil {
				t.Fatal(err)
			}
			src.Release()
			settle(t, w.model)
		})
	}
}

// TestVisualLibraryInstructionsBusyDisabledInputs captures paired idle and saving frames of
// the AI Library -> Instructions per-agent extra TextArea (#1821 Item 1 Batch 2) in dark
// Chinese and light English.
func TestVisualLibraryInstructionsBusyDisabledInputs(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	alphaName := ""
	for _, agent := range threeAgentAgents() {
		if agent.Key == alphaKey {
			alphaName = agent.Name
			break
		}
	}
	captureInstructionsBusyTransition(
		t,
		out,
		"instructions-extra",
		func(w *window) { w.model.library.openAgent = alphaKey },
		func(lang i18n.Language) string {
			return i18n.SharedFormat(lang, "desktop.aiWindow.library.instructions.own", map[string]string{"agent": alphaName})
		},
		"Prefer small patches",
	)
}

// TestVisualLibraryInstructionSetEditorBusyDisabledInputs captures paired idle and saving frames of
// the AI Library -> Instructions setEditor form (#2903) in dark Chinese and light English.
func TestVisualLibraryInstructionSetEditorBusyDisabledInputs(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	captureInstructionsBusyTransition(
		t,
		out,
		"instructions-set-editor",
		func(w *window) { w.model.library.openSet = "set-1" },
		func(lang i18n.Language) string {
			return i18n.Shared(lang, "desktop.aiWindow.library.instructions.setName")
		},
		" v2",
	)
}

type asyncFormVisualSpec struct {
	prefix    string
	page      Page
	configure func(*Model)
	setup     func(*testing.T, *window, *blockingAIWindowSource, *headless.Session, i18n.Language)
	trigger   func(*testing.T, *window, *blockingAIWindowSource, *headless.Session, i18n.Language)
	check     func(*testing.T, *window)
}

func visualHitOfRole(t *testing.T, session *headless.Session, label string, role gfx.Role) gfx.Hit {
	t.Helper()
	var hits []gfx.Hit
	for _, hit := range session.Driver().Snapshot().Hits {
		if hit.Label == label && hit.Role == role {
			hits = append(hits, hit)
		}
	}
	if len(hits) != 1 {
		t.Fatalf("%q role %v hits = %d, want 1", label, role, len(hits))
	}
	return hits[0]
}

func visualClick(t *testing.T, session *headless.Session, hit gfx.Hit) {
	t.Helper()
	if err := session.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
}

func captureAsyncFormVisual(t *testing.T, out string, spec asyncFormVisualSpec) {
	t.Helper()
	for _, tc := range []struct {
		name     string
		theme    string
		language i18n.Language
	}{
		{name: "dark", theme: "dark", language: i18n.Chinese},
		{name: "light", theme: "light", language: i18n.English},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := newBlockingAIWindowSource(newFakeSource())
			w, _ := openScenarioOver(t, src, tc.language, tc.theme == "dark", spec.page)
			if spec.configure != nil {
				spec.configure(w.model)
			}
			config := w.config()
			config.Height = 1000
			session, err := headless.Open(config, nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(session.Close)
			t.Cleanup(src.ReleaseAll)

			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}
			settle(t, w.model)
			w.inv.Invalidate()
			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}
			if err := session.Rest(); err != nil {
				t.Fatal(err)
			}

			spec.setup(t, w, src, session, tc.language)
			if err := session.Rest(); err != nil {
				t.Fatal(err)
			}
			if err := session.Screenshot(filepath.Join(out, spec.prefix+"-idle-"+tc.name+".png")); err != nil {
				t.Fatal(err)
			}

			spec.trigger(t, w, src, session, tc.language)
			w.inv.Invalidate()
			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}
			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}
			if err := session.Rest(); err != nil {
				t.Fatal(err)
			}
			spec.check(t, w)
			if err := session.Screenshot(filepath.Join(out, spec.prefix+"-busy-"+tc.name+".png")); err != nil {
				t.Fatal(err)
			}
			src.ReleaseAll()
			settle(t, w.model)
		})
	}
}

func TestVisualPlansInlineBusyDisabledInputs(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	t.Run("naming", func(t *testing.T) {
		captureAsyncFormVisual(t, out, asyncFormVisualSpec{
			prefix: "plans-naming",
			page:   PageAgents,
			setup: func(t *testing.T, w *window, _ *blockingAIWindowSource, session *headless.Session, lang i18n.Language) {
				w.model.startNaming()
				w.inv.Invalidate()
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
				hit := visualTextFieldHit(t, session, i18n.Shared(lang, "desktop.aiWindow.plans.name"))
				visualClick(t, session, hit)
				if err := session.Driver().Type("Sprint Plan"); err != nil {
					t.Fatal(err)
				}
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
			},
			trigger: func(t *testing.T, _ *window, src *blockingAIWindowSource, session *headless.Session, _ i18n.Language) {
				src.captureGate.Arm(nil)
				if err := session.Driver().Key(gfx.KeyEnter, 0); err != nil {
					t.Fatal(err)
				}
				src.captureGate.Await(t, "CapturePlan")
			},
			check: func(t *testing.T, w *window) {
				if !w.model.plans.busy[newPlanItem] {
					t.Fatal("plans model did not enter naming busy state")
				}
			},
		})
	})

	t.Run("rename", func(t *testing.T) {
		captureAsyncFormVisual(t, out, asyncFormVisualSpec{
			prefix: "plans-rename",
			page:   PageAgents,
			setup: func(t *testing.T, w *window, _ *blockingAIWindowSource, session *headless.Session, lang i18n.Language) {
				w.model.togglePlan(focusPlan)
				w.model.startRename(focusPlan)
				w.inv.Invalidate()
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
				hit := visualTextFieldHit(t, session, i18n.Shared(lang, "desktop.aiWindow.plans.name"))
				visualClick(t, session, hit)
				if err := session.Driver().Type(" Next"); err != nil {
					t.Fatal(err)
				}
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
			},
			trigger: func(t *testing.T, _ *window, src *blockingAIWindowSource, session *headless.Session, _ i18n.Language) {
				src.renameGate.Arm(nil)
				if err := session.Driver().Key(gfx.KeyEnter, 0); err != nil {
					t.Fatal(err)
				}
				src.renameGate.Await(t, "RenamePlan")
			},
			check: func(t *testing.T, w *window) {
				if !w.model.plans.busy[focusPlan] {
					t.Fatal("plans model did not enter rename busy state")
				}
			},
		})
	})
}

func TestVisualSkillsDialogsBusyDisabledInputs(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	t.Run("new", func(t *testing.T) {
		captureAsyncFormVisual(t, out, asyncFormVisualSpec{
			prefix: "skills-new",
			page:   PageLibrary,
			configure: func(m *Model) {
				m.showLibraryTab(librarySkills)
			},
			setup: func(t *testing.T, w *window, _ *blockingAIWindowSource, session *headless.Session, lang i18n.Language) {
				w.model.openNewSkill()
				w.inv.Invalidate()
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
				visualClick(t, session, visualTextFieldHit(t, session, i18n.Shared(lang, "desktop.aiWindow.library.skills.name")))
				if err := session.Driver().Type("audit-skill"); err != nil {
					t.Fatal(err)
				}
				visualClick(t, session, visualTextFieldHit(t, session, i18n.Shared(lang, "desktop.aiWindow.library.skills.description")))
				if err := session.Driver().Type("Checks style"); err != nil {
					t.Fatal(err)
				}
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
			},
			trigger: func(t *testing.T, _ *window, src *blockingAIWindowSource, session *headless.Session, lang i18n.Language) {
				src.createGate.Arm(nil)
				visualClick(t, session, visualHitOfRole(t, session, i18n.Shared(lang, "desktop.aiWindow.library.skills.create"), gfx.RoleButton))
				src.createGate.Await(t, "CreateSkill")
			},
			check: func(t *testing.T, w *window) {
				if !w.model.library.newSkill.saving {
					t.Fatal("newSkillDialog did not enter saving state")
				}
			},
		})
	})

	t.Run("edit", func(t *testing.T) {
		captureAsyncFormVisual(t, out, asyncFormVisualSpec{
			prefix: "skills-edit",
			page:   PageLibrary,
			configure: func(m *Model) {
				m.showLibraryTab(librarySkills)
			},
			setup: func(t *testing.T, w *window, _ *blockingAIWindowSource, session *headless.Session, lang i18n.Language) {
				w.model.openSkill("release-notes")
				settle(t, w.model)
				w.inv.Invalidate()
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
				visualClick(t, session, visualTextFieldHit(t, session, i18n.Shared(lang, "desktop.aiWindow.library.skills.file")))
				if err := session.Driver().Type("\nVerify screenshots."); err != nil {
					t.Fatal(err)
				}
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
			},
			trigger: func(t *testing.T, _ *window, src *blockingAIWindowSource, session *headless.Session, lang i18n.Language) {
				src.writeGate.Arm(nil)
				visualClick(t, session, visualHitOfRole(t, session, i18n.Shared(lang, "desktop.aiWindow.save"), gfx.RoleButton))
				src.writeGate.Await(t, "WriteSkill")
			},
			check: func(t *testing.T, w *window) {
				if !w.model.library.skillEdit.saving {
					t.Fatal("skillEditorDialog did not enter saving state")
				}
			},
		})
	})
}

func TestVisualUsagePriceFormBusyDisabledInputs(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	captureAsyncFormVisual(t, out, asyncFormVisualSpec{
		prefix: "pricing-form",
		page:   PageUsage,
		setup: func(t *testing.T, w *window, _ *blockingAIWindowSource, session *headless.Session, lang i18n.Language) {
			w.model.openPrices()
			settle(t, w.model)
			w.model.editPrice("")
			w.inv.Invalidate()
			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}
			visualClick(t, session, visualTextFieldHit(t, session, i18n.Shared(lang, "desktop.aiWindow.usage.priceModel")))
			if err := session.Driver().Type("custom-model"); err != nil {
				t.Fatal(err)
			}
			visualClick(t, session, visualTextFieldHit(t, session, i18n.Shared(lang, "desktop.aiWindow.usage.priceInput")))
			if err := session.Driver().Type("1.5"); err != nil {
				t.Fatal(err)
			}
			visualClick(t, session, visualTextFieldHit(t, session, i18n.Shared(lang, "desktop.aiWindow.usage.priceOutput")))
			if err := session.Driver().Type("6"); err != nil {
				t.Fatal(err)
			}
			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}
		},
		trigger: func(t *testing.T, _ *window, src *blockingAIWindowSource, session *headless.Session, lang i18n.Language) {
			src.priceGate.Arm(nil)
			visualClick(t, session, visualHitOfRole(t, session, i18n.Shared(lang, "desktop.aiWindow.save"), gfx.RoleButton))
			src.priceGate.Await(t, "SetPrice")
		},
		check: func(t *testing.T, w *window) {
			if !w.model.pricing.prices.saving {
				t.Fatal("pricesDialog did not enter saving state")
			}
		},
	})
}

func TestVisualUsageAlertsDialogBusyDisabledInputs(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	captureAsyncFormVisual(t, out, asyncFormVisualSpec{
		prefix: "usage-alerts",
		page:   PageUsage,
		setup: func(t *testing.T, w *window, _ *blockingAIWindowSource, session *headless.Session, _ i18n.Language) {
			w.model.openAlerts(alphaLimits(t, w.model))
			w.inv.Invalidate()
			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}
			d := &w.model.usage.allowance.alerts
			visualClick(t, session, visualTextFieldHit(t, session, d.windows[0].name))
			if err := session.Driver().Type("50, 80"); err != nil {
				t.Fatal(err)
			}
			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}
		},
		trigger: func(t *testing.T, _ *window, src *blockingAIWindowSource, session *headless.Session, lang i18n.Language) {
			src.alertGate.Arm(nil)
			visualClick(t, session, visualHitOfRole(t, session, i18n.Shared(lang, "desktop.aiWindow.save"), gfx.RoleButton))
			src.alertGate.Await(t, "SetRateAlert")
		},
		check: func(t *testing.T, w *window) {
			if !w.model.usage.allowance.alerts.saving {
				t.Fatal("alertsDialog did not enter saving state")
			}
		},
	})
}

func TestVisualLibraryPasteServersBusyDisabledInputs(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	captureAsyncFormVisual(t, out, asyncFormVisualSpec{
		prefix: "library-paste",
		page:   PageLibrary,
		configure: func(m *Model) {
			m.showLibraryTab(libraryServers)
		},
		setup: func(t *testing.T, w *window, src *blockingAIWindowSource, session *headless.Session, lang i18n.Language) {
			src.parsed = agents.ParsedServers{
				Servers: []agents.LibraryServer{{Name: "notes-mcp", Transport: "stdio", Command: "notes-server"}},
			}
			w.model.openServer("")
			w.model.library.server.showPaste(true)
			w.inv.Invalidate()
			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}
			visualClick(t, session, visualTextFieldHit(t, session, i18n.Shared(lang, "desktop.aiWindow.library.servers.pasteLabel")))
			if err := session.Driver().Type(`{"notes":{"command":"notes"}}`); err != nil {
				t.Fatal(err)
			}
			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}
		},
		trigger: func(t *testing.T, _ *window, src *blockingAIWindowSource, session *headless.Session, lang i18n.Language) {
			src.parseGate.Arm(nil)
			visualClick(t, session, visualHitOfRole(t, session, i18n.Shared(lang, "desktop.aiWindow.library.servers.read"), gfx.RoleButton))
			src.parseGate.Await(t, "ParseServers")
		},
		check: func(t *testing.T, w *window) {
			if !w.model.library.server.reading {
				t.Fatal("serverDialog paste mode did not enter reading state")
			}
		},
	})
}

// TestVisualAgentsModelFieldBusyReadOnly captures paired idle and busy-readonly frames of the
// AI Agents page model text field (#1821 Item 1 Batch 3) in dark Chinese and light English.
func TestVisualAgentsModelFieldBusyReadOnly(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	captureAsyncFormVisual(t, out, asyncFormVisualSpec{
		prefix: "agents-model-field",
		page:   PageAgents,
		configure: func(m *Model) {
			m.opts.Agents = func() []Agent { return testAgents()[:1] }
			base := m.opts.Source.(*blockingAIWindowSource).fakeSource
			base.mu.Lock()
			base.providers.Agents[0].Models = nil
			base.providers.Agents[0].Model = &agents.CurrentModel{
				ID:     "model-alpha",
				Source: &agents.ValueSource{Layer: agents.LayerUser, File: "config", Path: testHome + "/.alpha/config.toml"},
			}
			base.mu.Unlock()
		},
		setup: func(t *testing.T, _ *window, _ *blockingAIWindowSource, session *headless.Session, lang i18n.Language) {
			visualClick(t, session, visualTextFieldHit(t, session, i18n.Shared(lang, "desktop.aiWindow.providers.model")))
			if err := session.Driver().Type("-next"); err != nil {
				t.Fatal(err)
			}
			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}
		},
		trigger: func(t *testing.T, _ *window, src *blockingAIWindowSource, session *headless.Session, _ i18n.Language) {
			src.applyProvidersGate.Arm(nil)
			if err := session.Driver().Key(gfx.KeyEnter, 0); err != nil {
				t.Fatal(err)
			}
			src.applyProvidersGate.Await(t, "ApplyProviders")
		},
		check: func(t *testing.T, w *window) {
			if !w.model.providers.busy(fieldKey(alphaKey, agents.ProviderOpSetModel)) {
				t.Fatal("providers model did not mark alpha model field busy")
			}
		},
	})
}

func captureBlockingGlobalProvidersVisual(
	t *testing.T,
	out string,
	prefix string,
	setup func(*testing.T, *window, *blockingGlobalProviders, *headless.Session, i18n.Language),
	trigger func(*testing.T, *window, *blockingGlobalProviders, *headless.Session, i18n.Language),
	check func(*testing.T, *window),
) {
	t.Helper()
	for _, tc := range []struct {
		name     string
		theme    string
		language i18n.Language
	}{
		{name: "dark", theme: "dark", language: i18n.Chinese},
		{name: "light", theme: "light", language: i18n.English},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := newFakeSource()
			gp := &blockingGlobalProviders{
				fakeGlobalProviders: &fakeGlobalProviders{providers: sampleGlobalProviders(), agents: source},
			}
			keyStore := credentials.NewProviderKeyStore(filepath.Join(t.TempDir(), "ai-provider-keys.json"), nil, credentials.ProviderKeyStorageFile)
			_ = keyStore.Set(t.Context(), "lithe-relay", "primary", "sk-user-demo-secret-aszY")

			w := &window{ctrl: NewController(WindowOptions{
				Source:          source,
				GlobalProviders: gp,
				ProbeKernel:     ai.NewClient(core.NewClient()),
				ProviderKeys:    keyStore,
				Language:        func() i18n.Language { return tc.language },
				Dark:            func() bool { return tc.theme == "dark" },
				Agents:          func() []Agent { return testAgents() },
				Now:             func() time.Time { return testNow },
			})}
			w.model = newModel(w.ctrl.opts, PageProviders, func() { w.inv.Invalidate() })
			t.Cleanup(func() {
				w.model.close()
				w.model.running.Wait()
			})
			w.model.start()

			config := w.config()
			config.Height = 1040
			session, err := headless.Open(config, nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(session.Close)
			t.Cleanup(gp.saveGate.Release)
			t.Cleanup(gp.removeGate.Release)
			t.Cleanup(gp.useGlobalModelGate.Release)

			if err := session.Resize(windowWidth, 1040); err != nil {
				t.Fatal(err)
			}
			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}
			settle(t, w.model)
			w.inv.Invalidate()
			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}
			if err := session.Rest(); err != nil {
				t.Fatal(err)
			}

			setup(t, w, gp, session, tc.language)
			if err := session.Rest(); err != nil {
				t.Fatal(err)
			}
			if err := session.Screenshot(filepath.Join(out, prefix+"-idle-"+tc.name+".png")); err != nil {
				t.Fatal(err)
			}

			trigger(t, w, gp, session, tc.language)
			w.inv.Invalidate()
			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}
			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}
			if err := session.Rest(); err != nil {
				t.Fatal(err)
			}
			check(t, w)
			if err := session.Screenshot(filepath.Join(out, prefix+"-busy-"+tc.name+".png")); err != nil {
				t.Fatal(err)
			}
			gp.saveGate.Release()
			settle(t, w.model)
		})
	}
}

func TestVisualGlobalProviderAndAgentSettingsBusyDisabledInputs(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	t.Run("global-provider-edit", func(t *testing.T) {
		captureBlockingGlobalProvidersVisual(t, out, "global-provider-edit",
			func(t *testing.T, w *window, _ *blockingGlobalProviders, session *headless.Session, lang i18n.Language) {
				w.model.openEditGlobalProvider("lithe-relay")
				d := &w.model.globalProviders.edit
				d.accounts = append(d.accounts, globalAccountDraft{id: "backup", label: "Backup", protocol: agents.WireProtocolResponses})
				d.accounts[0].editing = true
				d.builtinPickerOpen = true
				d.detectionRows = []ai.ProtocolDetectionRow{
					{Protocol: agents.WireProtocolChatCompletions, BaseURL: "https://chat.example.com/v1", Result: ai.ProbeOutcome{Category: "noKey"}},
					{Protocol: agents.WireProtocolResponses, BaseURL: "https://api.example.com/v1", Result: ai.ProbeOutcome{Category: "ok", DurationMs: 2100}},
				}
				w.inv.Invalidate()
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
				visualClick(t, session, visualTextFieldHit(t, session, i18n.Shared(lang, "desktop.aiWindow.globalProviders.field.name")))
				if err := session.Driver().Type(" Pro"); err != nil {
					t.Fatal(err)
				}
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
			},
			func(t *testing.T, _ *window, gp *blockingGlobalProviders, session *headless.Session, lang i18n.Language) {
				gp.saveGate.Arm(nil)
				visualClick(t, session, visualHitOfRole(t, session, i18n.Shared(lang, "desktop.aiWindow.save"), gfx.RoleButton))
				gp.saveGate.Await(t, "SaveGlobalProvider")
			},
			func(t *testing.T, w *window) {
				if !w.model.globalProviders.edit.saving {
					t.Fatal("globalProviderDialog did not enter saving state")
				}
			},
		)
	})

	t.Run("global-provider-import", func(t *testing.T) {
		captureBlockingGlobalProvidersVisual(t, out, "global-provider-import",
			func(t *testing.T, _ *window, _ *blockingGlobalProviders, session *headless.Session, lang i18n.Language) {
				visualClick(t, session, visualHitOfRole(t, session, i18n.Shared(lang, "desktop.aiWindow.globalProviders.importAction"), gfx.RoleButton))
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
			},
			func(t *testing.T, _ *window, gp *blockingGlobalProviders, session *headless.Session, lang i18n.Language) {
				gp.saveGate.Arm(nil)
				var firstImport gfx.Hit
				for _, hit := range session.Driver().Snapshot().Hits {
					if hit.Label == i18n.Shared(lang, "desktop.aiWindow.globalProviders.importButton") && hit.Role == gfx.RoleButton {
						firstImport = hit
						break
					}
				}
				if firstImport.ID.IsZero() {
					t.Fatal("no import button found in import modal")
				}
				visualClick(t, session, firstImport)
				gp.saveGate.Await(t, "SaveGlobalProvider")
			},
			func(t *testing.T, w *window) {
				if !w.model.globalProviders.importDialog.busy {
					t.Fatal("importDialog did not enter busy state")
				}
			},
		)
	})

	t.Run("agent-settings", func(t *testing.T) {
		captureAsyncFormVisual(t, out, asyncFormVisualSpec{
			prefix: "agent-settings",
			page:   PageAgents,
			configure: func(m *Model) {
				m.opts.Agents = func() []Agent { return testAgents()[:1] }
				base := m.opts.Source.(*blockingAIWindowSource).fakeSource
				base.mu.Lock()
				base.providers.Agents[0].Operations = append(base.providers.Agents[0].Operations, agents.ProviderOpSetSetting)
				base.providers.Agents[0].Settings = []agents.AgentSetting{
					{
						ID:     "envLocked",
						Label:  "Locked mode",
						Kind:   agents.AgentSettingText,
						Value:  "strict",
						Source: &agents.ValueSource{Layer: agents.LayerEnvironment, Variable: "ALPHA_LOCKED"},
					},
					{
						ID:     "notes",
						Label:  "Notes",
						Kind:   agents.AgentSettingText,
						Value:  "",
						Source: &agents.ValueSource{Layer: agents.LayerUser},
					},
					{
						ID:     "autoApprove",
						Label:  "Auto approve",
						Kind:   agents.AgentSettingToggle,
						Value:  "false",
						Source: &agents.ValueSource{Layer: agents.LayerUser},
					},
				}
				base.mu.Unlock()
				m.toggleAgentDetail(alphaKey)
			},
			setup: func(t *testing.T, _ *window, _ *blockingAIWindowSource, session *headless.Session, _ i18n.Language) {
				visualClick(t, session, visualTextFieldHit(t, session, "Notes"))
				if err := session.Driver().Type("Prefer minimal diff"); err != nil {
					t.Fatal(err)
				}
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
			},
			trigger: func(t *testing.T, _ *window, src *blockingAIWindowSource, session *headless.Session, lang i18n.Language) {
				src.applyProvidersGate.Arm(nil)
				visualClick(t, session, visualHitOfRole(t, session, i18n.Shared(lang, "desktop.aiWindow.save"), gfx.RoleButton))
				src.applyProvidersGate.Await(t, "ApplyProviders")
			},
			check: func(t *testing.T, w *window) {
				if !w.model.providers.busy(settingItem(alphaKey, "notes")) {
					t.Fatal("agent setting notes did not enter busy state")
				}
			},
		})
	})
}

func TestVisualFollowupBusyDisabledModalsAndRowActions(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	t.Run("global-provider-folds", func(t *testing.T) {
		captureBlockingGlobalProvidersVisual(t, out, "global-provider-folds",
			func(t *testing.T, w *window, _ *blockingGlobalProviders, session *headless.Session, _ i18n.Language) {
				w.model.openEditGlobalProvider("lithe-relay")
				w.inv.Invalidate()
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
				if err := session.Driver().Scroll(gfx.ScrollEvent{X: windowWidth / 2, Y: 480, DeltaY: 600, Precise: true}); err != nil {
					t.Fatal(err)
				}
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
			},
			func(t *testing.T, _ *window, gp *blockingGlobalProviders, session *headless.Session, lang i18n.Language) {
				gp.saveGate.Arm(nil)
				visualClick(t, session, visualHitOfRole(t, session, i18n.Shared(lang, "desktop.aiWindow.save"), gfx.RoleButton))
				gp.saveGate.Await(t, "SaveGlobalProvider-folds")
			},
			func(t *testing.T, w *window) {
				if !w.model.globalProviders.edit.saving {
					t.Fatal("globalProviderDialog did not enter saving state")
				}
			},
		)
	})

	t.Run("global-provider-row", func(t *testing.T) {
		captureBlockingGlobalProvidersVisual(t, out, "global-provider-row",
			func(t *testing.T, w *window, _ *blockingGlobalProviders, session *headless.Session, _ i18n.Language) {
				w.model.revealGlobalRowKey("lithe-relay", "primary")
				settle(t, w.model)
				w.inv.Invalidate()
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
			},
			func(t *testing.T, _ *window, gp *blockingGlobalProviders, session *headless.Session, _ i18n.Language) {
				gp.saveGate.Arm(nil)
				visualClick(t, session, visualHitOfRole(t, session, "Lithe Relay", gfx.RoleSwitch))
				gp.saveGate.Await(t, "SaveGlobalProvider-row")
			},
			func(t *testing.T, w *window) {
				if !w.model.globalProviders.busy("lithe-relay") {
					t.Fatal("globalProviders did not mark lithe-relay busy")
				}
			},
		)
	})

	t.Run("plan-apply", func(t *testing.T) {
		captureAsyncFormVisual(t, out, asyncFormVisualSpec{
			prefix: "plan-apply",
			page:   PageAgents,
			setup: func(t *testing.T, w *window, _ *blockingAIWindowSource, session *headless.Session, _ i18n.Language) {
				w.model.previewPlan(focusPlan)
				settle(t, w.model)
				w.inv.Invalidate()
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
			},
			trigger: func(t *testing.T, _ *window, src *blockingAIWindowSource, session *headless.Session, lang i18n.Language) {
				src.applyPlanGate.Arm(nil)
				visualClick(t, session, visualHitOfRole(t, session, i18n.Shared(lang, "desktop.aiWindow.plans.apply"), gfx.RoleButton))
				src.applyPlanGate.Await(t, "ApplyPlan")
			},
			check: func(t *testing.T, w *window) {
				if !w.model.plans.apply.applying {
					t.Fatal("planApplyDialog did not enter applying state")
				}
			},
		})
	})

	t.Run("server-check-save", func(t *testing.T) {
		captureAsyncFormVisual(t, out, asyncFormVisualSpec{
			prefix: "server-check-save",
			page:   PageLibrary,
			configure: func(m *Model) {
				m.showLibraryTab(libraryServers)
			},
			setup: func(t *testing.T, w *window, _ *blockingAIWindowSource, session *headless.Session, _ i18n.Language) {
				w.model.checkServer("docs-search")
				settle(t, w.model)
				w.model.switchCheckedTool("search", false)
				w.inv.Invalidate()
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
			},
			trigger: func(t *testing.T, _ *window, src *blockingAIWindowSource, session *headless.Session, lang i18n.Language) {
				src.saveLibraryGate.Arm(nil)
				visualClick(t, session, visualHitOfRole(t, session, i18n.Shared(lang, "desktop.aiWindow.library.check.saveTools"), gfx.RoleButton))
				src.saveLibraryGate.Await(t, "SaveLibrary")
			},
			check: func(t *testing.T, w *window) {
				if !w.model.library.check.saving {
					t.Fatal("serverCheckDialog did not enter saving state")
				}
			},
		})
	})
}
