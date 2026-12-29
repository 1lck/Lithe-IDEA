package workbench

import (
	"context"
	"errors"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// vcsOwnerBatchLimit keeps each vcs.ownerOf request well within Core's 100,000-path cap.
const vcsOwnerBatchLimit = 50000

// vcsMaxOwnerPathBytes matches Core vcs::model::MAX_PATH_BYTES in is_root_relative.
const vcsMaxOwnerPathBytes = 4096

// vcsTreeStatusKey identifies one plugin VCS working copy whose status contributes tree colors.
type vcsTreeStatusKey struct {
	vcs    string
	rootID string
}

// vcsTreeEntry is one ownership-verified workspace-relative change path and its tree status letter.
type vcsTreeEntry struct {
	path   string
	letter string
}

// vcsTreeStatusState holds the ownership-filtered project-tree status maps for plugin VCS
// providers and for Git when a workspace also contains plugin VCS roots or ambiguous directories.
type vcsTreeStatusState struct {
	generation uint64
	trustRev   uint64
	roots      map[vcsTreeStatusKey][]vcsTreeEntry
	// merged maps workspace-relative paths (files and folded ancestor folders) to status letters.
	merged       treeStatus
	mergedDirect map[string]bool

	gitFiltered        treeStatus
	gitFilteredDirect  map[string]bool
	gitFilteredGen     uint64
	gitFilteredRev     uint64
	gitFilterRequestID uint64

	reconcileGen uint64
}

func (s *vcsTreeStatusState) clearProvider() {
	s.generation = 0
	s.trustRev = 0
	s.roots = nil
	s.merged = nil
	s.mergedDirect = nil
}

func (s *vcsTreeStatusState) clearGitFilter() {
	s.gitFiltered = nil
	s.gitFilteredDirect = nil
	s.gitFilteredGen = 0
	s.gitFilteredRev = 0
}

func (s *vcsTreeStatusState) clearAll() {
	s.clearProvider()
	s.clearGitFilter()
	s.reconcileGen++
	s.gitFilterRequestID++
}

func (s *vcsTreeStatusState) setRoot(vcsGen, trustRev uint64, key vcsTreeStatusKey, entries []vcsTreeEntry, ambiguous []core.VcsAmbiguous) {
	if s.generation != vcsGen || s.trustRev != trustRev {
		s.roots = nil
		s.generation = vcsGen
		s.trustRev = trustRev
	}
	if len(entries) == 0 {
		delete(s.roots, key)
	} else {
		if s.roots == nil {
			s.roots = map[vcsTreeStatusKey][]vcsTreeEntry{}
		}
		s.roots[key] = entries
	}
	s.rebuildMerged(ambiguous)
}

func (s *vcsTreeStatusState) rebuildMerged(ambiguous []core.VcsAmbiguous) {
	if len(s.roots) == 0 {
		s.merged = nil
		s.mergedDirect = nil
		return
	}
	keys := make([]vcsTreeStatusKey, 0, len(s.roots))
	total := 0
	for k, entries := range s.roots {
		keys = append(keys, k)
		total += len(entries)
	}
	slices.SortFunc(keys, func(a, b vcsTreeStatusKey) int {
		if a.vcs != b.vcs {
			return strings.Compare(a.vcs, b.vcs)
		}
		return strings.Compare(a.rootID, b.rootID)
	})
	all := make([]vcsTreeEntry, 0, total)
	for _, k := range keys {
		all = append(all, s.roots[k]...)
	}
	s.merged, s.mergedDirect = foldVcsTreeStatus(all, ambiguous)
}

// vcsTreeStatusLetter maps a contract VcsChange onto the palette letter used by treeStatusColor.
func vcsTreeStatusLetter(change core.VcsChange) string {
	if change.Status == "conflicted" || change.HasFlag("treeConflict") {
		return "!"
	}
	switch change.Status {
	case "modified", "typeChanged", "switched":
		return "M"
	case "renamed", "replaced":
		return "R"
	case "added", "copied":
		return "A"
	case "deleted", "missing":
		return "D"
	case "unversioned":
		return "?"
	case "ignored":
		return "I"
	}
	return ""
}

func vcsTreeStatusPropagates(letter string) bool {
	return letter != "" && letter != "I"
}

func vcsTreeStatusRank(letter string) int {
	switch letter {
	case "!":
		return 5
	case "M", "T", "C":
		return 4
	case "R", "A":
		return 3
	case "D":
		return 2
	case "?":
		return 1
	case "I":
		return 0
	}
	return -1
}

// foldVcsTreeStatus builds a project-tree status map from direct entries and folds propagating
// statuses onto ancestor folders while leaving unmapped ambiguous directories uncolored.
func foldVcsTreeStatus(entries []vcsTreeEntry, ambiguous []core.VcsAmbiguous) (treeStatus, map[string]bool) {
	if len(entries) == 0 {
		return nil, nil
	}
	ambiguousSet := make(map[string]bool, len(ambiguous))
	for _, dir := range ambiguous {
		ambiguousSet[dir.ID] = true
	}
	index := make(treeStatus, len(entries))
	direct := make(map[string]bool, len(entries))
	for _, entry := range entries {
		if entry.path == "" || entry.letter == "" {
			continue
		}
		if prev, seen := index[entry.path]; !seen || vcsTreeStatusRank(entry.letter) > vcsTreeStatusRank(prev) {
			index[entry.path] = entry.letter
		}
		direct[entry.path] = true
	}
	for _, entry := range entries {
		if entry.path == "" || !vcsTreeStatusPropagates(entry.letter) {
			continue
		}
		for dir := path.Dir(entry.path); dir != "." && dir != "/"; dir = path.Dir(dir) {
			if ambiguousSet[dir] || direct[dir] {
				continue
			}
			if prev, seen := index[dir]; !seen || vcsTreeStatusRank(entry.letter) > vcsTreeStatusRank(prev) {
				index[dir] = entry.letter
			}
		}
	}
	if len(index) == 0 {
		return nil, nil
	}
	return index, direct
}

// vcsEnclosingWorkspacePrefix computes the slash-terminated prefix of workspaceRoot inside
// rootPath (empty when both point to the same directory, including across symlink aliases).
func vcsEnclosingWorkspacePrefix(workspaceRoot, rootPath string) (string, bool, error) {
	if workspaceRoot == "" || rootPath == "" {
		return "", false, nil
	}
	cleanWS := filepath.Clean(workspaceRoot)
	cleanRoot := filepath.Clean(rootPath)
	if cleanRoot == cleanWS {
		return "", true, nil
	}
	if rel, ok := cleanRelativeSlash(cleanRoot, cleanWS); ok {
		return rel + "/", true, nil
	}
	realWS, err := filepath.EvalSymlinks(cleanWS)
	if err != nil {
		// log-exempt: 预期的缺失：工作区目录在磁盘上不存在时无法解析其符号链接别名，回退到词法路径比较。
		if !errors.Is(err, fs.ErrNotExist) {
			return "", false, err
		}
		realWS = ""
	}
	realRoot, err := filepath.EvalSymlinks(cleanRoot)
	if err != nil {
		// log-exempt: 预期的缺失：工作副本根目录在磁盘上不存在时无法解析其符号链接别名，回退到词法路径比较。
		if !errors.Is(err, fs.ErrNotExist) {
			return "", false, err
		}
		realRoot = ""
	}
	if realWS != "" && (cleanRoot == realWS || realRoot == realWS) {
		return "", true, nil
	}
	if realRoot != "" && realRoot == cleanWS {
		return "", true, nil
	}
	for _, pair := range [][2]string{
		{realRoot, realWS},
		{cleanRoot, realWS},
		{realRoot, cleanWS},
	} {
		if pair[0] == "" || pair[1] == "" {
			continue
		}
		if rel, ok := cleanRelativeSlash(pair[0], pair[1]); ok {
			return rel + "/", true, nil
		}
	}
	return "", false, nil
}

func isValidVcsOwnerPath(p string) bool {
	if p == "" || len(p) > vcsMaxOwnerPathBytes || strings.HasPrefix(p, "/") || strings.Contains(p, "\\") {
		return false
	}
	for _, r := range p {
		if unicode.IsControl(r) {
			return false
		}
	}
	segments := strings.Split(p, "/")
	if strings.HasSuffix(segments[0], ":") {
		return false
	}
	for _, segment := range segments {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

func vcsRootChangeWorkspacePath(root core.VcsRoot, enclosingPrefix string, hasEnclosingPrefix bool, changePath string) (string, bool) {
	clean := strings.TrimSuffix(changePath, "/")
	if !isValidVcsOwnerPath(clean) {
		return "", false
	}
	if root.ID == "" {
		return clean, true
	}
	if root.ID == ".." || strings.HasPrefix(root.ID, "../") {
		if !hasEnclosingPrefix {
			return "", false
		}
		if enclosingPrefix == "" {
			return clean, true
		}
		if clean == strings.TrimSuffix(enclosingPrefix, "/") {
			return "", false
		}
		rel, ok := strings.CutPrefix(clean, enclosingPrefix)
		if !ok || rel == "" {
			return "", false
		}
		return rel, isValidVcsOwnerPath(rel)
	}
	joined := path.Join(root.ID, clean)
	return joined, isValidVcsOwnerPath(joined)
}

func addVcsTreeCandidate(candidates []vcsTreeEntry, byPath map[string]int, wsPath, letter string) []vcsTreeEntry {
	if idx, seen := byPath[wsPath]; seen {
		if vcsTreeStatusRank(letter) > vcsTreeStatusRank(candidates[idx].letter) {
			candidates[idx].letter = letter
		}
		return candidates
	}
	byPath[wsPath] = len(candidates)
	return append(candidates, vcsTreeEntry{path: wsPath, letter: letter})
}

func filterOwnedVcsTreeEntries(ctx context.Context, kernel vcsOwnerKernel, candidates []vcsTreeEntry, detectedRoots []core.VcsRoot, ambiguous []core.VcsAmbiguous, allowRoot func(string) bool) ([]vcsTreeEntry, error) {
	if len(candidates) == 0 {
		return nil, nil
	}
	paths := make([]string, len(candidates))
	for i, c := range candidates {
		paths[i] = c.path
	}
	rootIDs, ambiguousIDs := vcsDetectionIDs(detectedRoots, ambiguous)
	owners, err := queryVcsOwnersChunked(ctx, kernel, rootIDs, ambiguousIDs, paths)
	if err != nil {
		return nil, err
	}
	kept := make([]vcsTreeEntry, 0, len(candidates))
	for i, owner := range owners {
		if owner.Root != nil && allowRoot(*owner.Root) {
			kept = append(kept, candidates[i])
		}
	}
	if len(kept) == 0 {
		return nil, nil
	}
	return kept, nil
}

func queryVcsOwnersChunked(ctx context.Context, kernel vcsOwnerKernel, rootIDs, ambiguousIDs, paths []string) ([]core.VcsFileOwner, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	owners := make([]core.VcsFileOwner, 0, len(paths))
	for start := 0; start < len(paths); start += vcsOwnerBatchLimit {
		end := min(start+vcsOwnerBatchLimit, len(paths))
		chunk, err := kernel.VcsOwnerOf(ctx, rootIDs, ambiguousIDs, paths[start:end])
		if err != nil {
			return nil, err
		}
		if len(chunk) != end-start {
			return nil, errors.New("vcs.ownerOf returned an unexpected number of entries")
		}
		owners = append(owners, chunk...)
	}
	return owners, nil
}

// buildVcsRootTreeEntries maps a provider's status changes into workspace-relative tree entries
// and retains only paths Core vcs.ownerOf attributes to root.
func buildVcsRootTreeEntries(ctx context.Context, kernel vcsOwnerKernel, workspaceRoot string, root core.VcsRoot, detectedRoots []core.VcsRoot, ambiguous []core.VcsAmbiguous, changes []core.VcsChange) ([]vcsTreeEntry, error) {
	if len(changes) == 0 || kernel == nil {
		return nil, nil
	}
	var enclosingPrefix string
	var hasEnclosingPrefix bool
	if root.ID == ".." || strings.HasPrefix(root.ID, "../") {
		var err error
		enclosingPrefix, hasEnclosingPrefix, err = vcsEnclosingWorkspacePrefix(workspaceRoot, root.Path)
		if err != nil {
			return nil, err
		}
		if !hasEnclosingPrefix {
			return nil, nil
		}
	}
	candidates := make([]vcsTreeEntry, 0, len(changes))
	byPath := make(map[string]int, len(changes))
	for _, change := range changes {
		letter := vcsTreeStatusLetter(change)
		if letter == "" {
			continue
		}
		wsPath, ok := vcsRootChangeWorkspacePath(root, enclosingPrefix, hasEnclosingPrefix, change.Path)
		if !ok {
			continue
		}
		candidates = addVcsTreeCandidate(candidates, byPath, wsPath, letter)
	}
	return filterOwnedVcsTreeEntries(ctx, kernel, candidates, detectedRoots, ambiguous, func(ownerRoot string) bool {
		return ownerRoot == root.ID
	})
}

// refreshGitTreeOwnership filters p.git.status through Core vcs.ownerOf whenever the workspace
// contains non-Git VCS roots or unmapped ambiguous directories, so Git never colors paths owned
// by a plugin provider or an ambiguous directory.
func (a *App) refreshGitTreeOwnership(p *project) {
	if p == nil || p.safeMode() || !p.vcs.detected || !p.vcs.hasNonGitScope() || !p.git.isRepository() {
		if p != nil {
			p.vcs.tree.clearGitFilter()
		}
		return
	}
	ownerKernel, ok := a.kernel.(vcsOwnerKernel)
	if !ok {
		p.vcs.tree.clearGitFilter()
		return
	}
	p.vcs.tree.gitFilterRequestID++
	reqID := p.vcs.tree.gitFilterRequestID
	vcsGen := p.vcs.generation
	gitRev := p.git.revision
	trustRev := p.trust.revision
	workspaceRoot := p.root
	repoRoot := p.git.status.RepositoryRoot
	changes := slices.Clone(p.git.status.Changes)
	ignoredPaths := slices.Clone(p.git.status.IgnoredPaths)
	detectedRoots := slices.Clone(p.vcs.detection.Roots)
	ambiguous := slices.Clone(p.vcs.detection.Ambiguous)

	a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		filtered, direct, err := filterGitTreeChangesByOwnership(ctx, ownerKernel, workspaceRoot, repoRoot, changes, ignoredPaths, detectedRoots, ambiguous)
		canceled := errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled)
		return func(a *App) {
			if p.safeMode() || p.vcs.generation != vcsGen || p.git.revision != gitRev || p.trust.revision != trustRev || p.vcs.tree.gitFilterRequestID != reqID {
				return
			}
			if err != nil {
				// log-exempt: 用户取消：被新状态刷新、信任变化或项目关闭取消的归属查询不是失败。
				if !canceled {
					a.backgroundFailed("vcs_tree_status_owner", documentLogError(err))
				}
				return
			}
			p.vcs.tree.gitFiltered = filtered
			p.vcs.tree.gitFilteredDirect = direct
			p.vcs.tree.gitFilteredGen = vcsGen
			p.vcs.tree.gitFilteredRev = gitRev
			a.invalidator.Invalidate()
		}
	})
}

