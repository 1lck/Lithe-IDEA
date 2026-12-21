package workbench

import (
	"context"
	"encoding/json"
	"math"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestAgentHistoryPreviewToolName(t *testing.T) {
	message := agents.RecordedMessage{Role: "tool", ToolName: "Read"}
	for _, lang := range []i18n.Language{i18n.English, i18n.Chinese} {
		want := i18n.Shared(lang, "desktop.agents.record.tool") + " · Read"
		if got := agentRecordRole(lang, message); got != want {
			t.Errorf("tool caption = %q, want %q", got, want)
		}
	}
}

// A preview is one line of text with its white space folded, its control characters dropped and
// its length bounded.
func TestAgentPreviewTextFoldsWhiteSpace(t *testing.T) {
	if got := previewText("  hello\n\n  world\t!  "); got != "hello world !" {
		t.Fatalf("folded = %q", got)
	}
	if got := previewText("a\x00b\x1bc"); got != "abc" {
		t.Fatalf("control characters kept: %q", got)
	}
	if got := previewText(strings.Repeat("字", agentPreviewChars+50)); utf8.RuneCountInString(got) != agentPreviewChars {
		t.Fatalf("kept %d characters, want %d", utf8.RuneCountInString(got), agentPreviewChars)
	}
	messages := []agents.RecordedMessage{{Role: "user", Text: "first"}, {Role: "assistant", Text: "answer"}, {Role: "tool", Text: " \n "}}
	if got := previewOf(messages); got.role != "assistant" || got.text != "answer" {
		t.Fatalf("previewOf = %+v, want the last message with words", got)
	}
}

// Sessions are grouped under their directories in the order each directory first appears; a
// collapsed directory keeps only its heading, and a list with pages left ends in the row that
// reads the next one.
func TestAgentHistoryRowsGroupByDirectory(t *testing.T) {
	h := agentHistory{total: 5, sessions: []agents.RecordedSession{
		{Agent: "a", SessionID: "1", Cwd: "/w/one"},
		{Agent: "a", SessionID: "2", Cwd: "/w/two"},
		{Agent: "b", SessionID: "3", Cwd: "/w/one"},
	}}
	h.rebuildRows()
	want := []agentHistoryRow{
		{kind: agentRowGroup, cwd: "/w/one", count: 2},
		{kind: agentRowSession, cwd: "/w/one", session: 0},
		{kind: agentRowSession, cwd: "/w/one", session: 2},
		{kind: agentRowGroup, cwd: "/w/two", count: 1},
		{kind: agentRowSession, cwd: "/w/two", session: 1},
		{kind: agentRowMore},
	}
	if !reflect.DeepEqual(h.rows, want) {
		t.Fatalf("rows = %+v\nwant %+v", h.rows, want)
	}

	h.toggleGroup("/w/one")
	if len(h.rows) != 4 || h.rows[0].kind != agentRowGroup || h.rows[1].cwd != "/w/two" {
		t.Fatalf("collapsed rows = %+v", h.rows)
	}
	h.toggleGroup("/w/one")
	if len(h.rows) != 6 {
		t.Fatalf("expanded again: %d rows", len(h.rows))
	}

	h.groupCounts = map[string]uint64{"/w/one": 163}
	if got := h.groupCount(h.rows[0]); got != 163 {
		t.Fatalf("list heading counts %d, want Core's 163", got)
	}
	h.searched = "x"
	h.rebuildRows()
	if last := h.rows[len(h.rows)-1]; last.kind == agentRowMore {
		t.Fatal("search results end in a row that reads more")
	}
	if got := h.groupCount(h.rows[0]); got != 2 {
		t.Fatalf("search heading counts %d, want its 2 results", got)
	}
}

// Search results are ordered by their newest match (preserving input order on ties), while
// non-search lists stay untouched.
func TestAgentHistorySortSearch(t *testing.T) {
	sessions := []agents.RecordedSession{
		{Agent: "a", SessionID: "1", UpdatedAtMs: 30, StartedAtMs: 1},
		{Agent: "a", SessionID: "2", UpdatedAtMs: 10, StartedAtMs: 3},
		{Agent: "a", SessionID: "3", UpdatedAtMs: 20, StartedAtMs: 2},
		{Agent: "a", SessionID: "4", UpdatedAtMs: 40, StartedAtMs: 4},
	}
	h := agentHistory{
		sessions: slices.Clone(sessions),
		hits: map[string]agents.SearchHit{
			agentSessionKey("a", "1"): {AtMs: 5},
			agentSessionKey("a", "2"): {AtMs: 9},
			agentSessionKey("a", "3"): {AtMs: 7},
			agentSessionKey("a", "4"): {AtMs: 9},
		},
	}
	order := func() string {
		var ids []string
		for _, session := range h.sessions {
			ids = append(ids, session.SessionID)
		}
		return strings.Join(ids, ",")
	}
	h.sortSearch()
	if got := order(); got != "1,2,3,4" {
		t.Fatalf("non-search order = %s, want 1,2,3,4", got)
	}
	h.searched = "q"
	h.sortSearch()
	if got := order(); got != "2,4,3,1" {
		t.Fatalf("search order = %s, want 2,4,3,1", got)
	}
}

// filtersActive counts non-default scope and agent filters, and Reset restores both to defaults.
func TestAgentHistoryFiltersActiveAndReset(t *testing.T) {
	a := &App{}
	h := &a.agentsView.history
	if got := h.filtersActive(); got != 0 {
		t.Fatalf("default filtersActive = %d, want 0", got)
	}
	h.scope = agentScopeAll
	if got := h.filtersActive(); got != 1 {
		t.Fatalf("scope-only filtersActive = %d, want 1", got)
	}
	h.scope = agentScopeWorkspace
	h.hidden = map[string]bool{"dev.lithe.test.agent/sample": true}
	if got := h.filtersActive(); got != 1 {
		t.Fatalf("hidden-only filtersActive = %d, want 1", got)
	}
	h.scope = agentScopeProject
	if got := h.filtersActive(); got != 2 {
		t.Fatalf("scope+hidden filtersActive = %d, want 2", got)
	}
	a.resetAgentHistoryFilter(nil, h)
	if h.scope != agentScopeWorkspace || len(h.hidden) != 0 || h.filtersActive() != 0 {
		t.Fatalf("after Reset: scope=%d hidden=%v filtersActive=%d", h.scope, h.hidden, h.filtersActive())
	}
}

// forgetUnreadable prunes revoked agents from h.hidden and clears the agent filter when no
// remaining readable agent would stay visible.
func TestAgentHistoryForgetUnreadablePrunesAndResetsHiddenAgents(t *testing.T) {
	agentA := agents.CatalogAgent{PluginID: "dev.lithe.test.agent", AgentID: "sample", DisplayName: "Sample", ReadsSessions: true, MayReadSessions: true}
	agentB := agents.CatalogAgent{PluginID: "dev.lithe.test.other", AgentID: "other", DisplayName: "Other", ReadsSessions: true, MayReadSessions: true}
	agentC := agents.CatalogAgent{PluginID: "dev.lithe.test.third", AgentID: "third", DisplayName: "Third", ReadsSessions: true, MayReadSessions: true}
	keyA, keyB, keyC := agentA.Key(), agentB.Key(), agentC.Key()

	newApp := func(readable ...agents.CatalogAgent) (*App, *project) {
		a := &App{}
		a.agentsView.catalog = readable
		return a, &project{root: "/workspace"}
	}

	t.Run("revoking_only_selected_agent_resets_hidden_so_remaining_agent_is_not_all_hidden", func(t *testing.T) {
		a, p := newApp(agentA)
		h := &a.agentsView.history
		h.hidden = map[string]bool{keyA: true}

		h.forgetUnreadable([]string{keyA})

		if len(h.hidden) != 0 || h.filtersActive() != 0 {
			t.Fatalf("after revoking B: hidden=%v filtersActive=%d, want empty hidden and filtersActive=0", h.hidden, h.filtersActive())
		}
		if req := a.historyRequest(p, h, 0); !slices.Equal(req.keys, []string{keyA}) {
			t.Fatalf("historyRequest.keys = %v, want [%s]", req.keys, keyA)
		}
	})

	t.Run("revoking_hidden_agent_drops_stale_hidden_key_and_clears_filter_count", func(t *testing.T) {
		a, p := newApp(agentB)
		h := &a.agentsView.history
		h.hidden = map[string]bool{keyA: true}

		h.forgetUnreadable([]string{keyB})

		if len(h.hidden) != 0 || h.filtersActive() != 0 {
			t.Fatalf("after revoking A: hidden=%v filtersActive=%d, want empty hidden and filtersActive=0", h.hidden, h.filtersActive())
		}
		if req := a.historyRequest(p, h, 0); !slices.Equal(req.keys, []string{keyB}) {
			t.Fatalf("historyRequest.keys = %v, want [%s]", req.keys, keyB)
		}
	})

	t.Run("three_agents_preserve_selected_when_other_hidden_revoked_and_reset_when_selected_revoked", func(t *testing.T) {
		a, p := newApp(agentA, agentB)
		h := &a.agentsView.history
		h.hidden = map[string]bool{keyA: true, keyC: true}

		h.forgetUnreadable([]string{keyA, keyB})

		if !reflect.DeepEqual(h.hidden, map[string]bool{keyA: true}) || h.filtersActive() != 1 {
			t.Fatalf("after revoking C: hidden=%v filtersActive=%d, want {%s: true} and filtersActive=1", h.hidden, h.filtersActive(), keyA)
		}
		if req := a.historyRequest(p, h, 0); !slices.Equal(req.keys, []string{keyB}) {
			t.Fatalf("historyRequest.keys = %v, want [%s]", req.keys, keyB)
		}

		a.agentsView.catalog = []agents.CatalogAgent{agentA, agentC}
		h.hidden = map[string]bool{keyA: true, keyC: true}
		h.forgetUnreadable([]string{keyA, keyC})

		if len(h.hidden) != 0 || h.filtersActive() != 0 {
			t.Fatalf("after revoking selected B: hidden=%v filtersActive=%d, want empty hidden and filtersActive=0", h.hidden, h.filtersActive())
		}
		if req := a.historyRequest(p, h, 0); !slices.Equal(req.keys, []string{keyA, keyC}) {
			t.Fatalf("historyRequest.keys = %v, want [%s %s]", req.keys, keyA, keyC)
		}
	})

	t.Run("revoking_all_agents_clears_hidden", func(t *testing.T) {
		a, _ := newApp()
		h := &a.agentsView.history
		h.hidden = map[string]bool{keyA: true}

		h.forgetUnreadable(nil)

		if len(h.hidden) != 0 || h.filtersActive() != 0 {
			t.Fatalf("after revoking all: hidden=%v filtersActive=%d, want empty hidden and filtersActive=0", h.hidden, h.filtersActive())
		}
	})
}

// Revoking permission for either the selected agent or the hidden agent in the History filter keeps
// the remaining readable agent visible, aligned with the agent selector and filter badge.
func TestAgentHistoryRevokingFilteredAgentKeepsRemainingAgentsVisible(t *testing.T) {
	prefs := store.At(t.TempDir())
	if err := prefs.Save(settingsFile, settings{Theme: themeDark, Language: "en", DisableAutoSave: true}); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	agentA := agents.CatalogAgent{
		PluginID: "dev.lithe.test.agent", AgentID: "sample", DisplayName: "Sample Agent",
		Forms: []string{"conversation"}, MayRun: true, ReadsSessions: true, MayReadSessions: true,
	}
	agentB := agents.CatalogAgent{
		PluginID: "dev.lithe.test.other", AgentID: "other", DisplayName: "Other Agent",
		Forms: []string{"conversation"}, MayRun: true, ReadsSessions: true, MayReadSessions: true,
	}
	sessionA := agents.RecordedSession{
		Agent: agentA.Key(), PluginID: agentA.PluginID, AgentID: agentA.AgentID,
		SessionID: "s1", Path: "/s1.jsonl", Cwd: root, Title: "Sample session",
	}
	sessionB := agents.RecordedSession{
		Agent: agentB.Key(), PluginID: agentB.PluginID, AgentID: agentB.AgentID,
		SessionID: "s2", Path: "/s2.jsonl", Cwd: root, Title: "Other session",
	}
	fake := &historyQueryCore{
		sessions:      []agents.RecordedSession{sessionA, sessionB},
		filterByAgent: true,
	}
	h := newHarnessWithOptions(t, Options{
		Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{"en"},
		AgentKernel: agents.NewClient(fake),
	})
	h.open(root)
	if err := h.driver.Resize(1200, 800); err != nil {
		t.Fatal(err)
	}

	h.app.post(func(a *App) {
		v := &a.agentsView
		v.catalog = []agents.CatalogAgent{agentA, agentB}
		v.configured = true
		v.tab = agentsTabHistory
	})
	h.click(center(h.button(itemAgents)))
	h.redraw()
	h.settleChain()
	if !h.shows("Sample session") || !h.shows("Other session") {
		t.Fatalf("initial history did not show both sessions")
	}

	lang := h.app.language()
	allTwo := i18n.SharedFormat(lang, "desktop.agents.history.filterAllAgents", map[string]string{"count": "2"})
	allOne := i18n.SharedFormat(lang, "desktop.agents.history.filterAllAgents", map[string]string{"count": "1"})
	allHiddenText := i18n.Shared(lang, "desktop.agents.history.allHidden")
	noneText := i18n.Shared(lang, "desktop.agents.history.none")

	findCombobox := func() gfx.Hit {
		t.Helper()
		for _, hit := range h.driver.Snapshot().Hits {
			if hit.Role == gfx.RoleCombobox {
				return hit
			}
		}
		t.Fatalf("missing agent-select combobox")
		return gfx.Hit{}
	}
	selectOtherAgent := func() {
		t.Helper()
		h.clickNamed(i18n.Shared(lang, "desktop.agents.history.filter"))
		h.settle()
		combo := findCombobox()
		if combo.Value != allTwo {
			t.Fatalf("combobox value = %q, want %q", combo.Value, allTwo)
		}
		h.click(center(combo.Bounds))
		h.settle()
		h.clickNamed("Other Agent")
		h.settleChain()
		// Close popover before testing body state.
		h.app.post(func(a *App) { a.agentsView.history.popup = agentPopupNone })
		h.redraw()
		h.settle()
	}

	// Select Other Agent (B), leaving h.hidden = {A: true}, then revoke B.
	selectOtherAgent()
	if h.app.agentsView.history.filtersActive() != 1 || !h.shows("Other session") || h.shows("Sample session") {
		t.Fatalf("filtered to Other Agent: filtersActive=%d, showsSample=%v showsOther=%v",
			h.app.agentsView.history.filtersActive(), h.shows("Sample session"), h.shows("Other session"))
	}

	revokedB := agentB
	revokedB.MayReadSessions = false
	h.app.post(func(a *App) {
		a.applyAgentCatalog(agentCatalogResult{configured: agents.Configured{Agents: []agents.CatalogAgent{agentA, revokedB}}})
	})
	h.redraw()
	h.settleChain()

	if got := h.app.agentsView.history.filtersActive(); got != 0 {
		t.Fatalf("after revoking selected B: filtersActive = %d, want 0 (hidden=%v)", got, h.app.agentsView.history.hidden)
	}
	if h.shows(allHiddenText) {
		t.Fatalf("after revoking selected B: unexpectedly showed %q", allHiddenText)
	}
	if !h.shows("Sample session") {
		t.Fatalf("after revoking selected B: remaining readable agent session was not loaded")
	}
	h.clickNamed(i18n.Shared(lang, "desktop.agents.history.filter"))
	h.settle()
	if got := findCombobox().Value; got != allOne {
		t.Fatalf("after revoking selected B: combobox value = %q, want %q", got, allOne)
	}
	h.app.post(func(a *App) { a.agentsView.history.popup = agentPopupNone })
	h.redraw()
	h.settle()

	// Restore both A and B, remove B's sessions, filter to B, then revoke A (the hidden agent).
	fake.setSessions([]agents.RecordedSession{sessionA})
	h.app.post(func(a *App) {
		a.applyAgentCatalog(agentCatalogResult{configured: agents.Configured{Agents: []agents.CatalogAgent{agentA, agentB}}})
	})
	h.redraw()
	h.settleChain()

	selectOtherAgent()
	if !h.shows(noneText) {
		t.Fatalf("filtered to B with 0 sessions: expected %q", noneText)
	}

	revokedA := agentA
	revokedA.MayReadSessions = false
	h.app.post(func(a *App) {
		a.applyAgentCatalog(agentCatalogResult{configured: agents.Configured{Agents: []agents.CatalogAgent{revokedA, agentB}}})
	})
	h.redraw()
	h.settleChain()

	if got := h.app.agentsView.history.filtersActive(); got != 0 {
		t.Fatalf("after revoking hidden A: filtersActive = %d, want 0 (hidden=%v)", got, h.app.agentsView.history.hidden)
	}
	if h.shows(allHiddenText) {
		t.Fatalf("after revoking hidden A: unexpectedly showed %q instead of %q", allHiddenText, noneText)
	}
	if !h.shows(noneText) {
		t.Fatalf("after revoking hidden A: expected empty state %q", noneText)
	}
	h.clickNamed(i18n.Shared(lang, "desktop.agents.history.filter"))
	h.settle()
	if got := findCombobox().Value; got != allOne {
		t.Fatalf("after revoking hidden A: combobox value = %q, want %q", got, allOne)
	}
}

type historyQueryCore struct {
	mu            sync.Mutex
	lists         []agents.ListQuery
	searches      []agents.SearchQuery
	sessions      []agents.RecordedSession
	hits          []agents.SearchHit
	filterByAgent bool
}

func (f *historyQueryCore) setSessions(sessions []agents.RecordedSession) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sessions = slices.Clone(sessions)
}

