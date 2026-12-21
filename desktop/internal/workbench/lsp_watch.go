package workbench

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginlsp"
	"github.com/1lck/Lithe-IDEA/desktop/internal/winpath"
	"github.com/vivaui/viva/app"
)

const (
	// lspWorkspaceFilesTimeout bounds filtering, stat classification, and Core
	// forwarding for one watched-file batch.
	lspWorkspaceFilesTimeout = 15 * time.Second
	// lspWorkspaceWatchPendingCap bounds queued relative paths while a watched-file
	// batch is already in flight.
	lspWorkspaceWatchPendingCap = 512
)

// lspWorkspaceWatch tracks the workbench's shared-watch subscription for active
// language servers of one project. All fields belong to the window thread.
type lspWorkspaceWatch struct {
	watchAttached      bool
	watchReady         bool
	watchErrorReported bool
	overflowReported   bool
	generation         uint64
	running            bool
	pending            []string
}

type lspWatchTarget struct {
	pluginID string
	server   *pluginServer
	openDocs []string
}

type lspWatchNotifyFailure struct {
	err error
}

func (a *App) hasProjectPluginServers(p *project) bool {
	if p == nil || p.remote != nil || p.standalone {
		return false
	}
	a.pluginServerMu.Lock()
	defer a.pluginServerMu.Unlock()
	for _, server := range a.pluginServers {
		if server != nil && server.project == p && server.session != nil && server.session.Documents != nil {
			return true
		}
	}
	return false
}

// syncLSPWorkspaceWatch attaches the project's shared native filesystem watch
// whenever a local project has at least one active language server, and releases
// it once the last server exits or stops.
func (a *App) syncLSPWorkspaceWatch(p *project) {
	if p == nil || p.remote != nil || p.standalone || !a.hasProjectPluginServers(p) {
		a.detachLSPWorkspaceWatch(p)
		return
	}
	p.lspWatch.watchAttached = true
	soleWatchConsumer := !p.search.watchAttached && !p.everywhere.watchAttached && !p.tree.recursiveWatch && !p.build.watchAttached
	if soleWatchConsumer && p.search.watch != nil && p.search.watchReady && !p.search.watchAvailable {
		p.search.watch.close()
		p.search.watch = nil
		p.search.watchReady, p.search.watchAvailable = false, false
	}
	if p.search.watch == nil {
		p.lspWatch.watchReady = false
		a.startProjectSearchWatch(p)
	} else {
		p.lspWatch.watchReady = p.search.watchReady && p.search.watchAvailable
	}
}

func (a *App) detachLSPWorkspaceWatch(p *project) {
	if p == nil {
		return
	}
	p.lspWatch.generation++
	p.lspWatch.watchAttached = false
	p.lspWatch.watchReady = false
	p.lspWatch.watchErrorReported = false
	p.lspWatch.overflowReported = false
	p.lspWatch.running = false
	p.lspWatch.pending = nil
	a.releaseSharedWatchIfUnused(p)
}

func (a *App) applyLSPWorkspaceWatch(p *project, ready, available bool, err error, changes app.DirectoryChanges) {
	if p == nil || !p.lspWatch.watchAttached {
		return
	}
	if ready && err != nil {
		p.lspWatch.watchReady = false
		if !p.search.watchAttached && !p.everywhere.watchAttached && !p.tree.recursiveWatch && !p.build.watchAttached {
			if !p.lspWatch.watchErrorReported {
				p.lspWatch.watchErrorReported = true
				a.backgroundFailed("lsp_workspace_watch", err)
			}
			if p.search.watch != nil {
				p.search.watch.close()
				p.search.watch = nil
				p.search.watchReady, p.search.watchAvailable = false, false
			}
		}
		return
	}
	if changes.Resync {
		p.lspWatch.watchReady = false
		return
	}
	if ready && available {
		p.lspWatch.watchReady = true
		p.lspWatch.watchErrorReported = false
	}
	if len(changes.Names) > 0 {
		a.enqueueLSPWorkspaceWatchPaths(p, changes.Names)
	}
}

