package settingswindow

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// generationPage is the Generation page: the provider and output choice of commit message
// generation and inline edits, the instructions handed to a commit message generation, and the
// provider each source reads from its configuration.
func (w *window) generationPage() {
	w.pageScroll(pageAIGeneration, func() { w.generationCard() })
}

// generationCard is the Generation page's one card.
func (w *window) generationCard() {
	s := w.generation
	s.beginProviders(false)
	current := w.sess.values.AIGeneration
	// The instructions text is brought up to date before the text area is declared, because
	// declaring it is what shows the text; opening the page only reads, so nothing is saved.
	draft := &s.draft
	draft.sync(current.CustomInstructions)
	s.mu.Lock()
	st := s.read
	s.mu.Unlock()
	lang := w.marketLanguage()
	w.card(i18n.Shared(lang, "desktop.settings.aiGeneration.title"), i18n.Shared(lang, "desktop.settings.aiGeneration.help"), func() {
		ui.Column().FillWidth().Gap(10).Children(func() {
			source := s.syncSource(current.Provider)
			sourceChanged := false
			ui.Part("genSourceRow")
			w.settingsRow(
				i18n.Shared(lang, "desktop.settings.aiGeneration.source"),
				i18n.Shared(lang, "desktop.settings.aiGeneration.sourceHelp"),
				func() {
					ui.Key("genSource")
					sourceChanged = ui.Choice(&source, generationSourceChoices[:], func(choice string) string {
						return w.generationSourceChoiceLabel(choice)
					}).Grow(1).MaxWidth(320).Changed()
				},
			)
			if sourceChanged {
				s.source = source
			}

			provider := current.Provider
			model := current.Model
			providerChanged := false
			modelChanged := false

			if source == generationSourceGlobal {
				ui.Part("genGlobalSection")
				ui.Column().FillWidth().Gap(8).Children(func() {
					if sourceChanged {
						if first, ok := firstUsableGlobalProvider(st.global); ok {
							provider = GlobalProviderPrefix + first.ID
							model = ""
							providerChanged = true
						}
					}
					if st.loading && !st.loaded {
						ui.Text(i18n.Shared(lang, "desktop.settings.aiGeneration.loading")).FontSize(12).Color(w.pal.muted)
					}
					globalChoices := generationGlobalProviderOptions(provider, st.global)
					if len(globalChoices) > 0 {
						pickerChoices := globalChoices
						if !generationHasChoice(globalChoices, provider) {
							pickerChoices = append([]string{""}, globalChoices...)
							provider = ""
						}
						ui.Part("genGlobalProviderRow")
						w.settingsRow(i18n.Shared(lang, "desktop.settings.aiGeneration.provider"), "", func() {
							ui.Key("genGlobalProvider")
							if ui.Select(&provider, pickerChoices, func(choice string) string {
								return w.generationGlobalProviderLabel(choice, st.global)
							}).Grow(1).MaxWidth(320).Label(i18n.Shared(lang, "desktop.settings.aiGeneration.provider")).Height(28).Changed() {
								providerChanged = true
								model = ""
							}
						})
						if g, ok := generationGlobalProvider(provider, st.global); ok {
							models := generationModelOptions(model, g)
							ui.Part("genModelRow")
							w.settingsRow(i18n.Shared(lang, "desktop.settings.aiGeneration.model"), "", func() {
								ui.Key("genModel")
								modelChanged = ui.Select(&model, models, func(id string) string {
									return w.generationModelLabel(id, g)
								}).Grow(1).MaxWidth(320).Label(i18n.Shared(lang, "desktop.settings.aiGeneration.model")).Height(28).Changed()
							})
						}
					}
					w.generationGlobalManage(st)
				})
			} else {
				ui.Part("genCLISection")
				ui.Column().FillWidth().Gap(8).Children(func() {
					if sourceChanged {
						if _, wasGlobal := GlobalProviderID(provider); wasGlobal {
							provider = ""
							model = ""
							providerChanged = true
						}
					}
					cliProvider := provider
					if !generationHasChoice(generationProviderChoices[:], cliProvider) {
						cliProvider = ""
					}
					ui.Part("genCLIProviderRow")
					w.settingsRow(i18n.Shared(lang, "desktop.settings.aiGeneration.provider"), "", func() {
						ui.Key("genProvider")
						if ui.Select(&cliProvider, generationProviderChoices[:], func(choice string) string {
							return w.generationProviderLabel(choice, st.global)
						}).Grow(1).MaxWidth(320).Label(i18n.Shared(lang, "desktop.settings.aiGeneration.provider")).Height(28).Changed() {
							provider = cliProvider
							model = ""
							providerChanged = true
						}
					})
					if st.loading && !st.loaded {
						ui.Text(i18n.Shared(lang, "desktop.settings.aiGeneration.loading")).FontSize(12).Color(w.pal.muted)
					}
					for _, cliSource := range []string{"codex", "claude"} {
						ui.Wrap(w.generationSourceLine(lang, cliSource, st.providers, st.loaded)).FontSize(12).Color(w.pal.muted)
					}
				})
			}

			language := generationIndex(generationLanguageChoices[:], current.Language)
			languages := []int{0, 1, 2}
			languageChanged := false
			ui.Part("genLanguageRow")
			w.settingsRow(i18n.Shared(lang, "desktop.settings.aiGeneration.language"), "", func() {
				ui.Key("genLanguage")
				languageChanged = ui.Select(&language, languages, func(i int) string { return w.generationLanguageLabel(i) }).
					Grow(1).MaxWidth(320).Label(i18n.Shared(lang, "desktop.settings.aiGeneration.language")).Height(28).Changed()
			})
			body := current.IncludeBody
			ui.Key("genBody")
			bodyChanged := ui.Switch(&body, i18n.Shared(lang, "desktop.settings.aiGeneration.includeBody")).Changed()
			// The text area is declared in every paint, before anything decides to save, so
			// it is drawn whether or not a choice changed.
			instructionsChanged := w.generationInstructionsField(draft)
			if !providerChanged && !modelChanged && !languageChanged && !bodyChanged && !instructionsChanged {
				return
			}
			// One value carries every choice, the instructions as typed included, so a
			// choice and an edit delivered in the same paint do not undo each other.
			next := current
			if providerChanged {
				next.Provider = provider
				next.Model = model
			} else if modelChanged {
				next.Model = model
			}
			next.Language = generationLanguageChoices[language]
			next.IncludeBody = body
			next.CustomInstructions = draft.text
			// The save is handed over in this paint: typing delivers no click, and After runs
			// only after a paint that does. An edit is always saved, even when the text equals
			// the stored value this paint read: the store may be about to show the text from
			// before an earlier keystroke, and skipping the save would leave it there.
			if instructionsChanged {
				draft.send()
			}
			if instructionsChanged || next != current {
				w.sess.values.AIGeneration = next
				// Only an owner publication acknowledges text. A repaint can
				// precede that publication while an older edit is in flight.
				w.sess.values.AIGeneration.CustomInstructions = current.CustomInstructions
				s.saveGeneration(next)
			}
		})
	})
}

