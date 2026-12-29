package workbench

import (
	"context"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/fileicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/treelist"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// Project views are siblings of the workspace root in the same virtual list.
// They share the tree’s monotonic ID allocator, but never have a path and
// cannot become a filesystem batch target or a drag source.
type projectViews struct {
	scratch                  *scratchTree
	lang                     i18n.Language
	catalog                  *projectViewCatalog
	roots                    []projectViewRoot
	rows                     []projectViewRow
	selected, selectionIndex int
	reveal                   string
	dirty                    bool
}

type projectViewCatalog struct{ windows []pluginservice.ToolWindow }

type projectViewRoot struct {
	window           *pluginservice.ToolWindow
	expanded, failed bool
	session          *pluginview.Session
	node             *pluginview.Node
	first            int
}

type projectViewRow struct {
	scratch                 scratchRow
	ref                     string
	root                    *projectViewRoot
	item                    *pluginview.Item
	key, depth              int
	label, detail           string
	branch, expanded, retry bool
}

func (a *App) setProjectViews(windows []pluginservice.ToolWindow) {
	var views []pluginservice.ToolWindow
	for _, window := range windows {
		if window.Placement == "project" && window.View != "" {
			views = append(views, window)
		}
	}
	if a.projectCatalog != nil && slices.EqualFunc(a.projectCatalog.windows, views, func(l, r pluginservice.ToolWindow) bool { return sameToolWindow(&l, &r) }) {
		return
	}
	a.projectCatalog = nil
	if len(views) > 0 {
		a.projectCatalog = &projectViewCatalog{windows: views}
	}
}

func (a *App) projectViewByID(id string) *pluginservice.ToolWindow {
	if a.projectCatalog != nil {
		for i := range a.projectCatalog.windows {
			if w := &a.projectCatalog.windows[i]; w.ID == id {
				return w
			}
		}
	}
	return nil
}

func (a *App) projectViewCatalogFor(p *project) *projectViewCatalog {
	if a.projectCatalog == nil || a.plugins == nil || p == nil || p.standalone || p.remote != nil || p.safeMode() {
		return nil
	}
	return a.projectCatalog
}

func (a *App) showProjectRoot(id string) bool {
	p := a.project
	if a.projectViewCatalogFor(p) == nil || a.projectViewByID(id) == nil {
		return false
	}
	p.tree.views.reveal = id
	a.openToolWindow(itemProject)
	a.invalidator.Invalidate()
	return true
}

func (v *projectViews) bind(catalog *projectViewCatalog, scratches bool, lang i18n.Language) {
	if v.lang != lang {
		v.lang, v.dirty = lang, true
	}
	if (v.scratch != nil) != scratches {
		v.scratch = nil
		if scratches {
			v.scratch = &scratchTree{}
		}
		v.dirty = true
	}
	if v.catalog == catalog {
		return
	}
	v.catalog, v.roots, v.dirty = catalog, nil, true
	if catalog != nil {
		for i := range catalog.windows {
			v.roots = append(v.roots, projectViewRoot{window: &catalog.windows[i]})
		}
	}
}

// The user can expand this root before opening an editor. Start the language
// server on the window thread and wait here, outside the view call deadline.
func (a *App) prepareProjectView(ctx context.Context, p *project, w *pluginservice.ToolWindow) error {
	started := make(chan bool, 1)
	a.post(func(a *App) {
		if ctx.Err() != nil || a.project != p || a.projectViewCatalogFor(p) == nil {
			started <- false
			return
		}
		if current := a.projectViewByID(w.ID); current == nil || !sameToolWindow(current, w) {
			started <- false
			return
		}
		a.startPluginServerExplicit(w.LanguageID)
		started <- true
	})
	select {
	case <-ctx.Done():
		return ctx.Err()
	case ok := <-started:
		if !ok {
			return pluginservice.ErrContextExpired
		}
	}
	_, err := a.waitReadyPluginServer(ctx, p, w.PluginID, w.LanguageID)
	return err
}

// Only expanded views have a session. The same lifecycle as a tool window
// cancels work when a root, Project or the workspace closes.
func (a *App) syncProjectViews(p *project) {
	t := &p.tree
	v := &t.views
	v.bind(a.projectViewCatalogFor(p), a.recovery != nil && !p.standalone && p.remote == nil && !p.safeMode(), a.language())
	if v.catalog == nil && !v.dirty {
		return
	}
	for i := range v.roots {
		root := &v.roots[i]
		if root.window.ID == v.reveal {
			root.expanded, v.dirty = true, true
		}
		if !root.expanded {
			root.session, root.node, root.failed = nil, nil, false
			continue
		}
		view := a.pluginView(p, root.window)
		view.shown = true
		s := view.session
		s.Open()
		s.Measured(max(1, t.area.Width))
		if wait := s.Take(); wait > 0 {
			ui.Canvas().RequestFrameIn(wait)
		}
		var n *pluginview.Node
		if nodes := s.View(); len(nodes) == 1 && nodes[0].Type == "tree" {
			n = &nodes[0]
		}
		failed := s.Err() != nil
		if root.session != s || root.node != n || root.failed != failed {
			root.session, root.node, root.failed = s, n, failed
			v.dirty = true
		}
	}
	if v.dirty {
		v.rebuild(&t.next, p.build.runs)
		t.measureDirty = true
	}
	_, last := t.view.Visible()
	for i := range v.roots {
		root := &v.roots[i]
		first := len(t.rows) + root.first
		if root.window.ID == v.reveal {
			t.selectProjectView(v.rows[root.first].key)
			t.view.ScrollTo(first, ui.ListCenter)
			ui.Canvas().RequestFrame()
		}
		if root.node != nil && root.node.Cursor != "" && last > first {
			ui.Part(root.window.ID)
			root.session.PageTree(root.node, last-first-1)
		}
	}
	v.reveal = ""
}

func (v *projectViews) rebuild(next *int, runs []*runEntry) {
	lang := v.lang
	// Retain only keys still displayed. A long sequence of replacement pages
	// must not accumulate the IDs of every item ever seen in the workspace.
	type key struct {
		view, item string
		scratch    scratchRow
	}
	old := make(map[key]int, len(v.rows))
	identity := func(r projectViewRow) key {
		if r.scratch != 0 {
			return key{scratch: r.scratch, item: r.ref}
		}
		k := key{view: r.root.window.ID}
		if r.item != nil {
			k.item = r.item.ID
		} else if r.depth > 0 {
			k.item = "\x00"
		}
		return k
	}
	for _, r := range v.rows {
		old[identity(r)] = r.key
	}
	clear(v.rows)
	v.rows = v.rows[:0]
	v.selectionIndex = -1
	add := func(row projectViewRow) {
		row.key = old[identity(row)]
		if row.key == 0 {
			*next++
			row.key = *next
		}
		if row.key == v.selected {
			v.selectionIndex = len(v.rows)
		}
		v.rows = append(v.rows, row)
	}
	for i := range v.roots {
		r := &v.roots[i]
		r.first = len(v.rows)
		add(projectViewRow{root: r, label: r.window.Title, branch: true, expanded: r.expanded})
		if !r.expanded {
			continue
		}
		if r.failed {
			add(projectViewRow{root: r, depth: 1, label: i18n.Shared(lang, "ui.retry"), retry: true})
		} else if r.node == nil {
			add(projectViewRow{root: r, depth: 1, label: i18n.Shared(lang, "native.loading")})
		}
		if r.node != nil {
			r.session.TreeRows(r.node, func(item *pluginview.Item, depth int, expanded bool) {
				add(projectViewRow{root: r, item: item, label: item.Label, detail: item.Detail, depth: depth + 1,
					branch: item.HasChildren || len(item.Children) > 0, expanded: expanded})
			})
		}
	}
	if v.scratch != nil {
		v.scratch.appendRows(lang, runs, add)
	}
	if v.selectionIndex < 0 {
		v.selected = 0
	}
	v.dirty = false
}

func (t *fileTree) selectProjectView(key int) {
	t.selected, t.marked, t.targets, t.anchor = nil, nil, nil, ""
	t.views.selected = key
	t.views.selectionIndex = slices.IndexFunc(t.views.rows, func(r projectViewRow) bool { return r.key == key })
}

func (a *App) chooseProjectRow(p *project, index int, disclosure, clicked, repeated bool) {
	t := &p.tree
	v := &t.views
	i := index - len(t.rows)
	if i < 0 || i >= len(v.rows) {
		return
	}
	row := v.rows[i]
	ui.Canvas().RequestFocus(t.view.RowID(index))
	ui.After(func() {
		if a.project != p || v.catalog != a.projectViewCatalogFor(p) {
			return
		}
		t.selectProjectView(row.key)
		if row.scratch != 0 {
			a.chooseScratchRow(p, row, disclosure, clicked, repeated)
			return
		}
		r := row.root
		switch {
		case row.retry:
			r.session.Retry()
		case row.depth == 0:
			if !repeated || disclosure {
				r.expanded = !r.expanded
				v.dirty = true
			}
		case row.item != nil:
			toggle := row.branch && (disclosure || !repeated)
			activate := !disclosure && (!clicked || repeated)
			r.session.ChooseTreeItem(r.node, row.item, toggle, !disclosure, activate)
			if toggle {
				v.dirty = true
			}
			if activate && row.item.ContentURI != "" {
				a.openReadOnlyContent(p, r.window, row.item.ContentURI, 0, 0, false, "")
			}
		}
	})
}

func (a *App) drawProjectViewRow(t *fileTree, i int) {
	row := t.views.rows[i-len(t.rows)]
	content := func() {
		icon, tint := fileicons.ForDirectory("", a.colors.Dark), a.colors.Text
		switch {
		case row.scratch != 0:
			icon = row.scratch.icon(icon)
		case row.item != nil:
			if itemIcon, ok := pluginview.HostIcon(row.item.Icon); ok {
				icon = itemIcon
			}
			switch row.item.Icon {
			case "class":
				if class, ok := fileicons.ForSymbolKind(5, a.colors.Dark); ok {
					icon = class
				}
			case "package":
				icon = fileicons.ForSourceDirectory(row.label, a.colors.Dark)
			case "source":
				icon = fileicons.ForFile(row.label, a.colors.Dark)
			}
		case row.retry:
			icon, _ = pluginview.HostIcon("refresh")
		case row.depth == 0:
			if custom := a.pluginPackageIcon(row.root.window.PluginID, row.root.window.Icon); custom != nil {
				icon = *custom
			} else if host, ok := pluginview.HostIcon(row.root.window.IconHost); ok {
				icon = host
			}
		default:
			tint = a.colors.Subtle
		}
		ui.Icon(icon).Size(treelist.Icon, treelist.Icon).Shrink(0).Color(tint)
		ui.Text(row.label).FontSize(treeFontSize).Shrink(0).Color(tint)
		if row.detail != "" {
			ui.Text(row.detail).FontSize(treeFontSize).Shrink(0).Color(a.colors.Subtle)
		}
	}
	if row.branch {
		content()
		return
	}
	ui.Row().Shrink(0).Items(ui.Center).Gap(ui.PageTheme().Metrics.GapItem).PadLeft(treeChevron).Children(content)
}

func (v *projectViews) measure(canvas *gfx.Canvas, font float32) float32 {
	var width float32
	for _, row := range v.rows {
		w := float32(row.depth*treelist.Indent) + treeChevron + treelist.Icon + treelist.Gap + canvas.TextWidthWeight(row.label, font, gfx.WeightRegular) + treelist.Trailing
		if row.detail != "" {
			w += treelist.Gap + canvas.TextWidthWeight(row.detail, font, gfx.WeightRegular)
		}
		width = max(width, w)
	}
	return width
}
