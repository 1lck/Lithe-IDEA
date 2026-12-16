package workbench

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/filelock"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

const (
	// branchOrgFile stores per-repository pinned favorites and prefix-grouping preferences.
	branchOrgFile                = "branch-organization.json"
	branchOrgLockFile            = branchOrgFile + ".lock"
	branchOrgMaxRepos            = 128
	branchOrgMaxFavoritesPerRepo = 256
	branchOrgSaveTimeout         = 5 * time.Second
	branchFavoritesSectionKey    = "favorites"
)

type savedBranchOrganization struct {
	Favorites     []string  `json:"favorites,omitempty"`
	GroupByPrefix *bool     `json:"groupByPrefix,omitempty"`
	UpdatedAt     time.Time `json:"updatedAt,omitzero"`
}

type branchOrgPrefs struct {
	favorites     map[string]bool
	groupByPrefix bool
}

func defaultBranchOrgPrefs() branchOrgPrefs {
	return branchOrgPrefs{
		favorites:     map[string]bool{},
		groupByPrefix: true,
	}
}

func (o branchOrgPrefs) clone() branchOrgPrefs {
	return branchOrgPrefs{
		favorites:     cloneBoolMap(o.favorites),
		groupByPrefix: o.groupByPrefix,
	}
}

func cloneBoolMap(src map[string]bool) map[string]bool {
	out := make(map[string]bool, len(src))
	for k, v := range src {
		if v {
			out[k] = true
		}
	}
	return out
}

type branchOrgGen struct {
	fav   uint64
	group uint64
}

type branchOrgKey struct {
	dir  string
	root string
}

type branchOrgRefKey struct {
	dir      string
	root     string
	fullName string
}

var (
	branchOrgMu           sync.Mutex
	branchOrgSeq          uint64
	branchOrgWritten      = map[branchOrgKey]uint64{}
	branchOrgGroupWritten = map[branchOrgKey]uint64{}
	branchOrgRefWritten   = map[branchOrgRefKey]uint64{}
)

func nextBranchOrgSeq() uint64 {
	branchOrgMu.Lock()
	defer branchOrgMu.Unlock()
	branchOrgSeq++
	return branchOrgSeq
}

// branchOrgRepoKey returns a deterministic preference key for root without touching the filesystem
// on the window thread. Remote workspaces are scoped by connection identity and POSIX path.
func branchOrgRepoKey(p *project, root string) string {
	if root == "" {
		return ""
	}
	if p != nil && p.remote != nil {
		scope := p.remote.connectionID
		if scope == "" {
			scope = p.root
		}
		return "remote:" + scope + ":" + path.Clean(strings.ReplaceAll(root, "\\", "/"))
	}
	return filepath.Clean(root)
}

func (a *App) branchOrganization(p *project, root string) branchOrgPrefs {
	key := branchOrgRepoKey(p, root)
	if key != "" && a.branchOrg != nil {
		if prefs, ok := a.branchOrg[key]; ok {
			return prefs
		}
	}
	return defaultBranchOrgPrefs()
}

func (a *App) branchFavorite(p *project, root, fullName string) bool {
	if fullName == "" {
		return false
	}
	return a.branchOrganization(p, root).favorites[fullName]
}

func (a *App) branchGroupByPrefix(p *project, root string) bool {
	return a.branchOrganization(p, root).groupByPrefix
}

type branchOrgReadPlan struct {
	prefs               *store.Store
	orgKey              string
	seenFavGen          uint64
	seenGroupGen        uint64
	cachedFavs          map[string]bool
	cachedGroupByPrefix bool
}

func (a *App) prepareBranchOrgRead(p *project, root string) branchOrgReadPlan {
	orgKey := branchOrgRepoKey(p, root)
	var seen branchOrgGen
	var cachedFavs map[string]bool
	cachedGrouped := true
	if orgKey != "" {
		seen = a.branchOrgGen[orgKey]
		current := a.branchOrganization(p, root)
		cachedGrouped = current.groupByPrefix
		if seen.fav > 0 {
			cachedFavs = cloneBoolMap(current.favorites)
		}
	}
	return branchOrgReadPlan{
		prefs:               a.store,
		orgKey:              orgKey,
		seenFavGen:          seen.fav,
		seenGroupGen:        seen.group,
		cachedFavs:          cachedFavs,
		cachedGroupByPrefix: cachedGrouped,
	}
}

