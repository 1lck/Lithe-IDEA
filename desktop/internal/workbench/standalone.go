package workbench

import (
	"context"
	"errors"
	"path/filepath"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

// Note: 隔离边界见 .agents/notes/implemented/feature/2026-11-20-cli-and-standalone-editor.md
// A standalone session borrows document ownership and editor layout, but never
// enters the project-open pipeline. In particular its parent is not indexed,
// watched as a workspace, restored, trusted or handed to a plugin.
func (a *App) openStandaloneFile(path string) {
	a.requestCloseProject(func() {
		ctx, cancel := context.WithCancel(context.Background())
		p := &project{standalone: true, root: filepath.Dir(path), name: filepath.Base(path), ctx: ctx, cancel: cancel}
		a.project = p
		if a.sessions != nil {
			a.sessions.noteProjectOpened(a)
		}
		a.openFile(p, path)
	})
}

func (a *App) standaloneWorkbench() {
	a.layout.capture()
	a.syncShellLayout()
	a.layout.insetW, a.layout.insetH = 0, titleBarHeight+statusBarHeight+a.sessions.stripHeight()
	// Use the existing bottom panel and splitter without restoring any project panels.
	open := [slotCount]int{-1, -1, -1, -1, -1, -1}
	terminalIndex := catalogIndex[itemTerminal]
	if a.project != nil && a.chrome.isOpen(terminalIndex) {
		open[slotBottomLeft] = terminalIndex
	}
	plan := a.layout.arrange(ui.PageBounds(), open)
	hidden := slotCount
	language := a.language()
	leading, trailing := ui.TitlebarInsets()
	ui.Column().Fill().Children(func() {
		ui.Row().FillWidth().Height(titleBarHeight).Shrink(0).Items(ui.Center).Gap(8).
			PadSides(0, trailing+chromeEdge, 0, leading+chromeEdge).MovesWindow().Children(func() {
			a.compactMenuButton()
			name := i18n.Shared(language, "desktop.singleFile.mode")
			if a.project != nil {
				name = a.project.name
			}
			if d := a.selectedEditorDocument(); d != nil {
				name = d.name
			}
			ui.Text(name).Bold().Ellipsis().Color(a.colors.Text)
			ui.Text(i18n.Shared(language, "desktop.singleFile.mode")).FontSize(11).Color(a.colors.Subtle)
			a.drawRunOptionHelp(i18n.Shared(language, "desktop.singleFile.help"))
			ui.Spacer()
			if ui.Button(a.text.Tools.Terminal).Icon(icons.SquareTerminal).IconOnly().Ghost().Disabled(a.project == nil).Tooltip(a.actionTooltip(a.text.Tools.Terminal, toolCommandPrefix+itemTerminal)).Clicked() {
				ui.After(func() {
					a.performed("terminal.toggle", surfaceButton)
					a.toggleStandaloneTerminal()
				})
			}
			if ui.Button(i18n.Shared(language, "desktop.singleFile.openFolder")).Disabled(a.selectedEditorDocument() == nil).Outline().Tooltip(i18n.Shared(language, "desktop.singleFile.openFolderHelp")).Clicked() {
				ui.After(func() {
					a.performed("workspace.singleFile.openFolder", surfaceButton)
					if d := a.selectedEditorDocument(); d != nil {
						a.openProjectInNewWindow(filepath.Dir(d.path))
					}
				})
			}
			if ui.Button(i18n.Shared(language, "desktop.singleFile.openFile")).Icon(icons.Folder).Ghost().Clicked() {
				ui.After(a.chooseStandaloneFile)
			}
			if ui.Button(a.text.Settings.Title).Icon(icons.Settings).IconOnly().Ghost().Tooltip(a.text.Settings.Title).Clicked() {
				ui.After(func() { a.openSettingsPage(surfaceButton, settingsHome) })
			}
		})
		a.projectTabs()
		a.shellMain(plan, open, &hidden)
		ui.Row().FillWidth().Height(statusBarHeight).Shrink(0).Items(ui.Center).Gap(8).PadX(8).Children(func() {
			if d := a.selectedEditorDocument(); d != nil {
				ui.Text(d.path).Ellipsis().Grow(1).MinWidth(0).Color(a.colors.Subtle)
			}
			a.markdownStatusBarItem()
			for _, id := range []string{itemCaret, itemIndent, itemEOL, itemEncoding, itemLock} {
				if i := slices.IndexFunc(a.chrome.catalog, func(it item) bool { return it.id == id }); i >= 0 && a.chromeStatusItem(i) {
					index := i
					ui.After(func() { a.activate(index) })
				}
			}
		})
	})
	if hidden != slotCount {
		ui.After(func() {
			a.performed("workbench.toolWindow.hide", surfaceButton)
			a.reduceChrome(core.SetChromeOpen(itemTerminal, false))
			a.invalidator.Invalidate()
		})
	}
}

func (a *App) toggleStandaloneTerminal() {
	index := catalogIndex[itemTerminal]
	if a.chrome.isOpen(index) {
		a.reduceChrome(core.SetChromeOpen(itemTerminal, false))
		a.invalidator.Invalidate()
		return
	}
	if len(a.project.terms.list) == 0 {
		a.openToolTerminal("")
		return
	}
	a.reduceChrome(core.SetChromeOpen(itemTerminal, true))
	a.invalidator.Invalidate()
}

// Keep the normal editor commands while omitting project tools from menus and
// shortcuts. Their UI is absent from a standalone window too.
func (a *App) sessionCommands(list []command) []command {
	if !a.documentOnly {
		return list
	}
	return slices.DeleteFunc(list, func(cmd command) bool { return !a.documentCommands[cmd.id] })
}

func (a *App) chooseStandaloneFile() {
	language := a.language()
	a.performed("editor.singleFile.open", surfaceButton)
	a.background(nil, 0, func(context.Context) func(*App) {
		paths, err := app.OpenFiles(app.OpenFileOptions{Title: i18n.Shared(language, "desktop.singleFile.openFile")})
		return func(a *App) {
			// log-exempt: 用户取消：关闭文件选择器不改变打开的文档。
			if errors.Is(err, app.ErrCanceled) {
				return
			}
			if err != nil {
				a.operationFailed("single_file_dialog", err)
				a.notifyError(a.text.Errors.OpenFailed(err.Error()))
				return
			}
			for _, path := range paths {
				if a.project == nil {
					a.openStandaloneFile(path)
				} else {
					a.openFile(a.project, path)
				}
			}
		}
	})
}
