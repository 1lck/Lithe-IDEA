package workbench

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/gfx"
)

type actionSearchKernelCall struct {
	query      string
	candidates []core.ActionSearchCandidate
}

type recordingActionSearchKernel struct {
	*testKernel
	mu       sync.Mutex
	calls    []actionSearchKernelCall
	searchFn func(context.Context, string, []core.ActionSearchCandidate) ([]int, error)
}

func (k *recordingActionSearchKernel) SearchActions(ctx context.Context, query string, candidates []core.ActionSearchCandidate) ([]int, error) {
	cloned := make([]core.ActionSearchCandidate, len(candidates))
	for i, c := range candidates {
		cloned[i] = core.ActionSearchCandidate{Texts: slices.Clone(c.Texts)}
	}
	k.mu.Lock()
	k.calls = append(k.calls, actionSearchKernelCall{query: query, candidates: cloned})
	fn := k.searchFn
	k.mu.Unlock()
	if fn != nil {
		return fn(ctx, query, candidates)
	}
	return k.Client.SearchActions(ctx, query, candidates)
}

func (k *recordingActionSearchKernel) callCount() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return len(k.calls)
}

func (k *recordingActionSearchKernel) takeCalls() []actionSearchKernelCall {
	k.mu.Lock()
	defer k.mu.Unlock()
	out := slices.Clone(k.calls)
	k.calls = nil
	return out
}

func TestActionSearchRoutesThroughCoreAndSupportsSubsequenceAndUnicodeNFC(t *testing.T) {
	kernel := &recordingActionSearchKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarnessWithLanguages(t, kernel, []string{"zh-Hans"})
	h.open(t.TempDir())
	h.app.pluginCommands = []pluginservice.ToolCommand{
		{PluginID: "dev.lithe.test.actions", ID: "cafe", Title: "Café Action", Placements: []string{"commandPalette"}},
		{PluginID: "dev.lithe.test.actions", ID: "settings", Title: "Settings", Placements: []string{"commandPalette"}},
	}

	// Open Find Action and verify Core search.actions is called for non-contiguous subsequence.
	h.app.openFindAction()
	h.app.everywhereView.query.SetText("切终")
	h.settle()

	calls := kernel.takeCalls()
	if len(calls) != 1 || calls[0].query != "切终" {
		t.Fatalf("after typing 切终, calls = %+v, want 1 call for 切终", calls)
	}
	if h.app.everywhereView.actionCount == 0 {
		t.Fatal("subsequence query 切终 matched 0 actions, want Toggle Terminal")
	}

	// Repeated repaints with unchanged query and catalog must hit the cache.
	h.app.invalidator.Invalidate()
	h.settle()
	h.app.invalidator.Invalidate()
	h.settle()
	if got := kernel.callCount(); got != 0 {
		t.Fatalf("unchanged repaints called SearchActions %d times, want 0", got)
	}

	// Decomposed Unicode query matches precomposed NFC plugin title.
	h.app.everywhereView.query.SetText("e\u0301act")
	h.app.invalidator.Invalidate()
	h.settle()
	if got := kernel.callCount(); got != 1 {
		t.Fatalf("query change called SearchActions %d times, want 1", got)
	}
	if h.app.everywhereView.actionCount != 1 {
		t.Fatalf("NFC query matched %d actions, want 1 (Café Action)", h.app.everywhereView.actionCount)
	}

	// Plugin titles remain verbatim: searching Chinese 设置 must not match plugin title "Settings".
	h.app.everywhereView.query.SetText("设置")
	h.app.invalidator.Invalidate()
	h.settle()
	matched := h.app.matchCommands(h.app.commands(), "设置")
	for _, cmd := range matched {
		if cmd.id == pluginCommandID(h.app.pluginCommands[1]) {
			t.Fatalf("Chinese query 设置 matched verbatim plugin command %q (%q)", cmd.id, cmd.title)
		}
	}

	// Language switch changes localized candidate text and must re-query Core.
	kernel.takeCalls()
	h.app.setLanguage("en")
	h.app.invalidator.Invalidate()
	h.settle()
	if got := kernel.callCount(); got != 1 {
		t.Fatalf("language switch called SearchActions %d times, want 1", got)
	}

	// Closing Search Everywhere clears the cache so reopening queries Core again.
	kernel.takeCalls()
	h.app.closeEverywhere(h.app.project)
	h.settle()
	h.app.openFindAction()
	h.app.everywhereView.query.SetText("设置")
	h.app.invalidator.Invalidate()
	h.settle()
	if got := kernel.callCount(); got != 1 {
		t.Fatalf("reopening after close called SearchActions %d times, want 1", got)
	}
}

