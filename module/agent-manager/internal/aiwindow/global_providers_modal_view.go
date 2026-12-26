package aiwindow

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/rowkey"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const globalProviderDialogWidth float32 = 740

// globalProviderModal renders the custom provider Add / Edit dialog, following the compact
// layout with `>` folds for secondary settings (Advanced, More endpoints).
func (w *window) globalProviderModal() {
	pal := &w.pal
	m := w.model
	d := &m.globalProviders.edit
	if !d.open {
		return
	}
	editing := d.editingID != ""
	title := i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.addTitle")
	if editing {
		title = d.name
		if strings.TrimSpace(title) == "" {
			title = i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.editTitle")
		}
	}

	open := true
	closed := ui.Modal(&open, title, ui.ModalSpec{Width: globalProviderDialogWidth, NoClose: d.saving}, func() {
		ui.Scroll().Scrollbars().FillWidth().MaxHeight(640).Children(func() {
			ui.Column().FillWidth().PadSides(2, 6, 4, 2).Gap(12).Children(func() {
				if editing {
					ui.Part("editHeader")
					w.globalProviderEditHeader(d)
				}

				ui.Part("nameRow")
				w.globalFormRow(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.field.name"), "", func() {
					ui.Part("name")
					if ui.TextField(&d.name, i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.field.name"), i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.field.namePlaceholder")).
						FillWidth().Disabled(d.saving).Changed() {
						d.problem = ""
						if !editing && !d.idEdited {
							d.id = deriveProviderID(d.name)
						}
					}
				})

				ui.Part("baseUrlSection")
				w.globalProviderBaseURLSection(d)

				ui.Part("keySection")
				w.globalProviderAccountsSection(d, editing)

				ui.Part("iconSection")
				w.globalProviderIconSection(d)

				ui.Part("modelsSection")
				w.globalProviderModelsSection(d, editing)

				ui.Part("advancedFold")
				w.globalProviderAdvancedFold(d)

				ui.Part("moreEndpointsFold")
				w.globalProviderMoreEndpointsFold(d)

				if d.problem != "" {
					ui.Wrap(w.globalProviderProblemText(d.problem)).FontSize(12).Color(pal.red).FillWidth()
				}
			})
		})
	}, func() {
		ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
			if editing {
				ui.Part("remove")
				if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.remove"), gfx.Icon{}, buttonDanger, d.saving) {
					id, name := d.editingID, d.name
					ui.After(func() { m.askRemoveGlobalProvider(id, name) })
				}
				ui.Part("duplicate")
				if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.duplicate"), gfx.Icon{}, buttonGhost, d.saving) {
					ui.After(m.duplicateGlobalProviderFromDialog)
				}
			}
			ui.Spacer()
			ui.Part("cancel")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, d.saving) {
				ui.After(m.closeGlobalProviderDialog)
			}
			saveLabel := i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.addAction")
			if editing {
				saveLabel = i18n.Shared(w.lang, "desktop.aiWindow.save")
			}
			ui.Part("save")
			if w.textButton(saveLabel, gfx.Icon{}, buttonPrimary, d.saving) {
				ui.After(m.saveGlobalProviderDialog)
			}
		})
	})
	if closed && !d.saving {
		ui.After(m.closeGlobalProviderDialog)
	}
}

func (w *window) globalFormRow(label, help string, control func()) {
	pal := &w.pal
	ui.Row().FillWidth().Gap(12).Items(ui.Start).Children(func() {
		ui.Row().Width(84).Shrink(0).MinHeight(28).Gap(4).Items(ui.Center).Children(func() {
			ui.Text(label).FontSize(12.5).Color(pal.fg2).Ellipsis().Shrink(1).MinWidth(0)
			if help != "" {
				w.infoButton(help)
			}
		})
		ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(6).Children(control)
	})
}

func (w *window) globalProviderEditHeader(d *globalProviderDialog) {
	pal := &w.pal
	ui.Row().FillWidth().Gap(10).Items(ui.Center).Children(func() {
		ui.Part("icon")
		w.renderProviderIcon(d.name, d.icon, d.iconPath, d.pendingIconBitmap, 26, !d.enabled)
		host := hostOfURL(d.currentURL())
		if host != "" {
			ui.Text(host).FontSize(12).Mono().Color(pal.accent).Ellipsis().Shrink(1).MinWidth(0)
		}
		ui.Spacer()
		on := d.enabled
		ui.Part("enabled")
		if w.toggle(&on, d.name, d.saving) {
			want := on
			ui.After(func() {
				if !d.saving {
					d.enabled = want
				}
			})
		}
	})
}

