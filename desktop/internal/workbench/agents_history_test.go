package workbench

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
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

// Search results are ordered by their newest match unless the user orders them by the sessions'
// activity or start.
func TestAgentHistorySortSearch(t *testing.T) {
	sessions := []agents.RecordedSession{
		{Agent: "a", SessionID: "1", UpdatedAtMs: 30, StartedAtMs: 1},
		{Agent: "a", SessionID: "2", UpdatedAtMs: 10, StartedAtMs: 3},
		{Agent: "a", SessionID: "3", UpdatedAtMs: 20, StartedAtMs: 2},
	}
	h := agentHistory{searched: "q", hits: map[string]agents.SearchHit{
		agentSessionKey("a", "1"): {AtMs: 5},
		agentSessionKey("a", "2"): {AtMs: 9},
		agentSessionKey("a", "3"): {AtMs: 7},
	}}
	order := func() string {
		var ids []string
		for _, session := range h.sessions {
			ids = append(ids, session.SessionID)
		}
		return strings.Join(ids, ",")
	}
	for _, test := range []struct {
		order agentHistoryOrder
		want  string
	}{{agentOrderLatest, "2,3,1"}, {agentOrderUpdated, "1,3,2"}, {agentOrderStarted, "2,3,1"}} {
		h.sessions = append([]agents.RecordedSession(nil), sessions...)
		h.searchOrder = test.order
		h.sortSearch()
		if got := order(); got != test.want {
			t.Errorf("order %d: %s, want %s", test.order, got, test.want)
		}
	}
}

// The order of search results counts as a filter choice while they show, and Reset puts it back
// to the newest match as well as the list's order.
func TestAgentHistoryResetCoversTheSearchOrder(t *testing.T) {
	a := &App{}
	h := &a.agentsView.history
	h.searched, h.searchOrder = "q", agentOrderStarted
	if h.filtersActive() != 1 {
		t.Fatalf("filtersActive = %d with only the search order changed, want 1", h.filtersActive())
	}
	a.resetAgentHistoryFilter(nil)
	if h.searchOrder != agentOrderLatest || h.filtersActive() != 0 {
		t.Fatalf("after Reset: searchOrder=%d filtersActive=%d", h.searchOrder, h.filtersActive())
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
			fake := &recordCore{lines: []uint64{10}}
			h := newHarnessWithOptions(t, Options{
				Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{tc.langCode},
				AgentKernel: agents.NewClient(fake),
			})
			root := t.TempDir()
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
				loaded: true,
				total:  3,
				sessions: []agents.RecordedSession{
					{Agent: "dev.lithe.test.agent/sample", PluginID: "dev.lithe.test.agent", AgentID: "sample", SessionID: "s1", Path: "/s1.jsonl", Cwd: root, Title: "One each", MessageCount: 1, SubagentCount: 1},
					{Agent: "dev.lithe.test.agent/sample", PluginID: "dev.lithe.test.agent", AgentID: "sample", SessionID: "s2", Path: "/s2.jsonl", Cwd: root, Title: "Multiple", MessageCount: 2, SubagentCount: 3},
					{Agent: "dev.lithe.test.agent/sample", PluginID: "dev.lithe.test.agent", AgentID: "sample", SessionID: "s3", Path: "/s3.jsonl", Cwd: root, Title: "Zero", MessageCount: 0, SubagentCount: 0},
				},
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
