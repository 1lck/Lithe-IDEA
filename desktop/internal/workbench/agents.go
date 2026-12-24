package workbench

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/loginenv"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/1lck/Lithe-IDEA/desktop/internal/termview"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/textview"
)

// This file is the logic of the Agent tool window (API-45, matrix id agent-native-sessions).
// Core runs every agent CLI and keeps the session records; the agents package names its
// commands and folds a session's events into a transcript. This file configures the agents the
// installed plugins declare, starts, prompts and closes the conversations of the open project,
// reads their events, opens an agent in a terminal and lists the recorded sessions.
//
// Nothing here knows a particular agent: names, tools, forms and session directories come from
// the plugins. Conversation text, prompts and tool output stay in memory and are never logged;
// the window logs only the action and, when one fails, Core's error code.

const (
	// agentWaitTimeout is how long one read of the event queue waits for an event.
	agentWaitTimeout = 5 * time.Second
	// agentRetryDelay is the pause after a failed read before the next one.
	agentRetryDelay = time.Second
	// agentCallTimeout bounds a prompt, a cancel, an answer or a close.
	agentCallTimeout = 30 * time.Second
	// agentStartTimeout bounds a start: the backend may start first and the CLI says hello.
	agentStartTimeout = 2 * time.Minute
	// agentSyncTimeout bounds reading the changed session files of the agents.
	agentSyncTimeout = 2 * time.Minute
	// agentEventLimit is the most events one read takes.
	agentEventLimit = 256
	// maxAgentConversations is how many conversations a window keeps before it takes ended ones
	// out to make room. Conversations that still run are never taken out; Core bounds those of
	// each agent.
	maxAgentConversations = 8
)

// agentCacheBase is the user's cache directory, which the session record cache goes under; a
// test replaces it.
var agentCacheBase = os.UserCacheDir

// agentsTab is the tab the Agent tool window shows.
type agentsTab int

const (
	agentsTabChat agentsTab = iota
	agentsTabHistory
)

// agentsState is the Agent tool window of a window: the agents Core knows, the conversations
// of the open project and the History tab. It belongs to the window thread.
type agentsState struct {
	catalog  []agents.CatalogAgent
	rejected []agents.Rejected
	plugins  []pluginservice.AgentPlugin
	// configured is set once Core answered a configuration; until then the window does not
	// say that no agent is installed.
	configured bool
	// menu is the header menu that is open.
	menu          agentsMenu
	switcherQuery string

	conversations []*agentConversation
	// current is the index of the conversation the window shows.
	current int
	// cursor is the sequence of the last event read from Core's queue; cursorSet says it was
	// probed, so events older than this window's first session are never read.
	cursor    uint64
	cursorSet bool
	// rewind is the cursor a start probed while a read was in flight: the read's answer may
	// already be past the new session's first events, so the next read starts from here.
	rewind    uint64
	rewinding bool
	pumping   bool
	// starts are the session starts in flight, by the agentResumeKey of the agent and the session
	// each resumes (empty for a new conversation). Each start is its own: one does not hold back
	// another, only a second start of the same session or a second new conversation of the same
	// agent. The value says the start is quiet, which shows nothing while it runs: a viewer's
	// background resume (warmRecord) or a conversation that goes on in place and shows its own
	// progress (continueConversation).
	starts map[string]bool
	// recoveryAcks are retained until Core confirms the wait carrying them.
	recoveryAcks []uint64
	// undecoded are the kinds of the events this build could not decode that were reported
	// already (reportUndecodedAgentEvents).
	undecoded map[string]bool

	// resumePrompts and resumeAttachments are the message and attachments typed under recorded
	// sessions, by agentResumeKey, waiting for the conversation that resumes the session
	// (agents_resume.go).
	resumePrompts     map[string]string
	resumeAttachments map[string][]string
	resumeReferences  map[string][]agents.ComposerReference
	// warmKey is the agentResumeKey of the session a viewer resumed when its field took focus,
	// before anything was sent (warmRecord); warmPending is set while that start runs. A session
	// nothing was sent to is closed once its viewer closes (closeAbandonedWarmup).
	warmKey     string
	warmPending bool
	// pendingContextPath and pendingContextRef are the file and line reference "Add to Agent"
	// asked for before any conversation was open; the conversation it started takes them
	// (agents_context.go). Neither is logged.
	pendingContextPath, pendingContextRef string

	tab     agentsTab
	history agentHistory
	// recordSync keeps the session records current for the views that read usage
	// (agents_records_sync.go).
	recordSync agentRecordSync
	// highlights are the replies whose code blocks the paint found complete and uncolored,
	// colored at the end of the paint (agents_markdown.go).
	highlights []*agentMarkdown
	// pendingDiffs are the file changes of tool calls the paint found not yet compared, compared
	// in Core at the end of the paint (agents_diff.go).
	pendingDiffs []agentDiffRequest
	// nextTab is the last editor tab number given to a conversation (agents_tab.go).
	nextTab int
	// thumbs are what the attachment chips show of the paths attached
	// (agents_attachments.go).
	thumbs agentThumbs
	// inspector is the plan and changes of the conversation the tool window shows; each editor
	// tab keeps its own (agentConversation.inspector), so toggling one leaves the others be.
	inspector agentInspector
	// menuFor is the conversation whose editor tab opened the menu that is open, for the menus
	// of an editor tab.
	menuFor *agentConversation
	// newMenuInSidebarList selects the list button as the sidebar picker anchor.
	newMenuInSidebarList bool
}

// agentsMenu is a menu of the Agent tool window's header or of its conversation's bar.
type agentsMenu int

const (
	agentsMenuNone agentsMenu = iota
	// agentsMenuNew lists the agents a new conversation can start with.
	agentsMenuNew
	// agentsMenuMore opens an agent's CLI in a terminal or updates it.
	agentsMenuMore
	// agentsMenuSwitch lists the conversations under the switcher of the conversation's bar
	// (agents_chat_view.go).
	agentsMenuSwitch
	// agentsMenuTab and agentsMenuTabNew are menus of an editor tab header; menuFor names the tab.
	agentsMenuTab
	agentsMenuTabNew
)

