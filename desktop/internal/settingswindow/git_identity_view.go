package settingswindow

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// GitIdentitySource provides read-only inspection and guarded single-field writes for Git's
// user.name and user.email configuration via Rust Core.
type GitIdentitySource interface {
	Inspect(ctx context.Context, scope core.GitIdentityScope) (core.GitSetupState, error)
	Configure(ctx context.Context, req core.GitConfigureIdentityRequest) (core.GitSetupState, error)
}

type gitIdentityWork struct {
	source   GitIdentitySource
	scope    core.GitIdentityScope
	write    bool
	key      core.GitIdentityKey
	value    *string
	expected *string
}

type gitIdentityDraft struct {
	ready, busy, stale bool
	untrusted          bool
	failureSigning     bool
	scope              core.GitIdentityScope
	state              core.GitSetupState
	name, email        ui.Field
	nameBase           string
	emailBase          string
	gpgSignDraft       bool
	gpgSignBase        bool
	gpgFormatDraft     string
	gpgFormatBase      string
	signingKey         ui.Field
	signingKeyBase     string
	failure            string
	work               *gitIdentityWork
	effect             *ui.EffectState[core.GitSetupState, *gitIdentityWork]
}

func isGitSigningKey(key core.GitIdentityKey) bool {
	return key == core.GitIdentityGpgSign || key == core.GitIdentityGpgFormat || key == core.GitIdentitySigningKey
}

var gitIdentityScopes = []core.GitIdentityScope{core.GitIdentityLocal, core.GitIdentityGlobal}

func gitIdentityDisplayValue(configured, effective *string) string {
	if configured != nil {
		return *configured
	}
	if effective != nil {
		return *effective
	}
	return ""
}

func (w *window) startGitIdentityInspect(scope core.GitIdentityScope) {
	d := &w.gitIdentity
	if d.busy || w.sess.finished.Load() {
		return
	}
	if scope == "" {
		scope = core.GitIdentityLocal
	}
	d.scope = scope
	w.runGitIdentityWork(&gitIdentityWork{
		source: w.ctrl.opts.GitIdentity,
		scope:  scope,
	})
}

func (w *window) startGitIdentityWrite(key core.GitIdentityKey, value *string, expected *string) {
	d := &w.gitIdentity
	if d.busy || w.sess.finished.Load() {
		return
	}
	w.runGitIdentityWork(&gitIdentityWork{
		source:   w.ctrl.opts.GitIdentity,
		scope:    d.scope,
		write:    true,
		key:      key,
		value:    value,
		expected: expected,
	})
}

func (w *window) runGitIdentityWork(work *gitIdentityWork) {
	d := &w.gitIdentity
	if d.effect == nil {
		d.effect = ui.NewEffectKeyed[core.GitSetupState, *gitIdentityWork](func(ctx context.Context, work *gitIdentityWork) (core.GitSetupState, error) {
			ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			if work.source == nil {
				return core.GitSetupState{}, errors.New("git identity source unavailable")
			}
			if !work.write {
				state, err := work.source.Inspect(ctx, work.scope)
				if err != nil {
					return core.GitSetupState{}, err
				}
				// Outside a repository, local scope cannot be edited; inspect global scope instead.
				if !state.IsRepository && work.scope == core.GitIdentityLocal {
					return work.source.Inspect(ctx, core.GitIdentityGlobal)
				}
				return state, nil
			}
			return work.source.Configure(ctx, core.GitConfigureIdentityRequest{
				Scope:    work.scope,
				Key:      work.key,
				Value:    work.value,
				Expected: &core.GitExpectedIdentityValue{Value: work.expected},
			})
		}).Sequential()
	}
	d.work = work
	d.busy = true
	d.failure = ""
	d.failureSigning = false
	w.inv.Invalidate()
}

