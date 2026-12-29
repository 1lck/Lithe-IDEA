package settingswindow

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/keymapimport"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

var (
	openKeymapImportFiles     = app.OpenFiles
	openKeymapImportDirectory = app.OpenDirectory
)

func (w *window) openKeymapImport() {
	s := &w.keyImport
	s.gen++
	s.open, s.ready, s.busy, s.failure = true, false, false, nil
	s.result = keymapImportResult{}
	s.request = nil
	s.effect = nil
	s.format = "vscode"
	s.name.SetText("")
	s.providers = nil
	s.providersLoaded = false
	s.providersGen++
	if load := w.ctrl.opts.KeymapImportProviders; load != nil {
		s.providersEffect = ui.NewEffectKeyed[[]KeymapImportProvider, int](func(ctx context.Context, _ int) ([]KeymapImportProvider, error) {
			return load(ctx), nil
		})
	} else {
		s.providersEffect = nil
	}
}

func (w *window) pickKeymapSource() {
	defer w.inv.Invalidate()
	s := &w.keyImport
	if !s.open || s.busy || w.sess.finished.Load() {
		return
	}
	gen := s.gen
	format := s.format
	if pluginID, providerID, isPlugin := parsePluginKeymapSource(format); isPlugin {
		dir, err := openKeymapImportDirectory(app.OpenDirectoryOptions{Title: i18n.Shared(w.marketLanguage(), "desktop.keymapImport.chooseFolder")})
		// log-exempt: 用户取消：关闭原生选择器不读取或保存快捷键。
		if errors.Is(err, app.ErrCanceled) {
			return
		}
		if !s.open || s.busy || s.gen != gen || s.format != format || w.sess.finished.Load() {
			return
		}
		if err != nil {
			s.failure = keymapimport.ErrSource
			w.reportEssentialsFailure("keymap_import", keymapimport.ErrSource)
			return
		}
		if dir == "" {
			return
		}
		if s.name.Text() == "" {
			s.name.SetText(filepath.Base(dir))
		}
		state, current := w.keymapImportInputs()
		w.startKeymapImport(&keymapImportWork{
			Path:           dir,
			Format:         format,
			PluginID:       pluginID,
			ProviderID:     providerID,
			ImportProvider: w.ctrl.opts.ImportKeymapFromProvider,
			State:          state,
			Current:        current,
		})
		return
	}
	pattern := "*.json;*.jsonc"
	if format == "idea" {
		pattern = "*.xml"
	}
	paths, err := openKeymapImportFiles(app.OpenFileOptions{Title: i18n.Shared(w.marketLanguage(), "desktop.keymapImport.chooseFile"), Filters: []app.FileFilter{{Name: i18n.Shared(w.marketLanguage(), "desktop.keymapImport.fileFilter"), Pattern: pattern}}})
	// log-exempt: 用户取消：关闭原生选择器不读取或保存快捷键。
	if errors.Is(err, app.ErrCanceled) {
		return
	}
	// Drop late picker results and errors once the dialog closed, reopened, switched format, or entered busy.
	if !s.open || s.busy || s.gen != gen || s.format != format || w.sess.finished.Load() {
		return
	}
	if err != nil {
		s.failure = keymapimport.ErrSource
		w.reportEssentialsFailure("keymap_import", keymapimport.ErrSource)
		return
	}
	if len(paths) == 0 {
		return
	}
	if s.name.Text() == "" {
		s.name.SetText(strings.TrimSuffix(filepath.Base(paths[0]), filepath.Ext(paths[0])))
	}
	state, current := w.keymapImportInputs()
	w.startKeymapImport(&keymapImportWork{Path: paths[0], Format: format, State: state, Current: current})
}

func (w *window) keymapImportFailure(err error) string {
	language := w.marketLanguage()
	if errors.Is(err, keymapimport.ErrChanged) || errors.Is(err, errKeymapImportStale) {
		return i18n.Shared(language, "desktop.keymapImport.changed")
	}
	if errors.Is(err, ErrKeymapImportUnrecognized) {
		return i18n.Shared(language, "desktop.keymapImport.unrecognized")
	}
	if errors.Is(err, ErrKeymapImportProviderUnavailable) {
		return i18n.Shared(language, "desktop.keymapImport.providerUnavailable")
	}
	var failure *core.Error
	if errors.As(err, &failure) {
		switch failure.Details {
		case "invalid_name":
			return i18n.Shared(language, "desktop.keymapSchemes.invalidName")
		case "duplicate_name":
			return i18n.Shared(language, "desktop.keymapSchemes.duplicateName")
		case "too_many_schemes":
			return i18n.Shared(language, "desktop.keymapSchemes.limit")
		}
	}
	return i18n.Shared(language, "desktop.keymapImport.failed")
}

