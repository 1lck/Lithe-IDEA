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

	terminalEchoBytes  = 16 << 10
	terminalCrashSpan  = 30 * time.Second
	terminalMaxCrashes = 3
	terminalMaxEvents  = 1024 // not yet accepted; the latest ones count
	terminalMaxTyped   = 1024 // keys and texts that wait for a process
)

// terminalProcess is a stream terminal whose library runs in a process of its own.
// The library parses, lays out and answers there and sends finished frames, which
// this side checks and paints. The shell stays with the desktop, so it survives a
// crash of the library: a new process gets the log of the old one and goes on.
type terminalProcess struct {
	options   TerminalOptions
	ctx       context.Context
	allowed   TerminalFeatures
	selection []byte
	key       string
	owner     uint32

	link     *terminalLink // nil while the terminal sleeps or its process is being replaced
	replaced chan terminalReplacement
	features uint64
	log      terminalLog
	pending  []terminalMessage // for the next process
	sleep    terminalSleep

	mounted, started, closing, closed bool

	viewport TerminalViewport
	size     [4]uint32
	resized  bool // the shell was told a smaller size, so that its program draws again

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
	typed  int // all input so far
	events []json.RawMessage

	crashes terminalCrashes
	notice  error
	fault   error
}

type terminalReplacement struct {
	link     *terminalLink
	features uint64
	err      error
}

// dropReplacement ends a process that nobody waits for any more.
func dropReplacement(replaced chan terminalReplacement) {
	if replaced == nil {
		return
	}
	go func() {
		if r := <-replaced; r.link != nil {
			r.link.close()
		}
	}()
}

type terminalCrashes struct {
	count int
	since time.Time
}

// another counts a crash and reports false once there were too many in a short time.
func (c *terminalCrashes) another() bool {
	if now := time.Now(); now.Sub(c.since) > terminalCrashSpan {
		c.count, c.since = 0, now
	}
	c.count++
	return c.count < terminalMaxCrashes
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

// postpone keeps a message for the next process if there is none now. Someone may lean
// on a key until then. The rest is little: feed holds back the shell.
func (p *terminalProcess) postpone(kind uint32, body []byte) bool {
	if p.link != nil {
		return false
	}
	last := len(p.pending) - 1
	switch {
	case kind == procOutput && last >= 0 && p.pending[last].kind == procOutput:
		p.pending[last].body = append(p.pending[last].body, body...)
	case kind != procKey && kind != procText || last < terminalMaxTyped:
		p.pending = append(p.pending, terminalMessage{kind, bytes.Clone(body)})
	}
	return true
}

// tell passes a change on and, unless the process is slow, takes the frame that
// shows it. A frame taken outside a paint needs one.
func (p *terminalProcess) tell(limit time.Duration, operation string, kind uint32, body []byte) error {
	p.stir()
	if p.postpone(kind, body) {
		return nil
	}
	p.log.add(kind, body)
	version := p.version
	answer, ok := p.link.ask(limit, !p.started, kind, body)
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
	if v.Visible {
		p.rouse()
	}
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
	if err := p.tell(terminalStartWait, "start", procStart, nil); err != nil {
		return errors.Join(err, p.Close())
	}
	p.started = true
	p.stir()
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
	if p.link != nil || p.sleep.asleep {
		sent, err := p.feed()
		if err != nil {
			return err
		}
		if sent > 0 {
			p.stir()
			p.rouse()
		}
		// The echo of a key should show in this frame. More output than that shows in
		// one of the next frames anyway.
		if sent > 0 && sent <= terminalEchoBytes && p.link != nil && p.viewport.Visible && !p.closing {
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
				p.pass(procOutputEnd, nil)
			}
			break
		}
		p.pass(procOutput, buffer[:n])
		p.unread += n
		sent += n
	}
	if p.link != nil {
		p.link.wantRoom(p.unread >= procReadWindow)
	}
	return sent, nil
}

func (p *terminalProcess) pass(kind uint32, body []byte) {
	if !p.postpone(kind, body) {
		p.log.add(kind, body)
		p.link.send(kind, 0, body)
	}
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
	p.typed += len(box.input)
	p.passInput()
	p.passEvents(box.events)
	resize := box.size != nil && *box.size != p.size || p.resized && (box.size != nil || box.frame != nil)
	if box.size != nil {
		p.size = *box.size
	}
	p.cells = append(p.cells, box.cells...)
	if box.frame != nil {
		p.frame = box.frame
		p.version++
		l.send(procShown, 0)
	}
	if resize {
		p.resized = false
		p.options.Stream.Resize(p.size[0], p.size[1], p.size[2], p.size[3])
	}
	select {
	case <-l.dead:
		return p.lost(l.err)
	default:
	}
	p.doze(box.parted)
	return nil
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
	if !p.crashes.another() {
		p.fault = fmt.Errorf("nativeplugin: %s keeps ending: %w", p.options.PluginID, err)
		return p.fault
	}
	if p.crashes.count > 1 {
		p.log.forget()
	}
	p.notice = &TerminalRestartedError{err}
	p.replace()
	p.options.Wake() // for the notice
	return nil
}

