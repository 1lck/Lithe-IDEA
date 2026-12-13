package workbench

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/gfx"
)

// workedTurn is a conversation whose first turn read a file, ran two commands, changed a file
// and replied, timed from start to end.
func workedTurn(ended bool) *agentConversation {
	conversation := liveConversation("agent-1")
	t := conversation.transcript
	start := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	conversation.sentAt = start
	fixturePrompt(t, "Fix the cart total")
	fixtureAccepted(t, 1)
	conversation.timeTurns(start)
	for _, event := range []agents.Event{
		{Kind: "message", Turn: 1, Role: "thought", MessageID: "think", Text: "Look at the sum"},
		{Kind: "toolCall", Turn: 1, ToolCallID: "t1", ToolKind: "read", Status: "completed", Title: "Read cart.go"},
		{Kind: "toolCall", Turn: 1, ToolCallID: "t2", ToolKind: "execute", Status: "completed", Title: "go test"},
		{Kind: "toolCall", Turn: 1, ToolCallID: "t3", ToolKind: "execute", Status: "completed", Title: "go vet"},
		{Kind: "toolCall", Turn: 1, ToolCallID: "t4", ToolKind: "edit", Status: "completed", Title: "Edit cart.go",
			Locations: []agents.ToolLocation{{Path: "/work/cart.go"}}},
		{Kind: "message", Turn: 1, Role: "assistant", MessageID: "reply", Text: "Fixed."},
	} {
		fixtureEvent(t, event)
	}
	if ended {
		fixtureEvent(t, agents.Event{Kind: "turnEnded", Turn: 1, Reason: "completed"})
		conversation.timeTurns(start.Add(17*time.Minute + 7*time.Second))
	}
	return conversation
}

func rowKinds(conversation *agentConversation) []agentRowKind {
	conversation.layRows()
	kinds := make([]agentRowKind, len(conversation.rows))
	for i, row := range conversation.rows {
		kinds[i] = row.kind
	}
	return kinds
}

// A completed turn shows each of its steps as a row of its own under the line saying how long it
// worked, its reply and the files it changed after them; the user can fold the steps under that
// line.
func TestAgentChatRowsShowACompletedTurnsStepsUntilFolded(t *testing.T) {
	conversation := workedTurn(true)
	want := []agentRowKind{agentRowUser, agentRowWorked, agentRowThought,
		agentRowTool, agentRowTool, agentRowTool, agentRowTool, agentRowReply, agentRowActions}
	if got := rowKinds(conversation); !slices.Equal(got, want) {
		t.Fatalf("rows = %v, want %v", got, want)
	}
	if !slices.Equal(conversation.prompts, []int{0}) {
		t.Fatalf("prompt rows = %v, want [0]", conversation.prompts)
	}
	if took, ok := conversation.worked(1); !ok || took != 17*time.Minute+7*time.Second {
		t.Fatalf("worked = %v %v, want 17m7s", took, ok)
	}

	worked := conversation.rows[1]
	if got := agentStepCount(conversation.transcript.Entries[worked.from:worked.entry]); got != 5 {
		t.Fatalf("the turn took %d steps, want the thought and four tool calls", got)
	}

	files := conversation.transcript.Files.Session
	if !slices.Equal(files, []string{"/work/cart.go"}) {
		t.Fatalf("changed files = %v, want the edited file only", files)
	}

	conversation.toggleFolded(1)
	want = []agentRowKind{agentRowUser, agentRowWorked, agentRowReply, agentRowActions}
	if got := rowKinds(conversation); !slices.Equal(got, want) {
		t.Fatalf("folded rows = %v, want %v", got, want)
	}
	conversation.toggleFolded(1)
	if got := len(rowKinds(conversation)); got != 9 {
		t.Fatalf("shown again, the turn has %d rows, want 9", got)
	}
}

// While its turn runs, its worked line says it works and its steps show as they come; before the
// turn has any, a line at the end says it works.
func TestAgentChatRowsShowARunningTurnsSteps(t *testing.T) {
	conversation := workedTurn(false)
	want := []agentRowKind{agentRowUser, agentRowWorked, agentRowThought,
		agentRowTool, agentRowTool, agentRowTool, agentRowTool, agentRowReply}
	if got := rowKinds(conversation); !slices.Equal(got, want) {
		t.Fatalf("rows = %v, want %v", got, want)
	}
	if conversation.rows[1].entry >= 0 {
		t.Fatal("the worked line of the turn in progress has no last reply")
	}

	waiting := liveConversation("agent-1")
	fixturePrompt(waiting.transcript, "Fix the cart total")
	fixtureAccepted(waiting.transcript, 1)
	if got, want := rowKinds(waiting), []agentRowKind{agentRowUser, agentRowWorking}; !slices.Equal(got, want) {
		t.Fatalf("rows before any step = %v, want %v", got, want)
	}
}

// A row keeps its key while rows are added around it, and no two rows share one.
func TestAgentRowKeysStayWithTheirEntries(t *testing.T) {
	conversation := workedTurn(false)
	conversation.layRows()
	isReply := func(row agentRow) bool { return row.kind == agentRowReply }
	reply := conversation.rowKey(slices.IndexFunc(conversation.rows, isReply))
	fixtureEvent(conversation.transcript, agents.Event{Kind: "turnEnded", Turn: 1, Reason: "completed"})
	conversation.toggleFolded(1)
	conversation.layRows()
	if got := conversation.rowKey(slices.IndexFunc(conversation.rows, isReply)); got != reply {
		t.Fatalf("the reply's key moved from %d to %d", reply, got)
	}
	seen := map[int]bool{}
	for i := range conversation.rows {
		key := conversation.rowKey(i)
		if seen[key] {
			t.Fatalf("row %d repeats key %d", i, key)
		}
		seen[key] = true
	}
}

// Each step on the rail says what it did in the words of its kind; a call with no title is named
// a tool call.
func TestAgentStepVerbsAndTitles(t *testing.T) {
	for _, tc := range []struct {
		kind, en, zh string
	}{
		{"read", "Analyzed", "已分析"},
		{"edit", "Edited", "已修改"},
		{"execute", "Ran", "已运行"},
		{"search", "Searched", "已搜索"},
		{"other", "", ""},
	} {
		if got := agentStepVerb(i18n.English, tc.kind); got != tc.en {
			t.Errorf("%s verb = %q, want %q", tc.kind, got, tc.en)
		}
		if got := agentStepVerb(i18n.Chinese, tc.kind); got != tc.zh {
			t.Errorf("%s verb in Chinese = %q, want %q", tc.kind, got, tc.zh)
		}
	}
	if got := agentToolTitle(i18n.English, agents.Entry{ToolKind: "other"}); got != "Tool call" {
		t.Errorf("untitled call = %q, want Tool call", got)
	}
	if got := agentToolTitle(i18n.English, agents.Entry{Title: "go test"}); got != "go test" {
		t.Errorf("titled call = %q, want its title", got)
	}
}

func TestAgentDurationAndUsageWindowNames(t *testing.T) {
	for took, want := range map[time.Duration]string{
		42 * time.Second:                           "42s",
		17*time.Minute + 7*time.Second:             "17m 7s",
		time.Hour + 5*time.Minute + 59*time.Second: "1h 5m",
	} {
		if got := agentDuration(i18n.English, took); got != want {
			t.Errorf("duration %v = %q, want %q", took, got, want)
		}
	}
	for _, tc := range []struct {
		window agents.RateWindow
		want   string
	}{
		{agents.RateWindow{ID: "primary", WindowMinutes: 300}, "5h"},
		{agents.RateWindow{ID: "secondary", WindowMinutes: 7 * 24 * 60}, "Weekly"},
		{agents.RateWindow{ID: "days", WindowMinutes: 2 * 24 * 60}, "2d"},
		{agents.RateWindow{ID: "burst", Label: "Burst", WindowMinutes: 45}, "Burst"},
		{agents.RateWindow{ID: "other"}, "other"},
	} {
		if got := agentRateLabel(i18n.English, tc.window); got != tc.want {
			t.Errorf("window %+v = %q, want %q", tc.window, got, tc.want)
		}
	}
	now := time.Date(2026, 11, 28, 9, 0, 0, 0, time.Local)
	if got := agentResetTime(now, now.Add(3*time.Hour)); got != "12:00" {
		t.Errorf("a reset today = %q, want the time of day", got)
	}
	if got := agentResetTime(now, now.Add(48*time.Hour)); got != "11-30 09:00" {
		t.Errorf("a later reset = %q, want the date and time", got)
	}
}

