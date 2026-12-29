package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprovider"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/remoteplaceholder"
	"github.com/vivaui/viva/ui"
)

// This file runs the tool windows of the plugin version control providers
// (rust/contracts/vcs-provider-v1.md). Each provider an enabled plugin declares has a window.
// Core finds the project's working copies from the providers' static markers, without starting
// any process; a window starts its provider's session the first time it runs an operation, and
// Core checks every operation before the provider sees it and every reply before the window
// shows it. Drawing is in vcs_view.go.
//
// Each provider session is a process of its plugin. Its state, log and temporary directories
// are under the plugin root's .state/<plugin>/<version>/vcs/<workspace digest>, the same
// writable tree build providers use; nothing is written into the installed package or the
// application bundle. The sessions belong to the project and stop with it, or when the
// version control plugins change.

// vcsItemPrefix starts the chrome identifier of a provider's window. The window is a plugin item,
// so the layout keeps its place while its plugin is away; a tool window ID never holds a colon,
// so it never meets a declared window.
const vcsItemPrefix = pluginItemPrefix + "vcs:"

const (
	// vcsReadTimeout bounds an operation that only reads the working copy, the start of the
	// provider's session included, and vcsWriteTimeout one that changes it or the repository,
	// which may wait on the network.
	vcsReadTimeout  = 2 * time.Minute
	vcsWriteTimeout = 30 * time.Minute
	// vcsStopTimeout bounds how long closing the sessions waits for them.
	vcsStopTimeout = 15 * time.Second
	// vcsHistoryLimit is how many revisions one page of the History tab asks for.
	vcsHistoryLimit = 100
	// vcsRootMappingsFile is the data-store file of the VCS the user chose for each directory
	// holding the metadata of several, by project root. It is the client's own state, never
	// written into the project.
	vcsRootMappingsFile = "vcs-root-mappings.json"
	// vcsHistoryFocusPageLimit bounds auto-paging when jumping from an annotation line to history.
	vcsHistoryFocusPageLimit = 20
)

// vcsWindow is one plugin VCS provider as its window knows it.
type vcsWindow struct {
	PluginID, Version, Directory string
	Manifest                     json.RawMessage
	// Vcs is the provider's ID, the VCS it serves, and DisplayName the window's title.
	Vcs, DisplayName string
}

// vcsWindows is a window for each provider the plugins declare, in their order.
func vcsWindows(plugins []pluginservice.VcsPlugin) []vcsWindow {
	var windows []vcsWindow
	for _, plugin := range plugins {
		for _, provider := range plugin.Providers {
			title := provider.DisplayName
			if title == "" {
				title = provider.ID
			}
			windows = append(windows, vcsWindow{
				PluginID: plugin.PluginID, Version: plugin.Version, Directory: plugin.Directory, Manifest: plugin.Manifest,
				Vcs: provider.ID, DisplayName: title,
			})
		}
	}
	return windows
}

// vcsItemID is the chrome identifier of a provider's window.
func vcsItemID(window *vcsWindow) string { return vcsItemPrefix + window.PluginID + "/" + window.Vcs }

// sameVcsWindow reports whether two windows show the same provider of the same package.
func sameVcsWindow(a, b *vcsWindow) bool {
	return a.PluginID == b.PluginID && a.Version == b.Version && a.Directory == b.Directory &&
		a.Vcs == b.Vcs && a.DisplayName == b.DisplayName && bytes.Equal(a.Manifest, b.Manifest)
}

// vcsKernel is the part of Core the version control windows use.
type vcsKernel interface {
	VcsDetectRoots(ctx context.Context, workspaceRoot string, manifests []json.RawMessage, mappings []core.VcsMapping) (core.VcsDetection, error)
	VcsDecodeReply(ctx context.Context, operation string, capabilities map[string]int, request, reply json.RawMessage) (json.RawMessage, error)
	CompareTexts(ctx context.Context, oldText, newText string) (core.GitDiffFile, error)
}

// vcsKernel is the window's kernel when it has the version control commands.
func (a *App) vcsKernel() (vcsKernel, bool) {
	k, ok := a.kernel.(vcsKernel)
	return k, ok
}

// vcsState is what the version control windows know of a project. Only the window thread
// reads or writes it; the sessions synchronize themselves.
type vcsState struct {
	// generation rejects a detection a newer one replaced.
	generation      uint64
	detecting       bool
	detected        bool
	redetectPending bool
	detection       core.VcsDetection
	observe         vcsObservation
	// manifests are the plugins whose manifests the detection was asked about, in its order,
	// so a rejected index names its plugin.
	manifests []string
	failure   string
	// sessions are the provider sessions the project started, nil until the first starts.
	sessions *vcsRuntime
	// views are the view of each window, by its chrome identifier.
	views map[string]*vcsView
	// tree caches ownership-filtered project-tree status maps for loaded provider sessions.
	tree vcsTreeStatusState
	// canonicalRoot and enclosingPrefixes are populated off the window thread during root
	// detection so UI dialogs can resolve enclosing working-copy prefixes without disk I/O.
	canonicalRoot     string
	enclosingPrefixes map[string]string
}

// vcsTab selects which pane a plugin VCS provider tool window displays.
type vcsTab uint8

const (
	vcsTabChanges vcsTab = iota
	vcsTabHistory
	vcsTabConsole
)

// vcsView is the state of one provider's window.
type vcsView struct {
	// root is the ID of the working copy the window shows.
	root string
	// locating owns the one current-file ownership request started from the header.
	locating bool
	// tab selects the Changes, History, or Console view of the tool window.
	tab     vcsTab
	console vcsConsoleView
	roots   map[string]*vcsRootView
	message ui.Field
	// revisions is the list of the History tab, and split the line under the changes or the
	// revisions.
	revisions ui.ListState
	split     ui.SplitterState
	// commit is the splitter between the changes and the commit area, which keeps the height
	// the user gave it.
	commit commitView
	// capabilities are what the provider negotiated, known once its session started.
	capabilities map[string]int
	// busy is the operation that changes the working copy or the repository, "" when none runs.
	busy string
	// notice is the result of the last such operation, and failure why it failed.
	notice, failure string
	// rollback are the paths the rollback dialog asks about, nil while it is closed.
	rollback []string
	// deleteModal is the active Delete confirmation dialog, nil while it is closed.
	deleteModal *vcsDeleteModal
	// preCommitCheckState tracks the commit options popover, async checking and findings dialog.
	preCommitCheckState
}

// isBusy reports whether a provider write operation or pre-commit check is running.
func (v *vcsView) isBusy() bool {
	return v.busy != "" || v.checking
}

// selectRoot switches the view to rootID and clears any pre-commit check modal or options
// popover belonging to the previous root.
func (v *vcsView) selectRoot(rootID string) {
	if v.root == rootID {
		return
	}
	v.resetRootControls()
	v.root = rootID
}

func (v *vcsView) resetRootControls() {
	if old := v.roots[v.root]; old != nil {
		old.lists.resetDialog()
	}
	v.reset()
	v.rollback = nil
	v.deleteModal = nil
	v.optionsOpen = false
}

// can reports whether the provider negotiated capability.
func (v *vcsView) can(capability string) bool {
	_, ok := v.capabilities[capability]
	return ok
}

// vcsRootView is what a window knows of one working copy.
type vcsRootView struct {
	status  *core.VcsStatusReply
	loading bool
	failure string
	// include are the changes the user put in or left out of the commit, by path, over the
	// default of each change.
	include map[string]bool
	// selected is the path of the selected change.
	selected string
	// lists tracks local ChangeLists for this working copy.
	lists changeListState
	// rows are the list of changes as it shows, collected when the status arrives.
	rows           []vcsRow
	rowsVersion    uint64 // changes if the status, group membership or inclusion changes
	list           ui.ListState
	paths          []string // file rows in display order for Shift selection
	byPath         map[string]int
	activeIncluded int // changes, not paths: a rename counts once
	// history is the loaded revisions, newest first, and cursor the next page's, nil at the end.
	history        []core.VcsHistoryEntry
	cursor         *string
	historyLoaded  bool
	historyLoading bool
	historyPending bool // consumed on the next visible History frame after the current read
	historyPages   int
	historyFailure string
	// revision is the index of the selected revision, -1 for none.
	revision int
	// historyPath scopes history to one file via fileHistory, "" for working copy history.
	historyPath          string
	historyGen           uint64
	historyFocusRevision string
	historyFocusPages    int
	statusVersion        uint64
	statusDirty          bool // metadata changed while no consumer was visible
	refreshQueued        bool
}

// replaceDetection discards a working copy's cached data if it lost ownership
// (including ambiguity) or changed paths. A later detection may reuse its ID.
// Unchanged roots keep their in-flight reads and the window keeps its draft.
func (s *vcsState) replaceDetection(windows []*vcsWindow, next core.VcsDetection) {
	paths := make(map[vcsRootKey]string, len(next.Roots))
	for _, root := range next.Roots {
		paths[vcsRootKey{vcs: root.Vcs, rootID: root.ID}] = root.Path
	}
	for _, root := range s.detection.Roots {
		key := vcsRootKey{vcs: root.Vcs, rootID: root.ID}
		if path, ok := paths[key]; ok && path == root.Path {
			continue
		}
		delete(s.observe.dirty, key)
		delete(s.observe.pendingRefresh, key)
		delete(s.observe.suppressUntil, key)
		for _, window := range windows {
			if window == nil || window.Vcs != root.Vcs {
				continue
			}
			if view := s.views[vcsItemID(window)]; view != nil {
				if view.root == root.ID {
					view.resetRootControls()
				}
				delete(view.roots, root.ID)
			}
		}
	}
	s.detection = next
}

