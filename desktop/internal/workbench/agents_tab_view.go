package workbench

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The frame of a conversation, by the room it has. The tool window and an editor tab both
// measure the width they give the conversation: narrow, it runs edge to edge as in the tool
// window; wider, the transcript and the prompt card are centered at a readable width with the
// prompt navigator floating over the transcript's left edge. An editor tab also has a header
// naming the conversation, and when it is wide enough the plan and changed files on its right.

const (
	// agentTabHeaderHeight is the height of an editor tab's header.
	agentTabHeaderHeight = 44
	// agentInspectorWidth is the default width of the plan and changes beside a wide conversation.
	agentInspectorWidth    = 288
	agentInspectorMinWidth = 220
	agentInspectorMaxWidth = 420
	agentCenterMinWidth    = 360
	// agentOverviewWidth is the floating overview's fixed width from prototype.html CSS line 721.
	agentOverviewWidth = 178
	// agentOverviewTop is the gap below the header in prototype.html CSS line 720.
	agentOverviewTop = 16
	// agentHeaderButtonSize is the height, and least width, of an editor tab header's buttons.
	agentHeaderButtonSize = 26
	// agentStreamComfortable and agentStreamWide bound the width of the centered transcript and
	// prompt card.
	agentStreamComfortable = 820
	agentStreamWide        = 840
	// agentTrackHeight is the height of the inspector's progress tracks.
	agentTrackHeight = 5
)

// agentStreamBounds is the width the transcript and the prompt card are centered at in a
// layout, zero when they run edge to edge, and how much further in from that width they stand
// on the left, clearing the floating navigator, and on the right.
func agentStreamBounds(layout agentLayout) (width, left, right float32) {
	switch layout {
	case agentLayoutTab:
		return agentStreamComfortable, 0, 0
	case agentLayoutWide:
		return agentStreamWide, 0, 0
	}
	return 0, 0, 0
}

// agentChatBody declares the conversation, in the Agent tool window or, inEditor, in an
// editor tab with its header and inspector. Its frame is the Agent root: the layout is
// measured there (agentLayoutAt) and passed down, capping the tool window's column at
// agentLayoutTab.
func (a *App) agentChatBody(p *project, conversation *agentConversation, inEditor bool) {
	conversation.pruneSelections()
	conversation.layRows()
	if conversation.list.Key == nil {
		conversation.list.Key = conversation.rowKey
	}
	ui.Part("frame")
	frame := ui.Container().Fill()
	conversation.frameBox = frame
	frame.Children(func() {
		layout := agentLayoutAt()
		if inEditor {
			a.agentTabLayout(p, conversation, layout)
			return
		}
		inspector := a.agentInspectorOf(conversation)
		if layout == agentLayoutWide && inspector.open {
			ui.Part("wide")
			a.agentShellDockedInspector(p, conversation, func() {
				a.agentChatColumn(p, conversation, min(layout, agentLayoutTab), false, true)
			})
			return
		}
		ui.Part("stack")
		ui.Stack().Fill().Children(func() {
			a.agentChatColumn(p, conversation, min(layout, agentLayoutTab), false, true)
			if inspector.open {
				a.agentShellInspectorOverlay(p, conversation)
			} else if layout == agentLayoutWide {
				a.agentOverviewCard(conversation)
			}
		})
	})
}

// agentDropArea makes box take the files dragged from the system onto a live or resumable
// conversation, which attaches them to the next prompt.
func (a *App) agentDropArea(box ui.Box, conversation *agentConversation) ui.Box {
	if !conversation.transcript.Live() && !a.canContinueDormant(conversation) {
		return box
	}
	a.dropAttachments(conversation)
	return box.DropFiles(&conversation.drop)
}

