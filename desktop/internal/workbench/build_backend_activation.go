package workbench

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprefs"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/app"
)

const (
	buildMarkerWatchPathCap  = 256
	buildMarkerProbeMaxDepth = 6
	buildMarkerProbeMaxEntry = 512
	// buildMarkerProbeMaxQueued is every path one read of the workspace watch can bring. Most are
	// files, which a probe drops after one look at the disk.
	buildMarkerProbeMaxQueued = searchEventLimit
	buildMarkerHashMaxBytes   = 2 << 20
)

// buildBackendActivationTimeout bounds on-demand build backend activation. Tests shorten it.
var buildBackendActivationTimeout = pluginServerStartTimeout

type buildFileStamp struct {
	modTime time.Time
	size    int64
	hash    [sha256.Size]byte
	hashed  bool
}

func (s buildFileStamp) equal(other buildFileStamp) bool {
	if !s.modTime.Equal(other.modTime) || s.size != other.size || s.hashed != other.hashed {
		return false
	}
	if s.hashed {
		return s.hash == other.hash
	}
	return true
}

type buildMarkerReloadKey struct {
	instanceID string
	rel        string
}

type buildDetectionSnapshot struct {
	// reloadFolders are the folders whose builds the refresh reads again (recordBuildReloadFolder).
	reloadFolders       []string
	instances           []buildInstance
	systems             []core.BuildSystemSummary
	linkedRoots         map[string][]string
	localLinkedRoots    map[string][]string
	teamLinkedRoots     map[string][]string
	canonicalRoot       string
	pluginIgnoredPaths  []core.BuildPluginIgnoredPaths
	backendTargets      []pluginservice.BuildBackendTarget
	modelInputProducers map[string]buildModelInputProducer
	executionProviders  []pluginservice.ExecutionProvider
	diagErr             error
	syncErr             error
}

type buildMarkerProbeItem struct {
	rel             string
	trackedRoot     bool
	shallowOnly     bool
	expectedMarkers []string
	expectedWatch   []string
	excludedMarkers []string
}

type buildMarkerProbeResult struct {
	reloadAll     bool
	softReloadAll bool
	foundMarkers  []string
}

type buildMarkerProbeItemResult struct {
	item   buildMarkerProbeItem
	result buildMarkerProbeResult
}

type deferredBuildDirProbe struct {
	item              buildMarkerProbeItem
	replayedOnSuccess bool
}

type buildInstanceIdentity struct {
	id            string
	pluginID      string
	version       string
	buildSystemID string
	modelLoadSeq  uint64
	strict        bool
}

func buildInstanceIdentityOf(inst buildInstance) buildInstanceIdentity {
	return buildInstanceIdentity{
		id:            inst.ID,
		pluginID:      inst.PluginID,
		version:       inst.Version,
		buildSystemID: inst.BuildSystemID,
		modelLoadSeq:  inst.modelLoadSeq,
		strict:        true,
	}
}

func (id buildInstanceIdentity) matches(inst buildInstance) bool {
	if inst.ID != id.id {
		return false
	}
	if !id.strict {
		return true
	}
	return inst.PluginID == id.pluginID &&
		inst.Version == id.version &&
		inst.BuildSystemID == id.buildSystemID &&
		inst.modelLoadSeq == id.modelLoadSeq
}

func (id buildInstanceIdentity) matchesOwner(inst buildInstance) bool {
	return inst.ID == id.id &&
		inst.PluginID == id.pluginID &&
		inst.Version == id.version &&
		inst.BuildSystemID == id.buildSystemID
}

func (a *App) detectProjectBuildSystems(ctx context.Context, kernel Kernel, language, workspaceRoot, canonicalRoot string, docs buildprefs.Documents) (buildDetectionSnapshot, error) {
	snapshot := buildDetectionSnapshot{canonicalRoot: canonicalRoot}
	entries, err := a.plugins.Manager.Installed()
	if err != nil {
		return snapshot, err
	}
	var diagErrs []error
	if snapshot.canonicalRoot == "" {
		resolved, rerr := filepath.EvalSymlinks(workspaceRoot)
		if rerr == nil {
			snapshot.canonicalRoot = resolved
		} else if !errors.Is(rerr, fs.ErrNotExist) {
			diagErrs = append(diagErrs, rerr)
		}
		// log-exempt: 预期的缺失：工作区路径不存在时无法规范化，由后续构建检测错误上报。
	}
	installedSnapshot, readErr := a.plugins.ReadInstalled(ctx, entries)
	plugins, buildErr := installedSnapshot.BuildPlugins()
	executionProviders, execErr := installedSnapshot.ExecutionProviders()
	pluginErr := errors.Join(readErr, buildErr, execErr)
	snapshot.executionProviders = executionProviders
	// The manifests carry their option text in the interface language from here on.
	manifests := a.localizeBuildManifests(ctx, kernel, language, plugins)
	byPlugin := make(map[string]pluginservice.BuildPlugin, len(plugins))
	for index, plugin := range plugins {
		plugin.Manifest = manifests[index]
		byPlugin[plugin.PluginID] = plugin
	}
	detection, linkedRoots, localLinkedRoots, teamLinkedRoots, detectErr := detectBuildSystemsWithStoredOptions(ctx, kernel, workspaceRoot, manifests, docs)
	instances := make([]buildInstance, 0, len(detection.Instances))
	for _, detected := range detection.Instances {
		plugin, ok := byPlugin[detected.PluginID]
		if !ok {
			continue
		}
		system, ok := plugin.Systems[detected.BuildSystemID]
		if !ok {
			continue
		}
		instance := buildInstance{
			BuildInstance:    detected,
			PluginID:         plugin.PluginID,
			Version:          plugin.Version,
			Manifest:         plugin.Manifest,
			PackageDirectory: plugin.Directory,
			System:           system,
			// Core projects workspace tasks from an empty model without starting a tool.
			modelLoaded: detected.ModelSource == "",
		}
		if len(detected.Model) != 0 && string(detected.Model) != "null" {
			if err := json.Unmarshal(detected.Model, &instance.Model); err == nil {
				instance.modelLoaded = true
				roots, rootsErr := existingModuleRoots(workspaceRoot, instance.Model.Projects)
				instance.presentModuleRoots = roots
				if rootsErr != nil {
					diagErrs = append(diagErrs, rootsErr)
				}
			} else {
				instance.modelError = err.Error()
				diagErrs = append(diagErrs, err)
			}
		}
		if sync, computed, syncErr := computeBuildSyncFingerprint(ctx, kernel, workspaceRoot, instance, buildProjectPaths(instance.Model.Projects)); syncErr != nil {
			snapshot.syncErr = errors.Join(snapshot.syncErr, syncErr)
		} else if computed {
			instance.syncWatch = sync.Watch
			if instance.modelLoaded {
				instance.syncFingerprint = sync.Fingerprint
			}
		}
		instances = append(instances, instance)
	}
	snapshot.instances = instances
	snapshot.systems = detection.Systems
	snapshot.linkedRoots = linkedRoots
	snapshot.localLinkedRoots = localLinkedRoots
	snapshot.teamLinkedRoots = teamLinkedRoots
	snapshot.pluginIgnoredPaths = detection.PluginIgnoredPaths
	snapshot.backendTargets = resolveBuildBackendTargets(plugins, detection.BackendActivations)
	snapshot.modelInputProducers = collectModelInputProducers(plugins, manifests)
	snapshot.diagErr = errors.Join(diagErrs...)
	return snapshot, errors.Join(pluginErr, detectErr)
}

func (a *App) applyStaticModelErrors(instances []buildInstance) {
	for i := range instances {
		inst := &instances[i]
		if inst.ModelSource == "static" && !inst.modelLoaded && inst.ModelError != nil && inst.modelError == "" {
			inst.modelError = a.launchFailureText(inst.ModelError)
		}
	}
}

func resolveBuildBackendTargets(plugins []pluginservice.BuildPlugin, activations []core.BuildBackendActivation) []pluginservice.BuildBackendTarget {
	if len(activations) == 0 {
		return nil
	}
	targets := make([]pluginservice.BuildBackendTarget, 0, len(activations))
	for _, activation := range activations {
		if activation.PluginID == "" || activation.Index < 0 || activation.Index >= len(plugins) {
			continue
		}
		plugin := plugins[activation.Index]
		if plugin.PluginID != activation.PluginID || plugin.Version == "" {
			continue
		}
		targets = append(targets, pluginservice.BuildBackendTarget{
			PluginID: activation.PluginID,
			Version:  plugin.Version,
		})
	}
	return targets
}

// activatePluginBuildBackends starts the backends Core build detection projected
// for a trusted local workspace, off the window thread, bound to the current
// attempt sequence, detection generation, trust revision, and detected versions.
func (a *App) activatePluginBuildBackends(p *project) {
	if p == nil || p.remote != nil || p.standalone || p.safeMode() || a.plugins == nil || len(p.build.backendTargets) == 0 {
		a.cancelBuildBackendActivation(p)
		return
	}
	a.cancelBuildBackendActivation(p)
	p.build.backendActivationSeq++
	seq := p.build.backendActivationSeq
	workspace := p.pluginContext
	generation := p.build.generation
	trustRevision := p.trust.revision
	targets := slices.Clone(p.build.backendTargets)
	p.build.backendActivationCancel = a.background(p, buildBackendActivationTimeout, func(bgCtx context.Context) func(*App) {
		err := a.plugins.ActivateBuildBackends(bgCtx, workspace, targets)
		return func(a *App) {
			if a.project != p || p.build.generation != generation || p.build.backendActivationSeq != seq {
				// log-exempt: 用户取消：旧批次激活已被新批次、信任变更或检测换代取代。
				return
			}
			p.build.backendActivationCancel = nil
			if p.trust.revision != trustRevision || p.safeMode() {
				// log-exempt: 用户取消：工作区信任已撤销，放弃过期激活结果。
				return
			}
			remaining := filterBuildBackendActivationError(err)
			if remaining == nil {
				// log-exempt: 用户取消：工作区关闭、取消或目标版本已被取代，不作为后台故障上报。
				return
			}
			a.backgroundFailed("plugin_backend_start", remaining)
		}
	})
}