func TestActionSearchExecutesMatchedCommandAndUsesFreshCommandState(t *testing.T) {
	kernel := &recordingActionSearchKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	h.open(t.TempDir())

	// Verify Enter executes a runnable matched command and closes Search Everywhere.
	h.app.openFindAction()
	h.settle()
	h.app.everywhereView.query.SetText("tgvmm")
	h.app.invalidator.Invalidate()
	h.settle()
	if h.app.everywhereView.actionCount == 0 {
		t.Fatal("query tgvmm matched 0 actions in English UI")
	}
	matchedForEnter := h.app.matchCommands(h.app.commands(), "tgvmm")
	if len(matchedForEnter) == 0 || !matchedForEnter[0].enabled {
		t.Fatalf("first match for tgvmm = %+v, want enabled command", matchedForEnter)
	}
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if h.app.everywhereView.open {
		t.Fatalf("Search Everywhere stayed open after executing matched action %q (focused=%v)", matchedForEnter[0].id, h.driver.Snapshot().Focused)
	}
	if !h.app.settings.VimMode {
		t.Fatal("executing Toggle Vim Mode via Enter did not enable VimMode")
	}

	// Verify disabled matched commands do not execute on Enter.
	h.app.settings.Theme = themeDark
	h.app.openFindAction()
	h.settle()
	h.app.everywhereView.query.SetText("theme.dark")
	h.app.invalidator.Invalidate()
	h.settle()
	if h.app.everywhereView.actionCount != 1 {
		t.Fatalf("theme.dark matched %d actions, want 1", h.app.everywhereView.actionCount)
	}
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !h.app.everywhereView.open {
		t.Fatal("disabled command closed Search Everywhere on Enter")
	}

	// Verify cache hits still return fresh command structs (enabled flag and closures).
	ran := 0
	h.app.openFindAction()
	listA := []command{{id: "alpha.run", group: "Alpha", title: "Run Alpha", enabled: true, run: func() { ran = 1 }}}
	first := h.app.matchCommands(listA, "rnalpha")
	if len(first) != 1 || !first[0].enabled {
		t.Fatalf("first match = %+v, want 1 enabled command", first)
	}
	callsBefore := kernel.callCount()
	listB := []command{{id: "alpha.run", group: "Alpha", title: "Run Alpha", enabled: false, run: func() { ran = 2 }}}
	second := h.app.matchCommands(listB, "rnalpha")
	if kernel.callCount() != callsBefore {
		t.Fatalf("fresh-state lookup called Core unexpectedly: before=%d after=%d", callsBefore, kernel.callCount())
	}
	if len(second) != 1 || second[0].enabled {
		t.Fatalf("second match = %+v, want fresh disabled command", second)
	}
	listC := []command{{id: "alpha.run", group: "Alpha", title: "Run Alpha", enabled: true, run: func() { ran = 3 }}}
	third := h.app.matchCommands(listC, "rnalpha")
	if len(third) != 1 || !third[0].enabled {
		t.Fatalf("third match = %+v, want fresh enabled command", third)
	}
	third[0].run()
	if ran != 3 {
		t.Fatalf("cached command closure ran=%d, want 3 (fresh closure)", ran)
	}
}

func TestActionSearchSlashPrefixInAllScope(t *testing.T) {
	kernel := &recordingActionSearchKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	h.open(t.TempDir())
	p := h.app.project

	h.app.openEverywhere(p)
	h.app.everywhereView.scope = 0
	h.app.everywhereView.query.SetText("/save")
	kernel.takeCalls()
	h.settle()
	if got := h.app.effectiveEverywhereScope(); got != everywhereScopeActions {
		t.Fatalf("effectiveEverywhereScope(/save) = %d, want %d", got, everywhereScopeActions)
	}
	// effectiveEverywhereScope and everywhereActions in the same frame must share the cached result.
	if got := kernel.callCount(); got != 1 {
		t.Fatalf("/save in All scope called SearchActions %d times, want 1", got)
	}

	h.app.everywhereView.query.SetText("/zzzzunmatchedaction")
	kernel.takeCalls()
	h.settle()
	if got := h.app.effectiveEverywhereScope(); got != 0 {
		t.Fatalf("effectiveEverywhereScope(/zzzzunmatchedaction) = %d, want 0", got)
	}
	if got := kernel.callCount(); got != 1 {
		t.Fatalf("unmatched slash query called SearchActions %d times, want 1", got)
	}
}