// sessionSettings are a backend's model and reasoning effort settings.
func sessionSettings(model, effort string) []agents.ConfigOption {
	return []agents.ConfigOption{
		{ID: "model", Name: "Model", Category: "model", CurrentValue: model, Options: []agents.ConfigValue{
			{Value: "model-a", Name: "Model A"}, {Value: "model-b", Name: "Model B"},
		}},
		{ID: "effort", Name: "Effort", Category: "thoughtLevel", CurrentValue: effort, Options: []agents.ConfigValue{
			{Value: "low", Name: "Low"}, {Value: "medium", Name: "Medium"}, {Value: "high", Name: "High"},
		}},
	}
}

// A picked model shows at once and goes to the backend; the settings the backend reports next
// replace the pick.
func TestAgentSettingPickShowsUntilTheBackendReports(t *testing.T) {
	conversation := sampleAgentConversation()
	fixtureEvent(conversation.transcript, agents.Event{Kind: "configOptions", ConfigOptions: sessionSettings("model-a", "medium")})
	h, kernel := showAgentConversationWith(t, conversation)
	if got := agentSettingsLabel(conversation); got != "Model A · Medium" {
		t.Fatalf("chip = %q, want the model and effort in force", got)
	}

	h.app.setAgentOption(h.app.project, conversation, "model", "model-b")
	if got := agentSettingsLabel(conversation); got != "Model B · Medium" {
		t.Fatalf("chip after the pick = %q, want the picked model at once", got)
	}
	h.settleUntil("the setting sent", func() bool { return kernel.count("agents.setConfigOption") == 1 })

	v := &h.app.agentsView
	fixtureBatch(v, agents.EventBatch{Next: 2, Events: []agents.SessionEvent{{Sequence: 1, Session: "agent-1",
		Event: agents.Event{Kind: "configOptions", ConfigOptions: sessionSettings("model-a", "medium")}}}}, time.Time{})
	if conversation.picks != nil {
		t.Fatalf("picks = %v, want them dropped once the backend reported its settings", conversation.picks)
	}
	if got := agentSettingsLabel(conversation); got != "Model A · Medium" {
		t.Fatalf("chip = %q, want what the backend reports in force", got)
	}
}

// Letting go of the effort slider picks the value under its thumb.
func TestAgentEffortSliderPicksTheValueLetGoOf(t *testing.T) {
	conversation := sampleAgentConversation()
	fixtureEvent(conversation.transcript, agents.Event{Kind: "configOptions", ConfigOptions: sessionSettings("model-a", "medium")})
	h, kernel := showAgentConversationWith(t, conversation)
	h.clickNamed("Model A · Medium")
	h.settle()
	_, sliderShown := h.findPageHit("Reasoning effort")
	if !conversation.settingsOpen || !sliderShown {
		t.Fatal("clicking the settings chip did not show the effort slider")
	}
	if conversation.effort.Value != 1 {
		t.Fatalf("slider at %v, want the value in force, 1", conversation.effort.Value)
	}

	slider := h.pageHit("Reasoning effort").Bounds
	h.drag(center(slider), gfx.Point{X: slider.X + slider.Width - 1, Y: center(slider).Y})
	h.settleUntil("the effort sent", func() bool { return kernel.count("agents.setConfigOption") == 1 })
	if got := conversation.picks["effort"]; got != "high" {
		t.Fatalf("picked effort = %q, want high, the nearest value", got)
	}
	if conversation.effort.Value != 2 {
		t.Fatalf("slider at %v, want it put on the picked value", conversation.effort.Value)
	}
}

// The usage card lists the context the session uses, then, under a rule, each usage window.
func TestAgentUsageCardListsTheContextAndEachUsageWindow(t *testing.T) {
	conversation := sampleAgentConversation()
	fixtureEvent(conversation.transcript, agents.Event{Kind: "usage", Model: "model-a", ContextUsed: 50_000, ContextWindow: 200_000})
	fixtureEvent(conversation.transcript, agents.Event{Kind: "rateLimits", Windows: []agents.RateWindow{
		{ID: "primary", UsedPercent: 40, WindowMinutes: 5 * 60}, {ID: "secondary", UsedPercent: 10, WindowMinutes: 7 * 24 * 60},
	}})
	conversation.contextOpen = true
	h, _ := showAgentConversationWith(t, conversation)
	lang := h.app.language()
	for _, value := range []string{
		i18n.Shared(lang, "desktop.agents.context.title"),
		i18n.Shared(lang, "desktop.agents.rate.title"),
		i18n.Shared(lang, "desktop.agents.dock2.fiveHourWindow"),
		i18n.Shared(lang, "desktop.agents.rate.weekly"),
	} {
		h.shownText(value)
	}
}

// A conversation moves into an editor tab and back, both ways; closing its tab moves it back
// too, and its session keeps running until the conversation is closed.
func TestAgentConversationMovesBetweenTheToolWindowAndAnEditorTab(t *testing.T) {
	conversation := sampleAgentConversation()
	fixturePrompt(conversation.transcript, "Why does the total lose a cent?")
	h, kernel := showAgentConversationWith(t, conversation)
	p := h.app.project
	lang := h.app.language()

	h.clickNamed(i18n.Shared(lang, "desktop.agents.openInEditor"))
	h.settle()
	if conversation.tab == 0 {
		t.Fatal("Open in editor left the conversation in the tool window")
	}
	g := p.terms.bench.GroupOf(agentMember(conversation.tab))
	if g == nil || h.app.selectedAgentTab(g.ID) != conversation {
		t.Fatal("no editor tab shows the conversation")
	}
	if h.app.sidebarConversation() != nil {
		t.Fatal("the tool window still shows the conversation an editor tab shows")
	}

	h.clickNamed(i18n.Shared(lang, "desktop.agents.moveToSidebar"))
	h.settle()
	if conversation.tab != 0 || p.terms.bench.GroupOf(agentMember(1)) != nil {
		t.Fatal("Move to sidebar left the editor tab open")
	}
	if h.app.sidebarConversation() != conversation {
		t.Fatal("the tool window does not show the conversation moved back")
	}

	h.clickNamed(i18n.Shared(lang, "desktop.agents.openInEditor"))
	h.settle()
	tabs, _ := h.app.groupTabs(p.terms.bench.GroupOf(agentMember(conversation.tab)).ID)
	at := slices.IndexFunc(tabs, func(s shownTab) bool { return s.agent == conversation })
	if at < 0 {
		t.Fatal("the editor's tab strip does not list the conversation")
	}
	h.app.closeTab(tabs[at])
	h.settle()
	if conversation.tab != 0 || !conversation.transcript.Live() || kernel.count("agents.close") != 0 {
		t.Fatal("closing the tab must move the conversation back and keep its session")
	}

	h.app.openAgentTab(p, conversation)
	member := agentMember(conversation.tab)
	h.app.closeConversation(p, conversation)
	h.settleUntil("the session closed", func() bool { return kernel.count("agents.close") == 1 })
	if p.terms.bench.GroupOf(member) != nil {
		t.Fatal("closing the conversation left its editor tab open")
	}
}

// navDot is the navigator's dot of the prompt named title: a control as narrow as the
// navigator, which the prompt's own row is not.
func (h *harness) navDot(title string) gfx.Rect {
	h.t.Helper()
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == title && hit.Bounds.Width <= agentNavWidth {
			return hit.Bounds
		}
	}
	h.t.Fatalf("the navigator has no dot for %q", title)
	return gfx.Rect{}
}

