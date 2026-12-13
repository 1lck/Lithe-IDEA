package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

func (a *App) toggleAgentHistoryArchive(p *project, h *agentHistory) {
	a.performed("agents.history.toggleArchive", surfaceButton)
	h.archived = !h.archived
	h.loaded = false
	h.popup = agentPopupNone
	a.loadAgentHistoryView(p, h)
}

func (a *App) canChangeHistory(p *project, session agents.RecordedSession) bool {
	h := &a.agentsView.history
	return p != nil && p == a.project && p.remote == nil && a.agentKernel != nil &&
		!h.mutating && h.removal == nil && slices.Contains(a.agentsView.readableAgents(), session.Agent)
}

func (a *App) archiveHistorySession(p *project, session agents.RecordedSession) {
	h := &a.agentsView.history
	if !a.canChangeHistory(p, session) {
		return
	}
	a.performed("agents.history.archive", surfaceButton)
	h.mutating = true
	client := a.agentKernel
	a.background(p, agentCallTimeout, func(ctx context.Context) func(*App) {
		err := client.Archive(ctx, session.Agent, session.SessionID, !session.Archived)
		return func(a *App) {
			a.agentsView.history.mutating = false
			if err != nil {
				a.operationFailed("agents_history_archive", err)
				a.notifyError(i18n.Shared(a.language(), "desktop.agents.history.archiveFailed"))
				return
			}
			a.reloadAgentHistoryViews(p)
		}
	})
}

// A confirmation belongs to the exact files the user reviewed, including their native identity.
type agentHistoryRemoval struct {
	session agents.RecordedSession
	files   []agents.SessionFile
	info    []os.FileInfo
}

var errHistoryChanged = errors.New("session files unavailable for trash")

func historyFileInfo(file agents.SessionFile) (os.FileInfo, error) {
	if !filepath.IsAbs(file.Path) || file.OtherSessions != 0 {
		return nil, errHistoryChanged
	}
	info, err := os.Lstat(file.Path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || uint64(info.Size()) != file.Size || info.ModTime().UnixMilli() != file.ModifiedMs {
		return nil, errHistoryChanged
	}
	if runtime.GOOS != "windows" {
		return info, nil
	}
	// On Windows SameFile can resolve an Lstat ID by path on first use,
	// after a replacement. Capture the ID from the handle before returning.
	f, err := os.Open(file.Path)
	if err != nil {
		return nil, err
	}
	opened, statErr := f.Stat()
	if err := errors.Join(statErr, f.Close()); err != nil {
		return nil, err
	}
	if !opened.Mode().IsRegular() || opened.Size() != info.Size() ||
		!opened.ModTime().Equal(info.ModTime()) || !os.SameFile(info, opened) {
		return nil, errHistoryChanged
	}
	return opened, nil
}

func inspectHistoryRemoval(ctx context.Context, client *agents.Client, session agents.RecordedSession) (*agentHistoryRemoval, error) {
	plan, err := client.Files(ctx, session.Agent, session.SessionID)
	if err != nil {
		return nil, err
	}
	if !plan.Trashable || len(plan.Files) == 0 || len(plan.Files) != session.FileCount {
		return nil, errHistoryChanged
	}
	r := &agentHistoryRemoval{session: session, files: plan.Files}
	matched := false
	for _, file := range plan.Files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		info, err := historyFileInfo(file)
		if err != nil {
			return nil, err
		}
		r.info = append(r.info, info)
		if file.Path == session.Path && file.Generation == session.Generation {
			matched = true
		}
	}
	if !matched {
		return nil, errHistoryChanged
	}
	return r, nil
}

func (a *App) historyRemovalFailed(err error, moved int) {
	// System trash diagnostics can contain full paths, even when returned as plain strings.
	a.operationFailed("agents_history_delete", errors.New("could not safely move session files to trash"))
	switch {
	case moved > 0:
		a.notifyError(i18n.Shared(a.language(), "desktop.agents.history.deletePartial"))
	case errors.Is(err, errHistoryChanged):
		a.notifyError(i18n.Shared(a.language(), "desktop.agents.history.deleteUnsafe"))
	default:
		a.notifyError(i18n.Shared(a.language(), "desktop.agents.history.deleteFailed"))
	}
}

