package aiwindow

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// libraryTab is a tab of the Library page.
type libraryTab uint8

const (
	// libraryInstructions edits the shared instruction sets and which agents follow them.
	libraryInstructions libraryTab = iota
	// libraryServers keeps MCP servers and turns them on for each agent.
	libraryServers
	// librarySkills keeps skill folders and links them into each agent.
	librarySkills
	// libraryHooks keeps hooks and turns them on for each agent.
	libraryHooks
)

// The library's limits, as agentLibrary.save checks them.
const (
	maxLibraryItems    = 256
	maxInstructionSets = 64
	maxServerArgs      = 64
	maxNameRunes       = 128
	maxFieldBytes      = 4 << 10
	maxSetTextBytes    = 256 << 10
	maxExtraBytes      = 64 << 10
	maxHookTimeout     = 86_400
	maxEventBytes      = 64
)

// The transports of a library server, in the order the dialog offers them.
var serverTransports = [...]string{"stdio", "http", "sse"}

// libraryModel is the state of the Library page: the library as last read, the instructions as
// the user edits them, the changes still running, and the open dialogs.
type libraryModel struct {
	loadState
	tab  libraryTab
	view agents.LibraryView
	// draft is the instructions as the user edits them; Save writes them.
	draft instructionsDraft
	// openSet is the ID of the set whose editor is open, removingSet the set whose Remove asks
	// once more, and openAgent the key of the agent whose own text is open.
	openSet, removingSet, openAgent string
	saving                          bool
	// problem is the i18n key of what keeps the draft from being saved.
	problem string
	// notice is the code of the latest change that failed.
	notice string
	// pending counts the changes still running by the item they change.
	pending map[string]int
	// foundOpen says, by tab, that the items agents hold outside the library are listed in full
	// under the banner that counts them.
	foundOpen [libraryHooks + 1]bool
	// filter narrows and orders the items of the servers, skills and hooks tabs.
	filter libraryFilter
	// toasts are the toasts of changes that succeeded and wait for the next read of the library.
	toasts []writtenToast
	// pick is what the user selected on the item tabs, for the batch buttons.
	pick libraryPick
	// foundDetail says, by tab and group key, that an item agents hold outside the library shows
	// each agent's own copy under its row.
	foundDetail map[string]bool

	server  serverDialog
	hook    hookDialog
	confirm confirmDialog
}

// writtenToast is the toast of a change that waits for the next read of the library, which says
// whether the change was the first to touch the files of an agent. unbacked are the agents of the
// library that had no backup when the change ended: one that has a backup in the next read was
// changed for the first time, and the toast says its original is backed up.
type writtenToast struct {
	title    string
	unbacked []string
}

// instructionsDraft is the instructions the user edits: the sets, the active one, and each
// agent's switch and own text, kept where the fields that edit them can point.
type instructionsDraft struct {
	sets   []*agents.InstructionSet
	active string
	agents map[string]*agents.AgentInstructions
}

// serverDialog edits a library server: a new one, or the one named editing.
type serverDialog struct {
	open               bool
	editing            string
	name               string
	transport          int
	command, args, url string
	problem            string
	// give are the keys of the agents a new server is also turned on for once it is saved.
	give map[string]bool
}

// hookDialog edits a library hook: a new one, or the one of ID editing.
type hookDialog struct {
	open                             bool
	editing                          string
	event, matcher, command, timeout string
	problem                          string
}

// confirmDialog asks before a change that removes or replaces something.
type confirmDialog struct {
	open                bool
	title, text, action string
	run                 func()
}

func (l *libraryModel) init() {
	l.pending = map[string]int{}
	l.foundDetail = map[string]bool{}
	l.draft = draftOf(agents.LibraryInstructions{})
}

// draftOf is the draft of saved instructions.
func draftOf(saved agents.LibraryInstructions) instructionsDraft {
	draft := instructionsDraft{
		sets:   make([]*agents.InstructionSet, 0, len(saved.Sets)),
		active: saved.Active,
		agents: make(map[string]*agents.AgentInstructions, len(saved.Agents)),
	}
	for _, set := range saved.Sets {
		copied := set
		draft.sets = append(draft.sets, &copied)
	}
	for key, settings := range saved.Agents {
		copied := settings
		draft.agents[key] = &copied
	}
	return draft
}

// instructions are the draft as the library saves it, the names without spaces at their ends.
func (d instructionsDraft) instructions() agents.LibraryInstructions {
	out := agents.LibraryInstructions{
		Sets:   make([]agents.InstructionSet, 0, len(d.sets)),
		Active: d.active,
		Agents: make(map[string]agents.AgentInstructions, len(d.agents)),
	}
	for _, set := range d.sets {
		saved := *set
		saved.Name = strings.TrimSpace(saved.Name)
		out.Sets = append(out.Sets, saved)
	}
	for key, settings := range d.agents {
		if settings.Enabled || settings.Extra != "" {
			out.Agents[key] = *settings
		}
	}
	return out
}

