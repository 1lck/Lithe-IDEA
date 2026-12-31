package settingswindow

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/rowkey"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type branchProtectionRuleDraft struct {
	pattern         ui.Field
	lastText        string
	blockForcePush  bool
	blockDelete     bool
	blockDirectPush bool
	err             string
	initialized     bool
}

func newBranchProtectionRuleDraft() branchProtectionRuleDraft {
	return branchProtectionRuleDraft{
		blockForcePush:  true,
		blockDelete:     true,
		blockDirectPush: false,
		initialized:     true,
	}
}

func (d *branchProtectionRuleDraft) ensureInitialized() {
	if d.initialized {
		return
	}
	d.blockForcePush = true
	d.blockDelete = true
	d.blockDirectPush = false
	d.initialized = true
}

func (d *branchProtectionRuleDraft) reset() {
	d.pattern.SetText("")
	d.lastText = ""
	d.blockForcePush = true
	d.blockDelete = true
	d.blockDirectPush = false
	d.err = ""
	d.initialized = true
}

type branchProtectionState struct {
	global     branchProtectionRuleDraft
	repoDrafts map[string]*branchProtectionRuleDraft
}

func cloneBranchProtectionRules(rules []core.BranchProtectionRule) []core.BranchProtectionRule {
	if rules == nil {
		return nil
	}
	out := slices.Clone(rules)
	for i := range out {
		if out[i].Source == "" {
			out[i].Source = core.BranchProtectionSourceLocal
		}
	}
	return out
}

func cloneBranchProtectionRuleSlicePtr(rules *[]core.BranchProtectionRule) *[]core.BranchProtectionRule {
	if rules == nil {
		return nil
	}
	out := cloneBranchProtectionRules(*rules)
	if out == nil {
		out = []core.BranchProtectionRule{}
	}
	return &out
}

func cloneBranchProtectionRepoOverrides(overrides map[string][]core.BranchProtectionRule) map[string][]core.BranchProtectionRule {
	if overrides == nil {
		return nil
	}
	out := make(map[string][]core.BranchProtectionRule, len(overrides))
	for key, rules := range overrides {
		if rules == nil {
			out[key] = []core.BranchProtectionRule{}
		} else {
			out[key] = cloneBranchProtectionRules(rules)
		}
	}
	return out
}

func (w *window) checkBranchProtection(ctx context.Context, req core.BranchProtectionCheckRequest) (core.BranchProtectionCheckResponse, error) {
	if w.ctrl.opts.CheckBranchProtection != nil {
		return w.ctrl.opts.CheckBranchProtection(ctx, req)
	}
	return core.NewClient().GitBranchProtectionCheck(ctx, req)
}

func (w *window) displayedGlobalBranchProtectionRules() []core.BranchProtectionRule {
	if w.sess.values.BranchProtectionRules == nil {
		return cloneBranchProtectionRules(w.sess.values.BranchProtectionDefaults)
	}
	return cloneBranchProtectionRules(*w.sess.values.BranchProtectionRules)
}

func (w *window) gitBranchProtectionRepos() []GitBranchProtectionRepo {
	if w.ctrl.opts.BranchProtectionRepos == nil {
		return nil
	}
	return w.ctrl.opts.BranchProtectionRepos()
}

func (w *window) repoBranchProtectionDraft(key string) *branchProtectionRuleDraft {
	if w.branchProtection.repoDrafts == nil {
		w.branchProtection.repoDrafts = make(map[string]*branchProtectionRuleDraft)
	}
	draft := w.branchProtection.repoDrafts[key]
	if draft == nil {
		initial := newBranchProtectionRuleDraft()
		draft = &initial
		w.branchProtection.repoDrafts[key] = draft
	}
	return draft
}

func branchProtectionIssueMessage(language i18n.Language, issue core.BranchProtectionPatternIssue) string {
	switch issue {
	case core.BranchProtectionIssueEmpty:
		return i18n.Shared(language, "desktop.git.settings.branchProtectionErrorEmpty")
	case core.BranchProtectionIssueTooLong:
		return i18n.Shared(language, "desktop.git.settings.branchProtectionErrorTooLong")
	case core.BranchProtectionIssueWhitespace:
		return i18n.Shared(language, "desktop.git.settings.branchProtectionErrorWhitespace")
	case core.BranchProtectionIssueSlashes:
		return i18n.Shared(language, "desktop.git.settings.branchProtectionErrorSlashes")
	case core.BranchProtectionIssueTooMany:
		return i18n.Shared(language, "desktop.git.settings.branchProtectionErrorTooMany")
	default:
		return i18n.Shared(language, "desktop.git.settings.branchProtectionErrorFailed")
	}
}

