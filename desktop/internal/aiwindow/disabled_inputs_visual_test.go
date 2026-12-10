//go:build vivahead && lithevisual

package aiwindow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/headless"
)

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
			w.model.library.openAgent = alphaKey
			w.inv.Invalidate()
			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}
			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}

			alphaName := ""
			for _, agent := range threeAgentAgents() {
				if agent.Key == alphaKey {
					alphaName = agent.Name
					break
				}
			}
			ownLabel := i18n.SharedFormat(tc.language, "desktop.aiWindow.library.instructions.own", map[string]string{"agent": alphaName})
			extraHit, ok := session.Hit(ownLabel)
			if !ok {
				t.Fatalf("missing extra TextArea hit %q", ownLabel)
			}
			if err := session.Click(extraHit.Bounds.X+extraHit.Bounds.Width/2, extraHit.Bounds.Y+extraHit.Bounds.Height/2); err != nil {
				t.Fatal(err)
			}
			if err := session.Driver().Type("Prefer small patches"); err != nil {
				t.Fatal(err)
			}
			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}
			if got := session.Driver().Snapshot().Focused; got != extraHit.ID {
				t.Fatalf("idle focused ID = %v, want %v", got, extraHit.ID)
			}
			if err := session.Screenshot(filepath.Join(out, "instructions-extra-idle-"+tc.name+".png")); err != nil {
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
			if err := session.Screenshot(filepath.Join(out, "instructions-extra-busy-"+tc.name+".png")); err != nil {
				t.Fatal(err)
			}
			src.Release()
			settle(t, w.model)
		})
	}
}
