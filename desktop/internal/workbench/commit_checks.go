package workbench

import (
	"context"
	"errors"
	"path/filepath"
	"sort"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugindiag"
)

// This file keeps the host pre-commit check framework (commit message inspection, language server
// code analysis, and VCS-supplied optional checkers such as Git's staged TODO scan), as IDEA's
// Before Commit options do, along with Git's commit message history. Any VCS commit flow
// triggers runPreCommitChecks with its scopes and optional extra checkers; findings open a
// shared modal that commits anyway or returns to the message. What the UI shows is declared in
// commit_checks_view.go.

// commitMessageRules are the limits the message check holds a message to, IDEA's defaults.
var commitMessageRules = core.GitCommitMessageRules{SubjectLimit: 72, BodyLimit: 72, BlankLine: true}

// commitHistoryLimit is how many recent messages the history lists.
const commitHistoryLimit = 20

// commitChecksKernel is the part of a kernel that runs the checks before a commit and reads
// what a commit message can start from.
type commitChecksKernel interface {
	GitCommitChecks(ctx context.Context, request core.GitCommitChecksRequest) (core.GitCommitChecksResult, error)
	GitCommitMessageSources(ctx context.Context, root string, limit int) (core.GitCommitMessageSources, error)
}

// commitChecksKernel is the kernel's commit checks, and whether it has them.
func (a *App) commitChecksKernel() (commitChecksKernel, bool) {
	kernel, ok := a.kernel.(commitChecksKernel)
	return kernel, ok
}

// preCommitCheckScope describes one repository or working copy checked before a commit: root is
// its filesystem path, label names it when multiple roots are checked, paths are root-relative
// slash paths included in the commit, actionPaths are cleanly staged non-deleted files eligible
// for automated formatting/imports/cleanup, reStageGit triggers GitStage after saving modified
// files, and all asks Git TODO checks to scan every staged change when paths is empty.
type preCommitCheckScope struct {
	root        string
	label       string
	paths       []string
	actionPaths []string
	reStageGit  bool
	all         bool
}

// preCommitCheckCapabilities controls which built-in and VCS-specific options are shown and run.
type preCommitCheckCapabilities struct {
	allowTODO        bool
	allowAnalyze     bool
	allowCodeActions bool
	allowRunConfig   bool
}

// preCommitCheckState holds the options popover, async checking state, and open findings modal
// for a single commit surface (Git Commit / Worktrees Changes or a plugin VCS provider window).
type preCommitCheckState struct {
	checking     bool
	checkGen     uint64
	checks       *commitCheckReport
	optionsOpen  bool
	cancelActive func()
}

// reset clears any open pre-commit check modal and invalidates in-flight check completions.
func (s *preCommitCheckState) reset() {
	s.checkGen++
	s.checking = false
	s.checks = nil
	if cancel := s.cancelActive; cancel != nil {
		s.cancelActive = nil
		cancel()
	}
}

// preCommitCheckContext carries immutable inputs captured on the window thread for one run of
// pre-commit checkers.
type preCommitCheckContext struct {
	message        string
	scopes         []preCommitCheckScope
	capabilities   preCommitCheckCapabilities
	checkMessage   bool
	blockMessage   bool
	checkTODO      bool
	blockTODO      bool
	analyzeCode    bool
	blockAnalyze   bool
	diagnosticSets []*plugindiag.Set
	kernel         commitChecksKernel
}

// preCommitCheckContribution holds findings returned by a single preCommitChecker.
type preCommitCheckContribution struct {
	message          []core.GitCommitFinding
	messageErr       string
	messageBlocking  bool
	todos            []core.GitCommitFinding
	todoRoots        []string
	todoLabels       []string
	truncated        bool
	todoErr          string
	todoBlocking     bool
	problems         []commitProblemFile
	problemsErr      string
	problemsBlocking bool
}

