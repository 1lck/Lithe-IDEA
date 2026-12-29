package workbench

import (
	"context"
	"runtime"
	"slices"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/actionicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"
)

var treeItemField = tree.ID(shellPage, "tree-item-name")

// newItemForm belongs to just one prompt. A closed prompt's late answer can
// never start a write, even if the next prompt uses exactly the same name.
type newItemForm struct {
	action   pluginservice.NewItem
	ref      pluginservice.ContextRef
	list     ui.ListState
	selected int
	cancel   context.CancelFunc
}

func (a *App) newItemsOf(p *project) []pluginservice.NewItem {
	if len(a.pluginNewItems) == 0 || p == nil || p.standalone || p.remote != nil || a.plugins == nil || a.plugins.Contexts == nil {
		return nil
	}
	if workspace, ok := a.plugins.Contexts.ByPath(p.root); !ok || !workspace.Trusted {
		return nil
	}
	return a.pluginNewItems
}

func (a *App) newItemMenu(p *project, sub *ui.MenuItems, folder *treeNode) {
	items := a.newItemsOf(p)
	for _, item := range items {
		entry := sub.Item(item.Title)
		switch {
		case item.Icon != nil && item.Icon.Host != "":
			entry.Icon(*pluginToolIcon(item.Icon.Host))
		case item.Asset.Path != "":
			if icon := a.pluginPackageIcon(item.PluginID, item.Asset); icon != nil {
				entry.Icon(*icon)
			}
		case item.Kind == "directory":
			entry.Icon(a.actionIcon(actionicons.NewFolder))
		}
		if entry.Clicked() {
			ui.After(func() { a.openNewItem(p, folder, item) })
		}
	}
	if len(items) > 0 {
		sub.Separator()
	}
}

func (a *App) openNewItem(p *project, folder *treeNode, item pluginservice.NewItem) {
	if p == nil || p != a.project || folder == nil || !folder.dir || a.plugins == nil || p.tree.prompt.busy {
		return
	}
	workspace, ok := a.plugins.Contexts.ByPath(p.root)
	if !ok || !workspace.Trusted {
		return
	}
	kind := treePromptNewFile
	if item.Kind == "directory" {
		kind = treePromptNewDirectory
	}
	a.openTreePrompt(p, kind, folder)
	form := &newItemForm{action: item, ref: workspace.ContextRef}
	if len(item.Variants) > 0 {
		form.list.Select(0)
	}
	p.tree.prompt.template = form
}

