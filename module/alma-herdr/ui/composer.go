package ui

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/style"
	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
)

const (
	composerRows    = 9 // the most it grows to
	composerLine    = 20
	composerPadTop  = 9.75
	composerPadLeft = 13
	composerPadEnd  = 3.25
)

// renderSuggestion draws what the CLI proposes to say next.
func (a *App) renderSuggestion(p theme.Palette, sess core.Session, ps *paneState) {
	ui.Key("suggestion")
	chip := ui.ButtonBase("Suggestion: "+sess.Suggestion).FillWidth().PadSides(6.5, 11.375, 6.5, 11.375).Gap(6.5).Radius(theme.RadiusCard).
		Items(ui.Center).Background(p.ComposerBg).Border(1, p.Border).
		Tooltip(i18n.T("herdr.composer.suggestionHint", "Click to send. Right-click to edit first."))
	chip.Children(func() {
		ui.Icon(iconSparkles).Size(11.375, 11.375).Color(p.MutedForeground).Shrink(0)
		ui.Wrap(sess.Suggestion).FontSize(theme.FontBody).LineHeight(18.2).MaxLines(2).Color(p.Foreground.WithAlpha(.8)).
			StateFrom(chip).Hover(ui.Look{}.Color(p.Foreground)).Grow(1).Shrink(1).MinWidth(0)
		ui.Container().Size(13, 13).Radius(theme.RadiusPill).Background(p.Foreground.WithAlpha(.07)).Center().Shrink(0).Children(func() {
			ui.Icon(iconArrowUp).Size(9.75, 9.75).Color(p.MutedForeground)
		})
	})
	if chip.Clicked() {
		a.send(sess, ps, sess.Suggestion)
	}
	ui.ContextMenu(chip, func(m *ui.MenuItems) {
		if m.Item(i18n.T("herdr.composer.send", "Send")).Clicked() {
			a.send(sess, ps, sess.Suggestion)
		}
		if m.Item(i18n.T("herdr.composer.edit", "Edit")).Clicked() {
			ps.draft = sess.Suggestion
			ps.focus = true
		}
	})
}

// renderComposer draws the box a message is written in: what is attached, the
// text, and below it what the message goes to and how.
func (a *App) renderComposer(p theme.Palette, sess core.Session, ps *paneState, width float32) {
	a.prefs.setDraft(prefsKey(sess), ps.draft)
	name := sess.Agent.DisplayName()
	label := i18n.T("herdr.composer.placeholder", "Message {{name}}", "name", name)
	placeholder := label
	switch {
	case sess.External:
		placeholder = i18n.T("lithe.composer.external", "Running in another program. It can only be read here")
	case !sess.Attached && sess.TranscriptPath != "":
		placeholder = i18n.T("lithe.composer.resume", "Message {{name}} to resume this conversation", "name", name)
	}

	ui.Column().FillWidth().MinWidth(0).Gap(6.5).Children(func() {
		if ps.failedOn != "" && (sess.PendingPrompt == nil || promptSignature(sess.PendingPrompt) != ps.failedOn) {
			ps.failure, ps.failedOn = "", "" // answered since
		}
		if ps.failure != "" {
			ui.Wrap(ps.failure).FontSize(12).LineHeight(16.8).Color(p.Destructive).PadX(4)
		}
		ui.Key("composer")
		card := ui.Column().FillWidth().MinWidth(0).Radius(theme.RadiusComposer).Background(p.ComposerBg).Border(1, p.Border).Shadow(gfx.ShadowXS)
		card.Draw(func(d *ui.DrawContext) {
			if ps.cardWidth != d.Rect.Width || ps.cardHeight != d.Rect.Height {
				ps.cardWidth, ps.cardHeight = d.Rect.Width, d.Rect.Height
				d.Canvas.RequestFrame()
			}
		})
		card.Children(func() {
			a.renderAttachments(p, ps)
			if ps.cardWidth > 0 {
				width = ps.cardWidth
			}
			ui.Key("composer-ta-" + sess.ID)
			field := ui.TextArea(&ps.draft, label, placeholder).FillWidth().MinWidth(0).Height(a.composerHeight(ps, width)).
				PadSides(composerPadTop, composerPadLeft, composerPadEnd, composerPadLeft).FontSize(theme.FontBody).Color(p.Foreground).
				Background(gfx.Color{}).Border(0, gfx.Color{}).Shadow(gfx.ShadowNone).Disabled(sess.External)
			a.fieldID = field.N().ID
			if ps.focus {
				ps.focus = false
				field.RequestFocus()
			}
			a.renderToolbar(p, sess, ps)
			a.renderCompletion(p, sess, ps, ps.cardHeight)
			card.StateFrom(field).Focused(ui.Look{}.Border(p.Border.Mix(p.Foreground, .16)))
		})
	})
}

