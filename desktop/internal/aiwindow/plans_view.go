package aiwindow

import (
	"encoding/json"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The metrics of the plans.
const (
	// planChipMaxWidth is the widest a plan's chip grows before its name is cut short.
	planChipMaxWidth = 220
	// planApplyListHeight is the tallest the list of a preview grows before it scrolls.
	planApplyListHeight = 360
	// planApplyWidth is the width of the dialog that applies a plan: wider than the other dialogs,
	// for a change's name, its value now and the plan's side by side.
	planApplyWidth = 600
	// planChangeLabelWidth is the width of the column that names a change; a longer name wraps.
	planChangeLabelWidth = 170
)

// plansSection is the part of the Agents page under the agents' card that keeps the plans: a
// heading with what a plan is and the button that saves the agents' settings as a new one, then a
// card of chips, one for each plan, a tick on the plans the agents are as now. A click on a chip
// shows what the plan keeps under the chips, with the buttons that apply, rename, overwrite and
// delete it. Under the card the page says which agents Core could not read to tell.
func (w *window) plansSection(c ui.C) {
	m := w.model
	ps := &m.plans
	if !ps.loaded && ps.err == "" {
		return
	}
	pal := &w.pal
	ui.Column(c).FillWidth().Gap(8).PadTop(10).Children(func() {
		ui.Row(c.Part("head")).FillWidth().Gap(6).Items(ui.Center).PadX(2).Children(func() {
			ui.Text(c, i18n.Shared(w.lang, "desktop.aiWindow.plans.title")).FontSize(13).Weight(gfx.WeightSemibold).Color(pal.fg)
			w.infoButton(c.Part("info"), i18n.Shared(w.lang, "desktop.aiWindow.plans.help"))
			ui.Row(c.Part("gap")).Grow(1)
			if !ps.naming && ps.loaded {
				if w.textButton(c.Part("save"), i18n.Shared(w.lang, "desktop.aiWindow.plans.save"), icons.Plus, buttonAction, ps.busy[newPlanItem]) {
					c.After(m.startNaming)
				}
			}
		})
		if ps.err != "" {
			w.errorBanner(c.Part("error"), ps.err, m.loadPlans)
			return
		}
		if ps.notice != "" && !ps.apply.open {
			w.noticeBanner(c.Part("notice"), ps.notice, func() { ps.notice = "" })
		}
		if ps.naming {
			w.planNameField(c.Part("naming"))
		}
		w.card(c.Part("plans")).Children(func() {
			if len(ps.list) == 0 {
				ui.Wrap(c, i18n.Shared(w.lang, "desktop.aiWindow.plans.empty")).FontSize(12).Color(pal.muted).LineHeight(18).
					FillWidth().PadSides(12, 14, 12, 14)
				return
			}
			ui.Flow(c.Part("chips")).FillWidth().Gap(6).LineGap(6).PadSides(10, 12, 10, 12).Children(func() {
				for _, plan := range ps.list {
					w.planChip(c.Key(plan.ID), plan)
				}
			})
			if plan := ps.find(ps.open); plan != nil {
				w.rule(c.Part("detail-rule"))
				w.planDetail(c.Part("detail"), *plan)
			}
		})
		if len(ps.unread) > 0 {
			names := make([]string, 0, len(ps.unread))
			for _, unread := range ps.unread {
				names = append(names, w.agentName(unread.Agent))
			}
			w.aside(c, i18n.SharedFormat(w.lang, "desktop.aiWindow.plans.unread", map[string]string{
				"agents": strings.Join(names, i18n.Shared(w.lang, "desktop.aiWindow.library.separator")),
			}))
		}
	})
}

// planChip is one plan: its name, ticked when the agents are as the plan keeps them, lit while
// its contents are shown. A click shows them or hides them.
func (w *window) planChip(c ui.C, plan agents.Plan) {
	pal := &w.pal
	m := w.model
	ps := &m.plans
	open, inUse := ps.open == plan.ID, ps.inUse[plan.ID]
	label := plan.Name
	if inUse {
		label = i18n.SharedFormat(w.lang, "desktop.aiWindow.plans.chipInUse", map[string]string{"name": plan.Name})
	}
	button := ui.ButtonBase(c, label).Height(28).Shrink(0).MaxWidth(planChipMaxWidth).PadX(11).Gap(6).Radius(14).
		Items(ui.Center).Focus(w.focusRing()).Tooltip(label)
	ink := pal.fg2
	if open {
		ink = pal.accent
		button = button.Background(pal.accentSoft).Border(1, pal.accent)
	} else {
		button = button.Background(pal.card).Border(1, pal.line).Hover(ui.Look{}.Background(pal.pill))
	}
	if ps.busy[plan.ID] {
		button = button.Opacity(0.5)
	}
	button.Children(func() {
		if inUse {
			ui.Icon(c, icons.Check).Size(12, 12).Color(pal.green).Shrink(0)
		}
		ui.Text(c, plan.Name).FontSize(12).Color(ink).Shrink(1).MinWidth(0).Ellipsis()
	})
	if button.Clicked() {
		id := plan.ID
		c.After(func() { m.togglePlan(id) })
	}
}

// planNameField names a new plan: the field, Cancel and Save, why a name was refused, and what a
// plan keeps. Enter saves and Escape cancels.
func (w *window) planNameField(c ui.C) {
	m := w.model
	ps := &m.plans
	pal := &w.pal
	busy := ps.busy[newPlanItem]
	label := i18n.Shared(w.lang, "desktop.aiWindow.plans.name")
	ui.Column(c).FillWidth().Gap(5).Children(func() {
		ui.Row(c.Part("row")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.TextField(c.Part("name"), &ps.name, label, i18n.Shared(w.lang, "desktop.aiWindow.plans.namePlaceholder")).
				Disabled(busy).Grow(1).Shrink(1).MinWidth(0).OnKey(func(event gfx.KeyEvent) gfx.EventResult {
				if ps.busy[newPlanItem] {
					return gfx.EventResult{}
				}
				switch event.Key {
				case gfx.KeyEnter:
					m.captureNew()
					return gfx.EventResult{Handled: true, Repaint: true}
				case gfx.KeyEscape:
					m.stopNaming()
					return gfx.EventResult{Handled: true, Repaint: true}
				}
				return gfx.EventResult{}
			})
			if w.textButton(c.Part("cancel"), i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, busy) {
				c.After(m.stopNaming)
			}
			if w.textButton(c.Part("capture"), i18n.Shared(w.lang, "desktop.aiWindow.plans.capture"), gfx.Icon{}, buttonPrimary, busy) {
				c.After(m.captureNew)
			}
		})
		if ps.problem != "" {
			ui.Wrap(c, w.planProblemText(ps.problem)).FontSize(12).Color(pal.red).FillWidth()
		}
		w.aside(c, i18n.Shared(w.lang, "desktop.aiWindow.plans.nameHint"))
	})
}