// generationInstructionsField is the multi-line field for the instructions a commit message
// generation is given, under its title and information glyph. It edits the draft in place and
// reports whether this paint finds the text edited; the text is then in draft.text exactly as
// typed.
func (w *window) generationInstructionsField(draft *generationInstructions) bool {
	language := w.marketLanguage()
	label := i18n.Shared(language, "desktop.commit.instructions")
	ui.Key("genInstructionsTitle")
	ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
		ui.Text(label).FontSize(12).Color(w.pal.text).Ellipsis()
		w.infoButton(i18n.Shared(language, "desktop.commit.instructionsHelp"))
	})
	ui.Key("genInstructions")
	return ui.TextArea(&draft.text, label, i18n.Shared(language, "desktop.commit.instructionsPlaceholder")).
		FillWidth().Height(76).Changed()
}

// generationSourceLine says what one source offers: its provider, model and file, or that it has
// no usable provider with a key. The key is never shown.
func (w *window) generationSourceLine(language i18n.Language, source string, providers []AIProviderStatus, loaded bool) string {
	name := providerSourceName(source)
	if !loaded {
		return name + " · " + i18n.Shared(language, "desktop.settings.aiGeneration.loading")
	}
	for _, p := range providers {
		if p.Source != source {
			continue
		}
		if !p.Usable {
			return i18n.SharedFormat(language, "desktop.settings.aiGeneration.sourceUnavailable", map[string]string{"source": name})
		}
		return i18n.SharedFormat(language, "desktop.settings.aiGeneration.sourceReady", map[string]string{
			"source": name, "name": p.Name, "model": p.Model, "path": p.Path,
		})
	}
	return i18n.SharedFormat(language, "desktop.settings.aiGeneration.sourceUnavailable", map[string]string{"source": name})
}

// generationGlobalProviderOptions are the AI Management provider choices: each usable provider
// of the global list, plus a stored global provider that is gone or no longer usable so the page
// shows what generation will report instead of silently switching away.
func generationGlobalProviderOptions(stored string, global []AIGlobalProvider) []string {
	var out []string
	for _, g := range global {
		if g.Usable {
			out = append(out, GlobalProviderPrefix+g.ID)
		}
	}
	if _, ok := GlobalProviderID(stored); ok && !generationHasChoice(out, stored) {
		out = append(out, stored)
	}
	return out
}

func firstUsableGlobalProvider(global []AIGlobalProvider) (AIGlobalProvider, bool) {
	for _, g := range global {
		if g.Usable {
			return g, true
		}
	}
	return AIGlobalProvider{}, false
}

