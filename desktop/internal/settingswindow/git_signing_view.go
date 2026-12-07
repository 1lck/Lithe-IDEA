package settingswindow

import (
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

var openSigningKeyFiles = app.OpenFiles

var gitSigningFormats = []string{"openpgp", "ssh", "x509"}

func gitSigningBoolValue(configured, effective *string) bool {
	if configured != nil {
		return strings.EqualFold(strings.TrimSpace(*configured), "true")
	}
	if effective != nil {
		return strings.EqualFold(strings.TrimSpace(*effective), "true")
	}
	return false
}

func gitSigningFormatValue(configured, effective *string) string {
	raw := ""
	if configured != nil {
		raw = *configured
	} else if effective != nil {
		raw = *effective
	}
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "ssh":
		return "ssh"
	case "x509":
		return "x509"
	default:
		return "openpgp"
	}
}

func gitSigningFormatLabel(language i18n.Language, format string) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "ssh":
		return i18n.Shared(language, "desktop.git.settings.signingFormatSSH")
	case "x509":
		return i18n.Shared(language, "desktop.git.settings.signingFormatX509")
	default:
		return i18n.Shared(language, "desktop.git.settings.signingFormatOpenPGP")
	}
}

func (w *window) gitSigningBoolStatusText(language i18n.Language, configured, effective *string, origin *core.GitConfigOrigin) string {
	if configured != nil {
		if w.gitIdentity.scope == core.GitIdentityLocal {
			return i18n.Shared(language, "desktop.git.settings.identityLocalOverride")
		}
		return i18n.Shared(language, "desktop.git.settings.identityGlobalValue")
	}
	if effective != nil && *effective != "" {
		label := i18n.Shared(language, "desktop.git.settings.signingDisabled")
		if strings.EqualFold(strings.TrimSpace(*effective), "true") {
			label = i18n.Shared(language, "desktop.git.settings.signingEnabled")
		}
		source := w.gitIdentityOriginLabel(language, origin)
		if source == "" {
			source = i18n.Shared(language, "desktop.git.settings.scopeGlobal")
		}
		return i18n.SharedFormat(language, "desktop.git.settings.identityInherited", map[string]string{
			"value":  label,
			"source": source,
		})
	}
	return i18n.Shared(language, "desktop.git.settings.signingDefaultDisabled")
}

func (w *window) gitSigningFormatStatusText(language i18n.Language, configured, effective *string, origin *core.GitConfigOrigin) string {
	if configured != nil {
		if w.gitIdentity.scope == core.GitIdentityLocal {
			return i18n.Shared(language, "desktop.git.settings.identityLocalOverride")
		}
		return i18n.Shared(language, "desktop.git.settings.identityGlobalValue")
	}
	if effective != nil && *effective != "" {
		source := w.gitIdentityOriginLabel(language, origin)
		if source == "" {
			source = i18n.Shared(language, "desktop.git.settings.scopeGlobal")
		}
		return i18n.SharedFormat(language, "desktop.git.settings.identityInherited", map[string]string{
			"value":  gitSigningFormatLabel(language, *effective),
			"source": source,
		})
	}
	return i18n.Shared(language, "desktop.git.settings.signingDefaultFormat")
}

