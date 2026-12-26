package aiwindow

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// hooksFixture is what the window reads of Core's fixture of library hooks: the portable events in
// the order agentLibrary.read gives them, and every reason a hook has in stateDetails.
type hooksFixture struct {
	PortableEvents []agents.PortableHookEvent `json:"portableEvents"`
	Reasons        []string                   `json:"reasons"`
	ReadsBack      []struct {
		Hook     agents.AgentHook     `json:"hook"`
		Portable *agents.PortableHook `json:"portable"`
	} `json:"readsBack"`
}

func readHooksFixture(t *testing.T) hooksFixture {
	t.Helper()
	data, err := os.ReadFile(contractfixture.CoreFixture("agents/library-hooks-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture hooksFixture
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	return fixture
}

// The synthetic library lists the portable events as Core's fixture does, and the window has words
// for each event and each of its matchers, which the CLIs' own names are not.
func TestPortableHookEventsAreTheContractsAndHaveWords(t *testing.T) {
	fixture := readHooksFixture(t)
	if !reflect.DeepEqual(testPortableHookEvents(), fixture.PortableEvents) {
		t.Fatalf("synthetic events %+v, Core's %+v", testPortableHookEvents(), fixture.PortableEvents)
	}
	for _, language := range []i18n.Language{i18n.English, i18n.Chinese} {
		w := &window{lang: language}
		seen := map[string]string{}
		for _, event := range fixture.PortableEvents {
			text := w.hookEventText(event.Event)
			if text == event.Event || seen[text] != "" {
				t.Fatalf("%s: event %q has no words of its own: %q", language.Code(), event.Event, text)
			}
			seen[text] = event.Event
			for _, matcher := range event.Matchers {
				if text, words := w.hookMatcherText(event.Event, matcher); !words || text == matcher {
					t.Fatalf("%s: matcher %q of %q has no words: %q", language.Code(), matcher, event.Event, text)
				}
			}
		}
		// A CLI's own event and matcher show as they are.
		if text := w.hookEventText("PostToolUse"); text != "PostToolUse" {
			t.Fatalf("%s: a CLI's event shows as %q", language.Code(), text)
		}
		if text, words := w.hookMatcherText("PostToolUse", "edit"); words || text != "edit" {
			t.Fatalf("%s: a CLI's matcher shows as %q", language.Code(), text)
		}
	}
	// What Core reads back of an agent's hook decodes into the portable event and matcher it is.
	for _, back := range fixture.ReadsBack {
		var hook agents.AgentHook
		data, _ := json.Marshal(map[string]any{"event": back.Hook.Event, "matcher": back.Hook.Matcher, "command": "x", "portable": back.Portable})
		if err := json.Unmarshal(data, &hook); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(hook.Portable, back.Portable) {
			t.Fatalf("read back %+v as %+v", back.Portable, hook.Portable)
		}
	}
}

// Every reason Core gives a hook an agent cannot take has words of its own in the window's failures,
// and a switch says the reasons a user can act on.
func TestEveryHookReasonHasWordsAndTheSwitchSaysWhy(t *testing.T) {
	fixture := readHooksFixture(t)
	source := newFakeSource()
	m, _ := startedModel(t, source, PageLibrary)
	for _, language := range []i18n.Language{i18n.English, i18n.Chinese} {
		w := &window{lang: language, model: m}
		seen := map[string]string{}
		for _, code := range fixture.Reasons {
			text := w.failureText(code)
			if text == "" || strings.Contains(text, code) || seen[text] != "" {
				t.Fatalf("%s: %s has no words of its own: %q", language.Code(), code, text)
			}
			seen[text] = code
		}

		beta, _ := m.library.libraryAgent(betaKey)
		tips := map[string]string{}
		for _, reason := range []string{"", "agentLibrary.hooksNotDeclared", "agentLibrary.unsupportedMatcher"} {
			tip, usable := w.chipTip(categoryHooks, beta, agents.ItemUnsupported, reason)
			if usable || !strings.Contains(tip, "Beta Agent") {
				t.Fatalf("%s: the switch of %q says %q, usable %v", language.Code(), reason, tip, usable)
			}
			tips[reason] = tip
		}
		if len(map[string]bool{tips[""]: true, tips["agentLibrary.hooksNotDeclared"]: true, tips["agentLibrary.unsupportedMatcher"]: true}) != 3 {
			t.Fatalf("%s: the reasons say the same: %v", language.Code(), tips)
		}
		// The reason only words a hook's switch; a server's says what it always said.
		server, _ := w.chipTip(categoryServers, beta, agents.ItemUnsupported, "agentLibrary.hooksNotDeclared")
		if plain, _ := w.chipTip(categoryServers, beta, agents.ItemUnsupported, ""); server != plain {
			t.Fatalf("%s: a server's switch took a hook's reason: %q", language.Code(), server)
		}
	}
}

// A hook of a portable event takes only that event's matchers, or none; a name and a description
// have bounds of their own; the dialog trims what it saves.
func TestHookDialogChecksAPortableEventsMatcherAndTheNamesBounds(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageLibrary)
	l := &m.library

	for _, test := range []struct{ name, description, event, matcher, want string }{
		{strings.Repeat("n", maxHookNameRunes+1), "", "turn-end", "", "desktop.aiWindow.library.problem.hookName"},
		{"Bell\a", "", "turn-end", "", "desktop.aiWindow.library.problem.hookName"},
		{"", strings.Repeat("d", maxDescriptionRune+1), "turn-end", "", "desktop.aiWindow.library.problem.description"},
		{"", "one\x00two", "turn-end", "", "desktop.aiWindow.library.problem.description"},
		{"", "", "turn-end", "shell", "desktop.aiWindow.library.problem.matcher"},
		{"", "", "after-tool", "Bash", "desktop.aiWindow.library.problem.matcher"},
		{"", "", "session-start", "edit", "desktop.aiWindow.library.problem.matcher"},
		{"", "", "turn end", "", "desktop.aiWindow.library.problem.event"},
	} {
		m.openHook("")
		d := &l.hook
		d.name, d.description, d.event, d.matcher, d.command = test.name, test.description, test.event, test.matcher, "notify"
		m.saveHook()
		if d.problem != test.want || !d.open {
			t.Fatalf("hook %+v: problem %q, want %q", test, d.problem, test.want)
		}
	}
	if len(source.saves) != 0 {
		t.Fatal("a refused hook was saved")
	}

	// The bounds count characters, not bytes; a CLI's own event takes any matcher.
	for _, d := range []hookDialog{
		{name: strings.Repeat("钩", maxHookNameRunes), description: strings.Repeat("述", maxDescriptionRune), event: "turn-end", command: "notify"},
		{event: "PostToolUse", matcher: "anything|else", command: "notify"},
		{event: "session-start", matcher: "compact", command: "notify"},
	} {
		if _, problem := d.libraryHook("hook-9", testPortableHookEvents()); problem != "" {
			t.Fatalf("hook %+v refused: %q", d, problem)
		}
	}

	m.openHook("")
	d := &l.hook
	d.name, d.description, d.event, d.matcher, d.command = "  Format edits ", "\nFormats each file an edit writes\n", " after-tool ", "edit", "make fmt"
	m.saveHook()
	settle(t, m)
	want := agents.LibraryHook{ID: "hook-2", Name: "Format edits", Description: "Formats each file an edit writes", Event: "after-tool", Matcher: "edit", Command: "make fmt"}
	if hooks := source.saves[0].library.Hooks; len(hooks) != 2 || !reflect.DeepEqual(hooks[1], want) {
		t.Fatalf("saved hooks = %+v", hooks)
	}

	// Opening it again shows its name and description.
	m.openHook("hook-2")
	if d.name != want.Name || d.description != want.Description || d.event != want.Event || d.matcher != want.Matcher {
		t.Fatalf("hook dialog = %+v", *d)
	}
}

// An edit of a hook's name or description changes nothing the agents run: the agents that run it are
// not asked to take it out, only to have it, which leaves their files as they are.
func TestEditingAHooksNameLeavesTheAgentsHookInPlace(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageLibrary)
	l := &m.library

	m.openHook("hook-1")
	l.hook.name, l.hook.description = "Format", "Formats each edit"
	m.saveHook()
	settle(t, m)
	wantChanges(t, source, appliedChange{alphaKey, agents.LibraryChange{Category: "hooks", Op: "put", ID: "hook-1"}})
	if hooks := source.saves[0].library.Hooks; len(hooks) != 1 || hooks[0].Name != "Format" || hooks[0].Description != "Formats each edit" || hooks[0].Command != "make fmt" {
		t.Fatalf("saved hooks = %+v", hooks)
	}
}