func (a *App) cancelBuildBackendActivation(p *project) {
	if p == nil {
		return
	}
	p.build.backendActivationSeq++
	if p.build.backendActivationCancel != nil {
		p.build.backendActivationCancel()
		p.build.backendActivationCancel = nil
	}
}

// filterBuildBackendActivationError removes benign lifecycle outcomes
// (cancellation, expired workspace context, superseded target version/session)
// from single or joined errors while retaining actionable failures such as
// timeouts, initialize crashes, and manifest/I/O errors.
func filterBuildBackendActivationError(err error) error {
	return filterErrorTree(err, func(leaf error) bool {
		if errors.Is(leaf, context.DeadlineExceeded) {
			return false
		}
		return leaf == context.Canceled ||
			leaf == pluginservice.ErrContextExpired ||
			leaf == pluginservice.ErrBackendSuperseded ||
			errors.Is(leaf, context.Canceled) ||
			errors.Is(leaf, pluginservice.ErrContextExpired) ||
			errors.Is(leaf, pluginservice.ErrBackendSuperseded)
	})
}

// filterBuildMarkerRefreshError strips pure context.Canceled leaves while
// retaining timeouts and all other detection or I/O failures.
func filterBuildMarkerRefreshError(err error) error {
	return filterErrorTree(err, func(leaf error) bool {
		if errors.Is(leaf, context.DeadlineExceeded) {
			return false
		}
		return leaf == context.Canceled || errors.Is(leaf, context.Canceled)
	})
}

// buildLogError drops pure context.Canceled causes while retaining timeouts
// and removing local filesystem path wrappers before logging.
func buildLogError(err error) error {
	remaining := filterBuildMarkerRefreshError(err)
	if remaining == nil {
		return nil
	}
	return documentLogError(remaining)
}

func filterErrorTree(err error, isBenignLeaf func(error) bool) error {
	if err == nil {
		return nil
	}
	if err == context.Canceled || err == pluginservice.ErrContextExpired || err == pluginservice.ErrBackendSuperseded {
		if isBenignLeaf(err) {
			return nil
		}
		return err
	}
	switch wrapped := err.(type) {
	case interface{ Unwrap() []error }:
		var kept []error
		for _, part := range wrapped.Unwrap() {
			if filtered := filterErrorTree(part, isBenignLeaf); filtered != nil {
				kept = append(kept, filtered)
			}
		}
		return errors.Join(kept...)
	case interface{ Unwrap() error }:
		inner := wrapped.Unwrap()
		if inner == nil {
			if isBenignLeaf(err) {
				return nil
			}
			return err
		}
		filtered := filterErrorTree(inner, isBenignLeaf)
		if filtered == nil {
			return nil
		}
		if filtered == inner {
			return err
		}
		return filtered
	default:
		if isBenignLeaf(err) {
			return nil
		}
		return err
	}
}

// syncBuildMarkerWatch keeps the project's shared native filesystem watch
// attached whenever enabled build plugins declare marker file names, so creating
// or renaming a build marker (such as pom.xml) in an empty folder triggers
// lightweight re-detection and on-demand backend activation without requiring
// the Build or Search panels to be open.
func (a *App) syncBuildMarkerWatch(p *project) {
	if p == nil || p.remote != nil || p.standalone || len(p.build.markerNames) == 0 {
		a.detachBuildMarkerWatch(p)
		return
	}
	p.build.watchAttached = true
	if !p.hasInteractiveWatchConsumer() && p.search.watch != nil && p.search.watchReady && !p.search.watchAvailable {
		p.search.watch.close()
		p.search.watch = nil
		p.search.watchReady, p.search.watchAvailable = false, false
	}
	if p.search.watch == nil {
		p.build.watchReady = false
		a.startProjectSearchWatch(p)
	} else {
		p.build.watchReady = p.search.watchReady && p.search.watchAvailable
	}
}

func (a *App) detachBuildMarkerWatch(p *project) {
	if p == nil {
		return
	}
	a.cancelBuildMarkerRefresh(p, false)
	p.build.watchAttached = false
	p.build.watchReady = false
	p.build.watchResyncPending = false
	p.build.watchErrorReported = false
	a.releaseSharedWatchIfUnused(p)
}

func (a *App) cancelBuildMarkerRefresh(p *project, keepPending bool) {
	if p == nil {
		return
	}
	p.build.markerRefreshSeq++
	if p.build.markerRefreshCancel != nil {
		p.build.markerRefreshCancel()
		p.build.markerRefreshCancel = nil
	}
	p.build.markerRefreshing = false
	p.build.markerProbeSeq++
	if p.build.markerProbeCancel != nil {
		p.build.markerProbeCancel()
		p.build.markerProbeCancel = nil
	}
	wasProbing := p.build.markerProbeRunning
	activeProbe := p.build.markerProbeActive
	p.build.markerProbeRunning = false
	p.build.markerProbeActive = nil
	if !keepPending {
		p.build.markerRefreshPending = false
		p.build.markerRefreshPaths = nil
		p.build.markerRefreshReloadAll = false
		p.build.markerRefreshFolders = nil
		p.build.watchResyncPending = false
		p.build.markerProbePending = nil
		p.build.deferredDirProbes = nil
		p.build.savedMarkerStamps = nil
		p.build.watchMarkerStamps = nil
		return
	}
	if wasProbing && len(activeProbe) > 0 {
		p.build.markerProbePending = appendUniqueBuildMarkerProbeItems(p.build.markerProbePending, activeProbe)
		if len(p.build.markerProbePending) > buildMarkerProbeMaxQueued {
			p.build.markerProbePending = nil
			p.build.markerRefreshPending = true
			p.build.markerRefreshReloadAll = true
		}
	}
}

func (a *App) applyBuildMarkerWatch(p *project, ready, available bool, err error, changes app.DirectoryChanges) {
	if p == nil || !p.build.watchAttached {
		return
	}
	if ready && err != nil {
		p.build.watchReady = false
		if a.backgroundWatchOwner(p) == "build_marker_watch" {
			if !p.build.watchErrorReported {
				p.build.watchErrorReported = true
				a.backgroundFailed("build_marker_watch", err)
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
		p.build.watchReady = false
		p.build.watchResyncPending = true
		return
	}
	watchJustReady := false
	if ready && available && !p.build.watchReady {
		p.build.watchReady = true
		p.build.watchErrorReported = false
		if p.build.watchResyncPending {
			p.build.watchResyncPending = false
			// Events were explicitly lost across resync, so cached tool-backed
			// models must refresh once the replacement watch is active.
			p.build.markerRefreshReloadAll = true
		}
		// Close the window between the initial build detection and OS watch registration
		// without forcing a redundant reload of already-loading models on normal open.
		watchJustReady = true
	}
	if len(changes.Names) == 0 {
		if watchJustReady {
			a.refreshBuildMarkers(p)
		}
		return
	}
	directTrigger := watchJustReady
	normalized := make([]string, 0, len(changes.Names))
	for _, raw := range changes.Names {
		if rel := normalizeWatchRelPath(raw); rel != "" {
			normalized = append(normalized, rel)
		}
	}
	parentWithChild := make(map[string]struct{}, len(normalized))
	for _, rel := range normalized {
		for dir := path.Dir(rel); dir != "." && dir != "/"; dir = path.Dir(dir) {
			if _, exists := parentWithChild[dir]; exists {
				break
			}
			parentWithChild[dir] = struct{}{}
		}
	}
	named := p.foldersNamedByBuilds()
	excludedMarkers := outermostMarkersAbove(p.build.instances, p.build.systems)
	var probeCandidates []buildMarkerProbeItem
	for _, rel := range normalized {
		base := path.Base(rel)
		if _, ok := p.build.markerNames[base]; ok {
			recordBuildMarkerPath(p, rel)
			directTrigger = true
			continue
		}
		if _, ok := p.build.syncWatchPaths[rel]; ok {
			recordBuildMarkerPath(p, rel)
			directTrigger = true
			continue
		}
		if rel == buildTeamOptionsFile {
			p.build.markerRefreshReloadAll = true
			directTrigger = true
			continue
		}
		if base == ".gitignore" {
			recordBuildReloadFolder(p, path.Dir(rel))
			directTrigger = true
			continue
		}
		if rel == ".git" || strings.HasPrefix(rel, ".git/") {
			continue
		}
		var expectedWatch []string
		if _, ok := named[rel]; ok {
			for _, item := range matchingInactiveLinkedRoots(rel, p.build.instances, p.build.linkedRoots) {
				item.expectedWatch = syncWatchPathsUnder(item.rel, p.build.syncWatchPaths)
				probeCandidates = append(probeCandidates, item)
			}
			if tracked := matchingTrackedBuildRoots(rel, p.build.instances); len(tracked) > 0 {
				probeCandidates = append(probeCandidates, tracked...)
				continue
			}
			expectedWatch = syncWatchPathsUnder(rel, p.build.syncWatchPaths)
		}
		if _, hasChild := parentWithChild[rel]; hasChild {
			if !hasDotPathSegment(rel) || len(expectedWatch) > 0 {
				excluded := excludedMarkers(rel)
				if len(excluded) < len(p.build.markerNames) || len(expectedWatch) > 0 {
					probeCandidates = append(probeCandidates, buildMarkerProbeItem{
						rel:             rel,
						shallowOnly:     true,
						expectedWatch:   expectedWatch,
						excludedMarkers: excluded,
					})
				}
			}
			continue
		}
		probeCandidates = append(probeCandidates, buildMarkerProbeItem{
			rel:           rel,
			expectedWatch: expectedWatch,
		})
	}
	alreadyReloadAll := p.build.markerRefreshReloadAll
	if directTrigger {
		a.refreshBuildMarkers(p)
	}
	if len(probeCandidates) > 0 && !alreadyReloadAll && !p.build.markerRefreshReloadAll {
		a.enqueueBuildMarkerDirProbe(p, probeCandidates)
	}
}

func normalizeWatchRelPath(name string) string {
	cleaned := path.Clean(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))
	cleaned = strings.TrimPrefix(cleaned, "./")
	cleaned = strings.Trim(cleaned, "/")
	if cleaned == "" || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return ""
	}
	return cleaned
}

