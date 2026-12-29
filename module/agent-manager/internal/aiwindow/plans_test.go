package aiwindow

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// plansOf is the fake's plans part, read under its lock.
func plansOf(source *fakeSource, read func(p *plansFake)) {
	source.mu.Lock()
	defer source.mu.Unlock()
	read(&source.plansFake)
}

func planNames(m *Model) []string {
	var names []string
	for _, plan := range m.plans.list {
		names = append(names, plan.Name)
	}
	return names
}

// The Agents page reads the plans with the agents, then which of them the agents are as now.
func TestAgentsPageListsThePlansAndTheOneInUse(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageAgents)
	p := &m.plans
	if !p.loaded || p.revision != "plans-1" || !slices.Equal(planNames(m), []string{"Focus", "Review"}) {
		t.Fatalf("plans: loaded %v, revision %q, names %v", p.loaded, p.revision, planNames(m))
	}
	if !p.inUse[reviewPlan] || p.inUse[focusPlan] {
		t.Fatalf("in use %v, want Review alone", p.inUse)
	}
	if len(log.failures) != 0 {
		t.Fatalf("failures %v", log.failures)
	}

	// A change of an agent's settings may make another plan the one in use: the page asks again.
	var before int
	plansOf(source, func(p *plansFake) { before = p.inUseReads })
	m.applyProvider(alphaKey, fieldKey(alphaKey, agents.ProviderOpSetModel), agents.ProviderChange{Op: agents.ProviderOpSetModel, Model: "test-model-small"})
	settle(t, m)
	plansOf(source, func(p *plansFake) {
		if p.inUseReads <= before {
			t.Fatalf("the plans in use were not read again after a change (%d reads)", p.inUseReads)
		}
	})

	// With no plan, Core is not asked which is in use, and the card says what a plan is for.
	empty := newFakeSource()
	empty.plansFake.plans.Plans = nil
	m, _ = startedModel(t, empty, PageAgents)
	plansOf(empty, func(p *plansFake) {
		if p.inUseReads != 0 {
			t.Fatalf("Core was asked which of no plans is in use (%d)", p.inUseReads)
		}
	})
	if !m.plans.loaded || len(m.plans.list) != 0 {
		t.Fatalf("plans %v", m.plans.list)
	}
}

// Saving the current settings names a new plan: the name goes without its outer spaces, as the
// user's action, at the revision read; when the plans changed since, the page reads them and saves
// once more. What Core left out is said in the toast.
func TestSavingThePlanNamesItAndRetriesAStaleRevision(t *testing.T) {
	source := newFakeSource()
	plansOf(source, func(p *plansFake) {
		p.moved = 1
		p.skipped = []agents.PlanItem{{Agent: alphaKey, Item: agents.PlanItemModel, Reason: "agentPlans.secretLike"}}
	})
	m, log := startedModel(t, source, PageAgents)
	m.startNaming()
	m.plans.name = "  Deep work "
	m.captureNew()
	settle(t, m)
	plansOf(source, func(p *plansFake) {
		want := []planCaptureCall{{"plans-1", "Deep work", ""}, {"plans-2", "Deep work", ""}}
		if !slices.Equal(p.captures, want) {
			t.Fatalf("captures %v, want %v", p.captures, want)
		}
	})
	if m.plans.naming || m.plans.notice != "" || !slices.Equal(planNames(m), []string{"Focus", "Review", "Deep work"}) {
		t.Fatalf("naming %v, notice %q, plans %v", m.plans.naming, m.plans.notice, planNames(m))
	}
	if m.toaster.Len() != 1 {
		t.Fatalf("toasts %d, want the one that names the plan", m.toaster.Len())
	}
	if len(log.failures) != 0 {
		t.Fatalf("failures %v", log.failures)
	}
}

// A name that is empty, or that another plan has, keeps the field open with why, over no notice.
func TestARefusedPlanNameStaysInTheField(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageAgents)
	m.startNaming()
	m.plans.name = "   "
	m.captureNew()
	settle(t, m)
	if m.plans.problem != planNameEmpty {
		t.Fatalf("problem %q, want the empty name's", m.plans.problem)
	}
	plansOf(source, func(p *plansFake) {
		if len(p.captures) != 0 {
			t.Fatalf("an empty name was sent: %v", p.captures)
		}
	})

	m.plans.name = "Focus"
	m.captureNew()
	settle(t, m)
	if !m.plans.naming || m.plans.problem != "agentPlans.nameExists" || m.plans.notice != "" {
		t.Fatalf("naming %v, problem %q, notice %q", m.plans.naming, m.plans.problem, m.plans.notice)
	}
	if len(log.failures) != 0 {
		t.Fatalf("a refused name was logged as a failure: %v", log.failures)
	}
	m.stopNaming()
	if m.plans.naming || m.plans.name != "" || m.plans.problem != "" {
		t.Fatal("cancel left the field as it was")
	}
}