func (w *window) setGitBranchProtectionRules(rules []core.BranchProtectionRule) {
	if w.sess.finished.Load() {
		return
	}
	next := cloneBranchProtectionRules(rules)
	if next == nil {
		next = []core.BranchProtectionRule{}
	}
	w.sess.values.BranchProtectionRules = &next
	if w.ctrl.opts.SetGitBranchProtectionRules != nil {
		w.ctrl.opts.SetGitBranchProtectionRules(cloneBranchProtectionRules(next))
	}
}

func (w *window) setGitBranchProtectionRepo(key string, rules []core.BranchProtectionRule) {
	key = strings.TrimSpace(key)
	if w.sess.finished.Load() || key == "" {
		return
	}
	nextRules := cloneBranchProtectionRules(rules)
	if nextRules == nil {
		nextRules = []core.BranchProtectionRule{}
	}
	nextMap := cloneBranchProtectionRepoOverrides(w.sess.values.BranchProtectionRepoOverrides)
	if nextMap == nil {
		nextMap = make(map[string][]core.BranchProtectionRule)
	}
	nextMap[key] = nextRules
	w.sess.values.BranchProtectionRepoOverrides = nextMap
	if w.ctrl.opts.SetGitBranchProtectionRepo != nil {
		w.ctrl.opts.SetGitBranchProtectionRepo(key, cloneBranchProtectionRules(nextRules))
	}
}

func (w *window) clearGitBranchProtectionRepo(key string) {
	key = strings.TrimSpace(key)
	if w.sess.finished.Load() || key == "" {
		return
	}
	if w.branchProtection.repoDrafts != nil {
		delete(w.branchProtection.repoDrafts, key)
	}
	nextMap := cloneBranchProtectionRepoOverrides(w.sess.values.BranchProtectionRepoOverrides)
	delete(nextMap, key)
	if len(nextMap) == 0 {
		nextMap = nil
	}
	w.sess.values.BranchProtectionRepoOverrides = nextMap
	if w.ctrl.opts.ClearGitBranchProtectionRepo != nil {
		w.ctrl.opts.ClearGitBranchProtectionRepo(key)
	}
}

func (w *window) resetGlobalBranchProtection() {
	if w.sess.finished.Load() {
		return
	}
	w.branchProtection.global.reset()
	w.sess.values.BranchProtectionRules = nil
	if w.ctrl.opts.ResetGitGlobalBranchProtection != nil {
		w.ctrl.opts.ResetGitGlobalBranchProtection()
	} else if w.ctrl.opts.SetGitBranchProtectionRules != nil {
		if len(w.sess.values.BranchProtectionDefaults) > 0 {
			w.ctrl.opts.SetGitBranchProtectionRules(cloneBranchProtectionRules(w.sess.values.BranchProtectionDefaults))
		}
	}
}

func (w *window) resetGitBranchProtection() {
	if w.sess.finished.Load() {
		return
	}
	w.branchProtection.global.reset()
	for _, draft := range w.branchProtection.repoDrafts {
		if draft != nil {
			draft.reset()
		}
	}
	w.branchProtection.repoDrafts = nil
	w.sess.values.BranchProtectionRules = nil
	w.sess.values.BranchProtectionRepoOverrides = nil
	if w.ctrl.opts.ResetGitBranchProtection != nil {
		w.ctrl.opts.ResetGitBranchProtection()
	}
}

