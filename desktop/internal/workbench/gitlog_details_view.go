package workbench

import (
	"math"
	"path"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/actionicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fileicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/treelist"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/textview"
)

// This file declares the details pane of the log tab: the files the selected commit changed,
// grouped by folder, over the commit's details.

// drawLogDetails declares the details pane: the changed files over the commit details.
func (a *App) drawLogDetails(p *project) ui.Box {
	v := &a.logView
	a.split(layoutGitLogFiles, &v.filesSplit, logFilesHeight)
	return ui.Column().FillHeight().Clip().Background(a.colors.Editor).Children(func() {
		a.drawLogFiles(p).Height(v.filesSplit.Pos).Shrink(0)
		ui.Splitter(&v.filesSplit).Mins(logFilesMin, logCommitMin).Label(a.text.Panel.Resize)
		a.drawLogCommitDetail(p).Grow(1)
	})
}

// drawLogFiles declares the files the selected commit changed, grouped by folder.
func (a *App) drawLogFiles(p *project) ui.Box {
	l, v, g := &p.log, &a.logView, a.text.Git
	if !slices.ContainsFunc(l.files, func(file core.GitCommitFile) bool { return file.Path == v.file }) {
		v.file = ""
	}
	if !slices.ContainsFunc(l.folders, func(folder logFolder) bool { return folder.dir == v.folder }) {
		v.folder = ""
	}
	return ui.Column().FillWidth().Clip().Children(func() {
		ui.Row().Height(logToolbarHeight).Shrink(0).Items(ui.Center).Gap(4).PadX(6).Children(func() {
			selected, file := l.selected, v.file
			if a.gitIconButton(g.CompareChanges, icons.ArrowLeftRight, false, file == "") {
				ui.After(func() {
					if a.project != p || p.log.selected != selected || a.logView.file != file || file == "" {
						return
					}
					a.compareLogFile(p, file)
				})
			}
			if a.gitIconButton(g.FileHistory, icons.Clock, false, file == "") {
				ui.After(func() {
					if a.project != p || p.log.selected != selected || a.logView.file != file || file == "" {
						return
					}
					a.showLogFileHistory(p, file)
				})
			}
			if a.gitIconButton(i18n.Shared(a.language(), "desktop.gitHistory.partialCherryPickSelected"), icons.ListChecks, false, !a.canPartialCherryPickLogSelection(p)) {
				ui.After(func() {
					if a.project != p || p.log.selected != selected || !a.canPartialCherryPickLogSelection(p) {
						return
					}
					a.partialCherryPickLogSelection(p, surfaceButton)
				})
			}
		})
		ui.Divider()
		switch l.filesState {
		case logFilesIdle:
			a.gitEmpty(g.SelectCommit)
			return
		case logFilesLoading:
			a.gitEmpty(g.LoadingFiles)
			return
		case logFilesFailed:
			ui.Column().Fill().Center().Gap(8).Children(func() {
				ui.Text(g.FilesFailed).Color(a.colors.Subtle)
				if ui.Button(g.Retry).Ghost().Clicked() {
					selected := l.selected
					ui.After(func() {
						if a.project != p || p.log.selected != selected || p.log.filesState != logFilesFailed {
							return
						}
						a.selectCommit(p, selected)
					})
				}
			})
			return
		}
		if len(l.files) == 0 {
			a.gitEmpty(g.NoChangedFiles)
			return
		}
		a.drawLogFileList(p)
	})
}

// logFileRow is one row of the changed files: a folder, or a file in or under one. key names
// the row so the keyboard stays on an item as rows above it come and go: the index of the
// folder in the commit's folders, or the number of folders plus the index of the file in the
// commit's files.
type logFileRow struct {
	key              int
	label            string
	depth            int
	branch, expanded bool
	logFileItem
}

// logFileItem is what a row of the changed files is: the folder of the commit's folders at
// index folder, or the file at index file of the commit's files; file is -1 for a folder.
type logFileItem struct {
	folder, file int
}

