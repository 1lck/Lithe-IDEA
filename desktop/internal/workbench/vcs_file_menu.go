package workbench

import (
	"context"
	"errors"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/actionicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

type fileVcsMenuOutcome uint8

const (
	fileVcsOutcomePending fileVcsMenuOutcome = iota
	fileVcsOutcomePlugin
	fileVcsOutcomeGit
	fileVcsOutcomeNone
)

type fileVcsMenuRequest struct {
	project *project
	path    string
	open    *bool
}

type fileVcsMenuLookup struct {
	request    fileVcsMenuRequest
	seen       bool
	cancel     context.CancelFunc
	generation uint64
	waitingDet bool
	outcome    fileVcsMenuOutcome
	vcs        string
	root       core.VcsRoot
	rel        string
}

func (a *App) currentFileVcsMenu(request fileVcsMenuRequest) bool {
	return request.project != nil &&
		request.project == a.project &&
		request.open != nil &&
		*request.open &&
		!request.project.safeMode() &&
		request.project.remote == nil
}

func (a *App) clearFileVcsMenu() {
	if lookup := a.fileVcsLookup; lookup != nil {
		if lookup.cancel != nil {
			lookup.cancel()
		}
		a.fileVcsLookup = nil
	}
}

// finishFileVcsMenuPaint drops the lookup once its context menu closes or scrolls away.
func (a *App) finishFileVcsMenuPaint() {
	if lookup := a.fileVcsLookup; lookup != nil {
		if !lookup.seen || !a.currentFileVcsMenu(lookup.request) {
			a.clearFileVcsMenu()
			return
		}
		lookup.seen = false
	}
}

func (a *App) refreshFileVcsMenu(p *project) {
	lookup := a.fileVcsLookup
	if lookup == nil || lookup.request.project != p || !lookup.waitingDet || !a.currentFileVcsMenu(lookup.request) {
		return
	}
	lookup.waitingDet = false
	a.startFileVcsMenuLookup(lookup)
}

func (a *App) loadFileVcsMenu(request fileVcsMenuRequest) {
	if !a.currentFileVcsMenu(request) {
		return
	}
	if lookup := a.fileVcsLookup; lookup != nil && lookup.request == request {
		return
	}
	a.clearFileVcsMenu()
	lookup := &fileVcsMenuLookup{request: request, outcome: fileVcsOutcomePending}
	a.fileVcsLookup = lookup
	a.startFileVcsMenuLookup(lookup)
}

func (a *App) finishFileVcsFallback(p *project, lookup *fileVcsMenuLookup, outcome fileVcsMenuOutcome) {
	lookup.outcome = outcome
	if outcome == fileVcsOutcomeGit && a.currentFileVcsMenu(lookup.request) {
		// Start Git lookup directly in drain because ui.After outside a pointer pass is ignored.
		if session, ok := p.fileGitMenuSession(); ok {
			a.loadFileGitMenu(fileGitMenuRequest{
				project: p,
				path:    lookup.request.path,
				open:    lookup.request.open,
				session: session,
			})
		}
	}
	a.invalidator.Invalidate()
}

func (a *App) startFileVcsMenuLookup(lookup *fileVcsMenuLookup) {
	p := lookup.request.project
	if !p.vcs.detected {
		if !p.vcs.detecting && hasDetectableVcsWindows(a.vcsWindowsShown()) {
			a.detectVcsRoots(p)
		}
		if p.vcs.detecting {
			lookup.waitingDet = true
			return
		}
		a.finishFileVcsFallback(p, lookup, fileVcsOutcomeGit)
		return
	}
	if !p.vcs.hasPluginOwnershipScope() {
		a.finishFileVcsFallback(p, lookup, fileVcsOutcomeGit)
		return
	}
	kernel, ok := a.kernel.(vcsOwnerKernel)
	if !ok {
		a.finishFileVcsFallback(p, lookup, fileVcsOutcomeNone)
		return
	}

	workspaceRoot := p.root
	documentPath := lookup.request.path
	detectedRoots := slices.Clone(p.vcs.detection.Roots)
	roots, ambiguous := vcsDetectionIDs(detectedRoots, p.vcs.detection.Ambiguous)
	windows := a.vcsWindowsShown()

	lookup.generation++
	gen := lookup.generation
	lookup.outcome = fileVcsOutcomePending
	lookup.cancel = a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		wsPath, canonicalDoc, inside, err := vcsWorkspaceRelativePath(workspaceRoot, documentPath)
		if err != nil {
			// log-exempt: 用户取消：关闭菜单或切换文件会取消这次归属查询。
			if !errors.Is(ctx.Err(), context.Canceled) {
				a.backgroundFailedIn(ctx, "vcs_owner_of", documentLogError(err))
			}
			return func(a *App) {
				if a.fileVcsLookup == lookup && lookup.generation == gen {
					a.finishFileVcsFallback(p, lookup, fileVcsOutcomeNone)
				}
			}
		}
		if !inside {
			return func(a *App) {
				if a.fileVcsLookup == lookup && lookup.generation == gen {
					a.finishFileVcsFallback(p, lookup, fileVcsOutcomeGit)
				}
			}
		}
		owners, err := kernel.VcsOwnerOf(ctx, roots, ambiguous, []string{wsPath})
		if err != nil {
			// log-exempt: 用户取消：关闭菜单或切换文件会取消这次归属查询。
			if !errors.Is(err, context.Canceled) && !errors.Is(ctx.Err(), context.Canceled) {
				a.backgroundFailedIn(ctx, "vcs_owner_of", documentLogError(err))
			}
			return func(a *App) {
				if a.fileVcsLookup == lookup && lookup.generation == gen {
					a.finishFileVcsFallback(p, lookup, fileVcsOutcomeNone)
				}
			}
		}
		if len(owners) != 1 || owners[0].Root == nil {
			// If ambiguous directories exist, suppress Git only when the file actually lies under one;
			// paths outside all detected roots and ambiguous directories (e.g. deep nested Git checkouts)
			// still fall back to Git.
			outcome := fileVcsOutcomeGit
			if len(ambiguous) > 0 {
				ambigOwners, ambigErr := kernel.VcsOwnerOf(ctx, ambiguous, nil, []string{wsPath})
				if ambigErr != nil {
					// log-exempt: 用户取消：关闭菜单或切换文件会取消这次归属查询。
					if !errors.Is(ambigErr, context.Canceled) && !errors.Is(ctx.Err(), context.Canceled) {
						a.backgroundFailedIn(ctx, "vcs_owner_of", documentLogError(ambigErr))
					}
					outcome = fileVcsOutcomeNone
				} else if len(ambigOwners) != 1 || ambigOwners[0].Root != nil {
					outcome = fileVcsOutcomeNone
				}
			}
			return func(a *App) {
				if a.fileVcsLookup == lookup && lookup.generation == gen {
					a.finishFileVcsFallback(p, lookup, outcome)
				}
			}
		}
		index := slices.IndexFunc(detectedRoots, func(r core.VcsRoot) bool {
			return r.ID == *owners[0].Root
		})
		if index < 0 {
			return func(a *App) {
				if a.fileVcsLookup == lookup && lookup.generation == gen {
					a.finishFileVcsFallback(p, lookup, fileVcsOutcomeNone)
				}
			}
		}
		root := detectedRoots[index]
		if root.Vcs == "git" {
			return func(a *App) {
				if a.fileVcsLookup == lookup && lookup.generation == gen {
					a.finishFileVcsFallback(p, lookup, fileVcsOutcomeGit)
				}
			}
		}
		relative, ok, err := vcsRootRelativePath(root.Path, documentPath, canonicalDoc)
		if err != nil {
			// log-exempt: 用户取消：关闭菜单或切换文件取消了工作副本路径解析。
			if !errors.Is(ctx.Err(), context.Canceled) {
				a.backgroundFailedIn(ctx, "vcs_owner_of", documentLogError(err))
			}
			return func(a *App) {
				if a.fileVcsLookup == lookup && lookup.generation == gen {
					a.finishFileVcsFallback(p, lookup, fileVcsOutcomeNone)
				}
			}
		}
		if !ok || relative == "" {
			return func(a *App) {
				if a.fileVcsLookup == lookup && lookup.generation == gen {
					a.finishFileVcsFallback(p, lookup, fileVcsOutcomeNone)
				}
			}
		}
		windowID, window, _, hasWindow := p.vcs.windowForVcs(windows, root.Vcs, root.ID)
		return func(a *App) {
			if a.fileVcsLookup != lookup || lookup.generation != gen {
				return
			}
			if !hasWindow {
				a.finishFileVcsFallback(p, lookup, fileVcsOutcomeNone)
				return
			}
			lookup.outcome = fileVcsOutcomePlugin
			lookup.vcs = root.Vcs
			lookup.root = root
			lookup.rel = relative
			if a.currentFileVcsMenu(lookup.request) {
				t := p.vcsTargetOfRoot(windowID, window, root)
				if t.view.capabilities == nil && !t.state.loading && t.state.failure == "" {
					a.refreshVcsStatus(p, t)
				}
			}
			a.invalidator.Invalidate()
		}
	})
}

