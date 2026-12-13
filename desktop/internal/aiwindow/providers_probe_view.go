package aiwindow

import (
	"slices"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/rowkey"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The heights of the lists of the provider dialog, which scroll past them.
const (
	presetListHeight  = 380
	probedModelHeight = 168
)

// presetKinds are the kinds of preset in the order the list shows them; a preset of a kind the
// window does not know, or of none, comes after them.
var presetKinds = []string{agents.PresetVendor, agents.PresetRelay, agents.PresetLocal}

// presetList offers the presets the agent's plugin lists to start a new provider from, grouped by
// kind in the plugin's order, and after them a provider the user describes. Presets of no kind,
// such as one for each protocol the agent speaks, are one list without a heading.
func (w *window) presetList(owner agents.ProvidersAgent) {
	p := &w.pal
	m := w.model
	ui.Column().FillWidth().Gap(10).Children(func() {
		ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.providers.preset.note")).FontSize(12).Color(p.fg2).LineHeight(17).FillWidth()
		ui.Part("list")
		ui.Scroll().Scrollbars().FillWidth().MaxHeight(presetListHeight).Radius(8).Border(1, p.line).Children(func() {
			ui.Column().FillWidth().Pad(4).Gap(1).Children(func() {
				// The plugin names the presets; an ID it gives twice must not make two rows of one key.
				var keys rowkey.Keys
				headings := presetHeadings(owner.Presets)
				for _, kind := range append(slices.Clone(presetKinds), "") {
					first := true
					for _, preset := range owner.Presets {
						if presetKind(preset) != kind {
							continue
						}
						if first && headings {
							ui.Key("kind:" + kind)
							ui.Row().FillWidth().PadSides(6, 8, 2, 8).Children(func() {
								ui.Text(w.presetKindText(kind)).FontSize(11).Weight(gfx.WeightMedium).Color(p.faint)
							})
						}
						first = false
						id := preset.ID
						ui.Key(keys.Next(id))
						if w.presetRow(preset) {
							ui.After(func() { m.choosePreset(id) })
						}
					}
				}
			})
		})
		ui.Part("custom")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.providers.preset.custom"), icons.Plus, buttonGhost, false) {
			ui.After(func() { m.choosePreset("") })
		}
	})
}

// presetHeadings reports whether the list files presets under headings: only when one of them is
// of a kind the window knows, so a list of presets of no kind gets no lone "Other" heading.
func presetHeadings(presets []agents.ProviderPreset) bool {
	return slices.ContainsFunc(presets, func(preset agents.ProviderPreset) bool { return presetKind(preset) != "" })
}

// presetKind is the kind the list files a preset under: its own when the window knows it, none
// otherwise.
func presetKind(preset agents.ProviderPreset) string {
	if slices.Contains(presetKinds, preset.Kind) {
		return preset.Kind
	}
	return ""
}

// presetKindText names a kind of preset.
func (w *window) presetKindText(kind string) string {
	switch kind {
	case agents.PresetVendor:
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.preset.kind.vendor")
	case agents.PresetRelay:
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.preset.kind.relay")
	case agents.PresetLocal:
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.preset.kind.local")
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.providers.preset.kind.other")
}

// presetRow is one preset of the list: its name, what the plugin says of it and where it is
// reached. It reports a click.
func (w *window) presetRow(preset agents.ProviderPreset) bool {
	p := &w.pal
	name := preset.Name
	if name == "" {
		name = preset.ID
	}
	row := ui.ButtonBase(name).FillWidth().Shrink(0).PadSides(6, 8, 6, 8).Gap(10).Radius(6).Items(ui.Center).
		Hover(ui.Look{}.Background(p.pill)).Pressed(ui.Look{}.Background(p.pillHover)).Focus(w.focusRing())
	row.Children(func() {
		ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(name).FontSize(12.5).Weight(gfx.WeightMedium).Color(p.fg).Ellipsis()
			if preset.Description != "" {
				ui.Text(preset.Description).FontSize(11.5).Color(p.muted).Ellipsis()
			}
		})
		if preset.BaseURL == "" {
			// Words, not an address: the monospaced face is for what the user would type.
			ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.providers.preset.ownAddress")).FontSize(11).Color(p.faint).Shrink(0)
			return
		}
		ui.Text(preset.BaseURL).FontSize(11).Mono().Color(p.faint).Ellipsis().Shrink(1).MinWidth(0).MaxWidth(220)
	})
	return row.Clicked()
}

