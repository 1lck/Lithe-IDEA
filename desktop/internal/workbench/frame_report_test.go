package workbench

import (
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// TestFrameReportSumsUpHoldUps checks that hold-ups within a second make one record that names
// the longest one and its action, and that the next record waits for ten seconds.
func TestFrameReportSumsUpHoldUps(t *testing.T) {
	w := newMeterWindow()
	w.redraw(time.Millisecond)
	w.wait(100 * time.Millisecond)
	w.event(50 * time.Millisecond) // Drops 2 frames at 60 Hz.
	w.wait(10 * time.Millisecond)
	w.meter.begin(true)
	w.meter.under("op-open")
	w.wait(500 * time.Millisecond) // Drops 29.
	w.meter.end()
	w.wait(10 * time.Millisecond)
	w.redraw(time.Millisecond)
	if r, ok := w.meter.takeReport(w.now, false); ok {
		t.Fatalf("a record %+v was made before a second passed", r)
	}
	w.wait(time.Second)
	r, ok := w.meter.takeReport(w.now, false)
	if !ok || r.dropped != 31 || r.stalls != 2 || r.longest != 500*time.Millisecond ||
		r.phase != frameEvent || r.op != "op-open" || r.last.Sub(r.first) != 510*time.Millisecond {
		t.Fatalf("the record is %+v (%v)", r, ok)
	}
	if r, ok := w.meter.takeReport(w.now, true); ok {
		t.Fatalf("the hold-ups were recorded twice: %+v", r)
	}
	// A window that keeps stuttering is recorded every ten seconds.
	records, dropped, reported := 0, 0, w.now
	for w.now.Sub(reported) < 25*time.Second {
		w.event(50 * time.Millisecond)
		w.wait(50 * time.Millisecond)
		if r, ok := w.meter.takeReport(w.now, false); ok {
			records++
			dropped += r.dropped
		}
	}
	if last, ok := w.meter.takeReport(w.now, true); !ok || records != 2 || dropped+last.dropped != 500 {
		t.Fatalf("25 seconds of stutter made %d records of %d frames and %+v at the end", records, dropped, last)
	}
}

// TestFrameReportIsDueWhenTheWindowRests checks that a stall nothing follows is recorded by the
// wake a second later, though that stretch of work was still the last one.
func TestFrameReportIsDueWhenTheWindowRests(t *testing.T) {
	w := newMeterWindow()
	w.event(400 * time.Millisecond)
	w.wait(500 * time.Millisecond)
	if r, ok := w.meter.takeReport(w.now, false); ok {
		t.Fatalf("a record %+v was made before a second passed", r)
	}
	w.wait(500 * time.Millisecond)
	if r, ok := w.meter.takeReport(w.now, false); !ok || r.dropped != 23 {
		t.Fatalf("the record a second after a 400 ms stall is %+v (%v), want 23 frames", r, ok)
	}
}

// TestFrameReportNamesThePhase checks where a hold-up is said to be.
func TestFrameReportNamesThePhase(t *testing.T) {
	const slow = 100 * time.Millisecond
	for want, stutter := range map[framePhase]func(*meterWindow){
		frameEvent: func(w *meterWindow) { w.event(slow) },
		frameWake: func(w *meterWindow) {
			w.meter.begin(false)
			w.wait(slow)
			w.meter.end()
			w.paint(time.Millisecond, false)
		},
		framePaint: func(w *meterWindow) { w.redraw(slow) },
		framePresent: func(w *meterWindow) {
			w.wake()
			w.paint(time.Millisecond, true)
			w.wait(slow)
			w.redraw(time.Millisecond)
		},
	} {
		w := newMeterWindow()
		stutter(w)
		if r, ok := w.meter.takeReport(w.now, true); !ok || r.phase != want || r.stalls != 1 || r.longest < slow {
			t.Errorf("a hold-up in %s is recorded as %+v (%v)", want, r, ok)
		}
	}
}

// TestFrameReportNamesNoActionForSeveral checks that a wake that applied the results of more
// than one action is not put down to one of them.
func TestFrameReportNamesNoActionForSeveral(t *testing.T) {
	w := newMeterWindow()
	w.meter.begin(false)
	for _, op := range []string{"op-a", "op-b", "op-a"} {
		w.meter.under(op)
		w.wait(50 * time.Millisecond)
	}
	w.meter.end()
	if r, ok := w.meter.takeReport(w.now, true); !ok || r.op != "" {
		t.Fatalf("a wake under several actions is recorded as %+v (%v)", r, ok)
	}
}

// TestFrameReportSkipsWhatNobodySees checks that a smooth window and a hidden one record nothing.
func TestFrameReportSkipsWhatNobodySees(t *testing.T) {
	w := newMeterWindow()
	for range 20 {
		w.redraw(time.Millisecond)
		w.wait(500 * time.Millisecond)
	}
	w.wake()
	w.wait(time.Second)
	w.wake()
	w.event(300 * time.Millisecond)
	w.wait(time.Second)
	w.redraw(time.Millisecond)
	if r, ok := w.meter.takeReport(w.now, true); ok {
		t.Fatalf("a window nobody saw stutter recorded %+v", r)
	}
}

// TestDroppedFramesAreLoggedUnderTheirAction checks the record the window writes.
func TestDroppedFramesAreLoggedUnderTheirAction(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	log := &faultLog{}
	h.app.logSink = log
	t.Cleanup(func() { h.app.logSink = nil })
	now := time.Unix(1_700_000_000, 0)
	s := h.app.sessions
	s.meter = frameMeter{now: func() time.Time { return now }, reported: true, display: 120}
	s.meter.begin(true)
	h.app.performed("test.slow", surfaceButton)
	op := h.app.op.id
	now = now.Add(500 * time.Millisecond)
	s.meter.end()
	h.app.endOperation()
	s.logDroppedFrames(true)
	log.mu.Lock()
	defer log.mu.Unlock()
	for _, event := range log.events {
		if event.event != "perf.frames.skipped" {
			continue
		}
		if event.op != op || event.fields["dropped"] != 59 || event.fields["refresh_rate"] != 120 ||
			event.fields["longest_ms"] != int64(500) || event.fields["phase"] != "event" {
			t.Fatalf("the record is %+v, want 59 frames under %s", event, op)
		}
		return
	}
	t.Fatalf("no dropped frames were logged: %+v", log.events)
}
