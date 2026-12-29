package workbench

import (
	"slices"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file declares the Branch Tracking & Push Targets dialog: the repository's default push
// remote, a virtualized list of every local branch with its pull upstream and effective push
// target, and an inspector for repairing stale upstreams or overriding a branch's push remote.
// State and actions are in git_tracking.go.

const (
	gitTrackingDialogWidth  = 780
	gitTrackingDialogHeight = 580
	gitTrackingListHeight   = 205
	gitTrackingRowHeight    = 32
	gitTrackingBranchWidth  = 210
	gitTrackingPushWidth    = 210
	gitTrackingLabelWidth   = 220
)

// drawGitTrackingDialog declares the Branch Tracking & Push Targets modal.
func (a *App) drawGitTrackingDialog(p *project) {
	s, lang := &p.tracking, a.language()
	open := true
	spec := ui.ModalSpec{
		Description: i18n.Shared(lang, "desktop.gitTracking.description"),
		Width:       gitTrackingDialogWidth,
		Height:      gitTrackingDialogHeight,
		NoClose:     s.running,
	}
	closed := ui.Modal(&open, i18n.Shared(lang, "desktop.gitTracking.title"), spec, func() {
		ui.Column().Fill().Gap(10).Children(func() {
			a.drawGitTrackingHeader(p)
			a.drawGitTrackingList(p)
			a.drawGitTrackingInspector(p)
			if s.loadErr != "" {
				ui.Paragraph(i18n.SharedFormat(lang, "desktop.gitTracking.loadFailed", map[string]string{"reason": s.loadErr}), 3).
					FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger)
			}
			if s.writeErr != "" {
				ui.Paragraph(s.writeErr, 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger)
			}
		})
	}, func() {
		dirty := s.hasDraftChanges()
		ui.Part("refresh")
		if ui.Button(i18n.Shared(lang, "desktop.gitTracking.refresh")).Outline().Disabled(s.loading || s.running).Clicked() && !s.loading && !s.running {
			ui.After(func() { a.loadGitTracking(p, "", false) })
		}
		ui.Part("apply")
		if ui.Button(i18n.Shared(lang, "desktop.gitTracking.apply")).Primary().Disabled(s.loading || s.running || !dirty).Clicked() && !s.loading && !s.running {
			ui.After(func() { a.applyGitTrackingDrafts(p) })
		}
		ui.Part("close")
		closeBtn := ui.Button(i18n.Shared(lang, "desktop.gitTracking.close")).Disabled(s.running)
		if dirty {
			closeBtn = closeBtn.Outline()
		} else {
			closeBtn = closeBtn.Primary()
		}
		if closeBtn.Clicked() && !s.running {
			ui.After(func() { a.closeGitTracking(p) })
		}
	})
	if (closed || !open) && !s.running {
		ui.After(func() { a.closeGitTracking(p) })
	}
}

