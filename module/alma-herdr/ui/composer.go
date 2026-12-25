package ui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/style"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"

	"alma-herdr/core"
	"alma-herdr/theme"
)

// renderWorkingCapsule draws the floating glass pill above the composer while
// an agent is actively running: spinner + live activity + tabular elapsed clock + Stop button.
func (a *App) renderWorkingCapsule(p theme.Palette, sess core.Session) {
	statusText := strings.TrimSpace(sess.StatusLine.Text)
	if statusText == "" {
		statusText = strings.TrimSpace(sess.Activity)
	}
	if statusText == "" {
		statusText = "Working…"
	}

	elapsed := sess.StatusLine.Elapsed
	if elapsed <= 0 && !sess.TurnStartedAt.IsZero() {
		ref := time.Now()
		if ds, ok := a.backend.(*DemoStore); ok {
			ref = ds.now
		}
		if d := ref.Sub(sess.TurnStartedAt); d > 0 && d < 12*time.Hour {
			elapsed = d
		}
	}
	clockStr := core.FormatStepDuration(elapsed)

	bg := p.Canvas
	if p.Dark {
		bg = p.Card
	}

	ui.Row().
		FillWidth().
		MinHeight(34).
		PadSides(5, 6, 5, 12).
		Gap(8).
		Items(ui.Center).
		Radius(theme.RadiusPill).
		Background(bg).
		Border(1, p.Border).
		Shadow(gfx.ShadowXS).
		Children(func() {
			ui.Spinner().Size(13, 13).Shrink(0)
			ui.Text(statusText).
				FontSize(theme.FontBody).
				Color(p.Foreground).
				Ellipsis().
				Grow(1).
				Shrink(1)
			if clockStr != "" {
				ui.Text(clockStr).
					FontSize(12).
					Mono().
					Color(p.MutedForeground).
					Shrink(0)
			}

			ui.Container().Width(1).Height(14).Background(p.Border).Shrink(0)

			stopBtn := ui.ButtonBase("Stop").
				Height(24).
				PadSides(0, 9, 0, 8).
				Radius(theme.RadiusPill).
				Items(ui.Center).
				Gap(5).
				Hover(ui.Look{}.Background(p.Hover)).
				Pressed(ui.Look{}.Background(p.Selected)).
				Shrink(0).
				Children(func() {
					ui.Container().Size(7, 7).Radius(1.5).Background(p.Foreground)
					ui.Text("Stop").
						FontSize(12).
						Weight(gfx.WeightMedium).
						Color(p.Foreground)
				})
			if stopBtn.Clicked() {
				if err := a.backend.StopTurn(context.Background(), sess.ID); err != nil {
					a.showNotice("Stop failed: " + err.Error())
				}
			}
		})
}

func (a *App) renderSuggestionChip(p theme.Palette, sess core.Session, ps *paneState) {
	bg := p.Canvas
	if p.Dark {
		bg = p.Card
	}
	chip := ui.ButtonBase("Suggestion: "+sess.Suggestion).
		FillWidth().
		PadSides(7, 12, 7, 12).
		Radius(theme.RadiusCard).
		Background(bg).
		Border(1, p.Border).
		Items(ui.Center).
		Gap(8).
		Hover(ui.Look{}.Background(p.Hover.WithAlpha(0.55))).
		Children(func() {
			ui.Icon(iconSparkles).Size(12, 12).Color(p.MutedForeground).Shrink(0)
			ui.Text(sess.Suggestion).
				FontSize(theme.FontBody).
				Color(p.ControlForeground).
				Ellipsis().
				Grow(1)
			ui.Container().
				Size(16, 16).
				Radius(theme.RadiusPill).
				Background(p.Foreground.WithAlpha(0.08)).
				Center().
				Shrink(0).
				Children(func() {
					ui.Icon(iconArrowUp).Size(10, 10).Color(p.MutedForeground)
				})
		})
	if chip.Clicked() {
		a.sendComposerText(sess.ID, ps, sess.Suggestion)
	}
}

