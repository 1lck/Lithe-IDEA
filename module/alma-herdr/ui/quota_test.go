package ui

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"

	"alma-herdr/core"
	"alma-herdr/i18n"
)

func quotaOf(id, provider string, windows ...core.QuotaWindow) core.QuotaAccount {
	return core.QuotaAccount{ID: id, Provider: provider, Name: provider, Windows: windows}
}

func used(name string, percent float64) core.QuotaWindow {
	return core.QuotaWindow{Name: name, Used: percent}
}

// The figure of an account is its tightest window: not that of one model, nor one
// in words, and of groups the one with the most left.
func TestQuotaLeft(t *testing.T) {
	grouped := func(group, name string, percent float64) core.QuotaWindow {
		return core.QuotaWindow{Name: name, Group: group, Used: percent}
	}
	for _, c := range []struct {
		name string
		q    core.QuotaAccount
		want string
		by   string
		low  bool
	}{
		{"tightest", quotaOf("a", "claude", used("5 hours", 20), used("7 days", 61.6)), "38%", "7 days", false},
		{"of one model", quotaOf("a", "claude", used("5 hours", 20), used("7 days · Opus", 100)), "80%", "5 hours", false},
		{"of one model only", quotaOf("a", "claude", used("7 days · Opus", 40)), "60%", "7 days · Opus", false},
		{"groups", quotaOf("a", "agy", grouped("Claude", "5 hours", 100), grouped("Claude", "Weekly", 10), grouped("Gemini", "5 hours", 30), grouped("Gemini", "Weekly", 5)), "70%", "5 hours", false},
		{"words", quotaOf("a", "x", core.QuotaWindow{Name: "Plan", Text: "Pro"}, core.QuotaWindow{Name: "Chat", Unlimited: true}, used("Month", 95)), "5%", "Month", true},
		{"used up", quotaOf("a", "x", used("Month", 100)), "0%", "Month", true},
		{"balance", core.QuotaAccount{Balance: "$3.20"}, "$3.20", "", false},
		{"nothing", core.QuotaAccount{}, "", "", false},
	} {
		text, low := quotaFigure(c.q)
		if _, by, _ := quotaLeft(c.q); text != c.want || low != c.low || by.Name != c.by {
			t.Errorf("%s: %q by %q, low %v; want %q by %q, low %v", c.name, text, by.Name, low, c.want, c.by, c.low)
		}
	}
}

// Without pins the foot has the account of each vendor with the most left, those of
// the agents first. A pin is shown instead, for as long as its account is there.
func TestQuotaChosen(t *testing.T) {
	balance := quotaOf("bal", "deepseek")
	balance.Balance = "$3.20"
	list := quotaOrder([]core.QuotaAccount{
		quotaOf("kimi", "kimi", used("7 days", 10)), balance,
		quotaOf("cx1", "codex", used("7 days", 90)), quotaOf("cx2", "openai", used("7 days", 30)),
		quotaOf("agy", "agy-tui", used("Weekly", 50)), quotaOf("cc", "claude", used("5 hours", 1)),
	})
	names := func(list []core.QuotaAccount) string {
		var out []string
		for _, q := range list {
			out = append(out, q.ID)
		}
		return strings.Join(out, " ")
	}
	if got, want := names(list), "cc cx1 cx2 agy kimi bal"; got != want {
		t.Errorf("listed %s, want %s", got, want)
	}
	for _, c := range []struct {
		pins []string
		want string
	}{
		{nil, "cc cx2 agy kimi"}, {[]string{"bal", "cx1", "gone"}, "cx1 bal"}, {[]string{"gone"}, "cc cx2 agy kimi"},
	} {
		if got := names(quotaChosen(list, func(id string) bool { return slices.Contains(c.pins, id) })); got != c.want {
			t.Errorf("with %q pinned: %s, want %s", c.pins, got, c.want)
		}
	}
}

func TestBrandIcon(t *testing.T) {
	for _, c := range []struct{ provider, icon, like string }{
		{"deepseek", "deepseek-color", "deepseek"}, {"kimi-code-cn", "", "kimi"}, {"openrouter", "file:abc.svg", "openrouter"},
	} {
		got, ok := brandIcon(c.provider, c.icon)
		if want, _ := brandIcon(c.like, ""); !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("%s (%s) does not have the mark of %s", c.provider, c.icon, c.like)
		}
	}
	if _, ok := brandIcon("nobody", ""); ok {
		t.Error("an unknown vendor has a mark")
	}
}