func (a *App) enqueueLSPWorkspaceWatchPaths(p *project, rawNames []string) {
	if p == nil || p.remote != nil || p.standalone || !p.lspWatch.watchAttached || len(rawNames) == 0 {
		return
	}
	seen := make(map[string]struct{}, len(p.lspWatch.pending)+len(rawNames))
	for _, existing := range p.lspWatch.pending {
		seen[existing] = struct{}{}
	}
	truncated := false
	for _, raw := range rawNames {
		rel := normalizeWatchRelPath(raw)
		if rel == "" {
			continue
		}
		if _, dup := seen[rel]; dup {
			continue
		}
		if len(p.lspWatch.pending) >= lspWorkspaceWatchPendingCap {
			truncated = true
			break
		}
		seen[rel] = struct{}{}
		p.lspWatch.pending = append(p.lspWatch.pending, rel)
	}
	if truncated && !p.lspWatch.overflowReported {
		p.lspWatch.overflowReported = true
		a.backgroundFailed("lsp_workspace_watch_overflow", errWatchEventLimit)
	}
	a.flushLSPWorkspaceWatch(p)
}

func (a *App) snapshotLSPWatchTargets(p *project) []lspWatchTarget {
	a.pluginServerMu.Lock()
	targets := make([]lspWatchTarget, 0, len(a.pluginServers))
	for pluginID, server := range a.pluginServers {
		if server == nil || server.project != p || server.session == nil || server.session.Documents == nil {
			continue
		}
		targets = append(targets, lspWatchTarget{pluginID: pluginID, server: server})
	}
	a.pluginServerMu.Unlock()
	if len(targets) == 0 {
		return nil
	}
	slices.SortFunc(targets, func(x, y lspWatchTarget) int {
		switch {
		case x.pluginID < y.pluginID:
			return -1
		case x.pluginID > y.pluginID:
			return 1
		default:
			return 0
		}
	})
	for i := range targets {
		pluginID := targets[i].pluginID
		for _, d := range p.docs.list {
			if d == nil || d.virtual || d.scratch || d.path == "" {
				continue
			}
			if d.sync.pluginID == pluginID && (d.sync.opened || d.sync.running) {
				targets[i].openDocs = append(targets[i].openDocs, filepath.Clean(d.path))
			}
		}
	}
	return targets
}

func (a *App) flushLSPWorkspaceWatch(p *project) {
	if a.project != p || p == nil || p.remote != nil || p.standalone || p.lspWatch.running || len(p.lspWatch.pending) == 0 {
		return
	}
	targets := a.snapshotLSPWatchTargets(p)
	if len(targets) == 0 {
		p.lspWatch.pending = nil
		p.lspWatch.overflowReported = false
		return
	}
	batch := p.lspWatch.pending
	p.lspWatch.pending = nil
	p.lspWatch.running = true
	gen := p.lspWatch.generation
	root := p.root
	kernel := a.kernel
	a.background(p, lspWorkspaceFilesTimeout, func(ctx context.Context) func(*App) {
		filterErr, statErr, notifyFailures := a.dispatchLSPWorkspaceFilesChanged(ctx, kernel, root, batch, targets)
		return func(a *App) {
			if a.project != p || p.lspWatch.generation != gen {
				return
			}
			p.lspWatch.running = false
			if filterErr != nil {
				a.backgroundFailed("lsp_workspace_watch_filter", filterErr)
			}
			if statErr != nil {
				a.backgroundFailed("lsp_workspace_watch_stat", documentLogError(statErr))
			}
			for _, failure := range notifyFailures {
				a.backgroundFailed("lsp_workspace_files_changed", failure.err)
			}
			if len(p.lspWatch.pending) > 0 {
				a.flushLSPWorkspaceWatch(p)
			} else {
				p.lspWatch.overflowReported = false
			}
		}
	})
}

