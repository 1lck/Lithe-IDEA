package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pathset"
	"github.com/vivaui/viva/ui"
)

// This file implements plugin VCS provider fileOperations (rust/contracts/vcs-provider-v1.md):
// tracking-preserving moves/renames and deletions from the project tree, Add to VCS from the
// provider window and file context menu, and provider-aware Delete confirmations from the
// provider window. Core owns root detection (vcs.detectRoots), ownership (vcs.ownerOf), request
// gating (lsp.vcsRequest), and reply validation (vcs.decodeReply). Tracked provider failures
// never fall back to plain disk renames or Trash deletions.

var errVcsStatusTruncated = errors.New("the working copy status is truncated")

// vcsDeleteModal stores the immutable path set and ownership snapshot for one provider Delete
// confirmation dialog.
type vcsDeleteModal struct {
	rootID     string
	generation uint64
	paths      []string
	tracked    bool
}

type vcsFileOpSnapshot struct {
	generation uint64
	detected   bool
	detection  core.VcsDetection
	windows    []*vcsWindow
	mappings   []core.VcsMapping
	mapErr     error
}

func cloneVcsDetection(d core.VcsDetection) core.VcsDetection {
	cloned := d
	cloned.Providers = slices.Clone(d.Providers)
	cloned.Roots = slices.Clone(d.Roots)
	cloned.Ambiguous = slices.Clone(d.Ambiguous)
	cloned.Conflicts = slices.Clone(d.Conflicts)
	cloned.Rejected = slices.Clone(d.Rejected)
	cloned.UnusedMappings = slices.Clone(d.UnusedMappings)
	return cloned
}

func (a *App) captureVcsFileOpSnapshot(p *project, loadMappings bool) vcsFileOpSnapshot {
	snap := vcsFileOpSnapshot{
		generation: p.vcs.generation,
		detected:   p.vcs.detected,
		detection:  cloneVcsDetection(p.vcs.detection),
		windows:    a.vcsWindowsShown(),
	}
	if loadMappings || !p.vcs.detected {
		snap.mappings, snap.mapErr = a.loadVcsMappings(p.root)
	}
	return snap
}

// vcsIsEnclosingRootID reports whether id uses Core's enclosing working-copy form ("..", "../..", ...),
// matching Lithe-core-rust vcs::roots::is_enclosing without misclassifying workspace names like "..repo".
func vcsIsEnclosingRootID(id string) bool {
	if id == "" {
		return false
	}
	for _, seg := range strings.Split(id, "/") {
		if seg != ".." {
			return false
		}
	}
	return true
}

// Writes reserve a window. Even if its root lost ownership while the write
// was in flight, release the reservation and reconcile completed disk edits.
// Only a refresh of that root requires its original state (refreshVcsAfterFileOp).
func (a *App) projectHasVcsWindow(p *project, t vcsTarget) bool {
	return p != nil && a.project == p && t.view != nil && p.vcs.views[t.id] == t.view
}

func (a *App) vcsActiveTarget(p *project, generation uint64, id string, root core.VcsRoot) (vcsTarget, bool) {
	if p == nil || a.project != p || p.safeMode() || p.vcs.generation != generation {
		return vcsTarget{}, false
	}
	var current *vcsWindow
	for _, w := range a.vcsWindowsShown() {
		if w != nil && vcsItemID(w) == id && w.Vcs == root.Vcs {
			current = w
			break
		}
	}
	if current == nil {
		return vcsTarget{}, false
	}
	if p.vcs.detected {
		matched, ok := vcsRootEntryByID(p.vcs.detection, root.ID)
		if !ok || matched.Vcs != root.Vcs {
			return vcsTarget{}, false
		}
		root = matched
	}
	return p.vcsTargetOfRoot(id, current, root), true
}

func (a *App) refreshActiveVcsStatuses(p *project) {
	if p == nil || p.safeMode() || !p.vcs.detected {
		return
	}
	for _, window := range a.vcsWindowsShown() {
		if window == nil || window.Vcs == "git" {
			continue
		}
		id := vcsItemID(window)
		view := p.vcs.views[id]
		if view == nil {
			continue
		}
		for _, root := range p.vcs.detection.Roots {
			if root.Vcs != window.Vcs {
				continue
			}
			st := view.roots[root.ID]
			if st != nil && (st.status != nil || st.loading) {
				a.refreshVcsStatus(p, p.vcsTargetOfRoot(id, window, root))
			}
		}
	}
}

func (a *App) shouldRouteTreeFileOps(p *project) bool {
	return p != nil &&
		p.remote == nil &&
		!p.safeMode() &&
		hasDetectableVcsWindows(a.vcsWindowsShown()) &&
		(!p.vcs.detected || p.vcs.hasNonGitScope())
}