// gitSigningCard declares the IntelliJ IDEA-style source-backed Commit Signing (GPG / SSH) card:
// commit.gpgsign switch, gpg.format selector, detected GPG/SSH key picker, user.signingkey input
// with optional .pub browser, and explicit Save / Reset controls backed by Core conflict checks.
func (w *window) gitSigningCard(c ui.C, language i18n.Language) {
	if w.ctrl.opts.GitIdentity == nil {
		return
	}
	d := &w.gitIdentity
	title := i18n.Shared(language, "desktop.git.settings.signing")
	help := i18n.Shared(language, "desktop.git.settings.signingHelp")
	w.card(c, title, help, func() {
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			if !d.ready && d.busy {
				ui.Text(c, i18n.Shared(language, "desktop.git.settings.identityLoading")).Color(w.pal.muted)
				return
			}
			// 1. commit.gpgsign
			signTitle := i18n.Shared(language, "desktop.git.settings.signingEnable")
			signHelp := i18n.Shared(language, "desktop.git.settings.signingEnableHelp")
			signDirty := d.gpgSignDraft != d.gpgSignBase
			canSaveSign := d.ready && !d.busy && !d.stale && !d.untrusted && signDirty
			canResetSign := d.ready && !d.busy && !d.stale && !d.untrusted && d.state.ConfiguredGpgSign != nil
			ui.Column(c.Part("gpgSignRow")).FillWidth().Gap(4).Children(func() {
				ui.Row(c.Part("head")).FillWidth().Items(ui.Center).Gap(8).Children(func() {
					w.helpLabel(c, signTitle, signHelp)
					ui.Spacer(c)
					ui.Text(c, w.gitSigningBoolStatusText(language, d.state.ConfiguredGpgSign, d.state.EffectiveGpgSign, d.state.EffectiveGpgSignOrigin)).FontSize(w.theme.Metrics.FontSizeS).Color(w.pal.muted).Ellipsis()
				})
				ui.Row(c.Part("controls")).FillWidth().Items(ui.Center).Gap(8).Children(func() {
					checked := d.gpgSignDraft
					if ui.Switch(c.Part("switch"), &checked, "").Label(signTitle).Disabled(d.busy || d.untrusted).Changed() {
						d.gpgSignDraft = checked
					}
					ui.Spacer(c)
					if ui.Button(c.Part("save"), i18n.Shared(language, "desktop.git.settings.identitySave")).Disabled(!canSaveSign).Clicked() {
						val := "false"
						if d.gpgSignDraft {
							val = "true"
						}
						var expected *string
						if d.state.ConfiguredGpgSign != nil {
							v := *d.state.ConfiguredGpgSign
							expected = &v
						}
						c.After(func() { w.startGitIdentityWrite(core.GitIdentityGpgSign, &val, expected) })
					}
					if d.state.ConfiguredGpgSign != nil {
						if ui.Button(c.Part("reset"), i18n.Shared(language, "desktop.git.settings.identityReset")).Outline().Disabled(!canResetSign).Clicked() {
							v := *d.state.ConfiguredGpgSign
							c.After(func() { w.startGitIdentityWrite(core.GitIdentityGpgSign, nil, &v) })
						}
					}
				})
			})

			// 2. gpg.format
			formatTitle := i18n.Shared(language, "desktop.git.settings.signingFormat")
			formatHelp := i18n.Shared(language, "desktop.git.settings.signingFormatHelp")
			formatDirty := d.gpgFormatDraft != d.gpgFormatBase
			canSaveFormat := d.ready && !d.busy && !d.stale && !d.untrusted && formatDirty
			canResetFormat := d.ready && !d.busy && !d.stale && !d.untrusted && d.state.ConfiguredGpgFormat != nil
			ui.Column(c.Part("gpgFormatRow")).FillWidth().Gap(4).Children(func() {
				ui.Row(c.Part("head")).FillWidth().Items(ui.Center).Gap(8).Children(func() {
					w.helpLabel(c, formatTitle, formatHelp)
					ui.Spacer(c)
					ui.Text(c, w.gitSigningFormatStatusText(language, d.state.ConfiguredGpgFormat, d.state.EffectiveGpgFormat, d.state.EffectiveGpgFormatOrigin)).FontSize(w.theme.Metrics.FontSizeS).Color(w.pal.muted).Ellipsis()
				})
				ui.Row(c.Part("controls")).FillWidth().Items(ui.Center).Gap(8).Children(func() {
					selected := d.gpgFormatDraft
					if selected == "" {
						selected = "openpgp"
					}
					if ui.Select(c.Part("format"), &selected, gitSigningFormats, func(f string) string {
						return gitSigningFormatLabel(language, f)
					}).Width(selectWidth).Label(formatTitle).Disabled(d.busy || d.untrusted).Changed() {
						d.gpgFormatDraft = selected
					}
					ui.Spacer(c)
					if ui.Button(c.Part("save"), i18n.Shared(language, "desktop.git.settings.identitySave")).Disabled(!canSaveFormat).Clicked() {
						val := d.gpgFormatDraft
						var expected *string
						if d.state.ConfiguredGpgFormat != nil {
							v := *d.state.ConfiguredGpgFormat
							expected = &v
						}
						c.After(func() { w.startGitIdentityWrite(core.GitIdentityGpgFormat, &val, expected) })
					}
					if d.state.ConfiguredGpgFormat != nil {
						if ui.Button(c.Part("reset"), i18n.Shared(language, "desktop.git.settings.identityReset")).Outline().Disabled(!canResetFormat).Clicked() {
							v := *d.state.ConfiguredGpgFormat
							c.After(func() { w.startGitIdentityWrite(core.GitIdentityGpgFormat, nil, &v) })
						}
					}
				})
			})

			// 3. user.signingkey (with IDEA-style detected GPG / SSH key picker)
			keyTitle := i18n.Shared(language, "desktop.git.settings.signingKey")
			keyHelp := i18n.Shared(language, "desktop.git.settings.signingKeyHelp")
			keyStatus := w.gitIdentityStatusText(language, d.state.ConfiguredSigningKey, d.state.EffectiveSigningKey, d.state.EffectiveSigningKeyOrigin)
			trimmedKey := strings.TrimSpace(d.signingKey.Text())
			keyDirty := trimmedKey != strings.TrimSpace(d.signingKeyBase)
			canSaveKey := d.ready && !d.busy && !d.stale && !d.untrusted && keyDirty && trimmedKey != ""
			canResetKey := d.ready && !d.busy && !d.stale && !d.untrusted && d.state.ConfiguredSigningKey != nil
			activeFormat := d.gpgFormatDraft
			if activeFormat == "" {
				activeFormat = "openpgp"
			}
			var matchingKeys []core.GitSigningKeyCandidate
			for _, candidate := range d.state.AvailableSigningKeys {
				if strings.EqualFold(candidate.Format, activeFormat) {
					matchingKeys = append(matchingKeys, candidate)
				}
			}

			ui.Column(c.Part("signingKeyRow")).FillWidth().Gap(4).Children(func() {
				ui.Row(c.Part("head")).FillWidth().Items(ui.Center).Gap(8).Children(func() {
					w.helpLabel(c, keyTitle, keyHelp)
					ui.Spacer(c)
					ui.Text(c, keyStatus).FontSize(w.theme.Metrics.FontSizeS).Color(w.pal.muted).Ellipsis()
				})
				if len(matchingKeys) > 0 {
					options := make([]string, 0, len(matchingKeys)+1)
					labels := make(map[string]string, len(matchingKeys)+1)
					options = append(options, "")
					labels[""] = i18n.Shared(language, "desktop.git.settings.signingKeyPickerPlaceholder")
					selectedID := ""
					for _, k := range matchingKeys {
						options = append(options, k.KeyID)
						labels[k.KeyID] = k.Label
						if k.KeyID == trimmedKey {
							selectedID = k.KeyID
						}
					}
					pickerTitle := i18n.Shared(language, "desktop.git.settings.signingKeyPicker")
					ui.Row(c.Part("pickerRow")).FillWidth().Items(ui.Center).Gap(8).Children(func() {
						ui.Text(c, pickerTitle).FontSize(w.theme.Metrics.FontSizeS).Color(w.pal.muted)
						if ui.Select(c.Part("picker"), &selectedID, options, func(id string) string {
							return labels[id]
						}).FillWidth().Grow(1).Label(pickerTitle).Disabled(d.busy || d.untrusted).Changed() && selectedID != "" {
							d.signingKey.SetText(selectedID)
						}
					})
				}
				placeholder := i18n.Shared(language, "desktop.git.settings.signingKeyPlaceholderGPG")
				if activeFormat == "ssh" {
					placeholder = i18n.Shared(language, "desktop.git.settings.signingKeyPlaceholderSSH")
				}
				ui.Row(c.Part("edit")).FillWidth().Items(ui.Center).Gap(8).Children(func() {
					ui.TextField(c.Part("input"), &d.signingKey, placeholder, keyTitle).FillWidth().Grow(1).Disabled(d.busy || d.untrusted)
					if activeFormat == "ssh" {
						if ui.Button(c.Part("browse"), i18n.Shared(language, "desktop.git.settings.executableBrowse")).Outline().Disabled(d.busy || d.untrusted).Clicked() {
							c.After(func() {
								paths, err := openSigningKeyFiles(app.OpenFileOptions{
									Title: i18n.Shared(language, "desktop.git.settings.signingKeyBrowseTitle"),
								})
								if err == nil && len(paths) > 0 && strings.TrimSpace(paths[0]) != "" {
									d.signingKey.SetText(strings.TrimSpace(paths[0]))
									w.inv.Invalidate()
								}
							})
						}
					}
					if ui.Button(c.Part("save"), i18n.Shared(language, "desktop.git.settings.identitySave")).Disabled(!canSaveKey).Clicked() {
						val := trimmedKey
						var expected *string
						if d.state.ConfiguredSigningKey != nil {
							v := *d.state.ConfiguredSigningKey
							expected = &v
						}
						c.After(func() { w.startGitIdentityWrite(core.GitIdentitySigningKey, &val, expected) })
					}
					if d.state.ConfiguredSigningKey != nil {
						if ui.Button(c.Part("reset"), i18n.Shared(language, "desktop.git.settings.identityReset")).Outline().Disabled(!canResetKey).Clicked() {
							v := *d.state.ConfiguredSigningKey
							c.After(func() { w.startGitIdentityWrite(core.GitIdentitySigningKey, nil, &v) })
						}
					}
				})
			})
			if d.failure != "" && d.failureSigning {
				color := w.pal.danger
				if d.untrusted {
					color = w.pal.muted
				}
				ui.Paragraph(c, d.failure, 3).Color(color)
			}
		})
	})
}

func (w *window) helpLabel(c ui.C, label, help string) {
	ui.Row(c.Part("label")).Items(ui.Center).Gap(4).Children(func() {
		ui.Text(c, label).Weight(gfx.WeightMedium)
		if help != "" {
			w.infoButton(c.Part("help"), help)
		}
	})
}
