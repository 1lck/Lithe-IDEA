package workbench

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/idearecentimport"
	"github.com/vivaui/viva/gfx"
)

// ideaFound builds a found import with one source holding the given projects.
func ideaFound(projects ...idearecentimport.Recent) idearecentimport.Found {
	return idearecentimport.Found{Sources: []idearecentimport.Source{
		{Name: "IntelliJ IDEA 2026.2", Dir: "/config/IntelliJIdea2026.2", Recent: projects},
	}}
}

// The dialog lists the found installations; confirming merges the projects with their
// original open times, saves the list and reports how many were added.
func TestIdeaRecentImportMergesTheFoundProjects(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.settle()
	base := t.TempDir()
	alpha := welcomeRecentDir(t, base, "alpha")
	beta := welcomeRecentDir(t, base, "beta")
	h.app.ideaRecentImport.read = func(context.Context) (idearecentimport.Found, error) {
		return ideaFound(
			idearecentimport.Recent{Path: alpha, OpenedAt: 3000},
			idearecentimport.Recent{Path: beta, OpenedAt: 1000},
		), nil
	}
	s := &h.app.ideaRecentImport
	h.app.post(func(a *App) { a.readIdeaRecentImport(surfaceMenu) })
	awaitStateWithin(t, h, 10*time.Second, "the import dialog", func() bool { return s.open })
	h.settle()
	language := h.app.language()
	if !h.shows(i18n.Shared(language, "desktop.ideaRecentImport.title")) || !h.shows("IntelliJ IDEA 2026.2") {
		t.Fatal("the dialog does not list the found installation")
	}
	if !h.shows(i18n.SharedFormat(language, "desktop.ideaRecentImport.sourceCount", map[string]string{"count": "2"})) {
		t.Fatal("the dialog does not show the project count")
	}
	confirm := h.hitLabeled(i18n.Shared(language, "desktop.ideaRecentImport.confirm"))
	h.click(gfx.Point{X: confirm.X + confirm.Width/2, Y: confirm.Y + confirm.Height/2})
	if s.open {
		t.Fatal("the dialog stayed open")
	}
	var entries []core.RecentProject
	if _, err := h.store.Load(recentFile, &entries); err != nil ||
		!slices.ContainsFunc(entries, func(e core.RecentProject) bool { return e.Path == alpha && e.LastOpenedAt == 3000 }) ||
		!slices.ContainsFunc(entries, func(e core.RecentProject) bool { return e.Path == beta && e.LastOpenedAt == 1000 }) {
		t.Fatalf("recent = %+v, %v", entries, err)
	}
	want := i18n.SharedFormat(language, "desktop.ideaRecentImport.done", map[string]string{"added": "2"})
	if h.app.notice != want {
		t.Fatalf("notice = %q, want %q", h.app.notice, want)
	}
}

// The welcome page's icon button starts the same import.
func TestIdeaRecentImportFromTheWelcomeButton(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.settle()
	project := welcomeRecentDir(t, t.TempDir(), "project")
	h.app.ideaRecentImport.read = func(context.Context) (idearecentimport.Found, error) {
		return ideaFound(idearecentimport.Recent{Path: project, OpenedAt: 1000}), nil
	}
	s := &h.app.ideaRecentImport
	button := h.hitLabeled(i18n.Shared(h.app.language(), "desktop.ideaRecentImport.welcome"))
	h.click(gfx.Point{X: button.X + button.Width/2, Y: button.Y + button.Height/2})
	awaitStateWithin(t, h, 10*time.Second, "the import dialog", func() bool { return s.open })
}

// Nothing found says so and opens no dialog.
func TestIdeaRecentImportWithoutIDEA(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.settle()
	h.app.ideaRecentImport.read = func(context.Context) (idearecentimport.Found, error) {
		return idearecentimport.Found{}, idearecentimport.ErrNotFound
	}
	h.app.post(func(a *App) { a.readIdeaRecentImport(surfaceMenu) })
	want := i18n.Shared(h.app.language(), "desktop.ideaRecentImport.none")
	awaitStateWithin(t, h, 10*time.Second, "the notice", func() bool { return h.app.notice == want })
	if h.app.ideaRecentImport.open || h.app.ideaRecentImport.reading {
		t.Fatalf("state = %+v", h.app.ideaRecentImport)
	}
}

// A read failure is reported and opens no dialog.
func TestIdeaRecentImportReadFailure(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.settle()
	h.app.ideaRecentImport.read = func(context.Context) (idearecentimport.Found, error) {
		return idearecentimport.Found{}, errors.New("the recent projects file is not a readable IDEA document")
	}
	h.app.post(func(a *App) { a.readIdeaRecentImport(surfaceMenu) })
	awaitStateWithin(t, h, 10*time.Second, "the notice", func() bool { return h.app.notice != "" })
	language := h.app.language()
	want := i18n.SharedFormat(language, "desktop.ideaRecentImport.readFailed", map[string]string{"error": "the recent projects file is not a readable IDEA document"})
	if h.app.notice != want {
		t.Fatalf("notice = %q, want %q", h.app.notice, want)
	}
	if h.app.ideaRecentImport.open {
		t.Fatal("the dialog opened after a read failure")
	}
}

