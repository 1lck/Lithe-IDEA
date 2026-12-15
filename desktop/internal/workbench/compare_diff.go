package workbench

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/actionicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

type diffSourceKind uint8

const (
	diffSourceSaved diffSourceKind = iota
	diffSourceClipboard
	diffSourceFiles
)

type textComparer interface {
	CompareTexts(ctx context.Context, oldText, newText string) (core.GitDiffFile, error)
}

const compareTextLimit = 16 << 20

type compareTextSource struct {
	name     string
	path     string
	hasText  bool
	text     string
	hasSnap  bool
	snapshot rope.Rope
}

type compareSpec struct {
	commitKey   string
	diffPath    string
	title       string
	kind        diffSourceKind
	beforeLabel string
	afterLabel  string
	beforePath  string
	afterPath   string
	leftFile    string
	rightFile   string
	lineOffset  int
	colOffset   int
}

func (a *App) canCompareTexts() bool {
	if a == nil {
		return false
	}
	_, ok := a.kernel.(textComparer)
	return ok
}

func (a *App) readCompareClipboard() (string, error) {
	if a.compareClipboardText != nil {
		return a.compareClipboardText()
	}
	return app.ClipboardText()
}

func (a *App) editorCompareMenuItems(p *project, d *document, menu *ui.MenuItems) {
	if !a.canCompareTexts() || p == nil || d == nil || d.view == nil {
		return
	}
	lang := a.language()
	if menu.Item(i18n.Shared(lang, "desktop.contextMenu.compareWithClipboard")).Icon(a.actionIcon(actionicons.Diff)).Clicked() {
		ui.After(func() { a.compareDocumentWithClipboard(p, d, surfaceContextMenu) })
	}
	if p.remote == nil {
		if menu.Item(i18n.Shared(lang, "desktop.contextMenu.compareWith")).Icon(a.actionIcon(actionicons.Diff)).Clicked() {
			ui.After(func() { a.compareDocumentWithFile(p, d, surfaceContextMenu) })
		}
	}
}

func (a *App) treeFileCompareMenuItems(p *project, menu *ui.MenuItems, full string) {
	if !a.canCompareTexts() || p == nil || full == "" {
		return
	}
	lang := a.language()
	if menu.Item(i18n.Shared(lang, "desktop.contextMenu.compareWithClipboard")).Icon(a.actionIcon(actionicons.Diff)).Clicked() {
		ui.After(func() { a.comparePathWithClipboard(p, full, surfaceContextMenu) })
	}
	if p.remote == nil {
		if menu.Item(i18n.Shared(lang, "desktop.contextMenu.compareWith")).Icon(a.actionIcon(actionicons.Diff)).Clicked() {
			ui.After(func() { a.comparePathWithChosenFile(p, full, surfaceContextMenu) })
		}
	}
}

func compareDisplayName(name, path string) string {
	if name != "" {
		return name
	}
	if path != "" {
		return filepath.Base(path)
	}
	return "editor.txt"
}

func compareGrammarPath(name, path string) string {
	if path != "" {
		return path
	}
	if name != "" {
		return name
	}
	return "inline.txt"
}

func compareDisplayPath(p *project, full string) string {
	if full == "" {
		return ""
	}
	if p != nil {
		if rel, inside := projectRelative(p.root, full); inside && rel != "" {
			return filepath.ToSlash(rel)
		}
	}
	return full
}

func compareDocumentFileTarget(d *document) string {
	if d == nil || d.virtual || d.scratch {
		return ""
	}
	return d.path
}

func compareDocumentSpecPath(d *document) string {
	if d == nil || d.scratch {
		return ""
	}
	return d.path
}

func (a *App) compareSourceForWholeDocument(d *document) compareTextSource {
	return compareTextSource{
		name:     compareDisplayName(d.name, compareDocumentSpecPath(d)),
		path:     compareDocumentSpecPath(d),
		hasSnap:  true,
		snapshot: d.view.TextSnapshot(),
	}
}