func (f *historyQueryCore) Execute(_ context.Context, command string, params, result any) error {
	var answer any
	switch command {
	case "agentSessions.list":
		query := params.(agents.ListQuery)
		f.mu.Lock()
		f.lists = append(f.lists, query)
		sessions := slices.Clone(f.sessions)
		filterByAgent := f.filterByAgent
		f.mu.Unlock()
		if query.SessionID != "" {
			var matched []agents.RecordedSession
			for _, session := range sessions {
				if slices.Contains(query.Agents, session.Agent) && session.SessionID == query.SessionID {
					matched = append(matched, session)
				}
			}
			answer = map[string]any{"sessions": matched}
		} else {
			if filterByAgent {
				var filtered []agents.RecordedSession
				for _, session := range sessions {
					if slices.Contains(query.Agents, session.Agent) {
						filtered = append(filtered, session)
					}
				}
				sessions = filtered
			}
			answer = agents.SessionList{
				Sessions: sessions,
				Total:    uint64(len(sessions)),
			}
		}
	case "agentSessions.search":
		query := params.(agents.SearchQuery)
		f.mu.Lock()
		f.searches = append(f.searches, query)
		hits := slices.Clone(f.hits)
		f.mu.Unlock()
		answer = map[string]any{"hits": hits}
	default:
		answer = map[string]any{}
	}
	data, err := json.Marshal(answer)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, result)
}

