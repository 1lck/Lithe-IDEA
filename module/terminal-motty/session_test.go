package main

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
)

type fakeStream struct {
	output, input bytes.Buffer
	chunk, credit int
	reads, writes int
	wakes         int
	ended         bool
	events        []string
	sizes         [][4]int
	resizeStatus  int
}

func (h *fakeStream) read(dst []byte) (int, int) {
	h.reads++
	if h.output.Len() == 0 {
		if h.ended {
			return 0, eof
		}
		return 0, later
	}
	if h.chunk > 0 {
		dst = dst[:min(h.chunk, len(dst))]
	}
	n, _ := h.output.Read(dst)
	return n, ok
}

func (h *fakeStream) write(p []byte) (int, int) {
	h.writes++
	if h.credit == 0 {
		return 0, later
	}
	n, _ := h.input.Write(p[:min(len(p), h.credit)])
	h.credit -= n
	return n, ok
}

func (h *fakeStream) resize(c, r, w, height int) int {
	h.sizes = append(h.sizes, [4]int{c, r, w, height})
	return h.resizeStatus
}
func (h *fakeStream) wake()         { h.wakes++ }
func (h *fakeStream) emit(e string) { h.events = append(h.events, e) }

func snapshot(t *testing.T, s *session, limit int) string {
	t.Helper()
	buf := make([]byte, limit)
	n, rc := s.snapshot(buf)
	if rc != ok || n > limit || !utf8.Valid(buf[:n]) {
		t.Fatalf("snapshot rc=%d n=%d limit=%d", rc, n, limit)
	}
	return string(buf[:n])
}

func TestSelection(t *testing.T) {
	const selection = `{"variant":"canvas","provider":"dev.lithe.terminal.motty","session":"stream","surface":"canvas"}`
	if !matchesSelection([]byte(selection)) {
		t.Fatal("matching selection refused")
	}
	for _, value := range []string{"motty", "stream", "canvas"} {
		if matchesSelection([]byte(strings.Replace(selection, value, "other", 1))) {
			t.Errorf("accepted mismatched %q", value)
		}
	}
	if matchesSelection([]byte(strings.Replace(selection, `"surface":"canvas"`, `"surface":"child"`, 1))) {
		t.Fatal("accepted non-canvas surface")
	}
}

func TestHiddenStartRetainedTextAndClear(t *testing.T) {
	h := &fakeStream{chunk: 1}
	s := newSession(h)
	defer s.stop()
	if s.viewport(viewport{}) != ok || len(h.sizes) != 0 || s.clear() != gone {
		t.Fatal("hidden pre-start operations")
	}
	for _, bad := range []string{"prefix\x1b[6n", "\u009b6n", "\x00", "\x7f", "\xff", strings.Repeat("a", maxText+1)} {
		if s.prefill([]byte(bad)) != invalid {
			t.Fatal("accepted non-plain or oversized prefill")
		}
	}
	if s.prefill([]byte("历史\r\n保留")) != ok || h.writes != 0 || h.reads != 0 || len(h.events) != 0 {
		t.Fatal("prefill performed transport I/O")
	}
	if s.start([]byte(`{"argv":[]}`)) != invalid || s.start([]byte("{}")) != ok || s.start([]byte("{}")) != invalid {
		t.Fatal("start plan/state validation")
	}
	if s.prefill([]byte("x")) != gone || s.key(gfx.KeyEvent{Key: gfx.KeyEnter}) {
		t.Fatal("late prefill or hidden input")
	}
	h.output.WriteString("\x1b[31m中文\x1b[m\x1b[8msecret\x1b[m")
	if s.pump(readable, 100000) != ok || h.writes != 0 {
		t.Fatal("hidden pump")
	}
	if got := snapshot(t, s, 1024); got != "历史\n保留\n中文" {
		t.Fatalf("retained %q", got)
	}
	for limit, want := range map[int]string{1: "", 2: "", 3: "文", 5: "文", 6: "中文"} {
		if got := snapshot(t, s, limit); got != want {
			t.Errorf("tail(%d)=%q want %q", limit, got, want)
		}
	}
	if s.clear() != ok || snapshot(t, s, 200) != "" || h.writes != 0 {
		t.Fatal("clear must erase all rows without input")
	}
}

