package workbench

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
)

// This file holds the file opening actions of the project tree that leave the editor: F4
// opens the selected file (matrix id file-open-selected), and Other… of Open With asks for
// any application to open a file with (matrix id file-open-with), through the platform's
// application picker and the open-with call of the Viva toolkit. The applications the system
// offers for the file are listed above Other… (filetree_openin.go).

// openSelectedTreeFile opens the file the tree selected, or expands the folder it selected.
func (a *App) openSelectedTreeFile(p *project) {
	n := p.tree.selected
	if n == nil || n.dir {
		return
	}
	a.performed("workspace.tree.openSelected", surfaceShortcut)
	a.activateTreeNode(p, n)
}

// openTreeFileWith asks for an application and opens file with it. The system dialog runs off
// the window thread so the window keeps painting behind it. A cancelled picker does nothing; a
// failure is shown to the user.
func (a *App) openTreeFileWith(file string) {
	title := i18n.Shared(a.language(), "desktop.files.openWithTitle")
	a.performed("workspace.tree.openWith", surfaceContextMenu)
	a.background(nil, 0, func(context.Context) func(*App) {
		paths, err := app.OpenFiles(app.OpenFileOptions{Title: title})
		// log-exempt: 用户取消：关闭选择器或未选择应用，不打开文件。
		if errors.Is(err, app.ErrCanceled) || (err == nil && len(paths) == 0) {
			return nil
		}
		if err == nil {
			err = app.OpenWith(paths[0], filepath.Clean(file))
		}
		if err == nil {
			return nil
		}
		return func(a *App) {
			a.operationFailed("project_tree_open_with", documentLogError(err))
			a.notifyError(i18n.SharedFormat(a.language(), "desktop.files.openWithFailed", map[string]string{"reason": treeErrorReason(err)}))
		}
	})
}