// planProblemText says why a name was not taken: the window's own check that it is not empty, or
// Core's refusal code.
func (w *window) planProblemText(problem string) string {
	if problem == planNameEmpty {
		return i18n.Shared(w.lang, "desktop.aiWindow.plans.problem.name")
	}
	return w.failureText(problem)
}

// planDetail is what a plan keeps, under the chips: its name with the buttons that apply, rename,
// overwrite, delete and close it, what Core set aside as looking like a key, and for each agent
// the values and switches the plan keeps, then the library's instruction sets.
func (w *window) planDetail(c ui.C, plan agents.Plan) {
	m := w.model
	ps := &m.plans
	pal := &w.pal
	ui.Column(c).FillWidth().PadSides(12, 14, 14, 14).Gap(12).Children(func() {
		if ps.renaming == plan.ID {
			w.planRenameField(c.Part("rename"))
		} else {
			w.planHead(c.Part("head"), plan)
		}
		if len(plan.Withheld) > 0 {
			ui.Row(c.Part("withheld")).FillWidth().PadSides(7, 10, 7, 10).Gap(8).Radius(8).Background(pal.amberSoft).Items(ui.Start).Children(func() {
				ui.Icon(c, icons.CircleAlert).Size(13, 13).Color(pal.amber).Shrink(0)
				ui.Wrap(c, i18n.SharedFormat(w.lang, "desktop.aiWindow.plans.withheld", map[string]string{"count": strconv.Itoa(len(plan.Withheld))})).
					FontSize(12).Color(pal.fg).LineHeight(17).Grow(1).Shrink(1).MinWidth(0)
			})
		}
		keys := w.planAgentKeys(plan)
		if len(keys) == 0 {
			w.aside(c, i18n.Shared(w.lang, "desktop.aiWindow.plans.nothingKept"))
		}
		for _, key := range keys {
			w.planAgent(c.Key(key), key, plan.Agents[key])
		}
		if len(plan.InstructionSets) > 0 {
			w.detailLine(c.Part("sets"), i18n.Shared(w.lang, "desktop.aiWindow.plans.field.sets"), func() {
				w.detailText(c, w.planSetsText(plan.InstructionSets))
			})
		}
	})
}

