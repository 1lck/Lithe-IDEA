package ui

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
)

// limit has a conversation of the demo run into a usage limit that is lifted in
// left, and go on by itself then when auto is set.
func (d *DemoStore) limit(id string, left time.Duration, auto bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	s := &d.sessions[d.findSessionLocked(id)]
	l := &core.UsageLimit{Message: "You've hit your 5-hour limit · resets 12:57am", ResetAt: d.now.Add(left), Window: core.WindowFiveHours, SaidAt: d.now}
	s.Status, s.BlockedKind, s.UsageLimit, s.PendingPrompt, s.Resume = core.StatusBlocked, core.BlockedUsageLimit, l, nil, nil
	if auto {
		s.Resume = &core.ScheduledResume{At: l.ResetAt, Text: core.ContinueText, Auto: true, Window: l.Window}
	}
}

func ids(list []core.Session) (out []string) {
	for _, s := range list {
		out = append(out, s.ID)
	}
	return out
}

func lastSaid(d *DemoStore, id string) string {
	items := d.ChatPage(id, 0).Items
	for _, it := range slices.Backward(items) {
		if it.Kind == core.ItemUser {
			return it.Text
		}
	}
	return ""
}

func TestCountdown(t *testing.T) {
	now := time.Date(2026, 12, 26, 2, 51, 0, 0, time.Local)
	for left, want := range map[time.Duration]string{
		-time.Second: "soon", 400 * time.Millisecond: "1s", 32 * time.Second: "32s", 45 * time.Minute: "45m",
		2 * time.Hour: "2h", 2*time.Hour + 14*time.Minute + 50*time.Second: "2h 15m", 27 * time.Hour: "1d 3h", 48 * time.Hour: "2d",
	} {
		if got := countdown(now.Add(left), now); got != want {
			t.Errorf("%v is left: %q, want %q", left, got, want)
		}
	}
	if got := targetTime(now.Add(2*time.Hour), now); got != "4:51 AM" {
		t.Errorf("today reads %q", got)
	}
	if got := targetTime(now.Add(48*time.Hour), now); got != "Dec 28, 2:51 AM" {
		t.Errorf("another day reads %q", got)
	}
}

func TestLaterChoices(t *testing.T) {
	at := func(day, hour, minute int) time.Time { return time.Date(2026, 12, day, hour, minute, 0, 0, time.Local) }
	for _, c := range []struct {
		now  time.Time
		want []string
	}{
		{at(26, 2, 51), []string{"In 1 hour 03:51", "In 3 hours 05:51", "This evening 20:00", "Tomorrow Tomorrow 09:00", "Next week 12/28 09:00"}},
		{at(26, 19, 0), []string{"In 1 hour 20:00", "In 3 hours 22:00", "Tomorrow Tomorrow 09:00", "Next week 12/28 09:00"}},
		{at(27, 23, 30), []string{"In 1 hour Tomorrow 00:30", "In 3 hours Tomorrow 02:30", "Tomorrow Tomorrow 09:00"}}, // next week is tomorrow
		{at(28, 8, 0), []string{"In 1 hour 09:00", "In 3 hours 11:00", "This evening 20:00", "Tomorrow Tomorrow 09:00", "Next week 1/4 09:00"}},
	} {
		var got []string
		for _, choice := range laterChoices(c.now) {
			got = append(got, choice.label+" "+laterTime(choice.at, c.now))
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("at %v:\n got %q\nwant %q", c.now, got, c.want)
		}
	}
}

func TestALimitIsWaitedOut(t *testing.T) {
	const id, title = "s-codex-deploy", "Flaky deploy check"
	store := NewDemoStore()
	store.limit(id, 2*time.Hour+15*time.Minute, true)
	a, sess := openTestSession(t, Options{Backend: store, Mode: theme.ModeLight})
	if l := a.listing(a.clock()); !slices.Equal(ids(l.snoozed), []string{id}) || slices.Contains(ids(l.needs), id) {
		t.Fatalf("snoozed %q, needs you %q", ids(l.snoozed), ids(l.needs))
	}
	click(t, sess, title)
	for _, text := range []string{"Snoozed", "2h 15m", "5-hour limit · resets Apr 16, 12:57 AM", "Snoozed · resumes in 2h 15m (Apr 16, 12:57 AM)"} {
		if !sess.HasText(text) {
			t.Fatalf("%q is not shown; texts=%q", text, sess.Texts())
		}
	}

	// Called off, it waits for the user, who can set it again.
	click(t, sess, "Cancel snooze")
	if l := a.listing(a.clock()); len(l.snoozed) > 0 || !slices.Contains(ids(l.needs), id) {
		t.Fatalf("snoozed %q, needs you %q", ids(l.snoozed), ids(l.needs))
	}
	click(t, sess, "Resume at Apr 16, 12:57 AM")
	s, _ := store.Session(id)
	if s.Resume == nil || !s.Resume.At.Equal(store.now.Add(2*time.Hour+15*time.Minute+30*time.Second)) {
		t.Fatalf("set to go on %+v", s.Resume)
	}

	// The card can be put away; what is planned still shows.
	click(t, sess, "Handle manually")
	if sess.HasText("5-hour limit · resets Apr 16, 12:57 AM") || !sess.HasText("Snoozed · resumes in 2h 16m (Apr 16, 12:57 AM)") {
		t.Fatalf("the card is still there, or nothing is: %q", sess.Texts())
	}
	click(t, sess, "Resume now")
	await(t, sess, "the message", func() bool { return lastSaid(store, id) == core.ContinueText })
	if l := a.listing(a.clock()); len(l.snoozed) > 0 {
		t.Fatalf("still snoozed: %q", ids(l.snoozed))
	}
}

