package settingswindow

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/configfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

// OpenProjectStructure owns a native window separate from Settings. Opening one
// never changes the selection, scroll position or drafts of the other.
func (c *Controller) OpenProjectStructure(application *app.Application, current Values) error {
	c.mu.Lock()
	open := c.structure
	if open != nil {
		win := open.win
		open.inv.Invalidate()
		c.mu.Unlock()
		win.Show()
		return nil
	}
	c.mu.Unlock()
	w := newStructureWindow(c, current)
	win, err := application.OpenWindow(w.config(), nil)
	if err != nil {
		return err
	}
	c.mu.Lock()
	w.win = win
	c.structure = w
	c.mu.Unlock()
	w.watchSystem()
	return nil
}

// CloseProjectStructure ends the window when its workspace is detached.
func (c *Controller) CloseProjectStructure() {
	c.mu.Lock()
	current := c.structure
	c.mu.Unlock()
	if current != nil && current.win != nil {
		current.win.Close()
	}
}

const (
	structureProject = -1
	structureSDKs    = -2
)

// Each entry represents one explicitly declared source editor. Two actions from
// one plugin can keep independent drafts and independent readback snapshots.
type structureEntry struct {
	title  string
	action core.PluginSettingAction
	editor pluginservice.SettingsEditor
	form   *pluginSettingsForm
}

type projectStructure struct {
	catalog    *ui.EffectState[[]structureEntry, int]
	generation int
	loaded     bool
	failed     error
	entries    []structureEntry
	selected   int
	saving     int
	closing    bool
	changed    bool
}

func newStructureWindow(c *Controller, current Values) *window {
	current.Window = WindowState{}
	w := newWindow(c, current)
	w.toolchains.setScope(scopeProject)
	w.structure = &projectStructure{selected: structureProject, saving: -1, generation: 1}
	w.structure.catalog = ui.NewEffect[[]structureEntry, int](func(parent context.Context) ([]structureEntry, error) {
		ctx, cancel := context.WithTimeout(parent, 30*time.Second)
		defer cancel()
		language := i18n.English
		if c.opts.Language != nil {
			language = c.opts.Language()
		}
		return readStructureEntries(ctx, c.opts, language)
	})
	return w
}

// Native build-file editors stay under their own build tool. A compiler
// page alone does not identify a language-level project editor.
func structureAction(a core.PluginSettingAction) bool {
	if a.SourceEditor == nil || a.SourceEditor.BuildSystemID != "" {
		return false
	}
	return a.SourceEditor.LanguageID != "" || a.Page != nil && (a.Page.CompilerID != "" || a.Page.LanguageID != "")
}

// Use the enabled contributors Core placed on language and compiler pages.
// Reading their declarations neither runs a plugin function nor prepares a
// runtime. The selected action goes through the normal action/confirmation path.
func readStructureEntries(ctx context.Context, opts Options, language i18n.Language) ([]structureEntry, error) {
	_, actions := opts.PluginSettings.(PluginSettingsActionLoader)
	_, sources := opts.PluginSettings.(PluginSourceSettingsLoader)
	if opts.SettingsPages == nil || !actions || !sources {
		return nil, nil
	}
	pages, err := opts.SettingsPages(ctx, language)
	var entries []structureEntry
	seen := make(map[string]bool)
	failures := []error{err}
	for _, page := range pages {
		if page.Kind != "language" && page.Kind != "compiler" {
			continue
		}
		for _, owner := range page.Contributors {
			if seen[owner.PluginID] || !slices.ContainsFunc(owner.Sections, func(s core.PluginSettingsSection) bool { return len(s.Actions) > 0 }) {
				continue
			}
			seen[owner.PluginID] = true
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			editor, err := opts.PluginSettings.Load(ctx, owner.PluginID, language)
			if err != nil {
				failures = append(failures, err)
				continue
			}
			state := editor.Snapshot.State
			if state.PluginID != owner.PluginID || state.Metadata.Version != owner.Version {
				failures = append(failures, configfile.ErrConflict)
				continue
			}
			for index, a := range state.Actions {
				if !structureAction(a) {
					continue
				}
				title := a.Title
				// Section references retain manifest keys. Core localizes the
				// projected heading and binds it to its action indexes.
				for _, section := range state.Sections {
					if section.Title != "" && len(section.Actions) == 1 && section.Actions[0] == index {
						title = section.Title
						break
					}
				}
				entries = append(entries, structureEntry{title: title, action: a, editor: editor})
			}
		}
	}
	// Put module editors ahead of compiler-specific forms. Keep the provider's
	// order within each group and qualify duplicate labels with their owner.
	slices.SortStableFunc(entries, func(a, b structureEntry) int {
		compiler := func(e structureEntry) int {
			if e.action.Page != nil && e.action.Page.CompilerID != "" {
				return 1
			}
			return 0
		}
		return compiler(a) - compiler(b)
	})
	counts := make(map[string]int)
	for _, e := range entries {
		counts[e.title]++
	}
	for i, e := range entries {
		if counts[e.title] > 1 {
			entries[i].title = e.title + " · " + e.editor.Snapshot.State.Metadata.DisplayName
		}
	}
	return entries, errors.Join(failures...)
}

