package workbench

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
)

const (
	preCommitActionTimeout = 10 * time.Second
	featureFormatting      = "formatting"
)

type preCommitActionTarget struct {
	docID       int
	path        string
	displayName string
	root        string
	relPath     string
	reStageGit  bool
	steps       []commitActionKind
}

// preCommitAutomationRun executes automated pre-commit phases sequentially on the window thread
// and offloads edit application, disk save, Git staging, and background checks:
//  1. LSP actions (optimize imports -> cleanup -> reformat) on clean open files, then save & re-stage
//  2. Selected run configuration execution
//  3. Background commit checkers (message, TODO, code analysis)
type preCommitAutomationRun struct {
	app                *App
	project            *project
	state              *preCommitCheckState
	gen                uint64
	req                preCommitCheckRequest
	checkCtx           preCommitCheckContext
	enabledCheckers    []preCommitChecker
	targets            []preCommitActionTarget
	runTestsEnabled    bool
	targetIndex        int
	stepIndex          int
	waitingSyncDocID   int
	activePending      *semanticPending
	stepTimer          *time.Timer
	activeRun          *buildOperation
	actions            []commitActionFailure
	run                *commitRunFailure
	modifiedDocIDs     map[int]bool
	modifiedDocs       []*document
	modifiedDocTargets map[int]preCommitActionTarget
	modifiedBlocking   bool
	done               bool
}

func serverOffersPreCommitCodeAction(server *pluginServer, kind string) bool {
	if server == nil || !server.features[featureCodeActions] {
		return false
	}
	return server.features["codeAction."+kind] || server.features["codeAction.source"]
}

func (a *App) collectPreCommitActionTargets(p *project, scopes []preCommitCheckScope, caps preCommitCheckCapabilities) []preCommitActionTarget {
	if !caps.allowCodeActions || a.plugins == nil || p == nil {
		return nil
	}
	s := a.settings
	if !s.CommitOptimizeImports && !s.CommitCleanupCode && !s.CommitReformatCode {
		return nil
	}
	openByPath := make(map[string]*document, len(p.docs.list)*2)
	for _, d := range p.docs.list {
		if d == nil || d.virtual || d.large || d.view.ReadOnly() || d.caretView().IsComposing() ||
			d.dirty() || d.saving || d.conflicted || d.recoveredConflict {
			continue
		}
		clean := filepath.Clean(d.path)
		openByPath[clean] = d
		if resolved, err := filepath.EvalSymlinks(clean); err == nil && resolved != clean {
			openByPath[resolved] = d
		}
	}
	if len(openByPath) == 0 {
		return nil
	}
	var targets []preCommitActionTarget
	seen := map[int]bool{}
	for _, scope := range scopes {
		for _, rel := range scope.actionPaths {
			abs := filepath.Clean(filepath.Join(scope.root, filepath.FromSlash(rel)))
			d := openByPath[abs]
			if d == nil {
				if resolved, err := filepath.EvalSymlinks(abs); err == nil {
					d = openByPath[resolved]
				}
			}
			if d == nil || seen[d.id] {
				continue
			}
			server, ok := a.semanticServer(d)
			if !ok || !server.isReady() {
				continue
			}
			var steps []commitActionKind
			if s.CommitOptimizeImports && serverOffersPreCommitCodeAction(server, "source.organizeImports") {
				steps = append(steps, commitActionOptimizeImports)
			}
			if s.CommitCleanupCode && serverOffersPreCommitCodeAction(server, "source.fixAll") {
				steps = append(steps, commitActionCleanup)
			}
			if s.CommitReformatCode && server.features[featureFormatting] {
				steps = append(steps, commitActionReformat)
			}
			if len(steps) == 0 {
				continue
			}
			seen[d.id] = true
			name := rel
			if scope.label != "" {
				name = scope.label + "/" + rel
			}
			targets = append(targets, preCommitActionTarget{
				docID:       d.id,
				path:        d.path,
				displayName: name,
				root:        scope.root,
				relPath:     rel,
				reStageGit:  scope.reStageGit,
				steps:       steps,
			})
		}
	}
	return targets
}

