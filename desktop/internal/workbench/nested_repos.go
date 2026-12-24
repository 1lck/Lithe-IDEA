package workbench

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// This file keeps the repositories of the project folder (matrix ids
// git-multi-repository-change-groups, git-workspace-staged-commit, git-multi-repository-references).
// Core discovers them, picks the one a view acts on and groups their changes; the project reads the
// status of each nested one in the background after every project status. A folder that is no
// repository itself but holds repositories is a workspace too: its views then act on the nested
// ones. The Commit tool window shows Core's groups (nested_repos_view.go), a commit binds Core's list
// (commit_nested.go), and the Git Log and the branch popup act on the repository Core picks
// (git_log_repo.go).

// repositoryDiscoverer is the part of the kernel the workspace's repositories use. Core's client
// implements it; a kernel that does not lists no nested repositories.
type repositoryDiscoverer interface {
	DiscoverWorkspaceRepositories(ctx context.Context, root string) (core.WorkspaceRepositoriesResult, error)
	SelectWorkspaceRepository(ctx context.Context, repositories []core.WorkspaceRepository, selected string) (core.WorkspaceRepositorySelection, error)
	GroupWorkspaceChanges(ctx context.Context, repositories []core.WorkspaceRepositoryChanges) (core.WorkspaceChangeGroups, error)
	MergeWorkspaceStatuses(ctx context.Context, roots, previousRoots []string, outcomes []core.WorkspaceStatusOutcome) (core.WorkspaceStatusMergePlan, error)
}

// nestedRepo is one repository nested in the project folder: its ID and name as Core lists them,
// where it is on disk, and the branch and changes its status reads.
type nestedRepo struct {
	id, name string
	root     string
	branch   string
	// ahead and behind count the commits the branch and its upstream have that the other lacks.
	ahead, behind int
	changes       []core.GitChange
	// confirmed reports that branch, ahead, behind and changes come from a confirmed GitStatus
	// read (either current or retained by git.workspaceStatusMerge).
	confirmed bool
	err       error
}

// hasSnapshot reports whether r carries a confirmed GitStatus snapshot, treating synthetic
// test literals with err == nil as confirmed.
func (r nestedRepo) hasSnapshot() bool {
	return r.confirmed || r.err == nil
}

type nestedRepoRead struct {
	entry  core.WorkspaceRepository
	root   string
	status core.GitStatus
	err    error
}

func (n *nestedState) confirmedNestedRoots(session string) ([]string, map[string]nestedRepo) {
	if n.discoveredSession != session || len(n.repos) == 0 {
		return nil, nil
	}
	roots := make([]string, 0, len(n.repos))
	snapshots := make(map[string]nestedRepo, len(n.repos))
	for _, repo := range n.repos {
		if !repo.hasSnapshot() || repo.id == "" {
			continue
		}
		if _, seen := snapshots[repo.id]; seen {
			continue
		}
		roots = append(roots, repo.id)
		snapshots[repo.id] = repo
	}
	if len(roots) == 0 {
		return nil, nil
	}
	return roots, snapshots
}

func readNestedRepoStatuses(
	ctx, repoCtx context.Context,
	kernel Kernel,
	discoverer repositoryDiscoverer,
	nestedEntries []core.WorkspaceRepository,
	previousRoots []string,
) ([]nestedRepoRead, core.WorkspaceStatusMergePlan, error) {
	if len(nestedEntries) == 0 {
		return nil, core.WorkspaceStatusMergePlan{}, nil
	}
	reads := make([]nestedRepoRead, 0, len(nestedEntries))
	roots := make([]string, 0, len(nestedEntries))
	outcomes := make([]core.WorkspaceStatusOutcome, 0, len(nestedEntries))
	for _, repo := range nestedEntries {
		path := filepath.FromSlash(repo.Path)
		status, serr := kernel.GitStatus(core.AutomaticRefresh(repoCtx), path)
		reads = append(reads, nestedRepoRead{entry: repo, root: path, status: status, err: serr})
		roots = append(roots, repo.ID)
		outcomes = append(outcomes, core.WorkspaceStatusOutcome{Root: repo.ID, Success: serr == nil})
	}
	plan, err := discoverer.MergeWorkspaceStatuses(ctx, roots, previousRoots, outcomes)
	if err != nil {
		return reads, core.WorkspaceStatusMergePlan{}, err
	}
	return reads, plan, nil
}

