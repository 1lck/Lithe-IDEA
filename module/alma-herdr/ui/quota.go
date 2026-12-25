package ui

import (
	"context"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/style"
	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
)

// What is left on the accounts the agents run on, at the foot of the list: a mark
// and a figure for each vendor, and every account with its windows in the panel
// that a click opens. As in Alma's quota_glance.go.
const (
	quotaEvery   = time.Minute // the backend answers from what it has kept
	quotaAgain   = time.Second // while some are still being read
	quotaMarkMax = 4
	quotaLow     = 10 // percent left, from which a figure stands out
	quotaScarce  = 30

	quotaFoot   = 32
	quotaMark   = 12
	quotaGap    = 3.5
	quotaPad    = 4
	quotaSide   = 7
	quotaPanel  = 332
	quotaHead   = 28
	quotaRow    = 16.25
	quotaTallst = 420
	quotaIndent = 20.5
	quotaReset  = 72
)

// quoter is a backend that knows what is left on the accounts.
type quoter interface {
	Quotas(ctx context.Context, how core.QuotaRead) (accounts []core.QuotaAccount, pending bool)
}

type quotaGlance struct {
	open     bool
	busy     bool
	want     core.QuotaRead // asked for while busy
	spin     bool           // the vendors are being asked
	pending  bool
	answered bool
	at       time.Time // of the last answer or question
	accounts []core.QuotaAccount
	width    float32 // of the foot, as last painted
	height   float32 // zero without one
}

func (a *App) readQuotas(how core.QuotaRead) {
	g := &a.quota
	src, ok := a.backend.(quoter)
	if !ok {
		return
	}
	g.spin = g.spin || how > core.QuotaKept
	if g.busy {
		g.want = max(g.want, how)
		return
	}
	g.busy, g.at = true, time.Now()
	var accounts []core.QuotaAccount
	var pending bool
	a.background(func(ctx context.Context) error {
		accounts, pending = src.Quotas(ctx, how)
		return nil
	}, func(error) {
		want := g.want
		g.busy, g.want, g.pending, g.answered, g.at = false, core.QuotaKept, pending, true, time.Now()
		g.accounts = quotaOrder(accounts)
		if want > core.QuotaKept {
			a.readQuotas(want)
			return
		}
		g.spin = g.spin && pending
	})
}

// ---- the figures ----

// quotaLeft is what is left of q in percent, and the window that says so: the
// tightest one, of the group of models with the most left when it counts by group.
// A window of one model only ("7 days · Opus") is not the account's. ok is false
// when no window gives a figure.
func quotaLeft(q core.QuotaAccount) (left float64, by core.QuotaWindow, ok bool) {
	var groups []string
	tightest := map[string]core.QuotaWindow{}
	for _, ofModel := range []bool{false, true} {
		for _, w := range q.Windows {
			if w.Text != "" || w.Unlimited || !ofModel && strings.Contains(w.Name, " · ") {
				continue
			}
			known, seen := tightest[w.Group]
			if !seen {
				groups = append(groups, w.Group)
			}
			if !seen || w.Used > known.Used {
				tightest[w.Group] = w
			}
		}
		if len(groups) > 0 {
			break
		}
	}
	for _, g := range groups {
		if w := tightest[g]; !ok || 100-w.Used > left {
			left, by, ok = 100-w.Used, w, true
		}
	}
	return left, by, ok
}

func quotaPercent(left float64) string { return strconv.Itoa(int(math.Round(left))) + "%" }

// quotaFigure is what the foot says of q.
func quotaFigure(q core.QuotaAccount) (text string, low bool) {
	if left, _, ok := quotaLeft(q); ok {
		return quotaPercent(left), left <= quotaLow
	}
	return q.Balance, false
}

// quotaVendor names whose account it is: the agent it is for when there is one.
func quotaVendor(q core.QuotaAccount) string {
	switch v := strings.ToLower(q.Provider); v {
	case "anthropic", "claude-subscription":
		return "claude"
	case "openai", "chatgpt":
		return "codex"
	case "agy-cli", "agy-tui", "antigravity":
		return "agy"
	default:
		return v
	}
}

