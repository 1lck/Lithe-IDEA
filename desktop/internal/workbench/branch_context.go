package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/filelock"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

// branchContextFile stores per-branch editor tab layouts, active selections, pinned tabs,
// carets, and scroll offsets in the user's writable preferences directory, bounded per
// project and across projects so switching branches restores each branch's editing context.
const branchContextFile = "branch-contexts.json"

const (
	branchContextLockFile        = branchContextFile + ".lock"
	branchContextSaveTimeout     = 5 * time.Second
	branchContextProjectLimit    = 40
	branchContextPerProjectLimit = 32
)

type branchContextKey struct {
	dir    string
	root   string
	branch string
}

var (
	branchContextMu      sync.Mutex
	branchContextSeq     uint64
	branchContextWritten = map[branchContextKey]uint64{}
)

func nextBranchContextSeq() uint64 {
	branchContextMu.Lock()
	defer branchContextMu.Unlock()
	branchContextSeq++
	return branchContextSeq
}

// branchContextTransition captures the departing branch's editor context on the window thread
// before a branch switch begins, then saves it and loads the target branch's saved context off
// the window thread.
type branchContextTransition struct {
	prefs       *store.Store
	projectRoot string
	fromBranch  string
	session     savedEditorSession
	hasSession  bool
	track       bool
	seq         uint64
	now         time.Time
}

func (a *App) beginBranchContextTransition(p *project, repoRoot string) branchContextTransition {
	if a.store == nil || p == nil || p.standalone || p.remote != nil || !p.git.isRepository() {
		return branchContextTransition{}
	}
	if repoRoot != p.git.repositoryRoot(p.root) {
		return branchContextTransition{}
	}
	session, hasSession := captureEditorSession(p)
	return branchContextTransition{
		prefs:       a.store,
		projectRoot: p.root,
		fromBranch:  p.git.branch(),
		session:     session,
		hasSession:  hasSession,
		track:       true,
		seq:         nextBranchContextSeq(),
		now:         a.now(),
	}
}

func (t branchContextTransition) saveDeparting(ctx context.Context) (loadErr, saveErr error) {
	if !t.track || t.prefs == nil || t.fromBranch == "" || t.fromBranch == "detached" {
		return nil, nil
	}
	saveCtx, cancel := context.WithTimeout(ctx, branchContextSaveTimeout)
	defer cancel()
	return writeBranchContext(saveCtx, t.prefs, t.projectRoot, t.fromBranch, t.session, t.hasSession, t.now, t.seq)
}

func (t branchContextTransition) loadTarget(ctx context.Context, targetBranch string) (savedEditorSession, bool, error) {
	if !t.track || t.prefs == nil || targetBranch == "" || targetBranch == "detached" || targetBranch == t.fromBranch {
		return savedEditorSession{}, false, nil
	}
	loadCtx, cancel := context.WithTimeout(ctx, branchContextSaveTimeout)
	defer cancel()
	return loadBranchContext(loadCtx, t.prefs, t.projectRoot, targetBranch)
}

func (a *App) logBranchContextErrors(loadErr, saveErr, targetErr error) {
	if loadErr != nil {
		a.backgroundFailed("branch_context_load", documentLogError(loadErr))
	}
	if saveErr != nil {
		a.backgroundFailed("branch_context_save", documentLogError(saveErr))
	}
	if targetErr != nil {
		a.backgroundFailed("branch_context_load", documentLogError(targetErr))
	}
}

func writeBranchContext(ctx context.Context, prefs *store.Store, projectRoot, branch string, session savedEditorSession, ok bool, now time.Time, seq uint64) (loadErr, saveErr error) {
	if prefs == nil || projectRoot == "" || branch == "" || branch == "detached" {
		return nil, nil
	}
	branchContextMu.Lock()
	defer branchContextMu.Unlock()
	key := branchContextKey{dir: prefs.Dir(), root: projectRoot, branch: branch}
	if seq < branchContextWritten[key] {
		return nil, nil
	}
	if err := os.MkdirAll(prefs.Dir(), 0o700); err != nil {
		return nil, err
	}
	release, err := filelock.Acquire(ctx, prefs.Path(branchContextLockFile))
	if err != nil {
		return nil, err
	}
	defer func() {
		if releaseErr := release(); releaseErr != nil {
			if saveErr != nil {
				saveErr = errors.Join(saveErr, releaseErr)
			} else {
				saveErr = releaseErr
			}
		}
	}()
	if seq < branchContextWritten[key] {
		return nil, nil
	}
	all := map[string]map[string]savedEditorSession{}
	if _, err := prefs.Load(branchContextFile, &all); err != nil {
		loadErr = err
		all = map[string]map[string]savedEditorSession{}
	}
	if unread := prefs.Unread(branchContextFile); unread != nil && loadErr == nil {
		loadErr = unread
	}
	if ok {
		if all[projectRoot] == nil {
			all[projectRoot] = map[string]savedEditorSession{}
		}
		session.SavedAt = now
		all[projectRoot][branch] = session
	} else if branches := all[projectRoot]; branches != nil {
		delete(branches, branch)
		if len(branches) == 0 {
			delete(all, projectRoot)
		}
	}
	pruneBranchContexts(all)
	if err := prefs.Save(branchContextFile, all); err != nil {
		return loadErr, err
	}
	branchContextWritten[key] = seq
	return loadErr, nil
}

