package workbench

import (
	"math"
	"slices"
	"time"

	"github.com/vivaui/viva/gfx"
)

// The status bar's frame readout says how many of the display's frames in the last second the
// window thread was free to present. It is there to tell a window thread that is held up from
// work that is still running in the background: the first lowers the readout, the second does
// not touch it.
//
// It cannot be a count of paints. Viva paints only when something changed, so an idle window
// paints for the caret alone, twice a second, and a count of paints reads 2 however free the
// thread is. The meter times the thread's work instead: every callback the window makes into
// the workbench, which windowSessions.config is the single entry of. A stretch of work no
// longer than one frame holds back no frame; a longer one holds back each further frame it
// lasts, as the display shows the old picture until the thread comes back. The readout is the
// display's rate less the frames held back by the stretches that ended in the last second.
// An idle window and one whose work runs off the window thread read the display's rate, and a
// stuck thread reads less, down to zero, for a second after it comes back. While it is stuck
// nothing paints at all, the readout included.
//
// The display's rate is the one the system reports (display_rate.go), whatever it is: 60, 165
// or 540. The intervals between paints cannot stand for it there. On macOS a window with a free
// drawable is painted again without waiting for the display, every 5 ms or so on a 60 Hz one,
// which would read as 165 or 195. Linux does not say the rate, and Viva paces a window by the
// display's period there; the meter takes the period from the intervals between a paint that left
// a transition running and the next one. Until the rate is known it is taken as 60 Hz.
//
// Viva's own work after a paint, handing the scene to the renderer and presenting it, is not a
// callback. It shows in the next paint instead: one that a running transition asked for at once
// and that starts late held back the frames in between, whatever took the time. What the
// callbacks since account for is not counted twice. Without a transition no frame is waited for,
// so a pause is not a drop, and neither is the time a hidden window goes unpainted.
//
// Every hold-up is logged as well (frame_report.go).
//
// Like the rest of the workbench the meter asks for no frame while nothing changes. It asks
// for one when work it has not shown yet ended, and one when the oldest stretch it shows
// leaves the second, and only when no paint is coming sooner anyway. The paints it asked for
// are not counted, so a slow paint cannot keep asking for the next one.

const (
	// frameWindow is how far back the readout looks.
	frameWindow = time.Second
	// frameJoin joins two callbacks closer than this into one stretch of work: a wake and the
	// paint after it, or the two or three paints of one repaint.
	frameJoin = time.Millisecond
	// frameRateAssumed is the rate before the meter has measured the display's.
	frameRateAssumed = 60
	// framePeriodMin and framePeriodMax bound the intervals taken as the display's period, so
	// a second paint of the same repaint or a pause between two transitions is not one. The
	// shortest is beyond any display, so it does not limit the rate.
	framePeriodMin = time.Millisecond
	framePeriodMax = time.Second / 24
	// framePeriods is how many intervals the period is the median of, and framePeriodsNeeded
	// how many it takes before the measured rate replaces the assumed one.
	framePeriods       = 16
	framePeriodsNeeded = 5
	// frameViva is the shortest time Viva leaves between two frames of a transition where the
	// display paces them. On a display above 240 Hz a frame is late only against it.
	frameViva = time.Second / 240
	// frameHeldCap bounds the stretches kept. They do not overlap and each lasts longer than
	// one period, so one second of a 1000 Hz display holds fewer than this.
	frameHeldCap = 1024
)

// frameRates are the refresh rates displays run at. A measured rate within 5% of one of them is
// taken as the closest, so the jitter of the measurement does not show as 119 and 121; any other
// is taken as measured.
var frameRates = [...]int{24, 30, 48, 50, 60, 72, 75, 85, 90, 100, 120, 144, 155, 165, 175, 180, 200, 240, 280, 300, 360, 390, 480, 500, 540}

// frameMeter measures the window thread for the status bar's frame readout. Its zero value is
// ready; it runs on the window thread only.
type frameMeter struct {
	// now is the clock, time.Now unless a test sets one.
	now func() time.Time
	// depth is how many callbacks are running: a callback the window makes from another one is
	// part of the outer one's stretch.
	depth int
	// open is the stretch of work going on or the last one, which the next callback joins when
	// it starts within frameJoin of its end. Its end is zero while it runs.
	open frameStretch
	// held are the closed stretches that held back a frame, in the order they ended. Those
	// that ended frameWindow ago or more no longer count and are dropped.
	held []frameHeld
	// due is when the paint the meter asked for may come, zero when it asked for none, and
	// event says an event came since it asked, which makes the next paint the event's.
	due   time.Time
	event bool
	// woke says a wake came since the last paint and no event after it, so the next paint is
	// the first of a redraw. Viva wakes the workbench before every redraw; the further paints
	// of one redraw, and the passes that deliver an event to a control, come without one.
	woke bool
	// unpainted says a wake came that no paint followed yet. Another wake then means the window
	// is hidden, as Viva skips its paints.
	unpainted bool
	// display is the rate the system reports for the window's display, zero while it is not
	// known. reported says the system does report it, so the rate is not measured.
	display  int
	reported bool
	// periods is a ring of the last intervals between two frames on the display's beat;
	// counted is how many it holds, next where the next one goes and rate what they measure,
	// zero until there are framePeriodsNeeded.
	periods [framePeriods]time.Duration
	counted int
	next    int
	rate    int
	// paintStart is when the last redraw began and paintLength how long its paints ran; paced
	// says they left a transition running, so the next redraw came on the display's beat.
	paintStart  time.Time
	paintLength time.Duration
	paced       bool
	// callback is when the running callback started, phase what it is and op the user action it
	// ran under, which is none when it ran under several, as a wake with many results may.
	callback time.Time
	phase    framePhase
	op       string
	opMixed  bool
	// hidden says the window's wakes come without a paint, so what holds it up drops no frame
	// the user would see.
	hidden bool
	// report is what the next log record says and reportedAt when the last one was written.
	report     frameReport
	reportedAt time.Time
	// shown is what the paint being declared shows, and shownHeld the frames it subtracted.
	shown     int
	shownHeld int
}