func (a *App) prepareHistoryRemoval(p *project, source *agentHistory, session agents.RecordedSession) {
	h := &a.agentsView.history
	if !a.canChangeHistory(p, session) {
		return
	}
	a.performed("agents.history.reviewDelete", surfaceButton)
	if a.resumedConversation(session.PluginID, session.AgentID, session.SessionID) != nil {
		a.historyRemovalFailed(errHistoryChanged, 0)
		return
	}
	h.mutating = true
	client, generation := a.agentKernel, source.generation
	a.background(p, agentCallTimeout, func(ctx context.Context) func(*App) {
		r, err := inspectHistoryRemoval(ctx, client, session)
		return func(a *App) {
			h := &a.agentsView.history
			h.mutating = false
			if err != nil {
				a.historyRemovalFailed(err, 0)
				return
			}
			if a.historyViewCurrent(source, generation) && a.canChangeHistory(p, session) {
				h.removal = r
			}
		}
	})
}

func (r *agentHistoryRemoval) trash(ctx context.Context, client *agents.Client, move func(context.Context, string) error) (int, error) {
	current, err := inspectHistoryRemoval(ctx, client, r.session)
	if err != nil {
		return 0, err
	}
	if !slices.Equal(r.files, current.files) || len(r.info) != len(current.info) {
		return 0, errHistoryChanged
	}
	// Check the entire set before touching any file. Check again immediately before each move
	// because a system trash interaction can take time.
	for i, info := range current.info {
		if !os.SameFile(info, r.info[i]) || !info.ModTime().Equal(r.info[i].ModTime()) {
			return 0, errHistoryChanged
		}
	}
	for i, file := range current.files {
		if err := ctx.Err(); err != nil {
			return i, err
		}
		info, err := historyFileInfo(file)
		if err != nil {
			return i, err
		}
		if !os.SameFile(info, r.info[i]) || !info.ModTime().Equal(r.info[i].ModTime()) {
			return i, errHistoryChanged
		}
		if err := move(ctx, file.Path); err != nil {
			return i, err
		}
	}
	return len(current.files), nil
}

func (a *App) confirmHistoryRemoval(p *project) {
	h := &a.agentsView.history
	r := h.removal
	h.removal = nil
	if r == nil || !a.canChangeHistory(p, r.session) {
		return
	}
	a.performed("agents.history.delete", surfaceButton)
	s := r.session
	if a.resumedConversation(s.PluginID, s.AgentID, s.SessionID) != nil {
		a.historyRemovalFailed(errHistoryChanged, 0)
		return
	}
	h.mutating = true
	client, service := a.agentKernel, a.plugins
	a.background(p, agentSyncTimeout, func(ctx context.Context) func(*App) {
		moved, err := r.trash(ctx, client, moveToTrashContext)
		var syncErr error
		if moved > 0 {
			if service != nil {
				syncErr = service.EnsureAgentBackend(ctx, s.PluginID, s.AgentID)
			}
			if syncErr == nil {
				_, syncErr = client.Sync(ctx, s.PluginID, s.AgentID)
			}
		}
		return func(a *App) {
			h := &a.agentsView.history
			h.mutating = false
			if err != nil {
				a.historyRemovalFailed(err, moved)
			}
			if moved == 0 {
				return
			}
			if syncErr != nil {
				a.backgroundFailed("agents_history_sync", syncErr)
				a.notifyError(i18n.Shared(a.language(), "desktop.agents.history.deleteRefreshFailed"))
			}
			drop := func(key agentPreviewKey) bool { return key.agent == s.Agent }
			h.previews.forget(drop)
			for _, c := range a.agentsView.conversations {
				if c.historyPanel != nil {
					c.historyPanel.previews.forget(drop)
				}
			}
			if record := h.record; record != nil && record.agent == s.Agent && record.sessionID == s.SessionID {
				a.closeRecord()
			}
			a.reloadAgentHistoryViews(p)
		}
	})
}
