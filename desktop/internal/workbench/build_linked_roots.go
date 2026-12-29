package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/actionicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprefs"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// buildLinkAction describes a project-tree context action to link or unlink a build file's
// directory as an independent build-system instance.
type buildLinkAction struct {
	systemID    string
	displayName string
	root        string
	unlink      bool
}

type buildLinkEdit struct {
	systemID    string
	displayName string
	root        string
	action      string
}

type buildRootMove struct {
	from string
	to   string
}

type buildBatchLinkGroup struct {
	systemID    string
	displayName string
	roots       []string
	unlink      bool
}

type buildLinkedRootRow struct {
	systemID    string
	displayName string
	root        string
	local       bool
	team        bool
	missing     bool
}

func buildMarkerNameSet(systems []core.BuildSystemSummary) map[string]struct{} {
	if len(systems) == 0 {
		return nil
	}
	names := make(map[string]struct{}, len(systems))
	for _, sys := range systems {
		for _, marker := range sys.Markers {
			if marker != "" {
				names[marker] = struct{}{}
			}
		}
	}
	return names
}

// isLocallyLinked reports whether root is explicitly saved in this machine's linkedRoots
// preferences for systemID. Team-owned linkedRoots cannot be removed locally.
func (b *buildState) isLocallyLinked(systemID, root string) bool {
	if b == nil {
		return false
	}
	return slices.Contains(b.localLinkedRoots[systemID], normalizeBuildRoot(root))
}

// containsProjectAt reports whether an active instance of systemID already owns root, either
// as its instance root or as a loaded nested project/module inside an outer instance.
func (b *buildState) containsProjectAt(systemID, root string) bool {
	if b == nil {
		return false
	}
	target := normalizeBuildRoot(root)
	for i := range b.instances {
		instance := &b.instances[i]
		if instance.BuildSystemID != systemID {
			continue
		}
		if normalizeBuildRoot(instance.Root) == target {
			return true
		}
		if !instance.modelLoaded {
			continue
		}
		// Core normalizes every BuildProject.Path relative to the workspace root.
		for _, proj := range instance.Model.Projects {
			if normalizeBuildRoot(proj.Path) == target {
				return true
			}
		}
	}
	return false
}

// fileLinkActions returns the link/unlink context menu actions applicable to a workspace-relative
// file path based on the winning enabled build systems' declared marker files.
func (b *buildState) fileLinkActions(fileRelPath string) []buildLinkAction {
	if b == nil || !b.loaded || len(b.systems) == 0 {
		return nil
	}
	base := path.Base(fileRelPath)
	if base == "" || base == "." || base == "/" {
		return nil
	}
	dirRel := normalizeBuildRoot(path.Dir(fileRelPath))
	var actions []buildLinkAction
	for _, sys := range b.systems {
		if !slices.Contains(sys.Markers, base) {
			continue
		}
		name := sys.DisplayName
		if name == "" {
			name = sys.BuildSystemID
		}
		if b.isLocallyLinked(sys.BuildSystemID, dirRel) {
			actions = append(actions, buildLinkAction{
				systemID: sys.BuildSystemID, displayName: name, root: dirRel, unlink: true,
			})
			continue
		}
		if !b.containsProjectAt(sys.BuildSystemID, dirRel) {
			actions = append(actions, buildLinkAction{
				systemID: sys.BuildSystemID, displayName: name, root: dirRel,
			})
		}
	}
	return actions
}

// batchFileLinkActions aggregates link and unlink actions across marked file rows in build-system
// declaration order, deduplicating directories per build system.
func (b *buildState) batchFileLinkActions(nodes []*treeNode) (addGroups, unlinkGroups []buildBatchLinkGroup) {
	if b == nil || !b.loaded || len(b.systems) == 0 || len(nodes) == 0 {
		return nil, nil
	}
	type groupKey struct {
		systemID string
		unlink   bool
	}
	index := map[groupKey]int{}
	seen := map[string]bool{}
	var ordered []buildBatchLinkGroup
	for _, node := range nodes {
		if node == nil || node.dir {
			continue
		}
		for _, act := range b.fileLinkActions(node.path) {
			entryKey := act.systemID + ":" + act.root + ":" + strconv.FormatBool(act.unlink)
			if seen[entryKey] {
				continue
			}
			seen[entryKey] = true
			key := groupKey{systemID: act.systemID, unlink: act.unlink}
			idx, ok := index[key]
			if !ok {
				idx = len(ordered)
				index[key] = idx
				ordered = append(ordered, buildBatchLinkGroup{
					systemID:    act.systemID,
					displayName: act.displayName,
					unlink:      act.unlink,
				})
			}
			ordered[idx].roots = append(ordered[idx].roots, act.root)
		}
	}
	for _, group := range ordered {
		if group.unlink {
			unlinkGroups = append(unlinkGroups, group)
		} else {
			addGroups = append(addGroups, group)
		}
	}
	return addGroups, unlinkGroups
}