// Cancelling writes nothing.
func TestIdeaRecentImportCancelWritesNothing(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.settle()
	project := welcomeRecentDir(t, t.TempDir(), "project")
	h.app.ideaRecentImport.read = func(context.Context) (idearecentimport.Found, error) {
		return ideaFound(idearecentimport.Recent{Path: project, OpenedAt: 1000}), nil
	}
	s := &h.app.ideaRecentImport
	h.app.post(func(a *App) { a.readIdeaRecentImport(surfaceMenu) })
	awaitStateWithin(t, h, 10*time.Second, "the import dialog", func() bool { return s.open })
	h.settle()
	cancel := h.hitLabeled(i18n.Shared(h.app.language(), "desktop.git.cancel"))
	h.click(gfx.Point{X: cancel.X + cancel.Width/2, Y: cancel.Y + cancel.Height/2})
	if s.open {
		t.Fatal("the dialog stayed open")
	}
	var entries []core.RecentProject
	if found, err := h.store.Load(recentFile, &entries); err != nil || (found && len(entries) != 0) {
		t.Fatalf("recent = %+v, %v", entries, err)
	}
}

// A path already listed keeps the newer time; only the genuinely new path is added.
func TestIdeaRecentImportKeepsTheNewerStoredTime(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.settle()
	base := t.TempDir()
	known := welcomeRecentDir(t, base, "known")
	fresh := welcomeRecentDir(t, base, "fresh")
	h.seedRecent([]core.RecentProject{{Path: known, LastOpenedAt: 5000}})
	h.app.ideaRecentImport.read = func(context.Context) (idearecentimport.Found, error) {
		return ideaFound(
			idearecentimport.Recent{Path: known, OpenedAt: 1000},
			idearecentimport.Recent{Path: fresh, OpenedAt: 2000},
		), nil
	}
	s := &h.app.ideaRecentImport
	h.app.post(func(a *App) { a.readIdeaRecentImport(surfaceMenu) })
	awaitStateWithin(t, h, 10*time.Second, "the import dialog", func() bool { return s.open })
	h.settle()
	confirm := h.hitLabeled(i18n.Shared(h.app.language(), "desktop.ideaRecentImport.confirm"))
	h.click(gfx.Point{X: confirm.X + confirm.Width/2, Y: confirm.Y + confirm.Height/2})
	awaitStateWithin(t, h, 10*time.Second, "the import notice", func() bool { return h.app.notice != "" })
	var entries []core.RecentProject
	if _, err := h.store.Load(recentFile, &entries); err != nil ||
		!slices.ContainsFunc(entries, func(e core.RecentProject) bool { return e.Path == known && e.LastOpenedAt == 5000 }) ||
		!slices.ContainsFunc(entries, func(e core.RecentProject) bool { return e.Path == fresh && e.LastOpenedAt == 2000 }) {
		t.Fatalf("recent = %+v, %v", entries, err)
	}
	want := i18n.SharedFormat(h.app.language(), "desktop.ideaRecentImport.done", map[string]string{"added": "1"})
	if h.app.notice != want {
		t.Fatalf("notice = %q, want %q", h.app.notice, want)
	}
}

// The settings gear menu offers the import and opens the same dialog.
func TestIdeaRecentImportFromTheSettingsMenu(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.settle()
	h.open(t.TempDir())
	project := welcomeRecentDir(t, t.TempDir(), "project")
	h.app.ideaRecentImport.read = func(context.Context) (idearecentimport.Found, error) {
		return ideaFound(idearecentimport.Recent{Path: project, OpenedAt: 1000}), nil
	}
	h.openGearMenu()
	item := center(h.hitLabeled(i18n.Shared(h.app.language(), "desktop.ideaRecentImport.menu")))
	if err := h.driver.Click(item.X, item.Y); err != nil {
		t.Fatal(err)
	}
	s := &h.app.ideaRecentImport
	awaitStateWithin(t, h, 10*time.Second, "the import dialog", func() bool { return s.open })
}

// Skipped entries are summarized under the source rows.
func TestIdeaRecentImportShowsSkippedEntries(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.settle()
	project := welcomeRecentDir(t, t.TempDir(), "project")
	h.app.ideaRecentImport.read = func(context.Context) (idearecentimport.Found, error) {
		found := ideaFound(idearecentimport.Recent{Path: project, OpenedAt: 1000})
		found.Sources[0].Skipped = 3
		return found, nil
	}
	s := &h.app.ideaRecentImport
	h.app.post(func(a *App) { a.readIdeaRecentImport(surfaceMenu) })
	awaitStateWithin(t, h, 10*time.Second, "the import dialog", func() bool { return s.open })
	h.settle()
	want := i18n.SharedFormat(h.app.language(), "desktop.ideaRecentImport.skipped", map[string]string{"count": "3"})
	if !h.shows(want) {
		t.Fatalf("the skipped note %q is not shown", want)
	}
}
