package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/actionicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// vcsGutterOwner identifies the plugin VCS working copy and root-relative path whose base
// revision backs a document's editor gutter markers.
type vcsGutterOwner struct {
	vcs    string
	rootID string
	rel    string
}

func (s *vcsState) hasNonGitScope() bool {
	if len(s.detection.Ambiguous) > 0 {
		return true
	}
	for _, root := range s.detection.Roots {
		if root.Vcs != "git" {
			return true
		}
	}
	return false
}

func (s *vcsState) hasLiveSession(window *vcsWindow) bool {
	return s.sessions != nil && window != nil && s.sessions.live(window.PluginID+"\x00"+window.Vcs) != nil
}

// refreshVcsRoutedGutter resolves document ownership through Core vcs.ownerOf before computing
// gutter markers, routing Git roots to GitDiff, plugin VCS roots to VcsBaseContent + CompareTexts,
// and leaving unmapped ambiguous directories without markers.
func (a *App) refreshVcsRoutedGutter(p *project, d *document, trustCachedStatus bool) {
	d.gutter.cancelPending()
	ownerKernel, ok := a.kernel.(vcsOwnerKernel)
	if !ok {
		a.refreshGitRepositoryGutter(p, d, trustCachedStatus)
		return
	}

	gen := d.gutter.gen
	vcsGen := p.vcs.generation
	workspaceRoot := p.root
	documentPath := d.path
	detectedRoots := slices.Clone(p.vcs.detection.Roots)
	roots := make([]string, 0, len(detectedRoots))
	for _, root := range detectedRoots {
		roots = append(roots, root.ID)
	}
	ambiguous := make([]string, 0, len(p.vcs.detection.Ambiguous))
	for _, directory := range p.vcs.detection.Ambiguous {
		ambiguous = append(ambiguous, directory.ID)
	}

	stillCurrent := func(a *App) bool {
		return d.gutter.gen == gen &&
			p.docs.find(d.id) == d &&
			a.gitGutterEnabled() &&
			p.vcs.generation == vcsGen &&
			p.remote == nil &&
			!p.safeMode()
	}

	d.gutter.cancel = a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		wsPath, canonicalDoc, inside, err := vcsWorkspaceRelativePath(workspaceRoot, documentPath)
		if err != nil {
			// log-exempt: 用户取消：新的边栏刷新、关闭文档或离开工作区取消了归属查询。
			if !errors.Is(ctx.Err(), context.Canceled) {
				a.backgroundFailedIn(ctx, "vcs_owner_of", documentLogError(err))
			}
			return func(a *App) {
				if d.gutter.gen == gen && p.docs.find(d.id) == d {
					d.gutter.cancel = nil
				}
			}
		}
		if !inside {
			return func(a *App) {
				if !stillCurrent(a) {
					return
				}
				d.gutter.cancel = nil
				a.refreshGitRepositoryGutter(p, d, trustCachedStatus)
			}
		}

		owners, err := ownerKernel.VcsOwnerOf(ctx, roots, ambiguous, []string{wsPath})
		if err != nil {
			// log-exempt: 用户取消：新的边栏刷新或关闭文档取消了归属查询。
			if !errors.Is(err, context.Canceled) && !errors.Is(ctx.Err(), context.Canceled) {
				a.backgroundFailedIn(ctx, "vcs_owner_of", documentLogError(err))
			}
			return func(a *App) {
				if d.gutter.gen == gen && p.docs.find(d.id) == d {
					d.gutter.cancel = nil
				}
			}
		}
		if len(owners) != 1 || owners[0].Root == nil {
			inAmbiguous := false
			if len(ambiguous) > 0 {
				ambigOwners, ambigErr := ownerKernel.VcsOwnerOf(ctx, ambiguous, nil, []string{wsPath})
				if ambigErr != nil {
					// log-exempt: 用户取消：新的边栏刷新或关闭文档取消了歧义目录查询。
					if !errors.Is(ambigErr, context.Canceled) && !errors.Is(ctx.Err(), context.Canceled) {
						a.backgroundFailedIn(ctx, "vcs_owner_of", documentLogError(ambigErr))
					}
					return func(a *App) {
						if d.gutter.gen == gen && p.docs.find(d.id) == d {
							d.gutter.cancel = nil
						}
					}
				}
				inAmbiguous = len(ambigOwners) != 1 || ambigOwners[0].Root != nil
			}
			return func(a *App) {
				if !stillCurrent(a) {
					return
				}
				d.gutter.cancel = nil
				if inAmbiguous {
					a.clearDocumentGutter(d)
					return
				}
				a.refreshGitRepositoryGutter(p, d, trustCachedStatus)
			}
		}

		index := slices.IndexFunc(detectedRoots, func(r core.VcsRoot) bool {
			return r.ID == *owners[0].Root
		})
		if index < 0 {
			return func(a *App) {
				if !stillCurrent(a) {
					return
				}
				d.gutter.cancel = nil
				a.clearDocumentGutter(d)
			}
		}
		root := detectedRoots[index]
		if root.Vcs == "git" {
			return func(a *App) {
				if !stillCurrent(a) {
					return
				}
				d.gutter.cancel = nil
				a.refreshGitRepositoryGutter(p, d, trustCachedStatus)
			}
		}

		rel, relOK, err := vcsRootRelativePath(root.Path, documentPath, canonicalDoc)
		if err != nil {
			// log-exempt: 用户取消：新的边栏刷新或关闭文档取消了工作副本路径解析。
			if !errors.Is(ctx.Err(), context.Canceled) {
				a.backgroundFailedIn(ctx, "vcs_owner_of", documentLogError(err))
			}
			return func(a *App) {
				if d.gutter.gen == gen && p.docs.find(d.id) == d {
					d.gutter.cancel = nil
				}
			}
		}
		return func(a *App) {
			if !stillCurrent(a) {
				return
			}
			d.gutter.cancel = nil
			if !relOK || rel == "" {
				a.clearDocumentGutter(d)
				return
			}
			a.refreshVcsDocumentGutter(p, d, root, rel, vcsGen, trustCachedStatus)
		}
	})
}