// appendBatchBuildLinkMenu adds batch link/unlink items for marked build marker files to the
// project tree batch context menu.
func (a *App) appendBatchBuildLinkMenu(p *project, menu *ui.MenuItems, nodes []*treeNode) {
	addGroups, unlinkGroups := p.build.batchFileLinkActions(nodes)
	if len(addGroups) == 0 && len(unlinkGroups) == 0 {
		return
	}
	lang := a.language()
	disabled := p.build.loading || p.build.optionSaving
	menu.Separator()
	for _, group := range addGroups {
		g := group
		label := i18n.SharedFormat(lang, "desktop.build.addProject", map[string]string{"name": g.displayName})
		if len(g.roots) > 1 {
			label = i18n.SharedFormat(lang, "desktop.build.addProjectsBatch", map[string]string{
				"count": strconv.Itoa(len(g.roots)),
				"name":  g.displayName,
			})
		}
		if menu.Item(label).Icon(a.actionIcon(actionicons.Add)).Disabled(disabled).Clicked() {
			ui.After(func() {
				a.performed("build.linkedRoots.addBatch", surfaceContextMenu)
				edits := make([]buildLinkEdit, 0, len(g.roots))
				for _, root := range g.roots {
					edits = append(edits, buildLinkEdit{
						systemID:    g.systemID,
						displayName: g.displayName,
						root:        root,
						action:      core.BuildLinkedRootsActionLink,
					})
				}
				a.applyBuildLinkedRootEdits(p, edits, nil)
			})
		}
	}
	for _, group := range unlinkGroups {
		g := group
		label := i18n.SharedFormat(lang, "desktop.build.unlinkProject", map[string]string{"name": g.displayName})
		if len(g.roots) > 1 {
			label = i18n.SharedFormat(lang, "desktop.build.unlinkProjectsBatch", map[string]string{
				"count": strconv.Itoa(len(g.roots)),
				"name":  g.displayName,
			})
		}
		if menu.Item(label).Disabled(disabled).Clicked() {
			ui.After(func() {
				a.performed("build.linkedRoots.unlinkBatch", surfaceContextMenu)
				edits := make([]buildLinkEdit, 0, len(g.roots))
				for _, root := range g.roots {
					edits = append(edits, buildLinkEdit{
						systemID:    g.systemID,
						displayName: g.displayName,
						root:        root,
						action:      core.BuildLinkedRootsActionUnlink,
					})
				}
				a.applyBuildLinkedRootEdits(p, edits, nil)
			})
		}
	}
}

func normalizeBuildRoot(root string) string {
	cleaned := path.Clean(root)
	if cleaned == "" || cleaned == "." || cleaned == "/" {
		return "."
	}
	return cleaned
}

// cleanRelativeSlash validates a host filepath.Rel result without touching the filesystem.
func cleanRelativeSlash(baseDir, filePath string) (string, bool) {
	if baseDir == "" || filePath == "" {
		return "", false
	}
	rel, err := filepath.Rel(baseDir, filePath)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	slash := path.Clean(filepath.ToSlash(rel))
	if slash == "" || slash == "." || slash == ".." || strings.HasPrefix(slash, "../") || strings.HasPrefix(slash, "/") {
		return "", false
	}
	return slash, true
}

// lexicalWorkspaceRelativeFile maps filePath into workspaceRoot using only lexical comparison and
// the cached canonicalRoot, so hot render paths never touch the filesystem.
func lexicalWorkspaceRelativeFile(workspaceRoot, canonicalRoot, filePath string) (string, bool) {
	if slash, ok := cleanRelativeSlash(workspaceRoot, filePath); ok {
		return slash, true
	}
	if canonicalRoot != "" && canonicalRoot != workspaceRoot {
		return cleanRelativeSlash(canonicalRoot, filePath)
	}
	return "", false
}

