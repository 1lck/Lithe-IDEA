package settingswindow

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// GitExecutionTarget keeps a draft attached to the project and file the user inspected.
type GitExecutionTarget struct {
	Root, File   string
	IsRepository bool
}

// GitExecutionSnapshot combines Core's policy with its discovered writable destination.
type GitExecutionSnapshot struct {
	Policy core.GitExecutionState
	Target GitExecutionTarget
}

// GitExecutionSource reads Git configuration and saves one explicitly confirmed draft.
type GitExecutionSource interface {
	Inspect(context.Context, core.GitIdentityScope) (GitExecutionSnapshot, error)
	Configure(context.Context, GitExecutionTarget, core.GitExecutionConfigureRequest) (GitExecutionSnapshot, error)
}

// ErrGitExecutionTargetChanged prevents saving a draft after the project or config target changed.
var ErrGitExecutionTargetChanged = errors.New("git execution settings target changed; reload before saving")

// Git permits an explicitly empty config value; keep it distinct from removing the key.
const gitExecutionUnset = "\x00"

type gitExecutionWork struct {
	source GitExecutionSource
	scope  core.GitIdentityScope
	target GitExecutionTarget
	write  bool
	req    core.GitExecutionConfigureRequest
}

type gitExecutionDraft struct {
	ready, busy, stale, untrusted bool
	scope                         core.GitIdentityScope
	snapshot                      GitExecutionSnapshot
	values                        map[string]string
	baseline                      map[string]string
	failure                       string
	work                          *gitExecutionWork
	effect                        *ui.EffectState[GitExecutionSnapshot, *gitExecutionWork]
}

func (w *window) startGitExecutionInspect(scope core.GitIdentityScope) {
	if scope == "" {
		scope = core.GitIdentityLocal
	}
	w.startGitExecutionWork(&gitExecutionWork{source: w.ctrl.opts.GitExecution, scope: scope})
}

func (w *window) startGitExecutionWrite(field core.GitExecutionField, value *string) {
	d := &w.gitExecution
	if !d.ready || d.stale || d.untrusted {
		return
	}
	w.startGitExecutionWork(&gitExecutionWork{
		source: w.ctrl.opts.GitExecution, scope: d.scope, target: d.snapshot.Target, write: true,
		req: core.GitExecutionConfigureRequest{
			Root: d.snapshot.Target.Root, Scope: d.scope, Key: field.Key, Value: value,
			ExpectedValues: append([]string{}, field.ConfiguredValues...),
		},
	})
}

func (w *window) startGitExecutionWork(work *gitExecutionWork) {
	d := &w.gitExecution
	if d.busy || w.sess.finished.Load() {
		return
	}
	if d.effect == nil {
		d.effect = ui.NewEffectKeyed[GitExecutionSnapshot, *gitExecutionWork](func(ctx context.Context, work *gitExecutionWork) (GitExecutionSnapshot, error) {
			ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			if work.source == nil {
				return GitExecutionSnapshot{}, errors.New("git execution source unavailable")
			}
			if work.write {
				return work.source.Configure(ctx, work.target, work.req)
			}
			return work.source.Inspect(ctx, work.scope)
		}).Sequential()
	}
	d.work, d.busy, d.failure = work, true, ""
	w.inv.Invalidate()
}