func filterGitTreeChangesByOwnership(ctx context.Context, kernel vcsOwnerKernel, workspaceRoot, repoRoot string, changes []core.GitChange, ignoredPaths []string, detectedRoots []core.VcsRoot, ambiguous []core.VcsAmbiguous) (treeStatus, map[string]bool, error) {
	if len(changes) == 0 && len(ignoredPaths) == 0 {
		return nil, nil, nil
	}
	prefix, ok := treeStatusPrefix(workspaceRoot, repoRoot)
	if !ok {
		var err error
		prefix, ok, err = vcsEnclosingWorkspacePrefix(workspaceRoot, repoRoot)
		if err != nil || !ok {
			return nil, nil, err
		}
	}
	gitRoots := make(map[string]bool, len(detectedRoots))
	for _, r := range detectedRoots {
		if r.Vcs == "git" {
			gitRoots[r.ID] = true
		}
	}
	if len(gitRoots) == 0 {
		return nil, nil, nil
	}
	candidates := make([]vcsTreeEntry, 0, len(changes)+len(ignoredPaths))
	byPath := make(map[string]int, len(changes)+len(ignoredPaths))
	for _, change := range changes {
		letter := treeStatusLetter(change)
		if letter == "" {
			continue
		}
		rel, inProject := strings.CutPrefix(change.Path, prefix)
		if !inProject {
			continue
		}
		clean := strings.TrimSuffix(rel, "/")
		if !isValidVcsOwnerPath(clean) {
			continue
		}
		candidates = addVcsTreeCandidate(candidates, byPath, clean, letter)
	}
	for _, ignored := range ignoredPaths {
		rel, inProject := strings.CutPrefix(ignored, prefix)
		if !inProject {
			continue
		}
		clean := strings.TrimSuffix(rel, "/")
		if !isValidVcsOwnerPath(clean) {
			continue
		}
		candidates = addVcsTreeCandidate(candidates, byPath, clean, "I")
	}
	kept, err := filterOwnedVcsTreeEntries(ctx, kernel, candidates, detectedRoots, ambiguous, func(ownerRoot string) bool {
		return gitRoots[ownerRoot]
	})
	if err != nil {
		return nil, nil, err
	}
	filtered, direct := foldVcsTreeStatus(kept, ambiguous)
	return filtered, direct, nil
}

