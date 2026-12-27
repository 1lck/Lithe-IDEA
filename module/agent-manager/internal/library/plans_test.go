package library

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

func (f *fake) capture(name string) agents.PlanCaptured {
	f.Helper()
	held, err := f.client.ListPlans(f.Context())
	f.must(err)
	captured, err := f.client.CapturePlan(f.Context(), held.Revision, name, "")
	f.must(err)
	return captured
}

func (f *fake) applyPlan(id string) agents.PlanApplyResult {
	f.Helper()
	preview, err := f.client.PreviewPlan(f.Context(), id)
	f.must(err)
	applied, err := f.client.ApplyPlan(f.Context(), id, preview.Token)
	f.must(err)
	return applied
}

func (f *fake) inUse() []string {
	f.Helper()
	current, err := f.client.PlansInUse(f.Context())
	f.must(err)
	return current.InUse
}

func TestAPlanBringsBackTheItemsOfTheLibrary(t *testing.T) {
	f := newFake(t)
	f.write(f.path("alpha", "config.json"), `{"mcpServers":[{"name":"own","transport":"stdio","command":"other","origin":"user"}]}`)
	f.save(func(library *agents.Library) {
		own := docs()
		own.Name = "own"
		key := docs()
		key.Name = "secret-name"
		library.MCPServers = []agents.LibraryServer{docs(), own, key}
		library.Hooks = []agents.LibraryHook{{ID: "end", Event: "turn-end", Command: "date"}, {ID: "start", Event: "session-start", Command: "date"}}
		library.Instructions.Sets = []agents.InstructionSet{{ID: "team", Name: "Team", Text: "Be kind.", On: true}}
		library.Instructions.Agents = map[string]agents.AgentInstructions{alpha: {Enabled: true}}
	})
	put := agents.LibraryChange{Category: "mcpServers", Op: "put", Name: "docs"}
	hook := agents.LibraryChange{Category: "hooks", Op: "put", ID: "end"}
	f.apply(alpha, put, true)
	f.apply(alpha, hook, true)
	captured := f.capture("Focus")
	plan := captured.Plan.Agents[alpha]
	if !plan.MCPServers["docs"] || !plan.Hooks["end"] || len(plan.MCPServers) != 1 || len(plan.Hooks) != 1 || !*plan.Instructions || !captured.Plan.InstructionSets["team"].On ||
		plan.HiddenModels != nil || captured.Plan.Agents[beta].MCPServers["docs"] {
		t.Fatalf("captured = %+v", captured)
	}
	for _, left := range []agents.PlanItem{{Agent: alpha, Item: "mcpServer", Key: "own", Reason: reasonOwnItem}, {Agent: alpha, Item: "mcpServer", Reason: reasonSecretLike}, {Agent: denied, Reason: "agentLibrary.notGranted"}} {
		if !slices.Contains(captured.Skipped, left) {
			t.Errorf("%+v is not in %+v", left, captured.Skipped)
		}
	}
	if used := f.inUse(); !slices.Equal(used, []string{captured.Plan.ID}) {
		t.Fatalf("used = %v", used)
	}

	put.Op, hook.Op = "remove", "remove"
	f.apply(alpha, put, true)
	f.apply(alpha, hook, true)
	f.save(func(library *agents.Library) {
		library.Instructions.Sets[0].On = false
		library.Instructions.Agents[alpha] = agents.AgentInstructions{}
	})
	if used := f.inUse(); len(used) != 0 {
		t.Fatalf("used = %v", used)
	}
	preview, err := f.client.PreviewPlan(t.Context(), captured.Plan.ID)
	f.must(err)
	if preview.InUse || preview.Agents[0].State != agents.PlanStateChanges || len(preview.Agents[0].Changes) != 3 || preview.Agents[1].State != agents.PlanStateUnchanged || len(preview.Library.Changes) != 1 {
		t.Fatalf("preview = %+v", preview)
	}
	applied := f.applyPlan(captured.Plan.ID)
	if applied.Agents[0].Result != agents.PlanApplied || applied.Library[0].Result != agents.PlanItemChanged || len(applied.Instructions) != 1 {
		t.Fatalf("applied = %+v", applied)
	}
	if !slices.Equal(f.inUse(), []string{captured.Plan.ID}) || !strings.Contains(f.read(f.path("alpha", "RULES.md")), "Be kind.") {
		t.Fatal("the plan is not in use")
	}
	_, err = f.client.ApplyPlan(t.Context(), captured.Plan.ID, preview.Token)
	f.refuses(err, "agentPlans.stateChanged")
}

