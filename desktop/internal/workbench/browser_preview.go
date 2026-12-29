package workbench

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
)

// HTML and SVG files are text the editor edits; where the system has a web engine, what they look
// like is also shown beside the text (html_preview.go, svg_preview.go). "Open in Browser" shows
// the file in the default web browser, as IntelliJ IDEA's does: the browser http links open in,
// whatever application the file's type is associated with, which is often an editor. The file on
// disk is opened, so unsaved changes are saved first.

// browserExtensions are the files a browser shows.
var browserExtensions = map[string]bool{".html": true, ".htm": true, ".xhtml": true, ".svg": true}

// browserPreviewable reports whether d is a file on disk a browser can show.
func browserPreviewable(d *document) bool {
	return d != nil && !d.virtual && d.path != "" && browserPathPreviewable(d.path)
}

// browserPathPreviewable reports whether the file at path is one a browser shows.
func browserPathPreviewable(path string) bool {
	return browserExtensions[strings.ToLower(filepath.Ext(path))]
}

// openInBrowser saves d when it has changes and opens the file in the default web browser.
func (a *App) openInBrowser(p *project, d *document, surface actionSurface) {
	if !browserPreviewable(d) {
		return
	}
	if d.dirty() || d.saving {
		a.saveBeforeClose(p, d, func(ok bool) {
			if ok {
				a.browserOpen(d.path, surface)
			}
		})
		return
	}
	a.browserOpen(d.path, surface)
}

// openPathInBrowser opens the file at path in the default web browser, through its editor when
// the file is open, so its unsaved changes are saved first.
func (a *App) openPathInBrowser(p *project, path string, surface actionSurface) {
	for _, d := range p.docs.list {
		if !d.virtual && d.path == path {
			a.openInBrowser(p, d, surface)
			return
		}
	}
	if browserPathPreviewable(path) {
		a.browserOpen(path, surface)
	}
}

// browserOpen hands the file at path to the default web browser. The system is asked off the
// window thread: on macOS the handoff waits for open to report.
func (a *App) browserOpen(path string, surface actionSurface) {
	a.background(nil, 0, func(context.Context) func(*App) {
		err := app.OpenPathInBrowser(path)
		return func(a *App) {
			if err != nil {
				a.operationFailed("editor_open_in_browser", documentLogError(err))
				a.notifyError(i18n.SharedFormat(a.language(), "desktop.editorMenu.openInBrowserFailed", map[string]string{"reason": err.Error()}))
				return
			}
			a.performed("editor.openInBrowser", surface)
		}
	})
}
