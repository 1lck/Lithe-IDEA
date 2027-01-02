package workbench

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugindiag"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// pluginDiagnosticSet returns the storage of one plugin, making it on first use.
//
// Diagnostics are kept per plugin rather than per workspace so that stopping or
// disabling one server withdraws only what that server published. Core's query
// receives the union of the sets; the owner never appears in its request or
// result.
func (a *App) pluginDiagnosticSet(pluginID string) *plugindiag.Set {
	if a.pluginDiagnostics == nil {
		a.pluginDiagnostics = make(map[string]*plugindiag.Set)
	}
	set := a.pluginDiagnostics[pluginID]
	if set == nil {
		set = plugindiag.NewSet()
		a.pluginDiagnostics[pluginID] = set
	}
	return set
}

// pluginDiagnosticSets returns the stores to read, without allocating when there
// are none.
func (a *App) pluginDiagnosticSets() []*plugindiag.Set {
	if len(a.pluginDiagnostics) == 0 && len(a.buildDiagnostics) == 0 {
		return nil
	}
	sets := make([]*plugindiag.Set, 0, len(a.pluginDiagnostics)+len(a.buildDiagnostics))
	// The union is what Core sees, and Core keeps submission order for ties. A Go
	// map's order is random, so the owners are sorted to make equal diagnostics
	// from two plugins or build instances reach the list in the same order on every query.
	if len(a.pluginDiagnostics) > 0 {
		owners := make([]string, 0, len(a.pluginDiagnostics))
		for owner := range a.pluginDiagnostics {
			owners = append(owners, owner)
		}
		sort.Strings(owners)
		for _, owner := range owners {
			sets = append(sets, a.pluginDiagnostics[owner])
		}
	}
	if len(a.buildDiagnostics) > 0 {
		instances := make([]string, 0, len(a.buildDiagnostics))
		for id := range a.buildDiagnostics {
			instances = append(instances, id)
		}
		sort.Strings(instances)
		for _, id := range instances {
			sets = append(sets, a.buildDiagnostics[id])
		}
	}
	return sets
}

// applyPluginDiagnostics stores the diagnostics one language server published for
// one document.
//
// An empty set clears the document, which is how a server withdraws a problem it
// fixed. A document this window cannot place in the workspace is dropped: storing
// it under a path the user cannot open would only add a marker nobody can reach.
func (a *App) applyPluginDiagnostics(pluginID string, event core.PluginDiagnosticsEvent) {
	if a.plugins == nil || pluginID == "" {
		return
	}
	resolve := a.pluginDocumentResolver()
	fileKey, ok := pluginservice.FileKeyFor(event.URI, resolve)
	if !ok {
		return
	}
	// A versioned publication can be queued on the window thread when its tab
	// closes. Only an unversioned report can describe an unopened file.
	d := a.project.docs.byPath(fileKey)
	if event.Version != nil {
		if d == nil || d.sync.pluginID != pluginID {
			return
		}
		server, owner := a.documentSyncServer(d)
		if server == nil || owner != pluginID {
			return
		}
		// Until the call returns, the tracker may still hold the previous
		// version. Keep one complete batch and validate it after success.
		if d.sync.running {
			if len(event.Diagnostics) > plugindiag.MaxDiagnosticsPerFile {
				a.backgroundFailed("plugin_diagnostics", plugindiag.ErrTooMany)
				return
			}
			if pending := d.sync.pendingDiagnostics; pending == nil || *pending.Version <= *event.Version {
				d.sync.pendingDiagnostics = &event
			}
			return
		}
		current, tracked := server.session.Documents.Version(event.URI)
		if !a.semanticDocumentReady(d) || !tracked || current != *event.Version {
			return
		}
	}
	records := pluginservice.DiagnosticsFromEvent(event, resolve)
	set := a.pluginDiagnosticSet(pluginID)
	if err := set.Replace(fileKey, records); err != nil {
		a.backgroundFailed("plugin_diagnostics", err)
		return
	}
	if d != nil && d.sync.pluginID == pluginID {
		// An unversioned replacement or withdrawal also supersedes a queued batch.
		d.sync.pendingDiagnostics = nil
		d.sync.versionedDiagnostics = event.Version != nil && len(records) > 0
	}
	a.storeRawPluginDiagnostics(pluginID, fileKey, event.Diagnostics)
	a.refreshDocumentMarkers(fileKey)
	a.markProblemsChanged()
}

