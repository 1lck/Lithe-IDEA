package pacing

import (
	"testing"
	"time"
)

func TestPaceFollowsTheWork(t *testing.T) {
	const limit = 180 * time.Millisecond
	var p Pace
	expect := func(when string, want time.Duration) {
		t.Helper()
		if got := p.Wait(limit); got != want {
			t.Fatalf("%s: waits %v, want %v", when, got, want)
		}
	}
	expect("nothing measured", limit)
	p.Took(5*time.Millisecond, false)
	expect("only a cancelled run", limit)
	p.Took(40*time.Millisecond, true)
	expect("first run", 40*time.Millisecond)
	p.Took(6*time.Millisecond, true)
	expect("a faster run counts gradually", 20*time.Millisecond)
	p.Took(time.Millisecond, false)
	expect("a run cancelled early says nothing", 20*time.Millisecond)
	p.Took(90*time.Millisecond, false)
	expect("a run cancelled late raises the wait", 90*time.Millisecond)
	p.Took(3*time.Second, true)
	expect("slow work waits the limit", limit)
	for range 12 {
		p.Took(6*time.Millisecond, true)
	}
	expect("fast work settles", 6*time.Millisecond)
	p.Took(0, true)
	p.Took(0, true)
	if got := p.Wait(limit); got > 3*time.Millisecond {
		t.Fatalf("instant work waits %v", got)
	}
}