// A dot of the prompt navigator scrolls the transcript to its prompt; resting on it shows which
// prompt it is.
func TestAgentPromptNavigatorScrollsToAPrompt(t *testing.T) {
	conversation := sampleAgentConversation()
	paragraph := strings.Repeat("A sentence long enough to wrap a few times in the tool window. ", 6)
	reply := strings.Repeat(paragraph+"\n\n", 4)
	const turns = 8
	for i := range turns {
		turn := uint64(i + 1)
		fixturePrompt(conversation.transcript, fmt.Sprintf("Question %d", turn))
		fixtureAccepted(conversation.transcript, turn)
		fixtureEvent(conversation.transcript, agents.Event{Kind: "message", Turn: turn, Role: "assistant",
			MessageID: fmt.Sprintf("m%d", turn), Text: reply})
		fixtureEvent(conversation.transcript, agents.Event{Kind: "turnEnded", Turn: turn, Reason: "completed"})
	}
	h, _ := showAgentConversationWith(t, conversation)
	if len(conversation.prompts) != turns {
		t.Fatalf("prompt rows = %v, want %d", conversation.prompts, turns)
	}
	if got := conversation.currentPrompt(); got != turns-1 {
		t.Fatalf("the transcript opens at prompt %d, want the last, %d", got, turns-1)
	}
	if _, ok := h.findPageHit("Scroll to bottom"); ok {
		t.Fatal("the transcript at its end offers to scroll to the bottom")
	}

	if h.shows("Question 3") {
		t.Fatal("the third prompt shows before the navigator scrolled to it")
	}
	dot := h.navDot("Question 3")
	h.click(center(dot))
	// The list measures the rows around the prompt in the paints that follow.
	if err := h.driver.Advance(200 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if !h.shows("Question 3") {
		t.Fatal("the navigator's dot does not scroll to its prompt")
	}
	if got := conversation.currentPrompt(); got != 2 {
		t.Fatalf("the navigator marks prompt %d, want the third, 2", got)
	}
	if _, ok := h.findPageHit("Scroll to bottom"); !ok {
		t.Fatal("the transcript scrolled back does not offer to scroll to the bottom")
	}

	if err := h.driver.Move(center(dot).X, center(dot).Y); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Advance(400 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if !h.shows("3 of 8") {
		t.Fatal("resting on the dot does not show which prompt it is")
	}
}

// A command card shows the command the backend sent apart from the title, and the title as the
// command when none came apart.
func TestAgentCommandOf(t *testing.T) {
	described := agents.Entry{ToolKind: "execute", Title: "List the files", Command: "ls\n-la"}
	if got := agentCommandOf(described); got != "ls\n-la" {
		t.Fatalf("described command = %q", got)
	}
	if got := agentCommandOf(agents.Entry{ToolKind: "execute", Title: "go test ./..."}); got != "go test ./..." {
		t.Fatalf("titled command = %q", got)
	}
}

// A completed timed turn says how long it worked on a line of its own.
func TestAgentWorkedFor(t *testing.T) {
	if got := agentWorkedFor(i18n.English, 72*time.Second); got != "Worked for 1m 12s" {
		t.Fatalf("English = %q", got)
	}
	if got := agentWorkedFor(i18n.Chinese, 42*time.Second); !strings.HasPrefix(got, "用时 ") {
		t.Fatalf("Chinese = %q", got)
	}
}

// The line a completed turn folds under names the kinds of its steps once each, in the order each
// kind first came, by the kind the protocol gives the tool call and never the tool's name, then
// says how long it worked when it was timed. Replies are not steps.
func TestAgentActivityLabel(t *testing.T) {
	tool := func(kind string) agents.Entry { return agents.Entry{Kind: agents.EntryTool, ToolKind: kind} }
	reply := agents.Entry{Kind: agents.EntryAssistant}
	work := []agents.Entry{tool("read"), tool("search"), tool("execute"), reply, tool("edit"), tool("read"), tool("move")}
	for _, tc := range []struct {
		language i18n.Language
		steps    []agents.Entry
		took     time.Duration
		timed    bool
		want     string
	}{
		{i18n.English, work, 42 * time.Second, true, "Explored files, ran commands, edited files · 42s"},
		{i18n.Chinese, work, 0, false, "已探索文件、运行命令、编辑文件"},
		{i18n.English, []agents.Entry{tool("execute"), tool(""), {Kind: agents.EntryThought}}, 0, false, "Ran commands, used tools, thought"},
		{i18n.English, []agents.Entry{reply}, 0, false, "Worked"},
		{i18n.Chinese, []agents.Entry{tool("fetch")}, 0, false, "已查阅网页"},
	} {
		if got := agentActivityLabel(tc.language, tc.steps, tc.took, tc.timed); got != tc.want {
			t.Errorf("%v label = %q, want %q", tc.language, got, tc.want)
		}
	}
}

// A command goes into a fence longer than any run of backticks it holds, so the block shows the
// command as written; the head of its step has it on one line.
func TestAgentShellBlock(t *testing.T) {
	if got := agentShellBlock("go test ./..."); got != "```bash\ngo test ./...\n```\n" {
		t.Errorf("block = %q", got)
	}
	if got := agentShellBlock("echo ```x```"); got != "````bash\necho ```x```\n````\n" {
		t.Errorf("block of a command with backticks = %q", got)
	}
	if got := agentOneLine("git status &&\n\tgit log  -1"); got != "git status && git log -1" {
		t.Errorf("one line = %q", got)
	}
}

// The prompt before a command names its folder as a shell does, shortened under the home folder.
func TestAgentPromptFolder(t *testing.T) {
	home := filepath.FromSlash("/Users/me")
	for root, want := range map[string]string{
		"/Users/me":                   "~",
		"/Users/me/shop":              "~/shop",
		"/Users/me/Dev/OpenRes/Lithe": "~/…/Lithe",
		"/opt/work/shop":              "shop",
		"/Users/meadow/shop":          "shop",
	} {
		if got := agentPromptFolder(filepath.FromSlash(root), home); got != want {
			t.Errorf("prompt folder of %s = %q, want %q", root, got, want)
		}
	}
}

func TestAgentClockTime(t *testing.T) {
	now := time.Date(2026, 11, 28, 18, 0, 0, 0, time.Local)
	if got := agentClockTime(now, time.Date(2026, 11, 28, 9, 5, 0, 0, time.Local)); got != "09:05" {
		t.Errorf("a time today = %q, want the time of day", got)
	}
	if got := agentClockTime(now, time.Date(2026, 11, 27, 23, 30, 0, 0, time.Local)); got != "11-27 23:30" {
		t.Errorf("a time yesterday = %q, want the date and time", got)
	}
}

// The last prompt can be sent again only once its turn ended, while no request is on its way,
// and when the transcript kept the whole prompt.
func TestAgentRegenerateNeedsAnEndedTurnAndTheWholePrompt(t *testing.T) {
	running := workedTurn(false)
	if running.canRegenerate(running.lastPrompt()) {
		t.Fatal("a prompt whose turn runs can be sent again")
	}
	ended := workedTurn(true)
	if !ended.canRegenerate(ended.lastPrompt()) {
		t.Fatal("the prompt of an ended turn cannot be sent again")
	}
	ended.busy = true
	if ended.canRegenerate(ended.lastPrompt()) {
		t.Fatal("a prompt can be sent again while a request is on its way")
	}

	clipped := liveConversation("agent-1")
	fixturePrompt(clipped.transcript, strings.Repeat("a", agents.MaxEntryBytes+1))
	fixtureAccepted(clipped.transcript, 1)
	fixtureEvent(clipped.transcript, agents.Event{Kind: "turnEnded", Turn: 1, Reason: "completed"})
	if clipped.canRegenerate(clipped.lastPrompt()) {
		t.Fatal("a prompt the transcript clipped can be sent again")
	}
	if got := liveConversation("agent-1").lastPrompt(); got != -1 {
		t.Fatalf("lastPrompt of an empty transcript = %d, want -1", got)
	}
}

// A completed turn says how long it worked on a line of its own, what it did under it, and lists
// the files it changed; Regenerate sends its prompt again and leaves what the user is writing in
// the prompt field.
func TestAgentCompletedTurnShowsItsActivityAndRegenerates(t *testing.T) {
	conversation := workedTurn(true)
	conversation.agent = sampleAgentConversation().agent
	conversation.prompt = "a draft"
	h, kernel := showAgentConversationWith(t, conversation)
	h.shownText("Worked for 17m 7s")
	h.shownText("Thought, explored files, ran commands, edited files")
	if !h.controlNamed("Thought, explored files, ran commands, edited files · 17m 7s") {
		t.Fatal("the line the turn's work folds under is not named for what it did and how long it took")
	}
	h.shownText("Changed files (1)")

	h.clickNamed(i18n.Shared(h.app.language(), "desktop.agents.stream2.regenerateAction"))
	h.settleUntil("the prompt sent again", func() bool { return kernel.count("agents.prompt") == 1 })
	var prompt struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(kernel.sent("agents.prompt")[0], &prompt); err != nil {
		t.Fatal(err)
	}
	if prompt.Text != "Fix the cart total" {
		t.Fatalf("sent %q, want the last prompt again", prompt.Text)
	}
	if conversation.prompt != "a draft" {
		t.Fatalf("the prompt field holds %q, want the draft left as it was", conversation.prompt)
	}
	users := 0
	for _, entry := range conversation.transcript.Entries {
		if entry.Kind == agents.EntryUser {
			users++
		}
	}
	if users != 2 {
		t.Fatalf("%d prompts in the transcript, want the prompt shown again", users)
	}
}

// supplementedTurn has two reply spans in one completed turn, separated by confirmed input.
func supplementedTurn() *agentConversation {
	conversation := sampleAgentConversation()
	t := conversation.transcript
	fixturePrompt(t, "Review the refund code", "/work/refund.go")
	fixtureAccepted(t, 1)
	for _, event := range []agents.Event{
		{Kind: "message", Turn: 1, Role: "thought", MessageID: "thought-1", Text: "Inspect the code"},
		{Kind: "message", Turn: 1, Role: "assistant", MessageID: "reply-1", Text: "First approach"},
		{Kind: "inputResolved", Turn: 1, Accepted: true, Content: &agents.QueuedInput{ID: "input-1", Text: "Focus on rounding"}},
		{Kind: "message", Turn: 1, Role: "thought", MessageID: "thought-2", Text: "Check rounding"},
		{Kind: "message", Turn: 1, Role: "assistant", MessageID: "reply-2", Text: "Revised approach"},
		{Kind: "turnEnded", Turn: 1, Reason: "completed"},
	} {
		fixtureEvent(t, event)
	}
	return conversation
}

func TestAgentRegenerateUsesOpeningPromptAfterSupplement(t *testing.T) {
	conversation := supplementedTurn()
	if prompt := conversation.lastPrompt(); prompt < 0 || conversation.transcript.Entries[prompt].Text != "Review the refund code" {
		t.Fatal("regenerate chose the supplement instead of the opening prompt")
	}
	h, kernel := showAgentConversationWith(t, conversation)
	h.clickNamed(i18n.Shared(h.app.language(), "desktop.agents.stream2.regenerateAction"))
	h.settleUntil("the opening prompt sent again", func() bool { return kernel.count("agents.prompt") == 1 })
	var prompt struct {
		Text        string                   `json:"text"`
		Attachments []agents.InputAttachment `json:"attachments"`
	}
	if err := json.Unmarshal(kernel.sent("agents.prompt")[0], &prompt); err != nil {
		t.Fatal(err)
	}
	if prompt.Text != "Review the refund code" || len(prompt.Attachments) != 1 || prompt.Attachments[0].Path != "/work/refund.go" {
		t.Fatalf("regenerated prompt = %+v", prompt)
	}
}

func TestAgentCopyReplyWithBothSupplementSpansVisible(t *testing.T) {
	conversation := supplementedTurn()
	h, _ := showAgentConversationWith(t, conversation)
	var copies []gfx.Hit
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == "Copy reply" && !hit.IsLabel && !hit.ID.IsZero() {
			copies = append(copies, hit)
		}
	}
	if len(copies) != 2 {
		t.Fatalf("visible copy controls = %d, want both reply spans", len(copies))
	}
	first := copies[0]
	if copies[1].Bounds.Y < first.Bounds.Y {
		first = copies[1]
	}
	h.click(center(first.Bounds))
	h.settleChain()
	if got := h.driver.Clipboard(); got != "First approach" {
		t.Fatalf("copied first reply = %q", got)
	}
	seen := map[int]bool{}
	for i := range conversation.rows {
		key := conversation.rowKey(i)
		if seen[key] {
			t.Fatalf("row %d repeats key %d across supplement spans", i, key)
		}
		seen[key] = true
	}
}

// The switcher of the tool window's bar lists every conversation and shows the one picked.
func TestAgentSwitcherShowsTheConversationPicked(t *testing.T) {
	first := sampleAgentConversation()
	first.firstLine = "Fix the cart total"
	second := sampleAgentConversation()
	second.transcript = agents.NewTranscript("agent-2", second.agent.PluginID, second.agent.AgentID)
	second.firstLine = "Explain the build"
	h, _ := showAgentConversationWith(t, first)
	v := &h.app.agentsView
	v.conversations = append(v.conversations, second)
	h.settle()

	h.clickNamed("Fix the cart total")
	h.settle()
	hasConversationList := false
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == i18n.Shared(h.app.language(), "desktop.agents.sessions") {
			hasConversationList = true
			break
		}
	}
	if v.menu != agentsMenuSwitch || !hasConversationList || !h.shows("Fix the cart total") {
		t.Fatal("the switcher does not list the conversations")
	}
	h.clickNamed("Explain the build")
	h.settle()
	if h.app.sidebarConversation() != second || v.menu != agentsMenuNone {
		t.Fatal("picking a conversation in the switcher does not show it")
	}
}

