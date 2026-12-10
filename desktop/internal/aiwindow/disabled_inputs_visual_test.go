//go:build vivahead && lithevisual

package aiwindow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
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