func (w *window) globalProviderBaseURLSection(d *globalProviderDialog) {
	pal := &w.pal
	m := w.model
	w.globalFormRow(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.field.baseUrl"), "", func() {
		// Four-way base protocol segmented control (never System One).
		options := make([]segment, len(agents.WireProtocols))
		chosen := 0
		for i, proto := range agents.WireProtocols {
			options[i] = segment{label: w.wireProtocolLabel(proto)}
			if proto == d.protocol {
				chosen = i
			}
		}
		ui.Part("protocols")
		if picked, changed := w.segmentedDisabled(options, chosen, d.saving); changed {
			next := agents.WireProtocols[picked]
			ui.After(func() {
				if !d.saving {
					d.protocol = next
				}
			})
		}

		// URL field bound to the active protocol tab.
		curURL := d.currentURL()
		ui.Part("url")
		if ui.TextField(
			&curURL,
			i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.field.baseUrl"),
			i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.field.baseUrlPlaceholder"),
		).FillWidth().Mono().Disabled(d.saving).Changed() {
			d.setCurrentURL(curURL)
			d.problem = ""
		}

		// Detect protocol + trial model + test selected models row.
		ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
			detectLabel := i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.detectProtocol")
			if d.detecting {
				detectLabel = i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.detecting")
			}
			ui.Part("detect")
			if w.textButton(detectLabel, gfx.Icon{}, buttonAction, d.saving || d.detecting || m.opts.ProbeKernel == nil) {
				ui.After(m.detectGlobalProviderProtocols)
			}
			w.infoButton(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.detectProtocolHelp"))
			ui.Part("trial")
			ui.TextField(
				&d.trialModel,
				i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.trialModel"),
				i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.trialModelPlaceholder"),
			).Grow(1).MinWidth(0).Mono().Disabled(d.saving)
			ui.Part("testSelected")
			testLabel := i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.testSelectedModels")
			if d.testingModels {
				testLabel = i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.testingModels")
			}
			if w.textButton(testLabel, gfx.Icon{}, buttonAction, d.saving || d.testingModels || m.opts.ProbeKernel == nil) {
				ui.After(func() { m.testGlobalProviderModels(true) })
			}
		})

		if d.detectErr != "" {
			ui.Wrap(w.failureText(d.detectErr)).FontSize(11.5).Color(pal.red).FillWidth()
		}
		if len(d.detectionRows) > 0 {
			ui.Part("detectionTable")
			w.globalProviderDetectionTable(d)
		}
	})
}

func (w *window) globalProviderDetectionTable(d *globalProviderDialog) {
	pal := &w.pal
	m := w.model
	hasOK := false
	ui.Column().FillWidth().Gap(6).Children(func() {
		w.card().Children(func() {
			var keys rowkey.Keys
			for i, row := range d.detectionRows {
				if i > 0 {
					w.rule()
				}
				r := row
				if r.Result.Category == "ok" && !r.NeedsModel {
					hasOK = true
				}
				ui.Key(keys.Next(r.Protocol))
				btn := ui.ButtonBase(w.wireProtocolShortLabel(r.Protocol)).FillWidth().PadSides(6, 10, 6, 10).Gap(8).
					Items(ui.Center).Disabled(d.saving).Hover(ui.Look{}.Background(pal.card2)).Focus(w.focusRing())
				btn.Children(func() {
					ui.Text(w.wireProtocolShortLabel(r.Protocol)).FontSize(12).Weight(gfx.WeightMedium).Color(pal.fg2).Width(74).Shrink(0)
					ui.Text(r.BaseURL).FontSize(11.5).Mono().Color(pal.fg).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
					switch {
					case r.NeedsModel:
						w.tag(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.needsModel"), tagWarn)
					case r.Result.Category == "ok":
						dur := fmt.Sprintf("%.1fs", float64(r.Result.DurationMs)/1000.0) // i18n-exempt: unit: short decimal seconds duration
						if r.Result.DurationMs < 1000 {
							dur = strconv.FormatInt(r.Result.DurationMs, 10) + "ms" // i18n-exempt: unit: short millisecond duration
						}
						w.tag(i18n.SharedFormat(w.lang, "desktop.aiWindow.globalProviders.okDuration", map[string]string{"duration": dur}), tagGreen)
					default:
						w.tag(w.globalProbeCategoryText(r.Result.Category), tagRed)
					}
				})
				if btn.Clicked() {
					proto, u := r.Protocol, r.BaseURL
					ui.After(func() {
						if !d.saving {
							d.protocol = proto
							if u != "" {
								d.setCurrentURL(u)
							}
						}
					})
				}
			}
		})
		if hasOK {
			ui.Row().FillWidth().Children(func() {
				ui.Part("adopt")
				if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.useDetected"), icons.Check, buttonAction, d.saving) {
					ui.After(m.adoptDetectedProtocols)
				}
			})
		}
	})
}

