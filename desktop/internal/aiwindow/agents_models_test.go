package aiwindow

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// catalogAgent is Alpha as an agent whose plugin lists its models: the model fields of the entry in
// the contract's fixture (fixtures/agents/model-catalog.json, read from the Core checkout this
// build links) on top of the synthetic Alpha, with the two providers the models name and the two
// changes the fixture's agent declares besides setModel. The model in use is model-a, as the
// fixture's answer says.
func catalogAgent(t testing.TB) agents.ProvidersAgent {
	t.Helper()
	alpha, err := loadCatalogAgent()
	if err != nil {
		t.Fatal(err)
	}
	return alpha
}

// loadCatalogAgent is catalogAgent for a caller with no test to fail, a scene.
func loadCatalogAgent() (agents.ProvidersAgent, error) {
	data, err := os.ReadFile(contractfixture.Path("fixtures/agents/model-catalog.json"))
	if err != nil {
		return agents.ProvidersAgent{}, err
	}
	var fixture struct {
		View json.RawMessage `json:"view"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		return agents.ProvidersAgent{}, err
	}
	var listed agents.ProvidersAgent
	if err := json.Unmarshal(fixture.View, &listed); err != nil {
		return agents.ProvidersAgent{}, err
	}
	alpha := testProviders().Agents[0]
	alpha.Models, alpha.Efforts, alpha.Speeds, alpha.Effort, alpha.Speed = listed.Models, listed.Efforts, listed.Speeds, listed.Effort, listed.Speed
	alpha.Operations = append(slices.Clone(alpha.Operations), agents.ProviderOpSetEffort, agents.ProviderOpSetSpeed)
	alpha.Providers = append(slices.Clone(alpha.Providers),
		agents.ModelProvider{ID: "builtin", Name: "Built-in", BuiltIn: true, Origin: agents.OriginConfiguration},
		agents.ModelProvider{ID: "gateway", Name: "Gateway", BaseURL: "https://gateway.example.test/v1", Origin: agents.OriginConfiguration})
	alpha.Model = &agents.CurrentModel{ID: "model-a", Source: &agents.ValueSource{Layer: agents.LayerUser}}
	return alpha, nil
}

// catalogSource is a fake Core whose Alpha lists its models, as catalogAgent says, before the window
// reads it. change edits that Alpha first.
func catalogSource(t testing.TB, change func(*agents.ProvidersAgent)) *fakeSource {
	t.Helper()
	source := newFakeSource()
	alpha := catalogAgent(t)
	if change != nil {
		change(&alpha)
	}
	source.providers.Agents[0] = alpha
	return source
}

// modelsDriver paints the Agents page over source in a headless driver, settled.
func modelsDriver(t *testing.T, source *fakeSource, language i18n.Language, dark bool) (*window, *app.Driver, *hostLog) {
	t.Helper()
	log := &hostLog{}
	opts := testOptions(source, log)
	opts.Language = func() i18n.Language { return language }
	opts.Dark = func() bool { return dark }
	w := &window{ctrl: NewController(opts)}
	w.model = newModel(opts, PageAgents, func() { w.inv.Invalidate() })
	t.Cleanup(func() {
		w.model.close()
		w.model.running.Wait()
	})
	driver, err := app.NewDriver(w.config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	settle(t, w.model)
	paint(t, driver)
	return w, driver, log
}

// pressed clicks the control named name and paints twice: the first paint runs what the click asked
// for after the frame, the second shows it.
func pressed(t *testing.T, driver *app.Driver, name string) {
	t.Helper()
	clickNamed(t, driver, name)
	paint(t, driver)
}

func providerChangesOf(source *fakeSource) []appliedProviderChange {
	source.mu.Lock()
	defer source.mu.Unlock()
	return slices.Clone(source.providerChanges)
}

func modelSwitchesOf(source *fakeSource) []modelSwitch {
	source.mu.Lock()
	defer source.mu.Unlock()
	return slices.Clone(source.modelShows)
}

// titlesOf are the names of the model rows of rows, headings written as "# name".
func titlesOf(rows []modelRow) []string {
	var titles []string
	for _, row := range rows {
		if row.isHead {
			titles = append(titles, "# "+row.heading)
			continue
		}
		titles = append(titles, modelTitle(row.model))
	}
	return titles
}

// An agent whose plugin lists no models keeps the typed model field and has no effort or speed
// fields: nothing is made up for it.
func TestAgentWithoutAModelListKeepsTheTypedField(t *testing.T) {
	alpha := testProviders().Agents[0]
	specs := agentFieldSpecs(alpha)
	if specs[0].op != agents.ProviderOpSetModel || specs[0].kind != fieldText {
		t.Fatalf("model field = %+v, want typed", specs[0])
	}
	for _, spec := range specs {
		if spec.op == agents.ProviderOpSetEffort || spec.op == agents.ProviderOpSetSpeed {
			t.Fatalf("%s has a field though the plugin reported none", spec.op)
		}
	}
	// Declaring the changes is not enough: with no efforts or speeds listed there is nothing to
	// choose among and nothing in use.
	alpha.Operations = append(alpha.Operations, agents.ProviderOpSetEffort, agents.ProviderOpSetSpeed)
	if got := agentFieldSpecs(alpha); len(got) != len(specs) {
		t.Fatalf("fields = %+v, want %d", got, len(specs))
	}
	if rows := modelRows(alpha, "", true); len(rows) != 0 {
		t.Fatalf("a plugin that lists no models gives rows %+v", rows)
	}

	// In the window the model is a text field, not a picker.
	source := newFakeSource()
	_, driver, _ := modelsDriver(t, source, i18n.English, false)
	if !hasHit(driver, "Model") {
		t.Fatal("the typed model field is not in the frame")
	}
	if hasHit(driver, "Reasoning effort") || hasHit(driver, "Speed") || paints(driver, "Reasoning effort") {
		t.Fatal("a row shows an effort or a speed the plugin did not report")
	}
	pressed(t, driver, "Model")
	if paints(driver, "Manage models") {
		t.Fatal("the typed model field opened a picker")
	}
}

// With a list the model is a picker field, then the effort and the speed, then the provider and the
// profile; the effort and speed offer only what the model in use takes, in the CLI's order.
func TestFieldsOfAnAgentWithAModelList(t *testing.T) {
	alpha := catalogAgent(t)
	specs := agentFieldSpecs(alpha)
	var ops []string
	for _, spec := range specs {
		ops = append(ops, spec.op)
	}
	want := []string{agents.ProviderOpSetModel, agents.ProviderOpSetEffort, agents.ProviderOpSetSpeed, agents.ProviderOpSetCurrent, agents.ProviderOpSetProfile}
	if !slices.Equal(ops, want) {
		t.Fatalf("fields = %v, want %v", ops, want)
	}
	model, effort, speed := specs[0], specs[1], specs[2]
	if model.kind != fieldPicker || model.value != "model-a" || model.chosen != "model-a" {
		t.Fatalf("model = %+v", model)
	}
	ids := func(spec agentFieldSpec) []string {
		var ids []string
		for _, choice := range spec.choices {
			ids = append(ids, choice.id)
		}
		return ids
	}
	if effort.kind != fieldMenu || !slices.Equal(ids(effort), []string{"low", "medium", "high"}) || effort.chosen != "high" || effort.value != "High" {
		t.Fatalf("effort = %+v", effort)
	}
	if speed.kind != fieldMenu || !slices.Equal(ids(speed), []string{"standard", "fast"}) || speed.chosen != "standard" || speed.value != "Standard" {
		t.Fatalf("speed = %+v", speed)
	}

	// Model B takes two efforts and one speed, so those are the ones offered; the effort in use, which
	// it does not take, is still shown as the one in use.
	alpha.Model = &agents.CurrentModel{ID: "model-b"}
	specs = agentFieldSpecs(alpha)
	if got := ids(specs[1]); !slices.Equal(got, []string{"low", "medium"}) || specs[1].chosen != "high" {
		t.Fatalf("effort under model-b = %v, chosen %q", got, specs[1].chosen)
	}
	if got := ids(specs[2]); !slices.Equal(got, []string{"standard"}) {
		t.Fatalf("speed under model-b = %v", got)
	}

	// A model the plugin lists but that lists no efforts takes none: the CLI's own list is not
	// offered for it, and Core would refuse a change of it.
	alpha.Models = append(slices.Clone(alpha.Models), agents.ListedModel{ID: "model-plain", Shown: true})
	alpha.Model = &agents.CurrentModel{ID: "model-plain"}
	specs = agentFieldSpecs(alpha)
	if specs[1].kind != fieldFixed || len(specs[1].choices) != 0 || specs[1].value != "High" {
		t.Fatalf("effort under a model that takes none = %+v, want the value in use, fixed", specs[1])
	}

	// A model the plugin does not list: every effort and speed the CLI offers.
	alpha.Model = &agents.CurrentModel{ID: "model-unlisted"}
	specs = agentFieldSpecs(alpha)
	if specs[1].kind != fieldMenu || len(specs[1].choices) != 3 || specs[2].kind != fieldMenu || len(specs[2].choices) != 2 {
		t.Fatalf("under an unlisted model: effort %+v, speed %+v", specs[1], specs[2])
	}
}

// A plugin that does not declare the change of the effort or the speed leaves only the value in use,
// and none when there is none.
func TestEffortAndSpeedHaveNoControlWithoutTheirChange(t *testing.T) {
	alpha := catalogAgent(t)
	alpha.Operations = slices.DeleteFunc(slices.Clone(alpha.Operations), func(op string) bool {
		return op == agents.ProviderOpSetEffort || op == agents.ProviderOpSetSpeed
	})
	specs := agentFieldSpecs(alpha)
	if specs[1].op != agents.ProviderOpSetEffort || specs[1].kind != fieldFixed || specs[1].value != "High" || len(specs[1].choices) != 0 ||
		specs[2].op != agents.ProviderOpSetSpeed || specs[2].kind != fieldFixed || specs[2].value != "Standard" {
		t.Fatalf("fields without the changes: %+v, %+v", specs[1], specs[2])
	}
	alpha.Effort, alpha.Speed = nil, nil
	for _, spec := range agentFieldSpecs(alpha) {
		if spec.op == agents.ProviderOpSetEffort || spec.op == agents.ProviderOpSetSpeed {
			t.Fatalf("%s has a field with no value and no change", spec.op)
		}
	}

	// In the window: no button under the name of the field, only the value.
	source := catalogSource(t, func(a *agents.ProvidersAgent) {
		a.Operations = slices.DeleteFunc(slices.Clone(a.Operations), func(op string) bool {
			return op == agents.ProviderOpSetEffort || op == agents.ProviderOpSetSpeed
		})
	})
	_, driver, _ := modelsDriver(t, source, i18n.English, false)
	if hasHit(driver, "Reasoning effort") || hasHit(driver, "Speed") {
		t.Fatal("a control is shown for a change the plugin does not declare")
	}
	// The label may be cut short in the field's narrow column; the values in use are shown.
	if !paints(driver, "High") || !paints(driver, "Standard") {
		t.Fatal("the value in use is not shown")
	}
}

// The picker's rows: the shown models and the one in use, grouped by provider in the order the plugin
// lists them, a hidden model absent unless it is the one in use.
func TestModelRowsGroupFilterAndKeepTheCurrentModel(t *testing.T) {
	alpha := catalogAgent(t)
	// Model C is hidden, so it is not offered; Model A is in use.
	if got, want := titlesOf(modelRows(alpha, "", true)), []string{"# Built-in", "Model A", "Model B"}; !slices.Equal(got, want) {
		t.Fatalf("rows = %v, want %v", got, want)
	}
	// A hidden model that is in use stays, with its group, so the user sees where they are.
	alpha.Model = &agents.CurrentModel{ID: "model-c"}
	rows := modelRows(alpha, "", true)
	if got, want := titlesOf(rows), []string{"# Built-in", "Model A", "Model B", "# Gateway", "model-c"}; !slices.Equal(got, want) {
		t.Fatalf("rows with a hidden model in use = %v, want %v", got, want)
	}
	if last := rows[len(rows)-1]; !last.current || last.model.Shown {
		t.Fatalf("the hidden model in use = %+v, want current and not shown", last)
	}
	// The dialog lists every model, shown or not.
	if got, want := titlesOf(modelRows(alpha, "", false)), []string{"# Built-in", "Model A", "Model B", "# Gateway", "model-c"}; !slices.Equal(got, want) {
		t.Fatalf("all rows = %v, want %v", got, want)
	}

	// The search keeps the models that hold every word, in the name, ID, provider and description, and
	// ignores case; it narrows what was read and keeps no heading of an empty group.
	alpha.Model = &agents.CurrentModel{ID: "model-a"}
	for _, tc := range []struct {
		query     string
		onlyShown bool
		want      []string
	}{
		{"long TASKS", false, []string{"# Built-in", "Model A"}},
		{"model-b", false, []string{"# Built-in", "Model B"}},
		{"gateway", false, []string{"# Gateway", "model-c"}},
		{"gateway", true, nil},
		{"model nothing", false, nil},
		{"  ", true, []string{"# Built-in", "Model A", "Model B"}},
	} {
		if got := titlesOf(modelRows(alpha, tc.query, tc.onlyShown)); !slices.Equal(got, tc.want) {
			t.Fatalf("search %q (only shown %v) = %v, want %v", tc.query, tc.onlyShown, got, tc.want)
		}
	}

	// A model in use that the plugin does not list is offered under no provider, with a heading of
	// its own once other models name theirs.
	alpha.Model = &agents.CurrentModel{ID: "typed-before"}
	rows = modelRows(alpha, "", true)
	if got, want := titlesOf(rows), []string{"# Built-in", "Model A", "Model B", "# ", "typed-before"}; !slices.Equal(got, want) {
		t.Fatalf("rows with an unlisted model in use = %v, want %v", got, want)
	}
	if !rows[3].unnamed || !rows[4].current {
		t.Fatalf("unlisted rows = %+v %+v", rows[3], rows[4])
	}
	// No model names a provider: no headings at all.
	flat := agents.ProvidersAgent{Models: []agents.ListedModel{{ID: "one", Shown: true}, {ID: "two", Shown: true}}}
	if got := titlesOf(modelRows(flat, "", true)); !slices.Equal(got, []string{"one", "two"}) {
		t.Fatalf("rows without providers = %v", got)
	}
}

// The change the window sends for a model, an effort and a speed is the Providers page's: a model
// goes alone, and Core decides the effort and the speed it takes.
func TestModelEffortAndSpeedChangesGoToCore(t *testing.T) {
	source := catalogSource(t, nil)
	m, log := startedModel(t, source, PageAgents)

	if problem := m.setAgentValue(alphaKey, agents.ProviderOpSetModel, "model-b"); problem != "" {
		t.Fatalf("the model was refused: %s", problem)
	}
	settle(t, m)
	if problem := m.setAgentValue(alphaKey, agents.ProviderOpSetEffort, "medium"); problem != "" {
		t.Fatalf("the effort was refused: %s", problem)
	}
	settle(t, m)
	if problem := m.setAgentValue(alphaKey, agents.ProviderOpSetSpeed, "fast"); problem != "" {
		t.Fatalf("the speed was refused: %s", problem)
	}
	settle(t, m)
	want := []appliedProviderChange{
		{alphaKey, agents.ProviderChange{Op: agents.ProviderOpSetModel, Model: "model-b"}},
		{alphaKey, agents.ProviderChange{Op: agents.ProviderOpSetEffort, Effort: "medium"}},
		{alphaKey, agents.ProviderChange{Op: agents.ProviderOpSetSpeed, Speed: "fast"}},
	}
	if got := providerChangesOf(source); !reflect.DeepEqual(got, want) {
		t.Fatalf("Core was sent %+v, want %+v", got, want)
	}
	for _, op := range []string{agents.ProviderOpSetModel, agents.ProviderOpSetEffort, agents.ProviderOpSetSpeed} {
		if !slices.Contains(log.actions, "aiWindow.providers."+op) {
			t.Fatalf("recorded %v, want the action of %s", log.actions, op)
		}
	}
	if problem := m.setAgentValue(alphaKey, agents.ProviderOpSetEffort, " "); problem != "desktop.aiWindow.providers.problem.choose" {
		t.Fatalf("an empty effort gave problem %q", problem)
	}
}

// What Core replaced along with a change of the model shows in a toast, by the names the agent
// gives the values: one value in its own words, both in one toast, so that neither hides behind
// the other; a change that replaced nothing says nothing of it.
func TestChangingTheModelSaysWhatCoreReplaced(t *testing.T) {
	source := catalogSource(t, nil)
	w, driver, _ := modelsDriver(t, source, i18n.English, false)
	m := w.model
	name := m.agentName(alphaKey)
	said := func(key, from, to string) string {
		return i18n.SharedFormat(i18n.English, key, map[string]string{"agent": name, "from": from, "to": to})
	}
	effort := said("desktop.aiWindow.providers.replaced.effort", "High", "Low")
	speed := said("desktop.aiWindow.providers.replaced.speed", "Fast", "Standard")
	both := i18n.SharedFormat(i18n.English, "desktop.aiWindow.providers.replaced.both", map[string]string{
		"agent": name, "effortFrom": "High", "effortTo": "Low", "speedFrom": "Fast", "speedTo": "Standard",
	})
	change := func(model string, replaced *agents.ProvidersReplaced) {
		t.Helper()
		source.mu.Lock()
		source.modelReplaced = replaced
		source.mu.Unlock()
		if problem := m.setAgentValue(alphaKey, agents.ProviderOpSetModel, model); problem != "" {
			t.Fatalf("the model was refused: %s", problem)
		}
		settle(t, m)
		paint(t, driver)
	}
	dismiss := func() {
		t.Helper()
		if err := driver.Advance(10 * time.Second); err != nil {
			t.Fatal(err)
		}
		paint(t, driver)
	}
	effortReplaced := &agents.OptionReplaced{From: "high", To: "low"}
	speedReplaced := &agents.OptionReplaced{From: "fast", To: "standard"}

	change("model-b", nil)
	if paints(driver, effort) || paints(driver, speed) || paints(driver, both) {
		t.Fatal("a change that replaced nothing said it replaced a value")
	}
	dismiss()

	change("model-a", &agents.ProvidersReplaced{Effort: effortReplaced})
	if !paints(driver, effort) || paints(driver, speed) || paints(driver, both) {
		t.Fatalf("the toast did not say the effort alone: want %q", effort)
	}
	dismiss()

	change("model-b", &agents.ProvidersReplaced{Speed: speedReplaced})
	if !paints(driver, speed) || paints(driver, effort) || paints(driver, both) {
		t.Fatalf("the toast did not say the speed alone: want %q", speed)
	}
	dismiss()

	change("model-a", &agents.ProvidersReplaced{Effort: effortReplaced, Speed: speedReplaced})
	if !paints(driver, both) || paints(driver, effort) || paints(driver, speed) {
		t.Fatalf("the toast did not say both in one: want %q", both)
	}
}

// Every new refusal of Core has words in both languages, shown over the page and logged by its code.
func TestModelRefusalsShowInWordsInBothLanguages(t *testing.T) {
	for _, code := range []string{
		"agentProviders.unknownModel", "agentProviders.unknownEffort", "agentProviders.unknownSpeed", "agentProviders.unsupportedCombination",
	} {
		t.Run(code, func(t *testing.T) {
			generic := func(language i18n.Language) string {
				return i18n.SharedFormat(language, "desktop.aiWindow.error.failed", map[string]string{"code": code})
			}
			var texts [2]string
			for i, language := range []i18n.Language{i18n.English, i18n.Chinese} {
				w := &window{lang: language}
				texts[i] = w.failureText(code)
				if texts[i] == "" || texts[i] == generic(language) {
					t.Fatalf("%s has no words of its own in %v: %q", code, language, texts[i])
				}
			}
			if texts[0] == texts[1] || !strings.ContainsFunc(texts[1], unicode.IsLetter) {
				t.Fatalf("the two languages say %q and %q", texts[0], texts[1])
			}
			if strings.ContainsFunc(texts[0], func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
				t.Fatalf("the English text has Chinese in it: %q", texts[0])
			}
			if !strings.ContainsFunc(texts[1], func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
				t.Fatalf("the Chinese text has no Chinese in it: %q", texts[1])
			}

			// A refused change shows its code over the page and in the log, and is not swallowed.
			source := catalogSource(t, nil)
			m, log := startedModel(t, source, PageAgents)
			source.mu.Lock()
			source.fail["ApplyProviders"] = refusal(code)
			source.mu.Unlock()
			m.setAgentValue(alphaKey, agents.ProviderOpSetModel, "model-b")
			settle(t, m)
			if m.providers.notice != code || len(log.failures) != 1 || log.failures[0] != [2]string{"agentProviders.apply", code} {
				t.Fatalf("notice %q, failures %v", m.providers.notice, log.failures)
			}
		})
	}
}

// The switches of the models go to Core, which keeps them; the page reads again and shows what Core
// kept. Showing all sends only the models that are hidden, and nothing when none is.
func TestShowingAndHidingModelsGoThroughCore(t *testing.T) {
	source := catalogSource(t, nil)
	m, log := startedModel(t, source, PageAgents)
	reads := source.providerReads

	m.showModel(alphaKey, "model-b", false)
	if !m.providers.busy(modelItem(alphaKey, "model-b")) || m.providers.switchOn(modelItem(alphaKey, "model-b"), true) {
		t.Fatal("the switch of a model whose change runs shows what it asks for, off")
	}
	settle(t, m)
	owner, _ := m.providers.providersAgent(alphaKey)
	if b, _ := listedModel(owner, "model-b"); b.Shown {
		t.Fatal("Core kept the switch off, yet the page shows the model")
	}
	if source.providerReads <= reads {
		t.Fatal("the providers were not read again after the switch")
	}
	m.showAllModels(alphaKey)
	settle(t, m)
	owner, _ = m.providers.providersAgent(alphaKey)
	if shown, total := shownModels(owner); shown != 3 || total != 3 {
		t.Fatalf("shown %d of %d after showing all", shown, total)
	}
	// Nothing is hidden: no call.
	m.showAllModels(alphaKey)
	settle(t, m)
	m.showModel(alphaKey, "model-c", false)
	settle(t, m)
	want := []modelSwitch{
		{alphaKey, nil, []string{"model-b"}},
		{alphaKey, []string{"model-b", "model-c"}, nil},
		{alphaKey, nil, []string{"model-c"}},
	}
	// model-c was hidden at first, so showing all sent it along with model-b.
	if got := modelSwitchesOf(source); !reflect.DeepEqual(got, want) {
		t.Fatalf("Core was sent %+v, want %+v", got, want)
	}
	wantActionsInclude(t, log, "aiWindow.models.hide", "aiWindow.models.showAll")

	// A refusal is shown over the page by its code and logged; the model's switch comes back to what
	// Core holds.
	source.mu.Lock()
	source.fail["ShowModels"] = refusal("agentProviders.unknownModel")
	source.mu.Unlock()
	m.showModel(alphaKey, "model-a", false)
	settle(t, m)
	if m.providers.notice != "agentProviders.unknownModel" {
		t.Fatalf("notice %q, want the refusal's code", m.providers.notice)
	}
	if len(log.failures) != 1 || log.failures[0] != [2]string{"agentProviders.showModels", "agentProviders.unknownModel"} {
		t.Fatalf("failures %v", log.failures)
	}
	owner, _ = m.providers.providersAgent(alphaKey)
	if a, _ := listedModel(owner, "model-a"); !a.Shown {
		t.Fatal("a refused switch changed the model")
	}
}

func wantActionsInclude(t *testing.T, log *hostLog, actions ...string) {
	t.Helper()
	log.mu.Lock()
	defer log.mu.Unlock()
	for _, action := range actions {
		if !slices.Contains(log.actions, action) {
			t.Fatalf("recorded %v, want %s among them", log.actions, action)
		}
	}
}

// The model field of an agent with a list is a button: it opens the picker, which lists the shown
// models grouped by provider and the one in use, with the context window and the description of each,
// and not a hidden model.
func TestModelPickerOpensAndListsTheShownModels(t *testing.T) {
	source := catalogSource(t, nil)
	_, driver, log := modelsDriver(t, source, i18n.English, false)
	pressed(t, driver, "Model")

	for _, text := range []string{"Built-in", "Model A", "Model B", "400k context", "128k context", "The model for long tasks.", "2 of 3 shown", "Manage models…"} {
		if !paints(driver, text) {
			t.Fatalf("the picker does not show %q", text)
		}
	}
	// Gateway holds only the hidden Model C.
	if paints(driver, "Gateway") || hasHit(driver, "model-c") {
		t.Fatal("the picker shows a hidden model or its group")
	}
	// The search field is the picker's: it holds the keyboard from the start, and narrows the list.
	if err := driver.Type("long"); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	paint(t, driver)
	if !hasHit(driver, "Model A") || hasHit(driver, "Model B") {
		t.Fatalf("after typing, Model A is listed %v and Model B %v", hasHit(driver, "Model A"), hasHit(driver, "Model B"))
	}
	if err := driver.Type("zzz"); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	paint(t, driver)
	if hasHit(driver, "Model A") || !paints(driver, "No models match") {
		t.Fatal("a search that matches nothing does not say so")
	}
	if len(source.modelShows) != 0 || len(providerChangesOf(source)) != 0 || len(log.failures) != 0 {
		t.Fatal("searching asked Core for something")
	}
}

// Choosing a model in the picker sets it through the Providers page's change, the model alone, and
// closes the picker; choosing the model in use changes nothing.
func TestChoosingAModelSendsItThroughTheProvidersChange(t *testing.T) {
	source := catalogSource(t, nil)
	w, driver, _ := modelsDriver(t, source, i18n.English, false)
	pressed(t, driver, "Model")
	pressed(t, driver, "Model A")
	settle(t, w.model)
	if got := providerChangesOf(source); len(got) != 0 {
		t.Fatalf("choosing the model in use sent %+v", got)
	}
	if w.model.agentsUI.picking != "" {
		t.Fatal("the picker stayed open after a choice")
	}

	pressed(t, driver, "Model")
	pressed(t, driver, "Model B")
	settle(t, w.model)
	want := []appliedProviderChange{{alphaKey, agents.ProviderChange{Op: agents.ProviderOpSetModel, Model: "model-b"}}}
	if got := providerChangesOf(source); !reflect.DeepEqual(got, want) {
		t.Fatalf("Core was sent %+v, want %+v", got, want)
	}
}

// Enter on a model in the picker's list chooses it as a click does. The list reports Enter in the
// paint after the key, where an action left for after the frame would be dropped.
func TestEnterOnAModelInThePickerChoosesIt(t *testing.T) {
	source := catalogSource(t, nil)
	w, driver, _ := modelsDriver(t, source, i18n.English, false)
	pressed(t, driver, "Model")
	// Tab leaves the search field for the list's first model, Model A; Down moves to Model B.
	for _, key := range []gfx.Key{gfx.KeyTab, gfx.KeyDown, gfx.KeyEnter} {
		if err := driver.Key(key, 0); err != nil {
			t.Fatal(err)
		}
		paint(t, driver)
	}
	settle(t, w.model)
	paint(t, driver)
	want := []appliedProviderChange{{alphaKey, agents.ProviderChange{Op: agents.ProviderOpSetModel, Model: "model-b"}}}
	if got := providerChangesOf(source); !reflect.DeepEqual(got, want) {
		t.Fatalf("Core was sent %+v, want %+v", got, want)
	}
	if w.model.agentsUI.picking != "" {
		t.Fatal("the picker stayed open after Enter chose a model")
	}
}

// The effort menu lists only what the model in use takes; a choice is a setEffort.
func TestEffortMenuListsWhatTheModelTakes(t *testing.T) {
	source := catalogSource(t, func(a *agents.ProvidersAgent) { a.Model = &agents.CurrentModel{ID: "model-b"} })
	w, driver, _ := modelsDriver(t, source, i18n.English, false)
	pressed(t, driver, "Reasoning effort")
	if !hasHit(driver, "Low") || !hasHit(driver, "Medium") || hasHit(driver, "High") {
		t.Fatal("the effort menu does not list exactly Low and Medium")
	}
	pressed(t, driver, "Low")
	settle(t, w.model)
	want := []appliedProviderChange{{alphaKey, agents.ProviderChange{Op: agents.ProviderOpSetEffort, Effort: "low"}}}
	if got := providerChangesOf(source); !reflect.DeepEqual(got, want) {
		t.Fatalf("Core was sent %+v, want %+v", got, want)
	}

	// The speed menu of a model that takes one speed lists that one.
	pressed(t, driver, "Speed")
	if !hasHit(driver, "Standard") || hasHit(driver, "Fast") {
		t.Fatal("the speed menu does not list exactly Standard")
	}
}

// The dialog lists every model with a switch; a switch and the button that shows all go to Core, and
// what the page shows afterwards is what Core kept.
func TestManageModelsDialogSwitchesAndShowsAll(t *testing.T) {
	source := catalogSource(t, nil)
	w, driver, _ := modelsDriver(t, source, i18n.English, false)
	pressed(t, driver, "Model")
	pressed(t, driver, i18n.Shared(i18n.English, "desktop.aiWindow.models.manage"))
	if !w.model.agentsUI.models.open || w.model.agentsUI.picking != "" {
		t.Fatalf("the dialog is open %v with the picker at %q, want it open and the picker closed", w.model.agentsUI.models.open, w.model.agentsUI.picking)
	}
	toggle := func(name string) string {
		return i18n.SharedFormat(i18n.English, "desktop.aiWindow.models.toggle", map[string]string{"name": name})
	}
	for _, name := range []string{"Model A", "Model B", "model-c"} {
		if !hasHit(driver, toggle(name)) {
			t.Fatalf("the dialog has no switch for %s", name)
		}
	}
	// The hidden model comes with the group the others do not have, and the dialog says 2 of 3.
	if !paints(driver, "Gateway") || !paints(driver, "2 of 3 shown") {
		t.Fatal("the dialog does not group by provider or count the shown models")
	}

	pressed(t, driver, toggle("Model B"))
	settle(t, w.model)
	paint(t, driver)
	if got, want := modelSwitchesOf(source), []modelSwitch{{alphaKey, nil, []string{"model-b"}}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Core was sent %+v, want %+v", got, want)
	}
	if !paints(driver, "1 of 3 shown") {
		t.Fatal("the dialog does not show what Core kept")
	}
	pressed(t, driver, i18n.Shared(i18n.English, "desktop.aiWindow.models.showAll"))
	settle(t, w.model)
	paint(t, driver)
	got := modelSwitchesOf(source)
	if len(got) != 2 || !slices.Equal(got[1].show, []string{"model-b", "model-c"}) || len(got[1].hide) != 0 {
		t.Fatalf("Core was sent %+v, want the second call to show Model B and model-c", got)
	}
	if !paints(driver, "3 of 3 shown") || !hitNamed(t, driver, i18n.Shared(i18n.English, "desktop.aiWindow.models.showAll")).Disabled {
		t.Fatal("with every model shown the dialog still offers to show all")
	}
}

// A refusal of the switches shows in the dialog itself, which covers the page behind it.
func TestManageModelsRefusalShowsInTheDialog(t *testing.T) {
	source := catalogSource(t, nil)
	w, driver, log := modelsDriver(t, source, i18n.English, false)
	w.model.openModels(alphaKey)
	paint(t, driver)
	source.mu.Lock()
	source.fail["ShowModels"] = refusal("agentProviders.unknownModel")
	source.mu.Unlock()
	pressed(t, driver, i18n.SharedFormat(i18n.English, "desktop.aiWindow.models.toggle", map[string]string{"name": "Model B"}))
	settle(t, w.model)
	paint(t, driver)
	if !paints(driver, i18n.Shared(i18n.English, "desktop.aiWindow.error.providers.unknownModel")) {
		t.Fatal("the dialog does not say why Core refused")
	}
	if len(log.failures) != 1 || log.failures[0] != [2]string{"agentProviders.showModels", "agentProviders.unknownModel"} {
		t.Fatalf("failures %v", log.failures)
	}
}

// A plugin that reports one model ID twice has both rows listed, in the picker and in the dialog,
// and nothing panics on the two rows' names (run with -tags dev, which makes a repeated name panic).
func TestPluginReportingDuplicateModelIDsListsBothRows(t *testing.T) {
	source := catalogSource(t, func(a *agents.ProvidersAgent) {
		a.Models = []agents.ListedModel{
			{ID: "dup", Name: "First copy", Provider: "builtin", Shown: true},
			{ID: "dup", Name: "Second copy", Provider: "builtin", Shown: true},
			{ID: "dup", Name: "Third copy", Provider: "gateway"},
		}
		a.Model = &agents.CurrentModel{ID: "dup"}
		a.Efforts = []agents.ModelOption{{ID: "low", Name: "Low"}, {ID: "low", Name: "Low again"}}
		a.Effort = &agents.CurrentOption{ID: "low"}
	})
	w, driver, _ := modelsDriver(t, source, i18n.English, false)
	pressed(t, driver, "Model")
	for _, name := range []string{"First copy", "Second copy", "Third copy"} {
		if !hasHit(driver, name) {
			t.Fatalf("the picker lists no %s", name)
		}
	}
	w.model.openModels(alphaKey)
	paint(t, driver)
	paint(t, driver)
	for _, name := range []string{"First copy", "Second copy", "Third copy"} {
		if !hasHit(driver, i18n.SharedFormat(i18n.English, "desktop.aiWindow.models.toggle", map[string]string{"name": name})) {
			t.Fatalf("the dialog lists no switch for %s", name)
		}
	}
}
