package ui

import (
	"fmt"
	"hash/maphash"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/messagescroller"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
)

// pastEnd is an offset below any content; layout clamps it to the last screen.
const pastEnd float32 = 1e7

// chatSeed hashes what a chat shows.
var chatSeed = maphash.MakeSeed()

// blocksOfPage is chatBlocks, made again only once something in items changed: a
// diff of every edit is not for each paint.
func (ps *paneState) blocksOfPage(items []core.ChatItem, working bool) []chatBlock {
	var h maphash.Hash
	h.SetSeed(chatSeed)
	fmt.Fprint(&h, working, len(items))
	for _, it := range items {
		fmt.Fprint(&h, "\x00", it.ID, it.Kind, len(it.Text), it.Queued, it.Time.UnixNano())
		if t := it.Tool; t != nil {
			fmt.Fprint(&h, t.Done, t.IsError, len(t.Result), len(t.Input), len(t.Summary), t.FinishedAt.UnixNano())
		}
	}
	if sum := h.Sum64(); ps.blocks == nil || sum != ps.blocksOf {
		ps.blocks, ps.blocksOf = chatBlocks(items, working), sum
	}
	return ps.blocks
}

// renderChatPane draws the conversation: its messages, what the agent waits for
// or does, and the box to write in.
func (a *App) renderChatPane(p theme.Palette, sess core.Session) {
	ps := a.pane(sess.ID)
	page := a.backend.ChatPage(sess.ID, ps.chatLimit)
	working := sess.Status == core.StatusWorking
	blocks := ps.blocksOfPage(page.Items, working || sess.PendingPrompt != nil)

	// New content changes the height only once it is laid out, a paint later.
	newest := ""
	if n := len(page.Items); n > 0 {
		last := page.Items[n-1]
		newest = fmt.Sprintf("%s/%d/%d", last.ID, len(last.Text), page.Total)
	}
	if newest != ps.lastMessageSeen {
		ps.lastMessageSeen = newest
		ps.settleFrames = 3
		if ps.scrollToEnd {
			ps.rail.pin = ""
		}
	}

	// A readable measure, centered where there is more room.
	pad := float32(24)
	if a.narrow() {
		pad = 12
	}
	rail := a.buildRail(ps, sess, page)
	if rail {
		pad = 34 // so that no message is under the marks
	}
	contentW := min(max(a.chatWidth-2*pad, 200), 780)

	contentH := ps.scroller.ContentHeight()
	if ps.anchorHeight > 0 && contentH > ps.anchorHeight {
		ps.scroller.Offset = ps.scroller.SettledOffset() + contentH - ps.anchorHeight
		ps.anchorHeight = 0
	}
	if end := contentH - ps.scroller.ViewportHeight(); ps.revealY > 0 {
		ps.scroller.Offset = max(0, min(end, ps.revealY))
		if ps.settleFrames <= 1 {
			ps.revealY = 0
		}
	} else if ps.scrollToEnd {
		ps.scroller.Offset = pastEnd
	} else {
		ps.rail.glide(ps, end)
	}
	if ps.settleFrames > 0 {
		ps.settleFrames--
		ui.Canvas().RequestFrame()
	}

	ps.scroller.Content = func() {
		ps.hoverTurn, ps.shown, ps.rail.marks = -1, ps.shown[:0], ps.rail.marks[:0]
		ui.Column().FillWidth().Items(ui.Center).PadSides(19.5, pad, 1.5, pad).Children(func() {
			ui.Column().FillWidth().MaxWidth(780).MinWidth(0).Children(func() {
				if page.HasOlder {
					a.renderLoadEarlier(p, ps, sess, page)
				}
				if len(blocks) == 0 && len(sess.Queued) == 0 {
					ui.Column().FillWidth().PadSides(36, 12, 24, 12).Center().Gap(6).Children(func() {
						renderAgentMark(p, sess.Agent, 26, false)
						ui.Text(i18n.T("lithe.chat.empty", "Start a conversation with {{name}}", "name", sess.Agent.DisplayName())).
							FontSize(theme.FontProse).Weight(gfx.WeightMedium).Color(p.Foreground)
						ui.Text(i18n.T("herdr.chat.noTranscriptYet", "The agent has not written anything in this session yet.")).
							FontSize(theme.FontBody).Color(p.MutedForeground)
					})
				}
				for i, b := range blocks {
					a.renderBlock(p, ps, sess, b, working && i == len(blocks)-1, contentW)
				}
				if len(sess.Queued) > 0 {
					a.renderQueued(p, ps, sess)
				}
			})
		})
	}

	ui.Column().Basis(0).Grow(1).FillWidth().Clip().Children(func() {
		ui.Column().FillWidth().Basis(0).Grow(1).MinHeight(0).Children(func() {
			messagescroller.View("Conversation", &ps.scroller).FillWidth().Basis(0).Grow(1).Clip()
			if ps.followed && !ps.scrollToEnd {
				ui.Canvas().RequestFrame() // the view leaves the end one frame later
			}
			ps.followed = ps.scrollToEnd
			above := float32(0)
			if !ps.scrollToEnd && ps.scroller.CanLater() {
				a.renderToBottom(p, ps, working)
				above = 34
			}
			if rail {
				a.renderRail(p, ps, sess, max(4, min(13, (a.chatWidth-contentW)/2-railTrack-4)))
			}
			a.renderNotice(p, above)
		})

		if sess.Archived {
			return // to be read only
		}
		ui.Column().
			FillWidth().
			Items(ui.Center).
			PadSides(6, pad, 12, pad).
			Background(p.Canvas).
			Shrink(0).
			Children(func() {
				ui.Column().FillWidth().MaxWidth(780).MinWidth(0).Gap(8).Children(func() {
					if sess.PendingPrompt != nil {
						a.renderPromptBanner(p, sess, ps, sess.PendingPrompt)
					} else if a.renderHealth(p, sess, ps) {
						// it says what the conversation waits for
					} else if working && !sess.External {
						a.renderWorking(p, sess, ps)
					} else if sess.Suggestion != "" && !sess.External && strings.TrimSpace(ps.draft) == "" && len(ps.attachedFiles) == 0 {
						a.renderSuggestion(p, sess, ps)
					}
					a.renderComposer(p, sess, ps, contentW)
				})
			})
	})
}