// refreshVcsDocumentGutter updates editor gutter markers for a document owned by a plugin VCS
// root without pre-starting the provider session before status or an existing live session exists.
func (a *App) refreshVcsDocumentGutter(p *project, d *document, root core.VcsRoot, rel string, vcsGen uint64, trustCachedStatus bool) {
	windowID, window, detectedRoot, ok := p.vcs.windowForVcs(a.vcsWindowsShown(), root.Vcs, root.ID)
	if !ok {
		a.clearDocumentGutter(d)
		return
	}
	t := p.vcsTargetOfRoot(windowID, window, detectedRoot)
	if t.state.status == nil && !p.vcs.hasLiveSession(window) {
		// Never start a provider process solely because a file opened; wait until the user
		// loads status or starts the provider session.
		a.clearDocumentGutter(d)
		return
	}
	kernel, ok := a.vcsKernel()
	if !ok {
		a.clearDocumentGutter(d)
		return
	}

	var ch *core.VcsChange
	truncated := true
	if t.state.status != nil {
		truncated = t.state.status.Truncated
		ch = t.state.change(rel)
	}
	owner := vcsGutterOwner{vcs: detectedRoot.Vcs, rootID: detectedRoot.ID, rel: rel}
	if ch != nil && ch.Status == "ignored" {
		a.applyDocumentGutterHunks(d, &owner, nil)
		return
	}
	if t.state.status != nil && !truncated && ch == nil && trustCachedStatus && !d.dirty() {
		a.applyDocumentGutterHunks(d, &owner, nil)
		return
	}

	unversioned := ch != nil && ch.Status == "unversioned"
	d.gutter.cancelPending()
	gen := d.gutter.gen
	call := p.vcs.call(window, detectedRoot, core.VcsBaseContent, map[string]any{"path": rel}, vcsReadTimeout)
	sessions := p.vcs.runtime()
	diskPath := filepath.Join(detectedRoot.Path, filepath.FromSlash(rel))

	d.gutter.cancel = a.background(p, vcsReadTimeout, func(ctx context.Context) func(*App) {
		var (
			hunks        []gitHunk
			capabilities map[string]int
			err          error
		)
		current, readErr := os.ReadFile(diskPath)
		switch {
		case errors.Is(readErr, os.ErrNotExist):
			// log-exempt: 预期的缺失：工作副本文件已删除或不在磁盘上，清空行变更标记。
		case readErr != nil:
			err = readErr
		case !utf8.Valid(current) || bytes.IndexByte(current, 0) >= 0:
			// Binary or non-UTF-8 files carry no text diff gutter markers.
		default:
			before := ""
			if !unversioned {
				var decoded json.RawMessage
				decoded, capabilities, err = a.runVcs(ctx, p, sessions, call)
				if err == nil {
					var base core.VcsBaseContentReply
					err = json.Unmarshal(decoded, &base)
					if err == nil && !base.Binary && base.Content != nil {
						before = *base.Content
					} else if err == nil && base.Binary {
						before = string(current)
					}
				}
			}
			if err == nil && before != string(current) {
				var compared core.GitDiffFile
				compared, err = kernel.CompareTexts(ctx, before, string(current))
				if err == nil {
					hunks = hunksOf(compared)
				}
			}
		}
		cancelled := errors.Is(ctx.Err(), context.Canceled)
		return func(a *App) {
			if capabilities != nil && p.vcs.generation == vcsGen && p.vcs.views[windowID] == t.view {
				t.view.capabilities = capabilities
			}
			if d.gutter.gen != gen ||
				p.docs.find(d.id) != d ||
				!a.gitGutterEnabled() ||
				p.vcs.generation != vcsGen ||
				p.remote != nil ||
				p.safeMode() {
				return
			}
			d.gutter.cancel = nil
			if err != nil {
				// log-exempt: 用户取消：新的边栏刷新、关闭文档或切换工作区取消了基线差异读取。
				if errors.Is(err, context.Canceled) || cancelled {
					return
				}
				a.backgroundFailed("vcs_gutter", documentLogError(err))
				return
			}
			ownerCopy := owner
			a.applyDocumentGutterHunks(d, &ownerCopy, hunks)
		}
	})
}