// workspaceRelativeFile converts an absolute host file path into a clean workspace-relative slash
// path, falling back to symlink resolution for one-shot user picks such as /var vs /private/var.
func workspaceRelativeFile(workspaceRoot, filePath string) (string, bool) {
	if slash, ok := cleanRelativeSlash(workspaceRoot, filePath); ok {
		return slash, true
	}
	realRoot, rerr := filepath.EvalSymlinks(workspaceRoot)
	realFile, ferr := filepath.EvalSymlinks(filePath)
	if rerr != nil || ferr != nil {
		return "", false
	}
	return cleanRelativeSlash(realRoot, realFile)
}

func (b *buildState) displayNameForSystem(systemID string) string {
	for _, sys := range b.systems {
		if sys.BuildSystemID == systemID && sys.DisplayName != "" {
			return sys.DisplayName
		}
	}
	return systemID
}

// enqueueBuildLocalWrite serializes machine-local build preference updates on the UI thread when
// another write is already in flight so back-to-back moves or saves are never dropped.
func (a *App) enqueueBuildLocalWrite(p *project, run func()) {
	if p == nil || run == nil {
		return
	}
	p.build.pendingLocalWrites = append(p.build.pendingLocalWrites, run)
}

func (a *App) finishBuildLocalWrite(p *project) {
	if p == nil {
		return
	}
	p.build.optionSaving = false
	if p.build.dispatchingLocalWrite || a.project != p {
		return
	}
	p.build.dispatchingLocalWrite = true
	defer func() { p.build.dispatchingLocalWrite = false }()
	for !p.build.optionSaving && len(p.build.pendingLocalWrites) > 0 && a.project == p {
		next := p.build.pendingLocalWrites[0]
		p.build.pendingLocalWrites = p.build.pendingLocalWrites[1:]
		next()
	}
}

// editBuildLinkedRoot adds or removes root under systemID in the project's machine-local Build
// preferences, saves atomically, and triggers build re-detection.
func (a *App) editBuildLinkedRoot(p *project, systemID, displayName, root, action string) {
	a.applyBuildLinkedRootEdits(p, []buildLinkEdit{{
		systemID:    systemID,
		displayName: displayName,
		root:        root,
		action:      action,
	}}, nil)
}

// applyBuildLinkedRootEdits validates and writes one or more linked-root edits atomically in a
// single machine-local document save, then triggers build re-detection.
func (a *App) applyBuildLinkedRootEdits(p *project, edits []buildLinkEdit, onDone func(err error)) {
	if p == nil || p.remote != nil || len(edits) == 0 {
		return
	}
	if p.build.optionSaving {
		queued := slices.Clone(edits)
		a.enqueueBuildLocalWrite(p, func() {
			a.applyBuildLinkedRootEdits(p, queued, onDone)
		})
		return
	}
	normalized := make([]buildLinkEdit, 0, len(edits))
	for _, edit := range edits {
		name := edit.displayName
		if name == "" {
			name = p.build.displayNameForSystem(edit.systemID)
		}
		normalized = append(normalized, buildLinkEdit{
			systemID:    edit.systemID,
			displayName: name,
			root:        normalizeBuildRoot(edit.root),
			action:      edit.action,
		})
	}
	p.build.optionSaving = true
	kernel, prefs, workspaceRoot := a.kernel, a.buildPrefsStore(), p.root
	a.background(p, buildRequestTimeout, func(ctx context.Context) func(*App) {
		var merged, localRoots, teamRoots map[string][]string
		failedName, failedAction := normalized[0].displayName, normalized[0].action
		err := buildprefs.UpdateLocal(ctx, prefs, workspaceRoot, func(ctx context.Context, docs buildprefs.Documents) (json.RawMessage, bool, error) {
			local := docs.Local
			for _, edit := range normalized {
				res, callErr := kernel.EditBuildLinkedRoots(ctx, core.BuildLinkedRootsEditRequest{
					Document:      docs.Team,
					Local:         local,
					BuildSystemID: edit.systemID,
					Root:          edit.root,
					Action:        edit.action,
				})
				if callErr != nil {
					failedName, failedAction = edit.displayName, edit.action
					return nil, false, callErr
				}
				local = res.Local
				merged = res.LinkedRoots
				localRoots = res.LocalLinkedRoots
				teamRoots = res.TeamLinkedRoots
			}
			return local, true, nil
		})
		return func(a *App) {
			if a.project != p {
				a.finishBuildLocalWrite(p)
				return
			}
			if err != nil {
				a.finishBuildLocalWrite(p)
				a.reportLinkedRootFailure(failedName, failedAction, err)
				if onDone != nil {
					onDone(err)
				}
				return
			}
			p.build.linkedRoots = merged
			p.build.localLinkedRoots = localRoots
			p.build.teamLinkedRoots = teamRoots
			firstLinked := ""
			for _, edit := range normalized {
				id := edit.systemID + ":" + edit.root
				if edit.action == core.BuildLinkedRootsActionLink {
					if firstLinked == "" {
						firstLinked = id
					}
				} else if p.build.pendingSelectID == id {
					p.build.pendingSelectID = ""
				}
			}
			if firstLinked != "" {
				p.build.pendingSelectID = firstLinked
				a.openToolWindow(itemBuild)
			}
			p.reloadBuildDependencies()
			a.requestBuildReload(p)
			if onDone != nil {
				onDone(nil)
			}
			a.finishBuildLocalWrite(p)
		}
	})
}