func (plan branchOrgReadPlan) loadFavorites() (branchOrgPrefs, error) {
	if plan.seenFavGen > 0 {
		return branchOrgPrefs{favorites: plan.cachedFavs, groupByPrefix: plan.cachedGroupByPrefix}, nil
	}
	return loadBranchOrganization(plan.prefs, plan.orgKey)
}

func (a *App) applyLoadedBranchOrganization(p *project, root string, loaded branchOrgPrefs, loadErr error, plan branchOrgReadPlan) {
	if loadErr != nil {
		a.backgroundFailed("branch_organization_load", documentLogError(loadErr))
	}
	orgKey := branchOrgRepoKey(p, root)
	if orgKey == "" {
		return
	}
	curGen := a.branchOrgGen[orgKey]
	if loadErr == nil {
		merged := a.branchOrganization(p, root).clone()
		changed := a.branchOrg == nil
		if !changed {
			_, had := a.branchOrg[orgKey]
			changed = !had
		}
		if plan.seenFavGen == 0 && curGen.fav == 0 {
			merged.favorites = cloneBoolMap(loaded.favorites)
			changed = true
		}
		if plan.seenGroupGen == 0 && curGen.group == 0 {
			merged.groupByPrefix = loaded.groupByPrefix
			changed = true
		}
		if changed {
			if a.branchOrg == nil {
				a.branchOrg = map[string]branchOrgPrefs{}
			}
			a.branchOrg[orgKey] = merged
		}
	}
	if curGen.fav != plan.seenFavGen {
		// User modified favorites while this read was in flight; re-project newly landed
		// references against the newer favorites without discarding in-memory preferences.
		a.reprojectBranchOrganization(p, root)
	}
}

func (a *App) logBranchOrgErrors(loadErr, saveErr error) {
	if loadErr != nil {
		a.backgroundFailed("branch_organization_load", documentLogError(loadErr))
	}
	if saveErr != nil {
		a.backgroundFailed("branch_organization_save", documentLogError(saveErr))
	}
}

func (a *App) toggleBranchFavorite(p *project, root string, r core.GitReference, surface actionSurface) {
	if p == nil || root == "" || r.FullName == "" {
		return
	}
	orgKey := branchOrgRepoKey(p, root)
	if orgKey == "" {
		return
	}
	a.performed("git.branch.favorite", surface)
	org := a.branchOrganization(p, root).clone()
	wanted := !org.favorites[r.FullName]
	if wanted {
		if len(org.favorites) >= branchOrgMaxFavoritesPerRepo {
			a.operationRejected("git_branch_favorite", "favorite_limit")
			return
		}
		org.favorites[r.FullName] = true
	} else {
		delete(org.favorites, r.FullName)
	}
	a.storeBranchOrg(orgKey, org, true, false)
	if prefs := a.store; prefs != nil {
		seq := nextBranchOrgSeq()
		now := a.now()
		fullName := r.FullName
		a.background(p, branchOrgSaveTimeout, func(ctx context.Context) func(*App) {
			saveCtx, cancel := context.WithTimeout(ctx, branchOrgSaveTimeout)
			defer cancel()
			loadErr, saveErr := saveBranchOrganizationFavorite(saveCtx, prefs, orgKey, fullName, wanted, now, seq)
			return func(a *App) {
				a.logBranchOrgErrors(loadErr, saveErr)
			}
		})
	}
	a.reprojectBranchOrganization(p, root)
}

func (a *App) toggleBranchGroupByPrefix(p *project, root string, surface actionSurface) {
	if p == nil || root == "" {
		return
	}
	orgKey := branchOrgRepoKey(p, root)
	if orgKey == "" {
		return
	}
	a.performed("git.branch.groupByPrefix", surface)
	org := a.branchOrganization(p, root).clone()
	wanted := !org.groupByPrefix
	org.groupByPrefix = wanted
	a.storeBranchOrg(orgKey, org, false, true)
	if prefs := a.store; prefs != nil {
		seq := nextBranchOrgSeq()
		now := a.now()
		a.background(p, branchOrgSaveTimeout, func(ctx context.Context) func(*App) {
			saveCtx, cancel := context.WithTimeout(ctx, branchOrgSaveTimeout)
			defer cancel()
			loadErr, saveErr := saveBranchOrganizationGroupByPrefix(saveCtx, prefs, orgKey, wanted, now, seq)
			return func(a *App) {
				a.logBranchOrgErrors(loadErr, saveErr)
			}
		})
	}
}

func (a *App) toggleBranchPopupFavoritesOnly(p *project) {
	if p == nil {
		return
	}
	a.performed("git.branch.favoritesOnly", surfaceButton)
	a.branch.favoritesOnly = !a.branch.favoritesOnly
}

