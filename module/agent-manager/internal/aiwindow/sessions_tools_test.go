package aiwindow

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// resumeQuery is one agentSessions.resume the fake answered.
type resumeQuery struct{ agent, sessionID, toolPath string }

// ResumeCommand answers as Core does for the synthetic agents: Alpha's plugin declares
// "--resume ${sessionID}", the others declare no resume arguments.
func (f *fakeSource) ResumeCommand(_ context.Context, agent, sessionID, toolPath string) (agents.ResumeCommand, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resumeQueries = append(f.resumeQueries, resumeQuery{agent, sessionID, toolPath})
	if err := f.failure("ResumeCommand"); err != nil {
		return agents.ResumeCommand{}, err
	}
	if agent != alphaKey {
		return agents.ResumeCommand{}, refusal("agentSessions.noResume")
	}
	command := agents.ResumeCommand{
		PluginID: testPlugin, AgentID: "alpha", SessionID: sessionID, Executable: toolPath,
		Arguments: []string{"--resume", sessionID}, Shell: "posix",
	}
	line := toolPath + " --resume " + sessionID
	for _, session := range f.sessions {
		if session.Agent == agent && session.SessionID == sessionID && session.Cwd != "" {
			command.Cwd = session.Cwd
			line = "cd " + session.Cwd + " && " + line
		}
	}
	command.CommandLine = line
	return command, nil
}

// Export answers a short Markdown file made of the labels it was given, or what the test set.
func (f *fakeSource) Export(_ context.Context, query agents.ExportQuery) (agents.Exported, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.exportQueries = append(f.exportQueries, query)
	if err := f.failure("Export"); err != nil {
		return agents.Exported{}, err
	}
	if f.exported != nil {
		return *f.exported, nil
	}
	markdown := "# " + query.SessionID + "\n\n- " + query.Labels.Agent + ": " + query.Agent + "\n\n## " + query.Labels.User + "\n\nhello\n"
	return agents.Exported{Markdown: markdown, Messages: 1}, nil
}

// Opening a session's panel asks Core for the command that continues it in a terminal, with the
// CLI the host finds; an agent whose plugin declares no resume arguments shows none, and nothing
// is logged for it.
func TestSessionsPanelShowsTheTerminalCommand(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageSessions)
	m.opts.CLIs = newFakeCLIs()

	a1 := sessionOf(t, "a-1")
	m.toggleDetail(a1)
	settle(t, m)
	want := []resumeQuery{{alphaKey, "a-1", cliPath("alpha")}}
	if !reflect.DeepEqual(source.resumeQueries, want) {
		t.Fatalf("resume queries = %+v, want %+v", source.resumeQueries, want)
	}
	command := m.sessions.command
	if command.ref != (sessionRef{alphaKey, "a-1"}) || command.loading ||
		command.line != "cd "+testHome+"/work/atlas && "+cliPath("alpha")+" --resume a-1" {
		t.Fatalf("command = %+v", command)
	}

	// Beta's plugin declares no resume arguments: Core refuses, and the panel shows no line.
	m.toggleDetail(sessionOf(t, "b-1"))
	settle(t, m)
	if m.sessions.command.line != "" || m.sessions.command.loading {
		t.Fatalf("beta's command = %+v", m.sessions.command)
	}
	if len(log.failures) != 0 {
		t.Fatalf("an agent without resume arguments logged %v", log.failures)
	}

	// Closing the panel forgets the command; a failure Core did not expect is logged by its code.
	m.toggleDetail(sessionOf(t, "b-1"))
	if m.sessions.command.line != "" || m.sessions.detail != nil {
		t.Fatalf("after closing: %+v", m.sessions.command)
	}
	source.mu.Lock()
	source.fail["ResumeCommand"] = refusal("agentSessions.unknownSession")
	source.mu.Unlock()
	m.toggleDetail(a1)
	settle(t, m)
	if m.sessions.command.line != "" || len(log.failures) != 1 || log.failures[0] != [2]string{"agentSessions.resume", "agentSessions.unknownSession"} {
		t.Fatalf("failed command = %+v, failures %v", m.sessions.command, log.failures)
	}
}

// An agent the user did not allow to run, or whose plugin names no tool, has no command, and Core
// is not asked.
func TestSessionsPanelAsksNoCommandForAnAgentThatMayNotRun(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageSessions)
	m.opts.CLIs = newFakeCLIs()
	m.opts.Agents = func() []Agent {
		list := testAgents()
		for i := range list {
			list[i].MayRun = false
		}
		return list
	}
	m.toggleDetail(sessionOf(t, "a-1"))
	settle(t, m)
	if len(source.resumeQueries) != 0 || m.sessions.command.loading {
		t.Fatalf("asked %+v for an agent that may not run", source.resumeQueries)
	}
}

