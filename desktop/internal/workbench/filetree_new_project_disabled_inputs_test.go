package workbench

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

type blockingTreeCreateKernel struct {
	*testKernel
	gate  atomic.Pointer[blockingGate]
	calls atomic.Int32
	mu    sync.Mutex
	err   error
}

func (k *blockingTreeCreateKernel) setErr(err error) {
	k.mu.Lock()
	k.err = err
	k.mu.Unlock()
}

func (k *blockingTreeCreateKernel) currentErr() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.err
}

func (k *blockingTreeCreateKernel) CreateWorkspaceEntry(ctx context.Context, request core.WorkspaceEntryCreation) (core.WorkspaceEntry, error) {
	k.calls.Add(1)
	if gate := k.gate.Load(); gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return core.WorkspaceEntry{}, err
		}
	}
	if err := k.currentErr(); err != nil {
		return core.WorkspaceEntry{}, err
	}
	return k.testKernel.CreateWorkspaceEntry(ctx, request)
}

// TestProjectTreePromptDisabledFieldRejectsInputWhileBusy verifies that the New File and New
// Directory prompt modal disables its name TextField and dialog actions while CreateWorkspaceEntry
// is in flight (#1821 Item 1), refuses dismissal and re-submission while busy, and restores input
// after Core returns an error so the user can finish creating the entry.
func TestProjectTreePromptDisabledFieldRejectsInputWhileBusy(t *testing.T) {
	for _, tc := range []struct {
		name        string
		menuKey     string
		initialName string
		retryName   string
		isDir       bool
	}{
		{
			name:        "new_file",
			menuKey:     "desktop.files.newFile",
			initialName: "draft.txt",
			retryName:   "draft.txt-ok",
		},
		{
			name:        "new_directory",
			menuKey:     "desktop.files.newDirectory",
			initialName: "nested",
			retryName:   "nested-ok",
			isDir:       true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeTreeFiles(t, root, "a/keep.txt")
			kernel := &blockingTreeCreateKernel{testKernel: &testKernel{Client: core.NewClient()}}
			h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
			p := h.openTree(t, root)

			h.rightClickNamed("a")
			h.clickNamed(h.shared("native.new"))
			h.clickNamed(h.shared(tc.menuKey))
			if !p.tree.prompt.open || p.tree.prompt.busy {
				t.Fatalf("prompt state after opening = open:%v busy:%v, want open && !busy", p.tree.prompt.open, p.tree.prompt.busy)
			}

			nameLabel := h.shared("desktop.files.name")
			confirmLabel := h.shared("desktop.files.create")
			cancelLabel := h.shared("desktop.files.cancel")

			nameHit := h.pageHit(nameLabel)
			if nameHit.Role != gfx.RoleTextField || nameHit.Disabled {
				t.Fatalf("%q idle hit = role %v disabled %v, want RoleTextField disabled=false", nameLabel, nameHit.Role, nameHit.Disabled)
			}
			h.sendClick(center(nameHit.Bounds))
			if err := h.driver.Type(tc.initialName); err != nil {
				t.Fatalf("typing initial prompt name: %v", err)
			}
			h.settle()
			if p.tree.prompt.name != tc.initialName {
				t.Fatalf("prompt name while idle = %q, want %q", p.tree.prompt.name, tc.initialName)
			}
			focusID := h.driver.Snapshot().Focused
			if focusID != h.pageHit(nameLabel).ID {
				t.Fatalf("focused ID = %v, want %q field %v", focusID, nameLabel, h.pageHit(nameLabel).ID)
			}

			gate := newBlockingGate(t)
			kernel.setErr(&core.Error{Command: "workspace.createEntry", Code: core.CodeEntryExists})
			kernel.gate.Store(gate)
			if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatalf("submitting prompt from focused name field: %v", err)
			}
			gate.AwaitStarted(t, "CreateWorkspaceEntry")
			pumpBusyFrame(t, h)
			if !p.tree.prompt.open || !p.tree.prompt.busy {
				t.Fatalf("prompt state while busy = open:%v busy:%v, want open && busy", p.tree.prompt.open, p.tree.prompt.busy)
			}

			assertFocusedInputDisabledAndRejectsEdits(t, h, nameLabel, focusID, func() string { return p.tree.prompt.name }, tc.initialName)

			for _, buttonLabel := range []string{confirmLabel, cancelLabel} {
				buttonHit := h.pageHit(buttonLabel)
				if !buttonHit.Disabled {
					t.Fatalf("%q button hit disabled = false while busy, want true", buttonLabel)
				}
				h.sendClick(center(buttonHit.Bounds))
			}
			for _, key := range []gfx.Key{gfx.KeyEnter, gfx.KeyEscape} {
				if err := h.driver.Key(key, 0); err != nil {
					t.Fatalf("sending %v while busy: %v", key, err)
				}
			}
			pumpBusyFrame(t, h)
			if !p.tree.prompt.open || !p.tree.prompt.busy {
				t.Fatalf("prompt state after blocked buttons/keys = open:%v busy:%v, want open && busy", p.tree.prompt.open, p.tree.prompt.busy)
			}
			if got := kernel.calls.Load(); got != 1 {
				t.Fatalf("CreateWorkspaceEntry calls while busy = %d, want 1", got)
			}

			kernel.gate.Store(nil)
			gate.Release()
			wantExists := h.shared("desktop.files.nameExists")
			h.await("entry_exists error after release", func() bool {
				return !p.tree.prompt.busy && p.tree.prompt.err == wantExists && p.tree.pendingWrites == 0
			})
			if !p.tree.prompt.open {
				t.Fatal("prompt closed on entry_exists refusal")
			}

			reEnabledHit := h.pageHit(nameLabel)
			if reEnabledHit.Disabled {
				t.Fatal("prompt name field stayed disabled after create refusal")
			}
			kernel.setErr(nil)
			h.sendClick(center(reEnabledHit.Bounds))
			if err := h.driver.Type("-ok"); err != nil {
				t.Fatalf("typing retry suffix after recovery: %v", err)
			}
			h.settle()
			if p.tree.prompt.name != tc.retryName {
				t.Fatalf("prompt name after retry typing = %q, want %q", p.tree.prompt.name, tc.retryName)
			}

			h.clickNamed(confirmLabel)
			rel := "a/" + tc.retryName
			h.await("created tree entry", func() bool {
				return !p.tree.prompt.open && !p.tree.prompt.busy && p.tree.pendingWrites == 0 && p.tree.find(rel) != nil
			})
			info, err := os.Stat(filepath.Join(root, "a", tc.retryName))
			if err != nil {
				t.Fatalf("stat created entry %q: %v", rel, err)
			}
			if info.IsDir() != tc.isDir {
				t.Fatalf("entry %q IsDir = %v, want %v", rel, info.IsDir(), tc.isDir)
			}
		})
	}
}