// refusingLibrarySource refuses the change to an agent of number failOn (counting from 1) with err;
// the others reach the fake. A refused change is recorded with the others.
type refusingLibrarySource struct {
	*fakeSource
	failOn int
	err    error
	calls  int
}

func (s *refusingLibrarySource) ApplyLibrary(ctx context.Context, agent string, change agents.LibraryChange) (bool, error) {
	s.mu.Lock()
	s.calls++
	refused := s.calls == s.failOn
	if refused {
		s.changes = append(s.changes, appliedChange{agent, change})
	}
	s.mu.Unlock()
	if refused {
		return false, s.err
	}
	return s.fakeSource.ApplyLibrary(ctx, agent, change)
}

// An edit that changes what a hook runs takes it out of its agents while Core still writes it as it
// was, before the save. A save that fails puts it back into each of them, and so does a removal that
// fails in a later agent; the failure shown is the edit's.
func TestAFailedEditOfAHookPutsItBackIntoItsAgents(t *testing.T) {
	put := agents.LibraryChange{Category: "hooks", Op: "put", ID: "hook-1"}

	source := newFakeSource()
	source.library.States.Hooks["hook-1"][gammaKey] = agents.ItemOn
	m, log := startedModel(t, source, PageLibrary)
	source.mu.Lock()
	source.fail["SaveLibrary"] = &core.Error{Command: "agentLibrary.save", Code: core.CodeInvalidRequest, Details: "agentLibrary.revisionChanged"}
	source.mu.Unlock()
	m.openHook("hook-1")
	m.library.hook.event = "after-tool"
	m.library.hook.matcher = "edit"
	m.saveHook()
	settle(t, m)
	wantChanges(t, source,
		appliedChange{alphaKey, removeHookChange("hook-1")},
		appliedChange{gammaKey, removeHookChange("hook-1")},
		appliedChange{alphaKey, put},
		appliedChange{gammaKey, put},
	)
	if len(source.saves) != 1 || source.saves[0].library.Hooks[0].Event != "after-tool" {
		t.Fatalf("saves = %+v", source.saves)
	}
	if want := [][2]string{{"agentLibrary.save", "agentLibrary.revisionChanged"}}; !reflect.DeepEqual(log.failures, want) {
		t.Fatalf("failures = %v, want %v", log.failures, want)
	}

	refusing := &refusingLibrarySource{fakeSource: newFakeSource(), failOn: 2, err: refusal("agentLibrary.writeFailed")}
	refusing.library.States.Hooks["hook-1"][gammaKey] = agents.ItemOn
	m, log = startedModel(t, refusing, PageLibrary)
	m.openHook("hook-1")
	m.library.hook.command = "make lint"
	m.saveHook()
	settle(t, m)
	wantChanges(t, refusing.fakeSource,
		appliedChange{alphaKey, removeHookChange("hook-1")},
		appliedChange{gammaKey, removeHookChange("hook-1")},
		appliedChange{alphaKey, put},
	)
	if len(refusing.saves) != 0 {
		t.Fatalf("the library was saved after a removal failed: %+v", refusing.saves)
	}
	if want := [][2]string{{"agentLibrary.save", "agentLibrary.writeFailed"}}; !reflect.DeepEqual(log.failures, want) {
		t.Fatalf("failures = %v, want %v", log.failures, want)
	}
}