// Viva keeps fully clipped rows in the hit list with empty bounds. They
// cannot receive a click even if the clipped origin lies inside the menu.
func visiblePopoverHit(hit gfx.Hit, label string) bool {
	return hit.Label == label && !hit.IsLabel && !hit.ID.IsZero() && !hit.Offscreen
}

func findPopoverHitBelow(h *harness, label string, minY float32) (gfx.Hit, bool) {
	for _, hit := range h.driver.Snapshot().Hits {
		if visiblePopoverHit(hit, label) && hit.Bounds.Y >= minY {
			return hit, true
		}
	}
	return gfx.Hit{}, false
}

func hasVerticalScrollbarBetween(h *harness, minY, maxY float32) bool {
	for _, hit := range h.driver.Snapshot().Hits {
		if visiblePopoverHit(hit, "Vertical scrollbar") &&
			hit.Bounds.Bottom() > minY && hit.Bounds.Y < maxY {
			return true
		}
	}
	return false
}

func syntheticPickerCatalog(count int) []agents.CatalogAgent {
	catalog := make([]agents.CatalogAgent, count)
	for i := range count {
		n := i + 1
		catalog[i] = agents.CatalogAgent{
			PluginID:    fmt.Sprintf("dev.lithe.test.agent-%02d", n),
			AgentID:     fmt.Sprintf("agent-%02d", n),
			DisplayName: fmt.Sprintf("Agent %02d", n),
			Tool:        fmt.Sprintf("tool-%02d", n),
			Modes:       []string{"native"},
			Forms:       []string{"conversation"},
			MayRun:      true,
		}
	}
	return catalog
}

// TestAgentSwitcherScrollsOverflowingConversations verifies the switcher list clips overflow,
// reveals a vertical scrollbar on hover/scroll, and scrolls later conversations into view.
func TestAgentSwitcherScrollsOverflowingConversations(t *testing.T) {
	const total = 10
	conversations := make([]*agentConversation, total)
	for i := range total {
		conv := sampleAgentConversation()
		conv.transcript = agents.NewTranscript(fmt.Sprintf("agent-%02d", i+1), conv.agent.PluginID, conv.agent.AgentID)
		conv.firstLine = fmt.Sprintf("Conversation %02d", i+1)
		conversations[i] = conv
	}
	h, _ := showAgentConversationWith(t, conversations[0])
	v := &h.app.agentsView
	h.app.post(func(*App) { v.conversations = conversations })
	h.redraw()
	h.settle()

	anchor := h.pageHit("Conversation 01")
	h.click(center(anchor.Bounds))
	h.settle()
	if v.menu != agentsMenuSwitch {
		t.Fatalf("menu = %v, want agentsMenuSwitch", v.menu)
	}

	lang := h.app.language()
	footerHit, ok := findPopoverHitBelow(h, i18n.Shared(lang, "desktop.agents.new"), anchor.Bounds.Bottom())
	if !ok {
		t.Fatal("switcher footer button missing")
	}
	firstRow, ok := findPopoverHitBelow(h, "Conversation 01", anchor.Bounds.Bottom())
	if !ok {
		t.Fatal("first switcher row missing")
	}
	if lastRow, ok := findPopoverHitBelow(h, "Conversation 10", anchor.Bounds.Bottom()); ok {
		t.Fatalf("expected Conversation 10 to start clipped below footer y=%v, got %v", footerHit.Bounds.Y, lastRow.Bounds)
	}

	scrollAt := center(firstRow.Bounds)
	if err := h.driver.Move(scrollAt.X, scrollAt.Y); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !hasVerticalScrollbarBetween(h, firstRow.Bounds.Y, footerHit.Bounds.Y) {
		t.Fatal("overflowing switcher list did not expose a vertical scrollbar")
	}

	if err := h.driver.Scroll(gfx.ScrollEvent{X: scrollAt.X, Y: scrollAt.Y, DeltaY: 2000, Precise: true}); err != nil {
		t.Fatal(err)
	}
	h.settle()

	if gotFooter, ok := findPopoverHitBelow(h, i18n.Shared(lang, "desktop.agents.new"), anchor.Bounds.Bottom()); !ok || gotFooter.Bounds != footerHit.Bounds {
		t.Fatalf("switcher footer moved while scrolling: got %v (ok=%v), want %v", gotFooter.Bounds, ok, footerHit.Bounds)
	}
	lastRow, ok := findPopoverHitBelow(h, "Conversation 10", firstRow.Bounds.Y)
	if !ok || lastRow.Bounds.Bottom() > footerHit.Bounds.Y || lastRow.Bounds.Height < 40 {
		t.Fatalf("Conversation 10 after scrolling = %+v (ok=%v), want visible above footer y=%v", lastRow.Bounds, ok, footerHit.Bounds.Y)
	}

	h.click(center(lastRow.Bounds))
	h.settle()
	if h.app.sidebarConversation() != conversations[total-1] || v.menu != agentsMenuNone {
		t.Fatalf("picked conversation = %p (want %p), menu = %v", h.app.sidebarConversation(), conversations[total-1], v.menu)
	}
}

