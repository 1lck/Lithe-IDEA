package ui

import (
	"context"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	mdparser "github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
	uimarkdown "github.com/vivaui/viva/ui/markdown"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
	"alma-herdr/transcript"
)

const (
	groupGap   = 18
	actionSize = 23
)

// renderBlock draws one block of the chat, which is width wide.
func (a *App) renderBlock(p theme.Palette, ps *paneState, sess core.Session, b chatBlock, live bool, width float32) {
	ui.Key("block-" + b.key())
	// The gap below is the block's, so that the actions of a turn stay while the
	// pointer crosses it.
	zone := ui.Column().FillWidth().MinWidth(0).PadBottom(groupGap).HitWith(ui.ID(), "", gfx.HitOptions{Presentational: true})
	zone.Children(func() {
		it := b.items[0]
		switch {
		case b.steps():
			a.renderSteps(p, ps, b, live, width)
		case it.Kind == core.ItemThinking:
			a.renderThinking(p, ps, it, b.thoughts[0], live, live, width)
		case it.Kind == core.ItemTool && it.Tool != nil && isQuestion(it.Tool):
			a.renderQuestion(p, it.Tool)
		case it.Kind == core.ItemTool && it.Tool != nil:
			a.renderSubagent(p, ps, it, width)
		case it.Kind == core.ItemUser:
			a.renderUser(p, ps, sess, b, zone, width)
		case it.Kind == core.ItemAssistant:
			a.renderProse(p, ps, it.ID, it.Text, width)
			if len(b.pictures) > 0 {
				a.renderMentioned(p, ps, b, width)
			}
		case it.Kind == core.ItemRecap:
			a.renderRecap(p, ps, it, width)
		case it.Kind == core.ItemTeammate:
			a.renderTeammate(p, ps, it, width)
		case it.Kind == core.ItemNotice && it.Command == "input":
			a.renderCommand(p, sess, it)
		case it.Kind == core.ItemNotice && it.Command == "output":
			a.renderCommandOutput(p, ps, it)
		case it.Kind == core.ItemNotice:
			a.renderNoticeItem(p, ps, it, width)
		}
		if zone.StateWithin().Hovered {
			ps.hoverTurn = b.turn
		}
		if b.end != nil {
			a.renderTurnEnd(p, ps, sess, b, ps.hoverTurn == b.turn, width)
		}
	})
}

// action is a quiet button of a message: show makes it visible.
func action(p theme.Palette, key, label string, icon gfx.Icon, ink gfx.Color, show bool) ui.Box {
	ui.Key(key)
	b := ui.ButtonBase(label).Tooltip(label).Size(actionSize, actionSize).Radius(theme.RadiusRow).Center().Shrink(0).
		Hover(ui.Look{}.Background(p.Muted.WithAlpha(.5))).Focused(ui.Look{}.Opacity(1))
	if !show {
		b.Opacity(0)
	}
	return b.Children(func() { ui.Icon(icon).Size(10.5, 10.5).Color(ink) })
}

const copiedFor = 1500 * time.Millisecond

// renderCopy copies text; a check says for a moment that it has.
func (a *App) renderCopy(p theme.Palette, ps *paneState, key, text string, show bool) {
	icon, ink := iconCopy, p.MutedForeground
	if left := copiedFor - time.Since(ps.copiedAt); ps.copied == key && left > 0 {
		icon, ink, show = iconCheck, p.StatusDone, true
		ui.Canvas().RequestFrameIn(left)
	}
	if action(p, "copy-"+key, i18n.T("chat.messageMenu.copy", "Copy"), icon, ink, show).Clicked() {
		if a.report(ui.SetClipboardText(text)) {
			ps.copied, ps.copiedAt = key, time.Now()
		}
	}
}

func renderMessageTime(p theme.Palette, at time.Time, show bool) {
	if at.IsZero() {
		return
	}
	t := ui.Text(at.Local().Format("15:04")).FontSize(theme.FontMeta).Color(p.MutedForeground).PadX(3.25).
		HitWith(ui.ID(), "", gfx.HitOptions{Presentational: true}).Tooltip(at.Local().Format("2006-01-02 15:04:05"))
	if !show {
		t.Opacity(0)
	}
}