func TestSnapshotReusesBufferForLongHistory(t *testing.T) {
	s := newSession(&fakeStream{})
	defer s.stop()
	if s.start([]byte("{}")) != ok {
		t.Fatal("hidden start")
	}
	s.screen.Write([]byte(strings.Repeat("build output\r\n", 2000) + "last 界"))
	dst := make([]byte, 6)
	allocs := testing.AllocsPerRun(10, func() {
		n, rc := s.snapshot(dst)
		if rc != ok || string(dst[:n]) != "st 界" {
			t.Fatalf("snapshot = %q, status %d", dst[:n], rc)
		}
	})
	if allocs > 1 {
		t.Fatalf("small snapshot of a long history allocated %.0f times", allocs)
	}
}

func TestMottyDSRAndKeyboardBackpressure(t *testing.T) {
	h := &fakeStream{chunk: 1, credit: 2}
	s := newSession(h)
	defer s.stop()
	if s.start([]byte("{}")) != ok {
		t.Fatal("hidden start")
	}
	h.output.WriteString("\x1b[4;3H中\x1b[6n\x1b[5n")
	if s.pump(readable, 100000) != ok || h.input.String() != "\x1b[" || h.writes != 1 {
		t.Fatalf("partial write: %q, %d calls", h.input.String(), h.writes)
	}
	if s.pump(writable, 100000) != ok || h.writes != 2 || h.input.String() != "\x1b[" {
		t.Fatal("Later must preserve the complete suffix")
	}
	if s.viewport(viewport{width: 800, height: 528, widthPX: 1600, heightPX: 1056, visible: true, focused: true}) != ok || !s.key(gfx.KeyEvent{Key: gfx.KeyEnter}) {
		t.Fatal("visible Enter not accepted")
	}
	h.ended = true
	if s.pump(readable|tick, 100000) != ok || h.writes != 2 || !s.ended {
		t.Fatal("blocked suffix retried before writable, or EOF lost")
	}
	const want = "\x1b[4;5R\x1b[0n\r"
	for n := 3; n <= len(want); n++ {
		h.credit = 1
		if s.pump(writable, 100000) != ok || h.input.String() != want[:n] {
			t.Fatalf("byte %d got %q, want %q", n, h.input.String(), want[:n])
		}
	}
	if len(s.pending) != 0 || s.key(gfx.KeyEvent{Key: gfx.KeyEnter}) {
		t.Fatal("pending bytes or new input after EOF")
	}
}

func TestResizeAndDrain(t *testing.T) {
	h := &fakeStream{}
	s := newSession(h)
	defer s.stop()
	configure(t, s, "")
	v := gridView(10, 2)
	v.visible, v.widthPX, v.heightPX = false, 2*v.width, 2*v.height
	// The program is told the size of its grid, without the margins.
	if s.viewport(v) != ok || s.viewport(v) != ok || len(h.sizes) != 1 || h.sizes[0] != [4]int{10, 2, 200, 88} {
		t.Fatalf("resize %v", h.sizes)
	}
	v.widthPX = 3 * v.width
	if s.viewport(v) != ok || len(h.sizes) != 2 {
		t.Fatal("pixel-only resize lost")
	}
	h.resizeStatus = failed
	v.width = 400
	if s.viewport(v) != failed {
		t.Fatal("resize rejection ignored")
	}
	if c, r := s.screen.Size(); c != 10 || r != 2 {
		t.Fatal("failed resize mutated grid")
	}
	s.start([]byte("{}"))
	h.output.WriteString("old\r\nrow2\r\nrow3\x1b[6n")
	if s.pump(readable, 100000) != ok || snapshot(t, s, 128) != "old\nrow2\nrow3" || h.writes != 1 {
		t.Fatal("scrollback or pending DSR")
	}
	if s.clear() != ok || snapshot(t, s, 128) != "" || s.beginClose() != ok {
		t.Fatal("clear/close")
	}
	h.output.WriteString("最后\x1b[6n")
	h.ended, h.credit = true, 100
	if s.pump(readable|writable, 100000) != ok || s.pump(readable, 100000) != ok ||
		snapshot(t, s, 128) != "最后" || s.viewport(v) != gone || s.clear() != gone || h.writes != 1 || len(h.sizes) != 3 {
		t.Fatal("drain must allow only output and snapshot")
	}
	if strings.Join(h.events, ",") != `{"event":"ready"},{"event":"drained"}` {
		t.Fatalf("events %v", h.events)
	}
}

