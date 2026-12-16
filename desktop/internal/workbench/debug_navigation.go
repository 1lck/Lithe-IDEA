package workbench

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/remoteplaceholder"
	"github.com/vivaui/viva/gfx"
)

// debugFrameLocation extracts the editor document path and zero-based UTF-16 position for one
// call-stack frame. Frames backed by an adapter sourceReference or lacking a positive line have
// no on-disk document to open or highlight.
func debugFrameLocation(p *project, frame core.DebugStackFrame) (path string, line, column int, ok bool) {
	if frame.SourcePath == "" || frame.Line < 1 {
		return "", 0, 0, false
	}
	if frame.SourceReference != nil && *frame.SourceReference > 0 {
		return "", 0, 0, false
	}
	resolved, valid := debugFramePath(p, frame.SourcePath)
	if !valid {
		return "", 0, 0, false
	}
	line = int(frame.Line - 1)
	column = int(max(frame.Column-1, 0))
	return resolved, line, column, true
}

// debugFramePath normalizes an adapter-reported source path into the workbench's document path
// space without doing filesystem I/O on the window thread.
func debugFramePath(p *project, sourcePath string) (string, bool) {
	if sourcePath == "" {
		return "", false
	}
	if p != nil && p.remote != nil {
		cleaned := filepath.Clean(sourcePath)
		if _, ok := remoteplaceholder.HostPath(p.root, p.remote.binding.RemoteRoot(), cleaned); ok {
			return cleaned, true
		}
		return remoteplaceholder.LocalPath(p.root, p.remote.binding.RemoteRoot(), sourcePath)
	}
	path := sourcePath
	if !filepath.IsAbs(path) && p != nil && p.root != "" {
		path = filepath.Join(p.root, path)
	}
	path = filepath.Clean(path)
	if p != nil {
		path = rewriteCanonicalAlias(path, debugCanonicalRoot(p), filepath.Clean(p.root))
	}
	return path, true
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
				return
			}
			if resolved != "" {
				p.debug.canonicalRoot = filepath.Clean(resolved)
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
	path, line, column, ok := debugFrameLocation(p, frame)
	if !ok {
		return
	}
	p.debug.revealSeq++
	seq := p.debug.revealSeq
	if d := p.docs.byPath(path); d != nil {
		a.selectDocument(p, d.id)
		d.view.GoToNavigation(line, column, false)
		return
	}
	if p.docs.locations == nil {
		p.docs.locations = make(map[string]documentLocation)
	}
	p.docs.locations[path] = documentLocation{line: line + 1, column: column, columnSet: true}
	a.openFileWithOptions(p, path, gfx.ID{}, documentOpenOptions{
		quietMissing: true,
		stale: func() bool {
			return a.project != p ||
				p.debug.revealSeq != seq ||
				p.debug.activeSession() != session ||
				p.debug.state != "paused"
		},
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
	frameIndex := p.debug.vars.frame
	if frameIndex < 0 || frameIndex >= len(p.debug.frames) {
		frameIndex = 0
	}
	a.revealDebugFrame(p, active, p.debug.frames[frameIndex])
}
