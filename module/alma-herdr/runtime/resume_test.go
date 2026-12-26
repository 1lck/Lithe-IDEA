package runtime

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"alma-herdr/core"
	"alma-herdr/pty"
	"alma-herdr/transcript"
)

const (
	limitIdle = "────────────\n❯ \n────────────\n  ? for shortcuts"
	limitBusy = "✶ Testing… (3s · esc to interrupt)\n" + limitIdle
	limitMenu = "What do you want to do?\n\n ❯ 1. Stop and wait for limit to reset\n   2. Upgrade your plan\n\nEnter to confirm · Esc to cancel"
)

// limitTest is a conversation of Claude Code that ran into a usage limit, on a
// computer whose clock the test sets.
type limitTest struct {
	t     *testing.T
	home  string
	path  string
	clock atomic.Int64
	turns int
}

func newLimitTest(t *testing.T) *limitTest {
	l := &limitTest{t: t, home: t.TempDir()}
	l.path = filepath.Join(l.home, ".claude", "projects", transcript.ClaudeProjectDir(l.home), "s-1.jsonl")
	if err := os.MkdirAll(filepath.Dir(l.path), 0o755); err != nil {
		t.Fatal(err)
	}
	l.clock.Store(time.Date(2026, 12, 17, 5, 0, 0, 0, time.UTC).UnixNano())
	return l
}

func (l *limitTest) now() time.Time           { return time.Unix(0, l.clock.Load()) }
func (l *limitTest) pass(d time.Duration)     { l.clock.Add(int64(d)) }
func (l *limitTest) in(d time.Duration) int64 { return l.now().Add(d).Unix() }

// hit writes a turn that a limit breaks off. A zero reset is not told.
func (l *limitTest) hit(reset int64) {
	l.t.Helper()
	l.turns++
	quota := `"apiError":"usage_limit_reached","quotaLimits":{"status":"rejected","resetsAt":` + fmt.Sprint(reset) + `,"rateLimitType":"five_hour"},`
	if reset == 0 {
		quota = ""
	}
	at := l.now().UTC().Format(time.RFC3339Nano)
	l.write(
		fmt.Sprintf(`{"type":"user","uuid":"u%d","timestamp":%q,"cwd":%q,"message":{"role":"user","content":"run tests"}}`, l.turns, at, l.home),
		fmt.Sprintf(`{"type":"assistant","uuid":"a%d","timestamp":%q,"isApiErrorMessage":true,%s"apiErrorStatus":429,"message":{"model":"<synthetic>","role":"assistant","content":[{"type":"text","text":"You've hit your usage limit"}]}}`, l.turns, at, quota),
	)
}

func (l *limitTest) write(lines ...string) {
	l.t.Helper()
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		l.t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(strings.Join(lines, "\n") + "\n"); err != nil {
		l.t.Fatal(err)
	}
}

func (l *limitTest) backend(cfg Config) *LiveBackend {
	cfg.DiscoverOptions = transcript.DiscoverOptions{HomeDir: l.home}
	b := New(cfg)
	b.now, b.madeAt = l.now, time.Now().Add(-time.Minute)
	l.t.Cleanup(func() { _ = b.Close() })
	return b
}

// attach shows the conversation in a window that has its terminal.
func (l *limitTest) attach(b *LiveBackend) *pty.MockPTY {
	l.t.Helper()
	term := pty.NewMockPTY(core.AgentClaude, 100, 30).WithID("s-1")
	term.SetScreen(limitIdle)
	if _, err := b.AttachSession(core.Session{ID: "s-1", SessionID: "s-1", Agent: core.AgentClaude, Cwd: l.home}, term, l.path); err != nil {
		l.t.Fatal(err)
	}
	return term
}

func (l *limitTest) session(b *LiveBackend) core.Session {
	l.t.Helper()
	s, ok := b.Session("s-1")
	if !ok {
		l.t.Fatal("the conversation is gone")
	}
	return s
}

// waits checks that the conversation goes on by itself after d.
func (l *limitTest) waits(b *LiveBackend, d time.Duration) {
	l.t.Helper()
	b.PollOnce()
	s := l.session(b)
	if s.Status != core.StatusBlocked || s.BlockedKind != core.BlockedUsageLimit || s.UsageLimit == nil {
		l.t.Fatalf("status %q %q, limit %+v: not shown as limited", s.Status, s.BlockedKind, s.UsageLimit)
	}
	if s.Resume == nil || !s.Snoozed() || s.NeedsAttention() {
		l.t.Fatalf("does not go on by itself: %+v", s.Resume)
	}
	if got := s.Resume.At.Sub(l.now()); got != d {
		l.t.Fatalf("goes on after %v, want %v", got, d)
	}
}

