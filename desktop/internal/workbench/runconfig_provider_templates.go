package workbench

import (
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/ui"
)

// A provider's resolved project and target form a template. Keep the opaque
// reference in Core. If several modules offer the same kind, ask which module
// to use before opening its editor.
func (a *App) providerTemplateItems(menu *ui.MenuItems, p *project) {
	s := &p.runConfigs
	if len(s.presentations) == 0 {
		return
	}
	groups := map[string][]string{}
	var titles []string
	for i := range s.list {
		cfg := &s.list[i]
		info := s.presentations[cfg.ID].editor
		if info == nil || cfg.UserDefined() || !runConfigEditable(*cfg) || s.dialog.removed[cfg.ID] {
			continue
		}
		if len(groups[info.DisplayName]) == 0 {
			titles = append(titles, info.DisplayName)
		}
		groups[info.DisplayName] = append(groups[info.DisplayName], cfg.ID)
	}
	item := func(menu *ui.MenuItems, id, title string) {
		cfg := s.configuration(id)
		if cfg == nil {
			return
		}
		if menu.Item(title).Icon(a.providerIcon(p, cfg, icons.Wrench)).Clicked() {
			ui.After(func() { a.newProviderDraft(p, id) })
		}
	}
	for _, title := range titles {
		ids := groups[title]
		if len(ids) == 1 {
			item(menu, ids[0], title)
			continue
		}
		menu.Sub(title, func(sub *ui.MenuItems) {
			for _, id := range ids {
				if cfg := s.configuration(id); cfg != nil {
					name := cfg.Name
					if ref, ok := cfg.BuildReference(); ok && ref.Root != "" && ref.Root != "." && ref.Root != cfg.Name {
						name += " (" + ref.Root + ")"
					}
					item(sub, id, name)
				}
			}
		})
	}
	if len(titles) > 0 && len(s.types) > 0 {
		menu.Separator()
	}
}

func (a *App) newProviderDraft(p *project, id string) {
	if a.project != p {
		return
	}
	s, d := &p.runConfigs, &p.runConfigs.dialog
	cfg := s.configuration(id)
	if !d.open || d.saving || cfg == nil || s.presentations[id].editor == nil || !runConfigEditable(*cfg) || d.removed[id] {
		return
	}
	editor := a.openRunConfigEditor(p, id)
	if editor == nil {
		return
	}
	a.performed("run.configuration.new", surfaceButton)
	d.next++
	key := runConfigNewKey + strconv.Itoa(d.next)
	icon := a.providerIcon(p, cfg, icons.Wrench)
	group := runConfigDialogGroup{key: s.treeGroup(cfg), title: p.runConfigGroupTitle(a.language(), cfg), icon: icon, order: len(s.types) + 1}
	name := i18n.SharedFormat(a.language(), "desktop.runConfig.copyName", map[string]string{"name": cfg.Name})
	folder := p.runConfigDialogFolder(id)
	if d.node.folder != "" {
		folder = d.node.folder
	}
	draft := &runConfigDraft{key: key, copyOf: id, copyName: name, folder: folder, editor: editor, group: group, icon: icon}
	d.drafts[key] = draft
	d.added = append(d.added, key)
	delete(d.closed, runConfigDialogNode{group: group.key})
	delete(d.closed, runConfigDialogNode{group: group.key, folder: folder})
	d.selected, d.node, d.newMenu, d.failure, d.reveal = key, runConfigDialogNode{}, runConfigNewMenuClosed, "", true
	if folder != cfg.Folder {
		d.moveToFolder(key, folder)
	}
}