// runAgentHistory queries Core with updated order and without time bounds, and filters search hits
// only by the selected directory scope.
func TestRunAgentHistoryUsesUpdatedOrderAndScopeFilter(t *testing.T) {
	root := filepath.Join(t.TempDir(), "repo")
	other := filepath.Join(filepath.Dir(root), "other")
	inRoot := agents.RecordedSession{
		Agent: "dev.lithe.test.agent/sample", SessionID: "s1", Cwd: filepath.Join(root, "sub"), UpdatedAtMs: 10,
	}
	outside := agents.RecordedSession{
		Agent: "dev.lithe.test.agent/sample", SessionID: "s2", Cwd: other, UpdatedAtMs: 20,
	}
	fake := &historyQueryCore{
		sessions: []agents.RecordedSession{inRoot, outside},
		hits: []agents.SearchHit{
			{Agent: inRoot.Agent, SessionID: inRoot.SessionID, Path: "/s1.jsonl", AtMs: 10},
			{Agent: outside.Agent, SessionID: outside.SessionID, Path: "/s2.jsonl", AtMs: 20},
		},
	}
	client := agents.NewClient(fake)
	keys := []string{inRoot.Agent}

	listAnswer := runAgentHistory(context.Background(), client, nil, agentHistoryRequest{
		keys: keys, scope: agentScopeWorkspace, root: root, offset: 5,
	})
	if listAnswer.err != nil {
		t.Fatalf("list runAgentHistory error: %v", listAnswer.err)
	}
	if len(fake.lists) != 1 {
		t.Fatalf("list queries = %d, want 1", len(fake.lists))
	}
	gotList := fake.lists[0]
	if gotList.Order != "updated" || gotList.ActiveSinceMs != 0 || gotList.Offset != 5 ||
		!reflect.DeepEqual(gotList.CwdUnder, []string{root}) || !reflect.DeepEqual(gotList.Agents, keys) {
		t.Fatalf("unexpected list query: %+v", gotList)
	}

	searchAnswer := runAgentHistory(context.Background(), client, nil, agentHistoryRequest{
		keys: keys, query: "needle", scope: agentScopeWorkspace, root: root,
	})
	if searchAnswer.err != nil {
		t.Fatalf("search runAgentHistory error: %v", searchAnswer.err)
	}
	if len(fake.searches) != 1 || fake.searches[0].Text != "needle" {
		t.Fatalf("unexpected search queries: %+v", fake.searches)
	}
	if len(searchAnswer.sessions) != 1 || searchAnswer.sessions[0].SessionID != inRoot.SessionID {
		t.Fatalf("search sessions = %+v, want only %s inside %s", searchAnswer.sessions, inRoot.SessionID, root)
	}
}