func TestAnotherModelGoesOnAtOnce(t *testing.T) {
	const id, title = "s-codex-deploy", "Flaky deploy check"
	for _, goOn := range []bool{true, false} {
		store := NewDemoStore()
		store.limit(id, time.Hour, true)
		_, sess := openTestSession(t, Options{Backend: store, Mode: theme.ModeLight})
		click(t, sess, title)
		before := lastSaid(store, id)
		if goOn {
			click(t, sess, "Switch model")
		} else {
			click(t, sess, "Model: GPT-5.3 Codex")
		}
		click(t, sess, "GPT-5.2")
		await(t, sess, "the other model", func() bool {
			s, _ := store.Session(id)
			return s.Settings.Model == "gpt-5.2" && s.Resume == nil
		})
		if goOn {
			await(t, sess, "the message", func() bool { return lastSaid(store, id) == core.ContinueText })
		} else if err := sess.Rest(); err != nil || lastSaid(store, id) != before {
			t.Fatalf("a model picked in the message box sent %q", lastSaid(store, id))
		}
	}
}

func TestAConversationIsPutOff(t *testing.T) {
	const id, title = "s-codex-deploy", "Flaky deploy check"
	store, dir := NewDemoStore(), t.TempDir()
	a, sess := openTestSession(t, Options{Backend: store, Mode: theme.ModeLight, DataDir: dir})
	later := func() []string { return ids(a.listing(a.clock()).later) }
	put := func(choice string) {
		t.Helper()
		if err := errors.Join(sess.Frame(), sess.RightClickLabel(title), sess.Rest()); err != nil {
			t.Fatal(err)
		}
		click(t, sess, "Later")
		click(t, sess, choice)
	}
	// The sidebar may ellipsize the notice. Check its full text and the time on the row.
	const prefix, when = "Moved to Later · ", "Tomorrow 01:42"
	noticeVisible := func() bool {
		return slices.ContainsFunc(sess.Texts(), func(text string) bool { return strings.HasPrefix(text, prefix) })
	}
	put("In 3 hours")
	if !slices.Equal(later(), []string{id}) || a.undone.text != prefix+when || !noticeVisible() || !slices.Contains(sess.Texts(), when) {
		t.Fatalf("put off: %q; notice=%q; texts=%q", later(), a.undone.text, sess.Texts())
	}
	click(t, sess, "Undo")
	if len(later()) != 0 || a.undone.undo != nil || noticeVisible() {
		t.Fatalf("still put off: %q", later())
	}
	store.now = time.Now() // what is over by then is not saved
	store.sessions[store.findSessionLocked(id)].LastActive = store.now
	put("Tomorrow")
	if err := a.prefs.save(); err != nil {
		t.Fatal(err)
	}
	again, _ := openTestSession(t, Options{Backend: store, DataDir: dir})
	if got := again.listing(again.clock()).later; !slices.Equal(ids(got), []string{id}) {
		t.Fatalf("forgotten once opened again: %q", ids(got))
	}

	// It is back at its time, or when the user wants it.
	store.now = store.now.Add(48 * time.Hour)
	if len(later()) != 0 {
		t.Fatal("not back at its time")
	}
	store.now = store.now.Add(-48 * time.Hour)
	if err := sess.Frame(); err != nil {
		t.Fatal(err)
	}
	menu(t, sess, title, "Back to list")
	if len(later()) != 0 {
		t.Fatal("not back in the list")
	}
	put("In 1 hour")
	menu(t, sess, title, "Archive")
	a.archiveSession(id, false)
	if len(later()) != 0 {
		t.Fatal("a conversation put away is still put off once it is taken back")
	}
}

type autoResumeStore struct {
	*DemoStore
	auto []bool
}

func (s *autoResumeStore) SetAutoResume(on bool) { s.auto = append(s.auto, on) }

func TestGoingOnByItselfCanBeTurnedOff(t *testing.T) {
	store, dir := &autoResumeStore{DemoStore: NewDemoStore()}, t.TempDir()
	a, sess := openTestSession(t, Options{Backend: store, DataDir: dir})
	click(t, sess, "More")
	click(t, sess, "Resume after usage limits")
	if !slices.Equal(store.auto, []bool{false}) {
		t.Fatalf("SetAutoResume was given %v", store.auto)
	}
	if err := a.prefs.save(); err != nil {
		t.Fatal(err)
	}
	_, sess = openTestSession(t, Options{Backend: store, DataDir: dir})
	click(t, sess, "More")
	click(t, sess, "Resume after usage limits")
	if !slices.Equal(store.auto, []bool{false, false, true}) {
		t.Fatalf("SetAutoResume was given %v", store.auto)
	}
}

func TestTheWordsOfALimitAreTranslated(t *testing.T) {
	i18n.Use(i18n.Chinese)
	defer i18n.Use(i18n.English)
	now := time.Date(2026, 12, 26, 2, 51, 0, 0, time.Local)
	l := core.UsageLimit{Window: core.WindowWeekly, ResetAt: now.Add(26 * time.Hour)}
	if got := limitTitle(l, now); got != "周限额 · 12-27 04:51 恢复" {
		t.Errorf("title = %q", got)
	}
	if got := laterTime(now.Add(30*time.Hour), now); got != "明天 08:51" {
		t.Errorf("later = %q", got)
	}
}