func (a *App) toggleLogFavoritesOnly(p *project, surface actionSurface) {
	if p == nil {
		return
	}
	a.performed("git.branch.favoritesOnly", surface)
	p.log.favoritesOnly = !p.log.favoritesOnly
}

func (a *App) storeBranchOrg(orgKey string, org branchOrgPrefs, favChanged, groupChanged bool) {
	if a.branchOrg == nil {
		a.branchOrg = map[string]branchOrgPrefs{}
	}
	if a.branchOrgGen == nil {
		a.branchOrgGen = map[string]branchOrgGen{}
	}
	a.branchOrg[orgKey] = org
	gen := a.branchOrgGen[orgKey]
	if favChanged {
		gen.fav++
	}
	if groupChanged {
		gen.group++
	}
	a.branchOrgGen[orgKey] = gen
}

func (a *App) reprojectBranchOrganization(p *project, root string) {
	if p == nil || root == "" {
		return
	}
	orgKey := branchOrgRepoKey(p, root)
	if orgKey == "" {
		return
	}
	if a.branchOrgProjectGen == nil {
		a.branchOrgProjectGen = map[string]uint64{}
	}
	a.branchOrgProjectGen[orgKey]++
	projGen := a.branchOrgProjectGen[orgKey]
	favs := cloneBoolMap(a.branchOrganization(p, root).favorites)

	hasBranch := a.branch.loaded && a.branch.err == nil && branchOrgRepoKey(p, a.branchRoot(p)) == orgKey
	branchGen := a.branch.gen
	var branchRefs core.GitReferences
	if hasBranch {
		branchRefs = a.branch.refs
	}

	hasLog := p.log.started && !p.log.loading && p.log.err == nil && p.logHasRepository() && branchOrgRepoKey(p, p.logRepositoryRoot()) == orgKey
	logGen := p.log.gen
	var logRefs core.GitReferences
	if hasLog {
		logRefs = p.log.refs
	}

	var nestedID string
	var nestedRefs core.GitReferences
	nestedRefGen := p.nested.refGen
	if p.workspaceMode() {
		active := p.logRepoID()
		for _, repo := range p.workspaceRepositories() {
			if repo.id != active && branchOrgRepoKey(p, repo.root) == orgKey {
				if nr, ok := p.nested.references[repo.id]; ok && nr.err == nil {
					nestedID = repo.id
					nestedRefs = nr.refs
				}
				break
			}
		}
	}

	if !hasBranch && !hasLog && nestedID == "" {
		return
	}

	kernel := a.kernel
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		var branchSections, logSections, nestedSections [3]logSection
		var err error
		if hasBranch {
			branchSections, _, err = buildReferenceSections(ctx, kernel, branchRefs, favs)
		}
		if err == nil && hasLog {
			logSections, _, err = buildReferenceSections(ctx, kernel, logRefs, favs)
		}
		if err == nil && nestedID != "" {
			nestedSections, _, err = buildReferenceSections(ctx, kernel, nestedRefs, favs)
		}
		return func(a *App) {
			if a.project != p || a.branchOrgProjectGen[orgKey] != projGen {
				return
			}
			if err != nil {
				a.backgroundFailed("branch_organization_project", err)
				return
			}
			if hasBranch && a.branch.loaded && a.branch.gen == branchGen && branchOrgRepoKey(p, a.branchRoot(p)) == orgKey {
				a.branch.sections = branchSections
			}
			if hasLog && p.log.started && !p.log.loading && p.log.gen == logGen && branchOrgRepoKey(p, p.logRepositoryRoot()) == orgKey {
				p.log.sections = logSections
			}
			if nestedID != "" && p.nested.refGen == nestedRefGen {
				if nr, ok := p.nested.references[nestedID]; ok {
					nr.sections = nestedSections
					p.nested.references[nestedID] = nr
				}
			}
		}
	})
}

func (a *App) applyBranchFavoriteRename(p *project, root, oldFullName, newFullName string) {
	if p == nil || root == "" || oldFullName == "" || newFullName == "" || oldFullName == newFullName {
		return
	}
	orgKey := branchOrgRepoKey(p, root)
	if orgKey == "" {
		return
	}
	org := a.branchOrganization(p, root).clone()
	if !org.favorites[oldFullName] {
		return
	}
	delete(org.favorites, oldFullName)
	org.favorites[newFullName] = true
	a.storeBranchOrg(orgKey, org, true, false)
	a.reprojectBranchOrganization(p, root)
}