// TestAgentPickerScrollsOverflowingCatalog verifies the new-agent picker avoids clipping or spurious
// scrollbars when rows fit, scrolls overflowing catalogs cleanly, and handles empty search results.
func TestAgentPickerScrollsOverflowingCatalog(t *testing.T) {
	openPicker := func(t *testing.T, count int) (*harness, *agentCore, gfx.Hit) {
		t.Helper()
		h, fake := showAgentConversationWith(t, sampleAgentConversation())
		fake.mu.Lock()
		fake.answers["agents.start"] = `{"session":"agent-picked","mode":"native"}`
		fake.mu.Unlock()
		h.app.post(func(*App) {
			h.app.toolchainResolve = func(context.Context, string, string, string, string) (core.ToolchainSelection, error) {
				return core.ToolchainSelection{Executable: "/usr/bin/true"}, nil
			}
			h.app.agentsView.pumping = true
			h.app.agentsView.catalog = syntheticPickerCatalog(count)
		})
		h.redraw()
		h.settle()

		newBtn := h.pageHit(i18n.Shared(h.app.language(), "desktop.agents.new"))
		h.click(center(newBtn.Bounds))
		h.settle()
		if h.app.agentsView.menu != agentsMenuNew {
			t.Fatalf("menu = %v, want agentsMenuNew", h.app.agentsView.menu)
		}
		return h, fake, newBtn
	}

	t.Run("fits_without_scrollbar", func(t *testing.T) {
		h, _, newBtn := openPicker(t, 2)
		lang := h.app.language()
		market, ok := findPopoverHitBelow(h, i18n.Shared(lang, "desktop.agents.openMarketplace"), newBtn.Bounds.Bottom())
		if !ok {
			t.Fatal("picker marketplace footer missing")
		}
		row1, ok := findPopoverHitBelow(h, "Agent 01", newBtn.Bounds.Bottom())
		if !ok {
			t.Fatal("Agent 01 row missing")
		}
		row2, ok := findPopoverHitBelow(h, "Agent 02", newBtn.Bounds.Bottom())
		if !ok {
			t.Fatal("Agent 02 row missing")
		}
		if row2.Bounds.Bottom() > market.Bounds.Y || market.Bounds.Y-row2.Bounds.Bottom() < 12 {
			t.Fatalf("fitting picker row 2 bottom=%v crowds footer button y=%v (gap=%v, want >= 12)", row2.Bounds.Bottom(), market.Bounds.Y, market.Bounds.Y-row2.Bounds.Bottom())
		}
		if row2.Bounds.Height < 46 {
			t.Fatalf("fitting picker row 2 clipped to height=%v, want full 46.5pt row", row2.Bounds.Height)
		}
		at := center(row1.Bounds)
		if err := h.driver.Move(at.X, at.Y); err != nil {
			t.Fatal(err)
		}
		h.settle()
		if hasVerticalScrollbarBetween(h, row1.Bounds.Y, market.Bounds.Y) {
			t.Fatal("fitting 2-agent picker unexpectedly showed a vertical scrollbar")
		}
	})

	t.Run("scrolls_overflow", func(t *testing.T) {
		h, fake, newBtn := openPicker(t, 8)
		lang := h.app.language()
		market, ok := findPopoverHitBelow(h, i18n.Shared(lang, "desktop.agents.openMarketplace"), newBtn.Bounds.Bottom())
		if !ok {
			t.Fatal("picker marketplace footer missing")
		}
		row1, ok := findPopoverHitBelow(h, "Agent 01", newBtn.Bounds.Bottom())
		if !ok {
			t.Fatal("Agent 01 row missing")
		}
		if row8, ok := findPopoverHitBelow(h, "Agent 08", newBtn.Bounds.Bottom()); ok {
			t.Fatalf("expected Agent 08 to start clipped below footer y=%v, got %v", market.Bounds.Y, row8.Bounds)
		}

		scrollAt := center(row1.Bounds)
		if err := h.driver.Move(scrollAt.X, scrollAt.Y); err != nil {
			t.Fatal(err)
		}
		h.settle()
		if !hasVerticalScrollbarBetween(h, row1.Bounds.Y, market.Bounds.Y) {
			t.Fatal("overflowing picker list did not expose a vertical scrollbar")
		}

		if err := h.driver.Scroll(gfx.ScrollEvent{X: scrollAt.X, Y: scrollAt.Y, DeltaY: 2000, Precise: true}); err != nil {
			t.Fatal(err)
		}
		h.settle()

		if gotMarket, ok := findPopoverHitBelow(h, i18n.Shared(lang, "desktop.agents.openMarketplace"), newBtn.Bounds.Bottom()); !ok || gotMarket.Bounds != market.Bounds {
			t.Fatalf("picker footer moved while scrolling: got %v (ok=%v), want %v", gotMarket.Bounds, ok, market.Bounds)
		}
		row8, ok := findPopoverHitBelow(h, "Agent 08", row1.Bounds.Y)
		if !ok || row8.Bounds.Bottom() > market.Bounds.Y || row8.Bounds.Height < 40 {
			t.Fatalf("Agent 08 after scrolling = %+v (ok=%v), want visible above footer y=%v", row8.Bounds, ok, market.Bounds.Y)
		}

		h.click(center(row8.Bounds))
		h.settleUntil("picked agent session", func() bool {
			return !h.app.agentsView.starting() && fake.count("agents.start") == 1
		})
		if h.app.agentsView.menu != agentsMenuNone {
			t.Fatalf("menu = %v after picking Agent 08, want agentsMenuNone", h.app.agentsView.menu)
		}
		var started struct {
			PluginID string `json:"pluginID"`
			AgentID  string `json:"agentID"`
		}
		if sent := fake.sent("agents.start"); len(sent) != 1 || json.Unmarshal(sent[0], &started) != nil ||
			started.PluginID != "dev.lithe.test.agent-08" || started.AgentID != "agent-08" {
			t.Fatalf("agents.start payload = %s, want dev.lithe.test.agent-08/agent-08", sent)
		}
	})

	t.Run("empty_search_state", func(t *testing.T) {
		h, _, newBtn := openPicker(t, 2)
		lang := h.app.language()
		searchHit, ok := findPopoverHitBelow(h, i18n.Shared(lang, "desktop.agents.picker.searchLabel"), newBtn.Bounds.Bottom())
		if !ok {
			t.Fatal("picker search field missing")
		}
		h.click(center(searchHit.Bounds))
		h.settle()
		if err := h.driver.Type("does-not-match"); err != nil {
			t.Fatal(err)
		}
		h.settle()

		noMatches := i18n.Shared(lang, "desktop.agents.picker.noMatches")
		if !h.shows(noMatches) {
			t.Fatalf("missing empty search notice %q", noMatches)
		}
		market, ok := findPopoverHitBelow(h, i18n.Shared(lang, "desktop.agents.openMarketplace"), newBtn.Bounds.Bottom())
		if !ok {
			t.Fatal("picker marketplace footer missing in empty state")
		}
		if hasVerticalScrollbarBetween(h, searchHit.Bounds.Bottom(), market.Bounds.Y) {
			t.Fatal("empty search state unexpectedly showed a vertical scrollbar")
		}
	})
}

// sessionSettingsWithMode are sessionSettings with a permission mode setting.
func sessionSettingsWithMode(model, effort, mode string) []agents.ConfigOption {
	return append(sessionSettings(model, effort), agents.ConfigOption{
		ID: "mode", Name: "Mode", Category: "mode", CurrentValue: mode, Options: []agents.ConfigValue{
			{Value: "ask", Name: "Ask"}, {Value: "auto", Name: "Auto"},
		},
	})
}

// The model pill carries the reasoning effort as a small suffix, in the tool window and in an
// editor tab of any width, with no second pill repeating it; the shield beside it opens the page
// of the permission modes.
func TestAgentSettingsPillCarriesTheEffortSuffix(t *testing.T) {
	conversation := sampleAgentConversation()
	fixtureEvent(conversation.transcript, agents.Event{Kind: "configOptions", ConfigOptions: sessionSettingsWithMode("model-a", "medium", "ask")})
	h, _ := showAgentConversationWith(t, conversation)
	if got := agentSettingsLabel(conversation); got != "Model A · Medium" {
		t.Fatalf("pill = %q, want the model and the effort", got)
	}
	onePill := func(where string) {
		t.Helper()
		pill, ok := h.findPageHit("Model A · Medium")
		if !ok {
			t.Fatalf("%s does not show the model pill", where)
		}
		suffix, box := center(h.shownText("Medium")), pill.Bounds
		if suffix.X < box.X || suffix.X > box.Right() || suffix.Y < box.Y || suffix.Y > box.Bottom() {
			t.Fatalf("%s draws the effort outside the model pill", where)
		}
		for _, name := range []string{"Model A", "Medium"} {
			if _, ok := h.findPageHit(name); ok {
				t.Fatalf("%s shows a separate %q pill", where, name)
			}
		}
	}
	onePill("the tool window")

	h.clickNamed(i18n.Shared(h.app.language(), "desktop.agents.openInEditor"))
	h.settle()
	if err := h.driver.Resize(1600, 900); err != nil {
		t.Fatal(err)
	}
	h.settle()
	onePill("a wide editor tab")
	h.clickNamed("Mode")
	h.settle()
	if !conversation.settingsOpen || conversation.settingsFrom != "mode" || conversation.settingsPage != "mode" {
		t.Fatalf("the mode button opened from %q page %q, want the page of the modes", conversation.settingsFrom, conversation.settingsPage)
	}
	if !h.shows("Auto") {
		t.Fatal("the page of the modes does not list them")
	}
}

