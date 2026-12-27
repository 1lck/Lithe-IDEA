package workbench

import (
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// The frames the window dropped are logged as perf.frames.skipped, so a diagnostic bundle says
// where the window stuttered and under which action. One record sums up the hold-ups of a while:
// it is written a second after the first of them and at most every ten seconds, so a window that
// stutters all the time does not flood the log or slow itself further by logging. The record is
// handed to the writer's queue; the window thread writes no file.

const (
	// frameReportGather is how long a record collects hold-ups after its first.
	frameReportGather = time.Second
	// frameReportInterval is the shortest time between two records.
	frameReportInterval = 10 * time.Second
)

// framePhase is where the window was held up, a token of the log's catalog.
type framePhase string

const (
	// frameEvent is an input or window callback.
	frameEvent framePhase = "event"
	// frameWake is the wake that applies the results of background work.
	frameWake framePhase = "wake"
	// framePaint is declaring and laying out a frame.
	framePaint framePhase = "paint"
	// framePresent is Viva rendering and presenting it.
	framePresent framePhase = "present"
)

// frameReport sums up the hold-ups since the last record.
type frameReport struct {
	// first and last are when the first and the last hold-up ended; first is zero without one.
	first, last time.Time
	dropped     int
	stalls      int
	// longest is the longest hold-up, phase where it was and op the user action it ran under.
	longest time.Duration
	phase   framePhase
	op      string
}

// add counts one hold-up of length that ended at end and dropped frames.
func (r *frameReport) add(end time.Time, frames int, length time.Duration, phase framePhase, op string) {
	if r.first.IsZero() {
		r.first = end
	}
	r.last = end
	r.dropped += frames
	r.stalls++
	if length > r.longest {
		r.longest, r.phase, r.op = length, phase, op
	}
}

// takeReport returns the hold-ups to log at now and starts over, or false while there are none
// or it is too early. closing takes what there is, for a window that goes away.
func (m *frameMeter) takeReport(now time.Time, closing bool) (frameReport, bool) {
	if m.depth == 0 && (closing || now.Sub(m.open.end) >= frameJoin) {
		// The last stretch of work is over: nothing joins it any more.
		m.close(now)
	}
	r := m.report
	if r.first.IsZero() {
		return frameReport{}, false
	}
	if !closing && (now.Sub(r.first) < frameReportGather ||
		!m.reportedAt.IsZero() && now.Sub(m.reportedAt) < frameReportInterval) {
		return frameReport{}, false
	}
	m.report, m.reportedAt = frameReport{}, now
	return r, true
}

// under notes that the running callback runs under the user action op.
func (m *frameMeter) under(op string) {
	switch {
	case m.opMixed || m.op == op:
	case m.op == "":
		m.op = op
	default:
		m.op, m.opMixed = "", true
	}
}

// logDroppedFrames writes the record of the frames dropped since the last one when it is due.
func (s *windowSessions) logDroppedFrames(closing bool) {
	r, ok := s.meter.takeReport(s.meter.clock(), closing)
	if !ok {
		return
	}
	s.active.emitAs(r.op, core.LevelError, "perf.frames.skipped", map[string]any{
		"dropped":      r.dropped,
		"stalls":       r.stalls,
		"longest_ms":   r.longest.Milliseconds(),
		"phase":        string(r.phase),
		"refresh_rate": s.meter.frameRate(),
		"span_ms":      r.last.Sub(r.first).Milliseconds(),
	})
}

// noteFrameOperation tells the frame meter the user action the window thread now runs, which
// the record of a hold-up is found under.
func (a *App) noteFrameOperation(op string) {
	if a.sessions != nil && op != "" {
		a.sessions.meter.under(op)
	}
}
