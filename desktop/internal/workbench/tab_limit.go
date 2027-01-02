package workbench

import (
	"context"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// The editor keeps at most the user's number of file tabs open (Settings › Editor). Core owns
// the rule (editor.tabLimit.resolve, editor.tabLimit.plan): the default limit, which documents
// count, which are spared and in which order the rest close. The window reports each open
// document's facts and closes exactly the documents Core names. Documents without a tab and
// terminals do not count.

// tabLimitOperation names a failure of the tab limit in the log.
const tabLimitOperation = "editor_tab_limit"

type tabLimitKernel interface {
	ResolveTabLimit(context.Context, core.TabLimitStored) (core.TabLimit, error)
	PlanTabLimit(context.Context, core.TabLimitPlanRequest) (core.TabLimitPlan, error)
}

// touchDocument marks document id as the most recently used.
func (p *project) touchDocument(id int) {
	if d := p.docs.find(id); d != nil {
		p.docs.clock++
		d.used = p.docs.clock
	}
}

// storedTabLimit is the tab limit as the settings hold it.
func (a *App) storedTabLimit() core.TabLimitStored {
	return core.TabLimitStored{Limit: a.settings.EditorTabLimit, Policy: a.settings.EditorTabPolicy}
}

// resolveTabLimit asks Core for the effective tab limit; ok is false when it could not answer,
// which is logged.
func (a *App) resolveTabLimit(stored core.TabLimitStored) (core.TabLimit, bool) {
	kernel, ok := a.kernel.(tabLimitKernel)
	if !ok {
		return core.TabLimit{}, false
	}
	ctx, cancel := context.WithTimeout(a.operationContext(context.Background()), kernelCallTimeout)
	defer cancel()
	resolved, err := kernel.ResolveTabLimit(ctx, stored)
	if err != nil {
		a.backgroundFailed(tabLimitOperation, err)
		return core.TabLimit{}, false
	}
	return resolved, true
}

// setTabLimit stores the limit and policy the Settings window chose, a default as unset, and
// applies the limit to the open project.
func (a *App) setTabLimit(limit int, policy string) {
	stored := core.TabLimitStored{Limit: &limit, Policy: policy}
	if resolved, ok := a.resolveTabLimit(stored); ok {
		if limit == resolved.DefaultLimit {
			stored.Limit = nil
		}
		if policy == resolved.DefaultPolicy {
			stored.Policy = ""
		}
	}
	a.settings.EditorTabLimit, a.settings.EditorTabPolicy = stored.Limit, stored.Policy
	a.saveSettings()
	if p := a.project; p != nil {
		a.enforceTabLimit(p, p.selectedDocument(p.docs.group))
	}
}

// enforceTabLimit closes the documents Core picks so the open file tabs fit the limit, sparing
// keep.
func (a *App) enforceTabLimit(p *project, keep *document) {
	kernel, ok := a.kernel.(tabLimitKernel)
	if !ok {
		return
	}
	request := core.TabLimitPlanRequest{
		TabLimitStored: a.storedTabLimit(),
		Documents:      make([]core.TabLimitDocument, 0, len(p.docs.list)),
	}
	if keep != nil {
		id := keep.id
		request.Keep = &id
	}
	for _, d := range p.docs.list {
		request.Documents = append(request.Documents, core.TabLimitDocument{
			ID:        d.id,
			LastUsed:  d.used,
			Tabbed:    !d.tabless,
			Pinned:    !d.tabless && p.documentPinned(d),
			Dirty:     d.custom.view.nativeInputPending() || d.dirty(),
			Saving:    d.saving,
			Composing: d.view.IsComposing() || d.custom.view.composing(),
		})
	}
	ctx, cancel := context.WithTimeout(a.operationContext(context.Background()), kernelCallTimeout)
	defer cancel()
	plan, err := kernel.PlanTabLimit(ctx, request)
	if err != nil {
		a.backgroundFailed(tabLimitOperation, err)
		return
	}
	for _, id := range plan.Close {
		if d := p.docs.find(id); d != nil {
			a.removeDocument(p, d)
		}
	}
}
