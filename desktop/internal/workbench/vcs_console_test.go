package workbench

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprovider"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/gfx"
)

func TestVcsConsoleShowsProviderExecutionOutputAndControls(t *testing.T) {
	h, _, p := setupVcsGutterWorkspace(t, false, func(root string) {
		writeFakeVcsJSON(t, root, "changes.json", []map[string]any{
			{"path": "src/main.txt", "oldPath": nil, "status": "modified", "flags": []string{}},
			{"path": "src/gone.txt", "oldPath": nil, "status": "missing", "flags": []string{}},
		})
		writeFakeVcsJSON(t, root, "executions.json", map[string]any{
			"lithe/vcs/status": []map[string]any{
				{
					"command":              []string{"svn", "status", "--xml"},
					"exitCode":             0,
					"durationMilliseconds": 42,
					"stderr":               "",
				},
				{
					"command":              []string{"svn", "diff", "src/my file.txt"},
					"exitCode":             3,
					"durationMilliseconds": 1250,
					"stderr":               "warning:\tline one\x00part\nline two\r\n",
				},
			},
			"lithe/vcs/rollback": []map[string]any{
				{
					"command":              []string{"svn", "revert", "src/gone.txt"},
					"exitCode":             nil,
					"durationMilliseconds": 9,
					"stderr":               "signal killed\n",
				},
			},
		})
	})

	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	h.awaitWithin(60*time.Second, "provider status loaded", func() bool {
		view := p.vcs.views[vcsFixtureID]
		if view == nil {
			return false
		}
		st := view.roots[view.root]
		return st != nil && !st.loading && st.status != nil
	})
	view := p.vcs.views[vcsFixtureID]
	view.console.find.debounce = -1
	h.settle()

	consoleLabel := h.shared("git.console.title")
	if _, ok := h.findPageHit(consoleLabel); !ok {
		t.Fatalf("expected VCS tool window to expose %q tab", consoleLabel)
	}
	h.clickNamed(consoleLabel)
	h.settle()

	if view.tab != vcsTabConsole {
		t.Fatalf("view.tab = %d, want vcsTabConsole", view.tab)
	}
	if len(view.console.records) != 2 {
		t.Fatalf("console records = %d, want 2", len(view.console.records))
	}
	for _, want := range []string{
		"svn status --xml",
		"svn diff 'src/my file.txt'",
		"warning:        line one\u2400part",
		"line two",
		h.app.text.Console.ExitCode(3),
	} {
		if !h.shows(want) {
			t.Fatalf("expected Console tab to show %q; rows=%+v", want, view.console.rows)
		}
	}
	if h.shows(h.app.text.Console.ExitCode(0)) {
		t.Fatalf("exitCode 0 should not emit an exit code failure row")
	}
	if view.console.output.start != 0 {
		t.Fatalf("console output.start = %d, want 0", view.console.output.start)
	}
	if view.console.rows[0].trail != h.app.text.Run.Duration(42) {
		t.Fatalf("first command trail = %q, want %q", view.console.rows[0].trail, h.app.text.Run.Duration(42))
	}

	// Copy All toolbar button puts formatted history on clipboard.
	h.driver.SetClipboard("")
	h.clickNamed(h.shared("native.copyCompleteConsole"))
	h.settle()
	copiedAll := h.driver.Clipboard()
	if !strings.Contains(copiedAll, "svn status --xml") || !strings.Contains(copiedAll, "svn diff 'src/my file.txt'") || !strings.Contains(copiedAll, h.app.text.Console.ExitCode(3)) {
		t.Fatalf("Copy All clipboard = %q", copiedAll)
	}

	// Soft-wrap toggle flips wrap state cleanly.
	if view.console.wrap {
		t.Fatal("expected soft wrap initially false")
	}
	h.clickNamed(h.shared("git.console.wrap"))
	h.settle()
	if !view.console.wrap {
		t.Fatal("expected soft wrap true after clicking toggle")
	}

	// Context menu Copy Command and Copy Output work on the failing command's row.
	rowRect, ok := view.console.text.RowRect(1)
	if !ok {
		t.Fatal("expected second command row rect on screen")
	}
	h.driver.SetClipboard("")
	h.rightClickAt(rowRect)
	h.click(center(h.popupHit(h.app.text.Console.CopyCommand)))
	h.settle()
	if got := h.driver.Clipboard(); got != "svn diff 'src/my file.txt'" {
		t.Fatalf("Copy Command = %q", got)
	}

	h.driver.SetClipboard("")
	h.rightClickAt(rowRect)
	h.click(center(h.popupHit(h.app.text.Console.CopyOutput)))
	h.settle()
	if got := h.driver.Clipboard(); got != "warning:\tline one\u2400part\nline two" {
		t.Fatalf("Copy Output = %q", got)
	}

	// Core-backed outputFind bar opens via shortcut, finds match, and Escape closes it.
	h.click(center(rowRect))
	h.settle()
	if _, err := h.driver.ShortcutChord(primaryModifier(), 'f'); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !view.console.find.open {
		t.Fatal("expected console find bar to open")
	}
	if err := h.driver.Type("line two"); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	h.await("console find match", func() bool {
		return !view.console.find.pending && len(view.console.find.matches) == 1
	})
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if view.console.find.open {
		t.Fatal("expected Escape to close console find bar")
	}

	// Switch back to Changes, trigger rollback with nil exitCode, and inspect terminated row in Console.
	h.clickNamed(h.shared("native.changes"))
	h.settle()
	h.rightClickNamed("src/gone.txt")
	h.click(center(h.menuItemHit(h.shared("native.rollBack.variant2"))))
	h.clickNamed(h.shared("native.rollBack"))
	h.await("rollback completed", func() bool {
		st := view.roots[view.root]
		return view.busy == "" && st != nil && st.change("src/gone.txt") == nil
	})
	h.clickNamed(consoleLabel)
	h.settle()
	terminated := h.shared("desktop.vcs.console.terminated")
	if !h.shows("svn revert src/gone.txt") || !h.shows(terminated) {
		t.Fatalf("expected rollback terminated entry and %q; rows=%+v", terminated, view.console.rows)
	}

	// Clear removes all records and shows empty state.
	h.clickNamed(h.shared("git.console.clear"))
	h.settle()
	if len(view.console.records) != 0 || len(view.console.rows) != 0 {
		t.Fatalf("expected empty console after Clear, got records=%d rows=%d", len(view.console.records), len(view.console.rows))
	}
	emptyText := i18n.SharedFormat(h.app.language(), "desktop.vcs.console.empty", map[string]string{"provider": "Fake VCS"})
	if !h.shows(emptyText) {
		t.Fatalf("expected empty state %q after Clear", emptyText)
	}
}