// preCommitChecker is a host-provided or VCS-supplied check executed by runPreCommitChecks.
type preCommitChecker interface {
	enabled(preCommitCheckContext) bool
	run(context.Context, preCommitCheckContext) (preCommitCheckContribution, error)
}

type blockingPreCommitChecker interface {
	preCommitChecker
	isBlocking(preCommitCheckContext) bool
	recordError(*preCommitCheckContribution, string)
}

// preCommitCheckRequest configures a single execution of the host pre-commit check pipeline.
type preCommitCheckRequest struct {
	logOperation  string
	message       string
	defaultRoot   string
	scopes        []preCommitCheckScope
	capabilities  preCommitCheckCapabilities
	extraCheckers []preCommitChecker
	valid         func() bool
	onStart       func(*App)
	onFinish      func(*App)
	onProceed     func(*App)
	onCancel      func(*App)
}

type commitActionKind string

const (
	commitActionOptimizeImports commitActionKind = "optimizeImports"
	commitActionCleanup         commitActionKind = "cleanup"
	commitActionReformat        commitActionKind = "reformat"
	commitActionSave            commitActionKind = "save"
)

type commitActionReason uint8

const (
	actionReasonNone commitActionReason = iota
	actionReasonStale
	actionReasonCancelled
	actionReasonTimedOut
	actionReasonFailed
	actionReasonCodeActionFailed
)

// commitActionFailure records a failed automated code action, save, or re-stage step.
type commitActionFailure struct {
	kind       commitActionKind
	path       string
	name       string
	reasonKind commitActionReason
	reason     string
	blocking   bool
}

// commitRunFailure records a pre-commit run configuration execution that failed, was cancelled,
// or could not be started.
type commitRunFailure struct {
	configID   string
	configName string
	state      string // "missing", "unavailable", "failed", "cancelled"
	exitCode   *int
	reason     string
	sessionID  string
	blocking   bool
}

// commitCheckReport holds the combined pre-commit findings together with the continuation and
// cancellation callbacks supplied by the triggering VCS.
type commitCheckReport struct {
	message          []core.GitCommitFinding
	messageErr       string
	messageBlocking  bool
	todos            []core.GitCommitFinding
	todoRoots        []string
	todoLabels       []string
	truncated        bool
	todoErr          string
	todoBlocking     bool
	problems         []commitProblemFile
	problemsErr      string
	problemsBlocking bool
	actions          []commitActionFailure
	run              *commitRunFailure
	defaultRoot      string
	proceed          func(*App)
	onCancel         func(*App)
}

// commitProblemFile is a file being committed with language server problems: its path, how it is
// named relative to the repository or working copy, how many errors and warnings it has, and the
// first line (from 1) of the worst of them.
type commitProblemFile struct {
	path     string
	name     string
	errors   int
	warnings int
	line     int
}

// empty reports that the checks found nothing.
func (r *commitCheckReport) empty() bool {
	return len(r.message) == 0 && r.messageErr == "" &&
		len(r.todos) == 0 && r.todoErr == "" &&
		len(r.problems) == 0 && r.problemsErr == "" &&
		len(r.actions) == 0 && r.run == nil
}

func (r *commitCheckReport) actionsBlocking() bool {
	for _, action := range r.actions {
		if action.blocking {
			return true
		}
	}
	return false
}

func (r *commitCheckReport) runBlocking() bool {
	return r.run != nil && r.run.blocking
}

// blocked reports whether any blocking pre-commit check or automation step failed.
func (r *commitCheckReport) blocked() bool {
	return r.messageBlocking || r.todoBlocking || r.problemsBlocking || r.actionsBlocking() || r.runBlocking()
}