// composerHeight is that of the text field for the draft: it grows with the text
// to composerRows lines and scrolls from there.
func (a *App) composerHeight(ps *paneState, width float32) float32 {
	t := a.vivaTheme
	t.Metrics.PadControlX, t.Metrics.FontSizeM = 1, theme.FontBody // no inset: the field has its own
	rows := ps.rows.RowCount(ui.Canvas(), t, ps.draft, width-2*composerPadLeft, false)
	return max(44, float32(min(max(rows, 1), composerRows))*composerLine+composerPadTop+composerPadEnd)
}

func (a *App) renderToolbar(p theme.Palette, sess core.Session, ps *paneState) {
	ui.Row().FillWidth().Items(ui.Center).Gap(3.25).PadSides(0, 6.5, 6.5, 6.5).Children(func() {
		if !sess.External {
			label := i18n.T("herdr.composer.attach", "Attach files")
			ui.Key("attach")
			attach := ui.ButtonBase(label).Tooltip(label).Size(theme.SendButtonSize, theme.SendButtonSize).Radius(theme.RadiusPill).Center().Shrink(0).
				Hover(ui.Look{}.Background(p.Hover))
			attach.Children(func() {
				ui.Icon(iconPaperclip).Size(13, 13).Color(p.MutedForeground).StateFrom(attach).Hover(ui.Look{}.Color(p.Foreground))
			})
			if attach.Clicked() {
				a.attachFiles(ps)
			}
		}
		a.renderModelControls(p, sess)
		a.renderPermissionChip(p, sess)
		ui.Spacer()
		a.renderContextMeter(p, sess)
		a.renderSendButton(p, sess, ps)
	})
}

func (a *App) renderPermissionChip(p theme.Palette, sess core.Session) {
	if !sess.Agent.SupportsPermissionMode() {
		return
	}
	mode := sess.EffectivePermissionMode()
	ui.Key("chip-permission")
	b := ui.ButtonBase(i18n.T("herdr.info.modeTitle", "Permission mode: {{mode}}", "mode", permLabel(mode))).Tooltip(permTip(mode)).Height(theme.SendButtonSize).
		PadX(5.5).Gap(3.25).Radius(theme.RadiusRow).Items(ui.Center).Shrink(0)
	if a.permMenuOpen {
		b.Background(p.Hover)
	} else if canSwitchPermission(sess) {
		b.Hover(ui.Look{}.Background(p.Hover))
	}
	ink := permInk(p, mode, false)
	b.Children(func() {
		ui.Icon(permIcon(mode)).Size(10.5, 10.5).Color(ink).Shrink(0)
		if a.chatWidth >= 400 {
			ui.Text(permShortLabel(mode)).FontSize(theme.FontMeta).Color(ink)
		}
	})
	if b.Clicked() && canSwitchPermission(sess) {
		a.permMenuOpen = !a.permMenuOpen
	}
	a.permissionPopover(p, b, &a.permMenuOpen, style.PopoverTop, sess)
}