// foundSource answers the library with the found servers and hooks Core groups, in place of the
// fake's own grouping, for each one that is not nil.
type foundSource struct {
	*fakeSource
	servers []agents.FoundServer
	hooks   []agents.FoundHook
}

func (s *foundSource) ReadLibrary(ctx context.Context, query agents.LibraryQuery) (agents.LibraryView, error) {
	view, err := s.fakeSource.ReadLibrary(ctx, query)
	if s.servers != nil {
		view.Found.MCPServers = s.servers
	}
	if s.hooks != nil {
		view.Found.Hooks = s.hooks
	}
	return view, err
}

// The hooks agents run outside the library are grouped as Core groups them: the same hook under two
// CLIs' names of its event is one group, in the library's terms; a copy the read does not list is
// left out, and a group Core cannot take in has no import.
func TestFoundHooksAreCoresGroups(t *testing.T) {
	source := &foundSource{fakeSource: newFakeSource()}
	source.library = threeAgentLibrary()
	source.hooks = []agents.FoundHook{
		{Event: "turn-end", Command: "notify-send done", Copies: []agents.FoundCopy{{Agent: betaKey, Index: 0}, {Agent: gammaKey, Index: 1}}, Importable: true},
		{Event: "Stop", Command: "gone", Copies: []agents.FoundCopy{{Agent: alphaKey, Index: 7}, {Agent: "dev.lithe.test/none", Index: 0}}, Importable: true},
		{Event: "PreToolUse", Matcher: "Bash", Command: "scripts/guard.sh", TimeoutSeconds: 10, Copies: []agents.FoundCopy{{Agent: gammaKey, Index: 0}}, Reason: "agentLibrary.libraryFull"},
	}
	m, _ := startedModel(t, source, PageLibrary)
	m.opts.Agents = threeAgentAgents
	l := &m.library

	groups := l.foundHookGroups()
	if len(groups) != 2 {
		t.Fatalf("groups = %+v", groups)
	}
	first := groups[0]
	if len(first.holders) != 2 || first.holders[0].agent.Agent != betaKey || first.holders[1].agent.Agent != gammaKey ||
		first.holders[1].at != 1 || first.holders[1].hook.Command != "notify-send done" {
		t.Fatalf("first group = %+v", first)
	}
	imported, ok := l.hookImport(first)
	if !ok || !reflect.DeepEqual(imported, agents.AgentHook{Event: "turn-end", Command: "notify-send done"}) {
		t.Fatalf("import = %+v, %v", imported, ok)
	}
	if _, ok := l.hookImport(groups[1]); ok {
		t.Fatal("a group Core cannot take in has an import")
	}

	m.bringHook(imported)
	settle(t, m)
	hooks := source.saves[0].library.Hooks
	if want := (agents.LibraryHook{ID: "hook-3", Event: "turn-end", Command: "notify-send done"}); len(hooks) != 3 || !reflect.DeepEqual(hooks[2], want) {
		t.Fatalf("brought in = %+v", hooks)
	}
}