// A further page adds only the sessions the loaded ones lack.
func TestAgentHistoryAppendNewSessions(t *testing.T) {
	loaded := []agents.RecordedSession{{Agent: "a", SessionID: "1"}, {Agent: "a", SessionID: "2"}}
	page := []agents.RecordedSession{{Agent: "a", SessionID: "2"}, {Agent: "b", SessionID: "2"}, {Agent: "a", SessionID: "3"}, {Agent: "a", SessionID: "3"}}
	got := appendNewSessions(loaded, page)
	var keys []string
	for _, session := range got {
		keys = append(keys, session.Agent+session.SessionID)
	}
	if strings.Join(keys, ",") != "a1,a2,b2,a3" {
		t.Fatalf("sessions = %v", keys)
	}
}

// A scope names each directory once and leaves out those under another, and a session's directory
// is in it by whole path components.
func TestAgentHistoryScopeDirectories(t *testing.T) {
	got := scopeDirectories([]string{"/w/repo/sub", "/w/repo", "", "/w/repo/", "/w/other"})
	if !reflect.DeepEqual(got, []string{filepath.FromSlash("/w/repo"), filepath.FromSlash("/w/other")}) {
		t.Fatalf("scope = %v", got)
	}
	for _, test := range []struct {
		cwd  string
		dirs []string
		want bool
	}{
		{"/w/repo", []string{"/w/repo"}, true},
		{"/w/repo/a/b", []string{"/w/repo/"}, true},
		{"/w/repository", []string{"/w/repo"}, false},
		{"", []string{"/w/repo"}, false},
		{"/anything", []string{"/"}, true},
		{`C:\w\repo\x`, []string{`C:\w\repo`}, true},
	} {
		if got := underAny(test.cwd, test.dirs); got != test.want {
			t.Errorf("underAny(%q, %v) = %v, want %v", test.cwd, test.dirs, got, test.want)
		}
	}
}

