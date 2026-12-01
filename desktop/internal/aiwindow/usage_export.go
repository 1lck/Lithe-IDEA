package aiwindow

import (
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// exportPhase is where the export of the Overview's requests stands.
type exportPhase uint8

const (
	exportIdle exportPhase = iota
	// exportRunning is asking where to save, or reading and writing the pages.
	exportRunning
	exportSaved
	exportFailed
)

// exportModel is the export of the requests the Overview sums to a CSV file the user chose.
type exportModel struct {
	phase exportPhase
	seq   int
	// rows are the requests written so far, total the requests the filters keep.
	rows  int
	total uint64
	// code is the code of the error that stopped it.
	code string
}

// truncated says the file holds fewer requests than the filters keep: Core pages no further than
// maxRequestsOffset.
func (e exportModel) truncated() bool { return e.phase == exportSaved && uint64(e.rows) < e.total }

// exportCSVHeader names the columns of the file. They are field names of the format, not text of
// the window: they stay the same in every language, so a script can read the file.
var exportCSVHeader = []string{
	"startedAt", "agent", "sessionID", "model", "provider", "cwd", "status", "errorCategory",
	"inputTokens", "outputTokens", "cacheReadTokens", "cacheWriteTokens", "reasoningTokens",
	"costUSD", "cacheHitRate", "firstTokenMs", "durationMs", "tokensPerSecond", "speedKind",
}

// exportName is the file name the save panel suggests: the days of the period.
func exportName(from, until int64, now time.Time) string {
	if from == 0 {
		return "lithe-usage-all.csv"
	}
	last := now
	if until > 0 {
		last = time.UnixMilli(until - 1)
	}
	location := now.Location()
	return "lithe-usage-" + time.UnixMilli(from).In(location).Format("20060102") + "-" + last.In(location).Format("20060102") + ".csv"
}

// exportCSV writes the requests the Overview sums to a file the user chooses: the shown period
// and filters, most recent first. A canceled panel ends it quietly.
func (m *Model) exportCSV() {
	u := &m.usage
	if u.export.phase == exportRunning || m.opts.SaveFile == nil {
		return
	}
	now := m.now()
	from, until := m.bounds(now)
	query := agents.CallsQuery{SinceMs: from, UntilMs: until}
	u.filter.applyCalls(&query)
	source, save := m.opts.Source, m.opts.SaveFile
	name := exportName(from, until, now)
	title := i18n.Shared(m.lang(), "desktop.aiWindow.usage.export.save")
	seq := u.export.seq + 1
	u.export = exportModel{phase: exportRunning, seq: seq}
	m.spawn(func() {
		path, err := save(title, name)
		if err != nil || path == "" {
			m.post(func() { m.endExport(seq, 0, 0, err, true) })
			return
		}
		rows, total, err := writeCalls(m.ctx, path, source, query, func(rows int, total uint64) {
			m.post(func() {
				if u.export.seq == seq && u.export.phase == exportRunning {
					u.export.rows, u.export.total = rows, total
				}
			})
		})
		m.post(func() { m.endExport(seq, rows, total, err, false) })
	})
}

// endExport records how the export seq ended; canceled says the user closed the save panel.
func (m *Model) endExport(seq, rows int, total uint64, err error, canceled bool) {
	e := &m.usage.export
	if e.seq != seq {
		return
	}
	switch {
	case err != nil:
		m.failed("aiWindow.usage.export", err)
		*e = exportModel{phase: exportFailed, seq: seq, code: errorCode(err)}
	case canceled:
		*e = exportModel{seq: seq}
	default:
		*e = exportModel{phase: exportSaved, seq: seq, rows: rows, total: total}
	}
}

// writeCalls writes the pages of query's requests to path as CSV and returns the rows written and
// the requests the filters keep. The file is written beside path and moved onto it when whole, so a
// failure never leaves half a file under the chosen name.
func writeCalls(ctx context.Context, path string, source Source, query agents.CallsQuery, progress func(rows int, total uint64)) (rows int, total uint64, err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".lithe-usage-*.csv")
	if err != nil {
		return 0, 0, err
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	out := csv.NewWriter(tmp)
	if err = out.Write(exportCSVHeader); err != nil {
		return 0, 0, err
	}
	for offset := 0; offset <= maxRequestsOffset; offset += agents.MaxCallsPage {
		page := query
		page.Offset, page.Limit = offset, agents.MaxCallsPage
		callCtx, cancel := context.WithTimeout(ctx, callTimeout)
		list, readErr := source.Calls(callCtx, page)
		cancel()
		if readErr != nil {
			return rows, total, readErr
		}
		total = list.Total
		for _, row := range list.Calls {
			if err = out.Write(csvRecord(row)); err != nil {
				return rows, total, err
			}
			rows++
		}
		progress(rows, total)
		if len(list.Calls) < agents.MaxCallsPage || uint64(rows) >= total {
			break
		}
	}
	out.Flush()
	if err = out.Error(); err != nil {
		return rows, total, err
	}
	if err = tmp.Close(); err != nil {
		return rows, total, err
	}
	// The temporary file is private; the file the user chose is theirs to read.
	if err = os.Chmod(tmp.Name(), 0o644); err != nil {
		return rows, total, err
	}
	if err = os.Rename(tmp.Name(), path); err != nil {
		return rows, total, err
	}
	return rows, total, nil
}

// csvRecord is a request as a row of the file.
func csvRecord(row agents.CallRow) []string {
	call := row.Call
	status := "ok"
	if row.Failed() {
		status = "failed"
	}
	model := call.Model
	if model == "" {
		model = call.RequestedModel
	}
	write, _ := call.Tokens.CacheWrite()
	record := []string{
		time.UnixMilli(call.StartedAtMs).UTC().Format(time.RFC3339),
		safeCell(row.Agent), safeCell(call.SessionID), safeCell(model), safeCell(call.Provider), safeCell(row.Cwd),
		status, safeCell(call.ErrorCategory),
		optionalCount(call.Tokens.Input), optionalCount(call.Tokens.Output), optionalCount(call.Tokens.CacheRead),
		strconv.FormatUint(write, 10), optionalCount(call.Tokens.Reasoning),
		"", "", optionalCount(call.FirstTokenMs), optionalCount(call.DurationMs), "", "",
	}
	if row.Cost != nil {
		record[13] = strconv.FormatFloat(row.Cost.USD, 'f', -1, 64)
	}
	if row.CacheHitRate != nil {
		record[14] = strconv.FormatFloat(*row.CacheHitRate, 'f', 4, 64)
	}
	if row.Speed != nil {
		record[17] = strconv.FormatFloat(row.Speed.TokensPerSecond, 'f', 2, 64)
		record[18] = row.Speed.Kind
	}
	return record
}

// optionalCount is a count as text, or nothing when the session file does not give it.
func optionalCount(count *uint64) string {
	if count == nil {
		return ""
	}
	return strconv.FormatUint(*count, 10)
}

// safeCell is text a spreadsheet will not run as a formula: a cell that starts with =, +, -, @, a
// tab or a carriage return gets a quote in front. Model names, directories and session ids come
// from files the user does not control.
func safeCell(text string) string {
	if text != "" && strings.ContainsRune("=+-@\t\r", rune(text[0])) {
		return "'" + text
	}
	return text
}