// agentChatColumn declares the conversation itself: the stream over the dock
// (agents_stream_region.go, agents_dock_region.go), in the layout of the Agent root around it.
// planDocked leaves the plan to the inspector beside it. In the tool window (sidebar) the
// changed files follow the dock once the agent's work has come to rest; they are the column's
// last child, so the stream and the dock keep their place and identity whether or not they show.
func (a *App) agentChatColumn(p *project, conversation *agentConversation, layout agentLayout, planDocked, sidebar bool) {
	column := a.agentDropArea(ui.Column().FillWidth().Grow(1).Shrink(1).MinHeight(0), conversation)
	column.Children(func() {
		a.agentStreamRegion(p, conversation, layout)
		a.agentDockRegion(p, conversation, layout, planDocked)
		if sidebar {
			a.agentSidebarDiff(p, conversation)
		}
	})
}

// agentInspector is the plan and changes shown with a conversation on one surface: the tool
// window has one and each editor tab its own, so showing or resizing it on one surface leaves
// the others as they were.
type agentInspector struct {
	// open shows the plan and changes beside the conversation when the root is wide, over it
	// when it is not.
	open bool
	// width and split track the docked panel; bodyRect and bodyWidth are the row it docks in as
	// last laid out, and derived the splitter position width gives in that row.
	width     float32
	split     ui.SplitterState
	bodyRect  gfx.Rect
	bodyWidth float32
	derived   float32
	bodyDraw  func(*ui.DrawContext)
}

// agentInspectorOf is the inspector of the surface showing conversation: its own while it is in
// an editor tab, the tool window's while it is in the tool window.
func (a *App) agentInspectorOf(conversation *agentConversation) *agentInspector {
	if conversation != nil && conversation.tab != 0 {
		return &conversation.inspector
	}
	return &a.agentsView.inspector
}

// capture adopts the position the docked splitter was dragged to.
func (in *agentInspector) capture() {
	if in.width == 0 {
		in.width = agentInspectorWidth
	}
	if in.split.Pos != in.derived && in.bodyWidth > 0 {
		in.adopt()
	}
}

// adopt records the splitter's position as the inspector's width.
func (in *agentInspector) adopt() {
	room := in.bodyWidth - shellSplitter
	maxWidth := min(agentInspectorMaxWidth, max(room-agentCenterMinWidth, agentInspectorMinWidth))
	in.width = min(max(room-in.split.Pos, agentInspectorMinWidth), maxWidth)
}

// splitKey moves the docked splitter by the arrow keys while it has focus.
func (in *agentInspector) splitKey(event gfx.KeyEvent) gfx.EventResult {
	r := in.split.Key(event)
	if r.Handled && in.bodyWidth > 0 {
		in.adopt()
	}
	return r
}

// agentTabSplitKey forwards keyboard arrow adjustments to the focused inspector splitter, of the
// tool window or of an editor tab.
func (v *agentsState) agentTabSplitKey(event gfx.KeyEvent) gfx.EventResult {
	if r := v.inspector.splitKey(event); r.Handled {
		return r
	}
	for _, conversation := range v.conversations {
		if r := conversation.inspector.splitKey(event); r.Handled {
			return r
		}
	}
	return gfx.EventResult{}
}

// agentTabLayout declares a conversation in an editor tab with its header and body.
func (a *App) agentTabLayout(p *project, conversation *agentConversation, layout agentLayout) {
	inspector := &conversation.inspector
	wide := layout == agentLayoutWide
	ui.Part("overview")
	ui.Column().Fill().Children(func() {
		ui.Part("header")
		a.agentTabHeader(p, conversation, layout)
		if !conversation.historyOpen && conversation.isDormantHistory() {
			ui.Part("banner")
			a.agentRecordBanner(p, conversation.history, a.language())
		}
		ui.Part("body-stack")
		ui.Stack().FillWidth().Grow(1).Shrink(1).MinHeight(0).Children(func() {
			if conversation.historyOpen {
				if conversation.historyPanel == nil {
					conversation.historyPanel = &agentHistory{}
				}
				ui.KeyInt(conversation.tab)
				ui.Column().Fill().Children(func() {
					agentHistoryView{a, conversation.historyPanel}.agentsHistoryPanel(p)
				})
				return
			}
			docked := wide && inspector.open
			ui.Part("body")
			ui.Row().Fill().Children(func() {
				if docked {
					ui.Part("docked")
					a.agentShellDockedInspector(p, conversation, func() {
						ui.Part("center")
						ui.Container().Grow(1).Shrink(1).MinWidth(0).FillHeight().Children(func() {
							a.agentChatColumn(p, conversation, layout, docked, false)
						})
					})
				} else {
					ui.Part("center")
					ui.Container().Grow(1).Shrink(1).MinWidth(0).FillHeight().Children(func() {
						a.agentChatColumn(p, conversation, layout, docked, false)
					})
				}
			})
			if !wide && inspector.open {
				a.agentShellInspectorOverlay(p, conversation)
			} else if wide && !inspector.open {
				a.agentOverviewCard(conversation)
			}
		})
	})
}

