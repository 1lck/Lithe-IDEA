package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/logstore"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// lspLogTabs counts the members of the project's groups that are the LSP Logs tab.
func lspLogTabs(p *project) int {
	count := 0
	for _, g := range p.terms.bench.Groups {
		for _, member := range g.Members {
			if member == lspLogMember {
				count++
			}
		}
	}
	return count
}

// openLSPLogFromStatus opens the LSP Logs tab as the user does: the status bar item opens its
// menu, whose View Logs item opens the tab.
func openLSPLogFromStatus(h *harness) {
	h.t.Helper()
	h.click(center(h.button(itemLSP)))
	h.settle()
	h.clickNamed(i18n.Shared(h.app.language(), "native.inline.viewLogs"))
	h.settle()
}

type lspLogHarness struct {
	*semanticFixture
	logs *logstore.Store
}

func newLSPLogHarness(t *testing.T, languages ...string) *lspLogHarness {
	t.Helper()
	if len(languages) == 0 {
		languages = []string{"zh-Hans"}
	}
	client := core.NewClient()
	logs, err := logstore.Open(logstore.Options{
		Kernel:  client,
		Dir:     t.TempDir(),
		Version: "0.1.0",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(logs.Close)

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	kernel := &semanticTestKernel{testKernel: &testKernel{Client: client}}
	h := newHarnessWithOptions(t, Options{
		Kernel:    kernel,
		Logs:      logs,
		Store:     store.At(dir),
		Languages: languages,
	})
	h.app.editor.lsp.debounce = 0
	h.app.editor.lsp.debounceSet = true
	f := openSemanticFixture(t, h, kernel)
	return &lspLogHarness{semanticFixture: f, logs: logs}
}

func resolveServerSegment(t *testing.T, kernel Kernel, pluginID string) core.EngineLogSubject {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	subject, err := kernel.ResolveEngineLogSubject(ctx, core.EngineLogSubjectRequest{
		Role:       "language_server",
		ProviderID: pluginservice.LanguageServerProviderID(pluginID),
		PluginID:   pluginID,
	})
	if err != nil {
		t.Fatal(err)
	}
	return subject
}

func emitLSPLogMessage(a *App, segment, level, diagnostic string) {
	event := "lsp.message.logged"
	severity := "info"
	coreLevel := core.LevelInfo
	switch strings.ToUpper(level) {
	case "ERROR":
		event, severity, coreLevel = "lsp.message.error.logged", "error", core.LevelError
	case "WARN", "WARNING":
		event, severity, coreLevel = "lsp.message.warning.logged", "warning", core.LevelWarn
	case "DEBUG":
		event, severity, coreLevel = "lsp.message.detail.logged", "log", core.LevelDebug
	}
	a.recordEngineFact(coreLevel, event, map[string]any{
		"server":     segment,
		"severity":   severity,
		"diagnostic": diagnostic,
	})
}

func awaitLSPLogShows(t *testing.T, h *harness, text string) {
	t.Helper()
	h.await("lsp log text "+text, func() bool { return h.shows(text) })
}

func TestProjectReadinessDoesNotBlockTheProtocolOrOutliveTheServer(t *testing.T) {
	fx := newLSPLogHarness(t)
	a := fx.h.app
	fx.server.session.PluginName = "Compiler"
	pending := core.BackendEvent{Type: "pluginServerReadinessChanged", Result: json.RawMessage(`{"waiting":true}`)}
	a.recordServerEvent(fx.server, pending)
	if !fx.server.isReady() || a.lspStatusText() == "LSP 就绪" {
		t.Fatal("a connected server still preparing the project must stay usable and show its progress")
	}
	tasks := a.activeBackgroundTasks(fx.p)
	if len(tasks) != 1 || tasks[0].title != "正在准备项目…" || tasks[0].detail != "Compiler" || tasks[0].cancel != nil {
		t.Fatalf("readiness tasks = %+v", tasks)
	}
	a.recordServerEvent(fx.server, core.BackendEvent{Type: pending.Type})
	if len(a.activeBackgroundTasks(fx.p)) != 1 {
		t.Fatal("an invalid readiness event cleared the task")
	}
	a.recordServerEvent(fx.server, core.BackendEvent{Type: pending.Type, Result: json.RawMessage(`{"waiting":false}`)})
	if len(a.activeBackgroundTasks(fx.p)) != 0 || a.lspStatusText() != "LSP 就绪" {
		t.Fatal("the task did not clear when the project was ready")
	}
	a.recordServerEvent(fx.server, pending)
	a.recordServerEvent(fx.server, core.BackendEvent{Type: "stateChanged", State: "failed"})
	a.recordServerEvent(fx.server, pending)
	if len(a.activeBackgroundTasks(fx.p)) != 0 || a.lspStatusText() != "LSP 出错" {
		t.Fatal("late readiness event replaced the terminal state")
	}
}

func TestLSPStatusFollowsStateAndLogOpensAsAnEditorTab(t *testing.T) {
	fx := newLSPLogHarness(t)
	a := fx.h.app
	if got := a.lspStatusText(); got != "LSP 就绪" {
		t.Fatalf("ready server reads %q", got)
	}
	a.recordServerEvent(fx.server, core.BackendEvent{Type: "stateChanged", State: "failed"})
	if got := a.lspStatusText(); got != "LSP 出错" {
		t.Fatalf("failed server reads %q", got)
	}

	subject := resolveServerSegment(t, a.kernel, fx.server.session.PluginID)
	emitLSPLogMessage(a, subject.Segment, "info", "indexing done")
	emitLSPLogMessage(a, subject.Segment, "info", "other detail")
	// An unrelated channel must stay out of this server's LSP Logs tab.
	a.emitAs("", core.LevelInfo, "app.session.started", nil)
	if err := fx.logs.Flush(); err != nil {
		t.Fatal(err)
	}

	// The status bar item's menu opens the log as a tab of the group the file is shown in.
	group := fx.p.terms.bench.GroupOf(documentMember(fx.d.id)).ID
	openLSPLogFromStatus(fx.h)
	if g := fx.p.terms.bench.GroupOf(lspLogMember); g == nil || g.ID != group || g.Selected != lspLogMember {
		t.Fatalf("the log tab is not selected in the file's group: %+v", fx.p.terms.bench.Groups)
	}
	tabs, current := a.groupTabs(group)
	if len(tabs) != 2 || !tabs[1].lsp || current != lspLogMember || a.tabLabel(tabs[1]) != "LSP 日志" {
		t.Fatalf("group tabs = %+v, selected %q", tabs, current)
	}
	awaitLSPLogShows(t, fx.h, "indexing done")
	if !fx.h.shows("other detail") || fx.h.shows("app.session.started") {
		t.Fatal("the log tab did not isolate the server's channel records")
	}
	// The status bar keeps reading the server the tab shows rather than "not started".
	if got := a.lspStatusText(); got != "LSP 出错" {
		t.Fatalf("with the log tab selected the status reads %q", got)
	}

	// Opening it again, also from another tab, selects the same tab instead of a second.
	a.selectDocument(fx.p, fx.d.id)
	fx.h.settle()
	openLSPLogFromStatus(fx.h)
	if n := lspLogTabs(fx.p); n != 1 || !fx.p.selectedLSPLog(group) {
		t.Fatalf("after a second click: %d log tabs, selected %v", n, fx.p.selectedLSPLog(group))
	}

	// Filter expression runs through Core's filter query language.
	a.setLSPLogFilter("indexing")
	fx.h.await("filtered lsp log", func() bool { return fx.h.shows("indexing done") && !fx.h.shows("other detail") })
	a.setLSPLogFilter("no such line")
	awaitLSPLogShows(t, fx.h, "没有匹配筛选条件的日志。")
	a.setLSPLogFilter("")
	awaitLSPLogShows(t, fx.h, "other detail")

	// Clear View empties what the tab shows for this server without deleting collected files;
	// later live lines show again.
	fx.h.clickNamed("清空视图")
	fx.h.settle()
	if len(a.editor.lsp.records) != 0 || !fx.h.shows(i18n.Shared(a.language(), "logs.window.viewClearedFilesOnDiskAreUntouchedNewRecordsWillAppearHere")) || fx.h.shows("indexing done") {
		t.Fatalf("clearing left %d records", len(a.editor.lsp.records))
	}
	emitLSPLogMessage(a, subject.Segment, "warn", "after clearing")
	if err := fx.logs.Flush(); err != nil {
		t.Fatal(err)
	}
	fx.h.await("post-clear live log", func() bool { return fx.h.shows("[WARN]") && fx.h.shows("after clearing") })

	// Closing the tab preserves the clear watermark and still shows post-clear logs on reopen.
	a.closeTab(shownTab{lsp: true})
	fx.h.settle()
	if n := lspLogTabs(fx.p); n != 0 || fx.p.selectedDocument(group) != fx.d {
		t.Fatalf("after closing: %d log tabs, the file selected %v", n, fx.p.selectedDocument(group) == fx.d)
	}
	openLSPLogFromStatus(fx.h)
	awaitLSPLogShows(t, fx.h, "after clearing")
	if fx.h.shows("indexing done") {
		t.Fatal("reopening the tab resurrected records hidden by Clear View")
	}

	// Collected log files on disk still retain pre-clear records.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	disk, err := fx.logs.QueryWindow(ctx, logstore.Query{
		Session:         "current",
		ChannelPrefixes: []string{subject.Channel},
	})
	if err != nil || len(disk.Result.Records) != 3 {
		t.Fatalf("disk records = %d, err = %v", len(disk.Result.Records), err)
	}

	// The tab stops the server it shows and then says no server runs.
	fx.h.clickNamed("停止服务器")
	fx.h.settle()
	if servers := a.lspServers(); len(servers) != 0 {
		t.Fatalf("stopping the server left %d", len(servers))
	}
	if !fx.h.shows("没有正在运行的语言服务器。") {
		t.Fatal("the log tab does not say that no server runs")
	}
}

