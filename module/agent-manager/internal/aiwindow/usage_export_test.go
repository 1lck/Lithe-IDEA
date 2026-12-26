package aiwindow

import (
	"context"
	"encoding/csv"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// savePanel stands in for the system's save panel: it answers path, and keeps what it was asked.
type savePanel struct {
	path      string
	err       error
	asked     int
	title     string
	suggested string
}

func (p *savePanel) save(title, suggested string) (string, error) {
	p.asked++
	p.title, p.suggested = title, suggested
	return p.path, p.err
}

// readCSV is the records of the file at path.
func readCSV(t *testing.T, path string) [][]string {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	records, err := csv.NewReader(file).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return records
}

// column is the index of the column named name in the file's header.
func column(t *testing.T, name string) int {
	t.Helper()
	for i, header := range exportCSVHeader {
		if header == name {
			return i
		}
	}
	t.Fatalf("no column %q", name)
	return -1
}

func TestUsageExportWritesTheShownRequestsAsCSV(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageUsage)
	panel := &savePanel{path: filepath.Join(t.TempDir(), "usage.csv")}
	m.opts.SaveFile = panel.save
	from := since(period7d, testNow)

	m.exportCSV()
	// A second press while the first runs does nothing.
	m.exportCSV()
	if m.usage.export.phase != exportRunning {
		t.Fatalf("phase = %d", m.usage.export.phase)
	}
	settle(t, m)
	calls, _ := callsSince(from)
	e := m.usage.export
	if panel.asked != 1 || e.phase != exportSaved || e.rows != int(calls) || e.total != calls || e.truncated() {
		t.Fatalf("asked %d times, export = %+v (want %d rows)", panel.asked, e, calls)
	}
	if panel.suggested != "lithe-usage-20261123-20261129.csv" || panel.title == "" {
		t.Fatalf("the panel was asked for %q, %q", panel.title, panel.suggested)
	}

	records := readCSV(t, panel.path)
	if !reflect.DeepEqual(records[0], exportCSVHeader) || len(records) != int(calls)+1 {
		t.Fatalf("%d records, header %v", len(records), records[0])
	}
	newest := testCalls()[0].Call.StartedAtMs
	if got := records[1][column(t, "startedAt")]; got != time.UnixMilli(newest).UTC().Format(time.RFC3339Nano) {
		t.Fatalf("the first row starts at %s: the newest request comes first", got)
	}
	failed := 0
	for _, record := range records[1:] {
		if len(record) != len(exportCSVHeader) {
			t.Fatalf("a row has %d columns", len(record))
		}
		if record[column(t, "status")] == "failed" {
			failed++
			if record[column(t, "errorCategory")] != "rateLimited" || record[column(t, "tokensPerSecond")] != "" {
				t.Fatalf("failed row = %v", record)
			}
		}
	}
	if failed != 1 {
		t.Fatalf("%d failed rows", failed)
	}
	if runtime.GOOS != "windows" {
		// Requests hold prompts' directories and session ids: a new file is the user's alone, whatever
		// the folder's other files are, and nothing widens it.
		info, err := os.Stat(panel.path)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("the file is %v, %v: want a file only its owner reads", info, err)
		}
	}
	// Nothing is left beside it, and the log holds no failure.
	if entries, _ := os.ReadDir(filepath.Dir(panel.path)); len(entries) != 1 {
		t.Fatalf("the folder holds %d files", len(entries))
	}
	if len(log.failures) != 0 {
		t.Fatalf("failures = %v", log.failures)
	}
}