// same says the draft holds what saved holds.
func (d instructionsDraft) same(saved agents.LibraryInstructions) bool {
	if d.active != saved.Active || len(d.sets) != len(saved.Sets) {
		return false
	}
	for i, set := range d.sets {
		if *set != saved.Sets[i] {
			return false
		}
	}
	for key, settings := range d.agents {
		if *settings != saved.Agents[key] {
			return false
		}
	}
	for key, settings := range saved.Agents {
		if _, ok := d.agents[key]; !ok && settings != (agents.AgentInstructions{}) {
			return false
		}
	}
	return true
}

// agent is the draft's settings of the agent of key, made when it has none.
func (d *instructionsDraft) agent(key string) *agents.AgentInstructions {
	settings := d.agents[key]
	if settings == nil {
		settings = &agents.AgentInstructions{}
		d.agents[key] = settings
	}
	return settings
}

// dirty says the draft differs from the instructions last read.
func (l *libraryModel) dirty() bool {
	return l.answered && !l.draft.same(l.view.Library.Instructions)
}

// busy says a change of item is still running.
func (l *libraryModel) busy(item string) bool { return l.pending[item] > 0 }

// libraryAgent is the library's agent of key, and whether there is one.
func (l *libraryModel) libraryAgent(key string) (agents.LibraryAgent, bool) {
	for _, agent := range l.view.Agents {
		if agent.Agent == key {
			return agent, true
		}
	}
	return agents.LibraryAgent{}, false
}

// showLibraryTab switches the Library page to tab.
func (m *Model) showLibraryTab(tab libraryTab) {
	m.library.tab = tab
}

// libraryFilter is what the user asked the item tabs to show: the text typed in the search field
// (query as typed, typed the text the last read was asked for, delay counting the waits for the
// last key), the agent whose items to keep with whether it has them (present) or not, and the
// order. Core keeps and orders the items; the page shows its matches as they come.
type libraryFilter struct {
	query, typed string
	delay        int
	agent        string
	presence     string
	sort         string
}

// libraryQuery is the read the filter asks for: the text as last settled, the agent with its
// presence, and the order.
func (l *libraryModel) libraryQuery() agents.LibraryQuery {
	f := &l.filter
	query := agents.LibraryQuery{Query: strings.TrimSpace(f.typed), Sort: f.sort}
	if f.agent != "" && f.presence != "" {
		query.Agent, query.Presence = f.agent, f.presence
	}
	return query
}

// filtered says the shown items are Core's matches of a filter.
func (l *libraryModel) filtered() bool { return l.view.Matches != nil }

// typedLibraryQuery reads the library again for the text in the search field once the user has
// stopped typing for searchDelay; an emptied field reads at once. The view calls it on every paint.
func (m *Model) typedLibraryQuery() {
	f := &m.library.filter
	if f.query == f.typed {
		return
	}
	f.delay++
	mine := f.delay
	if strings.TrimSpace(f.query) == "" {
		f.typed = f.query
		m.loadLibrary()
		return
	}
	done := m.ctx.Done()
	m.spawn(func() {
		timer := time.NewTimer(searchDelay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-done:
			return
		}
		m.post(func() {
			if f.delay == mine {
				f.typed = f.query
				m.loadLibrary()
			}
		})
	})
}

// filterLibrary keeps the items agent has (presence present) or lacks (missing); an empty agent
// keeps every item. The library is read again at once.
func (m *Model) filterLibrary(agent, presence string) {
	f := &m.library.filter
	if agent == "" {
		presence = ""
	}
	if f.agent == agent && f.presence == presence {
		return
	}
	f.agent, f.presence = agent, presence
	m.loadLibrary()
}

// clearLibraryFilter drops the text and the agent filter, keeps the order, and reads the library
// again at once.
func (m *Model) clearLibraryFilter() {
	f := &m.library.filter
	f.query, f.typed, f.agent, f.presence = "", "", "", ""
	f.delay++
	m.loadLibrary()
}

// sortLibrary orders the items by sort (agents.SortByName, agents.SortByAgents, or "" for the
// library's order) and reads the library again.
func (m *Model) sortLibrary(sort string) {
	if m.library.filter.sort == sort {
		return
	}
	m.library.filter.sort = sort
	m.loadLibrary()
}

// loadLibrary reads the library, its skills, the states and the agents' files, with the items the
// filter keeps in its order. A draft the user edits is kept.
func (m *Model) loadLibrary() {
	l := &m.library
	source := m.opts.Source
	query := l.libraryQuery()
	l.begin()
	read := func(ctx context.Context) (agents.LibraryView, error) { return source.ReadLibrary(ctx, query) }
	load(m, &l.seq, "agentLibrary.read", read, func(view agents.LibraryView, err error) {
		dirty := l.dirty()
		l.finish(err)
		if err == nil {
			l.view = view
			l.prunePick()
			if !dirty {
				l.draft = draftOf(view.Library.Instructions)
			}
		}
		m.showLibraryToasts(err == nil)
	})
}

// libraryWritten says, in a toast, that a change of the library or of agents' files was written.
// The toast waits for the next read of the library: Core backs up an agent's files before the
// first change to them, and the read tells which agents have a backup now.
func (m *Model) libraryWritten(title string) {
	l := &m.library
	toast := writtenToast{title: title}
	for _, agent := range l.view.Agents {
		if agent.MayConfigure && agent.Backup == nil {
			toast.unbacked = append(toast.unbacked, agent.Agent)
		}
	}
	l.toasts = append(l.toasts, toast)
}