var leadingImage = regexp.MustCompile(`(?i)^\s*(?:"([^"\n]+\.(?:png|jpe?g|gif|webp|heic))"|(\S+\.(?:png|jpe?g|gif|webp|heic)))(?:\s+|$)`)

// sentPictures are the pictures that go with a message from the user, and its
// text without the paths of those the message box put in it.
func sentPictures(it core.ChatItem) (paths []string, text string) {
	paths, text = transcript.UploadImagesIn(sentText(it.Text))
	for {
		m := leadingImage.FindStringSubmatch(text)
		if m == nil || !filepath.IsAbs(m[1]+m[2]) {
			break
		}
		paths, text = append(paths, m[1]+m[2]), text[len(m[0]):]
	}
	if len(it.Images) > 0 {
		return nil, text // they are the same ones
	}
	for _, path := range transcript.ImagePathsIn(text) {
		if !slices.Contains(paths, path) {
			paths = append(paths, path)
		}
	}
	return paths, text
}

var pastedTag = regexp.MustCompile(`</?pasted_content[^>]*>`)

// sentText is what the user sent without the tags put around pasted text.
func sentText(text string) string {
	if strings.Contains(text, "pasted_content") {
		text = pastedTag.ReplaceAllString(text, "")
	}
	return strings.TrimSpace(text)
}

// renderUser draws what the user sent, on the right.
//
// A message sent from here is dimmed until the CLI has written it to its
// transcript. Some never get there (/status and other local commands), so after
// a while the bubble says where to look.
func (a *App) renderUser(p theme.Palette, ps *paneState, sess core.Session, b chatBlock, zone ui.Box, width float32) {
	it := b.items[0]
	width -= theme.UserBubbleLeftInset
	fg, caption := p.ChatUserFg, ""
	switch {
	case it.OnTerminal && it.Queued:
		fg, caption = fg.WithAlpha(.6), i18n.T("lithe.chat.waiting", "Waiting to send")
	case it.OnTerminal:
		fg = fg.WithAlpha(.6)
		if sess.Status != core.StatusWorking && time.Since(it.Time) > 8*time.Second {
			caption = i18n.T("lithe.chat.notLogged", "Not in the conversation log. The answer, if any, is in the terminal")
		}
	case it.Queued:
		caption = i18n.T("herdr.chat.sentWhileWorking", "Sent while working")
	}
	ui.Column().FillWidth().Items(ui.End).PadLeft(theme.UserBubbleLeftInset).Gap(4.875).Children(func() {
		for i, im := range it.Images {
			a.renderPicture(p, ps, it.ID+"/"+strconv.Itoa(i), im.URL, 220, width)
		}
		for i, path := range b.pictures {
			if a.renderPicture(p, ps, it.ID+"/path"+strconv.Itoa(i), path, 220, width).missing() {
				renderFileName(p, path)
			}
		}
		if text := strings.TrimSpace(b.text); text != "" {
			ui.Column().MaxWidthPercent(100).Shrink(1).Radius(theme.RadiusBubble).Background(p.ChatUserBg).PadSides(8.125, 11.375, 8.125, 11.375).Children(func() {
				ui.Wrap(text).FontSize(theme.FontBody).LineHeight(20.5).Color(fg)
			})
		}
		if caption != "" {
			ui.Row().Items(ui.Center).Gap(3.25).Children(func() {
				ui.Icon(iconClock).Size(9.75, 9.75).Color(p.MutedForeground)
				ui.Text(caption).FontSize(theme.FontMeta).Color(p.MutedForeground)
			})
		} else if it.Text != "" {
			show := zone.StateWithin().Hovered
			ui.Row().Height(actionSize).Items(ui.Center).MarginTop(-1.625).Children(func() {
				renderMessageTime(p, it.Time, show)
				a.renderCopy(p, ps, it.ID, sentText(it.Text), show)
			})
		}
	})
}