func (a *App) startPreCommitAutomation(
	p *project,
	state *preCommitCheckState,
	gen uint64,
	req preCommitCheckRequest,
	checkCtx preCommitCheckContext,
	enabledCheckers []preCommitChecker,
	targets []preCommitActionTarget,
	runTestsEnabled bool,
) {
	run := &preCommitAutomationRun{
		app:             a,
		project:         p,
		state:           state,
		gen:             gen,
		req:             req,
		checkCtx:        checkCtx,
		enabledCheckers: enabledCheckers,
		targets:         targets,
		runTestsEnabled: runTestsEnabled,
	}
	if prev := a.preCommitAutomation; prev != nil {
		if prev.state != nil && prev.state != state {
			prev.state.reset()
		}
		prev.cancel(true)
	}
	a.preCommitAutomation = run
	state.cancelActive = func() {
		run.cancel(true)
	}
	run.advanceActionStep()
}

func (r *preCommitAutomationRun) isActive() bool {
	if r == nil || r.done {
		return false
	}
	if r.app.preCommitAutomation != r || r.app.project != r.project || r.state.checkGen != r.gen {
		return false
	}
	if r.req.valid != nil && !r.req.valid() {
		if r.state != nil && r.state.checkGen == r.gen {
			r.state.reset()
		} else {
			r.cancel(true)
		}
		return false
	}
	return true
}

func (r *preCommitAutomationRun) stopStepTimer() {
	if r.stepTimer != nil {
		r.stepTimer.Stop()
		r.stepTimer = nil
	}
}

func (r *preCommitAutomationRun) stepTimeout() time.Duration {
	if r.app.preCommitStepTimeout > 0 {
		return r.app.preCommitStepTimeout
	}
	return preCommitActionTimeout
}

func (r *preCommitAutomationRun) armStepTimer(onTimeout func()) {
	r.stopStepTimer()
	r.stepTimer = time.AfterFunc(r.stepTimeout(), func() {
		r.app.post(func(*App) {
			if r.isActive() {
				onTimeout()
			}
		})
	})
}

func (r *preCommitAutomationRun) cancel(invokeCallback bool) {
	if r == nil || r.done {
		return
	}
	r.done = true
	r.stopStepTimer()
	r.waitingSyncDocID = 0
	if r.app.preCommitAutomation == r {
		r.app.preCommitAutomation = nil
	}
	if r.activePending != nil {
		pending := r.activePending
		r.activePending = nil
		pending.onPreCommit = nil
		r.app.cancelSemantic(pending)
	}
	if r.activeRun != nil {
		op := r.activeRun
		r.activeRun = nil
		op.onComplete = nil
		r.app.stopOperation(r.project, op)
	}
	if invokeCallback {
		if r.req.onFinish != nil {
			r.req.onFinish(r.app)
		}
		if r.req.onCancel != nil {
			r.req.onCancel(r.app)
		}
	}
}

func (r *preCommitAutomationRun) stepBlocking(kind commitActionKind) bool {
	s := r.app.settings
	switch kind {
	case commitActionOptimizeImports:
		return s.CommitBlockOptimizeImports
	case commitActionCleanup:
		return s.CommitBlockCleanup
	case commitActionReformat:
		return s.CommitBlockReformat
	default:
		return r.modifiedBlocking
	}
}

func (r *preCommitAutomationRun) recordActionFailure(target preCommitActionTarget, kind commitActionKind, reasonKind commitActionReason, reason string) {
	r.actions = append(r.actions, commitActionFailure{
		kind:       kind,
		path:       target.path,
		name:       target.displayName,
		reasonKind: reasonKind,
		reason:     reason,
		blocking:   r.stepBlocking(kind),
	})
}

func (r *preCommitAutomationRun) abortCurrentActionStep(reasonKind commitActionReason) {
	r.stopStepTimer()
	r.waitingSyncDocID = 0
	if r.activePending != nil {
		pending := r.activePending
		r.activePending = nil
		pending.onPreCommit = nil
		r.app.cancelSemantic(pending)
	}
	if r.targetIndex < len(r.targets) && r.stepIndex < len(r.targets[r.targetIndex].steps) {
		target := r.targets[r.targetIndex]
		step := target.steps[r.stepIndex]
		r.recordActionFailure(target, step, reasonKind, "")
	}
	r.stepIndex++
	r.advanceActionStep()
}