func TestAPlanBringsBackTheModels(t *testing.T) {
	f := newProviders(t)
	f.saveGlobal(relay(), "")
	f.use(many, "a", "")
	_, err := f.client.ShowModels(t.Context(), many, nil, []string{"small"})
	f.must(err)
	captured := f.capture("Relay")
	plan := captured.Plan.Agents[many]
	if plan.Provider != "relay" || plan.Model != "a" || plan.Effort != "high" || !slices.Equal(*plan.HiddenModels, []string{"small"}) || len(*captured.Plan.Agents[one].HiddenModels) != 0 {
		t.Fatalf("captured = %+v", captured)
	}
	// What was read back is what was kept: an empty list is not the same as none.
	held, err := f.client.ListPlans(t.Context())
	if f.must(err); held.Plans[0].Agents[one].HiddenModels == nil {
		t.Fatalf("held = %+v", held)
	}
	_, err = f.client.ApplyProviders(t.Context(), many, agents.ProviderChange{Op: "setModel", ProviderID: "own", Model: "large", Effort: "low"})
	f.must(err)
	_, err = f.client.ShowModels(t.Context(), many, []string{"small"}, []string{"large"})
	f.must(err)
	if applied := f.applyPlan(captured.Plan.ID); applied.Agents[0].Result != agents.PlanApplied || len(applied.Agents[0].Items) != 5 {
		t.Fatalf("applied = %+v", applied)
	}
	if !slices.Equal(f.inUse(), []string{captured.Plan.ID}) {
		t.Fatal("the plan is not in use")
	}
	// A model nothing offers any more fails alone.
	_, err = f.client.ApplyProviders(t.Context(), many, agents.ProviderChange{Op: "setProvider", ID: "own"})
	f.must(err)
	_, err = f.client.ApplyProviders(t.Context(), many, agents.ProviderChange{Op: "setModel", Model: "large"})
	f.must(err)
	f.activate(many, nil, []string{"a"})
	applied := f.applyPlan(captured.Plan.ID)
	if items := applied.Agents[0].Items; applied.Agents[0].Result != agents.PlanPartial || items[0].Result != agents.PlanItemChanged || items[1].Reason != "agentProviders.unknownModel" {
		t.Fatalf("applied = %+v", applied)
	}
}

func TestPlansAreNamedAndDeleted(t *testing.T) {
	f := newProviders(t)
	first := f.capture("First")
	second := f.capture("Second")
	for name, code := range map[string]string{"First": "agentPlans.nameExists", "": "agentPlans.invalidName", " x": "agentPlans.invalidName", "a secret-key": "agentPlans.secretLikeName"} {
		_, err := f.client.RenamePlan(t.Context(), second.Revision, second.Plan.ID, name)
		f.refuses(err, code)
	}
	_, err := f.client.RenamePlan(t.Context(), first.Revision, second.Plan.ID, "Third")
	f.refuses(err, "agentPlans.revisionChanged")
	renamed, err := f.client.RenamePlan(t.Context(), second.Revision, second.Plan.ID, "Third")
	if f.must(err); renamed.Plans[1].Name != "Third" {
		t.Fatalf("renamed = %+v", renamed)
	}
	again, err := f.client.CapturePlan(t.Context(), renamed.Revision, "", first.Plan.ID)
	if f.must(err); again.Plan.ID != first.Plan.ID || again.Plan.Name != "First" || again.Plan.CreatedAtMs != first.Plan.CreatedAtMs {
		t.Fatalf("again = %+v", again)
	}
	_, err = f.client.DeletePlan(t.Context(), again.Revision, "plan-none")
	f.refuses(err, "agentPlans.unknownPlan")
	left, err := f.client.DeletePlan(t.Context(), again.Revision, first.Plan.ID)
	if f.must(err); len(left.Plans) != 1 {
		t.Fatalf("left = %+v", left)
	}
}

func TestPlansOfTheRustLibraryAreRead(t *testing.T) {
	f := newProviders(t)
	var fixture struct{ File json.RawMessage }
	f.must(json.Unmarshal([]byte(f.read("testdata/plans.json")), &fixture))
	f.write(filepath.Join(f.home, "library", plansFile), string(fixture.File))
	held, err := f.client.ListPlans(t.Context())
	if f.must(err); len(held.Plans) != 2 || held.Plans[0].Agents["dev.lithe.test.agents/sample"].Profile != "work" || !held.Plans[0].InstructionSets["default"].On {
		t.Fatalf("held = %+v", held)
	}
}
