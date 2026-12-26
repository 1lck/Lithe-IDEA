package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"alma-herdr/core"
	"alma-herdr/limit"
	"alma-herdr/pty"
)

// How a turn that a usage limit broke off is taken up again. The times are
// Alma's (server-go/internal/herdr/resume_schedule.go).
const (
	resumeMargin   = 30 * time.Second // after the limit is lifted
	resumeLongest  = 35 * 24 * time.Hour
	resumeJustOver = time.Minute    // a limit lifted this short ago is still waited out
	resumeStale    = 12 * time.Hour // a message this late is not sent any more
	resumeRuns     = 3              // tries when nobody says when the limit is lifted
	resumeBounce   = time.Minute    // work shorter than this did not get past the limit
	// resumeStandby is how long the window of another project leaves a message to
	// the one that has the terminal, and resumeSettle how long a window looks at
	// what is running before it starts a CLI for one.
	resumeStandby = 20 * time.Second
	resumeSettle  = 5 * time.Second
	resumeStart   = 3 * time.Second // before a CLI is started, in case one has it
)

// resumeBackoff is how long to wait for a limit that does not say when it is
// lifted, try after try.
func resumeBackoff(window string, try int) time.Duration {
	waits := [resumeRuns]time.Duration{5 * time.Minute, 15 * time.Minute, 45 * time.Minute}
	switch window {
	case core.WindowDaily:
		waits = [...]time.Duration{30 * time.Minute, 2 * time.Hour, 6 * time.Hour}
	case core.WindowWeekly:
		waits = [...]time.Duration{2 * time.Hour, 6 * time.Hour, 12 * time.Hour}
	case core.WindowMonthly:
		waits = [...]time.Duration{6 * time.Hour, 12 * time.Hour, 24 * time.Hour}
	}
	return waits[min(try, resumeRuns-1)]
}

// resumeMark remembers what was done about a limit.
type resumeMark struct {
	Incident string    `json:"incident,omitempty"`
	Runs     int       `json:"runs,omitempty"`
	At       time.Time `json:"at,omitzero"`
}

func (m resumeMark) fresh(now time.Time) bool { return !m.At.IsZero() && now.Sub(m.At) < resumeLongest }

// resumeState is what is decided about the usage limit of a conversation. It is
// kept on disk, so that a message still goes out after the app was closed.
type resumeState struct {
	Limit *core.UsageLimit      `json:"limit,omitempty"` // as it was first seen
	Plan  *core.ScheduledResume `json:"plan,omitempty"`
	// Dismissed is the limit the user does not want to be waited out, Fired the
	// one a message went out for, with how many did in a row.
	Dismissed resumeMark `json:"dismissed,omitzero"`
	Fired     resumeMark `json:"fired,omitzero"`

	kept bool // it is on disk
}

// blank reports that there is nothing to keep on disk.
func (r resumeState) blank() bool {
	return r.Plan == nil && r.Dismissed == resumeMark{} && r.Fired == resumeMark{}
}

func (b *LiveBackend) resumeFile(key string) (string, error) { return b.markFile("resume-v1", key) }

func readResume(path string, now time.Time) (r resumeState) {
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &r) != nil {
		return resumeState{}
	}
	if !r.Dismissed.fresh(now) {
		r.Dismissed = resumeMark{}
	}
	if !r.Fired.fresh(now) {
		r.Fired = resumeMark{}
	}
	if r.Plan != nil && now.Sub(r.Plan.At) > resumeStale {
		r.Plan = nil
	}
	r.kept = true
	return r
}

// setResume replaces what is decided about st and keeps it. b.mu is held.
func (b *LiveBackend) setResume(st *sessionState, r resumeState) {
	was := st.resume.kept
	st.resume, st.resume.kept = r, false
	st.session.Resume = r.Plan
	key := st.history.key
	if key == "" {
		return // kept once the conversation has an identity
	}
	path, err := b.resumeFile(key)
	if err != nil {
		return
	}
	if r.blank() {
		if was {
			_ = os.Remove(path)
		}
		return
	}
	if data, err := json.Marshal(r); err == nil && writeMark(path, string(data)) == nil {
		st.resume.kept = true
	}
}

// syncResume takes up what is on disk about st, which is now known by its own
// key instead of old. b.mu is held.
func (b *LiveBackend) syncResume(st *sessionState, old string) {
	path, err := b.resumeFile(st.history.key)
	if err != nil {
		return
	}
	known := readResume(path, b.now())
	if known.kept && known.blank() {
		_ = os.Remove(path) // all of it is long over
		known = resumeState{}
	}
	if known.blank() && !st.resume.blank() {
		b.setResume(st, st.resume)
		if old != "" {
			if path, err := b.resumeFile(old); err == nil {
				_ = os.Remove(path)
			}
		}
		return
	}
	st.resume = known
	st.session.Resume = known.Plan
}