func (r *preCommitAutomationRun) advanceActionStep() {
	if !r.isActive() {
		return
	}
	for r.targetIndex < len(r.targets) {
		target := r.targets[r.targetIndex]
		if r.stepIndex >= len(target.steps) {
			r.targetIndex++
			r.stepIndex = 0
			continue
		}
		step := target.steps[r.stepIndex]
		d := r.project.docs.find(target.docID)
		if d == nil || d.view.ReadOnly() || d.caretView().IsComposing() {
			r.recordActionFailure(target, step, actionReasonStale, "")
			r.stepIndex++
			continue
		}
		server, ok := r.app.semanticServer(d)
		if !ok || !server.isReady() {
			r.recordActionFailure(target, step, actionReasonCancelled, "")
			r.stepIndex++
			continue
		}
		if !r.app.semanticDocumentReady(d) {
			r.waitingSyncDocID = d.id
			r.armStepTimer(func() {
				if r.waitingSyncDocID != d.id {
					return
				}
				r.waitingSyncDocID = 0
				r.app.backgroundFailed(r.req.logOperation, r.project.logError(context.DeadlineExceeded))
				r.recordActionFailure(target, step, actionReasonTimedOut, "")
				r.stepIndex++
				r.advanceActionStep()
			})
			r.app.startDocumentSync(r.project, d)
			if !d.sync.running && !r.app.semanticDocumentReady(d) {
				r.stopStepTimer()
				r.waitingSyncDocID = 0
				r.recordActionFailure(target, step, actionReasonCancelled, "")
				r.stepIndex++
				continue
			}
			return
		}
		r.submitActionStep(target, step, d, server)
		return
	}
	r.finishActionsPhase()
}

func fullDocumentRange(d *document) core.PluginDocumentRange {
	snap := d.view.TextSnapshot()
	lines := snap.LineCount()
	if lines <= 0 {
		return core.PluginDocumentRange{}
	}
	lastLine := lines - 1
	start, end := snap.LineStart(lastLine), snap.LineEnd(lastLine)
	units := 0
	snap.Chunks(start, end, func(chunk string) bool {
		for _, r := range chunk {
			if r > 0xffff {
				units += 2
			} else {
				units++
			}
		}
		return true
	})
	return core.PluginDocumentRange{
		Start: core.PluginDocumentPosition{Line: 0, UTF16Column: 0},
		End:   core.PluginDocumentPosition{Line: lastLine, UTF16Column: units},
	}
}

func preCommitCodeActionLSPKind(step commitActionKind) string {
	switch step {
	case commitActionOptimizeImports:
		return "source.organizeImports"
	case commitActionCleanup:
		return "source.fixAll"
	default:
		return ""
	}
}

func preCommitFailureReason(server *pluginServer) commitActionReason {
	if server == nil || !server.isReady() {
		return actionReasonCancelled
	}
	return actionReasonFailed
}

func decodeBackendErrorMessage(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var payload struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &payload) == nil && payload.Message != "" {
		return payload.Message
	}
	return ""
}

func pickPreCommitCodeAction(actions []core.PluginSemanticCodeAction, wantKind string) (core.PluginSemanticCodeAction, bool) {
	var first *core.PluginSemanticCodeAction
	for i := range actions {
		a := &actions[i]
		if a.Kind != nil {
			k := *a.Kind
			if k != wantKind && !strings.HasPrefix(k, wantKind+".") {
				continue
			}
		}
		if a.IsPreferred {
			return *a, true
		}
		if first == nil {
			first = a
		}
	}
	if first != nil {
		return *first, true
	}
	return core.PluginSemanticCodeAction{}, false
}

func editsForDocumentPath(edit *core.PluginSemanticWorkspaceEdit, docPath string) []core.PluginTextEdit {
	if edit == nil || len(edit.Changes) == 0 {
		return nil
	}
	cleanDoc := filepath.Clean(docPath)
	if edits, ok := edit.Changes[docPath]; ok {
		return edits
	}
	if edits, ok := edit.Changes[cleanDoc]; ok {
		return edits
	}
	resolvedDoc, err := filepath.EvalSymlinks(cleanDoc)
	for path, edits := range edit.Changes {
		cleanPath := filepath.Clean(path)
		if cleanPath == cleanDoc {
			return edits
		}
		if err == nil {
			if resolvedPath, rErr := filepath.EvalSymlinks(cleanPath); rErr == nil && resolvedPath == resolvedDoc {
				return edits
			}
		}
	}
	return nil
}