// agentHeaderLook sets the optional content and selected appearance of a header control.
type agentHeaderLook struct {
	text, count                string
	on, accent, wide, disabled bool
	iconSize                   float32
}

// agentHeaderButton puts the icon and any visible label inside one hit target, which also
// anchors popovers. The accessible name and tooltip can carry more detail than the label.
func (a *App) agentHeaderButton(label string, icon gfx.Icon, look agentHeaderLook) (ui.Box, bool) {
	t := a.agentTokens()
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	pad := float32(6)
	if look.wide {
		pad = 9
	}
	if look.accent {
		pad = 8
	}
	button := ui.ButtonBase(label).Height(agentHeaderButtonSize).MinWidth(agentHeaderButtonSize).PadX(pad).Gap(5).
		Radius(agentRadiusSM).Items(ui.Center).Justify(ui.Center).Shrink(0).Tooltip(label).Disabled(look.disabled).
		Hover(ui.Look{}.Background(t.surfaceHover)).Pressed(ui.Look{}.Background(t.surfaceActive)).
		Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
	ink, hoverInk := t.textSecondary, t.textPrimary
	if look.on || look.accent {
		button = button.Background(t.accentSoft)
		ink, hoverInk = t.accentText, t.accentText
	}
	if look.accent {
		button = button.Border(1, t.accentBorder).Hover(ui.Look{}.Background(t.accent))
		hoverInk = agentOnAccent
	}
	if look.disabled {
		ink, hoverInk = t.textMuted, t.textMuted
	}
	size := look.iconSize
	if size == 0 {
		size = 14
	}
	button.Children(func() {
		ui.Icon(icon).Size(size, size).Color(ink).Shrink(0).StateFrom(button).Hover(ui.Look{}.Color(hoverInk))
		if look.wide && look.text != "" {
			ui.Text(look.text).FontSize(11.5).Weight(gfx.WeightMedium).Color(ink).Shrink(0).
				StateFrom(button).Hover(ui.Look{}.Color(hoverInk))
		}
		if look.count != "" {
			a.agentCountPill(look.count, gfx.Color{}, gfx.Color{})
		}
	})
	return button, !look.disabled && button.Clicked()
}