func (w *window) takeGitExecution() {
	d := &w.gitExecution
	if d.effect == nil {
		return
	}
	result, err, ok := d.effect.Take()
	if !ok {
		return
	}
	d.busy = false
	language := w.marketLanguage()
	if err != nil {
		d.stale = true
		d.untrusted = core.IsGitUntrustedWorkspace(err)
		switch {
		case d.untrusted:
			d.failure = i18n.Shared(language, "desktop.git.settings.identityUntrustedWorkspace")
		case core.IsGitExecutionChanged(err), errors.Is(err, ErrGitExecutionTargetChanged):
			d.failure = i18n.Shared(language, "desktop.git.settings.identityConflict")
		default:
			d.failure = i18n.SharedFormat(language, "desktop.git.execution.failed", map[string]string{"reason": err.Error()})
		}
		w.reportEssentialsFailure("git_execution", err)
		return
	}
	preserve := d.ready && d.work.write && d.scope == result.Policy.Scope && d.snapshot.Target == result.Target
	values := make(map[string]string, len(result.Policy.Fields))
	baseline := make(map[string]string, len(result.Policy.Fields))
	for _, field := range result.Policy.Fields {
		value := gitExecutionUnset
		if len(field.ConfiguredValues) != 0 {
			value = field.ConfiguredValues[len(field.ConfiguredValues)-1]
		}
		baseline[field.Key], values[field.Key] = value, value
		if preserve && d.work.req.Key != field.Key && d.values[field.Key] != d.baseline[field.Key] {
			values[field.Key] = d.values[field.Key]
		}
	}
	d.snapshot, d.scope = result, result.Policy.Scope
	d.values, d.baseline = values, baseline
	d.ready, d.stale, d.untrusted, d.failure = true, false, false, ""
	if result.Target.IsRepository && result.Policy.FetchError != nil {
		// Inspection can succeed while a malformed fetch override prevents resolving behavior.
		// Keep the editable raw values visible so Reset can repair the actual source.
		d.failure = i18n.SharedFormat(language, "desktop.git.execution.fetchFailed", map[string]string{"reason": result.Policy.FetchError.Message})
		w.reportEssentialsFailure("git_execution_fetch", result.Policy.FetchError)
	}
	// log-exempt: 预期的缺失：非仓库的全局配置仍可编辑，Core 的 fetchError 只说明没有仓库可解析。
}

func gitExecutionScopeLabel(language i18n.Language, scope core.GitIdentityScope) string {
	if scope == core.GitIdentityLocal {
		return i18n.Shared(language, "desktop.git.settings.scopeLocal")
	}
	return i18n.Shared(language, "desktop.git.settings.scopeGlobal")
}

func (w *window) gitExecutionCard(language i18n.Language) {
	if w.ctrl.opts.GitExecution == nil {
		return
	}
	d := &w.gitExecution
	if d.work == nil {
		w.startGitExecutionInspect(core.GitIdentityLocal)
	}
	w.card(i18n.Shared(language, "desktop.git.execution.title"), i18n.Shared(language, "desktop.git.execution.help"), func() {
		ui.Part("executionPolicy")
		ui.Column().FillWidth().Gap(12).Children(func() {
			if !d.ready && d.busy {
				ui.Text(i18n.Shared(language, "desktop.git.settings.identityLoading")).Color(w.pal.muted)
				return
			}
			scope := d.scope
			if scope == "" {
				scope = core.GitIdentityLocal
			}
			choices := gitIdentityScopes
			if d.ready && !d.snapshot.Target.IsRepository {
				choices = []core.GitIdentityScope{core.GitIdentityGlobal}
			}
			w.settingsRow(i18n.Shared(language, "desktop.git.settings.identityScope"), i18n.Shared(language, "desktop.git.execution.scopeHelp"), func() {
				scopeTitle := i18n.Shared(language, "desktop.git.settings.identityScope")
				scopeLabelOf := func(s core.GitIdentityScope) string {
					return gitExecutionScopeLabel(language, s)
				}
				ui.Part("scopeControls")
				ui.Row().Items(ui.Center).Gap(8).Children(func() {
					if d.busy {
						shown := scope
						ui.Part("scope-disabled")
						ui.Select(&shown, choices, scopeLabelOf).Width(selectWidth).Label(scopeTitle).Disabled(true)
					} else {
						ui.Part("scope")
						if ui.Select(&scope, choices, scopeLabelOf).Width(selectWidth).Label(scopeTitle).Changed() {
							// Call directly because keyboard Select commits fire Changed() outside the pointer event pass.
							w.startGitExecutionInspect(scope)
						}
					}
					ui.Part("reload")
					if ui.Button(i18n.Shared(language, "desktop.git.settings.identityReload")).Outline().Disabled(d.busy).Clicked() && !d.busy {
						current := scope
						ui.After(func() { w.startGitExecutionInspect(current) })
					}
				})
			})
			if d.ready && !d.snapshot.Target.IsRepository {
				ui.Text(i18n.Shared(language, "desktop.git.settings.identityNotRepository")).Color(w.pal.muted)
			}
			if d.snapshot.Target.File != "" {
				ui.Text(i18n.SharedFormat(language, "desktop.git.settings.identityTarget", map[string]string{"path": d.snapshot.Target.File})).FontSize(w.theme.Metrics.FontSizeS).Color(w.pal.muted).Ellipsis()
			}
			ui.Part("fields")
			ui.Column().FillWidth().Children(func() {
				for index, field := range d.snapshot.Policy.Fields {
					if index != 0 {
						ui.Part(field.Key + "Divider")
						ui.Row().FillWidth().Height(0.5).Background(w.pal.line)
					}
					ui.Part(field.Key)
					w.gitExecutionFieldRow(language, field)
				}
			})
			if d.failure != "" {
				ui.Paragraph(d.failure, 4).Color(w.pal.danger)
			}
		})
	})
}