// renderComposer draws the quiet 14px-radius unified composer box:
//   - Multiline TextArea
//   - Bottom toolbar: Attach, Model · effort chip, Permission mode chip,
//     Context meter (e.g. "48k"), and 22.75px circular Send button.
func (a *App) renderComposer(p theme.Palette, sess core.Session, ps *paneState) {
	label := "Message " + sess.Agent.DisplayName()
	placeholder := label
	switch {
	case sess.External:
		placeholder = "Running in another terminal. Read-only here"
	case !sess.Attached && sess.TranscriptPath != "":
		placeholder = label + " to resume this conversation"
	}

	ui.Column().FillWidth().Gap(4).Children(func() {
		// Unified 14px card
		ui.Column().
			FillWidth().
			Radius(theme.RadiusComposer).
			Background(p.ComposerBg).
			Border(1, p.Border).
			Shadow(gfx.ShadowXS).
			PadSides(6, 8, 6, 8).
			Gap(4).
			Children(func() {
				// Optional attached file pills
				if len(ps.attachedFiles) > 0 {
					ui.Flow().FillWidth().Gap(6).PadSides(4, 6, 2, 6).Children(func() {
						for i, path := range ps.attachedFiles {
							idx, name := i, filepath.Base(path)
							ui.Key(fmt.Sprintf("att-%d-%s", i, path))
							pill := ui.Row().
								Items(ui.Center).
								Gap(5).
								PadSides(3, 6, 3, 8).
								Radius(theme.RadiusControl).
								Background(p.Muted).
								Children(func() {
									ui.Icon(iconFileText).Size(11, 11).Color(p.MutedForeground)
									ui.Text(name).FontSize(theme.FontMeta).Color(p.Foreground)
									rm := ui.ButtonBase("Remove "+name).
										Size(16, 16).
										Radius(theme.RadiusPill).
										Center().
										Hover(ui.Look{}.Background(p.Hover)).
										Children(func() {
											ui.Icon(iconX).Size(9.5, 9.5).Color(p.MutedForeground)
										})
									if rm.Clicked() {
										ps.attachedFiles = append(ps.attachedFiles[:idx], ps.attachedFiles[idx+1:]...)
									}
								})
							_ = pill
						}
					})
				}

				// Multiline TextArea inside the unified box
				ui.Key("composer-ta-" + sess.ID)
				field := ui.TextArea(&ps.draft, label, placeholder).
					FillWidth().
					Height(44).
					FontSize(theme.FontBody).
					Background(gfx.Color{}).
					Border(0, gfx.Color{})
				a.fieldID = field.N().ID

				// Bottom toolbar row
				ui.Row().
					FillWidth().
					Items(ui.Center).
					Gap(4).
					PadSides(2, 2, 2, 2).
					Children(func() {
						// Attach button
						attachBtn := ui.ButtonBase("Attach file").
							Size(theme.SendButtonSize, theme.SendButtonSize).
							Radius(theme.RadiusPill).
							Center().
							Hover(ui.Look{}.Background(p.Hover)).
							Children(func() {
								ui.Icon(iconPaperclip).Size(13, 13).Color(p.ControlForeground)
							})
						if attachBtn.Clicked() {
							a.attachFiles(ps)
						}

						// Model · effort chip
						a.renderModelEffortChip(p, sess)

						// Permission mode chip
						a.renderPermissionChip(p, sess)

						ui.Spacer()

						// Context meter (e.g. "48k")
						if sess.Settings.ContextTokens > 0 {
							ui.Row().
								Items(ui.Center).
								Gap(4).
								Height(theme.SendButtonSize).
								PadX(6).
								Shrink(0).
								Children(func() {
									ui.Icon(iconLayers).Size(11, 11).Color(p.MutedForeground).Shrink(0)
									ui.Text(core.CompactTokens(sess.Settings.ContextTokens)).
										FontSize(theme.FontMeta).
										Mono().
										Color(p.MutedForeground)
								})
						}

						// 22.75px circular Send button (evaluates draft after TextArea sync;
						// uses its own faint look rather than Disabled opacity, matching Alma Herdr).
						canSend := canSend(sess, ps)
						sendBg := p.Foreground.WithAlpha(0.08)
						sendFg := p.MutedForeground
						if canSend {
							sendBg = p.Primary
							sendFg = p.PrimaryForeground
						}
						sendBtn := ui.ButtonBase("Send").
							Size(theme.SendButtonSize, theme.SendButtonSize).
							Radius(theme.RadiusPill).
							Center().
							Background(sendBg).
							Hover(ui.Look{}.Background(p.Primary.WithAlpha(0.86))).
							Shrink(0).
							Children(func() {
								ui.Icon(iconArrowUp).Size(12, 12).Color(sendFg)
							})
						if sendBtn.Clicked() && canSend {
							a.sendComposerText(sess.ID, ps, ps.draft)
						}
					})
			})

		// Subtle footer telemetry strip under the composer (matching desk-herdr-light.webp)
		ui.Row().
			FillWidth().
			PadSides(2, 6, 0, 6).
			Gap(10).
			Items(ui.Center).
			Children(func() {
				if cwd := core.ShortCwd(sess.Cwd); cwd != "" {
					ui.Text(cwd).FontSize(theme.FontMeta).Mono().Color(p.MutedForeground.WithAlpha(0.82)).Ellipsis().Shrink(1).MinWidth(0)
				}
				if branch := sess.EffectiveGitBranch(); branch != "" && !a.narrow() {
					ui.Row().Items(ui.Center).Gap(3).Children(func() {
						ui.Icon(iconGitBranch).Size(10, 10).Color(p.MutedForeground.WithAlpha(0.75))
						ui.Text(branch).FontSize(theme.FontMeta).Color(p.MutedForeground.WithAlpha(0.82))
					})
				}
				ui.Spacer()
				if a.toastText != "" && time.Since(a.toastAt) < toastFor {
					ui.Text(a.toastText).FontSize(theme.FontMeta).Color(p.ControlForeground).Ellipsis().Shrink(1)
				}
			})
	})
}

