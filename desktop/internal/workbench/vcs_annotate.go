package workbench

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// parseVcsRevisionTime parses an RFC 3339 timestamp when possible; arbitrary non-RFC 3339 provider
// dates (e.g., local display strings) fall back to verbatim display text with unixSec = 0.
func parseVcsRevisionTime(date *string) (int64, string) {
	if date == nil {
		return 0, ""
	}
	trimmed := strings.TrimSpace(*date)
	if trimmed == "" {
		return 0, ""
	}
	if ts, err := time.Parse(time.RFC3339Nano, trimmed); err == nil {
		return ts.Unix(), ""
	}
	return 0, trimmed
}

func indexVcsAnnotationRevisions(revs []core.VcsAnnotationRevision) map[string]core.VcsAnnotationRevision {
	byID := make(map[string]core.VcsAnnotationRevision, len(revs))
	for _, rev := range revs {
		byID[rev.Revision.ID] = rev
	}
	return byID
}

// buildVcsAnnotateBlocks groups line-by-line provider revisions into contiguous annotation blocks
// matching Git Blame's block layout and age heatmap buckets.
func buildVcsAnnotateBlocks(reply *core.VcsAnnotateReply) []blameAnnotateBlock {
	if reply == nil || len(reply.Lines) == 0 {
		return nil
	}
	byID := indexVcsAnnotationRevisions(reply.Revisions)
	var blocks []blameAnnotateBlock
	var times []int64
	seenTime := make(map[int64]struct{})
	for lineIdx, revIDPtr := range reply.Lines {
		uncommitted := revIDPtr == nil || *revIDPtr == ""
		var hash, displayRev, authorName, dateText, message string
		var authorTime int64
		if !uncommitted {
			hash = *revIDPtr
			if rev, ok := byID[hash]; ok {
				displayRev = rev.Revision.Label()
				if rev.Author != nil {
					authorName = strings.TrimSpace(*rev.Author)
				}
				authorTime, dateText = parseVcsRevisionTime(rev.Date)
				message = strings.TrimSpace(rev.Message)
				if authorTime > 0 {
					if _, seen := seenTime[authorTime]; !seen {
						seenTime[authorTime] = struct{}{}
						times = append(times, authorTime)
					}
				}
			}
			if displayRev == "" {
				displayRev = hash
			}
		}
		if n := len(blocks); n > 0 {
			prev := &blocks[n-1]
			if prev.endLine+1 == lineIdx && prev.uncommitted == uncommitted && prev.hash == hash {
				prev.endLine = lineIdx
				continue
			}
		}
		ageBucket := uint8(0)
		if !uncommitted && authorTime <= 0 {
			ageBucket = 2
		}
		blocks = append(blocks, blameAnnotateBlock{
			startLine:   lineIdx,
			endLine:     lineIdx,
			hash:        hash,
			displayRev:  displayRev,
			authorName:  authorName,
			authorTime:  authorTime,
			dateText:    dateText,
			message:     message,
			uncommitted: uncommitted,
			ageBucket:   ageBucket,
		})
	}
	assignBlameAgeBuckets(blocks, times)
	return blocks
}

// openVcsBlame opens the unified modal annotation dialog for relPath in t.
func (a *App) openVcsBlame(p *project, t vcsTarget, relPath string, surface actionSurface) {
	if p == nil || relPath == "" {
		return
	}
	b := &p.review.blame
	*b = blameState{open: true, loading: true, isProvider: true, gen: b.gen + 1, path: relPath, list: b.list}
	gen := b.gen
	disk := filepath.Join(t.root.Path, filepath.FromSlash(relPath))
	call := p.vcs.call(t.window, t.root, core.VcsAnnotate, map[string]any{"path": relPath}, vcsReadTimeout)
	sessions := p.vcs.runtime()
	coreKernel := a.kernel
	a.performed("vcs.annotate.open", surface)
	a.background(p, vcsReadTimeout, func(ctx context.Context) func(*App) {
		decoded, capabilities, err := a.runVcs(ctx, coreKernel, p, sessions, call)
		var reply core.VcsAnnotateReply
		if err == nil {
			err = json.Unmarshal(decoded, &reply)
		}
		var text []string
		if err == nil {
			text, err = readBlameText(ctx, disk)
		}
		return func(a *App) {
			b := &p.review.blame
			if !b.open || b.gen != gen {
				return
			}
			if capabilities != nil && p.vcs.views[t.id] == t.view {
				t.view.capabilities = capabilities
			}
			b.loading = false
			if err != nil {
				b.err = a.vcsFailureText(err)
				a.operationFailed("vcs_annotate", documentLogError(err))
				return
			}
			byID := indexVcsAnnotationRevisions(reply.Revisions)
			b.lines = make([]core.GitBlameLine, len(reply.Lines))
			b.displayRevs = make([]string, len(reply.Lines))
			b.dateTexts = make([]string, len(reply.Lines))
			b.text = text
			for i, revIDPtr := range reply.Lines {
				lineNo := i + 1
				if revIDPtr == nil || *revIDPtr == "" {
					b.lines[i] = core.GitBlameLine{Line: lineNo}
					continue
				}
				rev, ok := byID[*revIDPtr]
				authorName := ""
				if ok && rev.Author != nil {
					authorName = strings.TrimSpace(*rev.Author)
				}
				authorTime, dateText := parseVcsRevisionTime(rev.Date)
				display := *revIDPtr
				if ok && rev.Revision.Label() != "" {
					display = rev.Revision.Label()
				}
				b.lines[i] = core.GitBlameLine{
					Line:       lineNo,
					Hash:       *revIDPtr,
					AuthorName: authorName,
					AuthorTime: authorTime,
				}
				b.displayRevs[i] = display
				b.dateTexts[i] = dateText
			}
			a.invalidator.Invalidate()
		}
	})
}

