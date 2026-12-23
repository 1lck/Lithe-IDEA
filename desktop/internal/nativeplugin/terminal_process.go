//go:build darwin && cgo

package nativeplugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/window"
)

const terminalProcessSupported = true

// How long the UI thread waits for the process. The usual answer takes well under a
// millisecond; past the limit the old picture stays and the new one follows.
const (
	terminalInputWait  = 20 * time.Millisecond
	terminalLayoutWait = 8 * time.Millisecond
	terminalEchoWait   = 2 * time.Millisecond // what a pump may take in the desktop's process
	terminalTextWait   = 500 * time.Millisecond
	terminalStartWait  = 2 * time.Second

	terminalEchoBytes = 16 << 10
	// Output kept to show again after a crash.
	terminalReplayBytes = 256 << 10
	terminalCrashSpan   = 30 * time.Second
	terminalMaxCrashes  = 3
	terminalMaxEvents   = 1024 // not yet accepted; the latest ones count
)

// terminalProcess is a stream terminal whose library runs in a process of its own.
// The library parses, lays out and answers there and sends finished frames, which
// this side checks and paints. The shell stays with the desktop, so it survives a
// crash of the library: a new process shows the last output again and goes on.
type terminalProcess struct {
	options   TerminalOptions
	ctx       context.Context
	allowed   TerminalFeatures
	selection []byte
	key       string
	owner     uint32

	link     *terminalLink // nil while the process is being replaced
	replaced chan terminalReplacement
	features uint64

	mounted, started, closing, closed bool

	viewport      TerminalViewport
	first, config json.RawMessage // the first one also carries the prompt's token
	size          [4]uint32
	resized       bool // the shell was told a smaller size, so that its program draws again

	frame   *terminalFrame
	version uint64
	text    window.TextState
	cells   []terminalCell
	scale   float32
	look    uint32

	buffer []byte
	unread int // sent and not yet taken by the library
	ended  bool
	input  []byte
	events []json.RawMessage
	replay []byte
	cut    bool // replay starts in the middle of the output

	crashes int
	crashed time.Time
	notice  error
	fault   error
}

type terminalReplacement struct {
	link     *terminalLink
	features uint64
	err      error
}

func openTerminalProcess(ctx context.Context, o TerminalOptions) (*terminalProcess, error) {
	allowed, selection, err := o.negotiation()
	if err != nil {
		return nil, err
	}
	link, features, err := o.startProcess(ctx, allowed, selection)
	if err != nil {
		return nil, fmt.Errorf("nativeplugin: %s: %w", o.PluginID, err)
	}
	owner := nextTerminalOwner()
	return &terminalProcess{options: o, ctx: ctx, allowed: allowed, selection: selection, key: fmt.Sprintf("terminal-process-%d", owner),
		owner: owner, link: link, features: features}, nil
}

func (p *terminalProcess) Mount() error {
	if p.closed || p.mounted {
		return errTerminalState
	}
	actual := TerminalFeatures(p.features) & p.allowed
	needs := TerminalFeatures(p.features>>32) &^ (terminalStream | terminalManaged)
	err := p.ctx.Err()
	if err == nil && (p.options.RequiredFeatures|needs)&^actual != 0 {
		err = errors.New("nativeplugin: required terminal feature unavailable at bind")
	}
	if err != nil {
		return errors.Join(err, p.Close())
	}
	p.mounted = true
	return nil
}

func (p *terminalProcess) enter() error {
	if p.closed || !p.mounted {
		return errTerminalState
	}
	return p.ctx.Err()
}

// tell passes a change on and, unless the process is slow, takes the frame that
// shows it. A frame taken outside a paint needs one.
func (p *terminalProcess) tell(limit time.Duration, operation string, kind uint32, parts ...[]byte) error {
	if p.link == nil {
		return nil // resume repeats it
	}
	version := p.version
	answer, ok := p.link.ask(limit, !p.started, kind, parts...)
	if err := p.settle(); err != nil {
		return err
	}
	if !p.started && !ok {
		return fmt.Errorf("nativeplugin: terminal %s did not finish", operation)
	}
	if ok && answer.status != 0 {
		return &TerminalCallError{Operation: operation, Status: TerminalStatus(answer.status)}
	}
	if p.version != version {
		p.options.Wake()
	}
	return nil
}