// renderFileName stands for a picture that cannot be shown.
func renderFileName(p theme.Palette, path string) {
	ui.Row().Items(ui.Center).Gap(5).PadSides(5, 9, 5, 9).Radius(theme.RadiusRow).Background(p.Muted).Shrink(0).Children(func() {
		ui.Icon(iconFileText).Size(11.375, 11.375).Color(p.MutedForeground)
		ui.Text(filepath.Base(path)).FontSize(12).Color(p.Foreground)
	})
}

// renderMentioned draws the pictures whose paths are in a reply below it.
func (a *App) renderMentioned(p theme.Palette, ps *paneState, b chatBlock, width float32) {
	ui.Column().FillWidth().Items(ui.Start).Gap(6.5).Children(func() {
		for i, path := range b.pictures {
			ui.Container().PadTop(6.5).Children(func() {
				a.renderPicture(p, ps, b.key()+"/path"+strconv.Itoa(i), path, 260, width)
			})
		}
	})
}

// renderTurnEnd closes a finished turn: what it changed, the actions of its
// reply while the pointer is on the turn, and how long it took.
func (a *App) renderTurnEnd(p theme.Palette, ps *paneState, sess core.Session, b chatBlock, show bool, width float32) {
	end := b.end
	key := "changes:" + b.key()
	open := ps.unfolded(key, false)
	ui.Row().Height(actionSize).Items(ui.Center).MarginTop(1.5).Children(func() {
		if len(end.files) > 0 {
			var add, del int
			for _, f := range end.files {
				add, del = add+f.add, del+f.del
			}
			label := i18n.T("herdr.chat.changedFiles", "Changed files")
			ui.Key(key)
			stat := ui.ButtonBase(label).Tooltip(label).Height(actionSize).PadX(5).Gap(5).Radius(theme.RadiusRow).Items(ui.Center).MarginRight(6.5).
				MarginLeft(-5).Hover(ui.Look{}.Background(p.Hover))
			stat.Children(func() {
				renderDiffStat(p, add, del)
				renderChevron(p, open, p.MutedForeground)
			})
			if stat.Clicked() {
				ps.fold(key, open, stat)
			}
		}
		a.renderCopy(p, ps, b.key(), end.text, show)
		renderMessageTime(p, end.at, show)
	})
	if open {
		a.renderChanges(p, ps, sess, key, end.files, width)
	}
	if end.worked >= 10*time.Second {
		ui.Row().FillWidth().Items(ui.Center).Gap(9.75).PadTop(6.5).Children(func() {
			ui.Container().Grow(1).Height(.5).Background(p.Border)
			ui.Text(i18n.T("chat.workedFor", "Worked for {{duration}}", "duration", core.FormatStepDuration(end.worked))).
				FontSize(11.375).Color(p.MutedForeground).Shrink(0)
			ui.Container().Grow(1).Height(.5).Background(p.Border)
		})
	}
}

func renderDiffStat(p theme.Palette, add, del int) {
	ui.Text("+" + strconv.Itoa(add)).FontSize(11.5).Mono().Color(p.DiffAddFg).Shrink(0)
	ui.Text("−" + strconv.Itoa(del)).FontSize(11.5).Mono().Color(p.DiffDelFg).Shrink(0)
}

// renderChanges lists the files a turn changed, each with its diff folded.
func (a *App) renderChanges(p theme.Palette, ps *paneState, sess core.Session, key string, files []changedFile, width float32) {
	ui.Column().FillWidth().MarginTop(4).Radius(theme.RadiusCard).Border(1, p.Border.WithAlpha(.7)).Clip().Children(func() {
		for i, f := range files {
			if i > 0 {
				ui.Container().FillWidth().Height(1).Background(p.Border.WithAlpha(.5))
			}
			name := f.path
			if rel, err := filepath.Rel(sessionCwd(sess), f.path); err == nil && filepath.IsAbs(f.path) && !strings.HasPrefix(rel, "..") {
				name = rel
			}
			id := key + "/" + f.path
			open := ps.unfolded(id, false)
			ui.Key(id)
			row := ui.ButtonBase(name).Tooltip(f.path).FillWidth().Height(30).PadX(9.75).Gap(6.5).Items(ui.Center).Hover(ui.Look{}.Background(p.Hover))
			row.Children(func() {
				ui.Icon(iconFileText).Size(11.375, 11.375).Color(p.MutedForeground).Shrink(0)
				ui.Text(name).FontSize(12).Color(p.Foreground).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
				renderDiffStat(p, f.add, f.del)
				renderChevron(p, open, p.MutedForeground)
			})
			if row.Clicked() {
				ps.fold(id, open, row)
			}
			if open {
				ui.Column().FillWidth().PadSides(0, 9.75, 9.75, 9.75).Gap(6.5).Children(func() {
					for j, d := range f.diffs {
						a.renderDiff(p, ps, id+"/"+strconv.Itoa(j), transcript.DiffHunk{OldString: d.OldString, NewString: d.NewString})
					}
				})
			}
		}
	})
}