func (a *App) applyBranchFavoritesPruned(p *project, root string, removed []string) {
	if p == nil || root == "" || len(removed) == 0 {
		return
	}
	orgKey := branchOrgRepoKey(p, root)
	if orgKey == "" {
		return
	}
	org := a.branchOrganization(p, root).clone()
	changed := false
	for _, full := range removed {
		if org.favorites[full] {
			delete(org.favorites, full)
			changed = true
		}
	}
	if !changed {
		return
	}
	a.storeBranchOrg(orgKey, org, true, false)
	a.reprojectBranchOrganization(p, root)
}

func loadBranchOrganization(prefs *store.Store, orgKey string) (branchOrgPrefs, error) {
	out := defaultBranchOrgPrefs()
	if prefs == nil || orgKey == "" {
		return out, nil
	}
	branchOrgMu.Lock()
	defer branchOrgMu.Unlock()
	all := map[string]savedBranchOrganization{}
	found, err := prefs.Load(branchOrgFile, &all)
	if err != nil {
		return out, err
	}
	unread := prefs.Unread(branchOrgFile)
	if !found {
		return out, unread
	}
	saved, ok := all[orgKey]
	if !ok {
		return out, unread
	}
	if saved.GroupByPrefix != nil {
		out.groupByPrefix = *saved.GroupByPrefix
	}
	for _, full := range saved.Favorites {
		if full == "" {
			continue
		}
		if len(out.favorites) >= branchOrgMaxFavoritesPerRepo {
			break
		}
		out.favorites[full] = true
	}
	return out, unread
}

func saveBranchOrganization(ctx context.Context, prefs *store.Store, orgKey string, state branchOrgPrefs, now time.Time, seq uint64) (loadErr, saveErr error) {
	if prefs == nil || orgKey == "" {
		return nil, nil
	}
	key := branchOrgKey{dir: prefs.Dir(), root: orgKey}
	branchOrgMu.Lock()
	stale := seq < branchOrgWritten[key]
	branchOrgMu.Unlock()
	if stale {
		return nil, nil
	}
	return updateBranchOrganizationFile(ctx, prefs, true, func(all map[string]savedBranchOrganization, _ bool) bool {
		if seq < branchOrgWritten[key] {
			return false
		}
		favs := sortedFavoriteSlice(state.favorites)
		if len(favs) == 0 && state.groupByPrefix {
			delete(all, orgKey)
		} else {
			entry := savedBranchOrganization{
				Favorites: favs,
				UpdatedAt: now,
			}
			if !state.groupByPrefix {
				grouped := false
				entry.GroupByPrefix = &grouped
			}
			all[orgKey] = entry
		}
		branchOrgWritten[key] = seq
		if seq > branchOrgGroupWritten[key] {
			branchOrgGroupWritten[key] = seq
		}
		return true
	})
}

func saveBranchOrganizationFavorite(ctx context.Context, prefs *store.Store, orgKey, fullName string, favorite bool, now time.Time, seq uint64) (loadErr, saveErr error) {
	if prefs == nil || orgKey == "" || fullName == "" {
		return nil, nil
	}
	repoKey := branchOrgKey{dir: prefs.Dir(), root: orgKey}
	refKey := branchOrgRefKey{dir: prefs.Dir(), root: orgKey, fullName: fullName}
	branchOrgMu.Lock()
	stale := seq < branchOrgRefWritten[refKey] || seq < branchOrgWritten[repoKey]
	branchOrgMu.Unlock()
	if stale {
		return nil, nil
	}
	return updateBranchOrganizationFile(ctx, prefs, true, func(all map[string]savedBranchOrganization, _ bool) bool {
		if seq < branchOrgRefWritten[refKey] || seq < branchOrgWritten[repoKey] {
			return false
		}
		entry := all[orgKey]
		favs := make(map[string]bool, len(entry.Favorites)+1)
		for _, f := range entry.Favorites {
			if f != "" {
				favs[f] = true
			}
		}
		if favorite {
			if !favs[fullName] && len(favs) >= branchOrgMaxFavoritesPerRepo {
				branchOrgRefWritten[refKey] = seq
				return false
			}
			favs[fullName] = true
		} else {
			delete(favs, fullName)
		}
		entry.Favorites = sortedFavoriteSlice(favs)
		grouped := entry.GroupByPrefix == nil || *entry.GroupByPrefix
		if len(entry.Favorites) == 0 && grouped {
			delete(all, orgKey)
		} else {
			entry.UpdatedAt = now
			all[orgKey] = entry
		}
		branchOrgRefWritten[refKey] = seq
		return true
	})
}

