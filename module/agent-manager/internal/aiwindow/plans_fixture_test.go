package aiwindow

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// The plans of the synthetic data.
const (
	focusPlan  = "plan-00000000000000a1"
	reviewPlan = "plan-00000000000000b2"
)

// plansFake is the plans part of fakeSource: the plans Core keeps, what it answers of them, and
// every change the window made.
type plansFake struct {
	plans agents.Plans
	// inUse and unread are what agentPlans.current answers.
	inUse  []string
	unread []agents.PlanItem
	// previews are what agentPlans.preview answers by plan, each read making a new token;
	// results what agentPlans.apply answers.
	previews map[string]agents.PlanPreview
	results  map[string]agents.PlanApplyResult
	tokens   map[string]string
	// captured is what a capture keeps of the agents, and skipped what it leaves out.
	captured map[string]agents.AgentPlan
	skipped  []agents.PlanItem
	// stale makes the next applies refuse as if the agents changed since the preview; moved makes
	// the next changes of the plans find them at another revision, as after a change elsewhere.
	stale, moved int

	nextID       int
	previewReads []string
	captures     []planCaptureCall
	renames      []planRenameCall
	deletes      []string
	applies      []planApplyCall
	inUseReads   int
}

type planCaptureCall struct{ revision, name, plan string }
type planRenameCall struct{ revision, plan, name string }
type planApplyCall struct{ plan, token string }

func ptr[T any](value T) *T { return &value }

// testPlans are two plans: Focus keeps Alpha's model settings, hidden models and switches and
// Beta's profile, with the library's instruction sets; Review keeps only Alpha's model.
func testPlans() plansFake {
	focus := agents.Plan{
		ID: focusPlan, Name: "Focus", CreatedAtMs: testNow.Add(-48 * 3600e9).UnixMilli(), CapturedAtMs: testNow.Add(-24 * 3600e9).UnixMilli(),
		Agents: map[string]agents.AgentPlan{
			alphaKey: {
				Model: "test-model-large", Effort: "high", HiddenModels: ptr([]string{"test-model-old"}),
				MCPServers: map[string]bool{"docs-search": true, "issue-tracker": false}, Hooks: map[string]bool{"hook-1": true},
				Skills: map[string]bool{"release-notes": true, "triage": false}, Instructions: ptr(true),
			},
			betaKey: {Profile: "work"},
		},
		InstructionSets: map[string]agents.PlanSetSwitch{"set-1": {On: true}, "set-2": {On: false, Agents: []string{alphaKey}}},
	}
	review := agents.Plan{
		ID: reviewPlan, Name: "Review", CreatedAtMs: testNow.Add(-72 * 3600e9).UnixMilli(), CapturedAtMs: testNow.Add(-72 * 3600e9).UnixMilli(),
		Agents: map[string]agents.AgentPlan{alphaKey: {Model: "test-model-small", HiddenModels: ptr([]string{})}},
	}
	raw := func(value any) json.RawMessage {
		data, _ := json.Marshal(value)
		return data
	}
	return plansFake{
		plans: agents.Plans{Revision: "plans-1", Plans: []agents.Plan{focus, review}},
		inUse: []string{reviewPlan},
		previews: map[string]agents.PlanPreview{
			focusPlan: {
				Plan: focusPlan,
				Agents: []agents.PlanAgentPreview{
					{Agent: alphaKey, DisplayName: "Alpha Agent", State: agents.PlanStateChanges, Changes: []agents.PlanChange{
						{Item: agents.PlanItemModel, From: raw("test-model-small"), To: raw("test-model-large")},
						{Item: agents.PlanItemEffort, From: json.RawMessage("null"), To: raw("high")},
						{Item: agents.PlanItemModelShown, Key: "test-model-old", From: raw(true), To: raw(false)},
						{Item: agents.PlanItemMCPServer, Key: "docs-search", From: raw(false), To: raw(true)},
						{Item: agents.PlanItemHook, Key: "hook-1", From: raw(false), To: raw(true)},
						{Item: agents.PlanItemInstructions, From: raw(false), To: raw(true)},
					}, Skipped: []agents.PlanItem{
						{Item: agents.PlanItemSkill, Key: "triage", Reason: "agentLibrary.unknownItem"},
					}},
					{Agent: betaKey, DisplayName: "Beta Agent", State: agents.PlanStateUnreadable, Reason: "agentProviders.readFailed"},
				},
				Library: agents.PlanLibraryPreview{
					Changes: []agents.PlanChange{{Item: agents.PlanItemInstructionSet, Key: "set-2", From: raw(agents.PlanSetSwitch{On: true, Agents: []string{alphaKey}}), To: raw(agents.PlanSetSwitch{On: false, Agents: []string{alphaKey}})}},
					Skipped: []agents.PlanItem{},
				},
			},
			reviewPlan: {Plan: reviewPlan, InUse: true, Agents: []agents.PlanAgentPreview{{Agent: alphaKey, State: agents.PlanStateUnchanged}}},
		},
		results: map[string]agents.PlanApplyResult{},
		tokens:  map[string]string{},
		captured: map[string]agents.AgentPlan{
			alphaKey: {Model: "test-model-large", MCPServers: map[string]bool{"docs-search": true}},
		},
	}
}