func (r *preCommitAutomationRun) submitActionStep(target preCommitActionTarget, step commitActionKind, d *document, server *pluginServer) {
	var kind semanticKind
	var request core.PluginSemanticRequest
	lspKind := preCommitCodeActionLSPKind(step)
	if lspKind != "" {
		kind = pluginSemanticPreCommitCodeActions
		fullRange := fullDocumentRange(d)
		rawCtx, _ := json.Marshal(map[string]any{"triggerKind": 1, "only": []string{lspKind}})
		request = core.PluginSemanticRequest{
			Range:             &fullRange,
			Diagnostics:       r.app.diagnosticsOverlapping(server.session.PluginID, d.path, fullRange),
			CodeActionContext: rawCtx,
		}
	} else {
		kind = pluginSemanticPreCommitFormat
		request = core.PluginSemanticRequest{FormattingOptions: formattingOptions(d)}
	}
	pending := r.app.submitEditorRequest(kind, r.project, d, server, request)
	r.activePending = pending
	pending.onPreCommit = func(event core.BackendEvent, failed bool) {
		r.handleActionReply(target, step, lspKind, d, server, pending, event, failed)
	}
	r.armStepTimer(func() {
		if r.activePending != pending {
			return
		}
		r.activePending = nil
		pending.onPreCommit = nil
		r.app.cancelSemantic(pending)
		r.app.backgroundFailed(r.req.logOperation, r.project.logError(context.DeadlineExceeded))
		r.recordActionFailure(target, step, actionReasonTimedOut, "")
		r.stepIndex++
		r.advanceActionStep()
	})
}

func (r *preCommitAutomationRun) handleActionReply(
	target preCommitActionTarget,
	step commitActionKind,
	lspKind string,
	d *document,
	server *pluginServer,
	pending *semanticPending,
	event core.BackendEvent,
	failed bool,
) {
	if !r.isActive() || r.activePending != pending {
		return
	}
	r.stopStepTimer()
	r.activePending = nil
	if failed {
		reason := decodeBackendErrorMessage(event.Error)
		reasonKind := actionReasonNone
		if reason == "" {
			reasonKind = preCommitFailureReason(server)
		}
		r.recordActionFailure(target, step, reasonKind, reason)
		r.stepIndex++
		r.advanceActionStep()
		return
	}
	if lspKind == "" {
		edits, err := core.PluginSemanticTextEdits(event)
		if err != nil {
			r.app.backgroundFailed(r.req.logOperation, r.project.logError(err))
			r.recordActionFailure(target, step, actionReasonNone, err.Error())
			r.stepIndex++
			r.advanceActionStep()
			return
		}
		r.applyActionEdits(target, step, d, pending.revision, edits)
		return
	}
	actions, err := core.PluginSemanticCodeActions(event)
	if err != nil {
		r.app.backgroundFailed(r.req.logOperation, r.project.logError(err))
		r.recordActionFailure(target, step, actionReasonNone, err.Error())
		r.stepIndex++
		r.advanceActionStep()
		return
	}
	action, ok := pickPreCommitCodeAction(actions, lspKind)
	if !ok {
		r.stepIndex++
		r.advanceActionStep()
		return
	}
	if action.Edit == nil && action.Command == nil && len(action.Raw) > 0 && server.features[featureCodeActionResolve] {
		r.resolvePreCommitAction(target, step, d, server, pending.revision, action)
		return
	}
	edits := editsForDocumentPath(action.Edit, d.path)
	r.applyActionEdits(target, step, d, pending.revision, edits)
}