func (w *window) globalProviderAccountsSection(d *globalProviderDialog, editing bool) {
	m := w.model
	if !editing && len(d.accounts) == 0 {
		w.globalFormRow(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.apiKey"), "", func() {
			ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
				ui.Part("newKey")
				tf := ui.TextField(
					&d.newKey,
					i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.apiKey"),
					i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.apiKeyPlaceholder"),
				).Grow(1).MinWidth(0).Mono().Disabled(d.saving)
				if !d.newKeyRevealed {
					tf.Secure()
				}
				showLabel := i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.showKey")
				if d.newKeyRevealed {
					showLabel = i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.hideKey")
				}
				ui.Part("toggleShow")
				if w.textButton(showLabel, gfx.Icon{}, buttonGhost, d.saving) {
					ui.After(func() {
						if !d.saving {
							d.newKeyRevealed = !d.newKeyRevealed
						}
					})
				}
				if strings.TrimSpace(d.newKey) != "" {
					ui.Part("copyNew")
					if w.iconButton(icons.Copy, i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.copyKey"), d.saving) {
						secret := d.newKey
						ui.After(func() {
							if !d.saving {
								m.copyGlobalKey("new", "primary", secret)
							}
						})
					}
				}
			})
		})
		return
	}

	w.globalFormRow(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.accounts"), "", func() {
		w.card().Children(func() {
			var keys rowkey.Keys
			first := true
			for i := range d.accounts {
				if d.accounts[i].removed {
					continue
				}
				if !first {
					w.rule()
				}
				first = false
				idx := i
				acct := &d.accounts[idx]
				ui.Key(keys.Next(acct.id))
				w.globalProviderAccountRow(d, idx)
			}
			if !first {
				w.rule()
			}
			ui.Row().FillWidth().PadSides(6, 10, 6, 10).Children(func() {
				ui.Part("addAccount")
				if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.addAccount"), icons.Plus, buttonGhost, d.saving) {
					ui.After(m.addDialogAccount)
				}
			})
		})
	})
}