func (a *App) compareSourceForPath(p *project, full string) compareTextSource {
	clean := filepath.Clean(full)
	if d := p.docs.byPath(clean); d != nil && !d.virtual && !d.scratch && d.view != nil {
		return a.compareSourceForWholeDocument(d)
	}
	return compareTextSource{
		name: filepath.Base(clean),
		path: clean,
	}
}

func (a *App) compareDocumentWithClipboard(p *project, d *document, surface actionSurface) {
	if p == nil || d == nil || d.view == nil || !a.canCompareTexts() {
		return
	}
	a.performed("diff.compareWithClipboard", surface)
	clip, err := a.readCompareClipboard()
	if err != nil {
		a.operationFailed("compare_clipboard", documentLogError(err))
		a.notifyError(i18n.SharedFormat(a.language(), "desktop.contextMenu.compareFailed", map[string]string{"reason": err.Error()}))
		return
	}
	lang := a.language()
	specPath := compareDocumentSpecPath(d)
	name := compareDisplayName(d.name, specPath)
	diffPath := compareGrammarPath(d.name, specPath)
	targetFile := compareDocumentFileTarget(d)
	keyPath := diffPath
	if d.path != "" {
		keyPath = d.path
	}
	var right compareTextSource
	var spec compareSpec

	start, end := d.view.Selection()
	if start != end {
		startLine, startCol, _, _, ok := d.view.SelectionUTF16()
		if !ok {
			startLine, startCol = 0, 0
		}
		right = compareTextSource{
			name:    name,
			path:    specPath,
			hasText: true,
			text:    d.view.SelectedText(),
		}
		spec = compareSpec{
			commitKey:   "compare:clipboard:selection:" + keyPath,
			diffPath:    diffPath,
			title:       i18n.SharedFormat(lang, "desktop.contextMenu.compareSelectionWithClipboardTitle", map[string]string{"name": name}),
			kind:        diffSourceClipboard,
			beforeLabel: i18n.Shared(lang, "desktop.contextMenu.compareSideClipboard"),
			afterLabel:  i18n.Shared(lang, "desktop.contextMenu.compareSideSelection"),
			afterPath:   compareDisplayPath(p, targetFile),
			rightFile:   targetFile,
			lineOffset:  startLine,
			colOffset:   startCol,
		}
	} else {
		right = a.compareSourceForWholeDocument(d)
		spec = compareSpec{
			commitKey:   "compare:clipboard:" + keyPath,
			diffPath:    diffPath,
			title:       i18n.SharedFormat(lang, "desktop.contextMenu.compareWithClipboardTitle", map[string]string{"name": name}),
			kind:        diffSourceClipboard,
			beforeLabel: i18n.Shared(lang, "desktop.contextMenu.compareSideClipboard"),
			afterLabel:  i18n.Shared(lang, "desktop.contextMenu.compareSideEditor"),
			afterPath:   compareDisplayPath(p, targetFile),
			rightFile:   targetFile,
		}
	}

	left := compareTextSource{
		name:    spec.beforeLabel,
		hasText: true,
		text:    clip,
	}
	a.runTextComparison(p, left, right, spec)
}

func (a *App) comparePathWithClipboard(p *project, full string, surface actionSurface) {
	if p == nil || full == "" || !a.canCompareTexts() {
		return
	}
	a.performed("diff.compareWithClipboard", surface)
	clip, err := a.readCompareClipboard()
	if err != nil {
		a.operationFailed("compare_clipboard", documentLogError(err))
		a.notifyError(i18n.SharedFormat(a.language(), "desktop.contextMenu.compareFailed", map[string]string{"reason": err.Error()}))
		return
	}
	clean := filepath.Clean(full)
	lang := a.language()
	name := filepath.Base(clean)
	right := a.compareSourceForPath(p, clean)
	afterLabel := i18n.Shared(lang, "desktop.contextMenu.compareSideFile")
	if right.hasSnap {
		afterLabel = i18n.Shared(lang, "desktop.contextMenu.compareSideEditor")
	}
	leftLabel := i18n.Shared(lang, "desktop.contextMenu.compareSideClipboard")
	left := compareTextSource{
		name:    leftLabel,
		hasText: true,
		text:    clip,
	}
	spec := compareSpec{
		commitKey:   "compare:clipboard:" + clean,
		diffPath:    clean,
		title:       i18n.SharedFormat(lang, "desktop.contextMenu.compareWithClipboardTitle", map[string]string{"name": name}),
		kind:        diffSourceClipboard,
		beforeLabel: leftLabel,
		afterLabel:  afterLabel,
		afterPath:   compareDisplayPath(p, clean),
		rightFile:   clean,
	}
	a.runTextComparison(p, left, right, spec)
}

