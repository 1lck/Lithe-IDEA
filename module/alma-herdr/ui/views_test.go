package ui

import (
	"slices"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"

	"alma-herdr/core"
	"alma-herdr/theme"
)

func click(t *testing.T, sess *headless.Session, label string) {
	t.Helper()
	if err := sess.ClickLabel(label); err != nil {
		t.Fatalf("click %q: %v", label, err)
	}
	if err := sess.Rest(); err != nil {
		t.Fatal(err)
	}
}

// fields counts the message boxes in the window, which is how often the chat shows.
func fields(sess *headless.Session) int {
	n := 0
	for _, hit := range sess.Snapshot().Hits {
		if strings.HasPrefix(hit.Label, "Message ") && hit.Role == gfx.RoleTextField {
			n++
		}
	}
	return n
}

func TestTheChatMovesAndIsNeverThereTwice(t *testing.T) {
	a, sess := openTestSession(t, Options{})
	id := a.ActiveSessionID()
	ps := a.pane(id)
	ps.draft = "half a sentence"
	ps.folds["row"] = true
	if n := fields(sess); n != 1 {
		t.Fatalf("message boxes at the start = %d", n)
	}
	for _, step := range []struct {
		button string
		place  Place
	}{{"Move chat to the sidebar", PlaceSidebar}, {"Move chat to the editor", PlaceEditor}} {
		click(t, sess, step.button)
		if a.Place() != step.place {
			t.Fatalf("%s: place = %d", step.button, a.Place())
		}
		if n := fields(sess); n != 1 {
			t.Errorf("%s: message boxes = %d, want one", step.button, n)
		}
		if a.ActiveSessionID() != id || a.pane(id) != ps || ps.draft != "half a sentence" || !ps.folds["row"] {
			t.Errorf("%s: the conversation did not come along", step.button)
		}
	}
}

func TestTheHistoryHasItsOwnButton(t *testing.T) {
	_, sess := openTestSession(t, Options{})
	click(t, sess, "Hide conversations")
	if sess.HasText("Workspaces") || !sess.HasText("Do you want to proceed?") {
		t.Fatal("the button must hide the history and leave the chat")
	}
	click(t, sess, "Show conversations")
	if !sess.HasText("Workspaces") {
		t.Fatal("the button must bring the history back")
	}
}

func TestAClosedPageOpensFromTheHistory(t *testing.T) {
	a, sess := openTestSession(t, Options{})
	click(t, sess, "Close page")
	if n := fields(sess); n != 0 {
		t.Fatalf("message boxes after closing the page = %d", n)
	}
	click(t, sess, "Settings store in Go")
	if n := fields(sess); n != 1 || a.ChatTitle() != "Settings store in Go" {
		t.Fatalf("message boxes = %d, title = %q", n, a.ChatTitle())
	}
}

// editor is a Host with a window for each view, as a plugin has them.
type editor struct{ shown []Place }

func (e *editor) ShowChat(place Place) { e.shown = append(e.shown, place) }

// A window can ask for a title while only the newest conversation has been
// discovered. The last one the user opened may still be missing from the list.
func TestChatTitleWaitsForDiscovery(t *testing.T) {
	store := NewDemoStore()
	first, last := store.sessions[0], store.sessions[1]
	store.sessions = nil
	loading := true
	a := New(Options{Host: &editor{}, Backend: store, Title: "Alma", Notice: func() *Notice {
		if loading {
			return &Notice{Busy: true}
		}
		return nil
	}})
	t.Cleanup(a.Close)
	a.prefs.setLastOpen("", prefsKey(last))
	store.sessions = []core.Session{first}
	if title := a.ChatTitle(); title != "Alma" || a.ActiveSessionID() != "" {
		t.Errorf("title during discovery = %q, active session = %q", title, a.ActiveSessionID())
	}
	store.sessions = append(store.sessions, last)
	loading = false
	if title := a.ChatTitle(); title != last.DisplayTitle() || a.ActiveSessionID() != last.ID {
		t.Fatalf("restored %q (%s), want %q (%s)", title, a.ActiveSessionID(), last.DisplayTitle(), last.ID)
	}
}

func TestTheViewsWorkInWindowsOfAnEditor(t *testing.T) {
	host := &editor{}
	a := New(Options{Host: host})
	t.Cleanup(a.Close)
	// The views get a part of the window, below the editor's own title.
	open := func(config func(Area) app.Config, width float32) *headless.Session {
		cfg := config(func() gfx.Rect { return gfx.Rect{X: 10, Y: 30, Width: width - 20, Height: 560} })
		cfg.Width, cfg.Height = int(width), 600
		sess, err := headless.Open(cfg, nil, headless.Options{Scale: 1})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(sess.Close)
		return sess
	}
	history, chat := open(a.HistoryConfig, 280), open(a.ChatConfig, 400)

	if !history.HasText("Needs you") || fields(history) != 0 {
		t.Error("the history shows only the conversations")
	}
	if chat.HasText("Needs you") || fields(chat) != 1 {
		t.Error("the chat shows only the conversation")
	}
	for _, sess := range []*headless.Session{history, chat} {
		for _, hit := range sess.Snapshot().Hits {
			if strings.HasPrefix(hit.Label, "Theme") {
				t.Errorf("the theme is the editor's to choose, but there is %q", hit.Label)
			}
			if hit.Bounds.Width > 0 && hit.Bounds.Y < 30 && hit.Label != "" {
				t.Errorf("%q is outside the view's area: %+v", hit.Label, hit.Bounds)
			}
		}
	}

	click(t, history, "Settings store in Go")
	click(t, chat, "Move chat to the sidebar")
	if want := []Place{PlaceEditor, PlaceSidebar}; !slices.Equal(host.shown, want) {
		t.Errorf("the editor was asked for %v, want %v", host.shown, want)
	}
	if err := chat.Rest(); err != nil {
		t.Fatal(err)
	}
	if !chat.HasText("Settings store in Go") {
		t.Error("the chat must show what was picked in the history's window")
	}
}

func TestTheEditorsThemeReachesEveryView(t *testing.T) {
	a, sess := openTestSession(t, Options{})
	a.SetPalette(theme.FromHost(theme.Host{Dark: true, Colors: map[string]string{"ui.editor": "#112233"}}))
	if err := sess.Rest(); err != nil {
		t.Fatal(err)
	}
	if got := a.vivaTheme.Background; got != theme.Hex("#112233") {
		t.Errorf("background = %+v", got)
	}
}

func TestATerminalWiderThanItsPanelFollowsTheCursor(t *testing.T) {
	g := terminalGrid{room: gfx.Size{Width: 2*termPadX + 300}, cellW: 6}
	if pan := g.follow(0, 10); pan != 0 {
		t.Errorf("a cursor in sight moved the view to %v", pan)
	}
	if pan := g.follow(0, 79); pan != 180 {
		t.Errorf("a cursor in the last of 80 columns gives %v, want 180", pan)
	}
	if pan := g.follow(180, 2); pan != 0 {
		t.Errorf("back at the start of the line gives %v", pan)
	}
	if pan := g.clampPan(999, 80); pan != 180 {
		t.Errorf("the view left the terminal: %v", pan)
	}
}

func TestATerminalColorOfTheThemeIsLookedUpWhenPainted(t *testing.T) {
	look := theme.Dark().Terminal
	look.ANSI[2] = theme.Hex("#00aa00")
	fg, bg := resolveCellColors(core.TerminalCell{FG: core.EncodeCellANSI(2)}, look)
	if fg != theme.Hex("#00aa00") || bg != look.Background {
		t.Errorf("fg = %+v, bg = %+v", fg, bg)
	}
}