// Exporting saves the Markdown Core makes, with the words of the file in the interface language,
// at the path the user chose; a canceled panel writes nothing and a changed file writes nothing.
func TestSessionsExportSavesTheMarkdown(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageSessions)
	m.opts.Language = func() i18n.Language { return i18n.Chinese }
	dir := t.TempDir()
	path := filepath.Join(dir, "session.md")
	var suggested []string
	m.opts.SaveFile = func(_, name string) (string, error) {
		suggested = append(suggested, name)
		return path, nil
	}

	session := sessionOf(t, "a-1")
	m.exportSession(session)
	settle(t, m)
	if len(source.exportQueries) != 1 {
		t.Fatalf("export queries = %+v", source.exportQueries)
	}
	query := source.exportQueries[0]
	if query.Agent != alphaKey || query.SessionID != "a-1" || query.MaxBytes != exportMaxBytes || query.Keep != "" ||
		query.Labels != exportLabels(i18n.Chinese) || query.Labels.User != "用户" {
		t.Fatalf("export query = %+v", query)
	}
	// Every label is set, as Core requires all thirteen.
	labels := reflect.ValueOf(query.Labels)
	for i := range labels.NumField() {
		if text := labels.Field(i).String(); text == "" || strings.HasPrefix(text, "desktop.") {
			t.Fatalf("label %s = %q", labels.Type().Field(i).Name, text)
		}
	}
	written, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(written), "## 用户") {
		t.Fatalf("file = %q, %v", written, err)
	}
	if !reflect.DeepEqual(suggested, []string{"lithe-alpha-a-1.md"}) || m.sessions.export.running {
		t.Fatalf("suggested %v, running %v", suggested, m.sessions.export.running)
	}
	wantActions(t, log, "aiWindow.sessions.export")

	// A file that changed while Core read it writes nothing over what is there.
	source.mu.Lock()
	source.exported = &agents.Exported{Changed: true}
	source.mu.Unlock()
	m.exportSession(session)
	settle(t, m)
	if again, _ := os.ReadFile(path); string(again) != string(written) || len(log.failures) != 0 {
		t.Fatalf("a changed export wrote %q, failures %v", again, log.failures)
	}

	// A canceled save panel asks Core for nothing.
	m.opts.SaveFile = func(string, string) (string, error) { return "", nil }
	m.exportSession(session)
	settle(t, m)
	if len(source.exportQueries) != 2 || m.sessions.export.running {
		t.Fatalf("a canceled export asked %d times", len(source.exportQueries))
	}

	// A refusal is logged by its code alone.
	m.opts.SaveFile = func(string, string) (string, error) { return path, nil }
	source.mu.Lock()
	source.exported = nil
	source.fail["Export"] = refusal("agentSessions.unknownSession")
	source.mu.Unlock()
	m.exportSession(session)
	settle(t, m)
	if len(log.failures) != 1 || log.failures[0] != [2]string{"aiWindow.sessions.export", "agentSessions.unknownSession"} {
		t.Fatalf("failures = %v", log.failures)
	}
}