// renderChevron shows whether what follows is unfolded.
func renderChevron(p theme.Palette, open bool, ink gfx.Color) ui.Box {
	turn := float32(-math.Pi / 2)
	if open {
		turn = 0
	}
	return ui.Icon(iconChevronDown).Size(9.75, 9.75).Color(ink).IconTransform(gfx.IconTransform{Rotate: turn}).Shrink(0)
}

// renderProse draws text as Markdown in the size of a reply.
func (a *App) renderProse(p theme.Palette, ps *paneState, key, text string, width float32) {
	a.renderMarkdown(p, ps, key, text, width, false)
}

// renderMarkdown draws text as Markdown; a note is smaller and quieter.
func (a *App) renderMarkdown(p theme.Palette, ps *paneState, key, text string, width float32, note bool) {
	style, look := p.MarkdownStyle(), p.MarkdownLook()
	style.Highlight = highlightCodeLine
	if note {
		style.Size, style.LineHeight, style.CodeSize = theme.FontControl, 20.3, 11.5
		look.Text = p.MutedForeground
	}
	st := ps.markdown[key]
	if st == nil {
		st = &uimarkdown.State{}
		ps.markdown[key] = st
	}
	// The height is known before the first paint, so nothing jumps.
	stale := st.Source != text || st.Style.Size != style.Size || st.Look.Text != look.Text || st.Height() <= 0
	st.Source, st.Style, st.Look = text, style, look
	if stale && width > 0 {
		var doc mdparser.Document
		doc.Parse(text)
		st.View.Layout(ui.Canvas(), style, &doc, width)
	}
	ui.Key("md-" + key)
	uimarkdown.View("Message", st).FillWidth().Height(max(st.Height(), style.LineHeight))
}

// renderCommand draws a command typed to the CLI.
func (a *App) renderCommand(p theme.Palette, sess core.Session, it core.ChatItem) {
	ui.Column().FillWidth().Items(ui.End).PadLeft(theme.UserBubbleLeftInset).Gap(3.25).Children(func() {
		ui.Column().MaxWidthPercent(100).Shrink(1).Radius(theme.RadiusBubble).Background(p.ChatUserBg).PadSides(6.5, 11.375, 6.5, 11.375).Children(func() {
			ui.Wrap(strings.TrimSpace(it.Text)).FontSize(theme.FontBody).LineHeight(20.15).Mono().Color(p.ChatUserFg)
		})
		if !it.OnTerminal {
			return
		}
		ui.Row().Items(ui.Center).Gap(4.875).Children(func() {
			ui.Text(i18n.T("herdr.chat.commandOnTerminal", "Shown on the terminal")).FontSize(theme.FontMeta).Color(p.MutedForeground.WithAlpha(.8))
			if sess.Archived {
				return
			}
			label := i18n.T("herdr.pane.showScreen", "Show terminal")
			b := ui.ButtonBase(label).Gap(3.25).Items(ui.Center)
			over := ui.Look{}.Color(p.Foreground)
			b.Children(func() {
				ui.Icon(iconTerminal).Size(9.75, 9.75).Color(p.MutedForeground).StateFrom(b).Hover(over)
				ui.Text(label).FontSize(theme.FontMeta).Weight(gfx.WeightMedium).Color(p.MutedForeground).StateFrom(b).Hover(over)
			})
			if b.Clicked() {
				a.SetViewMode(ViewTerminal)
			}
		})
	})
}