func applyWorkspaceStatusMerge(
	reads []nestedRepoRead,
	plan core.WorkspaceStatusMergePlan,
	current []nestedRepo,
	fallback map[string]nestedRepo,
) ([]nestedRepo, bool) {
	if len(reads) == 0 {
		if len(plan.Entries) != 0 {
			return nil, false
		}
		return nil, true
	}
	if len(plan.Entries) != len(reads) {
		return nil, false
	}
	readByID := make(map[string]nestedRepoRead, len(reads))
	for _, read := range reads {
		if _, dup := readByID[read.entry.ID]; dup {
			return nil, false
		}
		readByID[read.entry.ID] = read
	}
	prevByID := make(map[string]nestedRepo, len(fallback)+len(current))
	for id, repo := range fallback {
		if repo.hasSnapshot() {
			prevByID[id] = repo
		}
	}
	for _, repo := range current {
		if repo.hasSnapshot() {
			prevByID[repo.id] = repo
		}
	}
	seen := make(map[string]bool, len(plan.Entries))
	merged := make([]nestedRepo, 0, len(plan.Entries))
	for _, entry := range plan.Entries {
		read, ok := readByID[entry.Root]
		if !ok || seen[entry.Root] {
			return nil, false
		}
		seen[entry.Root] = true
		switch entry.Source {
		case core.WorkspaceStatusCurrent:
			if read.err != nil {
				return nil, false
			}
			merged = append(merged, nestedRepo{
				id:        read.entry.ID,
				name:      read.entry.Name,
				root:      read.root,
				branch:    read.status.Branch,
				ahead:     read.status.Ahead,
				behind:    read.status.Behind,
				changes:   read.status.Changes,
				confirmed: true,
			})
		case core.WorkspaceStatusPrevious:
			prev, hasPrev := prevByID[entry.Root]
			if read.err == nil || !hasPrev {
				return nil, false
			}
			merged = append(merged, nestedRepo{
				id:        read.entry.ID,
				name:      read.entry.Name,
				root:      read.root,
				branch:    prev.branch,
				ahead:     prev.ahead,
				behind:    prev.behind,
				changes:   slices.Clone(prev.changes),
				confirmed: true,
				err:       read.err,
			})
		case core.WorkspaceStatusMissing:
			if read.err == nil {
				return nil, false
			}
			merged = append(merged, nestedRepo{
				id:   read.entry.ID,
				name: read.entry.Name,
				root: read.root,
				err:  read.err,
			})
		default:
			return nil, false
		}
	}
	return merged, true
}

func (a *App) logNestedRepoReadFailures(reads []nestedRepoRead) {
	for _, read := range reads {
		if read.err == nil {
			continue
		}
		// log-exempt: 用户取消：取消或被新刷新替代的子仓库状态读取不记为失败。
		if errors.Is(read.err, context.Canceled) {
			continue
		}
		a.backgroundFailed("workspace_git_status", read.err)
	}
}

// nestedRepoActivationInterval bounds window-activation fallback repository re-discovery so
// rapid focus toggles never spam workspace.repositories.
const nestedRepoActivationInterval = 30 * time.Second

// nestedState is what a project keeps of the repositories of its folder.
type nestedState struct {
	// gen counts the discovery readings started; an answer of an older reading is dropped.
	gen int
	// statusGen counts nested-repository status refreshes; superseded answers are dropped.
	statusGen int
	// discovered is Core's list as it answered, the repository that contains the folder first;
	// requests hand it back to Core unchanged. repos are its nested entries with their status.
	discovered           []core.WorkspaceRepository
	discoveredSession    string
	discoveredOnce       bool
	discovering          bool
	discoveringSession   string
	discoveryPending     bool
	statusRefreshPending bool
	lastDiscoveryAt      time.Time
	truncated            bool
	maxDirectories       int
	maxDepth             int
	truncatedWarned      bool
	dirCheckPending      []string
	dirCheckRunning      bool
	dirCheckGen          int
	repos                []nestedRepo
	statusRevision       uint64
	// others are the IDs of the repositories the Git Log does not walk, in Core's order: the
	// groups its reference pane lists (nested_refs.go).
	others []string
	// groupGen counts the groupings asked for; groups is Core's last answer, and grouped says
	// one arrived for the repositories listed.
	groupGen int
	grouped  bool
	groups   core.WorkspaceChangeGroups
	// focus is the ID of the nested repository a folder of the project tree asked for; empty
	// when the project's own repository is meant.
	focus string
	// logRepo is the ID of the nested repository the Git log walks; empty for the project's own
	// repository (git_log_repo.go).
	logRepo string
	// chosen are the Core IDs of the repositories the Git log walks together, in Core's order,
	// the first of them logRepo's; nil while it walks one (gitlog_multi.go).
	chosen []string
	// refGen counts the reference readings; references are the last ones by repository ID
	// (nested_refs.go).
	refGen     int
	references map[string]nestedReferences
	// slots are the color slots Core assigned to the repositories by ID, and showColors says a
	// view with several repositories shows them (nested_refs.go).
	slots      map[string]int
	showColors bool
	// folded are the repositories whose changes the Commit window hides under their header; a
	// group shows unfolded until it is folded (nested_repos_view.go). listFolded hides every
	// group under the line of the change list.
	folded     map[string]bool
	listFolded bool
}