// resolveFileVcsMenu resolves file ownership via Core for full and reports whether the caller
// should suppress Git file/gutter menus (either resolved to a plugin VCS / ambiguous directory, or
// still awaiting Core resolution).
func (a *App) resolveFileVcsMenu(p *project, menu *ui.MenuItems, full string) (*fileVcsMenuLookup, bool) {
	if p == nil || p.remote != nil || p.safeMode() || full == "" {
		return nil, false
	}
	windows := a.vcsWindowsShown()
	hasScope := p.vcs.hasPluginOwnershipScope()
	canDetect := hasDetectableVcsWindows(windows)
	if p.vcs.detected && !hasScope {
		return nil, false
	}
	if !p.vcs.detected && !p.vcs.detecting && !canDetect {
		return nil, false
	}
	request := fileVcsMenuRequest{project: p, path: full, open: menu.GetOpen()}
	lookup := a.fileVcsLookup
	if lookup == nil || lookup.request != request {
		ui.After(func() { a.loadFileVcsMenu(request) })
		return nil, true
	}
	lookup.seen = true
	switch lookup.outcome {
	case fileVcsOutcomePending, fileVcsOutcomePlugin, fileVcsOutcomeNone:
		return lookup, true
	default:
		return lookup, false
	}
}

func (a *App) lookupVcsTarget(p *project, lookup *fileVcsMenuLookup) (*vcsWindow, *vcsView, *vcsRootView, core.VcsRoot, bool) {
	if p == nil || lookup == nil || lookup.outcome != fileVcsOutcomePlugin {
		return nil, nil, nil, core.VcsRoot{}, false
	}
	id, window, root, ok := p.vcs.windowForVcs(a.vcsWindowsShown(), lookup.vcs, lookup.root.ID)
	if !ok {
		return nil, nil, nil, core.VcsRoot{}, false
	}
	view := p.vcs.view(id)
	return window, view, view.rootView(root.ID), root, true
}

