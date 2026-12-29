package workbench

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/actionicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprovider"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/textview"
)

const (
	vcsConsoleMaxRecords        = 200
	vcsConsoleMaxBytes          = 512 * 1024
	vcsConsoleMaxDecodeWarnings = 5
)

type vcsExecutionRecord struct {
	id          uint64
	at          time.Time
	command     []string
	exitCode    *int
	duration    time.Duration
	stderrLines []string
	bytes       int
}

// vcsExecutionJournal stores bounded lithe/vcs/execution reports for one plugin VCS provider
// session in a project. Safe for concurrent writes from session event loops and reads from
// the window thread.
type vcsExecutionJournal struct {
	mu       sync.Mutex
	records  []vcsExecutionRecord
	bytes    int
	omitted  bool
	revision uint64
	nextID   uint64
}

func (j *vcsExecutionJournal) append(at time.Time, exec buildprovider.VcsExecution) {
	if j == nil {
		return
	}
	command := make([]string, len(exec.Command))
	size := 0
	for i, arg := range exec.Command {
		clean := sanitizeVcsConsoleText(arg)
		command[i] = clean
		size += len(clean) + 1
	}
	stderrLines := splitVcsConsoleStderr(exec.Stderr)
	for _, line := range stderrLines {
		size += len(line) + 1
	}
	var exitCode *int
	if exec.ExitCode != nil {
		code := *exec.ExitCode
		exitCode = &code
	}
	const maxDurationMs = math.MaxInt64 / int64(time.Millisecond)
	ms := min(max(exec.DurationMilliseconds, 0), maxDurationMs)
	duration := time.Duration(ms) * time.Millisecond

	j.mu.Lock()
	j.nextID++
	record := vcsExecutionRecord{
		id:          j.nextID,
		at:          at,
		command:     command,
		exitCode:    exitCode,
		duration:    duration,
		stderrLines: stderrLines,
		bytes:       size,
	}
	j.records = append(j.records, record)
	j.bytes += size
	for len(j.records) > vcsConsoleMaxRecords || (len(j.records) > 1 && j.bytes > vcsConsoleMaxBytes) {
		j.bytes -= j.records[0].bytes
		j.records[0] = vcsExecutionRecord{}
		j.records = j.records[1:]
		j.omitted = true
	}
	j.revision++
	j.mu.Unlock()
}

func (j *vcsExecutionJournal) clear() uint64 {
	if j == nil {
		return 0
	}
	j.mu.Lock()
	clear(j.records)
	j.records = nil
	j.bytes = 0
	j.omitted = false
	j.revision++
	rev := j.revision
	j.mu.Unlock()
	return rev
}

