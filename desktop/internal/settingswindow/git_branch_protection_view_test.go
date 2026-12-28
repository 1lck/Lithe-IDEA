package settingswindow

import (
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func assertGlobalDraftCheckboxes(t *testing.T, d *windowDriver, force, del, direct bool) {
	t.Helper()
	if got := d.hit(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionNewForcePush")).Checked; got != force {
		t.Fatalf("global draft force checkbox = %v, want %v", got, force)
	}
	if got := d.hit(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionNewDelete")).Checked; got != del {
		t.Fatalf("global draft delete checkbox = %v, want %v", got, del)
	}
	if got := d.hit(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionNewDirectPush")).Checked; got != direct {
		t.Fatalf("global draft directPush checkbox = %v, want %v", got, direct)
	}
}

func assertRepoDraftCheckboxes(t *testing.T, d *windowDriver, repoName string, force, del, direct bool) {
	t.Helper()
	if got := d.hit(i18n.SharedFormat(i18n.English, "desktop.git.settings.branchProtectionRepoNewForcePush", map[string]string{"repo": repoName})).Checked; got != force {
		t.Fatalf("%s draft force checkbox = %v, want %v", repoName, got, force)
	}
	if got := d.hit(i18n.SharedFormat(i18n.English, "desktop.git.settings.branchProtectionRepoNewDelete", map[string]string{"repo": repoName})).Checked; got != del {
		t.Fatalf("%s draft delete checkbox = %v, want %v", repoName, got, del)
	}
	if got := d.hit(i18n.SharedFormat(i18n.English, "desktop.git.settings.branchProtectionRepoNewDirectPush", map[string]string{"repo": repoName})).Checked; got != direct {
		t.Fatalf("%s draft directPush checkbox = %v, want %v", repoName, got, direct)
	}
}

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

	// Defaults: main and master with blockForcePush + blockDelete, and draft defaults to {true, true, false}.
	if !d.text("main") || !d.text("master") {
		t.Fatalf("expected default main and master rules to be visible")
	}
	assertGlobalDraftCheckboxes(t, d, true, true, false)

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

	// Edit field with leading/trailing whitespace, keep default checkboxes {true, true, false}, and add.
	w.branchProtection.global.pattern.SetText("  release/*  ")
	w.inv.Invalidate()
	d.pump()
	if d.text(errText) {
		t.Fatalf("expected inline error to clear after editing pattern")
	}
	d.click(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionNewDirectPush"))
	d.pump()
	assertGlobalDraftCheckboxes(t, d, true, true, true)
	d.click(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionAdd"))
	d.pump()
	if !d.text("release/*") || len(saved) != 2 || len(saved[1]) != 3 {
		t.Fatalf("saved = %+v, want release/* added as 3rd rule", saved)
	}
	gotRelease := saved[1][2]
	if gotRelease.Pattern != "release/*" || !gotRelease.BlockForcePush || !gotRelease.BlockDelete || !gotRelease.BlockDirectPush {
		t.Fatalf("added rule = %+v", gotRelease)
	}
	// After successful add, draft resets text and restores {true, true, false}.
	if got := w.branchProtection.global.pattern.Text(); got != "" {
		t.Fatalf("global draft text after add = %q, want empty", got)
	}
	assertGlobalDraftCheckboxes(t, d, true, true, false)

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

	// Dirty draft state (text, error, toggled checkboxes) is cleared by card Restore defaults.
	d.click(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionPattern"))
	d.typeText("bad branch")
	d.click(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionNewForcePush"))
	d.click(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionNewDirectPush"))
	d.click(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionAdd"))
	d.pump()
	wsErr := i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionErrorWhitespace")
	if !d.text(wsErr) {
		t.Fatalf("expected whitespace inline error %q", wsErr)
	}

	// Restore defaults in the card -> resets global rules and clears global draft state.
	d.click(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionRestoreDefaults"))
	d.pump()
	if globalResets != 1 || w.sess.values.BranchProtectionConfigured || !d.text("main") || !d.text("master") {
		t.Fatalf("globalResets = %d, configured = %v, want defaults restored", globalResets, w.sess.values.BranchProtectionConfigured)
	}
	if w.branchProtection.global.pattern.Text() != "" || d.text(wsErr) {
		t.Fatalf("card Restore defaults did not clear draft text (%q) or error", w.branchProtection.global.pattern.Text())
	}
	assertGlobalDraftCheckboxes(t, d, true, true, false)

	// Footer Restore Defaults triggers ResetGitBranchProtection and clears draft state.
	d.click(i18n.SharedFormat(i18n.English, "desktop.git.settings.branchProtectionRemoveRule", map[string]string{"pattern": "main"}))
	d.pump()
	d.click(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionPattern"))
	d.typeText("   ")
	d.click(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionNewDelete"))
	d.click(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionAdd"))
	d.pump()
	emptyErr := i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionErrorEmpty")
	if !d.text(emptyErr) {
		t.Fatalf("expected whitespace-only input to be rejected with %q", emptyErr)
	}
	d.click(w.text.Settings.RestoreDefaults)
	d.pump()
	if allResets != 1 || w.sess.values.BranchProtectionConfigured {
		t.Fatalf("allResets = %d, configured = %v", allResets, w.sess.values.BranchProtectionConfigured)
	}
	if w.branchProtection.global.pattern.Text() != "" || d.text(emptyErr) {
		t.Fatalf("footer Restore defaults did not clear draft text (%q) or error", w.branchProtection.global.pattern.Text())
	}
	assertGlobalDraftCheckboxes(t, d, true, true, false)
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
	assertRepoDraftCheckboxes(t, d, "alpha", true, true, false)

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

	// Add a rule to alpha override with trimmed whitespace and Enter submission.
	d.click(i18n.SharedFormat(i18n.English, "desktop.git.settings.branchProtectionRepoNewDirectPush", map[string]string{"repo": "alpha"}))
	d.click(i18n.SharedFormat(i18n.English, "desktop.git.settings.branchProtectionRepoPattern", map[string]string{"repo": "alpha"}))
	d.typeText("  prod/** ")
	d.key(gfx.KeyEnter)
	d.pump()
	gotAlpha = w.sess.values.BranchProtectionRepoOverrides["/work/alpha"]
	if len(gotAlpha) != 1 || gotAlpha[0].Pattern != "prod/**" || !gotAlpha[0].BlockForcePush || !gotAlpha[0].BlockDelete || !gotAlpha[0].BlockDirectPush {
		t.Fatalf("alpha override after Enter add = %+v", gotAlpha)
	}
	assertRepoDraftCheckboxes(t, d, "alpha", true, true, false)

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

func TestGitBranchProtectionEnterSubmitTrimAndMaxRulesUpsert(t *testing.T) {
	var saved [][]core.BranchProtectionRule
	repos := []GitBranchProtectionRepo{{Key: "/work/alpha", Name: "alpha"}}
	// Pre-populate 256 rules so the next new pattern hits MaxBranchProtectionRules, while an
	// existing pattern updates in place.
	maxRules := make([]core.BranchProtectionRule, core.MaxBranchProtectionRules)
	for i := range maxRules {
		maxRules[i] = core.BranchProtectionRule{
			Pattern:        "rule-" + strconv.Itoa(i),
			BlockForcePush: true,
			Source:         core.BranchProtectionSourceLocal,
		}
	}

	w := newWindow(NewController(Options{
		Language:                    func() i18n.Language { return i18n.English },
		BranchProtectionRepos:       func() []GitBranchProtectionRepo { return repos },
		SetGitBranchProtectionRules: func(rules []core.BranchProtectionRule) { saved = append(saved, rules) },
		ResetGitBranchProtection:    func() {},
	}), Values{
		BranchProtectionConfigured: true,
		BranchProtectionRules:      maxRules,
		BranchProtectionRepoOverrides: map[string][]core.BranchProtectionRule{
			"/work/alpha": {{Pattern: "main", BlockForcePush: true, BlockDelete: true, Source: core.BranchProtectionSourceLocal}},
		},
	})
	w.sess.page = pageGit
	d := openWindow(t, w, func(config *app.Config) { config.Height = 9600 })

	// 1) Invalid pattern submitted via Enter in global pattern TextField shows inline error without closing window.
	d.click(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionPattern"))
	d.typeText("bad branch")
	d.key(gfx.KeyEnter)
	d.pump()
	wsErr := i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionErrorWhitespace")
	if !d.text(wsErr) || w.sess.finished.Load() {
		t.Fatalf("expected inline error %q and window open; finished=%v", wsErr, w.sess.finished.Load())
	}

	// 2) Adding a 257th distinct pattern via Enter is rejected with MaxBranchProtectionRules error.
	w.branchProtection.global.pattern.SetText("brand-new")
	w.inv.Invalidate()
	d.pump()
	d.click(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionPattern"))
	d.key(gfx.KeyEnter)
	d.pump()
	tooManyErr := i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionErrorTooMany")
	if !d.text(tooManyErr) || len(saved) != 0 {
		t.Fatalf("expected %q and no save, saved=%d", tooManyErr, len(saved))
	}

	// 3) Upserting an existing pattern (" rule-0 ") at 256 rules via Enter succeeds in place.
	w.branchProtection.global.pattern.SetText("  rule-0  ")
	w.inv.Invalidate()
	d.pump()
	d.click(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionNewDirectPush"))
	d.click(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionPattern"))
	d.key(gfx.KeyEnter)
	d.pump()
	if len(saved) != 1 || len(saved[0]) != core.MaxBranchProtectionRules {
		t.Fatalf("in-place upsert saved = %d batches (len=%d), want 1 batch of %d", len(saved), len(saved[0]), core.MaxBranchProtectionRules)
	}
	if got := saved[0][0]; !got.BlockForcePush || !got.BlockDelete || !got.BlockDirectPush {
		t.Fatalf("upserted rule-0 = %+v, want all three flags true", got)
	}
	assertGlobalDraftCheckboxes(t, d, true, true, false)

	// 4) Per-repo invalid pattern via Enter shows error, and footer Restore Defaults clears both global and per-repo drafts.
	w.branchProtection.global.pattern.SetText("pending-global")
	w.branchProtection.global.err = "stale-global-err"
	d.click(i18n.SharedFormat(i18n.English, "desktop.git.settings.branchProtectionRepoNewDelete", map[string]string{"repo": "alpha"}))
	d.click(i18n.SharedFormat(i18n.English, "desktop.git.settings.branchProtectionRepoPattern", map[string]string{"repo": "alpha"}))
	d.typeText("   ")
	d.key(gfx.KeyEnter)
	d.pump()
	emptyErr := i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionErrorEmpty")
	if !d.text(emptyErr) {
		t.Fatalf("expected per-repo empty error %q on Enter", emptyErr)
	}
	if strings.TrimSpace(w.branchProtection.repoDrafts["/work/alpha"].pattern.Text()) != "" {
		t.Fatalf("expected whitespace-only repo draft before reset")
	}

	d.click(w.text.Settings.RestoreDefaults)
	d.pump()
	if w.branchProtection.global.pattern.Text() != "" || w.branchProtection.global.err != "" {
		t.Fatalf("global draft not cleared on footer RestoreDefaults: text=%q err=%q", w.branchProtection.global.pattern.Text(), w.branchProtection.global.err)
	}
	if len(w.branchProtection.repoDrafts) != 0 || d.text(emptyErr) {
		t.Fatalf("repo drafts not cleared on footer RestoreDefaults: drafts=%+v", w.branchProtection.repoDrafts)
	}
	assertGlobalDraftCheckboxes(t, d, true, true, false)
}