// agentConversation is one session the window started.
type agentConversation struct {
	recordTicket uint64
	// A failed view read retries independently. A withheld history ticket also requires a full snapshot.
	clearRecordTicket uint64
	projectionRetryAt time.Time
	resumeAfterPage   actionSurface
	agent             agents.CatalogAgent
	transcript        *agents.Transcript
	cliPath           string
	cliUpdateNotice   uint64
	// seen is the sequence of the last event applied, so events read again after a rewind
	// are applied once.
	seen uint64
	// recovered is independent of seen: a recovery can outlive replay history.
	recovered  uint64
	list       ui.ListState
	prompt     string
	references []agents.ComposerReference
	composer   agentComposerState
	// attachments are the paths of the files and folders attached to the next prompt, in the
	// order the user attached them; drop is the prompt card's area for files dragged from the
	// system, and pasting counts the pasted pictures still being saved (agents_attachments.go).
	attachments []string
	drop        ui.FileDropState
	pasting     int
	// busy is set while a prompt, a cancel or a close is on its way.
	busy bool
	// continuing is set while a stopped or recorded conversation is starting a resumed CLI
	// session in place to deliver its next prompt.
	continuing bool
	// stopping and queueBusy are independent requests, so Stop stays available while input is sent.
	stopping, queueBusy bool
	// queueFolded hides the rows of the queued inputs card under its header; queueList is its
	// list, whose rows the user drags to reorder, and queueKeys numbers Core's opaque input IDs
	// for the list's row keys, so a row keeps its identity as the queue changes
	// (agents_interaction.go).
	queueFolded bool
	queueList   ui.ListState
	queueKeys   map[string]int
	// Question answers are view drafts keyed by the opaque request and question IDs.
	questionDrafts    map[string]map[string]*agents.QuestionAnswer
	questionAnswering string
	questionGutter    bool
	// answering is the permission request whose answer is on its way.
	answering string
	// inspector is the plan and changes of the editor tab showing the conversation; the tool
	// window uses agentsState.inspector instead (agentInspectorOf).
	inspector agentInspector
	// historyOpen shows the History list in place of the conversation in its editor tab; the
	// tool window uses agentsState.tab instead.
	historyOpen  bool
	historyPanel *agentHistory
	// alertedRequests tracks permission and question request IDs already seen by the background
	// alert notifier so each waiting request notifies at most once (agents_attention.go).
	alertedRequests map[string]bool
	// selections keeps the text selection of each entry drawn, by the entry's serial, so a
	// selection stays put while the rows scroll and new events arrive.
	selections map[uint64]*ui.TextSelectionState
	// markdown keeps the view of each reply drawn, by the entry's serial; selected is the reply
	// whose text is selected.
	markdown map[uint64]*agentMarkdown
	selected *agentMarkdown
	// expanded are the thoughts and the tool calls opened to their text, command or output, by
	// the entry's serial, and folded the completed turns whose work the user folded under their
	// worked line, by turn: a completed turn shows its work until then.
	expanded map[uint64]bool
	folded   map[uint64]bool
	// diffs are the Core comparisons of the file changes tool calls carry, by the entry's serial;
	// toolOutputs keeps the virtualized scroll list and split lines of each tool call's output;
	// expandedDiff are the permission requests whose change preview the user showed (true) or hid
	// (false), absent while it follows its size (agents_diff.go).
	diffs        map[uint64]*agentEntryDiff
	toolOutputs  map[uint64]*agentToolOutputState
	expandedDiff map[uint64]bool
	// permissionCommand keeps the scrollable command viewport of the pending permission card.
	permissionCommand *agentPermissionCommandState
	// diffCollapsed holds diff cards the user folded, by entry serial.
	diffCollapsed map[uint64]bool
	// diffUnified holds diff cards switched to unified in a wide host, by entry serial.
	diffUnified map[uint64]bool
	// sidebarDiff lays out the changed files the tool window lists under the chat once the
	// agent's work has come to rest; nil until the session changed a file (agents_sidebar_diff.go).
	sidebarDiff *agentSidebarDiffState
	// turnTimes is when each turn the window saw started and ended, by turn; timed is the turn
	// in progress being timed and sentAt when the prompt waiting for its turn was sent.
	turnTimes map[uint64]agentTurnTime
	timed     uint64
	sentAt    time.Time
	// pruned and prunedCount are the serial of the first entry and how many entries there were
	// when the per-entry state was last pruned.
	pruned      uint64
	prunedCount int
	// title is the agent's own title of the session, read from its session record; firstLine is
	// the first line of the first prompt, which names the conversation until the agent's title
	// is known. Neither is logged.
	title, firstLine string
	// resumed is set for a conversation that resumes a recorded session, whose title can be read
	// at once.
	resumed  bool
	history  *agentRecord
	resumeID string
	// rest is set while the conversation's CLI rests or comes back from it, usedAt when the user or
	// the agent last did something in it, restAfter when Core may be asked again after it kept the
	// CLI running, and rested what the last CLI reported about its work, shown until the resumed one
	// reports its own (agents_rest.go).
	rest              *agentRest
	usedAt, restAfter time.Time
	rested            *agents.Header
	// sendWhenReady sends the prompt field as soon as the conversation takes a prompt: the
	// message typed under a recorded session, which resumed the session to be sent. It stays set
	// until sendReadyPrompts sends it.
	sendWhenReady bool
	// titleWanted asks for the title to be read again; titleReading is set while a read runs.
	titleWanted, titleReading bool

	// picks are the values the user picked for the settings the backend reports, by setting
	// ID: each shows until the backend reports its settings again or the pick fails.
	picks map[string]string
	// effort is the reasoning effort slider, at the index of a value of the thoughtLevel
	// setting; effortMoved says the user moved it since it was last put at the value shown.
	// effortMarks are its marks, made for the values effortFor lists.
	effort      ui.SliderState
	effortMoved bool
	effortMarks []ui.SliderMark
	effortFor   string
	// settingsOpen says the settings menu is open; contextOpen the card of the context used.
	settingsOpen, contextOpen bool
	// settingsPage is the ID of the setting whose values the settings menu lists on a page of
	// their own, empty for the menu's first page; settingsFrom names the pill of the prompt card
	// that opened the menu, which it opens over.
	settingsPage, settingsFrom string
	models                     agentModelPicker
	settingList                ui.ListState
	// settingListFor is the setting whose values settingList showed when the menu opened its
	// page: the list puts its keyboard row on the value in effect once per page it shows.
	settingListFor string
	// planOpen says the plan card lists every entry, not only the one in progress.
	planOpen bool
	// rows are the rows the transcript shows, made again each paint from the entries, and
	// prompts the rows of the user's prompts among them (agents_chat_view.go).
	rows    []agentRow
	prompts []int
	// tab is the editor tab that shows the conversation, zero while the Agent tool window
	// shows it (agents_tab.go).
	tab int
	// navCard is one more than the prompt whose card the navigator shows, zero when none.
	navCard int
	// transcriptBox is the transcript list this paint declared and shownRows its rows, by
	// index in order: laid out, they tell which row is at the top of the list. They hold
	// only for the paint that declared them.
	transcriptBox ui.Box // viva:ignore kept-context
	streamGutter  bool
	// frameBox is the frame agentChatBody declared the conversation in this paint: the whole
	// Agent root in an editor tab, everything under the tool window's header in the Agent tool
	// window. It holds only for the paint that declared it.
	frameBox  ui.Box // viva:ignore kept-context
	shownRows []agentShownRow
	// readRow is one more than the row being read as the last paint laid the transcript out
	// (transcriptRead), zero when it showed none.
	readRow int
}

// agentShownRow is a transcript row a paint declared and its element.
type agentShownRow struct {
	index int
	box   ui.Box // viva:ignore kept-context
}

// shownValue is the value the conversation shows for setting: the user's pick on its way,
// else the value in force, or the one a rest puts back.
func (conversation *agentConversation) shownValue(setting *agents.ConfigOption) string {
	if conversation.rest != nil {
		if value, ok := conversation.rest.restore.Value(setting.ID); ok {
			return value
		}
	}
	if picked, ok := conversation.picks[setting.ID]; ok {
		return picked
	}
	return setting.CurrentValue
}

// shownIndex is the index of the value shown for setting among its values, -1 when it lists
// none such.
func (conversation *agentConversation) shownIndex(setting *agents.ConfigOption) int {
	value := conversation.shownValue(setting)
	return slices.IndexFunc(setting.Options, func(option agents.ConfigValue) bool { return option.Value == value })
}

// selection is the text selection of the entry with serial, made when the entry is first drawn.
func (conversation *agentConversation) selection(serial uint64) *ui.TextSelectionState {
	if conversation.selections == nil {
		conversation.selections = map[uint64]*ui.TextSelectionState{}
	}
	state := conversation.selections[serial]
	if state == nil {
		state = &ui.TextSelectionState{}
		conversation.selections[serial] = state
	}
	return state
}

// pruneSelections forgets the selections, reply views, opened tool calls and turn times of the
// entries the transcript no longer holds: those dropped to keep its bounds, and recorded ones it
// read again. Earlier recorded pages come in front of the entries with later serials, so what it
// holds is looked up rather than compared with its first serial.
func (conversation *agentConversation) pruneSelections() {
	entries := conversation.transcript.Entries
	first := uint64(0)
	if len(entries) > 0 {
		first = entries[0].Serial
	}
	if first == conversation.pruned && len(entries) == conversation.prunedCount {
		return
	}
	conversation.pruned, conversation.prunedCount = first, len(entries)
	serials := make(map[uint64]bool, len(entries))
	turns := map[uint64]bool{}
	oldestLive := uint64(0)
	for _, entry := range entries {
		serials[entry.Serial] = true
		turns[entry.Turn] = true
		if entry.Turn != 0 && !agents.RecordedTurn(entry.Turn) && (oldestLive == 0 || entry.Turn < oldestLive) {
			oldestLive = entry.Turn
		}
	}
	// A live turn the window started timing may have no entry yet.
	gone := func(turn uint64) bool {
		if turns[turn] {
			return false
		}
		return agents.RecordedTurn(turn) || (oldestLive != 0 && turn < oldestLive)
	}
	for each := range conversation.turnTimes {
		if gone(each) {
			delete(conversation.turnTimes, each)
		}
	}
	for each := range conversation.folded {
		if gone(each) {
			delete(conversation.folded, each)
		}
	}
	for serial := range conversation.selections {
		if !serials[serial] {
			delete(conversation.selections, serial)
		}
	}
	for serial, md := range conversation.markdown {
		if !serials[serial] {
			md.cancelUserLinks()
			if conversation.selected == md {
				conversation.selected = nil
			}
			delete(conversation.markdown, serial)
		}
	}
	for serial := range conversation.expanded {
		if !serials[serial] {
			delete(conversation.expanded, serial)
		}
	}
	for serial := range conversation.diffs {
		if !serials[serial] {
			delete(conversation.diffs, serial)
		}
	}
	for serial := range conversation.toolOutputs {
		if !serials[serial] {
			delete(conversation.toolOutputs, serial)
		}
	}
	for _, state := range []map[uint64]bool{conversation.expandedDiff, conversation.diffCollapsed, conversation.diffUnified} {
		for serial := range state {
			if !serials[serial] {
				delete(state, serial)
			}
		}
	}
}

// Each request starts at the first row, even when the next command is identical.
type agentPermissionCommandState struct {
	permission string
	source     string
	lines      textview.Strings
	view       textview.View
}

func (conversation *agentConversation) pendingCommand(permission, command string) *agentPermissionCommandState {
	state := conversation.permissionCommand
	if command == "" {
		conversation.permissionCommand = nil
	} else if state == nil || state.permission != permission || state.source != command {
		lines := strings.Split(strings.ReplaceAll(command, "\r\n", "\n"), "\n")
		lines[0] = "$ " + lines[0]
		conversation.permissionCommand = &agentPermissionCommandState{permission: permission, source: command, lines: lines}
	}
	return conversation.permissionCommand
}

// agentToolOutputState keeps the text viewport's selection and caches its source lines.
type agentToolOutputState struct {
	source   string
	lines    textview.Strings
	revision uint64
	view     textview.View
}

// toolOutput updates the cached source only when the output changes.
func (conversation *agentConversation) toolOutput(serial uint64, output string) *agentToolOutputState {
	if conversation.toolOutputs == nil {
		conversation.toolOutputs = map[uint64]*agentToolOutputState{}
	}
	state := conversation.toolOutputs[serial]
	if state == nil {
		state = &agentToolOutputState{}
		conversation.toolOutputs[serial] = state
	}
	if state.revision == 0 || state.source != output {
		if !strings.HasPrefix(output, state.source) {
			// A replacement (including a truncated tail) can reuse line numbers for other text.
			state.view.Selection.Clear()
		}
		normalized := strings.ReplaceAll(output, "\r\n", "\n")
		state.source = output
		state.lines = strings.Split(normalized, "\n")
		state.revision++
	}
	return state
}

// toggleExpanded shows or hides the text of the thought, or the output of the tool call, with
// serial.
func (conversation *agentConversation) toggleExpanded(serial uint64) {
	conversation.expanded = toggleKey(conversation.expanded, serial)
}

// toggleFolded folds the work of a completed turn under its worked line, or shows it again.
func (conversation *agentConversation) toggleFolded(turn uint64) {
	conversation.folded = toggleKey(conversation.folded, turn)
}