// Overwriting a plan with the current settings and deleting it take a second click; arming one
// action lets go of the other.
func TestOverwriteAndDeleteTakeASecondClick(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageAgents)
	m.togglePlan(focusPlan)

	m.armPlan(focusPlan, armOverwrite)
	settle(t, m)
	plansOf(source, func(p *plansFake) {
		if len(p.captures) != 0 {
			t.Fatal("the first click overwrote the plan")
		}
	})
	m.armPlan(focusPlan, armDelete)
	if m.plans.armed.action != armDelete {
		t.Fatalf("armed %+v, want the delete alone", m.plans.armed)
	}
	m.armPlan(focusPlan, armOverwrite)
	m.armPlan(focusPlan, armOverwrite)
	settle(t, m)
	plansOf(source, func(p *plansFake) {
		if want := []planCaptureCall{{"plans-1", "", focusPlan}}; !slices.Equal(p.captures, want) {
			t.Fatalf("captures %v, want %v", p.captures, want)
		}
	})
	if m.plans.armed != (planArm{}) {
		t.Fatalf("still armed: %+v", m.plans.armed)
	}

	m.armPlan(focusPlan, armDelete)
	m.armPlan(focusPlan, armDelete)
	settle(t, m)
	plansOf(source, func(p *plansFake) {
		if !slices.Equal(p.deletes, []string{focusPlan}) {
			t.Fatalf("deletes %v", p.deletes)
		}
	})
	if m.plans.open != "" || !slices.Equal(planNames(m), []string{"Review"}) {
		t.Fatalf("open %q, plans %v", m.plans.open, planNames(m))
	}

	// Closing the details lets go of an armed action.
	m.togglePlan(reviewPlan)
	m.armPlan(reviewPlan, armDelete)
	m.togglePlan(reviewPlan)
	if m.plans.armed != (planArm{}) {
		t.Fatalf("closing the details kept %+v armed", m.plans.armed)
	}
}

// Renaming sends a changed name only, and a name another plan has stays in the field.
func TestRenamingAPlan(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageAgents)
	m.togglePlan(focusPlan)
	m.startRename(focusPlan)
	if m.plans.rename != "Focus" {
		t.Fatalf("the field holds %q", m.plans.rename)
	}
	m.plans.rename = " Focus "
	m.saveRename()
	settle(t, m)
	plansOf(source, func(p *plansFake) {
		if len(p.renames) != 0 {
			t.Fatalf("an unchanged name was sent: %v", p.renames)
		}
	})
	m.startRename(focusPlan)
	m.plans.rename = "Review"
	m.saveRename()
	settle(t, m)
	if m.plans.renaming != focusPlan || m.plans.renameProblem != "agentPlans.nameExists" {
		t.Fatalf("renaming %q, problem %q", m.plans.renaming, m.plans.renameProblem)
	}
	m.plans.rename = "Deep focus"
	m.saveRename()
	settle(t, m)
	if m.plans.renaming != "" || !slices.Equal(planNames(m), []string{"Deep focus", "Review"}) {
		t.Fatalf("renaming %q, plans %v", m.plans.renaming, planNames(m))
	}
}

// Applying a plan previews it first and applies exactly what the preview showed: when the agents
// changed since, Core refuses, and the dialog previews again for the user to confirm, without a
// notice. Once applied, the dialog closes, the plan is the one in use and the page reads the
// agents and the library again.
func TestApplyingAPlanPreviewsFirstAndAgainWhenTheAgentsChanged(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageAgents)
	m.previewPlan(focusPlan)
	settle(t, m)
	d := &m.plans.apply
	if !d.open || d.preview == nil || !previewChanges(d.preview) || d.preview.Token != "token-"+focusPlan+"-1" {
		t.Fatalf("dialog open %v, preview %+v", d.open, d.preview)
	}
	plansOf(source, func(p *plansFake) { p.stale = 1 })
	libraryReads, providerReads := source.reads, source.providerReads
	m.applyPlan()
	settle(t, m)
	if !d.open || !d.again || d.preview == nil || d.preview.Token != "token-"+focusPlan+"-2" || m.plans.notice != "" {
		t.Fatalf("after a stale apply: open %v, again %v, preview %+v, notice %q", d.open, d.again, d.preview, m.plans.notice)
	}
	m.applyPlan()
	settle(t, m)
	plansOf(source, func(p *plansFake) {
		want := []planApplyCall{{focusPlan, "token-" + focusPlan + "-1"}, {focusPlan, "token-" + focusPlan + "-2"}}
		if !slices.Equal(p.applies, want) {
			t.Fatalf("applies %v, want %v", p.applies, want)
		}
	})
	if d.open || !m.plans.inUse[focusPlan] || m.toaster.Len() != 1 {
		t.Fatalf("open %v, in use %v, toasts %d", d.open, m.plans.inUse, m.toaster.Len())
	}
	if source.reads <= libraryReads || source.providerReads <= providerReads {
		t.Fatal("the agents and the library were not read again")
	}
	if len(log.failures) != 0 {
		t.Fatalf("failures %v", log.failures)
	}
}