// showLibraryToasts shows the toasts that waited for a read of the library, which ended well when
// read. A toast says the original is backed up when an agent without a backup before its change
// has one in the library as read.
func (m *Model) showLibraryToasts(read bool) {
	l := &m.library
	for _, toast := range l.toasts {
		body := ""
		if read && l.firstBackup(toast.unbacked) {
			body = i18n.Shared(m.lang(), "desktop.aiWindow.providers.backedUp")
		}
		m.toaster.Show(toast.title, body, ui.ToastSuccess)
	}
	l.toasts = nil
}

// firstBackup says one of the agents of keys has a backup in the library as last read.
func (l *libraryModel) firstBackup(keys []string) bool {
	for _, key := range keys {
		if agent, ok := l.libraryAgent(key); ok && agent.Backup != nil {
			return true
		}
	}
	return false
}

// change runs work, a change of the library or of agents' files, in the background with items
// marked busy, then reads the library again, and the providers when they were read: their plugins
// read some of the files the change wrote, and the agents' backups are the same in both. A failure
// shows its code over the page; done, when not nil, sees how the change ended.
func (m *Model) change(operation string, items []string, work func(context.Context, Source) error, done func(error)) {
	l := &m.library
	for _, item := range items {
		l.pending[item]++
	}
	l.notice = ""
	parent, source := m.ctx, m.opts.Source
	m.spawn(func() {
		ctx, cancel := context.WithTimeout(parent, callTimeout)
		err := work(ctx, source)
		cancel()
		m.post(func() {
			for _, item := range items {
				if l.pending[item]--; l.pending[item] <= 0 {
					delete(l.pending, item)
				}
			}
			if err != nil {
				m.failed(operation, err)
				l.notice = errorCode(err)
			}
			if done != nil {
				done(err)
			}
			m.loadLibrary()
			m.rereadProviders()
		})
	})
}

// apply makes one change to one agent's files.
func (m *Model) apply(agent, item string, change agents.LibraryChange) {
	m.change("agentLibrary.apply", []string{item}, func(ctx context.Context, source Source) error {
		_, err := source.ApplyLibrary(ctx, agent, change)
		return err
	}, func(err error) {
		if err == nil {
			m.record("aiWindow.library.apply")
			m.libraryWritten(i18n.SharedFormat(m.lang(), "desktop.aiWindow.toast.written", map[string]string{"agents": m.agentName(agent)}))
		}
	})
}

// applyAll makes the change each agent of changes needs, one after the other, as the row's All
// button asks: put the item in every agent that lacks it, or take it out of all of them. The
// first failure stops the rest; the library read after it shows where each agent stands.
func (m *Model) applyAll(item string, changes []agentChange) {
	m.applyMany([]string{item}, changes, "aiWindow.library.applyAll")
}

// applyMany makes the changes of several items, one after the other, with items marked busy. The
// toast names each agent changed once; action is what the host's log records.
func (m *Model) applyMany(items []string, changes []agentChange, action string) {
	if len(changes) == 0 {
		return
	}
	var names []string
	seen := map[string]bool{}
	for _, change := range changes {
		if !seen[change.agent] {
			seen[change.agent] = true
			names = append(names, m.agentName(change.agent))
		}
	}
	m.change("agentLibrary.apply", items, func(ctx context.Context, source Source) error {
		for _, change := range changes {
			if _, err := source.ApplyLibrary(ctx, change.agent, change.change); err != nil {
				return err
			}
		}
		return nil
	}, func(err error) {
		if err == nil {
			m.record(action)
			m.libraryWritten(i18n.SharedFormat(m.lang(), "desktop.aiWindow.toast.written", map[string]string{
				"agents": strings.Join(names, i18n.Shared(m.lang(), "desktop.aiWindow.library.separator")),
			}))
		}
	})
}

// agentChange is a change of one agent's files.
type agentChange struct {
	agent  string
	change agents.LibraryChange
}

// allUsable says the row's All button may change the item in an agent: it has the item's switch,
// its files were read, the page may write them, and the item is on or off there. A different item
// of the name, which only its own switch replaces after asking, and an item the agent cannot take
// are left alone.
func allUsable(category itemCategory, agent agents.LibraryAgent, state string) bool {
	if !chipShown(category, agent) || agent.ReadError != "" {
		return false
	}
	if category == categorySkills {
		if agent.Skills == nil || agent.Skills.Error != "" {
			return false
		}
	} else if !agent.Editable {
		return false
	}
	return state == agents.ItemOn || state == agents.ItemOff
}

// allChanges are what the row's All button changes for the item of category named name (a hook's
// ID): it puts the item in every usable agent that lacks it, or, when every one has it, takes it
// out of all of them. states are the item's states by agent.
func (m *Model) allChanges(category itemCategory, name string, states map[string]string) []agentChange {
	l := &m.library
	var on, off []string
	for _, agent := range l.view.Agents {
		state := states[agent.Agent]
		if !allUsable(category, agent, state) {
			continue
		}
		if state == agents.ItemOn {
			on = append(on, agent.Agent)
		} else {
			off = append(off, agent.Agent)
		}
	}
	keys, put := on, false
	if len(off) > 0 {
		keys, put = off, true
	}
	change, ok := l.itemChange(category, name, put)
	if !ok {
		return nil
	}
	changes := make([]agentChange, len(keys))
	for i, key := range keys {
		changes[i] = agentChange{agent: key, change: change}
	}
	return changes
}