// merge appends one checker's findings into the report.
func (r *commitCheckReport) merge(c preCommitCheckContribution) {
	r.message = append(r.message, c.message...)
	if c.messageErr != "" {
		r.messageErr = c.messageErr
	}
	r.messageBlocking = r.messageBlocking || c.messageBlocking
	r.todos = append(r.todos, c.todos...)
	r.todoRoots = append(r.todoRoots, c.todoRoots...)
	r.todoLabels = append(r.todoLabels, c.todoLabels...)
	r.truncated = r.truncated || c.truncated
	if c.todoErr != "" {
		r.todoErr = c.todoErr
	}
	r.todoBlocking = r.todoBlocking || c.todoBlocking
	r.problems = append(r.problems, c.problems...)
	if c.problemsErr != "" {
		r.problemsErr = c.problemsErr
	}
	r.problemsBlocking = r.problemsBlocking || c.problemsBlocking
}

// commitHistory is the commit message history of a commit area: open while its popover is,
// and what was read from the repository at root.
type commitHistory struct {
	open     bool
	loading  bool
	loaded   bool
	err      error
	root     string
	template string
	recent   []string
	// prefilled says the template was put into the empty message once already.
	prefilled bool
}

// gitChangePreCommitActionEligible reports whether change is fully staged without unstaged
// working-tree edits, conflicts, or deletion, so automated pre-commit edits and re-staging never
// pull in unrelated unstaged changes.
func gitChangePreCommitActionEligible(ch core.GitChange) bool {
	return ch.Staged && !ch.Worktree && !ch.Conflicted && ch.UntrackedFileCount == 0 &&
		!strings.HasSuffix(ch.Path, "/") && !strings.Contains(ch.Status, "D")
}

func stagedPreCommitPaths(changes []core.GitChange) (paths, actionPaths []string) {
	for _, change := range changes {
		if !change.Staged {
			continue
		}
		paths = append(paths, change.Path)
		if gitChangePreCommitActionEligible(change) {
			actionPaths = append(actionPaths, change.Path)
		}
	}
	return paths, actionPaths
}

// commitCheckPaths are the paths, relative to the repository, of the staged files the commit of
// t takes when it is held to a ChangeList, actionPaths are the subset safe for automated edits,
// and all is whether it takes every staged file. The commit of a linked worktree takes every
// staged file of the worktree.
func (p *project) commitCheckPaths(t commitTarget) (paths, actionPaths []string, all bool) {
	if t.state != &p.commit {
		return nil, nil, true
	}
	paths, actionPaths = stagedPreCommitPaths(p.activeChanges())
	return paths, actionPaths, !p.lists.inUse()
}

// gitPreCommitScopes lists the repository checkouts whose staged changes belong to t's commit,
// preserving relative staged paths for language-server analysis and optional ChangeList scopes.
func (p *project) gitPreCommitScopes(t commitTarget) []preCommitCheckScope {
	if t.state != &p.commit {
		return []preCommitCheckScope{{root: t.root, all: true}}
	}
	if p.lists.inUse() {
		paths, actionPaths, all := p.commitCheckPaths(t)
		return []preCommitCheckScope{{
			root:        t.root,
			paths:       paths,
			actionPaths: actionPaths,
			reStageGit:  true,
			all:         all,
		}}
	}
	multi := len(p.nested.repos) > 0
	var scopes []preCommitCheckScope
	if p.git.isRepository() {
		paths, actionPaths := stagedPreCommitPaths(p.activeChanges())
		if !multi || len(paths) > 0 {
			label := ""
			if multi {
				label = p.repositoryName("")
			}
			scopes = append(scopes, preCommitCheckScope{
				root:        p.git.repositoryRoot(p.root),
				label:       label,
				paths:       paths,
				actionPaths: actionPaths,
				reStageGit:  true,
				all:         true,
			})
		}
	}
	for _, repo := range p.nested.repos {
		paths, actionPaths := stagedPreCommitPaths(repo.changes)
		if len(paths) > 0 {
			scopes = append(scopes, preCommitCheckScope{
				root:        repo.root,
				label:       p.repositoryName(repo.id),
				paths:       paths,
				actionPaths: actionPaths,
				reStageGit:  true,
				all:         true,
			})
		}
	}
	if len(scopes) == 0 {
		if p.git.isRepository() {
			scopes = append(scopes, preCommitCheckScope{root: t.root, reStageGit: true, all: true})
		} else if len(p.nested.repos) > 0 {
			scopes = append(scopes, preCommitCheckScope{
				root:       p.nested.repos[0].root,
				label:      p.repositoryName(p.nested.repos[0].id),
				reStageGit: true,
				all:        true,
			})
		}
	}
	return scopes
}