// refreshResumes takes over what another window decided meanwhile.
func (b *LiveBackend) refreshResumes() (changed bool) {
	path, err := b.resumeFile("x")
	if err != nil {
		return false
	}
	folder, err := os.Stat(filepath.Dir(path))
	if err != nil || folder.ModTime().Equal(b.resumesAt) {
		return false
	}
	b.resumesAt = folder.ModTime()
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return false
	}
	onDisk := make(map[string]bool, len(entries))
	for _, e := range entries {
		onDisk[e.Name()] = true
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, st := range b.sessions {
		if key := st.history.key; key != "" && (onDisk[key] || st.resume.kept) {
			before, seen := st.resume.Plan, st.resume.Limit
			path, _ := b.resumeFile(key)
			if st.resume = readResume(path, b.now()); st.resume.Limit == nil {
				st.resume.Limit = seen
			}
			st.session.Resume = st.resume.Plan
			changed = changed || (before == nil) != (st.resume.Plan == nil) || before != nil && !before.At.Equal(st.resume.Plan.At)
		}
	}
	return changed
}

// setSaid takes in the limit the transcript ends at. Of a conversation without a
// terminal that is all there is to know. b.mu is held.
func (st *sessionState) setSaid(l *core.UsageLimit, now time.Time) {
	st.said = l
	if st.driver == nil {
		if l != nil && l.Over(now) && st.resume.Plan == nil {
			l = nil
		}
		st.session.UsageLimit = l
	}
}

// limited is the usage limit an attached conversation stands at, or nil. What
// its transcript says goes before the screen, which only has a time of day.
// b.mu is held.
func (st *sessionState) limited(screen string, menu bool, now time.Time) *core.UsageLimit {
	l := st.said
	if l == nil {
		l = limit.FromScreen(screen, now)
		first := st.resume.Limit
		if l != nil && first != nil && first.Message == l.Message {
			l = first // "resets 3pm" is not tomorrow's once it is past three
		}
	}
	if l == nil && menu {
		l = &core.UsageLimit{Message: "Usage limit reached", SaidAt: now}
		if first := st.resume.Limit; first != nil && first.Message == l.Message {
			l = first
		}
	}
	if l == nil && st.resume.Plan != nil {
		l = st.resume.Limit // scrolled away, or under a draft
	}
	if l != nil && l.Over(now) && st.resume.Plan == nil {
		return nil
	}
	return l
}

// await sets the message that goes on after l, unless the user decided against
// it or it went out already. It reports whether there is a new one. b.mu is held.
func (b *LiveBackend) await(st *sessionState, l core.UsageLimit) bool {
	now, r := b.now(), st.resume
	if r.Limit == nil || r.Limit.Incident() != l.Incident() {
		st.resume.Limit = &l
		r.Limit = &l
	}
	incident := l.Incident()
	// A message that waits to be typed goes on by itself.
	if b.manualResume || r.Plan != nil || len(st.live.outbox) > 0 || limit.Unpaid(l) || r.Dismissed.Incident == incident {
		return false
	}
	at, left := l.ResetAt.Add(resumeMargin), l.ResetAt.Sub(now)
	switch {
	case l.ResetAt.IsZero() || left > resumeLongest:
		// The wait counts from the notice: a conversation opened long after it does
		// not go on by itself.
		at = l.SaidAt.Add(resumeBackoff(l.Window, r.Fired.Runs))
		if r.Fired.Runs >= resumeRuns || at.Before(now) {
			return false
		}
	case left <= -resumeJustOver || r.Fired.Incident == incident:
		return false
	case left <= 0:
		at = now.Add(resumeMargin)
	}
	r.Plan = &core.ScheduledResume{At: at.Round(0), Text: core.ContinueText, Auto: true, Window: l.Window}
	b.setResume(st, r)
	return true
}

// worked forgets the limit of a conversation that is at work again. Work that
// broke off at once after a message of ours does not count as past the limit.
// b.mu is held.
func (b *LiveBackend) worked(st *sessionState) {
	r := st.resume
	next := resumeState{kept: r.kept}
	if since := b.now().Sub(r.Fired.At); since >= 0 && since < resumeBounce {
		next.Dismissed, next.Fired = r.Dismissed, r.Fired
	}
	if next != r {
		b.setResume(st, next)
	}
}