// refreshDocumentMarkers redraws one open document's underlines.
//
// A document that is not open has nothing to draw: its diagnostics stay in the set
// so the markers appear when it is opened.
func (a *App) refreshDocumentMarkers(path string) {
	if a.project == nil {
		return
	}
	document := a.project.docs.byPath(path)
	if document == nil {
		return
	}
	a.projectDocumentMarkers(document)
}

// documentMarkers turns every server's stored diagnostics of one file into view
// markers.
//
// A diagnostic that spans lines underlines only its first cell: the view draws one
// row at a time, and an underline that crossed rows would need the range of every
// row it covers.
func (a *App) documentMarkers(path string) []editorview.Marker {
	if len(a.pluginDiagnostics) == 0 && len(a.buildDiagnostics) == 0 {
		return nil
	}
	var markers []editorview.Marker
	for _, set := range a.pluginDiagnosticSets() {
		for _, record := range set.ForFile(path) {
			end := record.Column + 1
			if record.EndLine == record.Line && record.EndColumn > record.Column {
				end = record.EndColumn
			}
			markers = append(markers, editorview.Marker{
				Line:     record.Line,
				Start:    record.Column,
				End:      end,
				Severity: markerSeverity(record.Severity),
			})
		}
	}
	return markers
}

// markerSeverity maps a stored severity onto the colour the view draws.
func markerSeverity(severity plugindiag.Severity) editorview.MarkerSeverity {
	switch severity {
	case plugindiag.SeverityError:
		return editorview.MarkerError
	case plugindiag.SeverityWarning:
		return editorview.MarkerWarning
	default:
		return editorview.MarkerInfo
	}
}

// clearPluginDiagnostics withdraws everything one plugin's server published.
// Other plugins' diagnostics for the same files stay.
func (a *App) clearPluginDiagnostics(pluginID string) {
	a.clearRawPluginDiagnostics(pluginID)
	if a.pluginDiagnostics == nil {
		return
	}
	if _, present := a.pluginDiagnostics[pluginID]; !present {
		return
	}
	delete(a.pluginDiagnostics, pluginID)
	if len(a.pluginDiagnostics) == 0 {
		a.pluginDiagnostics = nil
	}
	a.refreshOpenDocumentMarkers()
	a.markProblemsChanged()
}

// clearPluginFileDiagnostics withdraws one plugin's diagnostics for one file,
// which is what closing the document in its session means for the Problems list.
func (a *App) clearPluginFileDiagnostics(pluginID, fileKey string) {
	a.clearRawPluginFileDiagnostics(pluginID, fileKey)
	if a.pluginDiagnostics == nil || fileKey == "" {
		return
	}
	set := a.pluginDiagnostics[pluginID]
	if set == nil {
		return
	}
	set.Clear(fileKey)
	a.refreshDocumentMarkers(fileKey)
	a.markProblemsChanged()
}

// clearAllPluginDiagnostics drops every server's and build instance's
// diagnostics, for a project switch or close.
func (a *App) clearAllPluginDiagnostics() {
	a.clearAllRawPluginDiagnostics()
	if a.pluginDiagnostics == nil && a.buildDiagnostics == nil {
		return
	}
	a.pluginDiagnostics = nil
	a.buildDiagnostics = nil
	a.refreshOpenDocumentMarkers()
	a.markProblemsChanged()
}

// refreshOpenDocumentMarkers redraws the files that are open after a store was
// replaced whole.
func (a *App) refreshOpenDocumentMarkers() {
	if a.project == nil {
		return
	}
	for _, document := range a.project.docs.list {
		a.projectDocumentMarkers(document)
	}
}

