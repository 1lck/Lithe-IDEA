package settingswindow

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/keymapimport"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/ui"
)

var errKeymapImportConflict = errors.New("shortcut import has conflicts")
var errKeymapImportSkipped = errors.New("shortcut import contains rules that cannot be imported")
var errKeymapImportStale = errors.New("shortcut settings changed after preview")

type keymapImportWork struct {
	Path, Format, Name   string
	PluginID, ProviderID string
	ImportProvider       func(ctx context.Context, pluginID, providerID, sourceDir string, commandIDs []string) (PluginKeymapImportResult, error)
	PluginResult         PluginKeymapImportResult
	Snapshot             keymapimport.Snapshot
	State                core.KeymapSchemes
	Current              shortcuts.Overrides
	Apply                bool
}
type keymapImportResult struct {
	Path         string
	Snapshot     keymapimport.Snapshot
	PluginResult PluginKeymapImportResult
	Preview      keymapimport.Preview
	Scheme       core.KeymapSchemeResult
}

// The effect key owns all request inputs; cancellation or a new request cannot
// race with mutable window fields. Results are published only on the window thread.
type keymapImportState struct {
	open, busy, ready bool
	gen               int
	format            string
	name              ui.Field
	request           *keymapImportWork
	effect            *ui.EffectState[keymapImportResult, *keymapImportWork]
	result            keymapImportResult
	failure           error
	rows              ui.ListState
	providers         []KeymapImportProvider
	providersLoaded   bool
	providersGen      int
	providersEffect   *ui.EffectState[[]KeymapImportProvider, int]
}

func pluginKeymapSource(pluginID, providerID string) string {
	return "plugin:" + pluginID + "/" + providerID
}

func parsePluginKeymapSource(format string) (pluginID, providerID string, ok bool) {
	rest, found := strings.CutPrefix(format, "plugin:")
	if !found {
		return "", "", false
	}
	pluginID, providerID, found = strings.Cut(rest, "/")
	if !found || pluginID == "" || providerID == "" || strings.Contains(providerID, "/") {
		return "", "", false
	}
	return pluginID, providerID, true
}

func catalogCommandIDs(catalog []keymapimport.Action) []string {
	ids := make([]string, len(catalog))
	for i, action := range catalog {
		ids[i] = action.ID
	}
	return ids
}

func activeKeymapChanges(state core.KeymapSchemes, fallback shortcuts.Overrides) shortcuts.Overrides {
	for _, scheme := range state.Schemes {
		if scheme.ID == state.Active {
			return shortcuts.Overrides(scheme.Bindings)
		}
	}
	return fallback
}

func keymapCatalog(current, changes shortcuts.Overrides) []keymapimport.Action {
	actions := shortcuts.All()
	result := make([]keymapimport.Action, 0, len(actions))
	for _, action := range actions {
		keys := make([]string, 0)
		for _, key := range current.Effective(action) {
			keys = append(keys, shortcuts.Encode(key))
		}
		result = append(result, keymapimport.Action{
			ID:         action.ID,
			Customized: changes.Changed(action.ID),
			Preserved:  current.Changed(action.ID),
			Keys:       keys,
		})
	}
	return result
}

func runKeymapImport(ctx context.Context, work *keymapImportWork) (keymapImportResult, error) {
	timeout := 5 * time.Second
	if _, _, isPlugin := parsePluginKeymapSource(work.Format); isPlugin {
		timeout = 60 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var result keymapImportResult
	var err error
	catalog := keymapCatalog(work.Current, activeKeymapChanges(work.State, work.Current))
	if pluginID, providerID, isPlugin := parsePluginKeymapSource(work.Format); isPlugin {
		if work.Apply {
			if work.PluginResult.Revalidate == nil {
				return result, keymapimport.ErrChanged
			}
			if err = work.PluginResult.Revalidate(ctx); err != nil {
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					return result, err
				}
				return result, keymapimport.ErrChanged
			}
			result.PluginResult = work.PluginResult
		} else {
			if work.ImportProvider == nil {
				return result, keymapimport.ErrSource
			}
			result.PluginResult, err = work.ImportProvider(ctx, pluginID, providerID, work.Path, catalogCommandIDs(catalog))
			if err != nil {
				return result, err
			}
		}
		result.Path = result.PluginResult.Path
		result.Preview, err = keymapimport.PlanDecoded(ctx, core.NewClient(), result.PluginResult.Incoming, catalog)
	} else {
		if work.Apply {
			result.Snapshot = work.Snapshot
			if err = result.Snapshot.Revalidate(ctx); err != nil {
				return result, err
			}
		} else {
			result.Snapshot, err = keymapimport.Read(ctx, work.Path)
			if err != nil {
				return result, err
			}
		}
		result.Path = result.Snapshot.Path()
		result.Preview, err = keymapimport.Parse(ctx, work.Format, result.Snapshot.Content(), catalog)
	}
	if err != nil || !work.Apply {
		return result, err
	}
	if len(result.Preview.Conflicts) != 0 {
		return result, errKeymapImportConflict
	}
	if len(result.Preview.Imported) == 0 {
		return result, keymapimport.ErrSource
	}
	var id [16]byte
	if _, err = rand.Read(id[:]); err != nil {
		return result, err
	}
	// Both reducer steps are local values. Publish only the completed result, so a
	// failed name validation/update cannot create a partial scheme in user settings.
	copied, err := core.NewClient().ReduceKeymapSchemes(ctx, core.KeymapSchemeRequest{State: work.State, Current: work.Current, Operation: "saveAs", ID: hex.EncodeToString(id[:]), Name: work.Name})
	if err != nil {
		return result, err
	}
	bindings := result.Preview.Proposal
	if bindings == nil {
		bindings = shortcuts.Overrides{}
	}
	result.Scheme, err = core.NewClient().ReduceKeymapSchemes(ctx, core.KeymapSchemeRequest{State: copied.State, Operation: "update", Bindings: bindings})
	return result, err
}

