package agents

import (
	"context"
	"encoding/json"
)

// A plan is each agent's model settings and library switches, kept by Core under a name the user
// gave and applied in one step (agentPlans.*). Core decides what a plan keeps, compares it with
// what the agents have now and makes every change; the host lists the plans, shows what one keeps
// and what applying it would change, and sends the user's choices.

// Plans is agentPlans.list's answer: the plans in the order Core keeps them, and the revision of
// the file they are in, which a change of the plans must name.
type Plans struct {
	Revision string `json:"revision"`
	Plans    []Plan `json:"plans"`
}

// Plan is one plan. Agents maps an agent key (<pluginID>/<agentID>) to what the plan keeps of that
// agent; InstructionSets maps a library instruction set's ID to its switch. Withheld lists what
// Core set aside when it read the plan because it looked like a key: the plan no longer uses it,
// and capturing the plan again drops the record.
type Plan struct {
	ID              string                   `json:"id"`
	Name            string                   `json:"name"`
	Icon            string                   `json:"icon,omitempty"`
	CreatedAtMs     int64                    `json:"createdAtMs"`
	CapturedAtMs    int64                    `json:"capturedAtMs"`
	Agents          map[string]AgentPlan     `json:"agents"`
	InstructionSets map[string]PlanSetSwitch `json:"instructionSets,omitempty"`
	Withheld        []PlanItem               `json:"withheld,omitempty"`
}

// AgentPlan is what a plan keeps of one agent. A value left empty, or a nil map, is something
// applying the plan leaves as it is; HiddenModels set to an empty list is a value, the pickers
// hiding no model. The switches map a library server's or skill's name, or a library hook's ID,
// to whether it is on.
type AgentPlan struct {
	Profile      string          `json:"profile,omitempty"`
	Provider     string          `json:"provider,omitempty"`
	Model        string          `json:"model,omitempty"`
	Effort       string          `json:"effort,omitempty"`
	Speed        string          `json:"speed,omitempty"`
	HiddenModels *[]string       `json:"hiddenModels,omitempty"`
	MCPServers   map[string]bool `json:"mcpServers,omitempty"`
	Hooks        map[string]bool `json:"hooks,omitempty"`
	Skills       map[string]bool `json:"skills,omitempty"`
	Instructions *bool           `json:"instructions,omitempty"`
}

// PlanSetSwitch is an instruction set's switch as a plan keeps it: on or off, and the agent keys
// it gives its text to, none being every agent.
type PlanSetSwitch struct {
	On     bool     `json:"on"`
	Agents []string `json:"agents,omitempty"`
}

// The items of a plan, as its previews, results and records name them.
const (
	PlanItemProfile        = "profile"
	PlanItemProvider       = "provider"
	PlanItemModel          = "model"
	PlanItemEffort         = "effort"
	PlanItemSpeed          = "speed"
	PlanItemModelShown     = "modelShown"
	PlanItemMCPServer      = "mcpServer"
	PlanItemHook           = "hook"
	PlanItemSkill          = "skill"
	PlanItemInstructions   = "instructions"
	PlanItemInstructionSet = "instructionSet"
)

// PlanItem is one item of a plan with why it is left out: what a capture did not keep, what a
// preview skips, or what Core withheld from a plan it read. Agent is empty for an item of the
// library, and for a capture's agent that was left out whole Item is empty; Key names the server,
// hook, skill, model or set.
type PlanItem struct {
	Agent  string `json:"agent,omitempty"`
	Item   string `json:"item,omitempty"`
	Key    string `json:"key,omitempty"`
	Reason string `json:"reason"`
}

// PlanCaptured is agentPlans.capture's answer: the plans' revision after the write, the plan as
// written, and what was left out of it.
type PlanCaptured struct {
	Revision string     `json:"revision"`
	Plan     Plan       `json:"plan"`
	Skipped  []PlanItem `json:"skipped"`
}

// PlanChange is one item applying a plan would change, from what is in use to what the plan
// keeps. From and To are a text (the profile, provider, model, effort or speed; From null when
// nothing is set), a switch (on or shown) or, for an instruction set, its PlanSetSwitch.
type PlanChange struct {
	Item string          `json:"item"`
	Key  string          `json:"key,omitempty"`
	From json.RawMessage `json:"from"`
	To   json.RawMessage `json:"to"`
}

// The states of an agent in a plan's preview.
const (
	PlanStateChanges    = "changes"
	PlanStateUnchanged  = "unchanged"
	PlanStateSkipped    = "skipped"
	PlanStateUnreadable = "unreadable"
)

// PlanAgentPreview is what applying a plan would do to one of its agents. State is a PlanState;
// Reason says why an agent is skipped or could not be read.
type PlanAgentPreview struct {
	Agent       string       `json:"agent"`
	DisplayName string       `json:"displayName,omitempty"`
	State       string       `json:"state"`
	Reason      string       `json:"reason,omitempty"`
	Changes     []PlanChange `json:"changes,omitempty"`
	Skipped     []PlanItem   `json:"skipped,omitempty"`
}

// PlanLibraryPreview is what applying a plan would do to the library's instruction sets.
type PlanLibraryPreview struct {
	Changes []PlanChange `json:"changes"`
	Skipped []PlanItem   `json:"skipped"`
}