func (p *terminalProcess) changeLimit() time.Duration {
	switch {
	case !p.started:
		return terminalStartWait
	case p.viewport.Visible:
		return terminalLayoutWait
	}
	return 0
}

func (p *terminalProcess) Configure(config json.RawMessage) error {
	if err := p.enter(); err != nil {
		return err
	}
	if p.closing {
		return errTerminalState
	}
	if !terminalObject(config) {
		return errors.New("nativeplugin: invalid terminal configuration")
	}
	p.config = bytes.Clone(config)
	if p.first == nil {
		p.first = p.config
	}
	return p.tell(p.changeLimit(), "configure", procConfigure, config)
}

func (v TerminalViewport) message() []byte {
	bit := map[bool]uint32{true: 1}
	return appendFloats(appendWords(nil, v.Width, v.Height, bit[v.Visible], v.WidthPX, v.HeightPX, bit[v.Focused]), v.Scale, v.OriginX, v.OriginY)
}

func (p *terminalProcess) Viewport(v TerminalViewport) error {
	if err := p.enter(); err != nil {
		return err
	}
	if p.closing {
		return errTerminalState
	}
	if !v.valid() {
		return errTerminalViewport
	}
	if v == p.viewport {
		return nil
	}
	p.viewport = v
	p.version++
	return p.tell(p.changeLimit(), "viewport", procViewport, v.message())
}

func (p *terminalProcess) Prefill(text string) error {
	if err := p.usable(TerminalRetainedText, true); err != nil {
		return err
	}
	if len(text) > TerminalMaxTextBytes || !terminalPlainText(text) {
		return errors.New("nativeplugin: invalid terminal prefill")
	}
	if text == "" {
		return nil
	}
	return p.tell(terminalStartWait, "prefill", procPrefill, []byte(text))
}

func (p *terminalProcess) Start(plan json.RawMessage) error {
	if err := p.enter(); err != nil {
		return err
	}
	if p.started || p.closing {
		return errTerminalState
	}
	if plan != nil && !bytes.Equal(plan, []byte("{}")) {
		return errors.New("nativeplugin: stream cannot receive a launch plan")
	}
	if err := p.tell(terminalStartWait, "start", procStart, appendWords(nil, 0)); err != nil {
		return errors.Join(err, p.Close())
	}
	p.started = true
	return nil
}

// Pump passes on what the shell and the library have for each other. The events and
// the budget are for a library on the UI thread; this one keeps its own turns.
func (p *terminalProcess) Pump(events, budgetUS uint32) error {
	if err := p.enter(); err != nil {
		return err
	}
	if !p.started && !p.closing {
		return errTerminalState
	}
	if events == 0 || events&^(TerminalReadable|TerminalWritable|TerminalTick) != 0 || budgetUS == 0 {
		return errors.New("nativeplugin: unsupported terminal pump events or budget")
	}
	if err := p.settle(); err != nil {
		return err
	}
	if p.link != nil {
		sent, err := p.feed()
		if err != nil {
			return err
		}
		// The echo of a key should show in this frame. More output than that shows in
		// one of the next frames anyway.
		if sent > 0 && sent <= terminalEchoBytes && p.viewport.Visible && !p.closing {
			p.link.ask(terminalEchoWait, false, procSync)
			if err := p.settle(); err != nil {
				return err
			}
		}
	}
	notice := p.notice
	p.notice = nil
	return notice
}