func (w *window) selectStructure(at int) {
	s := w.structure
	if at < structureSDKs || at >= len(s.entries) || s.saving >= 0 || w.apply.active() {
		return
	}
	s.selected = at
	if at == structureProject {
		w.toolchains.setScope(scopeProject)
		return
	}
	if at == structureSDKs {
		w.toolchains.setScope(scopeGlobal)
		return
	}
	e := &s.entries[at]
	if e.form == nil {
		p := newPluginSettingsForm(w.ctrl.opts.PluginSettings)
		p.report = w.pluginSettings.report
		p.id, p.loadLanguage = e.editor.Snapshot.State.PluginID, w.marketLanguage()
		p.applyLoad(e.editor, nil)
		e.form = p
		p.act(e.action.ID, false)
	}
	w.pluginSettings = e.form
}

func (s *projectStructure) declare() {
	ui.Effect(s.catalog, s.generation)
	for _, e := range s.entries {
		if e.form != nil {
			e.form.declare()
		}
	}
}

func (s *projectStructure) dirty() int {
	n := 0
	for _, e := range s.entries {
		if p := e.form; p != nil && p.sources != nil {
			n += len(p.sources.pending)
		}
	}
	return n
}

func (s *projectStructure) busy() bool {
	for _, e := range s.entries {
		if p := e.form; p != nil && (p.running || p.sources != nil && p.sources.busy) {
			return true
		}
	}
	return false
}

// A registry or settings change cannot replace an edited baseline. Keep the
// draft visible and let the ordinary native-source conflict check guard Save.
func (s *projectStructure) refresh() {
	if s.saving >= 0 || s.busy() || s.dirty() > 0 {
		s.changed = true
		return
	}
	s.entries = nil
	s.selected = structureProject
	s.loaded, s.changed, s.failed = false, false, nil
	s.generation++
}

func (w *window) collectStructure() {
	s := w.structure
	if entries, err, ok := s.catalog.Take(); ok {
		s.entries, s.failed, s.loaded = entries, err, true
		if err != nil {
			reportSettingsError(w.ctrl.opts, "project_structure_load", err)
		}
	}
	for _, e := range s.entries {
		if e.form != nil {
			e.form.take()
		}
	}
	if s.saving >= 0 {
		p := s.entries[s.saving].form.sources
		if !p.busy {
			at := s.saving
			s.saving = -1
			if p.failed != nil || len(p.pending) > 0 {
				w.selectStructure(at)
			} else {
				w.applyStructure(s.closing)
			}
		}
	}
	if s.changed && !s.busy() && s.dirty() == 0 && !w.apply.active() {
		s.refresh()
	}
	if s.selected == structureProject {
		w.toolchains.setScope(scopeProject)
	}
}

// Save edited source documents one at a time, then use the ordinary SDK writer.
// A conflict stops the sequence on its tab, preserving every unpublished draft.
func (w *window) applyStructure(closeAfter bool) {
	s := w.structure
	if s.saving >= 0 || s.busy() || w.apply.active() {
		return
	}
	for at, e := range s.entries {
		if e.form == nil || e.form.sources == nil || len(e.form.sources.pending) == 0 {
			continue
		}
		w.selectStructure(at)
		p := e.form.sources
		if p.stale {
			return
		}
		s.saving, s.closing = at, closeAfter
		p.start(false)
		return
	}
	w.startApply(closeAfter)
}