func recordBuildMarkerPath(p *project, rel string) {
	if rel == "" {
		return
	}
	if len(p.build.markerRefreshPaths) >= buildMarkerWatchPathCap {
		p.build.markerRefreshReloadAll = true
		return
	}
	if !slices.Contains(p.build.markerRefreshPaths, rel) {
		p.build.markerRefreshPaths = append(p.build.markerRefreshPaths, rel)
	}
}

// recordBuildReloadFolder asks the next refresh to read the builds again that contain the
// workspace-relative folder rel, or that it contains, whichever markers changed.
func recordBuildReloadFolder(p *project, rel string) {
	rel = normalizeWatchRelPath(rel)
	if slices.Contains(p.build.markerRefreshFolders, rel) {
		return
	}
	if len(p.build.markerRefreshFolders) >= buildMarkerWatchPathCap {
		p.build.markerRefreshReloadAll = true
		return
	}
	p.build.markerRefreshFolders = append(p.build.markerRefreshFolders, rel)
}

// buildRelatesToFolder reports whether instance has its root or one of its modules inside the
// folder rel, or contains that folder. Both the workspace folder and an unnamed root are "".
func buildRelatesToFolder(instance buildInstance, rel string) bool {
	relates := func(root string) bool {
		root = normalizeWatchRelPath(root)
		return root == "" || rel == "" || root == rel ||
			strings.HasPrefix(rel, root+"/") || strings.HasPrefix(root, rel+"/")
	}
	return relates(instance.Root) || slices.ContainsFunc(instance.presentModuleRoots, relates)
}

// foldersNamedByBuilds returns every path a build names, its root, its modules, its linked
// builds and the files it syncs with, and every folder above one. A change of any other path
// cannot move or remove what a build names.
func (p *project) foldersNamedByBuilds() map[string]struct{} {
	named := make(map[string]struct{})
	add := func(rel string) {
		for rel = normalizeWatchRelPath(rel); rel != "" && rel != "."; rel = path.Dir(rel) {
			if _, known := named[rel]; known {
				return
			}
			named[rel] = struct{}{}
		}
	}
	for _, instance := range p.build.instances {
		add(instance.Root)
		for _, module := range instance.presentModuleRoots {
			add(module)
		}
	}
	for _, roots := range p.build.linkedRoots {
		for _, root := range roots {
			add(root)
		}
	}
	for file := range p.build.syncWatchPaths {
		add(file)
	}
	return named
}

func fingerprintBuildMarkerFile(full string) (buildFileStamp, bool, error) {
	info, err := os.Stat(full)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			// log-exempt: 预期的缺失：保存或变更去重检查时文件已被删除或尚未落盘，按未命中处理。
			return buildFileStamp{}, false, nil
		}
		return buildFileStamp{}, false, err
	}
	if info.IsDir() {
		return buildFileStamp{}, false, nil
	}
	stamp := buildFileStamp{
		modTime: info.ModTime(),
		size:    info.Size(),
	}
	if info.Size() <= buildMarkerHashMaxBytes {
		data, rerr := os.ReadFile(full)
		if rerr != nil {
			if errors.Is(rerr, fs.ErrNotExist) {
				// log-exempt: 预期的缺失：读取构建标记文件指纹前文件已被删除，按未命中处理。
				return buildFileStamp{}, false, nil
			}
			return buildFileStamp{}, false, rerr
		}
		stamp.hash = sha256.Sum256(data)
		stamp.hashed = true
	}
	return stamp, true, nil
}

func fingerprintBuildMarkerFiles(workspaceRoot string, relPaths []string) (map[string]buildFileStamp, error) {
	if workspaceRoot == "" || len(relPaths) == 0 {
		return nil, nil
	}
	stamps := make(map[string]buildFileStamp, len(relPaths))
	var errs []error
	for _, raw := range relPaths {
		rel := normalizeWatchRelPath(raw)
		if rel == "" {
			continue
		}
		if _, dup := stamps[rel]; dup {
			continue
		}
		stamp, ok, err := fingerprintBuildMarkerFile(filepath.Join(workspaceRoot, filepath.FromSlash(rel)))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if ok {
			stamps[rel] = stamp
		}
	}
	return stamps, errors.Join(errs...)
}

func recordBuildMarkerStamp(target *map[buildMarkerReloadKey]buildFileStamp, key buildMarkerReloadKey, stamp buildFileStamp) {
	if *target == nil {
		*target = make(map[buildMarkerReloadKey]buildFileStamp)
	}
	if len(*target) >= buildMarkerWatchPathCap {
		clear(*target)
	}
	(*target)[key] = stamp
}

func existingModuleRoots(workspaceRoot string, projects []core.BuildProject) ([]string, error) {
	if workspaceRoot == "" || len(projects) == 0 {
		return nil, nil
	}
	seen := make(map[string]struct{}, len(projects))
	var roots []string
	var errs []error
	for _, proj := range projects {
		rel := normalizeWatchRelPath(proj.Path)
		if rel == "" {
			continue
		}
		if _, dup := seen[rel]; dup {
			continue
		}
		info, err := os.Stat(filepath.Join(workspaceRoot, filepath.FromSlash(rel)))
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				// log-exempt: 预期的缺失：构建模型声明的虚拟模块目录当前不在磁盘上，不加入删除追踪。
				continue
			}
			errs = append(errs, err)
			continue
		}
		if !info.IsDir() {
			continue
		}
		seen[rel] = struct{}{}
		roots = append(roots, rel)
	}
	slices.Sort(roots)
	return roots, errors.Join(errs...)
}

func hasDotPathSegment(rel string) bool {
	for _, part := range strings.Split(rel, "/") {
		if strings.HasPrefix(part, ".") {
			return true
		}
	}
	return false
}

// outermostMarkersAbove returns a function that lists, sorted, the markers of the outermost
// builds containing a path. It reads the builds once for every path of a batch.
func outermostMarkersAbove(instances []buildInstance, systems []core.BuildSystemSummary) func(rel string) []string {
	type outermost struct {
		prefix  string
		markers map[string]struct{}
	}
	var builds []outermost
	var markersBySystem map[string]map[string]struct{}
	for _, inst := range instances {
		if !inst.System.Outermost {
			continue
		}
		if markersBySystem == nil {
			markersBySystem = buildMarkersBySystem(instances, systems)
		}
		prefix := normalizeWatchRelPath(inst.Root)
		if prefix != "" {
			prefix += "/"
		}
		builds = append(builds, outermost{prefix: prefix, markers: markersBySystem[inst.BuildSystemID]})
	}
	return func(rel string) []string {
		var excluded []string
		for _, build := range builds {
			if !strings.HasPrefix(rel, build.prefix) {
				continue
			}
			for marker := range build.markers {
				if !slices.Contains(excluded, marker) {
					excluded = append(excluded, marker)
				}
			}
		}
		slices.Sort(excluded)
		return excluded
	}
}

func matchingInactiveLinkedRoots(rel string, instances []buildInstance, linkedRoots map[string][]string) []buildMarkerProbeItem {
	if len(linkedRoots) == 0 {
		return nil
	}
	activeBySystem := make(map[string]map[string]struct{}, len(instances))
	for _, inst := range instances {
		cleanRoot := normalizeWatchRelPath(inst.Root)
		if cleanRoot == "" {
			continue
		}
		set := activeBySystem[inst.BuildSystemID]
		if set == nil {
			set = make(map[string]struct{})
			activeBySystem[inst.BuildSystemID] = set
		}
		set[cleanRoot] = struct{}{}
	}
	seen := make(map[string]struct{})
	var items []buildMarkerProbeItem
	for systemID, roots := range linkedRoots {
		active := activeBySystem[systemID]
		for _, root := range roots {
			cleanRoot := normalizeWatchRelPath(root)
			if cleanRoot == "" {
				continue
			}
			if _, isActive := active[cleanRoot]; isActive {
				continue
			}
			if cleanRoot != rel && !strings.HasPrefix(cleanRoot, rel+"/") {
				continue
			}
			if _, dup := seen[cleanRoot]; dup {
				continue
			}
			seen[cleanRoot] = struct{}{}
			items = append(items, buildMarkerProbeItem{
				rel:         cleanRoot,
				shallowOnly: true,
			})
		}
	}
	slices.SortFunc(items, func(a, b buildMarkerProbeItem) int {
		return strings.Compare(a.rel, b.rel)
	})
	return items
}

func matchingTrackedBuildRoots(rel string, instances []buildInstance) []buildMarkerProbeItem {
	matchesRoot := func(root string) (string, bool) {
		cleanRoot := normalizeWatchRelPath(root)
		if cleanRoot == "" {
			return "", false
		}
		if cleanRoot == rel || strings.HasPrefix(cleanRoot, rel+"/") {
			return cleanRoot, true
		}
		return "", false
	}
	byRoot := make(map[string]int)
	var items []buildMarkerProbeItem
	addRoot := func(cleanRoot string, markers []string) {
		idx, exists := byRoot[cleanRoot]
		if !exists {
			idx = len(items)
			byRoot[cleanRoot] = idx
			items = append(items, buildMarkerProbeItem{
				rel:         cleanRoot,
				trackedRoot: true,
			})
		}
		for _, rawMarker := range markers {
			markerRel := normalizeBuildMarkerPath(cleanRoot, rawMarker)
			if markerRel != "" && !slices.Contains(items[idx].expectedMarkers, markerRel) {
				items[idx].expectedMarkers = append(items[idx].expectedMarkers, markerRel)
			}
		}
	}
	for _, inst := range instances {
		if cleanRoot, ok := matchesRoot(inst.Root); ok {
			addRoot(cleanRoot, inst.Markers)
		}
		for _, modulePath := range inst.presentModuleRoots {
			if cleanRoot, ok := matchesRoot(modulePath); ok {
				addRoot(cleanRoot, nil)
			}
		}
	}
	slices.SortFunc(items, func(a, b buildMarkerProbeItem) int {
		return strings.Compare(a.rel, b.rel)
	})
	return items
}