func TestVcsConsoleDoesNotStartSessionOnDemand(t *testing.T) {
	h, _, p := setupVcsGutterWorkspace(t, false)
	h.app.post(func(a *App) {
		p.vcs.view(vcsFixtureID).tab = vcsTabConsole
	})
	h.settle()
	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	h.settleChain()

	if p.vcs.sessions != nil && len(p.vcs.sessions.clients) > 0 {
		t.Fatalf("opening VCS Console tab directly must not start provider session, got %d sessions", len(p.vcs.sessions.clients))
	}
	emptyText := i18n.SharedFormat(h.app.language(), "desktop.vcs.console.empty", map[string]string{"provider": "Fake VCS"})
	if !h.shows(emptyText) {
		t.Fatalf("expected empty Console message %q without starting session", emptyText)
	}
}

func TestVcsConsolePreservesConsoleAcrossRootSwitch(t *testing.T) {
	h := providerTestsHarnessWith(t, vcsFixtureManifest)
	root := t.TempDir()
	for _, sub := range []string{"repo-a", "repo-b"} {
		subRoot := filepath.Join(root, sub)
		if err := os.MkdirAll(filepath.Join(subRoot, ".fakevcs"), 0o700); err != nil {
			t.Fatal(err)
		}
		writeFakeVcsJSON(t, subRoot, "executions.json", map[string]any{
			"lithe/vcs/status": []map[string]any{
				{
					"command":              []string{"svn", "status", sub},
					"exitCode":             0,
					"durationMilliseconds": 15,
					"stderr":               "",
				},
			},
		})
	}
	h.open(root)
	h.settle()
	h.app.reloadPluginLanguages()
	h.settle()
	p := h.app.project
	h.awaitWithin(20*time.Second, "multi-root VCS detection", func() bool {
		_, ok := h.app.chrome.index[vcsFixtureID]
		return ok && p.vcs.detected && !p.vcs.detecting && len(p.vcs.roots("fakevcs")) == 2
	})
	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	h.awaitWithin(60*time.Second, "first root status loaded", func() bool {
		view := p.vcs.views[vcsFixtureID]
		if view == nil {
			return false
		}
		st := view.roots[view.root]
		return st != nil && !st.loading && st.status != nil
	})
	view := p.vcs.views[vcsFixtureID]
	view.selectRoot("repo-b")
	h.settle()
	h.clickNamed(h.shared("git.console.title"))
	h.settle()
	if !h.shows("svn status repo-a") {
		t.Fatalf("expected provider console to preserve records across root switch; rows=%+v", view.console.rows)
	}
}

