package workbench

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
)

// This file is the background fetch of the Git settings page (matrix id git-branches-remotes):
// while the switch is on, every enabled repository of an open project is fetched on Core's
// schedule (git.autoFetchPlan), without asking for credentials and without the status line. The
// window keeps only the clock: when the last attempt ended, how many failed in a row, and
// whether one needed credentials. Core turns those into the interval, the backoff and the pause.
//
// A fetch never runs while the window is in the background: one that comes due then waits for
// the window to be activated. A fetch the user starts cancels the one in flight, and one that
// succeeds lifts the pause an authentication failure put the background fetch in. Disabling a
// repository cancels only its in-flight fetch, lifts an authentication pause it caused, and
// stops arming timers when every repository in the project is disabled.

// autoFetchKernel is the part of a kernel that plans the background fetch.
type autoFetchKernel interface {
	GitAutoFetchPlan(ctx context.Context, request core.GitAutoFetchPlanRequest) (core.GitAutoFetchPlan, error)
}

// autoFetchFirstElapsed is the elapsed time a project that has not tried yet asks Core with, so
// its first fetch is due at once.
const autoFetchFirstElapsed = 1 << 30

// autoFetchNotReady is how long a due fetch waits for the project's repositories to be read.
const autoFetchNotReady = 10 * time.Second

// gitAutoFetchMaxDisabledRepos bounds the persisted list of repositories excluded from
// background auto-fetch; oldest entries are dropped when exceeded.
const gitAutoFetchMaxDisabledRepos = 256

type autoFetchRepoSnapshot struct {
	repos []settingswindow.GitAutoFetchRepo
}

type autoFetchTarget struct {
	repo workspaceRepository
	key  string
}

// autoFetchState is the background fetch of one project.
type autoFetchState struct {
	// gen counts every arm and stop; a plan for an older one is dropped.
	gen uint64
	// planning is set while a GitAutoFetchPlan request for gen is in flight.
	planning bool
	// timer is the armed wait for the next fetch.
	timer *time.Timer
	// deferred is set when the fetch came due while the window was in the background.
	deferred bool
	// cancel stops the fetch in flight; nil when none runs.
	cancel context.CancelFunc
	// mu guards activeKey and activeCancel while a background fetch goroutine runs.
	mu           sync.Mutex
	activeKey    string
	activeCancel context.CancelFunc
	// ended is when the last attempt ended, zero before the first.
	ended time.Time
	// failures counts the attempts that failed in a row.
	failures int
	// paused is set once an attempt needed credentials, until a fetch the user started works
	// or the repository that triggered it is disabled.
	paused bool
	// pausedRepoKey is the canonical key of the repository whose authentication failure
	// paused background fetch.
	pausedRepoKey string
}

// normalizeAutoFetchDisabledRepos trims, deduplicates (keeping the most recently disabled entry
// at the tail), and caps the list to gitAutoFetchMaxDisabledRepos entries.
func normalizeAutoFetchDisabledRepos(keys []string) []string {
	if len(keys) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(keys))
	rev := make([]string, 0, min(len(keys), gitAutoFetchMaxDisabledRepos))
	for i := len(keys) - 1; i >= 0; i-- {
		key := strings.TrimSpace(keys[i])
		if key == "" {
			continue
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		rev = append(rev, key)
		if len(rev) == gitAutoFetchMaxDisabledRepos {
			break
		}
	}
	if len(rev) == 0 {
		return nil
	}
	slices.Reverse(rev)
	return rev
}

func setAutoFetchDisabledRepo(current []string, key string, disabled bool) []string {
	key = strings.TrimSpace(key)
	if key == "" {
		return normalizeAutoFetchDisabledRepos(current)
	}
	next := make([]string, 0, len(current)+1)
	for _, existing := range current {
		trimmed := strings.TrimSpace(existing)
		if trimmed != "" && trimmed != key {
			next = append(next, trimmed)
		}
	}
	if disabled {
		next = append(next, key)
	}
	return normalizeAutoFetchDisabledRepos(next)
}

func (a *App) syncAutoFetchDisabledSnapshot() {
	keys := a.settings.GitAutoFetchDisabledRepos
	if len(keys) == 0 {
		a.autoFetchDisabled.Store(nil)
		return
	}
	disabled := make(map[string]bool, len(keys))
	for _, key := range keys {
		disabled[key] = true
	}
	a.autoFetchDisabled.Store(&disabled)
}