type commitMessageChecker struct{}

func (commitMessageChecker) enabled(c preCommitCheckContext) bool {
	return c.checkMessage && c.kernel != nil && len(c.scopes) > 0 && c.scopes[0].root != ""
}

func (commitMessageChecker) isBlocking(c preCommitCheckContext) bool { return c.blockMessage }

func (commitMessageChecker) recordError(out *preCommitCheckContribution, reason string) {
	out.messageErr = reason
	out.messageBlocking = true
}

func (commitMessageChecker) run(ctx context.Context, c preCommitCheckContext) (preCommitCheckContribution, error) {
	msg, rules := c.message, commitMessageRules
	res, err := c.kernel.GitCommitChecks(ctx, core.GitCommitChecksRequest{
		Root:    c.scopes[0].root,
		Message: &msg,
		Rules:   &rules,
	})
	if err != nil {
		return preCommitCheckContribution{}, err
	}
	var out preCommitCheckContribution
	for _, finding := range res.Findings {
		if finding.Kind != core.CommitFindingTODO {
			out.message = append(out.message, finding)
		}
	}
	out.messageBlocking = c.blockMessage && len(out.message) > 0
	return out, nil
}

type codeAnalysisCommitChecker struct{}

func (codeAnalysisCommitChecker) enabled(c preCommitCheckContext) bool {
	if !c.analyzeCode || !c.capabilities.allowAnalyze || len(c.diagnosticSets) == 0 {
		return false
	}
	for _, scope := range c.scopes {
		if len(scope.paths) > 0 {
			return true
		}
	}
	return false
}

func (codeAnalysisCommitChecker) isBlocking(c preCommitCheckContext) bool { return c.blockAnalyze }

func (codeAnalysisCommitChecker) recordError(out *preCommitCheckContribution, reason string) {
	out.problemsErr = reason
	out.problemsBlocking = true
}

func (codeAnalysisCommitChecker) run(_ context.Context, c preCommitCheckContext) (preCommitCheckContribution, error) {
	var out preCommitCheckContribution
	for _, scope := range c.scopes {
		problems := commitProblems(c.diagnosticSets, scope.root, scope.paths)
		if scope.label != "" {
			for i := range problems {
				problems[i].name = scope.label + "/" + problems[i].name
			}
		}
		out.problems = append(out.problems, problems...)
	}
	sort.Slice(out.problems, func(i, j int) bool { return out.problems[i].name < out.problems[j].name })
	out.problemsBlocking = c.blockAnalyze && len(out.problems) > 0
	return out, nil
}

type gitStagedTodoChecker struct{}

func (gitStagedTodoChecker) enabled(c preCommitCheckContext) bool {
	if !c.checkTODO || !c.capabilities.allowTODO || c.kernel == nil {
		return false
	}
	for _, scope := range c.scopes {
		if scope.all || len(scope.paths) > 0 {
			return true
		}
	}
	return false
}

func (gitStagedTodoChecker) isBlocking(c preCommitCheckContext) bool { return c.blockTODO }

func (gitStagedTodoChecker) recordError(out *preCommitCheckContribution, reason string) {
	out.todoErr = reason
	out.todoBlocking = true
}