func (w *window) takeGitIdentity() {
	d := &w.gitIdentity
	if d.effect == nil {
		return
	}
	result, err, ok := d.effect.Take()
	if !ok {
		return
	}
	d.busy = false
	if err != nil {
		d.failureSigning = d.work != nil && d.work.write && isGitSigningKey(d.work.key)
		lang := w.marketLanguage()
		if core.IsGitUntrustedWorkspace(err) {
			d.ready = true
			d.stale = false
			d.untrusted = true
			d.failure = i18n.Shared(lang, "desktop.git.settings.identityUntrustedWorkspace")
			return
		}
		d.stale = true
		d.untrusted = false
		if core.IsGitIdentityChanged(err) {
			d.failure = i18n.Shared(lang, "desktop.git.settings.identityConflict")
		} else {
			d.failure = i18n.SharedFormat(lang, "desktop.git.settings.identityFailed", map[string]string{"reason": err.Error()})
		}
		w.reportEssentialsFailure("git_identity", err)
		return
	}
	// Preserve unsaved edits on sibling fields when saving a single field in the same scope;
	// explicit reloads and scope switches replace all drafts with authoritative Git values.
	preserveDirty := d.ready && d.work != nil && d.work.write && d.work.scope == result.Scope
	nameDirty := strings.TrimSpace(d.name.Text()) != strings.TrimSpace(d.nameBase)
	emailDirty := strings.TrimSpace(d.email.Text()) != strings.TrimSpace(d.emailBase)
	gpgSignDirty := d.gpgSignDraft != d.gpgSignBase
	gpgFormatDirty := d.gpgFormatDraft != d.gpgFormatBase
	signingKeyDirty := strings.TrimSpace(d.signingKey.Text()) != strings.TrimSpace(d.signingKeyBase)

	d.state = result
	d.scope = result.Scope
	d.ready = true
	d.stale = false
	d.untrusted = false
	d.failure = ""
	d.failureSigning = false
	d.nameBase = gitIdentityDisplayValue(result.ConfiguredName, result.EffectiveName)
	d.emailBase = gitIdentityDisplayValue(result.ConfiguredEmail, result.EffectiveEmail)
	d.gpgSignBase = gitSigningBoolValue(result.ConfiguredGpgSign, result.EffectiveGpgSign)
	d.gpgFormatBase = gitSigningFormatValue(result.ConfiguredGpgFormat, result.EffectiveGpgFormat)
	d.signingKeyBase = gitIdentityDisplayValue(result.ConfiguredSigningKey, result.EffectiveSigningKey)

	if !preserveDirty || d.work.key == core.GitIdentityName || !nameDirty {
		d.name.SetText(d.nameBase)
	}
	if !preserveDirty || d.work.key == core.GitIdentityEmail || !emailDirty {
		d.email.SetText(d.emailBase)
	}
	if !preserveDirty || d.work.key == core.GitIdentityGpgSign || !gpgSignDirty {
		d.gpgSignDraft = d.gpgSignBase
	}
	if !preserveDirty || d.work.key == core.GitIdentityGpgFormat || !gpgFormatDirty {
		d.gpgFormatDraft = d.gpgFormatBase
	}
	if !preserveDirty || d.work.key == core.GitIdentitySigningKey || !signingKeyDirty {
		d.signingKey.SetText(d.signingKeyBase)
	}
}

func (w *window) gitIdentityOriginLabel(language i18n.Language, origin *core.GitConfigOrigin) string {
	if origin == nil {
		return ""
	}
	switch origin.Scope {
	case "local":
		return i18n.Shared(language, "desktop.git.settings.scopeLocal")
	case "global":
		return i18n.Shared(language, "desktop.git.settings.scopeGlobal")
	default:
		if origin.File != nil && *origin.File != "" {
			return *origin.File
		}
		return origin.Scope
	}
}

func (w *window) gitIdentityStatusText(language i18n.Language, configured, effective *string, origin *core.GitConfigOrigin) string {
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
			"value":  *effective,
			"source": source,
		})
	}
	return i18n.Shared(language, "desktop.git.settings.identityUnset")
}