func (a *App) renderModelEffortChip(p theme.Palette, sess core.Session) {
	modelName := core.ModelDisplayName(sess.Settings.Model)
	if modelName == "" {
		modelName = "Model"
	}
	effortLabel := effortDisplay(sess.Settings.Effort)
	chipLabel := modelName
	if effortLabel != "" {
		chipLabel += " · " + effortLabel
	}
	if a.narrow() {
		effortLabel = ""
	}

	anchor := ui.ButtonBase("Model: " + chipLabel).
		Height(theme.SendButtonSize).
		PadX(7).
		Radius(theme.RadiusControl).
		Items(ui.Center).
		Gap(4).
		Hover(ui.Look{}.Background(p.Hover)).
		Children(func() {
			ui.Text(modelName).FontSize(theme.FontMeta).Weight(gfx.WeightMedium).Color(p.ControlForeground).Ellipsis().Shrink(1).MinWidth(0)
			if effortLabel != "" {
				ui.Text("· " + effortLabel).FontSize(theme.FontMeta).Color(p.MutedForeground)
			}
		})
	if anchor.Clicked() {
		a.modelMenuOpen = !a.modelMenuOpen
		a.permMenuOpen = false
	}

	models := a.knownModels(sess)
	ui.Popover(anchor, &a.modelMenuOpen, ui.PopoverSpec{
		Side:   style.PopoverTop,
		Align:  ui.Start,
		Offset: 6,
	}, func() {
		ui.Column().
			Width(240).
			Pad(5).
			Gap(2).
			Background(p.Popover).
			Border(1, p.Border).
			Radius(theme.RadiusPopup).
			Shadow(gfx.ShadowMD).
			Children(func() {
				a.renderMenuTitle(p, "Model")
				for _, m := range models {
					if a.renderMenuRow(p, "Model ", m, core.ModelDisplayName(m), sess.Settings.Model == m) {
						a.report(a.backend.SetModel(context.Background(), sess.ID, m, ""))
						a.modelMenuOpen = false
					}
				}
				if efforts := sess.Agent.Efforts(); len(efforts) > 0 {
					a.renderMenuTitle(p, "Effort")
					for _, e := range efforts {
						if a.renderMenuRow(p, "Effort ", e, e, strings.EqualFold(sess.Settings.Effort, e)) {
							a.report(a.backend.SetModel(context.Background(), sess.ID, "", e))
							a.modelMenuOpen = false
						}
					}
				}
			})
	})
}

func (a *App) renderMenuTitle(p theme.Palette, title string) {
	ui.Text(title).
		FontSize(theme.FontMeta).
		Weight(gfx.WeightMedium).
		Color(p.MutedForeground).
		PadSides(4, 8, 4, 8)
}

// renderMenuRow draws one choice of a composer menu and reports a click on it.
func (a *App) renderMenuRow(p theme.Palette, kind, value, label string, selected bool) bool {
	ui.Key("menu-" + kind + value)
	return ui.ButtonBase(kind + label).
		FillWidth().
		Height(26).
		PadX(8).
		Radius(theme.RadiusControl).
		Items(ui.Center).
		Gap(6).
		Hover(ui.Look{}.Background(p.Hover)).
		Children(func() {
			ui.Text(label).FontSize(theme.FontControl).Color(p.Foreground).Ellipsis().Grow(1).Shrink(1)
			if selected {
				ui.Icon(iconCheck).Size(11.5, 11.5).Color(p.Foreground).Shrink(0)
			}
		}).
		Clicked()
}

// maxKnownModels keeps the model menu short.
const maxKnownModels = 6

