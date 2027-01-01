package workbench

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugindiag"
)

// A publication belongs to one synchronization lifetime. In particular an
// unversioned update must supersede, not inherit, an earlier verified result.
type documentPublication struct {
	set     *plugindiag.Set
	file    string
	version int64
}

// The window owns the channel. A waiting reader never blocks the editor and
// leaves no callback or goroutine behind on timeout or project close.
func (s *documentSync) signalChange() {
	if s.changed != nil {
		close(s.changed)
		s.changed = nil
	}
}

func (s *documentSync) nextChange() <-chan struct{} {
	if s.changed == nil {
		s.changed = make(chan struct{})
	}
	return s.changed
}

func canCheckDiskDocument(d *document) bool {
	return d != nil && d.view != nil && !d.virtual && !d.scratch && !d.large &&
		!d.needsCodec() && !d.dirty() && !d.saving && !d.conflicted &&
		!d.recreateMissing && !d.caretView().IsComposing()
}

type documentDiagnostics struct {
	text        rope.Rope
	publication *documentPublication
	version     int64
	changed     <-chan struct{}
}

// Check an existing session. Reading a file never opens a tab, starts a tool,
// saves a dirty buffer, or brings a detached language server back to life.
func (a *App) currentDocumentDiagnostics(d *document, server *pluginServer) documentDiagnostics {
	s := &d.sync
	if !canCheckDiskDocument(d) || d.checkFailed {
		return documentDiagnostics{}
	}
	if d.checking || d.checkPending || !a.semanticDocumentReady(d) {
		return documentDiagnostics{changed: s.nextChange()}
	}
	if server == nil || s.pluginID != server.session.PluginID {
		return documentDiagnostics{}
	}
	version, ok := server.session.Documents.Version(s.uri)
	if !ok || version <= 0 {
		return documentDiagnostics{}
	}
	pub := s.publication
	if pub == nil || pub.set != a.pluginDiagnostics[s.pluginID] || (pub.version > 0 && pub.version != version) {
		return documentDiagnostics{changed: s.nextChange()}
	}
	if pub.version <= 0 {
		return documentDiagnostics{}
	}
	return documentDiagnostics{text: d.view.TextSnapshot(), publication: pub, version: version}
}
