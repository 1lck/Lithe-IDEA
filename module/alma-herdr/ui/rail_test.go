package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"alma-herdr/core"
	"alma-herdr/theme"
	"alma-herdr/transcript"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

// pagedBackend reads a conversation back ten items at a time.
type pagedBackend struct {
	*scriptedBackend
	beforeLoad func()
}

func (b pagedBackend) LoadOlder(string, int, int) core.ChatPage {
	if b.beforeLoad != nil {
		b.beforeLoad()
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.loaded = max(0, b.loaded-10)
	return core.ChatPage{}
}

func (b pagedBackend) Turns(string) []core.ChatTurn { return transcript.AddTurns(nil, b.items) }

func openPaged(t testing.TB, messages, loaded int) (*App, pagedBackend, *headless.Session) {
	t.Helper()
	b := pagedBackend{scriptedBackend: &scriptedBackend{DemoStore: NewDemoStore(), loaded: messages - loaded,
		session: core.Session{ID: "s1", WorkspaceID: "ws", Title: "A conversation", Agent: core.AgentClaude, Status: core.StatusIdle, Attached: true}}}
	for i := range messages {
		it := message(i)
		it.Text += strings.Repeat(" and more of it", 10+i%7*8)
		b.items = append(b.items, it)
	}
	a := New(Options{Backend: b, Mode: theme.ModeLight})
	t.Cleanup(a.Close)
	sess, err := headless.Open(a.Config(), nil, headless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sess.Close)
	return a, b, sess
}

// railMarks are the names of the marks that are in the window.
func railMarks(sess *headless.Session) (names []string) {
	for _, hit := range sess.Snapshot().Hits {
		if hit.Role == gfx.RoleButton && strings.HasPrefix(hit.Label, "message-") {
			names = append(names, hit.Label[:len("message-000")])
		}
	}
	return names
}

func markOf(t *testing.T, sess *headless.Session, name string) gfx.Rect {
	t.Helper()
	for _, hit := range sess.Snapshot().Hits {
		if strings.HasPrefix(hit.Label, name) {
			return hit.Bounds
		}
	}
	t.Fatalf("no mark %q among %q", name, railMarks(sess))
	return gfx.Rect{}
}

func TestJoinTurns(t *testing.T) {
	turns := func(ids ...string) (out []core.ChatTurn) {
		for _, id := range ids {
			out = append(out, core.ChatTurn{ID: id})
		}
		return out
	}
	for _, c := range []struct {
		name       string
		all, shown []core.ChatTurn
		lead       bool
		want       string
		read       int
		known      bool
	}{
		{"nothing older is known", nil, turns("c", "d"), false, "c d", 0, false},
		{"after the older ones", turns("a", "b", "c", "d"), turns("c", "d"), false, "a b c d", 2, true},
		{"with one that is newer", turns("a", "b", "c"), turns("c", "d"), false, "a b c d", 2, true},
		{"amid a turn", turns("a", "b", "c", "d"), turns("reply", "c", "d"), true, "a b c d", 2, true},
		{"a turn longer than what is shown", turns("a", "b"), turns("reply"), true, "a b", 2, false},
		{"what came before any message", turns("reply", "b"), turns("reply", "b"), true, "reply b", 0, true},
		{"only the steps of a turn", turns("a", "b"), nil, false, "a b", 2, true},
		{"another conversation", turns("x", "y"), turns("c", "d"), false, "c d", 0, false},
	} {
		got, read, known := joinTurns(c.all, c.shown, c.lead)
		var ids []string
		for _, turn := range got {
			ids = append(ids, turn.ID)
		}
		if strings.Join(ids, " ") != c.want || read != c.read || known != c.known {
			t.Errorf("%s: %q from %d (known %v), want %q from %d", c.name, ids, read, known, c.want, c.read)
		}
	}
}

func TestPlainWords(t *testing.T) {
	const text = "## Done\n\n- the **retry** loop of `my_client.go` [here](x.go)\n1. first\n> quoted\n```go\nfunc main() {}\n```\nrest ```sh\ncut"
	if got, want := plainWords(text), "Done the retry loop of my_client.go here first quoted rest cut"; got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if got, want := plainWords("a | b\n\n| Is | Was |\n| :-- | --- |\n| new | old |\n---\nend"), "a | b Is Was new old end"; got != want {
		t.Errorf("a table: got  %q\nwant %q", got, want)
	}
	if got := plainWords(strings.Repeat("长", 500)); len([]rune(got)) != 401 {
		t.Errorf("%d characters are kept", len([]rune(got)))
	}
}

// The last page can be loaded before the UI receives the jump request.
// Wait for the chat to display the turn, then check it stays there after settling.
func awaitTurnAtTop(t *testing.T, sess *headless.Session, ps *paneState, text string) {
	t.Helper()
	await(t, sess, text, func() bool {
		y := labelY(sess, text)
		return ps.rail.going == "" && !ps.rail.glides && y >= theme.HeaderHeight && y <= theme.HeaderHeight+60
	})
	settle(t, sess)
	if at := labelY(sess, text); at < theme.HeaderHeight || at > theme.HeaderHeight+60 {
		t.Fatalf("%s is at %v, not at the top", text, at)
	}
}

func TestTheRailGoesToTurns(t *testing.T) {
	a, b, sess := openPaged(t, 60, 20)
	settle(t, sess)
	// There is a mark for every turn, also for those that are not read yet.
	await(t, sess, "all the turns", func() bool { return len(railMarks(sess)) == 30 })
	ps := a.pane("s1")
	if got := ps.rail.current(ps); got != 29 {
		t.Fatalf("at the end of the chat, turn %d is in view", got)
	}

	click(t, sess, "message-044")
	settle(t, sess)
	if at := labelY(sess, "message-044"); at < theme.HeaderHeight || at > theme.HeaderHeight+60 {
		t.Fatalf("message-044 is at %v, not at the top", at)
	}
	if ps.scrollToEnd || ps.rail.current(ps) != 22 {
		t.Fatalf("turn %d is in view, and following: %v", ps.rail.current(ps), ps.scrollToEnd)
	}

	// One that is not read yet is read back to.
	click(t, sess, "message-006")
	awaitTurnAtTop(t, sess, ps, "message-006")
	if b.ChatPage("s1", 0).HasOlder {
		t.Fatal("older messages were not read")
	}
	if n := len(railMarks(sess)); n != 30 || ps.rail.read != 0 {
		t.Fatalf("%d marks, read from turn %d", n, ps.rail.read)
	}

	// The way back to the end leaves the turn, and what was read for it.
	ps.chatLimit = 5000
	click(t, sess, "Scroll to bottom")
	settle(t, sess)
	if got := ps.rail.current(ps); got != 29 || ps.chatLimit != recentItems || !ps.scrollToEnd {
		t.Fatalf("back at the end, turn %d is in view of %d items, and following: %v", got, ps.chatLimit, ps.scrollToEnd)
	}

	// Scrolling takes over from there.
	click(t, sess, "message-044")
	if err := sess.Scroll(gfx.ScrollEvent{X: 700, Y: 300, DeltaY: -1e6, Precise: true}); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	if got := ps.rail.current(ps); got != 0 || ps.rail.pin != "" {
		t.Fatalf("at the start, turn %d is in view (pin %q)", got, ps.rail.pin)
	}
}

// labelY is where text is drawn first in the chat, not in the card of the rail.
func labelY(sess *headless.Session, text string) float32 {
	for _, run := range sess.Snapshot().Labels {
		if strings.HasPrefix(run.Value, text) && run.Bounds.X > 300 && run.Weight < gfx.WeightSemibold {
			return run.Bounds.Y
		}
	}
	return -1
}

// TestATurnFromTheEnd reads back while the chat still follows its end, and where
// the newest items are nothing but the steps of a turn.
func TestATurnFromTheEnd(t *testing.T) {
	for _, steps := range []int{0, 100} {
		t.Run(fmt.Sprintf("steps-%d", steps), func(t *testing.T) {
			gate, release := context.WithTimeout(t.Context(), 10*time.Second)
			defer release()
			var loading atomic.Bool
			b := pagedBackend{beforeLoad: func() {
				loading.Store(true)
				<-gate.Done()
			}, scriptedBackend: &scriptedBackend{DemoStore: NewDemoStore(),
				session: core.Session{ID: "s1", WorkspaceID: "ws", Title: "A conversation", Agent: core.AgentCodex, Status: core.StatusIdle, Attached: true}}}
			for i := range 40 {
				b.items = append(b.items, message(i))
			}
			for i := range steps {
				b.items = append(b.items, core.ChatItem{ID: fmt.Sprint("step", i), Kind: core.ItemTool, Tool: &core.ToolCall{Name: "Read"}})
			}
			b.loaded = len(b.items) - 20
			a := New(Options{Backend: b, Mode: theme.ModeLight})
			t.Cleanup(a.Close)
			sess, err := headless.Open(a.Config(), nil, headless.Options{Scale: 1})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(sess.Close)
			settle(t, sess)
			await(t, sess, "all the turns", func() bool { return len(railMarks(sess)) == 20 })
			if err := sess.ClickLabel("message-006"); err != nil {
				t.Fatal(err)
			}
			await(t, sess, "loading earlier messages", loading.Load)
			for range 5 { // the chat is drawn while it reads
				if err := sess.Frame(); err != nil {
					t.Fatal(err)
				}
			}
			if gate.Err() != nil {
				t.Fatal("the page load stopped waiting before the chat was redrawn")
			}
			release()
			ps := a.pane("s1")
			awaitTurnAtTop(t, sess, ps, "message-006")
		})
	}
}

func TestTheRailShowsWhatATurnIsAbout(t *testing.T) {
	a, _, sess := openPaged(t, 20, 20)
	settle(t, sess)
	mark := markOf(t, sess, "message-004")
	if err := sess.Move(mark.X+mark.Width/2, mark.Y+mark.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := sess.Rest(); err != nil {
		t.Fatal(err)
	}
	// The card has the reply below the message, and stays while the pointer goes to it.
	card := func() bool {
		var message, reply bool
		for _, run := range sess.Snapshot().Labels {
			in := run.Bounds.X > mark.X-railCard-10 && run.Bounds.X < mark.X
			message = message || in && strings.HasPrefix(run.Value, "message-004") && run.Weight == gfx.WeightSemibold
			reply = reply || in && strings.HasPrefix(run.Value, "message-005")
		}
		return message && reply
	}
	if !card() {
		t.Fatalf("no card; texts=%q", sess.Texts())
	}
	if err := sess.Move(mark.X-60, mark.Y); err != nil {
		t.Fatal(err)
	}
	if err := sess.Rest(); err != nil {
		t.Fatal(err)
	}
	if !card() {
		ps := a.pane("s1")
		t.Fatalf("the card is gone under the pointer: mark %v at %d open %v card %v bounds %v", mark, ps.rail.at, ps.rail.open, ps.rail.card, ps.rail.bounds)
	}
	if err := sess.Move(400, 700); err != nil {
		t.Fatal(err)
	}
	await(t, sess, "the card to go", func() bool { return !card() })
}

func TestALongRailScrolls(t *testing.T) {
	a, _, sess := openPaged(t, 400, 40)
	settle(t, sess)
	await(t, sess, "the last marks", func() bool { return slices.Contains(railMarks(sess), "message-398") })
	if n := len(railMarks(sess)); n < 50 || n > 100 {
		t.Fatalf("%d of 200 marks are in the window", n)
	}
	mark := markOf(t, sess, "message-398")
	if err := sess.Move(mark.X+5, mark.Y-50); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	if err := sess.Scroll(gfx.ScrollEvent{X: mark.X + 5, Y: mark.Y - 50, DeltaY: -1e5, Precise: true}); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	if !slices.Contains(railMarks(sess), "message-000") {
		t.Fatalf("the first mark is out of sight: %q", railMarks(sess))
	}
	if ps := a.pane("s1"); !ps.scrollToEnd {
		t.Fatal("the wheel over the rail scrolled the chat")
	}
}

func TestShortAndNarrowChatsHaveNoRail(t *testing.T) {
	_, _, sess := openPaged(t, 5, 5)
	settle(t, sess)
	if marks := railMarks(sess); len(marks) > 0 {
		t.Fatalf("five messages have the marks %q", marks)
	}
}

func BenchmarkLongChat(b *testing.B) {
	for _, n := range []int{80, 800, 4000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			a, _, sess := openPaged(b, n, n)
			a.pane("s1").chatLimit = n
			for range 5 {
				if err := sess.Frame(); err != nil {
					b.Fatal(err)
				}
			}
			for b.Loop() {
				if err := sess.Frame(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
