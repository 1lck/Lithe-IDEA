package ui

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	mdparser "github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
	uimarkdown "github.com/vivaui/viva/ui/markdown"
	"github.com/vivaui/viva/ui/messagescroller"

	"alma-herdr/core"
	"alma-herdr/theme"
)

// mdCacheEntry caches the measured pixel height and Viva ui/markdown.State for
// an assistant message so Frame 1 lays out with exact height and zero jump.
type mdCacheEntry struct {
	src    string
	width  float32
	mode   theme.Mode
	height float32
	doc    mdparser.Document
	state  uimarkdown.State
}

// chatBlock is either a single non-step ChatItem or a contiguous StepsGroup.
type chatBlock struct {
	isSteps bool
	item    core.ChatItem
	group   core.StepGroup
}

func groupChatItems(items []core.ChatItem) []chatBlock {
	var blocks []chatBlock
	for i := 0; i < len(items); {
		if core.IsStepItem(items[i]) {
			start := i
			for i < len(items) && core.IsStepItem(items[i]) {
				i++
			}
			blocks = append(blocks, chatBlock{
				isSteps: true,
				group:   core.BuildStepGroup(items[start:i]),
			})
			continue
		}
		blocks = append(blocks, chatBlock{item: items[i]})
		i++
	}
	return blocks
}

// pastEnd is an offset below any content; layout clamps it to the last screen.
const pastEnd float32 = 1e7

