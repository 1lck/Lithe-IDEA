package workbench

import (
	"context"
	"errors"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// This file is the background fetch of the Git settings page (matrix id git-branches-remotes):
// while the switch is on, every repository of an open project is fetched on Core's schedule
// (git.autoFetchPlan), without asking for credentials and without the status line. The window
// keeps only the clock: when the last attempt ended, how many failed in a row, and whether one
// needed credentials. Core turns those into the interval, the backoff and the pause.
//
// A fetch never runs while the window is in the background: one that comes due then waits for
// the window to be activated. A fetch the user starts cancels the one in flight, and one that
// succeeds lifts the pause an authentication failure put the background fetch in.

// autoFetchKernel is the part of a kernel that plans the background fetch.
type autoFetchKernel interface {
	GitAutoFetchPlan(ctx context.Context, request core.GitAutoFetchPlanRequest) (core.GitAutoFetchPlan, error)
}

// autoFetchFirstElapsed is the elapsed time a project that has not tried yet asks Core with, so
// its first fetch is due at once.
const autoFetchFirstElapsed = 1 << 30

// autoFetchNotReady is how long a due fetch waits for the project's repositories to be read.
const autoFetchNotReady = 10 * time.Second

// autoFetchState is the background fetch of one project.
type autoFetchState struct {
	// gen counts every arm and stop; a plan for an older one is dropped.
	gen uint64
	// timer is the armed wait for the next fetch.
	timer *time.Timer
	// deferred is set when the fetch came due while the window was in the background.
	deferred bool
	// cancel stops the fetch in flight; nil when none runs.
	cancel context.CancelFunc
	// ended is when the last attempt ended, zero before the first.
	ended time.Time
	// failures counts the attempts that failed in a row.
	failures int
	// paused is set once an attempt needed credentials, until a fetch the user started works.
	paused bool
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
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		plan, err := kernel.GitAutoFetchPlan(ctx, request)
		return func(a *App) {
			if p.autoFetch.gen != gen {
				return
			}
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
	if len(repos) == 0 || p.log.sync.busy {
		f.ended = time.Now()
		a.armAutoFetch(p)
		return
	}
	a.runAutoFetch(p, repos)
}

// resumeAutoFetch runs the background fetch that came due while the window was in the
// background. The window calls it when it is activated.
func (a *App) resumeAutoFetch() {
	if p := a.project; p != nil && p.autoFetch.deferred {
		p.autoFetch.deferred = false
		a.autoFetchDue(p)
	}
}

// runAutoFetch fetches every remote of each of repos with Core's defaults. Git never asks for
// credentials here: an authentication failure pauses the background fetch and says so once.
// Other failures are logged and make Core wait longer before the next attempt.
func (a *App) runAutoFetch(p *project, repos []workspaceRepository) {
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
			failed     []workspaceSyncFailure
			authFailed error
			cancelled  bool
			succeeded  int
		)
		for _, repo := range repos {
			repoCtx, repoCancel := context.WithTimeout(ctx, syncTimeout)
			err := kernel.GitFetch(repoCtx, repo.root, nil)
			repoCancel()
			switch {
			case err == nil:
				succeeded++
			case errors.Is(err, context.Canceled):
				cancelled = true
			case core.IsAuthenticationFailure(err):
				authFailed = err
			default:
				failed = append(failed, workspaceSyncFailure{name: repo.name, err: err})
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
				// A sync the user started, or the switch turned off, took over.
				a.armAutoFetch(p)
				return
			}
			f.ended = time.Now()
			switch {
			case authFailed != nil:
				f.failures++
				f.paused = true
				a.backgroundFailed("git_auto_fetch", authFailed)
				a.notifyInfo(i18n.Shared(a.language(), "desktop.git.autoFetch.paused"))
			case len(failed) > 0:
				f.failures++
				a.backgroundFailed("git_auto_fetch", joinWorkspaceSyncErrors(failed))
			default:
				f.failures = 0
			}
			if succeeded > 0 {
				// Some references may have moved: the status and the open log follow them.
				a.commonWritten(p)
			}
			a.armAutoFetch(p)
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
		f.paused, f.failures = false, 0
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
				tab.armAutoFetch(p)
			} else {
				tab.stopAutoFetch(p)
			}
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
