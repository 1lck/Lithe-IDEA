package ui

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
	"alma-herdr/transcript"
)

// The rail at the right of a chat has a mark for each turn of the conversation.
// The one in view is darker, a card shows what a turn is about, and a click goes
// to it. As in Alma's hdc_timeline.go and chatview_list.go.
const (
	railMinMark = 10 // the marks are as long as the turns, between these
	railMaxMark = 22
	railTrack   = 26
	railSpacing = 7
	railDense   = 4 // closer than this the marks scroll instead
	railHeight  = 320
	railFade    = 16
	railClose   = 140 * time.Millisecond // the card stays for as long, to be crossed to
	railGlide   = 240 * time.Millisecond
	railCard    = 260
	railPages   = 40 // how far back a click reads for its turn
	railAfter   = 5  // messages, before there is a rail; a turn counts for two
	railAbove   = 13 // left over a message that was gone to
)

// railState is the rail of one chat.
type railState struct {
	older []core.ChatTurn // the whole conversation's, once asked for
	asked string          // what was shown when they were
	built bool            // turns is made, and shown decided
	shown bool
	turns []railTurn
	of    uint64 // the items the turns are made of, see paneState.blocksOf
	from  int    // how many of older they are made of
	read  int    // the first turn whose message is among the items
	lead  bool   // the items begin amid a turn

	marks  []railMark         // the messages that are declared
	tops   map[string]float32 // where they were last painted, in the content
	at     int                // the turn the pointer is on, or was last
	open   bool
	leftAt time.Duration
	scroll float32 // of the marks; negative until they are placed
	most   float32
	bounds gfx.Rect
	card   float32 // its height, as last painted

	pin    string // the turn that was gone to, until the reader scrolls
	going  string // the same until it is known where its message is
	tries  int
	glides bool
	since  time.Duration
	start  float32
	end    float32
}

type railTurn struct {
	core.ChatTurn
	mark float32
}

// railMark is the message of a turn.
type railMark struct {
	id  string
	box ui.Box
}

// letGo ends what the rail does by itself: the reader scrolls.
func (r *railState) letGo() { r.pin, r.going, r.glides = "", "", false }

func (r *railState) index(id string) int {
	return slices.IndexFunc(r.turns, func(t railTurn) bool { return t.ID == id })
}

// joinTurns puts the turns that are shown after those of all before them, and
// gives the first whose message is shown. lead says that the first one shown
// begins amid a turn.
func joinTurns(all, shown []core.ChatTurn, lead bool) (turns []core.ChatTurn, read int, known bool) {
	if len(shown) == 0 {
		return all, len(all), len(all) > 0 // all that is shown are the steps of a turn
	}
	find := func(id string) int { return slices.IndexFunc(all, func(t core.ChatTurn) bool { return t.ID == id }) }
	if at := find(shown[0].ID); at >= 0 {
		return append(slices.Clone(all[:at]), shown...), at, true
	}
	if lead && len(shown) > 1 {
		if at := find(shown[1].ID); at > 0 {
			return append(slices.Clone(all[:at]), shown[1:]...), at, true
		}
	}
	if lead && len(shown) == 1 && len(all) > 0 {
		return all, len(all), false // a turn longer than what is shown: the last
	}
	return shown, 0, false
}

// buildRail brings the turns up to date with the items shown, and reports whether
// there is a rail: where there is room, and enough to go through.
func (a *App) buildRail(ps *paneState, sess core.Session, page core.ChatPage) bool {
	r := &ps.rail
	if a.narrow() {
		return false
	}
	if r.built && r.of == ps.blocksOf && r.from == len(r.older) {
		return r.shown
	}
	r.built, r.of, r.from = true, ps.blocksOf, len(r.older)
	shown := transcript.AddTurns(nil, page.Items)
	messages := 0
	r.lead = false
	for _, it := range page.Items {
		if !it.Queued && (it.Kind == core.ItemUser || it.Kind == core.ItemAssistant) {
			r.lead = r.lead || messages == 0 && it.Kind == core.ItemAssistant
			messages++
		}
	}
	turns, read, known := joinTurns(r.older, shown, r.lead)
	r.read = read
	r.shown = len(turns) > 1 && messages+2*read > railAfter
	r.turns = make([]railTurn, len(turns))
	shortest, longest := 0, 1
	for i, t := range turns {
		if i == 0 || t.Length < shortest {
			shortest = t.Length
		}
		longest = max(longest, t.Length)
	}
	for i, t := range turns {
		mark := float32(railMinMark+railMaxMark) / 2
		if longest > shortest {
			mark = railMinMark + float32(t.Length-shortest)/float32(longest-shortest)*(railMaxMark-railMinMark)
		}
		r.turns[i] = railTurn{ChatTurn: t, mark: mark}
	}

	lister, ok := a.backend.(interface {
		Turns(sessionID string) []core.ChatTurn
	})
	asked := "steps"
	if len(shown) > 0 {
		asked = shown[0].ID
	}
	if ok && !known && page.HasOlder && r.asked != asked {
		r.asked = asked
		var all []core.ChatTurn
		a.background(func(context.Context) error { all = lister.Turns(sess.ID); return nil }, func(error) {
			if len(all) > 0 {
				r.older, r.built = all, false
			}
		})
	}
	return r.shown
}

