//go:build darwin && cgo

package nativeplugin

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
)

func startSleepyTerminal(t *testing.T) *processTerminal {
	t.Helper()
	saved := terminalSleepAfter
	terminalSleepAfter = time.Millisecond
	t.Cleanup(func() { terminalSleepAfter = saved })
	return startProcessTerminal(t)
}

func (s *processTerminal) hide() { checkTerminal(s.t, s.Viewport(testViewport(false))) }

func (s *processTerminal) untilAsleep() {
	s.t.Helper()
	link := s.link // nil if it already sleeps
	s.until("sleep", func() bool { return s.sleep.asleep })
	if link != nil {
		waitClosed(s.t, "the process to end", link.dead)
	}
}

// A hidden terminal gives its process back, still knows its text, and is the same as
// before once it is shown. Its program notices only what it would notice anyway.
func TestTerminalProcessSleeps(t *testing.T) {
	s := startSleepyTerminal(t)
	s.show("?\n#", "640;")
	narrow := testViewport(true)
	narrow.Width, narrow.WidthPX = narrow.Width/2, narrow.WidthPX/2
	checkTerminal(t, s.Viewport(narrow)) // what was printed before keeps its width
	s.show("#before", "640;320;before")
	picture := s.frame
	s.typed, s.sizes = "", nil
	narrow.Visible, narrow.Focused = false, false
	checkTerminal(t, s.Viewport(narrow))
	s.untilAsleep()
	for limit, want := range map[int]string{1 << 10: "640;320;before", 3: "ore"} {
		if text, err := s.Snapshot(limit); err != nil || text != want {
			t.Fatalf("a sleeping terminal says %q, %v", text, err)
		}
	}
	if s.frame != picture || s.typed != "" || len(s.sizes) > 0 {
		t.Fatalf("falling asleep changed the picture or told the shell %q, %v", s.typed, s.sizes)
	}

	narrow.Visible, narrow.Focused = true, true
	checkTerminal(t, s.Viewport(narrow))
	if s.frame != picture || !s.keyEvent(gfx.KeyEvent{Text: "early"}).Handled {
		t.Fatal("the last picture is gone or the first key is lost")
	}
	s.until("the picture of the new process", func() bool { return s.frame != picture })
	if s.shown() != "640;320;before" {
		t.Fatalf("it came back as %q", s.shown())
	}
	s.until("the first key", func() bool { return s.typed != "" })
	if s.typed != "early" || len(s.sizes) > 0 || s.restarts > 0 {
		t.Fatalf("the shell got %q and %v, %d restarts", s.typed, s.sizes, s.restarts)
	}
}

// Output wakes it, because a program may ask something, and it goes back to sleep.
func TestTerminalProcessWakesForOutput(t *testing.T) {
	s := startSleepyTerminal(t)
	s.show("?first", "first")
	s.until("an answer", func() bool { return s.typed == "answer" })
	s.hide()
	for range 2 {
		s.untilAsleep()
		s.typed = ""
		s.output = []byte("?.")
		s.until("an answer", func() bool { return s.typed == "answer" })
	}
	s.untilAsleep()
	s.ended = true
	s.until("the end of the output", func() bool { return s.terminalProcess.ended })
	if s.link != nil || s.sleep.asleep != true {
		t.Fatal("the end of the program woke the terminal")
	}
	checkTerminal(t, s.Viewport(testViewport(true)))
	s.show("", "first..")
	if s.typed != "answer" {
		t.Fatalf("the shell got %q", s.typed)
	}
}

func TestTerminalProcessStaysAwake(t *testing.T) {
	s := startSleepyTerminal(t)
	s.show("text", "text")
	idle := func(why string) {
		t.Helper()
		s.sleep.due.Store(true)
		for range 3 {
			checkTerminal(t, s.Pump(TerminalReadable, 1000))
			s.link.ask(terminalStartWait, true, procSync)
		}
		checkTerminal(t, s.Pump(TerminalReadable, 1000))
		if s.link == nil {
			t.Fatal("sleeps " + why)
		}
	}
	if !s.scrollEvent(gfx.ScrollEvent{DeltaY: 10}).Handled {
		t.Fatal("the fixture did not scroll")
	}
	s.hide()
	idle("although the user scrolled up")
	checkTerminal(t, s.Viewport(testViewport(true)))
	s.keyEvent(gfx.KeyEvent{Text: "k"}) // scrolls down again
	s.log.forget()
	s.hide()
	idle("without all of the output")
}

