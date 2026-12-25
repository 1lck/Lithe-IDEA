package aiwindow

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// testSession is the synthetic session id.
func testSession(id string) agents.RecordedSession {
	for _, session := range testSessions() {
		if session.SessionID == id {
			return session
		}
	}
	panic("no synthetic session " + id)
}

// hitIn is where the synthetic search found its words in session id: a range of the session's file.
func hitIn(id string) agents.SearchHit {
	session := testSession(id)
	return agents.SearchHit{
		Agent: session.Agent, PluginID: session.PluginID, AgentID: session.AgentID, SessionID: id, Path: session.Path,
		Range: agents.ByteRange{Start: 1200, End: 2400}, AtMs: session.UpdatedAtMs, ReadBytes: session.ReadBytes,
		// The piece of the message Core gives, with "search index" marked.
		Snippet:        "…profile the search index first, then rebuild it in the background so typing stays fast…",
		SnippetMatches: [][2]int{{15, 21}, {22, 27}},
	}
}

// withSearchHits makes the fake's search find the words of "search index" in two sessions of Alpha
// and one of Beta.
func withSearchHits(m *Model) {
	source := m.opts.Source.(*fakeSource)
	source.mu.Lock()
	source.found = []agents.FoundSession{
		{Session: testSession("a-1"), Hit: hitIn("a-1")},
		{Session: testSession("a-2"), Hit: hitIn("a-2")},
		{Session: testSession("b-1"), Hit: hitIn("b-1")},
	}
	source.mu.Unlock()
}

// searchFor types words into the search field and searches at once, as Enter does.
func searchFor(m *Model, words string) {
	m.sessions.query = words
	m.searchNow()
}

// withoutConsent makes the plugins of the agents say they read sessions, and the user not have
// allowed it for the agents in waiting.
func withoutConsent(m *Model, waiting ...string) {
	m.opts.Agents = func() []Agent {
		list := testAgents()
		for i := range list {
			list[i].ReadsSessions = true
			list[i].MayReadSessions = !contains(waiting, list[i].Key)
		}
		return list
	}
}

func TestByteSizeAndModelsText(t *testing.T) {
	for n, want := range map[uint64]string{0: "0 B", 999: "999 B", 1000: "1.0 KB", 12_300: "12 KB", 340_000: "340 KB", 1_260_000: "1.3 MB", 48_000_000: "48 MB", 3_100_000_000: "3.1 GB"} {
		if got := byteSize(n); got != want {
			t.Errorf("byteSize(%d) = %q, want %q", n, got, want)
		}
	}
	model := func(name string, calls uint64) agents.Summary {
		return agents.Summary{Calls: calls, Split: &agents.GroupKey{Kind: "model", Model: name}}
	}
	session := agents.RecordedSession{Model: "latest"}
	if got := modelsText(session, sessionUsage{}, false); got != "latest" {
		t.Errorf("before the sums = %q, want the model the list names", got)
	}
	usage := sessionUsage{models: []agents.Summary{model("m1", 9), model("m2", 5), model("m3", 2), model("m4", 1), model("", 1)}}
	if got := modelsText(session, usage, true); got != "m1, m2 +2" {
		t.Errorf("four models = %q, want the first two and two more", got)
	}
	if got := modelsText(session, sessionUsage{models: usage.models[:2]}, true); got != "m1, m2" {
		t.Errorf("two models = %q", got)
	}
	if got := modelsText(session, sessionUsage{models: []agents.Summary{model("", 3)}}, true); got != "latest" {
		t.Errorf("requests that name no model = %q, want the model the list names", got)
	}
}