func TestUsageExportKeepsTheFiltersAndThePeriodOfTheOverview(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	panel := &savePanel{path: filepath.Join(t.TempDir(), "usage.csv")}
	m.opts.SaveFile = panel.save

	m.setFilter(usageFilter{providers: []string{"second-provider"}})
	settle(t, m)
	m.setCustomRange(novDay(24), novDay(27))
	settle(t, m)
	m.exportCSV()
	settle(t, m)
	query := source.callsQueries[len(source.callsQueries)-1]
	if !reflect.DeepEqual(query.Providers, []string{"second-provider"}) || query.SinceMs != novDay(24).UnixMilli() || query.UntilMs != novDay(28).UnixMilli() ||
		query.Limit != agents.MaxCallsPage || query.Offset != 0 {
		t.Fatalf("calls query = %+v", query)
	}
	if panel.suggested != "lithe-usage-20261124-20261127.csv" {
		t.Fatalf("suggested name = %q", panel.suggested)
	}
	want, _ := countCalls(novDay(24).UnixMilli(), novDay(28).UnixMilli(), func(row agents.CallRow) bool { return row.Call.Provider == "second-provider" })
	records := readCSV(t, panel.path)
	if len(records) != int(want)+1 || want == 0 {
		t.Fatalf("%d records, want %d and a header", len(records), want)
	}
	for _, record := range records[1:] {
		if record[column(t, "provider")] != "second-provider" {
			t.Fatalf("a row of another provider: %v", record)
		}
	}
}

func TestUsageExportReadsEveryPageCoreHolds(t *testing.T) {
	source := newFakeSource()
	// 1,203 requests in the last seven days: three pages of at most 500.
	base := testCalls()[0]
	source.calls = nil
	for i := 0; i < 1203; i++ {
		row := base
		row.Call.Key = "bulk-" + strconv.Itoa(i)
		row.Call.StartedAtMs = base.Call.StartedAtMs - int64(i)*1000
		source.calls = append(source.calls, row)
	}
	m, _ := startedModel(t, source, PageUsage)
	panel := &savePanel{path: filepath.Join(t.TempDir(), "usage.csv")}
	m.opts.SaveFile = panel.save

	m.exportCSV()
	settle(t, m)
	var offsets []int
	for _, query := range source.callsQueries {
		offsets = append(offsets, query.Offset)
		// An export never has Core read the prompts through the plugins.
		if query.Previews {
			t.Fatalf("an export page asked for previews: %+v", query)
		}
	}
	if e := m.usage.export; e.phase != exportSaved || e.rows != 1203 || e.total != 1203 || !reflect.DeepEqual(offsets, []int{0, 500, 1000}) {
		t.Fatalf("export = %+v, pages at %v", e, offsets)
	}
	if records := readCSV(t, panel.path); len(records) != 1204 {
		t.Fatalf("%d records", len(records))
	}
}

func TestUsageExportCanceledPanelEndsQuietly(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageUsage)
	dir := t.TempDir()
	panel := &savePanel{}
	m.opts.SaveFile = panel.save

	m.exportCSV()
	settle(t, m)
	if m.usage.export.phase != exportIdle || len(log.failures) != 0 || len(source.callsQueries) != 0 {
		t.Fatalf("export = %+v, failures %v, %d reads", m.usage.export, log.failures, len(source.callsQueries))
	}
	// A window without a way to ask where to save has no export.
	m.opts.SaveFile = nil
	m.exportCSV()
	settle(t, m)
	if m.usage.export.phase != exportIdle {
		t.Fatalf("export without a panel = %+v", m.usage.export)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatal("a canceled export wrote a file")
	}
}

func TestUsageExportFailureLeavesNoFileAndLogsOnlyItsCode(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageUsage)
	dir := t.TempDir()
	panel := &savePanel{path: filepath.Join(dir, "usage.csv")}
	m.opts.SaveFile = panel.save

	// Core fails while the pages are read: nothing is left, not even the half-written file.
	source.fail["Calls"] = &core.Error{Command: "agentSessions.calls", Code: core.CodeProcessFailed, Message: "private detail"}
	m.exportCSV()
	settle(t, m)
	if e := m.usage.export; e.phase != exportFailed || e.code != string(core.CodeProcessFailed) {
		t.Fatalf("export = %+v", e)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("the folder holds %d files after a failed export", len(entries))
	}
	if want := [][2]string{{"aiWindow.usage.export", string(core.CodeProcessFailed)}}; !reflect.DeepEqual(log.failures, want) {
		t.Fatalf("failures = %v", log.failures)
	}

	// The folder is gone: the file cannot be made, and the code says so without a path.
	panel.path = filepath.Join(dir, "missing", "usage.csv")
	log.failures = nil
	m.exportCSV()
	settle(t, m)
	if e := m.usage.export; e.phase != exportFailed || e.code != "unknown" || len(log.failures) != 1 {
		t.Fatalf("export = %+v, failures %v", e, log.failures)
	}

	// A failure does not stop the next try: it runs again and saves.
	delete(source.fail, "Calls")
	panel.path = filepath.Join(dir, "usage.csv")
	m.exportCSV()
	settle(t, m)
	if m.usage.export.phase != exportSaved {
		t.Fatalf("export after the failures = %+v", m.usage.export)
	}
}

