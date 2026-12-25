package quota

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"alma-herdr/core"
)

func write(t *testing.T, path, body string, at time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

// limits is a line of a Codex record.
func limits(at time.Time, id string, five, week float64, reset time.Time) string {
	b, _ := json.Marshal(map[string]any{"timestamp": at.UTC().Format(time.RFC3339Nano), "type": "event_msg", "payload": map[string]any{
		"type": "token_count", "rate_limits": map[string]any{
			"limit_id": id, "plan_type": "pro", "credits": nil,
			"primary":   map[string]any{"used_percent": five, "window_minutes": 300, "resets_at": reset.Unix()},
			"secondary": map[string]any{"used_percent": week, "window_minutes": 10080, "resets_at": reset.Add(72 * time.Hour).Unix()},
		}}})
	return string(b) + "\n"
}

func meta(provider string) string {
	return `{"timestamp":"2026-12-25T10:00:00Z","type":"session_meta","payload":{"id":"x","model_provider":"` + provider + `"}}` + "\n"
}

func session(home string, at time.Time, name string) string {
	return filepath.Join(home, "sessions", at.Format("2006"), at.Format("01"), at.Format("02"), "rollout-"+name+".jsonl")
}

func read(t *testing.T, src source) []account {
	t.Helper()
	got, ok := src.read(context.Background(), false)
	if !ok {
		t.Fatalf("%s gives no answer", src.name)
	}
	return got
}

// serve has the accounts of the sources as they are at now.
func serve(now time.Time, sources ...source) []core.QuotaAccount {
	s := &Service{now: func() time.Time { return now }, sources: sources}
	got, _ := s.Accounts(context.Background(), false)
	return got
}

func fixed(name string, accounts ...account) source {
	return source{name: name, every: time.Hour, read: func(context.Context, bool) ([]account, bool) { return accounts, true }}
}

func TestCodexReadsItsNewestRecord(t *testing.T) {
	home, now := t.TempDir(), time.Now()
	reset := now.Add(2 * time.Hour).Truncate(time.Second)
	old := now.Add(-30 * time.Hour)
	write(t, session(home, old, "a"), meta("openai")+limits(old, "codex", 90, 90, reset), old)
	// The last word of the newest record with the ChatGPT login counts, and not the
	// allowance of another model after it.
	at := now.Add(-time.Minute)
	write(t, session(home, at, "b"), meta("openai")+limits(at.Add(-time.Hour), "codex", 5, 6, reset)+limits(at, "codex", 12.5, 38, reset)+
		limits(at, "codex_spark", 99, 99, reset)+`{"type":"response_item","payload":{"text":"\"rate_limits\" in words"}}`+"\n", at)
	// Newer still, but through another provider, and one that says none.
	write(t, session(home, now, "c"), meta("custom")+limits(now, "", 77, 77, reset), now)
	write(t, session(home, now, "d"), meta("openai")+`{"payload":{"rate_limits":{"limit_id":"codex","primary":null,"secondary":null}}}`+"\n", now)

	got := serve(now, codexSource([]string{home, t.TempDir()}))
	if len(got) != 1 || got[0].Plan != "pro" || !got[0].AsOf.IsZero() || len(got[0].Windows) != 2 {
		t.Fatalf("%+v", got)
	}
	if w := got[0].Windows[0]; w.Name != "5 hours" || w.Used != 12.5 || !w.ResetsAt.Equal(reset) {
		t.Errorf("five hours: %+v", w)
	}
	if w := got[0].Windows[1]; w.Name != "7 days" || w.Used != 38 {
		t.Errorf("the week: %+v", w)
	}
}

// A record can be gigabytes: only its end is read, wherever that falls.
func TestCodexReadsOnlyTheEnd(t *testing.T) {
	home, now := t.TempDir(), time.Now()
	at := now.Add(-3 * time.Hour)
	body := meta("openai") + strings.Repeat(`{"type":"response_item","payload":{"text":"`+strings.Repeat("x", 1000)+`"}}`+"\n", 600) +
		limits(at, "codex", 41, 42, now.Add(time.Hour))
	write(t, session(home, at, "big"), body, at)
	got := serve(now, codexSource([]string{home}))
	if len(got) != 1 || got[0].Windows[0].Used != 41 {
		t.Fatalf("%+v", got)
	}
	if !got[0].AsOf.Equal(at) {
		t.Errorf("figures of three hours ago are dated %v", got[0].AsOf)
	}
}

func TestCodexHomesWithOneLogin(t *testing.T) {
	one, two, other, now := t.TempDir(), t.TempDir(), t.TempDir(), time.Now()
	reset := now.Add(2 * time.Hour)
	write(t, session(one, now, "a"), meta("openai")+limits(now, "codex", 10, 10, reset), now.Add(-time.Hour))
	write(t, session(two, now, "b"), meta("openai")+limits(now, "codex", 20, 20, reset.Add(time.Second)), now)
	write(t, session(other, now, "c"), meta("openai")+limits(now, "codex", 30, 30, reset.Add(-time.Hour)), now)
	got := read(t, codexSource([]string{one, two, other}))
	if len(got) != 2 || got[0].Windows[0].Used+got[1].Windows[0].Used != 50 {
		t.Fatalf("%+v", got)
	}
}

func TestClaudeNotes(t *testing.T) {
	path, now := filepath.Join(t.TempDir(), ".claude.json"), time.Now()
	src := claudeSource(path)
	if got := read(t, src); got != nil {
		t.Fatalf("without Claude Code: %+v", got)
	}
	write(t, path, `{"numStartups":3}`, now)
	if got := read(t, src); got != nil {
		t.Fatalf("signed out: %+v", got)
	}
	note := func(at time.Time) string {
		return fmt.Sprintf(`{"oauthAccount":{"emailAddress":"me@example.com"},"cachedUsageUtilization":{"fetchedAtMs":%d,"utilization":{
			"five_hour":{"utilization":44,"resets_at":%q},"seven_day":{"utilization":61,"resets_at":%q},"seven_day_opus":null,"limits":[1]}}}`,
			at.UnixMilli(), at.Add(2*time.Hour).Format(time.RFC3339Nano), at.Add(100*time.Hour).Format(time.RFC3339Nano))
	}
	write(t, path, note(now), now)
	got := serve(now, src)
	if len(got) != 1 || len(got[0].Windows) != 2 || got[0].Windows[0].Used != 44 || got[0].Account != "me@example.com" || !got[0].AsOf.IsZero() {
		t.Fatalf("a fresh note: %+v", got)
	}
	// Claude Code does not note what it is used for afterwards: the five hours that
	// are over may have been followed by others.
	got = serve(now.Add(30*time.Hour), src)
	if len(got) != 1 || len(got[0].Windows) != 1 || got[0].Windows[0].Name != "7 days" || got[0].AsOf.IsZero() {
		t.Fatalf("a note of yesterday: %+v", got)
	}
	if got = serve(now.Add(200*time.Hour), src); got != nil {
		t.Fatalf("a note that says nothing any more: %+v", got)
	}
	write(t, path, `{"oauthAccount":{`, now)
	if _, ok := src.read(context.Background(), false); ok {
		t.Error("a file half written counts as an answer")
	}
	if src.due(now.Add(time.Minute)) || !src.due(now.Add(-time.Minute)) {
		t.Error("the file is not read when it changed")
	}
}

func TestAgy(t *testing.T) {
	dir, ran, said := t.TempDir(), 0, "Gemini Models\tWeekly Limit Remaining\t67%\t2099-01-01T04:51:40Z\n"+
		"Gemini Models\tFive Hour Limit Remaining\t93.5%\t2098-12-25T23:55:21Z\n"+
		"Claude and GPT models\tFive Hour Limit Remaining\tdisabled\t\nsigned in\n"
	src := agySource(dir, func() (string, error) { ran++; return said, nil })
	if got := read(t, src); got != nil || ran != 0 {
		t.Fatalf("never used: %+v, asked %d", got, ran)
	}
	write(t, filepath.Join(dir, "conversations", "one.db"), "x", time.Now())
	got := read(t, src)
	if len(got) != 1 || len(got[0].Windows) != 2 {
		t.Fatalf("%+v", got)
	}
	want := core.QuotaWindow{Name: "7 days", Group: "Gemini", Used: 33, ResetsAt: time.Date(2099, 1, 1, 4, 51, 40, 0, time.UTC)}
	if w := got[0].Windows[0]; w != want {
		t.Errorf("%+v, want %+v", w, want)
	}
	if w := got[0].Windows[1]; w.Name != "5 hours" || w.Used != 6.5 {
		t.Errorf("%+v", w)
	}
	said = "not signed in"
	if _, ok := src.read(context.Background(), false); ok {
		t.Error("a run without figures counts as an answer")
	}
}

func TestMagpie(t *testing.T) {
	var asked []string
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.Path)
		w.WriteHeader(status)
		fmt.Fprint(w, `{"object":"list","data":[
			{"provider":"claude","icon":"claude-color","name":"Claude Code","user":"me@example.com","alias":"Work","plan":"Max","windows":[{"name":"5 hours","used":72,"resetsAt":"2099-01-01T00:00:00Z"}]},
			{"provider":"agy-tui","name":"Antigravity","asOf":"2026-12-20T00:00:00Z","windows":[
				{"name":"Gemini Carbon","used":1,"family":"Gemini","pool":"Gemini"},{"name":"7 days","used":2,"pool":"Gemini"},{"name":"Other","used":130,"family":"Other","pool":"Other"}]},
			{"provider":"deepseek","balance":" $7.00 ","windows":null},
			{"provider":7},
			{"provider":"deepseek","balance":"$8.00"},
			{"provider":"words","name":"Words","windows":[{"name":"Page","text":"open"}]}]}`)
	}))
	defer srv.Close()
	src := magpieSource(srv.URL)
	got := serve(time.Now(), src)
	if len(got) != 4 || got[2].ID == got[3].ID {
		t.Fatalf("%+v", got)
	}
	if a := got[0]; a.Account != "Work" || a.Plan != "Max" || a.Windows[0].Used != 72 || a.Windows[0].ResetsAt.IsZero() || strings.Contains(a.ID, "Work") {
		t.Errorf("%+v", a)
	}
	// The window of the group stands for those of its models.
	if a := got[1]; a.AsOf.IsZero() || len(a.Windows) != 2 || a.Windows[0].Group != "Gemini" || a.Windows[0].Name != "7 days" || a.Windows[1].Used != 100 || a.Windows[1].Group != "" {
		t.Errorf("%+v", a)
	}
	if a := got[2]; a.Name != "deepseek" || a.Balance != "$7.00" {
		t.Errorf("%+v", a)
	}
	src.read(context.Background(), true)
	if want := "GET /v1/magpie/quotas/cards POST /v1/magpie/quotas/refresh"; strings.Join(asked, " ") != want {
		t.Errorf("asked %q", asked)
	}
	status = http.StatusNotFound
	if _, ok := src.read(context.Background(), false); ok {
		t.Error("a Magpie without the page counts as an answer")
	}
	srv.Close()
	if _, ok := src.read(context.Background(), false); ok {
		t.Error("no Magpie counts as an answer")
	}
}

