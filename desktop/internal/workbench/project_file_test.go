package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestProjectFileDropOffersProjectOrIsolatedFile(t *testing.T) {
	for _, choice := range []string{"project", "file", "cancel"} {
		t.Run(choice, func(t *testing.T) {
			h, dir, _ := newTabsHarness(t)
			a := h.app
			const marker = "build.demo"
			a.projectFileNames = map[string]bool{marker: true}
			path := filepath.Join(dir, marker)
			if err := os.WriteFile(path, []byte("project"), 0600); err != nil {
				t.Fatal(err)
			}
			if e := a.fileDrop(gfx.FileDropEvent{Phase: gfx.FileDropDrop, Paths: []string{path}}); !e.Handled {
				t.Fatal("file drop was ignored")
			}
			h.settleChain()
			if len(a.prompts.queue) != 1 || a.project != nil {
				t.Fatal("a declared project file must offer the choice before opening any project")
			}
			switch choice {
			case "project":
				h.key(gfx.KeyEnter)
				h.await("project from build file", func() bool { return a.project != nil && a.project.root == dir })
			case "file":
				h.clickNamed(h.shared("desktop.projectFile.onlyFile"))
				h.await("standalone document", func() bool {
					return a.sessions.active != a && a.sessions.active.project != nil && a.sessions.active.project.docs.byPath(path) != nil
				})
				s := a.sessions.active
				if !s.documentOnly || s.plugins != nil || !s.project.standalone || a.project != nil {
					t.Fatal("file-only choice opened a project")
				}
			case "cancel":
				h.key(gfx.KeyEscape)
				if len(a.prompts.queue) != 0 || a.project != nil || a.sessions.active != a {
					t.Fatal("dismissed import changed sessions")
				}
			}
		})
	}
}

func TestProjectFileOptionsRequireEnabledProvider(t *testing.T) {
	h, dir, _ := newTabsHarness(t)
	a := h.app
	menu := h.shared("desktop.projectFile.menu")
	if h.shows(menu) {
		t.Fatal("empty workbench showed a build-file picker")
	}
	a.post(func(a *App) { a.projectFileNames = map[string]bool{"build.demo": true} })
	h.settleChain()
	h.clickNamed(menu)
	if !h.hasPopupItem(h.shared("desktop.projectFile.choose")) || !h.hasPopupItem(a.text.Commands.OpenProject) {
		t.Fatal("picker did not offer both files and folders")
	}
	h.key(gfx.KeyEscape)
	path := filepath.Join(dir, "build.demo")
	a.offerProjectFile(path, surfaceMenu)
	a.projectFileNames = nil
	choice := 2
	a.answerPrompt(&choice)
	h.settleChain()
	if a.project != nil || len(a.prompts.queue) != 0 || h.shows(menu) {
		t.Fatal("unloaded provider retained the project-file action")
	}
}

func TestProjectFileDropStillPrefersExplicitFolder(t *testing.T) {
	h, dir, selected := newTabsHarness(t)
	path := filepath.Join(dir, "build.demo")
	if err := os.WriteFile(path, []byte("project"), 0600); err != nil {
		t.Fatal(err)
	}
	h.app.projectFileNames = map[string]bool{"build.demo": true}
	h.app.fileDrop(gfx.FileDropEvent{Phase: gfx.FileDropDrop, Paths: []string{path, selected}})
	h.await("explicit project", func() bool { return h.app.project != nil && h.app.project.root == selected })
	if len(h.app.prompts.queue) != 0 {
		t.Fatal("mixed drop also opened a second project")
	}
}