// quotaOrder lists the accounts: those of the agents first, each vendor's together.
func quotaOrder(accounts []core.QuotaAccount) []core.QuotaAccount {
	vendors := []string{"claude", "codex", "agy"}
	for _, q := range accounts {
		if v := quotaVendor(q); !slices.Contains(vendors, v) {
			vendors = append(vendors, v)
		}
	}
	out := slices.Clone(accounts)
	slices.SortStableFunc(out, func(x, y core.QuotaAccount) int {
		return slices.Index(vendors, quotaVendor(x)) - slices.Index(vendors, quotaVendor(y))
	})
	return out
}

// quotaChosen are the accounts for the foot: the ones pinned, or else the one of
// each vendor with the most left, which is the one to go on with.
func quotaChosen(list []core.QuotaAccount, pinned func(id string) bool) (out []core.QuotaAccount) {
	for _, q := range list {
		if text, _ := quotaFigure(q); text != "" && pinned(q.ID) {
			out = append(out, q)
		}
	}
	if len(out) > 0 {
		return out
	}
	for _, q := range list {
		left, _, ok := quotaLeft(q)
		if !ok {
			continue // a balance is there only when asked for
		}
		at := slices.IndexFunc(out, func(o core.QuotaAccount) bool { return quotaVendor(o) == quotaVendor(q) })
		if at < 0 {
			out = append(out, q)
		} else if most, _, _ := quotaLeft(out[at]); left > most {
			out[at] = q
		}
	}
	return out
}

// quotaWindowName says the name of a window in the language of the views.
func quotaWindowName(w core.QuotaWindow) string {
	head, model, _ := strings.Cut(w.Name, " · ")
	switch head {
	case "5 hours":
		head = i18n.T("settings.claudeSubscription.fiveHour", "5-hour")
	case "7 days":
		head = i18n.T("settings.claudeSubscription.sevenDay", "7-day")
	case "Weekly":
		head = i18n.T("settings.claudeSubscription.weekly", "Weekly")
	case "Month", "Monthly":
		head = i18n.T("settings.magpieQuota.monthly", "Monthly")
	}
	return tipLine(w.Group, head, model)
}

func quotaResets(at string) string {
	return i18n.T("settings.claudeSubscription.resetsAt", "resets {{time}}", "time", at)
}

// quotaResetTime is short enough for its column: the clock within a day, the date
// after that.
func quotaResetTime(at, now time.Time) string {
	if at = at.In(now.Location()); at.Sub(now) < 24*time.Hour {
		return at.Format("15:04")
	}
	return at.Format("1/2")
}

// quotaTip is the line that goes with a figure.
func quotaTip(q core.QuotaAccount, now time.Time) string {
	left, by, ok := quotaLeft(q)
	if !ok {
		return tipLine(q.Name, q.Balance)
	}
	resets, asOf := "", ""
	if !by.ResetsAt.IsZero() {
		resets = quotaResets(laterTime(by.ResetsAt, now))
	}
	if !q.AsOf.IsZero() {
		asOf = quotaAsOf(q.AsOf, now)
	}
	return tipLine(q.Name, quotaWindowName(by), i18n.T("settings.claudeSubscription.left", "{{pct}} left", "pct", quotaPercent(left)), resets, asOf)
}

func quotaAsOf(at, now time.Time) string {
	return i18n.T("settings.magpieQuota.asOf", "as of {{time}}", "time", laterTime(at, now))
}

// ---- the foot ----