func TestLSPLogMinimumLevelAndExpressionErrorsAndWatermarksAcrossServers(t *testing.T) {
	fx := newLSPLogHarness(t, "en")
	a := fx.h.app
	fx.logs.ConfigureDiagnostics(true)

	// Register a second server so we verify channel & clear-watermark isolation across servers.
	serverA := fx.server
	subjectA := resolveServerSegment(t, a.kernel, serverA.session.PluginID)
	serverA.session.Session.Channel = subjectA.Channel

	serverB := &pluginServer{
		session: &pluginservice.LanguageSession{
			PluginID: "beta",
			Session: pluginbackend.Session{
				ID:         "fake-b",
				PluginID:   "beta",
				ProviderID: pluginservice.LanguageServerProviderID("beta"),
			},
		},
		project:    fx.p,
		cancel:     func() {},
		done:       make(chan struct{}),
		buildReady: true,
	}
	subjectB := resolveServerSegment(t, a.kernel, "beta")
	a.pluginServerMu.Lock()
	a.pluginServers["beta"] = serverB
	a.pluginServerLanguages["python"] = "beta"
	a.pluginServerMu.Unlock()

	a.recordEngineFact(core.LevelDebug, "lsp.stderr.received", map[string]any{
		"server":     subjectA.Segment,
		"diagnostic": "debug trace from alpha",
	})
	emitLSPLogMessage(a, subjectA.Segment, "info", "alpha info line")
	emitLSPLogMessage(a, subjectA.Segment, "warn", "alpha warn line")
	emitLSPLogMessage(a, subjectA.Segment, "error", "alpha error line")
	emitLSPLogMessage(a, subjectB.Segment, "info", "beta info line")
	if err := fx.logs.Flush(); err != nil {
		t.Fatal(err)
	}

	openLSPLogFromStatus(fx.h)
	fx.h.await("server alpha initial logs", func() bool {
		return fx.h.shows("debug trace from alpha") && fx.h.shows("alpha error line")
	})
	if fx.h.shows("beta info line") {
		t.Fatal("server alpha tab showed records from server beta")
	}

	// Minimum level filter narrows records via Core Query.Levels.
	a.setLSPLogMinLevel(core.LevelWarn)
	fx.h.await("min level WARN", func() bool {
		return !fx.h.shows("alpha info line") && fx.h.shows("alpha warn line") && fx.h.shows("alpha error line")
	})
	a.setLSPLogMinLevel(core.LevelError)
	fx.h.await("min level ERROR", func() bool {
		return !fx.h.shows("alpha warn line") && fx.h.shows("alpha error line")
	})
	a.setLSPLogMinLevel(core.LevelDebug)
	awaitLSPLogShows(t, fx.h, "debug trace from alpha")

	// Core filter expression error shows diagnostic banner and caret; clearing filter recovers.
	a.setLSPLogFilter("level>=bogus")
	fx.h.await("filter syntax error banner", func() bool {
		return len(a.editor.lsp.filterErrors) > 0 && fx.h.shows(a.text.Logs.Filter.InvalidLevel)
	})
	a.replaceLSPLogFilter("event:lsp.message.warning.logged")
	fx.h.await("valid event filter", func() bool {
		return len(a.editor.lsp.filterErrors) == 0 && fx.h.shows("alpha warn line") && !fx.h.shows("alpha error line")
	})
	a.replaceLSPLogFilter("")
	awaitLSPLogShows(t, fx.h, "alpha error line")

	// Clear View on server A must not hide server B, and switching back keeps A cleared.
	a.clearLSPLogView()
	fx.h.settle()
	a.selectLSPLogServer("beta")
	awaitLSPLogShows(t, fx.h, "beta info line")

	a.selectLSPLogServer(serverA.session.PluginID)
	fx.h.settle()
	if fx.h.shows("alpha error line") {
		t.Fatal("switching back from server beta resurrected cleared records of server alpha")
	}

	// Restarting server A (replacing the session) preserves server A's watermark and shows new logs.
	restarted := &pluginServer{
		session: &pluginservice.LanguageSession{
			PluginID: serverA.session.PluginID,
			Session: pluginbackend.Session{
				ID:         "fake-a-2",
				PluginID:   serverA.session.PluginID,
				ProviderID: pluginservice.LanguageServerProviderID(serverA.session.PluginID),
				Channel:    subjectA.Channel,
			},
		},
		project:    fx.p,
		cancel:     func() {},
		done:       make(chan struct{}),
		buildReady: true,
	}
	a.pluginServerMu.Lock()
	a.pluginServers[serverA.session.PluginID] = restarted
	a.pluginServerMu.Unlock()
	emitLSPLogMessage(a, subjectA.Segment, "info", "alpha after restart")
	if err := fx.logs.Flush(); err != nil {
		t.Fatal(err)
	}
	fx.h.await("post-restart live log", func() bool { return fx.h.shows("alpha after restart") })
	if fx.h.shows("alpha error line") {
		t.Fatal("restarting server alpha resurrected pre-clear records")
	}
}