func (w *window) globalProviderAccountRow(d *globalProviderDialog, idx int) {
	pal := &w.pal
	m := w.model
	acct := &d.accounts[idx]
	active := d.activeAccount == acct.id

	ui.Column().FillWidth().PadSides(8, 10, 8, 10).Gap(6).Children(func() {
		ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
			ui.Part("activate")
			checkIcon := icons.Check
			if active {
				ui.Row().Size(20, 20).Radius(10).Background(pal.accent).Center().Shrink(0).Children(func() {
					ui.Icon(checkIcon).Size(12, 12).Color(pal.accentFg)
				})
			} else {
				btn := ui.ButtonBase(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.useAccount")).
					Size(20, 20).Radius(10).Border(1, pal.line).Center().Shrink(0).
					Disabled(d.saving).Hover(ui.Look{}.Background(pal.pill)).Focus(w.focusRing())
				if btn.Clicked() {
					id := acct.id
					ui.After(func() {
						if !d.saving {
							d.activeAccount = id
						}
					})
				}
			}

			display := acct.masked
			if acct.revealed && acct.secret != "" {
				display = acct.secret
			}
			if display == "" {
				display = i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.noKey")
			}
			ui.Text(display).FontSize(12).Mono().Color(pal.fg).Ellipsis().Grow(1).Shrink(1).MinWidth(0)

			// Show/hide, copy, edit, protocol selector, active badge, remove.
			showIcon := icons.Eye
			showTip := i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.showKey")
			if acct.revealed {
				showIcon = icons.EyeOff
				showTip = i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.hideKey")
			}
			ui.Part("show")
			if w.iconButton(showIcon, showTip, d.saving) {
				ui.After(func() { m.revealDialogAccount(idx) })
			}
			ui.Part("copy")
			if w.iconButton(icons.Copy, i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.copyKey"), d.saving) {
				pid, aid, sec := d.editingID, acct.id, acct.secret
				ui.After(func() {
					if !d.saving {
						m.copyGlobalKey(pid, aid, sec)
					}
				})
			}
			ui.Part("edit")
			if w.iconButton(icons.Pencil, i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.editKey"), d.saving) {
				ui.After(func() {
					if !d.saving {
						d.accounts[idx].editing = !d.accounts[idx].editing
					}
				})
			}

			protoVal := acct.protocol
			protoOptions := append([]string{""}, agents.WireProtocols...)
			protoLabel := func(v string) string {
				if v == "" {
					return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.protocol.all")
				}
				return w.wireProtocolShortLabel(v)
			}
			ui.Part("proto")
			if ui.Select(&protoVal, protoOptions, protoLabel).Width(116).Shrink(0).Disabled(d.saving).Changed() {
				chosen := protoVal
				ui.After(func() {
					if !d.saving {
						d.accounts[idx].protocol = chosen
					}
				})
			}

			if active {
				w.tag(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.activeBadge"), tagPlain)
			}
			ui.Part("remove")
			if w.iconButton(icons.Trash2, i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.removeAccount"), d.saving) {
				ui.After(func() {
					if d.saving {
						return
					}
					d.accounts[idx].removed = true
					if d.activeAccount == d.accounts[idx].id {
						d.activeAccount = ""
						for _, other := range d.accounts {
							if !other.removed {
								d.activeAccount = other.id
								break
							}
						}
					}
				})
			}
		})

		if acct.editing {
			ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
				ui.Part("secretInput")
				tf := ui.TextField(
					&acct.secret,
					i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.apiKey"),
					i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.apiKeyPlaceholder"),
				).Grow(1).MinWidth(0).Mono().Disabled(d.saving)
				if !acct.revealed {
					tf.Secure()
				}
				if tf.Changed() {
					acct.dirty = true
					acct.hasKey = strings.TrimSpace(acct.secret) != ""
				}
				ui.Part("labelInput")
				ui.TextField(
					&acct.label,
					i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.accountLabelPlaceholder"),
					i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.accountLabelPlaceholder"),
				).Width(120).Shrink(0).Disabled(d.saving)
			})
		}
	})
}