func normalizeBuildMarkerPath(cleanRoot, rawMarker string) string {
	cleanMarker := normalizeWatchRelPath(rawMarker)
	if cleanMarker == "" {
		return ""
	}
	if cleanRoot == "" || cleanMarker == cleanRoot || strings.HasPrefix(cleanMarker, cleanRoot+"/") {
		return cleanMarker
	}
	return path.Join(cleanRoot, cleanMarker)
}

func sameBuildMarkerProbeItem(left, right buildMarkerProbeItem) bool {
	return left.rel == right.rel &&
		left.trackedRoot == right.trackedRoot &&
		left.shallowOnly == right.shallowOnly &&
		slices.Equal(left.expectedMarkers, right.expectedMarkers) &&
		slices.Equal(left.expectedWatch, right.expectedWatch) &&
		slices.Equal(left.excludedMarkers, right.excludedMarkers)
}

func intersectSortedStrings(left, right []string) []string {
	if len(left) == 0 || len(right) == 0 {
		return nil
	}
	var out []string
	for _, item := range left {
		if slices.Contains(right, item) {
			out = append(out, item)
		}
	}
	return out
}

func appendUniqueBuildMarkerProbeItem(items []buildMarkerProbeItem, item buildMarkerProbeItem) []buildMarkerProbeItem {
	for i := range items {
		if sameBuildMarkerProbeItem(items[i], item) {
			return items
		}
		if items[i].rel != item.rel {
			continue
		}
		if items[i].trackedRoot && item.trackedRoot {
			for _, m := range item.expectedMarkers {
				if !slices.Contains(items[i].expectedMarkers, m) {
					items[i].expectedMarkers = append(items[i].expectedMarkers, m)
				}
			}
			return items
		}
		if !items[i].trackedRoot && !item.trackedRoot {
			if !items[i].shallowOnly {
				// Existing full recursive probe subsumes a shallow probe on the same directory.
				items[i].expectedWatch = mergeExpectedWatch(items[i].expectedWatch, item.expectedWatch)
				return items
			}
			if !item.shallowOnly {
				item.expectedWatch = mergeExpectedWatch(items[i].expectedWatch, item.expectedWatch)
				items[i] = item
				return items
			}
			// Two shallow probes on the same directory: keep only markers excluded by both.
			items[i].excludedMarkers = intersectSortedStrings(items[i].excludedMarkers, item.excludedMarkers)
			items[i].expectedWatch = mergeExpectedWatch(items[i].expectedWatch, item.expectedWatch)
			return items
		}
	}
	return append(items, item)
}

// appendUniqueBuildMarkerProbeItems is appendUniqueBuildMarkerProbeItem for each of more. It
// compares an item only with those of the same path, so a batch of thousands stays cheap.
func appendUniqueBuildMarkerProbeItems(items, more []buildMarkerProbeItem) []buildMarkerProbeItem {
	// Almost every path has one item; the others of a path are found from its first one.
	first := make(map[string]int, len(items)+len(more))
	repeated := make(map[string]bool)
	for i := range items {
		if _, known := first[items[i].rel]; known {
			repeated[items[i].rel] = true
		} else {
			first[items[i].rel] = i
		}
	}
	items = slices.Grow(items, len(more))
	for _, item := range more {
		at, known := first[item.rel]
		if !known {
			first[item.rel] = len(items)
			items = append(items, item)
			continue
		}
		end := at + 1
		if repeated[item.rel] {
			end = len(items)
		}
		if merged := appendUniqueBuildMarkerProbeItem(items[at:end:end], item); len(merged) > end-at {
			repeated[item.rel] = true
			items = append(items, item)
		}
	}
	return items
}

// enqueueBuildMarkerDirProbe inspects non-marker changed paths off the window
// thread so moved-in directories (including dotted names like module.v2) and
// deleted tracked build roots trigger detection while ordinary regular file
// edits and Windows parent-directory mtime notifications do not invoke a full
// Core build traversal or model reload storm.
func (a *App) enqueueBuildMarkerDirProbe(p *project, items []buildMarkerProbeItem) {
	if p == nil || p.remote != nil || p.standalone || (!p.build.loaded && !p.build.loading) || len(p.build.markerNames) == 0 {
		return
	}
	p.build.markerProbePending = appendUniqueBuildMarkerProbeItems(p.build.markerProbePending, items)
	if len(p.build.markerProbePending) > buildMarkerProbeMaxQueued {
		p.build.markerProbePending = nil
		p.build.markerRefreshReloadAll = true
		a.refreshBuildMarkers(p)
		return
	}
	a.runBuildMarkerDirProbe(p)
}

func enclosingOutermostInstances(rel string, instances []buildInstance) []buildInstance {
	var out []buildInstance
	for _, inst := range instances {
		if !inst.System.Outermost || inst.ModelSource == "" {
			continue
		}
		cleanRoot := normalizeWatchRelPath(inst.Root)
		if cleanRoot != "" && !strings.HasPrefix(rel, cleanRoot+"/") {
			continue
		}
		out = append(out, inst)
	}
	return out
}

func enclosingLoadingOutermostInstances(rel string, instances []buildInstance) []buildInstance {
	var out []buildInstance
	for _, inst := range enclosingOutermostInstances(rel, instances) {
		if inst.modelLoading {
			out = append(out, inst)
		}
	}
	return out
}

func nonLoadingInstanceOwnsPath(markerRel string, instances []buildInstance, markersBySystem map[string]map[string]struct{}) bool {
	base := path.Base(markerRel)
	for _, inst := range instances {
		if inst.modelLoading {
			continue
		}
		if slices.Contains(inst.syncWatch, markerRel) {
			return true
		}
		if _, ok := markersBySystem[inst.BuildSystemID][base]; ok {
			if _, enclosed := enclosingBuildRootDepth(inst.Root, markerRel); enclosed {
				return true
			}
		}
	}
	return false
}

func probeResultBelongsOnlyToLoadingOutermost(item buildMarkerProbeItem, result buildMarkerProbeResult, instances []buildInstance, systems []core.BuildSystemSummary) (deferItem bool, immediateMarkers []string) {
	if item.trackedRoot || result.reloadAll {
		return false, result.foundMarkers
	}
	enclosing := enclosingOutermostInstances(item.rel, instances)
	loading := make([]buildInstance, 0, len(enclosing))
	hasNonLoadingEnclosing := false
	for _, inst := range enclosing {
		if inst.modelLoading {
			loading = append(loading, inst)
		} else {
			hasNonLoadingEnclosing = true
		}
	}
	if len(loading) == 0 {
		return false, result.foundMarkers
	}
	markersBySystem := buildMarkersBySystem(instances, systems)
	loadingMarkers := make(map[string]struct{})
	loadingWatch := make(map[string]struct{})
	for _, inst := range loading {
		for marker := range markersBySystem[inst.BuildSystemID] {
			loadingMarkers[marker] = struct{}{}
		}
		for _, w := range inst.syncWatch {
			loadingWatch[w] = struct{}{}
		}
	}
	deferredAny := false
	for _, markerRel := range result.foundMarkers {
		if nonLoadingInstanceOwnsPath(markerRel, instances, markersBySystem) {
			immediateMarkers = append(immediateMarkers, markerRel)
			continue
		}
		base := path.Base(markerRel)
		_, isLoadingMarker := loadingMarkers[base]
		_, isLoadingWatch := loadingWatch[markerRel]
		if isLoadingMarker || isLoadingWatch {
			deferredAny = true
			continue
		}
		immediateMarkers = append(immediateMarkers, markerRel)
	}
	// Evaluate foundMarkers before softReloadAll so a non-loading sibling's
	// expectedWatch or marker hit is never swallowed by a soft overflow on the
	// same directory.
	if result.softReloadAll {
		return !hasNonLoadingEnclosing, immediateMarkers
	}
	return deferredAny, immediateMarkers
}

func (a *App) deferBuildDirProbe(p *project, item buildMarkerProbeItem) bool {
	if p == nil {
		return false
	}
	for i := range p.build.deferredDirProbes {
		if sameBuildMarkerProbeItem(p.build.deferredDirProbes[i].item, item) {
			return false
		}
		if p.build.deferredDirProbes[i].item.rel == item.rel && !p.build.deferredDirProbes[i].item.trackedRoot && !item.trackedRoot {
			merged := appendUniqueBuildMarkerProbeItem([]buildMarkerProbeItem{p.build.deferredDirProbes[i].item}, item)
			p.build.deferredDirProbes[i].item = merged[0]
			return false
		}
	}
	p.build.deferredDirProbes = append(p.build.deferredDirProbes, deferredBuildDirProbe{item: item})
	if len(p.build.deferredDirProbes) > buildMarkerProbeMaxQueued {
		p.build.deferredDirProbes = nil
		p.build.markerRefreshReloadAll = true
		return true
	}
	return false
}

// reconcileDeferredBuildDirProbes re-evaluates directory probes deferred while
// an enclosing outermost build instance was loading. When replay is true (a
// model finished loading), items now covered by presentModuleRoots turn into
// trackedRoot existence checks instead of triggering recursive marker scans
// over unmodified submodule trees (so a directory like mod-1 that only sent
// its dir name during modelLoading and then entered presentModuleRoots follows
// the steady-state trackedRoot check); items still absent from
// presentModuleRoots (such as newly moved-in submodules) are probed normally.
// If an inner enclosing instance succeeds while an outer enclosing instance is
// still loading, replayedOnSuccess stays true so a later failure of the outer
// instance still replays the probe. When replay is false and no enclosing
// instance succeeded, probes no longer enclosed by any loading outermost
// instance are dropped to avoid retrying a failed load from an unmodified
// directory notification.
func (a *App) reconcileDeferredBuildDirProbes(p *project, replay bool) {
	if p == nil || len(p.build.deferredDirProbes) == 0 {
		return
	}
	pending := p.build.deferredDirProbes
	p.build.deferredDirProbes = nil
	var toEnqueue []buildMarkerProbeItem
	for _, entry := range pending {
		if len(enclosingLoadingOutermostInstances(entry.item.rel, p.build.instances)) > 0 {
			if replay {
				entry.replayedOnSuccess = true
			}
			p.build.deferredDirProbes = append(p.build.deferredDirProbes, entry)
			continue
		}
		if !replay && !entry.replayedOnSuccess {
			continue
		}
		if tracked := matchingTrackedBuildRoots(entry.item.rel, p.build.instances); len(tracked) > 0 {
			for _, trackedItem := range tracked {
				toEnqueue = appendUniqueBuildMarkerProbeItem(toEnqueue, trackedItem)
			}
			continue
		}
		toEnqueue = appendUniqueBuildMarkerProbeItem(toEnqueue, entry.item)
	}
	if len(toEnqueue) > 0 {
		a.enqueueBuildMarkerDirProbe(p, toEnqueue)
	}
}