func TestLSPLogIncrementalFormattingAndBoundedEviction(t *testing.T) {
	// Verify that appending batches past lspLogMaxRecords evicts only the oldest records from the
	// front without re-formatting surviving rows, and multi-line diagnostics expand cleanly.
	var state lspLogState
	multi := core.LogRecord{
		Level:   core.LevelError,
		Seq:     1,
		Channel: "lsp/test",
		EpochMs: 1_700_000_000_000,
		Event:   "lsp.stderr.received",
		Msg:     "Stderr line",
		Fields: map[string]string{
			"server":     "test",
			"diagnostic": "panic: boom\r\n\tat main.go:3\n\nend",
		},
	}
	state.appendRecords("test", []core.LogRecord{multi})
	if len(state.records) != 1 || len(state.rows) != 3 || state.recordRows[0] != 3 {
		t.Fatalf("multi-line append produced records=%d rows=%+v recordRows=%v", len(state.records), state.rows, state.recordRows)
	}
	if state.rows[0].tag != "[ERROR]" || !strings.HasSuffix(state.rows[0].text, "panic: boom") ||
		state.rows[1].tag != "" || state.rows[1].text != lspLogTab+"at main.go:3" ||
		state.rows[2].tag != "" || state.rows[2].text != "end" {
		t.Fatalf("formatted rows = %+v", state.rows)
	}

	// Mark the surviving row measured with a custom sentinel width; subsequent appends must
	// keep it untouched instead of rebuilding all rows.
	state.rows[0].measured = true
	state.rows[0].width = 123
	state.measuredCount = len(state.rows)
	state.widest = 123

	// Duplicate {Ts, Seq, Channel} is ignored.
	state.appendRecords("test", []core.LogRecord{multi})
	if len(state.records) != 1 || state.rows[0].width != 123 {
		t.Fatalf("duplicate record modified rows: len=%d width=%v", len(state.records), state.rows[0].width)
	}

	batch := make([]core.LogRecord, lspLogMaxRecords)
	for i := range batch {
		batch[i] = core.LogRecord{
			Level:   core.LevelInfo,
			Seq:     uint64(i + 2),
			Channel: "lsp/test",
			Event:   "lsp.message.logged",
			Msg:     "line " + strconv.Itoa(i+2),
		}
	}
	state.appendRecords("test", batch)
	if len(state.records) != lspLogMaxRecords || len(state.rows) != lspLogMaxRecords {
		t.Fatalf("retained %d records and %d rows, want %d", len(state.records), len(state.rows), lspLogMaxRecords)
	}
	if state.records[0].Seq != 2 || state.records[len(state.records)-1].Seq != lspLogMaxRecords+1 {
		t.Fatalf("eviction range = [%d..%d]", state.records[0].Seq, state.records[len(state.records)-1].Seq)
	}
	// Since multi-line record 1 (width 123) was evicted from the front, widest was reset to 0
	// for the remaining unmeasured rows.
	if state.widest != 0 || state.measuredCount != 0 {
		t.Fatalf("after evicting measured widest row: widest=%v measuredCount=%d", state.widest, state.measuredCount)
	}
}

// The log tab splits off beside the file like any tab and shows its body there; closing it
// from the File menu takes the group it left alone away with it.
func TestLSPLogTabSplitsOffAndCloses(t *testing.T) {
	fx := newLSPLogHarness(t)
	a := fx.h.app
	subject := resolveServerSegment(t, a.kernel, fx.server.session.PluginID)
	emitLSPLogMessage(a, subject.Segment, "info", "split line")
	if err := fx.logs.Flush(); err != nil {
		t.Fatal(err)
	}

	openLSPLogFromStatus(fx.h)
	awaitLSPLogShows(t, fx.h, "split line")
	first := fx.p.terms.bench.GroupOf(lspLogMember).ID
	a.dropTab(lspLogMember, dropTarget{kind: dropSplit, group: first, edge: edgeRight})
	fx.h.settle()
	g := fx.p.terms.bench.GroupOf(lspLogMember)
	if g == nil || g.ID == first || editorGroups(fx.p) != 2 || !fx.p.selectedLSPLog(g.ID) || fx.p.docs.group != g.ID {
		t.Fatalf("after the split the log tab is in %+v of %d groups", g, editorGroups(fx.p))
	}
	if !fx.h.shows("split line") || fx.p.selectedDocument(first) != fx.d {
		t.Fatal("the split does not show the log beside the file")
	}
	// The File menu's Close Tab closes the tab the group shows, here the log.
	if !runCommand(a, "tab.close") {
		t.Fatal("no Close Tab command while the log tab is selected")
	}
	fx.h.settle()
	if lspLogTabs(fx.p) != 0 || editorGroups(fx.p) != 1 {
		t.Fatalf("after closing, %d log tabs in %d groups", lspLogTabs(fx.p), editorGroups(fx.p))
	}
}

// runCommand runs the catalog's command id, reporting whether it was listed and enabled.
func runCommand(a *App, id string) bool {
	for _, cmd := range a.commands() {
		if cmd.id == id && cmd.runnable() {
			a.startCommand(cmd, surfaceShortcut)
			return true
		}
	}
	return false
}

func TestLSPLogFollowsTheNewestLineUntilScrolledAway(t *testing.T) {
	fx := newLSPLogHarness(t)
	a := fx.h.app
	subject := resolveServerSegment(t, a.kernel, fx.server.session.PluginID)
	for i := 0; i < 120; i++ {
		emitLSPLogMessage(a, subject.Segment, "info", "line "+strconv.Itoa(i))
	}
	if err := fx.logs.Flush(); err != nil {
		t.Fatal(err)
	}
	openLSPLogFromStatus(fx.h)
	awaitLSPLogShows(t, fx.h, "line 119")
	list := &a.editor.lsp.list
	if _, last := list.Visible(); last != 119 {
		t.Fatalf("the opened tab shows up to row %d, not the newest", last)
	}
	emitLSPLogMessage(a, subject.Segment, "info", "line 120")
	if err := fx.logs.Flush(); err != nil {
		t.Fatal(err)
	}
	awaitLSPLogShows(t, fx.h, "line 120")
	if _, last := list.Visible(); last != 120 {
		t.Fatalf("a new line left the view at row %d", last)
	}

	// Scrolled to the top, a new line leaves the view where the user put it.
	list.ScrollTo(0, ui.ListStart)
	a.invalidator.Invalidate()
	fx.h.settle()
	if first, _ := list.Visible(); first != 0 {
		t.Fatalf("scrolling to the top shows row %d first", first)
	}
	emitLSPLogMessage(a, subject.Segment, "info", "line 121")
	if err := fx.logs.Flush(); err != nil {
		t.Fatal(err)
	}
	fx.h.await("scrolled live record append", func() bool { return len(a.editor.lsp.records) == 122 })
	fx.h.settle()
	if first, _ := list.Visible(); first != 0 {
		t.Fatalf("a new line moved the scrolled view to row %d", first)
	}
}

func TestLSPLogLineColorFollowsTheEventLevel(t *testing.T) {
	fx := newLSPLogHarness(t)
	a := fx.h.app
	for level, want := range map[string]gfx.Color{
		"ERROR": a.theme.Danger,
		"WARN":  a.colors.Warning,
		"INFO":  a.colors.Text,
		"DEBUG": a.colors.Subtle,
		"":      a.colors.Text,
	} {
		if got := a.lspLogColor(level); got != want {
			t.Fatalf("%q lines are colored %v, not %v", level, got, want)
		}
	}
	// The level in brackets stands out from the message: information in the accent color.
	for level, want := range map[string]gfx.Color{
		"ERROR":  a.theme.Danger,
		"WARN":   a.colors.Warning,
		"INFO":   a.colors.Accent,
		"NOTICE": a.colors.Accent,
		"TRACE":  a.colors.Subtle,
	} {
		if got := a.lspLevelColor(level); got != want {
			t.Fatalf("the %q tag is colored %v, not %v", level, got, want)
		}
	}
	// The tab paints the tags and the messages in those colors.
	subject := resolveServerSegment(t, a.kernel, fx.server.session.PluginID)
	emitLSPLogMessage(a, subject.Segment, "info", "indexed")
	emitLSPLogMessage(a, subject.Segment, "warn", "slow")
	emitLSPLogMessage(a, subject.Segment, "error", "crashed")
	if err := fx.logs.Flush(); err != nil {
		t.Fatal(err)
	}
	openLSPLogFromStatus(fx.h)
	awaitLSPLogShows(t, fx.h, "crashed")

	painted := map[string]gfx.Color{}
	for _, label := range fx.h.driver.Snapshot().Labels {
		painted[label.Value] = label.Color
	}
	if got := painted["[INFO]"]; got != a.colors.Accent {
		t.Fatalf("[INFO] tag painted %v, want %v", got, a.colors.Accent)
	}
	if got := painted["[WARN]"]; got != a.colors.Warning {
		t.Fatalf("[WARN] tag painted %v, want %v", got, a.colors.Warning)
	}
	if got := painted["[ERROR]"]; got != a.theme.Danger {
		t.Fatalf("[ERROR] tag painted %v, want %v", got, a.theme.Danger)
	}
	hasLineColor := func(sub string, want gfx.Color) bool {
		for _, label := range fx.h.driver.Snapshot().Labels {
			if strings.Contains(label.Value, sub) && label.Color == want {
				return true
			}
		}
		return false
	}
	if !hasLineColor("indexed", a.colors.Text) || !hasLineColor("slow", a.colors.Warning) || !hasLineColor("crashed", a.theme.Danger) {
		t.Fatal("painted v2 log lines did not follow their record level colors")
	}
}

