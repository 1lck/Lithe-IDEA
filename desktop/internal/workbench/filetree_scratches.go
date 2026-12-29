package workbench

import (
	"context"

	"github.com/1lck/Lithe-IDEA/desktop/internal/draftstore"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolicons"
	"github.com/vivaui/viva/gfx"
)

// These are links to existing editors and tool windows. They never acquire a
// workspace path, even when the draft or session label resembles a file name.
type scratchRow uint8

const (
	scratchRoot scratchRow = iota + 1
	scratchFolder
	scratchCreate
	scratchManage
	scratchDocument
	scratchPending
	scratchRetry
	consoleFolder
	consoleTerminal
	consoleSession
)

type scratchTree struct {
	expanded, consoles bool
	files              *scratchListing
}

type scratchListing struct {
	entries                []draftstore.Entry
	loading, again, failed bool
}

func (v *projectViews) consoleTabsChanged() {
	if v.scratch != nil && v.scratch.consoles {
		v.dirty = true
	}
}

func (v *projectViews) collapseScratches() {
	if v.scratch != nil && v.scratch.expanded {
		*v.scratch = scratchTree{}
		v.dirty = true
	}
}

// List reads just the bounded recovery headers. A collapsed/reopened folder
// has a different listing, so a late read cannot populate the replacement.
func (a *App) refreshScratchTree() {
	p := a.project
	if p == nil || a.recovery == nil {
		return
	}
	v := &p.tree.views
	if v.scratch == nil || v.scratch.files == nil {
		return
	}
	files := v.scratch.files
	if files.loading {
		files.again = true
		return
	}
	files.loading, files.failed, v.dirty = true, false, true
	storage := a.recovery.store
	a.background(p, kernelCallTimeout, func(context.Context) func(*App) {
		entries, err := storage.List("", true)
		return func(a *App) {
			if v.scratch == nil || v.scratch.files != files {
				return
			}
			files.loading = false
			v.dirty = true
			if err != nil {
				files.failed = true
				a.recoveryFailed(err)
			} else {
				files.entries = entries
			}
			if files.again {
				files.again = false
				a.refreshScratchTree()
			}
		}
	})
}

func (s *scratchTree) appendRows(lang i18n.Language, runs []*runEntry, add func(projectViewRow)) {
	add(projectViewRow{scratch: scratchRoot, label: i18n.Shared(lang, "desktop.project.scratchesAndConsoles"), branch: true, expanded: s.expanded})
	if !s.expanded {
		return
	}
	add(projectViewRow{scratch: scratchFolder, depth: 1, label: i18n.Shared(lang, "desktop.project.scratches"), branch: true, expanded: s.files != nil})
	if f := s.files; f != nil {
		add(projectViewRow{scratch: scratchCreate, depth: 2, label: i18n.Shared(lang, "desktop.project.newScratch")})
		for _, e := range f.entries {
			add(projectViewRow{scratch: scratchDocument, ref: e.Path, depth: 2, label: e.Name})
		}
		if f.failed {
			add(projectViewRow{scratch: scratchRetry, depth: 2, label: i18n.Shared(lang, "ui.retry")})
		} else if f.loading && len(f.entries) == 0 {
			add(projectViewRow{scratch: scratchPending, depth: 2, label: i18n.Shared(lang, "native.loading")})
		}
		if len(f.entries) > 0 {
			add(projectViewRow{scratch: scratchManage, depth: 2, label: i18n.Shared(lang, "desktop.project.manageScratches")})
		}
	}
	add(projectViewRow{scratch: consoleFolder, depth: 1, label: i18n.Shared(lang, "desktop.project.consoles"), branch: true, expanded: s.consoles})
	if s.consoles {
		add(projectViewRow{scratch: consoleTerminal, depth: 2, label: i18n.Shared(lang, "desktop.terminal.label")})
		for _, run := range runs {
			add(projectViewRow{scratch: consoleSession, ref: run.id, depth: 2, label: run.label})
		}
	}
}

func (a *App) chooseScratchRow(p *project, row projectViewRow, disclosure, clicked, repeated bool) {
	v := &p.tree.views
	s := v.scratch
	if s == nil || (row.branch && repeated && !disclosure) || (!row.branch && (disclosure || clicked && !repeated)) {
		return
	}
	switch row.scratch {
	case scratchRoot:
		a.performed("workspace.tree.scratchesAndConsoles", surfaceButton)
		if s.expanded {
			v.collapseScratches()
		} else {
			s.expanded, v.dirty = true, true
		}
	case scratchFolder:
		a.performed("workspace.tree.scratches", surfaceButton)
		if s.files != nil {
			s.files = nil
		} else {
			s.files = &scratchListing{}
			a.refreshScratchTree()
		}
		v.dirty = true
	case consoleFolder:
		a.performed("workspace.tree.consoles", surfaceButton)
		s.consoles, v.dirty = !s.consoles, true
	case scratchCreate:
		a.performed("editor.newScratch", surfaceButton)
		a.newScratch(p)
	case scratchManage:
		a.performed("editor.scratchFiles", surfaceButton)
		a.openScratchList()
	case scratchDocument:
		a.performed("workspace.tree.openScratch", surfaceButton)
		a.openScratch(p, row.ref)
	case scratchRetry:
		a.performed("workspace.tree.retryScratches", surfaceButton)
		a.refreshScratchTree()
	case consoleTerminal:
		a.performed("workspace.tree.openTerminal", surfaceButton)
		a.openToolWindow(itemTerminal)
	case consoleSession:
		if p.runEntry(row.ref) != nil {
			a.performed("workspace.tree.showConsole", surfaceButton)
			p.selectRun(row.ref)
			a.openToolWindow(itemRun)
		}
	}
}

func (kind scratchRow) icon(folder gfx.Icon) gfx.Icon {
	switch kind {
	case scratchRoot:
		return icons.FolderOpen
	case scratchCreate:
		return icons.Plus
	case scratchManage:
		return icons.ListChecks
	case scratchDocument:
		return icons.FileText
	case consoleTerminal:
		return toolicons.Terminal
	case consoleSession:
		return toolicons.Run
	case scratchRetry:
		return icons.RefreshCw
	}
	return folder
}
