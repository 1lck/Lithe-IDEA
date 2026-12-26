package settingswindow

import (
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
)

// The Git page's background fetch switch starts off and explains itself behind an ⓘ; turning it
// on hands it to the settings owner with Core's default interval, which the interval row marks,
// and Restore Defaults turns it off.
func TestGitPageAutoFetchSwitch(t *testing.T) {
	type change struct {
		on       bool
		interval int
	}
	var changes []change
	w := newWindow(NewController(Options{
		Language:        func() i18n.Language { return i18n.English },
		SetGitAutoFetch: func(on bool, interval int) { changes = append(changes, change{on, interval}) },
	}), Values{GitAutoFetchDefault: 300, GitAutoFetchChoices: []int{60, 180, 300, 600, 900, 1800, 3600}})
	w.sess.page = pageGit
	d := openWindow(t, w, func(config *app.Config) { config.Height = 2400 })
	for _, help := range []string{"desktop.git.settings.autoFetchHelp", "desktop.git.settings.autoFetchIntervalHelp"} {
		if trigger := d.hintHit(i18n.Shared(i18n.English, help)); trigger.Label != i18n.Shared(i18n.English, "native.moreInformation") {
			t.Fatalf("%s is not behind an ⓘ: %+v", help, trigger)
		}
	}

	d.click(i18n.Shared(i18n.English, "desktop.git.settings.autoFetch"))
	if len(changes) != 1 || changes[0] != (change{true, 0}) || !w.sess.values.GitAutoFetch {
		t.Fatalf("changes %v, want the switch turned on with the default interval", changes)
	}
	d.pump()
	d.click(w.text.Settings.RestoreDefaults)
	if len(changes) != 2 || changes[1] != (change{false, 0}) || w.sess.values.GitAutoFetch {
		t.Fatalf("changes %v, want Restore Defaults to turn the switch off", changes)
	}
}

func TestGitPageAutoFetchPerRepositorySwitches(t *testing.T) {
	type repoToggle struct {
		key     string
		enabled bool
	}
	var toggles []repoToggle
	resets := 0
	repos := []GitAutoFetchRepo{
		{Key: "/work/alpha", Name: "alpha", AuthPaused: true},
		{Key: "/work/services/beta", Name: "beta", Path: "services/beta"},
	}
	w := newWindow(NewController(Options{
		Language:               func() i18n.Language { return i18n.English },
		GitAutoFetchRepos:      func() []GitAutoFetchRepo { return repos },
		SetGitAutoFetchRepo:    func(key string, enabled bool) { toggles = append(toggles, repoToggle{key, enabled}) },
		ResetGitAutoFetchRepos: func() { resets++ },
	}), Values{GitAutoFetchDefault: 300, GitAutoFetchChoices: []int{60, 180, 300, 600, 900, 1800, 3600}})
	w.sess.page = pageGit
	d := openWindow(t, w, func(config *app.Config) { config.Height = 2400 })

	help := i18n.Shared(i18n.English, "desktop.git.settings.autoFetchReposHelp")
	if trigger := d.hintHit(help); trigger.Label != i18n.Shared(i18n.English, "native.moreInformation") {
		t.Fatalf("autoFetchReposHelp is not behind an ⓘ: %+v", trigger)
	}

	alphaSwitch := i18n.SharedFormat(i18n.English, "desktop.git.settings.autoFetchRepoSwitch", map[string]string{"repo": "alpha"})
	pausedBadge := i18n.Shared(i18n.English, "desktop.git.settings.autoFetchRepoAuthPaused")
	if d.text(pausedBadge) {
		t.Fatalf("auth paused badge should not show while global background fetch is off")
	}
	if !d.text("services/beta") {
		t.Fatalf("expected disambiguating path %q to be shown", "services/beta")
	}
	// Disabled while global auto-fetch is off.
	d.click(alphaSwitch)
	if len(toggles) != 0 {
		t.Fatalf("toggles = %v, want none while global switch is off", toggles)
	}

	// Turning global auto-fetch on enables the per-repository switches and shows the badge.
	d.click(i18n.Shared(i18n.English, "desktop.git.settings.autoFetch"))
	d.pump()
	if !d.text(pausedBadge) {
		t.Fatalf("expected auth paused badge %q for alpha while global switch is on", pausedBadge)
	}
	d.click(alphaSwitch)
	d.pump()
	if len(toggles) != 1 || toggles[0] != (repoToggle{"/work/alpha", false}) {
		t.Fatalf("toggles = %v, want alpha disabled", toggles)
	}
	if !slices.Contains(w.sess.values.GitAutoFetchDisabledRepos, "/work/alpha") {
		t.Fatalf("values.GitAutoFetchDisabledRepos = %v, want /work/alpha", w.sess.values.GitAutoFetchDisabledRepos)
	}
	if d.text(pausedBadge) {
		t.Fatalf("auth paused badge should hide once alpha is disabled")
	}

	d.click(w.text.Settings.RestoreDefaults)
	if resets != 1 || len(w.sess.values.GitAutoFetchDisabledRepos) != 0 {
		t.Fatalf("resets = %d, disabled = %v; want cleared", resets, w.sess.values.GitAutoFetchDisabledRepos)
	}
}