func TestOneLoginIsToldOnce(t *testing.T) {
	now := time.Now()
	reset := now.Add(time.Hour)
	own := func(provider, login string, used float64, reset time.Time) account {
		return account{own: true, logins: said(login), QuotaAccount: core.QuotaAccount{Provider: provider, Name: "own " + provider, Account: login,
			Windows: []core.QuotaWindow{{Name: "7 days", Used: used, ResetsAt: reset}}}}
	}
	told := func(a account, asOf time.Time) account {
		a.own, a.Name, a.AsOf = false, "told "+a.Provider, asOf
		return a
	}
	got := serve(now, fixed("own", own("claude", "Me@example.com", 1, time.Time{}), own("codex", "", 2, reset), own("agy", "", 3, reset)),
		fixed("gateway",
			told(own("claude", "me@example.com", 4, time.Time{}), time.Time{}),
			told(own("codex", "work", 5, reset.Add(20*time.Second)), time.Time{}),
			// The same login, but as it was yesterday, and another one.
			told(own("agy-tui", "me@example.com", 6, reset), now.Add(-24*time.Hour)),
			told(own("agy-tui", "else@example.com", 7, reset.Add(time.Hour)), time.Time{})))
	var names []string
	for _, a := range got {
		names = append(names, fmt.Sprint(a.Name, " ", a.Windows[0].Used))
	}
	if want := "own agy 3, told claude 4, told codex 5, told agy-tui 7"; strings.Join(names, ", ") != want {
		t.Fatalf("%q\nwant %q", strings.Join(names, ", "), want)
	}
}