// drawLogFileList declares the list of the changed files. Names are never cut short: the rows
// are as wide as the widest one, and the list scrolls sideways to show the rest of it, as the
// project tree does.
func (a *App) drawLogFileList(p *project) {
	v := &a.logView
	a.collectLogFiles(p)
	v.files.RowWidth = a.measureLogFiles(ui.Canvas(), p)
	if v.files.Key == nil {
		v.files.Key, v.files.Label = v.fileKey, v.fileLabel
	}
	if !v.files.Changed() && v.files.Selected() != v.fileSelected {
		v.files.Select(v.fileSelected)
	}
	// The arrow keys are the list's container's, so they act while a row has the keyboard.
	pane := ui.Column().Grow(1).FillWidth().Children(func() {
		ui.List(&v.files, len(v.fileRows), func(row ui.ListRow) { a.drawLogFileRow(p, row) }).Scrollbars().Grow(1).FillWidth()
	})
	if v.files.Changed() {
		if i := v.files.Selected(); i >= 0 && i < len(v.fileRows) {
			a.selectLogFileRow(p, i)
		}
	}
	if i, ok := v.files.Submitted(); ok && i >= 0 && i < len(v.fileRows) {
		selected := p.log.selected
		if r := v.fileRows[i]; r.branch && r.folder >= 0 && r.folder < len(p.log.folders) {
			folder, dir := r.folder, p.log.folders[r.folder].dir
			ui.After(func() {
				if a.project != p || p.log.selected != selected || folder < 0 || folder >= len(p.log.folders) || p.log.folders[folder].dir != dir {
					return
				}
				a.toggleLogFolder(p, folder)
			})
		} else if r.file >= 0 && r.file < len(p.log.files) {
			file := p.log.files[r.file].Path
			ui.After(func() {
				if a.project != p || p.log.selected != selected {
					return
				}
				a.compareLogFile(p, file)
			})
		}
	}
	if pane.Shortcut(0, "right") {
		selected := p.log.selected
		ui.After(func() {
			if a.project != p || p.log.selected != selected {
				return
			}
			a.stepLogFile(p, true)
		})
	}
	if pane.Shortcut(0, "left") {
		selected := p.log.selected
		ui.After(func() {
			if a.project != p || p.log.selected != selected {
				return
			}
			a.stepLogFile(p, false)
		})
	}
}

// fileKey and fileLabel name the rows of the changed files to their list.
func (v *logView) fileKey(i int) int { return v.fileRows[i].key }

func (v *logView) fileLabel(i int) string { return v.fileRows[i].label }

// collectLogFiles lists the rows of the changed files the way they show: each folder, but
// the top of the repository, as a row of its own, and the files of the open ones under them.
func (a *App) collectLogFiles(p *project) {
	l, v := &p.log, &a.logView
	v.fileRows, v.fileSelected = v.fileRows[:0], -1
	for g, folder := range l.folders {
		depth := 0
		if folder.dir != "" {
			open := !l.closedFolders[folder.dir]
			if v.folder == folder.dir {
				v.fileSelected = len(v.fileRows)
			}
			v.fileRows = append(v.fileRows, logFileRow{key: g, label: folder.dir, branch: true, expanded: open, logFileItem: logFileItem{folder: g, file: -1}})
			if !open {
				continue
			}
			depth = 1
		}
		for _, i := range folder.files {
			file := l.files[i].Path
			if v.file == file {
				v.fileSelected = len(v.fileRows)
			}
			v.fileRows = append(v.fileRows, logFileRow{key: len(l.folders) + i, label: file, depth: depth, logFileItem: logFileItem{folder: g, file: i}})
		}
	}
}

// drawLogFileRow declares one row of the changed files: its arrow or the room of one, and a
// folder's icon and path or a file's change, icon and name in the color of its change.
func (a *App) drawLogFileRow(p *project, row ui.ListRow) {
	l, v := &p.log, &a.logView
	r := v.fileRows[row.Index]
	box := row.Element.Height(treelist.RowHeight).Items(ui.Center).Gap(treelist.Gap).
		PadSides(0, treelist.Gutter+treelist.Trailing, 0, float32(treelist.Gutter+r.depth*treelist.Indent)).
		Radius(a.theme.Metrics.RadiusItem())
	if row.Index == v.fileSelected {
		box = box.Background(a.colors.Selection)
	} else {
		box = box.Hover(ui.Look{}.Background(a.colors.Hover))
	}
	box.Children(func() {
		a.drawLogFileArrow(p, r)
		if r.file < 0 {
			dir := l.folders[r.folder].dir
			ui.Icon(fileicons.ForDirectory(path.Base(dir), a.colors.Dark)).Size(treelist.Icon, treelist.Icon).Shrink(0).Color(a.colors.Subtle)
			name := a.sidebarName(row.ID, row.Index == v.fileSelected)
			name.Style.Color = treelist.Text(a.colors.Dark)
			name.Label(dir)
			return
		}
		file := l.files[r.file]
		color := a.fileStatusColor(file.Status)
		ui.Text(statusLetter(file.Status)).Mono().FontSize(a.theme.Metrics.FontSizeS).Color(color).Width(logFileStatus).Shrink(0)
		ui.Icon(fileicons.ForFile(path.Base(file.Path), a.colors.Dark)).Size(treelist.Icon, treelist.Icon).Shrink(0).Color(a.colors.Subtle)
		name := a.sidebarName(row.ID, row.Index == v.fileSelected)
		name.Style.Color, name.File = color, true
		name.Label(path.Base(file.Path))
	})
	ui.ContextMenu(box, a.logFileRowMenu(p, r))
}

