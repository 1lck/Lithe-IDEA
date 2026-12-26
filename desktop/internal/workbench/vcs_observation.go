package workbench

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/app"
)

// This file watches the metadata paths of detected plugin version control working copies
// (core.VcsProviderDescriptor.MetadataPaths) and workspace changes that add or remove plugin
// VCS root markers. Native directory watches only report changed entry names inside each watched
// metadata directory; matching changes debounce and refresh only active consumers (an open
// provider tool window, already-loaded root state, open diff tab, conflict dialog, or active
// annotation gutter) so lazy on-demand provider startup is preserved. Host-initiated write
// operations suppress self-triggered metadata events while running and for a short cooldown.

const (
	// vcsObserveDebounce coalesces bursts of metadata writes from external VCS commands.
	vcsObserveDebounce = 150 * time.Millisecond
	// vcsSelfTriggerQuiet suppresses metadata watch refreshes shortly after a host-initiated
	// VCS write completes so the host does not double-refresh the write it just performed.
	vcsSelfTriggerQuiet = 500 * time.Millisecond
	// vcsObserveMaxMissingChecks caps per-batch Lstat checks for potentially removed markers.
	vcsObserveMaxMissingChecks = 64
)

type vcsRootKey struct {
	vcs    string
	rootID string
}

type vcsWatchMatcher struct {
	key           vcsRootKey
	matchAll      bool
	entries       []string
	resyncEntries []string
}

type vcsWatchSlot struct {
	dir      string
	slot     *documentWatch
	matchers []vcsWatchMatcher
}

type vcsObservation struct {
	gen            uint64
	flushGen       uint64
	sessionGen     uint64
	watches        map[string]*vcsWatchSlot
	dirty          map[vcsRootKey]bool
	pendingRefresh map[vcsRootKey]bool
	resyncPending  bool
	redetectGen    uint64
	writeInFlight  map[vcsRootKey]int
	suppressUntil  map[vcsRootKey]time.Time
	running        bool

	// Test hooks; nil in production.
	openWatch    func(dir string, wake func()) (documentDirectoryWatch, error)
	now          func() time.Time
	debounce     *time.Duration
	debounceWait func(ctx context.Context, delay time.Duration) bool
	cooldown     *time.Duration
}

func (o *vcsObservation) currentTime() time.Time {
	if o.now != nil {
		return o.now()
	}
	return time.Now()
}

func (o *vcsObservation) debounceDuration() time.Duration {
	if o.debounce != nil {
		return *o.debounce
	}
	return vcsObserveDebounce
}

func (o *vcsObservation) cooldownDuration() time.Duration {
	if o.cooldown != nil {
		return *o.cooldown
	}
	return vcsSelfTriggerQuiet
}

func vcsWatchDirectoryOpen(dir string, wake func()) (documentDirectoryWatch, error) {
	watch, err := app.WatchDirectory(dir, wake)
	if watch == nil {
		return nil, err
	}
	return watch, err
}

func vcsWatchTopSegment(name string) string {
	cleaned := path.Clean(strings.TrimSpace(filepath.ToSlash(name)))
	cleaned = strings.TrimPrefix(cleaned, "/")
	cleaned = strings.TrimPrefix(cleaned, "./")
	if cleaned == "" || cleaned == "." {
		return ""
	}
	if slash := strings.IndexByte(cleaned, '/'); slash >= 0 {
		return cleaned[:slash]
	}
	return cleaned
}

func vcsSegmentEqual(a, b string, ignoreCase bool) bool {
	return a == b || ignoreCase && strings.EqualFold(a, b)
}