func TestReadsBehindTheAnswer(t *testing.T) {
	now := time.Now()
	hold, reads, fail := make(chan struct{}), 0, false
	reset := now.Add(10 * time.Minute)
	s := &Service{now: func() time.Time { return now }, sources: []source{{name: "codex", every: time.Minute, read: func(context.Context, bool) ([]account, bool) {
		<-hold
		reads++
		return []account{{QuotaAccount: core.QuotaAccount{Windows: []core.QuotaWindow{{Name: "5 hours", Used: float64(reads), ResetsAt: reset}}}}}, !fail
	}}}}
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if got, pending := s.Accounts(gone, false); len(got) != 0 || !pending {
		t.Fatalf("a slow read holds the answer: %+v %v", got, pending)
	}
	close(hold)
	used := func() float64 {
		t.Helper()
		got, pending := s.Accounts(context.Background(), false)
		if len(got) != 1 || pending {
			t.Fatalf("%+v, pending %v", got, pending)
		}
		return got[0].Windows[0].Used
	}
	if u := used(); u != 1 {
		t.Fatalf("used %v: the read under way was not waited for", u)
	}
	now = now.Add(30 * time.Second)
	if u := used(); u != 1 {
		t.Fatalf("read again within the minute (%v)", u)
	}
	now = now.Add(time.Minute)
	if u := used(); u != 2 {
		t.Fatalf("not read again after the minute (%v)", u)
	}
	// Past its reset a window is whole again, whatever was read last.
	fail = true
	now = now.Add(20 * time.Minute)
	got, _ := s.Accounts(context.Background(), false)
	if w := got[0].Windows[0]; w.Used != 0 || !w.ResetsAt.IsZero() {
		t.Errorf("after the reset: %+v", w)
	}
	if got[0].AsOf.IsZero() {
		t.Error("figures from before the reads failed are not dated")
	}
}

// Another home than the user's is not told of with what the programs of this
// computer say.
func TestAnotherHome(t *testing.T) {
	s := Of(t.TempDir())
	for _, src := range s.sources {
		if src.name == "agy" || src.name == "magpie" {
			t.Errorf("%s is asked", src.name)
		}
	}
	if got, pending := s.Accounts(context.Background(), false); got != nil || pending {
		t.Errorf("%+v %v", got, pending)
	}
}