// The preview cache reads each span once, the rows wanted last first, and keeps a bounded number.
func TestAgentPreviewsQueueAndCache(t *testing.T) {
	var previews agentPreviews
	key := func(n int) agentPreviewKey {
		return agentPreviewKey{agent: "a", path: "p", start: uint64(n), end: uint64(n + 1)}
	}
	for n := range agentPreviewQueue + 5 {
		previews.want(key(n))
	}
	previews.want(key(agentPreviewQueue + 4))
	if len(previews.queue) != agentPreviewQueue || previews.queue[0] != key(5) {
		t.Fatalf("queue kept %d from %+v, want the latest %d", len(previews.queue), previews.queue[0], agentPreviewQueue)
	}
	batch := previews.take()
	if len(batch) != agentPreviewBatch || batch[0] != key(agentPreviewQueue+4) {
		t.Fatalf("batch of %d starts at %+v, want the latest wanted first", len(batch), batch[0])
	}

	previews.store(key(0), agentPreview{text: "kept"})
	previews.want(key(0))
	if previews.queue[len(previews.queue)-1] == key(0) {
		t.Fatal("a read preview was queued again")
	}
	for n := 1; n <= agentPreviewCache; n++ {
		previews.store(key(n), agentPreview{})
	}
	if _, ok := previews.lookup(key(0)); ok || len(previews.done) != agentPreviewCache {
		t.Fatalf("cache holds %d and still the oldest: %v", len(previews.done), ok)
	}

	previews.forget(func(k agentPreviewKey) bool { return k.start%2 == 0 })
	for k := range previews.done {
		if k.start%2 == 0 {
			t.Fatalf("forgotten preview %+v kept", k)
		}
	}
}

// A row previews its session's last message, or the hit while a search lists it.
func TestAgentHistoryPreviewKey(t *testing.T) {
	session := agents.RecordedSession{Agent: "a", SessionID: "1", Path: "/s.jsonl", LastMessageRange: &agents.ByteRange{Start: 40, End: 90}}
	h := agentHistory{hits: map[string]agents.SearchHit{agentSessionKey("a", "1"): {Agent: "a", Path: "/s.jsonl", Range: agents.ByteRange{Start: 5, End: 9}}}}
	if got, ok := h.previewKeyOf(session); !ok || got.start != 40 || got.end != 90 {
		t.Fatalf("list key = %+v %v", got, ok)
	}
	h.searched = "q"
	if got, ok := h.previewKeyOf(session); !ok || got.start != 5 || got.end != 9 {
		t.Fatalf("search key = %+v %v", got, ok)
	}
	if _, ok := (&agentHistory{}).previewKeyOf(agents.RecordedSession{Agent: "a", SessionID: "2"}); ok {
		t.Fatal("a session with no message has a preview")
	}
}

// Times read as how long ago, in the user's language, and as a date after a month.
func TestAgentRelativeTime(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		lang i18n.Language
		ago  time.Duration
		want string
	}{
		{i18n.English, 30 * time.Second, "Just now"},
		{i18n.English, time.Minute, "1 minute ago"},
		{i18n.English, 5 * time.Minute, "5 minutes ago"},
		{i18n.English, 90 * time.Minute, "1 hour ago"},
		{i18n.English, 3 * time.Hour, "3 hours ago"},
		{i18n.English, 49 * time.Hour, "2 days ago"},
		{i18n.Chinese, 30 * time.Second, "刚刚"},
		{i18n.Chinese, 90 * time.Minute, "1 小时前"},
	} {
		if got := agentRelativeTime(test.lang, now, now.Add(-test.ago)); got != test.want {
			t.Errorf("%v ago: %q, want %q", test.ago, got, test.want)
		}
	}
	old := now.Add(-40 * 24 * time.Hour)
	if got := agentRelativeTime(i18n.English, now, old); got != old.Local().Format("2006-01-02") {
		t.Fatalf("a month ago: %q", got)
	}
}

// A directory heading reads as its last two components, ~ for home, and its tooltip never shows
// the home directory's path.
func TestAgentGroupLabelAndHomePath(t *testing.T) {
	home := "/Users/someone"
	for _, test := range []struct{ cwd, want string }{
		{"", "No directory"},
		{home, "~"},
		{home + "/", "~"},
		{home + "/Dev/Lithe-IDEA/desktop", "Lithe-IDEA/desktop"},
		{"/srv", "srv"},
		{`C:\Users\someone\repo`, "someone/repo"},
	} {
		if got := agentGroupLabel(i18n.English, test.cwd, home); got != test.want {
			t.Errorf("label of %q = %q, want %q", test.cwd, got, test.want)
		}
	}
	for _, test := range []struct{ cwd, want string }{
		{home, "~"},
		{home + "/Dev/x", "~/Dev/x"},
		{home + "two/x", home + "two/x"},
		{"/srv/x", "/srv/x"},
		{"", ""},
	} {
		if got := agentHomePath(test.cwd, home+"/"); got != test.want {
			t.Errorf("home path of %q = %q, want %q", test.cwd, got, test.want)
		}
	}
}

func TestAgentHistorySearchUsesTheSecondaryLine(t *testing.T) {
	h, _, first := liveAgentConversations(t, 1)
	first.Title = "First record"
	first.UpdatedAtMs = time.Now().Add(-2 * time.Hour).UnixMilli()
	first.MessageCount, first.SubagentCount, first.Model = 1284, 3, "unused-model-in-list"
	first.LastMessageRange = &agents.ByteRange{Start: 0, End: 20}
	second := first
	second.Title, second.SessionID, second.Path = "Second record", "recorded-2", "/s2.jsonl"
	second.UpdatedAtMs = first.UpdatedAtMs - (48 * time.Hour).Milliseconds()
	v := &h.app.agentsView
	v.tab = agentsTabHistory
	v.history = agentHistory{loaded: true, sessions: []agents.RecordedSession{first, second}, total: 2}
	for _, session := range v.history.sessions {
		key, _ := v.history.previewKeyOf(session)
		v.history.previews.store(key, agentPreview{role: "tool", toolName: "Read", text: "src/order.go"})
	}
	v.history.rebuildRows()
	spacing := func() float32 {
		h.redraw()
		h.settle()
		a, b := h.labelBounds(first.Title), h.labelBounds(second.Title)
		if a.Height == 0 || b.Y <= a.Y {
			t.Fatalf("expected consecutive visible session titles: %v, %v", a, b)
		}
		return b.Y - a.Y
	}
	normal := spacing()
	name := h.app.agentDisplayName(first.Agent)
	nameBounds := h.labelBounds(name)
	if nameBounds.Width == 0 {
		// The name is ellipsized when the packed count and age no longer fit beside it.
		nameBounds = h.labelBounds("Sam…")
	}
	age := func(updatedAt int64) gfx.Rect {
		value := agentRelativeTime(i18n.English, time.Now(), time.UnixMilli(updatedAt))
		return h.labelBounds(i18n.SharedFormat(i18n.English, "desktop.agents.history.metaAge", map[string]string{"age": value}))
	}
	hours, days := age(first.UpdatedAtMs), age(second.UpdatedAtMs)
	if nameBounds.Width == 0 || hours.Width == 0 || days.Width == 0 {
		t.Fatalf("the ordinary history row must show agent %q and activity times: name=%v hours=%v days=%v", name, nameBounds, hours, days)
	}
	if delta := hours.Right() - days.Right(); delta < -1 || delta > 1 {
		t.Fatalf("activity times end at different positions: %.1f and %.1f", hours.Right(), days.Right())
	}
	for _, label := range h.driver.Snapshot().Labels {
		if strings.Contains(label.Value, first.Model) {
			t.Fatalf("unexpected history detail %q", label.Value)
		}
	}
	v.history.query, v.history.searched = "src", "src"
	// The preview uses a slightly larger font than the ordinary agent label.
	if search := spacing(); search > normal+h.app.theme.Metrics.FontSizeS/2 {
		t.Fatalf("search row %.1f high, ordinary two-line row %.1f", search, normal)
	}
}

