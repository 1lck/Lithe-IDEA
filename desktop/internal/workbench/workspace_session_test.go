package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackagetest"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/ui"
)

func createProjectFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func newSessionHarness(t *testing.T, dir string, configure func(*Options)) *harness {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, settingsFile)); os.IsNotExist(err) {
		if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"dark","projectOpenDestination":"thisWindow"}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	opts := Options{
		Kernel:    &testKernel{Client: core.NewClient()},
		Store:     store.At(dir),
		Languages: []string{"zh-Hans"},
	}
	if configure != nil {
		configure(&opts)
	}
	h := newHarnessWithOptions(t, opts)
	h.app.settings.ProjectOpenDestination = settingswindow.ProjectOpenThisWindow
	t.Cleanup(func() { h.disposeTabs() })
	return h
}

func openProjectFileAndWait(t *testing.T, h *harness, tab *App, rel string) *document {
	t.Helper()
	full := filepath.Join(tab.project.root, filepath.FromSlash(rel))
	tab.openFile(tab.project, full)
	h.await("file "+rel+" to open", func() bool {
		return tab.project != nil && tab.project.docs.byPath(full) != nil
	})
	h.settleTabs()
	return tab.project.docs.byPath(full)
}

func closeWindowViaRequest(t *testing.T, h *harness) {
	t.Helper()
	allowed := false
	h.config.OnCloseRequest(func() { allowed = true })
	h.await("window close request to finish", func() bool { return allowed })
}

func waitWorkspaceSessionIdle(t *testing.T, h *harness) {
	t.Helper()
	if idle := h.app.sessions.workspaceSession.idleChan(); idle != nil {
		ctx, cancel := context.WithTimeout(h.t.Context(), 5*time.Second)
		defer cancel()
		select {
		case <-idle:
		case <-ctx.Done():
			t.Fatalf("workspace session write did not finish: %v", ctx.Err())
		}
	}
}

func TestWorkspaceSessionRestoresSingleProjectAndOpenFiles(t *testing.T) {
	prefsDir := t.TempDir()
	alpha := filepath.Join(t.TempDir(), "alpha")
	createProjectFiles(t, alpha, map[string]string{
		"a.txt": "alpha line 1\nalpha line 2\n",
		"b.txt": "beta line 1\nbeta line 2\nbeta line 3\n",
	})

	h := newSessionHarness(t, prefsDir, nil)
	h.open(alpha)
	openProjectFileAndWait(t, h, h.app, "a.txt")
	docB := openProjectFileAndWait(t, h, h.app, "b.txt")
	docB.view.GoToNavigation(1, 5, false)

	closeWindowViaRequest(t, h)

	reopened := newSessionHarness(t, prefsDir, nil)
	reopened.app.openStartupDocuments()
	reopened.await("single project and its files to restore", func() bool {
		p := reopened.app.project
		if p == nil || !sameProjectRoot(p.root, alpha) {
			return false
		}
		return p.docs.restore == nil &&
			p.docs.byPath(filepath.Join(alpha, "a.txt")) != nil &&
			p.docs.byPath(filepath.Join(alpha, "b.txt")) != nil
	})
	reopened.settleTabs()

	p := reopened.app.project
	selected := p.selectedDocument(p.docs.group)
	if selected == nil || selected.name != "b.txt" {
		t.Fatalf("selected document = %v, want b.txt", selected)
	}
	line, col := selected.view.CaretUTF16()
	if line != 1 || col != 5 {
		t.Fatalf("restored caret = (%d, %d), want (1, 5)", line, col)
	}
}

