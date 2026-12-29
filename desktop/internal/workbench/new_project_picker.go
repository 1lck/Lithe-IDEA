package workbench

import (
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/ui"
)

// generatorBuilds is a segmented control in place of adjacent sidebar rows.
// The values are still the catalog keys: each variant owns its complete form,
// requirements, tools and creation plan. Search always exposes every row.
type generatorBuilds struct {
	keys    []string
	titles  map[string]string
	compact bool
}

func arrangeBuildChoices(projects []projectChoice) {
	// Only a single unambiguous language-only template can own the control.
	bases := map[string]*projectChoice{}
	for i := range projects {
		c := &projects[i]
		r := c.entry.Requirements
		if len(r) != 1 || r[0].LanguageID == "" {
			continue
		}
		lang := r[0].LanguageID
		if _, exists := bases[lang]; exists {
			bases[lang] = nil
		} else {
			bases[lang] = c
		}
	}
	for i := range projects {
		c := &projects[i]
		r := c.entry.Requirements
		if len(r) != 2 {
			continue
		}
		language, system := r[0], r[1]
		if language.LanguageID == "" {
			language, system = system, language
		}
		base := bases[language.LanguageID]
		if base == nil || system.BuildSystemID == "" {
			continue
		}
		if base.builds == nil {
			base.builds = &generatorBuilds{keys: []string{base.key}, titles: map[string]string{}, compact: true}
		}
		c.builds = base.builds
		c.builds.keys = append(c.builds.keys, c.key)
		c.builds.titles[c.key] = c.name
		c.builds.compact = c.builds.compact && len(c.name) <= 10
	}
}

// A grouped multi-select at the end of a generator gets the full width of
// the wizard. A preceding optional text input stays with the collection.
func (g *generatorForm) hasOptionPage() bool {
	if g == nil || len(g.fields) == 0 {
		return false
	}
	f := g.fields[len(g.fields)-1]
	return f.state.Visible && !f.decl.Advanced && f.decl.Type == fieldMultiSelect && (g.entry.Generator.OptionSource != nil ||
		slices.ContainsFunc(f.decl.Options, func(o core.ProjectGeneratorOption) bool { return o.Group != "" }) && len(f.decl.Options) > 6)
}

func (g *generatorForm) onOptionPage(f *formField) bool {
	if !g.hasOptionPage() {
		return false
	}
	last := len(g.fields) - 1
	if source := g.entry.Generator.OptionSource; source != nil {
		return f.decl.ID == source.Items || f.decl.ID == source.Selector
	}
	return f == g.fields[last] || (last > 0 && f == g.fields[last-1] && f.decl.Type == fieldText && f.decl.Optional && !f.decl.Advanced)
}

// Only the last page submits. Validation on a field there must not lock
// the user out of the page that can correct it.
func (g *generatorForm) canAdvance() bool {
	if !g.toolsLoaded || g.form == nil || g.formKey != g.currentKey || g.form.ProjectName.Problem != nil {
		return false
	}
	for _, f := range g.fields {
		if f.state.Visible && f.state.Problem != "" && !g.onOptionPage(f) {
			return false
		}
	}
	return true
}

type projectOptionPicker struct {
	search         string
	searchFx       *keyedEffect[[]int, searchRequest]
	matches        map[int]bool
	candidates     []core.RankCandidate
	list, selected ui.ListState
	collapsed      map[string]bool
}

func (a *App) newProjectOptionPage(language i18n.Language, g *generatorForm) {
	n := &a.newProject
	a.collectNewProjectCheck()
	a.collectNewProjectTools(g)
	a.applyNewProjectForm(g)
	if !g.hasOptionPage() {
		g.nextPage = false
		ui.Canvas().RequestFrame()
		return
	}
	a.collectGeneratorOptions(g)
	if g.picker == nil {
		g.picker = &projectOptionPicker{collapsed: map[string]bool{}}
	}
	if g.picker.searchFx == nil {
		g.picker.searchFx = newKeyedEffect(a.rankProjectChoices)
	}
	f := g.fields[len(g.fields)-1]
	ui.Part("generator-options")
	ui.Column().Fill().Pad(18).Gap(10).Children(func() {
		if last := len(g.fields) - 1; last > 0 {
			if prev := g.fields[last-1]; prev.state.Visible && g.onOptionPage(prev) {
				a.generatorField(language, g, prev, false)
			}
		}
		a.drawProjectOptions(language, g.picker, f)
		a.generatorOptionStatus(language, g)
		if f.state.Problem != "" {
			ui.Text(fieldProblemMessage(language, f.state.Problem)).Color(a.theme.Danger)
		}
		if g.entry.UsesNetwork {
			ui.Text(i18n.Shared(language, "desktop.newProject.usesNetwork")).FontSize(12).Muted()
		}
		if n.err != "" {
			ui.Paragraph(n.err, 3).Color(a.theme.Danger)
		}
	})
	a.declareNewProjectForm(g)
}