func loadBranchContext(ctx context.Context, prefs *store.Store, projectRoot, branch string) (savedEditorSession, bool, error) {
	if prefs == nil || projectRoot == "" || branch == "" || branch == "detached" {
		return savedEditorSession{}, false, nil
	}
	branchContextMu.Lock()
	defer branchContextMu.Unlock()
	all := map[string]map[string]savedEditorSession{}
	found, err := prefs.Load(branchContextFile, &all)
	if err != nil {
		return savedEditorSession{}, false, err
	}
	unread := prefs.Unread(branchContextFile)
	if !found {
		return savedEditorSession{}, false, unread
	}
	branches := all[projectRoot]
	if branches == nil {
		return savedEditorSession{}, false, unread
	}
	session, ok := branches[branch]
	if !ok || len(session.Groups) == 0 {
		return savedEditorSession{}, false, unread
	}
	filtered, ok := filterExistingBranchContextFiles(ctx, projectRoot, session)
	if !ok {
		return savedEditorSession{}, false, unread
	}
	return filtered, true, unread
}

func filterExistingBranchContextFiles(ctx context.Context, projectRoot string, session savedEditorSession) (savedEditorSession, bool) {
	root, err := os.OpenRoot(projectRoot)
	if err != nil {
		return savedEditorSession{}, false
	}
	defer root.Close()
	cloned := cloneSavedEditorSession(session)
	var keptGroups []savedEditorGroup
	for _, g := range cloned.Groups {
		if ctx.Err() != nil {
			return savedEditorSession{}, false
		}
		var files []savedEditorFile
		selectedPresent := false
		for _, f := range g.Files {
			rel := filepath.FromSlash(f.Path)
			abs := filepath.Join(projectRoot, rel)
			if _, inside := projectRelative(projectRoot, abs); !inside {
				continue
			}
			// root.Lstat rejects intermediate symlink escapes, file symlinks, directories, and
			// non-regular files so openFile never throws OpenFailed/ErrSymbolicLink toasts on switch.
			info, err := root.Lstat(rel)
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			files = append(files, f)
			if f.Path == g.Selected {
				selectedPresent = true
			}
		}
		if len(files) == 0 {
			continue
		}
		g.Files = files
		if !selectedPresent {
			g.Selected = files[0].Path
		}
		keptGroups = append(keptGroups, g)
	}
	if len(keptGroups) == 0 {
		return savedEditorSession{}, false
	}
	cloned.Groups = keptGroups
	return cloned, true
}

func renameBranchContext(ctx context.Context, prefs *store.Store, projectRoot, oldBranch, newBranch string, now time.Time) (loadErr, saveErr error) {
	if prefs == nil || projectRoot == "" || oldBranch == "" || newBranch == "" || oldBranch == newBranch {
		return nil, nil
	}
	seq := nextBranchContextSeq()
	return mutateBranchContexts(ctx, prefs, func(all map[string]map[string]savedEditorSession) bool {
		branches := all[projectRoot]
		if branches == nil {
			return false
		}
		session, ok := branches[oldBranch]
		if !ok {
			return false
		}
		delete(branches, oldBranch)
		session.SavedAt = now
		branches[newBranch] = session
		dir := prefs.Dir()
		branchContextWritten[branchContextKey{dir: dir, root: projectRoot, branch: oldBranch}] = seq
		branchContextWritten[branchContextKey{dir: dir, root: projectRoot, branch: newBranch}] = seq
		return true
	})
}

func deleteBranchContexts(ctx context.Context, prefs *store.Store, projectRoot string, deletedBranches []string) (loadErr, saveErr error) {
	if prefs == nil || projectRoot == "" || len(deletedBranches) == 0 {
		return nil, nil
	}
	seq := nextBranchContextSeq()
	return mutateBranchContexts(ctx, prefs, func(all map[string]map[string]savedEditorSession) bool {
		branches := all[projectRoot]
		if branches == nil {
			return false
		}
		changed := false
		dir := prefs.Dir()
		for _, branch := range deletedBranches {
			if _, ok := branches[branch]; ok {
				delete(branches, branch)
				branchContextWritten[branchContextKey{dir: dir, root: projectRoot, branch: branch}] = seq
				changed = true
			}
		}
		if len(branches) == 0 {
			delete(all, projectRoot)
		}
		return changed
	})
}