func (m vcsWatchMatcher) match(rawName string, ignoreCase bool) (dirty, resync bool) {
	seg := vcsWatchTopSegment(rawName)
	if seg == "" {
		return false, false
	}
	for _, entry := range m.resyncEntries {
		if vcsSegmentEqual(seg, entry, ignoreCase) {
			dirty = true
			resync = true
			break
		}
	}
	if m.matchAll {
		return true, resync
	}
	if dirty {
		return true, resync
	}
	for _, entry := range m.entries {
		if vcsSegmentEqual(seg, entry, ignoreCase) {
			return true, false
		}
		for _, suffix := range []string{"-wal", "-journal", "-shm"} {
			if vcsSegmentEqual(seg, entry+suffix, ignoreCase) {
				return true, false
			}
		}
	}
	return false, false
}

func vcsRootSuppressed(o *vcsObservation, key vcsRootKey) bool {
	if o == nil {
		return false
	}
	if o.writeInFlight[key] > 0 {
		return true
	}
	until, ok := o.suppressUntil[key]
	if !ok {
		return false
	}
	if o.currentTime().Before(until) {
		return true
	}
	delete(o.suppressUntil, key)
	return false
}

func (a *App) beginVcsWriteSuppression(p *project, key vcsRootKey) {
	if p == nil {
		return
	}
	o := &p.vcs.observe
	if o.writeInFlight == nil {
		o.writeInFlight = make(map[vcsRootKey]int)
	}
	o.writeInFlight[key]++
	delete(o.dirty, key)
	delete(o.pendingRefresh, key)
}

func (a *App) endVcsWriteSuppression(p *project, key vcsRootKey) {
	if p == nil {
		return
	}
	o := &p.vcs.observe
	if count := o.writeInFlight[key]; count <= 1 {
		delete(o.writeInFlight, key)
	} else {
		o.writeInFlight[key] = count - 1
	}
	cooldown := o.cooldownDuration()
	if cooldown > 0 {
		if o.suppressUntil == nil {
			o.suppressUntil = make(map[vcsRootKey]time.Time)
		}
		o.suppressUntil[key] = o.currentTime().Add(cooldown)
	} else {
		delete(o.suppressUntil, key)
	}
}

func (a *App) markVcsRootDirty(p *project, key vcsRootKey) {
	if p == nil || vcsRootSuppressed(&p.vcs.observe, key) {
		return
	}
	if p.vcs.observe.dirty == nil {
		p.vcs.observe.dirty = make(map[vcsRootKey]bool)
	}
	p.vcs.observe.dirty[key] = true
}

func isValidVcsMetadataRelPath(rel string) bool {
	if rel == "" || rel == "." || rel == ".." || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, "../") {
		return false
	}
	return filepath.VolumeName(rel) == ""
}

func mergeSortedUnique(dst, src []string) []string {
	for _, s := range src {
		if !slices.Contains(dst, s) {
			dst = append(dst, s)
		}
	}
	slices.Sort(dst)
	return dst
}

func addDesiredVcsMatcher(desired map[string][]vcsWatchMatcher, dir string, incoming vcsWatchMatcher) {
	dir = filepath.Clean(dir)
	list := desired[dir]
	for i := range list {
		if list[i].key != incoming.key {
			continue
		}
		if list[i].matchAll || incoming.matchAll {
			list[i].matchAll = true
			list[i].entries = nil
		} else {
			list[i].entries = mergeSortedUnique(list[i].entries, incoming.entries)
		}
		list[i].resyncEntries = mergeSortedUnique(list[i].resyncEntries, incoming.resyncEntries)
		return
	}
	if incoming.matchAll {
		incoming.entries = nil
	} else {
		incoming.entries = mergeSortedUnique(nil, incoming.entries)
	}
	incoming.resyncEntries = mergeSortedUnique(nil, incoming.resyncEntries)
	desired[dir] = append(list, incoming)
}

