package aiwindow

import (
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// chipMotion is how the stack of an item's agent switches opens and closes.
var chipMotion = gfx.Motion{Duration: 150 * time.Millisecond, Easing: gfx.EaseOut}

// chips are the switches of an item's row, one for each agent the item can go in: on, off, in
// conflict with the agent's own, or not usable, with why in its tooltip; then All, which puts the
// item in every agent that can take it, or takes it out of all of them once every one has it. The
// switches lie stacked, each over the one before it, until the pointer or the keyboard is on them,
// when they fan out to be read and clicked; the stack takes the room of the fanned switches, so
// the row does not move. An agent whose plugin does not ask to change its files has none; the note
// over the page names it. name is what the item is named by in a change (a hook's ID).
func (w *window) chips(c ui.C, category itemCategory, name, item string, states map[string]string, click func(agent, state string)) {
	p := &w.pal
	l := &w.model.library
	var shown []agents.LibraryAgent
	for _, agent := range l.view.Agents {
		if chipShown(category, agent) {
			shown = append(shown, agent)
		}
	}
	if len(shown) == 0 {
		return
	}
	ui.Row(c).Shrink(0).Gap(6).Items(ui.Center).Children(func() {
		stack := c.Part("stack")
		group := ui.Row(stack).Shrink(0).Height(chipSize).Gap(chipFan).Items(ui.Center).
			HitWith(ui.ID(stack), "", gfx.HitOptions{Presentational: true})
		chips := make([]ui.Box, 0, len(shown))
		group.Children(func() {
			for i, agent := range shown {
				state := states[agent.Agent]
				var tip string
				var usable bool
				switch category {
				case categoryServers:
					tip, usable = w.serverChipTip(agent, state, l.view.StateDetails.MCPServers[name][agent.Agent])
				case categoryHooks:
					tip, usable = w.chipTip(category, agent, state, l.view.StateDetails.Hooks[name][agent.Agent].Reason)
				case categoryEnvironment:
					tip, usable = w.variableChipTip(agent, state, l.view.StateDetails.Environment[name][agent.Agent])
				case categorySubagents, categoryCommands, categoryRules:
					documents, _ := categoryDocuments(category)
					tip, usable = w.documentChipTip(documents, agent, state, l.view.StateDetails.Documents(documents)[name][agent.Agent])
				default:
					tip, usable = w.chipTip(category, agent, state, "")
				}
				chip := w.chip(stack.KeyInt(i), agent.Agent, state, tip, !usable || l.busy(item))
				chips = append(chips, chip)
				if chip.Clicked() {
					key := agent.Agent
					c.After(func() { click(key, state) })
				}
			}
		})
		// Each switch lies where the layout puts it, fanned out; the stack is the same switches
		// drawn nearer to the last one, which stays where it is.
		fanned := group.StateWithin().Interacting()
		for i, chip := range chips {
			var pose gfx.Pose
			if !fanned {
				pose.Offset.X = float32(len(chips)-1-i) * (chipSize + chipFan - chipStack)
			}
			chip.Pose(pose, chipMotion)
		}
		if len(shown) < 2 {
			return
		}
		changes := w.model.allChanges(category, name, states)
		tip := i18n.Shared(w.lang, "desktop.aiWindow.library.all.on")
		if w.model.allOn(category, states) {
			tip = i18n.Shared(w.lang, "desktop.aiWindow.library.all.off")
		}
		label := i18n.Shared(w.lang, "desktop.aiWindow.library.all")
		disabled := len(changes) == 0 || l.busy(item)
		all := ui.ButtonBase(c.Part("all"), tip).Height(chipSize).Shrink(0).PadX(7).Radius(7).Center().Tooltip(tip).
			Focus(w.focusRing()).Disabled(disabled).
			Hover(ui.Look{}.Background(p.pill)).Pressed(ui.Look{}.Background(p.pillHover))
		all.Children(func() {
			text := ui.Text(c, label).FontSize(11.5).Weight(gfx.WeightMedium).Color(p.fg2)
			if disabled {
				text.Color(p.faint)
			}
		})
		if all.Clicked() {
			c.After(func() { w.model.applyAll(item, changes) })
		}
	})
}

// chip is one agent's switch: its icon raised on a card when the item is on for it, on a pill and
// faded when it is off, ringed in amber when the agent holds a different item of the name. A ring
// of the card's color cuts it off from the switch it lies over while they are stacked. It returns
// the switch, whose click and state the row reads.
func (w *window) chip(c ui.C, key, state, tip string, disabled bool) ui.Box {
	p := &w.pal
	on := state == agents.ItemOn
	button := ui.ButtonBase(c, tip).Size(chipSize, chipSize).Shrink(0).Radius(7).Center().Tooltip(tip).
		Focus(w.focusRing()).Disabled(disabled).Ring(1.5, p.card)
	switch {
	case on:
		button = button.Background(p.card).Border(1, p.line).Shadow(gfx.ShadowXS)
	case state == agents.ItemConflict:
		button = button.Background(p.pill).Border(1, p.amber)
	default:
		button = button.Background(p.pill)
	}
	if !on && !disabled {
		button = button.Hover(ui.Look{}.Background(p.pillHover)).Pressed(ui.Look{}.Background(p.pillHover))
	}
	button.Children(func() {
		icon := ui.Icon(c, w.agentGlyph(key)).Size(14, 14).Shrink(0)
		switch {
		case on:
			icon.Color(p.fg)
		case disabled:
			icon.Color(p.muted).Opacity(0.2)
		default:
			icon.Color(p.muted).Opacity(0.4)
		}
	})
	return button
}