// stays checks that the conversation is left to the user.
func (l *limitTest) stays(b *LiveBackend) {
	l.t.Helper()
	b.PollOnce()
	if s := l.session(b); s.Resume != nil || s.UsageLimit == nil || !s.NeedsAttention() {
		l.t.Fatalf("resume %+v, limit %+v: not left to the user", s.Resume, s.UsageLimit)
	}
}

// goesOn checks that a message goes out once it is time, and has the CLI take it up.
func (l *limitTest) goesOn(b *LiveBackend, term *pty.MockPTY) {
	l.t.Helper()
	b.PollOnce()
	waitFor(l.t, "the message", func() bool { return typedInto(term) == "Continue|enter" })
	waitFor(l.t, "the turn", func() bool { return l.session(b).Status == core.StatusWorking })
	term.ClearSent()
	term.SetScreen(limitBusy)
	b.PollOnce()
	if s := l.session(b); s.Resume != nil || s.UsageLimit != nil {
		l.t.Fatalf("at work, and still limited: %+v %+v", s.UsageLimit, s.Resume)
	}
	term.SetScreen(limitIdle)
}

func typedInto(term *pty.MockPTY) string {
	var out []string
	for _, in := range term.Sent() {
		out = append(out, in.Text+strings.Join(in.Keys, "+"))
	}
	return strings.Join(out, "|")
}

func TestGoesOnOnceTheLimitIsLifted(t *testing.T) {
	l := newLimitTest(t)
	l.hit(l.in(2 * time.Hour))
	b := l.backend(Config{})
	term := l.attach(b)
	l.waits(b, 2*time.Hour+resumeMargin)

	l.pass(2 * time.Hour)
	b.PollOnce()
	if got := typedInto(term); got != "" {
		t.Fatalf("typed %q before it is time", got)
	}
	l.pass(resumeMargin)
	l.goesOn(b, term)

	// The same limit once more: it was waited out in vain.
	l.hit(l.in(-resumeMargin))
	b.PollOnce()
	if s := l.session(b); s.Resume != nil {
		t.Fatalf("a limit that is over sets %+v", s.Resume)
	}
	// Another one is waited out like the first.
	l.pass(time.Hour)
	l.hit(l.in(5 * time.Hour))
	l.waits(b, 5*time.Hour+resumeMargin)
}

func TestLimitWithoutATimeIsTriedLessAndLess(t *testing.T) {
	l := newLimitTest(t)
	l.hit(0)
	b := l.backend(Config{})
	term := l.attach(b)
	for _, wait := range []time.Duration{5 * time.Minute, 15 * time.Minute, 45 * time.Minute} {
		l.waits(b, wait)
		l.pass(wait)
		l.goesOn(b, term)
		l.hit(0)
	}
	l.stays(b)

	// Read again long after, it is not taken up out of nowhere.
	l.pass(time.Hour)
	l.home = t.TempDir() // nothing is known about it
	other := l.backend(Config{})
	l.attach(other)
	l.stays(other)
}

