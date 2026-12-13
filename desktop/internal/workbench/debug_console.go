package workbench

import (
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
	// debugOutputProcess is what the adapter process writes outside the DAP stream: a stdio
	// adapter's standard error, or a tcpAnnounced adapter's output besides its announcement.
	debugOutputProcess
	debugOutputSources
)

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
	// opens is each source's line still being written. The buffer has room for one: it shows
	// the open line of the source that wrote last, or the other's when that one has none, and
	// a hidden open line comes back whole once its source finishes it.
	opens [debugOutputSources]styledLine
}

func newDebugConsole(sessionID string) *debugConsole {
	return &debugConsole{key: "debugconsole/" + sessionID, output: newOutputBuffer(debugOutputMaxLines, debugOutputBytes)}
}

// apply adds a decoded chunk from one source. Each source's decoder repeats its open line in
// the line that finishes it, so lines from the two sources interleave whole and none is shown
// twice.
func (c *debugConsole) apply(source debugOutputSource, chunk outputChunk) {
	c.opens[source] = chunk.open
	if chunk.open.text == "" {
		chunk.open = c.opens[debugOutputSources-1-source]
	}
	c.output.apply(chunk)
}

// clear drops the lines the console shows; the lines still being written stay, as a run's do.
func (c *debugConsole) clear() {
	c.output.clear()
	c.find.invalidate()
}

// debugOutputDecoders turns a session's output into styled lines. They run off the window
// thread; nil decoders (a session built without a kernel) split the text as it is.
type debugOutputDecoders struct {
	dap, process *outputDecoder
}

func (a *App) newDebugOutputDecoders() debugOutputDecoders {
	if a.kernel == nil {
		return debugOutputDecoders{}
	}
	return debugOutputDecoders{
		dap:     newOutputDecoder(a.kernel, core.OutputEncodingPolicy{Setting: debugDAPEncoding}),
		process: newOutputDecoder(a.kernel, a.outputEncodingPolicy()),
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

// deliverDebugProcessOutput decodes text the adapter process wrote outside the DAP stream and
// adds it to the session's console. It runs on the goroutine that read the text.
func (a *App) deliverDebugProcessOutput(p *project, session *debugSession, text string) {
	if text == "" {
		return
	}
	post := func(chunk outputChunk, failure error) {
		a.post(func(a *App) {
			a.reportOutputStyleFailure(failure)
			a.applyDebugOutput(p, session, debugOutputProcess, chunk)
		})
	}
	if session.output.process == nil {
		post(plainDebugOutput(text), nil)
		return
	}
	session.output.process.deliver(text, post)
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