// renderContextMeter says how full the context is, and compacts it at a click
// when the CLI can.
func (a *App) renderContextMeter(p theme.Palette, sess core.Session) {
	tokens := sess.Settings.ContextTokens
	if tokens <= 0 || a.chatWidth < 440 {
		return
	}
	tip := i18n.T("herdr.info.contextTitle", "Context in use: {{tokens}} tokens (as of the latest reply)", "tokens", thousands(tokens))
	compact := a.quickCommand(sess, "compact")
	label := i18n.T("herdr.info.context", "Context {{tokens}}", "tokens", core.CompactTokens(tokens))
	over := ui.Look{}
	if compact {
		label = i18n.T("herdr.info.compactLabel", "Compact context")
		tip += " · " + i18n.T("herdr.info.compact", "Click to compact the context")
		over = over.Color(p.Foreground)
	}
	ui.Key("context")
	b := ui.ButtonBase(label).Tooltip(tip).Height(theme.SendButtonSize).PadX(4.875).Gap(3.25).Radius(theme.RadiusRow).Items(ui.Center).Shrink(0)
	if compact {
		b.Hover(ui.Look{}.Background(p.Hover))
	}
	b.Children(func() {
		ui.Icon(iconLayers).Size(9.75, 9.75).Color(p.MutedForeground).Shrink(0).StateFrom(b).Hover(over)
		ui.Text(core.CompactTokens(tokens)).FontSize(theme.FontMeta).Color(p.MutedForeground).StateFrom(b).Hover(over)
	})
	if b.Clicked() && compact {
		a.report(a.backend.SendMessage(context.Background(), sess.ID, "/compact"))
	}
}

// thousands is n with its digits in groups of three.
func thousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func (a *App) renderSendButton(p theme.Palette, sess core.Session, ps *paneState) {
	ready := canSend(sess, ps)
	fill, ink, over := p.Foreground.WithAlpha(.08), p.MutedForeground, p.Foreground.WithAlpha(.08)
	if ready {
		fill, ink, over = p.Foreground, p.Canvas, p.Foreground.WithAlpha(.85)
	}
	label := i18n.T("herdr.composer.send", "Send")
	tip := label
	if sess.Attached && sess.Status == core.StatusWorking {
		tip = i18n.T("herdr.composer.interruptHint", "{{keys}} stops the agent and sends", "keys", interruptKeys)
	}
	ui.Key("send")
	b := ui.ButtonBase(label).Tooltip(tip).Size(theme.SendButtonSize, theme.SendButtonSize).Radius(theme.RadiusPill).Center().Shrink(0).
		Background(fill).Hover(ui.Look{}.Background(over))
	b.Children(func() { ui.Icon(iconArrowUp).Size(11.375, 11.375).Color(ink) })
	if b.Clicked() && ready {
		a.submit(sess, ps, false)
	}
}

// renderAttachments draws the files that go with the message as tiles, pictures
// as themselves.
func (a *App) renderAttachments(p theme.Palette, ps *paneState) {
	if len(ps.attachedFiles) == 0 {
		return
	}
	ui.Flow().FillWidth().Gap(6.5).LineGap(6.5).PadSides(9.75, 9.75, 0, 9.75).Children(func() {
		for i, path := range slices.Clone(ps.attachedFiles) {
			name := filepath.Base(path)
			ui.Key("file-" + strconv.Itoa(i) + path)
			tile := ui.ButtonBase(name).Tooltip(path).Size(84, 45.5).Radius(theme.RadiusCard)
			picture := a.picture("tile:"+path, path, 96, 96, true).bitmap
			if picture != nil {
				tile.Size(45.5, 45.5).Border(1, p.Border.WithAlpha(.6))
			} else {
				tile.Column().Background(p.Muted.WithAlpha(.6)).PadX(4.875).Gap(3.25).Center()
			}
			tile.Children(func() {
				if picture != nil {
					ui.Image(*picture).Size(43.5, 43.5).Radius(theme.RadiusCard - 1)
				} else {
					ui.Icon(iconFileText).Size(13, 13).Color(p.MutedForeground)
					ui.Text(name).FontSize(10.5).Color(p.Foreground).Ellipsis().MaxWidth(74)
				}
				ui.Key("remove-" + strconv.Itoa(i) + path)
				over := ui.Look{}.Opacity(1)
				remove := ui.ButtonBase(i18n.T("herdr.composer.remove", "Remove")+" "+name).Absolute().Top(-4.875).Right(-4.875).Size(18, 18).
					Radius(theme.RadiusPill).Center().Background(p.Foreground.Mix(p.Canvas, .25)).Opacity(0).StateFrom(tile).Hover(over)
				remove.Children(func() { ui.Icon(iconXBold).Size(9.75, 9.75).Color(p.Canvas) })
				if remove.Clicked() {
					ps.attachedFiles = slices.Delete(ps.attachedFiles, i, i+1)
				}
			})
		}
	})
}