// vcsRow is one row of the list of changes: a section's title, with change -1, or a change of
// the status at its index.
type vcsRow struct {
	section, change int
	listID          string
	header          int // containing section's row
	count, included int // section totals, maintained when a checkbox changes
}

// Sections of the list of changes, in their order.
const (
	vcsSectionConflicts = iota
	vcsSectionChanges
	vcsSectionUnversioned
	vcsSectionChangeList
)

// vcsSection is the section a change shows in.
func vcsSection(change *core.VcsChange) int {
	switch {
	case change.Status == "conflicted" || change.HasFlag("treeConflict"):
		return vcsSectionConflicts
	case change.Status == "unversioned" || change.Status == "ignored":
		return vcsSectionUnversioned
	}
	return vcsSectionChanges
}

// vcsVersioned reports whether the VCS tracks the change, so it can be rolled back.
func vcsVersioned(change *core.VcsChange) bool {
	return change.Status != "unversioned" && change.Status != "ignored"
}

// vcsIncludedByDefault reports whether a change is in the commit until the user says otherwise:
// a versioned change that is not in conflict.
func vcsIncludedByDefault(change *core.VcsChange) bool {
	return vcsSection(change) == vcsSectionChanges
}

// included reports whether change is in the commit.
func (r *vcsRootView) included(change *core.VcsChange) bool {
	if vcsSection(change) == vcsSectionConflicts {
		return false
	}
	if include, ok := r.include[change.Path]; ok {
		return include
	}
	return vcsIncludedByDefault(change)
}

// collectRows rebuilds section totals and the Shift-selection order when the status
// or membership changes. Scrolling and painting only visit the visible rows.
func (r *vcsRootView) collectRows() {
	r.rowsVersion++
	r.rows, r.paths, r.activeIncluded = r.rows[:0], r.paths[:0], 0
	if r.status == nil {
		return
	}
	var sections [vcsSectionChangeList][]int
	grouped := r.lists.inUse()
	var groups map[string][]int
	if grouped {
		groups = make(map[string][]int, len(r.lists.state.Lists))
	}
	for index := range r.status.Changes {
		change := &r.status.Changes[index]
		section := vcsSection(change)
		if grouped && section != vcsSectionConflicts {
			id := r.changeListOf(change)
			groups[id] = append(groups[id], index)
		} else {
			sections[section] = append(sections[section], index)
		}
	}
	add := func(section int, id string, indexes []int) {
		header := len(r.rows)
		r.rows = append(r.rows, vcsRow{section: section, change: -1, listID: id, count: len(indexes)})
		for _, index := range indexes {
			change := &r.status.Changes[index]
			r.paths = append(r.paths, change.Path)
			r.rows = append(r.rows, vcsRow{section: section, change: index, listID: id, header: header})
			if r.included(change) {
				r.rows[header].included++
			}
		}
		if !grouped || id == r.lists.activeID() {
			r.activeIncluded += r.rows[header].included
		}
	}
	for section, indexes := range sections {
		if len(indexes) != 0 {
			add(section, "", indexes)
		}
	}
	if grouped {
		for _, list := range r.lists.state.Lists {
			add(vcsSectionChangeList, list.ID, groups[list.ID])
		}
	}
}

func (r *vcsRootView) setIncluded(index int, included bool) {
	row := r.rows[index]
	if row.change < 0 || row.section == vcsSectionConflicts {
		return
	}
	change := &r.status.Changes[row.change]
	if r.included(change) == included {
		return
	}
	if r.include == nil {
		r.include = make(map[string]bool)
	}
	r.include[change.Path] = included
	r.rowsVersion++
	delta := -1
	if included {
		delta = 1
	}
	r.rows[row.header].included += delta
	if r.inActiveChangeList(change) {
		r.activeIncluded += delta
	}
}

// change is the change at path, nil when the status has none.
func (r *vcsRootView) change(path string) *core.VcsChange {
	if r.status == nil || path == "" {
		return nil
	}
	if r.byPath != nil {
		if index, ok := r.byPath[path]; ok {
			return &r.status.Changes[index]
		}
		return nil
	}
	for index := range r.status.Changes {
		if r.status.Changes[index].Path == path {
			return &r.status.Changes[index]
		}
	}
	return nil
}

// commitPaths are the paths a commit of the included changes in the active ChangeList names:
// each change's path, and the old path of a move, which the commit also records.
func (r *vcsRootView) commitPaths() []string {
	var paths []string
	if r.status == nil {
		return nil
	}
	for index := range r.status.Changes {
		change := &r.status.Changes[index]
		if vcsSection(change) == vcsSectionConflicts || !r.inActiveChangeList(change) || !r.included(change) {
			continue
		}
		paths = append(paths, vcsPaths(change)...)
	}
	slices.Sort(paths)
	return slices.Compact(paths)
}

// checkPaths are the included active-ChangeList working-copy paths that exist on disk for host
// pre-commit analyzers such as language server diagnostics.
func (r *vcsRootView) checkPaths() []string {
	var paths []string
	if r.status == nil {
		return nil
	}
	for index := range r.status.Changes {
		change := &r.status.Changes[index]
		if vcsSection(change) == vcsSectionConflicts || !r.inActiveChangeList(change) || !r.included(change) || change.Status == "deleted" || change.Status == "missing" {
			continue
		}
		paths = append(paths, change.Path)
	}
	slices.Sort(paths)
	return slices.Compact(paths)
}

// view is the state of the window id, made on first use.
func (s *vcsState) view(id string) *vcsView {
	if s.views == nil {
		s.views = map[string]*vcsView{}
	}
	view := s.views[id]
	if view == nil {
		view = &vcsView{roots: map[string]*vcsRootView{}, commit: newCommitView()}
		s.views[id] = view
	}
	return view
}

// rootView is the state of the window's working copy id, made on first use.
func (v *vcsView) rootView(id string) *vcsRootView {
	root := v.roots[id]
	if root == nil {
		root = &vcsRootView{revision: -1}
		v.roots[id] = root
	}
	return root
}

// roots are the working copies the detection found for vcs, in Core's order.
func (s *vcsState) roots(vcs string) []core.VcsRoot {
	var roots []core.VcsRoot
	for _, root := range s.detection.Roots {
		if root.Vcs == vcs {
			roots = append(roots, root)
		}
	}
	return roots
}

// ambiguous are the directories holding the metadata of vcs among other VCSs, none of which
// was chosen yet.
func (s *vcsState) ambiguous(vcs string) []core.VcsAmbiguous {
	var directories []core.VcsAmbiguous
	for _, directory := range s.detection.Ambiguous {
		if slices.Contains(directory.Vcs, vcs) {
			directories = append(directories, directory)
		}
	}
	return directories
}

// hasPluginOwnershipScope reports whether Core found any plugin working copy or ambiguous directory.
func (s *vcsState) hasPluginOwnershipScope() bool {
	return len(s.detection.Roots) > 0 || len(s.detection.Ambiguous) > 0
}

// hasDetectableVcsWindows reports whether any window carries a plugin manifest for Core detection.
func hasDetectableVcsWindows(windows []*vcsWindow) bool {
	for _, window := range windows {
		if window != nil && len(window.Manifest) > 0 {
			return true
		}
	}
	return false
}

// windowForVcs locates the detected root rootID and its window in the catalog.
func (s *vcsState) windowForVcs(windows []*vcsWindow, vcs, rootID string) (string, *vcsWindow, core.VcsRoot, bool) {
	index := slices.IndexFunc(s.detection.Roots, func(root core.VcsRoot) bool {
		return root.ID == rootID && root.Vcs == vcs
	})
	if index < 0 {
		return "", nil, core.VcsRoot{}, false
	}
	for _, window := range windows {
		if window != nil && window.Vcs == vcs {
			return vcsItemID(window), window, s.detection.Roots[index], true
		}
	}
	return "", nil, core.VcsRoot{}, false
}

// vcsTargetOfRoot returns a target for root in id's view without altering the view's active root.
func (p *project) vcsTargetOfRoot(id string, window *vcsWindow, root core.VcsRoot) vcsTarget {
	view := p.vcs.view(id)
	return vcsTarget{id: id, window: window, view: view, root: root, state: view.rootView(root.ID)}
}

// vcsTargetForRoot selects root in id's view and returns its target.
func (p *project) vcsTargetForRoot(id string, window *vcsWindow, root core.VcsRoot) vcsTarget {
	t := p.vcsTargetOfRoot(id, window, root)
	t.view.selectRoot(root.ID)
	return t
}

// rejection is Core's reason for refusing the manifest of plugin, "" when it accepted it.
func (s *vcsState) rejection(plugin string) string {
	for _, rejected := range s.detection.Rejected {
		if rejected.Index >= 0 && rejected.Index < len(s.manifests) && s.manifests[rejected.Index] == plugin && rejected.Error != nil {
			return rejected.Error.Message
		}
	}
	return ""
}

// vcsRuntime holds the provider sessions and execution journals of one project, one per provider.
type vcsRuntime struct {
	// The window creates a new runtime after each remote attachment. Workers
	// that already hold this runtime can only address the previous host.
	connection *core.RemoteWorkspaceConnection
	platform   core.RemotePlatform
	mu         sync.Mutex
	clients    map[string]*buildprovider.Client
	consoles   map[string]*vcsExecutionJournal
	closed     bool
}