func (a *App) compareDocumentWithFile(p *project, d *document, surface actionSurface) {
	if p == nil || d == nil || d.view == nil || p.remote != nil || !a.canCompareTexts() {
		return
	}
	a.performed("diff.compareWithFile", surface)
	left := a.compareSourceForWholeDocument(d)
	leftKeyPath := d.path
	if leftKeyPath == "" {
		leftKeyPath = compareGrammarPath(d.name, "")
	}
	a.pickFileAndCompare(p, left, leftKeyPath, compareDocumentFileTarget(d))
}

func (a *App) comparePathWithChosenFile(p *project, full string, surface actionSurface) {
	if p == nil || full == "" || p.remote != nil || !a.canCompareTexts() {
		return
	}
	a.performed("diff.compareWithFile", surface)
	clean := filepath.Clean(full)
	left := a.compareSourceForPath(p, clean)
	a.pickFileAndCompare(p, left, clean, clean)
}

func (a *App) pickFileAndCompare(p *project, left compareTextSource, leftKeyPath, leftFile string) {
	title := i18n.Shared(a.language(), "desktop.contextMenu.compareWithDialogTitle")
	a.background(p, 0, func(context.Context) func(*App) {
		paths, err := app.OpenFiles(app.OpenFileOptions{Title: title})
		// log-exempt: 用户取消：关闭文件选择器或未选择文件，不打开比较标签页。
		if errors.Is(err, app.ErrCanceled) || (err == nil && len(paths) == 0) {
			return nil
		}
		return func(a *App) {
			if a.project != p {
				return
			}
			if err != nil {
				a.operationFailed("compare_file_dialog", documentLogError(err))
				a.notifyError(i18n.SharedFormat(a.language(), "desktop.contextMenu.compareFailed", map[string]string{"reason": err.Error()}))
				return
			}
			rightPath := filepath.Clean(paths[0])
			right := a.compareSourceForPath(p, rightPath)
			spec := a.buildTwoFileCompareSpec(p, left.name, leftKeyPath, leftFile, right.name, rightPath, rightPath)
			a.runTextComparison(p, left, right, spec)
		}
	})
}

func (a *App) compareTwoPaths(p *project, leftPath, rightPath string, surface actionSurface) {
	if p == nil || leftPath == "" || rightPath == "" || !a.canCompareTexts() {
		return
	}
	a.performed("diff.compareFiles", surface)
	leftClean := filepath.Clean(leftPath)
	rightClean := filepath.Clean(rightPath)
	left := a.compareSourceForPath(p, leftClean)
	right := a.compareSourceForPath(p, rightClean)
	spec := a.buildTwoFileCompareSpec(p, left.name, leftClean, leftClean, right.name, rightClean, rightClean)
	a.runTextComparison(p, left, right, spec)
}