func (n *nestedState) hasDiscovery(session string) bool {
	return n.discoveredOnce && n.discoveredSession == session
}

func (n *nestedState) invalidateDiscovery() {
	n.discoveredOnce = false
	if n.discovering {
		n.discoveryPending = true
	}
	n.dirCheckGen++
	n.dirCheckPending = nil
}

// loadNestedRepos reads the repositories of the project folder, the status of each nested one and
// their colors in the background. It does nothing with a kernel that does not discover them.
func (a *App) loadNestedRepos(p *project) {
	discoverer, ok := a.kernel.(repositoryDiscoverer)
	if !ok {
		return
	}
	n := &p.nested
	owner := core.SnapshotRemoteWorkspace(p.ctx)
	session := logRemoteSession(owner)
	if n.discovering && n.discoveringSession == session {
		n.discoveryPending = true
		return
	}
	n.gen++
	n.statusGen++
	gen, statusGen := n.gen, n.statusGen
	n.discovering = true
	n.discoveringSession = session
	n.discoveryPending = false
	n.statusRefreshPending = false
	n.lastDiscoveryAt = a.now()
	previousRoots, prevSnapshots := n.confirmedNestedRoots(session)
	kernel, root := a.kernel, p.root
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		repoCtx := ctx
		if binding := core.RemoteWorkspaceOf(owner); binding != nil {
			repoCtx = core.WithRemoteWorkspace(ctx, binding)
		}
		discovery, err := discoverer.DiscoverWorkspaceRepositories(repoCtx, root)
		found := discovery.Repositories
		var reads []nestedRepoRead
		var mergePlan core.WorkspaceStatusMergePlan
		var mergeErr error
		var slots map[string]int
		showColors := false
		if err == nil {
			ids := make([]string, 0, len(found))
			nestedEntries := make([]core.WorkspaceRepository, 0, len(found))
			for _, repo := range found {
				ids = append(ids, repo.ID)
				if repo.Role == core.RepositoryNested {
					nestedEntries = append(nestedEntries, repo)
				}
			}
			reads, mergePlan, mergeErr = readNestedRepoStatuses(ctx, repoCtx, kernel, discoverer, nestedEntries, previousRoots)
			slots, showColors = assignRepositoryColors(repoCtx, kernel, ids)
		}
		return func(a *App) {
			if p.nested.gen != gen {
				return
			}
			n := &p.nested
			n.discovering = false
			statusSuperseded := n.statusGen != statusGen
			statusPending := n.statusRefreshPending || statusSuperseded
			n.statusRefreshPending = false
			if p.safeMode() || (p.remote != nil && (session == "" || session != p.remote.session)) {
				n.discoveryPending = false
				return
			}
			followUp := func() {
				if n.discoveryPending {
					n.discoveryPending = false
					a.loadNestedRepos(p)
				} else if statusPending {
					a.refreshNestedRepoStatuses(p)
				}
			}
			if err != nil {
				a.backgroundFailed("workspace_repositories", err)
				followUp()
				return
			}
			a.logNestedRepoReadFailures(reads)
			if mergeErr != nil {
				// log-exempt: 用户取消：取消或被新刷新替代的子仓库状态合并请求不记为失败。
				if !errors.Is(mergeErr, context.Canceled) {
					a.backgroundFailed("workspace_git_status_merge", mergeErr)
				}
				followUp()
				return
			}
			var currentRepos []nestedRepo
			if n.discoveredSession == session {
				currentRepos = n.repos
			}
			repos, ok := applyWorkspaceStatusMerge(reads, mergePlan, currentRepos, prevSnapshots)
			if !ok {
				a.backgroundFailed("workspace_git_status_merge", errors.New("workspace status merge plan did not match repository reads"))
				followUp()
				return
			}
			wasWorkspace := p.workspaceMode()
			if n.discoveredSession != session {
				n.references = nil
			}
			n.discovered, n.discoveredSession, n.discoveredOnce = found, session, true
			if !statusSuperseded || len(repos) == 0 {
				n.repos = repos
				n.statusRevision++
			} else {
				// A refreshNestedRepoStatuses call started while discovery was in flight; preserve
				// its fresher snapshots for surviving repositories, adopt newly discovered entries
				// in Core's order, and drop removed ones before followUp re-reads statuses against
				// the newly discovered topology.
				prevByID := make(map[string]nestedRepo, len(n.repos))
				for _, repo := range n.repos {
					prevByID[repo.id] = repo
				}
				merged := make([]nestedRepo, 0, len(repos))
				changed := len(repos) != len(n.repos)
				for i, entry := range repos {
					if prev, ok := prevByID[entry.id]; ok {
						prev.name, prev.root = entry.name, entry.root
						merged = append(merged, prev)
					} else {
						merged = append(merged, entry)
					}
					if !changed && n.repos[i].id != entry.id {
						changed = true
					}
				}
				if changed {
					n.statusRevision++
				}
				n.repos = merged
			}
			n.truncated, n.maxDirectories, n.maxDepth = discovery.Truncated, discovery.MaxDirectories, discovery.MaxDepth
			if discovery.Truncated {
				if !n.truncatedWarned {
					n.truncatedWarned = true
					a.backgroundFailed("workspace_repositories_truncated", fmt.Errorf(
						"workspace repository discovery truncated at %d directories and depth %d",
						discovery.MaxDirectories, discovery.MaxDepth,
					))
				}
			} else {
				n.truncatedWarned = false
			}
			n.slots, n.showColors = slots, showColors
			a.logView.invalidateRefRows()
			if _, ok := n.repo(n.focus); !ok {
				n.focus = ""
			}
			a.selectLogRepo(p)
			a.groupChanges(p)
			a.refreshFileGitMenuIfOpen(p)
			if wasWorkspace && !p.workspaceMode() {
				p.commit.files.invalidate()
			}
			a.onAutoFetchReposUpdated(p)
			followUp()
		}
	})
}

