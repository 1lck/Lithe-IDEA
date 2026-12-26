package ui

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"

	"alma-herdr/core"
	"alma-herdr/theme"
)

// rest moves the pointer to x, y and leaves it there for as long as a tip takes.
func rest(t *testing.T, sess *headless.Session, x, y float32) {
	t.Helper()
	if err := sess.Move(x, y); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err := sess.Advance(tipDelay / 2); err != nil {
			t.Fatal(err)
		}
	}
}

func rowBounds(t *testing.T, sess *headless.Session, label string) gfx.Rect {
	t.Helper()
	hit, ok := sess.Hit(label)
	if !ok {
		t.Fatalf("no %q", label)
	}
	return hit.Bounds
}

// The tip of a row is one line close under it, with what the row has no room for.
func TestATipOfARowIsOneLineUnderIt(t *testing.T) {
	store := NewDemoStore()
	const long = "Settings store in Go"
	at := slices.IndexFunc(store.sessions, func(s core.Session) bool { return s.Title == long })
	store.sessions[at].TurnTitle = ""
	a, sess := openTestSession(t, Options{Mode: theme.ModeLight, Backend: store})
	cwd := core.ShortCwd(store.sessions[at].Cwd)

	row := rowBounds(t, sess, long)
	rest(t, sess, row.X+40, row.Y+row.Height/2)
	if a.tip.text != cwd || !a.tip.shown || !sess.HasText(cwd) {
		t.Fatalf("tip = %+v, want %q", a.tip, cwd)
	}
	for _, label := range sess.Snapshot().Labels {
		if label.Value == cwd && (label.Bounds.Y < row.Y+row.Height || label.Bounds.Y > row.Y+row.Height+6 || label.Bounds.X > row.X+20) {
			t.Fatalf("the tip is at %v, the row at %v", label.Bounds, row)
		}
	}

	// A title that is cut is in the tip in full.
	store.mu.Lock()
	store.sessions[at].Title = long + ", with a title that no list is wide enough to show"
	title := store.sessions[at].Title
	store.mu.Unlock()
	a.wake()
	rest(t, sess, row.X+41, row.Y+row.Height/2)
	if want := title + " · " + cwd; a.tip.text != want || !sess.HasText(want) {
		t.Fatalf("tip = %q, want %q", a.tip.text, want)
	}

	// The marks in a row say what they are, and a press puts a tip away.
	shield := rowBounds(t, sess, title+": Auto mode")
	rest(t, sess, shield.X+shield.Width/2, shield.Y+shield.Height/2)
	if want := permTip(core.PermissionAuto); a.tip.text != want {
		t.Fatalf("tip of the shield = %q, want %q", a.tip.text, want)
	}
	if err := sess.Click(row.X+40, row.Y+row.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := sess.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	if a.tip.shown || a.ActiveSessionID() != store.sessions[at].ID {
		t.Fatalf("after a click: tip = %+v, open = %q", a.tip, a.ActiveSessionID())
	}
}

// A mark with a tip of its own is still part of its row.
func TestAClickOnAMarkOpensTheRow(t *testing.T) {
	a, sess := openTestSession(t, Options{Mode: theme.ModeLight})
	for _, label := range sess.Snapshot().Labels {
		if label.Value != "#212" {
			continue
		}
		x, y := label.Bounds.X+label.Bounds.Width/2, label.Bounds.Y+label.Bounds.Height/2
		rest(t, sess, x, y)
		if s, _ := a.Backend().Session("s-omp-hosts"); a.tip.text != "#212 "+s.PullRequest.Title {
			t.Fatalf("tip = %q", a.tip.text)
		}
		if err := errors.Join(sess.RightClick(x, y), sess.Rest()); err != nil || !hasHit(sess, "Archive") {
			t.Fatalf("a right click on a mark does not open the menu of its row: %v %q", err, sess.Texts())
		}
		if err := errors.Join(sess.Keys("escape"), sess.Rest(), sess.Click(x, y)); err != nil {
			t.Fatal(err)
		}
		if a.ActiveSessionID() != "s-omp-hosts" {
			t.Fatalf("open = %q", a.ActiveSessionID())
		}
		return
	}
	t.Fatal("no #212 in the list")
}