// toggleKey adds key to set or takes it out, making the set when it has none.
func toggleKey(set map[uint64]bool, key uint64) map[uint64]bool {
	if set[key] {
		delete(set, key)
		return set
	}
	if set == nil {
		set = map[uint64]bool{}
	}
	set[key] = true
	return set
}

// agentTurnTime is when a turn started, as the window saw it (the prompt being sent, or the
// first sign of the turn), and when it ended; ended is zero while it runs.
type agentTurnTime struct {
	started, ended time.Time
}

// worked is how long a completed turn took, false while it runs or when the window did not see
// it start.
func (conversation *agentConversation) worked(turn uint64) (time.Duration, bool) {
	times, ok := conversation.turnTimes[turn]
	if !ok || times.started.IsZero() || times.ended.IsZero() {
		return 0, false
	}
	return times.ended.Sub(times.started), true
}

// timeTurns notes, at now, the turn in progress changing: the one that was in progress ended and
// the new one started, at the time its prompt was sent when the window sent it.
func (conversation *agentConversation) timeTurns(now time.Time) {
	conversation.timeTurn(conversation.transcript.ActiveTurn, now)
}

func (conversation *agentConversation) timeTurn(active uint64, now time.Time) {
	if active == conversation.timed {
		return
	}
	if conversation.turnTimes == nil {
		conversation.turnTimes = map[uint64]agentTurnTime{}
	}
	if previous := conversation.timed; previous != 0 {
		if times, ok := conversation.turnTimes[previous]; ok {
			times.ended = now
			conversation.turnTimes[previous] = times
		}
	}
	if active != 0 {
		started := now
		if !conversation.sentAt.IsZero() {
			started, conversation.sentAt = conversation.sentAt, time.Time{}
		}
		conversation.turnTimes[active] = agentTurnTime{started: started}
	}
	conversation.timed = active
}

// agentCatalogResult is what a configuration found, handed to the window thread. Stale
// reports that a later configuration reached Core first, so this one changed nothing.
type agentCatalogResult struct {
	configured agents.Configured
	plugins    []pluginservice.AgentPlugin
	err        error
	stale      bool
}

// agentConfigureTicket is one configuration of the agents, taken on the window thread: the
// consent it hands Core and its number among the configurations.
type agentConfigureTicket struct {
	consent    agents.Consent
	generation uint64
}

// agentConfigureTicket starts a configuration with the user's current consent.
func (a *App) agentConfigureTicket() agentConfigureTicket {
	a.agentConfigureIssued++
	return agentConfigureTicket{consent: agents.Consent(a.settings.AgentSessionConsent).Clone(), generation: a.agentConfigureIssued}
}

// configureAgents hands Core the agents of the snapshot's plugins and opens the session record
// cache for them, off the window thread. Each plugin is granted what its manifest asks for,
// with agents.sessions.read only when the user consented for it. The cache opens whenever an
// agent declares session files, consent or not, so taking a consent back can drop what an
// earlier run cached; Core reads no session file of an agent without the grant. The agent
// library opens with every configuration that succeeds.
func (a *App) configureAgents(ctx context.Context, snapshot pluginservice.InstalledSnapshot, ticket agentConfigureTicket) agentCatalogResult {
	kernel := a.agentKernel
	if kernel == nil {
		return agentCatalogResult{}
	}
	a.agentConfigureMu.Lock()
	defer a.agentConfigureMu.Unlock()
	if ticket.generation <= a.agentConfigureDone {
		return agentCatalogResult{stale: true}
	}
	a.agentConfigureDone = ticket.generation
	plugins, readErr := snapshot.AgentPlugins()
	a.readAgentIcons(ctx, plugins)
	configured, err := kernel.Configure(ctx, agentConfiguration(plugins, ticket.consent))
	result := agentCatalogResult{configured: configured, plugins: plugins, err: errors.Join(readErr, err)}
	if err == nil && slices.ContainsFunc(configured.Agents, func(agent agents.CatalogAgent) bool { return agent.ReadsSessions }) {
		config, pricesStale, configErr := a.agentRecordsConfigWithStatus(ctx, configured.Agents)
		if configErr == nil {
			_, configErr = kernel.ConfigureRecords(ctx, config)
			if configErr == nil && pricesStale {
				a.maybeRefreshAgentPrices(config)
			}
		}
		result.err = errors.Join(result.err, configErr)
	}
	// The library opens with no agent too: the user keeps its servers, hooks and instructions
	// before any agent takes them.
	if err == nil {
		config, configErr := a.agentLibraryConfig(configured.Agents)
		if configErr == nil {
			configErr = kernel.ConfigureLibrary(ctx, config)
		}
		result.err = errors.Join(result.err, configErr)
	}
	return result
}

// agentLibraryConfig is the agent library's configuration: a directory beside the preferences,
// in the platform's application data (Application Support on macOS, AppData on Windows), which
// Core owns and creates on the first save, the user's home, and the environment values the
// agents' configuration paths may name. Naming the directory writes nothing.
func (a *App) agentLibraryConfig(catalog []agents.CatalogAgent) (agents.LibraryConfig, error) {
	directory, err := a.agentDataDirectory("agent-library")
	if err != nil {
		return agents.LibraryConfig{}, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return agents.LibraryConfig{}, err
	}
	return agents.LibraryConfig{
		Directory:   directory,
		UserHome:    home,
		Environment: agentPathEnvironment(catalog),
	}, nil
}

// readAgentIcons reads the package icons the agents of the plugins declare, off the window
// thread, so a row draws them from memory; a broken icon is reported once and the row keeps the
// generic one.
func (a *App) readAgentIcons(ctx context.Context, plugins []pluginservice.AgentPlugin) {
	for _, plugin := range plugins {
		for _, declaration := range plugin.Icons {
			if err := a.pluginIcons.Read(plugin.PluginID, plugin.Package, declaration); err != nil {
				a.backgroundFailedIn(ctx, "plugin_icon", fmt.Errorf("%s: %w", plugin.PluginID, err))
			}
		}
	}
}

// agentConfiguration is agents.configure's plugins: each manifest with the permissions granted.
func agentConfiguration(plugins []pluginservice.AgentPlugin, consent agents.Consent) []agents.ConfiguredPlugin {
	configured := make([]agents.ConfiguredPlugin, 0, len(plugins))
	for _, plugin := range plugins {
		configured = append(configured, agents.ConfiguredPlugin{
			Manifest:           plugin.Manifest,
			GrantedPermissions: agents.GrantedPermissions(plugin.Permissions, consent.Plugin(plugin.PluginID)),
		})
	}
	return configured
}

// agentRecordsConfig is the session record cache's configuration: a directory under the user's
// cache directory, which Core owns, the user's home, the values of the environment variables the
// agents' session directories name, from the login shell first, the cached models.dev price table,
// and the usage data directory.
func (a *App) agentRecordsConfig(catalog []agents.CatalogAgent) (agents.RecordsConfig, error) {
	config, _, err := a.agentRecordsConfigWithStatus(context.Background(), catalog)
	return config, err
}

func (a *App) agentRecordsConfigWithStatus(ctx context.Context, catalog []agents.CatalogAgent) (agents.RecordsConfig, bool, error) {
	base, err := agentCacheBase()
	if err != nil {
		return agents.RecordsConfig{}, false, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return agents.RecordsConfig{}, false, err
	}
	directory := filepath.Join(base, "Lithe", "agent-sessions")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return agents.RecordsConfig{}, false, err
	}
	data, err := a.agentDataDirectory("agent-usage")
	if err != nil {
		return agents.RecordsConfig{}, false, err
	}
	pricesFile, stale, pricesErr := agents.EnsurePricesFile(directory, time.Now())
	if pricesErr != nil {
		a.backgroundFailedIn(ctx, "agent_prices", pricesErr)
	}
	return agents.RecordsConfig{
		CacheDirectory: directory,
		UserHome:       home,
		Environment:    agentPathEnvironment(catalog),
		PricesFile:     pricesFile,
		DataDirectory:  data,
	}, stale, nil
}

// maybeRefreshAgentPrices refreshes the cached models.dev price table in the background at most
// once per day per process, then asks Core to reload it when a newer table was fetched.
func (a *App) maybeRefreshAgentPrices(config agents.RecordsConfig) {
	kernel := a.agentKernel
	if kernel == nil || config.CacheDirectory == "" {
		return
	}
	now := time.Now()
	a.agentPricesMu.Lock()
	if !a.agentPricesAttempted.IsZero() && now.Sub(a.agentPricesAttempted) < 24*time.Hour {
		a.agentPricesMu.Unlock()
		return
	}
	a.agentPricesAttempted = now
	a.agentPricesMu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		pricesFile, updated, err := agents.RefreshPricesFile(ctx, config.CacheDirectory, nil, time.Now())
		if err != nil {
			a.backgroundFailedIn(ctx, "agent_prices", err)
			return
		}
		if !updated {
			return
		}
		config.PricesFile = pricesFile
		a.agentConfigureMu.Lock()
		defer a.agentConfigureMu.Unlock()
		if _, err := kernel.ConfigureRecords(ctx, config); err != nil {
			a.backgroundFailedIn(ctx, "agent_prices", err)
		}
	}()
}

// agentDataDirectory is a directory of Core's beside the preferences, in the platform's application
// data (Application Support on macOS, AppData on Windows), never in the installed package. The
// usage data directory holds what the user sets for usage, prices, currency and alerts
// (usage-settings.json), and the rate-limit history Core keeps from what the agents report
// (rate-limit-history.json, 35 days at most). Core owns both files and creates the directory on
// its first write; naming it writes nothing, and they stay when the records cache is dropped.
func (a *App) agentDataDirectory(name string) (string, error) {
	if a.store != nil {
		return filepath.Join(a.store.Dir(), name), nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, store.Directory, name), nil
}

