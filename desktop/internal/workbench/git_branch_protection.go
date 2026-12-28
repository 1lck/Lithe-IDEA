package workbench

import (
	"context"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
)

// branchProtectionKernel is the optional Core capability used to pre-evaluate branch protection
// rules against candidate branches before a destructive dialog confirms.
type branchProtectionKernel interface {
	GitBranchProtectionCheck(ctx context.Context, rules []core.BranchProtectionRule, branches []string) ([]core.BranchProtectionEvaluation, error)
}

type branchProtectionRepoSnapshot struct {
	repos []settingswindow.GitBranchProtectionRepo
}

func cloneBranchProtectionRuleSlice(rules []core.BranchProtectionRule) []core.BranchProtectionRule {
	if rules == nil {
		return nil
	}
	return normalizeBranchProtectionRules(rules)
}

func normalizeBranchProtectionRules(rules []core.BranchProtectionRule) []core.BranchProtectionRule {
	out := make([]core.BranchProtectionRule, len(rules))
	for i, rule := range rules {
		if rule.Source == "" {
			rule.Source = core.BranchProtectionSourceLocal
		}
		out[i] = rule
	}
	return out
}

func cloneBranchProtectionRepoOverridesMap(overrides map[string][]core.BranchProtectionRule) map[string][]core.BranchProtectionRule {
	if overrides == nil {
		return nil
	}
	out := make(map[string][]core.BranchProtectionRule, len(overrides))
	for key, rules := range overrides {
		out[key] = normalizeBranchProtectionRules(rules)
	}
	return out
}

func effectiveGlobalBranchProtectionRules(s settings) []core.BranchProtectionRule {
	if !s.BranchProtectionConfigured {
		return core.DefaultBranchProtectionRules()
	}
	return normalizeBranchProtectionRules(s.BranchProtectionRules)
}

func effectiveBranchProtectionRulesForKey(s settings, key string) []core.BranchProtectionRule {
	if key != "" && s.BranchProtectionRepoOverrides != nil {
		if rules, ok := s.BranchProtectionRepoOverrides[key]; ok {
			return normalizeBranchProtectionRules(rules)
		}
	}
	return effectiveGlobalBranchProtectionRules(s)
}

func (a *App) effectiveBranchProtectionRules(p *project, root string) []core.BranchProtectionRule {
	if root == "" && p != nil {
		root = p.git.repositoryRoot(p.root)
	}
	key := branchOrgRepoKey(p, root)
	return effectiveBranchProtectionRulesForKey(a.settings, key)
}

func (a *App) workspaceBranchProtectionRules(p *project, bindings []core.WorkspaceCommitRepository) (global []core.BranchProtectionRule, perRepo map[string][]core.BranchProtectionRule) {
	global = effectiveGlobalBranchProtectionRules(a.settings)
	if len(a.settings.BranchProtectionRepoOverrides) == 0 {
		return global, nil
	}
	for _, binding := range bindings {
		key := branchOrgRepoKey(p, binding.Root)
		if key == "" {
			continue
		}
		if override, ok := a.settings.BranchProtectionRepoOverrides[key]; ok {
			if perRepo == nil {
				perRepo = make(map[string][]core.BranchProtectionRule)
			}
			perRepo[binding.ID] = normalizeBranchProtectionRules(override)
		}
	}
	return global, perRepo
}

func (a *App) setGitBranchProtectionRules(rules []core.BranchProtectionRule) {
	next := normalizeBranchProtectionRules(rules)
	if a.settings.BranchProtectionConfigured && slices.Equal(a.settings.BranchProtectionRules, next) {
		return
	}
	a.settings.BranchProtectionConfigured = true
	a.settings.BranchProtectionRules = next
	a.saveSettings()
}

func (a *App) setGitBranchProtectionRepoOverride(repoKey string, rules []core.BranchProtectionRule) {
	repoKey = strings.TrimSpace(repoKey)
	if repoKey == "" {
		return
	}
	nextRules := normalizeBranchProtectionRules(rules)
	if a.settings.BranchProtectionRepoOverrides != nil {
		if existing, ok := a.settings.BranchProtectionRepoOverrides[repoKey]; ok && slices.Equal(existing, nextRules) {
			return
		}
	}
	nextMap := cloneBranchProtectionRepoOverridesMap(a.settings.BranchProtectionRepoOverrides)
	if nextMap == nil {
		nextMap = make(map[string][]core.BranchProtectionRule)
	}
	nextMap[repoKey] = nextRules
	a.settings.BranchProtectionRepoOverrides = nextMap
	a.saveSettings()
}

func (a *App) clearGitBranchProtectionRepoOverride(repoKey string) {
	repoKey = strings.TrimSpace(repoKey)
	if repoKey == "" || a.settings.BranchProtectionRepoOverrides == nil {
		return
	}
	if _, ok := a.settings.BranchProtectionRepoOverrides[repoKey]; !ok {
		return
	}
	nextMap := cloneBranchProtectionRepoOverridesMap(a.settings.BranchProtectionRepoOverrides)
	delete(nextMap, repoKey)
	if len(nextMap) == 0 {
		nextMap = nil
	}
	a.settings.BranchProtectionRepoOverrides = nextMap
	a.saveSettings()
}

func (a *App) resetGitGlobalBranchProtection() {
	if !a.settings.BranchProtectionConfigured && len(a.settings.BranchProtectionRules) == 0 {
		return
	}
	a.settings.BranchProtectionConfigured = false
	a.settings.BranchProtectionRules = nil
	a.saveSettings()
}