// refreshNestedRepoStatuses refreshes GitStatus for already-discovered nested repositories
// without re-running workspace.repositories.
func (a *App) refreshNestedRepoStatuses(p *project) {
	discoverer, ok := a.kernel.(repositoryDiscoverer)
	if !ok {
		return
	}
	n := &p.nested
	owner := core.SnapshotRemoteWorkspace(p.ctx)
	session := logRemoteSession(owner)
	if !n.hasDiscovery(session) {
		if !n.discovering || n.discoveringSession != session {
			a.loadNestedRepos(p)
		}
		return
	}
	if len(n.repos) == 0 {
		return
	}
	nestedEntries := make([]core.WorkspaceRepository, 0, len(n.repos))
	for _, repo := range n.discovered {
		if repo.Role == core.RepositoryNested {
			nestedEntries = append(nestedEntries, repo)
		}
	}
	if len(nestedEntries) == 0 {
		return
	}
	n.statusGen++
	discoveryGen, statusGen := n.gen, n.statusGen
	previousRoots, prevSnapshots := n.confirmedNestedRoots(session)
	kernel := a.kernel
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		repoCtx := ctx
		if binding := core.RemoteWorkspaceOf(owner); binding != nil {
			repoCtx = core.WithRemoteWorkspace(ctx, binding)
		}
		reads, mergePlan, mergeErr := readNestedRepoStatuses(ctx, repoCtx, kernel, discoverer, nestedEntries, previousRoots)
		return func(a *App) {
			if p.nested.gen != discoveryGen || p.nested.statusGen != statusGen {
				return
			}
			if p.safeMode() || (p.remote != nil && (session == "" || session != p.remote.session)) {
				return
			}
			a.logNestedRepoReadFailures(reads)
			if mergeErr != nil {
				// log-exempt: 用户取消：取消或被新刷新替代的子仓库状态合并请求不记为失败。
				if !errors.Is(mergeErr, context.Canceled) {
					a.backgroundFailed("workspace_git_status_merge", mergeErr)
				}
				return
			}
			n := &p.nested
			var currentRepos []nestedRepo
			if n.discoveredSession == session {
				currentRepos = n.repos
			}
			repos, ok := applyWorkspaceStatusMerge(reads, mergePlan, currentRepos, prevSnapshots)
			if !ok {
				a.backgroundFailed("workspace_git_status_merge", errors.New("workspace status merge plan did not match repository reads"))
				return
			}
			n.repos = repos
			n.statusRevision++
			if _, ok := n.repo(n.focus); !ok {
				n.focus = ""
			}
			a.selectLogRepo(p)
			a.groupChanges(p)
			a.refreshFileGitMenuIfOpen(p)
		}
	})
}

// resumeNestedRepoDiscovery runs bounded fallback discovery when the window is activated,
// catching external directory or .git changes that a watch missed without spamming on rapid
// focus switches.
func (a *App) resumeNestedRepoDiscovery(p *project) {
	if p == nil || a.project != p || p.safeMode() {
		return
	}
	if p.remote != nil && (p.remote.closed || p.remote.session == "") {
		return
	}
	if _, ok := a.kernel.(repositoryDiscoverer); !ok {
		return
	}
	n := &p.nested
	session := logRemoteSession(core.SnapshotRemoteWorkspace(p.ctx))
	if n.discovering || !n.hasDiscovery(session) {
		return
	}
	if !n.lastDiscoveryAt.IsZero() && a.now().Sub(n.lastDiscoveryAt) < nestedRepoActivationInterval {
		return
	}
	a.loadNestedRepos(p)
}