func TestVcsConsoleBoundsRecordsAndMarksOmitted(t *testing.T) {
	var journal vcsExecutionJournal
	zero := 0
	for i := 1; i <= vcsConsoleMaxRecords+5; i++ {
		journal.append(time.Unix(1700000000+int64(i), 0).UTC(), buildprovider.VcsExecution{
			Command:              []string{"svn", "info", strconv.Itoa(i)},
			ExitCode:             &zero,
			DurationMilliseconds: 5,
		})
	}
	records, omitted, _ := journal.snapshot()
	if !omitted || len(records) != vcsConsoleMaxRecords {
		t.Fatalf("count bound: len=%d omitted=%v, want %d/true", len(records), omitted, vcsConsoleMaxRecords)
	}
	if records[0].command[2] != "6" || records[len(records)-1].command[2] != strconv.Itoa(vcsConsoleMaxRecords+5) {
		t.Fatalf("unexpected eviction range: first=%v last=%v", records[0].command, records[len(records)-1].command)
	}

	var console vcsConsoleView
	lang := i18n.English
	console.sync(&journal, lang, time.UTC, func(ms int) string { return fmt.Sprintf("%d ms", ms) })
	if !console.omitted || len(console.rows) == 0 || console.rows[0].record != -1 || console.rows[0].text != i18n.Shared(lang, "desktop.vcs.console.omitted") {
		t.Fatalf("expected omitted banner row first, got omitted=%v row0=%+v", console.omitted, console.rows[0])
	}
	if console.output.start != 0 || console.output.count() != len(console.rows) {
		t.Fatalf("output sync mismatch: start=%d count=%d rows=%d", console.output.start, console.output.count(), len(console.rows))
	}

	// Byte budget eviction keeps total retained bytes <= vcsConsoleMaxBytes when >1 record.
	var byteJournal vcsExecutionJournal
	chunk := strings.Repeat("x", 16*1024)
	for i := 0; i < 40; i++ {
		byteJournal.append(time.Unix(1700001000+int64(i), 0).UTC(), buildprovider.VcsExecution{
			Command:  []string{"svn", "log", strconv.Itoa(i)},
			ExitCode: &zero,
			Stderr:   chunk,
		})
	}
	byteRecords, byteOmitted, _ := byteJournal.snapshot()
	if !byteOmitted || len(byteRecords) >= 40 || byteJournal.bytes > vcsConsoleMaxBytes {
		t.Fatalf("byte bound failed: len=%d omitted=%v bytes=%d max=%d", len(byteRecords), byteOmitted, byteJournal.bytes, vcsConsoleMaxBytes)
	}
}

