package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// conflictedPaths returns sorted repository-relative paths currently in the Conflicts section
// of this working copy.
func (r *vcsRootView) conflictedPaths() []string {
	if r == nil || r.status == nil {
		return nil
	}
	var paths []string
	for index := range r.status.Changes {
		change := &r.status.Changes[index]
		if vcsSection(change) == vcsSectionConflicts {
			paths = append(paths, change.Path)
		}
	}
	slices.Sort(paths)
	return slices.Compact(paths)
}

func (r *gitConflictDialog) isGit() bool {
	return r.vcs == nil
}

func (r *gitConflictDialog) active(p *project) bool {
	if r == nil || !r.open || p == nil {
		return false
	}
	if r.isGit() {
		return r.root == p.historyOperationRoot()
	}
	return p.remote == nil && !p.safeMode() && p.stillShows(*r.vcs) &&
		r.root == r.vcs.root.Path && r.vcs.view.can(core.VcsCapabilityConflicts)
}

func (r *gitConflictDialog) isBusy() bool {
	return r.resolving || (r.vcs != nil && r.vcs.view.isBusy())
}

func (r *gitConflictDialog) matchesVcs(t vcsTarget) bool {
	return r.vcs != nil && r.vcs.id == t.id && r.vcs.view == t.view && r.vcs.state == t.state && r.root == t.root.Path
}

func (r *gitConflictDialog) conflictPaths(p *project) []string {
	if r.isGit() {
		if r.staged {
			return p.gitHistory.markerPaths
		}
		return p.gitHistory.operation.ConflictedPaths
	}
	if !r.active(p) {
		return nil
	}
	return r.vcs.state.conflictedPaths()
}

// hasConflictNavigationVcs reports whether open documents in p can host conflict-marker
// navigation banners (either in a Git repository or a workspace with detected VCS roots).
func (p *project) hasConflictNavigationVcs() bool {
	if p == nil || p.remote != nil {
		return false
	}
	return p.git.isRepository() || len(p.vcs.detection.Roots) > 0 || p.gitHistory.conflicts.open
}

// showVcsConflicts opens the shared conflict resolution dialog for the plugin VCS target t,
// optionally pre-selecting initialPath when non-empty.
func (a *App) showVcsConflicts(p *project, t vcsTarget, initialPath string, surface actionSurface) {
	if a.project != p || p.remote != nil || p.safeMode() || !p.stillShows(t) || !t.view.can(core.VcsCapabilityConflicts) {
		return
	}
	paths := t.state.conflictedPaths()
	if len(paths) == 0 {
		return
	}
	a.performed("vcs.conflict.show", surface)
	p.gitHistory.conflicts.reset(p)
	target := t
	p.gitHistory.conflicts = gitConflictDialog{open: true, root: t.root.Path, vcs: &target}
	if initialPath != "" {
		if idx := slices.Index(paths, initialPath); idx >= 0 {
			p.gitHistory.conflicts.lists[0].Select(idx)
			a.selectConflictFile(p, initialPath, false)
		}
	}
	a.invalidator.Invalidate()
}

// syncVcsConflictDialog updates or closes an open plugin VCS conflict dialog after status
// refreshes, clearing a resolved selection or closing when no conflicts remain.
func (a *App) syncVcsConflictDialog(p *project, t vcsTarget) {
	r := &p.gitHistory.conflicts
	if !r.open || !r.matchesVcs(t) {
		return
	}
	if !t.view.can(core.VcsCapabilityConflicts) {
		r.reset(p)
		return
	}
	paths := t.state.conflictedPaths()
	if len(paths) == 0 {
		r.reset(p)
		return
	}
	if r.selection != nil && !slices.Contains(paths, r.selection.path) {
		r.release(p)
	}
}

// buildConflictSidesFromBlocks splices full ours and theirs side texts from rawText using Core
// diff.mergeLayout conflict block ranges without parsing conflict markers in Go.
func buildConflictSidesFromBlocks(rawText string, blocks []core.MergeBlock) (ours, theirs string, ok bool) {
	if len(blocks) == 0 {
		return "", "", false
	}
	n := len(rawText)
	validSide := func(r, whole [2]int) bool {
		if r[0] < 0 || r[1] < r[0] || r[1] > n {
			return false
		}
		if r[0] < r[1] && (r[0] < whole[0] || r[1] > whole[1]) {
			return false
		}
		return true
	}
	var oursBuf, theirsBuf strings.Builder
	oursBuf.Grow(n)
	theirsBuf.Grow(n)
	pos := 0
	for _, b := range blocks {
		if b.Whole.Bytes[0] < pos || b.Whole.Bytes[1] < b.Whole.Bytes[0] || b.Whole.Bytes[1] > n {
			return "", "", false
		}
		if !validSide(b.Ours.Bytes, b.Whole.Bytes) || !validSide(b.Theirs.Bytes, b.Whole.Bytes) {
			return "", "", false
		}
		prefix := rawText[pos:b.Whole.Bytes[0]]
		oursBuf.WriteString(prefix)
		theirsBuf.WriteString(prefix)
		oursBuf.WriteString(rawText[b.Ours.Bytes[0]:b.Ours.Bytes[1]])
		theirsBuf.WriteString(rawText[b.Theirs.Bytes[0]:b.Theirs.Bytes[1]])
		pos = b.Whole.Bytes[1]
	}
	tail := rawText[pos:]
	oursBuf.WriteString(tail)
	theirsBuf.WriteString(tail)
	return oursBuf.String(), theirsBuf.String(), true
}