// reconcileVcsTreeStatus updates provider and Git tree ownership maps whenever root detection
// completes (including after ambiguous-directory mapping or marker changes).
func (a *App) reconcileVcsTreeStatus(p *project) {
	if p == nil || p.safeMode() {
		if p != nil {
			p.vcs.tree.clearAll()
			a.invalidator.Invalidate()
		}
		return
	}
	p.vcs.tree.reconcileGen++
	reconcileGen := p.vcs.tree.reconcileGen
	vcsGen := p.vcs.generation
	trustRev := p.trust.revision
	workspaceRoot := p.root
	detectedRoots := slices.Clone(p.vcs.detection.Roots)
	ambiguous := slices.Clone(p.vcs.detection.Ambiguous)

	type loadedRootSnapshot struct {
		viewID        string
		key           vcsTreeStatusKey
		root          core.VcsRoot
		changes       []core.VcsChange
		statusVersion uint64
	}
	var loaded []loadedRootSnapshot
	rootByKey := make(map[vcsTreeStatusKey]core.VcsRoot, len(detectedRoots))
	for _, root := range detectedRoots {
		if root.Vcs != "git" {
			rootByKey[vcsTreeStatusKey{vcs: root.Vcs, rootID: root.ID}] = root
		}
	}
	// Resolve each view's VCS from the catalog so root snapshots map cleanly to (vcs, rootID).
	windows := a.vcsWindowsShown()
	viewVcs := make(map[string]string, len(windows))
	for _, w := range windows {
		if w != nil {
			viewVcs[vcsItemID(w)] = w.Vcs
		}
	}
	for id, view := range p.vcs.views {
		if view == nil {
			continue
		}
		vcsName := viewVcs[id]
		if vcsName == "" {
			continue
		}
		for rootID, rootState := range view.roots {
			if rootState == nil || rootState.status == nil {
				continue
			}
			key := vcsTreeStatusKey{vcs: vcsName, rootID: rootID}
			root, ok := rootByKey[key]
			if !ok {
				continue
			}
			loaded = append(loaded, loadedRootSnapshot{
				viewID:        id,
				key:           key,
				root:          root,
				changes:       slices.Clone(rootState.status.Changes),
				statusVersion: rootState.statusVersion,
			})
		}
	}

	p.vcs.tree.clearProvider()
	p.vcs.tree.generation = vcsGen
	p.vcs.tree.trustRev = trustRev
	if ownerKernel, ok := a.kernel.(vcsOwnerKernel); ok && len(loaded) > 0 {
		a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
			nextRoots := make(map[vcsTreeStatusKey][]vcsTreeEntry, len(loaded))
			var firstErr error
			for _, item := range loaded {
				entries, err := buildVcsRootTreeEntries(ctx, ownerKernel, workspaceRoot, item.root, detectedRoots, ambiguous, item.changes)
				if err != nil {
					firstErr = err
					break
				}
				if len(entries) > 0 {
					nextRoots[item.key] = entries
				}
			}
			firstCanceled := firstErr != nil && (errors.Is(firstErr, context.Canceled) || errors.Is(ctx.Err(), context.Canceled))
			return func(a *App) {
				if p.safeMode() || p.vcs.generation != vcsGen || p.trust.revision != trustRev || p.vcs.tree.reconcileGen != reconcileGen {
					return
				}
				if firstErr != nil {
					// log-exempt: 用户取消：被新检测或项目关闭取消的归属重算不是失败。
					if !firstCanceled {
						a.backgroundFailed("vcs_tree_status_owner", documentLogError(firstErr))
					}
					return
				}
				for _, item := range loaded {
					view := p.vcs.views[item.viewID]
					if view == nil {
						continue
					}
					rootState := view.roots[item.key.rootID]
					if rootState == nil || rootState.statusVersion != item.statusVersion {
						continue
					}
					p.vcs.tree.setRoot(vcsGen, trustRev, item.key, nextRoots[item.key], p.vcs.detection.Ambiguous)
				}
				a.invalidator.Invalidate()
			}
		})
	}

	if p.vcs.hasNonGitScope() && p.git.isRepository() {
		a.refreshGitTreeOwnership(p)
	} else {
		p.vcs.tree.clearGitFilter()
	}
	a.invalidator.Invalidate()
}