func (a *App) renderCommandOutput(p theme.Palette, ps *paneState, it core.ChatItem) {
	ui.Column().MinWidth(0).MaxWidthPercent(100).Items(ui.Start).Gap(3.25).Children(func() {
		a.renderOutput(p, ps, "out:"+it.ID, it.Text, p.MutedForeground)
	})
}

// renderOutput draws what a program printed, the first lines of it when it is
// long.
func (a *App) renderOutput(p theme.Palette, ps *paneState, key, text string, ink gfx.Color) {
	const shown = 12
	text = untab(strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), "\n "))
	long := strings.Count(text, "\n") >= shown || len(text) > 1500
	open := ps.unfolded(key, false)
	if long && !open {
		lines := strings.SplitN(text, "\n", shown+1)
		text = strings.Join(lines[:min(len(lines), shown)], "\n")
		if r := []rune(text); len(r) > 1500 {
			text = string(r[:1500])
		}
		text += "\n…"
	}
	ui.Column().MaxWidthPercent(100).MinWidth(0).Radius(8).Border(1, p.Border.WithAlpha(.6)).Background(p.Muted.WithAlpha(.4)).PadSides(6.5, 9.75, 6.5, 9.75).Children(func() {
		ui.Wrap(text).FontSize(11.5).LineHeight(17.25).Mono().Color(ink)
	})
	if long {
		more := i18n.T("herdr.chat.outputMore", "Show all")
		if open {
			more = i18n.T("herdr.chat.outputLess", "Show less")
		}
		renderMore(p, ps, key, more, open)
	}
}

// renderMore is the link that unfolds the rest of key.
func renderMore(p theme.Palette, ps *paneState, key, label string, open bool) {
	ui.Key("more-" + key)
	b := ui.ButtonBase(label).Self(ui.Start)
	b.Children(func() {
		ui.Text(label).FontSize(theme.FontMeta).Color(p.MutedForeground).StateFrom(b).Hover(ui.Look{}.Color(p.Foreground))
	})
	if b.Clicked() {
		ps.fold(key, open, b)
	}
}

func (a *App) renderRecap(p theme.Palette, ps *paneState, it core.ChatItem, width float32) {
	ui.Column().FillWidth().Radius(theme.RadiusCard).Border(1, p.Border.WithAlpha(.6)).Background(p.Muted.WithAlpha(.4)).PadSides(8.125, 11.375, 8.125, 11.375).Gap(3.25).Children(func() {
		ui.Row().Gap(4.875).Items(ui.Center).Children(func() {
			ui.Icon(iconHistory).Size(11.375, 11.375).Color(p.MutedForeground)
			ui.Text(i18n.T("herdr.chat.recap", "Recap")).FontSize(theme.FontMeta).Weight(gfx.WeightMedium).Color(p.MutedForeground)
		})
		a.renderMarkdown(p, ps, it.ID, strings.TrimSpace(it.Text), width-24.75, true)
	})
}

func (a *App) renderTeammate(p theme.Palette, ps *paneState, it core.ChatItem, width float32) {
	text, preview, from := strings.TrimSpace(it.Text), strings.TrimSpace(it.Summary), it.From
	if preview == "" {
		preview, _, _ = strings.Cut(text, "\n")
	}
	if from == "" {
		from = "?"
	}
	key := "mate:" + it.ID
	open := ps.unfolded(key, false)
	ui.Column().FillWidth().Radius(10).Border(1, p.Border.WithAlpha(.7)).Background(p.Muted.WithAlpha(.35)).Clip().Children(func() {
		title := i18n.T("herdr.chat.teammateMessage", "Message from @{{name}}", "name", from)
		b := ui.ButtonBase(title).FillWidth().Gap(6.5).Items(ui.Center).PadSides(6.5, 9.75, 6.5, 9.75).Hover(ui.Look{}.Background(p.Hover))
		b.Children(func() {
			ui.Icon(iconMessages).Size(11.375, 11.375).Color(p.MutedForeground).Shrink(0)
			ui.Text(title).FontSize(theme.FontControl).Weight(gfx.WeightSemibold).Color(p.Foreground).Shrink(0)
			if open {
				ui.Spacer()
			} else {
				ui.Text(preview).FontSize(theme.FontControl).Color(p.MutedForeground).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
			}
			renderChevron(p, open, p.MutedForeground)
		})
		if b.Clicked() {
			ps.fold(key, open, b)
		}
		if open {
			ui.Container().FillWidth().Height(1).Background(p.Border.WithAlpha(.7))
			ui.Column().FillWidth().PadSides(8.125, 9.75, 8.125, 9.75).Children(func() {
				a.renderMarkdown(p, ps, it.ID, text, width-21.5, true)
			})
		}
	})
}