func vcsSessionKey(window vcsWindow) string {
	return window.PluginID + "\x00" + window.Vcs
}

func (r *vcsRuntime) console(key string) *vcsExecutionJournal {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil
	}
	if r.consoles == nil {
		r.consoles = map[string]*vcsExecutionJournal{}
	}
	journal := r.consoles[key]
	if journal == nil {
		journal = &vcsExecutionJournal{}
		r.consoles[key] = journal
	}
	return journal
}

func (r *vcsRuntime) existingConsole(key string) *vcsExecutionJournal {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil
	}
	return r.consoles[key]
}

func (r *vcsRuntime) isClosed() bool {
	if r == nil {
		return true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.closed
}

// consoleJournal returns the execution journal for window when a session runtime has already
// created one, without starting a provider session on demand.
func (s *vcsState) consoleJournal(window *vcsWindow) *vcsExecutionJournal {
	if s.sessions == nil || window == nil {
		return nil
	}
	return s.sessions.existingConsole(vcsSessionKey(*window))
}

// errVcsNotNegotiated is a session that started without negotiating the provider it was started
// for; it is stopped and never asked anything.
var errVcsNotNegotiated = errors.New("the provider session did not negotiate its version control provider")

// errVcsToolMissing is a provider whose client none of its commands finds.
var errVcsToolMissing = errors.New("the version control client of the provider was not found")

// errVcsSafeMode is an operation of a project the user has not trusted. A provider runs a version
// control client, and the working copy's configuration can name programs that client runs, so no
// operation runs until the project is trusted, not even on a session started before trust was
// revoked (#2208).
var errVcsSafeMode = errors.New("the project is in safe mode")

// live is the running session of key, nil when there is none.
func (r *vcsRuntime) live(key string) *buildprovider.Client {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil
	}
	if client := r.clients[key]; client != nil && !client.Closed() {
		return client
	}
	return nil
}

// session leases admission for the entire start, including disposal of
// a failed handshake or a concurrent loser. Window callbacks can detach
// without waiting for any Core call under the runtime lock.
func (r *vcsRuntime) session(ctx context.Context, a *App, p *project, rootURI string, window vcsWindow, settings core.PluginSettingsState, onExecution func(buildprovider.VcsExecution, error)) (*buildprovider.Client, error) {
	ctx, finish, err := a.buildProviderLaunches.begin(ctx, window.PluginID)
	if err != nil {
		return nil, err
	}
	// Launch failures are returned to the caller. Every acquired process
	// remains in clients or closingBuildProviders until disposal succeeds,
	// so uninstall retries the owner after joining this start.
	defer finish(nil)
	key := vcsSessionKey(window)
	r.mu.Lock()
	closed, client := r.closed, r.clients[key]
	r.mu.Unlock()
	if closed {
		return nil, buildprovider.ErrClosed
	}
	if client != nil {
		if !client.Closed() {
			return client, nil
		}
		// An ended pump still owns its process. Keep the registration
		// until the receipt arrives, including across a failed retry.
		stopCtx, cancel := context.WithTimeout(context.Background(), vcsStopTimeout)
		stopErr := client.Close(stopCtx)
		cancel()
		if stopErr != nil {
			return nil, stopErr
		}
		r.mu.Lock()
		if r.clients[key] == client {
			delete(r.clients, key)
		}
		r.mu.Unlock()
	}
	prepareLocal := func(ctx context.Context, request *pluginbackend.StartRequest) error {
		request.StateDirectory = filepath.Join(pluginpkg.StateRoot(a.plugins.Root, window.PluginID), "vcs", workspaceDigest(p.root))
		request.WorkspaceStateDirectory = filepath.Join(request.StateDirectory, "workspace")
		request.TemporaryDirectory = filepath.Join(request.StateDirectory, "tmp")
		for _, directory := range []string{request.WorkspaceStateDirectory, request.TemporaryDirectory} {
			if err := os.MkdirAll(directory, 0o700); err != nil {
				return err
			}
		}
		request.LogDirectory = a.pluginLogDirectory(ctx, window.PluginID)
		return nil
	}
	request := pluginbackend.StartRequest{
		Manifest:           window.Manifest,
		PackageDirectory:   window.Directory,
		PluginID:           window.PluginID,
		ProviderID:         window.PluginID + "/" + window.Vcs,
		VcsProviderID:      window.Vcs,
		Role:               "vcs",
		Architecture:       core.PluginArchitecture(),
		RemoteConnection:   r.connection,
		Settings:           settings.Settings,
		ProjectSettings:    settings.ProjectSettings,
		RootURI:            rootURI,
		WorkingDirectory:   p.root,
		ProjectCodeAllowed: p.trust.allowed(),
	}
	if r.connection == nil {
		if err := prepareLocal(ctx, &request); err != nil {
			return nil, err
		}
	} else {
		request.Architecture = r.platform.Arch
		request.PrepareUI = prepareLocal
		installed := pluginpkg.Installed{ID: window.PluginID, Version: window.Version, Path: window.Directory}
		request.PrepareRemote = a.plugins.RemoteDeployment(installed, window.Manifest, r.platform, nil)
		request.PrepareRemoteTools = func(ctx context.Context) (map[string]pluginbackend.ToolExecutable, error) {
			return a.plugins.RemoteTools(ctx, installed, window.Manifest, r.connection, r.platform)
		}
	}
	started, err := buildprovider.Launch(ctx, a.plugins.Backend, request, buildprovider.WithVcsExecution(onExecution))
	if err != nil {
		return nil, err
	}
	startErr := started.WaitReady(ctx)
	if startErr == nil {
		if vcs, _, ok := started.VcsProvider(); !ok || vcs != window.Vcs {
			startErr = errVcsNotNegotiated
		}
	}
	r.mu.Lock()
	closed, client = r.closed || ctx.Err() != nil ||
		(r.connection != nil && !r.connection.IsCurrent()), r.clients[key]
	if startErr == nil && !closed && client == nil && !started.Closed() {
		if r.clients == nil {
			r.clients = map[string]*buildprovider.Client{}
		}
		r.clients[key] = started
		r.mu.Unlock()
		return started, nil
	}
	a.closingBuildProviders.add(p.ctx, started)
	r.mu.Unlock()
	stopCtx, cancel := context.WithTimeout(context.Background(), vcsStopTimeout)
	defer cancel()
	if stopErr := a.closingBuildProviders.close(stopCtx, started); stopErr != nil {
		return nil, errors.Join(startErr, stopErr)
	}
	if startErr != nil {
		return nil, startErr
	}
	if closed || client == nil || client.Closed() {
		return nil, buildprovider.ErrClosed
	}
	return client, nil
}

// detach takes every session and, with closing set, refuses new ones.
func (r *vcsRuntime) detach(closing bool) []*buildprovider.Client {
	r.mu.Lock()
	defer r.mu.Unlock()
	clients := make([]*buildprovider.Client, 0, len(r.clients))
	for _, client := range r.clients {
		clients = append(clients, client)
	}
	r.clients = nil
	if closing {
		r.consoles = nil
		r.closed = true
	}
	return clients
}

// runtime is the project's sessions, made on first use.
func (s *vcsState) runtime() *vcsRuntime {
	if s.sessions == nil {
		s.sessions = &vcsRuntime{}
	}
	return s.sessions
}

// vcsRuntime captures an attachment before an operation is queued.
func (p *project) vcsRuntime() *vcsRuntime {
	if p.remote != nil && p.vcs.sessions == nil {
		runtime := p.vcs.runtime()
		runtime.connection = p.remote.binding.CaptureConnection()
		runtime.platform = p.remote.platform
	}
	return p.vcs.runtime()
}

// stopVcs disposes metadata watches and console find timers, then stops the closing
// project's provider sessions on a background task with a bounded wait.
func (a *App) stopVcs(p *project) {
	if p == nil {
		return
	}
	a.closeVcsObservation(p)
	a.closeVcsConsoleFind(p)
	if p.vcs.sessions == nil {
		return
	}
	a.closeVcsSessions(p.ctx, p.vcs.sessions.detach(true))
}

// invalidateVcs forgets what the version control windows of the project found and stops their
// sessions, after the version control plugins changed: the next window to show detects again.
func (a *App) invalidateVcs(p *project) {
	if p == nil {
		return
	}
	if a.fileVcsLookup != nil && a.fileVcsLookup.request.project == p {
		a.clearFileVcsMenu()
	}
	if p.gitHistory.conflicts.vcs != nil {
		p.gitHistory.conflicts.reset(p)
	}
	a.closeVcsAnnotates(p)
	a.closeVcsObservation(p)
	a.clearVcsGutters(p)
	for _, view := range p.vcs.views {
		if view != nil {
			view.reset()
			view.console.dispose()
		}
	}
	if p.vcs.sessions != nil {
		a.closeVcsSessions(p.ctx, p.vcs.sessions.detach(true))
	}
	p.vcs = vcsState{
		generation: p.vcs.generation + 1,
		observe: vcsObservation{
			gen:        p.vcs.observe.gen + 1,
			flushGen:   p.vcs.observe.flushGen + 1,
			sessionGen: p.vcs.observe.sessionGen + 1,
		},
	}
}