// pluginDocumentResolver places a document identity inside the open project.
//
// Core resolves a document to its own spelling, and a server may report a URI or a
// path, so both shapes are accepted. A document outside the project is refused.
func (a *App) pluginDocumentResolver() pluginservice.Resolver {
	root := ""
	owner := context.Background()
	if a.project != nil {
		root = a.project.root
		if a.project.ctx != nil {
			owner = a.project.ctx
		}
	}
	// The two diagnostics projections ask for the same URI. Cache only the last
	// result within this event, avoiding a second C ABI call without retaining a
	// workspace-wide identity cache that could outlive its source.
	var last string
	var identity *core.PluginDocumentIdentity
	loaded := false
	return func(uri string) (string, string, bool) {
		if root == "" || uri == "" {
			return "", "", false
		}
		if !loaded || last != uri {
			ctx, cancel := context.WithTimeout(owner, kernelCallTimeout)
			result, err := a.kernel.ResolvePluginDocumentIdentity(ctx, root, uri, "auto")
			cancel()
			identity, last, loaded = result, uri, true
			if err != nil {
				// log-exempt: 用户取消：关闭工作区后迟到的诊断不再需要归属。
				if !errors.Is(err, context.Canceled) {
					a.backgroundFailed("plugin_diagnostic_identity", err)
				}
				identity = nil
			}
		}
		if identity == nil {
			return "", "", false
		}
		return identity.Path, identity.RelativePath, true
	}
}

// pluginDiagnosticCounts reports how many problems every plugin published for the
// open project has, summed by severity.
func (a *App) pluginDiagnosticCounts() map[plugindiag.Severity]int {
	if len(a.pluginDiagnostics) == 0 && len(a.buildDiagnostics) == 0 {
		return nil
	}
	counts := make(map[plugindiag.Severity]int, 4)
	for _, set := range a.pluginDiagnosticSets() {
		for severity, count := range set.Counts() {
			counts[severity] += count
		}
	}
	return counts
}

// pluginProblemCount reports how many problems the open project has in total.
func (a *App) pluginProblemCount() int {
	total := 0
	for _, count := range a.pluginDiagnosticCounts() {
		total += count
	}
	return total
}

// Capture immutable text and diagnostics on the owner thread. Geometry that
// scans a long line belongs to a cancellable worker, never painting or input.
func (a *App) projectDocumentMarkers(document *document) {
	if document.markerCancel != nil {
		document.markerCancel()
		document.markerCancel = nil
	}
	document.markerGeneration++
	generation, revision := document.markerGeneration, document.view.Revision()
	text, markers := document.view.TextSnapshot(), a.documentMarkers(document.path)
	// The editable preview of the document shows the same text, so the markers' geometry is its
	// too; its revision is its own.
	preview, previewRevision := a.documentPreviewView(document), 0
	if preview != nil {
		previewRevision = preview.Revision()
	}
	if len(markers) == 0 {
		document.view.SetMarkers(nil)
		if preview != nil {
			preview.SetMarkers(nil)
		}
		return
	}
	parent, cancel := context.WithCancel(a.project.ctx)
	document.markerCancel = cancel
	a.background(a.project, 10*time.Second, func(ctx context.Context) func(*App) {
		stop := context.AfterFunc(ctx, cancel)
		defer stop()
		defer cancel()
		projected, err := editorview.ProjectMarkers(parent, text, markers)
		return func(a *App) {
			if document.markerGeneration != generation {
				return
			}
			document.markerCancel = nil
			if err != nil {
				// log-exempt: 用户取消：替换诊断或关闭文档取消旧几何准备。
				if !errors.Is(err, context.Canceled) {
					a.backgroundFailed("diagnostic_geometry", err)
				}
				return
			}
			document.view.SetProjectedMarkers(projected, revision)
			if preview != nil && a.documentPreviewView(document) == preview {
				preview.SetProjectedMarkers(projected, previewRevision)
			}
		}
	})
}