func (w *window) gitBranchProtectionCard(language i18n.Language) {
	values := &w.sess.values
	defaultsReady := len(values.BranchProtectionDefaults) > 0
	globalPending := values.BranchProtectionRules == nil && !defaultsReady
	globalRules := w.displayedGlobalBranchProtectionRules()
	repos := w.gitBranchProtectionRepos()

	w.card(
		i18n.Shared(language, "desktop.git.settings.branchProtectionSection"),
		i18n.Shared(language, "desktop.git.settings.branchProtectionSectionHelp"),
		func() {
			ui.Column().FillWidth().Gap(8).Children(func() {
				ui.Row().FillWidth().MinHeight(24).Items(ui.Center).Gap(6).Children(func() {
					ui.Text(i18n.Shared(language, "desktop.git.settings.branchProtectionPattern")).
						FontSize(12).Weight(gfx.WeightMedium).Color(w.pal.text).Shrink(0)
					w.infoButton(i18n.Shared(language, "desktop.git.settings.branchProtectionPatternHelp"))
					ui.Spacer()
					ui.Part("restoreDefaults")
					if w.button(buttonLinkSmall, i18n.Shared(language, "desktop.git.settings.branchProtectionRestoreDefaults"), values.BranchProtectionRules == nil) {
						w.resetGlobalBranchProtection()
					}
				})

				if !globalPending {
					w.branchProtectionRuleList(language, "", globalRules,
						i18n.Shared(language, "desktop.git.settings.branchProtectionEmpty"),
						func(next []core.BranchProtectionRule) { w.setGitBranchProtectionRules(next) },
					)
				}
				w.branchProtectionAddRow(language, "", &w.branchProtection.global, globalPending,
					core.BranchProtectionCheckRequest{Rules: cloneBranchProtectionRuleSlicePtr(values.BranchProtectionRules)},
					func(next []core.BranchProtectionRule) { w.setGitBranchProtectionRules(next) },
				)

				if len(repos) > 0 {
					ui.Row().FillWidth().Height(1).Background(w.pal.line)
					ui.Row().FillWidth().MinHeight(24).Items(ui.Center).Gap(6).Children(func() {
						ui.Text(i18n.Shared(language, "desktop.git.settings.branchProtectionRepos")).
							FontSize(12).Weight(gfx.WeightMedium).Color(w.pal.text).Ellipsis().Shrink(1)
						w.infoButton(i18n.Shared(language, "desktop.git.settings.branchProtectionReposHelp"))
					})
					ui.Part("branchProtectionRepos")
					ui.Column().FillWidth().Gap(6).Children(func() {
						var keys rowkey.Keys
						for _, repo := range repos {
							repo := repo
							display := repo.Name
							if display == "" {
								display = repo.Key
							}
							overrideRules, hasOverride := values.BranchProtectionRepoOverrides[repo.Key]
							if hasOverride && overrideRules == nil {
								overrideRules = []core.BranchProtectionRule{}
							}
							ui.Key(keys.Next(repo.Key))
							ui.Column().FillWidth().Gap(6).Children(func() {
								ui.Row().FillWidth().MinHeight(28).Items(ui.Center).Gap(12).Children(func() {
									ui.Row().WidthPercent(40).Shrink(1).MinWidth(0).Items(ui.Center).Gap(6).Children(func() {
										ui.Icon(icons.GitBranch).Size(13, 13).Color(w.pal.muted).Shrink(0)
										ui.Text(display).FontSize(12).Color(w.pal.text).Ellipsis().Shrink(1)
										if repo.Path != "" {
											ui.Text(repo.Path).FontSize(11).Color(w.pal.muted).Ellipsis().Shrink(1)
										}
									})
									ui.Row().Grow(1).Shrink(1).MinWidth(0).Items(ui.Center).Gap(8).Children(func() {
										custom := hasOverride
										ui.Part("override")
										if ui.Switch(&custom, i18n.Shared(language, "desktop.git.settings.branchProtectionCustomRules")).
											Label(i18n.SharedFormat(language, "desktop.git.settings.branchProtectionRepoCustom", map[string]string{"repo": display})).
											Disabled(globalPending && !hasOverride).
											Changed() {
											if custom {
												w.setGitBranchProtectionRepo(repo.Key, w.displayedGlobalBranchProtectionRules())
											} else {
												w.clearGitBranchProtectionRepo(repo.Key)
											}
										}
									})
								})
								if hasOverride {
									draft := w.repoBranchProtectionDraft(repo.Key)
									repoOverride := cloneBranchProtectionRules(overrideRules)
									if repoOverride == nil {
										repoOverride = []core.BranchProtectionRule{}
									}
									ui.Column().FillWidth().Gap(6).PadLeft(18).Children(func() {
										w.branchProtectionRuleList(language, display, overrideRules,
											i18n.Shared(language, "desktop.git.settings.branchProtectionRepoEmpty"),
											func(next []core.BranchProtectionRule) { w.setGitBranchProtectionRepo(repo.Key, next) },
										)
										w.branchProtectionAddRow(language, display, draft, false,
											core.BranchProtectionCheckRequest{RepositoryRules: &repoOverride},
											func(next []core.BranchProtectionRule) { w.setGitBranchProtectionRepo(repo.Key, next) },
										)
									})
								}
							})
						}
					})
				}
			})
		},
	)
}