// The status bar item opens a menu over it that lists each server and acts on all of them;
// its dot takes the color of the server's state.
func TestLSPStatusMenuListsTheServersAndStopsThem(t *testing.T) {
	f := newSemanticFixture(t)
	a := f.h.app
	lang := a.language()
	if a.lspStatusColor() != a.colors.Success {
		t.Fatal("the dot of a ready server is not the success color")
	}
	a.recordServerEvent(f.server, core.BackendEvent{Type: "stateChanged", State: "failed"})
	if a.lspStatusColor() != a.theme.Danger {
		t.Fatal("the dot of a failed server is not the danger color")
	}
	a.recordServerEvent(f.server, core.BackendEvent{Type: "stateChanged", State: "stopped"})
	if a.lspStatusColor() != a.colors.Subtle {
		t.Fatal("the dot of a stopped server is not subdued")
	}
	a.recordServerEvent(f.server, core.BackendEvent{Type: "stateChanged", State: "ready"})

	item := f.h.button(itemLSP)
	f.h.click(center(item))
	f.h.settle()
	if !a.editor.lsp.menu || lspLogTabs(f.p) != 0 {
		t.Fatalf("the click opened the menu %v and %d log tabs", a.editor.lsp.menu, lspLogTabs(f.p))
	}
	plugin := f.server.session.PluginID
	server := f.h.pageHit(plugin).Bounds
	if server.Y+server.Height > item.Y {
		t.Fatalf("the menu's server row %v is not over the status bar item %v", server, item)
	}
	for _, key := range []string{"native.languageServices", "native.restartAllServers", "native.stopAllServers", "desktop.lsp.managePlugins"} {
		if !f.h.shows(i18n.Shared(lang, key)) {
			t.Fatalf("the menu does not show %s", key)
		}
	}
	// The server's submenu opens its log.
	f.h.click(center(server))
	f.h.settle()
	f.h.clickNamed(i18n.Shared(lang, "native.inline.viewLogs"))
	f.h.settle()
	if !f.p.selectedLSPLog(f.p.docs.group) || a.editor.lsp.plugin != plugin || a.editor.lsp.menu {
		t.Fatalf("the submenu did not open the server's log: selected %v plugin %q menu %v", f.p.selectedLSPLog(f.p.docs.group), a.editor.lsp.plugin, a.editor.lsp.menu)
	}

	f.h.click(center(f.h.button(itemLSP)))
	f.h.settle()
	f.h.clickNamed(i18n.Shared(lang, "native.stopAllServers"))
	f.h.settle()
	if servers := a.lspServers(); len(servers) != 0 {
		t.Fatalf("Stop All Servers left %d", len(servers))
	}
	f.h.click(center(f.h.button(itemLSP)))
	f.h.settle()
	if !f.h.shows(i18n.Shared(lang, "native.noRegisteredLanguageServers")) || f.h.shows(i18n.Shared(lang, "native.stopAllServers")) {
		t.Fatal("with no server the menu does not say so")
	}
}

// Unwrapped, a long line keeps one row and the rows scroll sideways to its end; wrapped, the
// rows fit the tab and the long line takes several lines.
func TestLSPLogScrollsSidewaysOrWrapsLongLines(t *testing.T) {
	fx := newLSPLogHarness(t)
	a := fx.h.app
	subject := resolveServerSegment(t, a.kernel, fx.server.session.PluginID)
	emitLSPLogMessage(a, subject.Segment, "info", "short")
	emitLSPLogMessage(a, subject.Segment, "info", "long "+strings.Repeat("abcdefghij", 80))
	if err := fx.logs.Flush(); err != nil {
		t.Fatal(err)
	}
	openLSPLogFromStatus(fx.h)
	awaitLSPLogShows(t, fx.h, "short")

	list := &a.editor.lsp.list
	last := len(a.editor.lsp.rows) - 1
	if list.RowWidth < 600*5 || list.RowHeightAt(last) != lspLogRowHeight {
		t.Fatalf("unwrapped rows are %v wide and the long one %v high", list.RowWidth, list.RowHeightAt(last))
	}
	var at gfx.Rect
	for _, label := range fx.h.driver.Snapshot().Labels {
		if strings.Contains(label.Value, "short") {
			at = label.Bounds
			break
		}
	}
	if at.Width <= 0 {
		t.Fatal("the short line is not painted")
	}
	if err := fx.h.driver.Scroll(gfx.ScrollEvent{X: at.X + 4, Y: at.Y + 4, DeltaX: 10000, Precise: true}); err != nil {
		t.Fatal(err)
	}
	fx.h.settle()
	if list.ScrollX() <= 0 {
		t.Fatal("the rows do not scroll sideways")
	}

	fx.h.clickNamed(i18n.Shared(a.language(), "native.softWraps"))
	fx.h.settle()
	if !a.editor.lsp.wrap || list.RowWidth != 0 || list.ScrollX() != 0 {
		t.Fatalf("wrapping left the rows %v wide, scrolled %v", list.RowWidth, list.ScrollX())
	}
	if list.RowHeightAt(last) <= 2*lspLogRowHeight {
		t.Fatalf("the wrapped long line is %v high", list.RowHeightAt(last))
	}
	if list.RowHeightAt(last-1) > lspLogRowHeight+4 {
		t.Fatalf("the wrapped short line is %v high", list.RowHeightAt(last-1))
	}
}

func TestLSPStatusAndMenuShowFailedServerAndLog(t *testing.T) {
	f := newSemanticFixture(t)
	a := f.h.app
	lang := a.language()
	plugin := f.server.session.PluginID

	a.pluginServerExited(plugin, f.server, errors.New("toolchain too old"))
	f.h.settle()

	if got, want := a.lspStatusText(), i18n.Shared(lang, "desktop.status.lspFailed"); got != want {
		t.Fatalf("lspStatusText() = %q, want %q", got, want)
	}
	if a.lspStatusColor() != a.theme.Danger {
		t.Fatal("the dot of an exited failed server is not the danger color")
	}

	f.h.click(center(f.h.button(itemLSP)))
	f.h.settle()
	if f.h.shows(i18n.Shared(lang, "native.noRegisteredLanguageServers")) {
		t.Fatal("failed server was hidden behind noRegisteredLanguageServers")
	}
	serverRow := f.h.pageHit(plugin).Bounds
	if serverRow.Width <= 0 {
		t.Fatalf("the menu does not list failed server %q", plugin)
	}
	f.h.click(center(serverRow))
	f.h.settle()
	if !f.h.shows("toolchain too old") || !f.h.shows(i18n.Shared(lang, "desktop.lsp.restartServer")) {
		t.Fatal("failed server submenu does not show failure reason and restart action")
	}
	f.h.clickNamed(i18n.Shared(lang, "native.inline.viewLogs"))
	f.h.settle()
	if !f.p.selectedLSPLog(f.p.docs.group) || !f.h.shows("toolchain too old") {
		t.Fatal("opening logs for failed server did not show its error line")
	}
}

// lspLogSubscribeCancellingSink lets a test verify that closing the LSP Logs tab cancels an
// in-flight Subscribe registration without leaking the subscription.
type lspLogSubscribeCancellingSink struct {
	*logstore.Store
	entered   chan struct{}
	release   chan struct{}
	cancelled chan struct{}
}