func (a *App) renderLoadEarlier(p theme.Palette, ps *paneState, sess core.Session, page core.ChatPage) {
	label := i18n.T("herdr.chat.loadEarlier", "Load earlier messages")
	ui.Row().FillWidth().Center().PadBottom(groupGap).Children(func() {
		older := ui.ButtonBase(label).Height(26).PadX(12).Center().Radius(theme.RadiusPill).Hover(ui.Look{}.Background(p.Hover))
		older.Children(func() {
			ui.Text(label).FontSize(12).Color(p.MutedForeground).StateFrom(older).Hover(ui.Look{}.Color(p.Foreground))
		})
		if older.Clicked() {
			if page.Start == 0 {
				a.backend.LoadOlder(sess.ID, 0, 60)
			}
			ps.chatLimit += 60
			ps.scrollToEnd = false
			ps.anchorHeight = ps.scroller.ContentHeight()
			ps.settleFrames = 3
		}
	})
}

// renderToBottom is the way back to the newest message; a dot says that the
// agent is still writing there.
func (a *App) renderToBottom(p theme.Palette, ps *paneState, working bool) {
	label := i18n.T("herdr.chat.toBottom", "Scroll to bottom")
	if working {
		label = i18n.T("chat.followLiveReply", "Follow live reply")
	}
	ui.Key("to-bottom")
	ui.Row().Absolute().Left(0).Right(0).Bottom(9.75).Justify(ui.Center).Children(func() {
		b := ui.ButtonBase(label).Tooltip(label).Height(26).MinWidth(26).Radius(13).Center().Gap(4).
			Background(p.Popover).Border(1, p.Border).Shadow(gfx.ShadowMD).Hover(ui.Look{}.Background(p.Muted))
		if working {
			b.PadSides(0, 8, 0, 7)
		}
		b.Children(func() {
			ui.Icon(iconArrowDown).Size(12, 12).Color(p.MutedForeground)
			if working {
				ui.Container().Size(5, 5).Radius(theme.RadiusPill).Background(p.StatusWorking)
			}
		})
		if b.Clicked() {
			ps.toEnd()
		}
	})
}

// A chat shows its last recentItems items, and more once the reader goes back.
// Up to keptItems of them stay when they return to the end; drawing all of a long
// conversation over and over takes too much.
const recentItems, keptItems = 80, 1000

// toEnd shows the newest message, and those that follow.
func (ps *paneState) toEnd() {
	ps.rail.letGo()
	ps.scrollToEnd, ps.settleFrames = true, 3
	if ps.chatLimit > keptItems {
		ps.chatLimit = recentItems
	}
}

// unfolded reports whether the user unfolded key; def is for one they did not
// touch.
func (ps *paneState) unfolded(key string, def bool) bool {
	if open, ok := ps.folds[key]; ok {
		return open
	}
	return def
}

// fold turns key over after a click on row, where it was open or not.
func (ps *paneState) fold(key string, open bool, row ui.Box) {
	ps.folds[key] = !open
	ps.toggled(row, !open)
}

// toggled follows up on a click that folded or unfolded a row. The view stops
// following new messages, so the row stays put. At the end of the stream the
// unfolded part would open out of sight: there the view moves down to show it,
// at most until the row is at the top.
func (ps *paneState) toggled(row ui.Box, open bool) {
	if open && ps.scrollToEnd {
		if view := ps.scroller.Geometry().Viewport; view.Height > 0 {
			ps.revealY = max(1, ps.scroller.SettledOffset()+row.Rect().Y-view.Y-8)
			ps.settleFrames = 3
		}
	}
	ps.scrollToEnd = false
}
