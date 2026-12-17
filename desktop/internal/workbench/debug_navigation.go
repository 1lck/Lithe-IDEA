package workbench

import (
	"context"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/remoteplaceholder"
	"github.com/vivaui/viva/gfx"
)

// debugFrameHasSource is the inexpensive paint-time check for a clickable stack row.
// A real path with an unknown line is still useful for an explicit open.
func debugFrameHasSource(frame core.DebugStackFrame) bool {
	return frame.SourcePath != "" && (frame.SourceReference == nil || *frame.SourceReference <= 0)
}

// debugFrameLocation returns a stopped location in zero-based UTF-16 coordinates.
func debugFrameLocation(p *project, frame core.DebugStackFrame) (path string, line, column int, ok bool) {
	if !debugFrameHasSource(frame) || frame.Line < 1 {
		return "", 0, 0, false
	}
	resolved, valid := debugFramePath(p, frame.SourcePath)
	if !valid {
		return "", 0, 0, false
	}
	return resolved, int(frame.Line - 1), int(max(frame.Column-1, 0)), true
}

// debugPathMatches compares already normalized document paths. In particular, do not expand
// Windows short names here: the gutter calls this for each document on every paint.
func (p *project) debugPathMatches(a, b string) bool {
	return a != "" && (a == b || (runtime.GOOS == "windows" && p.remote == nil && strings.EqualFold(a, b)))
}

// debugFramePath prefers a tab or pending read under either spelling of a symlinked root.
func debugFramePath(p *project, sourcePath string) (string, bool) {
	path, alias := debugSourcePaths(p, sourcePath)
	if alias != "" {
		for _, doc := range p.docs.list {
			if p.debugPathMatches(doc.path, path) || p.debugPathMatches(doc.path, alias) {
				return doc.path, true
			}
		}
		if p.docs.opening[alias] {
			return alias, true
		}
	}
	return path, path != ""
}

// debugSourcePaths maps a source to the workspace spelling and, when different, its
// canonical spelling. Only the project root is resolved on disk, on a worker.
func debugSourcePaths(p *project, sourcePath string) (string, string) {
	if sourcePath == "" {
		return "", ""
	}
	if p != nil && p.remote != nil {
		cleaned := filepath.Clean(sourcePath)
		if _, ok := remoteplaceholder.HostPath(p.root, p.remote.binding.RemoteRoot(), cleaned); ok {
			return cleaned, ""
		}
		path, ok := remoteplaceholder.LocalPath(p.root, p.remote.binding.RemoteRoot(), sourcePath)
		if !ok {
			return "", ""
		}
		return path, ""
	}
	if !filepath.IsAbs(sourcePath) {
		if p == nil || p.root == "" {
			return "", ""
		}
		sourcePath = filepath.Join(p.root, sourcePath)
	}
	path := filepath.Clean(sourcePath)
	canonical := debugCanonicalRoot(p)
	if canonical == "" || p.root == "" {
		return path, ""
	}
	root := filepath.Clean(p.root)
	path = rewriteCanonicalAlias(path, canonical, root)
	alias := rewriteCanonicalAlias(path, root, canonical)
	if alias == path {
		return path, ""
	}
	return path, alias
}

// selectedStackFrame falls back to the top frame when a replacement stack is shorter.
// The caller has checked that the stack is not empty.
func (d *debugState) selectedStackFrame() core.DebugStackFrame {
	if d.vars.frame < 0 || d.vars.frame >= len(d.frames) {
		return d.frames[0]
	}
	return d.frames[d.vars.frame]
}

func (p *project) cacheDebugExecutionPath() {
	d := &p.debug
	d.executionPath, d.executionAlias = "", ""
	if len(d.frames) == 0 {
		return
	}
	frame := d.selectedStackFrame()
	if debugFrameHasSource(frame) && frame.Line >= 1 {
		d.executionPath, d.executionAlias = debugSourcePaths(p, frame.SourcePath)
	}
}

// debugCanonicalRoot returns the cached symlink-resolved project root, reusing Git's alias when
// already populated so paint and navigation never call filepath.EvalSymlinks on the UI thread.
func debugCanonicalRoot(p *project) string {
	if p == nil || p.remote != nil {
		return ""
	}
	if p.debug.canonicalRoot != "" {
		return p.debug.canonicalRoot
	}
	if p.git.aliases.projectRoot == p.root && p.git.aliases.canonicalProject != "" {
		return filepath.Clean(p.git.aliases.canonicalProject)
	}
	return ""
}