// presetNote says, over the fields of a new provider, which preset filled them in, with the way
// back to the presets and, when the preset names one, the page where the user makes a key. The
// page opens in the browser on the click and never by itself.
func (w *window) presetNote(d *providerDialog) {
	p := &w.pal
	m := w.model
	preset, chosen := m.presetOf(d.agent, d.preset)
	text := i18n.Shared(w.lang, "desktop.aiWindow.providers.preset.none")
	if chosen {
		text = i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.preset.from", map[string]string{"name": preset.Name})
	}
	ui.Column().FillWidth().PadSides(8, 8, 8, 12).Gap(4).Radius(10).Background(p.card2).Children(func() {
		ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
			ui.Text(text).FontSize(12).Color(p.fg).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
			ui.Part("keys")
			if chosen && preset.KeysURL != "" && m.opts.OpenURL != nil && strings.HasPrefix(preset.KeysURL, "https://") &&
				w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.providers.preset.keys"), icons.ExternalLink, buttonGhost, false) {
				address := preset.KeysURL
				ui.After(func() { m.openLink(address) })
			}
			ui.Part("change")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.providers.preset.change"), gfx.Icon{}, buttonGhost, false) {
				ui.After(m.choosePresets)
			}
		})
		if chosen && preset.Description != "" {
			ui.Wrap(preset.Description).FontSize(11.5).Color(p.muted).LineHeight(16).FillWidth()
		}
		if chosen && preset.KeyOptional {
			ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.providers.preset.keyOptional")).FontSize(11.5).Color(p.muted).LineHeight(16).FillWidth()
		}
	})
}

// providerHeadersField edits the request headers of a provider whose plugin saves them: a name
// and a value on each line. A value is typed as a password and never shown; a header the provider
// has says in its blank field where its value comes from, and leaving the field blank keeps it.
func (w *window) providerHeadersField(d *providerDialog) {
	p := &w.pal
	label := i18n.Shared(w.lang, "desktop.aiWindow.providers.headersField")
	nameLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.servers.headerName")
	valueLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.servers.variableValue")
	ui.Column().FillWidth().Gap(5).Children(func() {
		ui.Row().FillWidth().Gap(4).Items(ui.Center).Children(func() {
			ui.Text(label).FontSize(11.5).Weight(gfx.WeightMedium).Color(p.fg2)
			ui.Part("help")
			w.infoButton(i18n.Shared(w.lang, "desktop.aiWindow.providers.headersHelp"))
			ui.Spacer()
			ui.Part("add")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.servers.addHeader"), icons.Plus, buttonGhost, len(d.headers) >= maxProviderHeaders) {
				ui.After(func() { d.headers = append(d.headers, variableDraft{}) })
			}
		})
		if len(d.headers) == 0 {
			ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.providers.noHeaders")).FontSize(12).Color(p.faint)
			return
		}
		for i := range d.headers {
			header := &d.headers[i]
			ui.KeyInt(i)
			ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
				ui.Part("name")
				ui.TextField(&header.name, nameLabel, nameLabel).Width(170).Shrink(0).Mono()
				placeholder := valueLabel
				if held, ok := d.held[strings.ToLower(strings.TrimSpace(header.name))]; ok {
					switch {
					case held.variable != "":
						placeholder = i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.headerFromVariable", map[string]string{"variable": held.variable})
					case held.valueSet:
						placeholder = i18n.Shared(w.lang, "desktop.aiWindow.library.servers.valueKept")
					}
				}
				ui.Part("value")
				ui.TextField(&header.value, valueLabel, placeholder).Secure().Grow(1).MinWidth(0)
				at := i
				ui.Part("remove")
				if w.iconButton(icons.X, i18n.Shared(w.lang, "desktop.aiWindow.providers.removeHeader"), false) {
					ui.After(func() { d.headers = slices.Delete(d.headers, at, at+1) })
				}
			})
		}
	})
}