func TestWorkspaceSessionRestoresMultipleProjectTabsAndEachEditorsFiles(t *testing.T) {
	prefsDir := t.TempDir()
	root := t.TempDir()
	alpha := filepath.Join(root, "alpha")
	beta := filepath.Join(root, "beta")
	gamma := filepath.Join(root, "gamma")
	createProjectFiles(t, alpha, map[string]string{"a1.txt": "a1\n"})
	createProjectFiles(t, beta, map[string]string{"b1.txt": "b1\n", "b2.txt": "b2\n"})
	createProjectFiles(t, gamma, map[string]string{"c1.txt": "c1\n"})

	h := newSessionHarness(t, prefsDir, nil)
	h.open(alpha)
	openProjectFileAndWait(t, h, h.app, "a1.txt")

	h.app.openProject(beta)
	h.settleTabs()
	tabBeta := h.app.sessions.active
	openProjectFileAndWait(t, h, tabBeta, "b1.txt")
	openProjectFileAndWait(t, h, tabBeta, "b2.txt")

	tabBeta.openProject(gamma)
	h.settleTabs()
	tabGamma := h.app.sessions.active
	openProjectFileAndWait(t, h, tabGamma, "c1.txt")

	// Switch active tab back to beta before closing the window.
	h.app.sessions.activate(tabBeta)
	h.settleTabs()

	closeWindowViaRequest(t, h)

	reopened := newSessionHarness(t, prefsDir, nil)
	reopened.app.openStartupDocuments()
	reopened.await("all 3 project tabs and their open files to restore", func() bool {
		s := reopened.app.sessions
		if len(s.list) != 3 {
			return false
		}
		for _, tab := range s.list {
			if tab.project == nil || tab.project.docs.restore != nil {
				return false
			}
		}
		return s.list[0].project.docs.byPath(filepath.Join(alpha, "a1.txt")) != nil &&
			s.list[1].project.docs.byPath(filepath.Join(beta, "b1.txt")) != nil &&
			s.list[1].project.docs.byPath(filepath.Join(beta, "b2.txt")) != nil &&
			s.list[2].project.docs.byPath(filepath.Join(gamma, "c1.txt")) != nil
	})
	reopened.settleTabs()

	s := reopened.app.sessions
	gotRoots := []string{s.list[0].project.root, s.list[1].project.root, s.list[2].project.root}
	wantRoots := []string{alpha, beta, gamma}
	if !slices.Equal(gotRoots, wantRoots) {
		t.Fatalf("restored tab order = %v, want %v", gotRoots, wantRoots)
	}
	if s.active != s.list[1] {
		t.Fatalf("active tab = %q, want beta (%q)", s.active.project.root, beta)
	}
}

func TestWorkspaceSessionExplicitCloseProjectUpdatesAndClearsSession(t *testing.T) {
	prefsDir := t.TempDir()
	root := t.TempDir()
	alpha := filepath.Join(root, "alpha")
	beta := filepath.Join(root, "beta")
	createProjectFiles(t, alpha, map[string]string{"a.txt": "a\n"})
	createProjectFiles(t, beta, map[string]string{"b.txt": "b\n"})

	h := newSessionHarness(t, prefsDir, nil)
	h.open(alpha)
	h.app.openProject(beta)
	h.settleTabs()
	tabBeta := h.app.sessions.active
	tabBeta.closeProject()
	h.await("beta tab to close", func() bool { return len(h.app.sessions.list) == 1 })
	h.settleTabs()
	closeWindowViaRequest(t, h)

	reopened := newSessionHarness(t, prefsDir, nil)
	reopened.app.openStartupDocuments()
	reopened.await("only alpha to restore", func() bool {
		return reopened.app.project != nil && sameProjectRoot(reopened.app.project.root, alpha)
	})
	reopened.settleTabs()
	if len(reopened.app.sessions.list) != 1 {
		t.Fatalf("tabs = %d, want 1", len(reopened.app.sessions.list))
	}

	// Explicitly close the last project so the window returns to the Welcome screen.
	reopened.app.closeProject()
	reopened.await("alpha to close", func() bool { return reopened.app.project == nil })
	reopened.settleTabs()
	closeWindowViaRequest(t, reopened)

	reopenedEmpty := newSessionHarness(t, prefsDir, nil)
	reopenedEmpty.app.openStartupDocuments()
	reopenedEmpty.settleTabs()
	if reopenedEmpty.app.project != nil || len(reopenedEmpty.app.sessions.list) != 1 {
		t.Fatalf("expected Welcome screen after closing all projects, got project=%v tabs=%d", reopenedEmpty.app.project, len(reopenedEmpty.app.sessions.list))
	}
}

func TestWorkspaceSessionCancelledQuitPreservesRemainingTabs(t *testing.T) {
	prefsDir := t.TempDir()
	root := t.TempDir()
	alpha := filepath.Join(root, "alpha")
	beta := filepath.Join(root, "beta")
	createProjectFiles(t, alpha, map[string]string{"a.txt": "a\n"})
	createProjectFiles(t, beta, map[string]string{"b.txt": "b\n"})

	h := newSessionHarness(t, prefsDir, nil)
	h.open(alpha)
	// Keep a running entry on alpha so closing alpha prompts the user and can be cancelled.
	run := &runEntry{id: "run-1", label: "demo-server", running: true}
	h.app.project.build.runs = []*runEntry{run}

	h.app.openProject(beta)
	h.settleTabs()

	allowed := false
	h.config.OnCloseRequest(func() { allowed = true })
	// Beta closes first (active tab), leaving alpha which shows the process exit confirmation.
	h.await("exit confirmation on alpha", func() bool {
		return len(h.app.sessions.list) == 1 && len(h.app.prompts.queue) == 1
	})
	h.settleTabs()
	h.clickShared("desktop.exit.cancel")
	h.settleTabs()

	if allowed {
		t.Fatal("window close was allowed after user cancelled")
	}
	if h.app.sessions.closing {
		t.Fatal("sessions.closing stayed true after close was cancelled")
	}
	waitWorkspaceSessionIdle(t, h)

	var saved core.WorkspaceSession
	found, err := store.At(prefsDir).Load(workspaceSessionFile, &saved)
	if err != nil || !found {
		t.Fatalf("load workspace session: found=%v err=%v", found, err)
	}
	if !slices.Equal(saved.Projects, []string{alpha}) || saved.Active != alpha {
		t.Fatalf("saved session after cancelled quit = %+v, want [%s]", saved, alpha)
	}
}