// agentTabHeader declares an editor tab's header: the conversation switcher and the project's
// folder and branch; at its end the buttons for history, starting a new conversation, toggling
// the inspector with how many files changed, moving the conversation back into the tool window,
// and the menu of more.
func (a *App) agentTabHeader(p *project, conversation *agentConversation, layout agentLayout) {
	v := &a.agentsView
	lang := a.language()
	tones := a.agentTones()
	showLabels := layout >= agentLayoutTab
	ui.Column().FillWidth().Shrink(0).Children(func() {
		ui.Row().FillWidth().Height(agentTabHeaderHeight).PadSides(0, 18, 0, 18).Gap(8).Items(ui.Center).Children(func() {
			ui.Part("switcher")
			ui.Row().Grow(1).Shrink(1).MinWidth(0).Gap(7).Items(ui.Center).Children(func() {
				a.agentSwitcher(p, conversation)
				if p != nil {
					where := filepath.Base(p.root)
					if branch := p.git.branch(); branch != "" {
						where += " · " + branch
					}
					ui.Row().Height(22).PadX(8).Radius(99).Background(tones.surface1).Shrink(1).MinWidth(0).Children(func() {
						ui.Text(where).FontSize(11).Weight(gfx.WeightMedium).Color(tones.muted).Ellipsis().Shrink(1).MinWidth(0)
					})
				}
			})
			ui.Part("actions")
			ui.Row().Shrink(0).Gap(3).Items(ui.Center).Children(func() {
				historyLabel := i18n.Shared(lang, "desktop.agents.history")
				ui.Part("history")
				if _, hit := a.agentHeaderButton(historyLabel, icons.AgentHistory,
					agentHeaderLook{text: historyLabel, wide: showLabels, on: conversation.historyOpen}); hit {
					ui.After(func() {
						conversation.historyOpen = !conversation.historyOpen
						if conversation.historyOpen {
							a.wantAgentHistory(p)
						} else {
							conversation.historyPanel = nil
						}
					})
				}
				label := i18n.Shared(lang, "desktop.agents.new")
				startable := slices.ContainsFunc(v.catalog, a.canStartConversation)
				ui.Part("new")
				newButton, hit := a.agentHeaderButton(label, icons.AgentNew,
					agentHeaderLook{text: label, wide: showLabels, on: v.menu == agentsMenuTabNew, disabled: !startable})
				if hit {
					ui.After(func() {
						v.menu, v.menuFor = agentsMenuTabNew, conversation
					})
				}
				if v.menu == agentsMenuTabNew && v.menuFor == conversation {
					ui.Part("new-menu")
					a.agentsNewMenu(p, newButton, conversation)
				}
				count := ""
				if n := len(conversation.transcript.Files.Session); n > 0 {
					count = strconv.Itoa(n)
				}
				ui.Part("inspector")
				if _, hit := a.agentHeaderButton(i18n.Shared(lang, "desktop.agents.inspector.title"), icons.AgentInspector,
					agentHeaderLook{count: count, on: conversation.inspector.open, wide: showLabels}); hit {
					ui.After(func() { conversation.inspector.open = !conversation.inspector.open })
				}
				dock := agentHeaderLook{accent: true, wide: showLabels, iconSize: 13, text: i18n.Shared(lang, "desktop.agents.header.dock")}
				ui.Part("dock")
				if _, hit := a.agentHeaderButton(i18n.Shared(lang, "desktop.agents.moveToSidebar"), icons.AgentDockSide, dock); hit {
					ui.After(func() { a.dockAgentTab(p, conversation) })
				}
				open := v.menu == agentsMenuTab && v.menuFor == conversation
				ui.Part("more")
				more, hit := a.agentHeaderButton(i18n.Shared(lang, "desktop.agents.more"), icons.AgentMore, agentHeaderLook{on: open, wide: showLabels})
				if hit {
					ui.After(func() { v.menu, v.menuFor = agentsMenuTab, conversation })
				}
				if open {
					ui.Part("more-menu")
					a.agentsMoreMenu(p, more, conversation, agentsMenuTab)
				}
			})
		})
		ui.Divider().Background(tones.line)
	})
}

// agentShellInspectorOverlay presents the inspector of the conversation's surface over the
// conversation below the root's wide-layout breakpoint, with a backdrop that closes it.
func (a *App) agentShellInspectorOverlay(p *project, conversation *agentConversation) {
	lang := a.language()
	closeLabel := i18n.Shared(lang, "desktop.agents.inspector.hide")
	ui.Part("backdrop")
	scrim := ui.ButtonBase(closeLabel).Absolute().Inset(0).Background(gfx.RGBA(0, 0, 0, 0.34))
	if scrim.Clicked() {
		ui.After(func() { a.agentInspectorOf(conversation).open = false })
	}
	ui.Part("shadow")
	a.agentShellInspectorShadow()
	ui.Part("panel")
	a.agentShellInspectorPanel(p, conversation, 300, false)
}

func (a *App) agentShellInspectorShadow() {
	t := a.agentTokens()
	shadow := t.shadowPopover
	ui.Column().Absolute().Inset(0).Fill().Draw(func(dc *ui.DrawContext) {
		width := min(float32(300), dc.Rect.Width)
		rect := gfx.Rect{X: dc.Rect.X + dc.Rect.Width - width, Y: dc.Rect.Y, Width: width, Height: dc.Rect.Height}
		dc.Canvas.Shadow(rect, 0, gfx.ShadowStyle{OffsetY: shadow.OffsetY, Blur: shadow.Blur}, shadow.Color)
		dc.Canvas.Fill(gfx.Rect{X: rect.X - 1, Y: rect.Y - 1, Width: rect.Width + 2, Height: rect.Height + 2}, shadow.Ring)
	})
}