func TestVcsConsoleSafeModeInvalidateAndCloseCleanup(t *testing.T) {
	h, _, p := setupVcsGutterWorkspace(t, true, func(root string) {
		writeFakeVcsJSON(t, root, "executions.json", map[string]any{
			"lithe/vcs/status": []map[string]any{
				{
					"command":              []string{"svn", "status"},
					"exitCode":             0,
					"durationMilliseconds": 11,
					"stderr":               "",
				},
			},
		})
	})
	view := p.vcs.views[vcsFixtureID]
	var window *vcsWindow
	for _, w := range h.app.vcsWindowsShown() {
		if w.Vcs == "fakevcs" {
			window = w
		}
	}
	if window == nil || p.vcs.consoleJournal(window) == nil {
		t.Fatal("expected execution journal after status loaded")
	}

	// Simulate an active find bar + pending timer/cancel and verify trust revocation cleans it up.
	var cancelCalled bool
	view.console.find.open = true
	view.console.find.cancel = func() { cancelCalled = true }
	view.console.find.timer = time.AfterFunc(time.Hour, func() {})
	h.app.applyProjectTrust(p, false)
	h.settle()
	if !cancelCalled || view.console.find.open || view.console.find.timer != nil || view.console.find.cancel != nil {
		t.Fatalf("applyProjectTrust(false) did not dispose console find state: cancelCalled=%v find=%+v", cancelCalled, view.console.find)
	}

	// Restore trust, attach an in-flight find, and verify invalidateVcs + stopVcs dispose everything.
	h.app.applyProjectTrust(p, true)
	h.settle()
	view.console.find.open = true
	view.console.find.timer = time.AfterFunc(time.Hour, func() {})
	oldSessions := p.vcs.sessions
	h.app.invalidateVcs(p)
	h.settle()
	if !oldSessions.isClosed() || view.console.find.open || view.console.find.timer != nil {
		t.Fatalf("invalidateVcs did not close runtime or dispose find state: closed=%v find=%+v", oldSessions.isClosed(), view.console.find)
	}
	if p.vcs.sessions != nil {
		t.Fatalf("expected p.vcs.sessions == nil after invalidateVcs")
	}
	if got := p.vcs.consoleJournal(window); got != nil {
		t.Fatalf("expected nil consoleJournal after invalidateVcs")
	}

	// Late events on closed runtime must not create or append to journals.
	if late := oldSessions.console(vcsSessionKey(*window)); late != nil {
		t.Fatalf("closed runtime returned non-nil console journal")
	}

	// stopVcs disposes find state even when sessions is nil.
	v2 := p.vcs.view(vcsFixtureID)
	v2.console.find.open = true
	v2.console.find.timer = time.AfterFunc(time.Hour, func() {})
	h.app.stopVcs(p)
	if v2.console.find.open || v2.console.find.timer != nil {
		t.Fatalf("stopVcs did not dispose console find state when sessions==nil")
	}
}

func TestVcsConsoleSafeModeDropsLateExecutionEvents(t *testing.T) {
	h, _, p := setupVcsGutterWorkspace(t, true)

	var window *vcsWindow
	for _, w := range h.app.vcsWindowsShown() {
		if w.Vcs == "fakevcs" {
			window = w
		}
	}
	if window == nil || p.vcs.sessions == nil {
		t.Fatal("expected active fakevcs window and sessions runtime")
	}
	client := p.vcs.sessions.live(vcsSessionKey(*window))
	if client == nil {
		t.Fatal("expected live session client from runVcs")
	}
	journal := p.vcs.consoleJournal(window)
	if journal != nil {
		journal.clear()
	}

	h.app.applyProjectTrust(p, false)
	h.settle()
	client.Observe(core.BackendEvent{
		Type:    "log",
		Message: buildprovider.VcsExecutionMethod,
		Detail:  `{"command":["svn","status"],"exitCode":0,"durationMilliseconds":4,"stderr":""}`,
	})
	if j := p.vcs.consoleJournal(window); j != nil && !j.empty() {
		t.Fatalf("safe-mode execution event recorded into journal: %+v", j)
	}
}

func TestVcsConsoleMalformedExecutionLogsBoundedWarning(t *testing.T) {
	h := providerTestsHarnessWith(t, vcsFixtureManifest)
	logger := &treeRecordingLog{}
	h.app.logSink = logger

	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".fakevcs"), 0o700); err != nil {
		t.Fatal(err)
	}
	var badPayloads []map[string]any
	for i := 0; i < vcsConsoleMaxDecodeWarnings+3; i++ {
		badPayloads = append(badPayloads, map[string]any{
			"command": []string{},
			"stderr":  fmt.Sprintf("secret-token-%d", i),
		})
	}
	writeFakeVcsJSON(t, root, "executions.json", map[string]any{
		"lithe/vcs/status": badPayloads,
	})
	h.open(root)
	h.settle()
	h.app.reloadPluginLanguages()
	h.settle()
	p := h.app.project
	h.awaitWithin(20*time.Second, "plugin VCS chrome item", func() bool {
		_, ok := h.app.chrome.index[vcsFixtureID]
		return ok && p.vcs.detected && !p.vcs.detecting
	})
	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	h.awaitWithin(60*time.Second, "provider status loaded", func() bool {
		view := p.vcs.views[vcsFixtureID]
		if view == nil {
			return false
		}
		st := view.roots[view.root]
		return st != nil && !st.loading && st.status != nil
	})
	h.settle()

	var decodeWarnings int
	logger.mu.Lock()
	for _, ev := range logger.events {
		if ev.Event == backgroundFailedEvent && ev.Fields["operation"] == "vcs_execution_decode" {
			decodeWarnings++
			if msg, _ := ev.Fields["error"].(string); strings.Contains(msg, "secret-token") {
				logger.mu.Unlock()
				t.Fatalf("decode warning leaked payload: %+v", ev)
			}
		}
	}
	logger.mu.Unlock()
	if decodeWarnings != vcsConsoleMaxDecodeWarnings {
		t.Fatalf("vcs_execution_decode warnings = %d, want bounded %d", decodeWarnings, vcsConsoleMaxDecodeWarnings)
	}
	for _, w := range h.app.vcsWindowsShown() {
		if j := p.vcs.consoleJournal(w); j != nil && !j.empty() {
			t.Fatalf("malformed payloads must not add rows to journal")
		}
	}
}

