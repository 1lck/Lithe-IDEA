package workbench

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/ui"
)

type gitConflictKernel interface {
	GitConflictMarkers(context.Context, string) ([]string, error)
}

// gitDocumentConflicts owns one debounced, cancellable current-buffer query. Only
// snapshot identity and small navigation results live on the window thread.
type gitDocumentConflicts struct {
	generation uint64
	cancel     context.CancelFunc
	timer      *time.Timer
	version    int
	computed   bool
	pending    bool
	first      bool
	refocus    bool
	lines      []int
	truncated  bool
	// failed says the scan of version did not finish, so lines says nothing about it.
	failed bool
	// Negative disables the debounce in deterministic tests.
	debounce time.Duration
}

func (s *gitDocumentConflicts) dispose() {
	s.generation++
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.pending = false
}

// Core's Git preflight recognizes labelled opening, closing and diff3 markers,
// never a bare Markdown ======= underline. editor.find counts complete regions as
// one match and preserves orphan markers after a partial conflict resolution.
const gitConflictQuery = `(?s:^<<<<<<< [^\n]*\n.*?^>>>>>>> [^\n]*(?:\n|$))|^(?:<<<<<<<|>>>>>>>|\|\|\|\|\|\|\|) `

func (a *App) scheduleGitDocumentConflicts(p *project, d *document, immediate bool) {
	if p == nil || d == nil || d.virtual || d.large || d.scratch || !p.hasConflictNavigationVcs() || p.docs.find(d.id) != d {
		return
	}
	if _, ok := a.kernel.(editorFindKernel); !ok {
		return
	}
	s := &d.gitConflicts
	version := d.view.Revision()
	if s.computed && s.version == version {
		return
	}
	s.dispose()
	s.version, s.computed, s.pending, s.failed = version, true, true, false
	// Old positions cannot be used against newly edited text.
	s.lines = nil
	gen := s.generation
	if immediate || s.debounce < 0 {
		a.runGitDocumentConflicts(p, d, gen)
		return
	}
	delay := s.debounce
	if delay == 0 {
		delay = 200 * time.Millisecond
	}
	s.timer = time.AfterFunc(delay, func() {
		a.post(func(a *App) {
			if a.project == p && p.docs.find(d.id) == d && s.generation == gen {
				s.timer = nil
				a.runGitDocumentConflicts(p, d, gen)
			}
		})
	})
}

func (a *App) runGitDocumentConflicts(p *project, d *document, gen uint64) {
	kernel := a.kernel.(editorFindKernel)
	s := &d.gitConflicts
	before := d.view.TextSnapshot()
	s.cancel = a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		ctx = core.AutomaticRefresh(ctx)
		source := before.Bytes()
		result, err := kernel.FindEditorText(ctx, source, core.EditorFindRequest{Query: gitConflictQuery, Regex: true, CaseSensitive: true})
		lines := make([]int, len(result.Matches))
		for index, match := range result.Matches {
			lines[index] = before.LineOf(match.Start)
		}
		return func(a *App) {
			if a.project != p || p.docs.find(d.id) != d || s.generation != gen {
				return
			}
			s.cancel, s.pending = nil, false
			if !d.view.TextSnapshot().Same(before) {
				s.computed = false
				a.scheduleGitDocumentConflicts(p, d, true)
				return
			}
			if err != nil {
				s.failed = true
				// log-exempt: 用户取消：文档关闭或新修订替换了旧扫描。
				if !errors.Is(err, context.Canceled) {
					a.backgroundFailed("git_document_conflicts", err)
				}
				return
			}
			s.lines, s.truncated = lines, result.Truncated
			if s.first {
				s.first = false
				if len(lines) > 0 && p.selectedDocument(p.docs.group) == d {
					a.jumpGitConflict(p, d, lines[0])
				}
			}
		}
	})
}