// planHead is the line of a plan's contents with its name, whether it is in use, and its actions.
// Overwrite and Delete ask for a second click, which their words say.
func (w *window) planHead(c ui.C, plan agents.Plan) {
	m := w.model
	ps := &m.plans
	pal := &w.pal
	busy := ps.busy[plan.ID]
	id := plan.ID
	ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
		ui.Text(c, plan.Name).FontSize(13).Weight(gfx.WeightSemibold).Color(pal.fg).Shrink(1).MinWidth(0).Ellipsis()
		if ps.inUse[plan.ID] {
			w.tag(c.Part("inUse"), i18n.Shared(w.lang, "desktop.aiWindow.plans.inUse"), tagGreen)
		}
		ui.Row(c.Part("gap")).Grow(1).Shrink(1).MinWidth(0)
		if w.textButton(c.Part("apply"), i18n.Shared(w.lang, "desktop.aiWindow.plans.apply"), gfx.Icon{}, buttonPrimary, busy) {
			c.After(func() { m.previewPlan(id) })
		}
		if w.textButton(c.Part("rename"), i18n.Shared(w.lang, "desktop.aiWindow.plans.rename"), icons.Pencil, buttonGhost, busy) {
			c.After(func() { m.startRename(id) })
		}
		w.planArmButton(c.Part("overwrite"), plan, armOverwrite, icons.RefreshCw, busy,
			i18n.Shared(w.lang, "desktop.aiWindow.plans.overwrite"), i18n.Shared(w.lang, "desktop.aiWindow.plans.overwriteArmed"))
		w.planArmButton(c.Part("delete"), plan, armDelete, icons.Trash2, busy,
			i18n.Shared(w.lang, "desktop.aiWindow.plans.delete"), i18n.Shared(w.lang, "desktop.aiWindow.plans.deleteArmed"))
		if w.iconButton(c.Part("close"), icons.X, i18n.Shared(w.lang, "desktop.aiWindow.plans.close"), false) {
			c.After(func() { m.togglePlan(id) })
		}
	})
}

// planArmButton is a plan's Overwrite or Delete, called label: armed by the first click, it says
// armedLabel to ask for the second.
func (w *window) planArmButton(c ui.C, plan agents.Plan, action string, icon gfx.Icon, busy bool, label, armedLabel string) {
	m := w.model
	armed := m.plans.armed.plan == plan.ID && m.plans.armed.action == action
	kind := buttonGhost
	if action == armDelete {
		kind = buttonDanger
	}
	if armed {
		label, kind, icon = armedLabel, buttonDangerFill, gfx.Icon{}
	}
	if w.textButton(c, label, icon, kind, busy) {
		id := plan.ID
		c.After(func() { m.armPlan(id, action) })
	}
}

// planRenameField renames the open plan: the field, Cancel and Save, and why a name was refused.
// Enter saves and Escape cancels.
func (w *window) planRenameField(c ui.C) {
	m := w.model
	ps := &m.plans
	pal := &w.pal
	busy := ps.busy[ps.renaming]
	label := i18n.Shared(w.lang, "desktop.aiWindow.plans.name")
	ui.Column(c).FillWidth().Gap(5).Children(func() {
		ui.Row(c.Part("row")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.TextField(c.Part("name"), &ps.rename, label, i18n.Shared(w.lang, "desktop.aiWindow.plans.namePlaceholder")).
				Disabled(busy).Grow(1).Shrink(1).MinWidth(0).OnKey(func(event gfx.KeyEvent) gfx.EventResult {
				if ps.busy[ps.renaming] {
					return gfx.EventResult{}
				}
				switch event.Key {
				case gfx.KeyEnter:
					m.saveRename()
					return gfx.EventResult{Handled: true, Repaint: true}
				case gfx.KeyEscape:
					m.stopRename()
					return gfx.EventResult{Handled: true, Repaint: true}
				}
				return gfx.EventResult{}
			})
			if w.textButton(c.Part("cancel"), i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, busy) {
				c.After(m.stopRename)
			}
			if w.textButton(c.Part("save"), i18n.Shared(w.lang, "desktop.aiWindow.plans.renameSave"), gfx.Icon{}, buttonPrimary, busy) {
				c.After(m.saveRename)
			}
		})
		if ps.renameProblem != "" {
			ui.Wrap(c, w.planProblemText(ps.renameProblem)).FontSize(12).Color(pal.red).FillWidth()
		}
	})
}