func (a *App) runBuildMarkerDirProbe(p *project) {
	if p == nil || p.build.loading || p.build.markerProbeRunning || len(p.build.markerProbePending) == 0 || len(p.build.markerNames) == 0 {
		return
	}
	p.build.markerProbeRunning = true
	p.build.markerProbeSeq++
	seq := p.build.markerProbeSeq
	generation := p.build.generation
	candidates := p.build.markerProbePending
	p.build.markerProbePending = nil
	p.build.markerProbeActive = candidates
	workspaceRoot := p.root
	markerNames := make(map[string]struct{}, len(p.build.markerNames))
	for name := range p.build.markerNames {
		markerNames[name] = struct{}{}
	}
	p.build.markerProbeCancel = a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		itemResults := probeDirectoryItemsForBuildMarkers(ctx, workspaceRoot, candidates, markerNames)
		return func(a *App) {
			if a.project != p || p.build.generation != generation || p.build.markerProbeSeq != seq {
				return
			}
			p.build.markerProbeRunning = false
			p.build.markerProbeCancel = nil
			p.build.markerProbeActive = nil
			triggerRefresh := false
			for _, entry := range itemResults {
				if entry.result.reloadAll {
					p.build.markerProbePending = nil
					p.build.deferredDirProbes = nil
					p.build.markerRefreshReloadAll = true
					a.refreshBuildMarkers(p)
					return
				}
				deferItem, immediateMarkers := probeResultBelongsOnlyToLoadingOutermost(entry.item, entry.result, p.build.instances, p.build.systems)
				if deferItem && a.deferBuildDirProbe(p, entry.item) {
					p.build.markerProbePending = nil
					a.refreshBuildMarkers(p)
					return
				}
				if entry.result.softReloadAll && !deferItem {
					// The folder holds more than a probe reads, or rules of its own.
					recordBuildReloadFolder(p, entry.item.rel)
					triggerRefresh = true
				}
				for _, markerRel := range immediateMarkers {
					recordBuildMarkerPath(p, markerRel)
					triggerRefresh = true
				}
			}
			if triggerRefresh {
				a.refreshBuildMarkers(p)
				return
			}
			a.runBuildMarkerDirProbe(p)
		}
	})
}

func probeDirectoryItemsForBuildMarkers(ctx context.Context, workspaceRoot string, candidates []buildMarkerProbeItem, markerNames map[string]struct{}) []buildMarkerProbeItemResult {
	if len(markerNames) == 0 || len(candidates) == 0 {
		return nil
	}
	results := make([]buildMarkerProbeItemResult, 0, len(candidates))
	for _, item := range candidates {
		if ctx.Err() != nil {
			return nil
		}
		res := probeSingleDirectoryForBuildMarkers(ctx, workspaceRoot, item, markerNames)
		results = append(results, buildMarkerProbeItemResult{item: item, result: res})
		if res.reloadAll {
			break
		}
	}
	return results
}

func probeDirectoriesForBuildMarkers(ctx context.Context, workspaceRoot string, candidates []buildMarkerProbeItem, markerNames map[string]struct{}) buildMarkerProbeResult {
	var result buildMarkerProbeResult
	for _, entry := range probeDirectoryItemsForBuildMarkers(ctx, workspaceRoot, candidates, markerNames) {
		if entry.result.reloadAll || entry.result.softReloadAll {
			return buildMarkerProbeResult{reloadAll: true}
		}
		for _, markerRel := range entry.result.foundMarkers {
			if !slices.Contains(result.foundMarkers, markerRel) {
				result.foundMarkers = append(result.foundMarkers, markerRel)
			}
		}
	}
	return result
}

func probeSingleDirectoryForBuildMarkers(ctx context.Context, workspaceRoot string, item buildMarkerProbeItem, markerNames map[string]struct{}) buildMarkerProbeResult {
	var result buildMarkerProbeResult
	if ctx.Err() != nil {
		return buildMarkerProbeResult{}
	}
	full := filepath.Join(workspaceRoot, filepath.FromSlash(item.rel))
	if item.trackedRoot {
		info, err := os.Stat(full)
		if err != nil || !info.IsDir() {
			// Tracked build root / module root disappeared, became a non-directory, or errored.
			return buildMarkerProbeResult{reloadAll: true}
		}
		for _, markerRel := range item.expectedMarkers {
			markerFull := filepath.Join(workspaceRoot, filepath.FromSlash(markerRel))
			markerInfo, merr := os.Stat(markerFull)
			if merr != nil || markerInfo.IsDir() {
				// Expected marker of a tracked build instance disappeared or errored.
				return buildMarkerProbeResult{reloadAll: true}
			}
		}
		return result
	}
	info, err := os.Stat(full)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			// log-exempt: 预期的缺失：探测前路径已被删除或移动，无需触发构建扫描。
			return result
		}
		// Non-ENOENT filesystem errors conservatively escalate to Core build.detect
		// so structured detection/logging handles traversal failures.
		return buildMarkerProbeResult{reloadAll: true}
	}
	if !info.IsDir() {
		return result
	}
	for _, watchRel := range item.expectedWatch {
		if ctx.Err() != nil {
			return buildMarkerProbeResult{}
		}
		watchInfo, werr := os.Stat(filepath.Join(workspaceRoot, filepath.FromSlash(watchRel)))
		if werr != nil {
			if errors.Is(werr, fs.ErrNotExist) {
				// log-exempt: 预期的缺失：声明的 sync.watch 文件尚未存在，不应视为失效。
				continue
			}
			return buildMarkerProbeResult{reloadAll: true}
		}
		if !watchInfo.IsDir() && !slices.Contains(result.foundMarkers, watchRel) {
			result.foundMarkers = append(result.foundMarkers, watchRel)
		}
	}
	if item.shallowOnly {
		for marker := range markerNames {
			if ctx.Err() != nil {
				return buildMarkerProbeResult{}
			}
			if slices.Contains(item.excludedMarkers, marker) {
				continue
			}
			markerInfo, merr := os.Stat(filepath.Join(full, marker))
			if merr != nil {
				if errors.Is(merr, fs.ErrNotExist) {
					// log-exempt: 预期的缺失：目录中不存在该构建标记文件。
					continue
				}
				return buildMarkerProbeResult{reloadAll: true}
			}
			if !markerInfo.IsDir() {
				markerRel := path.Join(item.rel, marker)
				if !slices.Contains(result.foundMarkers, markerRel) {
					result.foundMarkers = append(result.foundMarkers, markerRel)
				}
				break
			}
		}
		return result
	}
	foundMarkers, softReloadAll, hardReloadAll := dirMayContainBuildMarkerDetailed(ctx, workspaceRoot, item.rel, markerNames)
	if hardReloadAll {
		return buildMarkerProbeResult{reloadAll: true}
	}
	if softReloadAll {
		result.softReloadAll = true
		return result
	}
	for _, markerRel := range foundMarkers {
		if !slices.Contains(result.foundMarkers, markerRel) {
			result.foundMarkers = append(result.foundMarkers, markerRel)
		}
	}
	return result
}

func dirMayContainBuildMarker(ctx context.Context, workspaceRoot, relDir string, markerNames map[string]struct{}) ([]string, bool) {
	found, softReloadAll, hardReloadAll := dirMayContainBuildMarkerDetailed(ctx, workspaceRoot, relDir, markerNames)
	return found, softReloadAll || hardReloadAll
}

func dirMayContainBuildMarkerDetailed(ctx context.Context, workspaceRoot, relDir string, markerNames map[string]struct{}) (foundMarkers []string, softReloadAll bool, hardReloadAll bool) {
	type item struct {
		path  string
		rel   string
		depth int
	}
	queue := []item{{
		path:  filepath.Join(workspaceRoot, filepath.FromSlash(relDir)),
		rel:   relDir,
		depth: 0,
	}}
	visited := 0
	for len(queue) > 0 {
		if ctx.Err() != nil {
			return nil, false, false
		}
		current := queue[0]
		queue = queue[1:]
		entries, err := os.ReadDir(current.path)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				// log-exempt: 预期的缺失：探测目录在遍历期间被删除或移动，跳过该目录。
				continue
			}
			return nil, false, true
		}
		for _, entry := range entries {
			visited++
			if visited > buildMarkerProbeMaxEntry {
				return nil, true, false
			}
			name := entry.Name()
			if name == ".gitignore" {
				return nil, true, false
			}
			if _, ok := markerNames[name]; ok && !entry.IsDir() {
				return []string{path.Join(current.rel, name)}, false, false
			}
			if entry.IsDir() {
				if strings.HasPrefix(name, ".") || current.depth >= buildMarkerProbeMaxDepth {
					continue
				}
				queue = append(queue, item{
					path:  filepath.Join(current.path, name),
					rel:   path.Join(current.rel, name),
					depth: current.depth + 1,
				})
			}
		}
	}
	return nil, false, false
}