func (a *App) openGitConflict(p *project, root, relative string, selection *gitConflictSelection, recordPerformed bool) {
	if a.project != p {
		return
	}
	isGit := p.gitHistory.conflicts.isGit()
	if recordPerformed {
		if isGit {
			a.performed("git.conflict.open", surfaceButton)
		} else {
			a.performed("vcs.conflict.open", surfaceButton)
		}
	}
	path := filepath.Join(root, filepath.FromSlash(relative))
	_, viewer := viewerKindOf(path)
	ready := func(d *document, err error) {
		r := &p.gitHistory.conflicts
		if !r.active(p) || r.root != root || r.selection != selection {
			return
		}
		selection.loading = false
		// openFile logs read failures. Its normal viewer fallback is a warning only
		// here, because this dialog requires an editable text document.
		if err != nil || d == nil || a.project != p || p.docs.find(d.id) != d {
			selection.failed = true
			if errors.Is(err, errNotText) || viewer && !p.standalone {
				if r.isGit() {
					a.operationRejected("git_conflict_open", "non_text_file")
				} else {
					a.operationRejected("vcs_conflict_open", "non_text_file")
				}
			}
			return
		}
		selection.document = d.id
		s := &d.gitConflicts
		if s.computed && s.version == d.view.Revision() && !s.pending {
			if len(s.lines) > 0 {
				a.jumpGitConflict(p, d, s.lines[0])
			}
			return
		}
		s.first = true
		a.scheduleGitDocumentConflicts(p, d, true)
	}
	a.openForPlugin(p, path, ready)
}

func (a *App) jumpGitConflict(p *project, d *document, line int) {
	a.recordNavigationJump(p, d.path, line, 0)
	d.view.GoToNavigation(line, 0, false)
	d.gitConflicts.refocus = true
	a.focusDocument(d.id)
}

func (a *App) stepGitConflict(p *project, d *document, backwards bool) {
	s := &d.gitConflicts
	if a.project != p || p.docs.find(d.id) != d || s.pending || s.version != d.view.Revision() || len(s.lines) == 0 || d.view.IsComposing() {
		return
	}
	line, _ := d.view.Caret()
	index := sort.SearchInts(s.lines, line)
	if backwards {
		index = (index - 1 + len(s.lines)) % len(s.lines)
	} else {
		if index < len(s.lines) && s.lines[index] == line {
			index++
		}
		index %= len(s.lines)
	}
	if !p.gitHistory.conflicts.isGit() || (!p.gitHistory.conflicts.open && !p.git.isRepository() && len(p.vcs.detection.Roots) > 0) {
		a.performed("vcs.conflict.navigate", surfaceButton)
	} else {
		a.performed("git.conflict.navigate", surfaceButton)
	}
	a.jumpGitConflict(p, d, s.lines[index])
}

func (a *App) documentGitConflicts(p *project, d *document) {
	s := &d.gitConflicts
	if len(s.lines) == 0 || s.pending || s.version != d.view.Revision() {
		return
	}
	count := strconv.Itoa(len(s.lines))
	label := i18n.SharedFormat(a.language(), "desktop.gitConflicts.count", map[string]string{"count": count})
	if s.truncated {
		label = i18n.SharedFormat(a.language(), "desktop.gitConflicts.countAtLeast", map[string]string{"count": count})
	}
	ui.Part("gitConflicts")
	ui.Column().FillWidth().Shrink(0).Children(func() {
		ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(8).PadX(12).PadY(6).Background(a.colors.Panel).Children(func() {
			ui.Icon(icons.GitCompare).Size(16, 16).Color(a.colors.Warning).Shrink(0)
			ui.Paragraph(label, 2).FontSize(a.theme.Metrics.FontSizeS).Grow(1).MinWidth(0)
			for _, backwards := range []bool{true, false} {
				label, icon := i18n.Shared(a.language(), "desktop.gitConflicts.next"), icons.ChevronDown
				if backwards {
					label, icon = i18n.Shared(a.language(), "desktop.gitConflicts.previous"), icons.ChevronUp
				}
				ui.Key(label)
				if ui.Button(label).Icon(icon).Small().Outline().Disabled(d.view.IsComposing()).Clicked() {
					ui.After(func() { a.stepGitConflict(p, d, backwards) })
				}
			}
		})
		ui.Divider()
	})
}

