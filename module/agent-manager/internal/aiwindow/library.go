package aiwindow

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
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
	// librarySubagents, libraryCommands and libraryRules keep the documents of their category and
	// write them into each agent.
	librarySubagents
	libraryCommands
	libraryRules
	// libraryEnvironment keeps environment variables and puts them into each agent.
	libraryEnvironment
	// libraryTabCount is how many tabs there are.
	libraryTabCount
)

// The library's limits, as agentLibrary.save checks them.
const (
	maxLibraryItems    = 256
	maxInstructionSets = 64
	maxSetAgents       = 256
	maxServerArgs      = 64
	maxNameRunes       = 128
	maxFieldBytes      = 4 << 10
	maxSetTextBytes    = 256 << 10
	maxExtraBytes      = 64 << 10
	maxHookTimeout     = 86_400
	maxEventBytes      = 64
	maxHookNameRunes   = 128
	maxDescriptionRune = 1024
	maxServerVariables = 64
	maxVariableName    = 128
	maxVariableValue   = 32 << 10
	maxDisabledTools   = 256
	maxServerTimeout   = 86_400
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
	foundOpen [libraryTabCount]bool
	// filter narrows and orders the items of the servers, skills and hooks tabs.
	filter libraryFilter
	// toasts are the toasts of changes that succeeded and wait for the next read of the library.
	toasts []writtenToast
	// pick is what the user selected on the item tabs, for the batch buttons.
	pick libraryPick
	// foundDetail says, by tab and group key, that an item agents hold outside the library shows
	// each agent's own copy under its row.
	foundDetail map[string]bool

	// synced is what Core did to each following agent's instruction block after the latest save or
	// import; the Instructions tab lists it until the user puts it away or the next one replaces it.
	synced []agents.InstructionSync

	server serverDialog
	// pasteRun counts the reads of pasted text; a read whose count is no longer the latest, as when
	// the dialog closed or read another text meanwhile, is dropped.
	pasteRun  int
	hook      hookDialog
	importing importDialog
	confirm   confirmDialog
	// newSkill makes a library skill, skillEdit edits one's SKILL.md, and sources is what the
	// check of the folders skills were copied from found.
	newSkill  skillDialog
	skillEdit skillEditor
	sources   skillSources
	// checks are the last checks of the library's servers by name, which their rows show, and
	// checkingAll says Check All runs.
	checks      map[string]*rowCheck
	checkingAll bool
	// check is the dialog of the check of a library server, and processes the one of the processes
	// that run the library's stdio servers.
	check     serverCheck
	processes serverProcessList
	// document is the dialog of a subagent, a command or a rule.
	document documentDialog
	// variable is the dialog of an environment variable.
	variable variableDialog
}

// writtenToast is the toast of a change that waits for the next read of the library, which says
// whether the change was the first to touch the files of an agent. unbacked are the agents of the
// library that had no backup when the change ended: one that has a backup in the next read was
// changed for the first time, and the toast says its original is backed up.
type writtenToast struct {
	title, note string
	unbacked    []string
}

// instructionsDraft is the instructions the user edits: the sets, each with its switch and the
// agents it applies to, and each agent's switch and own text, kept where the fields that edit them
// can point.
type instructionsDraft struct {
	sets   []*agents.InstructionSet
	agents map[string]*agents.AgentInstructions
}

// importDialog moves the user's own text from an agent's instruction file into the library: into a
// new set named name, or at the end of the saved set target.
type importDialog struct {
	open bool
	// agent is the key of the agent whose file holds the text.
	agent string
	// existing says the text goes into the set target rather than a new one.
	existing bool
	name     string
	target   string
	problem  string
}

// serverDialog edits a library server: a new one, or the one named editing.
type serverDialog struct {
	open               bool
	editing            string
	name               string
	transport          int
	command, args, url string
	// environment and headers are the variables of a stdio server and of an http or sse one; only
	// those of the transport chosen are saved. A value left blank keeps the one the library holds
	// for the name, which held says.
	environment, headers []variableDraft
	held                 map[string]bool
	// note is the user's own note; disabledTools the tools agents leave out, one per line; the
	// timeouts whole seconds or blank.
	note, disabledTools         string
	startupTimeout, callTimeout string
	problem                     string
	// give are the keys of the agents a new server is also turned on for once it is saved.
	give map[string]bool

	// pasting says the dialog of a new server shows the text the user pastes, pasted, rather than
	// the form; reading says Core is reading it. found are the servers Core read when it read more
	// than one, problems what it could not read, and failure the code of a read that failed.
	// filled says the form holds the one server Core read, for the user to check.
	pasting, reading, filled bool
	pasted                   string
	found                    []pastedServer
	problems                 []agents.ParseProblem
	failure                  string
}