// itemChange is the change that puts the item of category named name (a hook's ID) in an agent's
// files, or takes it out; ok is false for a hook the library no longer holds, which cannot be
// taken out since its text is what the agent's file holds.
func (l *libraryModel) itemChange(category itemCategory, name string, put bool) (agents.LibraryChange, bool) {
	switch category {
	case categorySkills:
		change := agents.LibraryChange{Category: "skills", Op: "unlink", Name: name}
		if put {
			change.Op = "link"
		}
		return change, true
	case categoryHooks:
		if put {
			return agents.LibraryChange{Category: "hooks", Op: "put", ID: name}, true
		}
		hook, ok := l.libraryHook(name)
		if !ok {
			return agents.LibraryChange{}, false
		}
		return agents.LibraryChange{Category: "hooks", Op: "remove", Hook: hookSpec(hook)}, true
	}
	change := agents.LibraryChange{Category: "mcpServers", Op: "remove", Name: name}
	if put {
		change.Op = "put"
	}
	return change, true
}

// allOn says every usable agent has the item already, so the All button takes it out of them.
func (m *Model) allOn(category itemCategory, states map[string]string) bool {
	some := false
	for _, agent := range m.library.view.Agents {
		state := states[agent.Agent]
		if !allUsable(category, agent, state) {
			continue
		}
		if state == agents.ItemOff {
			return false
		}
		some = true
	}
	return some
}

// savedToast says the library was saved.
func (m *Model) savedToast() {
	m.libraryWritten(i18n.Shared(m.lang(), "desktop.aiWindow.toast.saved"))
}

// removedToast says an item left the library.
func (m *Model) removedToast() {
	m.libraryWritten(i18n.Shared(m.lang(), "desktop.aiWindow.toast.removed"))
}

// ask opens the confirmation dialog, which runs run once the user confirms.
func (m *Model) ask(title, text, action string, run func()) {
	m.library.confirm = confirmDialog{open: true, title: title, text: text, action: action, run: run}
}

// savedLibrary is a copy of the library last read that a change edits and saves: its lists are
// its own, and none is nil, as Core expects.
func (l *libraryModel) savedLibrary() agents.Library {
	saved := l.view.Library
	library := agents.Library{
		MCPServers: append([]agents.LibraryServer{}, saved.MCPServers...),
		Hooks:      append([]agents.LibraryHook{}, saved.Hooks...),
		Instructions: agents.LibraryInstructions{
			Sets:   append([]agents.InstructionSet{}, saved.Instructions.Sets...),
			Active: saved.Instructions.Active,
			Agents: make(map[string]agents.AgentInstructions, len(saved.Instructions.Agents)),
		},
	}
	for key, settings := range saved.Instructions.Agents {
		library.Instructions.Agents[key] = settings
	}
	return library
}

