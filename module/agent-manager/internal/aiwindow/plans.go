package aiwindow

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/ui"
)

// A plan keeps each agent's model settings and library switches under a name, so the user can
// switch every agent back to them in one step (agentPlans.*). Core decides what a plan keeps,
// compares it with what the agents have and makes every change; the Agents page lists the plans
// as chips under the agents, shows what one keeps, previews what applying it would change and
// applies it once the user confirms.

// planArmTimeout is how long a plan's overwrite or delete waits for its second click.
const planArmTimeout = 3500 * time.Millisecond

// planApplyTimeout is how long applying a plan may take: Core changes every agent of the plan
// through its plugin, one after the other.
const planApplyTimeout = 4 * callTimeout

// newPlanItem is the busy mark of a capture into a new plan, which has no ID yet.
const newPlanItem = "\x00new"

// The actions of a plan that take a second click.
const (
	armOverwrite = "overwrite"
	armDelete    = "delete"
)

// The refusals of a name, shown at the field that names a plan rather than over the page.
var planNameCodes = []string{"agentPlans.invalidName", "agentPlans.secretLikeName", "agentPlans.nameExists"}

// plansModel is what the Agents page knows of the plans and what is open among them.
type plansModel struct {
	seq, inUseSeq, previewSeq, armSeq int
	loading, loaded                   bool
	// err is the code of the list's failed read.
	err string
	// revision is the plans' revision the list was read at, which every change names.
	revision string
	list     []agents.Plan
	// inUse holds the IDs of the plans the agents are as now; unread are the agents Core could
	// not read to tell, with the read's refusal code.
	inUse  map[string]bool
	unread []agents.PlanItem
	// notice is the code of a change Core refused, shown over the plans until dismissed.
	notice string
	// open is the ID of the plan whose contents show under the chips, empty for none.
	open string
	// naming says the field that names a new plan is open; name is what it holds and problem
	// planNameEmpty or the refusal code of why the name was not taken.
	naming        bool
	name, problem string
	// renaming is the ID of the plan whose name is being edited, rename what its field holds and
	// renameProblem why the name was not taken.
	renaming, rename, renameProblem string
	// armed is the overwrite or delete waiting for its second click.
	armed planArm
	// busy holds the plans a change runs for, by ID, and newPlanItem while a new one is captured.
	busy  map[string]bool
	apply planApplyDialog
}

// planArm is a plan's overwrite or delete clicked once: a second click on it does it, and it
// lapses after planArmTimeout, on another plan action or when the details close.
type planArm struct {
	plan, action string
	seq          int
}

// planApplyDialog asks before a plan is applied: it shows what applying would change, per agent,
// as Core previewed it, and applies exactly that.
type planApplyDialog struct {
	open       bool
	plan, name string
	loading    bool
	preview    *agents.PlanPreview
	// err is the code of the failed preview.
	err string
	// again says the preview was read again because the agents changed after the first.
	again    bool
	applying bool
}

// find is the plan of id in the list as last read, nil when there is none.
func (p *plansModel) find(id string) *agents.Plan {
	for i := range p.list {
		if p.list[i].ID == id {
			return &p.list[i]
		}
	}
	return nil
}

// loadPlans reads the plans, then which of them are in use. A plan whose details, name field or
// dialog is open and that went away closes them.
func (m *Model) loadPlans() {
	p := &m.plans
	p.loading = true
	load(m, &p.seq, "agentPlans.list", m.opts.Source.ListPlans, func(list agents.Plans, err error) {
		p.loading = false
		if err != nil {
			p.err = errorCode(err)
			return
		}
		p.loaded, p.err = true, ""
		p.revision, p.list = list.Revision, list.Plans
		if p.find(p.open) == nil {
			p.open = ""
		}
		if p.find(p.renaming) == nil {
			p.renaming = ""
		}
		if p.find(p.armed.plan) == nil {
			p.armed = planArm{}
		}
		m.readPlansInUse()
	})
}