// goToTurn scrolls to the message of turn i, and reads back to it first when it
// is not among the items.
func (a *App) goToTurn(ps *paneState, sess core.Session, i int) {
	r := &ps.rail
	if i < 0 || i >= len(r.turns) {
		return
	}
	id := r.turns[i].ID
	r.letGo()
	r.pin = id
	ps.scrollToEnd, ps.revealY = false, 0
	if i >= r.read {
		r.going, r.tries = id, 0
		return
	}
	need := 0
	a.background(func(ctx context.Context) error {
		for range railPages {
			page := a.backend.ChatPage(sess.ID, 0)
			if at := slices.IndexFunc(page.Items, func(it core.ChatItem) bool { return it.ID == id }); at >= 0 {
				need = len(page.Items) - at
				return nil
			}
			if !page.HasOlder || ctx.Err() != nil {
				break
			}
			a.backend.LoadOlder(sess.ID, 0, 200)
		}
		return nil
	}, func(error) {
		if r.pin != id {
			return // the reader went on
		}
		if need == 0 {
			r.pin = ""
			return
		}
		if need >= ps.chatLimit {
			ps.chatLimit = need + 10
			ps.anchorHeight = ps.scroller.ContentHeight()
			ps.settleFrames = 3
		}
		r.going, r.tries = id, 0
	})
}

// glide moves the view to where a click on the rail goes. end is as far as it can.
func (r *railState) glide(ps *paneState, end float32) {
	canvas := ui.Canvas()
	if r.going != "" {
		at, laid := r.tops[r.going]
		top := r.lead && r.read == 0 && r.index(r.going) == 0
		if !laid && !top || ps.anchorHeight > 0 {
			if r.tries++; r.tries > 60 {
				r.letGo()
			}
			canvas.RequestFrame()
			return
		}
		r.going, r.glides, r.since = "", true, canvas.Now()
		r.start, r.end = max(0, min(ps.scroller.Offset, end)), 0
		if !top {
			r.end = max(0, min(at-railAbove, end))
		}
	}
	if !r.glides {
		return
	}
	t := min(1, float32(canvas.Now()-r.since)/float32(railGlide))
	if canvas.ReduceMotion() {
		t = 1
	}
	ps.scroller.Offset = gfx.Lerp(r.start, r.end, t*t*(3-2*t))
	if t < 1 {
		canvas.RequestFrame()
		return
	}
	r.glides = false
	ps.scrollToEnd = r.end >= end-1
}

// current is the turn in view: the last at the end, the first at the start, and
// otherwise the one a quarter of the way down.
func (r *railState) current(ps *paneState) int {
	if at := r.index(r.pin); r.pin != "" && at >= 0 {
		return at
	}
	last := len(r.turns) - 1
	if ps.scrollToEnd || !ps.scroller.CanLater() {
		return last
	}
	at := r.read
	if r.lead {
		at-- // the turn that the items begin in
	}
	if ps.scroller.Offset > 4 {
		line := ps.scroller.Offset + ps.scroller.ViewportHeight()/4
		for i := max(0, r.read); i <= last; i++ {
			if y, laid := r.tops[r.turns[i].ID]; laid && y > line {
				break
			} else if laid {
				at = i
			}
		}
	}
	return max(0, min(last, at))
}

