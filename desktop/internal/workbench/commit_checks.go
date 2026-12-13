package workbench

import (
	"context"
	"path/filepath"
	"sort"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugindiag"
)

// This file keeps the checks a commit runs before the kernel plans it, as IDEA's Before Commit
// options do, and the commit message history. Core checks the message against the usual Git
// rules and looks for the TODO comments the staged changes add (git.commitChecks); the window
// adds the problems language servers already reported in the staged files. What the checks
// found opens a dialog that commits anyway or goes back to the message. The history lists the
// configured commit.template and the user's recent messages (git.commitMessageSources).
// What the window shows is declared in commit_checks_view.go.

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

// commitCheckReport is what the checks of a commit found, with the commit they hold back: the
// plan request and whether the plan is shown for review.
type commitCheckReport struct {
	message   []core.GitCommitFinding
	todos     []core.GitCommitFinding
	truncated bool
	problems  []commitProblemFile
	request   core.WorkspaceCommitRequest
	review    bool
}

// commitProblemFile is a staged file with language server problems: its path, how it is named
// relative to the repository, how many errors and warnings it has, and the first line (from 1)
// of the worst of them.
type commitProblemFile struct {
	path     string
	name     string
	errors   int
	warnings int
	line     int
}

// empty reports that the checks found nothing.
func (r *commitCheckReport) empty() bool {
	return len(r.message) == 0 && len(r.todos) == 0 && len(r.problems) == 0
}

// add sorts what git.commitChecks found into the report.
func (r *commitCheckReport) add(result core.GitCommitChecksResult) {
	for _, finding := range result.Findings {
		if finding.Kind == core.CommitFindingTODO {
			r.todos = append(r.todos, finding)
			continue
		}
		r.message = append(r.message, finding)
	}
	r.truncated = result.Truncated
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

// commitCheckPaths are the paths, relative to the repository, of the staged files the commit of
// t takes when it is held to a ChangeList, and all is whether it takes every staged file. The
// commit of a linked worktree takes every staged file of the worktree.
func (p *project) commitCheckPaths(t commitTarget) (paths []string, all bool) {
	if t.state != &p.commit {
		return nil, true
	}
	for _, change := range p.activeChanges() {
		if change.Staged {
			paths = append(paths, change.Path)
		}
	}
	return paths, !p.lists.inUse()
}

// checkCommit runs the checks the settings turn on before request is planned in the checkout of
// t, and reports whether they hold the commit back: the commit goes on to prepareCommit when
// they find nothing, and the dialog opens when they find something. Checks that cannot run do
// not stop the commit: they are advisory, as IDEA's are.
func (a *App) checkCommit(p *project, t commitTarget, request core.WorkspaceCommitRequest, review bool) bool {
	s := &a.settings
	kernel, ok := a.commitChecksKernel()
	// The language servers report the files of the project, so only its own checkout is analyzed.
	analyze := s.CommitAnalyzeCode && t.state == &p.commit
	var paths []string
	all := true
	if analyze || (ok && s.CommitCheckTODO && p.lists.inUse()) {
		paths, all = p.commitCheckPaths(t)
	}
	// Core interprets an empty path list as the entire index.
	todo := s.CommitCheckTODO && (all || len(paths) > 0)
	ask := ok && (!s.SkipCommitMessageChecks || todo)
	if !ask && !analyze {
		return false
	}
	report := &commitCheckReport{request: request, review: review}
	if analyze {
		report.problems = commitProblems(a.pluginDiagnosticSets(), t.root, paths)
	}
	if !ask {
		if report.empty() {
			return false
		}
		t.state.checks = report
		return true
	}
	check := core.GitCommitChecksRequest{Root: t.root, TODO: todo}
	if todo && !all {
		check.Paths = paths
	}
	if !s.SkipCommitMessageChecks {
		message, rules := request.Message, commitMessageRules
		check.Message, check.Rules = &message, &rules
	}
	c := t.state
	c.busy, c.checking = true, true
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		result, err := kernel.GitCommitChecks(ctx, check)
		return func(a *App) {
			c.busy, c.checking = false, false
			if err != nil {
				a.notify(i18n.SharedFormat(a.language(), "desktop.commitChecks.failed", map[string]string{"reason": err.Error()}))
				a.backgroundFailed("git_commit_checks", p.logError(err))
			} else {
				report.add(result)
			}
			if report.empty() {
				a.prepareCommit(p, t, request, review)
				return
			}
			c.checks = report
		}
	})
	return true
}

// commitProblems are the staged files, of the repository at root, that language servers
// reported errors or warnings in, in the order of their names. paths are the staged files
// relative to root.
func commitProblems(sets []*plugindiag.Set, root string, paths []string) []commitProblemFile {
	if len(sets) == 0 || len(paths) == 0 {
		return nil
	}
	byPath := make(map[string]*commitProblemFile, len(paths))
	for _, name := range paths {
		path := filepath.Join(root, filepath.FromSlash(name))
		byPath[path] = &commitProblemFile{path: path, name: name}
	}
	for _, set := range sets {
		for _, d := range set.All() {
			file := byPath[filepath.Clean(d.FileKey)]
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
	for _, file := range byPath {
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
	report := c.checks
	if report == nil || c.busy {
		return
	}
	a.performed("git.commitChecks.commitAnyway", surfaceButton)
	c.checks = nil
	a.prepareCommit(p, t, report.request, report.review)
}

// cancelCommitChecks closes the dialog of the checks of c without committing.
func (a *App) cancelCommitChecks(c *commitState) { c.checks, c.pushAfter = nil, false }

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