func (p *project) treeVcsStatusEntry(nodePath string) (letter string, isDirect, ok bool) {
	if p == nil || nodePath == "" {
		return "", false, false
	}
	gitMap := p.git.tree
	var gitDirect map[string]bool
	// Before the first root detection finishes (p.vcs.detected == false), allow Git tree colors
	// directly so Git-only workspaces render immediately on open; reconcileVcsTreeStatus will filter
	// Git ownership once non-Git roots or ambiguous directories are found.
	usePlugin := !p.safeMode() && p.vcs.detected
	if usePlugin && p.vcs.hasNonGitScope() {
		if p.vcs.tree.gitFilteredGen == p.vcs.generation && p.vcs.tree.gitFilteredRev == p.git.revision {
			gitMap = p.vcs.tree.gitFiltered
			gitDirect = p.vcs.tree.gitFilteredDirect
		} else {
			// Ownership filtering is asynchronous: hide unfiltered Git colors until vcs.ownerOf
			// finishes so paths inside nested plugin roots or ambiguous directories do not flash
			// under Git ownership before invalidation applies the filtered map.
			gitMap = nil
		}
	}
	var pluginMap treeStatus
	var pluginDirect map[string]bool
	if usePlugin && p.vcs.tree.generation == p.vcs.generation && p.vcs.tree.trustRev == p.trust.revision {
		pluginMap = p.vcs.tree.merged
		pluginDirect = p.vcs.tree.mergedDirect
	}

	gitLetter, hasGit := gitMap[nodePath]
	pluginLetter, hasPlugin := pluginMap[nodePath]
	switch {
	case !hasGit && !hasPlugin:
		return "", false, false
	case hasGit && !hasPlugin:
		return gitLetter, gitDirect[nodePath], true
	case !hasGit && hasPlugin:
		return pluginLetter, pluginDirect[nodePath], true
	}
	gitIsDirect := gitDirect[nodePath]
	pluginIsDirect := pluginDirect[nodePath]
	if pluginIsDirect != gitIsDirect {
		if pluginIsDirect {
			return pluginLetter, true, true
		}
		return gitLetter, true, true
	}
	if vcsTreeStatusRank(pluginLetter) >= vcsTreeStatusRank(gitLetter) {
		return pluginLetter, pluginIsDirect, true
	}
	return gitLetter, gitIsDirect, true
}

