package workbench

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprocess"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// debugConsoleText is what the shown session's console holds, for tests that wait for output.
func debugConsoleText(p *project) string {
	if p.debug.console == nil {
		return ""
	}
	return p.debug.console.output.all()
}

// decodedDebugOutput decodes one piece of DAP output as postDebugUpdate does.
func decodedDebugOutput(t *testing.T, decoder *outputDecoder, text string) outputChunk {
	t.Helper()
	decoder.mu.Lock()
	defer decoder.mu.Unlock()
	chunks, err := decodeDAPOutput(decoder, []core.DebugEvent{{Type: "stopped"}, {Type: "output", Output: text}})
	if err != nil || len(chunks) != 1 {
		t.Fatalf("decoded %q = %+v, err = %v; want one chunk", text, chunks, err)
	}
	return chunks[0]
}

// deliverDebugTestOutput decodes process output with one stream's decoder and applies it.
func deliverDebugTestOutput(t *testing.T, c *debugConsole, source debugOutputSource, decoder *outputDecoder, text string) {
	t.Helper()
	decoder.deliver(text, func(chunk outputChunk, err error) {
		if err != nil {
			t.Error(err)
		}
		c.apply(source, chunk)
	})
}

// A session's console keeps as many lines as a run's and drops the oldest first, where the
// panel used to keep only the last 200.
func TestDebugConsoleKeepsBoundedOutput(t *testing.T) {
	c := newDebugConsole("s1")
	lines := make([]styledLine, debugOutputMaxLines+50)
	for i := range lines {
		lines[i] = styledLine{text: "line " + strconv.Itoa(i)}
	}
	c.apply(debugOutputDAP, outputChunk{lines: lines})
	if got := c.output.count(); got != debugOutputMaxLines {
		t.Fatalf("console holds %d lines, want %d", got, debugOutputMaxLines)
	}
	if first := c.output.row(0).text; first != "line 50" {
		t.Fatalf("oldest kept line = %q, want %q", first, "line 50")
	}

	long := strings.Repeat("x", debugOutputBytes/4)
	c.apply(debugOutputStderr, outputChunk{lines: []styledLine{{text: long}, {text: long}, {text: long}, {text: long}, {text: long}}})
	if c.output.bytes > debugOutputBytes {
		t.Fatalf("console holds %d bytes, want at most %d", c.output.bytes, debugOutputBytes)
	}
}

// Clear drops what the console shows; output that arrives after it is shown.
func TestDebugConsoleClearKeepsLaterOutput(t *testing.T) {
	c := newDebugConsole("s1")
	c.apply(debugOutputDAP, outputChunk{lines: []styledLine{{text: "before"}}})
	c.find.open = true
	c.clear()
	if !c.output.empty() {
		t.Fatalf("cleared console still shows %q", c.output.all())
	}
	c.apply(debugOutputDAP, outputChunk{lines: []styledLine{{text: "after"}}})
	if got := c.output.all(); got != "after\n" {
		t.Fatalf("console after clear = %q, want %q", got, "after\n")
	}
}

// The adapter's DAP output and its process's own output share the console. A line one source
// has not finished is neither joined to the other's lines nor shown twice once it finishes.
func TestDebugConsoleInterleavesSourcesByWholeLines(t *testing.T) {
	h := newHarness(t, core.NewClient())
	decoders := h.app.newDebugOutputDecoders()
	c := newDebugConsole("s1")
	c.apply(debugOutputDAP, decodedDebugOutput(t, decoders.dap, "Breakpoint hit: "))
	deliverDebugTestOutput(t, c, debugOutputStderr, decoders.stderr, "adapter log\n")
	if got := c.output.all(); got != "adapter log\nBreakpoint hit: " {
		t.Fatalf("console = %q, want the process line before the unfinished DAP line", got)
	}
	c.apply(debugOutputDAP, decodedDebugOutput(t, decoders.dap, "line=25\n"))
	if got := c.output.all(); got != "adapter log\nBreakpoint hit: line=25\n" {
		t.Fatalf("console = %q, want the finished DAP line once", got)
	}
}

// DAP output is UTF-8 by protocol, so a console encoding setting for process output does not
// garble it, and its escapes become colors rather than text.
func TestDebugConsoleDecodesDAPOutputAsUTF8WithColors(t *testing.T) {
	h := newHarness(t, core.NewClient())
	h.app.setConsoleEncoding("gbk")
	decoders := h.app.newDebugOutputDecoders()

	chunk := decodedDebugOutput(t, decoders.dap, "\x1b[31mé\x1b[m\n")
	if len(chunk.lines) != 1 || chunk.lines[0].text != "é" {
		t.Fatalf("DAP output decoded = %+v, want one line %q", chunk.lines, "é")
	}
	if spans := chunk.lines[0].spans; len(spans) != 1 || spans[0].Style.Foreground == nil || spans[0].Style.Foreground.Index == nil || *spans[0].Style.Foreground.Index != 1 {
		t.Fatalf("DAP output colors = %+v, want one red range", spans)
	}
	processed, err := decoders.stderr.decode("é\n")
	if err != nil || len(processed.lines) != 1 || processed.lines[0].text != "茅" {
		t.Fatalf("process output decoded = %+v, err = %v; want the GBK reading %q", processed.lines, err, "茅")
	}
}