func TestWorkspaceSessionSkipsDeletedDirectoriesAndFallsBackActive(t *testing.T) {
	prefsDir := t.TempDir()
	root := t.TempDir()
	alpha := filepath.Join(root, "alpha")
	beta := filepath.Join(root, "beta")
	createProjectFiles(t, alpha, map[string]string{"a.txt": "a\n"})
	createProjectFiles(t, beta, map[string]string{"b.txt": "b\n"})

	h := newSessionHarness(t, prefsDir, nil)
	h.open(alpha)
	h.app.openProject(beta)
	h.settleTabs()
	closeWindowViaRequest(t, h)
	h.settleTabs()

	if err := os.RemoveAll(beta); err != nil {
		t.Fatal(err)
	}

	reopened := newSessionHarness(t, prefsDir, nil)
	reopened.app.openStartupDocuments()
	reopened.await("surviving alpha project to restore", func() bool {
		return reopened.app.project != nil && sameProjectRoot(reopened.app.project.root, alpha)
	})
	reopened.settleTabs()
	if len(reopened.app.sessions.list) != 1 || reopened.app.sessions.active != reopened.app {
		t.Fatalf("expected only alpha active, got tabs=%d", len(reopened.app.sessions.list))
	}
	closeWindowViaRequest(t, reopened)
	reopened.settleTabs()

	if err := os.RemoveAll(alpha); err != nil {
		t.Fatal(err)
	}
	reopenedGone := newSessionHarness(t, prefsDir, nil)
	reopenedGone.app.openStartupDocuments()
	reopenedGone.settleTabs()
	if reopenedGone.app.project != nil || len(reopenedGone.app.sessions.list) != 1 {
		t.Fatalf("expected Welcome screen when all directories are missing, got project=%v", reopenedGone.app.project)
	}
}

