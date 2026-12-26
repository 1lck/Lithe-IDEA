package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"

	"alma-herdr/core"
	"alma-herdr/pty"
	"alma-herdr/theme"
)

// screenBackend is one conversation whose program is what the test prints.
type screenBackend struct {
	scriptedBackend
	term *pty.MockPTY
}

func (b *screenBackend) Terminal(string) core.TerminalSnapshot { return b.term.Snapshot() }

func (b *screenBackend) TerminalHistory(_ string, from, count int) [][]core.TerminalCell {
	return b.term.HistoryRows(from, count)
}

func (b *screenBackend) ResizeTerminal(_ string, cols, rows int) error {
	return b.term.Resize(cols, rows)
}

func (b *screenBackend) SendTerminalKeys(_ string, keys ...string) error {
	return b.term.SendKeys(keys...)
}

func (b *screenBackend) TurnTerminalWheel(_ string, lines, col, row int) error {
	return b.term.Wheel(lines, col, row)
}

func (b *screenBackend) print(from, to int) {
	for i := from; i < to; i++ {
		b.term.Feed(fmt.Sprintf("\r\nline-%04d", i))
	}
}

func openScreen(t testing.TB, agent core.AgentKind) (*App, *screenBackend, *headless.Session) {
	t.Helper()
	b := &screenBackend{
		scriptedBackend: scriptedBackend{
			DemoStore: NewDemoStore(),
			session: core.Session{
				ID: "s1", WorkspaceID: "ws", Title: "A conversation", Agent: agent,
				Status: core.StatusIdle, TranscriptPath: "/t.jsonl", Attached: true,
			},
		},
		term: pty.NewMockPTY(agent, 80, 24),
	}
	a := New(Options{Backend: b, Mode: theme.ModeLight, PromptGuard: -1, Width: 1240, Height: 780})
	t.Cleanup(a.Close)
	sess, err := headless.Open(a.Config(), nil, headless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sess.Close)
	a.SetViewMode(ViewTerminal)
	repaint(t, sess)
	b.term.ClearSent()
	return a, b, sess
}

func repaint(t testing.TB, sess *headless.Session) {
	t.Helper()
	// What is drawn depends on the size of the last layout.
	for range 3 {
		if err := sess.Frame(); err != nil {
			t.Fatal(err)
		}
	}
	if err := sess.Rest(); err != nil {
		t.Fatal(err)
	}
}

// lines are the first and the last printed line that is drawn.
func lines(sess *headless.Session) (first, last string) {
	for _, text := range sess.Texts() {
		for _, word := range strings.Fields(text) {
			if !strings.HasPrefix(word, "line-") {
				continue
			}
			if first == "" || word < first {
				first = word
			}
			last = max(last, word)
		}
	}
	return first, last
}

func overTerminal(t testing.TB, sess *headless.Session) (x, y float32) {
	t.Helper()
	hit, ok := sess.Hit("Terminal")
	for _, h := range sess.Snapshot().Hits {
		if h.Label == "Terminal" && h.Bounds.Height > hit.Bounds.Height {
			hit, ok = h, true
		}
	}
	if !ok || hit.Bounds.Height < 200 {
		t.Fatalf("no terminal, only %+v", hit)
	}
	return hit.Bounds.X + 60, hit.Bounds.Y + 100
}

func turn(t testing.TB, sess *headless.Session, delta float32) {
	t.Helper()
	x, y := overTerminal(t, sess)
	if err := sess.Scroll(gfx.ScrollEvent{X: x, Y: y, DeltaY: delta, Precise: true}); err != nil {
		t.Fatal(err)
	}
	repaint(t, sess)
}