// PlanPreview is agentPlans.preview's answer: what applying the plan would change, whether the
// agents are as the plan keeps them now, and the token agentPlans.apply takes for exactly this.
type PlanPreview struct {
	Plan    string             `json:"plan"`
	Token   string             `json:"token"`
	InUse   bool               `json:"inUse"`
	Agents  []PlanAgentPreview `json:"agents"`
	Library PlanLibraryPreview `json:"library"`
}

// The results of an agent in an applied plan.
const (
	PlanApplied   = "applied"
	PlanPartial   = "partial"
	PlanFailed    = "failed"
	PlanUnchanged = "unchanged"
	PlanSkipped   = "skipped"
)

// The results of one item in an applied plan.
const (
	PlanItemChanged   = "changed"
	PlanItemUnchanged = "unchanged"
	PlanItemFailed    = "failed"
	PlanItemSkipped   = "skipped"
)

// PlanItemResult is what applying a plan did to one item: Result is a PlanItem result, Reason the
// refusal code of a failed item or why a skipped one was left; Replaced, on the model, is what
// Core replaced along with it.
type PlanItemResult struct {
	Item     string          `json:"item"`
	Key      string          `json:"key,omitempty"`
	Result   string          `json:"result"`
	Reason   string          `json:"reason,omitempty"`
	Replaced json.RawMessage `json:"replaced,omitempty"`
}

// PlanAgentResult is what applying a plan did to one agent: Result is a Plan result, Reason why
// the agent was skipped or failed whole.
type PlanAgentResult struct {
	Agent  string           `json:"agent"`
	Result string           `json:"result"`
	Reason string           `json:"reason,omitempty"`
	Items  []PlanItemResult `json:"items,omitempty"`
}

// PlanApplyResult is agentPlans.apply's answer: each agent's result, each instruction set's, and what
// became of the instruction block of each agent that follows the library afterwards.
type PlanApplyResult struct {
	Plan         string            `json:"plan"`
	Agents       []PlanAgentResult `json:"agents"`
	Library      []PlanItemResult  `json:"library"`
	Instructions []InstructionSync `json:"instructions"`
}

// PlansInUse is agentPlans.current's answer: the IDs of the plans the agents and the library are as
// now, and the agents that could not be read to tell, each with the read's refusal code.
type PlansInUse struct {
	Revision string     `json:"revision"`
	InUse    []string   `json:"inUse"`
	Unread   []PlanItem `json:"unread"`
}

// ListPlans reads the plans the user saved. It writes nothing.
func (c *Client) ListPlans(ctx context.Context) (Plans, error) {
	var out Plans
	err := c.core.Execute(ctx, "agentPlans.list", map[string]any{}, &out)
	return out, err
}

// CapturePlan keeps what every configurable agent has now as a new plan called name, or, with
// plan set, into that plan, keeping its name. Core takes it only from a request of the user's
// action and while the plans are still at revision (agentPlans.revisionChanged otherwise).
func (c *Client) CapturePlan(ctx context.Context, revision, name, plan string) (PlanCaptured, error) {
	payload := map[string]any{"revision": revision}
	if plan != "" {
		payload["plan"] = plan
	} else {
		payload["name"] = name
	}
	var out PlanCaptured
	err := c.core.Execute(ctx, "agentPlans.capture", payload, &out)
	return out, err
}

// RenamePlan gives a plan a new name and keeps what it holds; the plan loses any icon, which the
// window never sets. Core takes it only from a request of the user's action.
func (c *Client) RenamePlan(ctx context.Context, revision, plan, name string) (Plans, error) {
	var out Plans
	err := c.core.Execute(ctx, "agentPlans.update", map[string]any{"revision": revision, "plan": plan, "name": name}, &out)
	return out, err
}

// DeletePlan deletes a plan. Core takes it only from a request of the user's action.
func (c *Client) DeletePlan(ctx context.Context, revision, plan string) (Plans, error) {
	var out Plans
	err := c.core.Execute(ctx, "agentPlans.delete", map[string]any{"revision": revision, "plan": plan}, &out)
	return out, err
}

// PreviewPlan answers what applying the plan would change and the token ApplyPlan takes. It
// writes nothing.
func (c *Client) PreviewPlan(ctx context.Context, plan string) (PlanPreview, error) {
	var out PlanPreview
	err := c.core.Execute(ctx, "agentPlans.preview", map[string]any{"plan": plan}, &out)
	return out, err
}

// ApplyPlan applies the plan as the preview of token showed it. Core refuses with
// agentPlans.stateChanged, changing nothing, when the agents changed since; it takes the request
// only from the user's action.
func (c *Client) ApplyPlan(ctx context.Context, plan, token string) (PlanApplyResult, error) {
	var out PlanApplyResult
	err := c.core.Execute(ctx, "agentPlans.apply", map[string]any{"plan": plan, "token": token}, &out)
	return out, err
}

// PlansInUse answers which plans the agents are as now. It reads every agent of every plan and
// writes nothing.
func (c *Client) PlansInUse(ctx context.Context) (PlansInUse, error) {
	var out PlansInUse
	err := c.core.Execute(ctx, "agentPlans.current", map[string]any{}, &out)
	return out, err
}