// planAgentKeys are the agents a plan keeps something of, in the order the page lists the
// agents, then the ones the catalog does not have now by key.
func (w *window) planAgentKeys(plan agents.Plan) []string {
	keys := make([]string, 0, len(plan.Agents))
	for _, agent := range w.model.agentsUI.arranged.arranged(w.model.agents()) {
		if _, ok := plan.Agents[agent.Key]; ok {
			keys = append(keys, agent.Key)
		}
	}
	var rest []string
	for key := range plan.Agents {
		if !slices.Contains(keys, key) {
			rest = append(rest, key)
		}
	}
	sort.Strings(rest)
	return append(keys, rest...)
}

// planLine is one line of what a plan keeps of an agent: what it is and its value, typed as code
// when it is a name the CLI uses.
type planLine struct {
	label, value string
	mono         bool
}

// planAgent is what a plan keeps of one agent: its icon and name, then a line for each value and
// each kind of switch.
func (w *window) planAgent(c ui.C, key string, kept agents.AgentPlan) {
	pal := &w.pal
	ui.Column(c).FillWidth().Gap(5).Children(func() {
		ui.Row(c.Part("head")).Gap(8).Items(ui.Center).Children(func() {
			ui.Icon(c, w.agentGlyph(key)).Size(14, 14).Color(pal.fg).Shrink(0)
			ui.Text(c, w.agentName(key)).FontSize(12.5).Weight(gfx.WeightMedium).Color(pal.fg)
		})
		ui.Column(c.Part("lines")).FillWidth().Gap(4).PadLeft(22).Children(func() {
			for i, line := range w.planLines(kept) {
				w.detailLine(c.KeyInt(i), line.label, func() {
					if line.mono {
						w.detailMono(c, line.value)
						return
					}
					w.detailText(c, line.value)
				})
			}
		})
	})
}

// planLines are the lines of what a plan keeps of an agent, in the order the agent's row shows its
// values, then the library's switches.
func (w *window) planLines(kept agents.AgentPlan) []planLine {
	var lines []planLine
	for _, value := range []struct{ label, value string }{
		{i18n.Shared(w.lang, "desktop.aiWindow.providers.model"), kept.Model},
		{i18n.Shared(w.lang, "desktop.aiWindow.plans.field.effort"), kept.Effort},
		{i18n.Shared(w.lang, "desktop.aiWindow.plans.field.speed"), kept.Speed},
		{i18n.Shared(w.lang, "desktop.aiWindow.providers.provider"), kept.Provider},
		{i18n.Shared(w.lang, "desktop.aiWindow.providers.profile"), kept.Profile},
	} {
		if value.value != "" {
			lines = append(lines, planLine{label: value.label, value: value.value, mono: true})
		}
	}
	if kept.HiddenModels != nil {
		value := i18n.Shared(w.lang, "desktop.aiWindow.plans.modelsAllShown")
		if n := len(*kept.HiddenModels); n > 0 {
			value = i18n.SharedFormat(w.lang, "desktop.aiWindow.plans.modelsHidden", map[string]string{"count": strconv.Itoa(n)})
		}
		lines = append(lines, planLine{label: i18n.Shared(w.lang, "desktop.aiWindow.plans.field.models"), value: value})
	}
	for _, kind := range []struct {
		label    string
		switches map[string]bool
		title    func(string) string
	}{
		{i18n.Shared(w.lang, "desktop.aiWindow.library.servers"), kept.MCPServers, nil},
		{i18n.Shared(w.lang, "desktop.aiWindow.library.hooks"), kept.Hooks, w.planHookTitle},
		{i18n.Shared(w.lang, "desktop.aiWindow.library.skills"), kept.Skills, nil},
	} {
		if len(kind.switches) > 0 {
			lines = append(lines, planLine{label: kind.label, value: w.planSwitchesText(kind.switches, kind.title)})
		}
	}
	if kept.Instructions != nil {
		value := i18n.Shared(w.lang, "desktop.aiWindow.plans.notFollows")
		if *kept.Instructions {
			value = i18n.Shared(w.lang, "desktop.aiWindow.plans.follows")
		}
		lines = append(lines, planLine{label: i18n.Shared(w.lang, "desktop.aiWindow.library.instructions"), value: value})
	}
	return lines
}