// A file that cannot be written leaves nothing behind, and a file already there keeps its mode.
func TestWriteTextFileIsWholeOrNothing(t *testing.T) {
	dir := t.TempDir()
	if err := writeTextFile(filepath.Join(dir, "missing", "a.md"), "x"); err == nil {
		t.Fatal("a file in a missing folder was written")
	}
	path := filepath.Join(dir, "a.md")
	if err := os.WriteFile(path, []byte("old"), 0o640); err != nil {
		t.Fatal(err)
	}
	// Windows reports its own permission bits rather than 0640, so compare with what it reports.
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeTextFile(path, "new"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if text, _ := os.ReadFile(path); err != nil || string(text) != "new" || info.Mode().Perm() != before.Mode().Perm() {
		t.Fatalf("file %q, mode %v (was %v), %v", text, info.Mode(), before.Mode(), err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("left %d files", len(entries))
	}
}

func TestExportFileNameKeepsOnlySafeCharacters(t *testing.T) {
	for session, want := range map[agents.RecordedSession]string{
		{AgentID: "codex", SessionID: "019a2b3c-4d5e-6f70-8192-a3b4c5d6e7f8"}: "lithe-codex-019a2b3c-4d5.md",
		{AgentID: "x/../y", SessionID: "a b"}:                                 "lithe-x..y-ab.md",
		{AgentID: "", SessionID: "///"}:                                       "lithe-session.md",
	} {
		if got := exportFileName(session); got != want {
			t.Errorf("exportFileName(%q, %q) = %q, want %q", session.AgentID, session.SessionID, got, want)
		}
	}
}

// A search asks Core for snippets, and the parts of a snippet are cut at its marked words; marks
// that would cut a character or go back are left out.
func TestSessionsSearchShowsSnippetsWithTheWordsMarked(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageSessions)
	withSearchHits(m)
	searchFor(m, "search index")
	settle(t, m)
	if len(source.searchQueries) == 0 || !source.searchQueries[len(source.searchQueries)-1].Snippets {
		t.Fatalf("search queries = %+v", source.searchQueries)
	}
	hit := m.sessions.hits[sessionRef{alphaKey, "a-1"}]
	parts := snippetParts(hit.Snippet, hit.SnippetMatches)
	var marked []string
	for _, part := range parts {
		if part.match {
			marked = append(marked, part.text)
		}
	}
	if !reflect.DeepEqual(marked, []string{"search", "index"}) {
		t.Fatalf("marked = %q", marked)
	}

	for name, test := range map[string]struct {
		snippet string
		matches [][2]int
		want    []snippetPart
	}{
		"none":         {"abc", nil, []snippetPart{{text: "abc"}}},
		"whole":        {"abc", [][2]int{{0, 3}}, []snippetPart{{text: "abc", match: true}}},
		"backwards":    {"abcdef", [][2]int{{2, 4}, {1, 3}}, []snippetPart{{text: "ab"}, {text: "cd", match: true}, {text: "ef"}}},
		"past the end": {"abc", [][2]int{{1, 9}}, []snippetPart{{text: "abc"}}},
		"mid rune":     {"é", [][2]int{{1, 2}}, []snippetPart{{text: "é"}}},
		"multibyte":    {"搜索结果", [][2]int{{0, 6}}, []snippetPart{{text: "搜索", match: true}, {text: "结果"}}},
	} {
		if got := snippetParts(test.snippet, test.matches); !reflect.DeepEqual(got, test.want) {
			t.Errorf("%s: %+v, want %+v", name, got, test.want)
		}
	}
}

// A refusal of an expected kind is not a failure to log.
func TestExpectedNoCommand(t *testing.T) {
	if !expectedNoCommand(refusal("agentSessions.noResume")) || expectedNoCommand(refusal("agentSessions.unknownSession")) ||
		expectedNoCommand(errors.New("other")) {
		t.Fatal("expectedNoCommand misjudged a refusal")
	}
}

// Subagents answers the subagents of the synthetic session a-1, which the list says has two: a
// reviewer with a title whose first call is in its own file, and one the plugin names nothing for.
func (f *fakeSource) Subagents(_ context.Context, agent, sessionID string) (agents.Subagents, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.subagentQueries = append(f.subagentQueries, agent+"\x00"+sessionID)
	if err := f.failure("Subagents"); err != nil {
		return agents.Subagents{}, err
	}
	if !f.withSubagents || agent != alphaKey || sessionID != "a-1" {
		return agents.Subagents{Subagents: []agents.Subagent{}}, nil
	}
	session := testSession("a-1")
	first := agents.CallRow{
		Agent: agent, PluginID: session.PluginID, AgentID: session.AgentID, Path: testHome + "/.records/alpha/a-1/subagent-r1.jsonl",
		Cwd: session.Cwd, ReadBytes: 9_000, Generation: 41,
		Call: agents.CallRecord{Key: "r1-a", SessionID: "a-1", ThreadID: "r1", StartedAtMs: session.StartedAtMs + 60_000,
			Model: "test-model-small", Range: agents.ByteRange{Start: 300, End: 900}},
	}
	return agents.Subagents{Subagents: []agents.Subagent{
		{ThreadID: "r1", Kind: "reviewer", Title: "Check the diff of the index rebuild", StartedAtMs: first.Call.StartedAtMs,
			Usage: &agents.Summary{Calls: 2, Tokens: agents.Tokens{Input: 1500, Output: 200}}, Calls: []agents.CallRow{first}},
		{ThreadID: "t2", StartedAtMs: session.StartedAtMs + 600_000},
		{ThreadID: "r3", ParentThreadID: "r1", Kind: "explorer", Title: "List the callers of the index", StartedAtMs: session.StartedAtMs + 700_000},
		{ThreadID: "r4", Title: "Measure the search before and after", StartedAtMs: session.StartedAtMs + 800_000},
	}}, nil
}

// Subagents are read once their session unfolds; one with calls opens its conversation at the
// first. Folding drops them, a refresh reads the unfolded ones again, and a failed read keeps what
// was shown.
func TestSessionsUnfoldTheSubagents(t *testing.T) {
	source := newFakeSource()
	source.withSubagents = true
	m, log := startedModel(t, source, PageSessions)
	session, ref := sessionOf(t, "a-1"), sessionRef{alphaKey, "a-1"}
	m.toggleDetail(session)
	settle(t, m)
	if len(source.subagentQueries) != 0 {
		t.Fatalf("the details of a session asked for its subagents: %v", source.subagentQueries)
	}

	m.toggleSubagents(session)
	settle(t, m)
	var order []string
	for _, row := range m.sessions.subagents[ref].rows {
		order = append(order, strings.Repeat("-", row.Level)+row.ThreadID)
	}
	if want := []string{"r1", "-r3", "t2", "r4"}; !reflect.DeepEqual(order, want) || !reflect.DeepEqual(source.subagentQueries, []string{alphaKey + "\x00a-1"}) {
		t.Fatalf("queries %q, subagents %q, want %q", source.subagentQueries, order, want)
	}
	rows := m.sessions.subagents[ref].rows
	m.viewSubagent(rows[0].Subagent)
	if len(log.views) != 1 || log.views[0].Hit == nil || log.views[0].Hit.Path != testHome+"/.records/alpha/a-1/subagent-r1.jsonl" ||
		log.views[0].Hit.Range != (agents.ByteRange{Start: 300, End: 900}) || log.views[0].Hit.Generation != 41 {
		t.Fatalf("views = %+v", log.views)
	}
	wantActions(t, log, "aiWindow.sessions.viewSubagent")
	// A subagent without calls has nowhere to open.
	m.viewSubagent(rows[1].Subagent)
	if len(log.views) != 1 {
		t.Fatalf("a subagent without calls opened %+v", log.views)
	}

	m.reloadSessions()
	settle(t, m)
	if len(source.subagentQueries) != 2 {
		t.Fatalf("a refresh asked %q", source.subagentQueries)
	}
	source.mu.Lock()
	source.fail["Subagents"] = refusal("agentSessions.unknownSession")
	source.mu.Unlock()
	m.loadSubagents(ref)
	settle(t, m)
	if sub := m.sessions.subagents[ref]; sub.err != "agentSessions.unknownSession" || len(sub.rows) != 4 || len(log.failures) != 1 {
		t.Fatalf("failed read = %+v, failures %v", sub, log.failures)
	}

	m.toggleSubagents(session)
	if m.sessions.subagents[ref] != nil {
		t.Fatal("folding kept the subagents")
	}
}

// The chevron of a session unfolds its subagents without opening its details and moves no title:
// sessions start at one place, and so do the titles of the subagents of a level, whatever kind
// they have.
func TestSessionsSubagentsAlignByLevel(t *testing.T) {
	w, driver, _ := paintedWindow(t, PageSessions)
	source := w.model.opts.Source.(*fakeSource)
	source.mu.Lock()
	source.withSubagents = true
	source.mu.Unlock()
	// at is where a row's title starts; its folder's row shows the latest title too, further right.
	at := func(value string) float32 {
		t.Helper()
		var found []float32
		for _, text := range driver.Snapshot().Texts {
			if text.Value == value {
				found = append(found, text.Bounds.X)
			}
		}
		if len(found) == 0 {
			t.Fatalf("%q is not painted", value)
		}
		return slices.Min(found)
	}
	session, plain := at("Speed up the search index"), at("Fix the flaky watcher test")
	if session != plain {
		t.Fatalf("a session with subagents starts at %v, one without at %v", session, plain)
	}
	clickLabeled(t, driver, i18n.Shared(i18n.English, "desktop.agents.history.subagentsShow"))
	settle(t, w.model)
	paint(t, driver)
	if w.model.sessions.detail != nil {
		t.Fatal("unfolding the subagents opened the session's details")
	}
	first, last := at("Check the diff of the index rebuild"), at("Measure the search before and after")
	untitled := at(i18n.Shared(i18n.English, "desktop.aiWindow.sessions.subagentUntitled"))
	nested := at("List the callers of the index")
	if first != last || first != untitled || first <= session || nested <= first {
		t.Fatalf("session at %v, its subagents at %v, %v and %v, a nested one at %v", session, first, untitled, last, nested)
	}
}