// toggleVcsAnnotate switches the editor's provider annotation gutter on or off for d.
func (a *App) toggleVcsAnnotate(p *project, d *document, t vcsTarget, relPath string, surface actionSurface) {
	if p == nil || d == nil || d.virtual || d.large || relPath == "" {
		return
	}
	if d.annotate.active {
		a.performed("vcs.annotate.hide", surface)
		a.closeBlameAnnotate(d)
		return
	}
	a.performed("vcs.annotate.show", surface)
	s := &d.annotate
	s.active = true
	s.providerVcs = t.window.Vcs
	s.providerName = t.window.DisplayName
	s.providerItemID = t.id
	s.providerRootID = t.root.ID
	s.providerRel = relPath
	s.hoverOpen = false
	s.hoverBlock = -1
	s.hoverLine = -1
	a.refreshVcsAnnotate(p, d, false)
}

// refreshVcsAnnotate reads annotate for d from its plugin VCS provider when its gutter is on.
func (a *App) refreshVcsAnnotate(p *project, d *document, automatic bool) {
	if p == nil || d == nil || !d.annotate.active || d.annotate.providerVcs == "" || d.virtual || d.large || p.docs.find(d.id) != d {
		return
	}
	id, window, root, ok := p.vcs.windowForVcs(a.vcsWindowsShown(), d.annotate.providerVcs, d.annotate.providerRootID)
	if !ok || !p.trust.allowed() || d.annotate.providerRel == "" {
		if !automatic {
			a.closeBlameAnnotate(d)
		}
		return
	}
	t := p.vcsTargetOfRoot(id, window, root)
	s := &d.annotate
	s.stale = false
	s.gen++
	s.loading = true
	gen := s.gen
	a.applyBlameAnnotate(d)
	call := p.vcs.call(t.window, t.root, core.VcsAnnotate, map[string]any{"path": s.providerRel}, vcsReadTimeout)
	sessions := p.vcs.runtime()
	coreKernel := a.kernel
	a.background(p, vcsReadTimeout, func(ctx context.Context) func(*App) {
		decoded, capabilities, err := a.runVcs(ctx, coreKernel, p, sessions, call)
		var reply core.VcsAnnotateReply
		if err == nil {
			err = json.Unmarshal(decoded, &reply)
		}
		return func(a *App) {
			if s.gen != gen || !s.active || p.docs.find(d.id) != d {
				return
			}
			s.loading = false
			if capabilities != nil && p.vcs.views[t.id] == t.view {
				t.view.capabilities = capabilities
			}
			if err != nil {
				if automatic {
					a.backgroundFailed("vcs_annotate", documentLogError(err))
					a.applyBlameAnnotate(d)
					return
				}
				a.notifyError(a.vcsFailureText(err))
				a.operationFailed("vcs_annotate", documentLogError(err))
				if len(s.blocks) == 0 {
					a.closeBlameAnnotate(d)
				} else {
					a.applyBlameAnnotate(d)
				}
				return
			}
			s.blocks = buildVcsAnnotateBlocks(&reply)
			s.hoverOpen = false
			s.hoverBlock = -1
			s.hoverLine = -1
			if len(s.blocks) == 0 {
				if !automatic {
					a.notifyInfo(i18n.Shared(a.language(), "desktop.vcs.annotate.empty"))
				}
				a.closeBlameAnnotate(d)
				return
			}
			a.applyBlameAnnotate(d)
			a.invalidator.Invalidate()
		}
	})
}