// agentPathEnvironment is the values of the environment variables the agents' session and
// configuration directories name, from the login shell first.
func agentPathEnvironment(catalog []agents.CatalogAgent) map[string]string {
	login := loginenv.Environment()
	environment := map[string]string{}
	for _, agent := range catalog {
		for _, name := range agent.SessionRootVariables {
			value := login[name]
			if value == "" {
				value = os.Getenv(name)
			}
			if value != "" {
				environment[name] = value
			}
		}
	}
	return environment
}

// applyAgentCatalog keeps what a configuration found. Conversations of an agent that is gone
// stay as they are: Core ended them and their exit event says so. A plugin Core refused is
// announced once, not on every configuration that refuses it again.
func (a *App) applyAgentCatalog(result agentCatalogResult) {
	if a.agentKernel == nil || result.stale {
		return
	}
	v := &a.agentsView
	previous := v.rejected
	if result.err != nil {
		a.backgroundFailed("agents_configure", result.err)
	}
	if result.err == nil || len(result.configured.Agents) > 0 {
		v.catalog = result.configured.Agents
		v.rejected = result.configured.Rejected
		v.plugins = result.plugins
		v.configured = true
	}
	for _, rejected := range result.configured.Rejected {
		if slices.Contains(previous, rejected) {
			continue
		}
		a.operationRejected("agents_configure", "plugin_rejected")
		a.notify(i18n.SharedFormat(a.language(), "desktop.agents.pluginRejected", map[string]string{"plugin": rejected.PluginID, "reason": rejected.Message}))
	}
	a.publishAgentSettings()
	a.publishAIWindowAgents()
	a.refreshIDEAPISessionTools()
	readable := v.readableAgents()
	v.history.forgetUnreadable(readable)
	if v.history.record != nil && !v.recordReadable(v.history.record) {
		a.closeRecord()
	}
	for _, conversation := range v.conversations {
		if conversation.historyPanel != nil {
			conversation.historyPanel.forgetUnreadable(readable)
		}
		if conversation.history != nil && !v.recordReadable(conversation.history) {
			a.releaseRecordView(conversation.history)
			conversation.history = nil
			conversation.recordTicket++
			conversation.transcript.HideHistory(conversation.recordTicket)
			conversation.resumeAfterPage = ""
			if conversation.transcript.Session != "" {
				conversation.clearRecordTicket = conversation.recordTicket
				conversation.projectionRetryAt = time.Time{}
			}
		}
	}
	if a.agentRecordSyncConsumerOpen() || a.agentsView.recordSync.requested {
		a.syncAgentRecords(true)
	}
	if a.project != nil {
		a.resumePendingAgent(a.project)
		a.pumpAgentEvents(a.project)
	}
}

// selectConversation shows conversation in the window, when it is still there.
func (a *App) selectConversation(conversation *agentConversation) {
	v := &a.agentsView
	if at := slices.Index(v.conversations, conversation); at >= 0 {
		v.current = at
	}
}

// currentConversation is the conversation the window shows, nil when there is none.
func (a *App) currentConversation() *agentConversation {
	v := &a.agentsView
	if v.current < 0 || v.current >= len(v.conversations) {
		return nil
	}
	return v.conversations[v.current]
}

// starting reports whether a start the window shows is in flight.
func (v *agentsState) starting() bool {
	for _, quiet := range v.starts {
		if !quiet {
			return true
		}
	}
	return false
}

// beginStart notes that the start of the session key names is in flight, and endStart that it
// ended.
func (v *agentsState) beginStart(key string, quiet bool) {
	if v.starts == nil {
		v.starts = map[string]bool{}
	}
	v.starts[key] = quiet
}

func (v *agentsState) endStart(key string) { delete(v.starts, key) }

// canStartConversation reports whether agent may start a new conversation from the header.
func (a *App) canStartConversation(agent agents.CatalogAgent) bool {
	return a.canStartSession(agent, "")
}

// canStartSession reports whether agent may start a session that resumes its session resume, a
// new conversation when resume is empty. A start of the same session that is still in flight
// refuses a second one; starts of other sessions and other agents do not.
func (a *App) canStartSession(agent agents.CatalogAgent, resume string) bool {
	_, inFlight := a.agentsView.starts[agentResumeKey(agent.PluginID, agent.AgentID, resume)]
	return a.agentKernel != nil && !inFlight && agent.MayRun &&
		agent.HasMode("native") && agent.HasForm("conversation")
}

// refuseAgent reports whether the project cannot run agents, telling the user why: Core runs
// the CLI on this computer, so a remote workspace refuses it, and in safe mode the user is
// asked to trust the project first, then proceed runs.
func (a *App) refuseAgent(p *project, operation string, proceed func()) bool {
	if p == nil || a.agentKernel == nil {
		return true
	}
	if a.refuseRemote(p, operation) {
		return true
	}
	if p.safeMode() {
		a.askToTrustProject(p, proceed)
		return true
	}
	return false
}

// startConversation starts a native session of agent in the project, resuming the agent's own
// session resume when it is not empty.
func (a *App) startConversation(p *project, agent agents.CatalogAgent, resume string) {
	a.startConversationIn(p, agent, resume, false)
}

// startConversationIn starts a session as startConversation does, showing it in an editor tab
// when inEditor is set and in the Agent tool window otherwise.
func (a *App) startConversationIn(p *project, agent agents.CatalogAgent, resume string, inEditor bool) {
	if a.refuseAgent(p, "agents_start", func() { a.startConversationIn(p, agent, resume, inEditor) }) {
		// The viewer can be edited again; its message still waits in case the project is
		// trusted and the start goes on.
		a.releaseResumeViewer(agent.PluginID, agent.AgentID, resume)
		return
	}
	v := &a.agentsView
	if !a.canStartSession(agent, resume) {
		v.pendingContextPath, v.pendingContextRef = "", ""
		a.operationRejected("agents_start", "agent_unavailable")
		a.dropResumePrompt(agent.PluginID, agent.AgentID, resume)
		return
	}
	a.performed("agents.start", surfaceButton)
	kernel, service, root := a.agentKernel, a.plugins, p.root
	base := append(loginenv.Environ(), a.terminalEnvironment(termview.Program{})...)
	key := agentResumeKey(agent.PluginID, agent.AgentID, resume)
	warm := resume != "" && v.warmPending && v.warmKey == key
	v.beginStart(key, warm)
	a.background(p, agentStartTimeout, func(ctx context.Context) func(*App) {
		history := readResumeHistory(ctx, kernel, service, agent, resume)
		session, probe, path, err := a.startAgentSession(ctx, kernel, service, agent, root, resume, "", base)
		// Until the window takes ownership, closing the project releases a start
		// whose posted UI callback will be discarded.
		var transfer func() bool
		if err == nil {
			transfer = context.AfterFunc(p.ctx, func() { a.closeUnclaimedAgentSession(kernel, session) })
		}
		if err == nil && history != nil && history.err == nil {
			history.page, history.err = kernel.InstallRecordPage(ctx, session, 1, history.page, true, true, 0)
		}
		return func(a *App) {
			if transfer != nil && !transfer() {
				return
			}
			// A session its viewer resumed in the background leaves the window showing what it
			// showed, unless a message typed under the viewer waits for it.
			v := &a.agentsView
			_, waitingPrompt := v.resumePrompts[key]
			waiting := waitingPrompt || len(v.resumeAttachments[key]) > 0
			quiet := warm && !waiting
			shown, tab := a.currentConversation(), v.tab
			v.endStart(key)
			a.finishConversationStart(p, agent, session, probe, resume != "", inEditor, err)
			if quiet {
				if shown != nil {
					a.selectConversation(shown)
				}
				v.tab = tab
			}
			if warm {
				a.settleWarmup(key, err)
			}
			if err != nil && resume != "" {
				a.dropResumePrompt(agent.PluginID, agent.AgentID, resume)
			}
			if err == nil {
				if conversation := a.agentsView.conversation(session); conversation != nil {
					conversation.cliPath = path
					conversation.recordTicket = 1
					conversation.resumeID = resume
					if resume != "" {
						conversation.transcript.AgentSessionID = resume
					}
					if history != nil && slices.Contains(a.agentsView.readableAgents(), history.session.Agent) {
						a.applyResumeHistory(conversation, history)
					}
					if resume != "" {
						a.takeResumePrompt(p, conversation, resume)
					}
				}
			}
		}
	})
}

// closeUnclaimedAgentSession releases a started CLI whose project or reader disappeared before handoff.
func (a *App) closeUnclaimedAgentSession(kernel *agents.Client, session string) {
	ctx, cancel := context.WithTimeout(context.Background(), agentCallTimeout)
	defer cancel()
	if err := errors.Join(kernel.ReleaseView(ctx, session), kernel.Close(ctx, session)); err != nil {
		a.backgroundFailedIn(ctx, "agents_close", err)
	}
}

// startAgentSession starts the backend, resolves the agent's tool, probes the event queue and
// starts the session, off the window thread.
func (a *App) startAgentSession(ctx context.Context, kernel *agents.Client, service *pluginservice.Service, agent agents.CatalogAgent, root, resume, previousView string, base []string) (session string, cursor uint64, path string, err error) {
	if service != nil {
		if err := service.EnsureAgentBackend(ctx, agent.PluginID, agent.AgentID); err != nil {
			return "", 0, "", err
		}
	}
	tool, err := a.resolveAgentTool(ctx, root, agent.PluginID, agent.Tool)
	if err != nil {
		return "", 0, "", err
	}
	environment, _ := agents.LaunchEnvironment(base, tool.Environment)
	var rootURI string
	if a.kernel != nil {
		if rootURI, err = a.kernel.PluginDocumentURI(ctx, root, "auto"); err != nil {
			return "", 0, "", err
		}
	}
	probe, err := kernel.Latest(ctx)
	if err != nil {
		return "", 0, "", err
	}
	session, err = kernel.Start(ctx, agents.StartRequest{
		PluginID: agent.PluginID, AgentID: agent.AgentID, Cwd: root, ToolPath: tool.Path,
		RootURI: rootURI, Resume: resume, WorkspaceTrusted: true, Environment: environment, Projection: true, PreviousView: previousView,
	})
	return session, probe, tool.Path, err
}