func (j *vcsExecutionJournal) status() (empty bool, revision uint64) {
	if j == nil {
		return true, 0
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	return len(j.records) == 0 && !j.omitted, j.revision
}

func (j *vcsExecutionJournal) empty() bool {
	empty, _ := j.status()
	return empty
}

func (j *vcsExecutionJournal) snapshot() (records []vcsExecutionRecord, omitted bool, revision uint64) {
	if j == nil {
		return nil, false, 0
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if len(j.records) == 0 {
		return nil, j.omitted, j.revision
	}
	records = make([]vcsExecutionRecord, len(j.records))
	for i, record := range j.records {
		cloned := record
		cloned.command = slices.Clone(record.command)
		cloned.stderrLines = slices.Clone(record.stderrLines)
		if record.exitCode != nil {
			code := *record.exitCode
			cloned.exitCode = &code
		}
		records[i] = cloned
	}
	return records, j.omitted, j.revision
}

func sanitizeVcsConsoleText(text string) string {
	return strings.ReplaceAll(text, "\x00", "\u2400")
}

func splitVcsConsoleStderr(stderr string) []string {
	if stderr == "" {
		return nil
	}
	normalized := strings.ReplaceAll(stderr, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	normalized = sanitizeVcsConsoleText(normalized)
	normalized = strings.TrimSuffix(normalized, "\n")
	if normalized == "" {
		return nil
	}
	return strings.Split(normalized, "\n")
}

func vcsConsoleFailed(record *vcsExecutionRecord) bool {
	return record.exitCode == nil || *record.exitCode != 0
}

func vcsConsoleCommandText(command []string) string {
	var b strings.Builder
	for i, arg := range command {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(consoleQuote(arg))
	}
	return b.String()
}

func vcsConsoleRecordOutput(record *vcsExecutionRecord) string {
	return strings.Join(record.stderrLines, "\n")
}

func vcsConsoleCopyAll(records []vcsExecutionRecord, lang i18n.Language, loc *time.Location) string {
	var b strings.Builder
	first := true
	appendLine := func(line string) {
		if !first {
			b.WriteByte('\n')
		}
		first = false
		b.WriteString(line)
	}
	for i := range records {
		record := &records[i]
		stamp := record.at.In(loc).Format("15:04:05.000") + ":"
		appendLine(stamp + " " + vcsConsoleCommandText(record.command))
		for _, line := range record.stderrLines {
			appendLine(line)
		}
		if vcsConsoleFailed(record) {
			if record.exitCode != nil {
				appendLine(i18n.SharedFormat(lang, "desktop.git.console.exitCode", map[string]string{"code": strconv.Itoa(*record.exitCode)}))
			} else {
				appendLine(i18n.Shared(lang, "desktop.vcs.console.terminated"))
			}
		}
	}
	return b.String()
}

type vcsConsoleRow struct {
	record int
	text   string
	spans  []consoleSpan
	tone   consoleTone
	trail  string
}

// vcsConsoleView holds window-thread presentation and find state for one provider's Console tab.
type vcsConsoleView struct {
	records         []vcsExecutionRecord
	rows            []vcsConsoleRow
	omitted         bool
	syncedJournal   *vcsExecutionJournal
	syncedRevision  uint64
	syncedLang      i18n.Language
	output          outputBuffer
	text            textview.View
	find            outputFind
	wrap            bool
	revision        uint64
	headerWidth     float32
	headerWidthRev  uint64
	headerWidthCell float32
	headerWidthFont float32
	headerWidthPadX float32
}

func (c *vcsConsoleView) dispose() {
	c.find.dispose()
}

func (c *vcsConsoleView) resetHeaderWidthCache() {
	c.headerWidth = 0
	c.headerWidthRev = 0
}

func (c *vcsConsoleView) clear(journal *vcsExecutionJournal) {
	if journal != nil {
		c.syncedJournal = journal
		c.syncedRevision = journal.clear()
	} else {
		c.syncedJournal = nil
		c.syncedRevision = 0
	}
	c.records = nil
	c.rows = nil
	c.omitted = false
	c.revision++
	c.resetHeaderWidthCache()
	c.output = outputBuffer{revision: c.revision}
	c.text = textview.View{}
	c.find.invalidate()
}

func (c *vcsConsoleView) sync(journal *vcsExecutionJournal, lang i18n.Language, loc *time.Location, durationFmt func(int) string) {
	empty, rev := true, uint64(0)
	if journal != nil {
		empty, rev = journal.status()
	}
	if journal == nil || empty {
		if len(c.rows) > 0 || c.omitted {
			c.records = nil
			c.rows = nil
			c.omitted = false
			c.revision++
			c.resetHeaderWidthCache()
			c.output = outputBuffer{revision: c.revision}
			c.text = textview.View{}
			c.find.invalidate()
		}
		c.syncedJournal = journal
		c.syncedRevision = rev
		c.syncedLang = lang
		return
	}
	if journal == c.syncedJournal && rev == c.syncedRevision && lang == c.syncedLang {
		return
	}
	records, omitted, snapRev := journal.snapshot()
	var rows []vcsConsoleRow
	var styled []styledLine
	totalBytes := 0
	addRow := func(record int, text string, spans []consoleSpan, tone consoleTone, trail string) {
		rows = append(rows, vcsConsoleRow{record: record, text: text, spans: spans, tone: tone, trail: trail})
		styled = append(styled, styledLine{text: text})
		totalBytes += len(text) + 1
	}
	if omitted {
		addRow(-1, i18n.Shared(lang, "desktop.vcs.console.omitted"), nil, consoleToneSubtle, "")
	}
	for i := range records {
		rec := &records[i]
		failed := vcsConsoleFailed(rec)
		tone := consoleToneText
		if failed {
			tone = consoleToneError
		}
		stamp := rec.at.In(loc).Format("15:04:05.000") + ":"
		cmd := vcsConsoleCommandText(rec.command)
		headerText := stamp + " " + cmd
		spans := []consoleSpan{
			{end: len(stamp), kind: consoleSpanStamp},
			{end: len(stamp) + 1, kind: consoleSpanText},
			{end: len(headerText), kind: consoleSpanCommand},
		}
		trail := durationFmt(int(min(rec.duration.Milliseconds(), int64(math.MaxInt))))
		addRow(i, headerText, spans, tone, trail)
		for _, line := range rec.stderrLines {
			addRow(i, consoleExpandTabs(line), nil, tone, "")
		}
		if failed {
			if rec.exitCode != nil {
				addRow(i, i18n.SharedFormat(lang, "desktop.git.console.exitCode", map[string]string{"code": strconv.Itoa(*rec.exitCode)}), nil, consoleToneError, "")
			} else {
				addRow(i, i18n.Shared(lang, "desktop.vcs.console.terminated"), nil, consoleToneError, "")
			}
		}
	}
	c.records = records
	c.rows = rows
	c.omitted = omitted
	c.syncedJournal = journal
	c.syncedRevision = snapRev
	c.syncedLang = lang
	c.revision++
	c.resetHeaderWidthCache()
	c.output = newOutputBuffer(max(len(styled), 1024), max(totalBytes, 1024*1024))
	c.output.apply(outputChunk{lines: styled})
	c.output.revision = c.revision
}

func (a *App) closeVcsConsoleFind(p *project) {
	if p == nil {
		return
	}
	for _, view := range p.vcs.views {
		if view != nil {
			view.console.dispose()
		}
	}
}

func (a *App) drawVcsConsole(p *project, t vcsTarget) {
	c := &t.view.console
	lang := a.language()
	if c.find.refocus {
		if !c.find.returnFocus.IsZero() {
			ui.Canvas().RequestFocus(c.find.returnFocus)
		}
		c.find.refocus = false
	}
	journal := p.vcs.consoleJournal(t.window)
	c.sync(journal, lang, time.Local, a.text.Run.Duration)

	ui.Part("vcs-console")
	consoleBox := ui.Column().Fill().Clip().Children(func() {
		a.drawVcsConsoleToolbar(p, t, journal)
		ui.Divider()
		if c.find.open {
			ui.Part("find")
			a.outputFindBar(p, &c.find, &c.output, &c.text)
		}
		if len(c.rows) == 0 {
			a.gitEmpty(i18n.SharedFormat(lang, "desktop.vcs.console.empty", map[string]string{"provider": t.window.DisplayName}))
			return
		}
		a.drawVcsConsoleList(p, t, journal)
	})
	if a.elementShortcut(consoleBox, "editor.find") {
		focused := ui.Canvas().Focused()
		ui.After(func() { a.openOutputFind(&c.find, &c.text, focused, surfaceShortcut) })
	}
}

func (a *App) drawVcsConsoleToolbar(p *project, t vcsTarget, journal *vcsExecutionJournal) {
	c := &t.view.console
	lang := a.language()
	empty := len(c.rows) == 0
	ui.Row().Height(logToolbarHeight).FillWidth().Shrink(0).Items(ui.Center).Gap(4).PadX(6).Children(func() {
		ui.Part("find")
		if a.gitIconButton(i18n.Shared(lang, "desktop.editorFind.find"), icons.Search, c.find.open, false) {
			if c.find.open {
				ui.After(func() { a.closeOutputFind(&c.find, surfaceButton) })
			} else {
				focused := ui.Canvas().Focused()
				ui.After(func() { a.openOutputFind(&c.find, &c.text, focused, surfaceButton) })
			}
		}
		ui.Spacer()
		ui.Part("wrap")
		if a.gitIconButton(i18n.Shared(lang, "git.console.wrap"), icons.WrapText, c.wrap, false) {
			ui.After(func() {
				a.performed("vcs.console.wrap", surfaceButton)
				c.wrap = !c.wrap
			})
		}
		ui.Part("end")
		if a.gitIconButton(i18n.Shared(lang, "git.console.scrollToEnd"), icons.ArrowDownToLine, false, empty) {
			ui.After(func() {
				a.performed("vcs.console.scrollToEnd", surfaceButton)
				c.text.ScrollToEnd()
			})
		}
		ui.Part("clear")
		if a.gitIconButton(i18n.Shared(lang, "git.console.clear"), icons.Eraser, false, empty) {
			ui.After(func() {
				a.performed("vcs.console.clear", surfaceButton)
				c.clear(journal)
			})
		}
		ui.Part("copyAll")
		if a.gitIconButton(i18n.Shared(lang, "native.copyCompleteConsole"), icons.Copy, false, empty) {
			text := vcsConsoleCopyAll(c.records, lang, time.Local)
			ui.After(func() {
				a.performed("vcs.console.copyAll", surfaceButton)
				a.copyConsoleText(text)
			})
		}
	})
}

func (a *App) drawVcsConsoleList(p *project, t vcsTarget, journal *vcsExecutionJournal) {
	c := &t.view.console
	lang := a.language()
	font := a.outputFont()
	small := gfx.TextStyle{Size: a.theme.Metrics.FontSizeS, Weight: gfx.WeightRegular, Color: a.colors.Subtle}
	hasFind := c.find.hasMatches()
	matchBg := a.colors.Selection.WithAlpha(a.colors.Selection.Alpha * 0.55)
	currentBg := a.colors.Warning.WithAlpha(0.40)

	spec := textview.Spec{
		Label:      i18n.Shared(lang, "git.console.title"),
		Source:     outputSource{output: &c.output, from: 0},
		Font:       font.textStyle(),
		LineHeight: font.lineHeight(ui.Canvas()),
		PadX:       consoleRowPadX,
		Selection:  a.terminalLook().Selection,
		Scroll:     true,
		Follow:     true,
		Wrap:       c.wrap,
		Ellipsis:   false,
		Revision:   c.revision,
		Spans: func(n int, text string, dst []textview.Span) []textview.Span {
			return a.vcsConsoleRowSpans(c, n, hasFind, matchBg, currentBg, dst)
		},
		Trail: func(n int) textview.Trail {
			if n < 0 || n >= len(c.rows) || c.rows[n].trail == "" {
				return textview.Trail{}
			}
			return textview.Trail{Text: c.rows[n].trail, Style: small}
		},
		Copy: func(text string) {
			a.performed("vcs.console.copySelection", surfaceShortcut)
			a.copyConsoleText(text)
		},
		Menu: a.vcsConsoleMenu(c, journal),
	}
	spec.Font.Color = a.colors.Text
	if !c.wrap {
		cellW, _ := ui.Canvas().MonoCellSize(spec.Font.Size, spec.Font.MonoFace)
		plainW := float32(c.output.widestCells())*cellW + 2*spec.PadX + 8
		trailW := c.unwrappedHeaderWidth(ui.Canvas(), small, cellW, spec.PadX)
		spec.ContentWidth = max(plainW, trailW)
	}
	ui.Key("vcs-console-rows")
	c.text.Declare(spec).Grow(1).FillWidth()
}

func (c *vcsConsoleView) unwrappedHeaderWidth(canvas *gfx.Canvas, small gfx.TextStyle, cellW, padX float32) float32 {
	if c.headerWidthRev == c.revision && c.headerWidthCell == cellW && c.headerWidthFont == small.Size && c.headerWidthPadX == padX {
		return c.headerWidth
	}
	var widest float32
	for i := range c.rows {
		row := &c.rows[i]
		if row.trail == "" {
			continue
		}
		trailW := canvas.TextWidthStyle(row.trail, small)
		needed := float32(outputLineCells(row.text))*cellW + 2*padX + 16 + trailW
		if needed > widest {
			widest = needed
		}
	}
	c.headerWidth = widest
	c.headerWidthRev = c.revision
	c.headerWidthCell = cellW
	c.headerWidthFont = small.Size
	c.headerWidthPadX = padX
	return widest
}

func (a *App) vcsConsoleRowSpans(c *vcsConsoleView, n int, hasFind bool, matchBg, currentBg gfx.Color, dst []textview.Span) []textview.Span {
	if n < 0 || n >= len(c.rows) {
		return dst
	}
	r := &c.rows[n]
	var base []textview.Span
	if len(r.spans) == 0 {
		if r.text != "" {
			base = append(base, textview.Span{From: 0, To: len(r.text), Color: a.consoleToneColor(r.tone)})
		}
	} else {
		from := 0
		for _, span := range r.spans {
			end := min(span.end, len(r.text))
			if end <= from {
				continue
			}
			base = append(base, textview.Span{From: from, To: end, Color: a.consoleSpanColor(r.tone, span.kind)})
			from = end
		}
	}
	if !hasFind {
		return append(dst, base...)
	}
	hits := c.find.lineMatches(n)
	if len(hits) == 0 {
		return append(dst, base...)
	}
	return overlayOutputFindSpans(len(r.text), base, a.consoleToneColor(r.tone), hits, c.find.current, matchBg, currentBg, dst)
}

func (a *App) vcsConsoleMenu(c *vcsConsoleView, journal *vcsExecutionJournal) func(*ui.MenuItems) {
	return func(menu *ui.MenuItems) {
		lang := a.language()
		menu.WidthRange(consoleMenuWidth, consoleMenuWidth)
		n, onRow := c.text.MenuLine()
		onRow = onRow && n >= 0 && n < len(c.rows)
		text, copyLine, copyable := c.text.Text(), false, c.text.Has()
		if !copyable && onRow {
			text, copyLine, copyable = c.rows[n].text, true, true
		}
		primary := primaryModifier()
		if menu.Item(i18n.Shared(lang, "menu.copy")).Icon(a.actionIcon(actionicons.Copy)).Keys(primary, "c").Disabled(!copyable).Clicked() {
			ui.After(func() {
				if copyLine {
					a.performed("vcs.console.copyLine", surfaceContextMenu)
				} else {
					a.performed("vcs.console.copySelection", surfaceContextMenu)
				}
				a.copyConsoleText(text)
			})
		}
		if menu.Item(i18n.Shared(lang, "menu.selectAll")).Keys(primary, "a").Disabled(len(c.rows) == 0).Clicked() {
			ui.After(func() {
				a.performed("vcs.console.selectAll", surfaceContextMenu)
				c.text.SelectAll()
			})
		}
		var rec *vcsExecutionRecord
		if onRow {
			if index := c.rows[n].record; index >= 0 && index < len(c.records) {
				rec = &c.records[index]
			}
		}
		menu.Separator()
		if menu.Item(a.text.Console.CopyCommand).Disabled(rec == nil || len(rec.command) == 0).Clicked() {
			command := vcsConsoleCommandText(rec.command)
			ui.After(func() {
				a.performed("vcs.console.copyCommand", surfaceContextMenu)
				a.copyConsoleText(command)
			})
		}
		if menu.Item(a.text.Console.CopyOutput).Disabled(rec == nil || len(rec.stderrLines) == 0).Clicked() {
			output := vcsConsoleRecordOutput(rec)
			ui.After(func() {
				a.performed("vcs.console.copyOutput", surfaceContextMenu)
				a.copyConsoleText(output)
			})
		}
		origin := ui.State[gfx.ID]("vcs-console-menu-focus")
		if origin.IsZero() {
			*origin = ui.Canvas().Focused()
		}
		menu.Separator()
		if a.withCommandKeys(menu.Item(i18n.Shared(lang, "desktop.editorFind.find")).Icon(a.actionIcon(actionicons.Search)), "editor.find").Clicked() {
			focused := *origin
			ui.After(func() { a.openOutputFind(&c.find, &c.text, focused, surfaceContextMenu) })
		}
		menu.Separator()
		if menu.Item(i18n.Shared(lang, "git.console.clear")).Disabled(len(c.rows) == 0).Clicked() {
			ui.After(func() {
				a.performed("vcs.console.clear", surfaceContextMenu)
				c.clear(journal)
			})
		}
		if menu.Item(i18n.Shared(lang, "git.console.wrap")).Icon(a.actionIcon(actionicons.SoftWrap)).Checked(c.wrap).Clicked() {
			ui.After(func() {
				a.performed("vcs.console.wrap", surfaceContextMenu)
				c.wrap = !c.wrap
			})
		}
	}
}
