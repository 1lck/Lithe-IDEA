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
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

// TestVisualBusyDisabledInputs captures paired idle (focused) and busy frames for dialogs and
// panels whose text inputs use Disabled(...) while work is in flight (#1821 Item 1): Clone dialog,
// Commit panel, AI Inline Edit dialog, and LSP Rename dialog across dark/zh-Hans and light/en.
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
			kernel := &blockingCloneKernel{testKernel: &testKernel{Client: core.NewClient()}, err: errors.New("clone blocked")}
			h, session := open(t, kernel, nil)
			gate := newBlockingGate(t)
			kernel.gate.Store(gate)

			lang := h.app.language()
			sourceLabel := i18n.Shared(lang, "desktop.clone.source")
			nameLabel := i18n.Shared(lang, "desktop.clone.name")

			h.app.openClone(surfaceButton)
			h.app.clone.parent.SetText(filepath.Join(t.TempDir(), "Projects"))
			h.app.invalidator.Invalidate()
			h.settle()

			h.sendClick(center(h.pageHit(sourceLabel).Bounds))
			if err := h.driver.Type("https://example.invalid/lithe/demo.git"); err != nil {
				t.Fatal(err)
			}
			nameHit := h.pageHit(nameLabel)
			h.sendClick(center(nameHit.Bounds))
			if err := h.driver.Type("demo"); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if got := h.driver.Snapshot().Focused; got != h.pageHit(nameLabel).ID {
				t.Fatalf("clone idle focused ID = %v, want %v", got, h.pageHit(nameLabel).ID)
			}
			if err := session.Screenshot(filepath.Join(out, "clone-idle-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatal(err)
			}
			gate.AwaitStarted(t, "GitClone")
			pumpBusyFrame(t, h)
			if !h.app.clone.busy {
				t.Fatal("clone dialog did not enter busy state")
			}
			if err := session.Screenshot(filepath.Join(out, "clone-busy-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})

		t.Run("commit-"+look.theme, func(t *testing.T) {
			dir := newTestRepository(t)
			kernel := &blockingCommitKernel{gitKernel: &gitKernel{Client: core.NewClient()}, err: errors.New("commit blocked")}
			h, session := open(t, kernel, nil)
			p := h.openCommit(dir)
			h.stageAll(p)
			gate := newBlockingGate(t)
			kernel.gate.Store(gate)

			msgLabel := h.app.text.Commit.MessageLabel
			h.sendClick(center(h.pageHit(msgLabel).Bounds))
			if err := h.driver.Type("feat: verify disabled commit inputs while busy"); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if got := h.driver.Snapshot().Focused; got != h.pageHit(msgLabel).ID {
				t.Fatalf("commit idle focused ID = %v, want %v", got, h.pageHit(msgLabel).ID)
			}
			if err := session.Screenshot(filepath.Join(out, "commit-idle-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			if err := h.driver.Key(gfx.KeyEnter, primaryModifier()); err != nil {
				t.Fatal(err)
			}
			gate.AwaitStarted(t, "WorkspaceCommitPrepare")
			pumpBusyFrame(t, h)
			if !p.commit.busy {
				t.Fatal("commit panel did not enter busy state")
			}
			if err := session.Screenshot(filepath.Join(out, "commit-busy-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})

		t.Run("inline-edit-"+look.theme, func(t *testing.T) {
			client := core.NewClient()
			aiKernel := &blockingAIKernel{Client: ai.NewClient(client)}
			h, session := open(t, &testKernel{Client: client}, aiKernel)
			h.open(t.TempDir())
			gate := newBlockingGate(t)
			aiKernel.gate.Store(gate)

			p, d := openSyncDocumentText(t, h, h.app.project.root, "main.go", "package main\nfunc demo() {}\n")
			d.view.GoToNavigation(0, 1, false)
			h.app.requestInlineEdit(p, d.view)
			h.app.invalidator.Invalidate()
			h.settle()

			instrLabel := h.app.text.AI.InlineEdit.Instruction
			h.sendClick(center(h.pageHit(instrLabel).Bounds))
			if err := h.driver.Type("Extract helper function"); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if got := h.driver.Snapshot().Focused; got != h.pageHit(instrLabel).ID {
				t.Fatalf("inline edit idle focused ID = %v, want %v", got, h.pageHit(instrLabel).ID)
			}
			if err := session.Screenshot(filepath.Join(out, "inline-edit-idle-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatal(err)
			}
			gate.AwaitStarted(t, "AI ConfigurationSources")
			pumpBusyFrame(t, h)
			if !h.app.inline.running {
				t.Fatal("inline edit did not enter running state")
			}
			if err := session.Screenshot(filepath.Join(out, "inline-edit-busy-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})

		t.Run("rename-"+look.theme, func(t *testing.T) {
			semKernel := &semanticTestKernel{testKernel: &testKernel{Client: core.NewClient()}}
			h, session := open(t, semKernel, nil)
			f := openSemanticFixture(t, h, semKernel)
			f.d.view.GoToNavigation(0, 1, false)
			if err := h.driver.Key(gfx.KeyF2, 0); err != nil {
				t.Fatal(err)
			}

			lang := h.app.language()
			renameLabel := i18n.Shared(lang, "desktop.semantics.renameName")
			cancelLabel := i18n.Shared(lang, "desktop.semantics.renameCancel")
			h.sendClick(center(h.pageHit(renameLabel).Bounds))
			if err := h.driver.Type("Two"); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if got := h.driver.Snapshot().Focused; got != h.pageHit(renameLabel).ID {
				t.Fatalf("rename idle focused ID = %v, want %v", got, h.pageHit(renameLabel).ID)
			}
			if err := session.Screenshot(filepath.Join(out, "rename-idle-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatal(err)
			}
			f.waitForRequests(t, 1)
			pumpBusyFrame(t, h)
			if !h.app.semantics.rename.busy {
				t.Fatal("rename dialog did not enter busy state")
			}
			if err := session.Screenshot(filepath.Join(out, "rename-busy-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
			h.sendNamed(cancelLabel)
			h.settle()
		})
	}
}