func (s *lspLogSubscribeCancellingSink) Subscribe(fn func([]logstore.Batch)) func() {
	close(s.entered)
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	select {
	case <-s.release:
	case <-timer.C:
	}
	var once sync.Once
	return func() {
		once.Do(func() { close(s.cancelled) })
	}
}

func TestLSPLogCloseCancelsInFlightSubscription(t *testing.T) {
	client := core.NewClient()
	backing, err := logstore.Open(logstore.Options{Kernel: client, Dir: t.TempDir(), Version: "0.1.0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(backing.Close)

	sink := &lspLogSubscribeCancellingSink{
		Store:     backing,
		entered:   make(chan struct{}),
		release:   make(chan struct{}),
		cancelled: make(chan struct{}),
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	kernel := &semanticTestKernel{testKernel: &testKernel{Client: client}}
	h := newHarnessWithOptions(t, Options{
		Kernel:    kernel,
		Logs:      sink,
		Store:     store.At(dir),
		Languages: []string{"en"},
	})
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(sink.release) }) })
	f := openSemanticFixture(t, h, kernel)

	h.app.openLSPLog(f.p)
	select {
	case <-sink.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("Subscribe was not called")
	}

	h.app.closeLSPLog(f.p)
	releaseOnce.Do(func() { close(sink.release) })

	select {
	case <-sink.cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("closing the LSP Logs tab did not cancel the in-flight subscription")
	}
	h.settle()
}

type lspLogFailingSubjectKernel struct {
	*semanticTestKernel
}

func (k *lspLogFailingSubjectKernel) ResolveEngineLogSubject(context.Context, core.EngineLogSubjectRequest) (core.EngineLogSubject, error) {
	return core.EngineLogSubject{}, errors.New("channel lookup failed")
}