func TestQuotaTimes(t *testing.T) {
	now := time.Date(2026, 12, 26, 2, 51, 0, 0, time.Local)
	for left, want := range map[time.Duration]string{2 * time.Hour: "04:51", 23 * time.Hour: "01:51", 72 * time.Hour: "12/29"} {
		if got := quotaResetTime(now.Add(left).UTC(), now); got != want {
			t.Errorf("in %v reads %q, want %q", left, got, want)
		}
	}
	q := quotaOf("a", "codex", core.QuotaWindow{Name: "7 days", Used: 38, ResetsAt: now.Add(72 * time.Hour)})
	q.Name = "Codex"
	if got, want := quotaTip(q, now), "Codex · 7-day · 62% left · resets 12/29 02:51"; got != want {
		t.Errorf("tip = %q, want %q", got, want)
	}
	i18n.Use(i18n.Chinese)
	defer i18n.Use(i18n.English)
	if got, want := quotaTip(q, now), "Codex · 7 天 · 剩余 62% · 12/29 02:51 重置"; got != want {
		t.Errorf("tip = %q, want %q", got, want)
	}
}

// quotaStore counts what it is asked.
type quotaStore struct {
	*DemoStore
	kept, looks, refreshed atomic.Int32
	none                   bool
}

func (s *quotaStore) Quotas(ctx context.Context, how core.QuotaRead) ([]core.QuotaAccount, bool) {
	[]*atomic.Int32{&s.kept, &s.looks, &s.refreshed}[how].Add(1)
	if s.none && s.looks.Load() == 0 {
		return nil, false
	}
	return s.DemoStore.Quotas(ctx, how)
}

// figures are the marks in the foot, from the left.
func figures(sess *headless.Session) (out []string, end float32) {
	for _, hit := range sess.Snapshot().Hits {
		if strings.HasPrefix(hit.Label, "Quota left · ") {
			name, _, _ := strings.Cut(strings.TrimPrefix(hit.Label, "Quota left · "), " · ")
			out, end = append(out, name), hit.Bounds.X+hit.Bounds.Width
		}
	}
	return out, end
}

func mark(t *testing.T, sess *headless.Session, name string) string {
	t.Helper()
	for _, hit := range sess.Snapshot().Hits {
		if strings.HasPrefix(hit.Label, "Quota left · "+name) {
			return hit.Label
		}
	}
	t.Fatalf("no figure of %s", name)
	return ""
}

func TestQuotaAtTheFootOfTheList(t *testing.T) {
	store, dir := &quotaStore{DemoStore: NewDemoStore()}, t.TempDir()
	a, sess := openTestSession(t, Options{Backend: store, DataDir: dir})
	await(t, sess, "the figures", func() bool { return len(a.quota.accounts) > 0 })
	settle(t, sess)
	if got, _ := figures(sess); !slices.Equal(got, []string{"Claude Code", "Codex", "Antigravity"}) {
		t.Fatalf("the foot has %q", got)
	}
	for _, text := range []string{"24%", "62%", "96%"} { // the Codex account and the models of agy with the most left
		if !slices.Contains(sess.Texts(), text) {
			t.Errorf("the foot lacks %s: %q", text, sess.Texts())
		}
	}

	// A click has the panel up, and another one puts it away.
	const other = "work@example.com · Plus"
	at := rowBounds(t, sess, mark(t, sess, "Codex"))
	press := func() {
		t.Helper()
		if err := errors.Join(sess.Click(at.X+at.Width/2, at.Y+at.Height/2), sess.Rest()); err != nil {
			t.Fatal(err)
		}
	}
	if store.looks.Load() != 0 {
		t.Fatal("the vendors are asked before anybody looks")
	}
	press()
	await(t, sess, "a look", func() bool { return store.looks.Load() == 1 && !a.quota.busy })
	for _, text := range []string{other, "7-day · Opus", "¥42.10", "Gemini · 7-day"} {
		if !sess.HasText(text) {
			t.Errorf("the panel lacks %q: %q", text, sess.Texts())
		}
	}
	press()
	if a.quota.open || sess.HasText(other) {
		t.Fatal("a second click leaves the panel open")
	}

	press()
	click(t, sess, "Refresh")
	await(t, sess, "new figures", func() bool { return store.refreshed.Load() == 1 && !a.quota.busy })

	// A pinned account is there alone, also the next time.
	settle(t, sess)
	click(t, sess, "Show in the sidebar · DeepSeek")
	if err := sess.Keys("escape"); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	if a.quota.open || sess.HasText(other) {
		t.Fatal("Escape leaves the panel open")
	}
	if got, _ := figures(sess); !slices.Equal(got, []string{"DeepSeek"}) || !sess.HasText("¥42.10") {
		t.Fatalf("the foot has %q", got)
	}
	if err := a.prefs.save(); err != nil {
		t.Fatal(err)
	}
	if again := openPrefs(dir); !again.quotaPinned("deepseek:1") || again.quotaPinned("codex:1") {
		t.Fatal("the pin is not kept")
	}
	a.prefs.pinQuota("deepseek:1", false)
	if err := a.prefs.save(); err != nil {
		t.Fatal(err)
	}
	if openPrefs(dir).quotaPinned("deepseek:1") {
		t.Fatal("the pin is back")
	}
}