// renderNoticeItem draws a line of the CLI's own: news of its background work as
// a card, a short one between two hairlines, a long one in a box.
func (a *App) renderNoticeItem(p theme.Palette, ps *paneState, it core.ChatItem, width float32) {
	text := strings.TrimSpace(it.Text)
	if ev, ok := parseNotice(text); ok {
		renderNoticeEvent(p, it, ev)
		return
	}
	if len([]rune(text)) <= 80 && !strings.Contains(text, "\n") {
		ui.Row().FillWidth().Items(ui.Center).Gap(9.75).PadY(1.625).Children(func() {
			ui.Container().Grow(1).Height(1).Background(p.Border.WithAlpha(p.Border.Alpha * .6))
			ui.Text(noticeText(text)).FontSize(11.5).Color(p.MutedForeground.WithAlpha(.8)).Ellipsis().MaxWidthPercent(70).Shrink(1).MinWidth(0)
			ui.Container().Grow(1).Height(1).Background(p.Border.WithAlpha(p.Border.Alpha * .6))
		})
		return
	}
	key := "notice:" + it.ID
	open := ps.unfolded(key, false)
	long := strings.Count(text, "\n") >= 4 || len([]rune(text)) > 240
	ui.Column().FillWidth().Radius(10).Border(1, p.Border.WithAlpha(.6)).Background(p.Muted.WithAlpha(.3)).PadSides(8, 11, 8, 11).Gap(4).Children(func() {
		body := ui.Wrap(text).FontSize(theme.FontControl).LineHeight(20).Color(p.MutedForeground).FillWidth()
		if !long {
			return
		}
		more := i18n.T("herdr.chat.outputLess", "Show less")
		if !open {
			body.MaxLines(4)
			more = i18n.T("herdr.chat.outputMore", "Show all")
		}
		renderMore(p, ps, key, more, open)
	})
}

// noticeText is a notice our reading of the transcript words, in the language of
// the views.
func noticeText(text string) string {
	switch text {
	case "Interrupted":
		return i18n.T("lithe.notice.interrupted", "Interrupted")
	case "Context compacted":
		return i18n.T("lithe.notice.compacted", "Context compacted")
	}
	return text
}

func renderNoticeEvent(p theme.Palette, it core.ChatItem, ev noticeEvent) {
	subject := iconLayers
	switch ev.subject {
	case noticeCommand:
		subject = iconTerminal
	case noticeAgent:
		subject = iconUsers
	case noticeMonitor:
		subject = iconMonitor
	}
	badge, ink := iconCircleDot, p.MutedForeground
	state, edge := p.MutedForeground, p.Border.WithAlpha(.6)
	switch ev.state {
	case noticeDone:
		badge, ink = iconCircleCheck, p.DiffAddFg
	case noticeFailed:
		badge, ink, state, edge = iconCircleX, p.DiffDelFg, p.DiffDelFg, p.Destructive.WithAlpha(.35)
	case noticeWaiting:
		badge = iconHourglass
	case noticeStopped:
		badge = iconCircleStop
	}
	ui.Row().FillWidth().Items(ui.Center).Gap(10).PadSides(8.5, 12, 8.5, 10).Radius(theme.RadiusCard).Background(p.Card).Border(1, edge).Children(func() {
		renderTile(p, subject, badge, ink)
		ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(ev.name).FontSize(theme.FontBody).Weight(gfx.WeightMedium).Color(p.Foreground).Ellipsis().FillWidth().MinWidth(0).
				HitWith(ui.ID(), "", gfx.HitOptions{Presentational: true}).Tooltip(ev.name)
			meta := ev.subjectLabel()
			if !it.Time.IsZero() {
				meta += " · " + it.Time.Local().Format("15:04")
			}
			ui.Row().FillWidth().MinWidth(0).Gap(5).Children(func() {
				ui.Text(ev.stateLabel()).FontSize(11.5).Color(state).Ellipsis().Shrink(1).MinWidth(0)
				ui.Text("· " + meta).FontSize(11.5).Color(p.MutedForeground).Shrink(0)
			})
		})
	})
}