func resolveVcsWatchTargets(ctx context.Context, roots []core.VcsRoot, providerMeta map[string][]string) (map[string][]vcsWatchMatcher, error) {
	desired := make(map[string][]vcsWatchMatcher)
	var statErr error
	for _, root := range roots {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		rootClean := filepath.Clean(root.Path)
		key := vcsRootKey{vcs: root.Vcs, rootID: root.ID}
		for _, rawRel := range providerMeta[root.Vcs] {
			rel := path.Clean(strings.TrimSpace(filepath.ToSlash(rawRel)))
			if !isValidVcsMetadataRelPath(rel) {
				continue
			}
			full := filepath.Join(rootClean, filepath.FromSlash(rel))
			info, err := os.Stat(full)
			if err == nil {
				if info.IsDir() {
					addDesiredVcsMatcher(desired, full, vcsWatchMatcher{key: key, matchAll: true})
				} else {
					addDesiredVcsMatcher(desired, filepath.Dir(full), vcsWatchMatcher{
						key:     key,
						entries: []string{filepath.Base(full)},
					})
				}
				continue
			}
			if !errors.Is(err, fs.ErrNotExist) {
				statErr = errors.Join(statErr, err)
				continue
			}
			// Not-yet-created metadata path (file or directory): walk up inside rootClean to the
			// nearest existing ancestor directory and watch the missing entry for resync/promotion.
			parent := filepath.Dir(full)
			entry := filepath.Base(full)
			for {
				parentClean := filepath.Clean(parent)
				pinfo, perr := os.Stat(parentClean)
				if perr == nil && pinfo.IsDir() {
					addDesiredVcsMatcher(desired, parentClean, vcsWatchMatcher{
						key:           key,
						resyncEntries: []string{entry},
					})
					break
				}
				if perr != nil && !errors.Is(perr, fs.ErrNotExist) {
					statErr = errors.Join(statErr, perr)
					break
				}
				if parentClean == rootClean || parentClean == filepath.Dir(parentClean) {
					break
				}
				entry = filepath.Base(parentClean)
				parent = filepath.Dir(parentClean)
			}
		}
	}
	for dir, matchers := range desired {
		slices.SortFunc(matchers, func(x, y vcsWatchMatcher) int {
			if c := strings.Compare(x.key.vcs, y.key.vcs); c != 0 {
				return c
			}
			return strings.Compare(x.key.rootID, y.key.rootID)
		})
		desired[dir] = matchers
	}
	return desired, statErr
}

// syncVcsObservation reconciles native directory watches for every detected plugin VCS root's
// declared metadataPaths. Safe mode, remote workspaces, and standalone tabs hold no watches.
func (a *App) syncVcsObservation(p *project) {
	if p == nil || a.project != p || p.safeMode() || p.remote != nil || p.standalone || !p.vcs.detected {
		a.closeVcsObservation(p)
		return
	}
	providerMeta := make(map[string][]string)
	for _, provider := range p.vcs.detection.Providers {
		if provider.Origin.Kind == "builtIn" || len(provider.MetadataPaths) == 0 {
			continue
		}
		providerMeta[provider.Vcs] = slices.Clone(provider.MetadataPaths)
	}
	var roots []core.VcsRoot
	for _, root := range p.vcs.detection.Roots {
		if root.Path != "" && len(providerMeta[root.Vcs]) > 0 {
			roots = append(roots, root)
		}
	}
	if len(roots) == 0 {
		a.closeVcsObservation(p)
		return
	}
	o := &p.vcs.observe
	o.gen++
	gen, detectGen := o.gen, p.vcs.generation
	a.background(p, vcsReadTimeout, func(ctx context.Context) func(*App) {
		desired, statErr := resolveVcsWatchTargets(ctx, roots, providerMeta)
		if ctx.Err() != nil {
			return nil
		}
		return func(a *App) {
			if a.project != p || p.safeMode() || p.remote != nil || p.vcs.generation != detectGen || p.vcs.observe.gen != gen {
				return
			}
			if statErr != nil {
				a.backgroundFailed("vcs_metadata_watch", documentLogError(statErr))
			}
			a.applyVcsWatchTargets(p, desired)
		}
	})
}