// drawGitTrackingHeader declares the repository picker (when multi-repo), the remote.pushDefault
// selector with its explanatory tooltip, and the branch/stale summary.
func (a *App) drawGitTrackingHeader(p *project) {
	s, lang := &p.tracking, a.language()
	busy := s.loading || s.running
	if len(s.repos) > 1 {
		previous := s.repo
		ui.Part("repo")
		ui.Select(&s.repo, pullChoices(len(s.repos)), func(i int) string { return s.repos[i].name }).
			Label(a.text.Sync.Pull.Repository).FillWidth().Disabled(busy)
		if s.repo != previous {
			if busy {
				s.repo = previous
			} else {
				s.gen++
				s.root = s.repos[s.repo].root
				s.overview, s.remoteRefs, s.selected, s.loadErr, s.writeErr, s.list = core.GitTrackingOverview{}, nil, 0, "", "", ui.ListState{}
				a.loadGitTracking(p, "", false)
			}
		}
	}
	ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(8).Children(func() {
		ui.Text(i18n.Shared(lang, "desktop.gitTracking.defaultPush")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Shrink(0)
		ui.Button(i18n.Shared(lang, "native.moreInformation")).Icon(icons.Info).IconOnly().Ghost().Size(18, 18).Shrink(0).
			Tooltip(i18n.Shared(lang, "desktop.gitTracking.defaultPushHint"))
		remotes := s.overview.Remotes
		autoLabel := i18n.SharedFormat(lang, "desktop.gitTracking.defaultPushAuto", map[string]string{
			"effective": i18n.Shared(lang, "desktop.gitTracking.defaultPushAutoUpstream"),
		})
		options := make([]string, 0, len(remotes)+2)
		options = append(options, autoLabel)
		options = append(options, remotes...)
		missingPushDefault := ""
		selected := 0
		if s.draftPushDefault != "" {
			if idx := slices.Index(remotes, s.draftPushDefault); idx >= 0 {
				selected = idx + 1
			} else {
				missingPushDefault = s.draftPushDefault
				options = append(options, missingPushDefault+" ("+i18n.Shared(lang, "desktop.gitTracking.state.remoteMissing")+")")
				selected = len(options) - 1
			}
		}
		previous := selected
		ui.Part("pushDefault")
		ui.Select(&selected, pullChoices(len(options)), func(i int) string {
			return options[i]
		}).Label(i18n.Shared(lang, "desktop.gitTracking.defaultPush")).Disabled(busy || (len(remotes) == 0 && missingPushDefault == "")).Width(240)
		if !busy && selected != previous {
			target := ""
			switch {
			case selected > 0 && selected-1 < len(remotes):
				target = remotes[selected-1]
			case missingPushDefault != "" && selected == len(options)-1:
				target = missingPushDefault
			}
			s.draftPushDefault = target
			s.writeErr = ""
		}
		ui.Spacer()
		total := len(s.overview.Branches)
		stale := s.staleCount()
		if stale > 0 {
			summary := i18n.SharedFormat(lang, "desktop.gitTracking.summary", map[string]string{
				"total": strconv.Itoa(total),
				"stale": strconv.Itoa(stale),
			})
			ui.Text(summary).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Warning).Shrink(0)
		} else if total > 0 {
			summary := i18n.SharedFormat(lang, "desktop.gitTracking.summaryClean", map[string]string{
				"total": strconv.Itoa(total),
			})
			ui.Text(summary).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Shrink(0)
		}
	})
}