func mutateBranchContexts(ctx context.Context, prefs *store.Store, update func(map[string]map[string]savedEditorSession) bool) (loadErr, saveErr error) {
	branchContextMu.Lock()
	defer branchContextMu.Unlock()
	if err := os.MkdirAll(prefs.Dir(), 0o700); err != nil {
		return nil, err
	}
	release, err := filelock.Acquire(ctx, prefs.Path(branchContextLockFile))
	if err != nil {
		return nil, err
	}
	defer func() {
		if releaseErr := release(); releaseErr != nil {
			if saveErr != nil {
				saveErr = errors.Join(saveErr, releaseErr)
			} else {
				saveErr = releaseErr
			}
		}
	}()
	all := map[string]map[string]savedEditorSession{}
	found, err := prefs.Load(branchContextFile, &all)
	if err != nil {
		return err, nil
	}
	if unread := prefs.Unread(branchContextFile); unread != nil {
		loadErr = unread
	}
	if !found {
		return loadErr, nil
	}
	if !update(all) {
		return loadErr, nil
	}
	pruneBranchContexts(all)
	if err := prefs.Save(branchContextFile, all); err != nil {
		return loadErr, err
	}
	return loadErr, nil
}

func pruneBranchContexts(all map[string]map[string]savedEditorSession) {
	for root, branches := range all {
		if len(branches) == 0 {
			delete(all, root)
			continue
		}
		if len(branches) <= branchContextPerProjectLimit {
			continue
		}
		names := make([]string, 0, len(branches))
		for name := range branches {
			names = append(names, name)
		}
		slices.SortFunc(names, func(a, b string) int {
			return branches[b].SavedAt.Compare(branches[a].SavedAt)
		})
		for _, name := range names[branchContextPerProjectLimit:] {
			delete(branches, name)
		}
	}
	if len(all) <= branchContextProjectLimit {
		return
	}
	roots := make([]string, 0, len(all))
	newest := make(map[string]time.Time, len(all))
	for root, branches := range all {
		roots = append(roots, root)
		for _, session := range branches {
			if session.SavedAt.After(newest[root]) {
				newest[root] = session.SavedAt
			}
		}
	}
	slices.SortFunc(roots, func(a, b string) int {
		return newest[b].Compare(newest[a])
	})
	for _, root := range roots[branchContextProjectLimit:] {
		delete(all, root)
	}
}

// applyBranchContext closes clean saved project files from the departing branch and opens the
// target branch's saved editor session while leaving dirty, conflicted, virtual, scratch, and
// non-project tabs untouched.
func (a *App) applyBranchContext(p *project, target savedEditorSession, hasTarget bool) {
	if a.project != p || p == nil || !hasTarget || len(target.Groups) == 0 {
		return
	}
	for _, d := range slices.Clone(p.docs.list) {
		if d.virtual || d.tabless || d.scratch || d.dirty() || d.saving || d.conflicted {
			continue
		}
		if _, inside := projectRelative(p.root, d.path); !inside {
			continue
		}
		a.removeDocument(p, d)
	}
	a.applyEditorSession(p, target, true)
}

type smartCheckoutOutcome struct {
	root          string
	fromBranch    string
	targetBranch  string
	targetKind    string
	reason        string
	status        core.GitStatus
	statusErr     error
	opState       core.GitOperation
	opErr         error
	markers       []string
	markerErr     error
	stashErr      error
	switched      bool
	conflicts     []string
	keptStash     core.GitStash
	recoverable   bool
	generation    uint64
	targetSession savedEditorSession
	hasTarget     bool
	targetErr     error
}

func readTopStashOID(ctx context.Context, kernel Kernel, root string) (oid string, known bool, err error) {
	rk, ok := kernel.(gitReviewKernel)
	if !ok {
		return "", false, nil
	}
	stashes, err := rk.GitStashes(core.AutomaticRefresh(ctx), root)
	if err != nil {
		return "", false, err
	}
	if len(stashes) > 0 {
		return stashes[0].OID, true, nil
	}
	return "", true, nil
}