func saveBranchOrganizationGroupByPrefix(ctx context.Context, prefs *store.Store, orgKey string, groupByPrefix bool, now time.Time, seq uint64) (loadErr, saveErr error) {
	if prefs == nil || orgKey == "" {
		return nil, nil
	}
	key := branchOrgKey{dir: prefs.Dir(), root: orgKey}
	branchOrgMu.Lock()
	stale := seq < branchOrgGroupWritten[key] || seq < branchOrgWritten[key]
	branchOrgMu.Unlock()
	if stale {
		return nil, nil
	}
	return updateBranchOrganizationFile(ctx, prefs, true, func(all map[string]savedBranchOrganization, _ bool) bool {
		if seq < branchOrgGroupWritten[key] || seq < branchOrgWritten[key] {
			return false
		}
		entry := all[orgKey]
		if groupByPrefix {
			entry.GroupByPrefix = nil
		} else {
			grouped := false
			entry.GroupByPrefix = &grouped
		}
		if len(entry.Favorites) == 0 && groupByPrefix {
			delete(all, orgKey)
		} else {
			entry.UpdatedAt = now
			all[orgKey] = entry
		}
		branchOrgGroupWritten[key] = seq
		return true
	})
}

func renameBranchOrganizationFavorite(ctx context.Context, prefs *store.Store, orgKey, oldFullName, newFullName string, now time.Time, seq uint64, ensureNew bool) (loadErr, saveErr error) {
	if prefs == nil || orgKey == "" || oldFullName == "" || newFullName == "" || oldFullName == newFullName {
		return nil, nil
	}
	oldRef := branchOrgRefKey{dir: prefs.Dir(), root: orgKey, fullName: oldFullName}
	newRef := branchOrgRefKey{dir: prefs.Dir(), root: orgKey, fullName: newFullName}
	return updateBranchOrganizationFile(ctx, prefs, false, func(all map[string]savedBranchOrganization, found bool) bool {
		if seq > branchOrgRefWritten[oldRef] {
			branchOrgRefWritten[oldRef] = seq
		}
		if seq > branchOrgRefWritten[newRef] {
			branchOrgRefWritten[newRef] = seq
		}
		if !found && !ensureNew {
			return false
		}
		entry, ok := all[orgKey]
		if !ok && !ensureNew {
			return false
		}
		idx := slices.Index(entry.Favorites, oldFullName)
		if idx < 0 && !ensureNew {
			return false
		}
		favs := make(map[string]bool, len(entry.Favorites)+1)
		for _, f := range entry.Favorites {
			if f != "" && f != oldFullName {
				favs[f] = true
			}
		}
		if idx >= 0 || ensureNew {
			if !favs[newFullName] && len(favs) < branchOrgMaxFavoritesPerRepo {
				favs[newFullName] = true
			}
		}
		entry.Favorites = sortedFavoriteSlice(favs)
		entry.UpdatedAt = now
		all[orgKey] = entry
		return true
	})
}

func pruneBranchOrganizationFavorites(ctx context.Context, prefs *store.Store, orgKey string, removed []string, now time.Time, seq uint64) (loadErr, saveErr error) {
	if prefs == nil || orgKey == "" || len(removed) == 0 {
		return nil, nil
	}
	drop := make(map[string]bool, len(removed))
	for _, full := range removed {
		if full != "" {
			drop[full] = true
		}
	}
	if len(drop) == 0 {
		return nil, nil
	}
	dir := prefs.Dir()
	return updateBranchOrganizationFile(ctx, prefs, false, func(all map[string]savedBranchOrganization, found bool) bool {
		for full := range drop {
			refKey := branchOrgRefKey{dir: dir, root: orgKey, fullName: full}
			if seq > branchOrgRefWritten[refKey] {
				branchOrgRefWritten[refKey] = seq
			}
		}
		if !found {
			return false
		}
		entry, ok := all[orgKey]
		if !ok || len(entry.Favorites) == 0 {
			return false
		}
		kept := slices.DeleteFunc(slices.Clone(entry.Favorites), func(full string) bool {
			return drop[full]
		})
		if len(kept) == len(entry.Favorites) {
			return false
		}
		entry.Favorites = kept
		if len(entry.Favorites) == 0 && (entry.GroupByPrefix == nil || *entry.GroupByPrefix) {
			delete(all, orgKey)
		} else {
			entry.UpdatedAt = now
			all[orgKey] = entry
		}
		return true
	})
}