func TestVcsConsoleConcurrentClearAndSyncDoesNotDropRecord(t *testing.T) {
	var journal vcsExecutionJournal
	var view vcsConsoleView
	lang := i18n.English
	fmtDur := func(ms int) string { return fmt.Sprintf("%d ms", ms) }
	zero := 0

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 64; i++ {
			journal.append(time.Unix(1700002000+int64(i), 0).UTC(), buildprovider.VcsExecution{
				Command:              []string{"svn", "info", strconv.Itoa(i)},
				ExitCode:             &zero,
				DurationMilliseconds: int64(i),
			})
		}
	}()
	for i := 0; i < 64; i++ {
		if i%4 == 0 {
			view.clear(&journal)
		}
		view.sync(&journal, lang, time.UTC, fmtDur)
	}
	wg.Wait()

	journal.append(time.Unix(1700003000, 0).UTC(), buildprovider.VcsExecution{
		Command:              []string{"svn", "status", "final"},
		ExitCode:             &zero,
		DurationMilliseconds: 7,
	})
	view.sync(&journal, lang, time.UTC, fmtDur)

	records, _, finalRev := journal.snapshot()
	if view.syncedRevision != finalRev || len(view.records) != len(records) {
		t.Fatalf("sync missed concurrent update: viewRev=%d finalRev=%d viewLen=%d journalLen=%d",
			view.syncedRevision, finalRev, len(view.records), len(records))
	}
	if len(view.records) == 0 || view.records[len(view.records)-1].command[2] != "final" {
		t.Fatalf("expected final record visible after concurrent clear/sync; last=%+v", view.records)
	}
}