func (a *App) agentShellDockedInspector(p *project, conversation *agentConversation, main func()) {
	in := a.agentInspectorOf(conversation)
	in.capture()
	a.chosenSize("agents.inspector", &in.width, in.split.Dragging())
	if in.bodyDraw == nil {
		in.bodyDraw = func(d *ui.DrawContext) { in.bodyRect = d.Rect }
	}
	width := in.width
	if width == 0 {
		width = agentInspectorWidth
	}
	ui.Row().FillWidth().FillHeight().Draw(in.bodyDraw).Children(func() {
		in.bodyWidth = in.bodyRect.Width
		if in.bodyWidth > 0 && !in.split.Dragging() {
			maxWidth := min(agentInspectorMaxWidth, max(in.bodyWidth-shellSplitter-agentCenterMinWidth, agentInspectorMinWidth))
			width = min(max(width, agentInspectorMinWidth), maxWidth)
			// A narrow viewport only constrains the displayed width.
			in.width = min(max(in.width, agentInspectorMinWidth), agentInspectorMaxWidth)
			in.derived = max(in.bodyWidth-shellSplitter-width, agentCenterMinWidth)
			in.split.Pos = in.derived
		}
		ui.Part("main")
		ui.Container().Grow(1).Shrink(1).MinWidth(agentCenterMinWidth).FillHeight().Children(main)
		ui.Part("inspector-split")
		ui.Splitter(&in.split).Mins(agentCenterMinWidth, agentInspectorMinWidth).Label(a.text.Panel.Resize)
		ui.Part("inspector")
		a.agentShellInspectorPanel(p, conversation, width, true)
	})
}

func (a *App) agentShellInspectorPanel(p *project, conversation *agentConversation, width float32, docked bool) {
	t := a.agentTokens()
	lang := a.language()
	var panel ui.Box
	if !docked {
		panel = ui.Column().Absolute().Top(0).Right(0).Bottom(0).Width(width).MaxWidthPercent(100).Background(t.sidebar).
			Hit(func() gfx.ID {
				ui.Part("panel-hit")
				return ui.ID()
			}(), i18n.Shared(lang, "desktop.agents.inspector.title"))
	} else {
		panel = ui.Column().Width(width).FillHeight().Shrink(0).Background(t.sidebar).
			Hit(func() gfx.ID {
				ui.Part("panel-hit")
				return ui.ID()
			}(), i18n.Shared(lang, "desktop.agents.inspector.title"))
	}
	if docked {
		panel = panel.Draw(func(dc *ui.DrawContext) {
			dc.Canvas.Fill(gfx.Rect{X: dc.Rect.X, Y: dc.Rect.Y, Width: 1, Height: dc.Rect.Height}, t.border)
		})
	}
	panel.Children(func() {
		if !docked {
			ui.Column().Absolute().Top(0).Bottom(0).Left(0).Width(1).Background(t.border)
		}
		ui.Column().Grow(1).Shrink(1).MinWidth(0).FillHeight().Children(func() {
			a.agentInspectorBody(p, conversation)
		})
	})
}

// agentSectionHead declares the head of a section of the inspector or the overview: its title,
// and at its end a figure.
func (a *App) agentSectionHead(title, figure string) {
	tones := a.agentTones()
	ui.Row().FillWidth().PadX(4).Gap(6).Items(ui.Center).Children(func() {
		ui.Text(title).FontSize(11).Weight(gfx.WeightSemibold).Color(tones.muted).Ellipsis().Shrink(1).MinWidth(0)
		ui.Spacer()
		if figure != "" {
			ui.Text(figure).FontSize(11).Color(a.colors.Subtle).Shrink(0)
		}
	})
}