func (w *window) keymapImportDialog() {
	s := &w.keyImport
	if !s.open {
		return
	}
	language := w.marketLanguage()
	applying := s.busy && s.request != nil && s.request.Apply
	open := s.open
	ui.Part("keymap-import-dialog")
	closed := ui.Modal(&open, i18n.Shared(language, "desktop.keymapImport.title"), ui.ModalSpec{Width: 620, NoClose: applying}, func() {
		ui.Column().FillWidth().Gap(10).Children(func() {
			ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
				sourceLabel := i18n.Shared(language, "desktop.keymapImport.source")
				options := []string{"vscode", "idea"}
				providerLabels := make(map[string]string, len(s.providers))
				for _, provider := range s.providers {
					key := pluginKeymapSource(provider.PluginID, provider.ProviderID)
					options = append(options, key)
					label := provider.DisplayName
					if label == "" {
						label = provider.ProviderID
					}
					providerLabels[key] = label
				}
				labelOf := func(value string) string {
					if value == "idea" {
						return i18n.Shared(language, "desktop.keymapImport.idea")
					}
					if value == "vscode" {
						return i18n.Shared(language, "desktop.keymapImport.vscode")
					}
					if label, ok := providerLabels[value]; ok {
						return label
					}
					return value
				}
				if s.busy {
					shown := s.format
					ui.Part("source-disabled")
					ui.Select(&shown, options, labelOf).Width(230).Label(sourceLabel).Disabled(true)
				} else {
					source := s.format
					ui.Part("source")
					if ui.Select(&source, options, labelOf).Width(230).Label(sourceLabel).Changed() {
						s.format = source
						s.ready = false
						s.failure = nil
						s.result = keymapImportResult{}
						w.inv.Invalidate()
					}
				}
				_, _, isPlugin := parsePluginKeymapSource(s.format)
				helpText := i18n.Shared(language, "desktop.keymapImport.help")
				chooseText := i18n.Shared(language, "desktop.keymapImport.chooseFile")
				if isPlugin {
					helpText = i18n.Shared(language, "desktop.keymapImport.providerHelp")
					chooseText = i18n.Shared(language, "desktop.keymapImport.chooseFolder")
				}
				w.infoButton(helpText)
				if ui.Button(chooseText).Outline().Shrink(0).Disabled(s.busy).Clicked() && !s.busy {
					ui.After(w.pickKeymapSource)
				}
			})
			w.settingsRow(i18n.Shared(language, "desktop.keymapImport.name"), "", func() {
				ui.TextField(&s.name, i18n.Shared(language, "desktop.keymapImport.name"), "").Grow(1).MinWidth(0).Disabled(s.busy)
			})
			if s.busy {
				ui.Text(i18n.Shared(language, "desktop.keymapImport.working")).Color(w.pal.muted)
			}
			if s.failure != nil {
				ui.Wrap(w.keymapImportFailure(s.failure)).Color(w.pal.danger)
			}
			if !s.ready {
				return
			}
			p := s.result.Preview
			shownPath := s.result.Path
			if shownPath == "" {
				shownPath = s.result.Snapshot.Path()
			}
			ui.Text(shownPath).Ellipsis().Color(w.pal.muted)
			ui.Text(i18n.SharedFormat(language, "desktop.keymapImport.summary", map[string]string{"imported": strconv.Itoa(len(p.Imported)), "skipped": strconv.Itoa(len(p.Skipped)), "conflicts": strconv.Itoa(len(p.Conflicts))}))
			if p.Inherited {
				ui.Wrap(i18n.Shared(language, "desktop.keymapImport.inherited")).Color(w.pal.muted)
			}
			if len(p.Conflicts) > 0 {
				ui.Wrap(i18n.Shared(language, "desktop.keymapImport.conflicts")).Color(w.pal.danger)
			}
			count := len(p.Imported) + len(p.Displaced) + len(p.Conflicts) + len(p.Skipped)
			if count == 0 {
				ui.Text(i18n.Shared(language, "desktop.keymapImport.empty")).Color(w.pal.muted)
			} else {
				ui.List(&s.rows, count, func(row ui.ListRow) {
					row.Element.FillWidth().Height(46).Children(func() {
						ui.Column().FillWidth().Gap(3).Children(func() {
							title, detail := w.keymapImportRow(row.Index, p)
							ui.Text(title).FontSize(12).Ellipsis()
							ui.Text(detail).FontSize(11).Color(w.pal.muted).Ellipsis()
						})
					})
				}).Scrollbars().FillWidth().Height(float32(min(230, count*46))).Label(i18n.Shared(language, "desktop.keymapImport.preview"))
			}
		})
	}, func() {
		if ui.Button(w.text.Settings.Cancel).Outline().Disabled(applying).Clicked() && !applying {
			open = false
		}
		canApply := !s.busy && s.ready && s.request != nil && len(s.result.Preview.Imported) > 0 && len(s.result.Preview.Conflicts) == 0 && strings.TrimSpace(s.name.Text()) != ""
		if ui.Button(i18n.Shared(language, "desktop.keymapImport.apply")).Primary().Disabled(!canApply).Clicked() && canApply {
			previous := s.request
			pluginID, providerID, _ := parsePluginKeymapSource(s.format)
			w.startKeymapImport(&keymapImportWork{
				Format:       s.format,
				PluginID:     pluginID,
				ProviderID:   providerID,
				Name:         s.name.Text(),
				Snapshot:     s.result.Snapshot,
				PluginResult: s.result.PluginResult,
				State:        previous.State,
				Current:      previous.Current,
				Apply:        true,
			})
		}
	})
	if (closed || !open) && !applying {
		w.closeKeymapImport()
	}
}

