package workbench

import (
	"context"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/filelock"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

const (
	workspaceSessionFile     = "workspace-session.json"
	workspaceSessionLockFile = workspaceSessionFile + ".lock"
	workspaceSessionTimeout  = 5 * time.Second
)

// workspaceSessionWriter coalesces window workspace-session updates and writes
// them sequentially through a single background worker with an OS file lock.
type workspaceSessionWriter struct {
	mu         sync.Mutex
	pending    *core.WorkspaceSession
	running    bool
	idle       chan struct{}
	lastQueued *core.WorkspaceSession
}

func cloneWorkspaceSession(session core.WorkspaceSession) core.WorkspaceSession {
	return core.WorkspaceSession{
		Projects: slices.Clone(session.Projects),
		Active:   session.Active,
	}
}

func workspaceSessionEqual(a, b core.WorkspaceSession) bool {
	return a.Active == b.Active && slices.Equal(a.Projects, b.Projects)
}

func (w *workspaceSessionWriter) noteObserved(session core.WorkspaceSession) {
	w.mu.Lock()
	defer w.mu.Unlock()
	observed := cloneWorkspaceSession(session)
	w.lastQueued = &observed
}

func (w *workspaceSessionWriter) enqueue(a *App, snapshot core.WorkspaceSession) {
	if a == nil || a.store == nil || a.kernel == nil {
		return
	}
	w.mu.Lock()
	if w.lastQueued == nil && len(snapshot.Projects) == 0 {
		w.mu.Unlock()
		return
	}
	if w.lastQueued != nil && workspaceSessionEqual(*w.lastQueued, snapshot) {
		w.mu.Unlock()
		return
	}
	cloned := cloneWorkspaceSession(snapshot)
	queuedCopy := cloneWorkspaceSession(snapshot)
	w.pending = &cloned
	w.lastQueued = &queuedCopy
	start := !w.running
	if start {
		w.running = true
		w.idle = make(chan struct{})
	}
	w.mu.Unlock()
	if !start {
		return
	}
	prefs, kernel := a.store, a.kernel
	a.background(nil, 0, func(context.Context) func(*App) {
		w.writeLoop(a, prefs, kernel)
		return nil
	})
}

func (w *workspaceSessionWriter) writeLoop(a *App, prefs *store.Store, kernel Kernel) {
	for {
		w.mu.Lock()
		next := w.pending
		if next == nil {
			w.running = false
			if w.idle != nil {
				close(w.idle)
				w.idle = nil
			}
			w.mu.Unlock()
			return
		}
		w.pending = nil
		w.mu.Unlock()

		ctx, cancel := context.WithTimeout(context.Background(), workspaceSessionTimeout)
		err := persistWorkspaceSession(ctx, prefs, kernel, *next)
		cancel()
		if err != nil {
			a.backgroundFailedIn(context.Background(), "workspace_session_save", documentLogError(err))
		}
	}
}

func persistWorkspaceSession(ctx context.Context, prefs *store.Store, kernel Kernel, session core.WorkspaceSession) error {
	normalized, err := kernel.NormalizeWorkspaceSession(ctx, session)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(prefs.Dir(), 0o700); err != nil {
		return err
	}
	release, err := filelock.Acquire(ctx, prefs.Path(workspaceSessionLockFile))
	if err != nil {
		return err
	}
	saveErr := prefs.Save(workspaceSessionFile, normalized)
	if releaseErr := release(); releaseErr != nil && saveErr == nil {
		saveErr = releaseErr
	}
	return saveErr
}

func (w *workspaceSessionWriter) idleChan() <-chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.idle
}

func (w *workspaceSessionWriter) flush(a *App, timeout time.Duration, done func()) {
	idle := w.idleChan()
	if idle == nil {
		done()
		return
	}
	if timeout <= 0 {
		a.backgroundFailed("workspace_session_save", context.DeadlineExceeded)
		done()
		return
	}
	deadline := time.Now().Add(timeout)
	a.background(nil, timeout, func(ctx context.Context) func(*App) {
		select {
		case <-idle:
			return func(a *App) {
				w.flush(a, time.Until(deadline), done)
			}
		case <-ctx.Done():
			return func(a *App) {
				a.backgroundFailed("workspace_session_save", ctx.Err())
				done()
			}
		}
	})
}