// agentTrack declares a thin track filled to fraction in fill.
func (a *App) agentTrack(fraction float32, fill gfx.Color) {
	tones := a.agentTones()
	fraction = min(max(fraction, 0), 1)
	ui.Row().FillWidth().Height(agentTrackHeight).Radius(agentTrackHeight / 2).Background(tones.surface2).Shrink(0).
		Draw(func(dc *ui.DrawContext) {
			bar := dc.Rect
			bar.Width *= fraction
			if bar.Width > 0 {
				dc.Canvas.Rounded(bar, agentTrackHeight/2, dc.Fade(fill))
			}
		})
}

// agentPlanProgress counts the plan's entries done.
func agentPlanProgress(conversation *agentConversation) (done, total int) {
	for _, entry := range conversation.transcript.Plan {
		if entry.Status == "completed" {
			done++
		}
	}
	return done, len(conversation.transcript.Plan)
}

// agentInspectorBody declares the plan and changes of a conversation: the plan's progress and
// entries, the files the session changed, each opening the file, and how much of the context
// and of the first usage window it uses.
func (a *App) agentInspectorBody(p *project, conversation *agentConversation) {
	lang := a.language()
	tones := a.agentTones()
	t := conversation.transcript
	ui.Row().FillWidth().Height(36).PadSides(0, 6, 0, 12).Items(ui.Center).Shrink(0).Children(func() {
		ui.Text(i18n.Shared(lang, "desktop.agents.inspector.title")).FontSize(12).Weight(gfx.WeightSemibold).Color(a.colors.Text).
			Ellipsis().Shrink(1).MinWidth(0)
		ui.Spacer()
		ui.Part("hide")
		if _, hit := a.agentHeaderButton(i18n.Shared(lang, "desktop.agents.inspector.hide"), icons.X,
			agentHeaderLook{iconSize: 13}); hit {
			ui.After(func() {
				a.agentInspectorOf(conversation).open = false
			})
		}
	})
	ui.Divider().Background(tones.line)
	ui.Part("body")
	ui.Scroll().Scrollbars().Grow(1).Shrink(1).MinHeight(0).FillWidth().Pad(8).Gap(8).Children(func() {
		ui.Part("plan")
		a.agentInspectorPlan(conversation)
		files := t.Files.Session
		ui.Column().FillWidth().Gap(6).Children(func() {
			a.agentSectionHead(i18n.Shared(lang, "desktop.agents.inspector.files"), strconv.Itoa(len(files)))
			if len(files) == 0 {
				ui.Text(i18n.Shared(lang, "desktop.agents.inspector.noChanges")).FontSize(12).Color(a.colors.Subtle).PadX(4)
				return
			}
			home, _ := os.UserHomeDir()
			for i, path := range files {
				ui.KeyInt(i)
				a.agentInspectorFile(p, conversation, agentHomePath(agentShownPath(p, path), home), path, files)
			}
		})
		usage, hasContext := agentContextFraction(t.Usage)
		if !hasContext {
			return
		}
		ui.Column().FillWidth().PadSides(4, 6, 4, 6).Children(func() {
			ui.Divider().Background(tones.line)
		})
		ui.Column().FillWidth().Gap(6).Children(func() {
			a.agentSectionHead(i18n.Shared(lang, "desktop.agents.context.title"), agentPercent(usage)+"%")
			ui.Column().FillWidth().PadX(4).Gap(6).Children(func() {
				a.agentTrack(usage, a.colors.Accent)
				ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
					ui.Text(compactCount(t.Usage.ContextUsed) + " / " + compactCount(t.Usage.ContextWindow)).FontSize(11).
						Color(a.colors.Subtle).Shrink(0)
					ui.Spacer()
					model := t.Model
					if t.Usage.Model != "" {
						model = t.Usage.Model
					}
					if model != "" {
						ui.Text(model).FontSize(11).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
					}
				})
			})
			if len(t.RateLimits) == 0 {
				return
			}
			window := t.RateLimits[0]
			rate := agentRateFraction(window)
			ui.Column().FillWidth().PadSides(6, 0, 0, 0).Children(func() {
				a.agentSectionHead(i18n.Shared(lang, "desktop.agents.rate.title"), agentRateLabel(lang, window)+" · "+agentPercent(rate)+"%")
			})
			ui.Column().FillWidth().PadX(4).Children(func() {
				a.agentTrack(rate, a.colors.Success)
			})
		})
	})
}