func (a *App) isAutoFetchRepoKeyDisabled(key string) bool {
	if key == "" {
		return false
	}
	snap := a.autoFetchDisabled.Load()
	return snap != nil && (*snap)[key]
}

func (a *App) autoFetchEnabledTargets(p *project) []autoFetchTarget {
	if p == nil {
		return nil
	}
	repos := p.workspaceRepositories()
	if len(repos) == 0 {
		return nil
	}
	targets := make([]autoFetchTarget, 0, len(repos))
	for _, repo := range repos {
		key := branchOrgRepoKey(p, repo.root)
		if a.isAutoFetchRepoKeyDisabled(key) {
			continue
		}
		targets = append(targets, autoFetchTarget{repo: repo, key: key})
	}
	return targets
}

func (a *App) projectHasAutoFetchRepoKey(p *project, key string) bool {
	if p == nil || key == "" {
		return false
	}
	for _, repo := range p.workspaceRepositories() {
		if branchOrgRepoKey(p, repo.root) == key {
			return true
		}
	}
	return false
}

// publishAutoFetchRepos snapshots the active project's Git repositories for lock-free reads
// from the settings window thread, invalidating the window only when the list changes.
func (a *App) publishAutoFetchRepos() {
	var next []settingswindow.GitAutoFetchRepo
	if p := a.project; p != nil && !p.standalone && !p.safeMode() {
		repos := p.workspaceRepositories()
		if len(repos) > 0 {
			nameCount := make(map[string]int, len(repos))
			for _, repo := range repos {
				nameCount[repo.name]++
			}
			ownID := p.ownID()
			next = make([]settingswindow.GitAutoFetchRepo, 0, len(repos))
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
				next = append(next, settingswindow.GitAutoFetchRepo{
					Key:        key,
					Name:       name,
					Path:       subtitle,
					AuthPaused: p.autoFetch.paused && p.autoFetch.pausedRepoKey != "" && p.autoFetch.pausedRepoKey == key,
				})
			}
		}
	}
	prev := a.autoFetchReposSnap.Load()
	if (prev == nil && len(next) == 0) || (prev != nil && slices.Equal(prev.repos, next)) {
		return
	}
	if len(next) == 0 {
		a.autoFetchReposSnap.Store(nil)
	} else {
		a.autoFetchReposSnap.Store(&autoFetchRepoSnapshot{repos: next})
	}
	if a.settingsWindow != nil {
		a.settingsWindow.Invalidate()
	}
}

func (a *App) autoFetchReposSnapshot() []settingswindow.GitAutoFetchRepo {
	snap := a.autoFetchReposSnap.Load()
	if snap == nil {
		return nil
	}
	return slices.Clone(snap.repos)
}

// onAutoFetchReposUpdated publishes repository list changes to the settings window and arms
// background fetch when enabled repositories appear for a project without an active schedule.
func (a *App) onAutoFetchReposUpdated(p *project) {
	if p == nil || a.project != p {
		return
	}
	a.publishAutoFetchRepos()
	f := &p.autoFetch
	if a.autoFetchOn(p) && p.git.loaded && !f.deferred && !f.planning && f.timer == nil && f.cancel == nil && !f.paused && len(a.autoFetchEnabledTargets(p)) > 0 {
		a.armAutoFetch(p)
	}
}

// autoFetchOn reports whether the background fetch may run for p: the switch is on and p is a
// trusted project folder whose Git Core may run.
func (a *App) autoFetchOn(p *project) bool {
	if !a.settings.GitAutoFetch || p == nil || p.standalone || p.safeMode() {
		return false
	}
	return p.remote == nil || (!p.remote.closed && p.remote.session != "")
}