// finishConversationStart shows the started session, in an editor tab when inEditor is set, and
// reads its events from the probed sequence, or says why it did not start.
func (a *App) finishConversationStart(p *project, agent agents.CatalogAgent, session string, probe uint64, resumed, inEditor bool, err error) {
	v := &a.agentsView
	if err != nil {
		v.pendingContextPath, v.pendingContextRef = "", ""
		if errors.Is(err, context.Canceled) {
			return
		}
		a.operationFailed("agents_start", err)
		if agentToolMissing(err) {
			a.notifyAgentToolMissing(agent)
			return
		}
		a.notifyError(i18n.SharedFormat(a.language(), "desktop.agents.startFailed", map[string]string{"agent": agent.DisplayName, "reason": a.agentFailure(err)}))
		return
	}
	conversation := &agentConversation{agent: agent, transcript: agents.NewTranscript(session, agent.PluginID, agent.AgentID), seen: probe, resumed: resumed, usedAt: a.now()}
	v.conversations = append(v.conversations, conversation)
	a.trimConversations(p, conversation)
	if !inEditor {
		a.selectConversation(conversation)
		v.tab = agentsTabChat
	}
	a.takePendingAgentContext(conversation)
	switch {
	case !v.cursorSet || !v.pumping:
		v.cursor, v.cursorSet = probe, true
	case !v.rewinding || probe < v.rewind:
		v.rewind, v.rewinding = probe, true
	}
	if inEditor {
		a.openAgentTab(p, conversation)
	}
	a.pumpAgentEvents(p)
}

// trimConversations takes ended conversations out of the window, oldest first, until it keeps
// at most maxAgentConversations. It never takes out keep, a conversation that still runs, or one
// that is being resumed: dropping those would leave a CLI process running with nothing showing
// it, so the window holds more than the bound while they all run, and Core bounds how many run.
// One that rests did not end for the user and stays too.
func (a *App) trimConversations(p *project, keep *agentConversation) {
	v := &a.agentsView
	for len(v.conversations) > maxAgentConversations {
		at := slices.IndexFunc(v.conversations, func(each *agentConversation) bool {
			return each != keep && !each.transcript.Live() && !each.continuing && each.rest == nil
		})
		if at < 0 {
			return
		}
		a.forgetConversation(p, v.conversations[at])
	}
}

// forgetConversation takes the conversation out of the window with its editor
// tab. The next conversation takes its place if the removed one was shown.
func (a *App) forgetConversation(p *project, conversation *agentConversation) {
	a.closeAgentTab(p, conversation)
	v := &a.agentsView
	at := slices.Index(v.conversations, conversation)
	if at < 0 {
		return
	}
	a.releaseConversationView(conversation)
	v.conversations = slices.Delete(v.conversations, at, at+1)
	if at < v.current {
		v.current--
	}
	v.current = min(v.current, len(v.conversations)-1)
}

// liveConversations reports whether any conversation still runs.
func (v *agentsState) liveConversations() bool {
	return slices.ContainsFunc(v.conversations, func(conversation *agentConversation) bool {
		return conversation.needsAgentRead(v.cursor)
	})
}

func (c *agentConversation) needsAgentRead(cursor uint64) bool {
	return c.transcript.Live() || c.transcript.More || c.transcript.ExitSequence > cursor || c.clearRecordTicket != 0 || !c.projectionRetryAt.IsZero()
}

// One pump takes a UI-thread snapshot of each session's unfinished work.
type agentProjectionRead struct {
	clear            uint64
	pending, delayed bool
	err              error
}

func (v *agentsState) projectionReads(now time.Time) (map[string]uint64, map[string]*agentProjectionRead, time.Duration) {
	versions := map[string]uint64{}
	reads := map[string]*agentProjectionRead{}
	timeout := agentWaitTimeout
	for _, c := range v.conversations {
		if !c.needsAgentRead(v.cursor) {
			continue
		}
		t := c.transcript
		read := &agentProjectionRead{clear: c.clearRecordTicket, pending: t.More || c.clearRecordTicket != 0 || !c.projectionRetryAt.IsZero(), delayed: now.Before(c.projectionRetryAt)}
		reads[t.Session] = read
		versions[t.Session] = t.Revision
		if read.delayed {
			timeout = min(timeout, max(time.Millisecond, c.projectionRetryAt.Sub(now)))
		} else if read.pending {
			timeout = 0
		}
	}
	if len(reads) == 0 {
		timeout = 0
	} // Flush restored drafts after the last CLI exits.
	return versions, reads, timeout
}

// Read each changed session independently so an expired chunk cannot discard another
// session's update, replay events, or recovery acknowledgements.
func readAgentProjections(ctx context.Context, kernel *agents.Client, batch *agents.EventBatch, versions map[string]uint64, reads map[string]*agentProjectionRead) {
	changed := map[string]bool{}
	for _, e := range batch.Events {
		changed[e.Session] = true
	}
	for id, read := range reads {
		if read.delayed {
			delete(batch.Projections, id)
			continue
		}
		after := versions[id]
		if !read.pending {
			if _, inline := batch.Projections[id]; inline || (!changed[id] && !batch.Missed && after != 0) {
				continue
			}
		}
		delete(batch.Projections, id)
		call, cancel := context.WithTimeout(ctx, agentCallTimeout)
		if read.clear != 0 {
			read.err = kernel.ClearRecord(call, id, read.clear)
			after = 0
		}
		var update agents.ProjectionBatch
		if read.err == nil {
			update, read.err = kernel.ReadProjection(call, id, after)
		}
		cancel()
		if read.err == nil {
			batch.Projections[id] = update
		}
	}
}

// A newer revocation wins over an in-flight read. Keep the local privacy fence
// until Core acknowledges the same ticket, including when a clear has to be retried.
func (a *App) finishAgentProjectionReads(batch *agents.EventBatch, reads map[string]*agentProjectionRead, now time.Time) {
	for id, read := range reads {
		c := a.agentsView.conversation(id)
		if c == nil || c.clearRecordTicket != read.clear {
			delete(batch.Projections, id)
			continue
		}
		if read.delayed {
			continue
		}
		if read.err != nil {
			var ce *core.Error
			if errors.As(read.err, &ce) && ce.Details == "agents.unknownSession" {
				c.clearRecordTicket = 0
				c.projectionRetryAt = time.Time{}
				c.transcript.More = false
			} else {
				a.backgroundFailed("agents_events", read.err)
				c.projectionRetryAt = now.Add(agentRetryDelay)
			}
			continue
		}
		if update, ok := batch.Projections[id]; ok {
			if read.clear != 0 && (len(update.Pages) == 0 || update.Pages[len(update.Pages)-1].Ticket < read.clear) {
				delete(batch.Projections, id)
				c.projectionRetryAt = now.Add(agentRetryDelay)
				continue
			}
			c.clearRecordTicket = 0
			c.projectionRetryAt = time.Time{}
		}
	}
}

// pumpAgentEvents reads the next events of the queue while a conversation runs. The read is
// not the user's action, so it carries none.
func (a *App) pumpAgentEvents(p *project) {
	v := &a.agentsView
	if v.pumping || !v.cursorSet || (!v.liveConversations() && len(v.recoveryAcks) == 0) || a.agentKernel == nil || p == nil {
		return
	}
	v.pumping = true
	kernel, after := a.agentKernel, v.cursor
	versions, reads, timeout := v.projectionReads(a.now())
	acknowledge := slices.Clone(v.recoveryAcks)
	a.within(operation{}, func(a *App) {
		a.background(p, 0, func(ctx context.Context) func(*App) {
			batch, err := kernel.WaitProjected(ctx, after, timeout.Milliseconds(), agentEventLimit, acknowledge, versions)
			if err == nil {
				readAgentProjections(ctx, kernel, &batch, versions, reads)
			}
			if err != nil && ctx.Err() == nil {
				// The next read waits a moment, so a Core that keeps failing is not asked in a loop.
				timer := time.NewTimer(agentRetryDelay)
				select {
				case <-ctx.Done():
				case <-timer.C:
				}
				timer.Stop()
			}
			if ctx.Err() != nil {
				return nil
			}
			return func(a *App) {
				if err == nil {
					a.finishAgentProjectionReads(&batch, reads, a.now())
					a.agentsView.recoveryAcks = slices.DeleteFunc(a.agentsView.recoveryAcks, func(sequence uint64) bool {
						return slices.Contains(acknowledge, sequence)
					})
				}
				a.applyAgentEvents(p, batch, err)
			}
		})
	})
}

// applyAgentEvents folds a read's events into the conversations they belong to and reads on.
// Events of sessions other windows started are skipped.
func (a *App) applyAgentEvents(p *project, batch agents.EventBatch, err error) {
	v := &a.agentsView
	v.pumping = false
	if err != nil {
		a.backgroundFailed("agents_events", err)
	} else {
		a.reportUndecodedAgentEvents(batch)
		for _, event := range batch.Events {
			conversation := v.conversation(event.Session)
			if conversation == nil || event.Undecoded != nil || event.Sequence <= conversation.seen {
				continue
			}
			// Core owns transport failures and the SDK owns handler failures. Their
			// events supply the user-facing outcome without logging it a second time.
			switch {
			case event.Event.Kind == "questionAnswered" && !event.Event.Accepted:
				a.notifyError(i18n.Shared(a.language(), "desktop.agents.question.failed"))
			case event.Event.Kind == "interactionFailed":
				a.notifyError(i18n.SharedFormat(a.language(), "desktop.agents.requestFailed", map[string]string{"reason": i18n.Shared(a.language(), "desktop.agents.reason.backendUnavailable")}))
			}
		}
		for _, event := range batch.Recoveries {
			conversation := v.conversation(event.Session)
			if conversation != nil && event.Undecoded == nil && event.Sequence > conversation.recovered && event.Event.Code != "cancelled" {
				a.notifyError(i18n.Shared(a.language(), "desktop.agents.input.rejected"))
			}
		}
		applyAgentBatch(v, batch, a.now())
		a.tendAgentRests(p)
		a.publishCLIRecoveries(p, batch.Projections)
		a.notifyAgentBackgroundAttention(p)
		a.readAgentTitles(p)
	}
	a.pumpAgentEvents(p)
}