func TestTheTerminalScrollsBackAndStaysThere(t *testing.T) {
	_, b, sess := openScreen(t, core.AgentCodex)
	b.print(0, 500)
	repaint(t, sess)
	if first, last := lines(sess); last != "line-0499" || first < "line-0400" {
		t.Fatalf("the end of the output must show, not %s to %s", first, last)
	}

	turn(t, sess, -3000)
	back, end := lines(sess)
	if end >= "line-0450" || back == "" {
		t.Fatalf("scrolled up, %s to %s show", back, end)
	}
	b.print(500, 520)
	repaint(t, sess)
	if first, last := lines(sess); first != back || last != end {
		t.Fatalf("new output moved the view from %s-%s to %s-%s", back, end, first, last)
	}

	// More than is kept: the lines that are looked at stay as long as they exist.
	b.print(520, 520+pty.HistoryLimit-200)
	repaint(t, sess)
	if first, _ := lines(sess); first != back {
		t.Fatalf("dropping older lines moved the view from %s to %s", back, first)
	}

	turn(t, sess, -1e6)
	if first, _ := lines(sess); first > "line-0350" {
		t.Fatalf("the oldest line in reach is %s", first)
	}
	x, y := overTerminal(t, sess)
	if err := sess.Click(x, y); err != nil {
		t.Fatal(err)
	}
	if err := sess.Keys("x"); err != nil {
		t.Fatal(err)
	}
	repaint(t, sess)
	if _, last := lines(sess); last != fmt.Sprintf("line-%04d", 520+pty.HistoryLimit-200-1) {
		t.Fatalf("typing must go back to the prompt, but %s is the last line", last)
	}
	if sent := b.term.Sent(); len(sent) != 1 || string(sent[0].Raw) != "x" {
		t.Fatalf("the program got %+v", sent)
	}
}

func TestPageKeysTurnTheTerminalWhereThereIsSomethingAbove(t *testing.T) {
	_, b, sess := openScreen(t, core.AgentCodex)
	x, y := overTerminal(t, sess)
	if err := sess.Click(x, y); err != nil {
		t.Fatal(err)
	}
	b.print(0, 200)
	repaint(t, sess)
	before, _ := lines(sess)
	if err := sess.Keys("pageup"); err != nil {
		t.Fatal(err)
	}
	repaint(t, sess)
	if first, _ := lines(sess); first >= before || len(b.term.Sent()) != 0 {
		t.Fatalf("from %s to %s, and the program got %+v", before, first, b.term.Sent())
	}

	b.term.Feed("\x1b[?1049h\x1b[Ha page")
	repaint(t, sess)
	if err := sess.Keys("pageup"); err != nil {
		t.Fatal(err)
	}
	repaint(t, sess)
	if sent := b.term.Sent(); len(sent) != 1 || string(sent[0].Raw) != "\x1b[5~" {
		t.Fatalf("a full-screen program got %+v", sent)
	}
}

func TestTheWheelIsTheProgramsOnAPageOfItsOwn(t *testing.T) {
	_, b, sess := openScreen(t, core.AgentCodex)
	b.print(0, 200)
	b.term.Feed("\x1b[?1049h\x1b[?1000h\x1b[?1006h\x1b[Ha page")
	repaint(t, sess)
	turn(t, sess, -60)
	sent := b.term.Sent()
	if len(sent) != 1 || sent[0].Kind != pty.MockInputWheel || !strings.HasPrefix(string(sent[0].Raw), "\x1b[<64;") {
		t.Fatalf("the program got %+v", sent)
	}
	if first, _ := lines(sess); first != "" {
		t.Fatalf("the shell's old line %s shows behind the page", first)
	}

	b.term.Feed("\x1b[?1000l\x1b[?1006l\x1b[?1049l")
	b.term.ClearSent()
	repaint(t, sess)
	turn(t, sess, -600)
	if first, _ := lines(sess); first >= "line-0170" || len(b.term.Sent()) != 0 {
		t.Fatalf("back on the main screen the view shows %s and the program got %+v", first, b.term.Sent())
	}
}

func TestAProgramThatJustStartedShowsInALowPanel(t *testing.T) {
	g := terminalGrid{room: gfx.Size{Height: 2*termPadY + 10*20}, line: 20}
	snap := core.TerminalSnapshot{Lines: make([]string, 24), CursorRow: 3}
	if rows := g.shownRows(snap); rows != 10 {
		t.Errorf("%d rows, want the 10 there is room for", rows)
	}
	snap.Lines[15] = "status"
	if rows := g.shownRows(snap); rows != 16 {
		t.Errorf("%d rows, want them to the last that is not blank", rows)
	}
}

func BenchmarkPaintTerminalScrolledBack(b *testing.B) {
	_, back, sess := openScreen(b, core.AgentCodex)
	back.print(0, pty.HistoryLimit)
	repaint(b, sess)
	turn(b, sess, -5000)
	b.ReportAllocs()
	for b.Loop() {
		if err := sess.Frame(); err != nil {
			b.Fatal(err)
		}
	}
}