func (w *window) globalProviderIconSection(d *globalProviderDialog) {
	pal := &w.pal
	m := w.model
	w.globalFormRow(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.icon"), "", func() {
		ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
			ui.Part("preview")
			w.renderProviderIcon(d.name, d.icon, d.iconPath, d.pendingIconBitmap, 30, false)
			ui.Part("choose")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.chooseImage"), gfx.Icon{}, buttonGhost, d.saving || m.opts.ChooseImageFile == nil) {
				ui.After(m.chooseGlobalProviderIconFile)
			}
			fetchLabel := i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.fetchIcon")
			if d.fetchingIcon {
				fetchLabel = i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.fetchingIcon")
			}
			ui.Part("fetch")
			if w.textButton(fetchLabel, gfx.Icon{}, buttonGhost, d.saving || d.fetchingIcon || m.opts.ProbeKernel == nil) {
				ui.After(m.fetchGlobalProviderIcon)
			}
			w.infoButton(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.fetchIconHelp"))
			ui.Part("builtin")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.builtinIcon"), gfx.Icon{}, buttonGhost, d.saving) {
				ui.After(func() {
					if !d.saving {
						d.builtinPickerOpen = !d.builtinPickerOpen
					}
				})
			}
			if d.icon != nil || len(d.pendingIconBytes) > 0 {
				ui.Part("reset")
				if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.defaultIcon"), gfx.Icon{}, buttonGhost, d.saving) {
					ui.After(func() {
						if d.saving {
							return
						}
						d.icon = nil
						d.pendingIconBytes = nil
						d.pendingIconBitmap = gfx.Icon{}
						d.clearIcon = true
						d.iconErr = ""
					})
				}
			}
		})
		if d.iconErr != "" {
			ui.Wrap(w.globalProviderProblemText(d.iconErr)).FontSize(11.5).Color(pal.red).FillWidth()
		}
		if d.builtinPickerOpen {
			ui.Flow().FillWidth().Gap(4).LineGap(4).PadSides(4, 0, 2, 0).Children(func() {
				for _, entry := range builtinProviderIcons {
					name, ic := entry.name, entry.icon
					selected := d.icon != nil && d.icon.Kind == "builtin" && d.icon.Name == name
					ui.Key(name)
					btn := ui.ButtonBase(name).Size(30, 30).Radius(7).Center().Disabled(d.saving).Focus(w.focusRing())
					if selected {
						btn = btn.Background(pal.accentSoft).Border(1, pal.accent)
					} else {
						btn = btn.Background(pal.pill).Hover(ui.Look{}.Background(pal.pillHover))
					}
					btn.Children(func() {
						ui.Icon(ic).Size(15, 15).Color(pal.fg)
					})
					if btn.Clicked() {
						ui.After(func() {
							if d.saving {
								return
							}
							d.icon = &agents.GlobalIcon{Kind: "builtin", Name: name}
							d.pendingIconBytes = nil
							d.pendingIconBitmap = gfx.Icon{}
							d.clearIcon = false
							d.builtinPickerOpen = false
							d.iconErr = ""
						})
					}
				}
			})
		}
	})
}