// renderTile draws what a card is about, with how it went at the corner.
func renderTile(p theme.Palette, subject, badge gfx.Icon, ink gfx.Color) {
	ui.Container().Size(28, 28).Radius(8).Background(p.Muted.WithAlpha(.7)).Center().Shrink(0).Children(func() {
		ui.Icon(subject).Size(13, 13).Color(p.MutedForeground)
		ui.Container().Absolute().Right(-3).Bottom(-3).Size(14, 14).Radius(theme.RadiusPill).Background(p.Card).Center().Children(func() {
			ui.Icon(badge).Size(12, 12).Color(ink)
		})
	})
}

// sendQueuedRest is how long Send now rests after a press while the same
// messages still wait: a second press would only repeat the key.
const sendQueuedRest = 10 * time.Second

// renderQueued draws the messages sent while the CLI works, until it takes them.
func (a *App) renderQueued(p theme.Palette, ps *paneState, sess core.Session) {
	ids := ""
	for _, q := range sess.Queued {
		ids += q.ID + "\x00"
	}
	ui.Column().FillWidth().Items(ui.End).PadLeft(theme.UserBubbleLeftInset).Gap(4.875).PadBottom(groupGap).Children(func() {
		ui.Row().Items(ui.Center).Gap(3.25).Children(func() {
			ui.Icon(iconClock).Size(9.75, 9.75).Color(p.MutedForeground)
			ui.Text(i18n.N("herdr.chat.queued", len(sess.Queued), "Queued", "{{count}} queued")).FontSize(11.5).Weight(gfx.WeightMedium).Color(p.MutedForeground)
			if sess.Agent != core.AgentClaude || !sess.Attached {
				return // the others have no key for it
			}
			ui.Text("·").FontSize(11.5).Color(p.MutedForeground.WithAlpha(.6))
			label := i18n.T("herdr.chat.sendQueuedNow", "Send now")
			left := sendQueuedRest - time.Since(ps.queuedAt)
			resting := ps.queuedIDs == ids && left > 0
			b := ui.ButtonBase(label)
			if resting {
				b.Opacity(.5)
				ui.Canvas().RequestFrameIn(left)
			}
			b.Children(func() {
				ui.Text(label).FontSize(11.5).Weight(gfx.WeightMedium).Color(p.MutedForeground).StateFrom(b).Hover(ui.Look{}.Color(p.Foreground))
			})
			if b.Clicked() && !resting {
				ps.queuedAt, ps.queuedIDs = time.Now(), ids
				a.background(func(context.Context) error { return a.backend.SendTerminalKeys(sess.ID, "ctrl+x", "ctrl+s") }, func(err error) {
					if !a.report(err) {
						ps.queuedAt = time.Time{}
					}
				})
			}
		})
		for _, q := range sess.Queued {
			ui.Column().MaxWidthPercent(100).Shrink(1).Radius(theme.RadiusBubble).Border(1, p.Border.WithAlpha(.7)).Background(p.Canvas).PadSides(6.5, 9.75, 6.5, 9.75).Children(func() {
				ui.Wrap(sentText(q.Text)).FontSize(theme.FontBody).LineHeight(19).MaxLines(3).Color(p.MutedForeground)
			})
		}
	})
}