func (gitStagedTodoChecker) run(ctx context.Context, c preCommitCheckContext) (preCommitCheckContribution, error) {
	var out preCommitCheckContribution
	var errs []error
	for _, scope := range c.scopes {
		if !scope.all && len(scope.paths) == 0 {
			continue
		}
		req := core.GitCommitChecksRequest{Root: scope.root, TODO: true}
		if !scope.all {
			req.Paths = scope.paths
		}
		res, err := c.kernel.GitCommitChecks(ctx, req)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, finding := range res.Findings {
			if finding.Kind == core.CommitFindingTODO {
				out.todos = append(out.todos, finding)
				out.todoRoots = append(out.todoRoots, scope.root)
				out.todoLabels = append(out.todoLabels, scope.label)
			}
		}
		out.truncated = out.truncated || res.Truncated
	}
	out.todoBlocking = c.blockTODO && len(out.todos) > 0
	return out, errors.Join(errs...)
}

// hostPreCommitCheckers returns the host-provided checkers available to every VCS commit flow.
func (a *App) hostPreCommitCheckers() []preCommitChecker {
	return []preCommitChecker{commitMessageChecker{}, codeAnalysisCommitChecker{}}
}

// runPreCommitChecks executes all enabled host and VCS-supplied checkers asynchronously before a
// commit proceeds. It returns true when async checks were started and the caller must wait for
// onProceed or the findings modal; false means no checkers were enabled so the caller can
// proceed immediately. Checks that fail are advisory: they warn and continue, as IDEA's do.
func (a *App) runPreCommitChecks(p *project, state *preCommitCheckState, req preCommitCheckRequest) bool {
	kernel, _ := a.commitChecksKernel()
	var diagnosticSets []*plugindiag.Set
	if req.capabilities.allowAnalyze && a.settings.CommitAnalyzeCode {
		diagnosticSets = a.pluginDiagnosticSets()
	}
	checkCtx := preCommitCheckContext{
		message:        req.message,
		scopes:         req.scopes,
		capabilities:   req.capabilities,
		checkMessage:   !a.settings.SkipCommitMessageChecks,
		blockMessage:   a.settings.CommitBlockMessage,
		checkTODO:      a.settings.CommitCheckTODO,
		blockTODO:      a.settings.CommitBlockTODO,
		analyzeCode:    a.settings.CommitAnalyzeCode,
		blockAnalyze:   a.settings.CommitBlockAnalyze,
		diagnosticSets: diagnosticSets,
		kernel:         kernel,
	}
	all := make([]preCommitChecker, 0, 2+len(req.extraCheckers))
	all = append(all, a.hostPreCommitCheckers()...)
	all = append(all, req.extraCheckers...)
	var enabled []preCommitChecker
	for _, checker := range all {
		if checker != nil && checker.enabled(checkCtx) {
			enabled = append(enabled, checker)
		}
	}
	actionTargets := a.collectPreCommitActionTargets(p, req.scopes, req.capabilities)
	runTestsEnabled := req.capabilities.allowRunConfig && a.settings.CommitRunTests
	if len(actionTargets) == 0 && !runTestsEnabled && len(enabled) == 0 {
		return false
	}
	state.reset()
	gen := state.checkGen
	state.checking = true
	if req.onStart != nil {
		req.onStart(a)
	}
	a.startPreCommitAutomation(p, state, gen, req, checkCtx, enabled, actionTargets, runTestsEnabled)
	return true
}

func (a *App) runBackgroundPreCommitCheckers(
	p *project,
	state *preCommitCheckState,
	gen uint64,
	req preCommitCheckRequest,
	checkCtx preCommitCheckContext,
	enabled []preCommitChecker,
	actions []commitActionFailure,
	run *commitRunFailure,
) {
	if len(enabled) == 0 {
		a.finishPreCommitPipeline(p, state, gen, req, actions, run, nil, nil)
		return
	}
	state.cancelActive = func() {
		if req.onFinish != nil {
			req.onFinish(a)
		}
		if req.onCancel != nil {
			req.onCancel(a)
		}
	}
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		contributions := make([]preCommitCheckContribution, 0, len(enabled))
		var errs []error
		for _, checker := range enabled {
			contribution, err := checker.run(ctx, checkCtx)
			if err != nil {
				if bc, ok := checker.(blockingPreCommitChecker); ok && bc.isBlocking(checkCtx) {
					bc.recordError(&contribution, err.Error())
				}
				if joined, ok := err.(interface{ Unwrap() []error }); ok {
					errs = append(errs, joined.Unwrap()...)
				} else {
					errs = append(errs, err)
				}
			}
			contributions = append(contributions, contribution)
		}
		return func(a *App) {
			a.finishPreCommitPipeline(p, state, gen, req, actions, run, contributions, errs)
		}
	})
}