// A hook an agent runs that Core reads back as a portable event comes into the library as that event,
// so it can be put into the agents of other CLIs.
func TestBringingInAHookOfAPortableEventKeepsTheEvent(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageLibrary)

	m.bringHooks([]agents.AgentHook{
		{Event: "PostToolUse", Matcher: "Bash", Command: "audit", Portable: &agents.PortableHook{Event: "after-tool", Matcher: "shell"}},
		{Event: "Notification", Command: "bell"},
	}, "aiWindow.library.hooks.bringIn")
	settle(t, m)
	hooks := source.saves[0].library.Hooks
	want := []agents.LibraryHook{
		{ID: "hook-2", Event: "after-tool", Matcher: "shell", Command: "audit"},
		{ID: "hook-3", Event: "Notification", Command: "bell"},
	}
	if len(hooks) != 3 || !reflect.DeepEqual(hooks[1:], want) {
		t.Fatalf("brought in = %+v", hooks)
	}
}

// The hooks stand under the event they run on, in the order a session meets the events and a CLI's
// own events after them; a row under its heading does not say the event again.
func TestHooksAreGroupedByTheEventTheyRunOn(t *testing.T) {
	var l libraryModel
	for _, hook := range []struct{ id, event string }{
		{"stop", "Stop"}, {"end-1", "turn-end"}, {"start", "session-start"}, {"after", "after-tool"},
		{"end-2", "turn-end"}, {"before", "before-tool"}, {"notice", "Notification"}, {"prompt", "prompt-submit"},
	} {
		l.view.Library.Hooks = append(l.view.Library.Hooks, agents.LibraryHook{ID: hook.id, Event: hook.event})
	}
	if got, want := l.shownKeys(libraryHooks), []string{"start", "prompt", "before", "after", "end-1", "end-2", "notice", "stop"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("hooks in the order %v, want %v", got, want)
	}
	if first := l.view.Library.Hooks[0].ID; first != "stop" {
		t.Fatalf("showing the hooks moved %q to the start of the library", first)
	}
	if groups := hookGroups(l.shownHooks()); len(groups) != 7 || len(groups[4].hooks) != 2 {
		t.Fatalf("groups = %+v", groups)
	}

	w, driver, source, _ := libraryWindow(t, libraryHooks)
	addPortableHook(source)
	w.model.refresh()
	settle(t, w.model)
	paint(t, driver)
	end := i18n.Shared(i18n.English, "desktop.aiWindow.library.hooks.portable.turnEnd")
	if n := paintedTexts(driver)[end]; n != 1 {
		t.Fatalf("%q is on the page %d times, want its heading alone", end, n)
	}
	// Hooks of one event are one list: no heading, and the named hook says its event.
	w.model.library.view.Library.Hooks = w.model.library.view.Library.Hooks[len(w.model.library.view.Library.Hooks)-1:]
	paint(t, driver)
	if n := paintedTexts(driver)[end]; n != 1 {
		t.Fatalf("%q is on the page %d times, want the row's tag alone", end, n)
	}
}
