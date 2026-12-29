package settingswindow

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/ui"
	"time"
)

// schemeSelectWidth is the scheme drop-down's width: narrower than other selects, so the
// scheme and its four actions fit one line of the window at its minimum width in Chinese.
const schemeSelectWidth = 150

type schemeDraft struct {
	fixed             bool
	defaults, changes shortcuts.Overrides
	ready, open       bool
	operation, id     string
	name              ui.Field
	failure           string
}

func (w *window) reportEssentialsFailure(operation string, err error) {
	reportSettingsError(w.ctrl.opts, operation, err)
}

func (w *window) reduceScheme(request core.KeymapSchemeRequest) bool {
	request.State = w.sess.values.KeymapSchemes
	request.Current = w.sess.values.Keymap
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, err := core.NewClient().ReduceKeymapSchemes(ctx, request)
	if err != nil {
		message := i18n.Shared(w.marketLanguage(), "desktop.keymapSchemes.failed")
		var failure *core.Error
		if errors.As(err, &failure) {
			switch failure.Details {
			case "invalid_name":
				message = i18n.Shared(w.marketLanguage(), "desktop.keymapSchemes.invalidName")
			case "duplicate_name":
				message = i18n.Shared(w.marketLanguage(), "desktop.keymapSchemes.duplicateName")
			case "too_many_schemes":
				message = i18n.Shared(w.marketLanguage(), "desktop.keymapSchemes.limit")
			}
		}
		w.scheme.failure = message
		w.reportEssentialsFailure("keymap_schemes", err)
		return false
	}
	w.applyScheme(result)
	w.scheme.failure = ""
	w.keymap.recording, w.keymap.message = "", ""
	if set := w.ctrl.opts.SetKeymapSchemes; set != nil && request.Operation != "" {
		set(result)
	}
	return true
}

func (w *window) applyScheme(result core.KeymapSchemeResult) {
	w.sess.values.KeymapSchemes = result.State
	w.sess.values.Keymap = result.Bindings
	w.scheme.fixed, w.scheme.defaults = result.Fixed, result.Defaults
	for _, scheme := range result.State.Schemes {
		if scheme.ID == result.State.Active {
			w.scheme.changes = scheme.Bindings
			break
		}
	}
}

func (w *window) updateKeymapScheme(bindings shortcuts.Overrides) bool {
	// An explicit empty object clears a scheme instead of retaining an old map.
	if bindings == nil {
		bindings = shortcuts.Overrides{}
	}
	return w.reduceScheme(core.KeymapSchemeRequest{Operation: "update", Bindings: bindings})
}

func (w *window) keymapSchemeCard() {

	s := &w.scheme
	if !s.ready {
		s.ready = true
		w.reduceScheme(core.KeymapSchemeRequest{})
	}
	state := w.sess.values.KeymapSchemes
	w.card(i18n.Shared(w.marketLanguage(), "desktop.keymapSchemes.scheme"), "", func() {
		ids := make([]string, 0, len(state.Schemes))
		for _, scheme := range state.Schemes {
			ids = append(ids, scheme.ID)
		}
		selected := state.Active
		// The scheme and every action on it share one line, wrapping only where the window
		// is too narrow for them.
		ui.Part("scheme-actions")
		ui.Flow().FillWidth().Gap(8).LineGap(8).Items(ui.Center).Children(func() {
			ui.Part("scheme")
			if ui.Select(&selected, ids, func(id string) string {
				for _, scheme := range state.Schemes {
					if scheme.ID == id {
						if id == "default" {
							return i18n.Shared(w.marketLanguage(), "desktop.keymapSchemes.default")
						}
						return scheme.Name
					}
				}
				return id
			}).Width(schemeSelectWidth).Label(i18n.Shared(w.marketLanguage(), "desktop.keymapSchemes.scheme")).Changed() {
				w.reduceScheme(core.KeymapSchemeRequest{Operation: "select", ID: selected})
			}
			if ui.Button(i18n.Shared(w.marketLanguage(), "desktop.keymapImport.title")).Outline().Small().Clicked() {
				w.openKeymapImport()
			}
			begin := func(operation string) {
				s.operation, s.id, s.open = operation, state.Active, true
				s.name.SetText("")
				s.failure = ""
				for _, scheme := range state.Schemes {
					if scheme.ID == s.id && operation == "rename" {
						s.name.SetText(scheme.Name)
					}
				}
			}
			if ui.Button(i18n.Shared(w.marketLanguage(), "desktop.keymapSchemes.saveAs")).Outline().Small().Clicked() {
				begin("saveAs")
			}
			if ui.Button(i18n.Shared(w.marketLanguage(), "desktop.keymapSchemes.rename")).Outline().Small().Disabled(s.fixed).Clicked() {
				begin("rename")
			}
			if ui.Button(i18n.Shared(w.marketLanguage(), "desktop.keymapSchemes.delete")).Outline().Small().Disabled(s.fixed).Clicked() {
				begin("delete")
			}
		})
		if s.failure != "" && !s.open {
			ui.Wrap(s.failure).Color(w.pal.danger).FontSize(12)
		}
	})
	if !s.open {
		return
	}
	title := i18n.Shared(w.marketLanguage(), "desktop.keymapSchemes.newTitle")
	if s.operation == "rename" {
		title = i18n.Shared(w.marketLanguage(), "desktop.keymapSchemes.renameTitle")
	}
	if s.operation == "delete" {
		title = i18n.Shared(w.marketLanguage(), "desktop.keymapSchemes.delete")
	}
	ui.Part("scheme-name")
	ui.Modal(&s.open, title, ui.ModalSpec{Width: 410}, func() {
		if s.operation != "delete" {
			ui.TextField(&s.name, i18n.Shared(w.marketLanguage(), "desktop.keymapSchemes.name"), "").FillWidth()
		}
		if s.failure != "" {
			ui.Wrap(s.failure).FontSize(12).Color(w.pal.danger)
		}
	}, func() {
		if ui.Button(w.text.Settings.Cancel).Outline().Clicked() {
			s.open = false
		}
		if ui.Button(w.text.Settings.OK).Primary().Clicked() {
			id := s.id
			if s.operation == "saveAs" {
				var random [16]byte
				if _, err := rand.Read(random[:]); err != nil {
					w.reportEssentialsFailure("keymap_schemes", err)
					s.failure = i18n.Shared(w.marketLanguage(), "desktop.keymapSchemes.failed")
					return
				}
				id = hex.EncodeToString(random[:])
			}
			if w.reduceScheme(core.KeymapSchemeRequest{Operation: s.operation, ID: id, Name: s.name.Text()}) {
				s.open = false
			}
		}
	})
}