// observeWorkspaceStructureChanges triggers repository re-discovery only when watched workspace
// changes indicate directory topology, .git structural/config/worktree/exclude state, or ignore
// rule changes. Ordinary working-tree file edits and .git/index writes are ignored.
func (a *App) observeWorkspaceStructureChanges(p *project, relPaths []string, resync bool) {
	if p == nil || a.project != p || p.safeMode() {
		return
	}
	if p.remote != nil && (p.remote.closed || p.remote.session == "") {
		return
	}
	if _, ok := a.kernel.(repositoryDiscoverer); !ok {
		return
	}
	session := logRemoteSession(core.SnapshotRemoteWorkspace(p.ctx))
	if !p.nested.hasDiscovery(session) {
		return
	}
	if resync {
		a.loadNestedRepos(p)
		return
	}
	if len(relPaths) == 0 {
		return
	}
	ignoreCase := p.remote == nil && runtime.GOOS == "windows"
	indexingHandlesGitIgnore := p.remote == nil && p.indexing.loaded
	var candidates []string
	for _, raw := range relPaths {
		cleaned := path.Clean(filepath.ToSlash(raw))
		if cleaned == "" || cleaned == "." {
			continue
		}
		if isGitIgnoreFilePath(cleaned, ignoreCase) {
			if !indexingHandlesGitIgnore {
				a.loadNestedRepos(p)
				return
			}
			continue
		}
		if insideGit, structural := classifyWorkspaceGitPath(cleaned, ignoreCase); insideGit {
			if structural && !a.parentGitMetadataHandledByObservation(p, cleaned, ignoreCase) {
				a.loadNestedRepos(p)
				return
			}
			continue
		}
		if p.nested.matchesDiscoveredRepositoryPath(cleaned, ignoreCase) {
			a.loadNestedRepos(p)
			return
		}
		if node := p.tree.find(cleaned); node != nil {
			if !node.dir {
				continue
			}
			if p.remote != nil || p.nested.truncated {
				a.loadNestedRepos(p)
				return
			}
		}
		if p.remote == nil {
			candidates = append(candidates, cleaned)
		}
	}
	if len(candidates) == 0 {
		return
	}
	n := &p.nested
	if len(n.dirCheckPending)+len(candidates) > gitObserveMaxPaths {
		n.dirCheckGen++
		n.dirCheckPending = nil
		a.loadNestedRepos(p)
		return
	}
	n.dirCheckPending = append(n.dirCheckPending, candidates...)
	a.drainNestedRepoDirChecks(p)
}

func (a *App) drainNestedRepoDirChecks(p *project) {
	n := &p.nested
	if n.dirCheckRunning || len(n.dirCheckPending) == 0 {
		return
	}
	paths := n.dirCheckPending
	n.dirCheckPending = nil
	n.dirCheckRunning = true
	n.dirCheckGen++
	gen, root := n.dirCheckGen, p.root
	a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		structural := false
		var statErr error
		for _, rel := range paths {
			if ctx.Err() != nil {
				break
			}
			info, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
			if errors.Is(err, fs.ErrNotExist) {
				// log-exempt: 预期的缺失：普通文件或临时文件在 stat 前已被删除；已知仓库、其祖先目录、.git 和 .gitignore 已在入队前拦截，不再误触发全量仓库扫描。
				continue
			}
			if err != nil {
				if statErr == nil {
					statErr = err
				}
				continue
			}
			if info.IsDir() {
				structural = true
				break
			}
		}
		if statErr != nil {
			a.backgroundFailedIn(ctx, "workspace_repo_dir_check", statErr)
		}
		return func(a *App) {
			n := &p.nested
			n.dirCheckRunning = false
			if a.project != p || p.safeMode() {
				return
			}
			if n.dirCheckGen == gen && structural {
				n.dirCheckPending = nil
				a.loadNestedRepos(p)
				return
			}
			a.drainNestedRepoDirChecks(p)
		}
	})
}