// closeVcsSessions closes clients on a background task with a bounded wait.
func (a *App) closeVcsSessions(owner context.Context, clients []*buildprovider.Client) {
	if len(clients) == 0 {
		return
	}
	for _, client := range clients {
		a.closingBuildProviders.add(owner, client)
	}
	a.tasks.running.Add(1)
	go func() {
		defer a.tasks.running.Done()
		ctx, cancel := context.WithTimeout(context.Background(), vcsStopTimeout)
		defer cancel()
		for _, client := range clients {
			if err := a.closingBuildProviders.close(ctx, client); err != nil {
				a.backgroundFailedIn(owner, "vcs_provider_stop", err)
			}
		}
	}()
}

// vcsWindowsShown are the windows of the catalog, in its order.
func (a *App) vcsWindowsShown() []*vcsWindow { return vcsItems(a.chrome.catalog) }

// detectVcsRoots has Core find the project's working copies for every provider of the catalog,
// with the VCS the user chose for each ambiguous directory.
func (a *App) detectVcsRoots(p *project) {
	kernel, ok := a.vcsKernel()
	if !ok || p == nil {
		return
	}
	s := &p.vcs
	connection, connected := captureWorkspaceConnection(p)
	if !connected {
		s.detecting, s.detected = false, true
		s.failure = a.vcsFailureText(errRemoteDisconnected)
		return
	}
	var manifests []json.RawMessage
	var plugins []string
	for _, window := range a.vcsWindowsShown() {
		if !slices.Contains(plugins, window.PluginID) {
			plugins = append(plugins, window.PluginID)
			manifests = append(manifests, window.Manifest)
		}
	}
	mappings, err := a.loadVcsMappings(p.root)
	if err != nil {
		a.operationFailed("vcs_root_mappings_load", documentLogError(err))
		a.notifyError(i18n.SharedFormat(a.language(), "desktop.project.readFailed", map[string]string{"reason": err.Error()}))
	}
	s.generation++
	generation, root := s.generation, p.root
	s.detecting, s.failure = true, ""
	a.background(p, vcsReadTimeout, func(ctx context.Context) func(*App) {
		detection, err := kernel.VcsDetectRoots(attachedWorkspaceContext(ctx, connection), root, manifests, mappings)
		var canonRoot string
		var enclosingPrefixes map[string]string
		var pfxErr error
		if err == nil {
			canonRoot = canonicalEvalPath(root)
			for _, detectedRoot := range detection.Roots {
				if !vcsIsEnclosingRootID(detectedRoot.ID) {
					continue
				}
				pfx, ok, resolveErr := vcsEnclosingWorkspacePrefix(root, detectedRoot.Path)
				if resolveErr != nil && pfxErr == nil {
					pfxErr = resolveErr
				}
				if ok {
					if enclosingPrefixes == nil {
						enclosingPrefixes = make(map[string]string)
					}
					enclosingPrefixes[detectedRoot.ID] = pfx
				}
			}
		}
		return func(a *App) {
			if s.generation != generation || (connection != nil && !connection.IsCurrent()) {
				return
			}
			s.detecting, s.detected = false, true
			if pfxErr != nil {
				a.backgroundFailed("vcs_detect_roots", documentLogError(pfxErr))
			}
			if err != nil {
				s.failure = a.vcsFailureText(err)
				s.canonicalRoot, s.enclosingPrefixes = "", nil
				s.tree.clearAll()
				a.operationFailed("vcs_detect_roots", documentLogError(err))
				a.refreshFileVcsMenu(p)
				a.refreshGitGutters(p)
				a.invalidator.Invalidate()
				if s.redetectPending {
					s.redetectPending = false
					a.scheduleVcsRedetect(p)
				}
				return
			}
			s.canonicalRoot, s.enclosingPrefixes = canonRoot, enclosingPrefixes
			s.replaceDetection(a.vcsWindowsShown(), detection)
			s.manifests = plugins
			for _, conflict := range detection.Conflicts {
				a.emit(core.LevelWarn, "vcs.provider.skipped", map[string]any{"plugin": conflict.PluginID, "vcs": conflict.Vcs, "selected": conflict.By})
			}
			if len(detection.UnusedMappings) > 0 {
				a.dropVcsMappings(root, detection.UnusedMappings)
			}
			if p.gitHistory.conflicts.vcs != nil && !p.gitHistory.conflicts.active(p) {
				p.gitHistory.conflicts.reset(p)
			}
			if len(detection.Roots) > 0 {
				for _, d := range p.docs.list {
					a.scheduleGitDocumentConflicts(p, d, false)
				}
			}
			a.refreshFileVcsMenu(p)
			a.refreshGitGutters(p)
			a.reconcileVcsTreeStatus(p)
			if s.redetectPending {
				s.redetectPending = false
				a.scheduleVcsRedetect(p)
				if s.detecting {
					return
				}
			}
			a.syncVcsObservation(p)
		}
	})
}

// loadVcsMappings reads the VCS the user chose for each ambiguous directory of the project.
func (a *App) loadVcsMappings(root string) ([]core.VcsMapping, error) {
	if a.store == nil {
		return nil, nil
	}
	all := map[string][]core.VcsMapping{}
	if _, err := a.store.Load(vcsRootMappingsFile, &all); err != nil {
		return nil, err
	}
	return all[filepath.Clean(root)], nil
}

// storeVcsMappings writes the mappings of the project at root, dropping the project from the
// file when it has none.
func (a *App) storeVcsMappings(root string, mappings []core.VcsMapping) error {
	if a.store == nil {
		return nil
	}
	all := map[string][]core.VcsMapping{}
	if _, err := a.store.Load(vcsRootMappingsFile, &all); err != nil {
		return err
	}
	key := filepath.Clean(root)
	if len(mappings) == 0 {
		delete(all, key)
	} else {
		slices.SortFunc(mappings, func(x, y core.VcsMapping) int { return strings.Compare(x.ID, y.ID) })
		all[key] = mappings
	}
	return a.store.Save(vcsRootMappingsFile, all)
}

// mapVcsRoot records that vcs manages the ambiguous directory id and detects again.
func (a *App) mapVcsRoot(p *project, id, vcs string) {
	mappings, err := a.loadVcsMappings(p.root)
	if err == nil {
		mappings = slices.DeleteFunc(mappings, func(m core.VcsMapping) bool { return m.ID == id })
		err = a.storeVcsMappings(p.root, append(mappings, core.VcsMapping{ID: id, Vcs: vcs}))
	}
	if err != nil {
		a.operationFailed("vcs_root_mappings_save", documentLogError(err))
		a.notifyError(i18n.SharedFormat(a.language(), "desktop.runConfig.saveFailed", map[string]string{"reason": err.Error()}))
		return
	}
	a.detectVcsRoots(p)
}

// dropVcsMappings forgets mappings whose directory is no longer ambiguous.
func (a *App) dropVcsMappings(root string, unused []core.VcsMapping) {
	mappings, err := a.loadVcsMappings(root)
	if err == nil {
		mappings = slices.DeleteFunc(mappings, func(m core.VcsMapping) bool { return slices.Contains(unused, m) })
		err = a.storeVcsMappings(root, mappings)
	}
	if err != nil {
		a.backgroundFailed("vcs_root_mappings_save", documentLogError(err))
	}
}

// vcsCall is one operation a window asks its provider for.
type vcsCall struct {
	window    vcsWindow
	operation string
	// root is the native path of the working copy, and tool the commands of the provider's
	// client, nil when it declares none.
	root      string
	tool      []string
	arguments any
	timeout   time.Duration
}

// call is an operation of window on the working copy root of the detection.
func (s *vcsState) call(window *vcsWindow, root core.VcsRoot, operation string, arguments any, timeout time.Duration) vcsCall {
	return vcsBuildCall(s.toolCommands(window.Vcs), window, root, operation, arguments, timeout)
}

func (s *vcsState) toolCommands(vcs string) []string {
	return vcsDetectionToolCommands(s.detection, vcs)
}

func vcsDetectionToolCommands(detection core.VcsDetection, vcs string) []string {
	if descriptor := detection.Provider(vcs); descriptor != nil && descriptor.Tool != nil {
		return slices.Clone(descriptor.Tool.Commands)
	}
	return nil
}

func vcsBuildCall(tool []string, window *vcsWindow, root core.VcsRoot, operation string, arguments any, timeout time.Duration) vcsCall {
	return vcsCall{
		window:    *window,
		operation: operation,
		root:      root.Path,
		arguments: arguments,
		timeout:   timeout,
		tool:      slices.Clone(tool),
	}
}