// With nothing noted there is still a way to ask.
func TestQuotaBeforeTheFirstLook(t *testing.T) {
	store := &quotaStore{DemoStore: NewDemoStore(), none: true}
	a, sess := openTestSession(t, Options{Backend: store})
	await(t, sess, "an answer", func() bool { return a.quota.answered })
	settle(t, sess)
	if got, _ := figures(sess); len(got) > 0 || store.looks.Load() > 0 {
		t.Fatalf("figures of %q, %d looks", got, store.looks.Load())
	}
	click(t, sess, "Quota left")
	await(t, sess, "the figures", func() bool { return len(a.quota.accounts) > 0 && !a.quota.spin })
	settle(t, sess)
	if got, _ := figures(sess); len(got) != 3 || !sess.HasText("work@example.com · Plus") {
		t.Fatalf("figures of %q; %q", got, sess.Texts())
	}
}

// Turned off there is no foot, and nothing is asked.
func TestQuotaCanBeTurnedOff(t *testing.T) {
	store, dir := &quotaStore{DemoStore: NewDemoStore()}, t.TempDir()
	a, sess := openTestSession(t, Options{Backend: store, DataDir: dir})
	await(t, sess, "the figures", func() bool { return len(a.quota.accounts) > 0 })
	click(t, sess, "More")
	click(t, sess, "Quota left")
	settle(t, sess)
	if got, _ := figures(sess); len(got) > 0 || a.quota.height != 0 {
		t.Fatalf("the foot still has %q", got)
	}
	if err := a.prefs.save(); err != nil {
		t.Fatal(err)
	}
	before := store.kept.Load()
	a, sess = openTestSession(t, Options{Backend: store, DataDir: dir})
	settle(t, sess)
	if a.quota.busy || store.kept.Load() != before {
		t.Fatal("quotas are read though they are turned off")
	}
}

// A narrow list has the figures that fit, whole.
func TestQuotaInANarrowList(t *testing.T) {
	a := New(Options{Backend: NewDemoStore()})
	t.Cleanup(a.Close)
	wide := map[float32]int{256: 3, 150: 2, 90: 1}
	for width, want := range wide {
		cfg := a.HistoryConfig(func() gfx.Rect { return gfx.Rect{Width: width, Height: 700} })
		cfg.Width, cfg.Height = 600, 700
		sess, err := headless.Open(cfg, nil, headless.Options{Scale: 1})
		if err != nil {
			t.Fatal(err)
		}
		await(t, sess, "the figures", func() bool { return len(a.quota.accounts) > 0 })
		settle(t, sess)
		if got, end := figures(sess); len(got) != want || end > width {
			t.Errorf("%v wide: %q up to %v, want %d", width, got, end, want)
		}
		sess.Close()
	}
}

// BenchmarkQuotaFoot is a frame of the list without the foot, with it, and with the
// panel up.
func BenchmarkQuotaFoot(b *testing.B) {
	for _, state := range []string{"off", "foot", "panel"} {
		b.Run(state, func(b *testing.B) {
			a := New(Options{Backend: NewDemoStore()})
			b.Cleanup(a.Close)
			a.prefs.hideQuota(state == "off")
			accounts, _ := NewDemoStore().Quotas(context.Background(), core.QuotaKept)
			a.quota.accounts, a.quota.answered, a.quota.at, a.quota.open = quotaOrder(accounts), true, time.Now(), state == "panel"
			cfg := a.HistoryConfig(func() gfx.Rect { return gfx.Rect{Width: 256, Height: 700} })
			cfg.Width, cfg.Height = 600, 700
			sess, err := headless.Open(cfg, nil, headless.Options{Scale: 1})
			if err != nil {
				b.Fatal(err)
			}
			b.Cleanup(sess.Close)
			if err := sess.Rest(); err != nil {
				b.Fatal(err)
			}
			for b.Loop() {
				if err := sess.Frame(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
