package runtime

import (
	"strconv"
	"testing"
	"time"

	"alma-herdr/core"
)

func TestBusy(t *testing.T) {
	l := newLimitTest(t)
	l.write(`{"type":"user","uuid":"u0","timestamp":"2026-12-17T04:00:00Z","cwd":"/","message":{"role":"user","content":"hello"}}`)
	b := l.backend(Config{})
	check := func(want bool, when string) {
		t.Helper()
		if got := b.Busy(); got != want {
			t.Fatalf("%s: busy is %v, want %v", when, got, want)
		}
	}
	check(false, "no conversation")
	term := l.attach(b)
	check(true, "a CLI that ends with the window")
	if err := term.Close(); err != nil {
		t.Fatal(err)
	}
	check(false, "the CLI has ended")
	b.mu.Lock()
	st := b.sessions["s-1"]
	st.session.Connecting = true
	b.mu.Unlock()
	check(true, "a CLI on its way")
	b.mu.Lock()
	st.session.Connecting = false
	st.resume.Plan = &core.ScheduledResume{At: l.now().Add(time.Hour)}
	b.mu.Unlock()
	check(true, "a conversation that goes on by itself")
	b.mu.Lock()
	st.resume.Plan = nil
	b.mu.Unlock()
	check(false, "nothing left to wait for")
}

func BenchmarkBusy(b *testing.B) {
	backend := New(Config{})
	for i := range 500 {
		id := strconv.Itoa(i)
		backend.sessions[id] = &sessionState{session: core.Session{ID: id}}
	}
	b.ReportAllocs()
	for b.Loop() {
		backend.Busy()
	}
}