// relocateBuildLinkedRoots rewrites any machine-local linked roots at or under from to to after a
// folder rename or drag-move.
func (a *App) relocateBuildLinkedRoots(p *project, from, to string) {
	a.relocateBuildLinkedRootsBatch(p, []buildRootMove{{from: from, to: to}})
}

func hasLocalLinkedRootMatch(localLinkedRoots map[string][]string, from string) bool {
	prefix := from + "/"
	for _, roots := range localLinkedRoots {
		for _, root := range roots {
			norm := normalizeBuildRoot(root)
			if norm == from || strings.HasPrefix(norm, prefix) {
				return true
			}
		}
	}
	return false
}

// relocateBuildLinkedRootsBatch rewrites machine-local linked roots across a batch of moved
// folders using Core's build.relocateLinkedRoots command and reloads build detection once.
func (a *App) relocateBuildLinkedRootsBatch(p *project, moves []buildRootMove) {
	if p == nil || p.remote != nil || len(moves) == 0 {
		return
	}
	if p.build.optionSaving {
		queued := slices.Clone(moves)
		a.enqueueBuildLocalWrite(p, func() {
			a.relocateBuildLinkedRootsBatch(p, queued)
		})
		return
	}
	if len(p.build.localLinkedRoots) == 0 {
		return
	}
	applicable := make([]buildRootMove, 0, len(moves))
	for _, m := range moves {
		from := normalizeBuildRoot(m.from)
		to := normalizeBuildRoot(m.to)
		if from == "." || to == "." || from == to {
			continue
		}
		if hasLocalLinkedRootMatch(p.build.localLinkedRoots, from) {
			applicable = append(applicable, buildRootMove{from: from, to: to})
		}
	}
	if len(applicable) == 0 {
		return
	}
	p.build.optionSaving = true
	kernel, prefs, workspaceRoot := a.kernel, a.buildPrefsStore(), p.root
	a.background(p, buildRequestTimeout, func(ctx context.Context) func(*App) {
		changed := false
		var merged, localRoots, teamRoots map[string][]string
		relocateErr := buildprefs.UpdateLocal(ctx, prefs, workspaceRoot, func(ctx context.Context, docs buildprefs.Documents) (json.RawMessage, bool, error) {
			local := docs.Local
			for _, move := range applicable {
				res, err := kernel.RelocateBuildLinkedRoots(ctx, core.BuildLinkedRootsRelocateRequest{
					Document: docs.Team,
					Local:    local,
					From:     move.from,
					To:       move.to,
				})
				if err != nil {
					return nil, false, err
				}
				if res.Changed {
					changed = true
					local = res.Local
					merged = res.LinkedRoots
					localRoots = res.LocalLinkedRoots
					teamRoots = res.TeamLinkedRoots
				}
			}
			return local, changed, nil
		})
		return func(a *App) {
			if a.project != p {
				a.finishBuildLocalWrite(p)
				return
			}
			if relocateErr != nil {
				a.finishBuildLocalWrite(p)
				safeErr := documentLogError(relocateErr)
				a.operationFailed("build_relocate_linked_roots", safeErr)
				a.notifyError(i18n.SharedFormat(a.language(), "desktop.build.relocateLinkedRootsFailed", map[string]string{
					"reason": safeErr.Error(),
				}))
				return
			}
			if changed {
				p.build.linkedRoots = merged
				p.build.localLinkedRoots = localRoots
				p.build.teamLinkedRoots = teamRoots
				p.reloadBuildDependencies()
				a.requestBuildReload(p)
			}
			a.finishBuildLocalWrite(p)
		}
	})
}

