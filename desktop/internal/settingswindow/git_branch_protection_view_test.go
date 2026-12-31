package settingswindow

import (
	"context"
	"errors"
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

func queryCoreBranchProtectionDefaults(t *testing.T) []core.BranchProtectionRule {
	t.Helper()
	res, err := core.NewClient().GitBranchProtectionCheck(context.Background(), core.BranchProtectionCheckRequest{})
	if err != nil {
		t.Fatalf("GitBranchProtectionCheck({}) error = %v", err)
	}
	return res.EffectiveRules
}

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

func TestGitBranchProtectionUnloadedDefaultsDisablesControlsAndEnablesOnPublish(t *testing.T) {
	coreDefaults := queryCoreBranchProtectionDefaults(t)
	checkCalls := 0
	var saved [][]core.BranchProtectionRule
	repos := []GitBranchProtectionRepo{
		{Key: "/work/alpha", Name: "alpha"},
		{Key: "/work/beta", Name: "beta"},
	}
	ctrl := NewController(Options{
		Language:              func() i18n.Language { return i18n.English },
		BranchProtectionRepos: func() []GitBranchProtectionRepo { return repos },
		CheckBranchProtection: func(ctx context.Context, req core.BranchProtectionCheckRequest) (core.BranchProtectionCheckResponse, error) {
			checkCalls++
			return core.NewClient().GitBranchProtectionCheck(ctx, req)
		},
		SetGitBranchProtectionRules: func(rules []core.BranchProtectionRule) { saved = append(saved, rules) },
	})
	// beta already has a custom override before global defaults arrive.
	w := newWindow(ctrl, Values{
		BranchProtectionRepoOverrides: map[string][]core.BranchProtectionRule{
			"/work/beta": {{Pattern: "prod/*", BlockForcePush: true, BlockDelete: true, Source: core.BranchProtectionSourceLocal}},
		},
	})
	ctrl.current = w
	w.sess.page = pageGit
	d := openWindow(t, w, func(config *app.Config) { config.Height = 3200 })

	// No synchronous Core call during render.
	if checkCalls != 0 {
		t.Fatalf("expected 0 synchronous CheckBranchProtection calls during render, got %d", checkCalls)
	}

	// Empty state must not render while defaults are still pending.
	emptyText := i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionEmpty")
	if d.text(emptyText) {
		t.Fatalf("must not display empty-list message %q while defaults are unloaded", emptyText)
	}

	// Global Add row controls and unconfigured repo Custom rules switch are disabled.
	patternLabel := i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionPattern")
	addLabel := i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionAdd")
	if !d.hit(patternLabel).Disabled || !d.hit(addLabel).Disabled {
		t.Fatalf("global add row should be disabled while defaults are pending")
	}
	if !d.hit(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionNewForcePush")).Disabled ||
		!d.hit(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionNewDelete")).Disabled ||
		!d.hit(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionNewDirectPush")).Disabled {
		t.Fatalf("global draft checkboxes should be disabled while defaults are pending")
	}
	alphaSwitch := i18n.SharedFormat(i18n.English, "desktop.git.settings.branchProtectionRepoCustom", map[string]string{"repo": "alpha"})
	if !d.hit(alphaSwitch).Disabled {
		t.Fatalf("turning on custom rules for alpha must be disabled while global defaults are pending")
	}

	// Existing repo override (beta) remains editable and toggleable off.
	betaSwitch := i18n.SharedFormat(i18n.English, "desktop.git.settings.branchProtectionRepoCustom", map[string]string{"repo": "beta"})
	if d.hit(betaSwitch).Disabled {
		t.Fatalf("existing override switch for beta must stay enabled while global defaults are pending")
	}
	betaPattern := i18n.SharedFormat(i18n.English, "desktop.git.settings.branchProtectionRepoPattern", map[string]string{"repo": "beta"})
	if d.hit(betaPattern).Disabled {
		t.Fatalf("existing override add row for beta must stay enabled while global defaults are pending")
	}

	// Publishing Core defaults enables global controls and displays Core's default rules.
	ctrl.ValuesChanged(Values{BranchProtectionDefaults: coreDefaults})
	d.pump()
	if !d.text("main") || !d.text("master") {
		t.Fatalf("expected published Core default rules main and master to render")
	}
	if d.hit(patternLabel).Disabled || d.hit(addLabel).Disabled || d.hit(alphaSwitch).Disabled {
		t.Fatalf("expected controls to enable after BranchProtectionDefaults are published")
	}
	if len(saved) != 0 || checkCalls != 0 {
		t.Fatalf("unexpected saves=%d or checkCalls=%d before user submission", len(saved), checkCalls)
	}
}

func TestGitBranchProtectionDefaultsAndRuleEditing(t *testing.T) {
	coreDefaults := queryCoreBranchProtectionDefaults(t)
	var saved [][]core.BranchProtectionRule
	globalResets := 0
	allResets := 0
	w := newWindow(NewController(Options{
		Language:                       func() i18n.Language { return i18n.English },
		SetGitBranchProtectionRules:    func(rules []core.BranchProtectionRule) { saved = append(saved, rules) },
		ResetGitGlobalBranchProtection: func() { globalResets++ },
		ResetGitBranchProtection:       func() { allResets++ },
	}), Values{BranchProtectionDefaults: coreDefaults})
	w.sess.page = pageGit
	d := openWindow(t, w, func(config *app.Config) { config.Height = 2800 })

	if !d.text("main") || !d.text("master") {
		t.Fatalf("expected default main and master rules to be visible")
	}
	assertGlobalDraftCheckboxes(t, d, true, true, false)

	// Card info tooltip carries the Lithe-only notice and is not shown as a permanent paragraph.
	help := i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionSectionHelp")
	if d.showsHelp(help) {
		t.Fatalf("branch protection help should only show in tooltip, not permanently")
	}
	trigger := d.hintHit(help)
	if err := d.driver.Move(trigger.Bounds.X+trigger.Bounds.Width/2, trigger.Bounds.Y+trigger.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	if !d.showsHelp(help) {
		t.Fatalf("hovering info button did not show Lithe-only help tooltip %q", help)
	}
	if err := d.driver.Move(2, 2); err != nil {
		t.Fatal(err)
	}

	// Restore defaults button is disabled while BranchProtectionRules == nil.
	restoreLabel := i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionRestoreDefaults")
	if hit := d.hit(restoreLabel); !hit.Disabled {
		t.Fatalf("restore defaults button should be disabled when rules are nil: %+v", hit)
	}

	// Toggle direct push on main.
	d.click(i18n.SharedFormat(i18n.English, "desktop.git.settings.branchProtectionRuleDirectPush", map[string]string{"pattern": "main"}))
	d.pump()
	if len(saved) != 1 || !saved[0][0].BlockDirectPush || w.sess.values.BranchProtectionRules == nil {
		t.Fatalf("saved = %+v, rules = %#v; want main BlockDirectPush toggled on", saved, w.sess.values.BranchProtectionRules)
	}

	// Invalid slashes pattern rejected via Core inputIssue, shows inline error, does not save.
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

	// Over-limit pattern rejected via Core inputIssue "tooLong" (no {limit} placeholder).
	w.branchProtection.global.pattern.SetText(strings.Repeat("a", 257))
	w.inv.Invalidate()
	d.pump()
	d.click(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionAdd"))
	d.pump()
	tooLongErr := i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionErrorTooLong")
	if !d.text(tooLongErr) || len(saved) != 1 {
		t.Fatalf("expected %q and no save, saved=%d", tooLongErr, len(saved))
	}

	// Edit field with leading/trailing whitespace and add -> host trims, Core validates, host upserts.
	w.branchProtection.global.pattern.SetText("  release/*  ")
	w.inv.Invalidate()
	d.pump()
	if d.text(tooLongErr) {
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
	if got := w.branchProtection.global.pattern.Text(); got != "" {
		t.Fatalf("global draft text after add = %q, want empty", got)
	}
	assertGlobalDraftCheckboxes(t, d, true, true, false)

	// Remove all rules -> non-nil pointer to empty slice (never resurrects defaults).
	for _, pat := range []string{"main", "master", "release/*"} {
		d.click(i18n.SharedFormat(i18n.English, "desktop.git.settings.branchProtectionRemoveRule", map[string]string{"pattern": pat}))
		d.pump()
	}
	last := saved[len(saved)-1]
	if len(last) != 0 || w.sess.values.BranchProtectionRules == nil || *w.sess.values.BranchProtectionRules == nil {
		t.Fatalf("after clearing all rules: saved = %+v, rules = %#v; want non-nil pointer to empty slice", last, w.sess.values.BranchProtectionRules)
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

	// Restore defaults in the card -> sets BranchProtectionRules to nil and clears draft state.
	d.click(restoreLabel)
	d.pump()
	if globalResets != 1 || w.sess.values.BranchProtectionRules != nil || !d.text("main") || !d.text("master") {
		t.Fatalf("globalResets = %d, rules = %#v, want defaults restored", globalResets, w.sess.values.BranchProtectionRules)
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
	if allResets != 1 || w.sess.values.BranchProtectionRules != nil {
		t.Fatalf("allResets = %d, rules = %#v", allResets, w.sess.values.BranchProtectionRules)
	}
	if w.branchProtection.global.pattern.Text() != "" || d.text(emptyErr) {
		t.Fatalf("footer Restore defaults did not clear draft text (%q) or error", w.branchProtection.global.pattern.Text())
	}
	assertGlobalDraftCheckboxes(t, d, true, true, false)
}

func TestGitBranchProtectionCoreErrorFallbackOnSubmit(t *testing.T) {
	coreDefaults := queryCoreBranchProtectionDefaults(t)
	saved := 0
	w := newWindow(NewController(Options{
		Language: func() i18n.Language { return i18n.English },
		CheckBranchProtection: func(context.Context, core.BranchProtectionCheckRequest) (core.BranchProtectionCheckResponse, error) {
			return core.BranchProtectionCheckResponse{}, errors.New("core unavailable")
		},
		SetGitBranchProtectionRules: func([]core.BranchProtectionRule) { saved++ },
	}), Values{BranchProtectionDefaults: coreDefaults})
	w.sess.page = pageGit
	d := openWindow(t, w, func(config *app.Config) { config.Height = 2000 })

	d.click(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionPattern"))
	d.typeText("release/*")
	d.click(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionAdd"))
	d.pump()

	failedText := i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionErrorFailed")
	if !d.text(failedText) {
		t.Fatalf("expected validation fallback error %q", failedText)
	}
	if saved != 0 {
		t.Fatalf("Core error must not save rule, saved=%d", saved)
	}
}

func TestGitBranchProtectionPerRepositoryOverridesAndSync(t *testing.T) {
	coreDefaults := queryCoreBranchProtectionDefaults(t)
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
	current := Values{BranchProtectionDefaults: coreDefaults}
	w := newWindow(ctrl, current)
	ctrl.current = w
	w.sess.page = pageGit
	d := openWindow(t, w, func(config *app.Config) { config.Height = 3200 })

	alphaSwitch := i18n.SharedFormat(i18n.English, "desktop.git.settings.branchProtectionRepoCustom", map[string]string{"repo": "alpha"})
	d.click(alphaSwitch)
	d.pump()

	if len(repoSets) != 1 || repoSets[0].key != "/work/alpha" || !reflect.DeepEqual(repoSets[0].rules, coreDefaults) {
		t.Fatalf("enabling custom rules on alpha = %+v, want copy of defaults %+v", repoSets, coreDefaults)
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

	// Cross-window sync via ValuesChanged detaches slices/maps and preserves defaults when omitted.
	publishedRules := []core.BranchProtectionRule{{Pattern: "trunk", BlockForcePush: true}}
	published := Values{
		BranchProtectionRules: &publishedRules,
		BranchProtectionRepoOverrides: map[string][]core.BranchProtectionRule{
			"/work/services/beta": {{Pattern: "release/*", BlockDelete: true}},
		},
	}
	ctrl.ValuesChanged(published)
	publishedRules[0].Pattern = "mutated"
	published.BranchProtectionRepoOverrides["/work/services/beta"][0].Pattern = "mutated"
	d.pump()

	if w.sess.values.BranchProtectionRules == nil || !slices.Equal(*w.sess.values.BranchProtectionRules, []core.BranchProtectionRule{{Pattern: "trunk", BlockForcePush: true, Source: core.BranchProtectionSourceLocal}}) {
		t.Fatalf("synced global rules = %+v", w.sess.values.BranchProtectionRules)
	}
	if !reflect.DeepEqual(w.sess.values.BranchProtectionDefaults, coreDefaults) {
		t.Fatalf("ValuesChanged dropped cached BranchProtectionDefaults: %+v", w.sess.values.BranchProtectionDefaults)
	}
	if beta := w.sess.values.BranchProtectionRepoOverrides["/work/services/beta"]; len(beta) != 1 || beta[0].Pattern != "release/*" {
		t.Fatalf("synced beta override = %+v", beta)
	}

	// Non-nil pointer wrapping nil slice is normalized to non-nil empty slice in ValuesChanged.
	var nilSlice []core.BranchProtectionRule
	ctrl.ValuesChanged(Values{BranchProtectionRules: &nilSlice})
	d.pump()
	if w.sess.values.BranchProtectionRules == nil || *w.sess.values.BranchProtectionRules == nil {
		t.Fatalf("synced cleared rules = %#v, want non-nil pointer to non-nil empty slice", w.sess.values.BranchProtectionRules)
	}

	// Disabling beta's custom rules clears its override.
	betaSwitch := i18n.SharedFormat(i18n.English, "desktop.git.settings.branchProtectionRepoCustom", map[string]string{"repo": "beta"})
	ctrl.ValuesChanged(Values{
		BranchProtectionRepoOverrides: map[string][]core.BranchProtectionRule{
			"/work/services/beta": {{Pattern: "release/*", BlockDelete: true}},
		},
	})
	d.pump()
	d.click(betaSwitch)
	d.pump()
	if !slices.Equal(repoClears, []string{"/work/services/beta"}) {
		t.Fatalf("repoClears = %v, want [/work/services/beta]", repoClears)
	}
}

func TestGitBranchProtectionEnterSubmitTrimAndMaxRulesUpsert(t *testing.T) {
	var saved [][]core.BranchProtectionRule
	repos := []GitBranchProtectionRepo{{Key: "/work/alpha", Name: "alpha"}}
	// Pre-populate 256 rules so the next distinct pattern triggers Core's tooMany issue, while an
	// existing pattern updates in place without tooMany.
	const ruleLimit = 256
	maxRules := make([]core.BranchProtectionRule, ruleLimit)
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
		BranchProtectionRules: &maxRules,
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

	// 2) Adding one more distinct pattern via Enter is rejected with Core's tooMany error.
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

	// 3) Upserting an existing pattern (" rule-0 ") at ruleLimit via Enter succeeds in place.
	w.branchProtection.global.pattern.SetText("  rule-0  ")
	w.inv.Invalidate()
	d.pump()
	d.click(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionNewDirectPush"))
	d.click(i18n.Shared(i18n.English, "desktop.git.settings.branchProtectionPattern"))
	d.key(gfx.KeyEnter)
	d.pump()
	if len(saved) != 1 || len(saved[0]) != ruleLimit {
		t.Fatalf("in-place upsert saved = %d batches, want 1 batch of %d", len(saved), ruleLimit)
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