// knownModels lists models to offer for the session: those the user's own
// sessions of the same CLI ran with, latest first. No list is built in, because
// a built-in one goes stale; Claude's aliases always name the current models.
func (a *App) knownModels(sess core.Session) []string {
	sessions := a.backend.Sessions()
	sort.SliceStable(sessions, func(i, j int) bool { return sessions[i].LastActive.After(sessions[j].LastActive) })
	var out []string
	add := func(m string) {
		if m != "" && !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	add(sess.Settings.Model)
	for _, s := range sessions {
		if s.Agent == sess.Agent && len(out) < maxKnownModels {
			add(s.Settings.Model)
		}
	}
	if sess.Agent == core.AgentClaude {
		add("opus")
		add("sonnet")
		add("haiku")
	}
	return out
}

func (a *App) renderPermissionChip(p theme.Palette, sess core.Session) {
	modes := sess.Agent.PermissionModes()
	if len(modes) == 0 {
		return
	}
	mode := sess.EffectivePermissionMode()
	label := permDisplay(mode)
	iconCol := p.MutedForeground
	if mode == core.PermissionBypass {
		iconCol = p.StatusBlocked
	} else if mode == core.PermissionAuto {
		iconCol = p.StatusDone
	}

	anchor := ui.ButtonBase("Permission: " + label).
		Height(theme.SendButtonSize).
		PadX(7).
		Radius(theme.RadiusControl).
		Items(ui.Center).
		Gap(4).
		Hover(ui.Look{}.Background(p.Hover)).
		Children(func() {
			ui.Icon(iconShield).Size(11, 11).Color(iconCol).Shrink(0)
			ui.Text(label).FontSize(theme.FontMeta).Color(p.ControlForeground)
		})
	if anchor.Clicked() {
		a.permMenuOpen = !a.permMenuOpen
		a.modelMenuOpen = false
	}

	ui.Popover(anchor, &a.permMenuOpen, ui.PopoverSpec{
		Side:   style.PopoverTop,
		Align:  ui.Start,
		Offset: 6,
	}, func() {
		ui.Column().
			Width(176).
			Pad(5).
			Gap(2).
			Background(p.Popover).
			Border(1, p.Border).
			Radius(theme.RadiusPopup).
			Shadow(gfx.ShadowMD).
			Children(func() {
				a.renderMenuTitle(p, "Permission mode")
				for _, m := range modes {
					if a.renderMenuRow(p, "Mode ", m, permDisplay(m), mode == m) {
						a.report(a.backend.SetPermissionMode(context.Background(), sess.ID, m))
						a.permMenuOpen = false
					}
				}
			})
	})
}

// attachFiles asks for files and adds their paths to the draft.
func (a *App) attachFiles(ps *paneState) {
	err := desktop.OpenFiles(desktop.OpenFileOptions{Title: "Attach files", AllowMultiple: true}, func(files []gfx.FileDropFile, err error) {
		if errors.Is(err, desktop.ErrOpenCanceled) || !a.report(err) {
			return
		}
		for _, f := range files {
			if path := ui.FilePath(f); path != "" {
				ps.attachedFiles = append(ps.attachedFiles, path)
			}
		}
	})
	a.report(err)
}

// withAttachments names the attached files below the message. The CLIs read
// files by path.
func withAttachments(text string, files []string) string {
	text = strings.TrimSpace(text)
	if len(files) == 0 {
		return text
	}
	list := "Attached files:\n- " + strings.Join(files, "\n- ")
	if text == "" {
		return list
	}
	return text + "\n\n" + list
}

func (a *App) sendComposerText(sessionID string, ps *paneState, text string) {
	msg := withAttachments(text, ps.attachedFiles)
	if msg == "" {
		return
	}
	// On an error the draft stays for another try.
	if !a.report(a.backend.SendMessage(context.Background(), sessionID, msg)) {
		return
	}
	ps.draft = ""
	ps.attachedFiles = nil
	ps.scrollToEnd = true
}

func effortDisplay(effort string) string {
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "low":
		return "low effort"
	case "medium":
		return "medium effort"
	case "high":
		return "high effort"
	case "max":
		return "max effort"
	case "auto":
		return "auto effort"
	case "":
		return ""
	default:
		return effort
	}
}

func permDisplay(mode string) string {
	switch mode {
	case core.PermissionAsk:
		return "Ask"
	case core.PermissionAuto:
		return "Auto"
	case core.PermissionBypass:
		return "Bypass"
	case "":
		return "Default mode"
	default:
		return strings.ToUpper(mode[:1]) + mode[1:]
	}
}