func (w *window) globalProviderModelsSection(d *globalProviderDialog, editing bool) {
	m := w.model
	w.globalFormRow(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.models"), "", func() {
		if !editing && len(d.models) == 0 {
			ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
				ui.Part("modelsText")
				ui.TextField(
					&d.modelsText,
					i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.models"),
					i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.modelsPlaceholder"),
				).Grow(1).MinWidth(0).Mono().Disabled(d.saving)
				ui.Part("fetch")
				if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.fetchModels"), gfx.Icon{}, buttonAction, d.saving || d.fetchingModels || m.opts.ProbeKernel == nil) {
					ui.After(m.fetchGlobalProviderModels)
				}
				ui.Part("test")
				if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.testModels"), gfx.Icon{}, buttonAction, d.saving || d.testingModels || m.opts.ProbeKernel == nil) {
					ui.After(func() { m.testGlobalProviderModels(false) })
				}
			})
			return
		}

		// Filter segmented control: Provider list | Selected only | Latest per family.
		filters := []segment{
			{label: i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.filterAll")},
			{label: i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.filterSelected")},
			{label: i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.filterLatest")},
		}
		filterKeys := []string{"all", "selected", "latest"}
		chosen := slices.Index(filterKeys, d.modelFilter)
		if chosen < 0 {
			chosen = 0
		}
		ui.Part("filter")
		if picked, changed := w.segmentedDisabled(filters, chosen, d.saving); changed {
			next := filterKeys[picked]
			ui.After(func() {
				if d.saving {
					return
				}
				d.modelFilter = next
				if next == "latest" && len(d.latestIDs) == 0 {
					m.refreshGlobalDialogFamilies()
				}
			})
		}

		// Bulk actions: Select all | Select none | Select working.
		ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
			ui.Part("selectAll")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.selectAll"), gfx.Icon{}, buttonAction, d.saving || len(d.models) == 0) {
				ui.After(func() {
					if d.saving {
						return
					}
					for i := range d.models {
						d.models[i].Selected = true
					}
				})
			}
			ui.Part("selectNone")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.selectNone"), gfx.Icon{}, buttonAction, d.saving || len(d.models) == 0) {
				ui.After(func() {
					if d.saving {
						return
					}
					for i := range d.models {
						d.models[i].Selected = false
					}
				})
			}
			if len(d.modelResults) > 0 {
				ui.Part("selectWorking")
				if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.selectAvailable"), gfx.Icon{}, buttonAction, d.saving) {
					ui.After(func() {
						if d.saving {
							return
						}
						for i := range d.models {
							r, ok := d.modelResults[d.models[i].ID]
							d.models[i].Selected = ok && r.Category == "ok"
						}
					})
				}
			}
		})

		// Visible model chips with collapse/expand.
		visibleIdx := make([]int, 0, len(d.models))
		for i, mod := range d.models {
			switch d.modelFilter {
			case "selected":
				if !mod.Selected {
					continue
				}
			case "latest":
				if len(d.latestIDs) > 0 && !d.latestIDs[mod.ID] {
					continue
				}
			}
			visibleIdx = append(visibleIdx, i)
		}
		limit := len(visibleIdx)
		if !d.modelsExpanded && limit > collapsedModelChips {
			limit = collapsedModelChips
		}
		if len(visibleIdx) > 0 {
			ui.Flow().FillWidth().Gap(6).LineGap(6).Children(func() {
				var keys rowkey.Keys
				for _, idx := range visibleIdx[:limit] {
					mod := d.models[idx]
					modelIdx := idx
					ui.Key(keys.Next(mod.ID))
					w.globalProviderModelChip(d, modelIdx)
				}
				if len(visibleIdx) > collapsedModelChips {
					ui.Part("expand")
					var label string
					if d.modelsExpanded {
						label = i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.hideRemaining")
					} else {
						label = i18n.SharedFormat(w.lang, "desktop.aiWindow.globalProviders.showRemaining", map[string]string{
							"count": strconv.Itoa(len(visibleIdx) - collapsedModelChips),
						})
					}
					if w.textButton(label, gfx.Icon{}, buttonAction, d.saving) {
						ui.After(func() {
							if !d.saving {
								d.modelsExpanded = !d.modelsExpanded
							}
						})
					}
				}
			})
		}

		// Add model + Refetch + Test + Clear row.
		ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
			ui.Part("addModelInput")
			ui.TextField(
				&d.addModelID,
				i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.addModel"),
				i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.addModelPlaceholder"),
			).Grow(1).MinWidth(0).Mono().Disabled(d.saving)
			ui.Part("addModel")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.addModel"), gfx.Icon{}, buttonAction, d.saving || strings.TrimSpace(d.addModelID) == "") {
				ui.After(func() {
					if d.saving {
						return
					}
					mid := strings.TrimSpace(d.addModelID)
					if mid == "" {
						return
					}
					for i := range d.models {
						if d.models[i].ID == mid {
							d.models[i].Selected = true
							d.addModelID = ""
							return
						}
					}
					d.models = append(d.models, agents.GlobalModel{ID: mid, Protocol: d.protocol, Selected: true})
					d.addModelID = ""
					m.refreshGlobalDialogFamilies()
				})
			}
			ui.Part("refetch")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.refetchModels"), gfx.Icon{}, buttonAction, d.saving || d.fetchingModels || m.opts.ProbeKernel == nil) {
				ui.After(m.fetchGlobalProviderModels)
			}
			ui.Part("test")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.testModels"), gfx.Icon{}, buttonAction, d.saving || d.testingModels || m.opts.ProbeKernel == nil) {
				ui.After(func() { m.testGlobalProviderModels(true) })
			}
			ui.Part("clear")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.clearModels"), gfx.Icon{}, buttonGhost, d.saving || len(d.models) == 0) {
				ui.After(func() {
					if d.saving {
						return
					}
					d.models = nil
					d.latestIDs = nil
					d.modelResults = nil
					d.modelsSummary = ""
					d.fetched = nil
				})
			}
		})

		if d.fetched != nil {
			ui.Text(w.modelsFetchedText(*d.fetched)).FontSize(11.5).Color(w.pal.muted).Ellipsis()
		}
		if d.modelsSummary != "" {
			w.globalProviderModelsSummaryPill(d.modelsSummary)
		}
	})
}