func (p *terminalProcess) feed() (int, error) {
	sent := 0
	if p.buffer == nil {
		p.buffer = make([]byte, 32<<10)
	}
	for !p.ended && p.unread < procReadWindow {
		buffer := p.buffer[:min(len(p.buffer), procReadWindow-p.unread)]
		n, status := p.options.Stream.Read(buffer)
		if n < 0 || n > len(buffer) || n != 0 && status != TerminalOK {
			return sent, &TerminalCallError{Operation: "read", Status: TerminalFailed}
		}
		if n == 0 {
			if status == TerminalEOF {
				p.ended = true
				p.link.send(procOutputEnd, 0)
			}
			break
		}
		p.link.send(procOutput, 0, buffer[:n])
		p.keep(buffer[:n])
		p.unread += n
		sent += n
	}
	p.link.wantRoom(p.unread >= procReadWindow)
	return sent, nil
}

func (p *terminalProcess) keep(output []byte) {
	if len(p.replay)+len(output) > 2*terminalReplayBytes {
		n := copy(p.replay, p.replay[len(p.replay)-terminalReplayBytes:])
		p.replay, p.cut = p.replay[:n], true
	}
	p.replay = append(p.replay, output...)
}

// settle takes everything the process sent since the last time.
func (p *terminalProcess) settle() error {
	if p.fault != nil {
		return p.fault
	}
	if p.replaced != nil {
		select {
		case r := <-p.replaced:
			p.replaced = nil
			if r.err != nil {
				p.fault = r.err
				return r.err
			}
			p.resume(r)
		default:
		}
	}
	l := p.link
	if l == nil {
		return nil
	}
	box := l.collect()
	if box.failed != nil {
		p.fault = box.failed
		return p.fault
	}
	if box.taken > 0 {
		full := p.unread >= procReadWindow
		p.unread = max(0, p.unread-box.taken)
		if full {
			p.options.Wake() // this may not be a pump
		}
	}
	p.input = append(p.input, box.input...)
	p.passInput()
	p.passEvents(box.events)
	if box.size != nil {
		p.size = *box.size
	}
	p.cells = append(p.cells, box.cells...)
	if box.frame != nil {
		p.frame = box.frame
		p.version++
		l.send(procShown, 0)
	}
	if box.size != nil || p.resized && box.frame != nil {
		p.resized = false
		p.options.Stream.Resize(p.size[0], p.size[1], p.size[2], p.size[3])
	}
	select {
	case <-l.dead:
		return p.lost(l.err)
	default:
		return nil
	}
}

func (p *terminalProcess) passInput() {
	passed := 0
	for len(p.input) > 0 && !p.closing {
		n, status := p.options.Stream.Write(p.input)
		if status != TerminalOK || n <= 0 || n > len(p.input) {
			if status == TerminalLater {
				break // the shell says when it has room, which is a pump
			}
			n = len(p.input)
		}
		passed += n
		p.input = p.input[n:]
	}
	if len(p.input) == 0 {
		p.input = nil
	}
	if passed > 0 {
		p.link.send(procPassedOn, 0, appendWords(nil, uint32(passed)))
	}
}

func (p *terminalProcess) passEvents(arrived []json.RawMessage) {
	p.events = append(p.events, arrived...)
	p.events = p.events[max(0, len(p.events)-terminalMaxEvents):]
	for len(p.events) > 0 {
		if p.options.Emit(p.events[0]) == TerminalLater {
			p.options.Wake() // the desktop takes events after it pumped
			return
		}
		p.events = p.events[1:]
	}
	p.events = nil
}