// gitIdentityCard declares the source-backed Git commit identity card: scope selector, target
// config file path, author name/email draft inputs with effective-value status badges, and
// explicit Save / Reset / Reload actions.
func (w *window) gitIdentityCard(language i18n.Language) {
	if w.ctrl.opts.GitIdentity == nil {
		return
	}
	d := &w.gitIdentity
	if d.work == nil {
		w.startGitIdentityInspect(core.GitIdentityLocal)
	}
	title := i18n.Shared(language, "desktop.git.settings.identity")
	help := i18n.Shared(language, "desktop.git.settings.identityHelp")
	w.card(title, help, func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			if !d.ready && d.busy {
				ui.Text(i18n.Shared(language, "desktop.git.settings.identityLoading")).Color(w.pal.muted)
				return
			}
			// Scope selector + Reload button.
			scopeTitle := i18n.Shared(language, "desktop.git.settings.identityScope")
			scopeHelp := i18n.Shared(language, "desktop.git.settings.identityScopeHelp")
			selectedScope := d.scope
			if selectedScope == "" {
				selectedScope = core.GitIdentityGlobal
			}
			scopeChoices := gitIdentityScopes
			if d.ready && !d.state.IsRepository {
				scopeChoices = []core.GitIdentityScope{core.GitIdentityGlobal}
			}
			scopeLabel := func(scope core.GitIdentityScope) string {
				if scope == core.GitIdentityLocal {
					return i18n.Shared(language, "desktop.git.settings.scopeLocal")
				}
				return i18n.Shared(language, "desktop.git.settings.scopeGlobal")
			}
			w.settingsRow(scopeTitle, scopeHelp, func() {
				ui.Part("scopeControls")
				ui.Row().Items(ui.Center).Gap(8).Children(func() {
					if d.busy {
						// Split identity while busy so any open scope popup closes immediately.
						shown := selectedScope
						ui.Part("scope-disabled")
						ui.Select(&shown, scopeChoices, scopeLabel).Width(selectWidth).Label(scopeTitle).Disabled(true)
					} else {
						ui.Part("scope")
						if ui.Select(&selectedScope, scopeChoices, scopeLabel).Width(selectWidth).Label(scopeTitle).Changed() {
							// Call directly because keyboard Select commits fire Changed() outside the pointer event pass.
							w.startGitIdentityInspect(selectedScope)
						}
					}
					ui.Part("reload")
					if ui.Button(i18n.Shared(language, "desktop.git.settings.identityReload")).Outline().Disabled(d.busy).Clicked() && !d.busy {
						scope := d.scope
						ui.After(func() { w.startGitIdentityInspect(scope) })
					}
				})
			})
			if d.ready && !d.state.IsRepository {
				ui.Text(i18n.Shared(language, "desktop.git.settings.identityNotRepository")).FontSize(w.theme.Metrics.FontSizeS).Color(w.pal.muted)
			}
			if d.state.TargetFile != nil && *d.state.TargetFile != "" {
				ui.Text(i18n.SharedFormat(language, "desktop.git.settings.identityTarget", map[string]string{
					"path": *d.state.TargetFile,
				})).FontSize(w.theme.Metrics.FontSizeS).Color(w.pal.muted).Ellipsis()
			}
			ui.Part("nameRow")
			w.gitIdentityFieldRow(language, core.GitIdentityName,
				i18n.Shared(language, "desktop.git.settings.identityName"),
				&d.name, d.nameBase, d.state.ConfiguredName, d.state.EffectiveName, d.state.EffectiveNameOrigin)
			ui.Part("emailRow")
			w.gitIdentityFieldRow(language, core.GitIdentityEmail,
				i18n.Shared(language, "desktop.git.settings.identityEmail"),
				&d.email, d.emailBase, d.state.ConfiguredEmail, d.state.EffectiveEmail, d.state.EffectiveEmailOrigin)
			if d.failure != "" && !d.failureSigning {
				color := w.pal.danger
				if d.untrusted {
					color = w.pal.muted
				}
				ui.Paragraph(d.failure, 3).Color(color)
			}
		})
	})
}

func (w *window) gitIdentityFieldRow(
	language i18n.Language,
	key core.GitIdentityKey,
	label string,
	field *ui.Field,
	baseline string,
	configured *string,
	effective *string,
	origin *core.GitConfigOrigin,
) {
	d := &w.gitIdentity
	status := w.gitIdentityStatusText(language, configured, effective, origin)
	trimmed := strings.TrimSpace(field.Text())
	dirty := trimmed != strings.TrimSpace(baseline)
	canSave := d.ready && !d.busy && !d.stale && !d.untrusted && trimmed != "" && dirty
	canReset := d.ready && !d.busy && !d.stale && !d.untrusted && configured != nil

	ui.Column().FillWidth().Gap(4).Children(func() {
		ui.Part("head")
		ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
			ui.Text(label).Weight(gfx.WeightMedium)
			ui.Spacer()
			ui.Text(status).FontSize(w.theme.Metrics.FontSizeS).Color(w.pal.muted).Ellipsis()
		})
		ui.Part("edit")
		ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
			ui.Part("input")
			ui.TextField(field, label, label).FillWidth().Grow(1).Disabled(d.busy || d.untrusted)
			ui.Part("save")
			if ui.Button(i18n.Shared(language, "desktop.git.settings.identitySave")).Primary().Disabled(!canSave).Clicked() && canSave {
				val := trimmed
				var expected *string
				if configured != nil {
					v := *configured
					expected = &v
				}
				ui.After(func() { w.startGitIdentityWrite(key, &val, expected) })
			}
			if configured != nil {
				ui.Part("reset")
				if ui.Button(i18n.Shared(language, "desktop.git.settings.identityReset")).Outline().Disabled(!canReset).Clicked() && canReset {
					v := *configured
					ui.After(func() { w.startGitIdentityWrite(key, nil, &v) })
				}
			}
		})
	})
}