// drawGitTrackingList declares the virtualized table of local branches with Pull and Push columns.
func (a *App) drawGitTrackingList(p *project) {
	s, lang := &p.tracking, a.language()
	size := a.theme.Metrics.FontSizeS
	frame := ui.Column().FillWidth().Height(gitTrackingListHeight).Radius(6).Background(a.colors.Panel).Stroke(1, a.colors.Line)
	if len(s.overview.Branches) == 0 {
		frame.Center().Children(func() {
			msg := i18n.Shared(lang, "desktop.gitTracking.empty")
			if s.loading {
				msg = i18n.Shared(lang, "desktop.gitTracking.loading")
			}
			a.gitEmpty(msg)
		})
		return
	}
	frame.Children(func() {
		ui.Row().FillWidth().Height(26).Shrink(0).PadX(10).Gap(10).Items(ui.Center).Background(a.colors.Panel).Children(func() {
			ui.Text(i18n.Shared(lang, "desktop.gitTracking.colBranch")).FontSize(size).Weight(gfx.WeightMedium).Color(a.colors.Subtle).Width(gitTrackingBranchWidth).Shrink(0)
			ui.Text(i18n.Shared(lang, "desktop.gitTracking.colPull")).FontSize(size).Weight(gfx.WeightMedium).Color(a.colors.Subtle).Grow(1).MinWidth(0)
			ui.Text(i18n.Shared(lang, "desktop.gitTracking.colPush")).FontSize(size).Weight(gfx.WeightMedium).Color(a.colors.Subtle).Width(gitTrackingPushWidth).Shrink(0)
		})
		ui.Divider()
		ui.List(&s.list, len(s.overview.Branches), func(row ui.ListRow) {
			b := s.overview.Branches[row.Index]
			item := row.Element.FillWidth().Height(gitTrackingRowHeight).PadX(10).Gap(10).Radius(4).Items(ui.Center).
				Hover(ui.Look{}.Background(a.colors.Hover))
			if row.Index == s.selected {
				item = item.Background(a.colors.Active)
			}
			item.Children(func() {
				// Branch column
				ui.Row().Width(gitTrackingBranchWidth).Shrink(0).Items(ui.Center).Gap(6).Children(func() {
					ui.Icon(icons.GitBranch).Size(14, 14).Color(a.colors.Subtle).Shrink(0)
					name := ui.Text(b.Name).Color(a.colors.Text).Ellipsis().Grow(1).MinWidth(0)
					if b.Current {
						name.Weight(gfx.WeightMedium)
						a.drawGitTrackingPill(i18n.Shared(lang, "desktop.gitTracking.current"), a.colors.Accent)
					}
				})
				// Pull (Upstream) column
				ui.Row().Grow(1).MinWidth(0).Items(ui.Center).Gap(6).Children(func() {
					switch b.State {
					case "gone", "remoteMissing":
						ui.Text(b.Upstream).Color(a.colors.Warning).Ellipsis().Grow(1).MinWidth(0)
						a.drawGitTrackingPill(gitTrackingStateLabel(lang, b.State), a.colors.Warning)
					case "none":
						ui.Text(i18n.Shared(lang, "desktop.gitTracking.state.none")).Color(a.colors.Subtle).Ellipsis().Grow(1).MinWidth(0)
					case "local":
						ui.Text(b.Upstream).Color(a.colors.Text).Ellipsis().Grow(1).MinWidth(0)
						a.drawGitTrackingPill(i18n.Shared(lang, "desktop.gitTracking.state.local"), a.colors.Subtle)
					default:
						ui.Text(b.Upstream).Color(a.colors.Text).Ellipsis().Grow(1).MinWidth(0)
						if b.Ahead == 0 && b.Behind == 0 {
							ui.Text(i18n.Shared(lang, "desktop.gitTracking.upToDate")).FontSize(size).Color(a.colors.Subtle).Shrink(0)
						} else {
							ab := i18n.SharedFormat(lang, "desktop.gitTracking.aheadBehind", map[string]string{
								"ahead":  strconv.Itoa(b.Ahead),
								"behind": strconv.Itoa(b.Behind),
							})
							ui.Text(ab).FontSize(size).Color(a.colors.Accent).Shrink(0)
						}
					}
				})
				// Push column
				ui.Row().Width(gitTrackingPushWidth).Shrink(0).Items(ui.Center).Gap(6).Children(func() {
					if b.EffectivePushRemote == "" {
						ui.Text(i18n.Shared(lang, "desktop.gitTracking.none")).Color(a.colors.Subtle).Ellipsis().Grow(1).MinWidth(0)
					} else {
						tint := a.colors.Text
						if !slices.Contains(s.overview.Remotes, b.EffectivePushRemote) {
							tint = a.colors.Warning
						}
						ui.Text(b.EffectivePushRemote).Color(tint).Ellipsis().Grow(1).MinWidth(0)
						if b.PushSource != "" {
							tint := a.colors.Subtle
							if b.PushSource == "branch" || b.PushSource == "default" {
								tint = a.colors.Accent
							}
							a.drawGitTrackingPill(gitTrackingSourceLabel(lang, b.PushSource), tint)
						}
					}
				})
			})
			index := row.Index
			if item.Clicked() {
				ui.After(func() { s.selected = index; s.writeErr = "" })
			}
		}).Scrollbars().Pad(4).Grow(1).FillWidth().Label(i18n.Shared(lang, "desktop.gitTracking.title"))
	})
}