// movedOn makes the plans' revision differ from the one the window read, as a change made
// elsewhere does, when the test asks for it.
func (p *plansFake) movedOn() {
	if p.moved > 0 {
		p.moved--
		p.bump()
	}
}

func (p *plansFake) bump() {
	n, _ := strconv.Atoi(p.plans.Revision[len("plans-"):])
	p.plans.Revision = "plans-" + strconv.Itoa(n+1)
}

func (p *plansFake) index(id string) int {
	return slices.IndexFunc(p.plans.Plans, func(plan agents.Plan) bool { return plan.ID == id })
}

func (p *plansFake) nameTaken(name, except string) bool {
	return slices.ContainsFunc(p.plans.Plans, func(plan agents.Plan) bool { return plan.Name == name && plan.ID != except })
}

func (f *fakeSource) ListPlans(_ context.Context) (agents.Plans, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.failure("ListPlans"); err != nil {
		return agents.Plans{}, err
	}
	return agents.Plans{Revision: f.plansFake.plans.Revision, Plans: slices.Clone(f.plansFake.plans.Plans)}, nil
}

func (f *fakeSource) PlansInUse(_ context.Context) (agents.PlansInUse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := &f.plansFake
	p.inUseReads++
	if err := f.failure("PlansInUse"); err != nil {
		return agents.PlansInUse{}, err
	}
	return agents.PlansInUse{Revision: p.plans.Revision, InUse: slices.Clone(p.inUse), Unread: slices.Clone(p.unread)}, nil
}

// PreviewPlan answers the plan's preview with a token of its own for each read, as Core's token
// changes when the agents do.
func (f *fakeSource) PreviewPlan(_ context.Context, plan string) (agents.PlanPreview, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := &f.plansFake
	p.previewReads = append(p.previewReads, plan)
	if err := f.failure("PreviewPlan"); err != nil {
		return agents.PlanPreview{}, err
	}
	if p.index(plan) < 0 {
		return agents.PlanPreview{}, refusal("agentPlans.unknownPlan")
	}
	preview := p.previews[plan]
	preview.Plan = plan
	preview.Token = fmt.Sprintf("token-%s-%d", plan, len(p.previewReads))
	p.tokens[plan] = preview.Token
	return preview, nil
}