// refreshBuildMarkers runs a lightweight build detection after a marker watch
// event without discarding loaded build models or test results when the
// detected instance set did not change.
func (a *App) refreshBuildMarkers(p *project) {
	if p == nil || p.remote != nil || p.standalone || (!p.build.loaded && !p.build.loading) || a.plugins == nil || a.plugins.Backend == nil {
		return
	}
	if p.build.loading || p.build.markerRefreshing {
		p.build.markerRefreshPending = true
		return
	}
	p.build.markerRefreshing = true
	p.build.markerRefreshSeq++
	seq := p.build.markerRefreshSeq
	generation := p.build.generation
	changedPaths := p.build.markerRefreshPaths
	reloadAll, reloadFolders := p.build.markerRefreshReloadAll, p.build.markerRefreshFolders
	p.build.markerRefreshPaths = nil
	p.build.markerRefreshReloadAll = false
	p.build.markerRefreshFolders = nil
	kernel, prefs := a.kernel, a.buildPrefsStore()
	language := a.language().Code()
	workspaceRoot, canonicalRoot := p.root, p.build.canonicalRoot
	baselines := snapshotBuildSyncBaselines(p.build.instances)
	p.build.markerRefreshCancel = a.background(p, buildRequestTimeout, func(ctx context.Context) func(*App) {
		docs, docsErr := buildprefs.Read(ctx, prefs, workspaceRoot)
		if docsErr != nil {
			return func(a *App) {
				a.finishBuildMarkerRefreshWithSync(p, generation, seq, changedPaths, nil, nil, nil, reloadAll, buildDetectionSnapshot{canonicalRoot: canonicalRoot}, docsErr)
			}
		}
		snapshot, err := a.detectProjectBuildSystems(ctx, kernel, language, workspaceRoot, canonicalRoot, docs)
		currentSync, syncErr := computeCurrentBuildSyncFingerprints(ctx, kernel, workspaceRoot, snapshot.instances, baselines)
		if syncErr != nil {
			snapshot.syncErr = errors.Join(snapshot.syncErr, syncErr)
		}
		var changedStamps map[string]buildFileStamp
		var stampErr error
		if !reloadAll && len(changedPaths) > 0 {
			changedStamps, stampErr = fingerprintBuildMarkerFiles(workspaceRoot, changedPaths)
			if stampErr != nil {
				snapshot.diagErr = errors.Join(snapshot.diagErr, stampErr)
			}
		}
		snapshot.reloadFolders = reloadFolders
		return func(a *App) {
			a.finishBuildMarkerRefreshWithSync(p, generation, seq, changedPaths, changedStamps, baselines, currentSync, reloadAll, snapshot, err)
		}
	})
}

func (a *App) finishBuildMarkerRefresh(p *project, generation, seq uint64, changedPaths []string, changedStamps map[string]buildFileStamp, reloadAll bool, snapshot buildDetectionSnapshot, err error) {
	a.finishBuildMarkerRefreshWithSync(p, generation, seq, changedPaths, changedStamps, nil, nil, reloadAll, snapshot, err)
}

func (a *App) finishBuildMarkerRefreshWithSync(p *project, generation, seq uint64, changedPaths []string, changedStamps map[string]buildFileStamp, baselines map[string]buildSyncBaseline, currentSync map[string]core.BuildSyncFingerprint, reloadAll bool, snapshot buildDetectionSnapshot, err error) {
	if a.project != p || p.build.generation != generation || p.build.markerRefreshSeq != seq {
		// log-exempt: 用户取消：刷新已被新的检测代次、后续刷新或项目关闭取代。
		return
	}
	p.build.markerRefreshing = false
	p.build.markerRefreshCancel = nil
	if p.build.markerRefreshPending {
		p.build.markerRefreshPending = false
		defer a.refreshBuildMarkers(p)
	} else if len(p.build.markerProbePending) > 0 {
		defer a.runBuildMarkerDirProbe(p)
	}
	if snapshot.diagErr != nil {
		// log-exempt: 用户取消：仅包含 context.Canceled 的辅助探测错误不记为后台故障。
		if remaining := buildLogError(snapshot.diagErr); remaining != nil {
			a.backgroundFailed("build_marker_refresh", remaining)
		}
	}
	if snapshot.syncErr != nil {
		// log-exempt: 用户取消：仅包含 context.Canceled 的指纹计算错误不记为后台故障。
		if remaining := buildLogError(snapshot.syncErr); remaining != nil {
			a.backgroundFailed("build_sync_fingerprint", remaining)
		}
	}
	if err != nil {
		// log-exempt: 用户取消：当 err 仅包含 context.Canceled 时 buildLogError 返回 nil，不作为后台故障上报。
		if remaining := buildLogError(err); remaining != nil {
			a.backgroundFailed("build_marker_refresh", remaining)
		}
		if len(snapshot.instances) == 0 && len(snapshot.systems) == 0 {
			return
		}
	}
	if err == nil || len(snapshot.instances) > 0 {
		p.build.failed = ""
	}
	p.build.systems = snapshot.systems
	p.build.markerNames = buildMarkerNameSet(snapshot.systems)
	if snapshot.canonicalRoot != "" && p.build.canonicalRoot == "" {
		p.build.canonicalRoot = snapshot.canonicalRoot
	}
	p.build.pluginIgnoredPaths = snapshot.pluginIgnoredPaths
	a.syncBuildMarkerWatch(p)
	a.applyStaticModelErrors(snapshot.instances)

	instancesSame := sameBuildDetectionInstances(p.build.instances, snapshot.instances)
	targetsSame := slices.Equal(p.build.backendTargets, snapshot.backendTargets)
	linkedSame := sameLinkedRoots(p.build.linkedRoots, snapshot.linkedRoots) &&
		sameLinkedRoots(p.build.localLinkedRoots, snapshot.localLinkedRoots) &&
		sameLinkedRoots(p.build.teamLinkedRoots, snapshot.teamLinkedRoots)
	reportSnapshotErr := func(snapshotErr error) {
		a.backgroundFailed("build_model_input_snapshot", snapshotErr)
	}
	oldProducers := snapshotProducerSlots(p.build.modelInputProducers, p.build.instances, reportSnapshotErr)
	if instancesSame && targetsSame && linkedSame {
		p.build.modelInputProducers = snapshot.modelInputProducers
		for i := range p.build.instances {
			if p.build.instances[i].ModelSource == "static" && p.build.instances[i].pendingOptions == nil {
				p.build.instances[i].presentModuleRoots = snapshot.instances[i].presentModuleRoots
				if len(snapshot.instances[i].syncWatch) > 0 {
					p.build.instances[i].syncWatch = snapshot.instances[i].syncWatch
				}
				if snapshot.instances[i].modelLoaded && snapshot.instances[i].syncFingerprint != "" {
					p.build.instances[i].syncFingerprint = snapshot.instances[i].syncFingerprint
				}
			}
		}
		p.build.syncWatchPaths = buildSyncWatchPathSet(p.build.instances)
		newProducers := snapshotProducerSlots(p.build.modelInputProducers, p.build.instances, reportSnapshotErr)
		if changedSlots := diffProducerSlots(oldProducers, newProducers); len(changedSlots) > 0 {
			a.notifyModelInputProducerChanged(p, changedSlots...)
		}
		a.reloadAffectedBuildModels(p, changedPaths, changedStamps, baselines, currentSync, reloadAll, snapshot.reloadFolders...)
		return
	}

	var selectedIdentity buildInstanceIdentity
	hasSelection := false
	if current := p.selectedBuildInstance(); current != nil {
		selectedIdentity = buildInstanceIdentityOf(*current)
		hasSelection = true
	}
	prevTargets := p.build.backendTargets
	merged, revokedTestIDs, depsInvalidated := reconcileBuildMarkerInstances(p.build.instances, snapshot.instances)
	for _, id := range revokedTestIDs {
		p.revokeBuildTests(id)
	}
	if depsInvalidated {
		p.reloadBuildDependencies()
	}
	p.build.linkedRoots = snapshot.linkedRoots
	p.build.localLinkedRoots = snapshot.localLinkedRoots
	p.build.teamLinkedRoots = snapshot.teamLinkedRoots
	p.build.modelInputProducers = snapshot.modelInputProducers
	p.build.instances = merged
	p.invalidateRunConfigGroups()
	a.reconcileBuildTools(p)
	p.build.syncWatchPaths = buildSyncWatchPathSet(merged)
	newProducers := snapshotProducerSlots(p.build.modelInputProducers, merged, reportSnapshotErr)
	if changedSlots := diffProducerSlots(oldProducers, newProducers); len(changedSlots) > 0 {
		a.notifyModelInputProducerChanged(p, changedSlots...)
	}
	a.pruneBuildDiagnostics(merged, revokedTestIDs...)
	p.build.backendTargets = snapshot.backendTargets
	p.tree.clearModuleRoots()
	for _, instance := range merged {
		if instance.modelLoaded {
			p.tree.changeModuleRoots(instance.Model.Projects, 1)
		}
	}
	a.publishWorkspaceBuildOptions(p)
	if hasSelection {
		if idx := slices.IndexFunc(merged, func(inst buildInstance) bool {
			return selectedIdentity.matchesOwner(inst)
		}); idx >= 0 {
			p.build.selected = idx
			if p.build.projectID != "" && merged[idx].modelLoaded {
				if _, ok := buildProjectByID(merged[idx].Model, p.build.projectID); !ok {
					p.build.projectID, p.build.targetID, p.build.taskID = "", "", ""
				}
			}
		} else {
			p.build.selected = 0
			p.build.projectID, p.build.targetID, p.build.taskID = "", "", ""
		}
	} else if p.build.selected >= len(merged) {
		p.build.selected = 0
		p.build.projectID, p.build.targetID, p.build.taskID = "", "", ""
	}
	a.refreshRunConfigurations(p)
	if len(p.build.backendTargets) == 0 {
		a.cancelBuildBackendActivation(p)
	} else if !p.safeMode() && !slices.Equal(prevTargets, p.build.backendTargets) {
		a.activatePluginBuildBackends(p)
	}
	if len(merged) == 0 {
		p.build.deferredDirProbes = nil
		p.build.status = a.text.Build.NoBuildSystems
		return
	}
	a.reconcileDeferredBuildDirProbes(p, false)
	p.build.status = ""
	a.reloadAffectedBuildModels(p, changedPaths, changedStamps, baselines, currentSync, reloadAll, snapshot.reloadFolders...)
	if sel := p.selectedBuildInstance(); sel != nil && !sel.modelLoaded && !sel.modelLoading && sel.modelError == "" {
		a.loadBuildModel(p, p.build.selected)
	}
	a.loadTitleRunConfigs(p)
}