func (w *window) gitExecutionFieldRow(language i18n.Language, field core.GitExecutionField) {
	d := &w.gitExecution
	label, help := gitExecutionFieldText(language, field.Key)
	if label == "" {
		return
	}
	effective, source := gitExecutionEffective(language, d.snapshot.Policy, field.Key)
	status := effective
	if source != "" {
		status = i18n.SharedFormat(language, "desktop.git.execution.effectiveSource", map[string]string{"value": effective, "source": source})
	}
	selected := d.values[field.Key]
	choices := append([]string{gitExecutionUnset}, field.Choices...)
	if !slices.Contains(choices, selected) {
		choices = append(choices, selected)
	}
	canWrite := d.ready && !d.busy && !d.stale && !d.untrusted
	ui.Row().FillWidth().PadY(8).Items(ui.Center).Gap(12).Children(func() {
		ui.Part("description")
		ui.Column().WidthPercent(40).Shrink(0).MinWidth(0).Gap(3).Children(func() {
			ui.Part("label")
			ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
				ui.Text(label).FontSize(12).Color(w.pal.text).Shrink(1).MinWidth(0).Ellipsis()
				ui.Part("help")
				w.infoButton(help)
			})
			ui.Text(status).FontSize(w.theme.Metrics.FontSizeS).Color(w.pal.muted).FillWidth().Ellipsis()
		})
		ui.Part("edit")
		ui.Row().Grow(1).Shrink(1).MinWidth(0).Items(ui.Center).Gap(8).Children(func() {
			valueLabelOf := func(value string) string {
				if value == gitExecutionUnset {
					if len(field.ConfiguredValues) != 0 {
						return i18n.Shared(language, "desktop.git.execution.removeOverride")
					}
					return i18n.SharedFormat(language, "desktop.git.execution.noOverride", map[string]string{"value": effective})
				}
				if value == "inherit" && (d.baseline[field.Key] == "inherit" || d.baseline[field.Key] == gitExecutionUnset) {
					if field.Key == "lithe.fetch.submodules" {
						return effective
					}
					return i18n.SharedFormat(language, "desktop.git.execution.followGitValue", map[string]string{"value": effective})
				}
				return gitExecutionValueLabel(language, field.Key, value)
			}
			disabled := d.busy || d.untrusted
			if disabled {
				shown := selected
				ui.Part("value-disabled")
				ui.Select(&shown, choices, valueLabelOf).FillWidth().Grow(1).Shrink(1).MinWidth(0).Label(label).Disabled(true)
			} else {
				ui.Part("value")
				if ui.Select(&selected, choices, valueLabelOf).FillWidth().Grow(1).Shrink(1).MinWidth(0).Label(label).Changed() {
					d.values[field.Key] = selected
				}
			}
			canSave := canWrite && selected != d.baseline[field.Key]
			ui.Part("save")
			if ui.Button(i18n.Shared(language, "desktop.git.settings.identitySave")).Primary().Disabled(!canSave).Clicked() && canSave {
				var value *string
				if selected != gitExecutionUnset {
					v := selected
					value = &v
				}
				ui.After(func() { w.startGitExecutionWrite(field, value) })
			}
			canReset := canWrite && len(field.ConfiguredValues) != 0
			ui.Part("reset")
			if ui.Button(i18n.Shared(language, "desktop.git.settings.identityReset")).Outline().Disabled(!canReset).Clicked() && canReset {
				ui.After(func() { w.startGitExecutionWrite(field, nil) })
			}
		})
	})
}