// chooseBuildProjectToLink opens the system file picker so the user can choose one or more build
// marker files in the workspace to link in the Build tool window.
func (a *App) chooseBuildProjectToLink(p *project) {
	if p == nil || p.remote != nil || p.build.optionSaving || len(p.build.systems) == 0 {
		return
	}
	lang := a.language()
	options := app.OpenFileOptions{
		Title:         i18n.Shared(lang, "desktop.build.chooseBuildFileTitle"),
		AllowMultiple: true,
	}
	a.background(p, 0, func(context.Context) func(*App) {
		paths, err := app.OpenFiles(options)
		if errors.Is(err, app.ErrCanceled) || (err == nil && len(paths) == 0) {
			// log-exempt: 用户取消：关闭构建项目文件选择器或未选择文件。
			return nil
		}
		return func(a *App) {
			if err != nil {
				safeErr := documentLogError(err)
				a.operationFailed("build_link_picker", safeErr)
				a.notifyError(i18n.SharedFormat(a.language(), "desktop.build.pickerFailed", map[string]string{
					"reason": safeErr.Error(),
				}))
				return
			}
			if a.project != p || p.remote != nil {
				return
			}
			a.linkPickedBuildFiles(p, paths)
		}
	})
}

func (a *App) linkPickedBuildFiles(p *project, paths []string) {
	var edits []buildLinkEdit
	seen := map[string]bool{}
	outsideCount, alreadyLinkedCount, unrecognizedCount := 0, 0, 0
	for _, picked := range paths {
		rel, ok := workspaceRelativeFile(p.root, picked)
		if !ok {
			outsideCount++
			continue
		}
		base := path.Base(rel)
		dirRel := normalizeBuildRoot(path.Dir(rel))
		matchedMarker := false
		for _, sys := range p.build.systems {
			if !slices.Contains(sys.Markers, base) {
				continue
			}
			matchedMarker = true
			if p.build.isLocallyLinked(sys.BuildSystemID, dirRel) || p.build.containsProjectAt(sys.BuildSystemID, dirRel) {
				alreadyLinkedCount++
				continue
			}
			key := sys.BuildSystemID + ":" + dirRel
			if seen[key] {
				continue
			}
			seen[key] = true
			name := sys.DisplayName
			if name == "" {
				name = sys.BuildSystemID
			}
			edits = append(edits, buildLinkEdit{
				systemID:    sys.BuildSystemID,
				displayName: name,
				root:        dirRel,
				action:      core.BuildLinkedRootsActionLink,
			})
		}
		if !matchedMarker {
			unrecognizedCount++
		}
	}
	if len(edits) > 0 {
		a.applyBuildLinkedRootEdits(p, edits, nil)
		return
	}
	lang := a.language()
	switch {
	case alreadyLinkedCount > 0:
		a.operationRejected("build_link_picker", "already_linked")
		a.notify(i18n.Shared(lang, "desktop.build.alreadyLinked"))
	case unrecognizedCount > 0:
		a.operationRejected("build_link_picker", "unrecognized_build_file")
		a.notify(i18n.Shared(lang, "desktop.build.unrecognizedBuildFile"))
	case outsideCount > 0:
		a.operationRejected("build_link_picker", "outside_workspace")
		a.notify(i18n.Shared(lang, "desktop.build.outsideWorkspace"))
	}
}