// ensureDebugCanonicalRoot resolves symlinks in p.root once off the window thread when debug is
// used in a local workspace, so adapter paths reported via canonical paths (such as /private/var
// on macOS) map back to open documents without opening duplicate tabs.
func (a *App) ensureDebugCanonicalRoot(p *project) {
	if p == nil || p.remote != nil || p.root == "" || p.debug.canonicalRootDone || p.debug.canonicalRootPending {
		return
	}
	if p.git.aliases.projectRoot == p.root && p.git.aliases.canonicalProject != "" {
		p.debug.canonicalRoot = filepath.Clean(p.git.aliases.canonicalProject)
		p.debug.canonicalRootDone = true
		return
	}
	p.debug.canonicalRootPending = true
	root := p.root
	a.background(p, 0, func(context.Context) func(*App) {
		resolved, err := resolveSymlinkAlias(root)
		return func(a *App) {
			if a.project != p {
				return
			}
			p.debug.canonicalRootPending = false
			p.debug.canonicalRootDone = true
			if err != nil {
				a.backgroundFailed("debug_canonical_root", err)
			} else if resolved != "" {
				p.debug.canonicalRoot = filepath.Clean(resolved)
				p.cacheDebugExecutionPath()
			}
			if reveal := p.debug.revealAfterRoot; reveal != nil {
				p.debug.revealAfterRoot = nil
				reveal()
			}
		}
	})
}

// rewriteCanonicalAlias maps a path under canonicalRoot back under projectRoot so symlinked
// workspace roots match existing tabs, breakpoints and execution-line highlights.
func rewriteCanonicalAlias(path, canonicalRoot, projectRoot string) string {
	if canonicalRoot == "" || projectRoot == "" || canonicalRoot == projectRoot {
		return path
	}
	rel, err := filepath.Rel(canonicalRoot, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return path
	}
	if rel == "." {
		return projectRoot
	}
	return filepath.Join(projectRoot, rel)
}

// revealDebugFrame opens or switches to frame's source file and scrolls to its stopped location
// without recording an editor navigation history entry. Missing files are ignored quietly and
// stale async reads are dropped if stepping, resuming or session switching overtakes them.
func (a *App) revealDebugFrame(p *project, session *debugSession, frame core.DebugStackFrame) {
	if p == nil || session == nil {
		return
	}
	p.debug.revealSeq++
	path, line, column, ok := debugFrameLocation(p, frame)
	if !ok {
		return
	}
	seq := p.debug.revealSeq
	stale := func() bool {
		return a.project != p || p.debug.revealSeq != seq ||
			p.debug.activeSession() != session || p.debug.state != "paused"
	}
	// Never replace the target position or tree focus of an explicit read.
	if _, automatic := p.docs.openingOptions[path]; p.docs.opening[path] && !automatic {
		return
	}
	// A fast first stop can arrive before the worker knows that two tabs would alias.
	if p.debug.canonicalRootPending && (len(p.docs.list) != 0 || len(p.docs.opening) != 0) {
		p.debug.revealAfterRoot = func() {
			if !stale() {
				a.revealDebugFrame(p, session, frame)
			}
		}
		return
	}
	if d := p.docs.byPath(path); d != nil {
		a.selectDocumentAtPosition(p, d, path, line, column)
		return
	}
	if p.docs.locations == nil {
		p.docs.locations = make(map[string]documentLocation)
	}
	p.docs.locations[path] = documentLocation{line: line + 1, column: column, columnSet: true}
	a.openFileWithOptions(p, path, gfx.ID{}, documentOpenOptions{
		quietMissing: true,
		stale:        stale,
	})
}

// selectDebugSession switches the Debug tool window to session index and reveals that session's
// selected stopped frame when it is paused.
func (a *App) selectDebugSession(p *project, index int) {
	if p == nil {
		return
	}
	prev := p.debug.activeSession()
	p.debug.selectSession(index)
	active := p.debug.activeSession()
	if active == prev {
		return
	}
	p.debug.revealSeq++
	if active == nil || p.debug.state != "paused" || len(p.debug.frames) == 0 {
		return
	}
	p.cacheDebugExecutionPath()
	a.revealDebugFrame(p, active, p.debug.selectedStackFrame())
}
