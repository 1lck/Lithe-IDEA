//go:build vivahead && lithevisual

package workbench

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/ai"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// TestVisualBusyDisabledInputs captures paired idle and busy frames for dialogs and panels whose
// text inputs use Disabled(...) while work is in flight (#1821 Item 1): Clone dialog, Commit
// panel, and AI Inline Edit dialog across dark/zh-Hans and light/en.
func TestVisualBusyDisabledInputs(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en"}} {
		open := func(t *testing.T, kernel Kernel, aiKernel ai.Kernel) (*harness, *headless.Session) {
			t.Helper()
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, settings{Theme: themeChoice(look.theme), Language: look.language, DisableAutoSave: true}); err != nil {
				t.Fatal(err)
			}
			var session *headless.Session
			h := newHarnessWithDriver(t, Options{Kernel: kernel, AIKernel: aiKernel, Store: prefs, Languages: []string{look.language}}, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1200, 760
				var err error
				session, err = headless.Open(config, nil, headless.Options{})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			return h, session
		}

		t.Run("clone-"+look.theme, func(t *testing.T) {
			gate := newBlockingGate(t)
			kernel := &blockingCloneKernel{testKernel: &testKernel{Client: core.NewClient()}, gate: gate, err: errors.New("clone blocked")}
			h, session := open(t, kernel, nil)
			h.app.openClone(surfaceButton)
			h.app.clone.source.SetText("https://example.invalid/lithe/demo.git")
			h.app.clone.parent.SetText(filepath.Join(t.TempDir(), "Projects"))
			h.app.clone.name.SetText("demo")
			h.app.invalidator.Invalidate()
			h.settle()
			if err := session.Screenshot(filepath.Join(out, "clone-idle-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			h.sendNamed(i18n.Shared(h.app.language(), "desktop.clone.submit"))
			gate.AwaitStarted(t, "GitClone")
			pumpBusyFrame(t, h)
			if err := session.Screenshot(filepath.Join(out, "clone-busy-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
			gate.Release()
			h.settle()
		})

		t.Run("commit-"+look.theme, func(t *testing.T) {
			dir := newTestRepository(t)
			gate := newBlockingGate(t)
			kernel := &blockingCommitKernel{gitKernel: &gitKernel{Client: core.NewClient()}, gate: gate, err: errors.New("commit blocked")}
			h, session := open(t, kernel, nil)
			p := h.openCommit(dir)
			h.stageAll(p)
			p.commit.editor.Insert("feat: verify disabled commit inputs while busy")
			h.app.invalidator.Invalidate()
			h.settle()
			if err := session.Screenshot(filepath.Join(out, "commit-idle-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			h.sendNamed(h.app.text.Commit.Commit)
			gate.AwaitStarted(t, "WorkspaceCommitPrepare")
			pumpBusyFrame(t, h)
			if err := session.Screenshot(filepath.Join(out, "commit-busy-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
			gate.Release()
			h.settle()
		})

		t.Run("inline-edit-"+look.theme, func(t *testing.T) {
			gate := newBlockingGate(t)
			client := core.NewClient()
			h, session := open(t, &testKernel{Client: client}, &blockingAIKernel{Client: ai.NewClient(client), gate: gate})
			h.open(t.TempDir())
			p, d := openSyncDocumentText(t, h, h.app.project.root, "main.go", "package main\nfunc demo() {}\n")
			d.view.GoToNavigation(0, 1, false)
			h.app.requestInlineEdit(p, d.view)
			h.app.inline.instruction.SetText("Extract helper function")
			h.app.invalidator.Invalidate()
			h.settle()
			if err := session.Screenshot(filepath.Join(out, "inline-edit-idle-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			h.sendNamed(h.app.text.AI.InlineEdit.Run)
			gate.AwaitStarted(t, "AI ConfigurationSources")
			pumpBusyFrame(t, h)
			if err := session.Screenshot(filepath.Join(out, "inline-edit-busy-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
			gate.Release()
			h.settle()
		})
	}
}