func (r *preCommitAutomationRun) resolvePreCommitAction(
	target preCommitActionTarget,
	step commitActionKind,
	d *document,
	server *pluginServer,
	revision int,
	action core.PluginSemanticCodeAction,
) {
	if r.project.docs.find(d.id) != d || d.view.Revision() != revision || !server.isReady() {
		r.recordActionFailure(target, step, actionReasonStale, "")
		r.stepIndex++
		r.advanceActionStep()
		return
	}
	pending := r.app.submitEditorRequest(pluginSemanticPreCommitResolveAction, r.project, d, server, core.PluginSemanticRequest{
		CodeAction: action.Raw,
	})
	r.activePending = pending
	pending.onPreCommit = func(event core.BackendEvent, failed bool) {
		if !r.isActive() || r.activePending != pending {
			return
		}
		r.stopStepTimer()
		r.activePending = nil
		if failed {
			reason := decodeBackendErrorMessage(event.Error)
			reasonKind := actionReasonNone
			if reason == "" {
				reasonKind = preCommitFailureReason(server)
			}
			r.recordActionFailure(target, step, reasonKind, reason)
			r.stepIndex++
			r.advanceActionStep()
			return
		}
		resolved, err := core.PluginSemanticResolvedCodeAction(event)
		if err != nil || resolved == nil {
			reason := ""
			reasonKind := actionReasonCodeActionFailed
			if err != nil {
				r.app.backgroundFailed(r.req.logOperation, r.project.logError(err))
				reason = err.Error()
				reasonKind = actionReasonNone
			}
			r.recordActionFailure(target, step, reasonKind, reason)
			r.stepIndex++
			r.advanceActionStep()
			return
		}
		edits := editsForDocumentPath(resolved.Edit, d.path)
		r.applyActionEdits(target, step, d, pending.revision, edits)
	}
	r.armStepTimer(func() {
		if r.activePending != pending {
			return
		}
		r.activePending = nil
		pending.onPreCommit = nil
		r.app.cancelSemantic(pending)
		r.app.backgroundFailed(r.req.logOperation, r.project.logError(context.DeadlineExceeded))
		r.recordActionFailure(target, step, actionReasonTimedOut, "")
		r.stepIndex++
		r.advanceActionStep()
	})
}

func (r *preCommitAutomationRun) applyActionEdits(
	target preCommitActionTarget,
	step commitActionKind,
	d *document,
	revision int,
	edits []core.PluginTextEdit,
) {
	if len(edits) == 0 {
		r.stepIndex++
		r.advanceActionStep()
		return
	}
	cur := r.project.docs.find(target.docID)
	if cur != d || cur.view.Revision() != revision || cur.view.ReadOnly() || cur.caretView().IsComposing() {
		r.recordActionFailure(target, step, actionReasonStale, "")
		r.stepIndex++
		r.advanceActionStep()
		return
	}
	snapshot := d.view.TextSnapshot()
	before := snapshot.String()
	line, column := d.caretView().CaretUTF16()
	caret, _ := d.view.ByteOffset(line, column)
	r.app.background(r.project, semanticApplyTimeout, func(ctx context.Context) func(*App) {
		applied, err := r.app.kernel.ApplyPluginTextEdits(ctx, before, edits)
		var changed bool
		var change editorview.TextChange
		if err == nil && applied != before {
			changed = true
			change = preparedTextChange(snapshot, applied, caret)
		}
		return func(a *App) {
			if !r.isActive() {
				return
			}
			doc := r.project.docs.find(target.docID)
			if err != nil {
				r.app.backgroundFailed(r.req.logOperation, r.project.logError(err))
				r.recordActionFailure(target, step, actionReasonNone, err.Error())
				r.stepIndex++
				r.advanceActionStep()
				return
			}
			if doc != d || doc.view.Revision() != revision || doc.view.ReadOnly() || doc.caretView().IsComposing() {
				r.recordActionFailure(target, step, actionReasonStale, "")
				r.stepIndex++
				r.advanceActionStep()
				return
			}
			if changed {
				doc.caretView().ApplyTextChange(change)
				r.markModified(target, step, doc)
			}
			r.stepIndex++
			r.advanceActionStep()
		}
	})
}

func (r *preCommitAutomationRun) markModified(target preCommitActionTarget, step commitActionKind, doc *document) {
	if r.modifiedDocIDs == nil {
		r.modifiedDocIDs = map[int]bool{}
	}
	if !r.modifiedDocIDs[doc.id] {
		r.modifiedDocIDs[doc.id] = true
		r.modifiedDocs = append(r.modifiedDocs, doc)
	}
	if target.reStageGit {
		if r.modifiedDocTargets == nil {
			r.modifiedDocTargets = map[int]preCommitActionTarget{}
		}
		r.modifiedDocTargets[doc.id] = target
	}
	if r.stepBlocking(step) {
		r.modifiedBlocking = true
	}
}