func (a *App) resetGitBranchProtection() {
	if !a.settings.BranchProtectionConfigured && len(a.settings.BranchProtectionRules) == 0 && len(a.settings.BranchProtectionRepoOverrides) == 0 {
		return
	}
	a.settings.BranchProtectionConfigured = false
	a.settings.BranchProtectionRules = nil
	a.settings.BranchProtectionRepoOverrides = nil
	a.saveSettings()
}

func mergeBranchProtectionRepoOverrides(latest, base, local map[string][]core.BranchProtectionRule) map[string][]core.BranchProtectionRule {
	out := cloneBranchProtectionRepoOverridesMap(latest)
	for key := range base {
		if _, keep := local[key]; !keep {
			delete(out, key)
		}
	}
	for key, rules := range local {
		if prev, ok := base[key]; ok && slices.Equal(prev, rules) {
			continue
		}
		if out == nil {
			out = make(map[string][]core.BranchProtectionRule)
		}
		out[key] = normalizeBranchProtectionRules(rules)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// publishBranchProtectionRepos snapshots the active project's Git repositories for lock-free
// reads from the settings window thread, invalidating the settings window when the list changes.
func (a *App) publishBranchProtectionRepos() {
	var next []settingswindow.GitBranchProtectionRepo
	if p := a.project; p != nil && !p.standalone && !p.safeMode() {
		repos := p.workspaceRepositories()
		if len(repos) > 0 {
			nameCount := make(map[string]int, len(repos))
			for _, repo := range repos {
				nameCount[repo.name]++
			}
			ownID := p.ownID()
			next = make([]settingswindow.GitBranchProtectionRepo, 0, len(repos))
			for _, repo := range repos {
				key := branchOrgRepoKey(p, repo.root)
				name := repo.name
				if name == "" {
					name = repo.id
				}
				if name == "" {
					name = repo.root
				}
				subtitle := ""
				if repo.id != "" && repo.id != ownID && repo.id != name {
					subtitle = repo.id
				} else if nameCount[repo.name] > 1 && repo.root != name {
					subtitle = repo.root
				}
				next = append(next, settingswindow.GitBranchProtectionRepo{
					Key:  key,
					Name: name,
					Path: subtitle,
				})
			}
		}
	}
	prev := a.branchProtectionReposSnap.Load()
	if (prev == nil && len(next) == 0) || (prev != nil && slices.Equal(prev.repos, next)) {
		return
	}
	if len(next) == 0 {
		a.branchProtectionReposSnap.Store(nil)
	} else {
		a.branchProtectionReposSnap.Store(&branchProtectionRepoSnapshot{repos: next})
	}
	if a.settingsWindow != nil {
		a.settingsWindow.Invalidate()
	}
}

func (a *App) branchProtectionReposSnapshot() []settingswindow.GitBranchProtectionRepo {
	snap := a.branchProtectionReposSnap.Load()
	if snap == nil {
		return nil
	}
	return slices.Clone(snap.repos)
}

func matchedProtectionPatterns(matches []core.BranchProtectionMatch, keep func(core.BranchProtectionMatch) bool) string {
	var seen map[string]bool
	var patterns []string
	collect := func(filter func(core.BranchProtectionMatch) bool) {
		for _, m := range matches {
			if m.Pattern == "" || (filter != nil && !filter(m)) {
				continue
			}
			if seen == nil {
				seen = make(map[string]bool, len(matches))
			}
			if seen[m.Pattern] {
				continue
			}
			seen[m.Pattern] = true
			patterns = append(patterns, m.Pattern)
		}
	}
	collect(keep)
	if len(patterns) == 0 && keep != nil {
		collect(nil)
	}
	return strings.Join(patterns, ", ")
}

func branchProtectionViolationMessage(lang i18n.Language, v core.BranchProtectionViolation) string {
	var patterns string
	switch v.Action {
	case core.BranchProtectionActionForcePush:
		patterns = matchedProtectionPatterns(v.MatchedRules, func(m core.BranchProtectionMatch) bool {
			return m.BlockForcePush || m.BlockDirectPush
		})
		return i18n.SharedFormat(lang, "desktop.git.branchProtection.rejectedForcePush", map[string]string{
			"branch": v.Branch, "patterns": patterns,
		})
	case core.BranchProtectionActionDirectPush:
		patterns = matchedProtectionPatterns(v.MatchedRules, func(m core.BranchProtectionMatch) bool {
			return m.BlockDirectPush
		})
		return i18n.SharedFormat(lang, "desktop.git.branchProtection.rejectedDirectPush", map[string]string{
			"branch": v.Branch, "patterns": patterns,
		})
	case core.BranchProtectionActionDeleteRemote:
		patterns = matchedProtectionPatterns(v.MatchedRules, func(m core.BranchProtectionMatch) bool {
			return m.BlockDelete
		})
		return i18n.SharedFormat(lang, "desktop.git.branchProtection.rejectedDeleteRemote", map[string]string{
			"branch": v.Branch, "patterns": patterns,
		})
	default:
		patterns = matchedProtectionPatterns(v.MatchedRules, func(m core.BranchProtectionMatch) bool {
			return m.BlockDelete
		})
		return i18n.SharedFormat(lang, "desktop.git.branchProtection.rejectedDeleteLocal", map[string]string{
			"branch": v.Branch, "patterns": patterns,
		})
	}
}