// lost replaces a process that ended. The picture stays until the new one has its
// first frame. A library that keeps crashing on the same output gets one start
// without it, and then the terminal ends as it does for any other failure.
func (p *terminalProcess) lost(err error) error {
	p.link.close()
	p.link = nil
	if p.closing || !p.started {
		p.fault = err
		return err
	}
	if now := time.Now(); now.Sub(p.crashed) > terminalCrashSpan {
		p.crashes, p.crashed = 0, now
	}
	if p.crashes++; p.crashes >= terminalMaxCrashes {
		p.fault = fmt.Errorf("nativeplugin: %s keeps ending: %w", p.options.PluginID, err)
		return p.fault
	}
	if p.crashes > 1 {
		p.replay, p.cut = nil, false
	}
	p.notice = &TerminalRestartedError{err}
	p.input = nil
	p.unread = 0
	p.text = window.TextState{}
	replaced := make(chan terminalReplacement, 1)
	p.replaced = replaced
	options, ctx, allowed, selection := p.options, p.ctx, p.allowed, p.selection
	go func() {
		link, features, err := options.startProcess(ctx, allowed, selection)
		replaced <- terminalReplacement{link, features, err}
		options.Wake()
	}()
	options.Wake() // for the notice
	return nil
}

// resume brings a new process to where the last one was, without waiting for it.
func (p *terminalProcess) resume(r terminalReplacement) {
	p.link, p.features = r.link, r.features
	if p.first != nil {
		p.link.ask(0, false, procConfigure, p.first)
		p.link.ask(0, false, procConfigure, p.config)
	}
	p.cells = nil
	p.scale = 0
	p.link.send(procLook, 0, appendWords(nil, p.look))
	p.link.ask(0, false, procViewport, p.viewport.message())
	replay := p.replay
	if len(replay) > terminalReplayBytes {
		replay, p.cut = replay[len(replay)-terminalReplayBytes:], true
	}
	if p.cut { // perhaps inside a character or an escape sequence
		if at := bytes.IndexByte(replay, '\n'); at >= 0 {
			replay = replay[at+1:]
		}
	}
	p.link.ask(0, false, procStart, appendWords(nil, uint32(len(replay))))
	p.link.send(procOutput, 0, replay)
	p.unread = len(replay)
	if p.ended {
		p.link.send(procOutputEnd, 0)
	}
	// Whatever scrolled out of the replay is lost, but a full-screen program draws
	// itself again when its size changes. The library's own size follows at once.
	if p.size[1] > 1 {
		p.resized = true
		p.options.Stream.Resize(p.size[0], p.size[1]-1, p.size[2], p.size[3])
	}
}

func (p *terminalProcess) View() error {
	if err := p.enter(); err != nil {
		return err
	}
	if p.closing {
		return errTerminalState
	}
	if !p.viewport.Visible {
		return nil
	}
	if err := p.settle(); err != nil {
		return err
	}
	if p.link != nil && p.measure() {
		// The first frame waits for these numbers, so show it in this paint.
		p.link.ask(terminalInputWait, false, procSync)
		if err := p.settle(); err != nil {
			return err
		}
	}
	if p.frame == nil {
		return nil
	}
	ui.Key(p.key)
	ui.MemoOn(p.version, p.declare).Grow(1)
	return nil
}

// measure answers what only the desktop knows: the size of a cell in a font at this
// display's scale, and how the page wants to be painted.
func (p *terminalProcess) measure() bool {
	canvas := ui.Canvas()
	var look uint32
	if canvas.ReduceMotion() {
		look |= 1
	}
	if ground := ui.PageTheme().Background; 0.2126*ground.Red+0.7152*ground.Green+0.0722*ground.Blue < 0.5 {
		look |= 4
	}
	if look != p.look {
		p.look = look
		p.link.send(procLook, 0, appendWords(nil, look))
	}
	if len(p.cells) > 8 {
		p.cells = p.cells[len(p.cells)-8:]
	}
	sent := false
	for i := range p.cells {
		cell := &p.cells[i]
		if cell.height != 0 && p.scale == p.viewport.Scale {
			continue
		}
		cell.width, cell.height = canvas.MonoCellSize(cell.size, gfx.MonoFace(cell.face))
		p.link.send(procCell, 0, appendFloats(appendWords(nil, cell.face), cell.size, cell.width, cell.height))
		sent = true
	}
	p.scale = p.viewport.Scale
	return sent
}