func (w *window) branchProtectionRuleList(
	language i18n.Language,
	repoName string,
	rules []core.BranchProtectionRule,
	emptyText string,
	onChange func([]core.BranchProtectionRule),
) {
	if len(rules) == 0 {
		ui.Wrap(emptyText).FontSize(12).Color(w.pal.muted)
		return
	}
	forceText := i18n.Shared(language, "desktop.git.settings.branchProtectionForcePush")
	deleteText := i18n.Shared(language, "desktop.git.settings.branchProtectionDelete")
	directText := i18n.Shared(language, "desktop.git.settings.branchProtectionDirectPush")

	ui.Column().FillWidth().Gap(4).Children(func() {
		var keys rowkey.Keys
		for i, rule := range rules {
			i := i
			rule := rule
			ui.Key(keys.Next(rule.Pattern))
			var forceLabel, deleteLabel, directLabel, removeLabel string
			if repoName == "" {
				forceLabel = i18n.SharedFormat(language, "desktop.git.settings.branchProtectionRuleForcePush", map[string]string{"pattern": rule.Pattern})
				deleteLabel = i18n.SharedFormat(language, "desktop.git.settings.branchProtectionRuleDelete", map[string]string{"pattern": rule.Pattern})
				directLabel = i18n.SharedFormat(language, "desktop.git.settings.branchProtectionRuleDirectPush", map[string]string{"pattern": rule.Pattern})
				removeLabel = i18n.SharedFormat(language, "desktop.git.settings.branchProtectionRemoveRule", map[string]string{"pattern": rule.Pattern})
			} else {
				forceLabel = i18n.SharedFormat(language, "desktop.git.settings.branchProtectionRepoRuleForcePush", map[string]string{"repo": repoName, "pattern": rule.Pattern})
				deleteLabel = i18n.SharedFormat(language, "desktop.git.settings.branchProtectionRepoRuleDelete", map[string]string{"repo": repoName, "pattern": rule.Pattern})
				directLabel = i18n.SharedFormat(language, "desktop.git.settings.branchProtectionRepoRuleDirectPush", map[string]string{"repo": repoName, "pattern": rule.Pattern})
				removeLabel = i18n.SharedFormat(language, "desktop.git.settings.branchProtectionRepoRemoveRule", map[string]string{"repo": repoName, "pattern": rule.Pattern})
			}
			ui.Row().FillWidth().MinHeight(28).Items(ui.Center).Gap(8).Children(func() {
				ui.Text(rule.Pattern).FontSize(12).Weight(gfx.WeightMedium).Color(w.pal.text).Ellipsis().Grow(1).MinWidth(80)
				forcePush := rule.BlockForcePush
				del := rule.BlockDelete
				directPush := rule.BlockDirectPush
				ui.Part("force")
				if ui.Checkbox(&forcePush, forceText).Label(forceLabel).Changed() {
					next := cloneBranchProtectionRules(rules)
					next[i].BlockForcePush = forcePush
					onChange(next)
				}
				ui.Part("delete")
				if ui.Checkbox(&del, deleteText).Label(deleteLabel).Changed() {
					next := cloneBranchProtectionRules(rules)
					next[i].BlockDelete = del
					onChange(next)
				}
				ui.Part("direct")
				if ui.Checkbox(&directPush, directText).Label(directLabel).Changed() {
					next := cloneBranchProtectionRules(rules)
					next[i].BlockDirectPush = directPush
					onChange(next)
				}
				ui.Part("remove")
				if ui.Button(removeLabel).Icon(icons.X).IconOnly().Ghost().Size(24, 24).Clicked() {
					next := slices.Delete(cloneBranchProtectionRules(rules), i, i+1)
					onChange(next)
				}
			})
		}
	})
}