// requestVcsMergeVersions asks Core diff.mergeLayout for conflict blocks of d, reconstructs the
// full ours and theirs sides, and fetches the common base revision from the VCS provider.
func (a *App) requestVcsMergeVersions(p *project, d *document, s *gitConflictSelection, t vcsTarget) {
	m := &s.merge
	if m.requested {
		return
	}
	coreKernel := a.kernel
	mergeKernel, mergeOK := coreKernel.(mergeLayoutKernel)
	_, vcsOK := coreKernel.(vcsKernel)
	if d == nil || !mergeOK || !vcsOK {
		m.failed = true
		return
	}
	m.requested = true
	m.generation++
	gen := m.generation
	before := d.view.TextSnapshot()
	root, relative := t.root.Path, s.path
	call := p.vcs.call(t.window, t.root, core.VcsBaseContent, map[string]any{"path": relative}, vcsReadTimeout)
	sessions := p.vcs.runtime()
	m.cancel = a.background(p, vcsReadTimeout, func(ctx context.Context) func(*App) {
		rawText := before.String()
		parsed, parseErr := mergeKernel.MergeLayout(core.AutomaticRefresh(ctx), core.MergeLayoutRequest{Result: rawText})
		if parseErr != nil {
			return func(a *App) {
				r := &p.gitHistory.conflicts
				if a.project != p || !r.active(p) || r.selection != s || r.root != root || m.generation != gen {
					return
				}
				m.cancel = nil
				m.failed = true
				// log-exempt: 用户取消：对话框关闭或选择了别的冲突文件。
				if !errors.Is(parseErr, context.Canceled) {
					a.backgroundFailed("vcs_conflict_versions", documentLogError(parseErr))
				}
				a.invalidator.Invalidate()
			}
		}
		ours, theirs, hasSides := buildConflictSidesFromBlocks(rawText, parsed.Blocks)
		if !hasSides {
			return func(a *App) {
				r := &p.gitHistory.conflicts
				if a.project != p || !r.active(p) || r.selection != s || r.root != root || m.generation != gen {
					return
				}
				m.cancel = nil
				if p.docs.find(d.id) == d && !d.view.TextSnapshot().Same(before) {
					m.requested = false
					a.invalidator.Invalidate()
					return
				}
				m.failed = true
				a.invalidator.Invalidate()
			}
		}
		var (
			decoded      json.RawMessage
			capabilities map[string]int
			baseErr      = ctx.Err()
		)
		if baseErr == nil {
			decoded, capabilities, baseErr = a.runVcs(core.AutomaticRefresh(ctx), coreKernel, p, sessions, call)
		}
		var versions core.GitConflictVersions
		var baseReply core.VcsBaseContentReply
		if baseErr == nil {
			baseErr = json.Unmarshal(decoded, &baseReply)
		}
		if baseErr == nil && !baseReply.Binary && baseReply.Content != nil {
			versions.Base = baseReply.Content
		}
		versions.Ours = &ours
		versions.Theirs = &theirs
		return func(a *App) {
			r := &p.gitHistory.conflicts
			if a.project != p || !r.active(p) || r.selection != s || r.root != root || m.generation != gen {
				return
			}
			if capabilities != nil && p.stillShows(t) {
				t.view.capabilities = capabilities
			}
			m.cancel = nil
			if p.docs.find(d.id) != d || !d.view.TextSnapshot().Same(before) {
				m.requested = false
				a.invalidator.Invalidate()
				return
			}
			// log-exempt: 用户取消：对话框关闭或选择了别的冲突文件。
			if baseErr != nil && !errors.Is(baseErr, context.Canceled) {
				a.backgroundFailed("vcs_conflict_base", documentLogError(baseErr))
			}
			m.versions, m.loaded = versions, true
			m.ours = a.gitMergePane(s, versions.Ours, true)
			m.theirs = a.gitMergePane(s, versions.Theirs, false)
			a.invalidator.Invalidate()
		}
	})
}

// markVcsConflictResolved asks the plugin VCS provider to mark relative resolved, showing any
// failure toast above the modal and refreshing working copy status afterwards.
func (a *App) markVcsConflictResolved(p *project, t vcsTarget, relative string) {
	r := &p.gitHistory.conflicts
	if !r.active(p) || r.isBusy() {
		if t.view.isBusy() {
			a.notify(i18n.Shared(a.language(), "native.waitForTheRunningVersionControlActionToFinish"))
		}
		return
	}
	r.resolving = true
	a.performed("vcs.conflict.markResolved", surfaceButton)
	a.runVcsOperationWith(p, t, core.VcsResolve, map[string]any{"paths": []string{relative}}, nil, func(a *App, err error) {
		if r := &p.gitHistory.conflicts; r.matchesVcs(t) {
			r.resolving = false
		}
		if err != nil {
			a.notifyError(t.view.failure)
		}
	})
}