// Clearing an active history search by keyboard (backspace) triggers a reload of all sessions.
func TestAgentHistoryClearingSearchByKeyboardReloadsAllSessions(t *testing.T) {
	fake := &recordCore{lines: []uint64{10}}
	first := recordedSession(fake, "Fix cart total")
	second := recordedSession(fake, "Add login")
	second.SessionID, second.Path = "s2", "/s2.jsonl"
	fake.sessions = []agents.RecordedSession{first, second}

	h := showAgentHistory(t, fake)
	v := &h.app.agentsView
	h.app.post(func(*App) {
		v.history.query = "f"
		v.history.searched = "f"
		v.history.sessions = []agents.RecordedSession{first}
		v.history.total = 1
		v.history.rebuildRows()
	})
	h.redraw()
	h.settle()
	if !v.history.searching() || len(v.history.sessions) != 1 {
		t.Fatalf("initial search state = searching %v, sessions %d", v.history.searching(), len(v.history.sessions))
	}

	h.clickNamed(i18n.Shared(h.app.language(), "desktop.agents.history.search"))
	if err := h.driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	if v.history.searching() || len(v.history.sessions) != 2 {
		t.Fatalf("after clearing search by backspace: searching=%v sessions=%d; want false and 2", v.history.searching(), len(v.history.sessions))
	}
}

// History session rows show singular message and subagent labels when count == 1 and plural
// templates otherwise (#2953).
func TestAgentHistoryCountSingularAndPlural(t *testing.T) {
	for _, tc := range []struct {
		name     string
		langCode string
		want     []string
		forbid   []string
	}{
		{
			name:     "en",
			langCode: "en",
			want:     []string{"· 1 message", "1 subagent", "· 2 messages", "3 subagents", "· 0 messages"},
			forbid:   []string{"· 1 messages", "1 subagents"},
		},
		{
			name:     "zh-Hans",
			langCode: "zh-Hans",
			want:     []string{"· 1 条消息", "1 个子代理", "· 2 条消息", "3 个子代理", "· 0 条消息"},
			forbid:   []string{"· 1 messages", "1 subagents"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, settings{Theme: themeDark, Language: tc.langCode, DisableAutoSave: true}); err != nil {
				t.Fatal(err)
			}
			root := t.TempDir()
			sessions := []agents.RecordedSession{
				{Agent: "dev.lithe.test.agent/sample", PluginID: "dev.lithe.test.agent", AgentID: "sample", SessionID: "s1", Path: "/s1.jsonl", Cwd: root, Title: "One each", MessageCount: 1, SubagentCount: 1},
				{Agent: "dev.lithe.test.agent/sample", PluginID: "dev.lithe.test.agent", AgentID: "sample", SessionID: "s2", Path: "/s2.jsonl", Cwd: root, Title: "Multiple", MessageCount: 2, SubagentCount: 3},
				{Agent: "dev.lithe.test.agent/sample", PluginID: "dev.lithe.test.agent", AgentID: "sample", SessionID: "s3", Path: "/s3.jsonl", Cwd: root, Title: "Zero", MessageCount: 0, SubagentCount: 0},
			}
			// Opening the Agents sidebar on History triggers refreshAgentHistory -> reloadAgentHistoryViews,
			// so serve the same fixture sessions from recordCore instead of letting an empty list wipe them.
			fake := &recordCore{lines: []uint64{10}, sessions: sessions}
			h := newHarnessWithOptions(t, Options{
				Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{tc.langCode},
				AgentKernel: agents.NewClient(fake),
			})
			h.open(root)
			if err := h.driver.Resize(1200, 800); err != nil {
				t.Fatal(err)
			}
			v := &h.app.agentsView
			v.catalog = []agents.CatalogAgent{{
				PluginID: "dev.lithe.test.agent", AgentID: "sample", DisplayName: "Sample",
				Forms: []string{"conversation"}, MayRun: true, ReadsSessions: true, MayReadSessions: true,
			}}
			v.configured = true
			v.tab = agentsTabHistory
			v.history = agentHistory{
				loaded:   true,
				total:    uint64(len(sessions)),
				sessions: sessions,
			}
			v.history.rebuildRows()
			h.click(center(h.button(itemAgents)))
			h.app.post(func(a *App) { a.layout.right = 520 })
			h.redraw()
			h.redraw()
			h.settle()

			var painted []string
			for _, text := range h.driver.Snapshot().Texts {
				painted = append(painted, text.Value)
			}
			for _, want := range tc.want {
				if !slices.Contains(painted, want) {
					t.Errorf("missing expected rendered count %q; painted=%q", want, strings.Join(painted, " | "))
				}
			}
			for _, bad := range tc.forbid {
				if slices.Contains(painted, bad) {
					t.Errorf("unexpected plural label %q rendered for count=1", bad)
				}
			}
		})
	}
}

