package ui

import (
	"context"
	"time"
)

// later runs fn on the thread that paints, before its next paint. Any goroutine
// may call it.
func (a *App) later(fn func()) {
	a.mu.Lock()
	a.queue = append(a.queue, fn)
	a.mu.Unlock()
	a.wake()
}

// settle runs what later was given. Every view calls it first.
func (a *App) settle() {
	a.mu.Lock()
	queue := a.queue
	a.queue = nil
	a.mu.Unlock()
	for _, fn := range queue {
		fn()
	}
}

// background does work off the painting thread, which can take as long as a CLI
// needs, and gives done its result on that thread.
func (a *App) background(work func(ctx context.Context) error, done func(error)) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		err := work(ctx)
		a.later(func() { done(err) })
	}()
}