func (a *App) logFileRowMenu(p *project, r logFileRow) func(*ui.MenuItems) {
	return func(menu *ui.MenuItems) {
		l, g, lang := &p.log, a.text.Git, a.language()
		menu.WidthRange(200, 280)
		root, commit, hasCommit := a.selectedLogCommit(p)
		selected, key := l.selected, r.key
		if r.file < 0 {
			var preselect []string
			if r.folder >= 0 && r.folder < len(l.folders) {
				for _, idx := range l.folders[r.folder].files {
					if idx >= 0 && idx < len(l.files) {
						preselect = append(preselect, commitFileIdentity(l.files[idx]))
					}
				}
			}
			if menu.Item(i18n.Shared(lang, "desktop.gitHistory.partialCherryPickSelected")).Disabled(!hasCommit || len(preselect) == 0 || !a.gitPatchAvailable(p)).Clicked() {
				ui.After(func() {
					if a.project != p || p.log.selected != selected || !a.gitPatchAvailable(p) {
						return
					}
					liveRoot, liveCommit, ok := a.selectedLogCommit(p)
					if !ok || liveRoot != root || liveCommit.Hash != commit.Hash {
						return
					}
					if rowIndex := a.logFileIndex(key); rowIndex >= 0 {
						a.selectLogFileRow(p, rowIndex)
					}
					a.beginPartialCherryPick(p, liveRoot, liveCommit, preselect, surfaceContextMenu)
				})
			}
			return
		}
		if r.file >= len(l.files) {
			return
		}
		file := l.files[r.file]
		_, canCompare := a.reviewKernel()
		if menu.Item(g.CompareChanges).Icon(a.actionIcon(actionicons.Diff)).Disabled(!canCompare).Clicked() {
			ui.After(func() {
				if _, ok := a.reviewKernel(); a.project != p || p.log.selected != selected || !ok {
					return
				}
				if rowIndex := a.logFileIndex(key); rowIndex >= 0 {
					a.selectLogFileRow(p, rowIndex)
				}
				a.compareLogFileOnSurface(p, file.Path, surfaceContextMenu)
			})
		}
		if menu.Item(g.FileHistory).Icon(a.actionIcon(actionicons.History)).Clicked() {
			ui.After(func() {
				if a.project != p || p.log.selected != selected {
					return
				}
				if rowIndex := a.logFileIndex(key); rowIndex >= 0 {
					a.selectLogFileRow(p, rowIndex)
				}
				a.showLogFileHistoryOnSurface(p, file.Path, surfaceContextMenu)
			})
		}
		menu.Separator()
		if menu.Item(i18n.Shared(lang, "desktop.gitHistory.partialCherryPickSelected")).Disabled(!hasCommit || !a.gitPatchAvailable(p)).Clicked() {
			ui.After(func() {
				if a.project != p || p.log.selected != selected || !a.gitPatchAvailable(p) {
					return
				}
				liveRoot, liveCommit, ok := a.selectedLogCommit(p)
				if !ok || liveRoot != root || liveCommit.Hash != commit.Hash {
					return
				}
				if rowIndex := a.logFileIndex(key); rowIndex >= 0 {
					a.selectLogFileRow(p, rowIndex)
				}
				a.beginPartialCherryPick(p, liveRoot, liveCommit, []string{commitFileIdentity(file)}, surfaceContextMenu)
			})
		}
	}
}