func inspectSmartCheckoutFailure(ctx context.Context, kernel Kernel, p *project, root string, ref core.GitReference, fromBranch string, beforeStashOID string, beforeStashKnown bool, checkoutErr error, remoteWorkspace bool, updatesProject bool, transition branchContextTransition) smartCheckoutOutcome {
	out := smartCheckoutOutcome{
		root:         root,
		fromBranch:   fromBranch,
		targetBranch: ref.ShortName,
		targetKind:   ref.Kind,
		reason:       checkoutErr.Error(),
	}
	if updatesProject {
		out.generation = p.gitStatusGeneration.Add(1)
	}
	out.status, out.statusErr = kernel.GitStatus(core.WithQueryCategory(core.AutomaticRefresh(ctx), core.GitQueryReload), root)
	if hk, ok := kernel.(historyKernel); ok {
		out.opState, out.opErr = hk.GitOperationState(core.AutomaticRefresh(ctx), root)
	}
	if ck, ok := kernel.(gitConflictKernel); ok && !remoteWorkspace {
		out.markers, out.markerErr = ck.GitConflictMarkers(core.AutomaticRefresh(ctx), root)
	}
	var stashes []core.GitStash
	if rk, ok := kernel.(gitReviewKernel); ok {
		stashes, out.stashErr = rk.GitStashes(core.AutomaticRefresh(ctx), root)
	}

	seenConflict := map[string]bool{}
	addConflicts := func(paths []string) {
		for _, path := range paths {
			if path != "" && !seenConflict[path] {
				seenConflict[path] = true
				out.conflicts = append(out.conflicts, path)
			}
		}
	}
	addConflicts(out.opState.ConflictedPaths)
	addConflicts(core.StashRestoreConflictsOf(checkoutErr))
	if out.statusErr == nil {
		for _, change := range out.status.Changes {
			if change.Conflicted {
				addConflicts([]string{change.Path})
			}
		}
		if out.opErr != nil || len(out.opState.ConflictedPaths) == 0 {
			out.opState.ConflictedPaths = slices.Clone(out.conflicts)
		}
	}
	slices.Sort(out.conflicts)

	stashRef := core.StashRestoreReferenceOf(checkoutErr)
	if stashRef != "" {
		out.keptStash.Reference = stashRef
		for _, entry := range stashes {
			if entry.Reference == stashRef {
				out.keptStash = entry
				break
			}
		}
	} else if beforeStashKnown && len(stashes) > 0 && stashes[0].OID != beforeStashOID {
		out.keptStash = stashes[0]
	}

	if out.statusErr == nil && out.status.Branch != "" {
		if ref.Kind == "tag" {
			out.switched = out.status.Branch == "detached"
		} else {
			out.switched = out.status.Branch != fromBranch
		}
	}
	out.recoverable = out.switched || len(out.conflicts) > 0 || out.keptStash.Reference != ""
	if out.switched {
		out.targetSession, out.hasTarget, out.targetErr = transition.loadTarget(ctx, out.status.Branch)
	}
	return out
}

func (a *App) applySmartCheckoutOutcome(p *project, out smartCheckoutOutcome) {
	if out.statusErr != nil {
		a.backgroundFailed("git_status", out.statusErr)
	}
	if out.opErr != nil {
		a.backgroundFailed("git_operation_state", out.opErr)
	}
	if out.markerErr != nil {
		a.backgroundFailed("git_conflict_markers", out.markerErr)
	}
	if out.stashErr != nil {
		a.backgroundFailed("git_stash_list", out.stashErr)
	}
	if out.targetErr != nil {
		a.backgroundFailed("branch_context_load", documentLogError(out.targetErr))
	}
	if !out.recoverable {
		a.notifyError(a.text.Branch.CheckoutFailed(out.reason))
		return
	}

	if out.root != p.git.repositoryRoot(p.root) {
		p.gitHistory.operationRoot = out.root
	} else {
		p.gitHistory.operationRoot = ""
	}
	p.gitHistory.operation = out.opState
	if out.markerErr == nil {
		p.gitHistory.markerPaths = out.markers
	}
	p.stash.loaded = false

	if out.statusErr == nil {
		if p.git.isRepository() && out.root == p.git.repositoryRoot(p.root) {
			if a.setGit(p, gitState{loaded: true, status: out.status}, out.generation) {
				a.gitStatusPublished(p)
			}
		} else {
			a.refreshNestedRepoStatuses(p)
		}
	}
	if p.log.started {
		a.loadLog(p)
	}
	if out.switched && out.hasTarget {
		a.applyBranchContext(p, out.targetSession, out.hasTarget)
	}
	b := &a.branch
	b.dialog = branchDialogRestoreFailure
	b.across = false
	b.restoreFailure = branchRestoreFailure{
		root:            out.root,
		fromBranch:      out.fromBranch,
		targetBranch:    out.targetBranch,
		currentBranch:   out.status.Branch,
		switched:        out.switched,
		reason:          out.reason,
		conflictedPaths: out.conflicts,
		markerPaths:     out.markers,
		stashRef:        out.keptStash.Reference,
		stashOID:        out.keptStash.OID,
		stashMessage:    out.keptStash.Message,
	}
}