// resumeDue sends the message of a conversation whose time has come.
func (b *LiveBackend) resumeDue(id string) {
	now := b.now()
	b.mu.Lock()
	st, ok := b.sessions[id]
	if !ok || st.resume.Plan == nil || now.Before(st.resume.Plan.At) {
		b.mu.Unlock()
		return
	}
	r, plan := st.resume, *st.resume.Plan
	attached := st.driver != nil && st.driver.Alive()
	switch {
	case now.Sub(plan.At) > resumeStale || st.history.state != "" || attached && st.session.Status == core.StatusWorking:
		r.Plan = nil
		b.setResume(st, r)
		b.mu.Unlock()
		b.emit(core.SnapshotEvent{SessionID: id, Kind: "sessions"})
		return
	case attached:
	case st.session.External || st.session.Connecting || time.Since(b.madeAt) < resumeSettle:
		b.mu.Unlock()
		return
	case now.Sub(plan.At) < resumeStart, now.Sub(plan.At) < resumeStandby && b.cfg.Project != "" && !sameDir(b.cfg.Project, st.session.Cwd):
		b.mu.Unlock()
		return
	}
	if !b.claimResume(st) {
		b.mu.Unlock()
		b.emit(core.SnapshotEvent{SessionID: id, Kind: "sessions"})
		return
	}
	r.Plan = nil
	r.Fired.At = now
	if r.Limit != nil {
		r.Fired.Incident = r.Limit.Incident()
	}
	if plan.Auto {
		r.Fired.Runs++
	}
	b.setResume(st, r)
	b.mu.Unlock()

	if err := b.SendMessage(context.Background(), id, plan.Text); err != nil {
		b.mu.Lock()
		st.live.echoes = append(st.live.echoes, core.ChatItem{
			ID: fmt.Sprintf("failed-%d", b.nextSessID.Add(1)), Kind: core.ItemNotice, Text: "Not sent. " + sentence(err), Time: time.Now(),
		})
		b.mu.Unlock()
		b.emit(core.SnapshotEvent{SessionID: id, Kind: "chat"})
	}
	b.emit(core.SnapshotEvent{SessionID: id, Kind: "sessions"})
}

// claimResume makes this window the one that sends the message of st. Moving its
// file away works for one window only; the others see that it is gone, or that
// another one is there. b.mu is held.
func (b *LiveBackend) claimResume(st *sessionState) bool {
	if !st.resume.kept {
		return true
	}
	path, err := b.resumeFile(st.history.key)
	if err != nil {
		return true
	}
	mine := path + "." + newUUID()
	if err := os.Rename(path, mine); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return true
		}
		st.resume, st.session.Resume = resumeState{}, nil
		return false
	}
	taken := readResume(mine, b.now())
	if taken.Plan != nil && taken.Plan.At.Equal(st.resume.Plan.At) {
		_ = os.Remove(mine)
		return true
	}
	_ = os.Rename(mine, path)
	st.resume, st.session.Resume = taken, taken.Plan
	return false
}

// changeResume lets the user decide about the limit of a conversation.
func (b *LiveBackend) changeResume(id string, change func(*resumeState)) error {
	b.mu.Lock()
	st, ok := b.sessions[id]
	if !ok {
		b.mu.Unlock()
		return ErrSessionNotFound
	}
	r := st.resume
	if r.Limit == nil {
		r.Limit = st.session.UsageLimit
	}
	change(&r)
	b.setResume(st, r)
	b.mu.Unlock()
	b.emit(core.SnapshotEvent{SessionID: id, Kind: "sessions"})
	return nil
}

// ScheduleResume has the conversation go on at at.
func (b *LiveBackend) ScheduleResume(id string, at time.Time) error {
	return b.changeResume(id, func(r *resumeState) {
		plan := &core.ScheduledResume{At: at.Round(0), Text: core.ContinueText}
		if r.Limit != nil {
			plan.Window = r.Limit.Window
		}
		*r = resumeState{Limit: r.Limit, Plan: plan}
	})
}

// CancelResume leaves the conversation to the user. The same limit does not set
// another message.
func (b *LiveBackend) CancelResume(id string) error {
	return b.changeResume(id, func(r *resumeState) {
		*r = resumeState{Limit: r.Limit, Dismissed: resumeMark{At: b.now()}}
		if r.Limit != nil {
			r.Dismissed.Incident = r.Limit.Incident()
		}
	})
}

// ResumeNow has the conversation go on without waiting any longer.
func (b *LiveBackend) ResumeNow(ctx context.Context, id string) error {
	if err := b.changeResume(id, func(r *resumeState) { *r = resumeState{Limit: r.Limit} }); err != nil {
		return err
	}
	return b.SendMessage(ctx, id, core.ContinueText)
}

// SetAutoResume says whether conversations go on by themselves once a usage limit
// is lifted. Turning it off drops the messages it had set.
func (b *LiveBackend) SetAutoResume(on bool) {
	b.mu.Lock()
	b.manualResume = !on
	var dropped []string
	for id, st := range b.sessions {
		if r := st.resume; !on && r.Plan != nil && r.Plan.Auto {
			r.Plan = nil
			b.setResume(st, r)
			dropped = append(dropped, id)
		}
	}
	b.mu.Unlock()
	for _, id := range dropped {
		b.emit(core.SnapshotEvent{SessionID: id, Kind: "sessions"})
	}
}

// closeLimitMenu puts away the menu Claude Code opens at a limit, which takes the
// keys a message is typed with.
func closeLimitMenu(driver pty.Driver) {
	for range 3 {
		if !limit.MenuOpen(driver.PlainText()) || driver.SendKeys("escape") != nil {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}