// History session rows keep the subagent pill at its full intrinsic width when the sidebar is
// narrow (300pt), shrinking only the ellipsized agent display name (#2962).
func TestAgentHistorySubagentPillNotClippedAtNarrowSidebarWidth(t *testing.T) {
	type textEntry struct {
		text  gfx.Text
		width float32
	}
	findText := func(snap app.Snapshot, value string, nearY *float32) (textEntry, bool) {
		for i, text := range snap.Texts {
			if text.Value != value {
				continue
			}
			if nearY != nil && math.Abs(float64(text.Bounds.Y-*nearY)) > 4 {
				continue
			}
			var width float32
			if i < len(snap.TextWidths) {
				width = snap.TextWidths[i]
			}
			if width <= 0 {
				width = text.Bounds.Width
			}
			return textEntry{text: text, width: width}, true
		}
		return textEntry{}, false
	}
	findLabel := func(snap app.Snapshot, value string, y float32) (app.Label, bool) {
		for _, label := range snap.Labels {
			if label.Value == value && math.Abs(float64(label.Bounds.Y-y)) <= 4 {
				return label, true
			}
		}
		return app.Label{}, false
	}
	findRowName := func(snap app.Snapshot, rowY, msgX float32) (gfx.Text, bool) {
		for _, text := range snap.Texts {
			if math.Abs(float64(text.Bounds.Y-rowY)) <= 4 && text.Bounds.X < msgX && text.Value != "" {
				return text, true
			}
		}
		return gfx.Text{}, false
	}
	findPill := func(snap app.Snapshot, text gfx.Text, bg gfx.Color) (gfx.Rect, bool) {
		for _, prim := range snap.Primitives {
			if prim.Kind != app.RectanglePrimitive || prim.Color != bg {
				continue
			}
			if math.Abs(float64(prim.Bounds.Height-18)) > 1 {
				continue
			}
			if text.Bounds.Y >= prim.Bounds.Y-2 && text.Bounds.Bottom() <= prim.Bounds.Bottom()+2 &&
				text.Bounds.X < prim.Bounds.Right()+2 && text.Bounds.Right() > prim.Bounds.X-2 {
				return prim.Bounds, true
			}
		}
		return gfx.Rect{}, false
	}

	for _, tc := range []struct {
		name        string
		langCode    string
		lang        i18n.Language
		displayName string
		wantMsg1    string
		wantSub1    string
		wantMsg2    string
		wantSub2    string
	}{
		{
			name:        "en",
			langCode:    "en",
			lang:        i18n.English,
			displayName: "Sample Agent",
			wantMsg1:    "· 1284 messages",
			wantSub1:    "3 subagents",
			wantMsg2:    "· 46 messages",
			wantSub2:    "1 subagent",
		},
		{
			name:        "zh-Hans",
			langCode:    "zh-Hans",
			lang:        i18n.Chinese,
			displayName: "Sample Agent Long Name",
			wantMsg1:    "· 1284 条消息",
			wantSub1:    "3 个子代理",
			wantMsg2:    "· 46 条消息",
			wantSub2:    "1 个子代理",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, settings{Theme: themeDark, Language: tc.langCode, DisableAutoSave: true}); err != nil {
				t.Fatal(err)
			}
			root := t.TempDir()
			// Pick timestamps safely inside 1m and 2d buckets so agentRelativeTime stays stable
			// across redraws during the test.
			now := time.Now()
			ts1 := now.Add(-90 * time.Second).UnixMilli()
			ts2 := now.Add(-49 * time.Hour).UnixMilli()
			age1 := i18n.SharedFormat(tc.lang, "desktop.agents.history.metaAge", map[string]string{
				"age": agentRelativeTime(tc.lang, now, time.UnixMilli(ts1)),
			})
			age2 := i18n.SharedFormat(tc.lang, "desktop.agents.history.metaAge", map[string]string{
				"age": agentRelativeTime(tc.lang, now, time.UnixMilli(ts2)),
			})
			sessions := []agents.RecordedSession{
				{
					Agent: "dev.lithe.test.agent/sample", PluginID: "dev.lithe.test.agent", AgentID: "sample",
					SessionID: "s1", Path: "/s1.jsonl", Cwd: root, Title: "Order total rounding",
					MessageCount: 1284, SubagentCount: 3, UpdatedAtMs: ts1,
				},
				{
					Agent: "dev.lithe.test.agent/sample", PluginID: "dev.lithe.test.agent", AgentID: "sample",
					SessionID: "s2", Path: "/s2.jsonl", Cwd: root, Title: "Explain the checkout flow",
					MessageCount: 46, SubagentCount: 1, UpdatedAtMs: ts2,
				},
			}
			// Serve the same sessions from recordCore because opening Agents on History reloads via Core.
			fake := &recordCore{lines: []uint64{10}, sessions: sessions}
			h := newHarnessWithOptions(t, Options{
				Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{tc.langCode},
				AgentKernel: agents.NewClient(fake),
			})
			h.open(root)
			if err := h.driver.Resize(1440, 900); err != nil {
				t.Fatal(err)
			}

			v := &h.app.agentsView
			v.catalog = []agents.CatalogAgent{{
				PluginID: "dev.lithe.test.agent", AgentID: "sample", DisplayName: tc.displayName,
				Forms: []string{"conversation"}, MayRun: true, ReadsSessions: true, MayReadSessions: true,
			}}
			v.configured = true
			v.tab = agentsTabHistory
			v.history = agentHistory{
				loaded:   true,
				total:    uint64(len(sessions)),
				sessions: sessions,
			}
			v.history.rebuildRows()
			h.click(center(h.button(itemAgents)))

			h.app.post(func(a *App) { a.layout.right = 520 })
			h.redraw()
			h.redraw()
			h.settle()

			bg := h.app.agentTokens().surface2
			wideSnap := h.driver.Snapshot()

			rows := []struct {
				subagent string
				message  string
				age      string
			}{
				{subagent: tc.wantSub1, message: tc.wantMsg1, age: age1},
				{subagent: tc.wantSub2, message: tc.wantMsg2, age: age2},
			}

			widePillWidths := make([]float32, len(rows))
			wideNameWidths := make([]float32, len(rows))
			for idx, row := range rows {
				sub, ok := findText(wideSnap, row.subagent, nil)
				if !ok {
					t.Fatalf("wide sidebar missing subagent text %q", row.subagent)
				}
				pill, ok := findPill(wideSnap, sub.text, bg)
				if !ok {
					t.Fatalf("wide sidebar missing pill background for %q", row.subagent)
				}
				msg, ok := findText(wideSnap, row.message, &sub.text.Bounds.Y)
				if !ok {
					t.Fatalf("wide sidebar missing message count %q", row.message)
				}
				nameText, ok := findRowName(wideSnap, sub.text.Bounds.Y, msg.text.Bounds.X)
				if !ok {
					t.Fatalf("wide sidebar missing agent display name for %q", row.subagent)
				}
				widePillWidths[idx] = pill.Width
				wideNameWidths[idx] = nameText.Bounds.Width
			}

			h.app.post(func(a *App) { a.layout.right = 300 })
			h.redraw()
			h.redraw()
			h.settle()

			narrowSnap := h.driver.Snapshot()
			for idx, row := range rows {
				sub, ok := findText(narrowSnap, row.subagent, nil)
				if !ok {
					t.Fatalf("narrow sidebar missing subagent text %q", row.subagent)
				}
				if sub.text.Bounds.Width+0.5 < sub.width {
					t.Errorf("row %d subagent text %q bounds width %.2f < measured %.2f", idx, row.subagent, sub.text.Bounds.Width, sub.width)
				}
				label, ok := findLabel(narrowSnap, row.subagent, sub.text.Bounds.Y)
				if !ok {
					t.Errorf("row %d missing painted label %q (clipped at narrow sidebar)", idx, row.subagent)
				} else if label.Bounds.Width+0.5 < sub.width {
					t.Errorf("row %d painted label %q bounds width %.2f < measured %.2f", idx, row.subagent, label.Bounds.Width, sub.width)
				}
				pill, ok := findPill(narrowSnap, sub.text, bg)
				if !ok {
					t.Fatalf("narrow sidebar missing pill background for %q", row.subagent)
				}
				if pill.Width+0.5 < sub.width+10 {
					t.Errorf("row %d pill width %.2f < measured+padX %.2f", idx, pill.Width, sub.width+10)
				}
				if math.Abs(float64(pill.Width-widePillWidths[idx])) > 1 {
					t.Errorf("row %d pill width shrunk from %.2f to %.2f", idx, widePillWidths[idx], pill.Width)
				}
				if sub.text.Bounds.X < pill.X-0.5 || sub.text.Bounds.X+sub.width > pill.Right()+0.5 {
					t.Errorf("row %d subagent text [%.2f, %.2f] overflows pill [%.2f, %.2f]",
						idx, sub.text.Bounds.X, sub.text.Bounds.X+sub.width, pill.X, pill.Right())
				}

				msg, ok := findText(narrowSnap, row.message, &sub.text.Bounds.Y)
				if !ok {
					t.Fatalf("narrow sidebar missing message count %q", row.message)
				}
				if pill.X < msg.text.Bounds.X+msg.width-0.5 {
					t.Errorf("row %d pill X=%.2f overlaps message count right=%.2f", idx, pill.X, msg.text.Bounds.X+msg.width)
				}
				age, ok := findText(narrowSnap, row.age, &sub.text.Bounds.Y)
				if !ok {
					t.Fatalf("narrow sidebar missing age %q", row.age)
				}
				if age.text.Bounds.X < pill.Right()-0.5 {
					t.Errorf("row %d age X=%.2f overlaps pill right=%.2f", idx, age.text.Bounds.X, pill.Right())
				}

				nameText, ok := findRowName(narrowSnap, sub.text.Bounds.Y, msg.text.Bounds.X)
				if !ok {
					t.Fatalf("narrow sidebar missing agent display name for %q", row.subagent)
				}
				if nameText.Bounds.Width >= wideNameWidths[idx]-1 {
					t.Errorf("row %d agent display name did not yield width at 300pt sidebar: wide=%.2f narrow=%.2f",
						idx, wideNameWidths[idx], nameText.Bounds.Width)
				}
			}
		})
	}
}