func (r *preCommitAutomationRun) finishActionsPhase() {
	if !r.isActive() {
		return
	}
	if len(r.modifiedDocs) == 0 {
		r.startRunPhase()
		return
	}
	docs := append([]*document(nil), r.modifiedDocs...)
	r.app.saveDocumentsThenOrAbort(r.project, docs, func() {
		if !r.isActive() {
			return
		}
		r.restageSavedFiles(false)
	}, func() {
		if !r.isActive() {
			return
		}
		failedDoc := docs[len(docs)-1]
		for _, candidate := range docs {
			if candidate.dirty() || candidate.recoveredConflict {
				failedDoc = candidate
				break
			}
		}
		name := failedDoc.name
		for _, t := range r.targets {
			if t.docID == failedDoc.id {
				name = t.displayName
				break
			}
		}
		r.actions = append(r.actions, commitActionFailure{
			kind:       commitActionSave,
			path:       failedDoc.path,
			name:       name,
			reasonKind: actionReasonStale,
			blocking:   r.modifiedBlocking,
		})
		r.restageSavedFiles(true)
	})
}

func (r *preCommitAutomationRun) restageSavedFiles(onlyCleanDocs bool) {
	if len(r.modifiedDocTargets) == 0 {
		r.startRunPhase()
		return
	}
	restage := map[string][]string{}
	seenByRoot := map[string]map[string]bool{}
	for _, doc := range r.modifiedDocs {
		target, ok := r.modifiedDocTargets[doc.id]
		if !ok {
			continue
		}
		if onlyCleanDocs {
			cur := r.project.docs.find(doc.id)
			if cur != doc || cur.dirty() || cur.saving || cur.conflicted || cur.recoveredConflict {
				continue
			}
		}
		seen := seenByRoot[target.root]
		if seen == nil {
			seen = map[string]bool{}
			seenByRoot[target.root] = seen
		}
		if !seen[target.relPath] {
			seen[target.relPath] = true
			restage[target.root] = append(restage[target.root], target.relPath)
		}
	}
	if len(restage) == 0 {
		r.startRunPhase()
		return
	}
	roots := make([]string, 0, len(restage))
	for root := range restage {
		roots = append(roots, root)
	}
	sort.Strings(roots)
	kernel := r.app.kernel
	r.app.background(r.project, gitTimeout, func(ctx context.Context) func(*App) {
		var failedRoot string
		var failedErr error
		var stagedRoots []string
		for _, root := range roots {
			if err := kernel.GitStage(ctx, root, restage[root]); err != nil {
				failedRoot = root
				failedErr = err
				break
			}
			stagedRoots = append(stagedRoots, root)
		}
		return func(a *App) {
			if !r.isActive() {
				return
			}
			for _, root := range stagedRoots {
				a.checkoutWritten(r.project, root)
			}
			if failedErr != nil {
				a.backgroundFailed(r.req.logOperation, r.project.logError(failedErr))
				r.actions = append(r.actions, commitActionFailure{
					kind:     commitActionSave,
					name:     filepath.Base(failedRoot),
					reason:   failedErr.Error(),
					blocking: r.modifiedBlocking,
				})
			}
			r.startRunPhase()
		}
	})
}