// gitExecutionEffective only projects values marked effective by Core. It never computes Git
// defaults or config precedence; an absent explicit Git value is reported as such.
func gitExecutionEffective(language i18n.Language, state core.GitExecutionState, key string) (string, string) {
	if key == "lithe.fetch.prune" || key == "lithe.fetch.submodules" || key == "lithe.fetch.tags" {
		if state.FetchOptions == nil {
			return i18n.Shared(language, "desktop.git.execution.unavailable"), ""
		}
		value, name := "", ""
		switch key {
		case "lithe.fetch.prune":
			value, name = "false", "prune"
			if state.FetchOptions.Prune {
				value = "true"
			}
		case "lithe.fetch.submodules":
			value, name = string(state.FetchOptions.Submodules), "submodules"
			if value == "inherit" {
				inherited, origin := gitExecutionEffective(language, state, "fetch.recursesubmodules")
				return i18n.SharedFormat(language, "desktop.git.execution.followGitValue", map[string]string{"value": inherited}), origin
			}
		case "lithe.fetch.tags":
			name = "tags"
			if state.ResolvedFetchBehavior != nil {
				value = state.ResolvedFetchBehavior.Tags.Value
			} else {
				value = string(state.FetchOptions.Tags)
			}
		}
		source := state.FetchSources[name]
		if key == "lithe.fetch.tags" && state.ResolvedFetchBehavior != nil && state.ResolvedFetchBehavior.Tags.Source != nil {
			source = *state.ResolvedFetchBehavior.Tags.Source
		}
		origin := ""
		switch source.Scope {
		case "local", "global":
			origin = gitExecutionScopeLabel(language, core.GitIdentityScope(source.Scope))
		case "application":
			origin = i18n.Shared(language, "desktop.git.execution.applicationDefault")
		}
		if source.Origin != nil {
			origin = *source.Origin
		}
		return gitExecutionValueLabel(language, key, value), origin
	}
	for _, entry := range state.Entries {
		if entry.Key == key && entry.Effective {
			return gitExecutionValueLabel(language, key, entry.Value), entry.Origin
		}
	}
	return i18n.Shared(language, "desktop.git.execution.gitDefault"), ""
}