// rereadPlans reads the plans again when the page read them before: a change of an agent's
// settings or of the library may make another plan the one in use.
func (m *Model) rereadPlans() {
	if m.plans.loaded {
		m.readPlansInUse()
	}
}

// readPlansInUse asks Core which plans the agents are as now. Core reads every agent of every
// plan to tell, so it is asked only when there are plans; a failed answer leaves no plan ticked.
func (m *Model) readPlansInUse() {
	p := &m.plans
	if len(p.list) == 0 {
		p.inUseSeq++
		p.inUse, p.unread = nil, nil
		return
	}
	load(m, &p.inUseSeq, "agentPlans.current", m.opts.Source.PlansInUse, func(current agents.PlansInUse, err error) {
		p.inUse, p.unread = nil, nil
		if err != nil {
			return
		}
		p.inUse = make(map[string]bool, len(current.InUse))
		for _, id := range current.InUse {
			p.inUse[id] = true
		}
		p.unread = current.Unread
	})
}

// planChange runs work, a change of the plans or of the agents through a plan, in the background
// as the user's action, with item marked busy, then reads the plans again. A refusal shows over
// the plans by its code unless expected takes it, which done then answers; done sees how the
// change ended.
func (m *Model) planChange(operation, item string, timeout time.Duration, expected []string, work func(context.Context, Source) error, done func(error)) {
	p := &m.plans
	if p.busy[item] {
		return
	}
	if p.busy == nil {
		p.busy = map[string]bool{}
	}
	p.busy[item] = true
	p.notice = ""
	parent, source := userAction(m.ctx, operation), m.opts.Source
	m.spawn(func() {
		ctx, cancel := context.WithTimeout(parent, timeout)
		err := work(ctx, source)
		cancel()
		m.post(func() {
			delete(p.busy, item)
			if err != nil && !slices.Contains(expected, errorCode(err)) {
				m.failed(operation, err)
				p.notice = errorCode(err)
			}
			if done != nil {
				done(err)
			}
			m.loadPlans()
		})
	})
}

// atRevision makes a change of the plans at revision and, when Core answers that the plans changed
// since, reads them again and makes it once more at the new revision: the change names a plan or a
// new name, which still says what the user chose whatever else changed.
func atRevision[T any](ctx context.Context, source Source, revision string, change func(string) (T, error)) (T, error) {
	out, err := change(revision)
	if errorCode(err) != "agentPlans.revisionChanged" {
		return out, err
	}
	list, readErr := source.ListPlans(ctx)
	if readErr != nil {
		return out, err
	}
	return change(list.Revision)
}

// startNaming opens the field that names a new plan.
func (m *Model) startNaming() {
	p := &m.plans
	if p.busy[newPlanItem] {
		return
	}
	p.naming, p.name, p.problem, p.armed = true, "", "", planArm{}
}

// stopNaming closes the field that names a new plan.
func (m *Model) stopNaming() {
	p := &m.plans
	if p.busy[newPlanItem] {
		return
	}
	p.naming, p.name, p.problem = false, "", ""
}

// planNameEmpty is the problem of a plan name that is empty once its outer spaces go.
const planNameEmpty = "empty"

// planName is the name typed for a plan without its outer spaces, and planNameEmpty when nothing is
// left. Core checks the rest.
func planName(typed string) (string, string) {
	name := strings.TrimSpace(typed)
	if name == "" {
		return "", planNameEmpty
	}
	return name, ""
}

