package aiwindow

import (
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/ui"
)

// agentsUI is the Agents page's own state: how the user arranged the agents (kept in layoutFile
// with the rest of the window's layout), the row whose details are open, the fields being edited
// and the mode that hides several agents at once. Nothing in it is an agent's configuration; that
// is read from Core and changed through the Providers page's path.
type agentsUI struct {
	arranged arrangement
	// detail is the key of the agent whose details are open under its row, empty for none.
	detail string
	// fields are the model fields of the rows, by fieldKey: what is typed and what it was last made
	// equal to.
	fields map[string]*agentField
	// picking is the fieldKey of the model, effort, speed, provider or profile field whose menu is
	// open.
	picking string
	// picker is the open model picker's search and list, made new each time it opens; models is the
	// dialog that shows or hides an agent's models.
	picker modelPicker
	models modelsDialog
	// unrolled says the hidden agents are listed under the list.
	unrolled bool
	// managing says the page is in the mode that hides or shows several agents at once, and
	// selected holds the keys it ticked.
	managing bool
	selected map[string]bool
	// settingTexts holds unsaved drafts for plugin-declared text agent settings, by settingItem key.
	settingTexts map[string]string
}

// agentField is a field of a row that is typed in: the model. text is what the field holds, seen
// the value the plugin reported when text was last made equal to it, so that a new reading
// replaces what was typed and an unchanged one does not; problem is the i18n key of why the
// value was refused.
type agentField struct {
	text, seen, problem string
}

// fieldKey names the field of an agent's value by the operation that sets it, the same name the
// Providers page's changes are counted under while they run.
func fieldKey(agent, op string) string { return agent + "\x00" + op }

// field is the field of agent's value set by op, made when it is first asked for.
func (u *agentsUI) field(agent, op string) *agentField {
	key := fieldKey(agent, op)
	if u.fields == nil {
		u.fields = map[string]*agentField{}
	}
	if u.fields[key] == nil {
		u.fields[key] = &agentField{}
	}
	return u.fields[key]
}

// showing is the field's text for the value the plugin reports now: a value that differs from
// the one last seen replaces what was typed.
func (f *agentField) showing(current string) *string {
	if f.seen != current {
		f.text, f.seen, f.problem = current, current, ""
	}
	return &f.text
}

// actionState is whether an action of an agent's row is offered, and whether it can run now.
type actionState uint8

const (
	// actionAbsent leaves the action out: the host has no such command or the agent has nothing for
	// it to act on.
	actionAbsent actionState = iota
	// actionDisabled shows the action dimmed: it exists for the agent, but the user has not
	// allowed it yet.
	actionDisabled
	actionEnabled
)

// agentActions is what an agent's context menu and row offer, decided from what the host gave
// the window and what Core read.
type agentActions struct {
	up, down bool
	terminal actionState
	update   actionState
	// configFile is the file "Show config file" reveals, empty when there is none to show.
	configFile string
	reveal     actionState
}

// agentActions decides what agent's row offers. Moving needs a shown agent to change places with;
// the terminal needs the host's command and the agent's terminal form; the update needs the host's
// update runner, the agent's update command and a CLI the host found (a missing one is installed, not
// updated); the configuration file needs one Core says exists. A command the host did not give is left out, not
// shown dead.
func (m *Model) agentActions(agent Agent) agentActions {
	a := agentActions{
		up:   m.agentsUI.arranged.canMove(m.agents(), agent.Key, -1),
		down: m.agentsUI.arranged.canMove(m.agents(), agent.Key, +1),
	}
	if m.opts.OpenTerminal != nil && slices.Contains(agent.Forms, "terminal") {
		a.terminal = actionEnabled
		if !agent.MayRun {
			a.terminal = actionDisabled
		}
	}
	if m.opts.CLIs != nil && agent.Updatable && !m.cliMissing(agent.Key) {
		a.update = actionEnabled
		if !agent.MayRun {
			a.update = actionDisabled
		}
	}
	if m.opts.Reveal != nil {
		if a.configFile = m.agentConfigFile(agent.Key); a.configFile != "" {
			a.reveal = actionEnabled
		}
	}
	return a
}

// agentConfigFile is the agent's configuration file the file manager can show: the first of the
// declared files its plugin reported that exists, else its instruction file when that is not
// absent; empty when Core named none.
func (m *Model) agentConfigFile(key string) string {
	if owner, ok := m.providers.providersAgent(key); ok && owner.ReadError == "" {
		for _, file := range owner.Files {
			if file.Exists && file.Path != "" {
				return file.Path
			}
		}
	}
	l := &m.library
	for _, agent := range l.view.Agents {
		if agent.Agent == key && agent.MayConfigure && agent.ReadError == "" &&
			agent.Instructions != nil && agent.Instructions.Path != "" && agent.Instructions.State != "absent" {
			return agent.Instructions.Path
		}
	}
	return ""
}