// reportUndecodedAgentEvents logs the events of batch this build could not decode and tells the
// user that one was skipped, once for each kind while the project is open: the events after it
// still arrive, but what the skipped one said is missing from its conversation.
func (a *App) reportUndecodedAgentEvents(batch agents.EventBatch) {
	v := &a.agentsView
	for _, events := range [][]agents.SessionEvent{batch.Events, batch.Recoveries} {
		for _, event := range events {
			if event.Undecoded == nil || v.undecoded[event.Event.Kind] {
				continue
			}
			if v.undecoded == nil {
				v.undecoded = map[string]bool{}
			}
			v.undecoded[event.Event.Kind] = true
			a.backgroundFailed("agents_event_decode", fmt.Errorf("event kind %q: %w", event.Event.Kind, event.Undecoded))
			if v.conversation(event.Session) != nil {
				a.notifyError(i18n.SharedFormat(a.language(), "desktop.agents.eventSkipped", map[string]string{"kind": event.Event.Kind}))
			}
		}
	}
}

// applyAgentBatch folds batch into the conversations of v and moves the cursor past it.
func applyAgentBatch(v *agentsState, batch agents.EventBatch, now time.Time) {
	if batch.Missed {
		for _, conversation := range v.conversations {
			if conversation.transcript.Live() {
				conversation.transcript.Missed = true
			}
		}
	}
	for session, update := range batch.Projections {
		c := v.conversation(session)
		if c == nil {
			continue
		}
		t := c.transcript
		working, known := t.ActiveTurn != 0, t.AgentSessionID != ""
		if t.Install(update) {
			c.keepRestedHeader()
			c.usedAt = now
			if (working && t.ActiveTurn == 0) || (!known && t.AgentSessionID != "" && c.resumed) {
				c.titleWanted = true
			}
			if !t.Live() {
				c.questionDrafts = nil
				c.alertedRequests = nil
			}
		} else if c.history != nil || t.Revision > 0 {
			t.More = true
		}
	}
	for _, event := range batch.Events {
		conversation := v.conversation(event.Session)
		if conversation == nil || event.Sequence <= conversation.seen {
			continue
		}
		conversation.seen = event.Sequence
		if event.Undecoded != nil {
			// Nothing of the event is known but its kind (reportUndecodedAgentEvents).
			continue
		}
		t := conversation.transcript

		if event.Event.Kind == "interactionState" {
			for request := range conversation.questionDrafts {
				if t.Interaction == nil || !slices.ContainsFunc(t.Interaction.Questions, func(q agents.QuestionRequest) bool { return q.Request == request }) {
					delete(conversation.questionDrafts, request)
				}
			}
		}
		switch event.Event.Kind {
		case "turnStarted":
			conversation.timeTurn(event.Event.Turn, now)
		case "turnEnded":
			if conversation.timed == event.Event.Turn {
				conversation.timeTurn(0, now)
			}
			conversation.titleWanted = true
		}
		if event.Event.Kind == "configOptions" {
			// The backend reports what is in force after it applied or refused a pick.
			conversation.picks = nil
			if conversation.rest != nil {
				conversation.rest.reported = true
			}
		}
	}
	for session := range batch.Projections {
		if c := v.conversation(session); c != nil {
			c.timeTurns(now)
		}
	}
	// Merge normal replay and the durable recovery side channel in sequence
	// order. Recovery delivery is idempotent even after the replay cursor moved.
	recoveries := slices.Clone(batch.Recoveries)
	for _, event := range batch.Events {
		if event.Event.Kind == "inputResolved" && !event.Event.Accepted && event.Event.Content != nil {
			recoveries = append(recoveries, event)
		}
	}
	slices.SortFunc(recoveries, func(a, b agents.SessionEvent) int { return cmp.Compare(a.Sequence, b.Sequence) })
	for _, event := range recoveries {
		conversation := v.conversation(event.Session)
		if conversation == nil || event.Event.Content == nil || event.Event.Kind != "inputResolved" || event.Event.Accepted {
			continue
		}
		if event.Sequence > conversation.recovered {
			conversation.restoreInput(event.Event.Content.Text, event.Event.Content.Attachments, event.Event.Content.References...)
			conversation.recovered = event.Sequence
		}
	}
	for _, event := range batch.Recoveries {
		if v.conversation(event.Session) != nil && !slices.Contains(v.recoveryAcks, event.Sequence) {
			v.recoveryAcks = append(v.recoveryAcks, event.Sequence)
		}
	}
	if batch.Next > v.cursor || len(batch.Events) > 0 {
		v.cursor = batch.Next
	}
	if v.rewinding {
		v.cursor = min(v.cursor, v.rewind)
		v.rewinding = false
	}
}

// conversation is the conversation of a Core session, nil when the window did not start it.
func (v *agentsState) conversation(session string) *agentConversation {
	for _, conversation := range v.conversations {
		if conversation.transcript.Session == session {
			return conversation
		}
	}
	return nil
}

// canSendPrompt reports whether the conversation takes a prompt now: it runs, no turn is in
// progress, no request is on its way, no pasted picture is still being saved, and the prompt has
// words or attachments. One that rests takes it too, and sends it once its CLI is back.
func (conversation *agentConversation) canSendPrompt() bool {
	t := conversation.transcript
	ready := t.CanPrompt
	if conversation.rest != nil {
		ready = !conversation.continuing
	}
	return ready && t.ReadyForPrompt() && !conversation.busy && conversation.pasting == 0 && len(conversation.composer.pendingFiles) == 0 &&
		(strings.TrimSpace(conversation.prompt) != "" || len(conversation.attachments) > 0)
}

// canInput adds only the view's draft and in-flight conditions to Core's availability.
func (conversation *agentConversation) canInput(mode string) bool {
	if mode == "send" {
		return conversation.canSendPrompt()
	}
	t := conversation.transcript
	if !t.Live() || conversation.rest != nil || t.Interaction == nil || conversation.busy || conversation.pasting != 0 || len(conversation.composer.pendingFiles) != 0 ||
		(strings.TrimSpace(conversation.prompt) == "" && len(conversation.attachments) == 0) {
		return false
	}
	if mode == "steer" {
		return t.Interaction.CanSteer
	}
	return mode == "queue" && t.Interaction.CanQueue
}

func (conversation *agentConversation) restoreInput(text string, attachments []agents.InputAttachment, references ...agents.ComposerReference) {
	conversation.references = append(references, conversation.references...)
	if conversation.prompt == "" {
		conversation.prompt = text
	} else if text != "" {
		conversation.prompt = text + "\n\n" + conversation.prompt
	}
	paths := make([]string, 0, len(attachments)+len(conversation.attachments))
	for _, attachment := range attachments {
		paths = append(paths, attachment.Path)
	}
	paths = append(paths, conversation.attachments...)
	conversation.attachments = nil
	conversation.attach(paths...)
}

func (a *App) sendAgentInput(p *project, conversation *agentConversation, mode string, surface actionSurface) {
	if conversation == nil || !conversation.canInput(mode) {
		return
	}
	a.submitInput(p, conversation, "agents.prompt", surface, strings.TrimSpace(conversation.prompt), slices.Clone(conversation.attachments), true, mode)
}

// sendPrompt sends the prompt field and its attachments as the conversation's next turn.
func (a *App) sendPrompt(p *project, conversation *agentConversation, surface actionSurface) {
	if conversation == nil || !conversation.canSendPrompt() {
		return
	}
	if conversation.rest != nil {
		a.sendAfterRest(p, conversation, surface)
		return
	}
	a.submitPrompt(p, conversation, "agents.prompt", surface, strings.TrimSpace(conversation.prompt), conversation.attachments, true)
}

// lastPrompt is the index of the last prompt the user sent in the conversation's transcript, -1
// when it has none.
func (conversation *agentConversation) lastPrompt() int {
	entries := conversation.transcript.Entries
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].Serial == conversation.transcript.Opening && conversation.transcript.Opening != 0 {
			return i
		}
	}
	return -1
}

// canRegenerate reports whether the prompt at index prompt can be sent again: the session runs,
// no turn is in progress, no request is on its way, Core gave the prompt its turn, and the
// transcript keeps the whole prompt, so the agent gets what the user sent. One that rests sends it
// once its CLI is back.
func (conversation *agentConversation) canRegenerate(prompt int) bool {
	t := conversation.transcript
	if prompt < 0 || prompt >= len(t.Entries) {
		return false
	}
	ready := t.CanPrompt
	if conversation.rest != nil {
		ready = !conversation.continuing
	}
	return ready && t.ReadyForPrompt() && !conversation.busy && t.Entries[prompt].Retryable && t.Entries[prompt].Serial == t.Opening
}

// regenerate sends the last prompt again, with its attachments, for a new reply after the turn's.
// It does nothing unless that prompt opened turn and can be sent again; the prompt field is left
// as it is.
func (a *App) regenerate(p *project, conversation *agentConversation, serial uint64) {
	if conversation == nil {
		return
	}
	prompt := conversation.lastPrompt()
	if !conversation.canRegenerate(prompt) || conversation.transcript.Entries[prompt].Serial != serial {
		return
	}
	if conversation.rest != nil {
		a.regenerateAfterRest(p, conversation, serial)
		return
	}
	entry := conversation.transcript.Entries[prompt]
	a.submitPrompt(p, conversation, "agents.regenerate", surfaceButton, entry.Text, slices.Clone(entry.Attachments), false)
}