func TestActionSearchFailureFailsClosedAndLogsOncePerSnapshot(t *testing.T) {
	failNext := true
	kernel := &recordingActionSearchKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		searchFn: func(ctx context.Context, query string, candidates []core.ActionSearchCandidate) ([]int, error) {
			if failNext {
				return nil, errors.New("matcher unavailable")
			}
			return core.NewClient().SearchActions(ctx, query, candidates)
		},
	}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	h.open(t.TempDir())
	logger := &notificationReadLog{}
	h.app.logSink = logger

	h.app.openFindAction()
	h.app.everywhereView.query.SetText("save")
	h.settle()
	h.app.invalidator.Invalidate()
	h.settle()

	if h.app.everywhereView.actionCount != 0 {
		t.Fatalf("actionCount on failure = %d, want 0 (fail closed)", h.app.everywhereView.actionCount)
	}
	if got := kernel.callCount(); got != 1 {
		t.Fatalf("failed snapshot retried SearchActions %d times, want 1", got)
	}
	entries := logger.snapshot()
	failLogs := 0
	for _, entry := range entries {
		if entry.event == "app.background.operation_failed" && entry.fields["operation"] == "action_search" {
			failLogs++
			if entry.level != core.LevelWarn {
				t.Fatalf("action_search failure level = %q, want %q", entry.level, core.LevelWarn)
			}
		}
	}
	if failLogs != 1 {
		t.Fatalf("action_search failure logs = %d, want 1 (entries=%+v)", failLogs, entries)
	}

	// Verify /save reuses the failed "save" snapshot cache in All scope without retrying or re-logging.
	kernel.takeCalls()
	beforeCachedSlash := len(logger.snapshot())
	h.app.everywhereView.scope = 0
	h.app.everywhereView.query.SetText("/save")
	h.app.invalidator.Invalidate()
	h.settle()
	if got := h.app.effectiveEverywhereScope(); got != 0 {
		t.Fatalf("effectiveEverywhereScope(/save) on cached error = %d, want 0 (All)", got)
	}
	if got := kernel.callCount(); got != 0 {
		t.Fatalf("cached failed /save called SearchActions %d times, want 0", got)
	}
	for _, entry := range logger.snapshot()[beforeCachedSlash:] {
		if entry.event == "app.background.operation_failed" && entry.fields["operation"] == "action_search" {
			t.Fatalf("cached failed /save logged action_search failure again: %+v", entry)
		}
	}

	// Verify a new failed /find query in All scope stays on All, calls Core once, and logs once.
	kernel.takeCalls()
	beforeSlash := len(logger.snapshot())
	h.app.everywhereView.query.SetText("/find")
	h.app.invalidator.Invalidate()
	h.settle()
	if got := h.app.effectiveEverywhereScope(); got != 0 {
		t.Fatalf("effectiveEverywhereScope(/find) on error = %d, want 0 (All)", got)
	}
	if got := kernel.callCount(); got != 1 {
		t.Fatalf("failed /find retried SearchActions %d times, want 1", got)
	}
	slashFailLogs := 0
	for _, entry := range logger.snapshot()[beforeSlash:] {
		if entry.event == "app.background.operation_failed" && entry.fields["operation"] == "action_search" {
			slashFailLogs++
		}
	}
	if slashFailLogs != 1 {
		t.Fatalf("action_search failure logs after failed /find = %d, want 1", slashFailLogs)
	}

	// Recover once Core succeeds and the query changes.
	failNext = false
	h.app.everywhereView.scope = everywhereScopeActions
	h.app.everywhereView.query.SetText("saveall")
	h.app.invalidator.Invalidate()
	h.settle()
	if h.app.everywhereView.actionCount == 0 {
		t.Fatal("actionCount stayed 0 after recovery")
	}

	// Real Core budget failure (>4096-byte query) must also fail closed and log once.
	before := len(logger.snapshot())
	oversized := strings.Repeat("x", 4097)
	h.app.everywhereView.query.SetText(oversized)
	h.app.invalidator.Invalidate()
	h.settle()
	h.app.invalidator.Invalidate()
	h.settle()
	if h.app.everywhereView.actionCount != 0 {
		t.Fatalf("actionCount on oversized Core query = %d, want 0", h.app.everywhereView.actionCount)
	}
	afterEntries := logger.snapshot()[before:]
	oversizedLogs := 0
	for _, entry := range afterEntries {
		if entry.event == "app.background.operation_failed" && entry.fields["operation"] == "action_search" {
			oversizedLogs++
		}
	}
	if oversizedLogs != 1 {
		t.Fatalf("oversized query failure logs = %d, want 1 (entries=%+v)", oversizedLogs, afterEntries)
	}
}

func TestProjectStructureCommandFollowsLocalWorkspace(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	available := func() bool {
		for _, c := range h.app.commands() {
			if c.id == "project.structure" {
				return c.enabled && c.runFrom != nil && c.title == h.app.text.Commands.ProjectStructure && c.shortcut != ""
			}
		}
		return false
	}
	if available() {
		t.Fatal("offered project SDK editing without a project")
	}
	h.open(t.TempDir())
	if !available() {
		t.Fatal("local project lacks Project Structure in Find Action")
	}
	h.app.project.standalone = true
	defer func() { h.app.project.standalone = false }()
	if available() {
		t.Fatal("offered project SDK editing to a standalone document")
	}
}