func (r *preCommitAutomationRun) startRunPhase() {
	if !r.isActive() {
		return
	}
	if !r.runTestsEnabled {
		r.startCheckersPhase()
		return
	}
	configID := r.app.settings.CommitRunConfigID
	if configID == "" {
		r.run = &commitRunFailure{
			state:    "missing",
			blocking: r.app.settings.CommitBlockRunTests,
		}
		r.startCheckersPhase()
		return
	}
	cfg := r.project.runConfigs.configuration(configID)
	if cfg == nil || cfg.Unavailable() {
		name := configID
		if cfg != nil && cfg.Name != "" {
			name = cfg.Name
		}
		r.run = &commitRunFailure{
			configID:   configID,
			configName: name,
			state:      "unavailable",
			blocking:   r.app.settings.CommitBlockRunTests,
		}
		r.startCheckersPhase()
		return
	}
	cfgCopy := *cfg
	op, err := r.app.startRunConfiguration(r.project, cfgCopy.ID)
	if !r.isActive() {
		if err == nil && op != nil && r.project.build.owns(op) {
			r.app.stopOperation(r.project, op)
		}
		return
	}
	recordRunOutcome := func(state string, exitCode *int, summary string) {
		if state != "completed" {
			sessionID := ""
			if op != nil && op.session != nil {
				sessionID = op.session.id
			}
			r.run = &commitRunFailure{
				configID:   cfgCopy.ID,
				configName: cfgCopy.Name,
				state:      state,
				exitCode:   exitCode,
				reason:     summary,
				sessionID:  sessionID,
				blocking:   r.app.settings.CommitBlockRunTests,
			}
		}
		r.startCheckersPhase()
	}
	if err != nil {
		recordRunOutcome("failed", nil, err.Error())
		return
	}
	if !r.project.build.owns(op) || (op.session != nil && !op.session.running) {
		state := "failed"
		var exitCode *int
		var summary string
		if op.ide != nil && op.ide.State != "" {
			state = op.ide.State
			exitCode = op.ide.ExitCode
			summary = op.ide.failure
		} else if op.session != nil {
			switch op.session.outcome {
			case runSucceeded:
				state = "completed"
			case runStopped:
				state = "cancelled"
			}
		}
		if op.session != nil && op.session.summary != "" {
			summary = op.session.summary
		}
		recordRunOutcome(state, exitCode, summary)
		return
	}
	r.activeRun = op
	op.onComplete = func(a *App, p *project, state string, exitCode *int, summary string) {
		if !r.isActive() || r.activeRun != op {
			return
		}
		r.activeRun = nil
		recordRunOutcome(state, exitCode, summary)
	}
}

func (r *preCommitAutomationRun) startCheckersPhase() {
	if !r.isActive() {
		return
	}
	r.done = true
	r.stopStepTimer()
	r.waitingSyncDocID = 0
	if r.app.preCommitAutomation == r {
		r.app.preCommitAutomation = nil
	}
	r.app.runBackgroundPreCommitCheckers(
		r.project,
		r.state,
		r.gen,
		r.req,
		r.checkCtx,
		r.enabledCheckers,
		r.actions,
		r.run,
	)
}

func (a *App) resumePreCommitSync(d *document) {
	r := a.preCommitAutomation
	if d == nil || !r.isActive() || r.waitingSyncDocID != d.id || !a.semanticDocumentReady(d) {
		return
	}
	r.stopStepTimer()
	r.waitingSyncDocID = 0
	r.advanceActionStep()
}

func (a *App) failPreCommitSync(d *document) {
	r := a.preCommitAutomation
	if d == nil || !r.isActive() || r.waitingSyncDocID != d.id {
		return
	}
	r.abortCurrentActionStep(actionReasonCancelled)
}

func (a *App) preCommitDocumentClosed(d *document) {
	r := a.preCommitAutomation
	if d == nil || !r.isActive() {
		return
	}
	if r.waitingSyncDocID == d.id || (r.activePending != nil && r.activePending.documentID == d.id) {
		r.abortCurrentActionStep(actionReasonStale)
	}
}

func (a *App) preCommitServerReleased(pluginID string) {
	r := a.preCommitAutomation
	if !r.isActive() {
		return
	}
	if pluginID == "" {
		if r.waitingSyncDocID != 0 || r.activePending != nil {
			r.stopStepTimer()
			r.waitingSyncDocID = 0
			if r.activePending != nil {
				pending := r.activePending
				r.activePending = nil
				pending.onPreCommit = nil
				a.cancelSemantic(pending)
			}
			if r.targetIndex < len(r.targets) && r.stepIndex < len(r.targets[r.targetIndex].steps) {
				target := r.targets[r.targetIndex]
				r.recordActionFailure(target, target.steps[r.stepIndex], actionReasonCancelled, "")
			}
			r.targetIndex = len(r.targets)
			r.stepIndex = 0
			r.finishActionsPhase()
		}
		return
	}
	if r.waitingSyncDocID != 0 {
		d := r.project.docs.find(r.waitingSyncDocID)
		if d != nil && d.sync.pluginID == pluginID {
			r.abortCurrentActionStep(actionReasonCancelled)
			return
		}
	}
	if r.activePending != nil && r.activePending.server != nil && r.activePending.server.session != nil && r.activePending.server.session.PluginID == pluginID {
		r.abortCurrentActionStep(actionReasonCancelled)
	}
}