func TestSessionUsagesSplitByModelAddUpPerSession(t *testing.T) {
	source := newFakeSource()
	// One session called two models, the one with more requests first.
	for i := range source.calls {
		if source.calls[i].Call.SessionID == "a-1" && i%2 == 0 {
			source.calls[i].Call.Model = "test-model-small"
		}
	}
	m, _ := startedModel(t, source, PageSessions)
	usage, ok := m.sessions.usage[sessionRef{alphaKey, "a-1"}]
	if !ok || len(usage.models) != 2 {
		t.Fatalf("session a-1 has %+v, want two models", usage)
	}
	var calls uint64
	for _, model := range usage.models {
		calls += model.Calls
	}
	if usage.total.Calls != calls || usage.models[0].Calls < usage.models[1].Calls {
		t.Fatalf("total %d calls of %d in the models, the first with %d and the second with %d", usage.total.Calls, calls, usage.models[0].Calls, usage.models[1].Calls)
	}
	if modelOf(usage.models[0]) == "" || modelOf(usage.models[0]) == modelOf(usage.models[1]) {
		t.Fatalf("models = %q and %q", modelOf(usage.models[0]), modelOf(usage.models[1]))
	}
}

func TestSessionsOpenOnlyTheLatestFolderWhenTheListFirstShows(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageSessions)
	if len(m.sessions.open) != 1 || m.sessions.open[testHome+"/work/atlas"] == nil {
		t.Fatalf("open folders = %v, want only the latest", m.sessions.open)
	}
	// With no folder to read the first row is the folder of no directory, which has nothing to open.
	source = newFakeSource()
	source.sessions = []agents.RecordedSession{testSession("a-4")}
	m, _ = startedModel(t, source, PageSessions)
	if len(m.sessions.open) != 0 {
		t.Fatalf("open folders = %v, want none for sessions that ran in no directory", m.sessions.open)
	}
}

// manySessions are n sessions in n folders, newest first, and so n folders for the list.
func manySessions(n int) []agents.RecordedSession {
	var sessions []agents.RecordedSession
	for i := 0; i < n; i++ {
		sessions = append(sessions, agents.RecordedSession{
			Agent: alphaKey, SessionID: fmt.Sprintf("s-%03d", i), PluginID: testPlugin, AgentID: "alpha",
			Cwd: fmt.Sprintf("%s/folder-%03d", testHome, i), Title: fmt.Sprintf("Session %d", i), UpdatedAtMs: ago(time.Duration(i+1) * time.Minute),
		})
	}
	return sessions
}

func TestSessionsFoldersShowAHundredAtATime(t *testing.T) {
	source := newFakeSource()
	source.sessions = manySessions(230)
	m, _ := startedModel(t, source, PageSessions)
	s := &m.sessions
	if len(s.folders) != 230 || len(s.shownFolders()) != foldersPage {
		t.Fatalf("%d folders, %d shown, want 230 and %d", len(s.folders), len(s.shownFolders()), foldersPage)
	}
	if foldersPage != 100 || folderPage != 100 {
		t.Fatalf("pages are %d folders and %d sessions, want a hundred of each", foldersPage, folderPage)
	}
	m.showMoreFolders()
	if len(s.shownFolders()) != 200 {
		t.Fatalf("%d folders after more, want 200", len(s.shownFolders()))
	}
	m.showMoreFolders()
	if len(s.shownFolders()) != 230 {
		t.Fatalf("%d folders after more again, want all 230", len(s.shownFolders()))
	}
	m.showAgent(betaKey)
	settle(t, m)
	if s.folderLimit != 0 {
		t.Fatalf("another agent kept the folder limit %d", s.folderLimit)
	}
}

func TestSessionsFolderReadsAHundredSessionsAtATime(t *testing.T) {
	source := newFakeSource()
	for i := 0; i < 230; i++ {
		source.sessions = append(source.sessions, agents.RecordedSession{
			Agent: alphaKey, SessionID: fmt.Sprintf("s-%03d", i), PluginID: testPlugin, AgentID: "alpha",
			Cwd: testHome + "/big", Title: "Session", UpdatedAtMs: ago(time.Duration(i+1) * time.Minute),
		})
	}
	m, _ := startedModel(t, source, PageSessions)
	big := testHome + "/big"
	folder := m.sessions.open[big]
	if folder == nil || len(folder.sessions) != folderPage || folder.total != 230 {
		t.Fatalf("folder = %+v, want the first %d of 230", folder, folderPage)
	}
	m.loadFolder(big, true)
	settle(t, m)
	m.loadFolder(big, true)
	settle(t, m)
	if len(folder.sessions) != 230 {
		t.Fatalf("%d sessions after two more pages, want all 230", len(folder.sessions))
	}
	if last := source.listQueries[len(source.listQueries)-1]; last.Offset != 200 || last.Limit != folderPage {
		t.Fatalf("last page query = %+v", last)
	}
}