func (a *App) dispatchLSPWorkspaceFilesChanged(
	ctx context.Context,
	kernel Kernel,
	root string,
	batch []string,
	targets []lspWatchTarget,
) (filterErr error, statErr error, notifyFailures []lspWatchNotifyFailure) {
	if kernel == nil {
		return errors.ErrUnsupported, nil, nil
	}
	filtered, err := kernel.FilterWorkspaceChanges(ctx, batch)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			// log-exempt: 用户取消：工作区或监听请求已取消，不再转发文件变化。
			return nil, nil, nil
		}
		return err, nil, nil
	}
	changes := make([]core.PluginWorkspaceFileChange, 0, len(filtered))
	for _, rel := range filtered {
		if ctx.Err() != nil {
			if errors.Is(ctx.Err(), context.Canceled) {
				// log-exempt: 用户取消：工作区或监听请求已取消，停止分类剩余路径。
				return nil, statErr, nil
			}
			return nil, statErr, []lspWatchNotifyFailure{{err: ctx.Err()}}
		}
		full := filepath.Clean(filepath.Join(root, filepath.FromSlash(rel)))
		info, lstatErr := os.Lstat(full)
		if lstatErr != nil {
			if errors.Is(lstatErr, fs.ErrNotExist) {
				// log-exempt: 预期的缺失：监听路径在分类时已从磁盘删除，按 LSP deleted 事件转发。
				changes = append(changes, core.PluginWorkspaceFileChange{
					Path: full,
					Kind: core.PluginWorkspaceFileDeleted,
				})
				continue
			}
			if statErr == nil {
				statErr = lstatErr
			}
			continue
		}
		if info.IsDir() {
			continue
		}
		changes = append(changes, core.PluginWorkspaceFileChange{
			Path: full,
			Kind: core.PluginWorkspaceFileChanged,
		})
	}
	if len(changes) == 0 {
		return nil, statErr, nil
	}
	for _, target := range targets {
		if ctx.Err() != nil {
			if errors.Is(ctx.Err(), context.Canceled) {
				// log-exempt: 用户取消：工作区或监听请求已取消，停止向剩余语言服务器转发。
				return nil, statErr, notifyFailures
			}
			notifyFailures = append(notifyFailures, lspWatchNotifyFailure{err: ctx.Err()})
			return nil, statErr, notifyFailures
		}
		if !a.isCurrentPluginServer(target.pluginID, target.server) {
			continue
		}
		perServer := filterChangesForOpenDocs(changes, target.openDocs)
		if len(perServer) == 0 {
			continue
		}
		if notifyErr := target.server.session.Documents.WorkspaceFilesChanged(ctx, perServer); notifyErr != nil {
			if errors.Is(notifyErr, context.Canceled) {
				// log-exempt: 用户取消：工作区或监听请求已取消，不再记录该取消错误。
				continue
			}
			if !a.isCurrentPluginServer(target.pluginID, target.server) && isExpectedStoppedLSPSessionError(notifyErr) {
				// log-exempt: 预期的缺失：通知在途期间语言服务器已被停止或替换，不再记录该失效会话的拒绝错误。
				continue
			}
			notifyFailures = append(notifyFailures, lspWatchNotifyFailure{err: notifyErr})
		}
	}
	return nil, statErr, notifyFailures
}

func filterChangesForOpenDocs(changes []core.PluginWorkspaceFileChange, openDocs []string) []core.PluginWorkspaceFileChange {
	if len(openDocs) == 0 {
		return changes
	}
	filtered := make([]core.PluginWorkspaceFileChange, 0, len(changes))
	for _, change := range changes {
		owned := false
		for _, openPath := range openDocs {
			if winpath.Equal(change.Path, openPath) {
				owned = true
				break
			}
		}
		if !owned {
			filtered = append(filtered, change)
		}
	}
	return filtered
}

func isExpectedStoppedLSPSessionError(err error) bool {
	if errors.Is(err, pluginlsp.ErrNoSession) {
		return true
	}
	var coreErr *core.Error
	return errors.As(err, &coreErr) && (coreErr.Code == core.CodeInvalidRequest || coreErr.Code == core.CodeConnectionClosed)
}