// planSwitchesText says which items of a kind a plan turns on and which off, each by its title.
func (w *window) planSwitchesText(switches map[string]bool, title func(string) string) string {
	var on, off []string
	for name, value := range switches {
		if title != nil {
			name = title(name)
		}
		if value {
			on = append(on, name)
		} else {
			off = append(off, name)
		}
	}
	sort.Strings(on)
	sort.Strings(off)
	separator := i18n.Shared(w.lang, "desktop.aiWindow.library.separator")
	var parts []string
	if len(on) > 0 {
		parts = append(parts, i18n.SharedFormat(w.lang, "desktop.aiWindow.plans.on", map[string]string{"names": strings.Join(on, separator)}))
	}
	if len(off) > 0 {
		parts = append(parts, i18n.SharedFormat(w.lang, "desktop.aiWindow.plans.off", map[string]string{"names": strings.Join(off, separator)}))
	}
	return strings.Join(parts, i18n.Shared(w.lang, "desktop.aiWindow.plans.separator"))
}

// planHookTitle is the title of the library hook of id, its ID when the library no longer has it.
func (w *window) planHookTitle(id string) string {
	for _, hook := range w.model.library.view.Library.Hooks {
		if hook.ID == id {
			return w.hookTitle(hook)
		}
	}
	return id
}

// planSetTitle is the name of the library's instruction set of id, its ID when the library no
// longer has it.
func (w *window) planSetTitle(id string) string {
	for _, set := range w.model.library.view.Library.Instructions.Sets {
		if set.ID == id && strings.TrimSpace(set.Name) != "" {
			return set.Name
		}
	}
	return id
}

// planSetsText says which instruction sets a plan turns on and which off.
func (w *window) planSetsText(sets map[string]agents.PlanSetSwitch) string {
	switches := make(map[string]bool, len(sets))
	for id, set := range sets {
		switches[id] = set.On
	}
	return w.planSwitchesText(switches, w.planSetTitle)
}

// planApplyDialog asks before a plan is applied. It shows, for each agent of the plan, what
// applying would change from what to what, what it leaves as it is and why, and the agents it
// skips or could not read, then what it would change in the library's instruction sets. Apply is
// there only when something would change.
func (w *window) planApplyDialog(c ui.C) {
	m := w.model
	ps := &m.plans
	d := &ps.apply
	pal := &w.pal
	title := i18n.SharedFormat(w.lang, "desktop.aiWindow.plans.applyTitle", map[string]string{"name": d.name})
	ui.Modal(c, &d.open, title, ui.ModalSpec{Width: planApplyWidth}, func() {
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			ui.Wrap(c, i18n.Shared(w.lang, "desktop.aiWindow.plans.applyText")).FontSize(12).Color(pal.muted).LineHeight(18).FillWidth()
			if d.again {
				ui.Wrap(c, i18n.Shared(w.lang, "desktop.aiWindow.plans.applyAgain")).FontSize(12).Color(pal.amber).LineHeight(18).FillWidth()
			}
			if ps.notice != "" {
				w.noticeBanner(c.Part("notice"), ps.notice, func() { ps.notice = "" })
			}
			switch {
			case d.loading:
				ui.Text(c, i18n.Shared(w.lang, "desktop.aiWindow.plans.previewing")).FontSize(12).Color(pal.faint)
			case d.err != "":
				w.errorBanner(c.Part("error"), d.err, func() { m.readPreview(false) })
			case d.preview != nil:
				if !previewChanges(d.preview) {
					ui.Wrap(c, i18n.Shared(w.lang, "desktop.aiWindow.plans.noChanges")).FontSize(12).Color(pal.fg).LineHeight(18).FillWidth()
				}
				ui.Scroll(c.Part("list")).Scrollbars().FillWidth().MaxHeight(planApplyListHeight).PadRight(6).Gap(12).Children(func() {
					for _, agent := range d.preview.Agents {
						w.previewAgent(c.Key(agent.Agent), agent)
					}
					if len(d.preview.Library.Changes)+len(d.preview.Library.Skipped) > 0 {
						w.previewGroup(c.Part("library"), gfx.Icon{}, i18n.Shared(w.lang, "desktop.aiWindow.plans.field.sets"), "", d.preview.Library.Changes, d.preview.Library.Skipped)
					}
				})
			}
		})
	}, func() {
		if w.textButton(c.Part("cancel"), i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, false) {
			c.After(m.closeApply)
		}
		label := i18n.Shared(w.lang, "desktop.aiWindow.plans.apply")
		if d.applying {
			label = i18n.Shared(w.lang, "desktop.aiWindow.plans.applying")
		}
		if w.textButton(c.Part("apply"), label, gfx.Icon{}, buttonPrimary, d.applying || d.loading || !previewChanges(d.preview)) {
			c.After(m.applyPlan)
		}
	})
}