// drawLogFileArrow declares the arrow that opens or closes a folder, or the room of one before
// a file, so a folder's files line up with its sub-folders.
func (a *App) drawLogFileArrow(p *project, r logFileRow) {
	ui.Part("arrow")
	if !r.branch {
		ui.Row().Size(treelist.Disclosure, treelist.Icon).Shrink(0)
		return
	}
	name, chevron := i18n.Shared(a.language(), "native.collapseDirectory"), icons.ChevronDown
	if !r.expanded {
		name, chevron = i18n.Shared(a.language(), "native.expandDirectory"), icons.ChevronRight
	}
	expanded := r.expanded
	slot := ui.DisclosureBase(&expanded, name+" "+r.label).
		Size(treelist.Disclosure, treelist.Icon).Shrink(0).Radius(3).
		Hover(ui.Look{}.Background(a.colors.Active)).
		Focus(ui.Look{}.Ring(2, a.theme.Ring))
	slot.Children(func() {
		ui.Icon(chevron).Size(12, 12).Color(a.colors.Subtle)
	})
	if slot.Changed() {
		key, folder, dir, selected := r.key, r.folder, r.label, p.log.selected
		ui.After(func() {
			if a.project != p || p.log.selected != selected {
				return
			}
			if folder < 0 || folder >= len(p.log.folders) || p.log.folders[folder].dir != dir {
				return
			}
			if idx := a.logFileIndex(key); idx >= 0 {
				a.selectLogFileRow(p, idx)
			}
			a.toggleLogFolder(p, folder)
		})
	}
}

// logFileIndex is the index of the row with key among the changed files' rows, or -1 when it is
// gone.
func (a *App) logFileIndex(key int) int {
	return slices.IndexFunc(a.logView.fileRows, func(r logFileRow) bool { return r.key == key })
}

// logFileStatus is the width of the letter of a changed file's change, before its icon.
const logFileStatus = 14

// measureLogFiles is how wide the widest row of the changed files is: the width the list's
// rows are given so that every name shows whole. The rows are measured again only when they,
// the commit or the font change; another commit starts scrolled to the left.
func (a *App) measureLogFiles(canvas *gfx.Canvas, p *project) float32 {
	l, v := &p.log, &a.logView
	font := float32(treeFontSize)
	same := slices.EqualFunc(v.fileWidthKeys, v.fileRows, func(key int, row logFileRow) bool { return key == row.key })
	if v.fileWidthOf == l.selected && v.fileWidthFont == font && same {
		return v.fileWidth
	}
	if v.fileWidthOf != l.selected {
		v.files.ScrollToX(0)
	}
	width := float32(0)
	for _, row := range v.fileRows {
		if row.file < 0 {
			name := canvas.TextWidthWeight(l.folders[row.folder].dir, font, gfx.WeightRegular)
			width = max(width, treelist.Width(row.depth, treelist.Icon+treelist.Gap+name))
			continue
		}
		name := canvas.TextWidthWeight(path.Base(l.files[row.file].Path), font, gfx.WeightRegular)
		width = max(width, treelist.Width(row.depth, logFileStatus+treelist.Gap+treelist.Icon+treelist.Gap+name))
	}
	v.fileWidth = width + treeScrollPad
	v.fileWidthKeys = v.fileWidthKeys[:0]
	for _, row := range v.fileRows {
		v.fileWidthKeys = append(v.fileWidthKeys, row.key)
	}
	v.fileWidthOf, v.fileWidthFont = l.selected, font
	return v.fileWidth
}

// compareLogFile opens the diff of what the selected commit changed in file.
func (a *App) compareLogFile(p *project, file string) {
	a.compareLogFileOnSurface(p, file, surfaceButton)
}

func (a *App) compareLogFileOnSurface(p *project, file string, surface actionSurface) {
	l := &p.log
	i := slices.IndexFunc(l.files, func(f core.GitCommitFile) bool { return f.Path == file })
	if l.selected == "" || i < 0 {
		return
	}
	root, hash := p.logCommitAt(l.selected)
	a.openCommitDiffSurface(p, root, hash, l.files[i], surface)
}

// showLogFileHistory applies the selected display path within the current log scope.
func (a *App) showLogFileHistory(p *project, file string) {
	a.showLogFileHistoryOnSurface(p, file, surfaceButton)
}

func (a *App) showLogFileHistoryOnSurface(p *project, file string, surface actionSurface) {
	l, v := &p.log, &a.logView
	if file == "" {
		return
	}
	a.performed("git.log.fileHistory", surface)
	l.path, l.fileHistoryRoot = file, ""
	v.pathField.SetText(file)
	if !l.loading {
		a.reproject(p, 0)
	}
}