// frameStretch is a stretch of the window thread's work.
type frameStretch struct {
	start, end time.Time
	// own says the stretch is a paint the meter asked for, which is not counted.
	own bool
	// longest is its longest callback, phase what that was and op the user action it ran under.
	longest time.Duration
	phase   framePhase
	op      string
}

// frameHeld is a stretch that held back frames: when it ended and how many.
type frameHeld struct {
	end    time.Time
	frames int
}

// frameRate is the readout the window shows: frames in the last second the window thread was
// free to present. A workbench made without a window has none and reads zero.
func (s *windowSessions) frameRate() int {
	if s == nil {
		return 0
	}
	return s.meter.shown
}

func (m *frameMeter) clock() time.Time {
	if m.now != nil {
		return m.now()
	}
	return time.Now()
}

// begin marks the start of a callback of the window other than a paint: a wake when event is
// false, an event when it is true. An event is any callback but a wake or a paint; a wake comes
// before every redraw, the one the meter asked for included.
func (m *frameMeter) begin(event bool) {
	if event {
		m.event = true
	}
	if m.depth == 0 {
		m.woke = !event
		if !event {
			if m.unpainted {
				m.paced, m.hidden = false, true
			}
			m.unpainted = true
		}
	}
	phase := frameWake
	if event {
		phase = frameEvent
	}
	m.beginAt(m.clock(), phase, false)
}

func (m *frameMeter) beginAt(now time.Time, phase framePhase, own bool) {
	m.depth++
	if m.depth == 1 {
		if own || m.open.start.IsZero() || m.open.end.IsZero() || now.Sub(m.open.end) >= frameJoin {
			// A paint the meter asked for starts a stretch of its own, so it does not take the
			// work before it out of the count.
			m.close(now)
			m.open = frameStretch{start: now, own: own}
		} else {
			m.open.end = time.Time{}
		}
		m.callback, m.phase, m.op, m.opMixed = now, phase, "", false
	}
	if phase == frameEvent {
		m.open.own = false
	}
}

// end marks the end of the callback begin marked the start of.
func (m *frameMeter) end() {
	m.depth--
	if m.depth == 0 {
		m.open.end = m.clock()
		if length := m.open.end.Sub(m.callback); length > m.open.longest {
			m.open.longest, m.open.phase, m.open.op = length, m.phase, m.op
		}
	}
}

// close records the open stretch when it held back frames, dropping those that no longer
// count at now, so a window that does not paint does not keep them.
func (m *frameMeter) close(now time.Time) {
	if m.open.own || m.open.end.IsZero() {
		return
	}
	m.prune(now)
	length := m.open.end.Sub(m.open.start)
	if frames := m.frames(length); frames > 0 {
		m.hold(frameHeld{end: m.open.end, frames: frames})
		if !m.hidden {
			m.report.add(m.open.end, frames, length, m.open.phase, m.open.op)
		}
	}
	m.open = frameStretch{}
}

// beginPaint marks the start of a paint and works out what its readout shows. The paint is
// the meter's own when it is the first of a redraw that came when the meter's request was due
// and no event came since the request.
func (m *frameMeter) beginPaint() {
	now := m.clock()
	top := m.depth == 0
	redraw := top && m.woke
	own := redraw && !m.due.IsZero() && !now.Before(m.due) && !m.event
	if top {
		if m.hidden && now.Sub(m.open.end) >= frameJoin {
			// The work done while the window was hidden is told apart from this paint.
			m.close(now)
		}
		m.hidden = false
		// A request lasts for the paint that made it: the paint asks again when it still
		// wants one.
		m.due, m.event, m.woke, m.unpainted = time.Time{}, false, false, false
	}
	if redraw {
		if interval := now.Sub(m.paintStart); !m.reported && m.paced && !m.paintStart.IsZero() &&
			interval >= framePeriodMin && interval <= framePeriodMax && 2*m.paintLength < interval {
			m.notePeriod(interval)
		}
		m.noteLate(now)
		m.paintStart = now
	}
	m.beginAt(now, framePaint, own)
	m.shownHeld = m.heldFrames(now)
	m.shown = max(m.frameRate()-m.shownHeld, 0)
}