func vcsSortedUniquePaths(paths []string) []string {
	var out []string
	for _, p := range paths {
		if p != "" {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func vcsPathIsUnversioned(status *core.VcsStatusReply, rel string) bool {
	if status == nil || rel == "" {
		return false
	}
	for index := range status.Changes {
		change := &status.Changes[index]
		if change.Status != "unversioned" && change.Status != "ignored" {
			continue
		}
		if change.Path == rel || strings.HasPrefix(rel, change.Path+"/") {
			return true
		}
	}
	return false
}

// vcsPathHasNestedOrAmbiguousScope reports whether wsPath equals or encloses any unmapped
// ambiguous directory or nested VCS working copy.
func vcsPathHasNestedOrAmbiguousScope(wsPath string, detection core.VcsDetection) bool {
	for _, root := range detection.Roots {
		if root.ID == "" || vcsIsEnclosingRootID(root.ID) {
			continue
		}
		if wsPath == "" || root.ID == wsPath || strings.HasPrefix(root.ID, wsPath+"/") {
			return true
		}
	}
	for _, dir := range detection.Ambiguous {
		if wsPath == "" || dir.ID == wsPath || strings.HasPrefix(dir.ID, wsPath+"/") {
			return true
		}
	}
	return false
}

func vcsRootEntryByID(detection core.VcsDetection, id string) (core.VcsRoot, bool) {
	for _, root := range detection.Roots {
		if root.ID == id {
			return root, true
		}
	}
	return core.VcsRoot{}, false
}

func vcsWindowForRoot(detection core.VcsDetection, windows []*vcsWindow, root core.VcsRoot) (string, *vcsWindow, bool) {
	if _, ok := vcsRootEntryByID(detection, root.ID); !ok {
		return "", nil, false
	}
	for _, window := range windows {
		if window != nil && window.Vcs == root.Vcs {
			return vcsItemID(window), window, true
		}
	}
	return "", nil, false
}

func vcsDetectRootsSync(ctx context.Context, kernel vcsKernel, workspaceRoot string, snap vcsFileOpSnapshot, fresh bool) (core.VcsDetection, error) {
	if !fresh && snap.detected {
		return snap.detection, nil
	}
	if snap.mapErr != nil {
		return core.VcsDetection{}, snap.mapErr
	}
	var manifests []json.RawMessage
	var plugins []string
	for _, window := range snap.windows {
		if window != nil && !slices.Contains(plugins, window.PluginID) && len(window.Manifest) > 0 {
			plugins = append(plugins, window.PluginID)
			manifests = append(manifests, window.Manifest)
		}
	}
	return kernel.VcsDetectRoots(ctx, workspaceRoot, manifests, snap.mappings)
}

func vcsCapabilitiesSupported(caps map[string]int) bool {
	_, ok := caps[core.VcsCapabilityFileOperations]
	return ok
}

// ensureVcsFileOpsCapabilitiesAndStatus ensures negotiated capabilities and always reads a fresh
// untruncated status snapshot when fileOperations may be supported, so newly created or copied
// unversioned files are never misclassified from a stale cached status.
func (a *App) ensureVcsFileOpsCapabilitiesAndStatus(
	ctx context.Context,
	kernel Kernel,
	p *project,
	sessions *vcsRuntime,
	window *vcsWindow,
	root core.VcsRoot,
	tool []string,
	cachedCaps map[string]int,
) (map[string]int, *core.VcsStatusReply, bool, error) {
	if cachedCaps != nil && !vcsCapabilitiesSupported(cachedCaps) {
		return cachedCaps, nil, false, nil
	}
	call := vcsBuildCall(tool, window, root, core.VcsStatus, struct{}{}, vcsReadTimeout)
	decoded, caps, err := a.runVcs(ctx, kernel, p, sessions, call)
	if err != nil {
		return caps, nil, false, err
	}
	var status core.VcsStatusReply
	if err := json.Unmarshal(decoded, &status); err != nil {
		return caps, nil, false, err
	}
	return caps, &status, vcsCapabilitiesSupported(caps), nil
}

func (a *App) cacheVcsCapabilities(p *project, t vcsTarget, caps map[string]int) {
	if a.projectHasVcsWindow(p, t) && caps != nil {
		t.view.capabilities = caps
	}
}

func (a *App) refreshVcsAfterFileOp(p *project, t vcsTarget) {
	if !p.stillShows(t) {
		return
	}
	a.refreshVcsStatus(p, t)
	t.state.invalidateHistory()
}

func vcsParentDirsInsideWorkspace(workspaceRoot string, fullPaths []string) ([]string, error) {
	var dirs []string
	for _, full := range fullPaths {
		wsRel, _, inside, err := vcsWorkspaceRelativePath(workspaceRoot, full)
		if err != nil {
			return nil, err
		}
		if inside && wsRel != "" {
			dir := path.Dir(wsRel)
			if dir == "." {
				dir = ""
			}
			dirs = append(dirs, dir)
		}
	}
	return pathset.Unique(dirs), nil
}

func (a *App) treeFileMoveFailed(op string, rename bool, err error) {
	var refusal *core.Error
	switch {
	case errors.As(err, &refusal) && refusal.Code == core.CodeEntryExists:
		a.operationRejected(op, "entry_exists")
		a.notify(i18n.Shared(a.language(), "desktop.files.nameExists"))
	case errors.Is(err, errVcsStatusTruncated):
		a.operationRejected(op, "status_truncated")
		a.notifyError(i18n.Shared(a.language(), "desktop.vcs.fileOps.statusTruncated"))
	default:
		a.operationFailed(op, documentLogError(err))
		if rename {
			a.notifyError(i18n.SharedFormat(a.language(), "desktop.files.renameFailed", map[string]string{"reason": treeErrorReason(err)}))
		} else {
			a.notifyError(i18n.SharedFormat(a.language(), "desktop.files.moveFailed", map[string]string{"reason": treeErrorReason(err)}))
		}
	}
}

func (a *App) vcsMoveFailed(op string, err error) {
	var refusal *core.Error
	switch {
	case errors.As(err, &refusal) && refusal.Code == core.CodeEntryExists:
		a.operationRejected(op, "entry_exists")
		a.notify(i18n.Shared(a.language(), "desktop.files.nameExists"))
	case errors.Is(err, errVcsStatusTruncated):
		a.operationRejected(op, "status_truncated")
		a.notifyError(i18n.Shared(a.language(), "desktop.vcs.fileOps.statusTruncated"))
	default:
		a.operationFailed(op, documentLogError(err))
		a.notifyError(a.vcsFailureText(err))
	}
}

func (a *App) commitVcsAwareTreeMove(p *project, from, to string, rename bool, op string) {
	root, kernel := p.root, a.kernel
	source := filepath.Join(root, filepath.FromSlash(from))
	target := filepath.Join(root, filepath.FromSlash(to))
	p.tree.beginWrite()
	a.saveDocumentsThenOrAbort(p, a.documentsUnder(p, source), func() {
		if a.rejectTreeWrite(p, op, true, from, to) {
			p.tree.endWrite()
			return
		}
		if kernel == nil {
			p.tree.endWrite()
			a.treeFileMoveFailed(op, rename, errors.ErrUnsupported)
			return
		}
		snap := a.captureVcsFileOpSnapshot(p, false)
		a.background(p, vcsWriteTimeout, func(ctx context.Context) func(*App) {
			detectCtx, cancelDetect := context.WithTimeout(ctx, vcsReadTimeout)
			defer cancelDetect()
			vcsK, hasVcsK := kernel.(vcsKernel)
			ownerK, hasOwnerK := kernel.(vcsOwnerKernel)
			if hasVcsK && hasOwnerK {
				detection, detErr := vcsDetectRootsSync(detectCtx, vcsK, root, snap, false)
				if detErr != nil {
					return func(a *App) {
						defer p.tree.endWrite()
						a.vcsMoveFailed(op, detErr)
					}
				}
				if detection.Truncated {
					return func(a *App) {
						defer p.tree.endWrite()
						a.operationRejected(op, "ownership_changed")
						a.notifyError(i18n.Shared(a.language(), "vcs.commitFiles.ownershipChanged"))
					}
				}
				if len(detection.Roots) > 0 || len(detection.Ambiguous) > 0 {
					fromWS, fromCanon, fromInside, fromErr := vcsWorkspaceRelativePath(root, source)
					toWS, toCanon, toInside, toErr := vcsWorkspaceRelativePath(root, target)
					if fromErr != nil {
						return func(a *App) {
							defer p.tree.endWrite()
							a.treeFileMoveFailed(op, rename, fromErr)
						}
					}
					if toErr != nil {
						return func(a *App) {
							defer p.tree.endWrite()
							a.treeFileMoveFailed(op, rename, toErr)
						}
					}
					if !fromInside || !toInside ||
						vcsPathHasNestedOrAmbiguousScope(fromWS, detection) ||
						vcsPathHasNestedOrAmbiguousScope(toWS, detection) {
						return func(a *App) {
							defer p.tree.endWrite()
							a.operationRejected(op, "ownership_changed")
							a.notifyError(i18n.Shared(a.language(), "vcs.commitFiles.ownershipChanged"))
						}
					}
					rootIDs, ambigIDs := vcsDetectionIDs(detection.Roots, detection.Ambiguous)
					owners, ownerErr := ownerK.VcsOwnerOf(detectCtx, rootIDs, ambigIDs, []string{fromWS, toWS})
					if ownerErr != nil {
						return func(a *App) {
							defer p.tree.endWrite()
							a.vcsMoveFailed(op, ownerErr)
						}
					}
					if len(owners) != 2 {
						return func(a *App) {
							defer p.tree.endWrite()
							a.operationRejected(op, "ownership_changed")
							a.notifyError(i18n.Shared(a.language(), "vcs.commitFiles.ownershipChanged"))
						}
					}
					if owners[0].Root != nil && owners[1].Root != nil && *owners[0].Root == *owners[1].Root {
						rootEntry, ok := vcsRootEntryByID(detection, *owners[0].Root)
						if !ok {
							return func(a *App) {
								defer p.tree.endWrite()
								a.operationRejected(op, "ownership_changed")
								a.notifyError(i18n.Shared(a.language(), "vcs.commitFiles.ownershipChanged"))
							}
						}
						if rootEntry.Vcs != "git" {
							fromRel, ok1, err1 := vcsRootRelativePath(rootEntry.Path, source, fromCanon)
							toRel, ok2, err2 := vcsRootRelativePath(rootEntry.Path, target, toCanon)
							if err1 != nil || err2 != nil || !ok1 || !ok2 || fromRel == "" || toRel == "" {
								return func(a *App) {
									defer p.tree.endWrite()
									a.operationRejected(op, "ownership_changed")
									a.notifyError(i18n.Shared(a.language(), "vcs.commitFiles.ownershipChanged"))
								}
							}
							if fromRel != toRel {
								id, _, hasWin := vcsWindowForRoot(detection, snap.windows, rootEntry)
								if !hasWin {
									return func(a *App) {
										defer p.tree.endWrite()
										a.operationRejected(op, "ownership_changed")
										a.notifyError(i18n.Shared(a.language(), "vcs.commitFiles.ownershipChanged"))
									}
								}
								toolCmds := vcsDetectionToolCommands(detection, rootEntry.Vcs)
								return func(a *App) {
									a.executeVcsTreeMove(p, snap.generation, id, rootEntry, toolCmds, from, to, fromRel, toRel, rename, op)
								}
							}
						}
					}
				}
			}
			before, entry, err := executeDiskTreeMove(ctx, kernel, root, from, to, source, rename)
			return func(a *App) {
				defer p.tree.endWrite()
				if err != nil {
					a.treeFileMoveFailed(op, rename, err)
					return
				}
				a.applyCompletedTreeMove(p, from, source, entry, before, rename)
			}
		})
	}, p.tree.endWrite)
}

func (a *App) executeVcsTreeMove(
	p *project,
	generation uint64,
	id string,
	rootEntry core.VcsRoot,
	toolCmds []string,
	from, to, fromRel, toRel string,
	rename bool,
	op string,
) {
	if a.project != p || p.safeMode() || a.rejectTreeWrite(p, op, true, from, to) {
		p.tree.endWrite()
		return
	}
	t, ok := a.vcsActiveTarget(p, generation, id, rootEntry)
	if !ok {
		p.tree.endWrite()
		a.operationRejected(op, "ownership_changed")
		a.notifyError(i18n.Shared(a.language(), "vcs.commitFiles.ownershipChanged"))
		return
	}
	if t.view.isBusy() {
		p.tree.endWrite()
		a.operationRejected(op, "vcs_busy")
		a.notify(i18n.Shared(a.language(), "native.waitForTheRunningVersionControlActionToFinish"))
		return
	}
	root, kernel := p.root, a.kernel
	source := filepath.Join(root, filepath.FromSlash(from))
	target := filepath.Join(root, filepath.FromSlash(to))
	if t.view.capabilities != nil && !t.view.can(core.VcsCapabilityFileOperations) {
		a.background(p, 0, func(ctx context.Context) func(*App) {
			before, entry, err := executeDiskTreeMove(ctx, kernel, root, from, to, source, rename)
			return func(a *App) {
				defer p.tree.endWrite()
				if err != nil {
					a.treeFileMoveFailed(op, rename, err)
					return
				}
				a.applyCompletedTreeMove(p, from, source, entry, before, rename)
			}
		})
		return
	}

	t.view.busy = core.VcsFileOperation
	cachedCaps := t.view.capabilities
	if len(toolCmds) == 0 {
		toolCmds = p.vcs.toolCommands(t.window.Vcs)
	}
	sessions := p.vcs.runtime()
	a.background(p, vcsWriteTimeout, func(ctx context.Context) func(*App) {
		caps, status, supported, err := a.ensureVcsFileOpsCapabilitiesAndStatus(ctx, kernel, p, sessions, t.window, t.root, toolCmds, cachedCaps)
		if err != nil {
			return func(a *App) {
				defer p.tree.endWrite()
				if a.projectHasVcsWindow(p, t) {
					t.view.busy = ""
				}
				a.cacheVcsCapabilities(p, t, caps)
				a.vcsMoveFailed(op, err)
			}
		}
		if !supported || (status != nil && !status.Truncated && vcsPathIsUnversioned(status, fromRel)) {
			before, entry, diskErr := executeDiskTreeMove(ctx, kernel, root, from, to, source, rename)
			return func(a *App) {
				defer p.tree.endWrite()
				if a.projectHasVcsWindow(p, t) {
					t.view.busy = ""
				}
				a.cacheVcsCapabilities(p, t, caps)
				if diskErr != nil {
					a.treeFileMoveFailed(op, rename, diskErr)
					return
				}
				a.applyCompletedTreeMove(p, from, source, entry, before, rename)
			}
		}
		if status != nil && status.Truncated {
			return func(a *App) {
				defer p.tree.endWrite()
				if a.projectHasVcsWindow(p, t) {
					t.view.busy = ""
				}
				a.cacheVcsCapabilities(p, t, caps)
				a.vcsMoveFailed(op, errVcsStatusTruncated)
			}
		}
		if oldInfo, statOldErr := os.Lstat(source); statOldErr == nil {
			if newInfo, statNewErr := os.Lstat(target); statNewErr == nil && !(rename && os.SameFile(oldInfo, newInfo)) {
				return func(a *App) {
					defer p.tree.endWrite()
					if a.projectHasVcsWindow(p, t) {
						t.view.busy = ""
					}
					a.cacheVcsCapabilities(p, t, caps)
					a.vcsMoveFailed(op, &core.Error{Code: core.CodeEntryExists, Command: "vcs.fileOperation"})
				}
			}
		}
		var before []byte
		if rename {
			before = readForLocalHistory(source)
		}
		call := vcsBuildCall(toolCmds, t.window, t.root, core.VcsFileOperation, map[string]any{
			"kind": "move",
			"from": fromRel,
			"to":   toRel,
		}, vcsWriteTimeout)
		_, opCaps, opErr := a.runVcs(ctx, kernel, p, sessions, call)
		if opCaps != nil {
			caps = opCaps
		}
		return func(a *App) {
			defer p.tree.endWrite()
			if a.projectHasVcsWindow(p, t) {
				t.view.busy = ""
			}
			a.cacheVcsCapabilities(p, t, caps)
			if opErr != nil {
				a.vcsMoveFailed(op, opErr)
				a.refreshVcsAfterFileOp(p, t)
				return
			}
			entry := core.WorkspaceEntry{Path: to, FullPath: target}
			a.applyCompletedTreeMove(p, from, source, entry, before, rename)
			a.refreshVcsAfterFileOp(p, t)
		}
	})
}

type vcsPastePlanItem struct {
	source   string
	targetID string
	root     core.VcsRoot
	tool     []string
	fromRel  string
}

func (a *App) commitVcsAwareTreePaste(p *project, dir string, files []string, clip treeClipboard) {
	root, kernel, tree := p.root, a.kernel, &p.tree
	snap := a.captureVcsFileOpSnapshot(p, false)
	a.background(p, vcsWriteTimeout, func(ctx context.Context) func(*App) {
		detectCtx, cancelDetect := context.WithTimeout(ctx, vcsReadTimeout)
		defer cancelDetect()
		vcsK, hasVcsK := kernel.(vcsKernel)
		ownerK, hasOwnerK := kernel.(vcsOwnerKernel)
		if hasVcsK && hasOwnerK {
			detection, detErr := vcsDetectRootsSync(detectCtx, vcsK, root, snap, false)
			if detErr != nil {
				return func(a *App) {
					defer p.tree.endWrite()
					a.operationFailed("project_tree_paste", documentLogError(detErr))
					a.notifyError(a.vcsFailureText(detErr))
				}
			}
			if detection.Truncated {
				return func(a *App) {
					defer p.tree.endWrite()
					a.operationRejected("project_tree_paste", "ownership_changed")
					a.notifyError(i18n.Shared(a.language(), "vcs.commitFiles.ownershipChanged"))
				}
			}
			if len(detection.Roots) > 0 || len(detection.Ambiguous) > 0 {
				dirFull := filepath.Join(root, filepath.FromSlash(dir))
				var dirWS string
				var dirInside bool
				var dirErr error
				if dir == "" {
					dirWS, dirInside = "", true
				} else {
					dirWS, _, dirInside, dirErr = vcsWorkspaceRelativePath(root, dirFull)
				}
				if dirErr != nil {
					return func(a *App) {
						defer p.tree.endWrite()
						a.operationFailed("project_tree_paste", documentLogError(dirErr))
						a.treePasteFailed(dirErr)
					}
				}
				if !dirInside {
					return func(a *App) {
						defer p.tree.endWrite()
						a.operationRejected("project_tree_paste", "ownership_changed")
						a.notifyError(i18n.Shared(a.language(), "vcs.commitFiles.ownershipChanged"))
					}
				}
				type checkedSource struct {
					source string
					ws     string
					canon  string
				}
				var candidates []checkedSource
				for _, source := range files {
					if filepath.Dir(source) == dirFull {
						continue
					}
					srcWS, srcCanon, srcInside, srcErr := vcsWorkspaceRelativePath(root, source)
					if srcErr != nil {
						return func(a *App) {
							defer p.tree.endWrite()
							a.operationFailed("project_tree_paste", documentLogError(srcErr))
							a.treePasteFailed(srcErr)
						}
					}
					if !srcInside || vcsPathHasNestedOrAmbiguousScope(srcWS, detection) {
						return func(a *App) {
							defer p.tree.endWrite()
							a.operationRejected("project_tree_paste", "ownership_changed")
							a.notifyError(i18n.Shared(a.language(), "vcs.commitFiles.ownershipChanged"))
						}
					}
					candidates = append(candidates, checkedSource{source: source, ws: srcWS, canon: srcCanon})
				}
				plans := map[string]vcsPastePlanItem{}
				var targets []vcsTarget
				seenTargets := map[string]bool{}
				if len(candidates) > 0 {
					lookupWS := make([]string, 0, 1+len(candidates))
					lookupWS = append(lookupWS, dirWS)
					for _, c := range candidates {
						lookupWS = append(lookupWS, c.ws)
					}
					rootIDs, ambigIDs := vcsDetectionIDs(detection.Roots, detection.Ambiguous)
					owners, ownerErr := ownerK.VcsOwnerOf(detectCtx, rootIDs, ambigIDs, lookupWS)
					if ownerErr != nil {
						return func(a *App) {
							defer p.tree.endWrite()
							a.operationFailed("project_tree_paste", documentLogError(ownerErr))
							a.notifyError(a.vcsFailureText(ownerErr))
						}
					}
					if len(owners) != len(lookupWS) {
						return func(a *App) {
							defer p.tree.endWrite()
							a.operationRejected("project_tree_paste", "ownership_changed")
							a.notifyError(i18n.Shared(a.language(), "vcs.commitFiles.ownershipChanged"))
						}
					}
					if owners[0].Root != nil {
						destRoot, ok := vcsRootEntryByID(detection, *owners[0].Root)
						if !ok {
							return func(a *App) {
								defer p.tree.endWrite()
								a.operationRejected("project_tree_paste", "ownership_changed")
								a.notifyError(i18n.Shared(a.language(), "vcs.commitFiles.ownershipChanged"))
							}
						}
						if destRoot.Vcs != "git" {
							id, window, hasWin := vcsWindowForRoot(detection, snap.windows, destRoot)
							if !hasWin {
								return func(a *App) {
									defer p.tree.endWrite()
									a.operationRejected("project_tree_paste", "ownership_changed")
									a.notifyError(i18n.Shared(a.language(), "vcs.commitFiles.ownershipChanged"))
								}
							}
							toolCmds := vcsDetectionToolCommands(detection, destRoot.Vcs)
							for i, c := range candidates {
								srcOwner := owners[i+1]
								if srcOwner.Root == nil || *srcOwner.Root != destRoot.ID {
									continue
								}
								fromRel, relOK, relErr := vcsRootRelativePath(destRoot.Path, c.source, c.canon)
								if relErr != nil || !relOK || fromRel == "" {
									return func(a *App) {
										defer p.tree.endWrite()
										a.operationRejected("project_tree_paste", "ownership_changed")
										a.notifyError(i18n.Shared(a.language(), "vcs.commitFiles.ownershipChanged"))
									}
								}
								plans[c.source] = vcsPastePlanItem{
									source:   c.source,
									targetID: id,
									root:     destRoot,
									tool:     toolCmds,
									fromRel:  fromRel,
								}
								key := id + "\x00" + destRoot.ID
								if !seenTargets[key] {
									seenTargets[key] = true
									targets = append(targets, vcsTarget{id: id, window: window, root: destRoot})
								}
							}
						}
					}
				}
				if len(plans) > 0 {
					return func(a *App) {
						if a.project != p || p.safeMode() {
							p.tree.endWrite()
							return
						}
						var reserved []vcsTarget
						for _, candidate := range targets {
							t, active := a.vcsActiveTarget(p, snap.generation, candidate.id, candidate.root)
							if !active {
								for _, prev := range reserved {
									if a.projectHasVcsWindow(p, prev) {
										prev.view.busy = ""
									}
								}
								p.tree.endWrite()
								a.operationRejected("project_tree_paste", "ownership_changed")
								a.notifyError(i18n.Shared(a.language(), "vcs.commitFiles.ownershipChanged"))
								return
							}
							if t.view.isBusy() {
								for _, prev := range reserved {
									if a.projectHasVcsWindow(p, prev) {
										prev.view.busy = ""
									}
								}
								p.tree.endWrite()
								a.operationRejected("project_tree_paste", "vcs_busy")
								a.notify(i18n.Shared(a.language(), "native.waitForTheRunningVersionControlActionToFinish"))
								return
							}
							t.view.busy = core.VcsFileOperation
							reserved = append(reserved, t)
						}
						a.executeVcsTreePaste(p, dir, files, clip, plans, reserved)
					}
				}
			}
		}
		moved, failed := executeDiskTreePaste(ctx, kernel, tree, root, dir, files, true)
		return func(a *App) {
			a.finishTreePaste(p, dir, moved, failed, true, clip)
		}
	})
}

func (a *App) executeVcsTreePaste(
	p *project,
	dir string,
	files []string,
	clip treeClipboard,
	plans map[string]vcsPastePlanItem,
	reserved []vcsTarget,
) {
	root, kernel, tree := p.root, a.kernel, &p.tree
	sessions := p.vcs.runtime()
	type cachedTargetState struct {
		target vcsTarget
		caps   map[string]int
		tool   []string
	}
	cached := make(map[string]cachedTargetState, len(reserved))
	for _, t := range reserved {
		cached[t.id+"\x00"+t.root.ID] = cachedTargetState{
			target: t,
			caps:   t.view.capabilities,
			tool:   p.vcs.toolCommands(t.window.Vcs),
		}
	}
	a.background(p, vcsWriteTimeout, func(ctx context.Context) func(*App) {
		var moved []pastedTreeMove
		var failed error
		var refreshedTargets []vcsTarget
		markRefreshed := func(t vcsTarget) {
			if !slices.ContainsFunc(refreshedTargets, func(prev vcsTarget) bool { return prev.id == t.id && prev.root.ID == t.root.ID }) {
				refreshedTargets = append(refreshedTargets, t)
			}
		}
		for _, source := range files {
			if err := ctx.Err(); err != nil {
				failed = err
				break
			}
			if filepath.Dir(source) == filepath.Join(root, filepath.FromSlash(dir)) {
				continue
			}
			plan, isPlugin := plans[source]
			if !isPlugin {
				from, relErr := filepath.Rel(root, source)
				if relErr != nil {
					failed = relErr
					continue
				}
				entry, err := pasteTreeEntry(ctx, kernel, tree, root, dir, source, true)
				if err != nil {
					failed = err
					continue
				}
				moved = append(moved, pastedTreeMove{from: source, to: entry.FullPath, fromRel: filepath.ToSlash(from), toRel: entry.Path})
				continue
			}
			key := plan.targetID + "\x00" + plan.root.ID
			st := cached[key]
			toolCmds := st.tool
			if len(toolCmds) == 0 {
				toolCmds = plan.tool
			}
			caps, status, supported, capErr := a.ensureVcsFileOpsCapabilitiesAndStatus(ctx, kernel, p, sessions, st.target.window, st.target.root, toolCmds, st.caps)
			st.caps = caps
			cached[key] = st
			if capErr != nil {
				failed = capErr
				continue
			}
			if !supported || (status != nil && !status.Truncated && vcsPathIsUnversioned(status, plan.fromRel)) {
				from, relErr := filepath.Rel(root, source)
				if relErr != nil {
					failed = relErr
					continue
				}
				entry, err := pasteTreeEntry(ctx, kernel, tree, root, dir, source, true)
				if err != nil {
					failed = err
					continue
				}
				moved = append(moved, pastedTreeMove{from: source, to: entry.FullPath, fromRel: filepath.ToSlash(from), toRel: entry.Path})
				continue
			}
			if status != nil && status.Truncated {
				failed = errVcsStatusTruncated
				continue
			}
			markRefreshed(st.target)
			entry, err := a.pasteVcsTreeEntry(ctx, kernel, p, sessions, st.target.window, st.target.root, toolCmds, dir, source, plan.fromRel)
			if err != nil {
				failed = err
				continue
			}
			fromWS, err := filepath.Rel(root, source)
			if err != nil {
				failed = err
				continue
			}
			moved = append(moved, pastedTreeMove{from: source, to: entry.FullPath, fromRel: filepath.ToSlash(fromWS), toRel: entry.Path})
		}
		return func(a *App) {
			for _, st := range cached {
				if a.projectHasVcsWindow(p, st.target) {
					st.target.view.busy = ""
				}
				a.cacheVcsCapabilities(p, st.target, st.caps)
			}
			a.finishTreePaste(p, dir, moved, failed, true, clip)
			for _, t := range refreshedTargets {
				a.refreshVcsAfterFileOp(p, t)
			}
		}
	})
}

func (a *App) pasteVcsTreeEntry(
	ctx context.Context,
	kernel Kernel,
	p *project,
	sessions *vcsRuntime,
	window *vcsWindow,
	root core.VcsRoot,
	tool []string,
	dir, source, fromRel string,
) (core.WorkspaceEntry, error) {
	if kernel == nil {
		return core.WorkspaceEntry{}, errors.ErrUnsupported
	}
	info, err := os.Lstat(source)
	if err != nil {
		return core.WorkspaceEntry{}, err
	}
	item := core.WorkspaceCopyItem{Name: filepath.Base(source), IsDirectory: info.IsDir()}
	var existing []string
	for attempt := 0; attempt < 512; attempt++ {
		names, err := kernel.PlanWorkspacePaste(ctx, []core.WorkspaceCopyItem{item}, existing, false)
		if err != nil {
			return core.WorkspaceEntry{}, err
		}
		if len(names) != 1 {
			return core.WorkspaceEntry{}, &core.Error{Code: core.CodeInvalidRequest, Command: "workspace.planPaste"}
		}
		target := path.Join(dir, names[0])
		targetFull := filepath.Join(p.root, filepath.FromSlash(target))
		if _, statErr := os.Lstat(targetFull); statErr == nil {
			existing = append(existing, names[0])
			continue
		}
		_, toCanon, toInside, toErr := vcsWorkspaceRelativePath(p.root, targetFull)
		if toErr != nil {
			return core.WorkspaceEntry{}, toErr
		}
		if !toInside {
			return core.WorkspaceEntry{}, errors.New("destination outside workspace")
		}
		toRel, ok, relErr := vcsRootRelativePath(root.Path, targetFull, toCanon)
		if relErr != nil {
			return core.WorkspaceEntry{}, relErr
		}
		if !ok || toRel == "" {
			return core.WorkspaceEntry{}, errors.New("destination outside working copy")
		}
		call := vcsBuildCall(tool, window, root, core.VcsFileOperation, map[string]any{
			"kind": "move",
			"from": fromRel,
			"to":   toRel,
		}, vcsWriteTimeout)
		if _, _, opErr := a.runVcs(ctx, kernel, p, sessions, call); opErr != nil {
			return core.WorkspaceEntry{}, opErr
		}
		return core.WorkspaceEntry{Path: target, FullPath: targetFull}, nil
	}
	return core.WorkspaceEntry{}, &core.Error{Code: core.CodeEntryExists, Command: "vcs.fileOperation"}
}

// treeRemovalUsesVcsProvider reports whether the cached state indicates that deleting any path
// in paths will invoke a plugin VCS provider's fileOperation(delete). Zero disk/network I/O.
func (a *App) treeRemovalUsesVcsProvider(p *project, paths []string) bool {
	if p == nil || p.remote != nil || p.safeMode() || !p.vcs.detected || !p.vcs.hasNonGitScope() {
		return false
	}
	windows := a.vcsWindowsShown()
	for _, wsPath := range paths {
		if vcsPathHasNestedOrAmbiguousScope(wsPath, p.vcs.detection) {
			continue
		}
		id, _, root, rel, ok := vcsMatchRootStatic(p, windows, wsPath)
		if !ok || root.Vcs == "git" || rel == "" {
			continue
		}
		view := p.vcs.views[id]
		if view == nil || !view.can(core.VcsCapabilityFileOperations) {
			continue
		}
		state := view.roots[root.ID]
		if state != nil && state.status != nil && vcsPathIsUnversioned(state.status, rel) {
			continue
		}
		return true
	}
	return false
}

// vcsMatchRootStatic performs a pure in-memory root lookup for UI warning text without I/O.
func vcsMatchRootStatic(p *project, windows []*vcsWindow, wsPath string) (string, *vcsWindow, core.VcsRoot, string, bool) {
	for _, dir := range p.vcs.detection.Ambiguous {
		if wsPath == dir.ID || strings.HasPrefix(wsPath, dir.ID+"/") {
			return "", nil, core.VcsRoot{}, "", false
		}
	}
	var best *core.VcsRoot
	bestDepth := -2
	for index := range p.vcs.detection.Roots {
		candidate := &p.vcs.detection.Roots[index]
		depth := -1
		switch {
		case candidate.ID == "":
			depth = 0
		case vcsIsEnclosingRootID(candidate.ID):
			depth = -1 - strings.Count(candidate.ID, "/")
		case wsPath == candidate.ID:
			return "", nil, core.VcsRoot{}, "", false
		case strings.HasPrefix(wsPath, candidate.ID+"/"):
			depth = strings.Count(candidate.ID, "/") + 1
		default:
			continue
		}
		if depth > bestDepth {
			bestDepth = depth
			best = candidate
		}
	}
	if best == nil {
		return "", nil, core.VcsRoot{}, "", false
	}
	rel := wsPath
	switch {
	case vcsIsEnclosingRootID(best.ID):
		if pfx, ok := p.vcs.enclosingPrefixes[best.ID]; ok {
			rel = path.Join(pfx, wsPath)
		} else {
			matched := false
			for _, candidateRoot := range []string{p.root, p.vcs.canonicalRoot, p.build.canonicalRoot} {
				if candidateRoot == "" {
					continue
				}
				full := filepath.Join(candidateRoot, filepath.FromSlash(wsPath))
				if resolved, ok := cleanRelativeSlash(best.Path, full); ok {
					rel = resolved
					matched = true
					break
				}
			}
			if !matched {
				return "", nil, core.VcsRoot{}, "", false
			}
		}
	case best.ID != "":
		rel = strings.TrimPrefix(wsPath, best.ID+"/")
	}
	id, window, ok := vcsWindowForRoot(p.vcs.detection, windows, *best)
	if !ok {
		return "", nil, core.VcsRoot{}, "", false
	}
	return id, window, *best, rel, true
}

type vcsRemovalItem struct {
	wsPath   string
	fullPath string
	targetID string
	window   *vcsWindow
	root     core.VcsRoot
	rel      string
	isPlugin bool
}

func (a *App) removeVcsAwareTreeItems(p *project, paths []string, permanent bool) {
	full, docs := a.removalPaths(p, paths)
	parents := treeParents(paths)
	remove, performed, failure := treeMoveToTrash, "workspace.file.trash", trashFailedText
	if permanent {
		remove, performed, failure = os.RemoveAll, "workspace.file.delete", deleteFailedText
	}
	if len(paths) > 1 {
		performed += "Batch"
	}
	p.tree.beginRemoval(paths)
	snapshot := a.prepareHistorySnapshot(p)
	a.saveDocumentsThenOrAbort(p, docs, func() {
		a.reduceTreeSelection(p, core.ClearRows())
		snap := a.captureVcsFileOpSnapshot(p, true)
		kernel := a.kernel
		a.background(p, vcsReadTimeout, func(ctx context.Context) func(*App) {
			vcsK, hasVcsK := kernel.(vcsKernel)
			ownerK, hasOwnerK := kernel.(vcsOwnerKernel)
			if !hasVcsK || !hasOwnerK {
				return func(a *App) {
					a.executeDiskTreeRemoval(p, paths, full, parents, performed, remove, failure, snapshot)
				}
			}
			detection, detErr := vcsDetectRootsSync(ctx, vcsK, p.root, snap, true)
			if detErr != nil {
				return func(a *App) {
					a.operationFailed("project_tree_remove", documentLogError(detErr))
					a.notifyError(a.vcsFailureText(detErr))
					p.tree.endRemoval(paths)
				}
			}
			if detection.Truncated {
				return func(a *App) {
					a.operationRejected("project_tree_remove", "ownership_changed")
					a.notifyError(i18n.Shared(a.language(), "vcs.commitFiles.ownershipChanged"))
					p.tree.endRemoval(paths)
				}
			}
			if len(detection.Roots) == 0 && len(detection.Ambiguous) == 0 {
				return func(a *App) {
					a.executeDiskTreeRemoval(p, paths, full, parents, performed, remove, failure, snapshot)
				}
			}
			items := make([]vcsRemovalItem, 0, len(paths))
			wsLookup := make([]string, len(paths))
			canons := make([]string, len(paths))
			insides := make([]bool, len(paths))
			for i := range paths {
				wsSlash, canon, inside, wsErr := vcsWorkspaceRelativePath(p.root, full[i])
				if wsErr != nil {
					return func(a *App) {
						a.operationFailed("project_tree_remove", documentLogError(wsErr))
						a.notifyError(failure(a.language(), treeErrorReason(wsErr)))
						p.tree.endRemoval(paths)
					}
				}
				if vcsPathHasNestedOrAmbiguousScope(wsSlash, detection) {
					return func(a *App) {
						a.operationRejected("project_tree_remove", "nested_vcs_root")
						a.notifyError(i18n.Shared(a.language(), "vcs.commitFiles.ownershipChanged"))
						p.tree.endRemoval(paths)
					}
				}
				wsLookup[i] = wsSlash
				canons[i] = canon
				insides[i] = inside
			}
			rootIDs, ambigIDs := vcsDetectionIDs(detection.Roots, detection.Ambiguous)
			owners, ownerErr := ownerK.VcsOwnerOf(ctx, rootIDs, ambigIDs, wsLookup)
			if ownerErr != nil {
				return func(a *App) {
					a.operationFailed("project_tree_remove", documentLogError(ownerErr))
					a.notifyError(a.vcsFailureText(ownerErr))
					p.tree.endRemoval(paths)
				}
			}
			if len(owners) != len(wsLookup) {
				return func(a *App) {
					a.operationRejected("project_tree_remove", "ownership_changed")
					a.notifyError(i18n.Shared(a.language(), "vcs.commitFiles.ownershipChanged"))
					p.tree.endRemoval(paths)
				}
			}
			var targets []vcsTarget
			seenTargets := map[string]bool{}
			for i, wsPath := range paths {
				item := vcsRemovalItem{wsPath: wsPath, fullPath: full[i]}
				if owners[i].Root != nil && insides[i] {
					if rootEntry, ok := vcsRootEntryByID(detection, *owners[i].Root); ok && rootEntry.Vcs != "git" {
						rel, relOK, relErr := vcsRootRelativePath(rootEntry.Path, full[i], canons[i])
						if relErr != nil {
							return func(a *App) {
								a.operationFailed("project_tree_remove", documentLogError(relErr))
								a.notifyError(failure(a.language(), treeErrorReason(relErr)))
								p.tree.endRemoval(paths)
							}
						}
						if relOK && rel != "" {
							id, window, hasWin := vcsWindowForRoot(detection, snap.windows, rootEntry)
							if !hasWin {
								return func(a *App) {
									a.operationRejected("project_tree_remove", "ownership_changed")
									a.notifyError(i18n.Shared(a.language(), "vcs.commitFiles.ownershipChanged"))
									p.tree.endRemoval(paths)
								}
							}
							item.targetID = id
							item.window = window
							item.root = rootEntry
							item.rel = rel
							item.isPlugin = true
							key := id + "\x00" + rootEntry.ID
							if !seenTargets[key] {
								seenTargets[key] = true
								targets = append(targets, vcsTarget{id: id, window: window, root: rootEntry})
							}
						}
					}
				}
				items = append(items, item)
			}
			if len(targets) == 0 {
				return func(a *App) {
					a.executeDiskTreeRemoval(p, paths, full, parents, performed, remove, failure, snapshot)
				}
			}
			toolByVcs := make(map[string][]string, len(targets))
			for _, candidate := range targets {
				if _, ok := toolByVcs[candidate.root.Vcs]; !ok {
					toolByVcs[candidate.root.Vcs] = vcsDetectionToolCommands(detection, candidate.root.Vcs)
				}
			}
			return func(a *App) {
				if a.project != p || p.safeMode() {
					p.tree.endRemoval(paths)
					return
				}
				var reserved []vcsTarget
				for _, candidate := range targets {
					t, active := a.vcsActiveTarget(p, snap.generation, candidate.id, candidate.root)
					if !active {
						for _, prev := range reserved {
							if a.projectHasVcsWindow(p, prev) {
								prev.view.busy = ""
							}
						}
						a.operationRejected("project_tree_remove", "ownership_changed")
						a.notifyError(i18n.Shared(a.language(), "vcs.commitFiles.ownershipChanged"))
						p.tree.endRemoval(paths)
						return
					}
					if t.view.isBusy() {
						for _, prev := range reserved {
							if a.projectHasVcsWindow(p, prev) {
								prev.view.busy = ""
							}
						}
						a.operationRejected("project_tree_remove", "vcs_busy")
						a.notify(i18n.Shared(a.language(), "native.waitForTheRunningVersionControlActionToFinish"))
						p.tree.endRemoval(paths)
						return
					}
					t.view.busy = core.VcsFileOperation
					reserved = append(reserved, t)
				}
				a.executeVcsTreeRemoval(p, paths, parents, performed, remove, failure, snapshot, items, reserved, toolByVcs)
			}
		})
	}, func() {
		p.tree.endRemoval(paths)
	})
}

func (a *App) executeDiskTreeRemoval(
	p *project,
	paths, full, parents []string,
	performed string,
	remove func(string) error,
	failure func(i18n.Language, string) string,
	snapshot historySnapshot,
) {
	kernel := a.kernel
	reconcile := p.captureDeletedGitSelection(full)
	a.background(p, 0, func(ctx context.Context) func(*App) {
		snapshot.take(ctx, "beforeDelete", paths, nil)
		if ctx.Err() != nil {
			// log-exempt: 用户取消：项目已取消这次操作，释放删除占用并保留文件。
			return func(*App) { p.tree.endRemoval(paths) }
		}
		failed := 0
		var reason error
		var removed []string
		for i, f := range full {
			if err := remove(f); err != nil {
				failed++
				reason = err
			} else if i < len(paths) {
				removed = append(removed, paths[i])
			}
		}
		reconcileErr := reconcileDeletedGitSelections(ctx, kernel, reconcile)
		return func(a *App) {
			_, removedDocs := a.removalPaths(p, removed)
			a.closeOpenDocuments(p, removedDocs)
			for _, rel := range removed {
				a.relocateDirectoryRules(p, rel, "")
			}
			a.finishRemoval(p, paths, parents, performed, failed, reason, failure, reconcileErr)
			if len(removed) > 0 {
				a.refreshActiveVcsStatuses(p)
			}
		}
	})
}

func (a *App) executeVcsTreeRemoval(
	p *project,
	paths, parents []string,
	performed string,
	remove func(string) error,
	failure func(i18n.Language, string) string,
	snapshot historySnapshot,
	items []vcsRemovalItem,
	reserved []vcsTarget,
	toolByVcs map[string][]string,
) {
	sessions := p.vcs.runtime()
	type groupState struct {
		target vcsTarget
		caps   map[string]int
		tool   []string
		items  []vcsRemovalItem
	}
	groups := make(map[string]*groupState, len(reserved))
	var groupOrder []string
	for _, t := range reserved {
		key := t.id + "\x00" + t.root.ID
		toolCmds := p.vcs.toolCommands(t.window.Vcs)
		if len(toolCmds) == 0 {
			toolCmds = toolByVcs[t.root.Vcs]
		}
		groups[key] = &groupState{target: t, caps: t.view.capabilities, tool: toolCmds}
		groupOrder = append(groupOrder, key)
	}
	var diskItems []vcsRemovalItem
	for _, item := range items {
		if !item.isPlugin {
			diskItems = append(diskItems, item)
			continue
		}
		key := item.targetID + "\x00" + item.root.ID
		groups[key].items = append(groups[key].items, item)
	}
	reconcileKernel := a.kernel
	reconcileByPath := make(map[string][]deletedGitSelection, len(items))
	for _, item := range items {
		if _, seen := reconcileByPath[item.fullPath]; seen {
			continue
		}
		reconcileByPath[item.fullPath] = p.captureDeletedGitSelection([]string{item.fullPath})
	}

	a.background(p, vcsWriteTimeout, func(ctx context.Context) func(*App) {
		snapshot.take(ctx, "beforeDelete", paths, nil)
		if ctx.Err() != nil {
			// log-exempt: 用户取消：项目已取消这次操作，释放删除占用并保留文件。
			return func(a *App) {
				for _, t := range reserved {
					if a.projectHasVcsWindow(p, t) {
						t.view.busy = ""
					}
				}
				p.tree.endRemoval(paths)
			}
		}
		failed := 0
		var reason error
		var vcsFailure error
		var removed []string
		var touchedTargets []vcsTarget

		for _, key := range groupOrder {
			g := groups[key]
			caps, status, supported, err := a.ensureVcsFileOpsCapabilitiesAndStatus(ctx, reconcileKernel, p, sessions, g.target.window, g.target.root, g.tool, g.caps)
			g.caps = caps
			if err != nil {
				failed += len(g.items)
				reason = err
				vcsFailure = err
				continue
			}
			if !supported {
				diskItems = append(diskItems, g.items...)
				continue
			}
			if status != nil && status.Truncated {
				failed += len(g.items)
				reason = errVcsStatusTruncated
				vcsFailure = errVcsStatusTruncated
				continue
			}
			var trackedItems []vcsRemovalItem
			var trackedRels []string
			for _, item := range g.items {
				if vcsPathIsUnversioned(status, item.rel) {
					diskItems = append(diskItems, item)
					continue
				}
				trackedItems = append(trackedItems, item)
				trackedRels = append(trackedRels, item.rel)
			}
			if len(trackedRels) == 0 {
				continue
			}
			touchedTargets = append(touchedTargets, g.target)
			call := vcsBuildCall(g.tool, g.target.window, g.target.root, core.VcsFileOperation, map[string]any{
				"kind":  "delete",
				"paths": vcsSortedUniquePaths(trackedRels),
			}, vcsWriteTimeout)
			_, opCaps, opErr := a.runVcs(ctx, reconcileKernel, p, sessions, call)
			if opCaps != nil {
				g.caps = opCaps
			}
			if opErr != nil {
				failed += len(trackedItems)
				reason = opErr
				vcsFailure = opErr
				continue
			}
			for _, item := range trackedItems {
				removed = append(removed, item.wsPath)
			}
		}

		diskRemoved := false
		for _, item := range diskItems {
			if err := remove(item.fullPath); err != nil {
				failed++
				if vcsFailure == nil {
					reason = err
				}
			} else {
				removed = append(removed, item.wsPath)
				diskRemoved = true
			}
		}
		var finalGroups []deletedGitSelection
		for _, item := range diskItems {
			finalGroups = append(finalGroups, reconcileByPath[item.fullPath]...)
		}
		reconcileErr := reconcileDeletedGitSelections(ctx, reconcileKernel, mergeDeletedGitSelections(finalGroups))

		return func(a *App) {
			for _, g := range groups {
				if a.projectHasVcsWindow(p, g.target) {
					g.target.view.busy = ""
				}
				a.cacheVcsCapabilities(p, g.target, g.caps)
			}
			_, removedDocs := a.removalPaths(p, removed)
			a.closeOpenDocuments(p, removedDocs)
			for _, rel := range removed {
				a.relocateDirectoryRules(p, rel, "")
			}
			finalFailure := failure
			if vcsFailure != nil {
				text := a.vcsFailureText(vcsFailure)
				finalFailure = func(i18n.Language, string) string { return text }
			}
			a.finishRemoval(p, paths, parents, performed, failed, reason, finalFailure, reconcileErr)
			for _, t := range touchedTargets {
				a.refreshVcsAfterFileOp(p, t)
			}
			if diskRemoved {
				a.refreshActiveVcsStatuses(p)
			}
		}
	})
}

func (a *App) addVcsPaths(p *project, t vcsTarget, paths []string, surface actionSurface) {
	clean := vcsSortedUniquePaths(paths)
	if p == nil || p.safeMode() || !p.stillShows(t) || len(clean) == 0 {
		return
	}
	if t.view.isBusy() {
		a.notify(i18n.Shared(a.language(), "native.waitForTheRunningVersionControlActionToFinish"))
		return
	}
	if !t.view.can(core.VcsCapabilityFileOperations) {
		a.operationRejected("vcs_file_operation", "unsupported_capability")
		a.notifyError(i18n.Shared(a.language(), "native.thisVersionControlProviderDoesNotSupportThisAction"))
		return
	}
	if p.vcs.detection.Truncated || t.state.status == nil || t.state.status.Truncated {
		a.operationRejected("vcs_file_operation", "status_truncated")
		a.notifyError(i18n.Shared(a.language(), "desktop.vcs.fileOps.statusTruncated"))
		return
	}
	for _, rel := range clean {
		ch := t.state.change(rel)
		if ch == nil || ch.Status != "unversioned" {
			a.operationRejected("vcs_file_operation", "not_unversioned")
			return
		}
	}
	a.performed("vcs.fileOperation.add", surface)
	t.view.busy, t.view.notice, t.view.failure = core.VcsFileOperation, "", ""
	snap := a.captureVcsFileOpSnapshot(p, true)
	call := p.vcs.call(t.window, t.root, core.VcsFileOperation, map[string]any{
		"kind":  "add",
		"paths": clean,
	}, vcsWriteTimeout)
	sessions := p.vcs.runtime()
	kernel := a.kernel
	a.background(p, vcsWriteTimeout, func(ctx context.Context) func(*App) {
		if err := a.verifyVcsPathsOwned(ctx, kernel, p.root, t.root, snap, clean); err != nil {
			return func(a *App) {
				if !a.projectHasVcsWindow(p, t) {
					return
				}
				t.view.busy = ""
				a.operationRejected("vcs_file_operation", "ownership_changed")
				t.view.failure = i18n.Shared(a.language(), "vcs.commitFiles.ownershipChanged")
				a.notifyError(t.view.failure)
			}
		}
		_, caps, err := a.runVcs(ctx, kernel, p, sessions, call)
		return func(a *App) {
			if !a.projectHasVcsWindow(p, t) {
				return
			}
			t.view.busy = ""
			if caps != nil {
				t.view.capabilities = caps
			}
			if err != nil {
				t.view.failure = a.vcsFailureText(err)
				a.operationFailed("vcs_file_operation", documentLogError(err))
				a.notifyError(t.view.failure)
			} else {
				t.view.notice = i18n.SharedFormat(a.language(), "desktop.vcs.fileOps.added", map[string]string{"provider": t.window.DisplayName})
			}
			a.refreshVcsAfterFileOp(p, t)
		}
	})
}

func (a *App) openVcsDeleteDialog(p *project, t vcsTarget, paths []string, tracked bool) {
	clean := vcsSortedUniquePaths(paths)
	if p == nil || p.safeMode() || !p.stillShows(t) || len(clean) == 0 {
		return
	}
	t.view.deleteModal = &vcsDeleteModal{
		rootID:     t.root.ID,
		generation: p.vcs.generation,
		paths:      clean,
		tracked:    tracked,
	}
}

func (a *App) drawVcsDeleteDialog(p *project, t vcsTarget) {
	lang, view := a.language(), t.view
	modal := view.deleteModal
	if modal == nil {
		return
	}
	open, confirmed := true, false
	desc := i18n.Shared(lang, "desktop.vcs.fileOps.trashWarning")
	confirmLabel := i18n.Shared(lang, "desktop.files.moveToTrash")
	if modal.tracked {
		desc = i18n.Shared(lang, "vcs.commitFiles.vcsDeleteWarning")
		confirmLabel = i18n.Shared(lang, "ui.delete")
	}
	spec := ui.ModalSpec{Width: 440, Description: desc}
	closed := ui.Modal(&open, i18n.Shared(lang, "vcs.commitFiles.deleteTitle"), spec, func() {
		ui.Column().FillWidth().Gap(4).Children(func() {
			for index, rel := range modal.paths {
				if index == vcsRollbackShown {
					ui.Text(i18n.SharedFormat(lang, "native.arg1FilesSelected", map[string]string{"arg1": strconv.Itoa(len(modal.paths))})).Muted()
					break
				}
				ui.Text(rel).Color(a.colors.Text).Ellipsis()
			}
		})
	}, func() {
		if ui.Button(i18n.Shared(lang, "desktop.files.cancel")).Outline().Clicked() {
			open = false
		}
		if ui.Button(confirmLabel).Danger().Disabled(view.isBusy()).Clicked() {
			confirmed = true
		}
	})
	switch {
	case confirmed && !view.isBusy():
		chosen := *modal
		ui.After(func() {
			view.deleteModal = nil
			a.deleteVcsPaths(p, t, chosen)
		})
	case closed || !open:
		ui.After(func() { view.deleteModal = nil })
	}
}

func (a *App) deleteVcsPaths(p *project, t vcsTarget, modal vcsDeleteModal) {
	if p == nil || p.safeMode() || !p.stillShows(t) || p.vcs.generation != modal.generation || t.root.ID != modal.rootID || len(modal.paths) == 0 {
		return
	}
	if t.view.isBusy() {
		a.notify(i18n.Shared(a.language(), "native.waitForTheRunningVersionControlActionToFinish"))
		return
	}
	if modal.tracked && !t.view.can(core.VcsCapabilityFileOperations) {
		a.operationRejected("vcs_delete", "unsupported_capability")
		a.notifyError(i18n.Shared(a.language(), "native.thisVersionControlProviderDoesNotSupportThisAction"))
		return
	}
	fullPaths := make([]string, len(modal.paths))
	for i, rel := range modal.paths {
		fullPaths[i] = filepath.Join(t.root.Path, filepath.FromSlash(rel))
	}
	docs, docErr := a.vcsDocumentsUnder(p, t.root.Path, modal.paths)
	if docErr != nil {
		a.operationFailed("vcs_delete", documentLogError(docErr))
		t.view.failure = a.vcsFailureText(docErr)
		a.notifyError(t.view.failure)
		return
	}
	for _, d := range docs {
		if d.dirty() || d.saving || (d.view != nil && d.view.IsComposing()) {
			a.operationRejected("vcs_delete", "dirty_document")
			t.view.failure = i18n.Shared(a.language(), "desktop.vcs.fileOps.dirtyDocument")
			a.notifyError(t.view.failure)
			return
		}
	}

	a.performed("vcs.fileOperation.delete", surfaceButton)
	t.view.busy, t.view.notice, t.view.failure = core.VcsFileOperation, "", ""
	snap := a.captureVcsFileOpSnapshot(p, true)
	snapshot := a.prepareHistorySnapshot(p)
	var trackedCall vcsCall
	if modal.tracked {
		trackedCall = p.vcs.call(t.window, t.root, core.VcsFileOperation, map[string]any{
			"kind":  "delete",
			"paths": modal.paths,
		}, vcsWriteTimeout)
	}
	sessions := p.vcs.runtime()
	kernel := a.kernel
	a.background(p, vcsWriteTimeout, func(ctx context.Context) func(*App) {
		if err := a.verifyVcsPathsOwned(ctx, kernel, p.root, t.root, snap, modal.paths); err != nil {
			return func(a *App) {
				if !a.projectHasVcsWindow(p, t) {
					return
				}
				t.view.busy = ""
				a.operationRejected("vcs_delete", "ownership_changed")
				t.view.failure = i18n.Shared(a.language(), "vcs.commitFiles.ownershipChanged")
				a.notifyError(t.view.failure)
			}
		}
		parentDirs, dirErr := vcsParentDirsInsideWorkspace(p.root, fullPaths)
		if dirErr != nil {
			return func(a *App) {
				a.finishVcsDelete(p, t, parentDirs, nil, nil, nil, dirErr, modal.tracked)
			}
		}
		wsHistoryPaths, wsErr := vcsWorkspacePathsInside(p.root, fullPaths)
		if wsErr != nil {
			return func(a *App) {
				a.finishVcsDelete(p, t, parentDirs, nil, nil, nil, wsErr, modal.tracked)
			}
		}
		if len(wsHistoryPaths) > 0 {
			snapshot.take(ctx, "beforeDelete", wsHistoryPaths, nil)
		}
		if ctx.Err() != nil {
			// log-exempt: 用户取消：项目已取消这次操作，释放忙碌状态并保留文件。
			return func(a *App) {
				if a.projectHasVcsWindow(p, t) {
					t.view.busy = ""
				}
			}
		}
		if modal.tracked {
			_, caps, err := a.runVcs(ctx, kernel, p, sessions, trackedCall)
			var removedRels []string
			var relocateWS []string
			if err == nil {
				removedRels = modal.paths
				relocateWS = wsHistoryPaths
			}
			return func(a *App) {
				a.finishVcsDelete(p, t, parentDirs, relocateWS, removedRels, caps, err, true)
			}
		}
		var removedFull []string
		var removedRels []string
		var trashErr error
		for i, full := range fullPaths {
			if err := verifyTrashParentInsideRoot(t.root.Path, full); err != nil {
				trashErr = err
				break
			}
			if err := treeMoveToTrash(full); err != nil {
				trashErr = err
				break
			}
			removedFull = append(removedFull, full)
			removedRels = append(removedRels, modal.paths[i])
		}
		var relocateWS []string
		if len(removedFull) > 0 {
			var relErr error
			relocateWS, relErr = vcsWorkspacePathsInside(p.root, removedFull)
			if relErr != nil && trashErr == nil {
				trashErr = relErr
			}
		}
		return func(a *App) {
			a.finishVcsDelete(p, t, parentDirs, relocateWS, removedRels, nil, trashErr, false)
		}
	})
}

func (a *App) finishVcsDelete(p *project, t vcsTarget, parentDirs, relocateWS, removedRels []string, caps map[string]int, err error, tracked bool) {
	if !a.projectHasVcsWindow(p, t) {
		return
	}
	t.view.busy = ""
	if caps != nil {
		t.view.capabilities = caps
	}
	if len(removedRels) > 0 {
		docs, docErr := a.vcsDocumentsUnder(p, t.root.Path, removedRels)
		if docErr != nil {
			a.operationFailed("vcs_delete", documentLogError(docErr))
		} else {
			a.closeOpenDocuments(p, docs)
		}
	}
	for _, rel := range relocateWS {
		a.relocateDirectoryRules(p, rel, "")
	}
	for _, dir := range parentDirs {
		a.listTree(p, dir)
	}
	if err != nil {
		if tracked {
			t.view.failure = a.vcsFailureText(err)
		} else {
			t.view.failure = trashFailedText(a.language(), treeErrorReason(err))
		}
		a.operationFailed("vcs_delete", documentLogError(err))
		a.notifyError(t.view.failure)
	} else if tracked {
		t.view.notice = i18n.SharedFormat(a.language(), "desktop.vcs.fileOps.deleted", map[string]string{"provider": t.window.DisplayName})
	}
	a.refreshVcsAfterFileOp(p, t)
}

func (a *App) vcsDocumentsUnder(p *project, rootPath string, rels []string) ([]*document, error) {
	if p == nil || len(rels) == 0 {
		return nil, nil
	}
	canonRoot := canonicalEvalPath(rootPath)
	var docs []*document
	for _, d := range p.docs.list {
		if d.virtual || d.path == "" {
			continue
		}
		docRel, ok := cleanRelativeSlash(rootPath, d.path)
		if !ok {
			resolvedDir, dirErr := resolveExistingDirSymlinks(filepath.Dir(filepath.Clean(d.path)))
			if dirErr != nil {
				return nil, dirErr
			}
			resolvedDoc := filepath.Join(resolvedDir, filepath.Base(d.path))
			docRel, ok = cleanRelativeSlash(canonRoot, resolvedDoc)
		}
		if !ok || docRel == "" {
			continue
		}
		if slices.ContainsFunc(rels, func(rel string) bool {
			return docRel == rel || strings.HasPrefix(docRel, rel+"/")
		}) {
			docs = append(docs, d)
		}
	}
	return docs, nil
}

func vcsWorkspacePathsInside(workspaceRoot string, fullPaths []string) ([]string, error) {
	var out []string
	for _, full := range fullPaths {
		rel, _, inside, err := vcsWorkspaceRelativePath(workspaceRoot, full)
		if err != nil {
			return nil, err
		}
		if inside && rel != "" {
			out = append(out, rel)
		}
	}
	return out, nil
}

func verifyTrashParentInsideRoot(rootPath, full string) error {
	realRoot, err := filepath.EvalSymlinks(rootPath)
	if err != nil {
		return err
	}
	parent := filepath.Dir(full)
	realParent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return err
	}
	if realParent == realRoot {
		return nil
	}
	if _, ok := cleanRelativeSlash(realRoot, realParent); !ok {
		return errors.New("path leaves working copy")
	}
	return nil
}

func (a *App) verifyVcsPathsOwned(ctx context.Context, kernel Kernel, workspaceRoot string, expectedRoot core.VcsRoot, snap vcsFileOpSnapshot, rels []string) error {
	vcsK, hasVcsK := kernel.(vcsKernel)
	ownerK, hasOwnerK := kernel.(vcsOwnerKernel)
	if !hasVcsK || !hasOwnerK {
		return errors.ErrUnsupported
	}
	detectCtx, cancel := context.WithTimeout(ctx, vcsReadTimeout)
	defer cancel()
	detection, err := vcsDetectRootsSync(detectCtx, vcsK, workspaceRoot, snap, true)
	if err != nil {
		return err
	}
	if detection.Truncated {
		return errors.New("truncated root detection")
	}
	rootIDs, ambigIDs := vcsDetectionIDs(detection.Roots, detection.Ambiguous)
	wsPaths := make([]string, len(rels))
	for i, rel := range rels {
		full := filepath.Join(expectedRoot.Path, filepath.FromSlash(rel))
		wsSlash, _, inside, wsErr := vcsWorkspaceRelativePath(workspaceRoot, full)
		if wsErr != nil {
			return wsErr
		}
		if !inside {
			// Enclosing workspace paths still must not cross out of expectedRoot.
			if _, ok := cleanRelativeSlash(expectedRoot.Path, full); !ok {
				return errors.New("path outside expected working copy")
			}
			continue
		}
		if vcsPathHasNestedOrAmbiguousScope(wsSlash, detection) {
			return errors.New("nested or ambiguous working copy")
		}
		wsPaths[i] = wsSlash
	}
	var checkPaths []string
	for _, ws := range wsPaths {
		if ws != "" {
			checkPaths = append(checkPaths, ws)
		}
	}
	if len(checkPaths) > 0 {
		owners, err := ownerK.VcsOwnerOf(detectCtx, rootIDs, ambigIDs, checkPaths)
		if err != nil {
			return err
		}
		if len(owners) != len(checkPaths) {
			return errors.New("incomplete ownership result")
		}
		for i := range checkPaths {
			if owners[i].Root == nil || *owners[i].Root != expectedRoot.ID {
				return errors.New("ownership changed")
			}
		}
	}
	// Ensure symlinked parent directories inside expectedRoot haven't escaped expectedRoot.
	canonExpected := canonicalEvalPath(expectedRoot.Path)
	for _, rel := range rels {
		full := filepath.Join(expectedRoot.Path, filepath.FromSlash(rel))
		if _, err := os.Lstat(full); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		resolvedParent, dirErr := resolveExistingDirSymlinks(filepath.Dir(full))
		if dirErr != nil {
			return dirErr
		}
		if resolvedParent != canonExpected {
			if _, ok := cleanRelativeSlash(canonExpected, resolvedParent); !ok {
				return errors.New("path leaves working copy")
			}
		}
	}
	return nil
}
