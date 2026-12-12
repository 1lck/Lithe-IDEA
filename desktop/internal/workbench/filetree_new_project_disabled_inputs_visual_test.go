//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

// TestVisualTreePromptAndNewProjectDisabledInputs captures paired idle (focused) and disabled/busy
// frames across dark/zh-Hans and light/en at 1200x760 for Project Tree New File prompt
// (filetree_menu.go:383) and New Project locked post-creation fields (new_project_view.go:272,281)
// (#1821 Item 1).
func TestVisualTreePromptAndNewProjectDisabledInputs(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en"}} {
		open := func(t *testing.T, kernel Kernel) (*harness, *headless.Session) {
			t.Helper()
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, settings{Theme: themeChoice(look.theme), Language: look.language, DisableAutoSave: true}); err != nil {
				t.Fatal(err)
			}
			var session *headless.Session
			h := newHarnessWithDriver(t, Options{Kernel: kernel, Store: prefs, Languages: []string{look.language}}, func(config app.Config) (*app.Driver, func(), error) {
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

		t.Run("tree-prompt-"+look.theme, func(t *testing.T) {
			root := t.TempDir()
			writeTreeFiles(t, root, "a/keep.txt")
			kernel := &blockingTreeCreateKernel{testKernel: &testKernel{Client: core.NewClient()}}
			h, session := open(t, kernel)
			p := h.openTree(t, root)

			h.rightClickNamed("a")
			h.clickNamed(h.shared("native.new"))
			h.clickNamed(h.shared("desktop.files.newFile"))

			lang := h.app.language()
			nameLabel := i18n.Shared(lang, "desktop.files.name")
			h.sendClick(center(h.pageHit(nameLabel).Bounds))
			if err := h.driver.Type("service.go"); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if got := h.driver.Snapshot().Focused; got != h.pageHit(nameLabel).ID {
				t.Fatalf("tree prompt idle focused ID = %v, want %v", got, h.pageHit(nameLabel).ID)
			}
			if err := session.Screenshot(filepath.Join(out, "tree-prompt-idle-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			gate := newBlockingGate(t)
			kernel.setErr(&core.Error{Command: "workspace.createEntry", Code: core.CodeEntryExists})
			kernel.gate.Store(gate)
			if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatal(err)
			}
			gate.AwaitStarted(t, "CreateWorkspaceEntry")
			pumpBusyFrame(t, h)
			if !p.tree.prompt.busy || !h.pageHit(nameLabel).Disabled {
				t.Fatalf("tree prompt busy state = (busy:%v disabled:%v), want both true", p.tree.prompt.busy, h.pageHit(nameLabel).Disabled)
			}
			if err := session.Screenshot(filepath.Join(out, "tree-prompt-busy-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
			kernel.gate.Store(nil)
			gate.Release()
			h.await("tree prompt error settled", func() bool {
				return !p.tree.prompt.busy && p.tree.pendingWrites == 0
			})
		})

		t.Run("new-project-locked-"+look.theme, func(t *testing.T) {
			parent := t.TempDir()
			h, session := open(t, &failingNewProjectGitKernel{&testKernel{Client: core.NewClient()}})
			h.openNewProjectSheet()
			n := &h.app.newProject

			lang := h.app.language()
			nameLabel := i18n.Shared(lang, "desktop.newProject.name")
			locationLabel := i18n.Shared(lang, "desktop.newProject.location")
			createLabel := i18n.Shared(lang, "desktop.newProject.create")

			n.parent = parent
			n.name = ""
			n.git = true
			h.app.invalidator.Invalidate()
			h.settle()

			h.sendClick(center(h.pageHit(nameLabel).Bounds))
			if err := h.driver.Type("demo-app"); err != nil {
				t.Fatal(err)
			}
			h.app.invalidator.Invalidate()
			h.settle()
			h.await("checkFx settled and Create enabled", func() bool {
				return n.checked && n.check.key == n.parent+"\x00"+n.name && n.check.problem == "" && !h.pageHit(createLabel).Disabled
			})
			if got := h.driver.Snapshot().Focused; got != h.pageHit(nameLabel).ID {
				t.Fatalf("new project idle focused ID = %v, want %v", got, h.pageHit(nameLabel).ID)
			}
			if err := session.Screenshot(filepath.Join(out, "new-project-idle-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			h.clickNamed(createLabel)
			h.await("new project locked after git failure", func() bool {
				return !n.busy && n.created != ""
			})
			if !h.pageHit(nameLabel).Disabled || !h.pageHit(locationLabel).Disabled {
				t.Fatalf("new project locked disabled = (name:%v location:%v), want both true", h.pageHit(nameLabel).Disabled, h.pageHit(locationLabel).Disabled)
			}
			if err := session.Screenshot(filepath.Join(out, "new-project-locked-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
