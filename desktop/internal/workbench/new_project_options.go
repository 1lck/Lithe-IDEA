package workbench

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/projectgen"
	"github.com/vivaui/viva/ui"
)

// A catalog belongs to one generator form and the server the user selected.
// Returning to the first page retires the effect. Returning to the same
// server keeps the last good response, including manual refresh failures.
type generatorOptions struct {
	fx              *keyedEffect[*core.ProjectOptionSnapshot, optionRequest]
	server          string
	loading, failed bool
	revision        uint64
	snapshot        *core.ProjectOptionSnapshot
	removed         []string
}

type optionRequest struct {
	plugin    pluginservice.GeneratorPlugin
	generator string
	url       string
	source    core.ProjectOptionSource
	input     core.ProjectGeneratorFormInput
}

func (a *App) loadGeneratorOptions(ctx context.Context, req optionRequest) (*core.ProjectOptionSnapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	if a.plugins == nil || !req.plugin.Enabled {
		return nil, pluginservice.ErrBackendUnavailable
	}
	data, err := projectgen.ReadOptions(ctx, req.url, req.source.Accept)
	if err != nil {
		return nil, err
	}
	raw, err := a.plugins.DecodeGeneratorOptions(ctx, req.plugin, req.source.Function, data)
	if err != nil {
		return nil, err
	}
	snapshot := &core.ProjectOptionSnapshot{URL: req.url, Catalog: raw}
	req.input.Choices = snapshot
	// Only replace the packaged options after validating the complete list.
	// The form can still have ordinary validation problems for edited fields.
	validated, err := a.kernel.ProjectGeneratorFormOf(ctx, req.plugin.Manifest, req.generator, req.input)
	if err != nil {
		return nil, err
	}
	if validated.OptionURL != req.url || len(validated.ChoiceLists[req.source.Selector]) == 0 {
		return nil, errors.New("invalid generator option source")
	}
	return snapshot, nil
}

func (o *generatorOptions) formKey(key string) string {
	if o.revision == 0 {
		return key
	}
	return key + "\x00options-" + strconv.FormatUint(o.revision, 10)
}

func (o *generatorOptions) accept(server string, snapshot *core.ProjectOptionSnapshot) {
	o.loading, o.failed = false, snapshot == nil
	o.server = server
	o.fx = nil
	if snapshot != nil {
		o.snapshot = snapshot
		o.revision++
	}
}

func (a *App) collectGeneratorOptions(g *generatorForm) {
	src := g.entry.Generator.OptionSource
	if src == nil || g.form == nil || g.form.OptionURL == "" || a.newProject.busy {
		return
	}
	o := &g.options
	if !o.loading && (o.snapshot != nil || o.failed) {
		return
	}
	if o.fx == nil {
		o.fx = newKeyedEffect(a.loadGeneratorOptions)
		o.loading = true
		o.server = g.byID[src.URLField].text
	}
	o.fx.declare(g.form.OptionURL, optionRequest{
		plugin: g.plugin, generator: g.entry.Generator.ID, url: g.form.OptionURL,
		source: *src, input: g.input(a.newProject.name),
	})
	if snapshot, err, ok := o.fx.take(); ok {
		if err != nil {
			a.operationFailed("new_project_options", documentLogError(err))
		}
		o.accept(o.server, snapshot)
	}
}

func (g *generatorForm) resetOptionsIfServerChanged() {
	src := g.entry.Generator.OptionSource
	o := &g.options
	if src == nil || o.server == "" || o.server == g.byID[src.URLField].text {
		return
	}
	*o = generatorOptions{revision: o.revision + 1}
	for _, decl := range g.entry.Generator.Fields {
		f := g.byID[decl.ID]
		switch decl.ID {
		case src.Selector:
			*f = formField{decl: decl}
		case src.Items:
			g.replaceItems(f, decl.Options)
		}
	}
}

func (f *formField) setOptions(options []core.ProjectGeneratorOption) {
	f.decl.Options = options
	switch f.decl.Type {
	case fieldEnum:
		f.values = make([]string, 0, len(options))
		f.titles = make(map[string]string, len(options))
		for _, opt := range options {
			f.values = append(f.values, opt.Value)
			f.titles[opt.Value] = opt.Title
		}
	case fieldMultiSelect:
		old := f.chosen
		f.chosen = make(map[string]*bool, len(options))
		for _, opt := range options {
			box := old[opt.Value]
			if box == nil {
				box = new(bool)
			}
			f.chosen[opt.Value] = box
		}
	}
}

func (g *generatorForm) replaceItems(f *formField, options []core.ProjectGeneratorOption) {
	if slices.Equal(f.decl.Options, options) {
		return
	}
	previous, checked := f.decl.Options, f.chosen
	f.setOptions(options)
	g.options.removed = nil
	for _, item := range previous {
		if box := checked[item.Value]; box != nil && *box && f.chosen[item.Value] == nil {
			g.options.removed = append(g.options.removed, item.Title)
		}
	}
	// Search matches and list keys refer to indices in this exact list.
	if p := g.picker; p != nil {
		g.picker = &projectOptionPicker{search: p.search, collapsed: p.collapsed}
	}
}

func (g *generatorForm) setChoiceLists(lists map[string][]core.ProjectGeneratorOption) {
	source := g.entry.Generator.OptionSource
	if source == nil || len(lists) == 0 {
		return
	}
	selector := g.byID[source.Selector]
	if opts := lists[source.Selector]; len(opts) > 0 && !slices.Equal(selector.decl.Options, opts) {
		selector.decl.Type = fieldEnum
		selector.decl.Description = ""
		selector.setOptions(opts)
		if !slices.Contains(selector.values, selector.text) {
			selector.edited = false
			selector.shown = selector.text
		}
	}
	if options, ok := lists[source.Items]; ok {
		g.replaceItems(g.byID[source.Items], options)
	}
}

func (a *App) generatorOptionStatus(lang i18n.Language, g *generatorForm) {
	if g.entry.Generator.OptionSource == nil || g.form == nil || g.form.OptionURL == "" {
		return
	}
	o := &g.options
	address, err := url.Parse(g.form.OptionURL)
	if err != nil {
		return
	}
	var label string
	switch {
	case o.loading:
		label = i18n.SharedFormat(lang, "desktop.newProject.optionLoading", map[string]string{"server": address.Host})
	case o.failed && o.snapshot == nil:
		label = i18n.SharedFormat(lang, "desktop.newProject.optionFallback", map[string]string{"server": address.Host})
	case o.failed:
		label = i18n.SharedFormat(lang, "desktop.newProject.optionStale", map[string]string{"server": address.Host})
	default:
		items := g.byID[g.entry.Generator.OptionSource.Items]
		label = i18n.SharedFormat(lang, "desktop.newProject.optionLoaded", map[string]string{
			"server": address.Host, "count": strconv.Itoa(len(items.decl.Options)),
		})
	}
	ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
		ui.Text(label).Muted().Ellipsis().Grow(1)
		if ui.Button(i18n.Shared(lang, "desktop.newProject.optionRefresh")).Icon(icons.RefreshCw).Small().Ghost().Tooltip(g.form.OptionURL).Disabled(o.loading).Clicked() {
			o.loading = true
			ui.Canvas().RequestFrame()
		}
	})
	if len(o.removed) != 0 {
		message := i18n.SharedFormat(lang, "desktop.newProject.optionRemoved", map[string]string{"names": strings.Join(o.removed, ", ")})
		ui.Paragraph(message, 2)
	}
}
