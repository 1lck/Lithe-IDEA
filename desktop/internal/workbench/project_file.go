package workbench

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

// Directory and file selection use different native panels. Keep a direct
// Open action for folders on every platform and add the file picker when
// installed build systems declare project files.
func (a *App) welcomeOpenButton() {
	w := &a.welcome
	if len(a.projectFileNames) == 0 {
		w.openOptions = false
		if ui.Button(a.text.Welcome.Open).Outline().MinWidth(72).Clicked() {
			ui.After(func() { a.chooseProject(surfaceButton) })
		}
		return
	}
	language := a.language()
	primary := ui.ID()
	open := ui.SplitButton(ui.SplitButtonSpec{PrimaryID: primary, Label: a.text.Welcome.Open, MenuLabel: i18n.Shared(language, "desktop.projectFile.menu"), TriggerWidth: 24, Open: w.openOptions}).Outline().MinWidth(80)
	if id, ok := open.Chosen(); ok {
		if id == primary {
			ui.After(func() { a.chooseProject(surfaceButton) })
		} else {
			w.openOptions = !w.openOptions
		}
	}
	if w.openOptions {
		ui.Menu(open, &w.openOptions, func(menu *ui.MenuItems) {
			if menu.Item(a.text.Commands.OpenProject).Icon(icons.FolderOpen).Clicked() {
				ui.After(func() { a.chooseProject(surfaceMenu) })
			}
			if menu.Item(i18n.Shared(language, "desktop.projectFile.choose")).Icon(icons.FileCode).Clicked() {
				ui.After(func() { a.chooseProjectFile(surfaceMenu) })
			}
		})
	}
}

func (a *App) chooseProjectFile(surface actionSurface) {
	if a.documentOnly || len(a.projectFileNames) == 0 {
		return
	}
	title := i18n.Shared(a.language(), "desktop.projectFile.choose")
	p := a.project
	a.background(p, 0, func(context.Context) func(*App) {
		paths, err := app.OpenFiles(app.OpenFileOptions{Title: title, ShowHiddenFiles: true})
		if errors.Is(err, app.ErrCanceled) || err == nil && len(paths) == 0 {
			// log-exempt: 用户取消：取消文件选择时保留当前项目。
			return nil
		}
		return func(a *App) {
			if a.project != p {
				return
			}
			if err != nil {
				a.operationFailed("project_open_dialog", documentLogError(err))
				a.notifyError(a.text.Errors.OpenFailed(err.Error()))
				return
			}
			a.offerProjectFile(paths[0], surface)
		}
	})
}

// Only this explicit choice and the welcome screen interpret a file as a
// project. Finder, CLI and the standalone editor continue to isolate files.
func (a *App) offerProjectFile(path string, surface actionSurface) {
	language := a.language()
	name, folder := filepath.Base(path), filepath.Dir(path)
	unsupported := func() {
		a.notifyInfo(i18n.SharedFormat(language, "desktop.projectFile.notRecognized", map[string]string{"file": name}))
	}
	if !a.projectFileNames[name] {
		unsupported()
		return
	}
	p := a.project
	prompt := &pluginPrompt{
		compact: true,
		title:   i18n.Shared(language, "desktop.projectFile.title"),
		text:    i18n.SharedFormat(language, "desktop.projectFile.detail", map[string]string{"file": name, "folder": filepath.Base(folder)}),
		actions: []string{i18n.Shared(language, "desktop.projectOpen.cancel"), i18n.Shared(language, "desktop.projectFile.onlyFile"), i18n.Shared(language, "desktop.projectFile.project")},
		onAnswer: func(choice *int) {
			if choice == nil || a.project != p {
				return
			}
			switch *choice {
			case 1:
				a.performed("editor.singleFile.open", surface)
				a.sessions.openDocumentTab(path)
			case 2:
				if !a.projectFileNames[name] {
					unsupported()
					return
				}
				a.performed("workspace.open", surface)
				a.openProject(folder)
			}
		},
	}
	a.prompts.queue = append(a.prompts.queue, prompt)
}