// renderRail draws the rail over the end of the chat; right is how far from its
// edge.
func (a *App) renderRail(p theme.Palette, ps *paneState, sess core.Session, right float32) {
	r, canvas := &ps.rail, ui.Canvas()
	view := ps.scroller.ViewportHeight()
	if view <= 0 {
		canvas.RequestFrame()
		return
	}
	const above, below = 16, 12
	room := view - above - below
	most := max(0, min(railHeight, room-24))
	n := float32(len(r.turns) - 1)
	spacing, total := float32(railSpacing), n*railSpacing
	r.most = 0
	if total > most {
		if spacing, total = most/n, most; spacing < railDense {
			spacing = railDense
			r.most = n*railDense - total
		}
	}
	height := total + 8
	if height+16 > room {
		r.open = false
		return
	}
	current := r.current(ps)
	r.follow(current, spacing, total)
	top := above + (room-height)/2
	inside, shown := false, false // the pointer is on a mark, the one of the card is drawn

	ui.Key("rail")
	track := ui.Container().Absolute().Right(right).Top(top).Size(railTrack, height).HitWith(ui.ID(), "", gfx.HitOptions{Presentational: true})
	track.Draw(func(d *ui.DrawContext) {
		r.bounds = d.Rect
		// Where the messages are is known now that they are laid out.
		start := ps.scroller.SettledOffset() - ps.scroller.Geometry().Viewport.Y
		if r.tops == nil {
			r.tops = map[string]float32{}
		}
		clear(r.tops)
		for _, m := range r.marks {
			r.tops[m.id] = m.box.Rect().Y + start
		}
		if r.current(ps) != current {
			d.Canvas.RequestFrame()
		}
	})
	track.Children(func() {
		first := max(0, int((r.scroll-4)/spacing))
		last := min(len(r.turns)-1, int((r.scroll+height+4)/spacing)+1)
		for i := first; i <= last; i++ {
			y := float32(i)*spacing + 4 - r.scroll
			from, to := max(0, y-spacing/2), min(height, y+spacing/2)
			if i == 0 && r.scroll == 0 {
				from = 0
			}
			if to <= from {
				continue
			}
			hovered, clicked := r.renderMark(p, i, y-from, from, to, i == current, railEdge(y, height, r.scroll, r.most))
			if clicked {
				a.goToTurn(ps, sess, i)
			}
			inside, shown = inside || hovered, shown || r.at == i
		}
	})
	if r.open && !shown {
		r.open, r.leftAt = false, 0
	}
	if r.open {
		over := a.renderRailCard(p, ps, sess, right, top, height, float32(r.at)*spacing+4-r.scroll)
		switch {
		case inside || over:
			r.leftAt = 0
		case r.leftAt == 0:
			r.leftAt = canvas.Now()
			canvas.RequestFrameIn(railClose)
		case canvas.Now()-r.leftAt >= railClose:
			r.open, r.leftAt = false, 0
			canvas.RequestFrame()
		default:
			canvas.RequestFrameIn(railClose - (canvas.Now() - r.leftAt))
		}
	}
}

// renderMark draws the mark of turn i in the part of the rail between from and to,
// at y in it, and reports whether the pointer is on it, and a click.
func (r *railState) renderMark(p theme.Palette, i int, y, from, to float32, current bool, fade float32) (hovered, clicked bool) {
	t := r.turns[i]
	ui.Key("turn-" + t.ID)
	b := ui.Container().Absolute().Left(0).Right(0).Top(from).Height(to-from).
		HitWith(ui.ID(), t.name(), gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true, Cursor: gfx.PointerCursorHand})
	hovered = b.StateWithin().Hovered
	if hovered && (!r.open || r.at != i) {
		r.open, r.at, r.leftAt = true, i, 0
		ui.Canvas().RequestFrame()
	}
	on := r.open && r.at == i
	id := ui.ID()
	b.Draw(func(d *ui.DrawContext) {
		width, thick, ink := t.mark*.55, float32(1.5), p.MutedForeground.WithAlpha(.3)
		switch {
		case on:
			width, thick, ink = t.mark, 2, p.Foreground
		case current:
			width, thick, ink = t.mark, 2, p.Foreground.WithAlpha(.7)
		}
		width = d.Canvas.Animate(id, 0, width, gfx.Motion{Duration: 150 * time.Millisecond, Easing: gfx.EaseOut})
		at := gfx.Rect{X: d.Rect.X + d.Rect.Width - width, Y: d.Rect.Y + y - thick/2, Width: width, Height: thick}
		d.Canvas.Rounded(at, 1, ink.WithAlpha(ink.Alpha*fade*d.Opacity))
	})
	return hovered, b.Clicked()
}

// follow keeps the current mark in sight where the marks scroll, but leaves them
// alone while the pointer is there.
func (r *railState) follow(current int, spacing, total float32) {
	if r.most <= 0 {
		r.scroll = 0
		return
	}
	y := float32(current) * spacing
	if edge := spacing * 3; r.scroll <= 0 && current > 0 && !r.open || !r.open && (y < r.scroll+edge || y > r.scroll+total-edge) {
		r.scroll = y - total/2
	}
	r.scroll = max(0, min(r.most, r.scroll))
}