// documentGitMergeConflicts shows the conflict count and Previous/Next navigation over the
// unresolved blocks of the clean marker-free centre merge buffer.
func (a *App) documentGitMergeConflicts(s *gitConflictSelection) {
	count := s.merge.unresolvedCount()
	if count == 0 {
		return
	}
	label := i18n.SharedFormat(a.language(), "desktop.gitConflicts.count", map[string]string{"count": strconv.Itoa(count)})
	ui.Part("gitConflicts")
	ui.Column().FillWidth().Shrink(0).Children(func() {
		ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(8).PadX(12).PadY(6).Background(a.colors.Panel).Children(func() {
			ui.Icon(icons.GitCompare).Size(16, 16).Color(a.colors.Warning).Shrink(0)
			ui.Paragraph(label, 2).FontSize(a.theme.Metrics.FontSizeS).Grow(1).MinWidth(0)
			for _, backwards := range []bool{true, false} {
				label, icon := i18n.Shared(a.language(), "desktop.gitConflicts.next"), icons.ChevronDown
				if backwards {
					label, icon = i18n.Shared(a.language(), "desktop.gitConflicts.previous"), icons.ChevronUp
				}
				ui.Key(label)
				if ui.Button(label).Icon(icon).Small().Outline().Disabled(s.merge.clean.view.IsComposing()).Clicked() {
					ui.After(func() { a.stepGitMergeConflict(s, backwards) })
				}
			}
		})
		ui.Divider()
	})
}

// gitConflictResolvable reports that the conflict dialog may mark the selected file d as
// resolved: the file is still listed, d is saved, and Core's scan of the saved revision finished
// without finding a conflict marker, so no marker is marked resolved by mistake.
func (a *App) gitConflictResolvable(p *project, d *document) bool {
	r := &p.gitHistory.conflicts
	if d == nil || r.selection == nil || r.isBusy() || !r.active(p) || d.dirty() || d.saving || d.conflicted {
		return false
	}
	if r.selection.merge.cleanActive() {
		r.selection.merge.syncGitMergeCleanState()
		if r.selection.merge.cleanDirty {
			return false
		}
	}
	paths := r.conflictPaths(p)
	s := &d.gitConflicts
	return slices.Contains(paths, r.selection.path) && s.computed && !s.pending && !s.failed &&
		s.version == d.view.Revision() && len(s.lines) == 0
}

// markGitConflictResolved stages the selected file of a Git conflict dialog or delegates to the
// active plugin VCS provider so its conflict is marked resolved, then reloads status.
func (a *App) markGitConflictResolved(p *project) {
	r := &p.gitHistory.conflicts
	if !r.active(p) || r.selection == nil || !a.gitConflictResolvable(p, p.docs.find(r.selection.document)) {
		return
	}
	if !r.isGit() {
		a.markVcsConflictResolved(p, *r.vcs, r.selection.path)
		return
	}
	kernel, ok := a.reviewKernel()
	if !ok {
		return
	}
	root, relative := r.root, r.selection.path
	r.resolving = true
	a.performed("git.conflict.markResolved", surfaceButton)
	a.background(p, reviewTimeout, func(ctx context.Context) func(*App) {
		err := kernel.GitStage(ctx, root, []string{relative})
		return func(a *App) {
			if r := &p.gitHistory.conflicts; r.isGit() && r.root == root {
				r.resolving = false
			}
			if err != nil {
				a.reviewFailed("git_stage", err)
			}
			a.afterHistoryWrite(p, root)
		}
	})
}