func (a *App) finishPreCommitPipeline(
	p *project,
	state *preCommitCheckState,
	gen uint64,
	req preCommitCheckRequest,
	actions []commitActionFailure,
	run *commitRunFailure,
	contributions []preCommitCheckContribution,
	errs []error,
) {
	if state.checkGen != gen {
		return
	}
	state.cancelActive = nil
	state.checking = false
	if req.onFinish != nil {
		req.onFinish(a)
	}
	if req.valid != nil && !req.valid() {
		if req.onCancel != nil {
			req.onCancel(a)
		}
		return
	}
	for _, err := range errs {
		a.notify(i18n.SharedFormat(a.language(), "desktop.commitChecks.failed", map[string]string{"reason": err.Error()}))
		a.backgroundFailed(req.logOperation, p.logError(err))
	}
	report := &commitCheckReport{
		defaultRoot: req.defaultRoot,
		actions:     actions,
		run:         run,
		proceed:     req.onProceed,
		onCancel:    req.onCancel,
	}
	for _, c := range contributions {
		report.merge(c)
	}
	sort.Slice(report.problems, func(i, j int) bool { return report.problems[i].name < report.problems[j].name })
	if report.empty() {
		if req.onProceed != nil {
			req.onProceed(a)
		}
		return
	}
	state.checks = report
	a.invalidator.Invalidate()
}

// proceedPreCommitChecks clears the open report and runs its continuation callback.
func (a *App) proceedPreCommitChecks(state *preCommitCheckState, busy bool, onProceed func()) bool {
	report := state.checks
	if report == nil || busy || report.blocked() {
		return false
	}
	onProceed()
	state.checks = nil
	if report.proceed != nil {
		report.proceed(a)
	}
	return true
}

// cancelPreCommitChecks dismisses any open findings modal and invalidates any in-flight run.
func (a *App) cancelPreCommitChecks(state *preCommitCheckState) {
	report := state.checks
	state.reset()
	if report != nil && report.onCancel != nil {
		report.onCancel(a)
	}
}

// resetProjectCommitChecks cancels any active pre-commit checks across Git, linked worktrees, and
// VCS provider views when a project closes.
func (a *App) resetProjectCommitChecks(p *project) {
	if p == nil {
		return
	}
	p.commit.reset()
	for _, cs := range p.worktrees.commits {
		if cs != nil {
			cs.reset()
		}
	}
	for _, view := range p.vcs.views {
		if view != nil {
			view.reset()
		}
	}
}

// checkCommit runs the host and Git pre-commit checks before request is planned in the checkout
// of t, and reports whether they hold the commit back.
func (a *App) checkCommit(p *project, t commitTarget, request core.WorkspaceCommitRequest, review bool) bool {
	c := t.state
	projectCommit := t.state == &p.commit
	return a.runPreCommitChecks(p, &c.preCommitCheckState, preCommitCheckRequest{
		logOperation: "git_commit_checks",
		message:      request.Message,
		defaultRoot:  t.root,
		scopes:       p.gitPreCommitScopes(t),
		capabilities: preCommitCheckCapabilities{
			allowTODO:        true,
			allowAnalyze:     projectCommit,
			allowCodeActions: projectCommit,
			allowRunConfig:   projectCommit,
		},
		extraCheckers: []preCommitChecker{gitStagedTodoChecker{}},
		onStart:       func(*App) { c.busy = true },
		onFinish:      func(*App) { c.busy = false },
		onProceed:     func(a *App) { a.prepareCommit(p, t, request, review) },
		onCancel:      func(*App) { c.pushAfter = false },
	})
}