// renderQuota draws the foot of the list, where there is something to say.
func (a *App) renderQuota(p theme.Palette, now time.Time) {
	g := &a.quota
	g.height = 0
	if _, ok := a.backend.(quoter); !ok || a.prefs.quotaHidden() {
		g.open = false
		return
	}
	if !g.busy {
		wait := quotaEvery
		if g.pending {
			wait = quotaAgain
		}
		if left := wait - time.Since(g.at); left <= 0 {
			a.readQuotas(core.QuotaKept)
		} else {
			ui.Canvas().RequestFrameIn(left)
		}
	}
	if !g.answered {
		return
	}
	chosen := quotaChosen(g.accounts, a.prefs.quotaPinned)
	g.height = quotaFoot
	ui.Key("quota-foot")
	foot := ui.Row().FillWidth().Height(quotaFoot).PadX(quotaSide).Items(ui.Center).Shrink(0)
	foot.Draw(func(d *ui.DrawContext) {
		if g.width != d.Rect.Width {
			g.width = d.Rect.Width
			d.Canvas.RequestFrame()
		}
	})
	foot.Children(func() {
		ui.Key("quota-marks")
		marks := ui.Row().Height(24).Radius(theme.RadiusRow).Items(ui.Center).HitWith(ui.ID(), "", gfx.HitOptions{Presentational: true})
		marks.Children(func() {
			if len(chosen) == 0 && a.renderQuotaWord(p) {
				a.toggleQuota()
			}
			room := g.width - 2*quotaSide
			for i, q := range chosen {
				text, low := quotaFigure(q)
				room -= 2*quotaPad + quotaMark + quotaGap + float32(math.Ceil(float64(ui.Canvas().TextWidth(text, theme.FontMeta)))) + 2
				if room < 0 || i == quotaMarkMax {
					break // whole ones only
				}
				if a.renderQuotaMark(p, q, text, low, now) {
					a.toggleQuota()
				}
			}
		})
		if g.open || marks.StateWithin().Hovered {
			marks.Background(p.Hover)
		}
		a.renderQuotaPanel(p, marks, now)
	})
}

// toggleQuota opens the panel, for which the CLIs are asked, or puts it away.
func (a *App) toggleQuota() {
	if a.quota.open = !a.quota.open; a.quota.open {
		a.readQuotas(core.QuotaLook)
	}
}

// renderQuotaWord is the way to the panel while there is no figure to show.
func (a *App) renderQuotaWord(p theme.Palette) bool {
	title := i18n.T("sidebar.quota.title", "Quota left")
	ui.Key("quota-none")
	return ui.ButtonBase(title).Height(24).PadX(quotaPad).Items(ui.Center).Shrink(0).Children(func() {
		ui.Text(title).FontSize(theme.FontMeta).Color(p.MutedForeground)
	}).Clicked()
}

func (a *App) renderQuotaMark(p theme.Palette, q core.QuotaAccount, text string, low bool, now time.Time) bool {
	tip := quotaTip(q, now)
	ui.Key("quota-" + q.ID)
	b := ui.ButtonBase(i18n.T("sidebar.quota.title", "Quota left") + " · " + tip).Height(24).PadX(quotaPad).Gap(quotaGap).Items(ui.Center).Shrink(0)
	if !a.quota.open {
		a.tipOn(b, tip)
	}
	ink := p.MutedForeground
	if low {
		ink = p.Destructive
	}
	if !q.AsOf.IsZero() {
		ink = ink.WithAlpha(ink.Alpha * .55) // of an earlier time
	}
	return b.Children(func() {
		renderQuotaMark(p, q, quotaMark)
		ui.Text(text).FontSize(theme.FontMeta).Weight(gfx.WeightMedium).Color(ink)
	}).Clicked()
}

// renderQuotaMark draws the mark of the vendor in one grey, or its first letter.
func renderQuotaMark(p theme.Palette, q core.QuotaAccount, box float32) {
	switch agent := core.AgentKind(quotaVendor(q)); agent {
	case core.AgentClaude, core.AgentCodex, core.AgentAgy:
		renderAgentMark(p, agent, box, true)
		return
	}
	ink := p.Foreground.WithAlpha(.4)
	square := ui.Container().Size(box, box).Center().Shrink(0)
	if icon, ok := brandIcon(q.Provider, q.Icon); ok {
		square.Children(func() { ui.Icon(icon).Size(box-1, box-1).Color(ink) })
		return
	}
	letter, _ := utf8.DecodeRuneInString(strings.ToUpper(q.Name))
	square.Radius(box / 4).Background(ink).Children(func() {
		ui.Text(string(letter)).FontSize(box * .68).LineHeight(box).Weight(gfx.WeightSemibold).Color(p.Sidebar)
	})
}