func (w *window) branchProtectionAddRow(
	language i18n.Language,
	repoName string,
	draft *branchProtectionRuleDraft,
	disabled bool,
	req core.BranchProtectionCheckRequest,
	onSave func([]core.BranchProtectionRule),
) {
	draft.ensureInitialized()
	if current := draft.pattern.Text(); current != draft.lastText {
		draft.lastText = current
		draft.err = ""
	}
	placeholder := i18n.Shared(language, "desktop.git.settings.branchProtectionPatternPlaceholder")
	forceText := i18n.Shared(language, "desktop.git.settings.branchProtectionForcePush")
	deleteText := i18n.Shared(language, "desktop.git.settings.branchProtectionDelete")
	directText := i18n.Shared(language, "desktop.git.settings.branchProtectionDirectPush")

	var patternLabel, forceLabel, deleteLabel, directLabel, addLabel string
	if repoName == "" {
		patternLabel = i18n.Shared(language, "desktop.git.settings.branchProtectionPattern")
		forceLabel = i18n.Shared(language, "desktop.git.settings.branchProtectionNewForcePush")
		deleteLabel = i18n.Shared(language, "desktop.git.settings.branchProtectionNewDelete")
		directLabel = i18n.Shared(language, "desktop.git.settings.branchProtectionNewDirectPush")
		addLabel = i18n.Shared(language, "desktop.git.settings.branchProtectionAdd")
	} else {
		patternLabel = i18n.SharedFormat(language, "desktop.git.settings.branchProtectionRepoPattern", map[string]string{"repo": repoName})
		forceLabel = i18n.SharedFormat(language, "desktop.git.settings.branchProtectionRepoNewForcePush", map[string]string{"repo": repoName})
		deleteLabel = i18n.SharedFormat(language, "desktop.git.settings.branchProtectionRepoNewDelete", map[string]string{"repo": repoName})
		directLabel = i18n.SharedFormat(language, "desktop.git.settings.branchProtectionRepoNewDirectPush", map[string]string{"repo": repoName})
		addLabel = i18n.SharedFormat(language, "desktop.git.settings.branchProtectionRepoAdd", map[string]string{"repo": repoName})
	}

	submit := func() {
		if disabled {
			return
		}
		trimmed := strings.TrimSpace(draft.pattern.Text())
		checkReq := req
		checkReq.CandidatePattern = &trimmed
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		res, err := w.checkBranchProtection(ctx, checkReq)
		cancel()
		if err != nil {
			draft.err = i18n.Shared(language, "desktop.git.settings.branchProtectionErrorFailed")
			w.reportEssentialsFailure("git_branch_protection", err)
			return
		}
		if res.InputIssue != "" {
			draft.err = branchProtectionIssueMessage(language, res.InputIssue)
			return
		}
		next := cloneBranchProtectionRules(res.EffectiveRules)
		if next == nil {
			next = []core.BranchProtectionRule{}
		}
		rule := core.BranchProtectionRule{
			Pattern:         trimmed,
			BlockForcePush:  draft.blockForcePush,
			BlockDelete:     draft.blockDelete,
			BlockDirectPush: draft.blockDirectPush,
			Source:          core.BranchProtectionSourceLocal,
		}
		if idx := slices.IndexFunc(next, func(r core.BranchProtectionRule) bool { return r.Pattern == trimmed }); idx >= 0 {
			next[idx] = rule
		} else {
			next = append(next, rule)
		}
		onSave(next)
		draft.reset()
		w.inv.Invalidate()
	}

	ui.Column().FillWidth().Gap(4).Children(func() {
		ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
			ui.Part("pattern")
			submitted := ui.TextField(&draft.pattern, patternLabel, placeholder).Grow(1).MinWidth(140).Disabled(disabled).Submitted()
			ui.Part("force")
			ui.Checkbox(&draft.blockForcePush, forceText).Label(forceLabel).Disabled(disabled)
			ui.Part("delete")
			ui.Checkbox(&draft.blockDelete, deleteText).Label(deleteLabel).Disabled(disabled)
			ui.Part("direct")
			ui.Checkbox(&draft.blockDirectPush, directText).Label(directLabel).Disabled(disabled)
			ui.Part("add")
			clicked := ui.Button(i18n.Shared(language, "desktop.git.settings.branchProtectionAdd")).Label(addLabel).Outline().Disabled(disabled).Clicked()
			if submitted || clicked {
				submit()
			}
		})
		if draft.err != "" {
			ui.Wrap(draft.err).FontSize(11).Color(w.pal.danger)
		}
	})
}