// probeSection has the buttons of the probes the agent's plugin declares, and under them how the
// latest one went: a line of the host's own words for the result, and the models a list found. A
// model of the list fills in the dialog's model field when it has one.
func (w *window) probeSection(owner agents.ProvidersAgent, d *providerDialog) {
	fetch, test := owner.CanProbe(agents.ProbeFetchModels), owner.CanProbe(agents.ProbeTestConnection)
	if !fetch && !test {
		return
	}
	p := &w.pal
	m := w.model
	probe := &d.probe
	running := probe.running != ""
	ui.Column().FillWidth().Gap(8).Children(func() {
		ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
			ui.Part("test")
			if test && w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.providers.probe.test"), icons.Zap, buttonGhost, running) {
				ui.After(func() { m.probeProvider(agents.ProbeTestConnection) })
			}
			ui.Part("fetch")
			if fetch && w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.providers.probe.fetch"), icons.Download, buttonGhost, running) {
				ui.After(func() { m.probeProvider(agents.ProbeFetchModels) })
			}
			ui.Part("help")
			w.infoButton(i18n.Shared(w.lang, "desktop.aiWindow.providers.probe.help"))
		})
		switch {
		case running:
			ui.Part("running")
			ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Spinner().Size(14, 14)
				text := i18n.Shared(w.lang, "desktop.aiWindow.providers.probe.testing")
				if probe.running == agents.ProbeFetchModels {
					text = i18n.Shared(w.lang, "desktop.aiWindow.providers.probe.fetching")
				}
				ui.Text(text).FontSize(12).Color(p.muted)
			})
		case probe.err != "":
			ui.Part("refused")
			w.probeLine(false, w.failureText(probe.err))
		case probe.result != nil:
			result := *probe.result
			ok := result.Category == agents.ProbeOK
			ui.Part("result")
			w.probeLine(ok, probeResultText(w.lang, result))
			if ok && probe.kind == agents.ProbeFetchModels {
				ui.Part("models")
				w.probedModels(d)
			}
		}
	})
}

// probeLine is how a probe went, on one line: a mark for whether it went well, and the words.
func (w *window) probeLine(ok bool, text string) {
	p := &w.pal
	icon, color, background := icons.CircleAlert, p.red, p.redSoft
	if ok {
		icon, color, background = icons.CircleCheck, p.green, p.card2
	}
	ui.Row().FillWidth().PadSides(8, 8, 8, 12).Gap(8).Radius(10).Background(background).Items(ui.Center).Children(func() {
		ui.Icon(icon).Size(14, 14).Color(color).Shrink(0)
		ui.Wrap(text).FontSize(12).Color(p.fg).LineHeight(17).Grow(1).Shrink(1).MinWidth(0)
	})
}

// probedModels lists the models the provider serves, as the latest probe found them. In a dialog
// with a model field a click puts the model there; elsewhere the list is only to read.
func (w *window) probedModels(d *providerDialog) {
	p := &w.pal
	models := d.probe.models
	ui.Column().FillWidth().Gap(6).Children(func() {
		note := i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.probe.models", map[string]string{"count": strconv.Itoa(len(models))})
		if d.keptByLithe && len(models) > 0 {
			note += i18n.Shared(w.lang, "desktop.aiWindow.providers.probe.modelsPick")
		}
		ui.Wrap(note).FontSize(11.5).Color(p.muted).LineHeight(16).FillWidth()
		if len(models) == 0 {
			return
		}
		ui.Part("list")
		ui.Scroll().Scrollbars().FillWidth().MaxHeight(probedModelHeight).Radius(8).Border(1, p.line).Children(func() {
			ui.Column().FillWidth().Pad(4).Gap(1).Children(func() {
				var keys rowkey.Keys
				for _, model := range models {
					id := model.ID
					note := ""
					if model.ContextWindow > 0 {
						note = i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.probe.context", map[string]string{"tokens": w.tokensText(uint64(model.ContextWindow))})
					}
					label := id
					if model.Name != "" && model.Name != id {
						label = model.Name + "  " + id
					}
					if !d.keptByLithe {
						ui.Key(keys.Next(id))
						ui.Row().FillWidth().Height(26).Shrink(0).PadX(8).Gap(8).Items(ui.Center).Children(func() {
							ui.Text(label).FontSize(12).Mono().Color(p.fg).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
							if note != "" {
								ui.Text(note).FontSize(11).Color(p.faint).Shrink(0)
							}
						})
						continue
					}
					ui.Key(keys.Next(id))
					if w.menuRow(label, strings.TrimSpace(d.model) == id, nil, note) {
						ui.After(func() { d.model = id })
					}
				}
			})
		})
	})
}
