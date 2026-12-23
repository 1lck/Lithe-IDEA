package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

const lineHistorySource = `class HttpClient {
    private final Transport client;

    void connect() {
        int timeout = 30;
        client.open(timeout);
    }
}
`

// lineHistoryProject commits a file whose line 5 was 10, 15 and then 30, with a commit of its own
// for the line below, then saves content over it without a commit and opens it.
func lineHistoryProject(t *testing.T, h *harness, content string) (*project, *document) {
	t.Helper()
	dir := newTestRepository(t)
	file := filepath.Join(dir, "HttpClient.java")
	commit := func(message, text string) {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		gitRun(t, dir, "add", "HttpClient.java")
		gitRun(t, dir, "commit", "-m", message)
	}
	ten := strings.Replace(lineHistorySource, "= 30;", "= 10;", 1)
	fifteen := strings.Replace(lineHistorySource, "= 30;", "= 15;", 1)
	commit("Add connect timeout", strings.Replace(ten, "client.open", "client.dial", 1))
	commit("Raise timeout to 15", strings.Replace(fifteen, "client.open", "client.dial", 1))
	commit("Rename dial to open", fifteen)
	commit("Raise timeout to 30", lineHistorySource)
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	p := h.openCommit(dir)
	h.app.openFile(p, file)
	h.settleChain()
	d := p.docs.byPath(file)
	if d == nil {
		t.Fatal("expected HttpClient.java to open")
	}
	h.app.focusDocument(d.id)
	h.redraw()
	return p, d
}

func traceLine(h *harness, p *project, d *document, line int) {
	h.t.Helper()
	d.view.GoToLine(line)
	h.app.startLineHistory(p, d, surfaceContextMenu)
	h.redraw()
	h.await("the line history", func() bool { return !p.lineHistory.busy })
	h.redraw()
}

func lineHistorySubjects(history core.LineHistory) string {
	var subjects []string
	for _, commit := range history.Commits {
		subjects = append(subjects, commit.Subject)
	}
	return strings.Join(subjects, "|")
}

const lineHistoryTimeoutSubjects = "Raise timeout to 30|Raise timeout to 15|Add connect timeout"

func TestLineHistoryTracesAnUnsavedEditInTheText(t *testing.T) {
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p, d := lineHistoryProject(t, h, "// header\n"+lineHistorySource)
	// 30 becomes 31 in the editor alone.
	d.view.GoToNavigation(5, len("        int timeout = 30"), false)
	if err := h.driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Type("1"); err != nil {
		t.Fatal(err)
	}
	h.redraw()
	if text, _ := d.view.Text(); !strings.Contains(string(text), "timeout = 31;") {
		t.Fatalf("the edit did not reach the editor:\n%s", text)
	}
	area := d.lastArea
	traceLine(h, p, d, 6)

	if got := lineHistorySubjects(p.lineHistory.history); got != lineHistoryTimeoutSubjects {
		t.Fatalf("commits = %q, want %q", got, lineHistoryTimeoutSubjects)
	}
	for _, want := range []string{
		h.shared("desktop.lineHistory.uncommitted"),
		h.shared("desktop.lineHistory.beforeEdit"),
		"30", "31", "Raise timeout to 15",
	} {
		if !h.shows(want) {
			t.Errorf("the popover does not show %q", want)
		}
	}
	if h.shows(h.shared("desktop.lineHistory.empty")) {
		t.Error("the popover says there is no history beside the commits it lists")
	}
	// It stands in the text and takes no room from the editor.
	if d.lastArea != area {
		t.Errorf("the popover resized the editor from %v to %v", area, d.lastArea)
	}

	// Opening a commit shows the lines around its change.
	newest := p.lineHistory.history.Commits[0]
	h.clickNamed(i18n.SharedFormat(h.app.language(), "desktop.lineHistory.expand", map[string]string{"commit": shortHash(newest.Hash)}))
	h.await("the lines around the change", func() bool {
		detail := p.lineHistory.details[newest.Hash]
		return detail != nil && detail.loaded
	})
	h.redraw()
	if !h.shows("        client.open(timeout);") {
		t.Error("the opened commit does not show the line after its change")
	}

	h.clickNamed(h.shared("desktop.lineHistory.openDiff"))
	h.settleChain()
	if len(p.diffs.list) != 1 {
		t.Error("the full diff did not open")
	}

	if p.lineHistory.open || len(p.lineHistory.history.Commits) != 0 {
		t.Error("the popover stayed over the diff")
	}

	// Escape and an edit both close it: its lines are those of the text it was asked for.
	h.app.focusDocument(d.id)
	h.redraw()
	traceLine(h, p, d, 6)
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.redraw()
	if p.lineHistory.open {
		t.Error("Escape left the popover open")
	}
	h.app.focusDocument(d.id)
	h.redraw()
	traceLine(h, p, d, 6)
	d.view.Undo()
	h.redraw()
	h.redraw()
	if p.lineHistory.open {
		t.Error("the popover outlived an edit of the text")
	}
}