// variableDraft is an environment variable or a header as the dialog edits it: a value typed in
// replaces the one held; a blank one keeps it.
type variableDraft struct {
	name, value string
}

// heldKey is the key of a variable in serverDialog.held: a header's name ignoring ASCII case, as
// Core matches it.
func heldKey(header bool, name string) string {
	if header {
		return "header:" + strings.ToLower(name)
	}
	return "env:" + name
}

// hookDialog edits a library hook: a new one, or the one of ID editing.
type hookDialog struct {
	open                             bool
	editing                          string
	name, description                string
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
		agents: make(map[string]*agents.AgentInstructions, len(saved.Agents)),
	}
	for _, set := range saved.Sets {
		copied := set
		copied.Agents = slices.Clone(set.Agents)
		draft.sets = append(draft.sets, &copied)
	}
	for key, settings := range saved.Agents {
		copied := settings
		draft.agents[key] = &copied
	}
	return draft
}

// instructions are the draft as the library saves it, the names without spaces at their ends and
// each set's agents in key order, none being every agent.
func (d instructionsDraft) instructions() agents.LibraryInstructions {
	out := agents.LibraryInstructions{
		Sets:   make([]agents.InstructionSet, 0, len(d.sets)),
		Agents: make(map[string]agents.AgentInstructions, len(d.agents)),
	}
	for _, set := range d.sets {
		saved := *set
		saved.Name = strings.TrimSpace(saved.Name)
		saved.Agents = sortedKeys(set.Agents)
		out.Sets = append(out.Sets, saved)
	}
	for key, settings := range d.agents {
		if settings.Enabled || settings.Extra != "" {
			out.Agents[key] = *settings
		}
	}
	return out
}

// sortedKeys is a copy of keys in order, nil when there are none: how a set's agents are saved
// and compared, so that the order the user ticked them in is not a change.
func sortedKeys(keys []string) []string {
	if len(keys) == 0 {
		return nil
	}
	sorted := slices.Clone(keys)
	slices.Sort(sorted)
	return sorted
}

// sameSet says two sets hold the same name, text, switch and agents.
func sameSet(a, b agents.InstructionSet) bool {
	return a.ID == b.ID && a.Name == b.Name && a.Text == b.Text && a.On == b.On &&
		slices.Equal(sortedKeys(a.Agents), sortedKeys(b.Agents))
}