func (w *window) keymapImportActionTitle(id string) string {
	if action, ok := shortcuts.Find(id); ok {
		return action.Title(w.text)
	}
	return id
}
func (w *window) importKeys(keys []string) string {
	parts := make([]string, 0, len(keys))
	for _, text := range keys {
		if chord, ok := shortcuts.Decode(text); ok {
			parts = append(parts, shortcuts.Text(w.text, chord))
		}
	}
	return strings.Join(parts, ", ")
}
func (w *window) keymapImportRow(index int, p keymapimport.Preview) (string, string) {
	language := w.marketLanguage()
	if index < len(p.Imported) {
		row := p.Imported[index]
		keys := w.importKeys(row.Keys)
		if len(row.Keys) == 0 {
			keys = i18n.Shared(language, "desktop.keymapImport.unbound")
		}
		return w.keymapImportActionTitle(row.ID), keys
	}
	index -= len(p.Imported)
	if index < len(p.Displaced) {
		row := p.Displaced[index]
		return w.keymapImportActionTitle(row.ID), i18n.SharedFormat(language, "desktop.keymapImport.displaced", map[string]string{"keys": w.importKeys(row.Keys)})
	}
	index -= len(p.Displaced)
	if index < len(p.Conflicts) {
		row := p.Conflicts[index]
		return w.keymapImportActionTitle(row.ID), i18n.SharedFormat(language, "desktop.keymapImport.conflictWith", map[string]string{"owner": w.keymapImportActionTitle(row.Owner), "key": w.importKeys([]string{row.Key})})
	}
	index -= len(p.Conflicts)
	row := p.Skipped[index]
	return row.Command, w.keymapImportSkipReason(row.Reason)
}
func (w *window) keymapImportSkipReason(reason string) string {
	language := w.marketLanguage()
	switch reason {
	case "conditional":
		return i18n.Shared(language, "desktop.keymapImport.skipConditional")
	case "sequence":
		return i18n.Shared(language, "desktop.keymapImport.skipSequence")
	case "binding_sequence":
		return i18n.Shared(language, "desktop.keymapImport.skipBindingSequence")
	case "arguments":
		return i18n.Shared(language, "desktop.keymapImport.skipArguments")
	case "removal":
		return i18n.Shared(language, "desktop.keymapImport.skipRemoval")
	case "unsupported_key", "unsupported_rule":
		return i18n.Shared(language, "desktop.keymapImport.skipKey")
	case "binding_unsupported_key":
		return i18n.Shared(language, "desktop.keymapImport.skipBindingKey")
	default:
		return i18n.Shared(language, "desktop.keymapImport.skipUnmapped")
	}
}