// Each session keeps its own console: switching sessions shows the other's output, and the
// first one's output is still there when the window switches back.
func TestDebugConsoleBelongsToItsSession(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	p := h.app.project
	first := &debugSession{generation: 1}
	first.view.console = newDebugConsole("first")
	second := &debugSession{generation: 1}
	second.view.console = newDebugConsole("second")
	p.debug.generation = 1
	p.debug.addSession(first)
	p.debug.addSession(second)
	defer p.debug.removeSession(first)
	defer p.debug.removeSession(second)

	h.app.applyDebugUpdate(p, first, core.DebugUpdate{State: "running", Events: []core.DebugEvent{{Type: "output", Output: "first\n"}}},
		[]outputChunk{plainDebugOutput("first\n")})
	h.app.applyDebugOutput(p, second, debugOutputStderr, plainDebugOutput("second\n"))
	if got := debugConsoleText(p); got != "second\n" {
		t.Fatalf("shown console = %q, want the second session's", got)
	}
	p.debug.selectSession(0)
	if got := debugConsoleText(p); got != "first\n" {
		t.Fatalf("console after switching = %q, want the first session's", got)
	}
}

// The Console tab works as a run's console does: a web address in the output opens in the
// browser, the menu of a line copies it and the whole output, and the actions on the right
// switch soft-wrap and clear the console.
func TestDebugConsoleActionsLinksAndMenu(t *testing.T) {
	var opened []string
	previous := openURL
	openURL = func(url string) error {
		opened = append(opened, url)
		return nil
	}
	t.Cleanup(func() { openURL = previous })
	h, p := pausedDebugSession(t)
	defer releaseLaunchedDebug(h, p)
	p.debug.section = debugSectionConsole
	h.app.deliverDebugProcessOutput(p, p.debug.activeSession(), buildprocess.Stdout, "Tomcat started on http://localhost:8080/.\n"+strings.Repeat("frame ", 80)+"end\n")
	awaitStateWithin(t, h, 10*time.Second, "the process output in the console", func() bool {
		return strings.Contains(debugConsoleText(p), "Tomcat started on")
	})
	for range 6 {
		h.settle()
	}

	h.clickNamed("http://localhost:8080/")
	h.settle()
	if len(opened) != 1 || opened[0] != "http://localhost:8080/" {
		t.Fatalf("opened = %v, want the printed address", opened)
	}

	c := p.debug.console
	tomcat := -1
	for i := range c.output.count() {
		if strings.HasPrefix(c.output.row(i).text, "Tomcat started on") {
			tomcat = i
		}
	}
	line, ok := c.view.RowRect(c.output.start + tomcat)
	if !ok {
		t.Fatal("the address line is not on screen")
	}
	// On "Tomcat", so the press lands on the line and not on its link.
	line.X += 10
	line.Width = 20
	h.rightClickAt(line)
	for _, label := range []string{"menu.copy", "git.console.copyOutput", "menu.selectAll", "desktop.editorFind.find", "git.console.clear", "git.console.wrap"} {
		if _, ok := h.popupHitEntry(h.shared(label)); !ok {
			t.Fatalf("the console menu has no %q", h.shared(label))
		}
	}
	h.click(center(h.popupHit(h.shared("menu.copy"))))
	if got := h.driver.Clipboard(); got != "Tomcat started on http://localhost:8080/." {
		t.Fatalf("Copy put %q on the clipboard, want the chosen line", got)
	}

	wrap := h.app.runWrap
	h.clickNamed(h.shared("git.console.wrap"))
	h.settle()
	if h.app.runWrap == wrap {
		t.Fatal("the soft-wrap action did not switch wrapping")
	}
	h.clickNamed(h.shared("git.console.clear"))
	h.settle()
	if got := debugConsoleText(p); got != "" {
		t.Fatalf("console after Clear = %q, want empty", got)
	}
}

// A tcpAnnounced adapter's stdout and stderr decode apart: an unfinished stderr line is not
// finished by the stdout line that follows it (Devin review on #3073).
func TestDebugConsoleKeepsProcessStreamsApart(t *testing.T) {
	h := newHarness(t, core.NewClient())
	decoders := h.app.newDebugOutputDecoders()
	c := newDebugConsole("s1")
	deliverDebugTestOutput(t, c, debugOutputStderr, decoders.stderr, "Waiting…")
	deliverDebugTestOutput(t, c, debugOutputStdout, decoders.stdout, "Adapter ready\n")
	if got := c.output.all(); got != "Adapter ready\nWaiting…" {
		t.Fatalf("console = %q, want the stdout line apart from the unfinished stderr line", got)
	}
	deliverDebugTestOutput(t, c, debugOutputStderr, decoders.stderr, " done\n")
	if got := c.output.all(); got != "Adapter ready\nWaiting… done\n" {
		t.Fatalf("console = %q, want the stderr line finished once", got)
	}
}

// Once a session leaves the list, the lines its sources left unfinished stay readable, each
// once, and Clear then empties the console.
func TestDebugConsoleFinishesOpenLinesWhenTheSessionEnds(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	p := h.app.project
	session := &debugSession{generation: 1, output: h.app.newDebugOutputDecoders()}
	session.view.console = newDebugConsole("ended")
	p.debug.generation = 1
	p.debug.addSession(session)
	c := p.debug.console
	c.apply(debugOutputDAP, decodedDebugOutput(t, session.output.dap, "Done"))
	deliverDebugTestOutput(t, c, debugOutputStderr, session.output.stderr, "Disconnected")
	p.debug.removeSession(session)
	if got := debugConsoleText(p); got != "Done\nDisconnected\n" {
		t.Fatalf("console after the session ended = %q, want both unfinished lines once", got)
	}
	c.clear()
	if got := debugConsoleText(p); got != "" {
		t.Fatalf("console after Clear = %q, want empty", got)
	}
}
