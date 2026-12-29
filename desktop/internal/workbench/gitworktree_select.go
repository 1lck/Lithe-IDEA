package workbench

import (
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// Viva owns the gestures and range anchor. Keep row numbers only for the lifetime
// of one list projection; a refresh or filter remaps them by checkout path.
type worktreeChoice struct {
	chosen       ui.Selection
	summary      ui.ListState
	source       *core.GitWorktree
	query, focus string
	rows         []core.GitWorktree
	indices      []int
	removable    int
}

func (s *worktreeChoice) bind(a *App, p *project, list *ui.ListState) {
	w := &p.worktrees
	var source *core.GitWorktree
	if len(w.list) > 0 {
		source = &w.list[0]
	}
	query := a.worktreeView.search.Text()
	if list.Selection != nil && source == s.source && query == s.query && s.focus == w.selected {
		return
	}
	var keep map[string]bool
	if s.focus == w.selected && len(s.indices) > 1 {
		keep = make(map[string]bool, len(s.indices))
		for _, i := range s.indices {
			keep[s.rows[i].Path] = true
		}
	}
	s.source, s.query, s.focus = source, query, w.selected
	s.rows = a.shownWorktrees(p)
	list.Selection = &s.chosen
	s.chosen.Clear()
	at := -1
	for i := range s.rows {
		path := s.rows[i].Path
		if path == w.selected {
			at = i
		}
		if keep[path] || keep == nil && path == w.selected {
			s.chosen.Add(i)
		}
	}
	list.Select(at)
	s.collect()
}

// Selection.All does not promise list order. Keep one ordered index for both
// the virtualized summary and the clipboard, only rebuilding it on input.
func (s *worktreeChoice) collect() {
	s.indices = s.indices[:0]
	s.removable = 0
	for i := range s.rows {
		if s.chosen.Has(i) {
			s.indices = append(s.indices, i)
			if s.rows[i].Actions.Remove.Allowed {
				s.removable++
			}
		}
	}
	s.summary = ui.ListState{}
}

func (s *worktreeChoice) copyLabel(a *App) string {
	return i18n.SharedFormat(a.language(), "desktop.contextMenu.copyPaths", map[string]string{"count": strconv.Itoa(len(s.indices))})
}

func (a *App) copyChosenWorktrees(p *project) {
	s := &a.worktreeView.choice
	lines := make([]string, 0, len(s.indices))
	for _, i := range s.indices {
		lines = append(lines, p.remoteHostPath(s.rows[i].Path))
	}
	a.copyMenuText(strings.Join(lines, "\n"))
}