// runVcs runs call away from the window thread: it starts the provider's session when none
// runs, resolves the provider's client, has Core send the operation, waits for its reply and has
// Core check it. It returns the checked reply and what the provider negotiated.
func (a *App) runVcs(ctx context.Context, coreKernel Kernel, p *project, sessions *vcsRuntime, call vcsCall) (json.RawMessage, map[string]int, error) {
	kernel, ok := coreKernel.(vcsKernel)
	if coreKernel == nil || !ok || a.plugins == nil || a.plugins.Backend == nil {
		return nil, nil, errVcsNotNegotiated
	}
	if !p.trust.allowed() {
		return nil, nil, errVcsSafeMode
	}
	attachment := sessions.connection
	if p.remote != nil {
		if !attachment.IsCurrent() {
			return nil, nil, errRemoteDisconnected
		}
		work, cancel := context.WithCancel(ctx)
		defer cancel()
		defer attachment.AfterDetach(cancel)()
		ctx = attachment.Context(work)
	}
	key := vcsSessionKey(call.window)
	client := sessions.live(key)
	if client == nil {
		settings, err := a.plugins.ReadWorkspacePluginSettings(core.WithoutRemoteWorkspace(ctx), call.window.Manifest, p.root, attachment)
		if err != nil {
			return nil, nil, err
		}
		rootURI, err := coreKernel.PluginDocumentURI(ctx, p.root, "auto")
		if err != nil {
			return nil, nil, err
		}
		var decodeWarnings atomic.Int32
		onExecution := func(exec buildprovider.VcsExecution, decodeErr error) {
			if sessions.isClosed() || p.ctx.Err() != nil || !p.trust.allowed() {
				return
			}
			if decodeErr != nil {
				if decodeWarnings.Add(1) <= vcsConsoleMaxDecodeWarnings {
					a.backgroundFailedIn(p.ctx, "vcs_execution_decode", decodeErr)
				}
				return
			}
			if journal := sessions.console(key); journal != nil {
				journal.append(a.now(), exec)
				a.invalidator.Invalidate()
			}
		}
		if client, err = sessions.session(ctx, a, p, rootURI, call.window, settings, onExecution); err != nil {
			return nil, nil, err
		}
	}
	_, capabilities, _ := client.VcsProvider()
	var tool *string
	if len(call.tool) > 0 {
		executable, err := a.resolveVcsClient(ctx, call)
		if err != nil {
			return nil, capabilities, errors.Join(errVcsToolMissing, err)
		}
		tool = &executable
	}
	arguments, err := json.Marshal(call.arguments)
	if err != nil {
		return nil, capabilities, err
	}
	// A live client can outlast detachment until its background close runs.
	// Gate the submission even when no new session had to start. The
	// client's own shutdown wakes any operation already waiting for a reply.
	if !p.trust.allowed() {
		return nil, capabilities, errVcsSafeMode
	}
	if sessions.live(key) != client {
		return nil, capabilities, buildprovider.ErrClosed
	}
	submit, finish, err := a.buildProviderLaunches.begin(ctx, call.window.PluginID)
	if err != nil {
		return nil, capabilities, err
	}
	operation, err := client.ExecuteVcs(submit, core.PluginVcsRequest{
		Vcs: call.window.Vcs, Operation: call.operation, Root: call.root, Tool: tool, Arguments: arguments,
		TimeoutMilliseconds: int(call.timeout / time.Millisecond),
	})
	finish(nil)
	if err != nil {
		return nil, capabilities, err
	}
	value, err := operation.Wait(ctx)
	if err != nil {
		if ctx.Err() != nil {
			cancelCtx, cancel := context.WithTimeout(context.Background(), vcsStopTimeout)
			_ = client.Cancel(cancelCtx, operation)
			cancel()
		}
		return nil, capabilities, err
	}
	decoded, err := kernel.VcsDecodeReply(core.WithoutRemoteWorkspace(ctx), call.operation, capabilities, arguments, value)
	return decoded, capabilities, err
}

// resolveVcsClient searches the same host that runs the provider.
func (a *App) resolveVcsClient(ctx context.Context, call vcsCall) (string, error) {
	if core.RemoteWorkspaceOf(ctx) == nil {
		return a.plugins.Backend.ResolveCommand(call.window.PluginID, call.tool)
	}
	for _, candidate := range call.tool {
		executable, err := a.kernel.ResolveRemoteExecutable(ctx, core.RemoteExecutableRequest{Kind: "command", Value: candidate})
		if err != nil {
			return "", err
		}
		if executable != "" {
			return executable, nil
		}
	}
	return "", errVcsToolMissing
}

// vcsFailureText is what the window says of a failed operation: the meaning of each stable code
// the contract defines, else the provider's or Core's own message, which is a diagnostic.
func (a *App) vcsFailureText(err error) string {
	language := a.language()
	var provider *buildprovider.ProviderError
	if errors.As(err, &provider) {
		switch provider.Code {
		case "vcs.tool.unavailable":
			return i18n.Shared(language, "native.theVersionControlClientCouldNotBeRunCheckThatItIsInstalled")
		case "vcs.workingCopy.locked":
			return i18n.Shared(language, "native.theWorkingCopyIsLockedByAnInterruptedActionRunCleanupThenTryAgain")
		case "vcs.outOfDate":
			return i18n.Shared(language, "native.theWorkingCopyIsOutOfDateUpdateItThenCommitAgain")
		case "vcs.workingCopy.unsupported":
			return i18n.Shared(language, "native.thisWorkingCopyFormatIsNotSupportedUpgradeItWithTheCommandLineClient")
		case "vcs.conflict":
			return i18n.Shared(language, "native.theActionStoppedOnConflictedFilesResolveThemThenTryAgain")
		case "vcs.authentication.failed":
			return i18n.Shared(language, "native.authenticationFailedLitheCannotAskForCredentialsYetSignInOnceWithTheCommandLineClientSoItStoresThemThenTryAgain")
		}
		return provider.Message
	}
	var refused *core.Error
	if errors.As(err, &refused) && (strings.Contains(refused.Details, "vcs.capability.unsupported") || strings.Contains(refused.Details, "vcs.provider.unavailable")) {
		return i18n.Shared(language, "native.thisVersionControlProviderDoesNotSupportThisAction")
	}
	var rejection *core.MarketplaceRejection
	if errors.As(err, &rejection) && rejection.Code == "plugin.vcs.invalidOutput" {
		return i18n.SharedFormat(language, "native.litheCouldNotEvaluateTheVersionControlDataArg1", map[string]string{"arg1": rejection.Message})
	}
	if message, ok := commandMissingMessage(language, err); ok {
		return message
	}
	switch {
	case errors.Is(err, errRemoteDisconnected), refused != nil && refused.Code == core.CodeConnectionClosed:
		return i18n.Shared(language, "desktop.remote.document.disconnected")
	case errors.Is(err, errVcsSafeMode), core.IsLaunchUntrustedWorkspace(err):
		return i18n.Shared(language, "desktop.trust.vcsSafeMode")
	case errors.Is(err, errVcsStatusTruncated):
		return i18n.Shared(language, "desktop.vcs.fileOps.statusTruncated")
	case errors.Is(err, errVcsToolMissing):
		return i18n.Shared(language, "native.theVersionControlClientCouldNotBeRunCheckThatItIsInstalled")
	case errors.Is(err, errVcsNotNegotiated):
		return i18n.Shared(language, "native.theVersionControlProviderFailedToStart")
	case errors.Is(err, buildprovider.ErrClosed):
		return i18n.Shared(language, "native.theVersionControlProviderStoppedBeforeItWasReady")
	}
	return err.Error()
}

// vcsTarget is the window, its view and the working copy it shows, the root's view included.
type vcsTarget struct {
	id     string
	window *vcsWindow
	view   *vcsView
	root   core.VcsRoot
	state  *vcsRootView
}

// vcsTarget is the target of the window id in project p, false while it shows no working copy.
func (p *project) vcsTarget(id string, window *vcsWindow) (vcsTarget, bool) {
	view := p.vcs.view(id)
	roots := p.vcs.roots(window.Vcs)
	index := slices.IndexFunc(roots, func(root core.VcsRoot) bool { return root.ID == view.root })
	if index < 0 {
		if len(roots) == 0 {
			return vcsTarget{}, false
		}
		index = 0
		view.selectRoot(roots[0].ID)
	}
	return vcsTarget{id: id, window: window, view: view, root: roots[index], state: view.rootView(roots[index].ID)}, true
}

// stillShows reports whether the target is still what the window shows, so a result of an
// operation that started before the project changed its working copies is dropped.
func (p *project) stillShows(t vcsTarget) bool {
	view := p.vcs.views[t.id]
	return view == t.view && view.roots[t.root.ID] == t.state
}

// refreshVcsStatus reads the status of the target's working copy again.
func (a *App) refreshVcsStatus(p *project, t vcsTarget) {
	a.refreshVcsStatusWith(p, t, false)
}

// refreshVcsStatusAuto reads the status as background observation work without charging it
// as a user operation in logs or Core request traces.
func (a *App) refreshVcsStatusAuto(p *project, t vcsTarget) {
	a.refreshVcsStatusWith(p, t, true)
}