// replace starts a new process on a worker. The next pump after that resumes.
func (p *terminalProcess) replace() {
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
}

// resume brings a new process to where the last one was, without waiting for it.
func (p *terminalProcess) resume(r terminalReplacement) {
	p.link, p.features = r.link, r.features
	p.sleep.text = nil
	p.cells, p.scale = nil, 0
	p.link.play(p.log.play())
	p.link.send(procLook, 0, appendWords(nil, p.look))
	if p.log.cut && p.size[1] > 1 {
		// Whatever is not in the log is lost, but a full-screen program draws itself
		// again when its size changes. The library's own size follows at once.
		p.resized = true
		p.options.Stream.Resize(p.size[0], p.size[1]-1, p.size[2], p.size[3])
	}
	pending := p.pending
	p.pending = nil
	for _, m := range pending {
		p.pass(m.kind, m.body)
		if m.kind == procOutput {
			p.unread += len(m.body)
		}
	}
	p.link.ask(0, false, procSync) // it has to answer to count as alive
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
// took a key. Without an answer in time it counts as taken. moves says that the
// input can scroll or select.
func (p *terminalProcess) event(moves bool, kind uint32, parts ...[]byte) gfx.EventResult {
	if p.link == nil || p.closing || p.closed || p.ctx.Err() != nil {
		return gfx.EventResult{}
	}
	version, typed := p.version, p.typed
	answer, ok := p.link.ask(terminalInputWait, false, kind, parts...)
	if p.settle() != nil {
		p.options.Wake() // the next pump reports it
	}
	handled := !ok || answer.status != 0
	p.touched(moves && handled, p.typed != typed)
	return gfx.EventResult{Handled: handled, Repaint: p.version != version}
}

func (p *terminalProcess) keyEvent(e gfx.KeyEvent) gfx.EventResult {
	key := appendWords(nil, uint32(e.Key), uint32(e.Modifiers), wireBits(e.Repeat, e.Release, e.AltGr), uint32(len(e.Text)), uint32(len(e.Typed)))
	key = append(append(key, e.Text...), e.Typed...)
	if !p.closing && !p.closed && p.postpone(procKey, key) {
		return gfx.EventResult{Handled: true}
	}
	return p.event(false, procKey, key)
}

func (p *terminalProcess) pointerEvent(e gfx.PointerEvent) gfx.EventResult {
	selects := e.Kind == gfx.PointerMove && e.Captured || e.ClickCount > 1
	return p.event(selects, procPointer, appendFloats(appendWords(nil, uint32(e.Kind), uint32(e.Button), uint32(e.Modifiers), wireBits(e.Captured, e.OnSurface),
		uint32(e.ClickCount), uint32(e.PointerID), uint32(e.Device)), e.X, e.Y, e.ScreenX, e.ScreenY, e.Viewport.Width, e.Viewport.Height))
}

func (p *terminalProcess) scrollEvent(e gfx.ScrollEvent) gfx.EventResult {
	return p.event(true, procScroll, appendFloats(appendWords(nil, uint32(e.Phase), uint32(e.Modifiers), wireBits(e.Precise)),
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
	if p.closing || p.closed || p.ctx.Err() != nil {
		return p.text, nil
	}
	index := func(n int) uint32 { return uint32(max(0, n)) }
	head := appendWords(nil, uint32(e.Kind), uint32(e.Command), wireBits(e.HasReplacement, e.Rectangular),
		index(e.Selection.Start), index(e.Selection.End), index(e.MarkedSelection.Start), index(e.MarkedSelection.End),
		index(e.Replacement.Start), index(e.Replacement.End))
	body := append(head, e.Text...)
	if p.postpone(procText, body) {
		return p.text, nil
	}
	answer, ok := p.link.ask(terminalInputWait, false, procText, body)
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
	version, typed := p.version, p.typed
	if p.settle() != nil || p.version != version {
		p.options.Wake()
	}
	p.touched(false, p.typed != typed)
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
	p.sleep.held = true
	return p.tell(terminalTextWait, "find", procFind, nil)
}

func (p *terminalProcess) Clear() error {
	if err := p.usable(TerminalClear, false); err != nil {
		return err
	}
	return p.tell(terminalTextWait, "clear", procClear, nil)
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
	if text := p.sleep.text; text != nil && kind == procSnapshot {
		return unpackTerminalText(text, limit)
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
	p.stir()
	return nil
}

// Close never waits: a process that does not stop by itself is ended.
func (p *terminalProcess) Close() error {
	p.closed = true
	p.stir()
	if p.link != nil {
		p.link.close()
		p.link = nil
	}
	dropReplacement(p.replaced)
	p.replaced = nil
	p.frame, p.input, p.buffer, p.pending, p.log, p.sleep.text = nil, nil, nil, nil, terminalLog{}, nil
	return nil
}