func TestUsageExportTruncatedWhenCoreHoldsMoreThanItPages(t *testing.T) {
	for _, test := range []struct {
		e    exportModel
		want bool
	}{
		{exportModel{phase: exportSaved, rows: 5, total: 9}, true},
		{exportModel{phase: exportSaved, rows: 9, total: 9}, false},
		{exportModel{phase: exportRunning, rows: 5, total: 9}, false},
		{exportModel{}, false},
	} {
		if got := test.e.truncated(); got != test.want {
			t.Errorf("%+v truncated = %v", test.e, got)
		}
	}
}

func TestUsageExportNameIsTheDaysOfThePeriod(t *testing.T) {
	for _, test := range []struct {
		from, until int64
		want        string
	}{
		{0, 0, "lithe-usage-all.csv"},
		{novDay(23).UnixMilli(), 0, "lithe-usage-20261123-20261129.csv"},
		{novDay(23).UnixMilli(), novDay(27).UnixMilli(), "lithe-usage-20261123-20261126.csv"},
		{novDay(29).UnixMilli(), novDay(30).UnixMilli(), "lithe-usage-20261129-20261129.csv"},
	} {
		if got := exportName(test.from, test.until, testNow); got != test.want {
			t.Errorf("exportName(%d, %d) = %q, want %q", test.from, test.until, got, test.want)
		}
	}
}

