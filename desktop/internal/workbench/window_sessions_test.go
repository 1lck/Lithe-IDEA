package workbench

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
)

// newTabsHarness makes a window that opens projects in this window, over two project folders
// named alpha and beta. Its cleanup closes the projects of the tabs the test opened beside the
// first, before the harness disposes of the first.
func newTabsHarness(t *testing.T) (h *harness, alpha, beta string) {
	t.Helper()
	h = newHarness(t, &testKernel{Client: core.NewClient()})
	h.app.settings.ProjectOpenDestination = settingswindow.ProjectOpenThisWindow
	root := t.TempDir()
	alpha, beta = filepath.Join(root, "alpha"), filepath.Join(root, "beta")
	for _, dir := range []string{alpha, beta} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { h.disposeTabs() })
	return h, alpha, beta
}

// settleTabs lets the background work of every tab finish and paints its results.
func (h *harness) settleTabs() {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(h.t.Context(), 8*time.Second)
	defer cancel()
	for index, a := range h.app.sessions.everyOne() {
		if err := a.tasks.running.WaitContext(ctx); err != nil {
			h.t.Fatalf("settling project tab %d: %v (running=%d)", index+1, err, a.tasks.running.Count())
		}
		if err := a.network.tasks.WaitContext(ctx); err != nil {
			h.t.Fatalf("settling project tab %d network tasks: %v (count=%d)", index+1, err, a.network.tasks.Count())
		}
	}
	if err := h.driver.Pump(); err != nil {
		h.t.Fatalf("Pump: %v", err)
	}
}

// disposeTabs closes the project of every tab but the first, within a bounded wait.
func (h *harness) disposeTabs() {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	for index, a := range h.app.sessions.everyOne() {
		if a == h.app {
			continue
		}
		a.cancelGitHubAccount()
		a.closeProject()
		for a.project != nil && a.closingProject {
			select {
			case <-h.driver.Wakes():
				if err := h.driver.Pump(); err != nil {
					h.t.Errorf("cleanup pump: %v", err)
				}
			case <-ctx.Done():
				h.t.Errorf("closing project tab %d: %v", index+1, ctx.Err())
				return
			}
		}
		a.stopAllPluginServers()
		if err := a.tasks.running.WaitContext(ctx); err != nil {
			h.t.Errorf("waiting for project tab %d cleanup: %v (running=%d)", index+1, err, a.tasks.running.Count())
		}
		if err := a.network.tasks.WaitContext(ctx); err != nil {
			h.t.Errorf("waiting for project tab %d network tasks cleanup: %v (count=%d)", index+1, err, a.network.tasks.Count())
		}
	}
}

// shownRoot is the project folder of the tab the window shows, or "".
func (h *harness) shownRoot() string {
	if p := h.app.sessions.active.project; p != nil {
		return p.root
	}
	return ""
}

// This Window opens a second project in a tab beside the first instead of replacing it. The
// strip of project tabs shows both, and clicking a tab shows its project.
func TestThisWindowOpensTheProjectInAProjectTab(t *testing.T) {
	h, alpha, beta := newTabsHarness(t)
	h.open(alpha)
	if h.app.sessions.stripHeight() != 0 {
		t.Fatal("a window with one project shows the strip of project tabs")
	}
	h.app.openProject(beta)
	h.settleTabs()
	s := h.app.sessions
	if len(s.list) != 2 || s.active == h.app {
		t.Fatalf("tabs = %d, the first shown = %v; want beta in a second, shown tab", len(s.list), s.active == h.app)
	}
	if !sameProjectRoot(beta, h.shownRoot()) || !sameProjectRoot(alpha, h.app.project.root) {
		t.Fatalf("shown = %q, first = %q", h.shownRoot(), h.app.project.root)
	}
	h.settleTabs()
	if _, ok := h.findPageHit("alpha"); !ok {
		t.Fatal("the strip has no tab for alpha")
	}
	h.clickNamed("alpha")
	h.settleTabs()
	if s.active != h.app {
		t.Fatal("clicking alpha's tab did not show alpha")
	}
	if _, ok := h.findPageHit("beta"); !ok {
		t.Fatal("alpha's page has no tab for beta")
	}
}

// Opening a project that a tab already has shows that tab instead of opening it again.
func TestOpeningAnOpenProjectShowsItsTab(t *testing.T) {
	h, alpha, beta := newTabsHarness(t)
	h.open(alpha)
	h.app.openProject(beta)
	h.settleTabs()
	second := h.app.sessions.active
	h.app.sessions.activate(h.app)
	h.app.openProject(beta)
	h.settleTabs()
	if s := h.app.sessions; len(s.list) != 2 || s.active != second {
		t.Fatalf("tabs = %d, second shown = %v; want beta's tab shown again", len(s.list), s.active == second)
	}
}

// Closing a tab's project takes the tab out of the strip and shows the tab beside it. The strip
// goes once one project is left.
func TestClosingAProjectTabShowsTheNextTab(t *testing.T) {
	h, alpha, beta := newTabsHarness(t)
	h.open(alpha)
	h.app.openProject(beta)
	h.settleTabs()
	second := h.app.sessions.active
	second.closeProject()
	h.await("beta's tab to close", func() bool { return len(h.app.sessions.list) == 1 })
	s := h.app.sessions
	if s.active != h.app || h.app.project == nil || second.project != nil {
		t.Fatalf("first shown = %v, alpha open = %v, beta open = %v", s.active == h.app, h.app.project != nil, second.project != nil)
	}
	if len(s.retired) != 1 || s.retired[0] != second {
		t.Fatal("the closed tab's workbench is not kept until the window closes")
	}
	if s.stripHeight() != 0 {
		t.Fatal("the strip stays with one project left")
	}
}