func TestWorkspaceSessionRespectsStartupOverridesAndStandaloneMode(t *testing.T) {
	prefsDir := t.TempDir()
	root := t.TempDir()
	alpha := filepath.Join(root, "alpha")
	beta := filepath.Join(root, "beta")
	standaloneFile := filepath.Join(root, "note.txt")
	createProjectFiles(t, alpha, map[string]string{"a.txt": "a\n"})
	createProjectFiles(t, beta, map[string]string{"b.txt": "b\n"})
	if err := os.WriteFile(standaloneFile, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newSessionHarness(t, prefsDir, nil)
	h.open(alpha)
	closeWindowViaRequest(t, h)

	// Launching with OpenFile opens only the standalone file and leaves workspace-session.json intact.
	single := newSessionHarness(t, prefsDir, func(o *Options) { o.OpenFile = standaloneFile })
	single.app.openStartupDocuments()
	single.await("standalone file to open", func() bool {
		return single.app.project != nil && single.app.project.standalone
	})
	single.settleTabs()
	closeWindowViaRequest(t, single)

	var savedAfterStandalone core.WorkspaceSession
	found, err := store.At(prefsDir).Load(workspaceSessionFile, &savedAfterStandalone)
	if err != nil || !found || !slices.Equal(savedAfterStandalone.Projects, []string{alpha}) {
		t.Fatalf("standalone session modified saved workspace session: found=%v err=%v saved=%+v", found, err, savedAfterStandalone)
	}

	// Launching with NewWindow does not restore alpha.
	newWin := newSessionHarness(t, prefsDir, func(o *Options) { o.NewWindow = true })
	newWin.app.openStartupDocuments()
	newWin.settleTabs()
	if newWin.app.project != nil {
		t.Fatalf("newWindow unexpectedly restored project %q", newWin.app.project.root)
	}
	closeWindowViaRequest(t, newWin)

	// Launching with OpenPath opens beta instead of restoring alpha.
	explicit := newSessionHarness(t, prefsDir, func(o *Options) { o.OpenPath = beta })
	explicit.app.openStartupDocuments()
	explicit.await("explicit OpenPath project beta", func() bool {
		return explicit.app.project != nil && sameProjectRoot(explicit.app.project.root, beta)
	})
	explicit.settleTabs()
	if len(explicit.app.sessions.list) != 1 {
		t.Fatalf("OpenPath restored extra tabs: %d", len(explicit.app.sessions.list))
	}
}

type blockingRestoreKernel struct {
	*testKernel
	plan    core.WorkspaceSessionRestorePlan // read after the window tasks have settled
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (k *blockingRestoreKernel) PlanWorkspaceSessionRestore(ctx context.Context, req core.WorkspaceSessionRestoreRequest) (core.WorkspaceSessionRestorePlan, error) {
	k.once.Do(func() { close(k.entered) })
	select {
	case <-k.release:
	case <-ctx.Done():
		return core.WorkspaceSessionRestorePlan{}, ctx.Err()
	}
	plan, err := k.testKernel.PlanWorkspaceSessionRestore(ctx, req)
	if err == nil {
		k.plan = plan
	}
	return plan, err
}

func TestWorkspaceSessionDoesNotClobberProjectOpenedBeforeRestoreFinishes(t *testing.T) {
	prefsDir := t.TempDir()
	root := t.TempDir()
	alpha := filepath.Join(root, "alpha")
	beta := filepath.Join(root, "beta")
	createProjectFiles(t, alpha, map[string]string{"a.txt": "a\n"})
	createProjectFiles(t, beta, map[string]string{"b.txt": "b\n"})

	h := newSessionHarness(t, prefsDir, nil)
	h.open(alpha)
	closeWindowViaRequest(t, h)

	bk := &blockingRestoreKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		entered:    make(chan struct{}),
		release:    make(chan struct{}),
	}
	unblock := sync.OnceFunc(func() { close(bk.release) })
	defer unblock()

	reopened := newSessionHarness(t, prefsDir, func(o *Options) { o.Kernel = bk })
	reopened.app.openStartupDocuments()

	// The update reopen check posts the ordinary session restore back to the window.
	awaitValueWithin(t, reopened, 5*time.Second, bk.entered, "starting PlanWorkspaceSessionRestore")

	// Wait only for beta to open. Settling all tasks here would also wait for the blocked plan.
	reopened.app.openProject(beta)
	reopened.awaitWithin(5*time.Second, "user-opened beta project", func() bool {
		return reopened.app.project != nil && sameProjectRoot(reopened.app.project.root, beta)
	})
	unblock()
	reopened.settleTabs()

	if !bk.plan.Restore || len(bk.plan.Projects) != 1 || !sameProjectRoot(bk.plan.Projects[0], alpha) {
		t.Fatalf("expected a completed restore plan for alpha, got %+v", bk.plan)
	}
	if len(reopened.app.sessions.list) != 1 || reopened.app.project == nil || !sameProjectRoot(reopened.app.project.root, beta) {
		t.Fatalf("restore clobbered user-opened project: tabs=%d root=%v", len(reopened.app.sessions.list), reopened.app.project)
	}
}

func TestWorkspaceSessionRestoresWithWorkspaceTrustEnforced(t *testing.T) {
	prefsDir := t.TempDir()
	alpha := filepath.Join(t.TempDir(), "alpha")
	createProjectFiles(t, alpha, map[string]string{"a.txt": "a\n"})

	if err := store.At(prefsDir).Save(workspaceSessionFile, core.WorkspaceSession{
		Projects: []string{alpha},
		Active:   alpha,
	}); err != nil {
		t.Fatal(err)
	}

	h := newSessionHarness(t, prefsDir, nil)
	h.app.trustEveryWorkspace = false
	h.app.openStartupDocuments()

	h.await("trust prompt when restoring untrusted project", func() bool {
		return len(h.app.prompts.queue) == 1
	})
	h.settleTabs()
	if h.app.project != nil {
		t.Fatal("untrusted project opened before trust prompt was answered")
	}

	h.clickShared("desktop.trust.dontOpen")
	h.settleTabs()
	waitWorkspaceSessionIdle(t, h)

	if h.app.project != nil || h.app.openingRoot != "" {
		t.Fatalf("Don't Open left project=%v openingRoot=%q", h.app.project, h.app.openingRoot)
	}
	var saved core.WorkspaceSession
	if _, err := store.At(prefsDir).Load(workspaceSessionFile, &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.Projects) != 0 {
		t.Fatalf("expected untrusted refused project removed from session, got %+v", saved)
	}
}

func TestEditorSessionSavedOnFocusLostSurvivesWithoutClose(t *testing.T) {
	prefsDir := t.TempDir()
	alpha := filepath.Join(t.TempDir(), "alpha")
	createProjectFiles(t, alpha, map[string]string{
		"a.txt": "hello world\n",
	})

	h := newSessionHarness(t, prefsDir, nil)
	h.open(alpha)
	openProjectFileAndWait(t, h, h.app, "a.txt")

	h.config.OnFocusLost()
	h.settleTabs()

	var saved map[string]savedEditorSession
	found, err := store.At(prefsDir).Load(editorSessionFile, &saved)
	if err != nil || !found {
		t.Fatalf("editor session was not saved on focus lost: found=%v err=%v", found, err)
	}
	session, ok := saved[alpha]
	if !ok || len(session.Groups) != 1 || len(session.Groups[0].Files) != 1 || session.Groups[0].Files[0].Path != "a.txt" {
		t.Fatalf("unexpected editor session saved on focus lost: %+v", session)
	}
}

func TestWorkspaceSessionLeavesInstalledPackageUnchanged(t *testing.T) {
	if !installedpackagetest.Run(t) {
		return
	}
	prefs, err := store.Open()
	if err != nil {
		t.Fatal(err)
	}
	installedpackagetest.Outside(t, prefs.Path(workspaceSessionFile))
	installedpackagetest.Outside(t, prefs.Path(workspaceSessionLockFile))
	installedpackagetest.Outside(t, prefs.Path(editorSessionFile))
	installedpackagetest.Outside(t, prefs.Path(editorSessionLockFile))
	installedpackagetest.Outside(t, prefs.Path(branchContextFile))
	installedpackagetest.Outside(t, prefs.Path(branchContextLockFile))
	installedpackagetest.Outside(t, prefs.Path(branchOrgFile))
	installedpackagetest.Outside(t, prefs.Path(branchOrgLockFile))

	alpha := filepath.Join(t.TempDir(), "alpha")
	createProjectFiles(t, alpha, map[string]string{"a.txt": "a\n"})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client := core.NewClient()
	if err := persistWorkspaceSession(ctx, prefs, client, core.WorkspaceSession{
		Projects: []string{alpha},
		Active:   alpha,
	}); err != nil {
		t.Fatalf("persistWorkspaceSession: %v", err)
	}
	_, saveErr := writeEditorSession(ctx, prefs, alpha, savedEditorSession{
		Groups: []savedEditorGroup{{ID: "group-1", Files: []savedEditorFile{{Path: "a.txt"}}, Selected: "a.txt"}},
	}, true, time.Unix(1, 0), nextEditorSessionSeq())
	if saveErr != nil {
		t.Fatalf("writeEditorSession: %v", saveErr)
	}
	_, branchErr := writeBranchContext(ctx, prefs, alpha, "main", savedEditorSession{
		Groups: []savedEditorGroup{{ID: "group-1", Files: []savedEditorFile{{Path: "a.txt"}}, Selected: "a.txt"}},
	}, true, time.Unix(1, 0), nextBranchContextSeq())
	if branchErr != nil {
		t.Fatalf("writeBranchContext: %v", branchErr)
	}
	seedBranchOrgForTest(t, prefs, branchOrgRepoKey(nil, alpha), []string{"refs/heads/main"}, false, time.Unix(1, 0))
	if _, err := os.Stat(prefs.Path(workspaceSessionFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(prefs.Path(editorSessionFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(prefs.Path(branchContextFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(prefs.Path(branchOrgFile)); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceSessionStillSavesWhenStandaloneTabBecomesFirst(t *testing.T) {
	prefsDir := t.TempDir()
	root := t.TempDir()
	alpha := filepath.Join(root, "alpha")
	beta := filepath.Join(root, "beta")
	createProjectFiles(t, alpha, map[string]string{"a.txt": "a\n"})
	createProjectFiles(t, beta, map[string]string{"b.txt": "b\n"})
	noteFile := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(noteFile, []byte("standalone note\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newSessionHarness(t, prefsDir, nil)
	h.open(alpha)
	h.app.sessions.openDocumentTab(noteFile)
	h.app.openProject(beta)
	h.await("standalone tab and beta tab to open", func() bool {
		return len(h.app.sessions.list) == 3 &&
			h.app.sessions.list[1].documentOnly &&
			h.app.sessions.list[2].project != nil &&
			sameProjectRoot(h.app.sessions.list[2].project.root, beta)
	})
	h.settleTabs()

	// Closing alpha makes the standalone document tab s.list[0].
	h.app.closeProject()
	h.await("alpha tab to close leaving standalone tab first", func() bool {
		return len(h.app.sessions.list) == 2 && h.app.sessions.list[0].documentOnly
	})
	h.settleTabs()
	closeWindowViaRequest(t, h)
	waitWorkspaceSessionIdle(t, h)

	var saved core.WorkspaceSession
	found, err := store.At(prefsDir).Load(workspaceSessionFile, &saved)
	if err != nil || !found {
		t.Fatalf("expected workspace session to still save with standalone tab first: found=%v err=%v", found, err)
	}
	if !slices.Equal(saved.Projects, []string{beta}) || !sameProjectRoot(saved.Active, beta) {
		t.Fatalf("saved workspace session = %+v, want Projects=[%s] Active=%s", saved, beta, beta)
	}
}

func TestWorkspaceSessionNewWindowDoesNotOverwritePrimarySession(t *testing.T) {
	prefsDir := t.TempDir()
	root := t.TempDir()
	alpha := filepath.Join(root, "alpha")
	beta := filepath.Join(root, "beta")
	gamma := filepath.Join(root, "gamma")
	createProjectFiles(t, alpha, map[string]string{"a.txt": "a\n"})
	createProjectFiles(t, beta, map[string]string{"b.txt": "b\n"})
	createProjectFiles(t, gamma, map[string]string{"g.txt": "g\n"})

	primary := newSessionHarness(t, prefsDir, nil)
	primary.open(alpha)
	primary.app.openProject(beta)
	primary.await("primary tabs alpha and beta to open", func() bool {
		return len(primary.app.sessions.list) == 2 &&
			primary.app.sessions.list[1].project != nil &&
			sameProjectRoot(primary.app.sessions.list[1].project.root, beta)
	})
	primary.settleTabs()
	waitWorkspaceSessionIdle(t, primary)

	secondary := newSessionHarness(t, prefsDir, func(opts *Options) {
		opts.NewWindow = true
	})
	secondary.open(gamma)
	secondary.settleTabs()
	closeWindowViaRequest(t, secondary)
	waitWorkspaceSessionIdle(t, secondary)

	var saved core.WorkspaceSession
	found, err := store.At(prefsDir).Load(workspaceSessionFile, &saved)
	if err != nil || !found {
		t.Fatalf("missing primary workspace session: found=%v err=%v", found, err)
	}
	if !slices.Equal(saved.Projects, []string{alpha, beta}) || !sameProjectRoot(saved.Active, beta) {
		t.Fatalf("secondary --new-window overwrote primary session: got %+v, want [%s %s] active=%s", saved, alpha, beta, beta)
	}
}

func TestWorkspaceSessionRestoredBackgroundUntrustedTabSurfacesPromptAndReturnsFocus(t *testing.T) {
	prefsDir := t.TempDir()
	alpha := filepath.Join(t.TempDir(), "alpha")
	beta := filepath.Join(t.TempDir(), "beta")
	createProjectFiles(t, alpha, map[string]string{"a.txt": "a\n"})
	createProjectFiles(t, beta, map[string]string{"b.txt": "b\n"})

	// Pre-trust beta only so restoring [alpha, beta] with active=beta leaves alpha untrusted in the background.
	trustSeed := newSessionHarness(t, prefsDir, nil)
	trustSeed.app.trustEveryWorkspace = false
	trustSeed.app.sessions.options.trustEveryWorkspace = false
	trustSeed.app.openProject(beta)
	trustSeed.await("trust prompt for beta", func() bool {
		return len(trustSeed.app.prompts.queue) == 1
	})
	trustSeed.clickShared("desktop.trust.trustProject")
	trustSeed.await("beta to open as trusted", func() bool {
		return trustSeed.app.project != nil && sameProjectRoot(trustSeed.app.project.root, beta)
	})
	trustSeed.app.closeProject()
	trustSeed.await("beta to close before restore", func() bool {
		return trustSeed.app.project == nil
	})
	waitWorkspaceSessionIdle(t, trustSeed)

	if err := store.At(prefsDir).Save(workspaceSessionFile, core.WorkspaceSession{
		Projects: []string{alpha, beta},
		Active:   beta,
	}); err != nil {
		t.Fatal(err)
	}

	reopened := newSessionHarness(t, prefsDir, nil)
	reopened.app.trustEveryWorkspace = false
	reopened.app.sessions.options.trustEveryWorkspace = false
	reopened.app.openStartupDocuments()

	reopened.await("background untrusted tab alpha to surface its trust prompt", func() bool {
		return len(reopened.app.prompts.queue) == 1 && reopened.app.sessions.active == reopened.app
	})
	reopened.settleTabs()
	reopened.clickShared("desktop.trust.trustProject")

	reopened.await("both restored projects to finish opening and restore active focus to beta", func() bool {
		s := reopened.app.sessions
		return len(s.list) == 2 &&
			s.list[0].project != nil &&
			s.list[1].project != nil &&
			s.list[0].openingRoot == "" &&
			s.list[1].openingRoot == ""
	})
	reopened.settleTabs()

	if got := reopened.app.sessions.active; got != reopened.app.sessions.list[1] {
		t.Fatalf("active tab after trust prompt = %q, want beta (%q)", got.project.root, beta)
	}
}

func TestEditorSessionSkipsMissingSymlinksAndTraversalWithoutErrorToast(t *testing.T) {
	outside := t.TempDir()
	secretPath := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secretPath, []byte("outside secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	makeSymlink := func(t *testing.T, target, link string) bool {
		t.Helper()
		if err := os.Symlink(target, link); err != nil {
			if runtime.GOOS == "windows" && errors.Is(err, os.ErrPermission) {
				return false
			}
			t.Fatal(err)
		}
		return true
	}

	t.Run("MixedValidAndInvalidEntries", func(t *testing.T) {
		prefsDir := t.TempDir()
		alpha := filepath.Join(t.TempDir(), "alpha")
		createProjectFiles(t, alpha, map[string]string{
			"keep.txt":       "keep\n",
			"subdir/sub.txt": "sub\n",
		})
		if err := os.WriteFile(filepath.Join(filepath.Dir(alpha), "outside.txt"), []byte("traversal\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		files := []savedEditorFile{
			{Path: "../outside.txt"},
			{Path: "missing.txt"},
			{Path: "subdir"},
		}
		selected := "missing.txt"
		var forbidden []string
		forbidden = append(forbidden,
			filepath.Clean(filepath.Join(alpha, "..", "outside.txt")),
			filepath.Join(alpha, "missing.txt"),
			filepath.Join(alpha, "subdir"),
		)
		if makeSymlink(t, secretPath, filepath.Join(alpha, "sym_file.txt")) {
			files = append(files, savedEditorFile{Path: "sym_file.txt"})
			forbidden = append(forbidden, filepath.Join(alpha, "sym_file.txt"))
			selected = "sym_file.txt"
		}
		if makeSymlink(t, filepath.Join(alpha, "keep.txt"), filepath.Join(alpha, "sym_inner.txt")) {
			files = append(files, savedEditorFile{Path: "sym_inner.txt"})
			forbidden = append(forbidden, filepath.Join(alpha, "sym_inner.txt"))
		}
		if makeSymlink(t, outside, filepath.Join(alpha, "sym_dir")) {
			files = append(files, savedEditorFile{Path: "sym_dir/secret.txt"})
			forbidden = append(forbidden, filepath.Join(alpha, "sym_dir", "secret.txt"), secretPath)
		}
		files = append(files, savedEditorFile{Path: "keep.txt"})

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, saveErr := writeEditorSession(ctx, store.At(prefsDir), alpha, savedEditorSession{
			Groups: []savedEditorGroup{{
				ID:       "group-1",
				Selected: selected,
				Files:    files,
			}},
		}, true, time.Unix(2000, 0), nextEditorSessionSeq()); saveErr != nil {
			t.Fatalf("writeEditorSession: %v", saveErr)
		}

		h := newSessionHarness(t, prefsDir, nil)
		log := &faultLog{}
		h.app.logSink = log
		h.open(alpha)
		h.await("keep.txt restored while invalid session entries skipped", func() bool {
			p := h.app.project
			return p != nil && p.docs.restore == nil && p.docs.byPath(filepath.Join(alpha, "keep.txt")) != nil
		})
		h.settleTabs()

		p := h.app.project
		for _, path := range forbidden {
			if p.docs.byPath(path) != nil {
				t.Fatalf("forbidden session entry %q was opened", path)
			}
		}
		if sel := p.selectedDocument(p.docs.group); sel == nil || sel.name != "keep.txt" {
			t.Fatalf("selected document = %v, want keep.txt", sel)
		}
		for _, notice := range h.app.notifications.list {
			if notice.kind == ui.ToastError || notice.kind == ui.ToastWarning {
				t.Fatalf("unexpected error/warning toast during session restore: %+v", notice)
			}
		}
		log.mu.Lock()
		events := slices.Clone(log.events)
		log.mu.Unlock()
		for _, ev := range events {
			if ev.event == documentEventOpenFailed {
				t.Fatalf("unexpected open_failed log event during session restore: %+v", ev)
			}
		}
	})

	t.Run("AllEntriesInvalidLeavesNoTabsOrEmptyGroups", func(t *testing.T) {
		prefsDir := t.TempDir()
		beta := filepath.Join(t.TempDir(), "beta")
		if err := os.MkdirAll(beta, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(filepath.Dir(beta), "outside.txt"), []byte("traversal\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		files := []savedEditorFile{
			{Path: "../outside.txt"},
			{Path: "missing.txt"},
		}
		if makeSymlink(t, secretPath, filepath.Join(beta, "sym_file.txt")) {
			files = append(files, savedEditorFile{Path: "sym_file.txt"})
		}
		if makeSymlink(t, outside, filepath.Join(beta, "sym_dir")) {
			files = append(files, savedEditorFile{Path: "sym_dir/secret.txt"})
		}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, saveErr := writeEditorSession(ctx, store.At(prefsDir), beta, savedEditorSession{
			Groups: []savedEditorGroup{{
				ID:       "group-1",
				Selected: "missing.txt",
				Files:    files,
			}},
		}, true, time.Unix(2000, 0), nextEditorSessionSeq()); saveErr != nil {
			t.Fatalf("writeEditorSession: %v", saveErr)
		}

		h := newSessionHarness(t, prefsDir, nil)
		log := &faultLog{}
		h.app.logSink = log
		h.open(beta)
		h.settleTabs()

		p := h.app.project
		if p.docs.restore != nil || len(p.docs.list) != 0 || p.terms.layout != nil {
			t.Fatalf("expected clean empty editor when all session entries invalid: restore=%+v docs=%d layout=%v", p.docs.restore, len(p.docs.list), p.terms.layout)
		}
		for _, notice := range h.app.notifications.list {
			if notice.kind == ui.ToastError || notice.kind == ui.ToastWarning {
				t.Fatalf("unexpected error/warning toast when all session entries invalid: %+v", notice)
			}
		}
		log.mu.Lock()
		events := slices.Clone(log.events)
		log.mu.Unlock()
		for _, ev := range events {
			if ev.event == documentEventOpenFailed {
				t.Fatalf("unexpected open_failed log event when all session entries invalid: %+v", ev)
			}
		}
	})

	t.Run("StepEditorRestoreGuardsUnverifiedItems", func(t *testing.T) {
		prefsDir := t.TempDir()
		gamma := filepath.Join(t.TempDir(), "gamma")
		createProjectFiles(t, gamma, map[string]string{"keep.txt": "keep\n"})
		if err := os.WriteFile(filepath.Join(filepath.Dir(gamma), "outside.txt"), []byte("traversal\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		symOK := makeSymlink(t, secretPath, filepath.Join(gamma, "sym_file.txt"))
		dirOK := makeSymlink(t, outside, filepath.Join(gamma, "sym_dir"))

		h := newSessionHarness(t, prefsDir, nil)
		log := &faultLog{}
		h.app.logSink = log
		h.open(gamma)
		h.settleTabs()

		p := h.app.project
		p.terms.nextGroup++
		groupID := editorGroupID(p.terms.nextGroup)
		p.terms.layout = newLeaf(groupID)
		p.terms.bench = core.EditorWorkbench{Groups: []core.EditorGroup{{ID: groupID}}}
		var items []editorRestoreItem
		items = append(items,
			editorRestoreItem{path: filepath.Join(gamma, "missing.txt"), group: groupID, verified: false},
			editorRestoreItem{path: filepath.Join(filepath.Dir(gamma), "outside.txt"), group: groupID, verified: false},
		)
		if symOK {
			items = append(items, editorRestoreItem{path: filepath.Join(gamma, "sym_file.txt"), group: groupID, verified: false})
		}
		if dirOK {
			items = append(items, editorRestoreItem{path: filepath.Join(gamma, "sym_dir", "secret.txt"), group: groupID, verified: false})
		}
		items = append(items, editorRestoreItem{path: filepath.Join(gamma, "keep.txt"), group: groupID, verified: false})
		p.docs.restore = &editorRestore{items: items, selectGroups: []string{groupID}}
		h.app.stepEditorRestore(p)
		h.await("stepEditorRestore opens only keep.txt", func() bool {
			return p.docs.restore == nil && p.docs.byPath(filepath.Join(gamma, "keep.txt")) != nil
		})
		h.settleTabs()

		if len(p.docs.list) != 1 || p.docs.list[0].name != "keep.txt" {
			t.Fatalf("unexpected open documents after unverified stepEditorRestore: %+v", p.docs.list)
		}
		for _, notice := range h.app.notifications.list {
			if notice.kind == ui.ToastError || notice.kind == ui.ToastWarning {
				t.Fatalf("unexpected error/warning toast in unverified stepEditorRestore: %+v", notice)
			}
		}
		log.mu.Lock()
		events := slices.Clone(log.events)
		log.mu.Unlock()
		for _, ev := range events {
			if ev.event == documentEventOpenFailed {
				t.Fatalf("unexpected open_failed log event in unverified stepEditorRestore: %+v", ev)
			}
		}
	})
}