// reloadAffectedBuildModels refreshes tool-backed models (and static models
// with unconfirmed pendingOptions) affected by external marker changes, path
// overflow, directory moves, or watcher resync, without committing pending
// option edits, triggering modal trust prompts in safe mode, or duplicating a
// model reload already started by an in-editor marker save.
func (a *App) reloadAffectedBuildModels(p *project, changedPaths []string, changedStamps map[string]buildFileStamp, baselines map[string]buildSyncBaseline, currentSync map[string]core.BuildSyncFingerprint, reloadAll bool, reloadFolders ...string) {
	if p == nil || len(p.build.instances) == 0 {
		return
	}
	affected := make([]bool, len(p.build.instances))
	var affectedPaths map[int][]string
	if reloadAll {
		p.build.savedMarkerStamps = nil
		p.build.watchMarkerStamps = nil
		for i := range affected {
			affected[i] = true
		}
	} else {
		if len(changedPaths) > 0 {
			affectedPaths = affectedBuildInstancePaths(p, changedPaths)
			for idx, paths := range affectedPaths {
				instanceID := p.build.instances[idx].ID
				var remaining []string
				for _, rel := range paths {
					key := buildMarkerReloadKey{instanceID: instanceID, rel: rel}
					if saved, ok := p.build.savedMarkerStamps[key]; ok {
						if current, hasStamp := changedStamps[rel]; hasStamp && saved.equal(current) {
							continue
						}
						delete(p.build.savedMarkerStamps, key)
					}
					if watched, ok := p.build.watchMarkerStamps[key]; ok {
						if current, hasStamp := changedStamps[rel]; hasStamp && watched.equal(current) {
							continue
						}
						delete(p.build.watchMarkerStamps, key)
					}
					remaining = append(remaining, rel)
				}
				if len(remaining) > 0 {
					inst := p.build.instances[idx]
					cur, hasCur := currentSync[inst.ID]
					if inst.modelLoaded && !inst.modelLoading && inst.modelError == "" &&
						syncBaselineMatchesInstance(baselines, inst) &&
						hasCur && cur.Fingerprint != "" &&
						cur.Fingerprint == inst.syncFingerprint &&
						allPathsCoveredBySyncWatch(remaining, inst.syncWatch) {
						delete(affectedPaths, idx)
						continue
					}
					affected[idx] = true
					affectedPaths[idx] = remaining
				} else {
					delete(affectedPaths, idx)
				}
			}
		}
		for idx := range p.build.instances {
			if slices.ContainsFunc(reloadFolders, func(rel string) bool { return buildRelatesToFolder(p.build.instances[idx], rel) }) {
				affected[idx] = true
			}
			if affected[idx] {
				continue
			}
			inst := p.build.instances[idx]
			if !inst.modelLoaded || inst.modelLoading || !syncBaselineMatchesInstance(baselines, inst) {
				continue
			}
			if cur, hasCur := currentSync[inst.ID]; hasCur && cur.Fingerprint != "" && cur.Fingerprint != inst.syncFingerprint {
				affected[idx] = true
			}
		}
	}
	depsReloaded := false
	for index, hit := range affected {
		if !hit {
			continue
		}
		instance := &p.build.instances[index]
		if instance.ModelSource == "" {
			continue
		}
		if instance.System.ModelSharing && !(instance.ModelSource == "static" && instance.pendingOptions == nil) {
			instance.modelStale = true
			a.notifyModelInputProducerChanged(p, core.BuildModelInputSlot{
				PluginID:      instance.PluginID,
				BuildSystemID: instance.BuildSystemID,
			})
		}
		reloaded := false
		if instance.ModelSource == "static" {
			// When pendingOptions == nil, Core's build.detect already decoded the
			// fresh static model/error and reconcileBuildMarkerInstances applied it.
			// When pendingOptions != nil, re-decode with the applied options only.
			if instance.pendingOptions == nil {
				continue
			}
			p.revokeBuildTests(instance.ID)
			if !depsReloaded {
				p.reloadBuildDependencies()
				depsReloaded = true
			}
			a.reloadStaticBuildModelWithAppliedOptions(p, index)
			reloaded = true
		} else {
			p.revokeBuildTests(instance.ID)
			if !depsReloaded {
				p.reloadBuildDependencies()
				depsReloaded = true
			}
			if p.safeMode() {
				instance.modelReloadPending = false
				p.unloadBuildModel(instance)
				a.skipUntrustedModel(instance)
				continue
			}
			if instance.modelLoading {
				instance.modelReloadPending = true
				reloaded = true
			} else if instance.modelStopped {
				continue
			} else if instance.modelLoaded || instance.modelError != "" {
				p.unloadBuildModel(instance)
				instance.modelError, instance.modelStopped = "", false
				a.loadBuildModelWith(p, index, true)
				reloaded = true
			}
		}
		if reloaded && !reloadAll {
			for _, rel := range affectedPaths[index] {
				if stamp, ok := changedStamps[rel]; ok {
					recordBuildMarkerStamp(&p.build.watchMarkerStamps, buildMarkerReloadKey{
						instanceID: instance.ID,
						rel:        rel,
					}, stamp)
				}
			}
		}
	}
}

func (a *App) reloadStaticBuildModelWithAppliedOptions(p *project, index int) {
	if p == nil || index < 0 || index >= len(p.build.instances) {
		return
	}
	instance := &p.build.instances[index]
	if instance.modelLoading {
		instance.modelReloadPending = true
		return
	}
	p.unloadBuildModel(instance)
	p.build.modelLoadSeq++
	instance.modelLoadSeq = p.build.modelLoadSeq
	instance.modelLoading = true
	instance.modelError, instance.modelStopped = "", false
	captured := *instance
	if captured.System.ModelSharing {
		a.notifyModelInputProducerChanged(p, core.BuildModelInputSlot{
			PluginID:      captured.PluginID,
			BuildSystemID: captured.BuildSystemID,
		})
	}
	generation := p.build.generation
	kernel := a.kernel
	a.background(p, buildRequestTimeout, func(ctx context.Context) func(*App) {
		model, err := kernel.DecodeBuildModel(ctx, captured.Manifest, captured.BuildSystemID, core.BuildDecodeModelRequest{
			WorkspaceRoot: p.root,
			Root:          captured.Root,
			Options:       captured.Options,
		})
		var presentRoots []string
		var rootsErr error
		var sync core.BuildSyncFingerprint
		var syncComputed bool
		var syncErr error
		if err == nil && p.remote == nil {
			presentRoots, rootsErr = existingModuleRoots(p.root, model.Projects)
			sync, syncComputed, syncErr = computeBuildSyncFingerprint(ctx, kernel, p.root, captured, buildProjectPaths(model.Projects))
		}
		return func(a *App) {
			if a.project != p || p.build.generation != generation {
				// log-exempt: 用户取消：构建检测已换代或项目已关闭，放弃过期静态模型解码结果。
				return
			}
			if rootsErr != nil {
				a.backgroundFailed("build_marker_watch", rootsErr)
			}
			// log-exempt: 用户取消：仅包含 context.Canceled 的指纹计算错误不记为后台故障。
			if safeErr := buildLogError(syncErr); safeErr != nil {
				a.backgroundFailed("build_sync_fingerprint", safeErr)
			}
			a.finishBuildModelWithSync(p, buildInstanceIdentityOf(captured), model, presentRoots, sync, syncComputed, err)
		}
	})
}

func buildMarkersBySystem(instances []buildInstance, systems []core.BuildSystemSummary) map[string]map[string]struct{} {
	markersBySystem := make(map[string]map[string]struct{}, len(systems))
	for _, sys := range systems {
		if sys.BuildSystemID == "" {
			continue
		}
		set := markersBySystem[sys.BuildSystemID]
		if set == nil {
			set = make(map[string]struct{}, len(sys.Markers))
			markersBySystem[sys.BuildSystemID] = set
		}
		for _, m := range sys.Markers {
			if m != "" {
				set[m] = struct{}{}
			}
		}
	}
	for _, inst := range instances {
		if inst.BuildSystemID == "" {
			continue
		}
		if _, ok := markersBySystem[inst.BuildSystemID]; ok {
			continue
		}
		set := make(map[string]struct{}, len(inst.Markers))
		for _, m := range inst.Markers {
			if base := path.Base(strings.ReplaceAll(m, "\\", "/")); base != "" && base != "." {
				set[base] = struct{}{}
			}
		}
		markersBySystem[inst.BuildSystemID] = set
	}
	return markersBySystem
}

// affectedBuildInstancePaths resolves each changed marker path to the deepest
// enclosing instance of every build system that declares that marker file name,
// covering outermost multi-module builds without disturbing sibling instances
// in separate nesting.
func affectedBuildInstancePaths(p *project, changedPaths []string) map[int][]string {
	if p == nil || len(changedPaths) == 0 || len(p.build.instances) == 0 {
		return nil
	}
	markersBySystem := buildMarkersBySystem(p.build.instances, p.build.systems)
	hit := make(map[int][]string)
	for _, raw := range changedPaths {
		rel := normalizeWatchRelPath(raw)
		if rel == "" {
			continue
		}
		for index, inst := range p.build.instances {
			if slices.Contains(inst.syncWatch, rel) && !slices.Contains(hit[index], rel) {
				hit[index] = append(hit[index], rel)
			}
		}
		base := path.Base(rel)
		bestBySystem := make(map[string]struct {
			index int
			depth int
		})
		for index, inst := range p.build.instances {
			markers := markersBySystem[inst.BuildSystemID]
			if _, ok := markers[base]; !ok {
				continue
			}
			depth, enclosed := enclosingBuildRootDepth(inst.Root, rel)
			if !enclosed {
				continue
			}
			prev, exists := bestBySystem[inst.BuildSystemID]
			if !exists || depth > prev.depth {
				bestBySystem[inst.BuildSystemID] = struct {
					index int
					depth int
				}{index: index, depth: depth}
			}
		}
		for _, chosen := range bestBySystem {
			if !slices.Contains(hit[chosen.index], rel) {
				hit[chosen.index] = append(hit[chosen.index], rel)
			}
		}
	}
	return hit
}

func affectedBuildInstancesForPaths(p *project, changedPaths []string) []int {
	hit := affectedBuildInstancePaths(p, changedPaths)
	result := make([]int, 0, len(hit))
	for idx := range hit {
		result = append(result, idx)
	}
	slices.Sort(result)
	return result
}