func TestSessionsSearchWaitsForTwoLetters(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageSessions)
	for _, text := range []string{"a", " b ", ""} {
		m.sessions.query = text
		m.searchNow()
		settle(t, m)
		if len(source.searchQueries) != 0 || m.sessions.searched != "" {
			t.Fatalf("%q searched: %+v", text, source.searchQueries)
		}
	}
	m.sessions.query = "ab"
	m.searchNow()
	settle(t, m)
	if len(source.searchQueries) != 1 || source.searchQueries[0].Text != "ab" {
		t.Fatalf("search queries = %+v", source.searchQueries)
	}
	// Enter for the words already shown searches nothing again.
	m.searchNow()
	settle(t, m)
	if len(source.searchQueries) != 1 {
		t.Fatalf("Enter for the shown words searched again: %+v", source.searchQueries)
	}
}

func TestSessionsSearchKeepsWhereEachHitIs(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageSessions)
	withSearchHits(m)
	searchFor(m, "search index")
	settle(t, m)

	s := &m.sessions
	if len(s.found) != 3 || len(s.hits) != 3 {
		t.Fatalf("found %d sessions with %d hits", len(s.found), len(s.hits))
	}
	// Each session keeps the range of its hit, which the conversation opens at.
	for _, id := range []string{"a-1", "a-2", "b-1"} {
		session := testSession(id)
		hit, ok := s.hits[sessionRef{session.Agent, id}]
		if !ok || hit.Range != (agents.ByteRange{Start: 1200, End: 2400}) || hit.Path != session.Path {
			t.Errorf("hit of %s = %+v, %v", id, hit, ok)
		}
	}
	// One search is one call to Core: the page reads nothing else of the hits.
	if len(source.searchQueries) != 1 || len(log.failures) != 0 {
		t.Fatalf("searches = %+v, failures = %v", source.searchQueries, log.failures)
	}
}

func TestSessionsSearchOfOtherAgentsIsAnAdditionToTheResults(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageSessions)
	withSearchHits(m)
	m.showAgent(alphaKey)
	settle(t, m)
	source.mu.Lock()
	source.searchHook = func(_ context.Context, query agents.SearchQuery) error {
		if query.Limit == otherAgentsShown {
			return &core.Error{Command: "agentSessions.search", Code: core.CodeProcessFailed, Message: "private detail"}
		}
		return nil
	}
	source.mu.Unlock()
	searchFor(m, "search index")
	settle(t, m)
	s := &m.sessions
	// The agent's own sessions are listed without the area of the others; the page shows no error,
	// and the host's log gets the failure by its code alone.
	if len(s.found) != 2 || len(s.elsewhere) != 0 || s.search.err != "" {
		t.Fatalf("found %d, elsewhere %d, error %q", len(s.found), len(s.elsewhere), s.search.err)
	}
	if len(log.failures) != 1 || log.failures[0] != [2]string{"agentSessions.search", string(core.CodeProcessFailed)} {
		t.Fatalf("logged failures = %v", log.failures)
	}
}

func TestSessionsSearchLooksInTheOtherAgentsWhenOneIsShown(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageSessions)
	withSearchHits(m)

	// Every agent shown: nothing is elsewhere.
	searchFor(m, "search index")
	settle(t, m)
	if len(source.searchQueries) != 1 || len(m.sessions.elsewhere) != 0 {
		t.Fatalf("searches = %+v, elsewhere %d", source.searchQueries, len(m.sessions.elsewhere))
	}

	m.clearSearch()
	m.showAgent(alphaKey)
	settle(t, m)
	source.searchQueries = nil
	searchFor(m, "search index")
	settle(t, m)
	want := []agents.SearchQuery{
		{Text: "search index", Agents: []string{alphaKey}, Limit: sessionsSearched, Snippets: true},
		{Text: "search index", Agents: []string{betaKey}, Limit: otherAgentsShown, Snippets: true},
	}
	if !reflect.DeepEqual(source.searchQueries, want) {
		t.Fatalf("searches = %+v, want %+v", source.searchQueries, want)
	}
	s := &m.sessions
	if len(s.found) != 2 || s.found[0].Agent != alphaKey || s.found[1].Agent != alphaKey {
		t.Fatalf("found = %+v", s.found)
	}
	if len(s.elsewhere) != 1 || s.elsewhere[0].session.SessionID != "b-1" || s.elsewhere[0].hit.Path != testSession("b-1").Path {
		t.Fatalf("elsewhere = %+v", s.elsewhere)
	}

	// Taking the search back drops what it found elsewhere, and so does a new search.
	m.clearSearch()
	if s.elsewhere != nil || s.hits != nil {
		t.Fatalf("a cleared search left %v, %v", s.elsewhere, s.hits)
	}
}