func (a *App) refreshVcsStatusWith(p *project, t vcsTarget, automatic bool) {
	if t.state.loading {
		t.state.refreshQueued = true
		return
	}
	t.state.loading, t.state.refreshQueued, t.state.failure = true, false, ""
	t.state.statusDirty = false
	key := vcsRootKey{vcs: t.window.Vcs, rootID: t.root.ID}
	if automatic {
		// Some providers update their own watched index even on a read.
		o := &p.vcs.observe
		o.deferReads(key, o.readDelay(gitWorktreeInterval))
	}
	sessionGen := p.vcs.observe.sessionGen
	call := p.vcs.call(t.window, t.root, core.VcsStatus, struct{}{}, vcsReadTimeout)
	sessions := p.vcsRuntime()
	vcsGen := p.vcs.generation
	trustRev := p.trust.revision
	workspaceRoot := p.root
	detectedRoots := slices.Clone(p.vcs.detection.Roots)
	ambiguous := slices.Clone(p.vcs.detection.Ambiguous)
	coreKernel := a.kernel
	ownerKernel, _ := coreKernel.(vcsOwnerKernel)
	a.background(p, vcsReadTimeout, func(ctx context.Context) func(*App) {
		readCtx := ctx
		if automatic {
			readCtx = core.AutomaticRefresh(ctx)
		}
		decoded, capabilities, err := a.runVcs(readCtx, coreKernel, p, sessions, call)
		var status core.VcsStatusReply
		if err == nil {
			err = json.Unmarshal(decoded, &status)
		}
		byPath := make(map[string]int, len(status.Changes))
		for i := range status.Changes {
			byPath[status.Changes[i].Path] = i
		}
		var treeEntries []vcsTreeEntry
		var treeOwnerErr error
		var treeOwnerCanceled bool
		if err == nil {
			treeEntries, treeOwnerErr = buildVcsRootTreeEntries(ctx, ownerKernel, workspaceRoot, t.root, detectedRoots, ambiguous, status.Changes)
			treeOwnerCanceled = errors.Is(treeOwnerErr, context.Canceled) || errors.Is(ctx.Err(), context.Canceled)
		}
		return func(a *App) {
			if !p.stillShows(t) {
				return
			}
			// Consume notifications even on failure: a failed provider read must
			// not keep retrying itself. A later independent change can try again.
			pending := p.vcs.observe.sessionGen == sessionGen && p.vcs.observe.pendingRefresh[key]
			if pending {
				delete(p.vcs.observe.pendingRefresh, key)
			}
			queued := t.state.refreshQueued
			t.state.loading, t.state.refreshQueued = false, false
			if capabilities != nil {
				t.view.capabilities = capabilities
			}
			if err != nil {
				t.state.failure = a.vcsFailureText(err)
				if automatic {
					a.backgroundFailed("vcs_status", documentLogError(err))
				} else {
					a.operationFailed("vcs_status", documentLogError(err))
				}
				if queued && !p.safeMode() {
					a.refreshVcsStatus(p, t)
				}
				return
			}
			t.state.status, t.state.byPath = &status, byPath
			t.state.statusVersion++
			present := func(path string) bool {
				_, ok := byPath[path]
				return ok
			}
			if !present(t.state.selected) {
				t.state.selected = ""
			}
			t.state.lists.keepSelection(present)
			for path := range t.state.include {
				if !present(path) {
					delete(t.state.include, path)
				}
			}
			t.state.lists.hidden = a.settings.HideChangeLists
			t.state.lists.statusGen++
			t.state.collectRows()
			if !p.safeMode() && p.trust.revision == trustRev {
				if p.vcs.generation != vcsGen {
					// If root detection raced ahead and completed while this status request was
					// in flight, re-reconcile using the newly stored status rather than dropping it.
					if p.vcs.detected && !p.vcs.detecting && p.vcs.failure == "" {
						a.reconcileVcsTreeStatus(p)
					}
				} else if treeOwnerErr != nil {
					// log-exempt: 用户取消：被新状态刷新、信任变化或项目关闭取消的归属查询不是失败。
					if !treeOwnerCanceled {
						a.backgroundFailed("vcs_tree_status_owner", documentLogError(treeOwnerErr))
					}
					p.vcs.tree.setRoot(vcsGen, trustRev, vcsTreeStatusKey{vcs: t.window.Vcs, rootID: t.root.ID}, nil, p.vcs.detection.Ambiguous)
				} else {
					p.vcs.tree.setRoot(vcsGen, trustRev, vcsTreeStatusKey{vcs: t.window.Vcs, rootID: t.root.ID}, treeEntries, p.vcs.detection.Ambiguous)
				}
			}
			a.queueVcsChangeLists(p, t, changeListJob{})
			a.syncVcsConflictDialog(p, t)
			a.reloadVcsDiffs(p, t, automatic)
			a.refreshVcsAnnotates(p, t.window.Vcs, t.root.ID)
			a.refreshVcsGutters(p, t.window.Vcs, t.root.ID)
			a.invalidator.Invalidate()
			if queued && !p.safeMode() {
				a.refreshVcsStatus(p, t)
			} else if pending {
				if a.vcsRootActiveForRefresh(p, t.id, t.window, t.root) {
					a.refreshVcsStatusAuto(p, t)
				} else {
					t.state.statusDirty = true
				}
			}
		}
	})
}

// reloadVcsDiffs reads again the Diff tabs of the target's working copy once its status is read,
// as a commit, an update, a rollback or an edit elsewhere may have changed either side: a file
// that is still a change is compared anew, and one without local changes any more shows that
// it has no differences.
func (a *App) reloadVcsDiffs(p *project, t vcsTarget, automatic bool) {
	coreKernel := a.kernel
	kernel, ok := coreKernel.(vcsKernel)
	if !ok {
		return
	}
	for _, tab := range p.diffs.list {
		if tab.root != t.root.Path || tab.commit != vcsDiffKey(t.window) || tab.saved == nil {
			continue
		}
		tab.gen++
		current := t.state.change(tab.change.Path)
		if current == nil {
			tab.closeEditors()
			tab.saved.files = nil
			tab.file, tab.plan, tab.layout, tab.loading, tab.err = nil, nil, nil, false, ""
			continue
		}
		tab, gen, change := tab, tab.gen, *current
		call := p.vcs.call(t.window, t.root, core.VcsBaseContent, map[string]any{"path": change.Path}, vcsReadTimeout)
		sessions := p.vcs.runtime()
		a.background(p, vcsReadTimeout, func(ctx context.Context) func(*App) {
			diffCtx := ctx
			if automatic {
				diffCtx = core.AutomaticRefresh(ctx)
			}
			file, _, err := a.readVcsDiff(diffCtx, coreKernel, p, sessions, kernel, call, change)
			return func(a *App) {
				if !p.live(tab, gen) {
					return
				}
				if err != nil {
					if automatic {
						a.backgroundFailed("vcs_diff", documentLogError(err))
					} else {
						a.operationFailed("vcs_diff", documentLogError(err))
					}
					tab.err = a.vcsFailureText(err)
					return
				}
				tab.change.Status = file.Status
				tab.saved.files = []core.GitDiffFile{file}
				a.loadDiff(p, tab)
			}
		})
	}
}

// vcsDiffKey is what the Diff tabs of a window's changes keep in their commit, which tells them
// from the tabs of Git and of other providers.
func vcsDiffKey(window *vcsWindow) string { return "vcs:" + window.Vcs }

// loadVcsHistory reads the next page of revisions (working copy or scoped single-file), the
// first when none is loaded.
func (a *App) loadVcsHistory(p *project, t vcsTarget, more bool) {
	a.loadVcsHistoryWith(p, t, more, false)
}

func (state *vcsRootView) invalidateHistory() {
	state.historyPending = state.historyLoaded || state.historyLoading
}

func (a *App) loadVcsHistoryWith(p *project, t vcsTarget, more, automatic bool) {
	if t.state.historyLoading {
		return
	}
	operation := core.VcsHistory
	arguments := map[string]any{"limit": vcsHistoryLimit}
	if t.state.historyPath != "" {
		operation = core.VcsFileHistory
		arguments["path"] = t.state.historyPath
	}
	// Replay the visible history up to its oldest revision. New commits may
	// have shifted that revision onto another page. Bound extra reads even
	// if the provider rewrote history and the old revision no longer exists.
	oldest, pageLimit := "", 1
	if automatic && len(t.state.history) != 0 {
		oldest = t.state.history[len(t.state.history)-1].Revision.ID
		pageLimit = t.state.historyPages + vcsHistoryFocusPageLimit
	}
	sentCursor := ""
	if more && t.state.cursor != nil {
		sentCursor = *t.state.cursor
		arguments["cursor"] = sentCursor
	} else {
		more = false
		t.state.historyPending = false
		t.state.historyFocusPages = 0
	}
	t.state.historyGen++
	gen := t.state.historyGen
	t.state.historyLoading, t.state.historyFailure = true, ""
	call := p.vcs.call(t.window, t.root, operation, arguments, vcsReadTimeout)
	sessions := p.vcsRuntime()
	coreKernel := a.kernel
	a.background(p, vcsReadTimeout, func(ctx context.Context) func(*App) {
		readCtx := ctx
		if automatic {
			readCtx = core.AutomaticRefresh(ctx)
		}
		var (
			page         core.VcsHistoryReply
			pages        int
			capabilities map[string]int
			err          error
		)
		seen := map[string]bool{sentCursor: true}
		for pages < pageLimit {
			var decoded json.RawMessage
			decoded, capabilities, err = a.runVcs(readCtx, coreKernel, p, sessions, call)
			if err != nil {
				break
			}
			var next core.VcsHistoryReply
			if err = json.Unmarshal(decoded, &next); err != nil {
				break
			}
			pages++
			page.Entries = append(page.Entries, next.Entries...)
			page.NextCursor = next.NextCursor
			if next.NextCursor == nil || *next.NextCursor == "" || seen[*next.NextCursor] {
				page.NextCursor = nil
				break
			}
			if pages == pageLimit || slices.ContainsFunc(next.Entries, func(e core.VcsHistoryEntry) bool { return e.Revision.ID == oldest }) {
				break
			}
			seen[*next.NextCursor] = true
			arguments["cursor"] = *next.NextCursor
		}
		return func(a *App) {
			if !p.stillShows(t) || t.state.historyGen != gen {
				return
			}
			t.state.historyLoading = false
			if capabilities != nil {
				t.view.capabilities = capabilities
			}
			if err != nil {
				t.state.historyFailure = a.vcsFailureText(err)
				t.state.historyFocusRevision = ""
				if automatic {
					if operation == core.VcsFileHistory {
						a.backgroundFailed("vcs_file_history", documentLogError(err))
					} else {
						a.backgroundFailed("vcs_history", documentLogError(err))
					}
				} else if operation == core.VcsFileHistory {
					a.operationFailed("vcs_file_history", documentLogError(err))
				} else {
					a.operationFailed("vcs_history", documentLogError(err))
				}
				return
			}
			if !more {
				// Read the selection at publication time: a user can select another
				// revision while the refresh is loading. Publish only complete results.
				selected := -1
				if i := t.state.revision; automatic && i >= 0 && i < len(t.state.history) {
					id := t.state.history[i].Revision.ID
					selected = slices.IndexFunc(page.Entries, func(e core.VcsHistoryEntry) bool { return e.Revision.ID == id })
				}
				t.state.history, t.state.revision, t.state.historyPages = page.Entries, selected, pages
			} else {
				t.state.history = append(t.state.history, page.Entries...)
				t.state.historyPages += pages
			}
			t.state.cursor, t.state.historyLoaded = page.NextCursor, true
			if focus := t.state.historyFocusRevision; focus != "" {
				if idx := slices.IndexFunc(t.state.history, func(e core.VcsHistoryEntry) bool { return e.Revision.ID == focus }); idx >= 0 {
					t.state.revision = idx
					t.view.revisions.Select(idx)
					t.view.revisions.ScrollIntoView(idx)
					t.state.historyFocusRevision = ""
					t.state.historyFocusPages = 0
					a.invalidator.Invalidate()
					return
				}
				if t.state.cursor != nil && t.state.historyFocusPages < vcsHistoryFocusPageLimit {
					t.state.historyFocusPages++
					a.loadVcsHistory(p, t, true)
					return
				}
				t.state.historyFocusRevision = ""
				t.state.historyFocusPages = 0
			}
		}
	})
}