// captureNew keeps what every agent has now as a new plan under the typed name. A refused name
// keeps the field open with why; once kept, a toast names the plan and says what was left out.
func (m *Model) captureNew() {
	p := &m.plans
	if p.busy[newPlanItem] {
		return
	}
	name, problem := planName(p.name)
	if problem != "" {
		p.problem = problem
		return
	}
	p.problem = ""
	revision := p.revision
	var captured agents.PlanCaptured
	m.planChange("agentPlans.capture", newPlanItem, callTimeout, planNameCodes, func(ctx context.Context, source Source) error {
		var err error
		captured, err = atRevision(ctx, source, revision, func(at string) (agents.PlanCaptured, error) {
			return source.CapturePlan(ctx, at, name, "")
		})
		return err
	}, func(err error) {
		if code := errorCode(err); slices.Contains(planNameCodes, code) {
			p.problem = code
			return
		}
		if err != nil {
			return
		}
		p.naming, p.name = false, ""
		m.record("aiWindow.plans.capture")
		m.planKept(i18n.SharedFormat(m.lang(), "desktop.aiWindow.plans.captured", map[string]string{"name": captured.Plan.Name}), captured.Skipped)
	})
}

// recapturePlan keeps what every agent has now in the plan of id, under its name.
func (m *Model) recapturePlan(id string) {
	p := &m.plans
	revision := p.revision
	var captured agents.PlanCaptured
	m.planChange("agentPlans.capture", id, callTimeout, nil, func(ctx context.Context, source Source) error {
		var err error
		captured, err = atRevision(ctx, source, revision, func(at string) (agents.PlanCaptured, error) {
			return source.CapturePlan(ctx, at, "", id)
		})
		return err
	}, func(err error) {
		if err != nil {
			return
		}
		m.record("aiWindow.plans.overwrite")
		m.planKept(i18n.SharedFormat(m.lang(), "desktop.aiWindow.plans.overwritten", map[string]string{"name": captured.Plan.Name}), captured.Skipped)
	})
}

// planKept says in a toast that a plan was kept, and, when Core left something out of it, why.
func (m *Model) planKept(title string, skipped []agents.PlanItem) {
	body := ""
	if len(skipped) > 0 {
		body = i18n.SharedFormat(m.lang(), "desktop.aiWindow.plans.leftOut", map[string]string{"reasons": m.planReasons(skipped)})
	}
	m.toaster.Show(title, body, ui.ToastSuccess)
}

// planReasons are the reasons of items, each said once in words, in the order they first come.
func (m *Model) planReasons(items []agents.PlanItem) string {
	lang := m.lang()
	var reasons []string
	for _, item := range items {
		text := failureTextIn(lang, item.Reason)
		if !slices.Contains(reasons, text) {
			reasons = append(reasons, text)
		}
	}
	return strings.Join(reasons, i18n.Shared(lang, "desktop.aiWindow.library.separator"))
}

// armPlan is a click on a plan's overwrite or delete: the first arms it, the second does it.
func (m *Model) armPlan(id, action string) {
	p := &m.plans
	if p.armed.plan == id && p.armed.action == action {
		p.armed = planArm{}
		switch action {
		case armOverwrite:
			m.recapturePlan(id)
		case armDelete:
			m.deletePlan(id)
		}
		return
	}
	p.armSeq++
	p.armed = planArm{plan: id, action: action, seq: p.armSeq}
	seq := p.armSeq
	time.AfterFunc(planArmTimeout, func() {
		m.post(func() {
			if p.armed.seq == seq {
				p.armed = planArm{}
			}
		})
	})
}

// disarmPlans takes back an overwrite or delete waiting for its second click.
func (m *Model) disarmPlans() { m.plans.armed = planArm{} }

// togglePlan shows what the plan of id keeps under the chips, or hides it.
func (m *Model) togglePlan(id string) {
	p := &m.plans
	p.armed = planArm{}
	if p.open == id {
		p.open, p.renaming = "", ""
		return
	}
	p.open = id
	if p.renaming != id {
		p.renaming = ""
	}
}

// startRename opens the field that renames the plan of id, holding its name.
func (m *Model) startRename(id string) {
	p := &m.plans
	if p.busy[id] {
		return
	}
	if plan := p.find(id); plan != nil {
		p.renaming, p.rename, p.renameProblem, p.armed = id, plan.Name, "", planArm{}
	}
}