// same says the draft holds what saved holds.
func (d instructionsDraft) same(saved agents.LibraryInstructions) bool {
	if len(d.sets) != len(saved.Sets) {
		return false
	}
	for i, set := range d.sets {
		if !sameSet(*set, saved.Sets[i]) {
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

// takeUntouched takes the agents' entries of the instructions just read for the agents whose entry
// the user has not edited, so that a change made elsewhere, such as a restore that stopped an agent
// following the library, shows even while other edits wait to be saved. before is what the
// instructions held when the draft was last in step with them.
func (d *instructionsDraft) takeUntouched(before, now agents.LibraryInstructions) {
	for key, settings := range d.agents {
		if *settings == before.Agents[key] {
			*settings = now.Agents[key]
		}
	}
	for key, settings := range now.Agents {
		if _, ok := d.agents[key]; !ok && before.Agents[key] == (agents.AgentInstructions{}) {
			copied := settings
			d.agents[key] = &copied
		}
	}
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
	if tab == librarySkills {
		m.recheckSkillSources()
	}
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
		before := l.view.Library.Instructions
		l.finish(err)
		if err == nil {
			l.view = view
			l.prunePick()
			if !dirty {
				l.draft = draftOf(view.Library.Instructions)
			} else {
				l.draft.takeUntouched(before, view.Library.Instructions)
			}
		}
		m.showLibraryToasts(err == nil)
		if err == nil {
			m.checkSkillSourcesIfShown()
		}
	})
}

// libraryWritten says, in a toast, that a change of the library or of agents' files was written.
// The toast waits for the next read of the library: Core backs up an agent's files before the
// first change to them, and the read tells which agents have a backup now.
func (m *Model) libraryWritten(title string) {
	m.libraryWrittenNote(title, "")
}

// libraryWrittenNote is libraryWritten for a change with a note, which the toast shows first.
func (m *Model) libraryWrittenNote(title, note string) {
	l := &m.library
	toast := writtenToast{title: title, note: note}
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
		body := toast.note
		if read && l.firstBackup(toast.unbacked) {
			if body != "" {
				body += "\n"
			}
			body += i18n.Shared(m.lang(), "desktop.aiWindow.providers.backedUp")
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
	m.changeExpecting(operation, items, work, nil, done)
}

// changeExpecting is change for a change one refusal of which is an answer, not a failure: when
// expected says so of the error, the failure is neither logged nor shown over the page, and done
// sees the error to ask the user what to do.
func (m *Model) changeExpecting(operation string, items []string, work func(context.Context, Source) error, expected func(error) bool, done func(error)) {
	l := &m.library
	for _, item := range items {
		l.pending[item]++
	}
	l.notice = ""
	parent, source := userAction(m.ctx, operation), m.opts.Source
	m.spawn(func() {
		ctx, cancel := context.WithTimeout(parent, callTimeout)
		saving := &savingSource{Source: source}
		err := work(ctx, saving)
		cancel()
		m.post(func() {
			for _, item := range items {
				if l.pending[item]--; l.pending[item] <= 0 {
					delete(l.pending, item)
				}
			}
			// Whichever change saved the library, Core brought the instruction blocks of the agents
			// that follow it up to date, and what it did to each file is not to be dropped.
			if len(saving.instructions) > 0 {
				m.synced(saving.instructions)
			}
			if err != nil && (expected == nil || !expected(err)) {
				m.failed(operation, err)
				l.notice = errorCode(err)
			}
			if done != nil {
				done(err)
			}
			m.loadLibrary()
			m.rereadProviders()
			m.rereadPlans()
		})
	})
}

// savingSource passes every call to the source and keeps what Core answered of the instruction
// blocks when a call saved the library. Its calls run in one change's goroutine, which reads the
// answer after them, so it needs no lock.
type savingSource struct {
	Source
	instructions []agents.InstructionSync
}

// SaveLibrary saves the library and keeps what Core did to each agent's instruction block.
func (s *savingSource) SaveLibrary(ctx context.Context, revision string, library agents.Library) (agents.LibrarySaved, error) {
	saved, err := s.Source.SaveLibrary(ctx, revision, library)
	if err == nil {
		s.instructions = saved.Instructions
	}
	return saved, err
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
	if documents, ok := categoryDocuments(category); ok && !documentsUsable(documents, agent) {
		return false
	}
	if category == categoryEnvironment && !variablesUsable(agent) {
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
	if documents, ok := categoryDocuments(category); ok {
		change := agents.LibraryChange{Category: documents, Op: "remove", Name: name}
		if put {
			change.Op = "put"
		}
		return change, true
	}
	switch category {
	case categoryEnvironment:
		change := agents.LibraryChange{Category: agents.CategoryEnvironment, Op: "remove", Name: name}
		if put {
			change.Op = "put"
		}
		return change, true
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
		if _, ok := l.libraryHook(name); !ok {
			return agents.LibraryChange{}, false
		}
		return removeHookChange(name), true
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
// its own, and none is nil, as Core expects. What the window does not edit stays as it was read, so
// the save keeps it.
func (l *libraryModel) savedLibrary() agents.Library {
	saved := l.view.Library
	library := saved
	library.MCPServers = append([]agents.LibraryServer{}, saved.MCPServers...)
	library.Hooks = append([]agents.LibraryHook{}, saved.Hooks...)
	library.Instructions = agents.LibraryInstructions{
		Sets:   append([]agents.InstructionSet{}, saved.Instructions.Sets...),
		Agents: make(map[string]agents.AgentInstructions, len(saved.Instructions.Agents)),
	}
	for key, settings := range saved.Instructions.Agents {
		library.Instructions.Agents[key] = settings
	}
	for _, category := range agents.DocumentCategories {
		library.SetDocuments(category, slices.Clone(saved.Documents(category)))
	}
	library.Environment = slices.Clone(saved.Environment)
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

// saveInstructions saves the draft. Core then writes the instruction block of every agent that
// follows the library and answers what it did to each file, which the Instructions tab lists: the
// window writes no file itself, so a file Core leaves alone or cannot write is told, not retried.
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
	l.saving = true
	m.change("agentLibrary.save", []string{"instructions"}, func(ctx context.Context, source Source) error {
		_, err := source.SaveLibrary(ctx, revision, library)
		return err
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

// synced keeps what Core did to the instruction blocks of the agents that follow the library after
// a save or an import, to list it on the Instructions tab, and logs each write that failed by its
// code: the tab shows its reason to the user.
func (m *Model) synced(results []agents.InstructionSync) {
	m.library.synced = slices.Clone(results)
	for _, result := range results {
		if result.Result == agents.SyncFailed {
			m.failedCode("agentLibrary.instructions.write", result.Reason)
		}
	}
}

// dismissSynced puts away the list of what the latest save did to each agent's file.
func (m *Model) dismissSynced() { m.library.synced = nil }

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

// newSet adds an empty set to the draft, on and for every agent, and opens it.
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
	l.draft.sets = append(l.draft.sets, &agents.InstructionSet{ID: id, Name: name, On: true})
	l.openSet, l.removingSet = id, ""
}

// removeSet takes a set out of the draft.
func (m *Model) removeSet(id string) {
	d := &m.library.draft
	for i, set := range d.sets {
		if set.ID == id {
			d.sets = append(d.sets[:i:i], d.sets[i+1:]...)
			break
		}
	}
	m.library.openSet, m.library.removingSet = "", ""
}

// toggleSetAgent adds the agent of key to the agents the draft's set id applies to, or takes it
// out. Taking out the last one leaves the set with none, which is every agent.
func (m *Model) toggleSetAgent(id, key string) {
	for _, set := range m.library.draft.sets {
		if set.ID != id {
			continue
		}
		if i := slices.Index(set.Agents, key); i >= 0 {
			set.Agents = slices.Delete(slices.Clone(set.Agents), i, i+1)
		} else if len(set.Agents) < maxSetAgents {
			set.Agents = append(slices.Clone(set.Agents), key)
		}
		return
	}
}

// applyToAllAgents makes the draft's set id apply to every agent.
func (m *Model) applyToAllAgents(id string) {
	for _, set := range m.library.draft.sets {
		if set.ID == id {
			set.Agents = nil
		}
	}
}

// writeInstructions writes an agent's instruction file from the saved library; replace writes it
// over text Lithe did not write.
func (m *Model) writeInstructions(agent string, replace bool) {
	m.apply(agent, "instructions:"+agent, agents.LibraryChange{Category: "instructions", Op: "write", Replace: replace})
}

// errOtherInstructions is the refusal of a write or an import over a block that was edited outside
// Lithe, which only the user's confirmation goes over.
const errOtherInstructions = "agentLibrary.otherInstructions"

// askOverwriteInstructions asks before the agent's block, edited outside Lithe, is written over
// with the library's instructions; the text it held then lives only in Core's backup.
func (m *Model) askOverwriteInstructions(agent string) {
	file := m.instructionFile(agent)
	if file == nil {
		return
	}
	lang := m.lang()
	m.ask(i18n.SharedFormat(lang, "desktop.aiWindow.library.instructions.confirmReplaceTitle", map[string]string{"agent": m.agentName(agent)}),
		i18n.SharedFormat(lang, "desktop.aiWindow.library.instructions.confirmReplaceText", map[string]string{"path": homePathOf(m.opts.Home, file.Path)}),
		i18n.Shared(lang, "desktop.aiWindow.library.instructions.replace"), func() { m.writeInstructions(agent, true) })
}

// instructionFile is the instruction file the library last read gives the agent of key, or nil.
func (m *Model) instructionFile(key string) *agents.AgentInstructionsFile {
	if agent, ok := m.library.libraryAgent(key); ok {
		return agent.Instructions
	}
	return nil
}

// openImport opens the dialog that moves the user's own text from the agent's instruction file
// into the library. It offers a new set, named after the agent, and each set the library holds.
func (m *Model) openImport(agent string) {
	l := &m.library
	d := importDialog{open: true, agent: agent}
	d.name = i18n.SharedFormat(m.lang(), "desktop.aiWindow.library.instructions.import.setName", map[string]string{"agent": m.agentName(agent)})
	if sets := l.view.Library.Instructions.Sets; len(sets) > 0 {
		d.target = sets[0].ID
	}
	l.importing = d
}

// saveImport checks the dialog as Core would and moves the text.
func (m *Model) saveImport() {
	l := &m.library
	d := &l.importing
	saved := l.view.Library.Instructions.Sets
	imp := agents.InstructionsImport{Revision: l.view.Revision}
	switch {
	case d.existing:
		imp.ID = d.target
		if !slices.ContainsFunc(saved, func(set agents.InstructionSet) bool { return set.ID == d.target }) {
			d.problem = "desktop.aiWindow.library.problem.noSet"
			return
		}
	case !validName(strings.TrimSpace(d.name)):
		d.problem = "desktop.aiWindow.library.problem.name"
		return
	case len(saved) >= maxInstructionSets:
		d.problem = "desktop.aiWindow.library.problem.full"
		return
	default:
		taken := map[string]bool{}
		for _, set := range saved {
			taken[set.ID] = true
		}
		imp.ID, imp.Name = newID("set", taken), strings.TrimSpace(d.name)
	}
	agent := d.agent
	d.open, d.problem = false, ""
	m.importInstructions(agent, imp)
}

// importInstructions asks Core to move the user's own text in the agent's instruction file into
// the library, then reads the library again: its revision changed, and the agent follows it now.
// Core refuses over a block edited outside Lithe; that is an answer, so the user is asked and the
// import is made again with replace.
func (m *Model) importInstructions(agent string, imp agents.InstructionsImport) {
	var imported agents.InstructionsImported
	needsReplace := func(err error) bool { return !imp.Replace && errorCode(err) == errOtherInstructions }
	m.changeExpecting("agentLibrary.apply", []string{"instructions:" + agent}, func(ctx context.Context, source Source) error {
		var err error
		imported, err = source.ImportInstructions(ctx, agent, imp)
		return err
	}, needsReplace, func(err error) {
		switch {
		case err == nil && !imported.Changed:
			m.toaster.Show(i18n.SharedFormat(m.lang(), "desktop.aiWindow.library.instructions.import.nothing", map[string]string{"agent": m.agentName(agent)}), "", ui.ToastInfo)
		case err == nil:
			m.synced(imported.Instructions)
			m.record("aiWindow.library.instructions.import")
			m.libraryWritten(i18n.SharedFormat(m.lang(), "desktop.aiWindow.library.instructions.import.done", map[string]string{"agent": m.agentName(agent)}))
		case needsReplace(err):
			lang := m.lang()
			path := ""
			if file := m.instructionFile(agent); file != nil {
				path = homePathOf(m.opts.Home, file.Path)
			}
			again := imp
			again.Replace = true
			m.ask(i18n.SharedFormat(lang, "desktop.aiWindow.library.instructions.import.replaceTitle", map[string]string{"agent": m.agentName(agent)}),
				i18n.SharedFormat(lang, "desktop.aiWindow.library.instructions.import.replaceText", map[string]string{"path": path}),
				i18n.Shared(lang, "desktop.aiWindow.library.instructions.import.replaceAction"), func() { m.importInstructions(agent, again) })
		}
	})
}

// MCP servers.

// openServer opens the server dialog on the library's server of name, or on a new server for "".
func (m *Model) openServer(name string) {
	d := serverDialog{open: true, editing: name, held: map[string]bool{}}
	m.library.pasteRun++
	for _, server := range m.library.view.Library.MCPServers {
		if server.Name != name {
			continue
		}
		d.name, d.command, d.url, d.note = server.Name, server.Command, server.URL, server.Note
		d.args = strings.Join(server.Args, "\n")
		d.disabledTools = strings.Join(server.DisabledTools, "\n")
		d.startupTimeout, d.callTimeout = secondsText(server.StartupTimeoutSeconds), secondsText(server.CallTimeoutSeconds)
		for i, transport := range serverTransports {
			if transport == server.Transport {
				d.transport = i
			}
		}
		for _, variable := range server.Environment {
			d.environment = append(d.environment, variableDraft{name: variable.Name})
			d.held[heldKey(false, variable.Name)] = variable.ValueSet
		}
		for _, variable := range server.Headers {
			d.headers = append(d.headers, variableDraft{name: variable.Name})
			d.held[heldKey(true, variable.Name)] = variable.ValueSet
		}
	}
	m.library.server = d
}

// secondsText is a timeout as the dialog edits it: blank for none.
func secondsText(seconds uint32) string {
	if seconds == 0 {
		return ""
	}
	return strconv.FormatUint(uint64(seconds), 10)
}

// variables are the dialog's variables of the transport chosen.
func (d *serverDialog) variables() *[]variableDraft {
	if serverTransports[d.transport] == "stdio" {
		return &d.environment
	}
	return &d.headers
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
	} else {
		server.URL = strings.TrimSpace(d.url)
		if !strings.HasPrefix(server.URL, "http://") && !strings.HasPrefix(server.URL, "https://") {
			return server, "desktop.aiWindow.library.problem.url"
		}
		if !validField(server.URL) {
			return server, "desktop.aiWindow.library.problem.tooLong"
		}
	}
	variables, problem := d.serverVariables(server.Transport != "stdio")
	if problem != "" {
		return server, problem
	}
	if server.Transport == "stdio" {
		server.Environment = variables
	} else {
		server.Headers = variables
	}
	if server.Note = strings.TrimSpace(d.note); utf8.RuneCountInString(server.Note) > maxDescriptionRune || strings.ContainsRune(server.Note, 0) {
		return server, "desktop.aiWindow.library.problem.note"
	}
	for _, line := range strings.Split(d.disabledTools, "\n") {
		tool := strings.TrimSpace(line)
		if tool == "" || slices.Contains(server.DisabledTools, tool) {
			continue
		}
		if !validName(tool) || len(server.DisabledTools) >= maxDisabledTools {
			return server, "desktop.aiWindow.library.problem.disabledTools"
		}
		server.DisabledTools = append(server.DisabledTools, tool)
	}
	var ok bool
	if server.StartupTimeoutSeconds, ok = timeoutSeconds(d.startupTimeout); !ok {
		return server, "desktop.aiWindow.library.problem.timeout"
	}
	if server.CallTimeoutSeconds, ok = timeoutSeconds(d.callTimeout); !ok {
		return server, "desktop.aiWindow.library.problem.timeout"
	}
	return server, ""
}

// serverVariables are the dialog's variables of a server's transport as a save gives them: a value
// typed in replaces the one held, and a variable without one keeps the value the library holds for
// its name. A row left blank is dropped.
func (d *serverDialog) serverVariables(header bool) ([]agents.ServerVariable, string) {
	drafts := d.environment
	if header {
		drafts = d.headers
	}
	var out []agents.ServerVariable
	seen := map[string]bool{}
	for _, draft := range drafts {
		name := strings.TrimSpace(draft.name)
		if name == "" && draft.value == "" {
			continue
		}
		if !validVariableName(name) {
			return nil, "desktop.aiWindow.library.problem.variableName"
		}
		key := heldKey(header, name)
		if seen[key] {
			return nil, "desktop.aiWindow.library.problem.variableTaken"
		}
		seen[key] = true
		// A variable whose value stays says so as the read did; Core keeps the held value either way.
		variable := agents.ServerVariable{Name: name, ValueSet: d.held[key]}
		if draft.value != "" {
			if len(draft.value) > maxVariableValue || strings.ContainsRune(draft.value, 0) || (header && strings.ContainsAny(draft.value, "\r\n")) {
				return nil, "desktop.aiWindow.library.problem.variableValue"
			}
			value := draft.value
			variable.Value, variable.ValueSet = &value, false
		}
		out = append(out, variable)
	}
	if len(out) > maxServerVariables {
		return nil, "desktop.aiWindow.library.problem.variables"
	}
	return out, ""
}

// validVariableName says name is the name of an environment variable or a header: 1 to 128 ASCII
// letters, digits, "_" and "-".
func validVariableName(name string) bool {
	if name == "" || len(name) > maxVariableName {
		return false
	}
	for _, r := range name {
		if r > unicode.MaxASCII || !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

// timeoutSeconds is a timeout the user typed: none when blank, otherwise whole seconds from 1 to
// 86400.
func timeoutSeconds(text string) (uint32, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, true
	}
	seconds, err := strconv.ParseUint(text, 10, 32)
	if err != nil || seconds < 1 || seconds > maxServerTimeout {
		return 0, false
	}
	return uint32(seconds), true
}

// saveServer saves the dialog's server in the library and puts it again in the agents that had
// the server it edits, under its new name when it was renamed.
func (m *Model) saveServer() {
	l := &m.library
	d := &l.server
	if d.reading {
		return
	}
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
		server = library.MCPServers[at].Edit(server)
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
	// A new value of a variable shows nowhere in the library, so any edit ends what a check found.
	delete(l.checks, old)
	var blocked []string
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
			refused, err := giveServer(ctx, source, key, server.Name)
			if err != nil {
				return err
			}
			if refused {
				blocked = append(blocked, key)
			}
		}
		return nil
	}, func(err error) {
		if err == nil {
			m.record("aiWindow.library.mcpServers.save")
			m.libraryWrittenNote(i18n.Shared(m.lang(), "desktop.aiWindow.toast.saved"), m.blockedNote(blocked))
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

// switchServer switches the library's server of name on or off and brings the agents that hold
// it along. Off, an agent that keeps the switch of a server gets it switched off; one that cannot
// keep a server switched off loses it and is noted in the server's paused agents. On, the server
// goes back into those agents and into the ones that hold it switched off. The library is saved
// first, so a failure part way leaves it saved and the next read shows each agent as it is.
func (m *Model) switchServer(name string, on bool) {
	l := &m.library
	library := l.savedLibrary()
	at := slices.IndexFunc(library.MCPServers, func(server agents.LibraryServer) bool { return server.Name == name })
	if at < 0 || library.MCPServers[at].Off() != on {
		return
	}
	server := library.MCPServers[at]
	held := agentsWith(l.view.States.MCPServers[name], agents.ItemOn)
	var puts, removes []string
	if on {
		server.Enabled, puts = nil, held
		for _, key := range server.PausedAgents {
			if libraryAgentKnown(l.view.Agents, key) && !slices.Contains(puts, key) {
				puts = append(puts, key)
			}
		}
		server.PausedAgents = nil
	} else {
		off := false
		server.Enabled = &off
		for _, key := range held {
			if agent := libraryAgentByKey(l.view.Agents, key); agent != nil && agent.ServerSupport.Keeps("enabled") {
				puts = append(puts, key)
			} else {
				removes = append(removes, key)
			}
		}
		server.PausedAgents = removes
	}
	library.MCPServers = slices.Clone(library.MCPServers)
	library.MCPServers[at] = server
	revision := l.view.Revision
	action := "aiWindow.library.mcpServers.switchOff"
	if on {
		action = "aiWindow.library.mcpServers.switchOn"
	}
	m.change("agentLibrary.save", []string{"server:" + name}, func(ctx context.Context, source Source) error {
		if _, err := source.SaveLibrary(ctx, revision, library); err != nil {
			return err
		}
		for _, key := range removes {
			if _, err := source.ApplyLibrary(ctx, key, agents.LibraryChange{Category: "mcpServers", Op: "remove", Name: name}); err != nil {
				return err
			}
		}
		for _, key := range puts {
			if _, err := source.ApplyLibrary(ctx, key, agents.LibraryChange{Category: "mcpServers", Op: "put", Name: name}); err != nil {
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

// libraryAgentByKey is the library's entry of the agent of key, or nil.
func libraryAgentByKey(all []agents.LibraryAgent, key string) *agents.LibraryAgent {
	for i := range all {
		if all[i].Agent == key {
			return &all[i]
		}
	}
	return nil
}

// libraryAgentKnown says the library lists the agent of key.
func libraryAgentKnown(all []agents.LibraryAgent, key string) bool {
	return libraryAgentByKey(all, key) != nil
}

// bringServer copies the agent's server of name into the library, values included.
func (m *Model) bringServer(agent, name string) {
	m.bringServers([]serverSource{{agent, name}}, "aiWindow.library.mcpServers.bringIn")
}

// bringServers has Core copy the agents' servers into the library, values included, one after the
// other: each import names the revision the one before it left, and the first failure stops the
// rest. action is what the host's log records.
func (m *Model) bringServers(found []serverSource, action string) {
	l := &m.library
	if len(found) == 0 {
		return
	}
	items := []string{tabBusyKey(libraryServers)}
	for _, server := range found {
		items = append(items, "server:"+server.name)
	}
	revision := l.view.Revision
	m.change("agentLibrary.apply", items, func(ctx context.Context, source Source) error {
		for _, server := range found {
			imported, err := source.ImportItem(ctx, server.agent, "mcpServers", server.name, revision)
			if err != nil {
				return err
			}
			revision = imported.Revision
		}
		return nil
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
		d.name, d.description = hook.Name, hook.Description
		d.event, d.matcher, d.command = hook.Event, hook.Matcher, hook.Command
		if hook.TimeoutSeconds > 0 {
			d.timeout = strconv.FormatUint(uint64(hook.TimeoutSeconds), 10)
		}
	}
	m.library.hook = d
}

// libraryHook is the hook the dialog describes with id, or the i18n key of why it is not one.
// A portable event takes only the matchers portable lists for it, or none.
func (d *hookDialog) libraryHook(id string, portable []agents.PortableHookEvent) (agents.LibraryHook, string) {
	hook := agents.LibraryHook{
		ID: id, Name: strings.TrimSpace(d.name), Description: strings.TrimSpace(d.description),
		Event: strings.TrimSpace(d.event), Matcher: strings.TrimSpace(d.matcher), Command: strings.TrimSpace(d.command),
	}
	if !validHookName(hook.Name) {
		return hook, "desktop.aiWindow.library.problem.hookName"
	}
	if utf8.RuneCountInString(hook.Description) > maxDescriptionRune || strings.ContainsRune(hook.Description, 0) {
		return hook, "desktop.aiWindow.library.problem.description"
	}
	if event, ok := portableEvent(portable, hook.Event); ok {
		if hook.Matcher != "" && !slices.Contains(event.Matchers, hook.Matcher) {
			return hook, "desktop.aiWindow.library.problem.matcher"
		}
	} else if !validEvent(hook.Event) {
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

// writtenSame says two library hooks write the same into an agent: the same event, matcher,
// command and timeout. Their names and descriptions stay in the library.
func writtenSame(a, b agents.LibraryHook) bool {
	return a.Event == b.Event && a.Matcher == b.Matcher && a.Command == b.Command && a.TimeoutSeconds == b.TimeoutSeconds
}

// removeHookChange takes the library's hook of id out of an agent as its put wrote it there: Core
// translates a portable event into the agent's CLI's terms.
func removeHookChange(id string) agents.LibraryChange {
	return agents.LibraryChange{Category: "hooks", Op: "remove", ID: id}
}

// portableEvent is the portable event of name, and whether name is one.
func portableEvent(portable []agents.PortableHookEvent, name string) (agents.PortableHookEvent, bool) {
	for _, event := range portable {
		if event.Event == name {
			return event, true
		}
	}
	return agents.PortableHookEvent{}, false
}

// validHookName says name is a hook's name Core takes: none, or 1 to 128 characters without a
// control character; the dialog trims the spaces at its ends.
func validHookName(name string) bool {
	return utf8.RuneCountInString(name) <= maxHookNameRunes && strings.IndexFunc(name, unicode.IsControl) < 0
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
	hook, problem := d.libraryHook(id, l.view.PortableHookEvents)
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
	// An edit that changes what the hook writes takes the old one out of the agents that run it
	// before the save, while Core still translates it as it was written, and puts the new one in
	// after. A save that fails then puts the old one back, which the library still holds.
	rewrite := false
	if at >= 0 {
		rewrite = !writtenSame(library.Hooks[at], hook)
		hook = library.Hooks[at].Edit(hook)
		library.Hooks[at] = hook
	} else {
		library.Hooks = append(library.Hooks, hook)
	}
	on := agentsWith(l.view.States.Hooks[id], agents.ItemOn)
	revision := l.view.Revision
	d.open = false
	put := agents.LibraryChange{Category: "hooks", Op: "put", ID: id}
	m.change("agentLibrary.save", []string{"hook:" + id}, func(ctx context.Context, source Source) error {
		var taken []string
		if rewrite {
			for _, key := range on {
				if _, err := source.ApplyLibrary(ctx, key, removeHookChange(id)); err != nil {
					putBack(ctx, source, taken, put)
					return err
				}
				taken = append(taken, key)
			}
		}
		if _, err := source.SaveLibrary(ctx, revision, library); err != nil {
			putBack(ctx, source, taken, put)
			return err
		}
		for _, key := range on {
			if _, err := source.ApplyLibrary(ctx, key, put); err != nil {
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

// putBack puts a library hook back into the agents an edit took it out of, after the edit failed.
// The edit's error is the one shown: a put that fails too leaves the agent's switch off, which the
// read that follows shows.
func putBack(ctx context.Context, source Source, keys []string, put agents.LibraryChange) {
	for _, key := range keys {
		_, _ = source.ApplyLibrary(ctx, key, put)
	}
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
		if _, ok := l.libraryHook(id); !ok {
			continue
		}
		gone[id] = true
		items = append(items, "hook:"+id)
		for _, key := range agentsWith(l.view.States.Hooks[id], agents.ItemOn) {
			removals = append(removals, agentChange{agent: key, change: removeHookChange(id)})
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
		if _, ok := m.library.libraryHook(id); ok {
			m.apply(agent, "hook:"+id, removeHookChange(id))
		}
	case agents.ItemOff:
		m.apply(agent, "hook:"+id, agents.LibraryChange{Category: "hooks", Op: "put", ID: id})
	}
}

// bringHook copies a hook an agent has into the library.
func (m *Model) bringHook(found agents.AgentHook) {
	m.bringHooks([]agents.AgentHook{found}, "aiWindow.library.hooks.bringIn")
}

// bringHooks copies the hooks agents run into the library, which one save does for all of them: a
// hook that is a portable event goes in as that event, so that it can be put into every agent that
// runs it. action is what the host's log records.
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
		event, matcher := hook.Event, hook.Matcher
		if hook.Portable != nil {
			event, matcher = hook.Portable.Event, hook.Portable.Matcher
		}
		library.Hooks = append(library.Hooks, agents.LibraryHook{
			ID: id, Event: event, Matcher: matcher, Command: hook.Command, TimeoutSeconds: hook.TimeoutSeconds,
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