// renderChatPane renders the scrollable chat stream (messagescroller + markdown),
// interactive PromptBanner / Working Capsule, and unified Composer.
func (a *App) renderChatPane(p theme.Palette, sess core.Session) {
	ps := a.pane(sess.ID)
	page := a.backend.ChatPage(sess.ID, ps.chatLimit)
	blocks := groupChatItems(page.Items)

	// New content changes the height only once it is laid out, a paint later.
	newest := ""
	if n := len(page.Items); n > 0 {
		last := page.Items[n-1]
		newest = fmt.Sprintf("%s/%d/%d", last.ID, len(last.Text), page.Total)
	}
	if newest != ps.lastMessageSeen {
		ps.lastMessageSeen = newest
		ps.settleFrames = 3
	}

	// A readable measure, centered where there is more room.
	pad := float32(24)
	if a.narrow() {
		pad = 12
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
	}
	if ps.settleFrames > 0 {
		ps.settleFrames--
		ui.Canvas().RequestFrame()
	}

	ps.scroller.Content = func() {
		ui.Column().
			FillWidth().
			Items(ui.Center).
			PadSides(18, pad, 18, pad).
			Children(func() {
				ui.Column().
					Width(contentW).
					Gap(14).
					Children(func() {
						if page.HasOlder {
							ui.Row().FillWidth().Center().PadBottom(4).Children(func() {
								older := ui.ButtonBase("Load earlier messages").
									Height(26).
									PadX(12).
									Radius(theme.RadiusPill).
									Border(1, p.Border).
									Background(p.Canvas).
									Hover(ui.Look{}.Background(p.Hover)).
									Children(func() {
										ui.Text("Load earlier messages").
											FontSize(theme.FontMeta).
											Color(p.ControlForeground)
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

						if len(blocks) == 0 {
							ui.Column().FillWidth().PadSides(36, 12, 24, 12).Center().Gap(6).Children(func() {
								renderAgentPill(p, sess.Agent)
								ui.Text("Start a conversation with " + sess.Agent.DisplayName()).
									FontSize(theme.FontProse).
									Weight(gfx.WeightMedium).
									Color(p.Foreground)
								ui.Text("Messages, diffs, tool steps, and interactive prompts render here.").
									FontSize(theme.FontBody).
									Color(p.MutedForeground)
							})
						}

						for i, blk := range blocks {
							if blk.isSteps {
								a.renderStepsGroup(p, ps, blk.group, i)
								continue
							}
							a.renderChatItem(p, ps, sess, blk.item, contentW)
						}

						// Queued messages sent while agent is working
						if len(sess.Queued) > 0 {
							a.renderQueuedStack(p, sess.Queued)
						}
					})
			})
	}

	ui.Column().Basis(0).Grow(1).FillWidth().Clip().Children(func() {
		messagescroller.View("Conversation", &ps.scroller).FillWidth().Basis(0).Grow(1).Clip()

		// Bottom dock: PromptBanner or Working Capsule + Unified Composer
		ui.Column().
			FillWidth().
			Items(ui.Center).
			PadSides(6, pad, 12, pad).
			Background(p.Canvas).
			Shrink(0).
			Children(func() {
				ui.Column().Width(contentW).Gap(8).Children(func() {
					if sess.PendingPrompt != nil {
						a.renderPromptBanner(p, sess, ps, sess.PendingPrompt)
					} else if sess.Status == core.StatusWorking && !sess.External {
						a.renderWorkingCapsule(p, sess)
					} else if sess.Suggestion != "" && strings.TrimSpace(ps.draft) == "" {
						a.renderSuggestionChip(p, sess, ps)
					}
					a.renderComposer(p, sess, ps)
				})
			})
	})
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

func (a *App) renderChatItem(p theme.Palette, ps *paneState, sess core.Session, it core.ChatItem, contentW float32) {
	ui.Key("item-" + it.ID)
	switch it.Kind {
	case core.ItemUser:
		a.renderUserBubble(p, sess, it)
	case core.ItemAssistant:
		a.renderAssistantProse(p, ps, it, contentW)
	case core.ItemNotice:
		a.renderNoticeItem(p, it)
	case core.ItemRecap:
		a.renderRecapItem(p, ps, it, contentW)
	case core.ItemTeammate:
		a.renderTeammateItem(p, ps, it, contentW)
	}
}

// renderUserBubble draws the right-aligned muted user bubble (radius 13, left inset 39px).
//
// A message sent from here is dimmed until the CLI has written it to its
// transcript. Some never get there (/status and other local commands), so after
// a while the bubble says where to look.
func (a *App) renderUserBubble(p theme.Palette, sess core.Session, it core.ChatItem) {
	fg, caption := p.ChatUserFg, ""
	switch {
	case it.OnTerminal && it.Queued:
		fg, caption = fg.WithAlpha(0.6), "Waiting to send"
	case it.OnTerminal:
		fg = fg.WithAlpha(0.6)
		if sess.Status != core.StatusWorking && time.Since(it.Time) > 8*time.Second {
			caption = "Not in the conversation log. The answer, if any, is in Terminal"
		}
	case it.Queued:
		caption = "Sent while working"
	}
	ui.Column().
		FillWidth().
		Items(ui.End).
		PadLeft(theme.UserBubbleLeftInset).
		Gap(4).
		Children(func() {
			ui.Column().
				MaxWidthPercent(88).
				Radius(theme.RadiusBubble).
				Background(p.ChatUserBg).
				PadSides(9, 13, 9, 13).
				Children(func() {
					ui.Wrap(it.Text).
						FontSize(13.5).
						LineHeight(20.5).
						Color(fg)
				})
			if caption != "" {
				ui.Row().Items(ui.Center).Gap(4).Children(func() {
					ui.Icon(iconClock).Size(10, 10).Color(p.MutedForeground)
					ui.Text(caption).FontSize(theme.FontMeta).Color(p.MutedForeground)
				})
			}
		})
}

// renderAssistantProse draws frameless 15px/1.7 article prose using Viva's ui/markdown.View.
func (a *App) renderAssistantProse(p theme.Palette, ps *paneState, it core.ChatItem, contentW float32) {
	st := a.markdownStateFor(p, ps, it.ID, it.Text, contentW)
	h := max(st.Height(), 26)
	ui.Column().FillWidth().Children(func() {
		uimarkdown.View("Assistant message", st).FillWidth().Height(h)
	})
}

func (a *App) markdownStateFor(p theme.Palette, ps *paneState, key, src string, width float32) *uimarkdown.State {
	style := p.MarkdownStyle()
	style.Highlight = highlightCodeLine
	look := p.MarkdownLook()

	// Reuse or build cached md state in ps.markdownCache.
	st := ps.markdownCache[key]
	if st == nil {
		st = &uimarkdown.State{}
		ps.markdownCache[key] = st
	}
	needsLayout := st.Source != src || st.Style.Size != style.Size || st.Style.LineHeight != style.LineHeight || st.Look.Text != look.Text || st.Height() <= 0
	st.Source = src
	st.Style = style
	st.Look = look
	if needsLayout && width > 0 {
		var doc mdparser.Document
		doc.Parse(src)
		st.View.Layout(ui.Canvas(), style, &doc, width)
	}
	return st
}

// renderStepsGroup implements Alma Herdr's frameless StepsGroup:
// NO card boxes! Contiguous thinking + tool calls collapse into one quiet row
// ("Read 1 file, searched once   4m 00s  >"); expanding reveals a 1px left
// hairline rail with 26px flat tool rows; clicking a tool opens indented details
// (code block / line-numbered red-green Diff / key-value fields — never raw JSON).
func (a *App) renderStepsGroup(p theme.Palette, ps *paneState, group core.StepGroup, idx int) {
	if len(group.Items) == 0 {
		return
	}
	groupID := group.Items[0].ID
	if groupID == "" {
		groupID = fmt.Sprintf("steps-%d", idx)
	}
	open := ps.expandedSteps[groupID]

	ui.Key("steps-" + groupID)
	ui.Column().FillWidth().Gap(4).Children(func() {
		// Collapsed / toggle header row — quiet frameless text line (no card border!)
		summary := group.Summary
		if summary == "" {
			summary = "Worked"
		}
		dur := core.FormatStepDuration(group.Duration)

		hdr := ui.ButtonBase(summary).
			Self(ui.Start).
			Height(24).
			PadSides(0, 6, 0, 2).
			Radius(theme.RadiusControl).
			Items(ui.Center).
			Gap(5).
			Hover(ui.Look{}.Background(p.Hover.WithAlpha(0.45)))

		hdr.Children(func() {
			if group.Running {
				ui.Spinner().Size(10.5, 10.5).Color(p.MutedForeground).Shrink(0)
			} else {
				ui.Icon(iconActivity).Size(11.5, 11.5).Color(p.MutedForeground.WithAlpha(0.85)).Shrink(0)
			}
			ui.Text(summary).
				FontSize(theme.FontBody).
				Color(p.MutedForeground)
			if dur != "" && !group.Running {
				ui.Text(dur).
					FontSize(theme.FontBody).
					Mono().
					Color(p.MutedForeground.WithAlpha(0.65)).
					PadLeft(3)
			}
			if group.HasError {
				ui.Icon(iconAlertCircle).Size(11, 11).Color(p.Destructive).Shrink(0)
			}
			chev := iconChevronRight
			if open {
				chev = iconChevronDown
			}
			ui.Icon(chev).Size(10.5, 10.5).Color(p.MutedForeground.WithAlpha(0.75)).Shrink(0)
		})
		if hdr.Clicked() {
			ps.expandedSteps[groupID] = !open
			ps.toggled(hdr, !open)
		}

		// Expanded rail: 1px left hairline + flat 26px tool rows & thinking items
		if open {
			ui.Row().FillWidth().PadSides(2, 0, 4, 6).Gap(8).Children(func() {
				// 1px vertical hairline rail
				ui.Container().Width(1).FillHeight().Background(p.Border).Shrink(0)

				// Flat rows beside the rail
				ui.Column().Grow(1).Gap(2).Children(func() {
					for _, it := range group.Items {
						if it.Kind == core.ItemThinking {
							a.renderStepThinking(p, ps, it)
						} else if it.Kind == core.ItemTool && it.Tool != nil {
							a.renderToolRow(p, ps, it.Tool)
						}
					}
				})
			})
		}
	})
}

func (a *App) renderStepThinking(p theme.Palette, ps *paneState, it core.ChatItem) {
	open := ps.expandedThinks[it.ID]
	ui.Key("think-" + it.ID)
	ui.Column().FillWidth().Gap(3).Children(func() {
		btn := ui.ButtonBase("Thought").
			Self(ui.Start).
			Height(24).
			PadX(6).
			Radius(theme.RadiusControl).
			Items(ui.Center).
			Gap(4).
			Hover(ui.Look{}.Background(p.Hover.WithAlpha(0.5))).
			Children(func() {
				ui.Text("Thought").FontSize(theme.FontControl).Color(p.MutedForeground)
				chev := iconChevronRight
				if open {
					chev = iconChevronDown
				}
				ui.Icon(chev).Size(10, 10).Color(p.MutedForeground.WithAlpha(0.75))
			})
		if btn.Clicked() {
			ps.expandedThinks[it.ID] = !open
			ps.toggled(btn, !open)
		}
		if open && strings.TrimSpace(it.Text) != "" {
			ui.Column().FillWidth().PadSides(2, 8, 4, 8).Children(func() {
				ui.Wrap(it.Text).
					FontSize(theme.FontControl).
					LineHeight(19).
					Color(p.MutedForeground)
			})
		}
	})
}

// renderToolRow renders one 26px flat tool row (NO card box!) with icon + tool
// name + mono gist + status icon; clicking reveals indented detail (Diff / Code / KV fields).
func (a *App) renderToolRow(p theme.Palette, ps *paneState, tc *core.ToolCall) {
	open := ps.expandedTools[tc.ID]
	gist := tc.Summary
	if gist == "" {
		gist = tc.FilePath
	}
	if gist == "" {
		gist = cleanSingleLine(tc.Command)
	}
	label := tc.Name
	if gist != "" {
		label += " " + gist
	}

	ui.Key("tool-" + tc.ID)
	ui.Column().FillWidth().Children(func() {
		row := ui.ButtonBase(label).
			FillWidth().
			Height(theme.ToolRowHeight).
			PadX(7).
			Radius(theme.RadiusRow).
			Items(ui.Center).
			Gap(7).
			Hover(ui.Look{}.Background(p.Hover.WithAlpha(0.55))).
			Pressed(ui.Look{}.Background(p.Selected))

		nameColor := p.Foreground.WithAlpha(0.84)
		if tc.IsError {
			nameColor = p.Destructive
		}
		row.Children(func() {
			ui.Icon(toolIcon(tc.Name)).Size(12, 12).Color(p.MutedForeground.WithAlpha(0.85)).Shrink(0)
			ui.Text(tc.Name).
				FontSize(theme.FontControl).
				Weight(gfx.WeightMedium).
				Color(nameColor).
				Shrink(0)
			if gist != "" {
				ui.Text(gist).
					FontSize(theme.FontSub).
					Mono().
					Color(p.MutedForeground).
					Ellipsis().
					Grow(1).
					Shrink(1)
			} else {
				ui.Spacer()
			}
			// Status glyph
			switch {
			case !tc.Done:
				ui.Spinner().Size(11, 11).Color(p.MutedForeground).Shrink(0)
			case tc.IsError:
				ui.Icon(iconAlertCircle).Size(12, 12).Color(p.Destructive).Shrink(0)
			default:
				ui.Icon(iconCheck).Size(12, 12).Color(p.StatusDone).Shrink(0)
			}
		})
		if row.Clicked() {
			ps.expandedTools[tc.ID] = !open
			ps.toggled(row, !open)
		}

		// Indented tool detail (under tool name — Diff / Code block / Key-Value fields, never raw JSON)
		if open {
			ui.Column().
				FillWidth().
				PadSides(4, 8, 8, 25).
				Gap(8).
				Children(func() {
					a.renderToolDetail(p, tc)
				})
		}
	})
}

func (a *App) renderToolDetail(p theme.Palette, tc *core.ToolCall) {
	// 1. Structured Diff (Edit / MultiEdit / apply_patch)
	if tc.Diff != nil {
		a.renderToolDiff(p, tc.Diff)
	} else if strings.TrimSpace(tc.Command) != "" {
		// 2. Shell command code block
		a.renderMonoCodeBlock(p, tc.Command, "bash")
	} else {
		// 3. Human-readable key-value fields (NEVER raw JSON)
		fields := resolvedToolFields(tc)
		if len(fields) > 0 {
			ui.Column().FillWidth().Gap(3).Children(func() {
				for _, f := range fields {
					ui.Row().FillWidth().Gap(10).Items(ui.Start).Children(func() {
						ui.Text(f.Key).
							FontSize(theme.FontSub).
							Color(p.MutedForeground).
							Width(84).
							Shrink(0)
						val := ui.Wrap(f.Value).
							FontSize(theme.FontSub).
							LineHeight(17.5).
							Color(p.Foreground.WithAlpha(0.86)).
							Grow(1)
						if f.Mono {
							val.Mono()
						}
					})
				}
			})
		}
	}

	// Tool result output (clean monospace block)
	if tc.HasResult && strings.TrimSpace(tc.Result) != "" {
		resColor := p.MutedForeground
		if tc.IsError {
			resColor = p.Destructive
		}
		ui.Column().
			FillWidth().
			PadSides(7, 10, 7, 10).
			Radius(theme.RadiusControl).
			Background(p.CodeBlockBg).
			Border(1, p.CodeBlockEdge).
			Children(func() {
				ui.Wrap(truncateLines(tc.Result, 14)).
					FontSize(12).
					LineHeight(18).
					Mono().
					Color(resColor)
			})
	}
}

// renderToolDiff draws line-numbered Morandi red/green diff rows (#b17d78@15% del / #87ae8d@15% add).
func (a *App) renderToolDiff(p theme.Palette, d *core.ToolDiff) {
	lines := buildToolDiffLines(d)
	ui.Column().
		FillWidth().
		Radius(theme.RadiusControl).
		Border(1, p.CodeBlockEdge).
		Background(p.CodeBlockBg).
		Clip().
		Children(func() {
			if d.Path != "" {
				ui.Row().
					FillWidth().
					PadSides(5, 10, 5, 10).
					Children(func() {
						ui.Text(d.Path).
							FontSize(theme.FontMeta).
							Mono().
							Color(p.MutedForeground).
							Ellipsis()
					})
				ui.Container().FillWidth().Height(1).Background(p.CodeBlockEdge)
			}
			ui.Column().FillWidth().PadY(3).Children(func() {
				for _, l := range lines {
					var rowBg gfx.Color
					numStr := ""
					mark := " "
					numColor := p.MutedForeground.WithAlpha(0.65)
					textColor := p.Code.Text
					switch l.op {
					case '-':
						rowBg = p.DiffDelBg
						numStr = strconv.Itoa(l.oldLine)
						mark = "-"
						numColor = p.DiffDelFg
						textColor = p.Foreground
					case '+':
						rowBg = p.DiffAddBg
						numStr = strconv.Itoa(l.newLine)
						mark = "+"
						numColor = p.DiffAddFg
						textColor = p.Foreground
					default:
						numStr = strconv.Itoa(l.newLine)
					}
					row := ui.Row().FillWidth().MinHeight(18).PadSides(1, 8, 1, 6).Gap(8).Items(ui.Start)
					if rowBg.Alpha > 0 {
						row = row.Background(rowBg)
					}
					row.Children(func() {
						ui.Text(fmt.Sprintf("%3s %s", numStr, mark)).
							FontSize(11.5).
							Mono().
							Color(numColor).
							Width(38).
							Shrink(0)
						ui.Wrap(l.text).
							FontSize(11.5).
							LineHeight(17).
							Mono().
							Color(textColor).
							Grow(1)
					})
				}
			})
		})
}

func (a *App) renderMonoCodeBlock(p theme.Palette, code, _ string) {
	ui.Column().
		FillWidth().
		Radius(theme.RadiusControl).
		Border(1, p.CodeBlockEdge).
		Background(p.CodeBlockBg).
		PadSides(8, 11, 8, 11).
		Children(func() {
			ui.Wrap(code).
				FontSize(12.5).
				LineHeight(19).
				Mono().
				Color(p.Code.Text)
		})
}

func (a *App) renderNoticeItem(p theme.Palette, it core.ChatItem) {
	ui.Row().FillWidth().Items(ui.Center).Gap(10).PadY(2).Children(func() {
		ui.Container().Grow(1).Height(1).Background(p.LineSoft)
		ui.Column().MaxWidthPercent(80).Shrink(1).Children(func() {
			ui.Wrap(strings.TrimSpace(it.Text)).
				FontSize(theme.FontMeta).
				LineHeight(17).
				Color(p.MutedForeground)
		})
		ui.Container().Grow(1).Height(1).Background(p.LineSoft)
	})
}

func (a *App) renderRecapItem(p theme.Palette, ps *paneState, it core.ChatItem, contentW float32) {
	ui.Column().
		FillWidth().
		Radius(theme.RadiusCard).
		Border(1, p.Border).
		Background(p.CodeBlockBg).
		PadSides(9, 12, 9, 12).
		Gap(4).
		Children(func() {
			ui.Text("Recap").
				FontSize(theme.FontMeta).
				Weight(gfx.WeightMedium).
				Color(p.MutedForeground)
			a.renderAssistantProse(p, ps, it, contentW-26)
		})
}

func (a *App) renderTeammateItem(p theme.Palette, ps *paneState, it core.ChatItem, contentW float32) {
	open := ps.expandedMates[it.ID]
	from := it.From
	if from == "" {
		from = "teammate"
	}
	ui.Column().
		FillWidth().
		Radius(theme.RadiusCard).
		Border(1, p.Border).
		Background(p.CodeBlockBg).
		Clip().
		Children(func() {
			btn := ui.ButtonBase("Message from @" + from).
				FillWidth().
				Height(30).
				PadX(10).
				Items(ui.Center).
				Gap(6).
				Hover(ui.Look{}.Background(p.Hover.WithAlpha(0.5))).
				Children(func() {
					ui.Icon(iconUsers).Size(12, 12).Color(p.MutedForeground).Shrink(0)
					ui.Text("Message from @" + from).
						FontSize(theme.FontControl).
						Weight(gfx.WeightMedium).
						Color(p.Foreground)
					if !open && it.Summary != "" {
						ui.Text(it.Summary).FontSize(theme.FontControl).Color(p.MutedForeground).Ellipsis().Grow(1)
					} else {
						ui.Spacer()
					}
					chev := iconChevronRight
					if open {
						chev = iconChevronDown
					}
					ui.Icon(chev).Size(11, 11).Color(p.MutedForeground)
				})
			if btn.Clicked() {
				ps.expandedMates[it.ID] = !open
				ps.toggled(btn, !open)
			}
			if open {
				ui.Container().FillWidth().Height(1).Background(p.Border)
				ui.Column().FillWidth().PadSides(8, 12, 10, 12).Children(func() {
					a.renderAssistantProse(p, ps, it, contentW-26)
				})
			}
		})
}

func (a *App) renderQueuedStack(p theme.Palette, queued []core.QueuedMessage) {
	ui.Column().
		FillWidth().
		Items(ui.End).
		PadLeft(theme.UserBubbleLeftInset).
		Gap(4).
		Children(func() {
			ui.Row().Items(ui.Center).Gap(4).Children(func() {
				ui.Icon(iconClock).Size(10, 10).Color(p.MutedForeground)
				ui.Text(fmt.Sprintf("%d queued", len(queued))).FontSize(theme.FontMeta).Color(p.MutedForeground)
			})
			for _, q := range queued {
				ui.Column().
					MaxWidthPercent(84).
					Radius(theme.RadiusBubble).
					Border(1, p.Border).
					Background(p.Canvas).
					PadSides(7, 11, 7, 11).
					Children(func() {
						ui.Wrap(q.Text).FontSize(theme.FontBody).Color(p.MutedForeground)
					})
			}
		})
}

func resolvedToolFields(tc *core.ToolCall) []core.ToolField {
	if len(tc.Fields) > 0 {
		return tc.Fields
	}
	if len(tc.Input) == 0 {
		if tc.FilePath != "" {
			return []core.ToolField{{Key: "file_path", Value: tc.FilePath, Mono: true}}
		}
		return nil
	}
	keys := make([]string, 0, len(tc.Input))
	for k := range tc.Input {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]core.ToolField, 0, len(keys))
	for _, k := range keys {
		v := tc.Input[k]
		if v == nil {
			continue
		}
		str := strings.TrimSpace(fmt.Sprintf("%v", v))
		if str == "" {
			continue
		}
		out = append(out, core.ToolField{
			Key:   k,
			Value: str,
			Mono:  strings.Contains(k, "path") || strings.Contains(k, "cmd") || strings.Contains(k, "url") || strings.Contains(k, "pattern"),
		})
	}
	return out
}

func truncateLines(s string, maxLines int) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	if len(lines) <= maxLines {
		return s
	}
	return strings.Join(lines[:maxLines], "\n") + fmt.Sprintf("\n… (%d more lines)", len(lines)-maxLines)
}