func (w *window) globalProviderModelChip(d *globalProviderDialog, idx int) {
	pal := &w.pal
	mod := d.models[idx]
	label := mod.Name
	if label == "" {
		label = mod.ID
	}
	btn := ui.ButtonBase(label).Height(26).PadX(8).Gap(5).Radius(13).Items(ui.Center).
		Disabled(d.saving).Focus(w.focusRing())
	if mod.Selected {
		btn = btn.Background(pal.accentSoft).Border(1, pal.accent)
	} else {
		btn = btn.Background(pal.card).Border(1, pal.line).Hover(ui.Look{}.Background(pal.pill))
	}
	btn.Children(func() {
		if mod.Selected {
			ui.Icon(icons.Check).Size(12, 12).Color(pal.accent).Shrink(0)
		}
		nameColor := pal.fg2
		if mod.Selected {
			nameColor = pal.accent
		}
		ui.Text(label).FontSize(11.5).Weight(gfx.WeightMedium).Color(nameColor).Shrink(0)
		if ctxText := formatContextTokens(mod.ContextWindow); ctxText != "" {
			ui.Text(ctxText).FontSize(10.5).Mono().Color(pal.muted).Shrink(0)
		}
		if res, tested := d.modelResults[mod.ID]; tested {
			dotColor := pal.red
			if res.Category == "ok" {
				dotColor = pal.green
			}
			ui.Row().Size(6, 6).Radius(3).Background(dotColor).Shrink(0)
		}
		proto := mod.Protocol
		if proto == "" {
			proto = d.protocol
		}
		ui.Text(w.wireProtocolShortLabel(proto)).FontSize(10.5).Color(pal.muted).Shrink(0)
	})
	if btn.Clicked() {
		ui.After(func() {
			if !d.saving {
				d.models[idx].Selected = !d.models[idx].Selected
			}
		})
	}
}

// modelsFetchedText says how many models a fetch found and how they differ from the list before it.
func (w *window) modelsFetchedText(f modelsFetched) string {
	total := strconv.Itoa(f.total)
	switch {
	case f.first:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.globalProviders.fetchedModels", map[string]string{"count": total})
	case f.added == 0 && f.gone == 0:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.globalProviders.fetchedModelsSame", map[string]string{"count": total})
	}
	return i18n.SharedFormat(w.lang, "desktop.aiWindow.globalProviders.fetchedModelsChanged", map[string]string{
		"count": total, "added": strconv.Itoa(f.added), "gone": strconv.Itoa(f.gone),
	})
}

func (w *window) globalProviderModelsSummaryPill(summary string) {
	if strings.HasPrefix(summary, "all:") {
		countText := strings.TrimPrefix(summary, "all:")
		w.tag(i18n.SharedFormat(w.lang, "desktop.aiWindow.globalProviders.allModelsAvailable", map[string]string{"count": countText}), tagGreen)
		return
	}
	if strings.HasPrefix(summary, "part:") {
		parts := strings.Split(strings.TrimPrefix(summary, "part:"), ":")
		if len(parts) == 2 {
			tone := tagWarn
			if parts[0] == "0" {
				tone = tagRed
			}
			w.tag(i18n.SharedFormat(w.lang, "desktop.aiWindow.globalProviders.modelsSummary", map[string]string{
				"working": parts[0],
				"total":   parts[1],
			}), tone)
		}
	}
}

func (w *window) globalProviderAdvancedFold(d *globalProviderDialog) {
	pal := &w.pal
	chevron := icons.ChevronRight
	if d.advancedOpen {
		chevron = icons.ChevronDown
	}
	label := i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.advanced")
	ui.Column().FillWidth().Gap(8).Children(func() {
		ui.Row().FillWidth().Items(ui.Center).Children(func() {
			ui.Part("toggle")
			btn := ui.ButtonBase(label).Height(26).PadX(4).Gap(5).Radius(6).Items(ui.Center).
				Disabled(d.saving).Hover(ui.Look{}.Background(pal.pill)).Focus(w.focusRing())
			if d.saving {
				btn = btn.Opacity(0.5)
			}
			btn.Children(func() {
				ui.Text(label).FontSize(12.5).Weight(gfx.WeightMedium).Color(pal.fg2).Shrink(0)
				ui.Icon(chevron).Size(13, 13).Color(pal.muted).Shrink(0)
			})
			if btn.Clicked() {
				ui.After(func() {
					if !d.saving {
						d.advancedOpen = !d.advancedOpen
					}
				})
			}
		})
		if d.advancedOpen {
			ui.Column().FillWidth().PadSides(2, 0, 2, 10).Gap(10).Children(func() {
				w.globalFormRow(
					i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.field.id"),
					i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.field.idHelp"),
					func() {
						ui.Part("id")
						if ui.TextField(
							&d.id,
							i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.field.id"),
							i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.field.idPlaceholder"),
						).FillWidth().Mono().Disabled(d.saving).Changed() {
							d.idEdited = true
							d.problem = ""
						}
					},
				)
				w.globalFormRow(
					i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.certificate"),
					i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.skipTlsVerifyHelp"),
					func() {
						skip := d.skipTLSVerify
						ui.Part("skipTls")
						if ui.Checkbox(&skip, i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.skipTlsVerify")).Disabled(d.saving).Changed() {
							d.skipTLSVerify = skip
						}
					},
				)
				w.globalFormRow(
					i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.models"),
					i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.fetchModelsToggleHelp"),
					func() {
						fetch := d.fetchModels
						ui.Part("fetchToggle")
						if ui.Checkbox(&fetch, i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.fetchModelsToggle")).Disabled(d.saving).Changed() {
							d.fetchModels = fetch
						}
					},
				)
			})
		}
	})
}