func (p *terminalProcess) declare() {
	frame, owner := p.frame, p.owner
	ui.Key("control")
	ui.Control(frame.label, &ui.Handlers{Role: frame.role, Cursor: frame.cursor, Key: p.keyEvent, Pointer: p.pointerEvent,
		Scroll: p.scrollEvent, Text: p.textInput}).
		Width(float32(p.viewport.Width)).Height(float32(p.viewport.Height)).Clip().
		Draw(func(dc *ui.DrawContext) { frame.draw(owner, dc) })
}

// Input is asked for an answer, because the page has to know whether the terminal
// took a key. Without an answer in time it counts as taken.
func (p *terminalProcess) event(kind uint32, parts ...[]byte) gfx.EventResult {
	if p.link == nil || p.closing || p.closed || p.ctx.Err() != nil {
		return gfx.EventResult{}
	}
	version := p.version
	answer, ok := p.link.ask(terminalInputWait, false, kind, parts...)
	if p.settle() != nil {
		p.options.Wake() // the next pump reports it
	}
	return gfx.EventResult{Handled: !ok || answer.status != 0, Repaint: p.version != version}
}

func (p *terminalProcess) keyEvent(e gfx.KeyEvent) gfx.EventResult {
	return p.event(procKey, appendWords(nil, uint32(e.Key), uint32(e.Modifiers), wireBits(e.Repeat, e.Release, e.AltGr),
		uint32(len(e.Text)), uint32(len(e.Typed))), []byte(e.Text), []byte(e.Typed))
}

func (p *terminalProcess) pointerEvent(e gfx.PointerEvent) gfx.EventResult {
	return p.event(procPointer, appendFloats(appendWords(nil, uint32(e.Kind), uint32(e.Button), uint32(e.Modifiers), wireBits(e.Captured, e.OnSurface),
		uint32(e.ClickCount), uint32(e.PointerID), uint32(e.Device)), e.X, e.Y, e.ScreenX, e.ScreenY, e.Viewport.Width, e.Viewport.Height))
}

func (p *terminalProcess) scrollEvent(e gfx.ScrollEvent) gfx.EventResult {
	return p.event(procScroll, appendFloats(appendWords(nil, uint32(e.Phase), uint32(e.Modifiers), wireBits(e.Precise)),
		e.X, e.Y, e.DeltaX, e.DeltaY, e.Pages, e.Viewport.Width, e.Viewport.Height))
}

func wireBits(flags ...bool) uint32 {
	var bits uint32
	for i, on := range flags {
		if on {
			bits |= 1 << i
		}
	}
	return bits
}

func (p *terminalProcess) textInput(window.TextInputContext) *window.TextInput {
	flags := p.frame.textFlags
	return &window.TextInput{State: p.text, AltSendsEscape: flags&1 != 0, KeyReleases: flags&2 != 0, DisableIME: flags&4 != 0,
		NavigationKeys: flags&8 != 0, HideNativeOverlays: flags&16 != 0, OnEvent: p.textEvent}
}

// The numbers of window's text events and commands are those of the ABI.
func (p *terminalProcess) textEvent(e window.TextEvent) (window.TextState, error) {
	if p.link == nil || p.closing || p.closed || p.ctx.Err() != nil {
		return p.text, nil
	}
	index := func(n int) uint32 { return uint32(max(0, n)) }
	head := appendWords(nil, uint32(e.Kind), uint32(e.Command), wireBits(e.HasReplacement, e.Rectangular),
		index(e.Selection.Start), index(e.Selection.End), index(e.MarkedSelection.Start), index(e.MarkedSelection.End),
		index(e.Replacement.Start), index(e.Replacement.End))
	answer, ok := p.link.ask(terminalInputWait, false, procText, head, []byte(e.Text))
	if ok {
		m := wireReader{data: answer.body}
		flags := m.u32()
		next := window.TextState{Selection: window.TextRange{Start: int(m.u32()), End: int(m.u32())}, Composing: flags&1 != 0,
			TentativeComposition: flags&2 != 0, SelectionReversed: flags&4 != 0, Redraw: flags&8 != 0}
		if composition := (window.TextRange{Start: int(m.u32()), End: int(m.u32())}); next.Composing {
			next.Composition = composition
		}
		next.Value = string(m.rest())
		if !m.bad {
			p.text = next
		}
	}
	version := p.version
	if p.settle() != nil || p.version != version {
		p.options.Wake()
	}
	return p.text, nil
}