// drawGitTrackingInspector declares the detail card for the selected branch: stale-upstream
// repair buttons, upstream picker, and per-branch pushRemote selector.
func (a *App) drawGitTrackingInspector(p *project) {
	s, lang := &p.tracking, a.language()
	b, ok := s.selectedBranch()
	if !ok {
		return
	}
	busy := s.loading || s.running
	size := a.theme.Metrics.FontSizeS
	ui.Column().FillWidth().Shrink(0).Pad(12).Gap(10).Radius(6).Background(a.colors.Panel).Stroke(1, a.colors.Line).Children(func() {
		ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(6).Children(func() {
			ui.Icon(icons.GitBranch).Size(14, 14).Color(a.colors.Text).Shrink(0)
			ui.Text(b.Name).Weight(gfx.WeightMedium).Color(a.colors.Text).Ellipsis().MinWidth(0)
			if b.Current {
				a.drawGitTrackingPill(i18n.Shared(lang, "desktop.gitTracking.current"), a.colors.Accent)
			}
			ui.Spacer()
		})
		if b.State == "gone" || b.State == "remoteMissing" {
			warning := i18n.SharedFormat(lang, "desktop.gitTracking.staleWarning", map[string]string{
				"upstream": b.Upstream,
				"state":    gitTrackingStateLabel(lang, b.State),
			})
			ui.Paragraph(warning, 2).FontSize(size).Color(a.colors.Warning)
			ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(6).Children(func() {
				for _, cand := range b.Candidates {
					target := trackingCandidateTarget(b, cand)
					label := i18n.SharedFormat(lang, "desktop.gitTracking.repointTo", map[string]string{"target": target.ShortName})
					ui.Key("repair/" + cand)
					if ui.Button(label).Small().Primary().Disabled(busy).Clicked() && !busy {
						ref := target
						branchName := b.Name
						ui.After(func() { a.setGitTrackingUpstream(p, branchName, &ref) })
					}
				}
				ui.Part("stopTrackingStale")
				if ui.Button(i18n.Shared(lang, "desktop.gitTracking.stopTracking")).Small().Outline().Disabled(busy).Clicked() && !busy {
					branchName := b.Name
					ui.After(func() { a.setGitTrackingUpstream(p, branchName, nil) })
				}
			})
		}
		// Pull (Upstream) row
		ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(8).Children(func() {
			ui.Text(i18n.Shared(lang, "desktop.gitTracking.pullSection")).FontSize(size).Color(a.colors.Subtle).Width(gitTrackingLabelWidth).Shrink(0)
			options := make([]string, 0, len(s.remoteRefs)+2)
			options = append(options, i18n.Shared(lang, "desktop.gitTracking.upstreamNone"))
			selected := 0
			for i, ref := range s.remoteRefs {
				options = append(options, ref.ShortName)
				if b.State == "tracking" && ref.ShortName == b.Upstream {
					selected = i + 1
				}
			}
			extraCurrent := false
			if selected == 0 && b.Upstream != "" && b.State != "none" {
				options = append(options, b.Upstream)
				selected = len(options) - 1
				extraCurrent = true
			}
			previous := selected
			ui.Part("upstreamSelect")
			ui.Select(&selected, pullChoices(len(options)), func(i int) string { return options[i] }).
				Label(i18n.Shared(lang, "desktop.gitTracking.upstreamSelect")).Disabled(busy).Grow(1)
			if !busy && selected != previous {
				branchName := b.Name
				switch {
				case selected == 0:
					a.setGitTrackingUpstream(p, branchName, nil)
				case extraCurrent && selected == len(options)-1:
					// Kept the existing stale/local entry.
				case selected-1 < len(s.remoteRefs):
					ref := s.remoteRefs[selected-1]
					a.setGitTrackingUpstream(p, branchName, &ref)
				}
			}
			if b.State == "none" && len(b.Candidates) > 0 {
				target := trackingCandidateTarget(b, b.Candidates[0])
				label := i18n.SharedFormat(lang, "desktop.gitTracking.repointTo", map[string]string{"target": target.ShortName})
				ui.Part("quickTrack")
				if ui.Button(label).Small().Outline().Disabled(busy).Shrink(0).Clicked() && !busy {
					ref := target
					branchName := b.Name
					ui.After(func() { a.setGitTrackingUpstream(p, branchName, &ref) })
				}
			}
		})
		// Push (branch.<name>.pushRemote) row
		ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(8).Children(func() {
			ui.Row().Width(gitTrackingLabelWidth).Shrink(0).Items(ui.Center).Gap(4).Children(func() {
				ui.Text(i18n.Shared(lang, "desktop.gitTracking.pushSection")).FontSize(size).Color(a.colors.Subtle).Ellipsis().MinWidth(0)
				ui.Button(i18n.Shared(lang, "native.moreInformation")).Icon(icons.Info).IconOnly().Ghost().Size(18, 18).Shrink(0).
					Tooltip(i18n.Shared(lang, "desktop.gitTracking.pushHint"))
			})
			remotes := s.overview.Remotes
			draftRemote := s.draftPushRemote(b.Name)
			autoLabel := a.gitTrackingPushAutoLabel(lang, s.overview, s.draftPushDefault, b)
			options := make([]string, 0, len(remotes)+2)
			options = append(options, autoLabel)
			options = append(options, remotes...)
			missingBranchPush := ""
			selected := 0
			if draftRemote != "" {
				if idx := slices.Index(remotes, draftRemote); idx >= 0 {
					selected = idx + 1
				} else {
					missingBranchPush = draftRemote
					options = append(options, missingBranchPush+" ("+i18n.Shared(lang, "desktop.gitTracking.state.remoteMissing")+")")
					selected = len(options) - 1
				}
			}
			previous := selected
			ui.Part("branchPushRemote")
			ui.Select(&selected, pullChoices(len(options)), func(i int) string {
				return options[i]
			}).Label(i18n.Shared(lang, "desktop.gitTracking.pushSection")).Disabled(busy || (len(remotes) == 0 && missingBranchPush == "")).Grow(1)
			if !busy && selected != previous {
				target := ""
				switch {
				case selected > 0 && selected-1 < len(remotes):
					target = remotes[selected-1]
				case missingBranchPush != "" && selected == len(options)-1:
					target = missingBranchPush
				}
				if s.draftPushRemotes == nil {
					s.draftPushRemotes = make(map[string]string)
				}
				s.draftPushRemotes[b.Name] = target
				s.writeErr = ""
			}
		})
	})
}