func TestSessionsSearchLeavesOutAgentsNotAllowedToBeRead(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageSessions)
	withSearchHits(m)
	withoutConsent(m, betaKey)
	m.showAgent(alphaKey)
	settle(t, m)
	source.searchQueries = nil
	searchFor(m, "search index")
	settle(t, m)
	if len(source.searchQueries) != 1 || len(m.sessions.elsewhere) != 0 {
		t.Fatalf("searches = %+v, elsewhere %d: an agent the user did not allow was searched", source.searchQueries, len(m.sessions.elsewhere))
	}
}

func TestSessionsSearchAnswersOfAnOlderSearchAreDropped(t *testing.T) {
	source := newFakeSource()
	// The window's wake-up is what the test waits on, so it never has to guess how long to wait.
	woke := make(chan struct{}, 1)
	m := newModel(testOptions(source, &hostLog{}), PageSessions, func() {
		select {
		case woke <- struct{}{}:
		default:
		}
	})
	gate := make(chan struct{})
	released := false
	release := func() {
		if !released {
			released = true
			close(gate)
		}
	}
	t.Cleanup(func() {
		release()
		m.close()
		m.running.Wait()
	})
	m.start()
	settle(t, m)
	withSearchHits(m)
	m.showAgent(alphaKey)
	settle(t, m)
	// The search of the other agents is held open: it is the one that answers last.
	source.mu.Lock()
	source.searchHook = func(ctx context.Context, query agents.SearchQuery) error {
		if query.Limit == otherAgentsShown {
			select {
			case <-gate:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	}
	source.mu.Unlock()

	searchFor(m, "search index")
	// The agent's own results are listed while the other agents' search is still running.
	timeout := time.After(5 * time.Second)
	for len(m.sessions.found) != 2 {
		select {
		case <-woke:
			m.drain()
		case <-timeout:
			t.Fatal("the search's results did not arrive within 5s")
		}
	}
	// The next search replaces them, and the first one's search of the others ends only now.
	m.clearSearch()
	release()
	settle(t, m)
	s := &m.sessions
	if s.elsewhere != nil || s.searched != "" || len(s.found) != 0 {
		t.Fatalf("an older search left elsewhere %v and %d found for %q", s.elsewhere, len(s.found), s.searched)
	}
}

func TestSessionsViewRevealAndSettingsAskTheHost(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageSessions)
	session, hit := testSession("a-1"), hitIn("a-1")

	m.view(session, nil)
	m.view(session, &hit)
	if len(log.views) != 2 || log.views[0].Session.SessionID != "a-1" || log.views[0].Hit != nil ||
		log.views[1].Hit == nil || log.views[1].Hit.Range != hit.Range {
		t.Fatalf("views = %+v", log.views)
	}
	m.revealSession(session.Path)
	m.revealSession("")
	m.openSessionSettings()
	settle(t, m)
	if !reflect.DeepEqual(log.revealed, []string{session.Path}) || log.settings != 1 {
		t.Fatalf("revealed %v, settings opened %d times", log.revealed, log.settings)
	}
	wantActions(t, log, "aiWindow.sessions.view", "aiWindow.sessions.viewHit", "aiWindow.sessions.reveal", "aiWindow.sessions.openSettings")

	// A host that cannot do these is asked for nothing, and a reveal that failed goes to the log by its code.
	m.opts.View, m.opts.OpenSessionSettings = nil, nil
	m.view(session, nil)
	m.openSessionSettings()
	m.opts.Reveal = func(string) error { return errors.New("no file manager") }
	m.revealSession(session.Path)
	settle(t, m)
	if len(log.views) != 2 || log.settings != 1 || len(log.failures) != 1 || log.failures[0] != [2]string{"aiWindow.reveal", "unknown"} {
		t.Fatalf("views %d, settings %d, failures %v", len(log.views), log.settings, log.failures)
	}
}

func TestSessionsAskForConsentOfAgentsNotYetAllowed(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageSessions)
	if len(m.consentAgents()) != 0 {
		t.Fatalf("agents waiting for consent = %+v, want none", m.consentAgents())
	}
	withoutConsent(m, betaKey)
	waiting := m.consentAgents()
	if len(waiting) != 1 || waiting[0].Key != betaKey || !m.readable() {
		t.Fatalf("waiting = %+v, readable %v", waiting, m.readable())
	}
	// Showing one agent asks only for that agent.
	m.sessions.agent = alphaKey
	if len(m.consentAgents()) != 0 {
		t.Fatalf("Alpha is shown and %+v waits", m.consentAgents())
	}
	m.sessions.agent = betaKey
	if len(m.consentAgents()) != 1 || m.readable() {
		t.Fatalf("Beta is shown: waiting %+v, readable %v", m.consentAgents(), m.readable())
	}
	// An agent whose plugin does not read sessions is never asked for.
	m.opts.Agents = func() []Agent {
		list := testAgents()
		list[1].MayReadSessions = false
		return list
	}
	if len(m.consentAgents()) != 0 {
		t.Fatalf("an agent whose plugin reads no sessions waits: %+v", m.consentAgents())
	}
}