func (w *window) globalProviderMoreEndpointsFold(d *globalProviderDialog) {
	pal := &w.pal
	chevron := icons.ChevronRight
	if d.moreEndpointsOpen {
		chevron = icons.ChevronDown
	}
	label := i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.moreEndpoints")
	ui.Column().FillWidth().Gap(8).Children(func() {
		ui.Row().FillWidth().Items(ui.Center).Children(func() {
			ui.Part("toggle")
			btn := ui.ButtonBase(label).Height(26).PadX(4).Gap(5).Radius(6).Items(ui.Center).
				Disabled(d.saving).Hover(ui.Look{}.Background(pal.pill)).Focus(w.focusRing())
			if d.saving {
				btn = btn.Opacity(0.5)
			}
			btn.Children(func() {
				ui.Text(label).FontSize(12.5).Weight(gfx.WeightMedium).Color(pal.fg2).Shrink(0)
				ui.Icon(chevron).Size(13, 13).Color(pal.muted).Shrink(0)
			})
			if btn.Clicked() {
				ui.After(func() {
					if !d.saving {
						d.moreEndpointsOpen = !d.moreEndpointsOpen
					}
				})
			}
		})
		if d.moreEndpointsOpen {
			ui.Column().FillWidth().PadSides(2, 0, 2, 10).Gap(8).Children(func() {
				for _, proto := range agents.WireProtocols {
					if proto == d.protocol {
						continue
					}
					p := proto
					ui.Key(p)
					w.globalFormRow(w.wireProtocolShortLabel(p), "", func() {
						val := d.baseURLs[p]
						ui.Part("url")
						if ui.TextField(
							&val,
							w.wireProtocolLabel(p),
							i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.field.baseUrlPlaceholder"),
						).FillWidth().Mono().Disabled(d.saving).Changed() {
							if d.baseURLs == nil {
								d.baseURLs = map[string]string{}
							}
							d.baseURLs[p] = val
							d.problem = ""
						}
					})
				}
			})
		}
	})
}

func (w *window) globalProviderProblemText(code string) string {
	switch code {
	case "desktop.aiWindow.globalProviders.problem.nameRequired":
		return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.problem.nameRequired")
	case "desktop.aiWindow.globalProviders.problem.urlInvalid":
		return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.problem.urlInvalid")
	case "desktop.aiWindow.globalProviders.problem.idInvalid":
		return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.problem.idInvalid")
	case "desktop.aiWindow.globalProviders.problem.duplicateId":
		return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.problem.duplicateId")
	case "desktop.aiWindow.globalProviders.problem.modelRequired":
		return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.problem.modelRequired")
	case "desktop.aiWindow.globalProviders.problem.keyTooLarge":
		return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.problem.keyTooLarge")
	case "desktop.aiWindow.globalProviders.problem.endpointRequired":
		return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.problem.endpointRequired")
	case "desktop.aiWindow.globalProviders.iconFetchFailed":
		return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.iconFetchFailed")
	case "desktop.aiWindow.globalProviders.iconInvalidFile":
		return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.iconInvalidFile")
	}
	if strings.HasPrefix(code, "probe:") {
		return w.globalProbeCategoryText(strings.TrimPrefix(code, "probe:"))
	}
	return w.failureText(code)
}