func TestLineHistoryExplainsLinesWithoutAHistory(t *testing.T) {
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	content := strings.Replace(lineHistorySource, "    void connect", "    // opens it\n    void connect", 1)
	content = strings.Replace(content, "client.open(timeout);", "while (pending) {}", 1)
	p, d := lineHistoryProject(t, h, content)

	traceLine(h, p, d, 4)
	if want := i18n.SharedFormat(h.app.language(), "desktop.lineHistory.inserted", map[string]string{"lines": "4"}); !h.shows(want) {
		t.Errorf("a new line does not show %q", want)
	}
	if h.shows(h.shared("desktop.lineHistory.empty")) || h.shows(h.shared("desktop.lineHistory.fileHistory")) {
		t.Error("a new line shows more than that it is not committed")
	}

	traceLine(h, p, d, 7)
	if want := i18n.SharedFormat(h.app.language(), "desktop.lineHistory.dissimilar", map[string]string{"lines": "7"}); !h.shows(want) {
		t.Errorf("a rewritten line does not show %q", want)
	}
	if h.shows(h.shared("desktop.lineHistory.empty")) {
		t.Error("a rewritten line says that it was never committed")
	}
	if !h.shows("- client.open(timeout);") {
		t.Error("a rewritten line does not show the code it replaced")
	}
	h.clickNamed(h.shared("desktop.lineHistory.fileHistory"))
	h.settleChain()
	if p.log.path != "HttpClient.java" {
		t.Errorf("the log shows the history of %q", p.log.path)
	}
}

// failingLineHistoryKernel fails its first trace.
type failingLineHistoryKernel struct {
	*gitKernel
	calls int
}

func (k *failingLineHistoryKernel) GitLineHistory(ctx context.Context, request core.LineHistoryRequest) (core.LineHistory, error) {
	k.calls++
	if k.calls == 1 {
		return core.LineHistory{}, errors.New("git timed out")
	}
	return k.gitKernel.GitLineHistory(ctx, request)
}

func TestLineHistoryTellsAFailureFromNoHistoryAndRetries(t *testing.T) {
	h := newHarness(t, &failingLineHistoryKernel{gitKernel: &gitKernel{Client: core.NewClient()}})
	p, d := lineHistoryProject(t, h, lineHistorySource)
	traceLine(h, p, d, 5)
	if p.lineHistory.err == "" || h.shows(h.shared("desktop.lineHistory.empty")) {
		t.Fatalf("a failed trace reads as no history (err %q)", p.lineHistory.err)
	}
	h.clickNamed(h.shared("desktop.lineHistory.retry"))
	h.await("the second trace", func() bool { return !p.lineHistory.busy && p.lineHistory.err == "" })
	if got := lineHistorySubjects(p.lineHistory.history); got != lineHistoryTimeoutSubjects {
		t.Fatalf("commits after the retry = %q", got)
	}
}