func (w *window) generationSourceChoiceLabel(source string) string {
	lang := w.marketLanguage()
	if source == generationSourceGlobal {
		return i18n.Shared(lang, "desktop.settings.aiGeneration.sourceGlobal")
	}
	return i18n.Shared(lang, "desktop.settings.aiGeneration.sourceCLI")
}

func (w *window) generationGlobalProviderLabel(choice string, global []AIGlobalProvider) string {
	if choice == "" {
		return i18n.Shared(w.marketLanguage(), "desktop.settings.aiGeneration.globalProviderPlaceholder")
	}
	return w.generationProviderLabel(choice, global)
}

func generationHasChoice(choices []string, value string) bool {
	for _, choice := range choices {
		if choice == value {
			return true
		}
	}
	return false
}

// generationGlobalProvider is the usable global provider a choice names.
func generationGlobalProvider(choice string, global []AIGlobalProvider) (AIGlobalProvider, bool) {
	id, ok := GlobalProviderID(choice)
	if !ok {
		return AIGlobalProvider{}, false
	}
	for _, g := range global {
		if g.ID == id && g.Usable {
			return g, true
		}
	}
	return AIGlobalProvider{}, false
}

// generationModelOptions are the model choices of a global provider: its default, then its
// models; a stored model the provider no longer lists stays so the choice is not lost silently.
func generationModelOptions(stored string, g AIGlobalProvider) []string {
	out := []string{""}
	for _, m := range g.Models {
		out = append(out, m.ID)
	}
	if stored != "" && !generationHasChoice(out, stored) {
		out = append(out, stored)
	}
	return out
}

func (w *window) generationModelLabel(id string, g AIGlobalProvider) string {
	language := w.marketLanguage()
	if id == "" {
		if g.DefaultModel == "" {
			return i18n.Shared(language, "desktop.settings.aiGeneration.modelAuto")
		}
		return i18n.SharedFormat(language, "desktop.settings.aiGeneration.modelAutoValue", map[string]string{"model": g.DefaultModel})
	}
	for _, m := range g.Models {
		if m.ID == id && m.Name != "" && m.Name != id {
			return m.Name + " (" + id + ")"
		}
	}
	return id
}

// generationGlobalManage is the line that leads to AI management: a note when the global list
// offers nothing yet or could not be read, and the button that opens its providers page.
func (w *window) generationGlobalManage(st generationState) {
	language := w.marketLanguage()
	if st.loaded {
		usable := false
		for _, g := range st.global {
			usable = usable || g.Usable
		}
		switch {
		case st.globalErr != nil:
			ui.Wrap(i18n.Shared(language, "desktop.settings.aiGeneration.globalUnreadable")).FontSize(12).Color(w.pal.muted)
		case !usable:
			ui.Wrap(i18n.Shared(language, "desktop.settings.aiGeneration.globalNone")).FontSize(12).Color(w.pal.muted)
		}
	}
	if w.generation.manage == nil {
		return
	}
	ui.Key("genManageProviders")
	ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
		if ui.Button(i18n.Shared(language, "desktop.settings.aiGeneration.manageProviders")).Outline().Shrink(0).Clicked() {
			w.generation.manage()
		}
		w.infoButton(i18n.Shared(language, "desktop.settings.aiGeneration.manageProvidersHelp"))
	})
}

func (w *window) generationProviderLabel(choice string, global []AIGlobalProvider) string {
	language := w.marketLanguage()
	if id, ok := GlobalProviderID(choice); ok {
		for _, g := range global {
			if g.ID != id {
				continue
			}
			name := g.Name
			if name == "" {
				name = g.ID
			}
			if g.Usable {
				return name
			}
			return i18n.SharedFormat(language, "desktop.settings.aiGeneration.providerUnavailable", map[string]string{"name": name})
		}
		return i18n.SharedFormat(language, "desktop.settings.aiGeneration.providerUnavailable", map[string]string{"name": id})
	}
	switch choice {
	case "codex":
		return i18n.Shared(language, "desktop.settings.aiGeneration.providerCodex")
	case "claude":
		return i18n.Shared(language, "desktop.settings.aiGeneration.providerClaude")
	}
	return i18n.Shared(language, "desktop.settings.aiGeneration.providerAuto")
}

func (w *window) generationLanguageLabel(index int) string {
	switch generationLanguageChoices[index] {
	case "english":
		return i18n.Shared(w.marketLanguage(), "desktop.settings.aiGeneration.languageEnglish")
	case "simplifiedChinese":
		return i18n.Shared(w.marketLanguage(), "desktop.settings.aiGeneration.languageChinese")
	}
	return i18n.Shared(w.marketLanguage(), "desktop.settings.aiGeneration.languageInterface")
}