// openVcsHistoryTarget opens the provider's History tab for t, optionally scoped to filePath and
// focusing focusRevision (paging forward up to vcsHistoryFocusPageLimit if needed). Callers log
// their own user action before calling this helper.
func (a *App) openVcsHistoryTarget(p *project, t vcsTarget, filePath, focusRevision string) {
	if index, ok := a.chrome.index[t.id]; ok && !a.chrome.isOpen(index) {
		a.reduceChrome(core.SetChromeOpen(t.id, true))
	}
	t.view.tab = vcsTabHistory
	t.view.selectRoot(t.root.ID)
	sameScope := t.state.historyPath == filePath
	if sameScope && t.state.historyLoaded && !t.state.historyLoading {
		if focusRevision == "" {
			t.state.historyFocusRevision = ""
			a.invalidator.Invalidate()
			return
		}
		if idx := slices.IndexFunc(t.state.history, func(e core.VcsHistoryEntry) bool { return e.Revision.ID == focusRevision }); idx >= 0 {
			t.state.revision = idx
			t.view.revisions.Select(idx)
			t.view.revisions.ScrollIntoView(idx)
			t.state.historyFocusRevision = ""
			t.state.historyFocusPages = 0
			a.invalidator.Invalidate()
			return
		}
		if t.state.cursor != nil {
			t.state.historyFocusRevision = focusRevision
			t.state.historyFocusPages = 0
			a.loadVcsHistory(p, t, true)
			return
		}
	}
	t.state.historyPath = filePath
	t.state.historyGen++
	t.state.historyLoading = false
	t.state.historyLoaded = false
	t.state.historyPending = false
	t.state.historyPages = 0
	t.state.historyFailure = ""
	t.state.history = nil
	t.state.cursor = nil
	t.state.revision = -1
	t.state.historyFocusRevision = focusRevision
	t.state.historyFocusPages = 0
	a.loadVcsHistory(p, t, false)
}

// showVcsFileHistory opens single-file history for relPath in the provider's History tab.
func (a *App) showVcsFileHistory(p *project, t vcsTarget, relPath string, surface actionSurface) {
	if relPath == "" {
		return
	}
	a.performed("vcs.fileHistory.open", surface)
	a.openVcsHistoryTarget(p, t, relPath, "")
}

// clearVcsFileHistory leaves single-file scope, returning to working-copy history when supported or
// returning to the Changes view when only fileHistory is supported.
func (a *App) clearVcsFileHistory(p *project, t vcsTarget) {
	a.performed("vcs.fileHistory.clear", surfaceButton)
	t.state.historyPath = ""
	t.state.historyGen++
	t.state.historyLoading = false
	t.state.historyLoaded = false
	t.state.historyPending = false
	t.state.historyPages = 0
	t.state.historyFailure = ""
	t.state.history = nil
	t.state.cursor = nil
	t.state.revision = -1
	t.state.historyFocusRevision = ""
	t.state.historyFocusPages = 0
	if t.view.can(core.VcsCapabilityHistory) {
		a.loadVcsHistory(p, t, false)
	} else {
		t.view.tab = vcsTabChanges
	}
	a.invalidator.Invalidate()
}

// runVcsChange runs an operation that changes the working copy or the repository, one at a time
// per window; done says what it did once it succeeded. The status is read again either way, as
// a failed operation may have done part of its work.
func (a *App) runVcsChange(p *project, t vcsTarget, action, operation string, arguments any, done func(a *App, decoded json.RawMessage) string) {
	if t.view.isBusy() {
		a.notify(i18n.Shared(a.language(), "native.waitForTheRunningVersionControlActionToFinish"))
		return
	}
	a.performed(action, surfaceButton)
	a.runVcsOperation(p, t, operation, arguments, done)
}

func (a *App) runVcsOperation(p *project, t vcsTarget, operation string, arguments any, done func(a *App, decoded json.RawMessage) string) {
	a.runVcsOperationWith(p, t, operation, arguments, done, nil)
}

func (a *App) runVcsOperationWith(p *project, t vcsTarget, operation string, arguments any, done func(a *App, decoded json.RawMessage) string, after func(a *App, err error)) {
	if t.view.isBusy() {
		a.notify(i18n.Shared(a.language(), "native.waitForTheRunningVersionControlActionToFinish"))
		return
	}
	t.view.busy, t.view.notice, t.view.failure = operation, "", ""
	key := vcsRootKey{vcs: t.window.Vcs, rootID: t.root.ID}
	sessionGen := p.vcs.observe.sessionGen
	a.beginVcsWriteSuppression(p, key)
	call := p.vcs.call(t.window, t.root, operation, arguments, vcsWriteTimeout)
	sessions := p.vcsRuntime()
	coreKernel := a.kernel
	a.background(p, vcsWriteTimeout, func(ctx context.Context) func(*App) {
		decoded, capabilities, err := a.runVcs(ctx, coreKernel, p, sessions, call)
		return func(a *App) {
			if p.vcs.observe.sessionGen == sessionGen {
				a.endVcsWriteSuppression(p, key)
			}
			if p.vcs.views[t.id] != t.view {
				return
			}
			t.view.busy = ""
			if capabilities != nil {
				t.view.capabilities = capabilities
			}
			if err != nil {
				t.view.failure = a.vcsFailureText(err)
				a.operationFailed("vcs_"+operation, documentLogError(err))
			} else if done != nil {
				t.view.notice = done(a, decoded)
			}
			if after != nil {
				after(a, err)
			}
			if p.stillShows(t) {
				a.refreshVcsStatus(p, t)
				t.state.invalidateHistory()
			}
		}
	})
}

// commitVcs runs host and optional pre-commit checks, then commits the included changes with the
// message in the window.
func (a *App) commitVcs(p *project, t vcsTarget, surface actionSurface) {
	// A new detection can drop the last root without selecting a replacement.
	// The retained view and draft alone cannot authorize a provider write.
	if p == nil || p.vcs.detecting || p.vcs.failure != "" || !slices.Contains(p.vcs.detection.Roots, t.root) {
		return
	}
	detection := p.vcs.generation
	current := func() bool {
		return a.currentVcsTarget(p, t) && !p.safeMode() && p.vcs.generation == detection
	}
	if !current() || a.vcsChangeListsBusy(t) || t.state.lists.dialog != changeListNoDialog {
		return
	}
	message := strings.TrimSpace(t.view.message.Text())
	paths := t.state.commitPaths()
	if message == "" || len(paths) == 0 {
		return
	}
	activeListID := t.state.lists.activeID()
	listInUse := t.state.lists.inUse()
	// Automation also calls valid while this view's own checks are running.
	valid := func() bool {
		return current() && a.vcsListsReady(t.state) &&
			t.state.lists.inUse() == listInUse && (!listInUse || t.state.lists.activeID() == activeListID) &&
			strings.TrimSpace(t.view.message.Text()) == message && slices.Equal(t.state.commitPaths(), paths)
	}
	// Re-read assignments just before check-in, even for Commit Anyway. Another
	// window can move a file while this one displays the pre-commit report.
	proceed := func(a *App) {
		if !current() {
			return
		}
		generation := t.view.checkGen
		a.queueVcsChangeLists(p, t, changeListJob{then: func(a *App, err error) {
			if err != nil || generation != t.view.checkGen || !current() {
				return
			}
			if !valid() || a.vcsChangeListsBusy(t) || t.state.lists.dialog != changeListNoDialog {
				a.operationRejected("vcs_commit", "changelist_changed")
				a.notify(i18n.Shared(a.language(), "desktop.vcs.changelists.scopeChanged"))
				return
			}
			a.executeVcsCommit(p, t, paths, message)
		}})
	}
	a.performed("vcs.commit", surface)
	checkPaths := t.state.checkPaths()
	started := a.runPreCommitChecks(p, &t.view.preCommitCheckState, preCommitCheckRequest{
		logOperation: "vcs_commit_checks",
		message:      message,
		defaultRoot:  t.root.Path,
		scopes: []preCommitCheckScope{{
			root:        t.root.Path,
			paths:       checkPaths,
			actionPaths: checkPaths,
		}},
		capabilities: preCommitCheckCapabilities{
			allowAnalyze:     true,
			allowCodeActions: true,
			allowRunConfig:   true,
		},
		valid:     valid,
		onProceed: proceed,
	})
	if !started {
		proceed(a)
	}
}