// ---- the panel ----

// quotaHeight is the height of the account of q in the panel.
func quotaHeight(q core.QuotaAccount) float32 {
	lines := len(q.Windows)
	if !q.AsOf.IsZero() {
		lines++
	}
	return 13 + 19.5 + float32(lines)*(quotaRow+3.25)
}

// renderQuotaPanel has every account with its windows, over the foot.
func (a *App) renderQuotaPanel(p theme.Palette, anchor ui.Box, now time.Time) {
	g := &a.quota
	ui.Popover(anchor, &g.open, ui.PopoverSpec{
		Side: style.PopoverTop, Align: ui.Start, Offset: 6, Width: quotaPanel, Padding: 4, Radius: theme.RadiusPopup,
	}, func() {
		ui.Row().FillWidth().Height(quotaHead).PadSides(0, 2, 0, 6.5).Items(ui.Center).Children(func() {
			ui.Text(i18n.T("sidebar.quota.title", "Quota left")).FontSize(theme.FontControl).Weight(gfx.WeightMedium).Color(p.Foreground).Grow(1).MinWidth(0)
			if g.spin {
				ui.Container().Size(24, 24).Center().Shrink(0).Children(func() { ui.Spinner().Size(11.375, 11.375) })
				return
			}
			ui.Key("quota-refresh")
			if iconButton(p, i18n.T("common.refresh", "Refresh"), iconRotateCw, 24, 11.375).Clicked() {
				a.readQuotas(core.QuotaRefresh)
			}
		})
		if len(g.accounts) == 0 {
			say := i18n.T("lithe.quota.none", "No quota to show")
			if g.spin {
				say = i18n.T("lithe.quota.asking", "Checking…")
			}
			ui.Text(say).FontSize(theme.FontMeta).LineHeight(quotaRow).Color(p.MutedForeground).PadSides(0, 6.5, 6.5, 6.5)
			return
		}
		// The names have one width, so that every bar begins at the same line.
		names, tall := float32(40), float32(0)
		for i, q := range g.accounts {
			if tall += quotaHeight(q); i > 0 {
				tall++
			}
			for _, w := range q.Windows {
				if w.Text == "" && !w.Unlimited {
					names = max(names, ui.Canvas().TextWidth(quotaWindowName(w), theme.FontMeta)+2)
				}
			}
		}
		names = min(names, 128)
		ui.Key("quota-list")
		ui.Scroll().FillWidth().Height(min(tall, quotaTallst)).Children(func() {
			ui.Column().FillWidth().Children(func() {
				for i, q := range g.accounts {
					if i > 0 {
						ui.Container().FillWidth().Height(1).MarginSides(0, 6.5, 0, 6.5).Background(p.Border.WithAlpha(p.Border.Alpha * .6))
					}
					a.renderQuotaAccount(p, q, names, now)
				}
			})
		})
	})
}