// selectLogFileRow selects the folder or the file of row i of the changed files.
func (a *App) selectLogFileRow(p *project, i int) {
	v := &a.logView
	if i < 0 || i >= len(v.fileRows) {
		return
	}
	r := v.fileRows[i]
	if r.file < 0 {
		if r.folder < 0 || r.folder >= len(p.log.folders) {
			return
		}
		v.file, v.folder = "", p.log.folders[r.folder].dir
	} else {
		if r.file >= len(p.log.files) {
			return
		}
		v.file, v.folder = p.log.files[r.file].Path, ""
	}
}

// toggleLogFolder closes the folder at index g of the changed files when it is open and opens
// it when it is closed. A selected file the folder closes over passes the selection to the
// folder.
func (a *App) toggleLogFolder(p *project, g int) {
	l, v := &p.log, &a.logView
	if g < 0 || g >= len(l.folders) {
		return
	}
	dir := l.folders[g].dir
	if l.closedFolders[dir] {
		delete(l.closedFolders, dir)
		return
	}
	if l.closedFolders == nil {
		l.closedFolders = map[string]bool{}
	}
	l.closedFolders[dir] = true
	if v.file != "" && l.folders[g].holds(v.file, func(i int) string { return l.files[i].Path }) {
		v.file, v.folder = "", dir
	}
}

// stepLogFile moves the selection of the changed files as Right and Left do in a tree: Right
// opens a closed folder and steps into an open one, Left closes an open folder and goes to the
// folder of a file or of a closed folder.
func (a *App) stepLogFile(p *project, right bool) {
	v := &a.logView
	a.collectLogFiles(p)
	i := v.fileSelected
	if i < 0 {
		return
	}
	r := v.fileRows[i]
	switch {
	case right && r.branch && !r.expanded:
		a.toggleLogFolder(p, r.folder)
	case right && r.branch && i+1 < len(v.fileRows):
		a.selectLogFileRow(p, i+1)
		v.files.Select(i + 1)
		v.files.ScrollIntoView(i + 1)
	case !right && r.branch && r.expanded:
		a.toggleLogFolder(p, r.folder)
	case !right && r.depth > 0:
		for j := i - 1; j >= 0; j-- {
			if v.fileRows[j].branch {
				a.selectLogFileRow(p, j)
				v.files.Select(j)
				v.files.ScrollIntoView(j)
				break
			}
		}
	}
}

// statusLetter is the one letter Git gives a file's change.
func statusLetter(status string) string {
	if status == "" {
		return "?"
	}
	return strings.ToUpper(status[:1])
}

// fileStatusColor is the IDEA-aligned color of a commit's file name in the Git Log
// details. The log shows the recorded side of a change, so every status is the
// worktree one.
func (a *App) fileStatusColor(status string) gfx.Color {
	letter := statusLetter(status)
	if len(letter) != 1 {
		return a.colors.GitUntracked
	}
	return a.colors.gitStatusColor(letter[0], false)
}

// The graph and selected use the same projected key, which may qualify a
// shared hash by repository. The detail's raw commit hash need not be unique.
func (l *gitLogState) selectedLabels() []core.GraphLabel {
	if i := l.visibleRow(l.selected); i >= 0 {
		return l.graph.Rows[i].Labels
	}
	return nil
}

// drawLogCommitDetail declares the details of the selected commit.
func (a *App) drawLogCommitDetail(p *project) ui.Box {
	l, g := &p.log, a.text.Git
	return ui.Column().FillWidth().Clip().Children(func() {
		ui.Divider()
		if l.selected == "" {
			a.gitEmpty(g.SelectCommit)
			return
		}
		if l.detail == nil {
			if l.filesState == logFilesLoading {
				a.gitEmpty(g.LoadingFiles)
			}
			return
		}
		d := l.detail
		commitRoot, _ := p.logCommitAt(l.selected)
		labels := l.selectedLabels()
		ui.Scroll().Scrollbars().Grow(1).Pad(logDetailPad).Gap(8).Children(func() {
			a.drawLogDetailText(d)
			if chips := slices.DeleteFunc(slices.Clone(labels), func(x core.GraphLabel) bool { return x.Kind == "head" }); len(chips) > 0 {
				ui.Flow().FillWidth().Gap(logRefChipGap).Children(func() {
					for _, label := range chips {
						a.drawLogRefChip(p, commitRoot, label)
					}
				})
			}
		})
	})
}

