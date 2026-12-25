//go:build cgo

package nativeplugin

import (
	"fmt"
	"time"
)

const (
	processCrashSpan  = 30 * time.Second
	processMaxCrashes = 3
)

// processInstance is one open surface whose library runs in a process of its own. It has
// one process at a time, or none while the next one starts or the surface needs none,
// and gives up once they keep ending. Only the UI thread uses it.
type processInstance[S any] struct {
	plugin   string                          // its ID
	start    func() (*processLink[S], error) // a worker calls it
	wake     func()
	link     *processLink[S]
	replaced chan processReplacement[S]
	crashes  processCrashes
	notice   error // for the user, once: another process took over
	fault    error // why the surface is over
}

type processReplacement[S any] struct {
	link *processLink[S]
	err  error
}

type processCrashes struct {
	count int
	since time.Time
}

// another counts a crash and reports false once there were too many in a short time.
func (c *processCrashes) another() bool {
	if now := time.Now(); now.Sub(c.since) > processCrashSpan {
		c.count, c.since = 0, now
	}
	c.count++
	return c.count < processMaxCrashes
}

// replace starts a process on a worker. resumed reports it once it is there.
func (p *processInstance[S]) replace() {
	replaced, start, wake := make(chan processReplacement[S], 1), p.start, p.wake
	p.replaced = replaced
	go func() {
		link, err := start()
		replaced <- processReplacement[S]{link, err}
		wake()
	}()
}

// resumed reports true for a new process, which the surface has to bring to where the
// last one was.
func (p *processInstance[S]) resumed() (bool, error) {
	if p.fault != nil || p.replaced == nil {
		return false, p.fault
	}
	select {
	case r := <-p.replaced:
		p.link, p.fault, p.replaced = r.link, r.err, nil
		return r.err == nil, r.err
	default:
		return false, nil
	}
}

// gone reports whether the process ended, crashed or not.
func (p *processInstance[S]) gone() bool {
	select {
	case <-p.link.dead:
		return true
	default:
		return false
	}
}

// restart replaces a process that ended, unless the surface was not usable yet or its
// library keeps crashing. Then the surface is over, for the reason it returns.
func (p *processInstance[S]) restart(usable bool) error {
	err := p.link.err
	p.drop()
	switch {
	case !usable:
		p.fault = err
	case !p.crashes.another():
		p.fault = fmt.Errorf("nativeplugin: %s: %w: %w", p.plugin, ErrCrashing, err)
	default:
		p.notice = &RestartedError{err}
		p.replace()
		p.wake() // for the notice
	}
	return p.fault
}

func (p *processInstance[S]) told() error {
	notice := p.notice
	p.notice = nil
	return notice
}

// drop lets the process go. It never waits: one that does not stop by itself is ended.
func (p *processInstance[S]) drop() {
	if p.link != nil {
		p.link.close()
		p.link = nil
	}
}

// end also lets go of a process that is still starting.
func (p *processInstance[S]) end() {
	p.drop()
	if replaced := p.replaced; replaced != nil {
		p.replaced = nil
		go func() {
			if r := <-replaced; r.link != nil {
				r.link.close()
			}
		}()
	}
}
