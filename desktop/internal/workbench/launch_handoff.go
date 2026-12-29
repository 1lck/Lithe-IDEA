package workbench

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/appearance"
	"github.com/1lck/Lithe-IDEA/desktop/internal/cli"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// A later start of Lithe on the same user data hands its launch to the copy already running
// (cmd/lithe), which Core asks for with planLaunch's handOff. The running copy brings its window
// forward and opens the start's folder or file there, the way Finder's Open With does, instead
// of a second process opening a second workbench on the same settings. A process Lithe starts
// itself for another window (launchClient) carries --new-window and keeps its own window.

// maxQueuedLaunches bounds the launches kept while no window takes them yet: a window opens
// within moments of its process, so more than this many is a sender stuck in a loop.
const maxQueuedLaunches = 16

// errLaunchesDropped is the failure of launches that came while no window could take them.
var errLaunchesDropped = errors.New("launches handed to this process were dropped")

// errLaunchNotHandedOff is the failure of arguments that are not a launch a start hands over.
var errLaunchNotHandedOff = errors.New("handed arguments are not a window launch")

// errNotLitheLink is the failure of a link event from the system that Core does not read as a
// lithe:// link.
var errNotLitheLink = errors.New("the system opened a link that is not a lithe link")

// LaunchInbox takes the launches later starts hand to this process. Viva's single-instance
// listener calls Receive on a goroutine of its own and answers the start once it returns, so
// Receive only queues; the window applies each launch on its own thread, in the order they came.
type LaunchInbox struct {
	mu      sync.Mutex
	deliver func([]string)
	queued  [][]string
	dropped int
	closed  bool
	release func()
}

// NewLaunchInbox makes an inbox that queues launches until the window opens.
func NewLaunchInbox() *LaunchInbox { return &LaunchInbox{} }

// Claimed gives the inbox the release of the claim it serves. The window releases it as soon as
// its loop ends, before the slower shutdown of its projects, so a start during that shutdown
// opens a window of its own instead of handing its launch to a process that is going away.
func (b *LaunchInbox) Claimed(release func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.release = release
}

// Receive takes the arguments of one later start.
func (b *LaunchInbox) Receive(args []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case b.deliver != nil:
		b.deliver(args)
	case b.closed || len(b.queued) == maxQueuedLaunches:
		b.dropped++
	default:
		b.queued = append(b.queued, args)
	}
}

// attach hands the queued launches, then every later one, to deliver. It reports how many were
// dropped while no window took them.
func (b *LaunchInbox) attach(deliver func([]string)) int {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return 0
	}
	for _, args := range b.queued {
		deliver(args)
	}
	b.queued, b.deliver = nil, deliver
	dropped := b.dropped
	b.dropped = 0
	return dropped
}

// close stops taking launches and releases the claim, so the next start opens a window of its
// own. It reports the launches that came after the window stopped taking them. The release
// waits for the listener's goroutine, which can be inside Receive, so it runs unlocked.
func (b *LaunchInbox) close() int {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	b.closed, b.deliver = true, nil
	release := b.release
	b.release = nil
	b.mu.Unlock()
	if release != nil {
		release()
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	dropped := b.dropped + len(b.queued)
	b.queued, b.dropped = nil, 0
	return dropped
}

// attachLaunches starts taking handed launches once the window exists. Each one is applied by
// the project tab shown when it arrives, which is where its notice is seen.
func (a *App) attachLaunches() {
	dropped := a.launches.attach(func(args []string) {
		a.post(func(a *App) { a.sessions.active.receiveLaunch(args) })
	})
	if dropped > 0 {
		a.backgroundFailed("launch_handoff", errLaunchesDropped)
	}
}

// closeLaunches releases the claim when the window loop ends.
func (a *App) closeLaunches() {
	if dropped := a.launches.close(); dropped > 0 {
		a.backgroundFailed("launch_handoff", errLaunchesDropped)
	}
}

// receiveLaunch applies one handed launch. Any process of this user can send arguments, so
// Core reads them again and the path is observed here once more, before anything opens.
func (a *App) receiveLaunch(args []string) {
	if cmd, nonce, ok := cli.ThemeSelection(args); ok {
		a.editTheme(appearance.Edit{Command: cmd}, nonce)
		return
	}
	a.performed("app.launch.handOff", surfaceLaunch)
	a.applyLaunch(args, false)
}

// receiveSystemLink applies a lithe:// link the system opened Lithe with (macOS). Any program
// can open a link, so Core reads it like a handed launch, and only a link is taken.
func (a *App) receiveSystemLink(url string) {
	a.performed("app.launch.link", surfaceLaunch)
	a.applyLaunch([]string{url}, true)
}

// applyLaunch plans args through Core and opens what they name: a folder or a file, or, for a
// lithe:// link, the plugin's marketplace listing, which never installs anything by itself.
// linkOnly refuses everything but a link.
func (a *App) applyLaunch(args []string, linkOnly bool) {
	a.window.Show()
	a.background(nil, kernelCallTimeout, func(ctx context.Context) func(*App) {
		plan, err := a.kernel.PlanCLILaunch(ctx, args)
		if err == nil && !plan.HandOff {
			err = errLaunchNotHandedOff
		}
		if err == nil && linkOnly && plan.Link == nil {
			err = errNotLitheLink
		}
		path, file := "", false
		if err == nil && plan.Link == nil {
			path, file, err = cli.Target(ctx, a.kernel, plan.Path)
		}
		return func(a *App) {
			if err != nil {
				a.operationFailed("launch_handoff", documentLogError(err))
				a.notifyError(a.text.Errors.OpenFailed(err.Error()))
				return
			}
			if plan.Link != nil {
				a.openLink(plan.Link)
				return
			}
			a.openLaunchTarget(path, file)
		}
	})
}

// openStartupLink shows the link this process was started with, once its window exists.
func (a *App) openStartupLink() {
	link := a.startupLink
	a.startupLink = nil
	if link != nil {
		a.performed("app.launch.link", surfaceLaunch)
		a.openLink(link)
	}
}

// openLink shows what a lithe:// link names. Core gives every link a kind; a plugin link opens
// the Marketplace on the plugin's listing in the community store.
func (a *App) openLink(link *core.CLILink) {
	if link.Kind == "plugin" {
		a.openMarketplacePlugin(surfaceLaunch, link.PluginID)
	}
}

// openLaunchTarget opens a resolved launch target in this window: a regular file in an
// editor-only tab, a folder as a project the way the start screen opens one. A folder already
// open is shown. An editor-only tab opens projects in another window, so while one is shown a
// project tab of the window takes the folder; a process started on a file has none, and the
// folder goes to another window. An empty path only brings the window forward.
func (a *App) openLaunchTarget(path string, file bool) {
	s := a.sessions
	if path == "" {
		return
	}
	if file {
		s.openDocumentTab(path)
		return
	}
	if open := s.showing(path); open != nil {
		s.activate(open)
		return
	}
	target := s.active
	if index := slices.IndexFunc(s.list, func(a *App) bool { return !a.documentOnly }); target.documentOnly && index >= 0 {
		target = s.list[index]
		s.activate(target)
	}
	target.openProject(path)
}