// gitTrackingPushAutoLabel formats the "Auto (...)" option with the actual effective push remote
// and its resolution source, so the user never sees a bare "Auto".
func (a *App) gitTrackingPushAutoLabel(lang i18n.Language, overview core.GitTrackingOverview, pushDefault string, b core.GitTrackedBranch) string {
	effective, source := "", ""
	switch {
	case pushDefault != "":
		effective, source = pushDefault, "default"
	case b.UpstreamRemote != "" && b.UpstreamRemote != ".":
		effective, source = b.UpstreamRemote, "upstream"
	case len(overview.Remotes) == 1:
		effective, source = overview.Remotes[0], "fallback"
	case b.PushRemote == "":
		effective, source = b.EffectivePushRemote, b.PushSource
	}
	if effective == "" {
		return i18n.Shared(lang, "desktop.gitTracking.pushAutoNone")
	}
	return i18n.SharedFormat(lang, "desktop.gitTracking.pushAuto", map[string]string{
		"effective": effective,
		"source":    gitTrackingSourceLabel(lang, source),
	})
}

func (a *App) drawGitTrackingPill(label string, tint gfx.Color) {
	ui.Row().Shrink(0).PadX(6).PadY(2).Radius(4).Background(tint.WithAlpha(0.14)).Children(func() {
		ui.Text(label).FontSize(a.theme.Metrics.FontSizeS).Color(tint).Shrink(0)
	})
}

func gitTrackingStateLabel(lang i18n.Language, state string) string {
	switch state {
	case "tracking":
		return i18n.Shared(lang, "desktop.gitTracking.state.tracking")
	case "gone":
		return i18n.Shared(lang, "desktop.gitTracking.state.gone")
	case "remoteMissing":
		return i18n.Shared(lang, "desktop.gitTracking.state.remoteMissing")
	case "local":
		return i18n.Shared(lang, "desktop.gitTracking.state.local")
	default:
		return i18n.Shared(lang, "desktop.gitTracking.state.none")
	}
}

func gitTrackingSourceLabel(lang i18n.Language, source string) string {
	switch source {
	case "branch":
		return i18n.Shared(lang, "desktop.gitTracking.source.branch")
	case "default":
		return i18n.Shared(lang, "desktop.gitTracking.source.default")
	case "upstream":
		return i18n.Shared(lang, "desktop.gitTracking.source.upstream")
	default:
		return i18n.Shared(lang, "desktop.gitTracking.source.fallback")
	}
}
