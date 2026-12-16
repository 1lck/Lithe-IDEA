package workbench

import (
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

var githubInboxFunnel = gfx.Icon{
	ViewBox: 20, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(2, 4), gfx.LineTo(18, 4), gfx.LineTo(12, 11),
		gfx.LineTo(12, 16), gfx.LineTo(8, 18), gfx.LineTo(8, 11), gfx.ClosePath(),
	},
}

func (f githubInboxFilter) summary(lang i18n.Language) []string {
	var parts []string
	if f.author != "" {
		parts = append(parts, "@"+f.author)
	}
	if f.repo != "" {
		parts = append(parts, f.repo)
	}
	if f.review != "" {
		parts = append(parts, githubInboxLabel(lang, f.review))
	}
	if f.label != "" {
		parts = append(parts, f.label)
	}
	if f.assignee != "" {
		parts = append(parts, i18n.SharedFormat(lang, "desktop.github.inbox.assignedTo", map[string]string{"login": f.assignee}))
	}
	if f.reviewer != "" {
		parts = append(parts, i18n.SharedFormat(lang, "desktop.github.inbox.requestedFrom", map[string]string{"login": f.reviewer}))
	}
	if f.mine {
		parts = append(parts, i18n.Shared(lang, "desktop.github.inbox.mine"))
	}
	if q := strings.TrimSpace(f.keyword); q != "" {
		parts = append(parts, q)
	}
	return parts
}

func (a *App) drawInboxFilters(s *githubInboxState, lang i18n.Language, count int) {
	ui.Part("inbox-filters")
	ui.Row().FillWidth().Height(35).Shrink(0).PadX(8).Gap(4).Items(ui.Center).Children(func() {
		if s.searching {
			ui.Part("query")
			id := ui.ID()
			if s.focusSearch {
				ui.Canvas().RequestFocus(id)
				s.focusSearch = false
			}
			label := i18n.Shared(lang, "desktop.github.inbox.keyword")
			field := ui.TextField(&s.keywordField, label, label, ui.WithID(id)).Icon(icons.Search).Grow(1).MinWidth(0).
				OnKey(func(event gfx.KeyEvent) gfx.EventResult {
					if !event.Release && event.Key == gfx.KeyEscape {
						s.searching = false
						return gfx.EventResult{Handled: true, Repaint: true}
					}
					return gfx.EventResult{}
				})
			f := s.filter
			f.keyword = s.keywordField.Text()
			s.setFilter(f)
			ui.Part("close-search")
			if _, hit := a.toolIconButton(i18n.Shared(lang, "desktop.github.inbox.closeSearch"), icons.X, false, false); hit || field.Submitted() {
				s.searching = false
			}
			return
		}
		for i, tab := range []struct {
			kind, name string
			n          int
		}{
			{"", githubInboxLabel(lang, "all"), s.issues + s.pulls},
			{"issue", i18n.Shared(lang, "desktop.github.inbox.issues"), s.issues},
			{"pullRequest", githubInboxLabel(lang, "pullRequest"), s.pulls},
		} {
			ui.KeyInt(i)
			label := tab.name + " " + strconv.Itoa(tab.n)
			on := s.filter.kind == tab.kind
			button := ui.Column().Height(26).Shrink(1).MinWidth(0).Hover(ui.Look{}.Background(a.colors.Hover)).
				HitWith(ui.ID(), label, gfx.HitOptions{Role: gfx.RoleTab, Selected: on, Cursor: gfx.PointerCursorHand})
			button.Children(func() {
				ui.Row().Height(24).Items(ui.Center).PadX(6).Children(func() {
					text := ui.Text(label).Ellipsis().Shrink(1).MinWidth(0)
					if on {
						text.Weight(gfx.WeightMedium)
					} else {
						text.Color(a.colors.Subtle)
					}
				})
				if on {
					ui.Row().FillWidth().Height(2).Background(a.colors.Accent).Children(func() {})
				}
			})
			if button.Clicked() {
				f := s.filter
				f.kind = tab.kind
				if f.kind == "issue" {
					f.review, f.reviewer = "", ""
				}
				s.setFilter(f)
			}
		}
		ui.Spacer()
		if !s.open && (count > 0 || s.filter.kind != "") {
			ui.Part("clear")
			if _, hit := a.toolIconButton(i18n.Shared(lang, "desktop.github.inbox.clear"), icons.X, false, false); hit {
				s.setFilter(githubInboxFilter{})
			}
		}
		ui.Part("search")
		if _, hit := a.toolIconButton(i18n.Shared(lang, "desktop.github.inbox.search"), icons.Search, false, false); hit {
			s.searching, s.focusSearch = true, true
		}
		ui.Part("filters")
		label := i18n.Shared(lang, "desktop.github.inbox.filters")
		anchor := ui.Row().Height(26).PadX(5).Gap(3).Shrink(0).Items(ui.Center).Radius(4).Hover(ui.Look{}.Background(a.colors.Hover)).
			HitWith(ui.ID(), label, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand}).Tooltip(label)
		anchor.Children(func() {
			color := a.colors.Text
			if count > 0 || s.filterOpen {
				color = a.colors.Accent
			}
			ui.Icon(githubInboxFunnel).Size(16, 16).Color(color)
			if count > 0 {
				ui.Text(strconv.Itoa(count)).FontSize(a.theme.Metrics.FontSizeS).Color(color)
			}
		})
		if anchor.Clicked() {
			s.filterOpen = !s.filterOpen
		}
		ui.Popover(anchor, &s.filterOpen, ui.PopoverSpec{Width: 248, Padding: 12, Offset: 5, Align: ui.End, ConsumeOutsidePress: true, KeepOpenOnAnchor: true}, func() {
			drawInboxPopover(s, lang)
		})
	})
	ui.Divider()
}