func enclosingBuildRootDepth(instRoot, rel string) (int, bool) {
	root := normalizeWatchRelPath(instRoot)
	if root == "" {
		return 0, true
	}
	if strings.HasPrefix(rel, root+"/") {
		return len(root), true
	}
	return 0, false
}

func sameMarketplaceRejection(left, right *core.MarketplaceRejection) bool {
	if left == nil || right == nil {
		return left == right
	}
	return left.Code == right.Code && left.Field == right.Field && left.Message == right.Message
}

func sameLinkedRoots(left, right map[string][]string) bool {
	if len(left) != len(right) {
		return false
	}
	for k, lv := range left {
		rv, ok := right[k]
		if !ok || !slices.Equal(lv, rv) {
			return false
		}
	}
	return true
}

func effectiveStoredOptionState(inst buildInstance) (fingerprint string, dropped []string) {
	if inst.pendingOptions != nil {
		return inst.pendingOptions.OptionFingerprint, inst.pendingOptions.DroppedOptions
	}
	return inst.OptionFingerprint, inst.DroppedOptions
}

func sameBuildDetectionInstances(prev, next []buildInstance) bool {
	if len(prev) != len(next) {
		return false
	}
	for i := range prev {
		prevFP, prevDropped := effectiveStoredOptionState(prev[i])
		if prev[i].ID != next[i].ID ||
			prev[i].PluginID != next[i].PluginID ||
			prev[i].Version != next[i].Version ||
			prev[i].BuildSystemID != next[i].BuildSystemID ||
			prev[i].DisplayName != next[i].DisplayName ||
			prev[i].Root != next[i].Root ||
			prev[i].Linked != next[i].Linked ||
			prev[i].ModelSource != next[i].ModelSource ||
			prevFP != next[i].OptionFingerprint ||
			!sameBuildSystemPresentation(prev[i].System, next[i].System) ||
			!slices.Equal(prev[i].Markers, next[i].Markers) ||
			!slices.Equal(prevDropped, next[i].DroppedOptions) {
			return false
		}
		// When pendingOptions is set on a static instance, Core decoded next[i].Model
		// with stored (pending) options rather than applied options; keep applied
		// model comparison skipped here and let reloadAffectedBuildModels re-decode
		// with applied options only if its marker file changed.
		if prev[i].pendingOptions == nil {
			if !bytes.Equal(prev[i].BuildInstance.Model, next[i].BuildInstance.Model) ||
				!sameMarketplaceRejection(prev[i].ModelError, next[i].ModelError) {
				return false
			}
		}
	}
	return true
}

func sameBuildSystemPresentation(prev, next pluginservice.BuildSystemDeclaration) bool {
	if prev.DisplayName != next.DisplayName ||
		len(prev.Tasks) != len(next.Tasks) ||
		len(prev.Runs) != len(next.Runs) ||
		len(prev.EntrypointRuns) != len(next.EntrypointRuns) ||
		len(prev.Options) != len(next.Options) {
		return false
	}
	for i := range prev.Tasks {
		if prev.Tasks[i].ID != next.Tasks[i].ID ||
			prev.Tasks[i].DisplayName != next.Tasks[i].DisplayName ||
			prev.Tasks[i].Description != next.Tasks[i].Description {
			return false
		}
	}
	if !sameBuildRunLabels(prev.Runs, next.Runs) || !sameBuildRunLabels(prev.EntrypointRuns, next.EntrypointRuns) {
		return false
	}
	for i := range prev.Options {
		a, b := prev.Options[i], next.Options[i]
		if a.ID != b.ID || a.DisplayName != b.DisplayName || a.Description != b.Description || !slices.Equal(a.Choices, b.Choices) {
			return false
		}
	}
	return true
}

func sameBuildRunLabels(prev, next []pluginservice.BuildRunDeclaration) bool {
	for i := range prev {
		if prev[i].ID != next[i].ID || prev[i].Name != next[i].Name {
			return false
		}
		if (prev[i].Editor == nil) != (next[i].Editor == nil) {
			return false
		}
		if prev[i].Editor != nil {
			a, b := prev[i].Editor, next[i].Editor
			if a.DisplayName != b.DisplayName ||
				a.EntrypointTitle != b.EntrypointTitle ||
				a.RuntimeArgumentsTitle != b.RuntimeArgumentsTitle ||
				a.OptionsTab != b.OptionsTab ||
				a.ConfigurationTab != b.ConfigurationTab ||
				!slices.Equal(a.EnvironmentFields, b.EnvironmentFields) {
				return false
			}
		}
	}
	return true
}

// reconcileBuildMarkerInstances carries surviving runtime state (loaded models,
// in-flight load flags, errors, stop/untrusted flags, pending options, tree
// caches) onto matching instances without auto-applying persisted pending
// options, refreshes changed static models/errors, and reports removed or
// replaced instance IDs for test/dependency revocation.
func reconcileBuildMarkerInstances(prev, next []buildInstance) ([]buildInstance, []string, bool) {
	if len(prev) == 0 {
		return next, nil, false
	}
	prevByID := make(map[string]buildInstance, len(prev))
	for _, instance := range prev {
		prevByID[instance.ID] = instance
	}
	nextIDs := make(map[string]struct{}, len(next))
	var revokedTestIDs []string
	depsInvalidated := false
	for i := range next {
		nextIDs[next[i].ID] = struct{}{}
		old, ok := prevByID[next[i].ID]
		if !ok {
			continue
		}
		samePackageOwner := old.PluginID == next[i].PluginID &&
			old.Version == next[i].Version &&
			old.BuildSystemID == next[i].BuildSystemID &&
			old.ModelSource == next[i].ModelSource
		if !samePackageOwner {
			revokedTestIDs = append(revokedTestIDs, old.ID)
			depsInvalidated = true
			continue
		}
		if old.pendingOptions != nil && next[i].OptionFingerprint != old.OptionFingerprint {
			resolvedPending := core.BuildInstanceOptionState{
				Options:           next[i].Options,
				DroppedOptions:    next[i].DroppedOptions,
				OptionFingerprint: next[i].OptionFingerprint,
			}
			// Preserve the applied options and loaded runtime state until an explicit reload
			// commits pendingOptions, instead of auto-applying stored choices on watch refreshes.
			next[i].Options = old.Options
			next[i].DroppedOptions = old.DroppedOptions
			next[i].OptionFingerprint = old.OptionFingerprint
			next[i].BuildInstance.Model = old.BuildInstance.Model
			next[i].BuildInstance.ModelError = old.BuildInstance.ModelError
			next[i].Model = old.Model
			next[i].presentModuleRoots = old.presentModuleRoots
			next[i].syncFingerprint = old.syncFingerprint
			next[i].syncWatch = preferSyncWatchPaths(old.syncWatch, next[i].syncWatch)
			next[i].modelLoaded = old.modelLoaded
			next[i].modelLoading = old.modelLoading
			next[i].modelLoadSeq = old.modelLoadSeq
			next[i].modelReloadPending = old.modelReloadPending
			next[i].modelCancel = old.modelCancel
			next[i].modelStale = old.modelStale
			next[i].modelError = old.modelError
			next[i].modelStopped = old.modelStopped
			next[i].modelUntrusted = old.modelUntrusted
			next[i].modelVersion = old.modelVersion
			next[i].trees = old.trees
			next[i].pendingOptions = &resolvedPending
			continue
		}
		if old.OptionFingerprint != next[i].OptionFingerprint {
			revokedTestIDs = append(revokedTestIDs, old.ID)
			depsInvalidated = true
			continue
		}
		if next[i].ModelSource == "static" {
			staticUnchanged := bytes.Equal(old.BuildInstance.Model, next[i].BuildInstance.Model) &&
				sameMarketplaceRejection(old.ModelError, next[i].ModelError)
			if staticUnchanged {
				next[i].Model = old.Model
				if old.syncFingerprint != "" {
					next[i].syncFingerprint = old.syncFingerprint
				}
				next[i].syncWatch = preferSyncWatchPaths(old.syncWatch, next[i].syncWatch)
				next[i].modelLoaded = old.modelLoaded
				next[i].modelLoading = old.modelLoading
				next[i].modelLoadSeq = old.modelLoadSeq
				next[i].modelReloadPending = old.modelReloadPending
				next[i].modelCancel = old.modelCancel
				next[i].modelStale = old.modelStale
				next[i].modelError = old.modelError
				next[i].modelStopped = old.modelStopped
				next[i].modelUntrusted = old.modelUntrusted
				next[i].modelVersion = old.modelVersion
				next[i].trees = old.trees
				next[i].pendingOptions = nil
			} else {
				next[i].modelVersion = old.modelVersion + 1
				next[i].pendingOptions = nil
				revokedTestIDs = append(revokedTestIDs, old.ID)
				depsInvalidated = true
			}
			continue
		}
		next[i].Model = old.Model
		next[i].presentModuleRoots = old.presentModuleRoots
		if old.modelLoaded {
			next[i].syncFingerprint = old.syncFingerprint
			next[i].syncWatch = preferSyncWatchPaths(old.syncWatch, next[i].syncWatch)
		} else {
			next[i].syncWatch = preferSyncWatchPaths(next[i].syncWatch, old.syncWatch)
		}
		next[i].modelLoaded = old.modelLoaded
		next[i].modelLoading = old.modelLoading
		next[i].modelLoadSeq = old.modelLoadSeq
		next[i].modelReloadPending = old.modelReloadPending
		next[i].modelCancel = old.modelCancel
		next[i].modelStale = old.modelStale
		next[i].modelError = old.modelError
		next[i].modelStopped = old.modelStopped
		next[i].modelUntrusted = old.modelUntrusted
		next[i].modelVersion = old.modelVersion
		next[i].trees = old.trees
		next[i].pendingOptions = nil
	}
	for _, old := range prev {
		if _, stillPresent := nextIDs[old.ID]; !stillPresent {
			revokedTestIDs = append(revokedTestIDs, old.ID)
			depsInvalidated = true
		}
	}
	return next, revokedTestIDs, depsInvalidated
}