// A size the user gave the settings window from one project tab is every tab's: the next
// settings window opens at it from another tab, and a save of that tab's settings keeps it.
func TestSettingsWindowSizeIsEveryProjectTabs(t *testing.T) {
	h, alpha, beta := newTabsHarness(t)
	h.open(alpha)
	h.app.openProject(beta)
	h.settleTabs()
	second := h.app.sessions.active
	if second == h.app {
		t.Fatal("beta did not open in a second tab")
	}
	h.app.setSettingsWindowState(settingswindow.WindowState{Width: 1100, Height: 760})
	if got := second.settings; got.SettingsWindowWidth != 1100 || got.SettingsWindowHeight != 760 {
		t.Fatalf("beta's tab would open the settings window at %dx%d, want 1100x760", got.SettingsWindowWidth, got.SettingsWindowHeight)
	}
	second.setLanguage("zh-Hans")
	h.settleTabs()
	var saved settings
	if found, err := h.store.Load(settingsFile, &saved); err != nil || !found {
		t.Fatalf("load saved settings: found=%v err=%v", found, err)
	}
	if saved.SettingsWindowWidth != 1100 || saved.SettingsWindowHeight != 760 || saved.Language != "zh-Hans" {
		t.Fatalf("a save from beta's tab kept %dx%d, language %q; want 1100x760, zh-Hans", saved.SettingsWindowWidth, saved.SettingsWindowHeight, saved.Language)
	}
}

// Closing the window closes the project of every tab, and the window closes only once all of
// them have.
func TestClosingTheWindowClosesEveryProjectTab(t *testing.T) {
	h, alpha, beta := newTabsHarness(t)
	h.open(alpha)
	h.app.openProject(beta)
	h.settleTabs()
	second := h.app.sessions.active
	allowed := false
	h.config.OnCloseRequest(func() { allowed = true })
	h.await("the window to be allowed to close", func() bool { return allowed })
	if h.app.project != nil || second.project != nil {
		t.Fatalf("alpha open = %v, beta open = %v", h.app.project != nil, second.project != nil)
	}
}

// Every project tab uses the one web host that the real window initialized, even after the
// first project closes. A different window must still wait for its own initialization.
func TestProjectTabsShareWindowWebHost(t *testing.T) {
	h, alpha, beta := newTabsHarness(t)
	host := h.config.Web
	if host == nil || host.OnReady == nil || h.app.previewWeb() {
		t.Fatal("the window must provide a web host and wait for its ready callback")
	}
	host.OnReady()
	h.open(alpha)
	h.app.openProject(beta)
	h.settleTabs()
	s := h.app.sessions
	second := s.active
	if second == h.app || s.of(second).Web != host {
		t.Fatal("the second project tab does not use the window's initialized web host")
	}
	if !h.app.previewWeb() || !second.previewWeb() {
		t.Fatal("web previews do not share the window's ready state")
	}
	h.app.closeProject()
	h.await("the first project tab to close", func() bool { return len(s.list) == 1 })
	if s.active != second || s.of(second).Web != host || !second.previewWeb() {
		t.Fatal("closing the first project discarded the remaining tab's web host")
	}
	s.openTab(alpha)
	h.settleTabs()
	if s.active == second || s.of(s.active).Web != host || !s.active.previewWeb() {
		t.Fatal("a project opened after the first tab closed lost the window's web host")
	}
	other := newHarness(t, &testKernel{Client: core.NewClient()})
	if other.config.Web == host || other.app.previewWeb() {
		t.Fatal("a different window borrowed this window's web host or ready state")
	}
}

// A session slot without an open project (e.g. welcome or a pending restore slot) is excluded
// from visibleTabCount, stripHeight, and project tab PosInSet/SetSize (#2779).
func TestProjectTabStripIgnoresSessionsWithoutProject(t *testing.T) {
	h, alpha, beta := newTabsHarness(t)
	s := h.app.sessions
	if s.visibleTabCount() != 0 || s.stripHeight() != 0 {
		t.Fatalf("empty welcome session: visible=%d strip=%v, want 0/0", s.visibleTabCount(), s.stripHeight())
	}

	s.openTab(alpha)
	h.settleTabs()
	if s.visibleTabCount() != 1 || s.stripHeight() != 0 {
		t.Fatalf("welcome + 1 open project: visible=%d strip=%v, want 1/0", s.visibleTabCount(), s.stripHeight())
	}

	s.openTab(beta)
	h.settleTabs()
	if s.visibleTabCount() != 2 || s.stripHeight() == 0 {
		t.Fatalf("welcome + 2 open projects: visible=%d strip=%v, want 2/>0", s.visibleTabCount(), s.stripHeight())
	}
	alphaHits := tabHitsNamed(h, filepath.Base(alpha))
	betaHits := tabHitsNamed(h, filepath.Base(beta))
	if len(alphaHits) != 1 || alphaHits[0].PosInSet != 1 || alphaHits[0].SetSize != 2 {
		t.Fatalf("alpha tab hit = %+v, want PosInSet=1 SetSize=2", alphaHits)
	}
	if len(betaHits) != 1 || betaHits[0].PosInSet != 2 || betaHits[0].SetSize != 2 {
		t.Fatalf("beta tab hit = %+v, want PosInSet=2 SetSize=2", betaHits)
	}
}