func TestVcsConsoleEscapeDismissesFindAndDurationTrailWidth(t *testing.T) {
	// Overflow durationMilliseconds clamps cleanly without wrapping negative, and
	// unwrappedHeaderWidth reserves trail space past long header rows.
	var j vcsExecutionJournal
	zero := 0
	longArg := strings.Repeat("segment/", 30)
	j.append(time.Unix(1700004000, 0).UTC(), buildprovider.VcsExecution{
		Command:              []string{"svn", "info", longArg},
		ExitCode:             &zero,
		DurationMilliseconds: math.MaxInt64,
	})
	records, _, _ := j.snapshot()
	if len(records) != 1 || records[0].duration <= 0 {
		t.Fatalf("expected positive clamped duration for MaxInt64 ms, got %+v", records)
	}

	h, _, p := setupVcsGutterWorkspace(t, false, func(root string) {
		writeFakeVcsJSON(t, root, "executions.json", map[string]any{
			"lithe/vcs/status": []map[string]any{
				{
					"command":              []string{"svn", "status", longArg},
					"exitCode":             0,
					"durationMilliseconds": 48,
					"stderr":               "",
				},
			},
		})
	})
	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	h.awaitWithin(60*time.Second, "provider status loaded", func() bool {
		view := p.vcs.views[vcsFixtureID]
		return view != nil && p.vcs.consoleJournal(h.app.vcsWindowsShown()[0]) != nil
	})
	h.settle()
	h.clickNamed(h.shared("git.console.title"))
	h.settleChain()

	view := p.vcs.views[vcsFixtureID]
	if view == nil || view.console.headerWidth == 0 || view.console.headerWidthCell == 0 {
		t.Fatalf("expected unwrapped header width cache to be populated, got view=%+v", view)
	}
	plainMin := float32(view.console.output.widestCells())*view.console.headerWidthCell + 2*consoleRowPadX + 8
	if view.console.headerWidth <= plainMin {
		t.Fatalf("expected headerWidth (%v) to reserve Trail padding past plain width (%v)", view.console.headerWidth, plainMin)
	}

	// Open find bar, move focus via Tab to a non-textfield find bar control, and press Escape.
	h.click(center(h.hitLabeled(h.shared("desktop.editorFind.find"))))
	h.settleChain()
	if !view.console.find.open {
		t.Fatal("expected VCS Console find bar to open")
	}
	for i := 0; i < 6 && !slices.Contains(view.console.find.controls, h.driver.Snapshot().Focused); i++ {
		if err := h.driver.Key(gfx.KeyTab, 0); err != nil {
			t.Fatal(err)
		}
		h.settleChain()
	}
	if !slices.Contains(view.console.find.controls, h.driver.Snapshot().Focused) {
		t.Fatalf("expected Tab to focus a non-textfield find bar control, focused=%v controls=%v",
			h.driver.Snapshot().Focused, view.console.find.controls)
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	if view.console.find.open {
		t.Fatal("pressing Escape on non-textfield find bar control did not close VCS Console find bar")
	}
}

func TestVcsConsoleFindClosesOnEscapeWhileRunShowsOutput(t *testing.T) {
	h, root, p := setupVcsGutterWorkspace(t, false, func(root string) {
		writeFakeVcsJSON(t, root, "executions.json", map[string]any{
			"lithe/vcs/status": []map[string]any{
				{
					"command":              []string{"svn", "status"},
					"exitCode":             0,
					"durationMilliseconds": 18,
					"stderr":               "",
				},
			},
		})
	})

	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	h.awaitWithin(60*time.Second, "provider status loaded", func() bool {
		view := p.vcs.views[vcsFixtureID]
		return view != nil && p.vcs.consoleJournal(h.app.vcsWindowsShown()[0]) != nil
	})
	h.settle()
	h.clickNamed(h.shared("git.console.title"))
	h.settleChain()

	// Open Run in bottom-right showing workflow output while VCS Console remains open in left-top.
	h.moveChromeTo(itemRun, zoneBottomRight)
	w := pluginWorkbench{app: h.app}
	for _, update := range []pluginservice.OutputUpdate{
		{ID: "out", Name: "Results", Action: "create"},
		{ID: "out", Action: "append", Lines: []string{"workflow output"}, MaxLines: 4000, MaxBytes: 512 * 1024},
		{ID: "out", Action: "show"},
	} {
		if err := callOnWindowErr(h, "output", func(ctx context.Context) error { return w.UpdateOutput(ctx, root, update) }); err != nil {
			t.Fatal(err)
		}
	}
	h.settleChain()
	if !h.app.chrome.isOpen(catalogIndex[itemRun]) || !p.runShowsOutput() {
		t.Fatalf("expected Run open and showing workflow output, runOpen=%v runShowsOutput=%v",
			h.app.chrome.isOpen(catalogIndex[itemRun]), p.runShowsOutput())
	}

	view := p.vcs.views[vcsFixtureID]
	if view == nil {
		t.Fatal("missing VCS view")
	}
	view.console.find.debounce = -1
	h.click(center(h.hitLabeled(h.shared("desktop.editorFind.find"))))
	h.settleChain()
	if !view.console.find.open {
		t.Fatal("expected VCS Console find bar to open")
	}
	for i := 0; i < 6 && !slices.Contains(view.console.find.controls, h.driver.Snapshot().Focused); i++ {
		if err := h.driver.Key(gfx.KeyTab, 0); err != nil {
			t.Fatal(err)
		}
		h.settleChain()
	}
	if !slices.Contains(view.console.find.controls, h.driver.Snapshot().Focused) {
		t.Fatalf("expected Tab to focus a non-textfield VCS find bar control, focused=%v controls=%v",
			h.driver.Snapshot().Focused, view.console.find.controls)
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	if view.console.find.open {
		t.Fatal("pressing Escape on VCS Console find bar control did not close find bar while Run showed workflow output")
	}
}