// agentInspectorPlan declares the plan of a conversation in its inspector and the divider
// under it: how many entries are done and each entry with its state, or a dash for a session
// without a plan.
func (a *App) agentInspectorPlan(conversation *agentConversation) {
	lang := a.language()
	tones := a.agentTones()
	done, total := agentPlanProgress(conversation)
	ui.Column().FillWidth().Gap(8).Children(func() {
		ui.Column().FillWidth().Gap(6).Children(func() {
			if total == 0 {
				a.agentSectionHead(i18n.Shared(lang, "desktop.agents.plan.title"), "—")
				ui.Text("—").FontSize(12).Color(a.colors.Subtle).PadX(4)
				return
			}
			a.agentSectionHead(i18n.Shared(lang, "desktop.agents.plan.title"), strconv.Itoa(done)+"/"+strconv.Itoa(total))
			ui.Column().FillWidth().PadX(4).Children(func() {
				a.agentTrack(float32(done)/float32(total), a.colors.Accent)
			})
			ui.Column().FillWidth().PadSides(4, 4, 0, 4).Gap(5).Children(func() {
				for i, entry := range conversation.transcript.Plan {
					ui.KeyInt(i)
					ui.Row().FillWidth().Gap(7).Items(ui.Start).Children(func() {
						ui.Row().Height(12 * 1.4).Items(ui.Center).Shrink(0).Children(func() {
							switch entry.Status {
							case "completed":
								ui.Icon(icons.CircleCheck).Size(13, 13).Color(a.colors.Success).Shrink(0)
							case "inProgress":
								ui.Spinner().Size(12, 12)
							default:
								ui.Row().Size(12, 12).Radius(6).Border(1.5, a.colors.Subtle).Shrink(0)
							}
						})
						color := a.colors.Text
						if entry.Status == "completed" {
							color = a.colors.Subtle
						}
						line := ui.Paragraph(entry.Content, 3).FontSize(12).LineHeight(1.4).Color(color).Grow(1).Shrink(1).MinWidth(0)
						if entry.Status == "completed" {
							line.Strike()
						}
					})
				}
			})
		})
		ui.Column().FillWidth().PadSides(4, 6, 4, 6).Children(func() {
			ui.Divider().Background(tones.line)
		})
	})
}

// agentInspectorFile declares a file the session changed, named as shown, with the lines its
// changes added and deleted once Core compared them: a click opens its change in a Diff tab, and
// the button at its end opens the file. The Diff tab steps through allFiles.
func (a *App) agentInspectorFile(p *project, conversation *agentConversation, shown, path string, allFiles []string) {
	tones := a.agentTones()
	lang := a.language()
	added, deleted, counted := a.agentFileDiffStats(p, conversation, conversation.transcript.Entries, path)
	ui.Row().FillWidth().Radius(9).Border(1, tones.line).Background(a.colors.Editor).Clip().PadSides(0, 4, 0, 0).Gap(2).
		Items(ui.Center).Children(func() {
		focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
		ui.Part("open")
		head := ui.ButtonBase(shown).Grow(1).Shrink(1).MinWidth(0).PadSides(6, 9, 6, 9).Gap(5).Items(ui.Center).
			Hover(ui.Look{}.Background(tones.hover)).Pressed(ui.Look{}.Background(tones.active)).
			Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring)).Tooltip(i18n.Shared(lang, "desktop.agents.diff.open") + " · " + shown)
		head.Children(func() {
			ui.Text(shown).Mono().FontSize(11.5).Color(a.colors.Text).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
			if counted {
				a.agentDiffCounts(added, deleted)
			}
		})
		if head.Clicked() {
			ui.After(func() { a.openAgentChangedFileDiff(p, conversation, path, allFiles) })
		}
		ui.Part("open-file")
		if a.agentActionButton(i18n.Shared(lang, "desktop.agents.diff.openFile"), icons.ArrowUpRight, false, "", false) {
			ui.After(func() { a.openAgentFile(p, path, 0) })
		}
	})
}