// drawLogDetailText declares the text of commit d's details as read-only text the user
// selects and copies, as IntelliJ IDEA's commit details are: the subject in bold, the author
// line, then the message after an empty line. The author line is the short hash, the author,
// the email and the date, each in its color. Nothing is cut short: a line wider than the
// details wraps, at a space where it can, so a long email breaks inside itself only when it
// is wider than a line.
func (a *App) drawLogDetailText(d *core.GitCommitDetail) {
	v := &a.logView
	if v.detailHash != d.Commit.Hash {
		v.detailHash = d.Commit.Hash
		v.detailText.Selection.Clear()
	}
	muted := a.theme.MutedForeground
	parts := append(v.metaParts[:0],
		logMetaPart{text: d.Commit.ShortHash, color: muted},
		logMetaPart{text: d.Commit.AuthorName, color: a.theme.Foreground})
	if d.Commit.AuthorEmail != "" {
		parts = append(parts, logMetaPart{text: "<" + d.Commit.AuthorEmail + ">", color: a.colors.Accent})
	}
	parts = append(parts, logMetaPart{text: a.text.Git.On(v.date(d.Commit)), color: muted})
	var meta strings.Builder
	for i := range parts {
		if i > 0 {
			meta.WriteByte(' ')
		}
		parts[i].from = meta.Len()
		meta.WriteString(parts[i].text)
		parts[i].to = meta.Len()
	}
	v.metaParts = parts
	lines := append(v.detailLines[:0], d.Commit.Subject, meta.String())
	if body := strings.TrimSpace(d.Body); body != "" {
		lines = append(lines, "")
		for line := range strings.SplitSeq(body, "\n") {
			lines = append(lines, strings.TrimSuffix(line, "\r"))
		}
	}
	v.detailLines = lines
	style := gfx.TextStyle{Size: logFontSize, Mono: true, Color: a.theme.Foreground}
	_, cellH := ui.Canvas().MonoCellSize(style.Size, style.MonoFace)
	lang := a.language()
	ui.Key("details")
	v.detailText.Declare(textview.Spec{
		Label:      i18n.Shared(lang, "git.log.commitDetails"),
		Source:     lines,
		Font:       style,
		LineHeight: float32(math.Round(float64(cellH * 1.4))),
		Selection:  a.terminalLook().Selection,
		Wrap:       true,
		Spans: func(n int, text string, dst []textview.Span) []textview.Span {
			switch n {
			case 0:
				return append(dst, textview.Span{From: 0, To: len(text), Color: style.Color, Bold: true})
			case 1:
				for _, part := range v.metaParts {
					dst = append(dst, textview.Span{From: part.from, To: part.to, Color: part.color})
				}
			}
			return dst
		},
		Copy: func(text string) {
			a.performed("git.log.copyDetails", surfaceShortcut)
			_ = app.SetClipboardText(text)
		},
		Menu: func(menu *ui.MenuItems) {
			menu.WidthRange(180, 260)
			view := &v.detailText
			text, has := view.Text(), view.Has()
			if menu.Item(i18n.Shared(lang, "menu.copy")).Disabled(!has).Clicked() {
				ui.After(func() {
					a.performed("git.log.copyDetails", surfaceContextMenu)
					_ = app.SetClipboardText(text)
				})
			}
			if menu.Item(i18n.Shared(lang, "menu.selectAll")).Clicked() {
				ui.After(func() {
					a.performed("git.log.selectDetails", surfaceContextMenu)
					view.SelectAll()
				})
			}
		},
	})
}

// drawLogRefChip declares one reference chip of the commit details. The Flow of the chips
// measures a chip as it is laid out here, and a name is drawn whole unless the chip is wider
// than a line; then the chip has a line to itself, shrinks to it and its name ends in an
// ellipsis.
func (a *App) drawLogRefChip(p *project, commitRoot string, label core.GraphLabel) {
	ui.Key(label.ID)
	chip := ui.Row().Height(logRefChipHeight).Shrink(1).Items(ui.Center).Gap(logRefChipGap).PadX(logRefChipPad).
		Radius(a.theme.Metrics.RadiusItem()).Background(a.colors.Hover)
	if label.Kind == "tag" {
		if tag, ok := p.logTagForRoot(commitRoot, label.Title); ok {
			chip = chip.HitWith(ui.ID(), label.Title, gfx.HitOptions{Role: gfx.RoleStatus, SkipFocus: true}).Tooltip(a.tagTooltip(tag))
		}
	}
	chip.Children(func() {
		ui.Icon(icons.Tag).Size(logRefIconSize, logRefIconSize).Color(referenceColor(label.Kind, a.colors.Dark))
		ui.Text(label.Title).FontSize(a.theme.Metrics.FontSizeS).Ellipsis()
	})
}