// A plan the agents already match has nothing to apply: the dialog says so and Apply does nothing.
func TestAPlanInUseHasNothingToApply(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageAgents)
	m.previewPlan(reviewPlan)
	settle(t, m)
	if previewChanges(m.plans.apply.preview) {
		t.Fatal("a plan in use previews changes")
	}
	m.applyPlan()
	settle(t, m)
	plansOf(source, func(p *plansFake) {
		if len(p.applies) != 0 {
			t.Fatalf("applies %v", p.applies)
		}
	})
}

// What failed when a plan was applied goes to the log by its code, and the toast says which agent
// kept which setting and that Core replaced an effort or speed along with a model.
func TestAppliedPlanSaysWhatFailed(t *testing.T) {
	w, driver, log := paintedWindow(t, PageAgents)
	m := w.model
	source := m.opts.Source.(*fakeSource)
	plansOf(source, func(p *plansFake) {
		p.results[focusPlan] = agents.PlanApplyResult{Plan: focusPlan, Agents: []agents.PlanAgentResult{
			{Agent: alphaKey, Result: agents.PlanPartial, Items: []agents.PlanItemResult{
				{Item: agents.PlanItemModel, Result: agents.PlanItemChanged, Replaced: json.RawMessage(`{"effort":{"from":"high","to":"medium"}}`)},
				{Item: agents.PlanItemMCPServer, Key: "docs-search", Result: agents.PlanItemFailed, Reason: "agentLibrary.fileChanged"},
			}},
			{Agent: betaKey, Result: agents.PlanFailed, Reason: "agentProviders.readFailed"},
		}}
	})
	m.previewPlan(focusPlan)
	settle(t, m)
	m.applyPlan()
	settle(t, m)
	paint(t, driver)
	title := i18n.SharedFormat(i18n.English, "desktop.aiWindow.plans.appliedPartly", map[string]string{"name": "Focus"})
	if !paints(driver, title) || !paints(driver, "Alpha Agent: ") || !paints(driver, "Beta Agent: ") {
		t.Fatalf("the toast does not say what failed")
	}
	var codes []string
	for _, failure := range log.failures {
		if failure[0] == "agentPlans.apply" {
			codes = append(codes, failure[1])
		}
	}
	slices.Sort(codes)
	if want := []string{"agentLibrary.fileChanged", "agentProviders.readFailed"}; !slices.Equal(codes, want) {
		t.Fatalf("logged %v, want %v", codes, want)
	}
}

// What a plan keeps reads in words: the values as code, the hidden models as a count, the
// switches by the library's titles, on before off, and the instruction sets by name.
func TestPlanContentsReadInWords(t *testing.T) {
	w, _ := openScenario(t, i18n.English, false, PageAgents)
	m := w.model
	m.start()
	settle(t, m)
	focus := m.plans.find(focusPlan)
	if focus == nil {
		t.Fatal("no Focus plan")
	}
	var got []string
	for _, line := range w.planLines(focus.Agents[alphaKey]) {
		got = append(got, line.label+"="+line.value)
	}
	want := []string{
		"Model=test-model-large", "Reasoning effort=high", "Model list=Hidden: 1",
		"MCP Servers=On: docs-search; Off: issue-tracker", "Hooks=On: " + w.hookTitle(m.library.view.Library.Hooks[0]),
		"Skills=On: release-notes; Off: triage", "Instructions=Follows the library",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("lines\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if sets := w.planSetsText(focus.InstructionSets); sets != "On: Team rules; Off: Reviews" {
		t.Fatalf("sets %q", sets)
	}
	review := m.plans.find(reviewPlan)
	if lines := w.planLines(review.Agents[alphaKey]); len(lines) != 2 || lines[1].value != "Every model shown" {
		t.Fatalf("review lines %+v", lines)
	}

	// A change reads from what to what: nothing set, a model shown or hidden, a set for its agents.
	raw := func(s string) json.RawMessage { return json.RawMessage(s) }
	for _, c := range []struct {
		change          agents.PlanChange
		label, from, to string
	}{
		{agents.PlanChange{Item: agents.PlanItemEffort, From: raw("null"), To: raw(`"high"`)}, "Reasoning effort", "Not set", "high"},
		{agents.PlanChange{Item: agents.PlanItemModelShown, Key: "test-model-old", From: raw("true"), To: raw("false")}, "Model test-model-old in the picker", "Shown", "Hidden"},
		{agents.PlanChange{Item: agents.PlanItemMCPServer, Key: "docs-search", From: raw("false"), To: raw("true")}, "MCP server docs-search", "Off", "On"},
		{agents.PlanChange{Item: agents.PlanItemInstructions, From: raw("false"), To: raw("true")}, "Instructions", "Does not follow the library", "Follows the library"},
		{agents.PlanChange{Item: agents.PlanItemInstructionSet, Key: "set-2", From: raw(`{"on":true,"agents":["` + alphaKey + `"]}`), To: raw(`{"on":false}`)}, "Instruction set Reviews", "On for Alpha Agent", "Off"},
	} {
		label, from, to := w.changeText(c.change)
		if label != c.label || from != c.from || to != c.to {
			t.Errorf("%s: %q %q → %q, want %q %q → %q", c.change.Item, label, from, to, c.label, c.from, c.to)
		}
	}
}