// stopRename closes the field that renames a plan.
func (m *Model) stopRename() {
	p := &m.plans
	if p.busy[p.renaming] {
		return
	}
	p.renaming, p.rename, p.renameProblem = "", "", ""
}

// saveRename gives the plan being renamed the typed name; an unchanged name only closes the field.
func (m *Model) saveRename() {
	p := &m.plans
	id := p.renaming
	if p.busy[id] {
		return
	}
	plan := p.find(id)
	if plan == nil {
		m.stopRename()
		return
	}
	name, problem := planName(p.rename)
	if problem != "" {
		p.renameProblem = problem
		return
	}
	if name == plan.Name {
		m.stopRename()
		return
	}
	p.renameProblem = ""
	revision := p.revision
	m.planChange("agentPlans.update", id, callTimeout, planNameCodes, func(ctx context.Context, source Source) error {
		_, err := atRevision(ctx, source, revision, func(at string) (agents.Plans, error) {
			return source.RenamePlan(ctx, at, id, name)
		})
		return err
	}, func(err error) {
		if code := errorCode(err); slices.Contains(planNameCodes, code) {
			p.renameProblem = code
			return
		}
		if err == nil && p.renaming == id {
			m.stopRename()
			m.record("aiWindow.plans.rename")
		}
	})
}

// deletePlan deletes the plan of id.
func (m *Model) deletePlan(id string) {
	p := &m.plans
	plan := p.find(id)
	if plan == nil {
		return
	}
	name, revision := plan.Name, p.revision
	m.planChange("agentPlans.delete", id, callTimeout, nil, func(ctx context.Context, source Source) error {
		_, err := atRevision(ctx, source, revision, func(at string) (agents.Plans, error) {
			return source.DeletePlan(ctx, at, id)
		})
		return err
	}, func(err error) {
		if err != nil {
			return
		}
		if p.open == id {
			p.open = ""
		}
		m.record("aiWindow.plans.delete")
		m.written(i18n.SharedFormat(m.lang(), "desktop.aiWindow.plans.deleted", map[string]string{"name": name}))
	})
}

// previewPlan opens the dialog that applies the plan of id and asks Core what applying it would
// change.
func (m *Model) previewPlan(id string) {
	p := &m.plans
	if p.apply.applying {
		return
	}
	plan := p.find(id)
	if plan == nil {
		return
	}
	p.armed = planArm{}
	p.apply = planApplyDialog{open: true, plan: id, name: plan.Name}
	m.readPreview(false)
}

// readPreview asks Core what applying the dialog's plan would change; again says it is asked
// because the agents changed after the last preview.
func (m *Model) readPreview(again bool) {
	p := &m.plans
	d := &p.apply
	d.loading, d.err, d.again, d.preview = true, "", again, nil
	id := d.plan
	source := m.opts.Source
	load(m, &p.previewSeq, "agentPlans.preview", func(ctx context.Context) (agents.PlanPreview, error) {
		return source.PreviewPlan(ctx, id)
	}, func(preview agents.PlanPreview, err error) {
		if !d.open || d.plan != id {
			return
		}
		d.loading = false
		if err != nil {
			d.err = errorCode(err)
			return
		}
		d.preview = &preview
	})
}

// previewChanges says applying the previewed plan would change something.
func previewChanges(preview *agents.PlanPreview) bool {
	if preview == nil {
		return false
	}
	if len(preview.Library.Changes) > 0 {
		return true
	}
	for _, agent := range preview.Agents {
		if len(agent.Changes) > 0 {
			return true
		}
	}
	return false
}

// closeApply closes the dialog that applies a plan when no apply is running.
func (m *Model) closeApply() {
	if m.plans.apply.applying {
		return
	}
	m.plans.apply.open = false
}