// submitPrompt sends text and attachments as the conversation's next turn under action, the
// prompt field's when fromField is set: the field empties at once, and a refused prompt goes back
// into it. The prompt shows in the transcript at once.
func (a *App) submitPrompt(p *project, conversation *agentConversation, action string, surface actionSurface, text string, attachments []string, fromField bool) {
	a.submitInput(p, conversation, action, surface, text, slices.Clone(attachments), fromField, "send")
}

func (a *App) submitInput(p *project, conversation *agentConversation, action string, surface actionSurface, text string, attachments []string, fromField bool, mode string) {
	if a.refuseAgent(p, "agents_prompt", nil) {
		return
	}
	a.keepWarmup(conversation)
	a.performed(action, surface)
	if len(text) > agentPromptLimit {
		a.operationRejected("agents_prompt", "prompt_too_long")
		a.notify(i18n.Shared(a.language(), "desktop.agents.promptTooLong"))
		return
	}
	references := slices.Clone(conversation.references)
	mentions := slices.Clone(conversation.composer.mentions)
	if !fromField && conversation.lastPrompt() >= 0 {
		references = slices.Clone(conversation.transcript.Entries[conversation.lastPrompt()].References)
		mentions = nil
	}
	restoreText, restoreAttachments, restoreReferences := text, slices.Clone(attachments), slices.Clone(references)
	if fromField {
		conversation.prompt, conversation.attachments = "", nil
		conversation.references, conversation.composer.mentions = nil, nil
		a.dismissAgentComposer(conversation)
	}
	conversation.busy, conversation.sentAt = true, a.now()
	conversation.usedAt = conversation.sentAt
	if conversation.firstLine == "" {
		conversation.firstLine = agentFirstLine(text)
		if conversation.firstLine == "" && len(attachments) > 0 {
			conversation.firstLine = clipRunes(filepath.Base(attachments[0]), agentTitleLength)
		}
	}
	retrySerial := uint64(0)
	if action == "agents.regenerate" {
		retrySerial = conversation.transcript.Entries[conversation.lastPrompt()].Serial
	}
	if mode == "send" {
		conversation.transcript.ShowPending(text, attachments, references...)
	}
	conversation.list.ScrollToEnd()
	kernel, session := a.agentKernel, conversation.transcript.Session
	expected := conversation.transcript.ActiveTurn
	a.background(p, agentCallTimeout, func(ctx context.Context) func(*App) {
		var turn uint64
		var err error
		if len(mentions) > 0 {
			_, attachments, text, err = reconcileAgentFileMentions(ctx, kernel, text, attachments, mentions)
		}
		if err == nil && len(references) > 0 {
			references, err = kernel.ComposerReconcile(ctx, text, references)
		}
		if err == nil {
			if retrySerial != 0 {
				turn, err = kernel.Retry(ctx, session, text, attachments, retrySerial, references...)
			} else {
				turn, err = kernel.Input(ctx, session, text, attachments, mode, expected, references...)
			}
		}
		return func(a *App) {
			conversation.busy = false
			if err != nil {
				if mode == "send" {
					conversation.transcript.FinishPending(0)
				}
				conversation.sentAt = time.Time{}
				if fromField {
					attached := make([]agents.InputAttachment, len(restoreAttachments))
					for i, path := range restoreAttachments {
						attached[i].Path = path
					}
					conversation.restoreInput(restoreText, attached, restoreReferences...)
					conversation.composer.mentions = append(mentions, conversation.composer.mentions...)
				}
				a.operationFailed("agents_prompt", err)
				reason := a.agentFailure(err)
				if retrySerial == 0 {
					reason = i18n.SharedFormat(a.language(), "desktop.agents.promptFailed", map[string]string{"reason": reason})
				}
				a.notifyError(reason)
				return
			}
			if mode == "send" {
				conversation.transcript.FinishPending(turn)
			}
			conversation.timeTurns(a.now())
		}
	})
}

// agentPromptLimit is the longest prompt Core takes.
const agentPromptLimit = 1 << 20

// cancelTurn asks the agent to stop the turn in progress.
func (a *App) cancelTurn(p *project, conversation *agentConversation) {
	if conversation == nil || conversation.stopping || conversation.transcript.ActiveTurn == 0 || !conversation.transcript.Live() {
		return
	}
	if state := conversation.transcript.Interaction; state != nil && !state.CanStop {
		return
	}
	if a.refuseAgent(p, "agents_cancel", nil) {
		return
	}
	a.performed("agents.cancel", surfaceButton)
	conversation.stopping = true
	kernel, session := a.agentKernel, conversation.transcript.Session
	a.background(p, agentCallTimeout, func(ctx context.Context) func(*App) {
		_, err := kernel.Cancel(ctx, session)
		return func(a *App) {
			conversation.stopping = false
			if err != nil {
				a.operationFailed("agents_cancel", err)
				a.notifyError(i18n.SharedFormat(a.language(), "desktop.agents.requestFailed", map[string]string{"reason": a.agentFailure(err)}))
			}
		}
	})
}

// answerPermission answers a permission request with one of its options.
func (a *App) answerPermission(p *project, conversation *agentConversation, permission, option string) {
	if conversation == nil || conversation.answering != "" || !conversation.transcript.Live() {
		return
	}
	if a.refuseAgent(p, "agents_permission", nil) {
		return
	}
	a.performed("agents.respondPermission", surfaceButton)
	conversation.answering = permission
	kernel, session := a.agentKernel, conversation.transcript.Session
	a.background(p, agentCallTimeout, func(ctx context.Context) func(*App) {
		_, err := kernel.RespondPermission(ctx, session, permission, option)
		return func(a *App) {
			conversation.answering = ""
			if err != nil {
				a.operationFailed("agents_permission", err)
				a.notifyError(i18n.SharedFormat(a.language(), "desktop.agents.permissionFailed", map[string]string{"reason": a.agentFailure(err)}))
			}
		}
	})
}

// setAgentOption picks value for setting of the conversation: the model, the reasoning
// effort, the mode or another setting its backend reports. The pick shows at once; the backend
// applies it and reports its settings again, and a pick Core or the backend refuses goes back to
// the value in force.
func (a *App) setAgentOption(p *project, conversation *agentConversation, setting, value string) {
	t := conversation.transcript
	if !t.Live() && conversation.rest == nil {
		return
	}
	at := slices.IndexFunc(t.ConfigOptions, func(option agents.ConfigOption) bool { return option.ID == setting })
	if at < 0 || conversation.shownValue(&t.ConfigOptions[at]) == value {
		return
	}
	if a.refuseAgent(p, "agents_setting", nil) {
		return
	}
	a.performed("agents.setConfigOption", surfaceButton)
	if rest := conversation.rest; rest != nil {
		// The pick replaces the value the rest puts back.
		rest.restore.Want(setting, t.ConfigOptions[at].Name, value)
		rest.op = a.op
		a.wakeForInput(p, conversation)
		return
	}
	if conversation.picks == nil {
		conversation.picks = map[string]string{}
	}
	conversation.picks[setting] = value
	kernel, session := a.agentKernel, t.Session
	a.background(p, agentCallTimeout, func(ctx context.Context) func(*App) {
		err := kernel.SetConfigOption(ctx, session, setting, value)
		return func(a *App) {
			if err == nil {
				return
			}
			if conversation.picks[setting] == value {
				delete(conversation.picks, setting)
			}
			if errors.Is(err, context.Canceled) {
				return
			}
			a.operationFailed("agents_setting", err)
			a.notifyError(i18n.SharedFormat(a.language(), "desktop.agents.settingFailed", map[string]string{"reason": a.agentFailure(err)}))
		}
	})
}

func (a *App) releaseConversationView(conversation *agentConversation) {
	conversation.historyPanel = nil
	a.dismissAgentComposer(conversation)
	for _, md := range conversation.markdown {
		md.cancelUserLinks()
	}
	if conversation.models.cancel != nil {
		conversation.models.cancel()
		conversation.models.cancel = nil
	}
	a.releaseRecordView(conversation.history)
	a.releaseAgentView(conversation.transcript.Session)
}

func (a *App) releaseAgentView(session string) {
	kernel := a.agentKernel
	if session != "" && kernel != nil {
		a.background(nil, agentCallTimeout, func(ctx context.Context) func(*App) {
			if err := kernel.ReleaseView(ctx, session); err != nil {
				a.backgroundFailedIn(ctx, "agents_close", err)
			}
			return nil
		})
	}
}

// closeConversation ends the conversation's session and takes it out of the window.
func (a *App) closeConversation(p *project, conversation *agentConversation) {
	if conversation == nil {
		return
	}
	a.forgetConversation(p, conversation)
	a.performed("agents.close", surfaceButton)
	resting := conversation.rest != nil && conversation.rest.phase < agentResting
	if !conversation.transcript.Live() || (resting && conversation.rest.phase == agentRestLeaving) {
		return
	}
	a.agentCall(p, "agents_close", func(ctx context.Context, kernel *agents.Client, session string) error {
		err := kernel.Close(ctx, session)
		if resting && err != nil && agentSessionGone(err) {
			// Core ended the idle session before this request reached it.
			return nil
		}
		return err
	}, conversation)
}

// agentCall sends one request about the conversation's session and reports a failure.
func (a *App) agentCall(p *project, operation string, call func(context.Context, *agents.Client, string) error, conversation *agentConversation) {
	conversation.busy = true
	kernel, session := a.agentKernel, conversation.transcript.Session
	a.background(p, agentCallTimeout, func(ctx context.Context) func(*App) {
		err := call(ctx, kernel, session)
		return func(a *App) {
			conversation.busy = false
			if err != nil && !errors.Is(err, context.Canceled) {
				a.operationFailed(operation, err)
				a.notifyError(i18n.SharedFormat(a.language(), "desktop.agents.requestFailed", map[string]string{"reason": a.agentFailure(err)}))
			}
		}
	})
}