func TestLineHistoryContextRowsKeepsTheLinesAroundTheRanges(t *testing.T) {
	number := func(n int) *int { return &n }
	var rows []core.GitDiffRow
	for n := 1; n <= 20; n++ {
		row := core.GitDiffRow{OldLine: number(n), NewLine: number(n), Kind: "context"}
		if n == 5 || n == 7 || n == 15 {
			row.Kind = "changed"
		}
		rows = append(rows, row)
	}
	at := func(line int) core.LineHistoryRange {
		return core.LineHistoryRange{OldStart: line, OldEnd: line, NewStart: line, NewEnd: line}
	}
	got, truncated := lineHistoryContextRows(rows, []core.LineHistoryRange{at(5), at(7)})
	var lines []int
	for _, row := range got {
		lines = append(lines, *row.NewLine)
	}
	want := []int{3, 4, 5, 6, 7, 8, 9}
	if truncated || len(lines) != len(want) {
		t.Fatalf("lines = %v (truncated %v), want %v", lines, truncated, want)
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Fatalf("lines = %v, want %v", lines, want)
		}
	}
}

func TestLineHistoryInlineShowsOneChangedStretch(t *testing.T) {
	row := core.GitDiffRow{Kind: "changed", Left: "名 = 30;", Right: "名 = 31;", LeftChanges: [][2]int{{4, 6}}, RightChanges: [][2]int{{4, 6}}}
	before, removed, added, after, ok := lineHistoryInline(row)
	if !ok || before != "名 = " || removed != "30" || added != "31" || after != ";" {
		t.Fatalf("inline = %q %q %q %q %v", before, removed, added, after, ok)
	}
	grown := core.GitDiffRow{Kind: "changed", Left: "open(a);", Right: "open(a, b);", RightChanges: [][2]int{{6, 9}}}
	before, removed, added, after, ok = lineHistoryInline(grown)
	if !ok || before != "open(a" || removed != "" || added != ", b" || after != ");" {
		t.Fatalf("grown inline = %q %q %q %q %v", before, removed, added, after, ok)
	}
	cut := core.GitDiffRow{Kind: "changed", Left: grown.Right, Right: grown.Left, LeftChanges: grown.RightChanges}
	before, removed, added, after, ok = lineHistoryInline(cut)
	if !ok || before != "open(a" || removed != ", b" || added != "" || after != ");" {
		t.Fatalf("cut inline = %q %q %q %q %v", before, removed, added, after, ok)
	}
	row.Right = "号 = 31;"
	if _, _, _, _, ok := lineHistoryInline(row); ok {
		t.Fatal("two sides that differ outside the stretch read as one line")
	}
}

func TestLineHistoryCutKeepsTheChangeInSight(t *testing.T) {
	long := strings.Repeat("a", 50) + "X" + strings.Repeat("b", 50)
	wide := strings.Repeat("中", 50) + "X"
	for _, c := range []struct {
		name                       string
		text                       string
		change, end, columns, want int
	}{
		{"the whole line fits", long, 50, 51, 101, 0},
		{"half a row stays before a short change", long, 50, 51, 40, 30},
		{"a longer change leaves less", long, 50, 75, 40, 35},
		{"a change longer than the row leaves the least", long, 50, 101, 40, 38},
		{"the change is near the start", long, 10, 11, 40, 0},
		{"a wide character takes two columns", wide, 150, 151, 40, 120},
		{"an empty line", "", 0, 0, 40, 0},
	} {
		if got := lineHistoryCut(c.text, c.change, c.end, c.columns); got != c.want {
			t.Errorf("%s: cut = %d, want %d", c.name, got, c.want)
		}
	}
}