func TestTheUserDecidesAboutALimit(t *testing.T) {
	ctx := context.Background()
	l := newLimitTest(t)
	l.hit(l.in(2 * time.Hour))
	b := l.backend(Config{})
	term := l.attach(b)
	l.waits(b, 2*time.Hour+resumeMargin)

	// Another model is a way past the limit.
	if err := b.SetModel(ctx, "s-1", "sonnet", ""); err != nil {
		t.Fatalf("SetModel at a limit: %v", err)
	}
	term.ClearSent()

	if err := b.CancelResume("s-1"); err != nil {
		t.Fatal(err)
	}
	l.stays(b)
	again := l.backend(Config{})
	l.attach(again)
	l.stays(again)

	if err := b.ScheduleResume("s-1", l.now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	l.waits(b, time.Hour)
	b.SetAutoResume(false) // of no matter for what the user set
	l.waits(b, time.Hour)

	if err := b.ResumeNow(ctx, "s-1"); err != nil {
		t.Fatal(err)
	}
	l.goesOn(b, term)
	l.hit(l.in(3 * time.Hour))
	l.stays(b)
	b.SetAutoResume(true)
	l.waits(b, 3*time.Hour+resumeMargin)
	b.SetAutoResume(false)
	l.stays(b)
	if err := b.CancelResume("nobody"); err != ErrSessionNotFound {
		t.Fatalf("CancelResume of nothing = %v", err)
	}
}

func TestTheMenuOfALimitIsPutAway(t *testing.T) {
	l := newLimitTest(t)
	l.hit(l.in(time.Hour))
	b := l.backend(Config{})
	term := l.attach(b)
	term.SetScreen(limitMenu)
	b.PollOnce()
	if s := l.session(b); s.PendingPrompt != nil || !s.Snoozed() {
		t.Fatalf("the menu is asked about: %+v", s.PendingPrompt)
	}
	term.OnSend(func(in pty.MockInput) {
		if strings.Join(in.Keys, "") == "escape" {
			term.SetScreen(limitIdle)
		}
	})
	l.pass(time.Hour + resumeMargin)
	waitFor(t, "the message", func() bool { b.PollOnce(); return typedInto(term) == "escape|Continue|enter" })
}

func TestOneWindowSendsTheMessage(t *testing.T) {
	l := newLimitTest(t)
	l.hit(l.in(time.Hour))
	var windows []*LiveBackend
	var terms []*pty.MockPTY
	for range 4 {
		b := l.backend(Config{})
		windows, terms = append(windows, b), append(terms, l.attach(b))
		l.waits(b, time.Hour+resumeMargin)
	}
	l.pass(time.Hour + resumeMargin)
	done := make(chan struct{})
	for _, b := range windows {
		go func() { b.PollOnce(); done <- struct{}{} }()
	}
	for range windows {
		<-done
	}
	sent := func() (n int) {
		for _, term := range terms {
			n += strings.Count(typedInto(term), "Continue")
		}
		return n
	}
	waitFor(t, "the message", func() bool { return sent() > 0 })
	for _, b := range windows {
		b.PollOnce()
		_ = b.Close() // waits for what it still does
	}
	if n := sent(); n != 1 {
		t.Fatalf("sent %d times", n)
	}
}

func TestAPlanOutlivesTheWindow(t *testing.T) {
	for _, c := range []struct {
		name string
		late time.Duration
		sent bool
	}{{"opened again", time.Minute, true}, {"opened much later", resumeStale + time.Minute, false}} {
		t.Run(c.name, func(t *testing.T) {
			l := newLimitTest(t)
			l.hit(l.in(time.Hour))
			first := l.backend(Config{})
			l.attach(first)
			l.waits(first, time.Hour+resumeMargin)
			_ = first.Close()

			var term atomic.Pointer[pty.MockPTY]
			b := l.backend(Config{DriverFactory: func(_ context.Context, id string, spec core.LaunchSpec) (pty.Driver, error) {
				m := pty.NewMockPTY(spec.Agent, 100, 30).WithID(id)
				m.SetScreen(limitIdle)
				term.Store(m)
				return m, nil
			}})
			if err := b.DiscoverNow(); err != nil {
				t.Fatal(err)
			}
			listed := b.Sessions()
			if len(listed) != 1 || listed[0].Resume == nil {
				t.Fatalf("the plan is not taken up: %+v", listed)
			}
			b.PollOnce()
			if term.Load() != nil {
				t.Fatal("a CLI was started before it is time")
			}
			l.pass(time.Hour + resumeMargin + c.late)
			if !c.sent {
				b.PollOnce()
				if s := b.Sessions()[0]; s.Resume != nil || term.Load() != nil {
					t.Fatalf("still sent: %+v", s.Resume)
				}
				return
			}
			waitFor(t, "the message", func() bool {
				b.PollOnce()
				return term.Load() != nil && typedInto(term.Load()) == "Continue|enter"
			})
		})
	}
}

// What another window decides shows here too.
func TestPlansOfOtherWindowsAreFollowed(t *testing.T) {
	l := newLimitTest(t)
	l.hit(l.in(time.Hour))
	a, b := l.backend(Config{}), l.backend(Config{})
	if err := b.DiscoverNow(); err != nil {
		t.Fatal(err)
	}
	l.attach(a)
	l.waits(a, time.Hour+resumeMargin)
	if err := b.DiscoverNow(); err != nil {
		t.Fatal(err)
	}
	if s := b.Sessions()[0]; !s.Snoozed() {
		t.Fatal("the plan of the other window is not shown")
	}
	id := b.Sessions()[0].ID
	if err := b.CancelResume(id); err != nil {
		t.Fatal(err)
	}
	if err := a.DiscoverNow(); err != nil {
		t.Fatal(err)
	}
	l.stays(a)
}