// armAutoFetch asks Core when the next background fetch of p is due and arms it. It stops the
// one armed first, so there is never more than one; a fetch in flight arms the next once it ends.
func (a *App) armAutoFetch(p *project) {
	if p == nil {
		return
	}
	a.stopAutoFetchTimer(p)
	f := &p.autoFetch
	if !a.autoFetchOn(p) || f.paused || f.cancel != nil {
		return
	}
	if p.git.loaded && len(p.workspaceRepositories()) > 0 && len(a.autoFetchEnabledTargets(p)) == 0 {
		return
	}
	kernel, ok := a.kernel.(autoFetchKernel)
	if !ok {
		return
	}
	request := core.GitAutoFetchPlanRequest{
		IntervalSeconds:     a.settings.GitAutoFetchInterval,
		ElapsedSeconds:      autoFetchFirstElapsed,
		ConsecutiveFailures: f.failures,
	}
	if !f.ended.IsZero() {
		request.ElapsedSeconds = int(time.Since(f.ended) / time.Second)
	}
	gen := f.gen
	f.planning = true
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		plan, err := kernel.GitAutoFetchPlan(ctx, request)
		return func(a *App) {
			if p.autoFetch.gen != gen {
				return
			}
			p.autoFetch.planning = false
			if err != nil {
				a.backgroundFailed("git_auto_fetch_plan", err)
				return
			}
			for _, tab := range a.everyTab() {
				tab.autoFetchChoices = plan
			}
			if plan.Paused {
				return
			}
			if plan.Due || plan.DelaySeconds == nil {
				a.autoFetchDue(p)
				return
			}
			a.armAutoFetchAfter(p, time.Duration(*plan.DelaySeconds)*time.Second)
		}
	})
}

// armAutoFetchAfter arms the background fetch of p to come due after delay.
func (a *App) armAutoFetchAfter(p *project, delay time.Duration) {
	f := &p.autoFetch
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		a.post(func(a *App) {
			// A timer stopped after it fired still delivers: only the armed one counts.
			if p.autoFetch.timer == timer && a.project == p {
				p.autoFetch.timer = nil
				a.autoFetchDue(p)
			}
		})
	})
	f.timer = timer
}

// stopAutoFetchTimer disarms the background fetch of p and drops a plan on its way.
func (a *App) stopAutoFetchTimer(p *project) {
	f := &p.autoFetch
	f.gen++
	f.planning = false
	if f.timer != nil {
		f.timer.Stop()
		f.timer = nil
	}
	f.deferred = false
}

// stopAutoFetch disarms the background fetch of p and cancels the one in flight, for a project
// that closes or a switch turned off.
func (a *App) stopAutoFetch(p *project) {
	if p == nil {
		return
	}
	a.stopAutoFetchTimer(p)
	if cancel := p.autoFetch.cancel; cancel != nil {
		cancel()
	}
}

// autoFetchDue runs the background fetch of p that came due, or keeps it for when the window is
// activated again.
func (a *App) autoFetchDue(p *project) {
	f := &p.autoFetch
	if !a.autoFetchOn(p) || f.paused || f.cancel != nil {
		return
	}
	if a.windowInactive {
		f.deferred = true
		return
	}
	if !p.git.loaded {
		a.armAutoFetchAfter(p, autoFetchNotReady)
		return
	}
	repos := p.workspaceRepositories()
	// A sync the user started fetches as well; this turn counts as done.
	if len(repos) == 0 {
		f.ended = time.Now()
		a.armAutoFetch(p)
		return
	}
	targets := a.autoFetchEnabledTargets(p)
	if len(targets) == 0 {
		return
	}
	if p.log.sync.active() {
		f.ended = time.Now()
		a.armAutoFetch(p)
		return
	}
	a.runAutoFetch(p, targets)
}

// resumeAutoFetch runs the background fetch that came due while the window was in the
// background. The window calls it when it is activated.
func (a *App) resumeAutoFetch() {
	if p := a.project; p != nil && p.autoFetch.deferred {
		p.autoFetch.deferred = false
		a.autoFetchDue(p)
	}
}