// parentGitMetadataHandledByObservation reports whether cleaned identifies a parent-repository
// Git metadata entry that active metadata watches already route through finishGitObservation ->
// refreshGitIndexing -> loadNestedRepos, avoiding a parallel duplicate discovery scan.
// Nested repositories (sub/.git/*), topology directories (worktrees/modules), and any path
// without an active matching metadata watch return false so discovery stays conservative.
func (a *App) parentGitMetadataHandledByObservation(p *project, cleaned string, ignoreCase bool) bool {
	if p == nil || p.remote != nil || p.safeMode() || p.ctx == nil || p.ctx.Err() != nil {
		return false
	}
	if !p.indexing.loaded || !p.indexing.gitIgnore || p.indexing.owner == "" || p.indexing.status.Revision == 0 {
		return false
	}
	if a.store == nil || p.observe.metadata == nil {
		return false
	}
	if _, ok := a.kernel.(gitObserveKernel); !ok {
		return false
	}
	if _, ok := a.kernel.(indexingKernel); !ok {
		return false
	}
	relPath := filepath.FromSlash(cleaned)
	candidates := []string{filepath.Join(p.root, relPath)}
	if p.git.aliases.projectRoot == p.root && p.git.aliases.canonicalProject != "" &&
		filepath.Clean(p.git.aliases.canonicalProject) != filepath.Clean(p.root) {
		candidates = append(candidates, filepath.Join(p.git.aliases.canonicalProject, relPath))
	}
	meta := p.observe.metadata
	common := gitCommonDirectory(meta)
	bases := []string{meta.GitDirectory}
	if meta.GitCommonDirectory != "" && meta.GitCommonDirectory != meta.GitDirectory {
		bases = append(bases, meta.GitCommonDirectory)
	}
	for _, abs := range candidates {
		for _, base := range bases {
			if base == "" {
				continue
			}
			rel, err := filepath.Rel(base, abs)
			if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				continue
			}
			parts := strings.Split(filepath.ToSlash(rel), "/")
			switch {
			case len(parts) == 1 && isGitMetadataEntry(parts, false, ignoreCase):
				if p.observe.watches[base].active() {
					return true
				}
			case len(parts) == 2 && pathSegmentEquals(parts[0], "info", ignoreCase) &&
				pathSegmentEquals(parts[1], "exclude", ignoreCase) &&
				common != "" && pathSegmentEquals(filepath.Clean(base), filepath.Clean(common), ignoreCase):
				if p.observe.watches[common].active() && p.observe.watches[filepath.Join(common, "info")].active() {
					return true
				}
			}
		}
	}
	return false
}

func isGitIgnoreFilePath(cleaned string, ignoreCase bool) bool {
	base := path.Base(cleaned)
	if ignoreCase {
		return strings.EqualFold(base, ".gitignore")
	}
	return base == ".gitignore"
}