// TestNewProjectLockedDisabledFieldsRejectInput verifies that once a project directory has been
// created on disk and a post-creation Git error keeps the New Project modal open in locked state
// (n.created != ""), Name and Location TextFields (plus Choose and Git controls) are disabled and
// reject focus and text edits for both Empty Project and plugin project generators (#1821 Item 1).
func TestNewProjectLockedDisabledFieldsRejectInput(t *testing.T) {
	assertLockedControls := func(t *testing.T, h *harness, nameLabel, locationLabel, chooseLabel, gitLabel, openCreatedLabel, wantName, wantParent string) {
		t.Helper()
		n := &h.app.newProject
		assertClickedDisabledInputRejectsEdits(t, h, nameLabel, func() string { return n.name }, wantName)
		assertClickedDisabledInputRejectsEdits(t, h, locationLabel, func() string { return n.parent }, wantParent)

		chooseHit := h.pageHit(chooseLabel)
		if !chooseHit.Disabled {
			t.Fatalf("%q button hit disabled = false while locked, want true", chooseLabel)
		}
		gitHit := h.pageHit(gitLabel)
		if !gitHit.Disabled {
			t.Fatalf("%q checkbox hit disabled = false while locked, want true", gitLabel)
		}
		h.sendClick(center(gitHit.Bounds))
		if !n.git {
			t.Fatal("clicking disabled Git checkbox toggled n.git")
		}
		if openHit := h.pageHit(openCreatedLabel); openHit.Disabled {
			t.Fatalf("%q button hit disabled = true while locked, want false", openCreatedLabel)
		}
	}

	t.Run("empty_project", func(t *testing.T) {
		parent := t.TempDir()
		h := newHarnessWithLanguages(t, &failingNewProjectGitKernel{&testKernel{Client: core.NewClient()}}, []string{"en-US"})
		h.openNewProjectSheet()
		n := &h.app.newProject

		lang := h.app.language()
		nameLabel := i18n.Shared(lang, "desktop.newProject.name")
		locationLabel := i18n.Shared(lang, "desktop.newProject.location")
		chooseLabel := i18n.Shared(lang, "desktop.newProject.choose")
		gitLabel := i18n.Shared(lang, "desktop.newProject.git")
		createLabel := i18n.Shared(lang, "desktop.newProject.create")
		openCreatedLabel := i18n.Shared(lang, "desktop.newProject.openCreated")

		if hit := h.pageHit(nameLabel); hit.Role != gfx.RoleTextField || hit.Disabled {
			t.Fatalf("%q idle hit = role %v disabled %v, want RoleTextField disabled=false", nameLabel, hit.Role, hit.Disabled)
		}
		if hit := h.pageHit(locationLabel); hit.Role != gfx.RoleTextField || hit.Disabled {
			t.Fatalf("%q idle hit = role %v disabled %v, want RoleTextField disabled=false", locationLabel, hit.Role, hit.Disabled)
		}

		n.parent = parent
		n.name = ""
		n.git = true
		h.app.invalidator.Invalidate()
		h.settle()

		h.sendClick(center(h.pageHit(nameLabel).Bounds))
		if err := h.driver.Type("demo-empty"); err != nil {
			t.Fatalf("typing empty project name while idle: %v", err)
		}
		h.app.invalidator.Invalidate()
		h.settle()
		h.await("checkFx settled and Create enabled", func() bool {
			return n.checked && n.check.key == n.parent+"\x00"+n.name && n.check.problem == "" && !h.pageHit(createLabel).Disabled
		})
		if n.name != "demo-empty" {
			t.Fatalf("new project name while idle = %q, want demo-empty", n.name)
		}
		if got := h.driver.Snapshot().Focused; got != h.pageHit(nameLabel).ID {
			t.Fatalf("focused ID = %v, want %q field %v", got, nameLabel, h.pageHit(nameLabel).ID)
		}

		if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatalf("submitting empty project via Enter: %v", err)
		}
		h.await("locked empty project after git failure", func() bool {
			return !n.busy && n.created != ""
		})

		wantCreated := filepath.Join(parent, "demo-empty")
		if n.created != wantCreated || n.err != h.shared("desktop.newProject.gitFailed") || h.app.project != nil {
			t.Fatalf("locked state = created:%q err:%q project:%v, want created:%q err:%q nil project", n.created, n.err, h.app.project, wantCreated, h.shared("desktop.newProject.gitFailed"))
		}

		assertLockedControls(t, h, nameLabel, locationLabel, chooseLabel, gitLabel, openCreatedLabel, "demo-empty", parent)

		h.clickNamed(openCreatedLabel)
		h.settle()
		if h.app.project == nil || h.app.project.root != wantCreated || n.open {
			t.Fatalf("after Open Created Project: project=%v open=%v, want root=%q open=false", h.app.project, n.open, wantCreated)
		}
	})

	t.Run("generator_project", func(t *testing.T) {
		parent := t.TempDir()
		h := newGeneratorHarness(t, &failingNewProjectGitKernel{&testKernel{Client: core.NewClient()}}, fixtureGeneratorPlugin(t))
		h.openNewProjectSheet()
		h.chooseGenerator("App", "dev.lithe.fixture.project-generator/app")
		n := &h.app.newProject

		lang := h.app.language()
		nameLabel := i18n.Shared(lang, "desktop.newProject.name")
		locationLabel := i18n.Shared(lang, "desktop.newProject.location")
		chooseLabel := i18n.Shared(lang, "desktop.newProject.choose")
		gitLabel := i18n.Shared(lang, "desktop.newProject.git")
		createLabel := i18n.Shared(lang, "desktop.newProject.create")
		openCreatedLabel := i18n.Shared(lang, "desktop.newProject.openCreated")

		n.parent = parent
		n.name = ""
		n.git = true
		h.app.invalidator.Invalidate()
		h.settle()

		h.sendClick(center(h.pageHit(nameLabel).Bounds))
		if err := h.driver.Type("demo-gen"); err != nil {
			t.Fatalf("typing generator project name while idle: %v", err)
		}
		h.awaitValidForm()
		if n.name != "demo-gen" {
			t.Fatalf("generator project name while idle = %q, want demo-gen", n.name)
		}

		h.clickNamed(createLabel)
		h.await("locked generator project after git failure", func() bool {
			return !n.busy && n.created != ""
		})

		wantCreated := filepath.Join(parent, "demo-gen")
		if n.created != wantCreated || n.err == "" || h.app.project != nil {
			t.Fatalf("generator locked state = created:%q err:%q project:%v, want created:%q non-empty err nil project", n.created, n.err, h.app.project, wantCreated)
		}

		assertLockedControls(t, h, nameLabel, locationLabel, chooseLabel, gitLabel, openCreatedLabel, "demo-gen", parent)

		h.clickNamed(openCreatedLabel)
		h.settle()
		if h.app.project == nil || h.app.project.root != wantCreated || n.open {
			t.Fatalf("after Open Created Project: project=%v open=%v, want root=%q open=false", h.app.project, n.open, wantCreated)
		}
	})
}