// treeVcsStatus returns the effective VCS status letter for nodePath by merging Git and loaded
// plugin VCS provider statuses under Core ownership rules.
func (p *project) treeVcsStatus(nodePath string) (string, bool) {
	letter, _, ok := p.treeVcsStatusEntry(nodePath)
	return letter, ok
}

// treeNodeVcsStatus resolves the effective VCS status letter for a tree row, checking every
// directory in a compact-folder chain so higher-priority statuses on outer folders still surface.
func (p *project) treeNodeVcsStatus(n *treeNode) (string, bool) {
	if p == nil || n == nil || n.path == "" {
		return "", false
	}
	if n.head == nil || n.head == n {
		return p.treeVcsStatus(n.path)
	}
	bestLetter := ""
	bestDirect := false
	found := false
	for _, member := range p.tree.chain(n) {
		if member == nil || member.path == "" {
			continue
		}
		letter, direct, ok := p.treeVcsStatusEntry(member.path)
		if !ok {
			continue
		}
		rank := vcsTreeStatusRank(letter)
		bestRank := vcsTreeStatusRank(bestLetter)
		if !found || rank > bestRank || (rank == bestRank && direct && !bestDirect) {
			bestLetter = letter
			bestDirect = direct
			found = true
		}
	}
	return bestLetter, found
}