// closeAgentSessions ends the sessions of the project's conversations when the project closes.
// The requests do not wait for the project, whose context ends with it.
func (a *App) closeAgentSessions(p *project) {
	v := &a.agentsView
	a.closeRecord()
	conversations := v.conversations
	for _, c := range conversations {
		a.releaseConversationView(c)
	}
	*v = agentsState{catalog: v.catalog, rejected: v.rejected, plugins: v.plugins, configured: v.configured}
	kernel := a.agentKernel
	if kernel == nil {
		return
	}
	var sessions []string
	for _, conversation := range conversations {
		a.dismissAgentComposer(conversation)
		if conversation.transcript.Live() && (conversation.rest == nil || conversation.rest.phase != agentRestLeaving) {
			sessions = append(sessions, conversation.transcript.Session)
		}
	}
	if len(sessions) == 0 {
		return
	}
	a.within(operation{}, func(a *App) {
		a.background(nil, agentCallTimeout, func(ctx context.Context) func(*App) {
			var failures []error
			for _, session := range sessions {
				failures = append(failures, kernel.Close(ctx, session))
			}
			if err := errors.Join(failures...); err != nil {
				a.backgroundFailedIn(ctx, "agents_close", err)
			}
			return nil
		})
	})
}

// openAgentTerminal runs agent's CLI in a terminal of the project, with the arguments its
// plugin declares for that form.
func (a *App) openAgentTerminal(p *project, agent agents.CatalogAgent) {
	a.runAgentTool(p, agent, "agents.terminal", "agents_terminal", agent.TerminalArguments)
}

// updateAgent asks the user to confirm, then runs agent's update command in a terminal.
func (a *App) updateAgent(p *project, agent agents.CatalogAgent) {
	if agent.Update == nil {
		return
	}
	lang := a.language()
	a.performed("agents.update", surfaceButton)
	a.notifyActions(
		i18n.SharedFormat(lang, "desktop.agents.updateTitle", map[string]string{"agent": agent.DisplayName}),
		i18n.Shared(lang, "desktop.agents.updateDetail"), ui.ToastInfo,
		i18n.Shared(lang, "desktop.agents.updateConfirm"), func(a *App) {
			a.runAgentTool(p, agent, "agents.update.confirm", "agents_update", agent.Update.Arguments)
		},
		i18n.Shared(lang, "desktop.agents.updateCancel"), func(*App) {},
	)
}

// runAgentTool resolves agent's tool and runs it with args in a new terminal of the project.
func (a *App) runAgentTool(p *project, agent agents.CatalogAgent, action, operation string, args []string) {
	if a.refuseAgent(p, operation, func() { a.runAgentTool(p, agent, action, operation, args) }) {
		return
	}
	if !agent.MayRun || (!agent.HasForm("terminal") && agent.Update == nil) {
		a.operationRejected(operation, "agent_unavailable")
		return
	}
	a.performed(action, surfaceButton)
	root := p.root
	args = append([]string{}, args...)
	a.background(p, agentCallTimeout, func(ctx context.Context) func(*App) {
		tool, err := a.resolveAgentTool(ctx, root, agent.PluginID, agent.Tool)
		return func(a *App) {
			if err != nil {
				a.operationFailed(operation, err)
				if agentToolMissing(err) {
					a.notifyAgentToolMissing(agent)
					return
				}
				a.notifyError(i18n.SharedFormat(a.language(), "desktop.agents.toolFailed", map[string]string{"agent": agent.DisplayName, "reason": err.Error()}))
				return
			}
			t := a.newTerminalWith(p, terminalOptions{
				shell: tool.Path, args: args, env: environmentList(tool.Environment),
				dir: root, title: agent.DisplayName, activate: true,
			})
			if t == nil {
				return
			}
			a.openToolWindow(itemTerminal)
			a.focusTerminal(t.id)
		}
	})
}

// environmentList is environment as KEY=value entries, sorted by key.
func environmentList(environment map[string]string) []string {
	list := make([]string, 0, len(environment))
	for key, value := range environment {
		list = append(list, key+"="+value)
	}
	slices.Sort(list)
	return list
}

// agentFailure is the reason a notification gives for a failed agents request: what Core's
// refusal means, or Core's message.
func (a *App) agentFailure(err error) string {
	lang := a.language()
	var coreErr *core.Error
	if !errors.As(err, &coreErr) {
		if errors.Is(err, pluginservice.ErrAgentNotActivating) {
			return i18n.Shared(lang, "desktop.agents.reason.backendStopped")
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return i18n.Shared(lang, "desktop.agents.reason.timedOut")
		}
		return err.Error()
	}
	switch coreErr.Details {
	case "agents.remoteWorkspace":
		return i18n.Shared(lang, "desktop.agents.reason.remoteWorkspace")
	case "agents.untrustedWorkspace":
		return i18n.Shared(lang, "desktop.agents.reason.untrustedWorkspace")
	case "agents.runNotGranted":
		return i18n.Shared(lang, "desktop.agents.reason.runNotGranted")
	case "agents.tooManySessions":
		return i18n.Shared(lang, "desktop.agents.reason.tooManySessions")
	case "agents.toolNotFound":
		return i18n.Shared(lang, "desktop.agents.reason.toolNotFound")
	case "agents.backendUnavailable", "agents.launchFailed", "agents.launchTimeout":
		return i18n.Shared(lang, "desktop.agents.reason.backendUnavailable")
	case "agents.retryUnavailable":
		return i18n.Shared(lang, "desktop.agents.reason.retryUnavailable")
	case "agents.turnInProgress":
		return i18n.Shared(lang, "desktop.agents.reason.turnInProgress")
	case "agents.steeringUnavailable":
		return i18n.Shared(lang, "desktop.agents.reason.steeringUnavailable")
	case "agents.turnChanged":
		return i18n.Shared(lang, "desktop.agents.reason.turnChanged")
	case "agents.queueFull":
		return i18n.Shared(lang, "desktop.agents.reason.queueFull")
	case "agents.turnStopping":
		return i18n.Shared(lang, "desktop.agents.reason.turnStopping")
	case "agents.questionNotPending":
		return i18n.Shared(lang, "desktop.agents.reason.questionNotPending")
	case "agents.invalidQuestionAnswer":
		return i18n.Shared(lang, "desktop.agents.reason.invalidQuestionAnswer")
	case "agents.inputNotQueued":
		return i18n.Shared(lang, "desktop.agents.reason.inputNotQueued")
	case "agents.interactionBusy":
		return i18n.Shared(lang, "desktop.agents.reason.interactionBusy")
	case "agents.unknownSession":
		return i18n.Shared(lang, "desktop.agents.reason.sessionEnded")
	case "agents.invalidResume":
		return i18n.Shared(lang, "desktop.agents.reason.invalidResume")
	case "agents.unknownConfigOption":
		return i18n.Shared(lang, "desktop.agents.reason.unknownSetting")
	case "agents.unknownConfigValue":
		return i18n.Shared(lang, "desktop.agents.reason.unknownSettingValue")
	}
	return coreErr.Message
}

// readableAgents are the keys of the configured agents whose sessions the user lets Lithe read.
func (v *agentsState) readableAgents() []string {
	var keys []string
	for _, agent := range v.catalog {
		if agent.ReadsSessions && agent.MayReadSessions {
			keys = append(keys, agent.Key())
		}
	}
	return keys
}

// sessionReadingOffered reports whether any configured agent can read its sessions, with or
// without the user's consent.
func (v *agentsState) sessionReadingOffered() bool {
	return slices.ContainsFunc(v.catalog, func(agent agents.CatalogAgent) bool { return agent.ReadsSessions })
}

// resumedConversation is the running or resting conversation that resumed the recorded session,
// nil when none does.
func (a *App) resumedConversation(pluginID, agentID, sessionID string) *agentConversation {
	for _, conversation := range a.agentsView.conversations {
		if conversation.agent.PluginID == pluginID && conversation.agent.AgentID == agentID &&
			(conversation.transcript.Live() || conversation.rest != nil) && (conversation.resumeID == sessionID || conversation.transcript.AgentSessionID == sessionID) {
			return conversation
		}
	}
	return nil
}

// resumeRecorded starts a conversation that resumes a recorded session of one of the agents, in
// an editor tab when inEditor is set and in the Agent tool window otherwise. A conversation that
// already goes on with the session is shown instead, in its editor tab when it has one or
// inEditor asks for one.
func (a *App) resumeRecorded(p *project, pluginID, agentID, sessionID string, inEditor bool) {
	if conversation := a.resumedConversation(pluginID, agentID, sessionID); conversation != nil {
		// A session a viewer warmed is the user's once it is asked for: it stays when the
		// viewer closes.
		a.keepWarmup(conversation)
		a.takeResumePrompt(p, conversation, sessionID)
		if inEditor && conversation.tab == 0 {
			a.openAgentTab(p, conversation)
		} else {
			a.focusAgentConversation(p, conversation)
		}
		return
	}
	for _, agent := range a.agentsView.catalog {
		if agent.PluginID == pluginID && agent.AgentID == agentID {
			if inEditor {
				a.startConversationIn(p, agent, sessionID, true)
				return
			}
			// A resume from History or the AI window, maybe of another project's tab, shows the
			// Agent tool window the conversation starts in.
			a.agentsView.tab = agentsTabChat
			a.openToolWindow(itemAgents)
			a.startConversation(p, agent, sessionID)
			return
		}
	}
	a.operationRejected("agents_start", "agent_unavailable")
}