// refreshVcsAnnotates refreshes visible provider annotation gutters for (vcs, rootID) and marks
// hidden ones stale until their tab is selected again.
func (a *App) refreshVcsAnnotates(p *project, vcs, rootID string) {
	if p == nil {
		return
	}
	for _, d := range p.docs.list {
		if !d.annotate.active || d.annotate.providerVcs != vcs || d.annotate.providerRootID != rootID {
			continue
		}
		if p.isDocumentVisible(d) {
			a.refreshVcsAnnotate(p, d, true)
		} else {
			d.annotate.stale = true
		}
	}
}

// closeVcsAnnotates turns off active provider annotation gutters when plugins change or trust is revoked.
func (a *App) closeVcsAnnotates(p *project) {
	if p == nil {
		return
	}
	for _, d := range p.docs.list {
		if d.annotate.active && d.annotate.providerVcs != "" {
			a.closeBlameAnnotate(d)
		}
	}
}

// moveVcsDocumentAnnotate updates providerRel or closes annotations when a document is renamed or moved.
func (a *App) moveVcsDocumentAnnotate(p *project, d *document) {
	if p == nil || d == nil || !d.annotate.active || d.annotate.providerVcs == "" {
		return
	}
	_, _, root, ok := p.vcs.windowForVcs(a.vcsWindowsShown(), d.annotate.providerVcs, d.annotate.providerRootID)
	if !ok {
		a.closeBlameAnnotate(d)
		return
	}
	canonicalDoc, _ := resolveExistingDirSymlinks(d.path)
	rel, inside, err := vcsRootRelativePath(root.Path, d.path, canonicalDoc)
	if err != nil || !inside || rel == "" {
		a.closeBlameAnnotate(d)
		return
	}
	d.annotate.providerRel = rel
	if p.isDocumentVisible(d) {
		a.refreshVcsAnnotate(p, d, true)
	} else {
		d.annotate.stale = true
	}
}

func (a *App) providerTargetForDocument(p *project, d *document, selectRoot bool) (vcsTarget, bool) {
	if p == nil || d == nil || d.annotate.providerVcs == "" {
		return vcsTarget{}, false
	}
	id, window, root, ok := p.vcs.windowForVcs(a.vcsWindowsShown(), d.annotate.providerVcs, d.annotate.providerRootID)
	if !ok {
		return vcsTarget{}, false
	}
	if selectRoot {
		return p.vcsTargetForRoot(id, window, root), true
	}
	return p.vcsTargetOfRoot(id, window, root), true
}

func (a *App) canJumpVcsAnnotate(p *project, s *blameAnnotateState) bool {
	if p == nil || s == nil || s.providerVcs == "" || s.providerItemID == "" {
		return false
	}
	if _, _, _, ok := p.vcs.windowForVcs(a.vcsWindowsShown(), s.providerVcs, s.providerRootID); !ok {
		return false
	}
	if view := p.vcs.views[s.providerItemID]; view != nil {
		return view.can(core.VcsCapabilityFileHistory) || view.can(core.VcsCapabilityHistory)
	}
	return false
}

// jumpToVcsAnnotate opens the provider History tab and focuses blk's revision (scoped to
// fileHistory when supported), or opens the working-copy diff for uncommitted lines.
func (a *App) jumpToVcsAnnotate(p *project, d *document, blk blameAnnotateBlock, line int, surface actionSurface) {
	selectRoot := !blk.uncommitted && blk.hash != ""
	t, ok := a.providerTargetForDocument(p, d, selectRoot)
	if !ok {
		return
	}
	if blk.uncommitted || blk.hash == "" {
		a.openVcsWorkingDiff(p, t, d.annotate.providerRel, line+1, surface)
		return
	}
	switch {
	case t.view.can(core.VcsCapabilityFileHistory):
		a.performed("vcs.annotate.showInHistory", surface)
		a.openVcsHistoryTarget(p, t, d.annotate.providerRel, blk.hash)
	case t.view.can(core.VcsCapabilityHistory):
		a.performed("vcs.annotate.showInHistory", surface)
		a.openVcsHistoryTarget(p, t, "", blk.hash)
	}
}

// showVcsAnnotateDiff opens the uncommitted working-copy diff for an annotated document line.
func (a *App) showVcsAnnotateDiff(p *project, d *document, blk blameAnnotateBlock, line int, surface actionSurface) {
	if !blk.uncommitted && blk.hash != "" {
		return
	}
	t, ok := a.providerTargetForDocument(p, d, false)
	if !ok {
		return
	}
	a.openVcsWorkingDiff(p, t, d.annotate.providerRel, line+1, surface)
}

// copyVcsRevision copies the provider revision ID of blk to the clipboard and notifies the user.
func (a *App) copyVcsRevision(blk blameAnnotateBlock, surface actionSurface) {
	if blk.uncommitted || blk.hash == "" {
		return
	}
	a.performed("vcs.annotate.copyRevision", surface)
	a.copyRevisionToClipboard(blk.hash)
}