func TestTerminalLog(t *testing.T) {
	played := func(g *terminalLog) (kinds []uint32, output string) {
		var b strings.Builder
		checkTerminal(t, g.play()(&b))
		for m := range terminalMessages([]byte(b.String())) {
			if m.kind == procOutput {
				output += string(m.body)
			} else {
				kinds = append(kinds, m.kind)
			}
		}
		return kinds, output
	}
	var g terminalLog
	g.add(procConfigure, []byte("first"))
	g.add(procViewport, []byte("small"))
	g.add(procStart, nil)
	g.add(procKey, []byte("not part of the state"))
	var want strings.Builder
	for i := range 60_000 {
		line := fmt.Sprintf("line %d\n", i)
		want.WriteString(line)
		g.add(procOutput, []byte(line))
	}
	g.add(procViewport, []byte("large"))
	kinds, output := played(&g)
	if len(g.chunks) < 3 || !slices.Equal(kinds, []uint32{procConfigure, procViewport, procStart, procViewport}) || output != want.String() {
		t.Fatalf("%d chunks, messages %v, %d of %d bytes", len(g.chunks), kinds, len(output), want.Len())
	}

	for block := []byte(strings.Repeat("0123456789abcde\n", 2<<10)); !g.cut; {
		g.add(procOutput, block)
	}
	if g.chunks != nil || g.size < terminalLogBytes {
		t.Fatalf("cut after %d bytes, %d chunks left", g.size, len(g.chunks))
	}
	g.add(procConfigure, []byte("second"))
	g.add(procOutput, []byte("the end"))
	g.add(procOutputEnd, nil)
	kinds, output = played(&g)
	if !slices.Equal(kinds, []uint32{procConfigure, procConfigure, procViewport, procStart, procOutputEnd}) ||
		len(output) > terminalRecentBytes || !strings.HasPrefix(output, "0123456789") || !strings.HasSuffix(output, "\nthe end") {
		t.Fatalf("messages %v, %d bytes from %.20q", kinds, len(output), output)
	}
	g.add(procClear, nil)
	if _, output = played(&g); output != "" {
		t.Fatalf("cleared output came back: %.20q", output)
	}
}

// The theme can change while a terminal sleeps. Its program hears of it afterwards.
func TestTerminalProcessChangesAsleep(t *testing.T) {
	s := startSleepyTerminal(t)
	s.show("text", "text")
	s.hide()
	s.untilAsleep()
	checkTerminal(t, s.Configure(json.RawMessage(`{"theme":"light"}`)))
	if s.link != nil || len(s.pending) != 1 || s.pending[0].kind != procConfigure {
		t.Fatalf("waiting for the next process: %v", s.pending)
	}
	checkTerminal(t, s.Viewport(testViewport(true)))
	picture := s.frame
	s.until("the picture of the new process", func() bool { return s.frame != picture })
	if string(s.log.config) != `{"theme":"light"}` || len(s.pending) > 0 {
		t.Fatalf("configured %s, waiting %v", s.log.config, s.pending)
	}
}

// While there is no process, the output of the shell waits in full, however small its
// pieces are, and a key someone leans on does not fill the memory.
func TestTerminalProcessPostpones(t *testing.T) {
	var p terminalProcess
	for range 5 * terminalMaxTyped {
		p.postpone(procOutput, []byte("ab"))
	}
	for range 5 * terminalMaxTyped {
		p.postpone(procKey, []byte("k"))
	}
	p.postpone(procViewport, []byte("size"))
	p.postpone(procOutput, []byte("end"))
	output, keys := 0, 0
	for _, m := range p.pending {
		switch m.kind {
		case procOutput:
			output += len(m.body)
		case procKey:
			keys++
		}
	}
	last := p.pending[len(p.pending)-2:]
	if output != 10*terminalMaxTyped+3 || keys == 0 || keys > terminalMaxTyped || last[0].kind != procViewport || string(last[1].body) != "end" {
		t.Fatalf("%d bytes of output, %d keys, then %+v", output, keys, last)
	}
}