// CapturePlan refuses as Core does a change that is not the user's, a stale revision and a name
// another plan has, then keeps the agents' settings as a new plan or into the named one.
func (f *fakeSource) CapturePlan(ctx context.Context, revision, name, plan string) (agents.PlanCaptured, error) {
	if err := userOnly(ctx); err != nil {
		return agents.PlanCaptured{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	p := &f.plansFake
	p.captures = append(p.captures, planCaptureCall{revision, name, plan})
	if err := f.failure("CapturePlan"); err != nil {
		return agents.PlanCaptured{}, err
	}
	p.movedOn()
	if revision != p.plans.Revision {
		return agents.PlanCaptured{}, refusal("agentPlans.revisionChanged")
	}
	kept := map[string]agents.AgentPlan{}
	for key, agent := range p.captured {
		kept[key] = agent
	}
	var out agents.Plan
	if plan != "" {
		i := p.index(plan)
		if i < 0 {
			return agents.PlanCaptured{}, refusal("agentPlans.unknownPlan")
		}
		p.plans.Plans[i].Agents, p.plans.Plans[i].CapturedAtMs, p.plans.Plans[i].Withheld = kept, testNow.UnixMilli(), nil
		out = p.plans.Plans[i]
	} else {
		if p.nameTaken(name, "") {
			return agents.PlanCaptured{}, refusal("agentPlans.nameExists")
		}
		p.nextID++
		out = agents.Plan{ID: fmt.Sprintf("plan-%016x", p.nextID), Name: name, CreatedAtMs: testNow.UnixMilli(), CapturedAtMs: testNow.UnixMilli(), Agents: kept}
		p.plans.Plans = append(p.plans.Plans, out)
	}
	p.bump()
	return agents.PlanCaptured{Revision: p.plans.Revision, Plan: out, Skipped: slices.Clone(p.skipped)}, nil
}

func (f *fakeSource) RenamePlan(ctx context.Context, revision, plan, name string) (agents.Plans, error) {
	if err := userOnly(ctx); err != nil {
		return agents.Plans{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	p := &f.plansFake
	p.renames = append(p.renames, planRenameCall{revision, plan, name})
	if err := f.failure("RenamePlan"); err != nil {
		return agents.Plans{}, err
	}
	p.movedOn()
	switch i := p.index(plan); {
	case revision != p.plans.Revision:
		return agents.Plans{}, refusal("agentPlans.revisionChanged")
	case i < 0:
		return agents.Plans{}, refusal("agentPlans.unknownPlan")
	case p.nameTaken(name, plan):
		return agents.Plans{}, refusal("agentPlans.nameExists")
	default:
		p.plans.Plans[i].Name = name
	}
	p.bump()
	return agents.Plans{Revision: p.plans.Revision, Plans: slices.Clone(p.plans.Plans)}, nil
}

func (f *fakeSource) DeletePlan(ctx context.Context, revision, plan string) (agents.Plans, error) {
	if err := userOnly(ctx); err != nil {
		return agents.Plans{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	p := &f.plansFake
	p.deletes = append(p.deletes, plan)
	if err := f.failure("DeletePlan"); err != nil {
		return agents.Plans{}, err
	}
	p.movedOn()
	i := p.index(plan)
	switch {
	case revision != p.plans.Revision:
		return agents.Plans{}, refusal("agentPlans.revisionChanged")
	case i < 0:
		return agents.Plans{}, refusal("agentPlans.unknownPlan")
	}
	p.plans.Plans = slices.Delete(p.plans.Plans, i, i+1)
	p.bump()
	return agents.Plans{Revision: p.plans.Revision, Plans: slices.Clone(p.plans.Plans)}, nil
}

// ApplyPlan refuses, as Core does, a change that is not the user's and a token that is not the
// latest preview's, and while stale says so the agents changed since; then the plan is the one in
// use and the answer is the test's, every agent applied when it gave none.
func (f *fakeSource) ApplyPlan(ctx context.Context, plan, token string) (agents.PlanApplyResult, error) {
	if err := userOnly(ctx); err != nil {
		return agents.PlanApplyResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	p := &f.plansFake
	p.applies = append(p.applies, planApplyCall{plan, token})
	if err := f.failure("ApplyPlan"); err != nil {
		return agents.PlanApplyResult{}, err
	}
	if p.stale > 0 {
		p.stale--
		return agents.PlanApplyResult{}, refusal("agentPlans.stateChanged")
	}
	if token != p.tokens[plan] {
		return agents.PlanApplyResult{}, refusal("agentPlans.stateChanged")
	}
	result, ok := p.results[plan]
	if !ok {
		result = agents.PlanApplyResult{Plan: plan}
		for _, agent := range p.previews[plan].Agents {
			result.Agents = append(result.Agents, agents.PlanAgentResult{Agent: agent.Agent, Result: agents.PlanApplied})
		}
	}
	p.inUse = []string{plan}
	return result, nil
}
