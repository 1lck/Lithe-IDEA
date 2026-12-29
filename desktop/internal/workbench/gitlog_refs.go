package workbench

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

// References and trees are immutable once published. The address of a section
// itself stays the same across loads, even when every branch has changed.
type logSliceKey[T any] struct {
	first *T
	count int
}

func logSliceOf[T any](items []T) logSliceKey[T] {
	if len(items) == 0 {
		return logSliceKey[T]{}
	}
	return logSliceKey[T]{&items[0], len(items)}
}

type logRefSource struct {
	all      logSliceKey[core.GitReference]
	sections [3]logSliceKey[core.GitReference]
}

func logReferenceSource(refs core.GitReferences, sections *[3]logSection) logRefSource {
	source := logRefSource{all: logSliceOf(refs.References)}
	for i := range sections {
		source.sections[i] = logSliceOf(sections[i].refs)
	}
	return source
}

// One ordinal per reference, in section order (not the filtered tree's order).
// Only the walked repository needs an index, not each nested tree or popup.
type logRefIndex struct {
	source  logRefSource
	byName  map[string]int
	current *core.GitReference
}

func indexLogReferences(refs core.GitReferences, sections *[3]logSection) *logRefIndex {
	index := &logRefIndex{
		source: logReferenceSource(refs, sections),
		byName: make(map[string]int, sectionRefCount(sections)),
	}
	for i := range refs.References {
		if r := &refs.References[i]; r.Kind == "local" && r.IsCurrent {
			index.current = r
			break
		}
	}
	base := 0
	for i := range sections {
		refs := sections[i].refs
		for j := range refs {
			index.byName[refs[j].FullName] = base + j
		}
		base += len(refs)
	}
	return index
}

func (l *gitLogState) referenceIndex() *logRefIndex {
	if l.refIndex == nil || l.refIndex.source != logReferenceSource(l.refs, &l.sections) {
		l.refIndex = indexLogReferences(l.refs, &l.sections)
	}
	return l.refIndex
}

func (l *gitLogState) referenceAt(ordinal int) core.GitReference {
	for i := range l.sections {
		refs := l.sections[i].refs
		if ordinal < len(refs) {
			return refs[ordinal]
		}
		ordinal -= len(refs)
	}
	return core.GitReference{}
}

// Keep just the last projection. Selection and marks are read by refNode at
// paint time. Folds, preferences and nested publications invalidate explicitly.
type logRefRowsKey struct {
	project                       *project
	text                          *i18n.Messages
	query, active, root           string
	workspace, own, favoritesOnly bool
	dark                          bool
	color                         gfx.Color
	source                        logRefSource
	trees                         [3]logSliceKey[core.ReferenceTreeNode]
}

func (a *App) logRefRowsKey(p *project, query string) logRefRowsKey {
	l := &p.log
	key := logRefRowsKey{
		project: p, text: a.text, query: query, active: p.nested.logRepo,
		root: p.git.status.RepositoryRoot, workspace: p.workspaceMode(), own: p.git.isRepository(),
		favoritesOnly: l.favoritesOnly, dark: a.colors.Dark, color: a.colors.Text,
		source: logReferenceSource(l.refs, &l.sections),
	}
	for i := range l.sections {
		key.trees[i] = logSliceOf(l.sections[i].nodes)
	}
	return key
}

func (v *logView) invalidateRefRows() {
	v.refKey = logRefRowsKey{}
}

func (v *logView) releaseRefRows() {
	v.invalidateRefRows()
	v.refItems, v.refShown, v.refSel = nil, 0, ""
}