func (a *App) renderQuotaAccount(p theme.Palette, q core.QuotaAccount, names float32, now time.Time) {
	small := func(text string, ink gfx.Color) ui.Box {
		return ui.Text(text).FontSize(theme.FontMeta).LineHeight(quotaRow).Color(ink).Ellipsis()
	}
	ui.Key("quota-account-" + q.ID)
	row := ui.Column().FillWidth().Height(quotaHeight(q)).Shrink(0).Pad(6.5).Gap(3.25).HitWith(ui.ID(), "", gfx.HitOptions{Presentational: true})
	row.Children(func() {
		ui.Row().FillWidth().Height(19.5).Gap(6.5).Items(ui.Center).Children(func() {
			renderQuotaMark(p, q, 14)
			ui.Text(q.Name).FontSize(theme.FontSub).Weight(gfx.WeightMedium).Color(p.Foreground).Shrink(0)
			small(tipLine(q.Account, q.Plan), p.MutedForeground).Grow(1).Shrink(1).MinWidth(0)
			if q.Balance != "" {
				small(q.Balance, p.Foreground).Weight(gfx.WeightMedium).Shrink(0)
			}
			a.renderQuotaPin(p, q)
		})
		for _, w := range q.Windows {
			ui.Row().FillWidth().Height(quotaRow).Gap(8).PadLeft(quotaIndent).Items(ui.Center).Children(func() {
				if w.Text != "" || w.Unlimited {
					say := w.Text
					if say == "" {
						say = i18n.T("settings.magpieQuota.unlimited", "Unlimited")
					}
					small(quotaWindowName(w), p.MutedForeground).Grow(1).MinWidth(0)
					small(say, p.MutedForeground).Shrink(1).MinWidth(0)
					return
				}
				renderQuotaWindow(p, w, names, now, small)
			})
		}
		if !q.AsOf.IsZero() {
			small(quotaAsOf(q.AsOf, now), p.MutedForeground).PadLeft(quotaIndent)
		}
	})
}

func renderQuotaWindow(p theme.Palette, w core.QuotaWindow, names float32, now time.Time, small func(string, gfx.Color) ui.Box) {
	left := 100 - w.Used
	ink := p.Foreground.WithAlpha(.55)
	switch {
	case left <= quotaLow:
		ink = p.Destructive
	case left <= quotaScarce:
		ink = p.StatusBlocked
	}
	small(quotaWindowName(w), p.MutedForeground).Width(names).Shrink(0)
	ui.Container().Height(3).Grow(1).MinWidth(0).Draw(func(d *ui.DrawContext) {
		bar := d.Rect
		d.Canvas.Rounded(bar, bar.Height/2, p.Foreground.WithAlpha(.08*d.Opacity))
		if bar.Width *= float32(left / 100); bar.Width > 0 {
			d.Canvas.Rounded(bar, min(bar.Height, bar.Width)/2, ink.WithAlpha(ink.Alpha*d.Opacity))
		}
	})
	ui.Row().Width(30).Shrink(0).Justify(ui.End).Children(func() {
		small(quotaPercent(left), p.Foreground).Weight(gfx.WeightMedium)
	})
	ui.Row().Width(quotaReset).Shrink(0).Justify(ui.End).Children(func() {
		if !w.ResetsAt.IsZero() {
			small(quotaResets(quotaResetTime(w.ResetsAt, now)), p.MutedForeground)
		}
	})
}

// renderQuotaPin keeps an account in the foot, or takes it out of there.
func (a *App) renderQuotaPin(p theme.Palette, q core.QuotaAccount) {
	on := a.prefs.quotaPinned(q.ID)
	label, ink := i18n.T("sidebar.quota.pin", "Show in the sidebar"), p.MutedForeground.WithAlpha(p.MutedForeground.Alpha*.5)
	if on {
		label, ink = i18n.T("sidebar.quota.unpin", "Take out of the sidebar"), p.Foreground
	}
	ui.Key("quota-pin-" + q.ID)
	b := ui.ButtonBase(label+" · "+tipLine(q.Name, q.Account)).Tooltip(label).Size(19.5, 19.5).Radius(theme.RadiusCode).Center().Shrink(0).Hover(ui.Look{}.Background(p.Hover))
	if b.Children(func() {
		ui.Icon(iconPin).Size(11, 11).Color(ink).StateFrom(b).Hover(ui.Look{}.Color(p.Foreground))
	}).Clicked() {
		a.prefs.pinQuota(q.ID, !on)
	}
}

func (p *prefs) quotaPinned(id string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.data.QuotaPins[id]
}

func (p *prefs) pinQuota(id string, on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if on {
		p.data.QuotaPins[id] = true
	} else {
		delete(p.data.QuotaPins, id)
	}
	p.changed("quota-pin " + id)
}

func (p *prefs) quotaHidden() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.data.QuotaHidden
}

func (p *prefs) hideQuota(hidden bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.data.QuotaHidden = hidden
	p.changed("quota-hidden")
}