// commitProblems are the staged files, of the repository at root, that language servers
// reported errors or warnings in, in the order of their names. paths are the staged files
// relative to root.
func commitProblems(sets []*plugindiag.Set, root string, paths []string) []commitProblemFile {
	if len(sets) == 0 || len(paths) == 0 {
		return nil
	}
	entries := make([]*commitProblemFile, 0, len(paths))
	byPath := make(map[string]*commitProblemFile, len(paths))
	for _, name := range paths {
		path := filepath.Clean(filepath.Join(root, filepath.FromSlash(name)))
		entry := &commitProblemFile{path: path, name: name}
		entries = append(entries, entry)
		byPath[path] = entry
		if resolved, err := filepath.EvalSymlinks(path); err == nil && resolved != path {
			byPath[resolved] = entry
		}
	}
	// A file has up to a thousand diagnostics and resolving its links reads the disk, so each file
	// is looked up once.
	byKey := make(map[string]*commitProblemFile)
	for _, set := range sets {
		for _, d := range set.All() {
			file, known := byKey[d.FileKey]
			if !known {
				cleanKey := filepath.Clean(d.FileKey)
				if file = byPath[cleanKey]; file == nil {
					if resolved, err := filepath.EvalSymlinks(cleanKey); err == nil {
						file = byPath[resolved]
					}
				}
				byKey[d.FileKey] = file
			}
			if file == nil {
				continue
			}
			switch d.Severity {
			case plugindiag.SeverityError:
				if file.errors == 0 {
					file.line = d.Line + 1
				}
				file.errors++
			case plugindiag.SeverityWarning:
				if file.errors == 0 && file.warnings == 0 {
					file.line = d.Line + 1
				}
				file.warnings++
			}
		}
	}
	var files []commitProblemFile
	for _, file := range entries {
		if file.errors > 0 || file.warnings > 0 {
			files = append(files, *file)
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].name < files[j].name })
	return files
}

// commitAnyway plans the commit the checks held back in the checkout of t.
func (a *App) commitAnyway(p *project, t commitTarget) {
	c := t.state
	a.proceedPreCommitChecks(&c.preCommitCheckState, c.busy, func() {
		a.performed("git.commitChecks.commitAnyway", surfaceButton)
	})
}

// cancelCommitChecks closes the dialog of the checks of c without committing.
func (a *App) cancelCommitChecks(c *commitState) {
	a.cancelPreCommitChecks(&c.preCommitCheckState)
}

// loadCommitHistory reads the commit template and the user's recent messages of the checkout
// of t again. When the message is empty the first time the template is read, the template is
// put into it, as Git puts it into the editor of a commit.
func (a *App) loadCommitHistory(p *project, t commitTarget) {
	h := &t.state.history
	kernel, ok := a.commitChecksKernel()
	if !ok || h.loading || t.root == "" {
		return
	}
	h.loading, h.root = true, t.root
	root := t.root
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		sources, err := kernel.GitCommitMessageSources(ctx, root, commitHistoryLimit)
		return func(a *App) {
			h.loading, h.loaded = false, true
			if err != nil {
				h.err = err
				a.backgroundFailed("git_commit_message_sources", p.logError(err))
				return
			}
			h.err, h.template, h.recent = nil, sources.Template, sources.Recent
			if !h.prefilled {
				h.prefilled = true
				t.state.prefillTemplate()
			}
		}
	})
}

// prefillTemplate puts the commit template into the message while the message is empty.
func (c *commitState) prefillTemplate() {
	if c.history.template != "" && c.message() == "" && !c.busy {
		c.messageField.SetText(c.history.template)
	}
}

// useCommitMessage replaces the message of c with one from the history.
func (a *App) useCommitMessage(c *commitState, message string) {
	a.performed("git.commitHistory.use", surfaceMenu)
	c.history.open = false
	c.messageField.SetText(message)
}
