package workbench

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprocess"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/ui/textview"
)

// This file keeps the Debug window's Console tab: each session's bounded output, decoded for its
// colors like a run's console, and the view that shows it (debug_view.go).

const (
	// debugOutputMaxLines and debugOutputBytes bound one session's console like a run's: whole
	// lines, oldest dropped first.
	debugOutputMaxLines = 4000
	debugOutputBytes    = 4 << 20
	// debugDAPEncoding is what a DAP output event is decoded with: the protocol's messages are
	// UTF-8 JSON, whatever the console encoding setting says about process output.
	debugDAPEncoding = "utf-8"
)

// debugOutputSource is where a piece of a session's console output came from.
type debugOutputSource int

const (
	// debugOutputDAP is the adapter's DAP output events.
	debugOutputDAP debugOutputSource = iota
	// debugOutputStdout and debugOutputStderr are what the adapter process writes outside the
	// DAP stream: a stdio adapter's standard error, or a tcpAnnounced adapter's two streams
	// besides its announcement. Each stream keeps its own decoder, so an unfinished line on one
	// is never finished by the other.
	debugOutputStdout
	debugOutputStderr
	debugOutputSources
)

// debugProcessSource is the console source of one of the adapter process's streams.
func debugProcessSource(stream buildprocess.Stream) debugOutputSource {
	if stream == buildprocess.Stderr {
		return debugOutputStderr
	}
	return debugOutputStdout
}

// debugConsole is one session's console. Window thread only. It lives behind a pointer in the
// session's view, which the Debug window copies as it switches sessions, so the text view and
// its selection are never copied.
type debugConsole struct {
	// key names the console's view, so each session's keeps its own scroll and focus.
	key         string
	output      outputBuffer
	view        textview.View
	find        outputFind
	scrollToEnd bool
	// opens is each source's line still being written and recent the sources, the one that
	// wrote last first. The buffer has room for one open line: it shows that of the most recent
	// source that has one, and a hidden open line comes back whole once its source finishes it.
	opens  [debugOutputSources]styledLine
	recent [debugOutputSources]debugOutputSource
}

func newDebugConsole(sessionID string) *debugConsole {
	c := &debugConsole{key: "debugconsole/" + sessionID, output: newOutputBuffer(debugOutputMaxLines, debugOutputBytes)}
	for i := range c.recent {
		c.recent[i] = debugOutputSource(i)
	}
	return c
}

// apply adds a decoded chunk from one source. Each source's decoder repeats its open line in
// the line that finishes it, so lines from different sources interleave whole and none is shown
// twice.
func (c *debugConsole) apply(source debugOutputSource, chunk outputChunk) {
	c.opens[source] = chunk.open
	at := 0
	for c.recent[at] != source {
		at++
	}
	copy(c.recent[1:at+1], c.recent[:at])
	c.recent[0] = source
	chunk.open = styledLine{}
	for _, recent := range c.recent {
		if c.opens[recent].text != "" {
			chunk.open = c.opens[recent]
			break
		}
	}
	c.output.apply(chunk)
}

// finish ends the lines still being written, the oldest writer's first, once the session is
// gone and no source will finish them: they stay readable and copyable, and Clear drops them.
func (c *debugConsole) finish() {
	if c == nil {
		return
	}
	var lines []styledLine
	for i := len(c.recent) - 1; i >= 0; i-- {
		if open := c.opens[c.recent[i]]; open.text != "" {
			lines = append(lines, open)
		}
	}
	c.opens = [debugOutputSources]styledLine{}
	if len(lines) > 0 || c.output.open.text != "" {
		c.output.apply(outputChunk{lines: lines})
	}
}

// clear drops the lines the console shows; the lines still being written stay, as a run's do.
func (c *debugConsole) clear() {
	c.output.clear()
	c.find.invalidate()
}

// debugOutputDecoders turns a session's output into styled lines, one decoder for each source.
// They run off the window thread; nil decoders (a session built without a kernel) split the text
// as it is.
type debugOutputDecoders struct {
	dap, stdout, stderr *outputDecoder
}

func (a *App) newDebugOutputDecoders() debugOutputDecoders {
	if a.kernel == nil {
		return debugOutputDecoders{}
	}
	return debugOutputDecoders{
		dap:    newOutputDecoder(a.kernel, core.OutputEncodingPolicy{Setting: debugDAPEncoding}),
		stdout: newOutputDecoder(a.kernel, a.outputEncodingPolicy()),
		stderr: newOutputDecoder(a.kernel, a.outputEncodingPolicy()),
	}
}

// decodeDAPOutput decodes the output events of one update in order, one chunk for each. The
// decoder's lock is held by the caller (postDebugUpdate), so the chunks of two updates reach the
// window in the order their events were decoded.
func decodeDAPOutput(decoder *outputDecoder, events []core.DebugEvent) ([]outputChunk, error) {
	var chunks []outputChunk
	var failure error
	for _, event := range events {
		if event.Type != "output" {
			continue
		}
		if decoder == nil {
			chunks = append(chunks, plainDebugOutput(event.Output))
			continue
		}
		chunk, err := decoder.decode(event.Output)
		if failure == nil {
			failure = err
		}
		chunks = append(chunks, chunk)
	}
	return chunks, failure
}

// plainDebugOutput is text split into whole lines without decoding, for a session without
// decoders: with no decoder to carry an unfinished line on, the last line counts as finished.
func plainDebugOutput(text string) outputChunk {
	lines, open := splitPlainOutput(nil, styledLine{}, text)
	if open.text != "" {
		lines = append(lines, open)
	}
	return outputChunk{lines: lines}
}

// deliverDebugProcessOutput decodes text one of the adapter process's streams wrote outside the
// DAP stream and adds it to the session's console. It runs on the goroutine that read the text.
func (a *App) deliverDebugProcessOutput(p *project, session *debugSession, stream buildprocess.Stream, text string) {
	if text == "" {
		return
	}
	source := debugProcessSource(stream)
	post := func(chunk outputChunk, failure error) {
		a.post(func(a *App) {
			a.reportOutputStyleFailure(failure)
			a.applyDebugOutput(p, session, source, chunk)
		})
	}
	decoder := session.output.stdout
	if source == debugOutputStderr {
		decoder = session.output.stderr
	}
	if decoder == nil {
		post(plainDebugOutput(text), nil)
		return
	}
	decoder.deliver(text, post)
}

// applyDebugOutput adds a decoded chunk to the console of a session the project still runs.
func (a *App) applyDebugOutput(p *project, session *debugSession, source debugOutputSource, chunk outputChunk) {
	if a.project != p || !p.debug.hasSession(session) {
		return
	}
	defer p.debug.bindSession(session)()
	if p.debug.console != nil {
		p.debug.console.apply(source, chunk)
	}
}