func TestLSPLogChannelErrorSurfacesRetryWithoutPanic(t *testing.T) {
	client := core.NewClient()
	logs, err := logstore.Open(logstore.Options{Kernel: client, Dir: t.TempDir(), Version: "0.1.0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(logs.Close)

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	kernel := &lspLogFailingSubjectKernel{semanticTestKernel: &semanticTestKernel{testKernel: &testKernel{Client: client}}}
	h := newHarnessWithOptions(t, Options{
		Kernel:    kernel,
		Logs:      logs,
		Store:     store.At(dir),
		Languages: []string{"en"},
	})
	f := openSemanticFixture(t, h, kernel.semanticTestKernel)
	h.app.openLSPLog(f.p)
	h.await("channel resolution failure banner", func() bool {
		return h.app.editor.lsp.loadFailed && h.shows(h.app.text.Logs.Retry)
	})
}

type lspLogResubscribeSink struct {
	*logstore.Store
	mu          sync.Mutex
	calls       int
	entered1    chan struct{}
	release1    chan struct{}
	cancelled1  chan struct{}
	subscribed2 chan struct{}
}

func (s *lspLogResubscribeSink) Subscribe(fn func([]logstore.Batch)) func() {
	s.mu.Lock()
	s.calls++
	call := s.calls
	s.mu.Unlock()
	if call == 1 {
		close(s.entered1)
		timer := time.NewTimer(10 * time.Second)
		defer timer.Stop()
		select {
		case <-s.release1:
		case <-timer.C:
		}
		var once sync.Once
		return func() {
			once.Do(func() { close(s.cancelled1) })
		}
	}
	cancel := s.Store.Subscribe(fn)
	if call == 2 {
		close(s.subscribed2)
	}
	return cancel
}

func TestLSPLogReopenWhilePreviousSubscribeInFlightReSubscribes(t *testing.T) {
	client := core.NewClient()
	backing, err := logstore.Open(logstore.Options{Kernel: client, Dir: t.TempDir(), Version: "0.1.0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(backing.Close)
	backing.ConfigureDiagnostics(true)

	sink := &lspLogResubscribeSink{
		Store:       backing,
		entered1:    make(chan struct{}),
		release1:    make(chan struct{}),
		cancelled1:  make(chan struct{}),
		subscribed2: make(chan struct{}),
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	kernel := &semanticTestKernel{testKernel: &testKernel{Client: client}}
	h := newHarnessWithOptions(t, Options{
		Kernel:    kernel,
		Logs:      sink,
		Store:     store.At(dir),
		Languages: []string{"en"},
	})
	var release1Once sync.Once
	t.Cleanup(func() { release1Once.Do(func() { close(sink.release1) }) })
	f := openSemanticFixture(t, h, kernel)
	subject := resolveServerSegment(t, client, f.server.session.PluginID)

	h.app.openLSPLog(f.p)
	select {
	case <-sink.entered1:
	case <-time.After(5 * time.Second):
		t.Fatal("first Subscribe did not start")
	}

	h.app.closeLSPLog(f.p)
	h.app.openLSPLog(f.p)
	select {
	case <-sink.subscribed2:
	case <-time.After(5 * time.Second):
		t.Fatal("reopening LSP Logs did not start a replacement Subscribe while previous was in flight")
	}

	release1Once.Do(func() { close(sink.release1) })
	select {
	case <-sink.cancelled1:
	case <-time.After(5 * time.Second):
		t.Fatal("superseded Subscribe registration was not cancelled")
	}

	emitLSPLogMessage(h.app, subject.Segment, "info", "resubscribed live msg")
	h.await("reopened LSP Logs receives live record", func() bool {
		return h.shows("resubscribed live msg")
	})
}

type lspLogBatchInterceptSink struct {
	*logstore.Store
	mu             sync.Mutex
	holdWindowOnce bool
	windowEntered  chan struct{}
	windowRelease  chan struct{}
	holdBatchOnce  bool
	batchEntered   chan struct{}
	batchRelease   chan struct{}
	failBatchErr   error
	liveNotifyCh   chan struct{}
}

func (s *lspLogBatchInterceptSink) Subscribe(fn func([]logstore.Batch)) func() {
	return s.Store.Subscribe(func(batch []logstore.Batch) {
		fn(batch)
		s.mu.Lock()
		ch := s.liveNotifyCh
		s.liveNotifyCh = nil
		s.mu.Unlock()
		if ch != nil {
			close(ch)
		}
	})
}

func (s *lspLogBatchInterceptSink) QueryWindow(ctx context.Context, query logstore.Query) (logstore.Collection, error) {
	s.mu.Lock()
	hold := s.holdWindowOnce
	if hold {
		s.holdWindowOnce = false
	}
	entered := s.windowEntered
	release := s.windowRelease
	s.mu.Unlock()
	if hold {
		close(entered)
		timer := time.NewTimer(10 * time.Second)
		defer timer.Stop()
		select {
		case <-release:
		case <-ctx.Done():
		case <-timer.C:
		}
	}
	return s.Store.QueryWindow(ctx, query)
}

func (s *lspLogBatchInterceptSink) QueryWindowBatch(ctx context.Context, batches []logstore.Batch, query logstore.Query) (core.LogQueryResult, error) {
	s.mu.Lock()
	hold := s.holdBatchOnce
	if hold {
		s.holdBatchOnce = false
	}
	entered := s.batchEntered
	release := s.batchRelease
	failErr := s.failBatchErr
	if hold {
		s.failBatchErr = nil
	}
	s.mu.Unlock()
	if hold {
		close(entered)
		timer := time.NewTimer(10 * time.Second)
		defer timer.Stop()
		select {
		case <-release:
		case <-ctx.Done():
		case <-timer.C:
		}
		if failErr != nil {
			return core.LogQueryResult{}, failErr
		}
	}
	return s.Store.QueryWindowBatch(ctx, batches, query)
}

func TestLSPLogFilterErrorDiscardsLiveQueueAndStaleBatchError(t *testing.T) {
	client := core.NewClient()
	backing, err := logstore.Open(logstore.Options{Kernel: client, Dir: t.TempDir(), Version: "0.1.0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(backing.Close)
	backing.ConfigureDiagnostics(true)

	sink := &lspLogBatchInterceptSink{
		Store:        backing,
		batchEntered: make(chan struct{}),
		batchRelease: make(chan struct{}),
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	kernel := &semanticTestKernel{testKernel: &testKernel{Client: client}}
	h := newHarnessWithOptions(t, Options{
		Kernel:    kernel,
		Logs:      sink,
		Store:     store.At(dir),
		Languages: []string{"en"},
	})
	var releaseBatchOnce sync.Once
	t.Cleanup(func() { releaseBatchOnce.Do(func() { close(sink.batchRelease) }) })
	h.app.editor.lsp.debounce = 0
	h.app.editor.lsp.debounceSet = true
	f := openSemanticFixture(t, h, kernel)
	subject := resolveServerSegment(t, client, f.server.session.PluginID)

	h.app.openLSPLog(f.p)
	h.await("subscribed to LSP log channel", func() bool {
		h.app.editor.lsp.liveMu.Lock()
		defer h.app.editor.lsp.liveMu.Unlock()
		return h.app.editor.lsp.unsubscribe != nil && !h.app.editor.lsp.queryPending
	})

	// 1) Syntax filter errors must not queue unbounded live batches in liveQueue.
	h.app.replaceLSPLogFilter("text ~= \"unterminated")
	h.await("syntax error banner shown", func() bool {
		return len(h.app.editor.lsp.filterErrors) > 0 && !h.app.editor.lsp.queryPending
	})

	liveCh := make(chan struct{})
	sink.mu.Lock()
	sink.liveNotifyCh = liveCh
	sink.mu.Unlock()
	emitLSPLogMessage(h.app, subject.Segment, "info", "emitted during syntax error")
	select {
	case <-liveCh:
	case <-time.After(5 * time.Second):
		t.Fatal("live notification was not delivered")
	}
	h.settle()
	if len(h.app.editor.lsp.liveQueue) != 0 {
		t.Fatalf("expected liveQueue to stay empty during filter error, got %d batch(es)", len(h.app.editor.lsp.liveQueue))
	}

	// Clearing the broken filter reloads from QueryWindow cleanly.
	h.app.replaceLSPLogFilter("")
	h.await("recovered record loaded after clearing broken filter", func() bool {
		return h.shows("emitted during syntax error")
	})

	// 2) Stale QueryWindowBatch failure from an older queryGen must not mark current view failed.
	sink.mu.Lock()
	sink.holdBatchOnce = true
	sink.failBatchErr = errors.New("stale batch timeout")
	sink.mu.Unlock()
	emitLSPLogMessage(h.app, subject.Segment, "warn", "triggers stale batch")
	h.await("QueryWindowBatch entered", func() bool {
		select {
		case <-sink.batchEntered:
			return true
		default:
			return false
		}
	})

	h.app.setLSPLogMinLevel(core.LevelWarn)
	releaseBatchOnce.Do(func() { close(sink.batchRelease) })
	h.await("new generation query settles without stale error", func() bool {
		return !h.app.editor.lsp.queryPending && !h.app.editor.lsp.liveBusy && h.shows("triggers stale batch")
	})
	if h.app.editor.lsp.loadFailed {
		t.Fatal("stale QueryWindowBatch error marked the active query generation failed")
	}

	emitLSPLogMessage(h.app, subject.Segment, "error", "post-stale live works")
	h.await("live tailing continues after ignored stale batch error", func() bool {
		return h.shows("post-stale live works")
	})
}

func TestLSPLogClearWhileQueryPendingPreservesMinLevelOnLiveBatch(t *testing.T) {
	client := core.NewClient()
	backing, err := logstore.Open(logstore.Options{Kernel: client, Dir: t.TempDir(), Version: "0.1.0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(backing.Close)
	backing.ConfigureDiagnostics(true)

	sink := &lspLogBatchInterceptSink{
		Store:         backing,
		windowEntered: make(chan struct{}),
		windowRelease: make(chan struct{}),
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	kernel := &semanticTestKernel{testKernel: &testKernel{Client: client}}
	h := newHarnessWithOptions(t, Options{
		Kernel:    kernel,
		Logs:      sink,
		Store:     store.At(dir),
		Languages: []string{"en"},
	})
	var releaseWindowOnce sync.Once
	t.Cleanup(func() { releaseWindowOnce.Do(func() { close(sink.windowRelease) }) })
	f := openSemanticFixture(t, h, kernel)
	subject := resolveServerSegment(t, client, f.server.session.PluginID)

	h.app.openLSPLog(f.p)
	h.await("initial query settled", func() bool {
		h.app.editor.lsp.liveMu.Lock()
		defer h.app.editor.lsp.liveMu.Unlock()
		return h.app.editor.lsp.unsubscribe != nil && !h.app.editor.lsp.queryPending && h.app.editor.lsp.activeQuery.Session != ""
	})

	// Hold the next QueryWindow (triggered by switching to ERROR min level).
	sink.mu.Lock()
	sink.holdWindowOnce = true
	sink.mu.Unlock()
	h.app.setLSPLogMinLevel(core.LevelError)
	select {
	case <-sink.windowEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("ERROR QueryWindow did not enter")
	}

	// Clear View while the ERROR query is still pending, then release the stalled query.
	h.app.clearLSPLogView()
	releaseWindowOnce.Do(func() { close(sink.windowRelease) })
	h.await("refreshed ERROR query settled after clear", func() bool {
		return !h.app.editor.lsp.queryPending && len(h.app.editor.lsp.activeQuery.Levels) == 1 && h.app.editor.lsp.activeQuery.Levels[0] == core.LevelError
	})

	h.app.recordEngineFact(core.LevelDebug, "lsp.stderr.received", map[string]any{
		"server":     subject.Segment,
		"diagnostic": "post-clear debug hidden",
	})
	emitLSPLogMessage(h.app, subject.Segment, "error", "post-clear error shown")
	h.await("ERROR live record shown after clear-while-pending", func() bool {
		return h.shows("post-clear error shown")
	})
	if h.shows("post-clear debug hidden") {
		t.Fatal("DEBUG live record leaked after Clear View while ERROR query was pending")
	}
}

func TestLSPLogRetainsStderrWhenDetailedDiagnosticsAreOff(t *testing.T) {
	fx := newLSPLogHarness(t, "en")
	a := fx.h.app
	fx.logs.ConfigureDiagnostics(false)
	if _, _, on := fx.logs.Diagnostics(); on {
		t.Fatal("detailed diagnostics stayed on")
	}

	subject := resolveServerSegment(t, a.kernel, fx.server.session.PluginID)
	a.recordEngineFact(core.LevelDebug, "lsp.stderr.received", map[string]any{
		"server":     subject.Segment,
		"diagnostic": "stderr retained with diagnostics off",
	})
	// Ordinary DEBUG records must remain suppressed while detailed diagnostics are off.
	emitLSPLogMessage(a, subject.Segment, "debug", "ordinary debug dropped while off")
	emitLSPLogMessage(a, subject.Segment, "info", "info visible alongside stderr")
	if err := fx.logs.Flush(); err != nil {
		t.Fatal(err)
	}

	openLSPLogFromStatus(fx.h)
	fx.h.await("stderr and info appear with diagnostics off", func() bool {
		return fx.h.shows("stderr retained with diagnostics off") && fx.h.shows("info visible alongside stderr")
	})
	if fx.h.shows("ordinary debug dropped while off") {
		t.Fatal("ordinary DEBUG log leaked when detailed diagnostics were off")
	}

	// Live stderr lines emitted while the tab is open must also appear when diagnostics are off.
	a.recordEngineFact(core.LevelDebug, "lsp.stderr.received", map[string]any{
		"server":     subject.Segment,
		"diagnostic": "live stderr while diagnostics off",
	})
	awaitLSPLogShows(t, fx.h, "live stderr while diagnostics off")
}

func TestLSPLogClearWhileFilteredPreservesHiddenRecords(t *testing.T) {
	fx := newLSPLogHarness(t, "en")
	a := fx.h.app
	fx.logs.ConfigureDiagnostics(false)

	subject := resolveServerSegment(t, a.kernel, fx.server.session.PluginID)
	emitLSPLogMessage(a, subject.Segment, "info", "pre-clear info alpha")
	a.recordEngineFact(core.LevelDebug, "lsp.stderr.received", map[string]any{
		"server":     subject.Segment,
		"diagnostic": "pre-clear stderr detail",
	})
	emitLSPLogMessage(a, subject.Segment, "warn", "pre-clear warn alpha")
	emitLSPLogMessage(a, subject.Segment, "error", "pre-clear error alpha")
	emitLSPLogMessage(a, subject.Segment, "info", "pre-clear info beta")
	if err := fx.logs.Flush(); err != nil {
		t.Fatal(err)
	}

	openLSPLogFromStatus(fx.h)
	fx.h.await("initial records loaded", func() bool {
		return fx.h.shows("pre-clear info alpha") && fx.h.shows("pre-clear stderr detail") && fx.h.shows("pre-clear error alpha")
	})

	// 1) Filter to WARN+ and click Clear View: only WARN/ERROR were visible, so INFO/stderr stay intact.
	a.setLSPLogMinLevel(core.LevelWarn)
	fx.h.await("min level WARN hides info/stderr", func() bool {
		return fx.h.shows("pre-clear warn alpha") && !fx.h.shows("pre-clear info alpha")
	})
	a.clearLSPLogView()
	fx.h.settle()
	if fx.h.shows("pre-clear warn alpha") || fx.h.shows("pre-clear error alpha") {
		t.Fatal("Clear View did not hide visible WARN/ERROR records")
	}

	// Widening minLevel back to DEBUG reveals previously filtered-out INFO and stderr records,
	// while keeping the cleared WARN/ERROR records hidden.
	a.setLSPLogMinLevel(core.LevelDebug)
	fx.h.await("widened level reveals previously hidden info and stderr", func() bool {
		return fx.h.shows("pre-clear info alpha") && fx.h.shows("pre-clear stderr detail") && fx.h.shows("pre-clear info beta")
	})
	if fx.h.shows("pre-clear warn alpha") || fx.h.shows("pre-clear error alpha") {
		t.Fatal("widening minLevel resurrected WARN/ERROR records that were visible when Clear View ran")
	}

	// 2) Filter by text expression "beta" and click Clear View: only "pre-clear info beta" is cleared.
	a.replaceLSPLogFilter("beta")
	fx.h.await("text filter shows only beta", func() bool {
		return fx.h.shows("pre-clear info beta") && !fx.h.shows("pre-clear info alpha")
	})
	a.clearLSPLogView()
	fx.h.settle()

	a.replaceLSPLogFilter("")
	fx.h.await("clearing text filter reveals previously filtered-out alpha and stderr", func() bool {
		return fx.h.shows("pre-clear info alpha") && fx.h.shows("pre-clear stderr detail")
	})
	if fx.h.shows("pre-clear info beta") || fx.h.shows("pre-clear warn alpha") {
		t.Fatal("clearing text filter resurrected records that were visible when Clear View ran")
	}
}

type multiProjectLSPKernel struct {
	*testKernel
	mu       sync.Mutex
	nextID   int
	subjects map[string]core.EngineLogSubject
	queues   map[string]chan core.BackendEvent
	failures map[string]error
}

func (k *multiProjectLSPKernel) StartPluginLanguageServer(ctx context.Context, req core.PluginBackendStart) (core.PluginBackendStarted, error) {
	subject, err := k.ResolveEngineLogSubject(ctx, core.EngineLogSubjectRequest{
		Role:       "language_server",
		ProviderID: req.ProviderID,
		PluginID:   req.PluginID,
	})
	if err != nil {
		return core.PluginBackendStarted{}, err
	}
	k.mu.Lock()
	k.nextID++
	sessionID := "multi-lsp-session-" + strconv.Itoa(k.nextID)
	if k.subjects == nil {
		k.subjects = make(map[string]core.EngineLogSubject)
	}
	if k.queues == nil {
		k.queues = make(map[string]chan core.BackendEvent)
	}
	k.subjects[sessionID] = subject
	ch := make(chan core.BackendEvent, 16)
	k.queues[sessionID] = ch
	k.mu.Unlock()
	ch <- core.BackendEvent{Type: "stateChanged", State: "ready", ProviderID: req.ProviderID, SessionID: sessionID}
	return core.PluginBackendStarted{Channel: subject.Channel, SessionID: sessionID, State: "ready"}, nil
}

func (k *multiProjectLSPKernel) WaitBackendEvents(ctx context.Context, session string, _ int) ([]core.BackendEvent, error) {
	k.mu.Lock()
	ch := k.queues[session]
	k.mu.Unlock()
	if ch == nil {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	select {
	case ev, ok := <-ch:
		if !ok {
			k.mu.Lock()
			err := k.failures[session]
			k.mu.Unlock()
			if err != nil {
				return nil, err
			}
			return nil, errors.New("session ended")
		}
		return []core.BackendEvent{ev}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (k *multiProjectLSPKernel) failSession(sessionID string, err error) {
	k.mu.Lock()
	if k.failures == nil {
		k.failures = make(map[string]error)
	}
	k.failures[sessionID] = err
	ch := k.queues[sessionID]
	delete(k.queues, sessionID)
	k.mu.Unlock()
	if ch != nil {
		close(ch)
	}
}

func (k *multiProjectLSPKernel) StopPluginBackend(context.Context, string, int) (core.PluginBackendStopReceipt, error) {
	return core.PluginBackendStopReceipt{State: "stopped", Disposable: true}, nil
}
func (k *multiProjectLSPKernel) DestroyPluginBackend(context.Context, string) (core.PluginBackendDestroyReceipt, error) {
	return core.PluginBackendDestroyReceipt{Destroyed: true, State: "stopped"}, nil
}
func (k *multiProjectLSPKernel) SetDetailedDiagnostics(context.Context, string, bool) error {
	return nil
}

func (k *multiProjectLSPKernel) emitLog(sessionID string, level core.LogLevel, event string, fields map[string]any) {
	k.mu.Lock()
	subject := k.subjects[sessionID]
	ch := k.queues[sessionID]
	k.mu.Unlock()
	cloned := make(map[string]any, len(fields)+1)
	for key, val := range fields {
		cloned[key] = val
	}
	cloned["server"] = subject.Segment
	raw, err := json.Marshal(cloned)
	if err != nil {
		panic(err)
	}
	ch <- core.BackendEvent{
		Type:      "log",
		Channel:   subject.Channel,
		SessionID: sessionID,
		Event:     event,
		Level:     string(level),
		Fields:    raw,
	}
}

func TestLSPLogIsolatesSameSyntheticPluginAcrossOpenProjects(t *testing.T) {
	const pluginID = "dev.lithe.test.lsplog"
	manifest := `{
  "schemaVersion": 0,
  "id": "dev.lithe.test.lsplog",
  "displayName": "Synthetic Multi-Project LSP",
  "version": "1.0.0",
  "pluginAPIVersion": 0,
  "requires": {"languages": 0, "languageServers": 0},
  "vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
  "permissions": ["languageServer.launch", "process.run"],
  "activationEvents": ["onLanguage:mocklang"],
  "languages": [{"id": "mocklang", "displayName": "MockLang", "fileExtensions": ["mock"]}],
  "languageServers": [{
    "languageID": "mocklang",
    "languageIdentifier": "mocklang",
    "launch": {"kind": "packaged", "path": "bin/server"}
  }]
}`

	client := core.NewClient()
	logs, err := logstore.Open(logstore.Options{Kernel: client, Dir: t.TempDir(), Version: "0.1.0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(logs.Close)
	logs.ConfigureDiagnostics(false)

	prefDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(prefDir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	prefs := store.At(prefDir)
	if err := pluginstate.New(prefs).SetEnabled(pluginID, true); err != nil {
		t.Fatal(err)
	}

	pluginRoot := t.TempDir()
	pkgDir := filepath.Join(pluginRoot, pluginID, "1.0.0")
	if err := os.MkdirAll(filepath.Join(pkgDir, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "plugin.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	copyTestBinary(t, filepath.Join(pkgDir, "bin", "server"))

	kernel := &multiProjectLSPKernel{testKernel: &testKernel{Client: client}}
	h := newHarnessWithOptions(t, Options{
		Kernel:       kernel,
		PluginKernel: kernel,
		PluginRoot:   pluginRoot,
		Logs:         logs,
		Store:        prefs,
		Languages:    []string{"en"},
	})
	h.app.settings.ProjectOpenDestination = settingswindow.ProjectOpenThisWindow
	t.Cleanup(func() {
		h.disposeTabs()
		h.app.stopAllPluginServers()
	})
	h.app.reloadPluginLanguages()
	h.settle()

	projA := filepath.Join(t.TempDir(), "alpha")
	projB := filepath.Join(t.TempDir(), "beta")
	for _, root := range []string{projA, projB} {
		if err := os.MkdirAll(root, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "main.mock"), []byte("code\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	openSyntheticFile := func(tab *App, root, label string) *pluginServer {
		t.Helper()
		filename := filepath.Join(root, "main.mock")
		h.await(label+" mock language registered", func() bool {
			language, ok := tab.syntaxRegistry().PluginForPath(filename)
			return ok && language.ID == "mocklang"
		})
		tab.editor.lsp.debounce = 0
		tab.editor.lsp.debounceSet = true
		tab.openFile(tab.project, filename)
		var server *pluginServer
		h.await(label+" synthetic LSP server ready", func() bool {
			tab.pluginServerMu.Lock()
			defer tab.pluginServerMu.Unlock()
			server = tab.pluginServers[pluginID]
			return server != nil && server.isReady()
		})
		return server
	}

	h.open(projA)
	tabA := h.app
	serverA := openSyntheticFile(tabA, projA, "project A")

	// Open project B in a second tab sharing the window's logstore.Store and start the same plugin.
	tabA.openProject(projB)
	h.await("project B tab active", func() bool {
		return len(tabA.sessions.list) == 2 && tabA.sessions.active != tabA && tabA.sessions.active.project != nil
	})
	tabB := tabA.sessions.active
	serverB := openSyntheticFile(tabB, projB, "project B")

	if serverA.session.Session.Channel == "" || serverB.session.Session.Channel == "" {
		t.Fatalf("missing channels: A=%q B=%q", serverA.session.Session.Channel, serverB.session.Session.Channel)
	}
	if serverA.session.Session.Channel == serverB.session.Session.Channel {
		t.Fatalf("projects shared channel %q despite distinct workspaces", serverA.session.Session.Channel)
	}

	// Emit stderr + info logs from both running servers through ServeLanguageSession -> recordEngineFact -> shared logstore.
	kernel.emitLog(serverA.session.Session.ID, core.LevelDebug, "lsp.stderr.received", map[string]any{
		"diagnostic": "alpha stderr isolated",
	})
	kernel.emitLog(serverA.session.Session.ID, core.LevelInfo, "lsp.message.logged", map[string]any{
		"severity":   "info",
		"diagnostic": "alpha info isolated",
	})
	kernel.emitLog(serverB.session.Session.ID, core.LevelDebug, "lsp.stderr.received", map[string]any{
		"diagnostic": "beta stderr isolated",
	})
	kernel.emitLog(serverB.session.Session.ID, core.LevelInfo, "lsp.message.logged", map[string]any{
		"severity":   "info",
		"diagnostic": "beta info isolated",
	})
	if err := logs.Flush(); err != nil {
		t.Fatal(err)
	}

	// Project B's LSP Logs tab shows only Project B's records.
	tabB.openLSPLog(tabB.project)
	h.await("project B LSP log shows beta records", func() bool {
		return h.shows("beta stderr isolated") && h.shows("beta info isolated")
	})
	if h.shows("alpha stderr isolated") || h.shows("alpha info isolated") {
		t.Fatal("project B LSP Logs tab mixed in project A records")
	}

	// Switch to Project A and open its LSP Logs tab: shows only Project A's records.
	tabA.sessions.activate(tabA)
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	tabA.openLSPLog(tabA.project)
	h.await("project A LSP log shows alpha records", func() bool {
		return h.shows("alpha stderr isolated") && h.shows("alpha info isolated")
	})
	if h.shows("beta stderr isolated") || h.shows("beta info isolated") {
		t.Fatal("project A LSP Logs tab mixed in project B records")
	}

	// Live logs emitted on Project B while Project A is viewing its LSP Logs tab must not appear in A.
	kernel.emitLog(serverB.session.Session.ID, core.LevelInfo, "lsp.message.logged", map[string]any{
		"severity":   "info",
		"diagnostic": "beta live isolated",
	})
	if err := logs.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if h.shows("beta live isolated") {
		t.Fatal("project B live record leaked into project A LSP Logs tab")
	}

	// Closing and reopening Project B in the same desktop session allocates a fresh ContextID
	// for lifecycle checks, yet preserves the opaque WorkspaceID log channel so earlier logs
	// from Project B remain visible alongside post-reopen logs (without mixing Project A).
	prevContextID := serverB.session.ContextID
	prevWorkspaceID := serverB.session.WorkspaceID
	prevChannel := serverB.session.Session.Channel
	fileB := filepath.Join(projB, "main.mock")
	tabB.closeDocument(tabB.project, tabB.project.docs.byPath(fileB).id)
	h.await("project B document closed before session restore", func() bool {
		return tabB.project.docs.byPath(fileB) == nil
	})
	tabB.closeProject()
	h.await("project B tab closed", func() bool {
		return len(tabA.sessions.list) == 1 && tabB.project == nil
	})
	tabA.openProject(projB)
	h.await("reopened project B tab active", func() bool {
		return len(tabA.sessions.list) == 2 && tabA.sessions.active != tabA && tabA.sessions.active.project != nil
	})
	tabB2 := tabA.sessions.active
	serverB2 := openSyntheticFile(tabB2, projB, "reopened project B")

	if serverB2.session.ContextID == prevContextID {
		t.Fatalf("reopening project B reused ephemeral ContextID %q", prevContextID)
	}
	if serverB2.session.WorkspaceID == "" || serverB2.session.WorkspaceID != prevWorkspaceID {
		t.Fatalf("reopening project B changed WorkspaceID from %q to %q", prevWorkspaceID, serverB2.session.WorkspaceID)
	}
	if serverB2.session.Session.Channel != prevChannel {
		t.Fatalf("reopening project B changed channel from %q to %q", prevChannel, serverB2.session.Session.Channel)
	}
	kernel.emitLog(serverB2.session.Session.ID, core.LevelInfo, "lsp.message.logged", map[string]any{
		"severity":   "info",
		"diagnostic": "beta after reopen",
	})
	if err := logs.Flush(); err != nil {
		t.Fatal(err)
	}
	tabB2.openLSPLog(tabB2.project)
	h.await("reopened project B LSP log shows earlier and new beta records", func() bool {
		return h.shows("beta stderr isolated") && h.shows("beta info isolated") && h.shows("beta live isolated") && h.shows("beta after reopen")
	})
	if h.shows("alpha stderr isolated") || h.shows("alpha info isolated") {
		t.Fatal("reopened project B LSP Logs tab mixed in project A records")
	}

	// Failed server in Project A keeps Project A's scoped channel without mixing Project B's logs.
	tabA.sessions.activate(tabA)
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	kernel.failSession(serverA.session.Session.ID, errors.New("alpha crashed"))
	h.await("failed server view in project A shows crash and alpha logs", func() bool {
		return h.shows("alpha crashed") && h.shows("alpha info isolated")
	})
	if h.shows("beta info isolated") || h.shows("beta after reopen") {
		t.Fatal("failed server view in project A mixed project B logs")
	}
}