func TestUsageExportCellsAreNeverFormulas(t *testing.T) {
	for text, want := range map[string]string{
		"":          "",
		"plain":     "plain",
		"a=b":       "a=b",
		"=SUM(A1)":  "'=SUM(A1)",
		"+1":        "'+1",
		"-1":        "'-1",
		"@cmd":      "'@cmd",
		"\tcell":    "'\tcell",
		"\rcell":    "'\rcell",
		"/home/me":  "/home/me",
		"gpt-5 -x":  "gpt-5 -x",
		"é=":        "é=",
		"(=nothing": "(=nothing",
	} {
		if got := safeCell(text); got != want {
			t.Errorf("safeCell(%q) = %q, want %q", text, got, want)
		}
	}

	// A model named like a formula, from a file the user did not write, is quoted in its column,
	// and the request's own model is used before the one that was asked for.
	row := testCalls()[0]
	row.Call.Model, row.Call.RequestedModel = "", "=HYPERLINK(\"x\")"
	row.Cwd, row.Call.SessionID = "-cwd", "@id"
	row.Call.Purpose = "=cmd"
	record := csvRecord(row)
	if len(record) != len(exportCSVHeader) || record[column(t, "model")] != "'=HYPERLINK(\"x\")" || record[column(t, "purpose")] != "'=cmd" ||
		record[column(t, "cwd")] != "'-cwd" || record[column(t, "sessionID")] != "'@id" {
		t.Fatalf("record = %q", record)
	}
	// What the session file does not give is empty and not zero; what it gives is as it is.
	row = agents.CallRow{Agent: alphaKey, Call: agents.CallRecord{Model: "m", StartedAtMs: 1_700_000_000_000, Tokens: agents.CallTokens{Input: tokens(7)}}}
	record = csvRecord(row)
	for name, want := range map[string]string{
		"startedAt": "2023-11-14T22:13:20Z", "status": "ok", "inputTokens": "7", "outputTokens": "", "cacheReadTokens": "",
		"cacheWriteTokens": "", "reasoningTokens": "", "costUSD": "", "cacheHitRate": "", "firstTokenMs": "", "durationMs": "",
		"tokensPerSecond": "", "speedKind": "", "purpose": "",
	} {
		if got := record[column(t, name)]; got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	// A cache write the file records as zero is a measurement and stays "0"; the two lifetimes add.
	for name, test := range map[string]struct {
		five, hour *uint64
		want       string
	}{
		"zero five-minute": {tokens(0), nil, "0"},
		"zero hour":        {nil, tokens(0), "0"},
		"both":             {tokens(3), tokens(4), "7"},
		"neither":          {nil, nil, ""},
	} {
		row.Call.Tokens.CacheWrite5m, row.Call.Tokens.CacheWrite1h = test.five, test.hour
		if got := csvRecord(row)[column(t, "cacheWriteTokens")]; got != test.want {
			t.Errorf("%s: cacheWriteTokens = %q, want %q", name, got, test.want)
		}
	}
	row.Call.Tokens.CacheWrite5m, row.Call.Tokens.CacheWrite1h = nil, nil
	// Requests of one second are told apart by their milliseconds.
	row.Call.StartedAtMs = 1_700_000_000_123
	if got := csvRecord(row)[column(t, "startedAt")]; got != "2023-11-14T22:13:20.123Z" {
		t.Errorf("startedAt = %q, want the milliseconds kept", got)
	}
	row.Call.StartedAtMs = 1_700_000_000_000
	hit := 0.123456
	row.Cost, row.CacheHitRate, row.Speed = &agents.CallCost{USD: 0.000123}, &hit, &agents.CallSpeed{Kind: "measured", TokensPerSecond: 41.666}
	row.Call.FirstTokenMs, row.Call.DurationMs = tokens(650), tokens(5200)
	record = csvRecord(row)
	for name, want := range map[string]string{
		"costUSD": "0.000123", "cacheHitRate": "0.1235", "firstTokenMs": "650", "durationMs": "5200", "tokensPerSecond": "41.67", "speedKind": "measured",
	} {
		if got := record[column(t, name)]; got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

func TestUsageExportWriteFailsWhenThePathCannotBeWritten(t *testing.T) {
	source := newFakeSource()
	_, _, err := writeCalls(t.Context(), filepath.Join(t.TempDir(), "missing", "usage.csv"), source, agents.CallsQuery{}, func(int, uint64) {})
	if err == nil || errors.Is(err, os.ErrExist) {
		t.Fatalf("err = %v", err)
	}
	if len(source.callsQueries) != 0 {
		t.Fatal("it read before it could write")
	}
}

// bulkCalls is n requests of the last seven days, newest first, a second apart, each with a key of
// its own.
func bulkCalls(n int) []agents.CallRow {
	base := testCalls()[0]
	rows := make([]agents.CallRow, 0, n)
	for i := 0; i < n; i++ {
		row := base
		row.Call.Key = "bulk-" + strconv.Itoa(i)
		row.Call.StartedAtMs = base.Call.StartedAtMs - int64(i)*1000
		rows = append(rows, row)
	}
	return rows
}

// driftSource is a source whose records change just before a page is read, as Core's do while the
// agents run and their sessions are indexed: Core pages against the records it holds at each call.
type driftSource struct {
	*fakeSource
	// change edits the records before the call-th page is read, newest first.
	change func(records []agents.CallRow, call int) []agents.CallRow
	calls  int
}

func (d *driftSource) Calls(ctx context.Context, query agents.CallsQuery) (agents.CallList, error) {
	d.mu.Lock()
	d.calls++
	d.fakeSource.calls = d.change(d.fakeSource.calls, d.calls)
	d.mu.Unlock()
	return d.fakeSource.Calls(ctx, query)
}

// newerThan is a request that arrives after every one of records.
func newerThan(records []agents.CallRow, key string) agents.CallRow {
	row := records[0]
	row.Call.Key = key
	row.Call.StartedAtMs++
	return row
}

func TestUsageExportRestartsWhenRecordsChangeBetweenPages(t *testing.T) {
	for name, change := range map[string]func([]agents.CallRow, int) []agents.CallRow{
		// One request arrives: the total differs between the pages.
		"a request arrives": func(records []agents.CallRow, call int) []agents.CallRow {
			if call == 2 {
				return append([]agents.CallRow{newerThan(records, "arrived")}, records...)
			}
			return records
		},
		// One arrives and the oldest goes: the total is the same, the page shifts by one and repeats
		// the last request of the page before it.
		"a request arrives and another goes": func(records []agents.CallRow, call int) []agents.CallRow {
			if call == 2 {
				return append([]agents.CallRow{newerThan(records, "arrived")}, records[:len(records)-1]...)
			}
			return records
		},
	} {
		t.Run(name, func(t *testing.T) {
			source := &driftSource{fakeSource: newFakeSource(), change: change}
			source.fakeSource.calls = bulkCalls(1203)
			m, log := startedModel(t, source, PageUsage)
			panel := &savePanel{path: filepath.Join(t.TempDir(), "usage.csv")}
			m.opts.SaveFile = panel.save

			m.exportCSV()
			settle(t, m)

			e := m.usage.export
			held := len(source.fakeSource.calls)
			if e.phase != exportSaved || e.truncated() || e.rows != held || uint64(e.rows) != e.total {
				t.Fatalf("export = %+v, records held %d", e, held)
			}
			// The file holds every request once, from a read that agreed with itself: the pages
			// of the first read were thrown away.
			records := readCSV(t, panel.path)
			if len(records) != e.rows+1 {
				t.Fatalf("%d records for %d requests", len(records), e.rows)
			}
			started := map[string]bool{}
			for _, record := range records[1:] {
				at := record[column(t, "startedAt")]
				if started[at] {
					t.Fatalf("request at %s comes twice", at)
				}
				started[at] = true
			}
			var offsets []int
			for _, query := range source.callsQueries {
				offsets = append(offsets, query.Offset)
			}
			if !reflect.DeepEqual(offsets, []int{0, 500, 0, 500, 1000}) {
				t.Fatalf("pages read at %v", offsets)
			}
			if len(log.failures) != 0 {
				t.Fatalf("failures = %v", log.failures)
			}
		})
	}
}

func TestUsageExportFailsWhenRecordsNeverHoldStill(t *testing.T) {
	arrivals := 0
	source := &driftSource{fakeSource: newFakeSource(), change: func(records []agents.CallRow, _ int) []agents.CallRow {
		// A request arrives before every page.
		arrivals++
		return append([]agents.CallRow{newerThan(records, "arrived-"+strconv.Itoa(arrivals))}, records...)
	}}
	source.fakeSource.calls = bulkCalls(1203)
	m, log := startedModel(t, source, PageUsage)
	dir := t.TempDir()
	panel := &savePanel{path: filepath.Join(dir, "usage.csv")}
	m.opts.SaveFile = panel.save
	if err := os.WriteFile(panel.path, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}

	m.exportCSV()
	settle(t, m)

	if e := m.usage.export; e.phase != exportFailed || e.code != "changed" {
		t.Fatalf("export = %+v", e)
	}
	// It read again and again, then gave up; the file the user chose is as it was, and nothing is
	// left beside it.
	if source.calls != 2*exportAttempts {
		t.Fatalf("%d pages read, want the first two pages of %d reads", source.calls, exportAttempts)
	}
	if data, err := os.ReadFile(panel.path); err != nil || string(data) != "keep" {
		t.Fatalf("the file is %q, %v", data, err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("the folder holds %d files", len(entries))
	}
	if want := [][2]string{{"aiWindow.usage.export", "changed"}}; !reflect.DeepEqual(log.failures, want) {
		t.Fatalf("failures = %v", log.failures)
	}
}

func TestUsageExportKeepsTheModeOfTheFileItReplaces(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no permission bits to keep")
	}
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	path := filepath.Join(t.TempDir(), "usage.csv")
	panel := &savePanel{path: path}
	m.opts.SaveFile = panel.save
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The user's own file, shared with their group on purpose, stays as they made it.
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}

	m.exportCSV()
	settle(t, m)

	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o640 {
		t.Fatalf("the file is %v, %v: its mode was changed", info, err)
	}
	if records := readCSV(t, path); len(records) < 2 || !reflect.DeepEqual(records[0], exportCSVHeader) {
		t.Fatalf("the file was not replaced: %v", records)
	}
}