// The list of modes opens with the keys on the mode in effect: Down moves to the next and Enter
// picks it, as a click does.
func TestAgentModeListPicksFromTheKeyboard(t *testing.T) {
	conversation := sampleAgentConversation()
	fixtureEvent(conversation.transcript, agents.Event{Kind: "configOptions", ConfigOptions: sessionSettingsWithMode("model-a", "medium", "ask")})
	h, kernel := showAgentConversationWith(t, conversation)
	h.clickNamed("Mode")
	h.settle()
	if !h.shows("Auto") {
		t.Fatal("the mode list did not open")
	}
	if got := conversation.settingList.Selected(); got != 0 {
		t.Fatalf("the keys start on row %d, want the mode in effect", got)
	}
	h.key(gfx.KeyDown)
	h.key(gfx.KeyEnter)
	h.settleUntil("the mode sent", func() bool { return kernel.count("agents.setConfigOption") == 1 })
	var option struct {
		ID    string `json:"id"`
		Value string `json:"value"`
	}
	if sent := kernel.sent("agents.setConfigOption"); json.Unmarshal(sent[0], &option) != nil || option.Value != "auto" {
		t.Fatalf("Enter sent %s, want auto", sent)
	}
	if conversation.settingsOpen {
		t.Fatal("picking a mode from the keyboard left the list open")
	}
}

// The model list starts its keys on the model in effect, so Down then Enter picks the one after it.
func TestAgentModelListStartsOnTheModelInEffect(t *testing.T) {
	conversation := sampleAgentConversation()
	settings := sessionSettings("model-b", "medium")
	settings[0].Options = append(settings[0].Options, agents.ConfigValue{Value: "model-c", Name: "Model C"})
	fixtureEvent(conversation.transcript, agents.Event{Kind: "configOptions", ConfigOptions: settings})
	h, kernel := showAgentConversationWith(t, conversation)
	h.clickNamed("Model B · Medium")
	h.settle()
	if got := conversation.models.active; got != 1 {
		t.Fatalf("the keys start on model %d, want the one in effect", got)
	}
	h.key(gfx.KeyDown)
	h.key(gfx.KeyEnter)
	h.settleUntil("the model sent", func() bool { return kernel.count("agents.setConfigOption") == 1 })
	var option struct {
		Value string `json:"value"`
	}
	if sent := kernel.sent("agents.setConfigOption"); json.Unmarshal(sent[0], &option) != nil || option.Value != "model-c" {
		t.Fatalf("Enter sent %s, want model-c", sent)
	}
}

// A tool call still running and one that failed show their state as a mark the pointer can rest
// on for the status, which needs an identity: before, the mark's tooltip stopped the paint.
func TestAgentToolStateMarksHaveAnIdentityForTheirTooltip(t *testing.T) {
	conversation := liveConversation("agent-1")
	tr := conversation.transcript
	fixturePrompt(tr, "Fix the cart total")
	fixtureAccepted(tr, 1)
	fixtureEvent(tr, agents.Event{Kind: "toolCall", Turn: 1, ToolCallID: "t1", ToolKind: "execute", Status: "inProgress", Title: "go test"})
	fixtureEvent(tr, agents.Event{Kind: "toolCall", Turn: 1, ToolCallID: "t2", ToolKind: "execute", Status: "failed", Title: "go vet"})
	h := showAgentConversation(t, conversation)
	lang := h.app.language()
	for _, status := range []string{"inProgress", "failed"} {
		label := agentToolStatus(lang, status)
		h.await("tool state mark "+label, func() bool {
			_, ok := h.findPageHit(label)
			return ok
		})
	}
}

// Codex names the files a command reads relative to the command's directory, and its record keeps
// them so: a step's file opens from the recorded session's directory, a live conversation's from
// the project's root, and an absolute path stays as it is.
func TestAgentFilePathsResolveRelativeToTheSessionsDirectory(t *testing.T) {
	root := t.TempDir()
	session := filepath.Join(root, ".claude", "worktrees", "feature")
	elsewhere := filepath.Join(t.TempDir(), "other.go")
	p := &project{root: root}

	live := liveConversation("agent-1")
	if got := agentFileDir(p, live); got != root {
		t.Fatalf("live conversation's directory = %q, want the project's root %q", got, root)
	}
	recorded := liveConversation("agent-2")
	recorded.history = &agentRecord{cwd: session}
	if got := agentFileDir(p, recorded); got != session {
		t.Fatalf("recorded session's directory = %q, want its own %q", got, session)
	}
	if got := agentFileDir(p, &agentConversation{history: &agentRecord{}}); got != root {
		t.Fatalf("a record without a directory = %q, want the project's root %q", got, root)
	}

	skill := filepath.Join(".agents", "skills", "develop-lithe", "SKILL.md")
	if got, want := agentFilePath(session, skill), filepath.Join(session, skill); got != want {
		t.Fatalf("relative path = %q, want %q", got, want)
	}
	if got := agentFilePath(session, elsewhere); got != elsewhere {
		t.Fatalf("absolute path = %q, want it unchanged", got)
	}
	if got := agentFilePath("", skill); got != skill {
		t.Fatalf("relative path without a directory = %q, want it unchanged", got)
	}
	if !within(root, agentFilePath(session, skill)) {
		t.Fatal("a file the session read below the project is not openable")
	}

}

func TestAgentFailedExitShowsLastDiagnosticLine(t *testing.T) {
	conversation := sampleAgentConversation()
	conversation.transcript.Exit = &agents.Exit{Reason: "failed", StderrTail: "starting transport\nupstream connection closed\n"}
	h := showAgentConversation(t, conversation)
	if !h.shows("upstream connection closed") {
		t.Fatal("the failed process diagnostic is missing from the conversation")
	}
}

