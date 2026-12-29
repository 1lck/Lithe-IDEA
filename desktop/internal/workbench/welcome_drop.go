package workbench

import (
	"context"
	"os"
	"path/filepath"
	"slices"

	"github.com/vivaui/viva/gfx"
)

// fileDrop routes files dropped on the window. The start screen opens a dropped folder or build file as a
// project; with a project open, files dropped on a terminal are typed into it.
func (a *App) fileDrop(event gfx.FileDropEvent) gfx.EventResult {
	if a.processViewDrop(event) {
		return gfx.EventResult{Handled: true}
	}
	if a.documentOnly {
		if result, handled := a.terminalFileDrop(event); handled {
			return result
		}
		if event.Phase == gfx.FileDropDrop {
			for _, path := range event.Paths {
				info, err := os.Stat(path)
				if err != nil {
					a.operationFailed("single_file_drop", documentLogError(err))
					continue
				}
				if info.IsDir() {
					a.openProject(path)
				} else if info.Mode().IsRegular() {
					if a.project == nil {
						a.openStandaloneFile(path)
					} else {
						a.openFile(a.project, path)
					}
				}
			}
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if a.project == nil {
		return a.welcomeFileDrop(event)
	}
	result, _ := a.terminalFileDrop(event)
	return result
}

// A directory keeps priority over project files in a mixed drop. Marker
// names come from the enabled plugins. File inspection stays off the UI thread.
func (a *App) welcomeFileDrop(event gfx.FileDropEvent) gfx.EventResult {
	if event.Phase != gfx.FileDropDrop {
		return gfx.EventResult{}
	}
	paths, markers := slices.Clone(event.Paths), a.projectFileNames
	a.background(nil, kernelCallTimeout, func(ctx context.Context) func(*App) {
		var file, folder string
		for _, path := range paths {
			if ctx.Err() != nil {
				return nil
			}
			info, err := os.Stat(path)
			// log-exempt: 探测缺失：拖入的路径在放下前可能已失效。
			if err != nil {
				continue
			}
			if info.IsDir() {
				folder = path
				break
			}
			if file == "" && info.Mode().IsRegular() && markers[filepath.Base(path)] {
				file = path
			}
		}
		return func(a *App) {
			if a.project != nil || a.openingRoot != "" {
				return
			}
			switch {
			case folder != "":
				a.performed("workspace.drop.open", surfaceDragDrop)
				a.openProject(folder)
			case file != "":
				a.offerProjectFile(file, surfaceDragDrop)
			default:
				a.notifyInfo(a.text.Welcome.DropFolderOnly)
			}
		}
	})
	return gfx.EventResult{Handled: true, Repaint: true}
}