func drawInboxPopover(s *githubInboxState, lang i18n.Language) {
	f := &s.filter
	before := *f
	ui.Column().FillWidth().Gap(8).Children(func() {
		ui.Part("keyword")
		label := i18n.Shared(lang, "desktop.github.inbox.keyword")
		submit := ui.TextField(&s.keywordField, label, label).Icon(icons.Search).FillWidth().Submitted()
		f.keyword = s.keywordField.Text()
		ui.Part("author")
		ui.Combobox(&f.author, s.authors, func(name string) string { return "@" + name }, i18n.Shared(lang, "desktop.github.inbox.author")).
			Placeholder(i18n.Shared(lang, "desktop.github.inbox.authorList")).Empty(i18n.Shared(lang, "desktop.github.inbox.noAuthor")).Clearable().FillWidth()
		if s.open {
			ui.Part("repository")
			ui.Combobox(&f.repo, s.repositories, nil, i18n.Shared(lang, "desktop.github.inbox.repositories")).Clearable().FillWidth()
		}
		ui.Part("review")
		ui.Select(&f.review, githubInboxReviews, func(value string) string {
			if value == "" {
				return i18n.Shared(lang, "desktop.github.inbox.reviews")
			}
			return githubInboxLabel(lang, value)
		}).Label(i18n.Shared(lang, "desktop.github.inbox.reviews")).FillWidth().Disabled(f.kind == "issue").Changed()
		ui.Part("label")
		ui.Combobox(&f.label, s.labels, nil, i18n.Shared(lang, "desktop.github.inbox.labels")).Clearable().FillWidth()
		ui.Part("assignee")
		ui.Combobox(&f.assignee, s.assignees, nil, i18n.Shared(lang, "desktop.github.inbox.assignees")).Clearable().FillWidth()
		ui.Part("reviewer")
		ui.Combobox(&f.reviewer, s.reviewers, nil, i18n.Shared(lang, "desktop.github.inbox.reviewers")).Clearable().FillWidth().Disabled(f.kind == "issue")
		ui.Part("mine")
		ui.Checkbox(&f.mine, i18n.Shared(lang, "desktop.github.inbox.mine")).Changed()
		if *f != before {
			s.list = ui.ListState{}
			s.rebuildFilters()
		}
		ui.Divider()
		ui.Row().FillWidth().Items(ui.Center).Children(func() {
			ui.Part("reset")
			if ui.Button(i18n.Shared(lang, "desktop.github.inbox.reset")).Ghost().Clicked() {
				s.setFilter(githubInboxFilter{})
			}
			ui.Spacer()
			ui.Part("show")
			show := i18n.SharedFormat(lang, "desktop.github.inbox.show", map[string]string{"count": strconv.Itoa(len(s.visible))})
			if ui.Button(show).Primary().Clicked() || submit {
				s.filterOpen = false
			}
		})
	})
}