// A suggestion list consumes unmodified arrows while the text field keeps
// keyboard focus. Composition, selection and navigation still belong to the IME.
func (a *App) newItemKey(pr *treePrompt, event gfx.KeyEvent) gfx.EventResult {
	form := pr.template
	if form == nil || pr.busy || len(form.action.Variants) == 0 || event.Release || event.Modifiers != 0 || event.Target != treeItemField || (event.Key != gfx.KeyUp && event.Key != gfx.KeyDown) {
		return gfx.EventResult{}
	}
	if input := a.root.TextInput(app.TextInputContext{ID: treeItemField}); input != nil && input.Editor != nil {
		if _, composing := input.Editor.Composition(); composing {
			return gfx.EventResult{}
		}
	}
	if event.Key == gfx.KeyDown {
		form.selected = min(form.selected+1, len(form.action.Variants)-1)
	} else {
		form.selected = max(form.selected-1, 0)
	}
	form.list.Select(form.selected)
	form.list.ScrollIntoView(form.selected)
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (a *App) newItemVariants(p *project, pr *treePrompt) {
	form := pr.template
	variants := form.action.Variants
	if len(variants) == 0 {
		return
	}
	const rowHeight = 26
	picked, confirm := -1, false
	ui.Part("variants")
	ui.List(&form.list, len(variants), func(row ui.ListRow) {
		box := row.Element.FillWidth().Height(rowHeight).Radius(4).PadX(9).Items(ui.Center)
		if row.Index == form.selected {
			box.Background(a.colors.Selection)
		} else {
			box.Hover(ui.Look{}.Background(a.colors.Hover))
		}
		box.Children(func() { ui.Text(variants[row.Index].Title).Ellipsis().FillWidth() })
		if row.Element.DoubleClicked() {
			picked, confirm = row.Index, true
		} else if row.Element.Clicked() {
			picked = row.Index
		}
	}).Scrollbars().Label(form.action.Title).FillWidth().Height(float32(min(len(variants), 8) * rowHeight))
	if pr.busy {
		return
	}
	if picked < 0 && form.list.Changed() {
		picked = form.list.Selected()
	}
	if picked >= 0 && picked < len(variants) {
		form.selected = picked
		form.list.Select(picked)
		ui.Canvas().RequestFocus(treeItemField)
		if confirm {
			ui.After(func() {
				if pr.template == form {
					a.submitTreePrompt(p)
				}
			})
		}
	}
}

func (a *App) cancelTreePrompt(p *project) {
	pr := &p.tree.prompt
	if pr.busy && (pr.template == nil || pr.template.cancel == nil) {
		return
	}
	if pr.template != nil && pr.template.cancel != nil {
		pr.template.cancel()
	}
	*pr = treePrompt{}
}

// The nearest explicit source mark takes precedence over the provider's own
// inference. An unmarked folder gives the provider no source-root hint.
func markedSourceRoot(p *project, dir string) *string {
	for {
		switch p.indexing.presentation[dir].Role {
		case "sources", "tests", "generated":
			return &dir
		}
		if dir == "" {
			return nil
		}
		dir = treeParentPath(dir)
	}
}

func (a *App) currentNewItem(p *project, form *newItemForm) bool {
	items := a.newItemsOf(p)
	if !slices.ContainsFunc(items, func(item pluginservice.NewItem) bool {
		original := form.action
		return item.ID == original.ID && item.PluginID == original.PluginID && item.Version == original.Version && item.Package == original.Package && item.Kind == original.Kind && item.Function == original.Function
	}) {
		return false
	}
	workspace, ok := a.plugins.Contexts.ByPath(p.root)
	return ok && workspace.ContextRef == form.ref
}

func (a *App) planTreeItem(p *project, name string) {
	pr := &p.tree.prompt
	form := pr.template
	if !a.currentNewItem(p, form) {
		pr.err = i18n.Shared(a.language(), "desktop.newItem.unavailable")
		return
	}
	request := pluginservice.NewItemRequest{Directory: pr.node.path, SourceRoot: markedSourceRoot(p, pr.node.path), Name: name, Language: a.language().Code()}
	if len(form.action.Variants) > 0 {
		request.VariantID = form.action.Variants[form.selected].ID
	}
	plugins := a.plugins
	pr.busy, pr.err = true, ""
	form.cancel = a.background(p, 90*time.Second, func(ctx context.Context) func(*App) {
		proposal, err := plugins.ProposeNewItem(ctx, form.action, form.ref, request)
		return func(a *App) {
			if !pr.open || pr.template != form {
				return
			}
			form.cancel = nil
			pr.busy = false
			switch {
			case plugins != a.plugins || !a.currentNewItem(p, form):
				pr.err = i18n.Shared(a.language(), "desktop.newItem.unavailable")
			case err != nil:
				a.operationFailed("project_tree_create", documentLogError(err))
				pr.err = i18n.Shared(a.language(), "desktop.newItem.failed")
			case proposal.Error != "":
				pr.err = proposal.Error
			default:
				a.createLocalTreeItem(p, proposal.Path, proposal.Text)
			}
		}
	})
}

// A selected file offers the same destination as its containing folder.
func (t *fileTree) newItemFolder(n *treeNode) *treeNode {
	if n == nil || n.dir {
		return n
	}
	return t.find(treeFolderOf(n))
}

// The macOS default is shared with New Scratch in other contexts. If that
// binding changes, only use the alternate chord on the tree.
func (a *App) treeNewChord() (gfx.Modifiers, string) {
	if runtime.GOOS != "darwin" {
		return gfx.ModifierAlt, "insert"
	}
	scratch, ok := shortcuts.Find("editor.newScratch")
	primary, _ := keymap.Parse(gfx.ModifierMeta, "n")
	if ok && containsChord(a.settings.Keymap.Effective(scratch), primary) {
		return gfx.ModifierMeta, "n"
	}
	return gfx.ModifierControl, "enter"
}

// Element shortcuts win over window shortcuts only while a tree row has
// focus. The menu is closed if the folder disappears before the next frame.
func (a *App) treeNewShortcuts(p *project, box ui.Box) {
	t := &p.tree
	m := &t.newMenu
	if len(a.pluginNewItems) == 0 || p.standalone || p.remote != nil || p.safeMode() {
		m.open = false
		m.folder = nil
		return
	}
	mods, key := a.treeNewChord()
	pressed := box.Shortcut(mods, key)
	if mods == gfx.ModifierMeta && box.Shortcut(gfx.ModifierControl, "enter") {
		pressed = true
	}
	if pressed && len(a.newItemsOf(p)) > 0 {
		if folder := t.newItemFolder(t.selected); folder != nil {
			bounds, ok := ui.Canvas().HitBounds(ui.Canvas().Focused())
			if !ok {
				bounds = t.area
			}
			m.folder = folder
			m.at = gfx.Point{X: bounds.X + min(bounds.Width/2, 80), Y: bounds.Y + min(bounds.Height, 24)}
			m.open = true
		}
	}
	if !m.open {
		return
	}
	if m.folder == nil || t.newItemFolder(t.selected) != m.folder || t.find(m.folder.path) != m.folder || len(a.newItemsOf(p)) == 0 {
		m.open = false
		m.folder = nil
	}
}