func (p *terminalProcess) Caret() (gfx.Rect, error) {
	if err := p.enter(); err != nil {
		return gfx.Rect{}, err
	}
	if p.closing {
		return gfx.Rect{}, errTerminalState
	}
	if p.frame == nil {
		return gfx.Rect{}, &TerminalCallError{Operation: "caret", Status: TerminalLater}
	}
	return p.frame.caret, terminalResult("caret", p.frame.caretStatus)
}

func (p *terminalProcess) Features() TerminalFeatures {
	if p.enter() != nil {
		return 0
	}
	features := TerminalFeatures(p.features) & p.allowed
	if p.closing {
		if !p.started {
			return 0
		}
		return features & TerminalRetainedText
	}
	return features
}

func (p *terminalProcess) usable(feature TerminalFeatures, prefill bool) error {
	if err := p.enter(); err != nil {
		return err
	}
	if p.started == prefill || p.closing && (prefill || feature != TerminalRetainedText) {
		return errTerminalState
	}
	if p.Features()&feature == 0 {
		return ErrTerminalFeature
	}
	return nil
}

func (p *terminalProcess) Find() error {
	if err := p.usable(TerminalFind, false); err != nil {
		return err
	}
	return p.tell(terminalTextWait, "find", procFind)
}

func (p *terminalProcess) Clear() error {
	if err := p.usable(TerminalClear, false); err != nil {
		return err
	}
	p.replay, p.cut = nil, false // cleared output must not come back
	return p.tell(terminalTextWait, "clear", procClear)
}

func (p *terminalProcess) Copy(limit int) (string, error) {
	if err := p.usable(TerminalCopy, false); err != nil {
		return "", err
	}
	return p.fetch("copy", procCopy, limit)
}

func (p *terminalProcess) Snapshot(limit int) (string, error) {
	if err := p.usable(TerminalRetainedText, false); err != nil || limit == 0 {
		return "", err
	}
	return p.fetch("snapshot", procSnapshot, limit)
}

func (p *terminalProcess) fetch(operation string, kind uint32, limit int) (string, error) {
	if limit <= 0 || limit > TerminalMaxTextBytes {
		return "", errors.New("nativeplugin: invalid terminal text budget")
	}
	if p.link == nil {
		return "", &TerminalCallError{Operation: operation, Status: TerminalLater}
	}
	answer, ok := p.link.ask(terminalTextWait, true, kind, appendWords(nil, uint32(limit)))
	if !ok {
		return "", &TerminalCallError{Operation: operation, Status: TerminalLater}
	}
	if err := terminalResult(operation, TerminalStatus(answer.status)); err != nil {
		return "", err
	}
	text := string(answer.body)
	if len(text) > limit || !terminalPlainText(text) {
		return "", errors.New("nativeplugin: invalid terminal text")
	}
	return text, nil
}

func (p *terminalProcess) BeginClose(reason uint32) error {
	if p.closed || !p.mounted {
		return errTerminalState
	}
	if !p.closing && p.link != nil {
		p.link.ask(0, false, procBeginClose, appendWords(nil, reason))
	}
	p.closing = true
	return nil
}

// Close never waits: a process that does not stop by itself is ended.
func (p *terminalProcess) Close() error {
	p.closed = true
	if p.link != nil {
		p.link.close()
		p.link = nil
	}
	if replaced := p.replaced; replaced != nil {
		p.replaced = nil
		go func() {
			if r := <-replaced; r.link != nil {
				r.link.close()
			}
		}()
	}
	p.frame, p.replay, p.input, p.buffer = nil, nil, nil, nil
	return nil
}
