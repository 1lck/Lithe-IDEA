package workbench

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// compareBranchPicker holds the modal state for choosing a local branch to compare against
// when a repository has more local branches than the file or folder Compare with Branch submenu
// lists inline.
type compareBranchPicker struct {
	open       bool
	root       string
	rel        string
	session    string
	hasSession bool
	branches   []core.GitReference
	query      string
	searched   string
	indices    []int
	selected   int
	list       ui.ListState
	fieldID    gfx.ID
	loading    bool
	failure    string
	searchGen  uint64
	cancel     context.CancelFunc
}

func (cp *compareBranchPicker) close() {
	if cp.cancel != nil {
		cp.cancel()
		cp.cancel = nil
	}
	cp.searchGen++
	cp.open = false
	cp.root = ""
	cp.rel = ""
	cp.session = ""
	cp.hasSession = false
	cp.branches = nil
	cp.query = ""
	cp.searched = ""
	cp.indices = nil
	cp.selected = -1
	cp.list = ui.ListState{}
	cp.fieldID = gfx.ID{}
	cp.loading = false
	cp.failure = ""
}

func (cp *compareBranchPicker) resetAllIndices() {
	cp.indices = make([]int, len(cp.branches))
	for i := range cp.branches {
		cp.indices[i] = i
	}
	if len(cp.indices) > 0 {
		cp.selected = 0
		cp.list.Select(0)
	} else {
		cp.selected = -1
		cp.list.Select(-1)
	}
	cp.list.ScrollTo(0, ui.ListStart)
}

// openCompareBranchPicker opens the searchable local branch picker for comparing root (and
// optionally exact relative path rel) against the chosen branch.
func (a *App) openCompareBranchPicker(p *project, root, rel, session string, hasSession bool, branches []core.GitReference) {
	if p == nil || a.project != p || root == "" || len(branches) == 0 {
		return
	}
	if hasSession {
		current, ok := p.gitSession()
		if !ok || current != session {
			return
		}
	}
	cp := &p.comparePicker
	cp.close()
	cp.open = true
	cp.root = root
	cp.rel = rel
	cp.session = session
	cp.hasSession = hasSession
	cp.branches = slices.Clone(branches)
	cp.resetAllIndices()
}

func (a *App) compareBranchSessionValid(p *project) bool {
	if p == nil || a.project != p || !p.hasRepository() {
		return false
	}
	if p.comparePicker.hasSession {
		current, ok := p.gitSession()
		if !ok || current != p.comparePicker.session {
			return false
		}
	}
	return true
}

func (a *App) syncCompareBranchSearch(p *project) {
	cp := &p.comparePicker
	if !cp.open {
		return
	}
	trimmed := strings.TrimSpace(cp.query)
	if trimmed == cp.searched {
		return
	}
	cp.searched = trimmed
	cp.searchGen++
	if cp.cancel != nil {
		cp.cancel()
		cp.cancel = nil
	}
	cp.failure = ""
	if trimmed == "" {
		cp.loading = false
		cp.resetAllIndices()
		return
	}
	if a.kernel == nil {
		cp.loading = false
		cp.indices = nil
		cp.selected = -1
		cp.list.Select(-1)
		return
	}
	cp.loading = true
	cp.indices = nil
	cp.selected = -1
	cp.list.Select(-1)
	gen := cp.searchGen
	candidates := make([]core.RankCandidate, len(cp.branches))
	for i, r := range cp.branches {
		candidates[i] = core.RankCandidate{Name: r.ShortName, Path: r.FullName}
	}
	kernel := a.kernel
	cp.cancel = a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		indices, err := kernel.RankNames(ctx, trimmed, candidates)
		return func(a *App) {
			if a.project != p || !cp.open || cp.searchGen != gen {
				return
			}
			cp.loading, cp.cancel = false, nil
			if err != nil {
				// log-exempt: 用户取消：输入新查询或关闭分支选择器时取消旧查询。
				if !errors.Is(err, context.Canceled) {
					a.backgroundFailed("git_compare_branch_search", err)
					cp.failure = i18n.SharedFormat(a.language(), "desktop.contextMenu.branchSearchFailed", map[string]string{"reason": err.Error()})
				}
				return
			}
			filtered := make([]int, 0, len(indices))
			for _, idx := range indices {
				if idx >= 0 && idx < len(cp.branches) {
					filtered = append(filtered, idx)
				}
			}
			cp.indices = filtered
			if len(filtered) > 0 {
				cp.selected = 0
				cp.list.Select(0)
			} else {
				cp.selected = -1
				cp.list.Select(-1)
			}
			cp.list.ScrollTo(0, ui.ListStart)
		}
	})
}

func (a *App) confirmCompareBranchPicker(p *project) {
	if p == nil {
		return
	}
	cp := &p.comparePicker
	if !cp.open || cp.loading || p.log.comparing || cp.selected < 0 || cp.selected >= len(cp.indices) {
		return
	}
	if !a.compareBranchSessionValid(p) {
		cp.close()
		return
	}
	idx := cp.indices[cp.selected]
	if idx < 0 || idx >= len(cp.branches) {
		return
	}
	root, rel, ref := cp.root, cp.rel, cp.branches[idx]
	cp.close()
	if rel != "" {
		a.compareReferencesAt(p, root, ref, nil, rel)
		return
	}
	a.compareReferencesAt(p, root, ref, nil)
}

func (a *App) compareBranchPickerKey(p *project, event gfx.KeyEvent) gfx.EventResult {
	cp := &p.comparePicker
	if event.Release || event.Modifiers != 0 {
		return gfx.EventResult{}
	}
	if input := a.root.TextInput(app.TextInputContext{ID: cp.fieldID}); input != nil && input.Editor != nil && input.Editor.CompositionActive() {
		return gfx.EventResult{}
	}
	if cp.loading || len(cp.indices) == 0 {
		return gfx.EventResult{}
	}
	switch event.Key {
	case gfx.KeyUp:
		if cp.selected <= 0 {
			cp.selected = len(cp.indices) - 1
		} else {
			cp.selected--
		}
	case gfx.KeyDown:
		if cp.selected < 0 || cp.selected >= len(cp.indices)-1 {
			cp.selected = 0
		} else {
			cp.selected++
		}
	case gfx.KeyEnter:
		if !p.log.comparing {
			a.confirmCompareBranchPicker(p)
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	default:
		return gfx.EventResult{}
	}
	cp.list.Select(cp.selected)
	cp.list.ScrollIntoView(cp.selected)
	return gfx.EventResult{Handled: true, Repaint: true}
}