func pathSegmentEquals(a, b string, ignoreCase bool) bool {
	if ignoreCase {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// classifyWorkspaceGitPath reports whether cleaned touches a .git entry or subtree and whether
// that path can alter repository topology or local excludes (as opposed to index/object/ref churn).
func classifyWorkspaceGitPath(cleaned string, ignoreCase bool) (insideGit bool, structural bool) {
	parts := strings.Split(cleaned, "/")
	for i, part := range parts {
		if !pathSegmentEquals(part, ".git", ignoreCase) {
			continue
		}
		if i == len(parts)-1 {
			return true, true
		}
		rest := parts[i+1:]
		return true, isGitMetadataEntry(rest, true, ignoreCase)
	}
	return false, false
}

func (n *nestedState) matchesDiscoveredRepositoryPath(cleaned string, ignoreCase bool) bool {
	for _, repo := range n.discovered {
		id := repo.ID
		if id == "" || id == "." || strings.HasPrefix(id, "..") {
			continue
		}
		if pathSegmentEquals(cleaned, id, ignoreCase) {
			return true
		}
		prefix := cleaned + "/"
		if len(id) > len(prefix) && pathSegmentEquals(id[:len(prefix)], prefix, ignoreCase) {
			return true
		}
	}
	return false
}

// repo is the nested repository with ID id.
func (n *nestedState) repo(id string) (*nestedRepo, bool) {
	for i := range n.repos {
		if n.repos[i].id == id {
			return &n.repos[i], true
		}
	}
	return nil, false
}

// own is Core's entry of the repository that contains the project folder, which it lists first.
func (n *nestedState) own() (core.WorkspaceRepository, bool) {
	if len(n.discovered) > 0 && n.discovered[0].Role == core.RepositoryWorkspace {
		return n.discovered[0], true
	}
	return core.WorkspaceRepository{}, false
}

// ownID is the ID Core gives the project's own repository: "." for the project folder, ".."
// segments for a repository that contains it. It is commitRepositoryID before Core listed it.
func (p *project) ownID() string {
	if own, ok := p.nested.own(); ok {
		return own.ID
	}
	return commitRepositoryID
}

// isOwnID reports that id names the project's own repository: empty, commitRepositoryID or Core's ID.
func (p *project) isOwnID(id string) bool {
	return id == "" || id == commitRepositoryID || id == p.ownID()
}

// rootOf is where the repository with Core's ID id is on disk.
func (p *project) rootOf(id string) string {
	if p.isOwnID(id) {
		if !p.git.isRepository() {
			return ""
		}
		return p.git.repositoryRoot(p.root)
	}
	if repo, ok := p.nested.repo(id); ok {
		return repo.root
	}
	return ""
}

// hasRepository reports that the project has a repository to act on: its own, or one nested in
// its folder.
func (p *project) hasRepository() bool {
	return p.git.isRepository() || len(p.nested.repos) > 0
}

// workspaceMode reports that the views list the repositories of the folder one by one: the folder
// holds nested repositories.
func (p *project) workspaceMode() bool { return len(p.nested.repos) > 0 }

// workspaceRepository is one repository of the project folder as the branch popup, the Pull dialog
// and the Git Log's Paths filter list it.
type workspaceRepository struct {
	id, name, root string
	own            bool
}

// workspaceRepositories are the repositories of the project folder in Core's order: the project's
// own while the folder is in one, then each nested one.
func (p *project) workspaceRepositories() []workspaceRepository {
	var out []workspaceRepository
	if p.git.isRepository() {
		out = append(out, workspaceRepository{id: p.ownID(), name: p.repositoryName(""), root: p.git.repositoryRoot(p.root), own: true})
	}
	for _, repo := range p.nested.repos {
		out = append(out, workspaceRepository{id: repo.id, name: p.repositoryName(repo.id), root: repo.root})
	}
	return out
}

// branchOf is the branch the repository with ID id is on, empty before its status arrived.
func (p *project) branchOf(id string) string {
	if p.isOwnID(id) {
		return p.git.branch()
	}
	if repo, ok := p.nested.repo(id); ok && repo.hasSnapshot() {
		return repo.branch
	}
	return ""
}

// trackingOf counts the commits the branch of the repository with ID id and its upstream have that
// the other lacks, zero before its status arrived or when the branch tracks nothing.
func (p *project) trackingOf(id string) (ahead, behind int) {
	if p.isOwnID(id) {
		if !p.git.isRepository() {
			return 0, 0
		}
		return p.git.status.Ahead, p.git.status.Behind
	}
	if repo, ok := p.nested.repo(id); ok && repo.hasSnapshot() {
		return repo.ahead, repo.behind
	}
	return 0, 0
}

// titleTracking counts the outgoing and incoming commits of the branch titleBranch names.
func (p *project) titleTracking() (ahead, behind int) {
	if p.git.branch() != "" {
		return p.trackingOf(p.ownID())
	}
	if repo := p.logRepo(); repo != nil && repo.hasSnapshot() {
		return repo.ahead, repo.behind
	}
	return 0, 0
}

// titleBranch is the branch the title bar shows: the project's own, or the one of the nested
// repository the log walks when the folder is no repository itself.
func (p *project) titleBranch() string {
	if branch := p.git.branch(); branch != "" {
		return branch
	}
	if repo := p.logRepo(); repo != nil && repo.hasSnapshot() {
		return repo.branch
	}
	return ""
}

// groupChanges asks Core in the background to group the changes of every repository of the folder
// and to plan what each checkbox writes. The answer of a grouping a newer one overtook is dropped.
func (a *App) groupChanges(p *project) {
	n := &p.nested
	discoverer, ok := a.kernel.(repositoryDiscoverer)
	if !ok || !p.workspaceMode() {
		n.grouped, n.groups = false, core.WorkspaceChangeGroups{}
		return
	}
	n.groupGen++
	gen := n.groupGen
	input := make([]core.WorkspaceRepositoryChanges, 0, len(n.discovered))
	for _, entry := range n.discovered {
		var changes []core.GitChange
		if entry.Role == core.RepositoryWorkspace {
			if !p.git.isRepository() {
				continue
			}
			changes = p.git.status.Changes
		} else if repo, ok := n.repo(entry.ID); ok {
			changes = repo.changes
		}
		input = append(input, core.WorkspaceRepositoryChanges{WorkspaceRepository: entry, Changes: changes})
	}
	a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		groups, err := discoverer.GroupWorkspaceChanges(ctx, input)
		return func(a *App) {
			if p.nested.groupGen != gen {
				return
			}
			if err != nil {
				a.backgroundFailed("workspace_change_groups", err)
				return
			}
			p.nested.groups, p.nested.grouped = groups, true
			p.commit.files.invalidate()
		}
	})
}

// changedFiles is the number of changed files the status bar counts: Core's count over every
// repository of the folder, the one the Commit window's list shows, while the folder holds nested
// ones, and the project's own status otherwise.
func (p *project) changedFiles() int {
	if p.workspaceMode() && p.nested.grouped {
		return p.nested.groups.FileCount
	}
	count, _ := p.git.changeCount()
	return count
}

// changesOf is the changes the group with Core's ID id lists: the project's status for its own
// repository, the nested repository's status otherwise.
func (p *project) changesOf(id string) []core.GitChange {
	if p.isOwnID(id) {
		return p.git.status.Changes
	}
	if repo, ok := p.nested.repo(id); ok {
		return repo.changes
	}
	return nil
}

// nestedStagedCount is the number of changes staged in the nested repositories.
func (p *project) nestedStagedCount() int {
	if p.lists.inUse() {
		return 0
	}
	n := 0
	for _, repo := range p.nested.repos {
		n += countStaged(repo.changes)
	}
	return n
}