// fileVcsMenu declares the plugin VCS submenu when full is owned by a plugin VCS provider or falls
// inside an unmapped ambiguous directory, returning true when Git menus should be suppressed.
func (a *App) fileVcsMenu(p *project, menu *ui.MenuItems, full string, d *document) bool {
	lookup, suppressGit := a.resolveFileVcsMenu(p, menu, full)
	if !suppressGit {
		return false
	}
	if lookup == nil || lookup.outcome != fileVcsOutcomePlugin {
		return true
	}
	window, view, state, root, ok := a.lookupVcsTarget(p, lookup)
	if !ok || state.loading && view.capabilities == nil {
		return true
	}
	var change *core.VcsChange
	if ch := state.change(lookup.rel); ch != nil {
		copied := *ch
		change = &copied
	}
	hasDiff := change != nil && vcsVersioned(change)
	hasConflict := change != nil && vcsSection(change) == vcsSectionConflicts && view.can(core.VcsCapabilityConflicts)
	unversioned := change != nil && !vcsVersioned(change)
	canAdd := change != nil && change.Status == "unversioned" && view.can(core.VcsCapabilityFileOperations)
	canAnnotate := view.can(core.VcsCapabilityAnnotate) && (!unversioned || (d != nil && d.annotate.active))
	canHistory := view.can(core.VcsCapabilityFileHistory) && !unversioned
	if !hasDiff && !hasConflict && !canAdd && !canAnnotate && !canHistory {
		return true
	}
	lang := a.language()
	rel := lookup.rel
	menu.Sub(window.DisplayName, func(sub *ui.MenuItems) {
		sub.WidthRange(220, 300)
		if hasConflict {
			if sub.Item(i18n.Shared(lang, "desktop.gitConflicts.resolve")).Icon(a.actionIcon(actionicons.Diff)).Disabled(view.isBusy()).Clicked() {
				ui.After(func() {
					if id, w, r, ok := p.vcs.windowForVcs(a.vcsWindowsShown(), root.Vcs, root.ID); ok {
						a.showVcsConflicts(p, p.vcsTargetOfRoot(id, w, r), rel, surfaceContextMenu)
					}
				})
			}
			if hasDiff || canAdd || canAnnotate || canHistory {
				sub.Separator()
			}
		}
		if hasDiff {
			selected := *change
			if sub.Item(i18n.Shared(lang, "desktop.files.showDiff")).Icon(a.actionIcon(actionicons.Diff)).Clicked() {
				ui.After(func() {
					if id, w, r, ok := p.vcs.windowForVcs(a.vcsWindowsShown(), root.Vcs, root.ID); ok {
						a.showVcsDiff(p, p.vcsTargetOfRoot(id, w, r), selected)
					}
				})
			}
			if canAnnotate || canHistory || canAdd {
				sub.Separator()
			}
		}
		if canAdd {
			if sub.Item(i18n.Shared(lang, "vcs.commitFiles.addToVcs")).Icon(a.actionIcon(actionicons.Add)).Disabled(view.isBusy()).Clicked() {
				ui.After(func() {
					if id, w, r, ok := p.vcs.windowForVcs(a.vcsWindowsShown(), root.Vcs, root.ID); ok {
						a.addVcsPaths(p, p.vcsTargetOfRoot(id, w, r), []string{rel}, surfaceContextMenu)
					}
				})
			}
			if canAnnotate || canHistory {
				sub.Separator()
			}
		}
		if canAnnotate {
			if d != nil {
				label := i18n.Shared(lang, "git.blame.annotate")
				if d.annotate.active {
					label = i18n.Shared(lang, "git.blame.hide")
				}
				if sub.Item(label).Clicked() {
					ui.After(func() {
						if id, w, r, ok := p.vcs.windowForVcs(a.vcsWindowsShown(), root.Vcs, root.ID); ok {
							a.toggleVcsAnnotate(p, d, p.vcsTargetOfRoot(id, w, r), rel, surfaceContextMenu)
						}
					})
				}
			} else if sub.Item(i18n.Shared(lang, "git.blame.annotate")).Clicked() {
				ui.After(func() {
					if id, w, r, ok := p.vcs.windowForVcs(a.vcsWindowsShown(), root.Vcs, root.ID); ok {
						a.openVcsBlame(p, p.vcsTargetOfRoot(id, w, r), rel, surfaceContextMenu)
					}
				})
			}
		}
		if canHistory {
			if sub.Item(i18n.Shared(lang, "desktop.files.showHistory")).Icon(a.actionIcon(actionicons.History)).Clicked() {
				ui.After(func() {
					if id, w, r, ok := p.vcs.windowForVcs(a.vcsWindowsShown(), root.Vcs, root.ID); ok {
						a.showVcsFileHistory(p, p.vcsTargetForRoot(id, w, r), rel, surfaceContextMenu)
					}
				})
			}
		}
	}).Icon(a.actionIcon(actionicons.Vcs))
	return true
}