// Long session titles in the Agent history list truncate cleanly without popping up full-text
// ellipsis tooltips on pointer hover.
func TestAgentHistoryRowsSuppressEllipsisTooltips(t *testing.T) {
	prefs := store.At(t.TempDir())
	if err := prefs.Save(settingsFile, settings{Theme: themeDark, Language: "en", DisableAutoSave: true}); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	longTitle := "Investigate why repeated checkout requests under concurrency return HTTP 500 instead of reusing the idempotent order result"
	sessions := []agents.RecordedSession{
		{Agent: "dev.lithe.test.agent/sample", PluginID: "dev.lithe.test.agent", AgentID: "sample", SessionID: "s1", Path: "/s1.jsonl", Cwd: root, Title: longTitle, MessageCount: 4},
	}
	// Serve the same session from recordCore because opening Agents on History reloads via Core.
	fake := &recordCore{lines: []uint64{10}, sessions: sessions}
	h := newHarnessWithOptions(t, Options{
		Kernel:      &testKernel{Client: core.NewClient()},
		Store:       prefs,
		Languages:   []string{"en"},
		AgentKernel: agents.NewClient(fake),
	})
	h.open(root)
	if err := h.driver.Resize(1200, 800); err != nil {
		t.Fatal(err)
	}
	v := &h.app.agentsView
	v.catalog = []agents.CatalogAgent{{
		PluginID: "dev.lithe.test.agent", AgentID: "sample", DisplayName: "Sample",
		Forms: []string{"conversation"}, MayRun: true, ReadsSessions: true, MayReadSessions: true,
	}}
	v.configured = true
	v.tab = agentsTabHistory
	v.history = agentHistory{
		loaded:   true,
		total:    uint64(len(sessions)),
		sessions: sessions,
	}
	v.history.rebuildRows()
	h.click(center(h.button(itemAgents)))
	h.app.post(func(a *App) { a.layout.right = 360 })
	h.redraw()
	h.settle()

	titleRect := h.cutLabel(longTitle, func(gfx.Rect) bool { return true })
	if tip, _ := h.restForTip(titleRect); tip != "" {
		t.Fatalf("truncated Agent history row showed tooltip %q, want none", tip)
	}
}
