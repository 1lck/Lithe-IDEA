//go:build cgo

package nativeplugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"
)

// terminalSettingsProcess is a terminal's settings page whose library runs in a process
// of its own.
type terminalSettingsProcess struct {
	processPage

	mu      sync.Mutex
	options TerminalSettingsOptions
	ctx     context.Context
	closed  bool
	config  []byte

	// An accepted change of the settings comes back as a configuration, and only the page
	// after that has it.
	returning bool
}

// terminalSettingsReturn is the number of a held widget that waits for a configuration.
const terminalSettingsReturn = math.MaxUint32

var terminalSettingsSurface = processSurface[pageInbox]{
	descriptor: terminalVivaSymbol,
	entry:      "lithe_native_terminal_settings_bind_v1",
	refused:    terminalRefused(ErrTerminalSettingsEntry),
	receiver: func() func(*processLink[pageInbox], uint32, []byte) error {
		page := pageReceiver()
		return func(l *processLink[pageInbox], kind uint32, body []byte) error {
			if kind != procEvent {
				return page(l, kind, body)
			}
			if terminalObject(body) {
				patch := bytes.Clone(body)
				l.arrive(func(box *pageInbox) bool { box.patches = append(box.patches, patch); return true })
			}
			return nil
		}
	},
}

func openTerminalSettingsProcess(ctx context.Context, o TerminalSettingsOptions) (OpenedTerminalSettings, error) {
	if o.Wake == nil {
		o.Wake = func() {}
	}
	start := func() (*processLink[pageInbox], error) {
		return startProcess(ctx, Options{Package: o.Package, Library: o.Library, SHA256: o.SHA256}, o.Execution.Executable, o.Wake, &terminalSettingsSurface, nil)
	}
	link, err := start()
	if err != nil {
		return nil, fmt.Errorf("nativeplugin: %s: %w", o.PluginID, err)
	}
	return &terminalSettingsProcess{processPage: processPage{processInstance: processInstance[pageInbox]{plugin: o.PluginID, start: start, wake: o.Wake, link: link}},
		options: o, ctx: ctx}, nil
}

func (p *terminalSettingsProcess) Check() error {
	if p.options.Check != nil {
		return p.options.Check()
	}
	return nil
}

func (p *terminalSettingsProcess) Mount() error {
	if !p.mu.TryLock() {
		return ErrTerminalBusy
	}
	defer p.mu.Unlock()
	if p.closed || p.slot != nil {
		return errTerminalState
	}
	err := errors.Join(p.ctx.Err(), p.Check())
	if err == nil {
		err = p.mount()
	}
	if err != nil {
		return errors.Join(err, p.closeLocked())
	}
	return nil
}

func (p *terminalSettingsProcess) enter() error {
	if !p.mu.TryLock() {
		return ErrTerminalBusy
	}
	if p.closed || p.slot == nil || !p.slot.Active() {
		p.mu.Unlock()
		return errTerminalState
	}
	if err := errors.Join(p.ctx.Err(), p.Check()); err != nil {
		p.mu.Unlock()
		return err
	}
	return nil
}

func (p *terminalSettingsProcess) Configure(config json.RawMessage) error {
	if err := p.enter(); err != nil {
		return err
	}
	defer p.mu.Unlock()
	if !terminalObject(config) {
		return errors.New("nativeplugin: invalid terminal settings configuration")
	}
	p.config = bytes.Clone(config)
	if err := p.settle(); err != nil {
		return errors.Join(err, p.closeLocked())
	}
	if p.link == nil {
		return nil
	}
	limit := terminalInputWait
	if !p.shown {
		limit = terminalTextWait // rather than an empty page
	}
	answer, ok := p.configure(limit)
	if err := p.settle(); err != nil {
		return errors.Join(err, p.closeLocked())
	}
	if ok && answer.status != 0 {
		return &TerminalCallError{Operation: "configure", Status: TerminalStatus(answer.status)}
	}
	return nil
}

func (p *terminalSettingsProcess) configure(limit time.Duration) (processAnswer, bool) {
	p.number++
	p.release(p.number)
	return p.link.ask(limit, !p.shown, procConfigure, appendWords(nil, p.number), p.config)
}

// release lets the widgets that waited for a configuration wait for its page.
func (p *terminalSettingsProcess) release(number uint32) {
	p.returning = false
	for id, waits := range p.held {
		if waits == terminalSettingsReturn {
			p.held[id] = number
		}
	}
}

func (p *terminalSettingsProcess) View() error {
	if err := p.enter(); err != nil {
		return err
	}
	defer p.mu.Unlock()
	if p.returning {
		// The change made no difference to the settings, so there is nothing to wait for.
		p.release(0)
		p.show(pageInbox{})
	}
	if err := p.draw(p.settle); err != nil {
		return errors.Join(err, p.closeLocked())
	}
	return p.told()
}

// settle takes everything the process sent since the last time.
func (p *terminalSettingsProcess) settle() error {
	if resumed, err := p.resumed(); err != nil {
		return err
	} else if resumed {
		p.resume()
	}
	if p.link == nil {
		return nil
	}
	box, err := p.arrived()
	if err != nil {
		return err
	}
	for _, patch := range box.patches {
		if p.options.Update(patch) == TerminalOK {
			p.returning = true
			for id := range p.held {
				p.held[id] = terminalSettingsReturn
			}
		}
	}
	p.show(box)
	if p.gone() {
		// The page stays and can be used meanwhile, but what the user does until the
		// next process is there has no effect.
		p.page = 0
		return p.restart(p.shown)
	}
	return nil
}

// resume gives a new process the settings and what the controls show.
func (p *terminalSettingsProcess) resume() {
	for id := range p.held {
		p.held[id] = terminalSettingsReturn
	}
	p.renew()
	p.configure(0)
	p.recall()
}

func (p *terminalSettingsProcess) Close() error {
	if !p.mu.TryLock() {
		return ErrTerminalBusy
	}
	defer p.mu.Unlock()
	return p.closeLocked()
}

func (p *terminalSettingsProcess) closeLocked() error {
	p.closed = true
	p.end()
	return p.unmount()
}