// applyPlan applies the dialog's plan as Core previewed it. When the agents changed since, Core
// refuses and changes nothing, and the dialog previews again for the user to confirm what it would
// do now. Once applied, the dialog closes, a toast says what changed and what failed, and the
// page reads the agents, the library and the plans again.
func (m *Model) applyPlan() {
	p := &m.plans
	d := &p.apply
	if !d.open || d.applying || p.busy[d.plan] || !previewChanges(d.preview) {
		return
	}
	id, token, name := d.plan, d.preview.Token, d.name
	d.applying = true
	var result agents.PlanApplyResult
	m.planChange("agentPlans.apply", id, planApplyTimeout, []string{"agentPlans.stateChanged"}, func(ctx context.Context, source Source) error {
		var err error
		result, err = source.ApplyPlan(ctx, id, token)
		return err
	}, func(err error) {
		mine := d.open && d.plan == id
		if mine {
			d.applying = false
		}
		if errorCode(err) == "agentPlans.stateChanged" {
			if mine {
				m.readPreview(true)
			}
			return
		}
		if err != nil {
			return
		}
		if mine {
			d.open = false
		}
		m.record("aiWindow.plans.apply")
		m.planApplied(name, result)
		m.rereadLibrary()
		m.readProviders()
	})
}

// planApplied says in a toast what applying a plan did: that it was applied, that nothing needed
// to change, or which agents kept a setting and why. Each failed item goes to the host's log by its
// code, and what Core did to the instruction files goes to the Instructions tab as after a save.
func (m *Model) planApplied(name string, result agents.PlanApplyResult) {
	lang := m.lang()
	changed, replaced := false, false
	var failures []string
	note := func(agent, reason string) {
		text := failureTextIn(lang, reason)
		if agent != "" {
			text = i18n.SharedFormat(lang, "desktop.aiWindow.plans.failedAgent", map[string]string{"agent": m.agentName(agent), "reason": text})
		}
		if !slices.Contains(failures, text) {
			failures = append(failures, text)
		}
	}
	for _, agent := range result.Agents {
		if agent.Result == agents.PlanApplied || agent.Result == agents.PlanPartial {
			changed = true
		}
		if agent.Result == agents.PlanFailed && agent.Reason != "" {
			m.failedCode("agentPlans.apply", agent.Reason)
			note(agent.Agent, agent.Reason)
		}
		for _, item := range agent.Items {
			if item.Result == agents.PlanItemFailed {
				m.failedCode("agentPlans.apply", item.Reason)
				note(agent.Agent, item.Reason)
			}
			if len(item.Replaced) > 0 && string(item.Replaced) != "null" {
				replaced = true
			}
		}
	}
	for _, item := range result.Library {
		switch item.Result {
		case agents.PlanItemChanged:
			changed = true
		case agents.PlanItemFailed:
			m.failedCode("agentPlans.apply", item.Reason)
			note("", item.Reason)
		}
	}
	if len(result.Instructions) > 0 {
		m.synced(result.Instructions)
	}
	var lines []string
	if len(failures) > 0 {
		lines = append(lines, strings.Join(failures, i18n.Shared(lang, "desktop.aiWindow.plans.separator")))
	}
	if replaced {
		lines = append(lines, i18n.Shared(lang, "desktop.aiWindow.plans.replaced"))
	}
	body := strings.Join(lines, i18n.Shared(lang, "desktop.aiWindow.plans.separator"))
	switch {
	case len(failures) > 0:
		m.toaster.Show(i18n.SharedFormat(lang, "desktop.aiWindow.plans.appliedPartly", map[string]string{"name": name}), body, ui.ToastWarning)
	case !changed:
		m.toaster.Show(i18n.SharedFormat(lang, "desktop.aiWindow.plans.appliedUnchanged", map[string]string{"name": name}), body, ui.ToastSuccess)
	default:
		m.toaster.Show(i18n.SharedFormat(lang, "desktop.aiWindow.plans.applied", map[string]string{"name": name}), body, ui.ToastSuccess)
	}
}
