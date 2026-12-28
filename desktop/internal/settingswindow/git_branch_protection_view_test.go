package settingswindow

import (
	"reflect"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
)

func TestGitBranchProtectionDefaultsAndRuleEditing(t *testing.T) {
	var saved [][]core.BranchProtectionRule
	globalResets := 0
	allResets := 0
	w := newWindow(NewController(Options{
		Language:                       func() i18n.Language { return i18n.English },
		SetGitBranchProtectionRules:    func(rules []core.BranchProtectionRule) { saved = append(saved, rules) },
		ResetGitGlobalBranchProtection: func() { globalResets++ },
		ResetGitBranchProtection:       func() { allResets++ },
	}), Values{})
	w.sess.page = pageGit
	d := openWindow(t, w, func(config *app.Config) { config.Height = 2800 })

	// Defaults: main and master with blockForcePush + blockDelete.
	if !d.text("main") || !d.text("master") {
		t.Fatalf("expected default main and master rules to be visible")
	}

	// Toggle direct push on main.
	d.click(i18n.SharedFormat(i18n.English, "desktop.git.settings.branchProtectionRuleDirectPush", map[string]string{"pattern": "main"}))
	d.pump()
	if len(saved) != 1 || !saved[0][0].BlockDirectPush || !w.sess.values.BranchProtectionConfigured {
		t.Fatalf("saved = %+v, configured = %v; want main BlockDirectPush toggled on", saved, w.sess.values.BranchProtectionConfigured)
	}

	// Add an invalid pattern -> shows inline error and does not save.
	d.click(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionPattern"))
	d.typeText("/invalid")
	d.click(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionAdd"))
	d.pump()
	errText := i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionErrorSlashes")
	if !d.text(errText) {
		t.Fatalf("expected inline error %q for /invalid", errText)
	}
	if len(saved) != 1 {
		t.Fatalf("invalid pattern triggered save: %+v", saved)
	}

	// Clear field, type valid pattern, toggle flags, and add.
	w.branchProtection.global.pattern.SetText("release/*")
	w.inv.Invalidate()
	d.pump()
	if d.text(errText) {
		t.Fatalf("expected inline error to clear after editing pattern")
	}
	d.click(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionNewForcePush"))
	d.click(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionNewDelete"))
	d.click(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionAdd"))
	d.pump()
	if !d.text("release/*") || len(saved) != 2 || len(saved[1]) != 3 {
		t.Fatalf("saved = %+v, want release/* added as 3rd rule", saved)
	}
	gotRelease := saved[1][2]
	if gotRelease.Pattern != "release/*" || !gotRelease.BlockForcePush || !gotRelease.BlockDelete || gotRelease.BlockDirectPush {
		t.Fatalf("added rule = %+v", gotRelease)
	}

	// Remove all rules -> explicitly configured empty slice (never resurrects defaults).
	for _, pat := range []string{"main", "master", "release/*"} {
		d.click(i18n.SharedFormat(i18n.English, "desktop.git.settings.branchProtectionRemoveRule", map[string]string{"pattern": pat}))
		d.pump()
	}
	last := saved[len(saved)-1]
	if len(last) != 0 || !w.sess.values.BranchProtectionConfigured {
		t.Fatalf("after clearing all rules: saved = %+v, configured = %v; want empty & configured", last, w.sess.values.BranchProtectionConfigured)
	}
	emptyText := i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionEmpty")
	if !d.text(emptyText) {
		t.Fatalf("expected empty state message %q", emptyText)
	}

	// Restore defaults in the card -> resets global rules.
	d.click(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionRestoreDefaults"))
	d.pump()
	if globalResets != 1 || w.sess.values.BranchProtectionConfigured || !d.text("main") || !d.text("master") {
		t.Fatalf("globalResets = %d, configured = %v, want defaults restored", globalResets, w.sess.values.BranchProtectionConfigured)
	}

	// Footer Restore Defaults triggers ResetGitBranchProtection.
	d.click(i18n.SharedFormat(i18n.English, "desktop.git.settings.branchProtectionRemoveRule", map[string]string{"pattern": "main"}))
	d.pump()
	d.click(w.text.Settings.RestoreDefaults)
	d.pump()
	if allResets != 1 || w.sess.values.BranchProtectionConfigured {
		t.Fatalf("allResets = %d, configured = %v", allResets, w.sess.values.BranchProtectionConfigured)
	}
}

func TestGitBranchProtectionPerRepositoryOverridesAndSync(t *testing.T) {
	type repoSet struct {
		key   string
		rules []core.BranchProtectionRule
	}
	var repoSets []repoSet
	var repoClears []string
	repos := []GitBranchProtectionRepo{
		{Key: "/work/alpha", Name: "alpha"},
		{Key: "/work/services/beta", Name: "beta", Path: "services/beta"},
	}
	ctrl := NewController(Options{
		Language:              func() i18n.Language { return i18n.English },
		BranchProtectionRepos: func() []GitBranchProtectionRepo { return repos },
		SetGitBranchProtectionRepo: func(key string, rules []core.BranchProtectionRule) {
			repoSets = append(repoSets, repoSet{key: key, rules: rules})
		},
		ClearGitBranchProtectionRepo: func(key string) {
			repoClears = append(repoClears, key)
		},
	})
	current := Values{}
	w := newWindow(ctrl, current)
	ctrl.current = w
	w.sess.page = pageGit
	d := openWindow(t, w, func(config *app.Config) { config.Height = 3200 })

	alphaSwitch := i18n.SharedFormat(i18n.English, "desktop.git.settings.branchProtectionRepoCustom", map[string]string{"repo": "alpha"})
	d.click(alphaSwitch)
	d.pump()

	if len(repoSets) != 1 || repoSets[0].key != "/work/alpha" || !reflect.DeepEqual(repoSets[0].rules, core.DefaultBranchProtectionRules()) {
		t.Fatalf("enabling custom rules on alpha = %+v, want copy of defaults", repoSets)
	}

	// Remove main & master inside alpha override -> explicit empty override for alpha.
	d.click(i18n.SharedFormat(i18n.English, "desktop.git.settings.branchProtectionRepoRemoveRule", map[string]string{"repo": "alpha", "pattern": "main"}))
	d.pump()
	d.click(i18n.SharedFormat(i18n.English, "desktop.git.settings.branchProtectionRepoRemoveRule", map[string]string{"repo": "alpha", "pattern": "master"}))
	d.pump()

	gotAlpha, ok := w.sess.values.BranchProtectionRepoOverrides["/work/alpha"]
	if !ok || len(gotAlpha) != 0 {
		t.Fatalf("alpha override = %+v (ok=%v), want explicit empty slice", gotAlpha, ok)
	}
	if !d.text(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionRepoEmpty")) {
		t.Fatalf("expected repo empty override message")
	}

	// Add a rule to alpha override.
	d.click(i18n.SharedFormat(i18n.English, "desktop.git.settings.branchProtectionRepoPattern", map[string]string{"repo": "alpha"}))
	d.typeText("prod/**")
	d.click(i18n.SharedFormat(i18n.English, "desktop.git.settings.branchProtectionRepoNewDirectPush", map[string]string{"repo": "alpha"}))
	d.click(i18n.SharedFormat(i18n.English, "desktop.git.settings.branchProtectionRepoAdd", map[string]string{"repo": "alpha"}))
	d.pump()
	gotAlpha = w.sess.values.BranchProtectionRepoOverrides["/work/alpha"]
	if len(gotAlpha) != 1 || gotAlpha[0].Pattern != "prod/**" || !gotAlpha[0].BlockDirectPush {
		t.Fatalf("alpha override after add = %+v", gotAlpha)
	}

	// Cross-window sync via ValuesChanged detaches slices/maps and updates view.
	published := Values{
		BranchProtectionConfigured: true,
		BranchProtectionRules:      []core.BranchProtectionRule{{Pattern: "trunk", BlockForcePush: true}},
		BranchProtectionRepoOverrides: map[string][]core.BranchProtectionRule{
			"/work/services/beta": {{Pattern: "release/*", BlockDelete: true}},
		},
	}
	ctrl.ValuesChanged(published)
	published.BranchProtectionRules[0].Pattern = "mutated"
	published.BranchProtectionRepoOverrides["/work/services/beta"][0].Pattern = "mutated"
	d.pump()

	if !slices.Equal(w.sess.values.BranchProtectionRules, []core.BranchProtectionRule{{Pattern: "trunk", BlockForcePush: true, Source: core.BranchProtectionSourceLocal}}) {
		t.Fatalf("synced global rules = %+v", w.sess.values.BranchProtectionRules)
	}
	if beta := w.sess.values.BranchProtectionRepoOverrides["/work/services/beta"]; len(beta) != 1 || beta[0].Pattern != "release/*" {
		t.Fatalf("synced beta override = %+v", beta)
	}

	// Disabling beta's custom rules clears its override.
	betaSwitch := i18n.SharedFormat(i18n.English, "desktop.git.settings.branchProtectionRepoCustom", map[string]string{"repo": "beta"})
	d.click(betaSwitch)
	d.pump()
	if !slices.Equal(repoClears, []string{"/work/services/beta"}) {
		t.Fatalf("repoClears = %v, want [/work/services/beta]", repoClears)
	}
}