// stopPatience is how long a stop may take before it can be asked for again: a
// CLI can miss the key.
const stopPatience = 6 * time.Second

// renderWorking draws the capsule over the composer while the CLI is at work:
// what it does, for how long, and the way to stop it.
func (a *App) renderWorking(p theme.Palette, sess core.Session, ps *paneState) {
	now := a.clock()
	stopping := time.Since(ps.stopAt) < stopPatience
	text := strings.TrimSpace(sess.StatusLine.Text)
	if text == "" {
		text = strings.TrimSpace(sess.Activity)
	}
	if text == "" {
		text = i18n.T("herdr.pane.working", "Working…")
	}
	stop := i18n.T("common.stop", "Stop")
	if stopping {
		stop = i18n.T("chat.stopping", "Stopping…")
		text = stop
		ui.Canvas().RequestFrameIn(stopPatience - time.Since(ps.stopAt))
	}
	elapsed := sess.StatusLine.Elapsed
	if d := now.Sub(sess.TurnStartedAt); elapsed <= 0 && !sess.TurnStartedAt.IsZero() && d > 0 && d < 12*time.Hour {
		elapsed = d
	}
	ui.Canvas().RequestFrameIn(time.Second - elapsed%time.Second)

	ui.Key("working")
	ui.Row().FillWidth().MinHeight(33.5).PadSides(4.875, 4.875, 4.875, 11.375).Gap(8.125).Items(ui.Center).Radius(theme.RadiusPill).
		Background(p.ComposerBg).Border(1, p.Border.WithAlpha(p.Border.Alpha*.7)).Shadow(gfx.ShadowXS).Children(func() {
		renderShimmer(p, text).Grow(1).Shrink(1).MinWidth(0)
		if clock := core.FormatStepDuration(elapsed); clock != "" {
			ui.Text(clock).FontSize(12).Color(p.MutedForeground).Shrink(0)
		}
		ui.Container().Size(1, 14).Background(p.Border).Shrink(0)
		ui.Key("stop")
		b := ui.ButtonBase(stop).MinHeight(23).PadX(6.5).Gap(4.875).Radius(theme.RadiusPill).Items(ui.Center).Shrink(0).Disabled(stopping).
			Hover(ui.Look{}.Background(p.Hover))
		b.Children(func() {
			ink := p.Foreground
			if stopping {
				ink = p.MutedForeground
				ui.Spinner().Size(9.75, 9.75)
			} else {
				ui.Container().Size(6.5, 6.5).Radius(1.2).Background(ink)
			}
			ui.Text(stop).FontSize(12).Weight(gfx.WeightMedium).Color(ink)
		})
		if b.Clicked() && !stopping {
			ps.stopAt = time.Now()
			a.background(func(ctx context.Context) error { return a.backend.StopTurn(ctx, sess.ID) }, func(err error) {
				if err != nil {
					ps.stopAt = time.Time{}
					a.showError(i18n.T("herdr.stop.failed", "Couldn't stop it: {{error}}", "error", err.Error()))
				}
			})
		}
	})
}