// Leaf UI elements (Text, Paragraph, Icon, Divider) and helpers that forward directly to them or
// to raw frame popups must not receive Viva identity names (Part, Key, KeyInt), which causes dev
// builds to panic on unusedName.
func TestAgentViewsKeepLeafElementsUnnamed(t *testing.T) {
	t.Run("empty_stream", func(t *testing.T) {
		conversation := sampleAgentConversation()
		h := showAgentConversation(t, conversation)
		if !h.shows("Sample") {
			t.Fatal("the empty stream did not show the agent name")
		}
	})

	t.Run("expanded_thought", func(t *testing.T) {
		conversation := workedTurn(false)
		conversation.agent = sampleAgentConversation().agent
		var thoughtSerial uint64
		for _, entry := range conversation.transcript.Entries {
			if entry.Kind == agents.EntryThought {
				thoughtSerial = entry.Serial
				break
			}
		}
		if thoughtSerial == 0 {
			t.Fatal("workedTurn missing thought entry")
		}
		conversation.toggleExpanded(thoughtSerial)
		h := showAgentConversation(t, conversation)
		if !h.shows("Look at the sum") {
			t.Fatal("the expanded thought body is not shown")
		}
	})

	t.Run("settings_popover_model_and_effort", func(t *testing.T) {
		conversation := sampleAgentConversation()
		fixturePrompt(conversation.transcript, "Check settings")
		fixtureAccepted(conversation.transcript, 1)
		fixtureEvent(conversation.transcript, agents.Event{Kind: "message", Turn: 1, Role: "assistant", MessageID: "m1", Text: "Ready."})
		fixtureEvent(conversation.transcript, agents.Event{Kind: "configOptions", ConfigOptions: sessionSettings("model-a", "medium")})
		h := showAgentConversation(t, conversation)
		h.clickNamed("Model A · Medium")
		h.settle()
		if !conversation.settingsOpen || !h.shows(i18n.Shared(h.app.language(), "desktop.agents.dock2.reasoningEffort")) || !h.shows("Model B") {
			t.Fatal("the settings popover did not render model list and reasoning effort slider")
		}
	})

	t.Run("history_filter_popover", func(t *testing.T) {
		fake := &recordCore{lines: []uint64{10}}
		fake.sessions = []agents.RecordedSession{recordedSession(fake, "Fix cart total")}
		h := showAgentHistory(t, fake)
		lang := h.app.language()
		h.clickNamed(i18n.Shared(lang, "desktop.agents.history.filter"))
		h.settle()
		if h.app.agentsView.history.popup != agentPopupFilter ||
			!h.shows(i18n.Shared(lang, "desktop.agents.history.filter.title")) ||
			!h.shows(i18n.Shared(lang, "desktop.agents.history.filter.agentHeading")) {
			t.Fatal("the history filter popover did not render its heading and agent filter")
		}
	})

	t.Run("prompt_preview", func(t *testing.T) {
		conversation := sampleAgentConversation()
		fixturePrompt(conversation.transcript, "First prompt")
		fixtureAccepted(conversation.transcript, 1)
		fixtureEvent(conversation.transcript, agents.Event{Kind: "message", Turn: 1, Role: "assistant", MessageID: "m1", Text: "First answer."})
		fixturePrompt(conversation.transcript, "Second prompt")
		fixtureAccepted(conversation.transcript, 2)
		fixtureEvent(conversation.transcript, agents.Event{Kind: "message", Turn: 2, Role: "assistant", MessageID: "m2", Text: "Second answer."})
		h := showAgentConversation(t, conversation)
		h.app.post(func(*App) { conversation.navCard = 1 })
		h.redraw()
		h.settle()
		if !h.shows("First prompt") || !h.shows("1 of 2") {
			t.Fatal("the prompt navigator preview card is not shown")
		}
	})

	t.Run("diff_gap", func(t *testing.T) {
		conversation := sampleAgentConversation()
		root := t.TempDir()
		path := filepath.Join(root, "cart.go")
		var oldLines, newLines []string
		for i := 1; i <= 140; i++ {
			line := fmt.Sprintf("line %03d", i)
			oldLines = append(oldLines, line)
			if i == 1 || i >= 12 {
				newLines = append(newLines, fmt.Sprintf("changed %03d", i))
			} else {
				newLines = append(newLines, line)
			}
		}
		oldText := strings.Join(oldLines, "\n") + "\n"
		newText := strings.Join(newLines, "\n") + "\n"
		agentTurnWith(conversation, agents.Event{
			Kind: "toolCall", Turn: 1, ToolCallID: "t1", ToolKind: "edit", Status: "completed", Title: "Edit cart.go",
			Diff: &agents.ToolDiff{Path: path, OldText: &oldText, NewText: newText},
		})
		serial := conversation.transcript.ToolCall(1, "t1").Serial
		conversation.toggleExpanded(serial)
		h := showAgentConversation(t, conversation)
		d := awaitAgentDiff(h, conversation, "t1")
		if !d.previewTruncated {
			t.Fatal("expected diff preview to be truncated")
		}
		h.redraw()
		h.settle()
		if !h.shows("⋯") {
			t.Fatal("unified diff preview did not show gap marker")
		}
		h.app.post(func(*App) { h.app.openAgentTab(h.app.project, conversation) })
		h.redraw()
		h.settle()
		if !h.shows("⋯") {
			t.Fatal("split diff preview did not show gap marker")
		}
		// Ensure a trailing gap mark followed directly by the truncation divider also keeps its
		// KeyInt on a container instead of leaking onto ui.Text("⋯").
		h.app.post(func(*App) {
			d.preview = append(d.preview, core.GitDiffLine{LineType: agentDiffGap})
			d.previewTruncated = true
		})
		h.redraw()
		h.settle()
		h.app.post(func(*App) { h.app.dockAgentTab(h.app.project, conversation) })
		h.redraw()
		h.settle()
	})

	t.Run("ended_prompt_card", func(t *testing.T) {
		conversation := sampleAgentConversation()
		fixturePrompt(conversation.transcript, "Finished task")
		conversation.transcript.Exit = &agents.Exit{Reason: "closed"}
		h := showAgentConversation(t, conversation)
		if !h.shows(i18n.Shared(h.app.language(), "desktop.agents.ended")) {
			t.Fatal("ended conversation notice is not shown")
		}
	})
}

// Regression tests for #2952 and #2955: Scroll* attributes must only live on ScrollAreas,
// Popover must not steal a pre-declared Key, changed-file buttons must keep distinct row keys,
// early-returning helpers must not leak Viva Part names, and dynamic indices/spans must stay bounded.
func TestAgentViewsAvoidVivaPanicsAndIdentityCollisions(t *testing.T) {
	t.Run("new_agent_picker_scroll_and_query_key", func(t *testing.T) {
		conversation := sampleAgentConversation()
		h := showAgentConversation(t, conversation)
		alpha := sampleAgentConversation().agent
		alpha.AgentID = "alpha"
		alpha.DisplayName = "Alpha Agent"
		alpha.Tool = "alpha-cli"
		beta := sampleAgentConversation().agent
		beta.AgentID = "beta"
		beta.DisplayName = "Beta Agent"
		beta.Tool = "beta-cli"
		h.app.post(func(a *App) {
			a.agentsView.catalog = []agents.CatalogAgent{alpha, beta}
			a.agentsView.menu = agentsMenuNew
			a.agentsView.newMenuInSidebarList = false
		})
		h.redraw()
		h.settle()
		if !h.shows("Alpha Agent") || !h.shows("Beta Agent") {
			t.Fatal("new agent picker did not render catalog agents")
		}
		searchLabel := i18n.Shared(h.app.language(), "desktop.agents.picker.searchLabel")
		hit, ok := h.findPageHit(searchLabel)
		if !ok {
			t.Fatalf("picker search field %q not found", searchLabel)
		}
		h.click(center(hit.Bounds))
		if err := h.driver.Type("Beta"); err != nil {
			t.Fatal(err)
		}
		h.settle()
		if !h.shows("Beta Agent") || h.shows("Alpha Agent") {
			t.Fatal("typing in the agent picker search field did not filter the catalog")
		}
	})

	t.Run("changed_files_have_distinct_identities", func(t *testing.T) {
		conversation := sampleAgentConversation()
		root := t.TempDir()
		fileA := filepath.Join(root, "alpha.go")
		fileB := filepath.Join(root, "beta.go")
		fixturePrompt(conversation.transcript, "Update two files")
		fixtureAccepted(conversation.transcript, 1)
		fixtureEvent(conversation.transcript, agents.Event{
			Kind: "toolCall", Turn: 1, ToolCallID: "t1", ToolKind: "edit", Status: "completed", Title: "Edit alpha.go",
			Locations: []agents.ToolLocation{{Path: fileA}},
		})
		fixtureEvent(conversation.transcript, agents.Event{
			Kind: "toolCall", Turn: 1, ToolCallID: "t2", ToolKind: "edit", Status: "completed", Title: "Edit beta.go",
			Locations: []agents.ToolLocation{{Path: fileB}},
		})
		fixtureEvent(conversation.transcript, agents.Event{Kind: "message", Turn: 1, Role: "assistant", MessageID: "m1", Text: "Done."})
		fixtureEvent(conversation.transcript, agents.Event{Kind: "turnEnded", Turn: 1, Reason: "completed"})
		h := showAgentConversation(t, conversation)
		hitA, okA := h.findPageHit(agentShownPath(h.app.project, fileA))
		hitB, okB := h.findPageHit(agentShownPath(h.app.project, fileB))
		if !okA || !okB {
			t.Fatalf("changed file hits missing: alpha=%v beta=%v", okA, okB)
		}
		if hitA.ID == hitB.ID {
			t.Fatalf("changed file buttons collapsed onto the same Viva ID: %v", hitA.ID)
		}
	})

	t.Run("wide_tab_empty_overview_and_failed_diffs", func(t *testing.T) {
		conversation := sampleAgentConversation()
		root := t.TempDir()
		path := filepath.Join(root, "fail.go")
		oldText := "old\n"
		agentTurnWith(conversation, agents.Event{
			Kind: "toolCall", Turn: 1, ToolCallID: "t1", ToolKind: "edit", Status: "completed", Title: "Edit fail.go",
			Output: "tool output line",
			Diff:   &agents.ToolDiff{Path: path, OldText: &oldText, NewText: "new\n"},
		})
		serial := conversation.transcript.ToolCall(1, "t1").Serial
		conversation.toggleExpanded(serial)
		conversation.diffs = map[uint64]*agentEntryDiff{
			serial: {source: conversation.transcript.ToolCall(1, "t1").Diff, failed: true},
		}
		fixtureEvent(conversation.transcript, agents.Event{
			Kind: "permissionRequested", Turn: 1, Permission: "perm-1", ToolCallID: "t1", Title: "Apply edit",
			Options: []agents.PermissionOption{{ID: "allow", OptionKind: "allowOnce", Label: "Allow"}},
		})
		h := showAgentConversation(t, conversation)
		if err := h.driver.Resize(1200, 760); err != nil {
			t.Fatal(err)
		}
		h.app.post(func(a *App) {
			conversation.transcript.Files.Session = nil
			conversation.transcript.Plan = nil
			a.openAgentTab(a.project, conversation)
		})
		h.redraw()
		h.settle()
		if !h.shows("tool output line") {
			t.Fatal("tool output after failed diff did not render")
		}
	})

	t.Run("pure_image_user_message_and_history_empty_preview", func(t *testing.T) {
		conversation := sampleAgentConversation()
		imgPath := filepath.Join(t.TempDir(), "shot.png")
		fixturePrompt(conversation.transcript, "", imgPath)
		h := showAgentConversation(t, conversation)
		h.app.post(func(a *App) {
			a.agentsView.thumbs.byPath = map[string]*agentThumb{
				imgPath: {kind: agentThumbImage},
			}
		})
		h.redraw()
		h.settle()

		fake := &recordCore{lines: []uint64{10}}
		session := recordedSession(fake, "Empty preview session")
		fake.sessions = []agents.RecordedSession{session}
		hHist := showAgentHistory(t, fake)
		hHist.app.post(func(a *App) {
			h := &a.agentsView.history
			h.searched = "needle"
			h.hits = map[string]agents.SearchHit{
				agentSessionKey(session.Agent, session.SessionID): {
					Agent: session.Agent, PluginID: session.PluginID, AgentID: session.AgentID,
					SessionID: session.SessionID, Path: session.Path,
				},
			}
			key, ok := h.previewKeyOf(session)
			if ok {
				h.previews.done = map[agentPreviewKey]agentPreview{key: {text: ""}}
			}
		})
		hHist.redraw()
		hHist.settle()
	})

	t.Run("model_picker_enter_and_composer_spans_stay_bounded", func(t *testing.T) {
		conversation := sampleAgentConversation()
		fixtureEvent(conversation.transcript, agents.Event{Kind: "configOptions", ConfigOptions: sessionSettings("model-a", "medium")})
		h := showAgentConversation(t, conversation)
		h.app.post(func(a *App) {
			conversation.settingsOpen = true
			conversation.models.indices = []int{0, 5}
			conversation.models.active = 1
			// Shrunk options slice: st.indices[st.active] is now out of bounds.
			a.agentModelPickerKey(a.project, conversation, gfx.KeyEvent{Key: gfx.KeyEnter})
		})
		h.redraw()
		h.settle()

		// Out-of-bounds/unsorted MatchSpans in composer candidate must not panic.
		h.app.post(func(a *App) {
			kind := "command"
			conversation.composer.open = true
			conversation.composer.analysis = agents.ComposerAnalysis{Active: true, TriggerKind: &kind}
			conversation.composer.items = []agents.ComposerSuggestion{
				{ComposerItem: agents.ComposerItem{Kind: "command", ID: "c1", Name: "run"}, MatchSpans: [][2]int{{2, 10}, {0, 1}, {-1, 2}}},
			}
		})
		h.redraw()
		h.settle()
	})
}