// nestedOwner finds the deepest discovered checkout containing full and the path within it.
func (p *project) nestedOwner(full string) (*nestedRepo, string) {
	// Core orders the discovered checkouts from shallow to deep.
	for i := len(p.nested.repos) - 1; i >= 0; i-- {
		repo := &p.nested.repos[i]
		if rel, inside := projectRelative(repo.root, full); inside {
			return repo, rel
		}
		// The tree may spell the workspace root through an alias such as macOS's /var.
		// Core's workspace-relative ID also locates the checkout under that spelling.
		if rel, inside := projectRelative(filepath.Join(p.root, filepath.FromSlash(repo.id)), full); inside {
			return repo, rel
		}
	}
	return nil, ""
}

// showRepositoryChangesOf opens the Commit tool window on the repository that owns full: the
// nested repository's group is marked in the window, and the project's own repository is shown
// otherwise.
func (a *App) showRepositoryChangesOf(p *project, full string) {
	p.nested.focus = ""
	if owner, _ := p.nestedOwner(full); owner != nil {
		p.nested.focus = owner.id
	}
	a.showChanges()
}

// nestedRepoUnavailable reports whether id names a nested repository whose latest status read failed.
func (p *project) nestedRepoUnavailable(id string) bool {
	if p.isOwnID(id) {
		return false
	}
	repo, ok := p.nested.repo(id)
	return !ok || repo.err != nil
}

// applyStaging writes Core's staging plan of the repository with ID id, as a click on the
// checkbox of its group asks.
func (a *App) applyStaging(p *project, id string, plan core.StagingPlan) {
	root := p.rootOf(id)
	if p.commit.busy || root == "" || len(plan.Paths) == 0 || p.nestedRepoUnavailable(id) {
		return
	}
	a.writeRepositoryStaging(p, id, root, plan.Operation == core.StageChanges, plan.Paths)
}

// stageNestedChange stages or unstages one change of the nested repository repo, as the
// checkbox of its row asks.
func (a *App) stageNestedChange(p *project, repo nestedRepo, change core.GitChange) {
	if p.commit.busy || !change.CanToggleStaging || p.nestedRepoUnavailable(repo.id) {
		return
	}
	a.writeRepositoryStaging(p, repo.id, repo.root, stagesChange(change), change.StagingPaths())
}

// stageNestedChanges stages every change in changes of the nested repository repo, or unstages
// them all when they are all staged, as the checkbox of a folder row asks.
func (a *App) stageNestedChanges(p *project, repo nestedRepo, changes []core.GitChange) {
	if p.commit.busy || len(changes) == 0 || p.nestedRepoUnavailable(repo.id) {
		return
	}
	if allStaged(changes) {
		if paths := stagedPaths(changes); len(paths) > 0 {
			a.writeRepositoryStaging(p, repo.id, repo.root, false, paths)
		}
		return
	}
	var paths []string
	for _, change := range changes {
		if change.CanToggleStaging && stagesChange(change) {
			paths = append(paths, change.StagingPaths()...)
		}
	}
	if len(paths) > 0 {
		a.writeRepositoryStaging(p, repo.id, repo.root, true, paths)
	}
}

// writeRepositoryStaging queues staging or unstaging paths of the repository at root.
func (a *App) writeRepositoryStaging(p *project, id, root string, stage bool, paths []string) {
	if stage {
		a.performed("git.stage", surfaceButton)
	} else {
		a.performed("git.unstage", surfaceButton)
	}
	op := stagingOp{root: root, stage: stage, paths: append([]string(nil), paths...)}
	if statusRoot := p.git.repositoryRoot(p.root); p.isOwnID(id) && statusRoot != root {
		op.ownStatusRoot = statusRoot
	}
	a.enqueueStaging(p, op)
}

// stageWorkspace writes Core's plan of the change list's checkbox: it stages, or unstages, the
// paths of every repository it names, one repository after another, then reads them again.
func (a *App) stageWorkspace(p *project, plan core.WorkspaceStageAll) {
	if p.commit.busy || len(plan.Repositories) == 0 {
		return
	}
	stage := plan.Operation == core.StageChanges
	type write struct {
		root  string
		paths []string
	}
	var writes []write
	for _, repo := range plan.Repositories {
		if p.nestedRepoUnavailable(repo.ID) {
			continue
		}
		if root := p.rootOf(repo.ID); root != "" && len(repo.Paths) > 0 {
			writes = append(writes, write{root: root, paths: repo.Paths})
		}
	}
	if len(writes) == 0 {
		return
	}
	if stage {
		a.performed("git.stageAll", surfaceButton)
	} else {
		a.performed("git.unstageAll", surfaceButton)
	}
	for _, w := range writes {
		a.enqueueStaging(p, stagingOp{
			root:  w.root,
			stage: stage,
			paths: append([]string(nil), w.paths...),
		})
	}
}