// runAutoFetch fetches every remote of each enabled target with Core's defaults. Git never asks
// for credentials here: an authentication failure pauses the background fetch and says so once.
// Other failures are logged and make Core wait longer before the next attempt.
func (a *App) runAutoFetch(p *project, targets []autoFetchTarget) {
	f := &p.autoFetch
	op, cancel := context.WithCancel(p.ctx)
	f.cancel = cancel
	kernel := a.kernel
	a.background(p, 0, func(ctx context.Context) func(*App) {
		ctx, stop := context.WithCancel(ctx)
		defer stop()
		defer context.AfterFunc(op, stop)()
		ctx = core.AutomaticRefresh(ctx)
		var (
			failed        []workspaceSyncFailure
			authFailed    error
			authFailedKey string
			cancelled     bool
			succeeded     int
		)
		for _, target := range targets {
			if op.Err() != nil || ctx.Err() != nil {
				cancelled = true
				break
			}
			if a.isAutoFetchRepoKeyDisabled(target.key) {
				continue
			}
			repoCtx, repoCancel := context.WithTimeout(ctx, syncTimeout)
			f.mu.Lock()
			f.activeKey = target.key
			f.activeCancel = repoCancel
			f.mu.Unlock()
			if a.isAutoFetchRepoKeyDisabled(target.key) {
				f.mu.Lock()
				f.activeKey = ""
				f.activeCancel = nil
				f.mu.Unlock()
				repoCancel()
				continue
			}
			err := kernel.GitFetch(repoCtx, target.repo.root, nil)
			f.mu.Lock()
			f.activeKey = ""
			f.activeCancel = nil
			f.mu.Unlock()
			repoCancel()
			switch {
			case err == nil:
				succeeded++
			case errors.Is(err, context.Canceled):
				if op.Err() == nil && ctx.Err() == nil && a.isAutoFetchRepoKeyDisabled(target.key) {
					continue
				}
				cancelled = true
			case core.IsAuthenticationFailure(err):
				if op.Err() == nil && ctx.Err() == nil && a.isAutoFetchRepoKeyDisabled(target.key) {
					continue
				}
				authFailed = err
				authFailedKey = target.key
			default:
				if op.Err() == nil && ctx.Err() == nil && a.isAutoFetchRepoKeyDisabled(target.key) {
					continue
				}
				failed = append(failed, workspaceSyncFailure{name: target.repo.name, err: err})
				continue
			}
			if cancelled || authFailed != nil {
				break
			}
		}
		return func(a *App) {
			f := &p.autoFetch
			f.cancel = nil
			cancel()
			if cancelled {
				if succeeded > 0 {
					a.commonWritten(p)
				}
				// A sync the user started, or the switch turned off, took over.
				a.armAutoFetch(p)
				a.publishAutoFetchRepos()
				return
			}
			if authFailed != nil && a.isAutoFetchRepoKeyDisabled(authFailedKey) {
				authFailed, authFailedKey = nil, ""
			}
			if succeeded == 0 && len(failed) == 0 && authFailed == nil {
				if len(a.autoFetchEnabledTargets(p)) > 0 {
					a.armAutoFetch(p)
				}
				a.publishAutoFetchRepos()
				return
			}
			f.ended = time.Now()
			switch {
			case authFailed != nil:
				f.failures++
				f.paused = true
				f.pausedRepoKey = authFailedKey
				a.backgroundFailed("git_auto_fetch", authFailed)
				a.notifyInfo(i18n.Shared(a.language(), "desktop.git.autoFetch.paused"))
			case len(failed) > 0:
				f.failures++
				f.pausedRepoKey = ""
				a.backgroundFailed("git_auto_fetch", joinWorkspaceSyncErrors(failed))
			default:
				f.failures = 0
				f.pausedRepoKey = ""
			}
			if succeeded > 0 {
				// Some references may have moved: the status and the open log follow them.
				a.commonWritten(p)
			}
			if len(a.autoFetchEnabledTargets(p)) > 0 {
				a.armAutoFetch(p)
			}
			a.publishAutoFetchRepos()
		}
	})
}

// autoFetchSyncStarted cancels the background fetch in flight, for a sync the user started.
func (a *App) autoFetchSyncStarted(p *project) {
	if cancel := p.autoFetch.cancel; cancel != nil {
		p.autoFetch.ended = time.Now()
		cancel()
	}
}

// autoFetchSyncEnded resets the background fetch clock after a sync the user started worked,
// lifting any authentication pause, and arms the next fetch.
func (a *App) autoFetchSyncEnded(p *project, err error) {
	f := &p.autoFetch
	if err != nil {
		return
	}
	f.ended = time.Now()
	if f.paused {
		f.paused, f.pausedRepoKey, f.failures = false, "", 0
		a.publishAutoFetchRepos()
		a.armAutoFetch(p)
		return
	}
	if f.cancel == nil {
		a.armAutoFetch(p)
	}
}

// setGitAutoFetch stores the background fetch switch and its interval, in seconds with 0 for
// Core's default, and applies them to every open project tab of the window.
func (a *App) setGitAutoFetch(on bool, interval int) {
	if a.settings.GitAutoFetch == on && a.settings.GitAutoFetchInterval == interval {
		return
	}
	for _, tab := range a.everyTab() {
		tab.settings.GitAutoFetch, tab.settings.GitAutoFetchInterval = on, interval
		if p := tab.project; p != nil {
			if on {
				p.autoFetch.paused = false
				p.autoFetch.pausedRepoKey = ""
				tab.armAutoFetch(p)
			} else {
				tab.stopAutoFetch(p)
			}
		}
		tab.publishAutoFetchRepos()
		if tab.settingsWindow != nil {
			tab.settingsWindow.SetGitAutoFetchState(on, interval, tab.settings.GitAutoFetchDisabledRepos)
		}
	}
	a.saveSettings()
}