func gitExecutionValueLabel(language i18n.Language, key, value string) string {
	if key == "pull.rebase" {
		switch value {
		case "true":
			return i18n.Shared(language, "desktop.git.execution.pullRebaseTrue")
		case "false":
			return i18n.Shared(language, "desktop.git.execution.pullRebaseFalse")
		}
	}
	if key == "pull.ff" {
		switch value {
		case "true":
			return i18n.Shared(language, "desktop.git.execution.pullFFTrue")
		case "false":
			return i18n.Shared(language, "desktop.git.execution.pullFFFalse")
		}
	}
	if value == "" {
		return i18n.Shared(language, "desktop.git.execution.emptyValue")
	}
	if value == "true" {
		return i18n.Shared(language, "desktop.git.execution.enabled")
	}
	if value == "false" {
		return i18n.Shared(language, "desktop.git.execution.disabled")
	}
	if value == "inherit" {
		return i18n.Shared(language, "desktop.git.execution.followGit")
	}
	// Core enum spellings are useful alongside the label and are supplied as data.
	switch value {
	case "only", "ffOnly":
		return i18n.Shared(language, "desktop.git.execution.fastForwardOnly")
	case "merges":
		return i18n.Shared(language, "desktop.git.execution.rebaseMerges")
	case "simple":
		return i18n.Shared(language, "desktop.git.execution.pushSimple")
	case "current":
		return i18n.Shared(language, "desktop.git.execution.pushCurrent")
	case "upstream":
		return i18n.Shared(language, "desktop.git.execution.pushUpstream")
	case "matching":
		return i18n.Shared(language, "desktop.git.execution.pushMatching")
	case "nothing":
		return i18n.Shared(language, "desktop.git.execution.pushNothing")
	case "on-demand", "onDemand":
		return i18n.Shared(language, "desktop.git.execution.submodulesOnDemand")
	case "yes":
		return i18n.Shared(language, "desktop.git.execution.enabled")
	case "no":
		return i18n.Shared(language, "desktop.git.execution.disabled")
	case "reachable":
		return i18n.Shared(language, "desktop.git.execution.tagsReachable")
	case "all":
		return i18n.Shared(language, "desktop.git.execution.tagsAll")
	case "none":
		return i18n.Shared(language, "desktop.git.execution.tagsNone")
	case "prune":
		return i18n.Shared(language, "desktop.git.execution.tagsPrune")
	case "remoteDependent":
		return i18n.Shared(language, "desktop.git.execution.tagsRemoteDependent")
	case "custom":
		return i18n.Shared(language, "desktop.git.execution.tagsCustom")
	case "unavailable":
		return i18n.Shared(language, "desktop.git.execution.unavailable")
	}
	return value
}

func gitExecutionFieldText(language i18n.Language, key string) (string, string) {
	switch key {
	case "fetch.prune":
		return i18n.Shared(language, "desktop.git.execution.fetchPrune"), i18n.Shared(language, "desktop.git.execution.fetchPruneHelp")
	case "fetch.prunetags":
		return i18n.Shared(language, "desktop.git.execution.fetchPruneTags"), i18n.Shared(language, "desktop.git.execution.fetchPruneTagsHelp")
	case "fetch.recursesubmodules":
		return i18n.Shared(language, "desktop.git.execution.fetchSubmodules"), i18n.Shared(language, "desktop.git.execution.fetchSubmodulesHelp")
	case "pull.rebase":
		return i18n.Shared(language, "desktop.git.execution.pullRebase"), i18n.Shared(language, "desktop.git.execution.pullRebaseHelp")
	case "pull.ff":
		return i18n.Shared(language, "desktop.git.execution.pullFF"), i18n.Shared(language, "desktop.git.execution.pullFFHelp")
	case "push.default":
		return i18n.Shared(language, "desktop.git.execution.pushDefault"), i18n.Shared(language, "desktop.git.execution.pushDefaultHelp")
	case "credential.usehttppath":
		return i18n.Shared(language, "desktop.git.execution.credentialPath"), i18n.Shared(language, "desktop.git.execution.credentialPathHelp")
	case "lithe.fetch.prune":
		return i18n.Shared(language, "desktop.git.execution.lithePrune"), i18n.Shared(language, "desktop.git.execution.lithePruneHelp")
	case "lithe.fetch.submodules":
		return i18n.Shared(language, "desktop.git.execution.litheSubmodules"), i18n.Shared(language, "desktop.git.execution.litheSubmodulesHelp")
	case "lithe.fetch.tags":
		return i18n.Shared(language, "desktop.git.execution.litheTags"), i18n.Shared(language, "desktop.git.execution.litheTagsHelp")
	}
	return "", ""
}