func (a *App) applyVcsWatchTargets(p *project, desired map[string][]vcsWatchMatcher) {
	o := &p.vcs.observe
	for dir, entry := range o.watches {
		if _, keep := desired[dir]; !keep {
			entry.slot.close()
			delete(o.watches, dir)
		}
	}
	if len(desired) == 0 {
		return
	}
	if o.watches == nil {
		o.watches = make(map[string]*vcsWatchSlot, len(desired))
	}
	dirs := make([]string, 0, len(desired))
	for dir := range desired {
		dirs = append(dirs, dir)
	}
	slices.Sort(dirs)
	for _, dir := range dirs {
		matchers := desired[dir]
		if existing := o.watches[dir]; existing != nil {
			existing.matchers = matchers
			continue
		}
		a.startVcsWatch(p, dir, matchers)
	}
}

func (a *App) startVcsWatch(p *project, dir string, matchers []vcsWatchMatcher) {
	o := &p.vcs.observe
	if o.watches == nil {
		o.watches = make(map[string]*vcsWatchSlot)
	}
	open := o.openWatch
	if open == nil {
		open = vcsWatchDirectoryOpen
	}
	slot := &documentWatch{}
	o.watches[dir] = &vcsWatchSlot{dir: dir, slot: slot, matchers: matchers}
	a.tasks.running.Add(1)
	wake := func() {
		a.post(func(a *App) { a.drainVcsWatch(p, dir, slot) })
	}
	go func() {
		defer a.tasks.running.Done()
		watch, err := open(dir, wake)
		slot.finish(watch, err)
		wake()
	}()
}

func (a *App) drainVcsWatch(p *project, dir string, slot *documentWatch) {
	if a.project != p || p.safeMode() || p.remote != nil {
		return
	}
	o := &p.vcs.observe
	entry := o.watches[dir]
	if entry == nil || entry.slot != slot {
		return
	}
	watch, ready, err := slot.state()
	if ready && err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			// log-exempt: 预期的缺失：元数据目录在监听就绪时已不存在，触发工作副本重新检测。
			slot.close()
			delete(o.watches, dir)
			if o.redetectGen != p.vcs.generation {
				o.redetectGen = p.vcs.generation
				a.scheduleVcsRedetect(p)
			}
			return
		}
		a.backgroundFailed("vcs_metadata_watch", documentLogError(err))
	}
	if watch != nil {
		changes := watch.Changes(nil)
		if changes.Resync {
			slot.close()
			delete(o.watches, dir)
			a.startVcsWatch(p, dir, entry.matchers)
			for _, matcher := range entry.matchers {
				if len(matcher.resyncEntries) > 0 {
					o.resyncPending = true
				}
				a.markVcsRootDirty(p, matcher.key)
			}
		} else if len(changes.Names) > 0 {
			ignoreCase := runtime.GOOS == "windows"
			for _, name := range changes.Names {
				for _, matcher := range entry.matchers {
					dirty, resync := matcher.match(name, ignoreCase)
					if resync {
						o.resyncPending = true
					}
					if dirty {
						a.markVcsRootDirty(p, matcher.key)
					}
				}
			}
		}
	}
	a.scheduleVcsObservation(p)
}

func (a *App) scheduleVcsObservation(p *project) {
	if p == nil || a.project != p || p.safeMode() || p.remote != nil {
		return
	}
	o := &p.vcs.observe
	if o.running || (!o.resyncPending && len(o.dirty) == 0) {
		return
	}
	o.running = true
	o.flushGen++
	flushGen := o.flushGen
	delay := o.debounceDuration()
	wait := o.debounceWait
	a.background(p, vcsReadTimeout, func(ctx context.Context) func(*App) {
		var ok bool
		if wait != nil {
			ok = wait(ctx, delay)
		} else if delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
			case <-timer.C:
				ok = true
			}
		} else {
			ok = ctx.Err() == nil
		}
		if !ok {
			return func(a *App) {
				if a.project == p && p.vcs.observe.flushGen == flushGen {
					p.vcs.observe.running = false
				}
			}
		}
		return func(a *App) {
			a.flushVcsObservation(p, flushGen)
		}
	})
}