// agentsWith are the keys of the agents an item is on for, by the states of its category.
func agentsWith(states map[string]string, state string) []string {
	var keys []string
	for key, value := range states {
		if value == state {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys
}

// Instructions.

// saveInstructions saves the draft and writes the instruction file of every agent that follows
// the library and holds what Lithe wrote or nothing; a file with other text waits for the user
// to replace it.
func (m *Model) saveInstructions() {
	l := &m.library
	if l.saving || !l.dirty() {
		return
	}
	if l.problem = l.draft.problemKey(); l.problem != "" {
		return
	}
	library := l.savedLibrary()
	library.Instructions = l.draft.instructions()
	revision := l.view.Revision
	var write []string
	for _, agent := range l.view.Agents {
		file := agent.Instructions
		if !agent.MayConfigure || file == nil || !library.Instructions.Agents[agent.Agent].Enabled {
			continue
		}
		switch file.State {
		case "current", "written", "empty", "absent":
			write = append(write, agent.Agent)
		}
	}
	l.saving = true
	m.change("agentLibrary.save", []string{"instructions"}, func(ctx context.Context, source Source) error {
		if _, err := source.SaveLibrary(ctx, revision, library); err != nil {
			return err
		}
		for _, key := range write {
			if _, err := source.ApplyLibrary(ctx, key, agents.LibraryChange{Category: "instructions", Op: "write"}); err != nil {
				return err
			}
		}
		return nil
	}, func(err error) {
		l.saving = false
		if err == nil {
			l.view.Library = library
			l.draft = draftOf(library.Instructions)
			m.record("aiWindow.library.instructions.save")
			m.savedToast()
		}
	})
}

// problemKey is the i18n key of what keeps the draft from being saved, "" when nothing does.
func (d instructionsDraft) problemKey() string {
	if len(d.sets) > maxInstructionSets {
		return "desktop.aiWindow.library.problem.full"
	}
	for _, set := range d.sets {
		if !validName(strings.TrimSpace(set.Name)) {
			return "desktop.aiWindow.library.problem.name"
		}
		if len(set.Text) > maxSetTextBytes {
			return "desktop.aiWindow.library.problem.setText"
		}
	}
	for _, settings := range d.agents {
		if len(settings.Extra) > maxExtraBytes {
			return "desktop.aiWindow.library.problem.extra"
		}
	}
	return ""
}

// discardInstructions puts the instructions last read back in the draft.
func (m *Model) discardInstructions() {
	l := &m.library
	l.draft = draftOf(l.view.Library.Instructions)
	l.openSet, l.removingSet, l.problem = "", "", ""
}

// newSet adds an empty set to the draft and opens it; the first set is the active one.
func (m *Model) newSet() {
	l := &m.library
	if len(l.draft.sets) >= maxInstructionSets {
		l.problem = "desktop.aiWindow.library.problem.full"
		return
	}
	taken := map[string]bool{}
	for _, set := range l.draft.sets {
		taken[set.ID] = true
	}
	id := newID("set", taken)
	name := i18n.SharedFormat(m.lang(), "desktop.aiWindow.library.newSetName", map[string]string{"number": strconv.Itoa(len(l.draft.sets) + 1)})
	l.draft.sets = append(l.draft.sets, &agents.InstructionSet{ID: id, Name: name})
	if l.draft.active == "" {
		l.draft.active = id
	}
	l.openSet, l.removingSet = id, ""
}

// removeSet takes a set out of the draft; when it was the active one, the first set left is.
func (m *Model) removeSet(id string) {
	d := &m.library.draft
	for i, set := range d.sets {
		if set.ID == id {
			d.sets = append(d.sets[:i:i], d.sets[i+1:]...)
			break
		}
	}
	if d.active == id {
		d.active = ""
		if len(d.sets) > 0 {
			d.active = d.sets[0].ID
		}
	}
	m.library.openSet, m.library.removingSet = "", ""
}

// writeInstructions writes an agent's instruction file from the saved library; replace writes it
// over text Lithe did not write.
func (m *Model) writeInstructions(agent string, replace bool) {
	m.apply(agent, "instructions:"+agent, agents.LibraryChange{Category: "instructions", Op: "write", Replace: replace})
}

// MCP servers.

// openServer opens the server dialog on the library's server of name, or on a new server for "".
func (m *Model) openServer(name string) {
	d := serverDialog{open: true, editing: name}
	for _, server := range m.library.view.Library.MCPServers {
		if server.Name != name {
			continue
		}
		d.name, d.command, d.url = server.Name, server.Command, server.URL
		d.args = strings.Join(server.Args, "\n")
		for i, transport := range serverTransports {
			if transport == server.Transport {
				d.transport = i
			}
		}
	}
	m.library.server = d
}

// libraryServer is the server the dialog describes, or the i18n key of why it is not one.
func (d *serverDialog) libraryServer() (agents.LibraryServer, string) {
	server := agents.LibraryServer{Name: d.name, Transport: serverTransports[d.transport]}
	if !validName(server.Name) {
		return server, "desktop.aiWindow.library.problem.name"
	}
	if server.Transport == "stdio" {
		server.Command = strings.TrimSpace(d.command)
		if server.Command == "" {
			return server, "desktop.aiWindow.library.problem.command"
		}
		for _, line := range strings.Split(d.args, "\n") {
			if arg := strings.TrimRight(line, "\r"); strings.TrimSpace(arg) != "" {
				server.Args = append(server.Args, arg)
			}
		}
		if len(server.Args) > maxServerArgs {
			return server, "desktop.aiWindow.library.problem.args"
		}
		for _, field := range append([]string{server.Command}, server.Args...) {
			if !validField(field) {
				return server, "desktop.aiWindow.library.problem.tooLong"
			}
		}
		return server, ""
	}
	server.URL = strings.TrimSpace(d.url)
	if !strings.HasPrefix(server.URL, "http://") && !strings.HasPrefix(server.URL, "https://") {
		return server, "desktop.aiWindow.library.problem.url"
	}
	if !validField(server.URL) {
		return server, "desktop.aiWindow.library.problem.tooLong"
	}
	return server, ""
}

// saveServer saves the dialog's server in the library and puts it again in the agents that had
// the server it edits, under its new name when it was renamed.
func (m *Model) saveServer() {
	l := &m.library
	d := &l.server
	server, problem := d.libraryServer()
	library := l.savedLibrary()
	at := -1
	for i, other := range library.MCPServers {
		switch {
		case other.Name == d.editing && d.editing != "":
			at = i
		case other.Name == server.Name && problem == "":
			problem = "desktop.aiWindow.library.problem.nameTaken"
		}
	}
	if problem == "" && at < 0 && len(library.MCPServers) >= maxLibraryItems {
		problem = "desktop.aiWindow.library.problem.full"
	}
	if d.problem = problem; problem != "" {
		return
	}
	if at >= 0 {
		library.MCPServers[at] = server
	} else {
		library.MCPServers = append(library.MCPServers, server)
	}
	old := d.editing
	on := agentsWith(l.view.States.MCPServers[old], agents.ItemOn)
	// A new server goes into the agents the user ticked, as turning it on in the list would.
	var give []string
	if old == "" {
		give = l.giveTargets(server.Name)
	}
	renamed := old != "" && old != server.Name
	revision := l.view.Revision
	d.open = false
	m.change("agentLibrary.save", []string{"server:" + old, "server:" + server.Name}, func(ctx context.Context, source Source) error {
		if _, err := source.SaveLibrary(ctx, revision, library); err != nil {
			return err
		}
		for _, key := range on {
			if renamed {
				if _, err := source.ApplyLibrary(ctx, key, agents.LibraryChange{Category: "mcpServers", Op: "remove", Name: old}); err != nil {
					return err
				}
			}
			if _, err := source.ApplyLibrary(ctx, key, agents.LibraryChange{Category: "mcpServers", Op: "put", Name: server.Name}); err != nil {
				return err
			}
		}
		for _, key := range give {
			if _, err := source.ApplyLibrary(ctx, key, agents.LibraryChange{Category: "mcpServers", Op: "put", Name: server.Name}); err != nil {
				return err
			}
		}
		return nil
	}, func(err error) {
		if err == nil {
			m.record("aiWindow.library.mcpServers.save")
			m.savedToast()
		}
	})
}

// removeServer takes the library's server of name out of the agents that have it, then out of the
// library.
func (m *Model) removeServer(name string) {
	m.removeServers([]string{name}, "aiWindow.library.mcpServers.remove")
}

// removeServers takes the library's servers of names out of the agents that have them, then out of
// the library, which one save does for all of them. action is what the host's log records.
func (m *Model) removeServers(names []string, action string) {
	l := &m.library
	gone := make(map[string]bool, len(names))
	for _, name := range names {
		gone[name] = true
	}
	library := l.savedLibrary()
	kept := library.MCPServers[:0]
	for _, server := range library.MCPServers {
		if !gone[server.Name] {
			kept = append(kept, server)
		}
	}
	library.MCPServers = kept
	var items []string
	var removals []agentChange
	for _, name := range names {
		items = append(items, "server:"+name)
		for _, key := range agentsWith(l.view.States.MCPServers[name], agents.ItemOn) {
			removals = append(removals, agentChange{agent: key, change: agents.LibraryChange{Category: "mcpServers", Op: "remove", Name: name}})
		}
	}
	revision := l.view.Revision
	l.server.open = false
	m.change("agentLibrary.save", items, func(ctx context.Context, source Source) error {
		for _, removal := range removals {
			if _, err := source.ApplyLibrary(ctx, removal.agent, removal.change); err != nil {
				return err
			}
		}
		_, err := source.SaveLibrary(ctx, revision, library)
		return err
	}, func(err error) {
		if err == nil {
			m.record(action)
			m.removedToast()
		}
	})
}

// bringServer copies a server an agent has into the library.
func (m *Model) bringServer(found agents.AgentServer) {
	m.bringServers([]agents.AgentServer{found}, "aiWindow.library.mcpServers.bringIn")
}

// bringServers copies the servers agents have into the library, which one save does for all of
// them. A name the library already holds is left out. action is what the host's log records.
func (m *Model) bringServers(found []agents.AgentServer, action string) {
	l := &m.library
	library := l.savedLibrary()
	taken := make(map[string]bool, len(library.MCPServers))
	for _, server := range library.MCPServers {
		taken[server.Name] = true
	}
	var items []string
	for _, server := range found {
		if taken[server.Name] {
			continue
		}
		taken[server.Name] = true
		items = append(items, "server:"+server.Name)
		library.MCPServers = append(library.MCPServers, agents.LibraryServer{
			Name: server.Name, Transport: server.Transport, Command: server.Command, Args: server.Args, URL: server.URL,
		})
	}
	if len(items) == 0 {
		return
	}
	if len(library.MCPServers) > maxLibraryItems {
		l.notice = "agentLibrary.invalidLibrary"
		return
	}
	items = append(items, tabBusyKey(libraryServers))
	revision := l.view.Revision
	m.change("agentLibrary.save", items, func(ctx context.Context, source Source) error {
		_, err := source.SaveLibrary(ctx, revision, library)
		return err
	}, func(err error) {
		if err == nil {
			m.record(action)
			m.savedToast()
		}
	})
}

// Hooks.

// openHook opens the hook dialog on the library's hook of id, or on a new hook for "".
func (m *Model) openHook(id string) {
	d := hookDialog{open: true, editing: id}
	for _, hook := range m.library.view.Library.Hooks {
		if hook.ID != id {
			continue
		}
		d.event, d.matcher, d.command = hook.Event, hook.Matcher, hook.Command
		if hook.TimeoutSeconds > 0 {
			d.timeout = strconv.FormatUint(uint64(hook.TimeoutSeconds), 10)
		}
	}
	m.library.hook = d
}

// libraryHook is the hook the dialog describes with id, or the i18n key of why it is not one.
func (d *hookDialog) libraryHook(id string) (agents.LibraryHook, string) {
	hook := agents.LibraryHook{ID: id, Event: strings.TrimSpace(d.event), Matcher: strings.TrimSpace(d.matcher), Command: strings.TrimSpace(d.command)}
	if !validEvent(hook.Event) {
		return hook, "desktop.aiWindow.library.problem.event"
	}
	if hook.Command == "" {
		return hook, "desktop.aiWindow.library.problem.hookCommand"
	}
	if !validField(hook.Command) || !validField(hook.Matcher) {
		return hook, "desktop.aiWindow.library.problem.tooLong"
	}
	if timeout := strings.TrimSpace(d.timeout); timeout != "" {
		seconds, err := strconv.ParseUint(timeout, 10, 32)
		if err != nil || seconds < 1 || seconds > maxHookTimeout {
			return hook, "desktop.aiWindow.library.problem.timeout"
		}
		hook.TimeoutSeconds = uint32(seconds)
	}
	return hook, ""
}

// hookSpec names a library hook as an agent's configuration holds it.
func hookSpec(hook agents.LibraryHook) *agents.HookSpec {
	return &agents.HookSpec{Event: hook.Event, Matcher: hook.Matcher, Command: hook.Command, TimeoutSeconds: hook.TimeoutSeconds}
}

// libraryHook is the library's hook of id, and whether there is one.
func (l *libraryModel) libraryHook(id string) (agents.LibraryHook, bool) {
	for _, hook := range l.view.Library.Hooks {
		if hook.ID == id {
			return hook, true
		}
	}
	return agents.LibraryHook{}, false
}

// hookIDs are the IDs the library's hooks take.
func (l *libraryModel) hookIDs() map[string]bool {
	taken := make(map[string]bool, len(l.view.Library.Hooks))
	for _, hook := range l.view.Library.Hooks {
		taken[hook.ID] = true
	}
	return taken
}

// saveHook saves the dialog's hook in the library; the agents that ran the hook it edits run the
// edited one instead.
func (m *Model) saveHook() {
	l := &m.library
	d := &l.hook
	id := d.editing
	if id == "" {
		id = newID("hook", l.hookIDs())
	}
	hook, problem := d.libraryHook(id)
	library := l.savedLibrary()
	at := -1
	for i, other := range library.Hooks {
		if other.ID == id {
			at = i
		}
	}
	if problem == "" && at < 0 && len(library.Hooks) >= maxLibraryItems {
		problem = "desktop.aiWindow.library.problem.full"
	}
	if d.problem = problem; problem != "" {
		return
	}
	var old *agents.HookSpec
	if at >= 0 {
		old = hookSpec(library.Hooks[at])
		library.Hooks[at] = hook
	} else {
		library.Hooks = append(library.Hooks, hook)
	}
	on := agentsWith(l.view.States.Hooks[id], agents.ItemOn)
	revision := l.view.Revision
	d.open = false
	m.change("agentLibrary.save", []string{"hook:" + id}, func(ctx context.Context, source Source) error {
		if _, err := source.SaveLibrary(ctx, revision, library); err != nil {
			return err
		}
		for _, key := range on {
			if old != nil && *old != *hookSpec(hook) {
				if _, err := source.ApplyLibrary(ctx, key, agents.LibraryChange{Category: "hooks", Op: "remove", Hook: old}); err != nil {
					return err
				}
			}
			if _, err := source.ApplyLibrary(ctx, key, agents.LibraryChange{Category: "hooks", Op: "put", ID: id}); err != nil {
				return err
			}
		}
		return nil
	}, func(err error) {
		if err == nil {
			m.record("aiWindow.library.hooks.save")
			m.savedToast()
		}
	})
}

// removeHook takes the library's hook of id out of the agents that run it, then out of the
// library.
func (m *Model) removeHook(id string) {
	m.removeHooks([]string{id}, "aiWindow.library.hooks.remove")
}

// removeHooks takes the library's hooks of ids out of the agents that run them, then out of the
// library, which one save does for all of them. An ID the library does not hold is left out.
// action is what the host's log records.
func (m *Model) removeHooks(ids []string, action string) {
	l := &m.library
	gone := make(map[string]bool, len(ids))
	var items []string
	var removals []agentChange
	for _, id := range ids {
		hook, ok := l.libraryHook(id)
		if !ok {
			continue
		}
		gone[id] = true
		items = append(items, "hook:"+id)
		for _, key := range agentsWith(l.view.States.Hooks[id], agents.ItemOn) {
			removals = append(removals, agentChange{agent: key, change: agents.LibraryChange{Category: "hooks", Op: "remove", Hook: hookSpec(hook)}})
		}
	}
	if len(items) == 0 {
		return
	}
	library := l.savedLibrary()
	kept := library.Hooks[:0]
	for _, hook := range library.Hooks {
		if !gone[hook.ID] {
			kept = append(kept, hook)
		}
	}
	library.Hooks = kept
	revision := l.view.Revision
	l.hook.open = false
	m.change("agentLibrary.save", items, func(ctx context.Context, source Source) error {
		for _, removal := range removals {
			if _, err := source.ApplyLibrary(ctx, removal.agent, removal.change); err != nil {
				return err
			}
		}
		_, err := source.SaveLibrary(ctx, revision, library)
		return err
	}, func(err error) {
		if err == nil {
			m.record(action)
			m.removedToast()
		}
	})
}

// toggleHook puts the library's hook of id in an agent's files or takes it out.
func (m *Model) toggleHook(id, agent, state string) {
	switch state {
	case agents.ItemOn:
		if hook, ok := m.library.libraryHook(id); ok {
			m.apply(agent, "hook:"+id, agents.LibraryChange{Category: "hooks", Op: "remove", Hook: hookSpec(hook)})
		}
	case agents.ItemOff:
		m.apply(agent, "hook:"+id, agents.LibraryChange{Category: "hooks", Op: "put", ID: id})
	}
}

// bringHook copies a hook an agent has into the library.
func (m *Model) bringHook(found agents.AgentHook) {
	m.bringHooks([]agents.AgentHook{found}, "aiWindow.library.hooks.bringIn")
}

// bringHooks copies the hooks agents run into the library, which one save does for all of them.
// action is what the host's log records.
func (m *Model) bringHooks(found []agents.AgentHook, action string) {
	l := &m.library
	if len(found) == 0 {
		return
	}
	library := l.savedLibrary()
	if len(library.Hooks)+len(found) > maxLibraryItems {
		l.notice = "agentLibrary.invalidLibrary"
		return
	}
	taken := l.hookIDs()
	items := make([]string, 0, len(found))
	for _, hook := range found {
		id := newID("hook", taken)
		taken[id] = true
		items = append(items, "hook:"+id)
		library.Hooks = append(library.Hooks, agents.LibraryHook{
			ID: id, Event: hook.Event, Matcher: hook.Matcher, Command: hook.Command, TimeoutSeconds: hook.TimeoutSeconds,
		})
	}
	items = append(items, tabBusyKey(libraryHooks))
	revision := l.view.Revision
	m.change("agentLibrary.save", items, func(ctx context.Context, source Source) error {
		_, err := source.SaveLibrary(ctx, revision, library)
		return err
	}, func(err error) {
		if err == nil {
			m.record(action)
			m.savedToast()
		}
	})
}

// Skills.

// toggleSkill links the library's skill of name into an agent's skills or unlinks it.
func (m *Model) toggleSkill(name, agent, state string) {
	switch state {
	case agents.ItemOn:
		m.apply(agent, "skill:"+name, agents.LibraryChange{Category: "skills", Op: "unlink", Name: name})
	case agents.ItemOff:
		m.apply(agent, "skill:"+name, agents.LibraryChange{Category: "skills", Op: "link", Name: name})
	}
}

// importSkill copies a skill into the library: an agent's own, or a folder the user chooses.
func (m *Model) importSkill(source agents.SkillImport) {
	m.importSkills([]agents.SkillImport{source}, "aiWindow.library.skills.import")
}

// importSkills copies several skills into the library, one after the other; the first failure
// stops the rest. action is what the host's log records.
func (m *Model) importSkills(sources []agents.SkillImport, action string) {
	items := []string{tabBusyKey(librarySkills)}
	for _, source := range sources {
		if source.Name != "" {
			items = append(items, "skill:"+source.Name)
		}
	}
	m.change("agentLibrary.importSkill", items, func(ctx context.Context, from Source) error {
		for _, source := range sources {
			if _, err := from.ImportSkill(ctx, source); err != nil {
				return err
			}
		}
		return nil
	}, func(err error) {
		if err == nil {
			m.record(action)
			m.savedToast()
		}
	})
}

// chooseSkill asks the user for a skill's folder and imports it. It runs on the window thread,
// which the directory panel needs.
func (m *Model) chooseSkill() {
	directory, err := m.opts.ChooseDirectory(i18n.Shared(m.lang(), "desktop.aiWindow.library.chooseSkill"))
	if err != nil {
		m.failed("chooseDirectory", err)
		m.library.notice = errorCode(err)
		return
	}
	if directory != "" {
		m.importSkill(agents.SkillImport{Directory: directory})
	}
}

// removeSkill unlinks the library's skill of name from every agent and deletes it.
func (m *Model) removeSkill(name string) {
	m.removeSkills([]string{name}, "aiWindow.library.skills.remove")
}

// removeSkills unlinks the library's skills of names from every agent and deletes them, one after
// the other; the first failure stops the rest. action is what the host's log records.
func (m *Model) removeSkills(names []string, action string) {
	items := make([]string, len(names))
	for i, name := range names {
		items[i] = "skill:" + name
	}
	m.change("agentLibrary.removeSkill", items, func(ctx context.Context, source Source) error {
		for _, name := range names {
			if _, err := source.RemoveSkill(ctx, name); err != nil {
				return err
			}
		}
		return nil
	}, func(err error) {
		if err == nil {
			m.record(action)
			m.removedToast()
		}
	})
}

// Names and fields.

// newID is the first of prefix-1, prefix-2, … that taken does not hold.
func newID(prefix string, taken map[string]bool) string {
	for n := 1; ; n++ {
		id := prefix + "-" + strconv.Itoa(n)
		if !taken[id] {
			return id
		}
	}
}

// validName says name is a library name: 1 to 128 characters without spaces at its ends or
// control characters.
func validName(name string) bool {
	if name == "" || strings.TrimSpace(name) != name || utf8.RuneCountInString(name) > maxNameRunes {
		return false
	}
	return !strings.ContainsFunc(name, unicode.IsControl)
}

// validField says a command, URL, matcher or argument fits the library: at most 4 KiB, no NUL.
func validField(field string) bool {
	return len(field) <= maxFieldBytes && !strings.ContainsRune(field, 0)
}

// validEvent says event is a hook event's name: 1 to 64 ASCII letters, digits and underscores.
func validEvent(event string) bool {
	if event == "" || len(event) > maxEventBytes {
		return false
	}
	for _, r := range event {
		if r > unicode.MaxASCII || !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_') {
			return false
		}
	}
	return true
}