// wheel scrolls the marks, and reports whether it did.
func (r *railState) wheel(ev gfx.ScrollEvent) bool {
	in := ev.X >= r.bounds.X && ev.X < r.bounds.X+r.bounds.Width && ev.Y >= r.bounds.Y && ev.Y < r.bounds.Y+r.bounds.Height
	if !in || r.most <= 0 || ev.DeltaY == 0 {
		return false
	}
	step := ev.DeltaY
	if !ev.Precise {
		step *= 2 // a notch is worth more than its half
	}
	r.scroll = max(0, min(r.most, r.scroll+step/2))
	return true
}

// railEdge is how much of a mark at y shows where the marks scroll out of sight.
func railEdge(y, height, scroll, most float32) float32 {
	share := float32(1)
	if scroll > 0 && y < railFade {
		share = max(0, y/railFade)
	}
	if scroll < most && y > height-railFade {
		share = min(share, max(0, (height-y)/railFade))
	}
	return share
}

// renderRailCard draws what the turn under the pointer is about, beside its mark at
// y, and reports whether the pointer is on it.
func (a *App) renderRailCard(p theme.Palette, ps *paneState, sess core.Session, right, top, height, y float32) (over bool) {
	r := &ps.rail
	at, tall := r.at, r.card
	title, body := r.turns[at].preview()
	if tall <= 0 {
		tall = 96
	}
	y = top + min(max(4, min(height-4, y)), height-min(tall, height)/2) - tall/2
	y = max(4, min(y, ps.scroller.ViewportHeight()-tall-4))
	ui.Key("rail-card")
	wrap := ui.Row().Absolute().Right(right+railTrack).Top(y).PadRight(6.5).HitWith(ui.ID(), "", gfx.HitOptions{Presentational: true, Cursor: gfx.PointerCursorHand})
	wrap.Children(func() {
		ui.Column().Width(railCard).Pad(11.375).Gap(4.875).Radius(13).Background(p.Popover).Border(1, p.Border).Shadow(gfx.ShadowLG).Children(func() {
			ui.Wrap(title).FontSize(theme.FontBody).LineHeight(17.875).Weight(gfx.WeightSemibold).MaxLines(2).Color(p.Foreground)
			if body != "" {
				ui.Wrap(body).FontSize(12).LineHeight(19.5).MaxLines(3).Color(p.MutedForeground)
			}
		})
	})
	wrap.Draw(func(d *ui.DrawContext) {
		if r.card != d.Rect.Height {
			r.card = d.Rect.Height
			d.Canvas.RequestFrame()
		}
	})
	if wrap.Clicked() {
		a.goToTurn(ps, sess, at)
	}
	return wrap.StateWithin().Hovered
}

// name is what the mark of a turn is called.
func (t railTurn) name() string {
	text := t.Title
	if text == "" {
		text = t.Body
	}
	return truncated(cleanSingleLine(text), 80)
}

// preview is what the card says of a turn, its message over the replies.
func (t railTurn) preview() (title, body string) {
	title, body = plainWords(t.Title), plainWords(t.Body)
	if title == "" {
		title, body = body, ""
	}
	if title == "" {
		title = i18n.T("lithe.chat.turn", "Message")
	}
	return title, body
}

// markup is what of Markdown says nothing in a few lines of plain text.
var markup = []struct {
	re *regexp.Regexp
	by string
}{
	{regexp.MustCompile("(?s)```.*?```"), " "},
	{regexp.MustCompile("`([^`]+)`"), "$1"},
	{regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`), "$1"},
	{regexp.MustCompile(`(?m)^#{1,6}\s+`), ""},
	{regexp.MustCompile(`(?m)^\s*>\s?`), ""},
	{regexp.MustCompile(`(?m)^\s*[-*+]\s+`), ""},
	{regexp.MustCompile(`(?m)^\s*\d+\.\s+`), ""},
	{regexp.MustCompile(`[*~]{1,3}|\b_{1,3}|_{1,3}\b`), ""},
	{regexp.MustCompile("```+\\w*"), " "}, // one that was cut open
}

var (
	tableRule = regexp.MustCompile(`(?m)^[ \t|:-]*-{3,}[ \t|:-]*$`)
	tableRow  = regexp.MustCompile(`(?m)^[ \t]*\|.*$`)
)

// plainWords is text in one line, without its Markdown.
func plainWords(text string) string {
	text = tableRule.ReplaceAllString(text, "")
	text = tableRow.ReplaceAllStringFunc(text, func(row string) string { return strings.ReplaceAll(row, "|", " ") })
	for _, m := range markup {
		text = m.re.ReplaceAllString(text, m.by)
	}
	return truncated(cleanSingleLine(text), 400)
}

// truncated is the first n characters of s.
func truncated(s string, n int) string {
	if rs := []rune(s); len(rs) > n {
		return strings.TrimSpace(string(rs[:n])) + "…"
	}
	return s
}