// refreshVcsGutters refreshes visible open documents in (vcs, rootID) and marks hidden tabs
// stale after a plugin VCS status reload.
func (a *App) refreshVcsGutters(p *project, vcs, rootID string) {
	if p == nil || !a.gitGutterEnabled() {
		return
	}
	for _, d := range p.docs.list {
		if d.virtual || d.large {
			continue
		}
		if d.gutter.provider != nil && (d.gutter.provider.vcs != vcs || d.gutter.provider.rootID != rootID) {
			continue
		}
		if p.isDocumentVisible(d) {
			a.refreshGitGutterWithStatusShortcut(p, d, true)
		} else {
			d.gutter.stale = true
		}
	}
}

// clearVcsGutters clears gutter markers and cancels pending reads owned by plugin VCS providers.
func (a *App) clearVcsGutters(p *project) {
	if p == nil {
		return
	}
	for _, d := range p.docs.list {
		if d.gutter.provider != nil {
			a.clearDocumentGutter(d)
		} else {
			d.gutter.cancelPending()
		}
	}
}

// openVcsGutterDiff opens the base-vs-working-copy diff tab for a plugin VCS gutter marker,
// scrolling to the changed line without offering hunk staging.
func (a *App) openVcsGutterDiff(p *project, d *document, h gitHunk, surface actionSurface) {
	if p == nil || d == nil || d.gutter.provider == nil || p.remote != nil || p.safeMode() {
		return
	}
	owner := *d.gutter.provider
	d.gutter.closePeek()
	id, w, r, ok := p.vcs.windowForVcs(a.vcsWindowsShown(), owner.vcs, owner.rootID)
	if !ok {
		return
	}
	t := p.vcsTargetOfRoot(id, w, r)
	change := core.VcsChange{Path: owner.rel, Status: "modified"}
	if existing := t.state.change(owner.rel); existing != nil {
		change = *existing
	}
	a.performed("vcs.gutter.showDiff", surface)
	a.openVcsDiffTab(p, t, change, h.change.ModifiedStart)
}

// vcsHunkMenu declares the Change submenu in the editor gutter context menu when line lies
// inside a plugin VCS change marker.
func (a *App) vcsHunkMenu(p *project, d *document, menu *ui.MenuItems, line int, needSeparator bool) bool {
	if d.virtual || !a.gitGutterEnabled() || d.gutter.provider == nil {
		return false
	}
	h, ok := gitHunkAtLine(d.gutter.hunks, line)
	if !ok {
		return false
	}
	if needSeparator {
		menu.Separator()
	}
	lang := a.language()
	menu.Sub(i18n.Shared(lang, "desktop.contextMenu.gitChange"), func(sub *ui.MenuItems) {
		if sub.Item(i18n.Shared(lang, "desktop.contextMenu.showGitChange")).Icon(a.actionIcon(actionicons.Diff)).Clicked() {
			ui.After(func() {
				a.performed("vcs.gutter.peek", surfaceContextMenu)
				a.openGitGutterPeek(p, d, h, line)
			})
		}
		if sub.Item(i18n.Shared(lang, "desktop.files.showDiff")).Icon(a.actionIcon(actionicons.Diff)).Clicked() {
			ui.After(func() { a.openVcsGutterDiff(p, d, h, surfaceContextMenu) })
		}
	})
	return true
}