// noteLate records the frames that the redraw starting at now came late by, when a transition was
// waiting for it, less those the callbacks since the last redraw began held back.
func (m *frameMeter) noteLate(now time.Time) {
	if !m.paced || m.paintStart.IsZero() {
		return
	}
	period := time.Second / time.Duration(m.frameRate())
	interval := now.Sub(m.paintStart)
	// Half a frame allows for the jitter of the timer and the event loop.
	if interval <= max(period, frameViva)*3/2 {
		return
	}
	late := int((interval+period/2)/period) - 1
	for _, held := range m.held {
		if held.end.After(m.paintStart) {
			late -= held.frames
		}
	}
	if !m.open.own && m.open.end.After(m.paintStart) {
		late -= m.frames(m.open.end.Sub(m.open.start))
	}
	if late > 0 {
		m.hold(frameHeld{end: now, frames: late})
		m.report.add(now, late, interval, framePresent, "")
	}
}

// hold keeps a stretch that held back frames.
func (m *frameMeter) hold(held frameHeld) {
	if len(m.held) == frameHeldCap {
		m.held = slices.Delete(m.held, 0, 1)
	}
	m.held = append(m.held, held)
}

// endPaint marks the end of a paint, asking canvas for the paint that shows what the readout
// will read next, if no paint is coming sooner.
func (m *frameMeter) endPaint(canvas *gfx.Canvas) {
	now := m.clock()
	if m.depth == 1 {
		m.paintLength = now.Sub(m.paintStart)
		delay, ok := canvas.NextFrame()
		m.paced = ok && delay == 0
		if wait, ok := m.nextChange(now); ok {
			if delay, coming := canvas.NextFrame(); !coming || delay > wait {
				canvas.RequestFrameIn(wait)
				m.due = now.Add(wait)
			}
		}
	}
	m.end()
}

// nextChange says how long after now the readout reads otherwise than the paint shows: at once
// when the work since it began held back frames, or when the oldest stretch it counts leaves
// the second, plus frameJoin so the paint comes after it, not on it.
func (m *frameMeter) nextChange(now time.Time) (time.Duration, bool) {
	if m.heldFrames(now) != m.shownHeld {
		return 0, true
	}
	oldest := time.Time{}
	if len(m.held) > 0 {
		oldest = m.held[0].end
	} else if !m.open.own && m.frames(now.Sub(m.open.start)) > 0 {
		oldest = now
	}
	if oldest.IsZero() {
		return 0, false
	}
	return max(oldest.Add(frameWindow+frameJoin).Sub(now), 0), true
}

// heldFrames is how many frames the work in the second before now held back: the stretches
// that ended in it and the open one, to now when it still runs.
func (m *frameMeter) heldFrames(now time.Time) int {
	m.prune(now)
	total := 0
	for _, held := range m.held {
		total += held.frames
	}
	if !m.open.own && !m.open.start.IsZero() {
		end := m.open.end
		if end.IsZero() {
			end = now
		}
		total += m.frames(end.Sub(m.open.start))
	}
	return total
}

// prune drops the stretches that ended frameWindow before now or earlier.
func (m *frameMeter) prune(now time.Time) {
	cutoff := now.Add(-frameWindow)
	drop := 0
	for drop < len(m.held) && !m.held[drop].end.After(cutoff) {
		drop++
	}
	m.held = slices.Delete(m.held, 0, drop)
}

// frames is how many frames a stretch of work of length holds back: each frame it lasts past
// the first. It counts in whole nanoseconds of length times the rate, as a period in whole
// nanoseconds is rounded and would make half a second at 60 Hz last one frame longer.
func (m *frameMeter) frames(length time.Duration) int {
	if length <= 0 {
		return 0
	}
	return int((length*time.Duration(m.frameRate()) - 1) / time.Second)
}

// frameRate is the display's rate: reported by the system, measured or assumed.
func (m *frameMeter) frameRate() int {
	if m.display > 0 {
		return m.display
	}
	if m.rate > 0 {
		return m.rate
	}
	return frameRateAssumed
}

// notePeriod records one interval between two frames on the display's beat and measures the
// rate again: the median of the intervals, so a frame that came late or early does not move
// it, taken as the display rate it is closest to when that is within 5%.
func (m *frameMeter) notePeriod(interval time.Duration) {
	m.periods[m.next] = interval
	m.next = (m.next + 1) % framePeriods
	m.counted = min(m.counted+1, framePeriods)
	if m.counted < framePeriodsNeeded {
		return
	}
	sorted := m.periods
	slices.Sort(sorted[:m.counted])
	measured := float64(time.Second) / float64(sorted[m.counted/2])
	rate, off := int(measured+0.5), 0.05
	for _, known := range frameRates {
		if diff := math.Abs(measured/float64(known) - 1); diff < off {
			rate, off = known, diff
		}
	}
	m.rate = rate
}