// arrangedAgents is the catalog split into the agents the page shows and the ones the user hid, each in
// the user's order.
func (m *Model) arrangedAgents() (shown, hidden []Agent) {
	return m.agentsUI.arranged.partition(m.agents())
}

// moveAgent moves the agent of key up (-1) or down (+1) among the shown ones.
func (m *Model) moveAgent(key string, by int) {
	m.agentsUI.arranged.move(m.agents(), key, by)
}

// hideAgents hides the agents of keys from the list, or shows them again. Hiding changes nothing in
// an agent, its plugin or its files. The details of a row that goes away close with it, and what
// was ticked is let go.
func (m *Model) hideAgents(keys []string, hide bool) {
	u := &m.agentsUI
	u.arranged.setHidden(keys, hide)
	if hide && !u.managing && slices.Contains(keys, u.detail) {
		u.detail = ""
	}
	for _, key := range keys {
		delete(u.selected, key)
	}
}

// toggleAgentDetail opens the details of the agent of key under its row, or closes them.
func (m *Model) toggleAgentDetail(key string) {
	u := &m.agentsUI
	if u.detail == key {
		u.detail = ""
		return
	}
	u.detail = key
}

// manageAgents turns the mode that hides or shows several agents at once on or off. Leaving it
// forgets what was ticked.
func (m *Model) manageAgents(on bool) {
	u := &m.agentsUI
	u.managing, u.selected = on, nil
	if on {
		u.detail = ""
	}
}

// tickAgent ticks or unticks the agent of key in the managing mode.
func (m *Model) tickAgent(key string, on bool) {
	u := &m.agentsUI
	if !on {
		delete(u.selected, key)
		return
	}
	if u.selected == nil {
		u.selected = map[string]bool{}
	}
	u.selected[key] = true
}

// tickedAgents are the keys of the ticked agents that the catalog lists, in the user's order.
func (m *Model) tickedAgents() []string {
	var keys []string
	for _, agent := range m.agentsUI.arranged.arranged(m.agents()) {
		if m.agentsUI.selected[agent.Key] {
			keys = append(keys, agent.Key)
		}
	}
	return keys
}

// tickAll ticks every agent the catalog lists, or none.
func (m *Model) tickAll(on bool) {
	u := &m.agentsUI
	u.selected = nil
	if !on {
		return
	}
	for _, agent := range m.agents() {
		m.tickAgent(agent.Key, true)
	}
}

// setAgentValue sets the model, the provider or the profile of agent that op sets, through the
// path the Providers page's dialog takes: the same checks of the value, the same change to Core,
// the same read afterwards. It returns the i18n key of why the value was refused, empty when the
// change went out.
func (m *Model) setAgentValue(agent, op, value string) string {
	p := &m.providers
	p.pick = valueDialog{agent: agent, op: op, value: value}
	m.saveValue()
	problem := p.pick.problem
	p.pick = valueDialog{}
	return problem
}

// revealAgentFile shows the agent's configuration file in the file manager. The system call may
// wait for the file manager, so it runs away from the window thread; a failure goes to the host's
// log by its code and says so in a toast.
func (m *Model) revealAgentFile(path string) {
	reveal := m.opts.Reveal
	if reveal == nil || path == "" {
		return
	}
	m.record("aiWindow.agents.reveal")
	m.spawn(func() {
		err := reveal(path)
		m.post(func() {
			if err != nil {
				m.failed("aiWindow.agents.reveal", err)
				m.toaster.Show(i18n.Shared(m.lang(), "desktop.aiWindow.agents.revealFailed"), "", ui.ToastError)
			}
		})
	})
}

// openAgentTerminal asks the main window to open the agent's CLI in a terminal of the project it
// shows.
func (m *Model) openAgentTerminal(key string) {
	if m.opts.OpenTerminal != nil {
		m.opts.OpenTerminal(key)
	}
}

// updateAgentCLI opens the dialog that asks the user to confirm before the update command the agent's
// plugin declares runs. The command runs in the background, with no terminal and no project.
func (m *Model) updateAgentCLI(key string) {
	m.askUpdate([]string{key})
}

// openMarketplace asks the main application to open the plugin marketplace.
func (m *Model) openMarketplace() {
	if m.opts.OpenMarketplace != nil {
		m.opts.OpenMarketplace()
	}
}

// libraryAgentOf is what Core read of the agent of key from the library, nil before the library is
// read or when it lists no such agent.
func (m *Model) libraryAgentOf(key string) *agents.LibraryAgent {
	l := &m.library
	if !l.answered {
		return nil
	}
	for i := range l.view.Agents {
		if l.view.Agents[i].Agent == key {
			return &l.view.Agents[i]
		}
	}
	return nil
}