// previewAgent is one agent of a plan's preview: its icon and name with what applying does to it,
// then its changes and what is left alone.
func (w *window) previewAgent(c ui.C, agent agents.PlanAgentPreview) {
	name := agent.DisplayName
	if _, ok := w.model.agent(agent.Agent); ok || name == "" {
		name = w.agentName(agent.Agent)
	}
	state := ""
	switch agent.State {
	case agents.PlanStateChanges:
		state = i18n.Shared(w.lang, "desktop.aiWindow.plans.state.changes")
	case agents.PlanStateUnchanged:
		state = i18n.Shared(w.lang, "desktop.aiWindow.plans.state.unchanged")
	case agents.PlanStateSkipped:
		state = i18n.SharedFormat(w.lang, "desktop.aiWindow.plans.state.skipped", map[string]string{"reason": w.failureText(agent.Reason)})
	case agents.PlanStateUnreadable:
		state = i18n.SharedFormat(w.lang, "desktop.aiWindow.plans.state.unreadable", map[string]string{"reason": w.failureText(agent.Reason)})
	}
	w.previewGroup(c, w.agentGlyph(agent.Agent), name, state, agent.Changes, agent.Skipped)
}

// previewGroup is a group of a preview: a heading with its icon and what happens to it, a line for
// each change from what to what, then the items left as they are with why.
func (w *window) previewGroup(c ui.C, icon gfx.Icon, name, state string, changes []agents.PlanChange, skipped []agents.PlanItem) {
	pal := &w.pal
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Row(c.Part("head")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			if hasIcon(icon) {
				ui.Icon(c, icon).Size(14, 14).Color(pal.fg).Shrink(0)
			}
			ui.Text(c, name).FontSize(12.5).Weight(gfx.WeightMedium).Color(pal.fg).Shrink(0)
			if state != "" {
				ui.Text(c, state).FontSize(11.5).Color(pal.faint).Shrink(1).MinWidth(0).Ellipsis()
			}
		})
		ui.Column(c.Part("lines")).FillWidth().Gap(3).PadLeft(22).Children(func() {
			for i, change := range changes {
				label, from, to := w.changeText(change)
				w.previewLine(c.KeyInt(i), label, func() {
					ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Gap(6).Items(ui.Center).Children(func() {
						ui.Text(c, from).FontSize(12).Color(pal.muted).Shrink(1).MinWidth(0).Ellipsis()
						ui.Icon(c, icons.ArrowRight).Size(11, 11).Color(pal.faint).Shrink(0)
						ui.Text(c, to).FontSize(12).Weight(gfx.WeightMedium).Color(pal.fg).Shrink(1).MinWidth(0).Ellipsis()
					})
				})
			}
			for i, item := range skipped {
				w.previewLine(c.Key("skipped-"+strconv.Itoa(i)), w.itemName(item.Item, item.Key), func() {
					ui.Wrap(c, i18n.SharedFormat(w.lang, "desktop.aiWindow.plans.leftAlone", map[string]string{"reason": w.failureText(item.Reason)})).
						FontSize(12).Color(pal.faint).LineHeight(17).Grow(1).Shrink(1).MinWidth(0)
				})
			}
		})
	})
}

