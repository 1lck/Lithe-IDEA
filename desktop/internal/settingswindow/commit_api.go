package settingswindow

import (
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/ai"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// Only the window owns the draft. Never populate the secure field from storage.
type commitAPIDraft struct {
	started, saving      bool
	stored               ai.CommitAPI
	endpoint, model, key ui.Field
	protocol             string
	failure              string
}

func (d *commitAPIDraft) load(api ai.CommitAPI) {
	d.started, d.stored = true, api
	d.endpoint.SetText(api.Endpoint)
	d.model.SetText(api.Model)
	d.key = ui.Field{}
	d.protocol = api.Protocol
	if d.protocol == "" {
		d.protocol = "chatCompletions"
	}
}

func (w *window) commitAPICard() {
	lang := w.marketLanguage()
	d := &w.generation.api
	if !d.started {
		d.load(w.ctrl.opts.CommitAPI())
	}
	w.card(i18n.Shared(lang, "desktop.commitAPI.title"), i18n.Shared(lang, "desktop.commitAPI.help"), func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			endpoint := i18n.Shared(lang, "desktop.commitAPI.endpoint")
			w.settingsRow(endpoint, i18n.Shared(lang, "desktop.commitAPI.endpointHelp"), func() {
				ui.Part("commitURL")
				// i18n-exempt: example: HTTPS base URL with version prefix
				ui.TextField(&d.endpoint, endpoint, "https://example.com/v1").Disabled(d.saving).FillWidth()
			})
			protocol := i18n.Shared(lang, "desktop.commitAPI.protocol")
			w.settingsRow(protocol, i18n.Shared(lang, "desktop.commitAPI.protocolHelp"), func() {
				ui.Part("commitProtocol")
				ui.Select(&d.protocol, []string{"chatCompletions", "responses", "anthropicMessages"}, func(value string) string {
					switch value {
					case "responses":
						return i18n.Shared(lang, "desktop.commitAPI.responses")
					case "anthropicMessages":
						return i18n.Shared(lang, "desktop.commitAPI.anthropic")
					}
					return i18n.Shared(lang, "desktop.commitAPI.chat")
				}).Label(protocol).Disabled(d.saving).FillWidth()
			})
			model := i18n.Shared(lang, "desktop.commitAPI.model")
			w.settingsRow(model, "", func() {
				ui.Part("commitModel")
				ui.TextField(&d.model, model, "").Disabled(d.saving).FillWidth()
			})
			key := i18n.Shared(lang, "desktop.commitAPI.key")
			w.settingsRow(key, "", func() {
				ui.Part("commitKey")
				ui.TextField(&d.key, key, "").Secure().Disabled(d.saving).FillWidth()
			})
			if d.failure != "" {
				ui.Wrap(d.failure).Color(w.pal.danger).FontSize(12)
			}
			if d.stored != (ai.CommitAPI{}) {
				ui.Text(i18n.Shared(lang, "desktop.commitAPI.active")).Color(w.pal.muted).FontSize(12)
			}
			ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
				if d.stored != (ai.CommitAPI{}) {
					ui.Part("commitRemove")
					if ui.Button(i18n.Shared(lang, "desktop.commitAPI.remove")).Outline().Disabled(d.saving).Clicked() {
						w.applyCommitAPI(ai.CommitAPI{}, "")
					}
				}
				ui.Spacer()
				ui.Part("commitSave")
				if ui.Button(i18n.Shared(lang, "desktop.commitAPI.use")).Primary().Disabled(d.saving).Clicked() {
					w.applyCommitAPI(ai.CommitAPI{Endpoint: strings.TrimSpace(d.endpoint.Text()), Model: strings.TrimSpace(d.model.Text()), Protocol: d.protocol}, strings.TrimSpace(d.key.Text()))
				}
			})
		})
	})
}

func (w *window) applyCommitAPI(next ai.CommitAPI, key string) {
	d := &w.generation.api
	d.saving, d.failure = true, ""
	w.ctrl.opts.SaveCommitAPI(d.stored, next, key, func(err error) {
		d.saving = false
		lang := w.marketLanguage()
		switch err {
		case nil:
			d.load(next)
		case ai.ErrCommitAPI:
			d.failure = i18n.Shared(lang, "desktop.commitAPI.invalid")
		case ai.ErrStale:
			d.failure = i18n.Shared(lang, "desktop.commitAPI.conflict")
		default:
			d.failure = i18n.Shared(lang, "desktop.commitAPI.failed")
		}
		w.inv.Invalidate()
	})
}