func (a *App) flushVcsObservation(p *project, flushGen uint64) {
	if p == nil || a.project != p || p.vcs.observe.flushGen != flushGen {
		return
	}
	o := &p.vcs.observe
	o.running = false
	if p.safeMode() || p.remote != nil {
		o.dirty = nil
		o.resyncPending = false
		return
	}
	resync := o.resyncPending
	o.resyncPending = false
	var keys []vcsRootKey
	for key := range o.dirty {
		keys = append(keys, key)
	}
	o.dirty = nil
	slices.SortFunc(keys, func(x, y vcsRootKey) int {
		if c := strings.Compare(x.vcs, y.vcs); c != 0 {
			return c
		}
		return strings.Compare(x.rootID, y.rootID)
	})
	if resync {
		a.syncVcsObservation(p)
	}
	windows := a.vcsWindowsShown()
	for _, key := range keys {
		if vcsRootSuppressed(o, key) {
			continue
		}
		id, window, root, ok := p.vcs.windowForVcs(windows, key.vcs, key.rootID)
		if !ok || !a.vcsRootActiveForRefresh(p, id, window, root) {
			continue
		}
		t := p.vcsTargetOfRoot(id, window, root)
		if t.state.loading {
			if o.pendingRefresh == nil {
				o.pendingRefresh = make(map[vcsRootKey]bool)
			}
			o.pendingRefresh[key] = true
			continue
		}
		a.refreshVcsStatusAuto(p, t)
		if t.state.historyLoaded && !t.state.historyLoading {
			a.loadVcsHistoryAuto(p, t)
		}
	}
	if o.resyncPending || len(o.dirty) > 0 {
		a.scheduleVcsObservation(p)
	}
}

// vcsRootActiveForRefresh reports whether root already has an active consumer in the workbench
// so background metadata refreshes never start a provider session lazily before first use.
func (a *App) vcsRootActiveForRefresh(p *project, id string, window *vcsWindow, root core.VcsRoot) bool {
	if p == nil || window == nil {
		return false
	}
	if idx, ok := a.chrome.index[id]; ok && a.chrome.isOpen(idx) {
		if view := p.vcs.views[id]; view != nil && view.root != "" {
			if view.root == root.ID {
				return true
			}
		} else if roots := p.vcs.roots(window.Vcs); len(roots) > 0 && roots[0].ID == root.ID {
			return true
		}
	}
	if view := p.vcs.views[id]; view != nil {
		if state := view.roots[root.ID]; state != nil && (state.loading || state.status != nil || state.historyLoaded || state.failure != "") {
			return true
		}
	}
	diffKey := vcsDiffKey(window)
	for _, tab := range p.diffs.list {
		if tab.root == root.Path && tab.commit == diffKey && tab.saved != nil {
			return true
		}
	}
	if p.gitHistory.conflicts.active(p) && p.gitHistory.conflicts.vcs != nil &&
		p.gitHistory.conflicts.vcs.window != nil &&
		p.gitHistory.conflicts.vcs.window.Vcs == root.Vcs &&
		p.gitHistory.conflicts.vcs.root.ID == root.ID {
		return true
	}
	for _, d := range p.docs.list {
		if d.annotate.active && d.annotate.providerVcs == root.Vcs && d.annotate.providerRootID == root.ID {
			return true
		}
	}
	return false
}

// closeVcsObservation closes every provider metadata directory watch and resets pending
// observation state while preserving test hooks.
func (a *App) closeVcsObservation(p *project) {
	if p == nil {
		return
	}
	o := &p.vcs.observe
	for _, entry := range o.watches {
		entry.slot.close()
	}
	o.gen++
	o.flushGen++
	o.sessionGen++
	o.watches = nil
	o.dirty = nil
	o.pendingRefresh = nil
	o.resyncPending = false
	o.writeInFlight = nil
	o.suppressUntil = nil
	o.running = false
}