func TestLineHistoryShowsTheChangeAtTheEndOfALongLine(t *testing.T) {
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	dir := newTestRepository(t)
	file := filepath.Join(dir, "notes.txt")
	start := strings.Repeat("word ", 60)
	for _, value := range []string{"old", "new"} {
		if err := os.WriteFile(file, []byte(start+value+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		gitRun(t, dir, "add", "notes.txt")
		gitRun(t, dir, "commit", "-m", "Write "+value)
	}
	p := h.openCommit(dir)
	h.app.openFile(p, file)
	h.settleChain()
	d := p.docs.byPath(file)
	h.app.focusDocument(d.id)
	h.redraw()
	traceLine(h, p, d, 1)
	area := d.lastArea
	seen := map[string]bool{}
	for _, label := range h.driver.Snapshot().Labels {
		if label.Bounds.X < area.Right() {
			seen[label.Value] = true
		}
	}
	if !seen["…"] || !seen["old"] || !seen["new"] {
		t.Fatal("the row of a commit does not start shortly before its change")
	}
	if got, want := p.lineHistory.columns, int((area.Right()-d.view.TextLeft())/(h.app.theme.Metrics.FontSizeS*lineHistoryColumnEms)); got < want-2 {
		t.Fatalf("the popover is %d columns wide, want about the %d of the text", got, want)
	}

	// An editor narrower than the popover's least width: the popover moves to stay in the window.
	const width = 860
	if err := h.driver.Resize(width, 800); err != nil {
		t.Fatal(err)
	}
	h.redraw()
	traceLine(h, p, d, 1)
	hash, found := shortHash(p.lineHistory.history.Commits[0].Hash), false
	if room := d.lastArea.Right() - d.view.TextLeft(); room >= lineHistoryNarrowest {
		t.Fatalf("the text is %v wide, want less than the popover's least width", room)
	}
	for _, label := range h.driver.Snapshot().Labels {
		if label.Value == hash {
			found = true
			if label.Bounds.X < 0 || label.Bounds.Right() > width {
				t.Fatalf("the hash of a commit is at %v, outside the window", label.Bounds)
			}
		}
	}
	if !found {
		t.Fatal("no commit is shown in a narrow window")
	}
}

func TestLineHistoryKeepsTheWidthItsRightBorderWasDraggedTo(t *testing.T) {
	prefs := t.TempDir()
	near := func(got, want float32) bool { return max(got-want, want-got) < 0.01 }
	// open traces the first line of a new repository's file.
	open := func(h *harness) (*project, *document) {
		t.Helper()
		if err := h.driver.Resize(1400, 800); err != nil {
			t.Fatal(err)
		}
		dir := newTestRepository(t)
		file := filepath.Join(dir, "notes.txt")
		if err := os.WriteFile(file, []byte("one\ntwo\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		gitRun(t, dir, "add", "notes.txt")
		gitRun(t, dir, "commit", "-m", "Write notes")
		p := h.openCommit(dir)
		h.app.openFile(p, file)
		h.settleChain()
		d := p.docs.byPath(file)
		h.app.focusDocument(d.id)
		h.redraw()
		traceLine(h, p, d, 1)
		return p, d
	}
	// hash is where the popover shows the hash of its commit, the last thing on the row.
	hash := func(h *harness, p *project) gfx.Rect {
		t.Helper()
		want := shortHash(p.lineHistory.history.Commits[0].Hash)
		for _, label := range h.driver.Snapshot().Labels {
			if label.Value == want {
				return label.Bounds
			}
		}
		t.Fatal("the line history shows no commit")
		return gfx.Rect{}
	}

	h := newLayoutHarness(t, prefs)
	p, d := open(h)
	resize := &h.app.lineHistoryResize
	left, before, row := resize.left, resize.width, hash(h, p)
	border := gfx.Point{X: left + before, Y: center(row).Y}
	if err := h.driver.Move(border.X, border.Y); err != nil {
		t.Fatal(err)
	}
	if got := h.driver.Snapshot().Cursor; got != app.CursorResizeHorizontal {
		t.Fatalf("the cursor over the right border = %v, want the resize cursor", got)
	}
	h.drag(border, gfx.Point{X: border.X - 150, Y: border.Y})
	h.settle()
	want := before - 150
	if got := hash(h, p); !near(resize.width, want) || resize.left != left || !near(got.X, row.X-150) {
		t.Fatalf("after the drag the popover is at %v, %v wide, its hash at %v; want %v, %v, %v", resize.left, resize.width, got.X, left, want, row.X-150)
	}

	h.key(gfx.KeyEscape)
	if p.lineHistory.open {
		t.Fatal("Escape did not close the line history")
	}
	traceLine(h, p, d, 2)
	if !near(resize.width, want) {
		t.Fatalf("the next line opens %v wide, want %v", resize.width, want)
	}
	border.Y = center(hash(h, p)).Y
	h.drag(gfx.Point{X: resize.left + resize.width, Y: border.Y}, gfx.Point{X: 0, Y: border.Y})
	h.settle()
	if resize.width != lineHistoryMinWidth {
		t.Fatalf("the narrowest drag makes it %v wide, want %v", resize.width, lineHistoryMinWidth)
	}
	h.drag(gfx.Point{X: resize.left + resize.width, Y: border.Y}, gfx.Point{X: 1399, Y: border.Y})
	h.settle()
	if got := resize.left + resize.width; !near(got, 1400-popoverResizeMargin) {
		t.Fatalf("the widest drag ends at %v, want %v", got, 1400-popoverResizeMargin)
	}
	want = resize.width
	closeWindowViaRequest(t, h)
	h.app.shutdownSessions()
	if got := savedLayout(t, prefs).Sizes[layoutLineHistoryWidth]; got != want {
		t.Fatalf("saved width = %v, want %v", got, want)
	}

	again := newLayoutHarness(t, prefs)
	open(again)
	if got := again.app.lineHistoryResize.width; got != want {
		t.Fatalf("another project after a restart opens it %v wide, want %v", got, want)
	}
}

func TestUnmappedLinesJoinsConsecutiveLines(t *testing.T) {
	lines := []core.LineHistoryUnmapped{
		{Line: 3, Kind: "new"}, {Line: 4, Kind: "new"}, {Line: 5, Kind: "new"},
		{Line: 6, Kind: "unreliable", Reason: "ambiguous"}, {Line: 9, Kind: "new"},
	}
	if got := unmappedLinesOf(lines, "new", ""); got != "3-5, 9" {
		t.Fatalf("new lines = %q", got)
	}
	if got := unmappedLinesOf(lines, "unreliable", "ambiguous"); got != "6" {
		t.Fatalf("ambiguous lines = %q", got)
	}
}

func TestLineHistoryShowsTheTracedLineOfABlockRewrittenAtOnce(t *testing.T) {
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	dir := newTestRepository(t)
	file := filepath.Join(dir, "limits.txt")
	for _, value := range []string{"1", "2"} {
		text := "alpha = " + value + "\r\nbravo = " + value + "\r\ncharlie = " + value + "\r\n"
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		gitRun(t, dir, "-c", "core.autocrlf=false", "add", "limits.txt")
		gitRun(t, dir, "commit", "-m", "Set limits to "+value)
	}
	p := h.openCommit(dir)
	h.app.openFile(p, file)
	h.settleChain()
	d := p.docs.byPath(file)
	h.app.focusDocument(d.id)
	h.redraw()
	traceLine(h, p, d, 2)
	if len(p.lineHistory.history.Commits) != 2 {
		t.Fatalf("commits = %q, want two", lineHistorySubjects(p.lineHistory.history))
	}
	if h.shows("+ alpha = 1") || h.shows("+ alpha = 2") || !h.shows("+ bravo = 1") {
		t.Error("a commit's line shows a neighbour of the traced line")
	}
}
