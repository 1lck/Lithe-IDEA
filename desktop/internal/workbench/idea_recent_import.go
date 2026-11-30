package workbench

import (
	"context"
	"errors"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/idearecentimport"
	"github.com/vivaui/viva/ui"
)

// This file holds the one-time import of IntelliJ IDEA's recent projects, which the user
// starts from the welcome page or the settings menu. IDEA is still installed and used,
// so its configuration is only read (package idearecentimport). The dialog lists the
// found installations and their project counts; confirming merges the projects into the
// recent list with their original open times through the same Core reducer and store the
// earlier-Lithe import uses.

// ideaRecentImportTimeout bounds discovering and reading IDEA's recent projects.
const ideaRecentImportTimeout = kernelCallTimeout

// ideaRecentImportState is the import the user asked for.
type ideaRecentImportState struct {
	reading, open bool
	found         idearecentimport.Found
	// read reads IDEA's recent projects; nil is idearecentimport.Read. Tests set it.
	read func(context.Context) (idearecentimport.Found, error)
}

// ideaRecentImportMenuItem declares the settings menu's item that starts the import. It
// is disabled while IDEA's recent projects are read.
func (a *App) ideaRecentImportMenuItem(c ui.C, menu *ui.MenuItems) {
	if menu.Item(i18n.Shared(a.language(), "desktop.ideaRecentImport.menu")).Disabled(a.ideaRecentImport.reading).Clicked() {
		c.After(func() { a.readIdeaRecentImport(surfaceMenu) })
	}
}

// readIdeaRecentImport reads IDEA's recent projects off the window thread and opens the
// dialog that lists them. surface is where the user started the import.
func (a *App) readIdeaRecentImport(surface actionSurface) {
	s := &a.ideaRecentImport
	if s.reading || s.open {
		return
	}
	s.reading = true
	a.performed("settings.import_idea_recent", surface)
	read := s.read
	if read == nil {
		read = idearecentimport.Read
	}
	a.background(nil, ideaRecentImportTimeout, func(ctx context.Context) func(*App) {
		found, err := read(ctx)
		return func(a *App) { a.showIdeaRecentImport(found, err) }
	})
}

func (a *App) showIdeaRecentImport(found idearecentimport.Found, err error) {
	s := &a.ideaRecentImport
	s.reading = false
	language := a.language()
	switch {
	case errors.Is(err, idearecentimport.ErrNotFound) || (err == nil && found.Empty()):
		a.notifyInfo(i18n.Shared(language, "desktop.ideaRecentImport.none"))
		return
	case err != nil:
		a.operationFailed("settings_import_idea_recent_read", err)
		a.notifyError(i18n.SharedFormat(language, "desktop.ideaRecentImport.readFailed", map[string]string{"error": err.Error()}))
		return
	}
	s.found = found
	s.open = true
}

// applyIdeaRecentImport merges the found projects into the recent list. The Core reducer
// keeps the newer time of a path already listed and reports what was added; the store
// saves and publishes the change to the other windows.
func (a *App) applyIdeaRecentImport() {
	s := &a.ideaRecentImport
	if !s.open {
		return
	}
	s.open = false
	a.performed("settings.import_idea_recent_apply", surfaceButton)
	entries := s.found.Entries()
	recent := make([]core.RecentProject, 0, len(entries))
	for _, entry := range entries {
		recent = append(recent, core.RecentProject{Path: entry.Path, LastOpenedAt: entry.OpenedAt})
	}
	a.changeRecent(core.ImportRecentEntries(recent), func(result core.RecentProjectsResult, err error) {
		if err != nil {
			// log-exempt: 同一次失败已经记录过：changeRecent 的 finishRecent 已记录并提示。
			return
		}
		a.notifySuccess(i18n.SharedFormat(a.language(), "desktop.ideaRecentImport.done", map[string]string{"added": strconv.Itoa(len(result.Added))}))
	})
}