// clickLabeled clicks the control the last frame labels label.
func clickLabeled(t *testing.T, driver *app.Driver, label string) {
	t.Helper()
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == label {
			if err := driver.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatalf("no control labeled %q", label)
}

func TestSessionsSearchFieldEnterSearchesAndEscapeClears(t *testing.T) {
	w, driver, _ := paintedWindow(t, PageSessions)
	m := w.model
	source := m.opts.Source.(*fakeSource)
	label := i18n.Shared(i18n.English, "desktop.aiWindow.sessions.search")

	// The words are typed and Enter searches at once, without the delay.
	clickLabeled(t, driver, label)
	if err := driver.Type("release"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	settle(t, m)
	paint(t, driver)
	if m.sessions.searched != "release" || len(source.searchQueries) != 1 {
		t.Fatalf("searched %q after Enter (%d searches)", m.sessions.searched, len(source.searchQueries))
	}

	// Escape empties the field and shows the folders again.
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	settle(t, m)
	paint(t, driver)
	if m.sessions.query != "" || m.sessions.searched != "" {
		t.Fatalf("after Escape the field holds %q and the results are for %q", m.sessions.query, m.sessions.searched)
	}
}

func TestSessionsFoundSessionsOpenTheConversationAtTheirHit(t *testing.T) {
	w, driver, log := paintedWindow(t, PageSessions)
	m := w.model
	withSearchHits(m)
	m.showAgent(alphaKey)
	settle(t, m)
	searchFor(m, "search index")
	settle(t, m)
	paint(t, driver)
	if !paints(driver, "Other Agents") {
		t.Fatal("the area of the other agents is not painted")
	}

	// The details of a session a search found open its conversation at where the words are.
	m.toggleDetail(testSession("a-2"))
	paint(t, driver)
	clickLabeled(t, driver, i18n.Shared(i18n.English, "desktop.aiWindow.sessions.view"))
	if len(log.views) != 1 || log.views[0].Session.SessionID != "a-2" || log.views[0].Hit == nil || log.views[0].Hit.SessionID != "a-2" {
		t.Fatalf("views = %+v, want the conversation of a-2 at its hit", log.views)
	}

	// A session of another agent opens at its hit too, with a click on its row.
	paint(t, driver)
	other := m.sessions.elsewhere[0]
	clickLabeled(t, driver, other.session.Title)
	if len(log.views) != 2 || log.views[1].Session.SessionID != "b-1" || log.views[1].Hit == nil || log.views[1].Hit.Path != other.hit.Path {
		t.Fatalf("views = %+v, want the conversation of b-1 at its hit", log.views)
	}

	// Once the search is taken back the same details open the conversation from its start.
	m.clearSearch()
	settle(t, m)
	paint(t, driver)
	clickLabeled(t, driver, i18n.Shared(i18n.English, "desktop.aiWindow.sessions.view"))
	if len(log.views) != 3 || log.views[2].Session.SessionID != "a-2" || log.views[2].Hit != nil {
		t.Fatalf("views = %+v, want the conversation of a-2 from its start", log.views)
	}
}

func TestSessionsDetailsShowModelsFileAndOpenTheConversation(t *testing.T) {
	w, driver, log := paintedWindow(t, PageSessions)
	m := w.model
	session := testSession("a-1")
	m.toggleDetail(session)
	settle(t, m) // the panel reads the session's subagents before it holds still
	paint(t, driver)
	for _, want := range []string{
		i18n.Shared(i18n.English, "desktop.aiWindow.sessions.detailModels"),
		"test-model-large",
		i18n.Shared(i18n.English, "desktop.aiWindow.sessions.detailFile"),
		"~/.records/alpha/a-1.jsonl",
		byteSize(session.ReadBytes),
		i18n.Shared(i18n.English, "desktop.aiWindow.usage.toolUses"),
	} {
		if !paints(driver, want) {
			t.Errorf("the details do not show %q", want)
		}
	}
	clickLabeled(t, driver, "~/.records/alpha/a-1.jsonl")
	settle(t, m)
	clickLabeled(t, driver, i18n.Shared(i18n.English, "desktop.aiWindow.sessions.view"))
	settle(t, m)
	if !reflect.DeepEqual(log.revealed, []string{session.Path}) {
		t.Fatalf("revealed %v, want the session's file", log.revealed)
	}
	if len(log.views) != 1 || log.views[0].Session.SessionID != "a-1" || log.views[0].Hit != nil {
		t.Fatalf("views = %+v", log.views)
	}

	// A host with neither shows neither.
	m.opts.View, m.opts.Reveal = nil, nil
	paint(t, driver)
	if paints(driver, i18n.Shared(i18n.English, "desktop.aiWindow.sessions.view")) {
		t.Error("the View Session button shows without a host to ask")
	}
}

func TestSessionsFolderMenuCopiesAndRevealsThePath(t *testing.T) {
	w, driver, log := paintedWindow(t, PageSessions)
	m := w.model
	atlas := testHome + "/work/atlas"
	actions := i18n.Shared(i18n.English, "desktop.aiWindow.sessions.folderActions")

	// The button of every folder is declared, even where it is not shown; the first is atlas's.
	paint(t, driver)
	clickLabeled(t, driver, actions)
	paint(t, driver)
	if !m.sessions.menuOpen || m.sessions.menu != atlas {
		t.Fatalf("menu open %v for %q, want the first folder's", m.sessions.menuOpen, m.sessions.menu)
	}
	clickLabeled(t, driver, i18n.Shared(i18n.English, "desktop.aiWindow.sessions.copyPath"))
	settle(t, m)
	if m.sessions.menuOpen || !reflect.DeepEqual(log.copied, []string{atlas}) {
		t.Fatalf("menu open %v, copied %v", m.sessions.menuOpen, log.copied)
	}
	paint(t, driver)
	clickLabeled(t, driver, actions)
	paint(t, driver)
	clickLabeled(t, driver, w.revealLabel())
	settle(t, m)
	if !reflect.DeepEqual(log.revealed, []string{atlas}) {
		t.Fatalf("revealed %v, want %s", log.revealed, atlas)
	}
	// Only a folder with a directory has a menu, and a search's results have none.
	if m.sessions.folders[3].cwd != "" {
		t.Fatalf("folders = %+v", m.sessions.folders)
	}
}

func TestSessionsConsentCardOffersTheSettingsPage(t *testing.T) {
	w, driver, log := paintedWindow(t, PageSessions)
	m := w.model
	withoutConsent(m, betaKey)
	paint(t, driver)
	if !paints(driver, i18n.Shared(i18n.English, "desktop.aiWindow.sessions.consentTitleMore")) || !paints(driver, "Beta Agent") {
		t.Fatal("the card for agents still waiting is not shown over a list that has sessions")
	}
	clickLabeled(t, driver, i18n.Shared(i18n.English, "desktop.agents.history.openSettings"))
	if log.settings != 1 {
		t.Fatalf("settings opened %d times", log.settings)
	}

	// Nothing readable yet: the card is the page's answer, and the list is not called empty.
	source := m.opts.Source.(*fakeSource)
	source.mu.Lock()
	source.sessions = nil
	source.mu.Unlock()
	withoutConsent(m, alphaKey, betaKey)
	m.refresh()
	settle(t, m)
	paint(t, driver)
	if !paints(driver, i18n.Shared(i18n.English, "desktop.aiWindow.sessions.consentTitle")) || paints(driver, i18n.Shared(i18n.English, "desktop.aiWindow.sessions.emptyTitle")) {
		t.Fatal("with no agent allowed the page does not ask for consent, or calls the list empty")
	}

	// A host that cannot open settings leaves the explanation alone.
	m.opts.OpenSessionSettings = nil
	paint(t, driver)
	if paints(driver, i18n.Shared(i18n.English, "desktop.agents.history.openSettings")) {
		t.Fatal("the settings button shows without a host to open them")
	}
}

func TestSessionsRowsGiveUpRoomInANarrowWindow(t *testing.T) {
	w, driver, _ := paintedWindow(t, PageSessions)
	m := w.model
	// The row's second line of tokens ("in · out · cached") shows while the list is wider than 700.
	inLine := func() bool {
		for _, painted := range driver.Snapshot().Texts {
			if strings.Contains(painted.Value, " in · ") && strings.Contains(painted.Value, " out · ") {
				return true
			}
		}
		return false
	}
	if err := driver.Resize(1180, 760); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	if !inLine() {
		t.Fatal("a wide list does not show each session's tokens")
	}
	// 900 is the window's narrowest: 900 less the sidebar and the padding leaves a list of 628.
	if err := driver.Resize(windowMinWidth, 760); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	paint(t, driver)
	if inLine() {
		t.Fatal("a list narrower than 700 still shows each session's tokens")
	}
	if m.sessions.err != "" {
		t.Fatal(m.sessions.err)
	}
}

func TestSessionsFolderTimesLineUpWhetherOrNotTheFolderHasAMenu(t *testing.T) {
	_, driver, _ := paintedWindow(t, PageSessions)
	paint(t, driver)
	// The "tools" folder has a path and so a menu button; the folder without one keeps the
	// button's room, so the two times end on the same line.
	right := func(value string) float32 {
		for index, painted := range driver.Snapshot().Texts {
			if painted.Value == value {
				return painted.Bounds.X + driver.Snapshot().TextWidths[index]
			}
		}
		t.Fatalf("%q is not painted", value)
		return 0
	}
	withMenu := right("4 days ago")
	without := right("9 days ago")
	if diff := withMenu - without; diff > 1 || diff < -1 {
		t.Fatalf("the times end at %.1f and %.1f, want them on one line", withMenu, without)
	}
}

// Core may find one session more than once, in the agent shown and in the others: each hit is its
// own row, and the page still paints.
func TestSessionsRowsOfRepeatedDataAllPaint(t *testing.T) {
	w, driver, _ := paintedWindow(t, PageSessions)
	m := w.model
	source := m.opts.Source.(*fakeSource)
	source.mu.Lock()
	source.found = []agents.FoundSession{
		{Session: testSession("a-1"), Hit: hitIn("a-1")},
		{Session: testSession("b-1"), Hit: hitIn("b-1")},
		{Session: testSession("b-1"), Hit: hitIn("b-1")},
	}
	source.mu.Unlock()
	m.showAgent(alphaKey)
	settle(t, m)
	searchFor(m, "search index")
	settle(t, m)
	if len(m.sessions.elsewhere) != 2 {
		t.Fatalf("elsewhere = %d rows, want the session found twice as two", len(m.sessions.elsewhere))
	}
	paint(t, driver)
	title := testSession("b-1").Title
	shown := 0
	for _, painted := range driver.Snapshot().Texts {
		if painted.Value == title {
			shown++
		}
	}
	if shown != 2 {
		t.Fatalf("the session found twice painted %d times, want both rows", shown)
	}
}

func TestSessionsOtherFoldersGoUnderTheProjectsFolded(t *testing.T) {
	source := newFakeSource()
	source.sessions = append(testSessions(), otherFolderSessions()...)
	m, _ := startedModel(t, source, PageSessions)
	s := &m.sessions
	var projects, others []string
	for _, folder := range s.projects {
		projects = append(projects, folder.cwd)
	}
	for _, folder := range s.others {
		others = append(others, folder.category+" "+folder.cwd)
	}
	wantProjects := []string{testHome + "/work/atlas", testHome + "/work/beacon", "/srv/shared/tools", ""}
	wantOthers := []string{
		"hidden " + testHome + "/.alpha/worktrees/atlas-fix",
		"temporary /tmp/scratch-41",
		"temporary /private/var/folders/x1/T/eval-7",
		"root /",
	}
	if !reflect.DeepEqual(projects, wantProjects) || !reflect.DeepEqual(others, wantOthers) {
		t.Fatalf("projects %q, others %q; want %q and %q", projects, others, wantProjects, wantOthers)
	}
	if len(s.folders) != len(projects)+len(others) {
		t.Fatalf("%d folders, want the %d projects and others", len(s.folders), len(projects)+len(others))
	}
	// The worktree holds the latest session, but the folder that opens by itself is the latest
	// project's, and the other folders stay folded.
	if _, open := s.open[testHome+"/work/atlas"]; !open || len(s.open) != 1 || s.othersOpen {
		t.Fatalf("open folders %v, others open %v; want only atlas, others folded", s.open, s.othersOpen)
	}
	m.toggleOthers()
	if !s.othersOpen || len(s.shownOthers()) != 4 {
		t.Fatalf("others open %v with %d shown, want open with all 4", s.othersOpen, len(s.shownOthers()))
	}
	// Another agent keeps the user's choice, and its own folders are split again.
	m.showAgent(betaKey)
	settle(t, m)
	if !s.othersOpen || len(s.projects) != 1 || len(s.others) != 1 || s.others[0].category != agents.FolderTemporary {
		t.Fatalf("after another agent: others open %v, projects %+v, others %+v", s.othersOpen, s.projects, s.others)
	}
	// A search tags the folders the list knows are not projects.
	found := foundFolders([]agents.RecordedSession{source.sessions[len(source.sessions)-2], testSession("b-1")}, s.folderCategory)
	if len(found) != 2 || found[0].category != agents.FolderTemporary || found[1].category != "" {
		t.Fatalf("found folders %+v", found)
	}
}

func TestSessionsOtherFoldersShowAHundredAtATime(t *testing.T) {
	source := newFakeSource()
	sessions := manySessions(130)
	for i := range sessions {
		sessions[i].Cwd = fmt.Sprintf("/tmp/run-%03d", i)
	}
	source.sessions = append(sessions, testSession("a-1"))
	m, _ := startedModel(t, source, PageSessions)
	s := &m.sessions
	if len(s.projects) != 1 || len(s.others) != 130 || len(s.shownOthers()) != foldersPage {
		t.Fatalf("%d projects, %d others with %d shown", len(s.projects), len(s.others), len(s.shownOthers()))
	}
	m.showMoreOthers()
	if len(s.shownOthers()) != 130 || len(s.shownFolders()) != 1 {
		t.Fatalf("%d others shown after more, %d projects", len(s.shownOthers()), len(s.shownFolders()))
	}
	// The one project opens by itself, though most of the other folders are newer.
	if _, open := s.open[testHome+"/work/atlas"]; !open || len(s.open) != 1 {
		t.Fatalf("open folders %v, want only the one project", s.open)
	}
}