// Search uses the same cancellable Core ranker as the generator list.
// Membership changes only visibility. The form owns all checked values.
func (a *App) drawProjectOptions(language i18n.Language, p *projectOptionPicker, f *formField) {
	options := f.decl.Options
	search := i18n.Shared(language, "search.search")
	ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
		ui.Text(f.decl.Title).Bold()
		if f.decl.Description != "" {
			ui.Button(i18n.Shared(language, "native.moreInformation")).Icon(icons.Info).IconOnly().Ghost().Tooltip(f.decl.Description)
		}
		ui.Spacer()
		if ui.TextField(&p.search, search, search).Icon(icons.Search).Action(icons.X, i18n.Shared(language, "native.clearSearch")).Width(280).AutoFocus().ActionClicked() {
			p.search = ""
		}
	})
	query := strings.TrimSpace(p.search)
	if query == "" {
		p.matches = nil
	} else if len(query) > 4096 {
		p.matches = map[int]bool{}
	} else {
		if p.candidates == nil {
			p.candidates = make([]core.RankCandidate, len(options))
			for i, o := range options {
				p.candidates[i] = core.RankCandidate{Name: o.Title, Path: o.Value, Container: o.Group}
			}
		}
		p.searchFx.declare(query, searchRequest{query: query, candidates: p.candidates})
		if indices, err, ok := p.searchFx.take(); ok {
			if err != nil {
				a.operationFailed("new_project_search", documentLogError(err))
				p.matches = nil
			} else {
				p.matches = make(map[int]bool, len(indices))
				for _, index := range indices {
					p.matches[index] = true
				}
			}
		}
	}
	// Negative indices are headings, identified by their group's first
	// visible option. Keep checkbox identities stable across filtering.
	var rows, selected []int
	group := ""
	for i, o := range options {
		if *f.chosen[o.Value] {
			selected = append(selected, i)
		}
		if p.matches != nil && !p.matches[i] {
			continue
		}
		if o.Group != "" && group != o.Group {
			rows = append(rows, -1-i)
		}
		group = o.Group
		if query != "" || !p.collapsed[group] {
			rows = append(rows, i)
		}
	}
	p.list.Key = func(i int) int { return rows[i] + len(options) }
	p.list.Label = func(i int) string {
		if id := rows[i]; id < 0 {
			return options[-1-id].Group
		}
		return options[rows[i]].Title
	}
	p.selected.Key = func(i int) int { return selected[i] }
	p.selected.Label = func(i int) string { return options[selected[i]].Title }
	ui.Row().Fill().Gap(12).Children(func() {
		ui.Column().Grow(1).FillHeight().MinWidth(0).Border(1, a.colors.Line).Clip().Children(func() {
			if len(rows) == 0 {
				ui.Text(i18n.Shared(language, "native.noMatches")).Muted()
			}
			ui.List(&p.list, len(rows), func(row ui.ListRow) {
				id := rows[row.Index]
				box := row.Element.FillWidth().Height(28).Items(ui.Center).PadX(8)
				if row.Selected() {
					box.Background(a.colors.Selection)
				}
				box.Children(func() {
					if id < 0 {
						title := options[-1-id].Group
						arrow := icons.ChevronDown
						if query == "" && p.collapsed[title] {
							arrow = icons.ChevronRight
						}
						if query != "" {
							ui.Text(title).Bold()
							return
						}
						if ui.Button(title).Icon(arrow).Ghost().Small().Clicked() {
							p.collapsed[title] = !p.collapsed[title]
						}
						return
					}
					o := options[id]
					ui.Row().PadLeft(22).Children(func() {
						box := ui.Checkbox(f.chosen[o.Value], o.Title)
						if o.Description != "" {
							box.Tooltip(o.Description)
						}
					})
				})
			}).Scrollbars().Label(f.decl.Title).Fill()
		})
		label := i18n.Shared(language, "desktop.newProject.selected")
		ui.Column().Width(260).FillHeight().Border(1, a.colors.Line).Clip().Children(func() {
			ui.Row().FillWidth().Height(32).PadX(10).Items(ui.Center).Children(func() { ui.Text(label).Bold() })
			ui.Divider()
			ui.List(&p.selected, len(selected), func(row ui.ListRow) {
				opt := options[selected[row.Index]]
				row.Element.FillWidth().Height(28).PadX(8).Items(ui.Center).Children(func() {
					ui.Text(opt.Title).Ellipsis().Grow(1)
					ui.Part("remove")
					if ui.Button(i18n.SharedFormat(language, "desktop.newProject.removeOption", map[string]string{"name": opt.Title})).Icon(icons.X).Small().IconOnly().Ghost().Clicked() {
						*f.chosen[opt.Value] = false
					}
				})
			}).Scrollbars().Label(label).Fill()
		})
	})
}