func (a *App) executeVcsCommit(p *project, t vcsTarget, paths []string, message string) {
	a.runVcsOperation(p, t, core.VcsCheckin, map[string]any{"paths": paths, "message": message}, func(a *App, decoded json.RawMessage) string {
		var reply core.VcsCheckinReply
		_ = json.Unmarshal(decoded, &reply)
		t.view.message.SetText("")
		for _, committed := range paths {
			delete(t.state.include, committed)
		}
		if reply.Revision != nil {
			return i18n.SharedFormat(a.language(), "native.committedRevisionArg1", map[string]string{"arg1": reply.Revision.Label()})
		}
		return i18n.Shared(a.language(), "native.committed2")
	})
}

// commitVcsAnyway sends the provider check-in held back by pre-commit checks.
func (a *App) commitVcsAnyway(p *project, t vcsTarget) {
	a.proceedPreCommitChecks(&t.view.preCommitCheckState, t.view.isBusy(), func() {
		a.performed("vcs.commitChecks.commitAnyway", surfaceButton)
	})
}

// cancelVcsCommitChecks closes the provider pre-commit checks dialog without committing.
func (a *App) cancelVcsCommitChecks(v *vcsView) {
	a.cancelPreCommitChecks(&v.preCommitCheckState)
}

// rollbackVcs discards the local edits of paths, which the user confirmed.
func (a *App) rollbackVcs(p *project, t vcsTarget, paths []string) {
	a.runVcsChange(p, t, "vcs.rollback", core.VcsRollback, map[string]any{"paths": paths}, func(*App, json.RawMessage) string { return "" })
}

// updateVcs brings the working copy to the repository's latest revision.
func (a *App) updateVcs(p *project, t vcsTarget) {
	a.runVcsChange(p, t, "vcs.update", core.VcsUpdate, struct{}{}, func(a *App, decoded json.RawMessage) string {
		var reply core.VcsUpdateReply
		_ = json.Unmarshal(decoded, &reply)
		if reply.Revision != nil {
			return i18n.SharedFormat(a.language(), "native.updatedToRevisionArg1", map[string]string{"arg1": reply.Revision.Label()})
		}
		return i18n.Shared(a.language(), "native.updated2")
	})
}

// resolveVcs marks the conflicts of paths resolved.
func (a *App) resolveVcs(p *project, t vcsTarget, paths []string) {
	a.runVcsChange(p, t, "vcs.resolve", core.VcsResolve, map[string]any{"paths": paths}, func(*App, json.RawMessage) string { return "" })
}

// cleanupVcs finishes or undoes the interrupted actions that left the working copy locked.
func (a *App) cleanupVcs(p *project, t vcsTarget) {
	a.runVcsChange(p, t, "vcs.cleanup", core.VcsCleanup, struct{}{}, func(a *App, _ json.RawMessage) string {
		return i18n.Shared(a.language(), "native.theWorkingCopyWasCleanedUp")
	})
}

// vcsPaths are the paths an operation on change names: its path, and the old path of a move.
func vcsPaths(change *core.VcsChange) []string {
	paths := []string{change.Path}
	if change.Status != "copied" && change.OldPath != nil && *change.OldPath != change.Path {
		paths = append(paths, *change.OldPath)
	}
	return paths
}

// vcsStatusLetter is the letter that stands for a status in the list and in a Diff tab.
func vcsStatusLetter(status string) string {
	switch status {
	case "modified":
		return "M"
	case "added", "copied":
		return "A"
	case "deleted":
		return "D"
	case "missing":
		return "!"
	case "renamed", "replaced":
		return "R"
	case "typeChanged":
		return "T"
	case "unversioned":
		return "?"
	case "ignored":
		return "I"
	case "conflicted":
		return "C"
	case "switched":
		return "S"
	}
	return "M"
}

// showVcsDiff opens a Diff tab of change: its base revision, which the provider reads, against
// the file in the working copy. Core compares the two; the tab is read-only.
func (a *App) showVcsDiff(p *project, t vcsTarget, change core.VcsChange) {
	a.performed("vcs.showDiff", surfaceButton)
	a.openVcsDiffTab(p, t, change, 0)
}

// openVcsWorkingDiff opens the base-vs-working-copy diff for relPath and optionally scrolls to
// one-based revealLine.
func (a *App) openVcsWorkingDiff(p *project, t vcsTarget, relPath string, revealLine int, surface actionSurface) {
	change := core.VcsChange{Path: relPath, Status: "modified"}
	if existing := t.state.change(relPath); existing != nil {
		change = *existing
	}
	a.performed("vcs.annotate.showDiff", surface)
	a.openVcsDiffTab(p, t, change, revealLine)
}

func (a *App) openVcsDiffTab(p *project, t vcsTarget, change core.VcsChange, revealLine int) {
	coreKernel := a.kernel
	kernel, ok := coreKernel.(vcsKernel)
	if !ok {
		return
	}
	call := p.vcs.call(t.window, t.root, core.VcsBaseContent, map[string]any{"path": change.Path}, vcsReadTimeout)
	sessions := p.vcsRuntime()
	a.background(p, vcsReadTimeout, func(ctx context.Context) func(*App) {
		file, capabilities, err := a.readVcsDiff(ctx, coreKernel, p, sessions, kernel, call, change)
		return func(a *App) {
			if !p.stillShows(t) {
				return
			}
			if capabilities != nil {
				t.view.capabilities = capabilities
			}
			if err != nil {
				a.operationFailed("vcs_diff", documentLogError(err))
				a.notifyError(a.vcsFailureText(err))
				return
			}
			language := a.language()
			diff := core.GitChange{Path: change.Path, Status: file.Status, Worktree: true}
			if change.OldPath != nil {
				diff.OriginalPath = *change.OldPath
			}
			saved := &savedSource{
				before: i18n.Shared(language, "native.baseRevision"),
				after:  i18n.Shared(language, "native.workingCopy"),
				files:  []core.GitDiffFile{file},
			}
			tab := a.showDiff(p, t.root.Path, vcsDiffKey(t.window), diff, []core.GitChange{diff}, diffOrigin{saved: saved})
			if revealLine > 0 {
				a.revealDiffLine(tab, revealLine)
			}
		}
	})
}

// readVcsDiff reads the base of change and its file in the working copy and has Core compare
// them. A file that is binary on either side is a binary diff without lines.
func (a *App) readVcsDiff(ctx context.Context, coreKernel Kernel, p *project, sessions *vcsRuntime, kernel vcsKernel, call vcsCall, change core.VcsChange) (core.GitDiffFile, map[string]int, error) {
	decoded, capabilities, err := a.runVcs(ctx, coreKernel, p, sessions, call)
	if err != nil {
		return core.GitDiffFile{}, capabilities, err
	}
	var base core.VcsBaseContentReply
	if err := json.Unmarshal(decoded, &base); err != nil {
		return core.GitDiffFile{}, capabilities, err
	}
	var current []byte
	if change.Status != "deleted" && change.Status != "missing" {
		file := filepath.Join(call.root, filepath.FromSlash(change.Path))
		if p.remote == nil {
			current, err = os.ReadFile(file)
		} else {
			binding := p.remote.binding
			host, ok := remoteplaceholder.HostPath(binding.LocalRoot(), binding.RemoteRoot(), file)
			if !ok {
				return core.GitDiffFile{}, capabilities, errRemoteOutsideFolder
			}
			session := sessions.connection.SessionID()
			if session == "" {
				return core.GitDiffFile{}, capabilities, errRemoteDisconnected
			}
			current, _, err = a.remoteDocuments(p).readHost(ctx, session, host, remoteDocumentReadLimit)
			if !sessions.connection.IsCurrent() {
				return core.GitDiffFile{}, capabilities, errRemoteDisconnected
			}
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return core.GitDiffFile{}, capabilities, err
		}
	}
	file := core.GitDiffFile{Path: change.Path, Status: vcsStatusLetter(change.Status), Lines: []core.GitDiffLine{}, Rows: []core.GitDiffRow{}}
	if change.OldPath != nil {
		file.OriginalPath = *change.OldPath
	}
	if base.Binary || !utf8.Valid(current) || bytes.IndexByte(current, 0) >= 0 {
		file.IsBinary = true
		return file, capabilities, nil
	}
	before := ""
	if base.Content != nil {
		before = *base.Content
	}
	compared, err := kernel.CompareTexts(ctx, before, string(current))
	if err != nil {
		return core.GitDiffFile{}, capabilities, err
	}
	file.Lines, file.Rows, file.Additions, file.Deletions = compared.Lines, compared.Rows, compared.Additions, compared.Deletions
	return file, capabilities, nil
}