func (a *App) scheduleVcsRedetect(p *project) {
	if p == nil || a.project != p || p.safeMode() || p.remote != nil || p.standalone {
		return
	}
	if !hasDetectableVcsWindows(a.vcsWindowsShown()) {
		return
	}
	if p.vcs.detecting {
		p.vcs.redetectPending = true
		return
	}
	a.detectVcsRoots(p)
}

func vcsWorkspaceMarkerCandidate(cleaned string, markers []string, ignoreCase bool) (rootID, markerName, markerRel string, exactMarker, ok bool) {
	if cleaned == "" || cleaned == "." || len(markers) == 0 {
		return "", "", "", false, false
	}
	parts := strings.Split(cleaned, "/")
	for i, seg := range parts {
		for _, marker := range markers {
			if vcsSegmentEqual(seg, marker, ignoreCase) {
				if i > 0 {
					rootID = strings.Join(parts[:i], "/")
				}
				markerRel = strings.Join(parts[:i+1], "/")
				return rootID, marker, markerRel, i == len(parts)-1, true
			}
		}
	}
	return "", "", "", false, false
}

func vcsPathSetContains(set map[string]bool, target string, ignoreCase bool) bool {
	if !ignoreCase {
		return set[target]
	}
	for candidate := range set {
		if strings.EqualFold(candidate, target) {
			return true
		}
	}
	return false
}

func vcsKnownKeyContains(set map[vcsRootKey]bool, vcs, rootID string, ignoreCase bool) bool {
	if !ignoreCase {
		return set[vcsRootKey{vcs: vcs, rootID: rootID}]
	}
	for candidate := range set {
		if candidate.vcs == vcs && strings.EqualFold(candidate.rootID, rootID) {
			return true
		}
	}
	return false
}

func vcsLocalDirOrAncestor(knownLocalDirs map[string]bool, cleaned string, ignoreCase bool) bool {
	prefix := cleaned + "/"
	for id := range knownLocalDirs {
		if vcsSegmentEqual(cleaned, id, ignoreCase) {
			return true
		}
		if len(id) > len(prefix) && vcsSegmentEqual(id[:len(prefix)], prefix, ignoreCase) {
			return true
		}
	}
	return false
}