func (w *window) startKeymapImport(work *keymapImportWork) {
	s := &w.keyImport
	if s.busy || w.sess.finished.Load() {
		return
	}
	if s.effect == nil {
		s.effect = ui.NewEffectKeyed[keymapImportResult, *keymapImportWork](runKeymapImport)
	}
	s.request, s.busy, s.failure, s.ready = work, true, nil, false
	// File selection completes after declaration; wake the idle page so it can
	// declare and start this request instead of waiting for another user event.
	w.inv.Invalidate()
}

func (w *window) takeKeymapImport() {
	s := &w.keyImport
	if s.effect == nil {
		return
	}
	result, err, ok := s.effect.Take()
	if !ok || !s.open || s.request == nil {
		return
	}
	w.finishKeymapImport(result, err)
}

func (w *window) finishKeymapImport(result keymapImportResult, err error) {
	s := &w.keyImport
	if !s.open || s.request == nil || w.sess.finished.Load() {
		return
	}
	s.busy = false
	if err == nil && (!reflect.DeepEqual(w.sess.values.Keymap, s.request.Current) || !reflect.DeepEqual(w.sess.values.KeymapSchemes, s.request.State)) {
		err = errKeymapImportStale
	}
	if err != nil {
		s.failure, s.ready = err, false
		w.reportEssentialsFailure("keymap_import", err)
		return
	}
	s.result, s.ready = result, true
	if s.request.Apply {
		w.applyScheme(result.Scheme)
		if set := w.ctrl.opts.SetKeymapSchemes; set != nil {
			set(result.Scheme)
		}
		w.closeKeymapImport()
	} else if len(result.Preview.Conflicts) > 0 {
		w.reportEssentialsFailure("keymap_import", errKeymapImportConflict)
	} else if len(result.Preview.Skipped) > 0 || result.Preview.Inherited {
		w.reportEssentialsFailure("keymap_import", errKeymapImportSkipped)
	}
}

// cloneImportInputs makes a stable background snapshot, including empty vs nil maps.
func (w *window) keymapImportInputs() (core.KeymapSchemes, shortcuts.Overrides) {
	state := w.sess.values.KeymapSchemes
	state.Schemes = append([]core.KeymapScheme(nil), state.Schemes...)
	clone := func(source map[string][]string) map[string][]string {
		if source == nil {
			return nil
		}
		result := make(map[string][]string, len(source))
		for key, value := range source {
			result[key] = slices.Clone(value)
		}
		return result
	}
	for i := range state.Schemes {
		state.Schemes[i].Bindings = clone(state.Schemes[i].Bindings)
	}
	return state, shortcuts.Overrides(clone(w.sess.values.Keymap))
}

func (w *window) takeKeymapImportProviders() {
	s := &w.keyImport
	if s.providersEffect == nil {
		return
	}
	providers, _, ok := s.providersEffect.Take()
	if !ok || !s.open || w.sess.finished.Load() {
		return
	}
	s.providersLoaded = true
	if len(providers) > 0 {
		s.providers = providers
	}
	w.inv.Invalidate()
}

func (w *window) closeKeymapImport() {
	s := &w.keyImport
	s.gen++
	s.open, s.ready, s.busy = false, false, false
	s.request = nil
	s.result = keymapImportResult{}
	// Disappearing from declareWork cancels the page-owned effect. Drop our
	// reference too, so its captured source bytes are released after it stops.
	s.effect = nil
	s.providers = nil
	s.providersLoaded = false
	s.providersEffect = nil
	s.providersGen++
}