// agentOverviewCard declares the card over a wide conversation whose plan and changes are
// hidden: how many files it changed, its plan's progress and how much context it uses, each
// showing the plan and changes beside it.
func (a *App) agentOverviewCard(conversation *agentConversation) {
	transcript := conversation.transcript
	files := len(transcript.Files.Session)
	done, total := agentPlanProgress(conversation)
	if files == 0 && total == 0 {
		return
	}
	lang, t := a.language(), a.agentTokens()
	title := i18n.Shared(lang, "desktop.agents.overview.sessionTitle")
	show := func() { a.agentInspectorOf(conversation).open = true }
	ui.Part("overview")
	ui.Column().Fill().Children(func() {
		ui.Part("overview-shadow")
		ui.Column().Absolute().Top(agentOverviewTop).Right(18).Width(agentOverviewWidth).
			Draw(func(dc *ui.DrawContext) {
				s := t.shadowFloat
				dc.Canvas.Shadow(dc.Rect, agentRadiusLG, gfx.ShadowStyle{OffsetY: s.OffsetY, Blur: s.Blur}, s.Color)
				dc.Canvas.Shadow(dc.Rect, agentRadiusLG, gfx.ShadowStyle{Spread: 1}, s.Ring)
			}).Children(func() {
			ui.Column().FillWidth().Radius(agentRadiusLG).Background(t.elevated).
				Border(1, t.borderSubtle).Pad(10).Gap(6).Hit(func() gfx.ID {
				ui.Part("overview-hit")
				return ui.ID()
			}(), title).Children(func() {
				ui.Row().FillWidth().PadSides(0, 0, 2, 0).Height(17.75).Children(func() {
					ui.Text(title).FontSize(10.5).LineHeight(15.75).Weight(gfx.WeightSemibold).Color(t.textMuted)
				})
				if files > 0 {
					value := i18n.SharedFormat(lang, "desktop.agents.overview.reviewValue", map[string]string{"count": strconv.Itoa(files)})
					if files == 1 {
						value = i18n.Shared(lang, "desktop.agents.overview.reviewValueOne")
					}
					ui.Part("reviews")
					if a.agentOverviewRow(i18n.Shared(lang, "desktop.agents.overview.reviewLabel"), value) {
						ui.After(show)
					}
				}
				if total > 0 {
					value := i18n.SharedFormat(lang, "desktop.agents.overview.planValue", map[string]string{"done": strconv.Itoa(done), "total": strconv.Itoa(total)})
					ui.Part("plan")
					if a.agentOverviewRow(i18n.Shared(lang, "desktop.agents.overview.planLabel"), value) {
						ui.After(show)
					}
				}
				if usage, ok := agentContextFraction(transcript.Usage); ok {
					value := i18n.SharedFormat(lang, "desktop.agents.overview.usageValue", map[string]string{"percent": agentPercent(usage)})
					ui.Part("usage")
					if a.agentOverviewRow(i18n.Shared(lang, "desktop.agents.overview.usageLabel"), value) {
						ui.After(show)
					}
				}
			})
		})
	})
}

// agentOverviewRow reports a click on a row of the floating overview.
func (a *App) agentOverviewRow(label, value string) bool {
	t := a.agentTokens()
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	row := ui.ButtonBase(label).FillWidth().Height(26).PadSides(5, 6, 5, 6).Gap(6).Radius(agentRadiusXS).
		Justify(ui.Between).Items(ui.Center).Hover(ui.Look{}.Background(t.surfaceHover)).
		Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
	row.Children(func() {
		ui.Text(label).FontSize(11.5).LineHeight(16).Color(t.textSecondary).Ellipsis().Shrink(1).MinWidth(0).
			StateFrom(row).Hover(ui.Look{}.Color(t.textPrimary))
		ui.Text(value).FontSize(11).LineHeight(15).Weight(gfx.WeightMedium).Color(t.textPrimary).Mono().Shrink(0)
	})
	return row.Clicked()
}
