package workbench

import (
	"context"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/plugindiag"
)

// The query projection decides whether the observations justify a verified document result.
// An empty diagnostic list without the receipt and the disk comparison is not proof.
type workspaceCheckResult struct {
	workspaceQueryResult
	Pending           bool  `json:"pending,omitempty"`
	DocumentVersion   int64 `json:"documentVersion,omitempty"`
	DiagnosticVersion int64 `json:"diagnosticVersion,omitempty"`
	DiskMatches       bool  `json:"diskMatches,omitempty"`
}

func unavailableDocumentCheck() workspaceCheckResult {
	return workspaceCheckResult{workspaceQueryResult: workspaceQueryResult{Items: []workspaceQueryItem{}}}
}

func pendingDocumentCheck() workspaceCheckResult {
	r := unavailableDocumentCheck()
	r.Pending = true
	return r
}

// Only enter the ordinary external-change workflow for a clean, open document.
// The two reads use the workspace's no-follow boundary. The second one keeps
// another external edit during the wait from turning the old result into a pass.
func (a *App) workspaceCheckDiskChanges(ctx context.Context, conn *workspaceAccess, scope workspaceQueryScope, q workspaceQuery) any {
	read := func() *string {
		file, err := a.kernel.ReadWorkspaceFile(ctx, scope.root, q.Path, nil)
		if err != nil {
			if ctx.Err() == nil {
				a.backgroundFailedIn(ctx, "ide_query_read", documentLogError(err))
			}
			return nil
		}
		if file.IsTruncated {
			return nil
		}
		return file.Text
	}
	target := read()
	if ctx.Err() != nil {
		return workspaceActionTimeout()
	}
	if target == nil {
		return unavailableDocumentCheck()
	}
	changed := !scope.text.EqualBytes([]byte(*target))
	deadline := time.Now().Add(time.Duration(q.WaitMilliseconds) * time.Millisecond)
	// Recheck authorization and lifetime on every window turn, including
	// after the disk read and before returning any language-service results.
	onDocument := func(fn func(*project, *document) any) any {
		return a.onWorkspaceProject(ctx, conn, func(p *project) any {
			if p != scope.project || !p.trust.allowed() || p.trust.revision != scope.trust {
				return workspaceActionFailure("WORKSPACE_CLOSED", "The authorized workspace changed")
			}
			d := p.docs.byPath(scope.file)
			if d != scope.document || !canCheckDiskDocument(d) || d.sync.generation != scope.generation {
				return unavailableDocumentCheck()
			}
			server, ok := a.semanticServer(d)
			if !ok || server != scope.server {
				return unavailableDocumentCheck()
			}
			if p.build.operation != nil || !server.isReady() || server.preparingProject {
				return pendingDocumentCheck()
			}
			return fn(p, d)
		})
	}
	for {
		refresh := changed
		observation := onDocument(func(p *project, d *document) any {
			if refresh {
				d.checkPending = true
				a.scheduleDocumentChecks(p)
			}
			return a.currentDocumentDiagnostics(d, scope.server)
		})
		changed = false
		current, ok := observation.(documentDiagnostics)
		if !ok {
			return observation
		}
		if current.changed != nil {
			remaining := time.Until(deadline)
			if remaining <= 0 {
				return pendingDocumentCheck()
			}
			timer := time.NewTimer(remaining)
			select {
			case <-ctx.Done():
				timer.Stop()
				return workspaceActionTimeout()
			case <-timer.C:
				return pendingDocumentCheck()
			case <-current.changed:
				timer.Stop()
				continue
			}
		}
		pub := current.publication
		if pub == nil {
			return unavailableDocumentCheck()
		}
		if !current.text.EqualBytes([]byte(*target)) {
			return pendingDocumentCheck()
		}
		out := unavailableDocumentCheck()
		records := pub.set.ForFile(pub.file, plugindiag.SeverityError, q.Limit+1)
		out.addDiagnostics(q.Path, records, q.Limit)
		confirmed := read()
		if ctx.Err() != nil {
			return workspaceActionTimeout()
		}
		if confirmed == nil {
			return unavailableDocumentCheck()
		}
		if *confirmed != *target {
			return pendingDocumentCheck()
		}
		return onDocument(func(_ *project, d *document) any {
			final := a.currentDocumentDiagnostics(d, scope.server)
			if final.publication != pub || final.version != current.version || !final.text.Same(current.text) {
				return pendingDocumentCheck()
			}
			out.Available, out.DiskMatches = true, true
			out.DocumentVersion, out.DiagnosticVersion = current.version, pub.version
			return out
		})
	}
}