// setGitAutoFetchRepoEnabled enables or disables background auto-fetch for a single canonical
// repository key across every open project tab of the window.
func (a *App) setGitAutoFetchRepoEnabled(repoKey string, enabled bool) {
	repoKey = strings.TrimSpace(repoKey)
	if repoKey == "" {
		return
	}
	next := setAutoFetchDisabledRepo(a.settings.GitAutoFetchDisabledRepos, repoKey, !enabled)
	if slices.Equal(a.settings.GitAutoFetchDisabledRepos, next) {
		return
	}
	for _, tab := range a.everyTab() {
		tab.settings.GitAutoFetchDisabledRepos = slices.Clone(next)
		tab.syncAutoFetchDisabledSnapshot()
		if p := tab.project; p != nil {
			if !enabled {
				var abort context.CancelFunc
				p.autoFetch.mu.Lock()
				if p.autoFetch.activeKey == repoKey && p.autoFetch.activeCancel != nil {
					abort = p.autoFetch.activeCancel
				}
				p.autoFetch.mu.Unlock()
				if abort != nil {
					abort()
				}
				if p.autoFetch.paused && p.autoFetch.pausedRepoKey == repoKey {
					p.autoFetch.paused = false
					p.autoFetch.pausedRepoKey = ""
					p.autoFetch.failures = 0
					p.autoFetch.ended = time.Time{}
					if len(tab.autoFetchEnabledTargets(p)) > 0 {
						tab.armAutoFetch(p)
					} else {
						tab.stopAutoFetchTimer(p)
					}
				} else if p.git.loaded && len(tab.autoFetchEnabledTargets(p)) == 0 {
					tab.stopAutoFetchTimer(p)
				}
			} else if tab.projectHasAutoFetchRepoKey(p, repoKey) && tab.autoFetchOn(p) && p.autoFetch.cancel == nil && !p.autoFetch.paused {
				p.autoFetch.ended = time.Time{}
				tab.armAutoFetch(p)
			}
		}
		tab.publishAutoFetchRepos()
		if tab.settingsWindow != nil {
			tab.settingsWindow.SetGitAutoFetchState(tab.settings.GitAutoFetch, tab.settings.GitAutoFetchInterval, next)
		}
	}
	a.saveSettings()
}

// resetGitAutoFetchRepos clears every per-repository auto-fetch exclusion across open tabs.
func (a *App) resetGitAutoFetchRepos() {
	if len(a.settings.GitAutoFetchDisabledRepos) == 0 {
		return
	}
	prevDisabled := a.settings.GitAutoFetchDisabledRepos
	for _, tab := range a.everyTab() {
		tab.settings.GitAutoFetchDisabledRepos = nil
		tab.syncAutoFetchDisabledSnapshot()
		if p := tab.project; p != nil && tab.autoFetchOn(p) && p.autoFetch.cancel == nil && !p.autoFetch.paused && len(tab.autoFetchEnabledTargets(p)) > 0 {
			restored := slices.ContainsFunc(prevDisabled, func(key string) bool {
				return tab.projectHasAutoFetchRepoKey(p, key)
			})
			if restored || p.autoFetch.timer == nil {
				p.autoFetch.ended = time.Time{}
				tab.armAutoFetch(p)
			}
		}
		tab.publishAutoFetchRepos()
		if tab.settingsWindow != nil {
			tab.settingsWindow.SetGitAutoFetchState(tab.settings.GitAutoFetch, tab.settings.GitAutoFetchInterval, nil)
		}
	}
	a.saveSettings()
}

// loadAutoFetchChoices reads from Core the intervals the Git settings page offers and its
// default, once per window.
func (a *App) loadAutoFetchChoices() {
	kernel, ok := a.kernel.(autoFetchKernel)
	if !ok || len(a.autoFetchChoices.Choices) > 0 {
		return
	}
	a.background(nil, gitTimeout, func(ctx context.Context) func(*App) {
		plan, err := kernel.GitAutoFetchPlan(ctx, core.GitAutoFetchPlanRequest{})
		return func(a *App) {
			if err != nil {
				a.backgroundFailed("git_auto_fetch_plan", err)
				return
			}
			for _, tab := range a.everyTab() {
				tab.autoFetchChoices = plan
			}
		}
	})
}