// previewLine is one line of a preview: what changes, wrapped in a column wide enough for a server's
// or a model's name, and the value beside it.
func (w *window) previewLine(c ui.C, label string, value func()) {
	ui.Row(c).FillWidth().Gap(12).Items(ui.Start).Children(func() {
		ui.Wrap(c, label).FontSize(11.5).Color(w.pal.muted).LineHeight(16).Width(planChangeLabelWidth).Shrink(0).PadTop(1)
		value()
	})
}

// itemLabel names an item of a plan: the value it is, or the library item or model it switches.
func (w *window) itemLabel(item, key string) string {
	switch item {
	case agents.PlanItemProfile:
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.profile")
	case agents.PlanItemProvider:
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.provider")
	case agents.PlanItemModel:
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.model")
	case agents.PlanItemEffort:
		return i18n.Shared(w.lang, "desktop.aiWindow.plans.field.effort")
	case agents.PlanItemSpeed:
		return i18n.Shared(w.lang, "desktop.aiWindow.plans.field.speed")
	case agents.PlanItemInstructions:
		return i18n.Shared(w.lang, "desktop.aiWindow.library.instructions")
	case agents.PlanItemHook:
		key = w.planHookTitle(key)
	case agents.PlanItemInstructionSet:
		key = w.planSetTitle(key)
	}
	if key == "" {
		return item
	}
	return key
}

// itemName names an item of a plan in a preview: a value by what it is, and a library item or a
// model with its kind.
func (w *window) itemName(item, key string) string {
	label := w.itemLabel(item, key)
	switch item {
	case agents.PlanItemMCPServer:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.plans.item.mcpServer", map[string]string{"name": label})
	case agents.PlanItemHook:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.plans.item.hook", map[string]string{"name": label})
	case agents.PlanItemSkill:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.plans.item.skill", map[string]string{"name": label})
	case agents.PlanItemModelShown:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.plans.item.modelShown", map[string]string{"name": key})
	case agents.PlanItemInstructionSet:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.plans.item.instructionSet", map[string]string{"name": label})
	}
	return label
}

// changeText is a change of a preview in words: what it changes, and from what to what.
func (w *window) changeText(change agents.PlanChange) (label, from, to string) {
	return w.itemName(change.Item, change.Key), w.changeValue(change.Item, change.From), w.changeValue(change.Item, change.To)
}

// changeValue is one side of a change in words: a name, nothing set, or a switch.
func (w *window) changeValue(item string, raw json.RawMessage) string {
	if trimmed := strings.TrimSpace(string(raw)); trimmed == "" || trimmed == "null" {
		return i18n.Shared(w.lang, "desktop.aiWindow.plans.notSet")
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var on bool
	if json.Unmarshal(raw, &on) == nil {
		switch item {
		case agents.PlanItemModelShown:
			if on {
				return i18n.Shared(w.lang, "desktop.aiWindow.plans.shown")
			}
			return i18n.Shared(w.lang, "desktop.aiWindow.plans.hidden")
		case agents.PlanItemInstructions:
			if on {
				return i18n.Shared(w.lang, "desktop.aiWindow.plans.follows")
			}
			return i18n.Shared(w.lang, "desktop.aiWindow.plans.notFollows")
		}
		return w.switchWord(on)
	}
	var set agents.PlanSetSwitch
	if len(raw) > 0 && raw[0] == '{' && json.Unmarshal(raw, &set) == nil {
		word := w.switchWord(set.On)
		if len(set.Agents) == 0 {
			return word
		}
		names := make([]string, 0, len(set.Agents))
		for _, key := range set.Agents {
			names = append(names, w.agentName(key))
		}
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.plans.setFor", map[string]string{
			"state": word, "agents": strings.Join(names, i18n.Shared(w.lang, "desktop.aiWindow.library.separator")),
		})
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.plans.notSet")
}

// switchWord is a switch in words: on or off.
func (w *window) switchWord(on bool) string {
	if on {
		return i18n.Shared(w.lang, "desktop.aiWindow.plans.switchOn")
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.plans.switchOff")
}