func (a *App) buildLinkedRootRows(p *project) []buildLinkedRootRow {
	e := &p.build.options
	type rowKey struct {
		systemID string
		root     string
	}
	all := map[rowKey]buildLinkedRootRow{}
	addMap := func(src map[string][]string, markLocal, markTeam bool) {
		for systemID, roots := range src {
			name := p.build.displayNameForSystem(systemID)
			for _, raw := range roots {
				root := normalizeBuildRoot(raw)
				k := rowKey{systemID: systemID, root: root}
				row, ok := all[k]
				if !ok {
					row = buildLinkedRootRow{
						systemID:    systemID,
						displayName: name,
						root:        root,
						missing:     !a.hasDetectedInstanceAt(p, systemID, root),
					}
				}
				row.local = row.local || markLocal
				row.team = row.team || markTeam
				all[k] = row
			}
		}
	}
	addMap(e.teamLinkedRoots, false, true)
	addMap(e.localLinkedRoots, true, false)

	rows := make([]buildLinkedRootRow, 0, len(all))
	for _, row := range all {
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].displayName != rows[j].displayName {
			return rows[i].displayName < rows[j].displayName
		}
		if rows[i].systemID != rows[j].systemID {
			return rows[i].systemID < rows[j].systemID
		}
		return rows[i].root < rows[j].root
	})
	return rows
}

func (a *App) hasDetectedInstanceAt(p *project, systemID, root string) bool {
	if p == nil || !p.build.loaded || p.build.loading || p.build.failed != "" {
		return true
	}
	target := normalizeBuildRoot(root)
	for i := range p.build.instances {
		inst := &p.build.instances[i]
		if inst.BuildSystemID == systemID && normalizeBuildRoot(inst.Root) == target {
			return true
		}
	}
	return false
}

// buildLinkedRootsSection declares the Linked Projects section in the Build Options dialog,
// listing active and stale linked roots with their source and a local Unlink action.
func (a *App) buildLinkedRootsSection(p *project, ready bool) {
	if p == nil || p.remote != nil {
		return
	}
	e := &p.build.options
	if !e.ignored.loaded {
		return
	}
	rows := a.buildLinkedRootRows(p)
	if len(rows) == 0 {
		return
	}
	language := a.language()
	ui.Part("linked-roots")
	ui.Column().FillWidth().Gap(6).MarginTop(6).Children(func() {
		ui.Part("heading")
		ui.Row().FillWidth().Items(ui.Center).Gap(4).Children(func() {
			a.buildOptionsHeading(i18n.Shared(language, "desktop.build.linkedProjects"))
			ui.Part("help")
			ui.Button(i18n.Shared(language, "native.moreInformation")).Icon(icons.Info).IconOnly().Ghost().Size(18, 18).
				Tooltip(i18n.SharedFormat(language, "desktop.build.linkedProjectsHelp", map[string]string{"file": buildTeamOptionsFile})).TooltipOn(ui.TooltipRight)
		})
		for _, item := range rows {
			entry := item
			// One folder can be linked for several build systems: a row is the pair. A second Key
			// would replace the first rather than add to it.
			ui.Key(entry.systemID + "\x00" + entry.root)
			ui.Row().FillWidth().Items(ui.Center).Gap(8).PadSides(6, 8, 6, 8).Background(a.colors.Editor).Border(1, a.colors.Line).Radius(a.theme.Metrics.RadiusItem()).Children(func() {
				ui.Part("label")
				ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
					ui.Part("top")
					ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
						ui.Text(entry.displayName).FontSize(a.theme.Metrics.FontSizeS).Weight(gfx.WeightMedium).Color(a.colors.Text).Shrink(0)
						ui.Text(entry.root).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
					})
					ui.Part("meta")
					ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
						source := i18n.Shared(language, "desktop.build.linkedRootLocal")
						switch {
						case entry.team && entry.local:
							source = i18n.SharedFormat(language, "desktop.build.linkedRootTeamAndLocal", map[string]string{"file": buildTeamOptionsFile})
						case entry.team:
							source = i18n.SharedFormat(language, "desktop.build.linkedRootTeam", map[string]string{"file": buildTeamOptionsFile})
						}
						ui.Text(source).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
						if entry.missing {
							ui.Text(i18n.Shared(language, "desktop.build.linkedRootMissing")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Warning).Shrink(0)
						}
					})
				})
				if entry.local {
					ui.Part("unlink")
					if ui.Button(i18n.Shared(language, "desktop.build.unlinkAction")).Ghost().Small().Disabled(!ready || p.build.optionSaving).Clicked() {
						ui.After(func() {
							a.performed("build.linkedRoots.unlinkDialog", surfaceButton)
							session := e.session
							a.applyBuildLinkedRootEdits(p, []buildLinkEdit{{
								systemID:    entry.systemID,
								displayName: entry.displayName,
								root:        entry.root,
								action:      core.BuildLinkedRootsActionUnlink,
							}}, func(err error) {
								if err == nil && p.build.options.open && p.build.options.session == session {
									p.build.options.linkedRoots = p.build.linkedRoots
									p.build.options.localLinkedRoots = p.build.localLinkedRoots
									p.build.options.teamLinkedRoots = p.build.teamLinkedRoots
								}
							})
						})
					}
				}
			})
		}
	})
}