func TestPumpWakeAndReadSize(t *testing.T) {
	h := &fakeStream{}
	s := newSession(h)
	defer s.stop()
	v := viewport{width: 800, height: 528, widthPX: 800, heightPX: 528, visible: true, focused: true}
	if s.viewport(v) != ok || s.start([]byte("{}")) != ok {
		t.Fatal("start")
	}
	h.output.WriteString(strings.Repeat("a", 32<<10))
	if s.pump(readable, 1000000) != ok || h.reads != 2 || h.wakes != 0 || len(s.unread) != 0 {
		t.Fatalf("32 KiB reads=%d wakes=%d unread=%d", h.reads, h.wakes, len(s.unread))
	}
	if s.pump(tick, 1000000) != ok || s.pump(readable, 1000000) != ok || h.wakes != 0 || h.reads != 3 {
		t.Fatal("idle Tick or Later scheduled more work")
	}
	h.chunk = 1
	h.output.WriteString("\x1b[?25l中文")
	if s.pump(readable, 1000000) != ok || h.wakes != 0 || !strings.HasSuffix(snapshot(t, s, 12), "中文") {
		t.Fatal("ordinary reads should update the grid without duplicating host invalidation")
	}
	s.viewport(viewport{})
	h.output.WriteString(strings.Repeat("z", 65))
	if s.pump(readable, 1000000) != ok || h.wakes != 1 || h.output.Len() != 1 {
		t.Fatal("hidden drain did not yield exactly once")
	}
	if s.pump(tick, 1000000) != ok || h.output.Len() != 0 || h.wakes != 1 {
		t.Fatal("hidden continuation did not stop at Later")
	}
	if s.viewport(v) != ok || s.viewport(v) != ok || h.wakes != 2 {
		t.Fatal("hidden output needs one wake on reveal")
	}
	h.ended = true
	if s.pump(readable, 1000000) != ok || s.pump(readable, 1000000) != ok || h.wakes != 3 {
		t.Fatal("EOF should invalidate only once")
	}
}

func TestPumpContinuationWake(t *testing.T) {
	h := &fakeStream{chunk: 1}
	s := newSession(h)
	defer s.stop()
	s.viewport(viewport{width: 800, height: 528, widthPX: 800, heightPX: 528, visible: true, focused: true})
	s.start([]byte("{}"))
	h.output.WriteString(strings.Repeat("a", 64) + "b")
	if s.pump(readable, 1000000) != ok || h.wakes != 1 || h.output.Len() != 1 {
		t.Fatal("read progress must not suppress the budget continuation")
	}
	if s.pump(tick, 1000000) != ok || h.wakes != 1 || snapshot(t, s, 2) != "ab" {
		t.Fatal("host already invalidates a continuation with a positive read")
	}
	// Simulate a previous budget cut within one read. The host only sees
	// Later this time, so cannot know the buffered bytes changed the grid.
	s.unread, s.reading = []byte("尾"), true
	if s.pump(tick, 1000000) != ok || h.wakes != 2 || snapshot(t, s, 3) != "尾" {
		t.Fatal("buffered-only progress lost its wake")
	}
	h.ended = true
	h.output.WriteString("!")
	if s.pump(readable, 1000000) != ok || !s.ended || h.wakes != 2 {
		t.Fatal("EOF in the same pump as a read duplicated invalidation")
	}
	if s.clear() != ok || h.wakes != 3 {
		t.Fatal("clear outside pump needs its own wake")
	}
}

func TestPumpReplyFlood(t *testing.T) {
	h := &fakeStream{ended: true}
	s := newSession(h)
	defer s.stop()
	s.start([]byte("{}"))
	const count = 30000
	h.output.WriteString(strings.Repeat("\x1b[6n", count) + "最后")
	if s.pump(readable, 1000000) != ok || !s.blocked || !s.reading || s.broken || len(s.unread) == 0 {
		t.Fatalf("missing backpressure: pending=%d unread=%d", len(s.pending), len(s.unread))
	}
	reads := h.reads
	if s.pump(tick, 1000000) != ok || h.writes != 1 || h.reads != reads || h.wakes != 0 {
		t.Fatal("blocked pump polled without a writable edge")
	}
	h.credit = maxText
	if s.pump(writable, 1000000) != ok || !s.ended || h.input.String() != strings.Repeat("\x1b[1;1R", count) || snapshot(t, s, 32) != "最后" {
		t.Fatalf("lost buffered data or replies: input=%d eof=%v", h.input.Len(), s.ended)
	}
}

func TestCloseBeforeStart(t *testing.T) {
	h := &fakeStream{}
	s := newSession(h)
	defer s.stop()
	if s.beginClose() != ok || s.pump(readable, 1) != ok || h.reads != 0 || s.start([]byte("{}")) == ok {
		t.Fatal("close before start must not open a stream")
	}
}