func (a *App) buildTwoFileCompareSpec(p *project, leftName, leftKeyPath, leftFile, rightName, rightPath, rightFile string) compareSpec {
	lang := a.language()
	leftLabel := compareDisplayName(leftName, leftFile)
	rightLabel := compareDisplayName(rightName, rightPath)
	beforeRel := compareDisplayPath(p, leftFile)
	if beforeRel == leftLabel {
		beforeRel = ""
	}
	afterRel := compareDisplayPath(p, rightFile)
	if afterRel == rightLabel {
		afterRel = ""
	}
	diffPath := compareGrammarPath(rightName, rightFile)
	if diffPath == "inline.txt" {
		diffPath = compareGrammarPath(leftName, leftFile)
	}
	return compareSpec{
		commitKey:   "compare:files:" + leftKeyPath + "\x00" + rightPath,
		diffPath:    diffPath,
		title:       i18n.SharedFormat(lang, "desktop.contextMenu.compareFilesTitle", map[string]string{"left": leftLabel, "right": rightLabel}),
		kind:        diffSourceFiles,
		beforeLabel: leftLabel,
		afterLabel:  rightLabel,
		beforePath:  beforeRel,
		afterPath:   afterRel,
		leftFile:    leftFile,
		rightFile:   rightFile,
	}
}

func (s compareTextSource) resolve(ctx context.Context, decoder editorKernel, bytesOf documentBytes) (string, error) {
	if s.hasText {
		return s.text, nil
	}
	if s.hasSnap {
		return string(s.snapshot.Bytes()), nil
	}
	read, err := readDocumentEncodedLimit(ctx, decoder, bytesOf, s.path, compareTextLimit)
	if err != nil {
		return "", err
	}
	return string(read.text), nil
}

func (a *App) runTextComparison(p *project, left, right compareTextSource, spec compareSpec) {
	comparer, ok := a.kernel.(textComparer)
	if !ok {
		return
	}
	decoder, _ := a.kernel.(editorKernel)
	bytesOf := a.documentBytesOf(p)
	timeout := 10 * time.Second
	if p.remote != nil {
		timeout = remoteDocumentTimeout
	}
	gen := p.diffs.nextCompareGen(spec.commitKey)
	existing := p.diffs.showing(p.root, spec.commitKey, spec.diffPath)
	if existing != nil {
		existing.loading = true
	}

	a.background(p, timeout, func(ctx context.Context) func(*App) {
		var failedName string
		leftText, err := left.resolve(ctx, decoder, bytesOf)
		if err != nil {
			failedName = left.name
		}
		var rightText string
		if err == nil {
			rightText, err = right.resolve(ctx, decoder, bytesOf)
			if err != nil {
				failedName = right.name
			}
		}
		var file core.GitDiffFile
		if err == nil {
			file, err = comparer.CompareTexts(ctx, leftText, rightText)
		}
		return func(a *App) {
			if a.project != p || p.diffs.compareGen[spec.commitKey] != gen {
				return
			}
			if cur := p.diffs.showing(p.root, spec.commitKey, spec.diffPath); cur != nil {
				cur.loading = false
			}
			if err != nil {
				if errors.Is(err, context.Canceled) {
					// log-exempt: 用户取消：项目关闭或窗口关闭取消了正在进行的文本比较。
					return
				}
				if failedName != "" {
					a.operationFailed("compare_read", documentLogError(err))
					a.notifyError(i18n.SharedFormat(a.language(), "desktop.contextMenu.compareReadFailed", map[string]string{
						"name":   failedName,
						"reason": a.documentReason(err),
					}))
					return
				}
				a.operationFailed("compare_texts", documentLogError(err))
				a.notifyError(i18n.SharedFormat(a.language(), "desktop.contextMenu.compareFailed", map[string]string{
					"reason": reviewReason(err),
				}))
				return
			}
			file.Path = spec.diffPath
			source := &savedSource{
				title:            spec.title,
				kind:             spec.kind,
				before:           spec.beforeLabel,
				after:            spec.afterLabel,
				customPaths:      true,
				beforePath:       spec.beforePath,
				afterPath:        spec.afterPath,
				leftFile:         spec.leftFile,
				rightFile:        spec.rightFile,
				rightLineOffset:  spec.lineOffset,
				rightStartColumn: spec.colOffset,
				files:            []core.GitDiffFile{file},
			}
			a.showDiff(p, p.root, spec.commitKey, core.GitChange{Path: spec.diffPath, Status: "M"}, nil, diffOrigin{saved: source})
		}
	})
}