func TestGitPageAutoFetchStateSyncRefreshesOpenWindow(t *testing.T) {
	type change struct {
		on       bool
		interval int
	}
	type repoToggle struct {
		key     string
		enabled bool
	}
	var changes []change
	var toggles []repoToggle
	repos := []GitAutoFetchRepo{
		{Key: "/work/alpha", Name: "alpha", AuthPaused: true},
		{Key: "/work/beta", Name: "beta"},
	}
	choices := []int{60, 180, 300, 600, 900, 1800, 3600}
	ctrl := NewController(Options{
		Language:            func() i18n.Language { return i18n.English },
		GitAutoFetchRepos:   func() []GitAutoFetchRepo { return repos },
		SetGitAutoFetch:     func(on bool, interval int) { changes = append(changes, change{on, interval}) },
		SetGitAutoFetchRepo: func(key string, enabled bool) { toggles = append(toggles, repoToggle{key, enabled}) },
	})
	current := Values{
		HideGitGutter:       true,
		GitAutoFetchDefault: 300,
		GitAutoFetchChoices: choices,
	}
	publish := func(enabled bool, interval int, disabled []string) {
		current.GitAutoFetch, current.GitAutoFetchInterval, current.GitAutoFetchDisabledRepos = enabled, interval, disabled
		ctrl.ValuesChanged(current)
	}
	w := newWindow(ctrl, current)
	ctrl.current = w
	w.sess.page = pageGit
	d := openWindow(t, w, func(config *app.Config) { config.Height = 2400 })
	d.pump()

	alphaSwitch := i18n.SharedFormat(i18n.English, "desktop.git.settings.autoFetchRepoSwitch", map[string]string{"repo": "alpha"})
	globalSwitch := i18n.Shared(i18n.English, "desktop.git.settings.autoFetch")
	pausedBadge := i18n.Shared(i18n.English, "desktop.git.settings.autoFetchRepoAuthPaused")

	// Earlier update is coalesced; mutating caller's slice must not affect the window.
	callerDisabled := []string{"/work/alpha"}
	publish(false, 180, []string{"/work/beta"})
	publish(true, 60, callerDisabled)
	callerDisabled[0] = "/work/mutated"
	d.pump()

	if !w.sess.values.GitAutoFetch || w.sess.values.GitAutoFetchInterval != 60 ||
		!slices.Equal(w.sess.values.GitAutoFetchDisabledRepos, []string{"/work/alpha"}) {
		t.Fatalf("synced values = (on=%v interval=%d disabled=%v), want (true 60 [/work/alpha])",
			w.sess.values.GitAutoFetch, w.sess.values.GitAutoFetchInterval, w.sess.values.GitAutoFetchDisabledRepos)
	}
	if !w.sess.values.HideGitGutter || w.sess.values.GitAutoFetchDefault != 300 || !slices.Equal(w.sess.values.GitAutoFetchChoices, choices) {
		t.Fatalf("unrelated settings or Core metadata changed: HideGitGutter=%v default=%d choices=%v",
			w.sess.values.HideGitGutter, w.sess.values.GitAutoFetchDefault, w.sess.values.GitAutoFetchChoices)
	}
	if !d.text("1 minute") {
		t.Fatal("interval control did not display synced 1 minute interval")
	}
	if d.text(pausedBadge) {
		t.Fatal("auth paused badge should stay hidden while alpha is disabled via cross-tab sync")
	}

	// Clicking alpha must re-enable it rather than hitting a stale local-state no-op.
	d.click(alphaSwitch)
	d.pump()
	if len(toggles) != 1 || toggles[0] != (repoToggle{"/work/alpha", true}) {
		t.Fatalf("toggles = %v, want alpha re-enabled", toggles)
	}
	if !d.text(pausedBadge) {
		t.Fatal("auth paused badge should show after re-enabling alpha")
	}

	// A cross-tab reset clears exclusions so clicking alpha disables it again.
	publish(true, 60, []string{"/work/alpha"})
	d.pump()
	publish(true, 60, nil)
	d.pump()
	if len(w.sess.values.GitAutoFetchDisabledRepos) != 0 || !d.text(pausedBadge) {
		t.Fatalf("reset sync did not clear disabled repos: %v", w.sess.values.GitAutoFetchDisabledRepos)
	}
	d.click(alphaSwitch)
	d.pump()
	if len(toggles) != 2 || toggles[1] != (repoToggle{"/work/alpha", false}) {
		t.Fatalf("toggles = %v, want alpha disabled after reset sync", toggles)
	}

	// A cross-tab global switch off updates the window so clicking global switch turns it back on.
	publish(false, 0, nil)
	d.pump()
	if w.sess.values.GitAutoFetch || w.sess.values.GitAutoFetchInterval != 0 || d.text(pausedBadge) {
		t.Fatalf("global off sync not applied: on=%v interval=%d", w.sess.values.GitAutoFetch, w.sess.values.GitAutoFetchInterval)
	}
	d.click(globalSwitch)
	d.pump()
	if len(changes) != 1 || changes[0] != (change{true, 0}) {
		t.Fatalf("changes = %v, want global switch turned back on with default interval", changes)
	}
	if !w.sess.values.HideGitGutter {
		t.Fatal("unrelated setting HideGitGutter was overwritten")
	}
}

// An interval reads in minutes or hours, one of each in the singular, and the default is marked.
func TestAutoFetchIntervalText(t *testing.T) {
	for seconds, want := range map[int]string{60: "1 minute", 300: "5 minutes", 3600: "1 hour", 7200: "2 hours", 90: "90 seconds"} {
		if got := autoFetchIntervalText(i18n.English, seconds); got != want {
			t.Errorf("%d seconds = %q, want %q", seconds, got, want)
		}
	}
	if got := autoFetchIntervalText(i18n.Chinese, 300); got != "5 分钟" {
		t.Errorf("Chinese 300 seconds = %q", got)
	}
}