// observeVcsWorkspaceChanges detects newly created or removed plugin VCS root markers (or
// entire workspace-local working copy folders) from workspace watch notifications without
// firing redundant root re-detection on writes inside an already-known marker directory.
func (a *App) observeVcsWorkspaceChanges(p *project, relPaths []string, resync bool) {
	if p == nil || a.project != p || p.safeMode() || p.remote != nil || p.standalone || !p.vcs.detected {
		return
	}
	if !hasDetectableVcsWindows(a.vcsWindowsShown()) {
		return
	}
	if resync {
		a.scheduleVcsRedetect(p)
		return
	}
	if len(relPaths) == 0 {
		return
	}
	var pluginMarkers []string
	pluginVcs := make(map[string]bool)
	markerVcs := make(map[string][]string)
	hasBuiltInGit := false
	for _, provider := range p.vcs.detection.Providers {
		if provider.Origin.Kind == "builtIn" {
			if provider.Vcs == "git" {
				hasBuiltInGit = true
			}
			continue
		}
		pluginVcs[provider.Vcs] = true
		for _, marker := range provider.Markers {
			if marker.Name == "" {
				continue
			}
			if !slices.Contains(pluginMarkers, marker.Name) {
				pluginMarkers = append(pluginMarkers, marker.Name)
			}
			if !slices.Contains(markerVcs[marker.Name], provider.Vcs) {
				markerVcs[marker.Name] = append(markerVcs[marker.Name], provider.Vcs)
			}
		}
	}
	if len(pluginMarkers) == 0 {
		return
	}
	knownKeys := make(map[vcsRootKey]bool)
	knownPluginDirs := make(map[string]bool)
	ambiguousDirs := make(map[string]bool)
	mappedDirs := make(map[string]bool)
	knownLocalDirs := make(map[string]bool)
	for _, root := range p.vcs.detection.Roots {
		if root.Mapped {
			mappedDirs[root.ID] = true
		}
		if !pluginVcs[root.Vcs] {
			continue
		}
		knownKeys[vcsRootKey{vcs: root.Vcs, rootID: root.ID}] = true
		knownPluginDirs[root.ID] = true
		if root.ID != "" && !strings.HasPrefix(root.ID, "..") {
			knownLocalDirs[root.ID] = true
		}
	}
	for _, dir := range p.vcs.detection.Ambiguous {
		ambiguousDirs[dir.ID] = true
		for _, vcs := range dir.Vcs {
			knownKeys[vcsRootKey{vcs: vcs, rootID: dir.ID}] = true
		}
		if dir.ID != "" && !strings.HasPrefix(dir.ID, "..") {
			knownLocalDirs[dir.ID] = true
		}
	}
	ignoreCase := runtime.GOOS == "windows"
	checkMissing := make(map[string]bool)
	for _, raw := range relPaths {
		cleaned := path.Clean(filepath.ToSlash(raw))
		if cleaned == "" || cleaned == "." || strings.HasPrefix(cleaned, "../") || cleaned == ".." {
			continue
		}
		// Only the appearance or removal of a competing marker matters here.
		// Git's own topology and ignore handling stay with Core's workspace classifier.
		if id, _, marker, exact, ok := vcsWorkspaceMarkerCandidate(cleaned, []string{".git"}, ignoreCase); ok {
			if vcsPathSetContains(ambiguousDirs, id, ignoreCase) {
				if exact {
					checkMissing[marker] = true
				}
			} else if hasBuiltInGit && vcsPathSetContains(knownPluginDirs, id, ignoreCase) && !vcsPathSetContains(mappedDirs, id, ignoreCase) {
				a.scheduleVcsRedetect(p)
				return
			}
			continue
		}
		if rootID, markerName, markerRel, exactMarker, ok := vcsWorkspaceMarkerCandidate(cleaned, pluginMarkers, ignoreCase); ok {
			if !vcsPathSetContains(mappedDirs, rootID, ignoreCase) {
				for _, owner := range markerVcs[markerName] {
					if !vcsKnownKeyContains(knownKeys, owner, rootID, ignoreCase) {
						a.scheduleVcsRedetect(p)
						return
					}
				}
			}
			if exactMarker {
				checkMissing[markerRel] = true
			}
			continue
		}
		if vcsLocalDirOrAncestor(knownLocalDirs, cleaned, ignoreCase) {
			checkMissing[cleaned] = true
		}
	}
	if len(checkMissing) == 0 {
		return
	}
	if len(checkMissing) > vcsObserveMaxMissingChecks {
		a.scheduleVcsRedetect(p)
		return
	}
	paths := make([]string, 0, len(checkMissing))
	for rel := range checkMissing {
		paths = append(paths, rel)
	}
	slices.Sort(paths)
	root := p.root
	detectGen := p.vcs.generation
	a.background(p, vcsReadTimeout, func(ctx context.Context) func(*App) {
		removed := false
		var statErr error
		for _, rel := range paths {
			if ctx.Err() != nil {
				return nil
			}
			if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					// log-exempt: 预期的缺失：工作副本标记已移除，触发重新检测。
					removed = true
					break
				}
				statErr = errors.Join(statErr, err)
			}
		}
		if !removed && statErr == nil {
			return nil
		}
		return func(a *App) {
			if a.project != p || p.safeMode() || p.remote != nil || p.vcs.generation != detectGen {
				return
			}
			if statErr != nil {
				a.backgroundFailed("vcs_metadata_watch", documentLogError(statErr))
			}
			if removed {
				a.scheduleVcsRedetect(p)
			}
		}
	})
}