// Conversation switcher search placeholder and new-agent picker search/footer counts render
// singular copy when count == 1 and plural copy for 0 or 2+ (#2957).
func TestAgentSwitcherAndPickerCountSingularAndPlural(t *testing.T) {
	assertPainted := func(t *testing.T, h *harness, want, forbid []string) {
		t.Helper()
		var painted []string
		for _, text := range h.driver.Snapshot().Texts {
			painted = append(painted, text.Value)
		}
		for _, w := range want {
			if !slices.Contains(painted, w) {
				t.Errorf("missing expected rendered text %q; painted=%q", w, strings.Join(painted, " | "))
			}
		}
		for _, f := range forbid {
			if slices.Contains(painted, f) {
				t.Errorf("unexpected plural label %q rendered for count=1", f)
			}
		}
	}

	newHarnessForLang := func(t *testing.T, langCode string) *harness {
		t.Helper()
		prefs := store.At(t.TempDir())
		if err := prefs.Save(settingsFile, settings{Theme: themeDark, Language: langCode, DisableAutoSave: true}); err != nil {
			t.Fatal(err)
		}
		h := newHarnessWithOptions(t, Options{
			Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{langCode},
			AgentKernel: agents.NewClient(&agentCore{}),
		})
		h.open(t.TempDir())
		if err := h.driver.Resize(1200, 800); err != nil {
			t.Fatal(err)
		}
		return h
	}

	for _, tc := range []struct {
		name              string
		langCode          string
		switcherOne       string
		switcherOneForbid string
		switcherTwo       string
		pickerSearchOne   string
		pickerCountOne    string
		pickerOneForbid   []string
		pickerSearchTwo   string
		pickerCountTwo    string
		pickerSearchZero  string
		pickerCountZero   string
	}{
		{
			name:              "en",
			langCode:          "en",
			switcherOne:       "Search 1 open conversation…",
			switcherOneForbid: "Search 1 open conversations…",
			switcherTwo:       "Search 2 open conversations…",
			pickerSearchOne:   "Search 1 installed AI plugin…",
			pickerCountOne:    "1 installed plugin",
			pickerOneForbid:   []string{"Search 1 installed AI plugins…", "1 installed plugins"},
			pickerSearchTwo:   "Search 2 installed AI plugins…",
			pickerCountTwo:    "2 installed plugins",
			pickerSearchZero:  "Search 0 installed AI plugins…",
			pickerCountZero:   "0 installed plugins",
		},
		{
			name:             "zh-Hans",
			langCode:         "zh-Hans",
			switcherOne:      "搜索进行中的会话（1）…",
			switcherTwo:      "搜索进行中的会话（2）…",
			pickerSearchOne:  "搜索 1 个已安装 AI 插件…",
			pickerCountOne:   "已安装 1 个插件",
			pickerSearchTwo:  "搜索 2 个已安装 AI 插件…",
			pickerCountTwo:   "已安装 2 个插件",
			pickerSearchZero: "搜索 0 个已安装 AI 插件…",
			pickerCountZero:  "已安装 0 个插件",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarnessForLang(t, tc.langCode)
			catalog := syntheticPickerCatalog(2)
			conv1 := sampleAgentConversation()
			conv1.agent = catalog[0]
			conv1.firstLine = "Conversation 01"
			conv2 := sampleAgentConversation()
			conv2.agent = catalog[1]
			conv2.transcript = agents.NewTranscript("agent-02", conv2.agent.PluginID, conv2.agent.AgentID)
			conv2.firstLine = "Conversation 02"

			v := &h.app.agentsView
			h.app.post(func(*App) {
				v.catalog = catalog[:1]
				v.configured = true
				v.conversations = []*agentConversation{conv1}
			})
			h.click(center(h.button(itemAgents)))
			h.settle()

			// 1 open conversation -> switcher singular placeholder.
			switcher := h.pageHit("Conversation 01")
			h.click(center(switcher.Bounds))
			h.settle()
			if v.menu != agentsMenuSwitch {
				t.Fatalf("menu = %v, want agentsMenuSwitch", v.menu)
			}
			var forbidSwitcher []string
			if tc.switcherOneForbid != "" {
				forbidSwitcher = []string{tc.switcherOneForbid}
			}
			assertPainted(t, h, []string{tc.switcherOne}, forbidSwitcher)

			// 1 installed plugin -> click switcher footer New button to open picker.
			newFooter, ok := findPopoverHitBelow(h, i18n.Shared(h.app.language(), "desktop.agents.new"), switcher.Bounds.Bottom())
			if !ok {
				t.Fatal("switcher footer New button missing")
			}
			h.click(center(newFooter.Bounds))
			h.settle()
			if v.menu != agentsMenuNew {
				t.Fatalf("menu = %v, want agentsMenuNew", v.menu)
			}
			assertPainted(t, h, []string{tc.pickerSearchOne, tc.pickerCountOne}, tc.pickerOneForbid)

			// 2 open conversations & 2 installed plugins -> plural copy.
			h.app.post(func(*App) {
				v.menu = agentsMenuNone
				v.catalog = catalog
				v.conversations = []*agentConversation{conv1, conv2}
			})
			h.redraw()
			h.settle()
			switcher = h.pageHit("Conversation 01")
			h.click(center(switcher.Bounds))
			h.settle()
			if v.menu != agentsMenuSwitch {
				t.Fatalf("menu = %v, want agentsMenuSwitch (2 conversations)", v.menu)
			}
			assertPainted(t, h, []string{tc.switcherTwo}, nil)

			newFooter, ok = findPopoverHitBelow(h, i18n.Shared(h.app.language(), "desktop.agents.new"), switcher.Bounds.Bottom())
			if !ok {
				t.Fatal("switcher footer New button missing (2 plugins)")
			}
			h.click(center(newFooter.Bounds))
			h.settle()
			if v.menu != agentsMenuNew {
				t.Fatalf("menu = %v, want agentsMenuNew (2 plugins)", v.menu)
			}
			assertPainted(t, h, []string{tc.pickerSearchTwo, tc.pickerCountTwo}, nil)

			// 0 installed plugins -> plural copy (in an editor tab where picker renders with empty catalog).
			h.app.post(func(a *App) {
				a.openAgentTab(a.project, conv1)
				v.catalog = nil
				v.menu, v.menuFor = agentsMenuTabNew, conv1
			})
			h.redraw()
			h.settle()
			assertPainted(t, h, []string{tc.pickerSearchZero, tc.pickerCountZero}, nil)
		})
	}
}