func (s *windowSessions) captureWorkspaceSession() core.WorkspaceSession {
	if s == nil {
		return core.WorkspaceSession{}
	}
	var projects []string
	var active string
	for _, tab := range s.list {
		var root string
		switch {
		case tab.project != nil:
			if !tab.project.standalone && tab.project.remote == nil {
				root = tab.project.root
			}
		case tab.openingRoot != "":
			root = tab.openingRoot
		}
		if root == "" {
			continue
		}
		projects = append(projects, root)
		if tab == s.active {
			active = root
		}
	}
	return core.WorkspaceSession{Projects: projects, Active: active}
}

func (s *windowSessions) saveWorkspaceSession() {
	if s == nil || len(s.list) == 0 || s.closing || s.documentOnly || s.newWindow {
		return
	}
	s.workspaceSession.enqueue(s.list[0], s.captureWorkspaceSession())
}

func (a *App) restoreWorkspaceSession() {
	if a.store == nil || a.kernel == nil || a.documentOnly || a.newWindow || a.startupPath != "" || a.startupFile != "" {
		return
	}
	prefs, kernel := a.store, a.kernel
	a.background(nil, workspaceSessionTimeout, func(ctx context.Context) func(*App) {
		var saved core.WorkspaceSession
		found, err := prefs.Load(workspaceSessionFile, &saved)
		if err != nil {
			return func(a *App) {
				a.backgroundFailed("workspace_session_load", documentLogError(err))
			}
		}
		if !found {
			return nil
		}
		unread := prefs.Unread(workspaceSessionFile)
		existing := make([]string, 0, len(saved.Projects))
		seen := make(map[string]bool, len(saved.Projects))
		for _, path := range saved.Projects {
			if path == "" || seen[path] {
				continue
			}
			seen[path] = true
			if info, statErr := os.Stat(path); statErr == nil && info.IsDir() {
				existing = append(existing, path)
			}
		}
		plan, planErr := kernel.PlanWorkspaceSessionRestore(ctx, core.WorkspaceSessionRestoreRequest{
			Saved:            saved,
			ExistingProjects: existing,
		})
		return func(a *App) {
			if unread != nil {
				a.backgroundFailed("workspace_session_load", documentLogError(unread))
			}
			if planErr != nil {
				a.backgroundFailed("workspace_session_load", documentLogError(planErr))
				return
			}
			if a.sessions == nil || a.sessions.closing || len(a.sessions.list) > 1 || a.project != nil || a.openingRoot != "" {
				return
			}
			if !plan.Restore || len(plan.Projects) == 0 {
				return
			}
			a.sessions.restoreProjects(plan.Projects, plan.Active)
		}
	})
}

func (s *windowSessions) restoreProjects(projects []string, active string) {
	if s == nil || len(projects) == 0 || len(s.list) == 0 {
		return
	}
	s.workspaceSession.noteObserved(core.WorkspaceSession{Projects: projects, Active: active})
	tabs := make([]*App, len(projects))
	tabs[0] = s.list[0]
	for i := 1; i < len(projects); i++ {
		tab := New(s.options)
		s.list = append(s.list, tab)
		s.initAutoFetchChoices(tab)
		s.initBranchProtectionDefaults(tab)
		tab.reloadPluginLanguages()
		tabs[i] = tab
	}
	activeIdx := 0
	if active != "" {
		for i, path := range projects {
			if sameProjectRoot(path, active) {
				activeIdx = i
				break
			}
		}
	}
	// Pre-populate openingRoot on every tab before starting any open so that
	// whichever tab finishes first preserves the complete tab list on save.
	for i, path := range projects {
		tabs[i].openingRoot = path
	}
	s.restoreActive = tabs[activeIdx]
	s.activate(tabs[activeIdx])
	tabs[activeIdx].takeNotifications(tabs[0])
	for i, path := range projects {
		tabs[i].openProjectHere(path)
	}
}

// settleRestoredFocus ensures that during multi-tab restore any background tab waiting on a
// workspace trust prompt is brought forward so the user can answer it, and returns focus to
// the restored active tab once all pending opens finish.
func (s *windowSessions) settleRestoredFocus() {
	if s == nil || s.closing {
		return
	}
	if s.active != nil && len(s.active.prompts.queue) > 0 {
		return
	}
	for _, tab := range s.list {
		if tab.project == nil && len(tab.prompts.queue) > 0 {
			s.activate(tab)
			return
		}
	}
	if s.restoreActive == nil {
		return
	}
	for _, tab := range s.list {
		if tab.openingRoot != "" {
			return
		}
	}
	target := s.restoreActive
	s.restoreActive = nil
	for _, tab := range s.list {
		if tab == target {
			s.activate(target)
			return
		}
	}
}