func updateBranchOrganizationFile(ctx context.Context, prefs *store.Store, resetCorrupt bool, update func(all map[string]savedBranchOrganization, found bool) bool) (loadErr, saveErr error) {
	branchOrgMu.Lock()
	defer branchOrgMu.Unlock()
	if err := os.MkdirAll(prefs.Dir(), 0o700); err != nil {
		return nil, err
	}
	release, err := filelock.Acquire(ctx, prefs.Path(branchOrgLockFile))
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
	all := map[string]savedBranchOrganization{}
	found, err := prefs.Load(branchOrgFile, &all)
	if err != nil {
		if !resetCorrupt {
			return err, nil
		}
		loadErr = err
		all = map[string]savedBranchOrganization{}
		found = false
	} else if unread := prefs.Unread(branchOrgFile); unread != nil {
		loadErr = unread
	}
	if !update(all, found) {
		return loadErr, nil
	}
	pruneBranchOrganizations(all)
	if err := prefs.Save(branchOrgFile, all); err != nil {
		return loadErr, err
	}
	return loadErr, nil
}

func sortedFavoriteSlice(favorites map[string]bool) []string {
	if len(favorites) == 0 {
		return nil
	}
	out := make([]string, 0, len(favorites))
	for full, on := range favorites {
		if on && full != "" {
			out = append(out, full)
		}
	}
	slices.Sort(out)
	if len(out) > branchOrgMaxFavoritesPerRepo {
		out = out[:branchOrgMaxFavoritesPerRepo]
	}
	return out
}

func pruneBranchOrganizations(all map[string]savedBranchOrganization) {
	for root, entry := range all {
		if len(entry.Favorites) == 0 && (entry.GroupByPrefix == nil || *entry.GroupByPrefix) {
			delete(all, root)
		}
	}
	if len(all) <= branchOrgMaxRepos {
		return
	}
	type item struct {
		root string
		at   time.Time
	}
	items := make([]item, 0, len(all))
	for root, entry := range all {
		items = append(items, item{root: root, at: entry.UpdatedAt})
	}
	slices.SortFunc(items, func(a, b item) int {
		if c := a.at.Compare(b.at); c != 0 {
			return c
		}
		return cmp.Compare(a.root, b.root)
	})
	for i := 0; i < len(items)-branchOrgMaxRepos; i++ {
		delete(all, items[i].root)
	}
}

// collectFlatSectionRefs returns s's references in Core's reference-tree DFS order so ungrouped
// and filtered views preserve Core's prioritized ordering without re-sorting in Go.
func collectFlatSectionRefs(s *logSection) []core.GitReference {
	if len(s.nodes) == 0 {
		return s.refs
	}
	out := make([]core.GitReference, 0, len(s.refs))
	var walk func([]core.ReferenceTreeNode)
	walk = func(nodes []core.ReferenceTreeNode) {
		for i := range nodes {
			node := &nodes[i]
			if node.Reference != nil {
				if idx := *node.Reference; idx >= 0 && idx < len(s.refs) {
					out = append(out, s.refs[idx])
				}
			}
			if len(node.Children) > 0 {
				walk(node.Children)
			}
		}
	}
	walk(s.nodes)
	return out
}

func filterFavoriteReferences(refs []core.GitReference, favorites map[string]bool) []core.GitReference {
	if len(favorites) == 0 || len(refs) == 0 {
		return nil
	}
	var out []core.GitReference
	for _, r := range refs {
		if favorites[r.FullName] {
			out = append(out, r)
		}
	}
	return out
}

func nodeHasFavorite(s *logSection, node *core.ReferenceTreeNode, favorites map[string]bool) bool {
	if len(favorites) == 0 {
		return false
	}
	if node.Reference != nil {
		if idx := *node.Reference; idx >= 0 && idx < len(s.refs) && favorites[s.refs[idx].FullName] {
			return true
		}
	}
	for i := range node.Children {
		if nodeHasFavorite(s, &node.Children[i], favorites) {
			return true
		}
	}
	return false
}

func favoriteReferencesOf(sections *[3]logSection, favorites map[string]bool) []core.GitReference {
	if len(favorites) == 0 {
		return nil
	}
	var out []core.GitReference
	for i := range sections {
		for _, r := range collectFlatSectionRefs(&sections[i]) {
			if favorites[r.FullName] {
				out = append(out, r)
			}
		}
	}
	return out
}