// buildLinkBanner renders an editor top banner when an open local build marker file belongs to an
// unlinked directory that is not already covered by an active instance or outer module.
func (a *App) buildLinkBanner(p *project, d *document) {
	if p == nil || p.remote != nil || p.safeMode() || !p.build.loaded || d == nil || d.virtual || d.path == "" {
		return
	}
	if _, isMarker := p.build.markerNames[d.name]; !isMarker {
		return
	}
	rel, ok := lexicalWorkspaceRelativeFile(p.root, p.build.canonicalRoot, d.path)
	if !ok || p.build.dismissedBannerPaths[rel] {
		return
	}
	actions := p.build.fileLinkActions(rel)
	var addable []buildLinkAction
	for _, act := range actions {
		if !act.unlink {
			addable = append(addable, act)
		}
	}
	if len(addable) == 0 {
		return
	}
	background, border, foreground := gfx.RGB24(0xEEF5FF), gfx.RGB24(0xC5DBFA), gfx.RGB24(0x000000)
	if a.colors.Dark {
		background, border, foreground = gfx.RGB24(0x1E2A3A), gfx.RGB24(0x2F4663), gfx.RGB24(0xD1D3D9)
	}
	language := a.language()
	message := i18n.SharedFormat(language, "desktop.build.unlinkedFileBannerMulti", map[string]string{"file": d.name})
	if len(addable) == 1 {
		message = i18n.SharedFormat(language, "desktop.build.unlinkedFileBanner", map[string]string{
			"file": d.name,
			"name": addable[0].displayName,
		})
	}
	ui.Part("buildLink")
	ui.Column().FillWidth().Shrink(0).Background(background).Children(func() {
		ui.Part("top")
		ui.Row().FillWidth().Height(1).Shrink(0).Background(border)
		ui.Row().FillWidth().Gap(conflictGap).PadX(conflictPadX).PadY(7).Items(ui.Center).Children(func() {
			ui.Icon(icons.Info).Size(15, 15).Shrink(0).Color(a.colors.Accent)
			ui.Paragraph(message, 2).FontSize(13).Color(foreground).Grow(1).Shrink(1)
			for _, act := range addable {
				target := act
				label := i18n.SharedFormat(language, "desktop.build.addProject", map[string]string{"name": target.displayName})
				ui.Key(target.systemID)
				if ui.Button(label).Link().Disabled(p.build.optionSaving).Clicked() {
					ui.After(func() {
						a.performed("build.linkedRoots.addBanner", surfaceButton)
						a.editBuildLinkedRoot(p, target.systemID, target.displayName, target.root, core.BuildLinkedRootsActionLink)
					})
				}
			}
			dismissLabel := i18n.Shared(language, "desktop.build.dismissBanner")
			ui.Part("dismiss")
			if ui.Button(dismissLabel).Icon(icons.X).IconOnly().Ghost().Size(18, 18).Tooltip(dismissLabel).Clicked() {
				ui.After(func() {
					a.performed("build.linkedRoots.dismissBanner", surfaceButton)
					if p.build.dismissedBannerPaths == nil {
						p.build.dismissedBannerPaths = map[string]bool{}
					}
					p.build.dismissedBannerPaths[rel] = true
				})
			}
		})
		ui.Part("bottom")
		ui.Row().FillWidth().Height(1).Shrink(0).Background(border)
	})
}

func (a *App) reportLinkedRootFailure(displayName, action string, err error) {
	safeErr := documentLogError(err)
	if action == core.BuildLinkedRootsActionUnlink {
		a.operationFailed("build_unlink_root", safeErr)
		a.notifyError(i18n.SharedFormat(a.language(), "desktop.build.unlinkFailed", map[string]string{
			"name":   displayName,
			"reason": safeErr.Error(),
		}))
		return
	}
	a.operationFailed("build_link_root", safeErr)
	a.notifyError(i18n.SharedFormat(a.language(), "desktop.build.linkFailed", map[string]string{
		"name":   displayName,
		"reason": safeErr.Error(),
	}))
}
