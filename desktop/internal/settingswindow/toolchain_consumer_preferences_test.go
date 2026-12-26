package settingswindow

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/configfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type fakeConsumerPrefsLoader struct {
	fakeToolchainLoader
	mu      sync.Mutex
	prefs   toolchain.ConsumerPreferencesSnapshot
	loadErr error
	saveErr error
	loads   atomic.Int32
	saves   []toolchain.ConsumerPreferenceEdit
	savedCh chan []toolchain.ConsumerPreferenceEdit
	gate    chan struct{}
}

func newFakeConsumerPrefsLoader(storedKind, storedValue string) *fakeConsumerPrefsLoader {
	projectHome := "/fixture/compiler"
	altHome := "/fixture/compiler-2"
	snap := fixtureSnapshot()
	snap.Tools[0].Effective = snap.Tools[0].Automatic
	snap.Tools[0].Installations = append(snap.Tools[0].Installations, core.ToolchainInstallation{
		Home: altHome, Version: "2.0.0", Provider: "host:system",
	})
	effective := core.ToolchainConsumerPreferences{
		Source: core.ToolchainConsumerPreferenceSource{Kind: "workspace"},
		Fixed:  &core.ToolchainFixed{Home: projectHome},
	}
	if storedKind == "home" {
		effective = core.ToolchainConsumerPreferences{
			Source: core.ToolchainConsumerPreferenceSource{Kind: "workspace"},
			Fixed:  &core.ToolchainFixed{Home: storedValue},
		}
	}
	return &fakeConsumerPrefsLoader{
		fakeToolchainLoader: fakeToolchainLoader{
			snapshot: snap,
			saved:    make(chan []toolchain.Edit, 1),
		},
		prefs: toolchain.ConsumerPreferencesSnapshot{
			Root: snap.Root,
			Entries: []toolchain.ConsumerPreference{{
				ConsumerID:   "dev.lithe.test.build/engine",
				ConsumerName: "Synthetic Engine",
				ToolID:       fixtureTool,
				StoredKind:   storedKind,
				StoredValue:  storedValue,
				Effective:    effective,
			}},
		},
		savedCh: make(chan []toolchain.ConsumerPreferenceEdit, 4),
	}
}

func (f *fakeConsumerPrefsLoader) LoadConsumerPreferences(context.Context) (toolchain.ConsumerPreferencesSnapshot, error) {
	f.loads.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.loadErr != nil {
		return toolchain.ConsumerPreferencesSnapshot{}, f.loadErr
	}
	out := f.prefs
	out.Entries = append([]toolchain.ConsumerPreference(nil), f.prefs.Entries...)
	return out, nil
}

func (f *fakeConsumerPrefsLoader) SaveConsumerPreferences(_ context.Context, snapshot toolchain.ConsumerPreferencesSnapshot, edits []toolchain.ConsumerPreferenceEdit) (toolchain.ConsumerPreferencesSnapshot, error) {
	f.mu.Lock()
	gate := f.gate
	saveErr := f.saveErr
	f.mu.Unlock()
	if gate != nil {
		<-gate
	}
	copied := append([]toolchain.ConsumerPreferenceEdit(nil), edits...)
	f.mu.Lock()
	f.saves = append(f.saves, copied...)
	if saveErr != nil {
		f.mu.Unlock()
		return snapshot, saveErr
	}
	out := f.prefs
	out.Entries = append([]toolchain.ConsumerPreference(nil), f.prefs.Entries...)
	for _, edit := range edits {
		for i := range out.Entries {
			entry := &out.Entries[i]
			if entry.ConsumerID != edit.ConsumerID || entry.ToolID != edit.ToolID {
				continue
			}
			switch {
			case edit.Value == nil:
				entry.StoredKind, entry.StoredValue = "", ""
			case edit.Value.Fixed != nil && edit.Value.Fixed.Home != "":
				entry.StoredKind, entry.StoredValue = "home", edit.Value.Fixed.Home
			case edit.Value.Fixed != nil && edit.Value.Fixed.Executable != "":
				entry.StoredKind, entry.StoredValue = "executable", edit.Value.Fixed.Executable
			case edit.Value.Inherit != "":
				entry.StoredKind, entry.StoredValue = "inherit:"+edit.Value.Inherit, ""
			}
		}
	}
	f.prefs = out
	f.mu.Unlock()
	select {
	case f.savedCh <- copied:
	default:
	}
	return out, nil
}

func openConsumerPrefsWindow(t *testing.T, loader *fakeConsumerPrefsLoader, lang i18n.Language) (*window, *windowDriver) {
	t.Helper()
	w := newWindow(NewController(Options{
		Toolchains: loader,
		Text:       func() *i18n.Messages { return i18n.For(lang) },
		Language:   func() i18n.Language { return lang },
	}), Values{Language: lang.Code()})
	w.sess.page = pageToolchains
	d := openWindow(t, w)
	d.until("toolchains and consumer preferences loaded", func() bool {
		return w.toolchains.current().loaded && w.toolchains.view.ready && !w.toolchains.busy() &&
			(w.toolchains.consumerPrefs.loaded || w.toolchains.consumerPrefs.readFailed != nil)
	})
	d.pump()
	return w, d
}

func TestToolchainConsumerOverridesDraftApplyAndReset(t *testing.T) {
	loader := newFakeConsumerPrefsLoader("", "")
	w, d := openConsumerPrefsWindow(t, loader, i18n.English)

	title := en("desktop.toolchains.consumerOverridesTitle")
	if !d.text(title) {
		t.Fatalf("missing section title %q", title)
	}
	// Effective project value must be parameterized in parentheses (no bare Auto/Inherit).
	wantInherit := i18n.SharedFormat(i18n.English, "desktop.toolchains.consumerInheritProject", map[string]string{
		"value": "1.2.3 · /fixture/compiler",
	})
	if !d.text(wantInherit) {
		t.Fatalf("missing parameterized inherit label %q", wantInherit)
	}
	// Info help button must exist on the section header.
	helpCount := 0
	for _, hit := range d.driver.Snapshot().Hits {
		if hit.Role == gfx.RoleButton && hit.Label == en("native.moreInformation") {
			helpCount++
		}
	}
	if helpCount == 0 {
		t.Fatal("missing info help button on consumer overrides section")
	}

	// Open the consumer override select and choose 2.0.0 · /fixture/compiler-2.
	selectLabel := i18n.SharedFormat(i18n.English, "desktop.toolchains.consumerChoiceLabel", map[string]string{
		"consumer": "Synthetic Engine",
	})
	d.click(selectLabel)
	d.pump()
	d.click("2.0.0 · /fixture/compiler-2")
	d.pump()

	if w.toolchains.consumerPrefs.drafts() != 1 {
		t.Fatalf("drafts = %d, want 1", w.toolchains.consumerPrefs.drafts())
	}
	count, targets := w.buildDrafts(i18n.English)
	if count != 1 || len(targets) != 1 || targets[0] != en("desktop.buildSettings.targetConsumerPreferences") {
		t.Fatalf("buildDrafts = (%d, %v), want target %q", count, targets, en("desktop.buildSettings.targetConsumerPreferences"))
	}
	if len(loader.savedCh) != 0 {
		t.Fatal("changing override select wrote before Apply")
	}

	// Apply persists the draft and disables controls while the save effect is in flight.
	gate := make(chan struct{})
	loader.mu.Lock()
	loader.gate = gate
	loader.mu.Unlock()
	d.click(en("desktop.buildSettings.apply"))
	d.until("consumer override save in flight", func() bool { return w.toolchains.consumerPrefs.saving })
	if !w.toolchains.busy() {
		t.Fatal("expected toolchains.busy() while consumer override save is running")
	}
	if !d.text(en("desktop.toolchains.saving")) {
		t.Fatal("expected top busy saving notice while consumer override save is running")
	}
	for _, hit := range d.driver.Snapshot().Hits {
		if (hit.Label == selectLabel || hit.Label == en("desktop.toolchains.consumerReset")) && !hit.Disabled {
			t.Fatalf("expected control %q to be disabled while saving", hit.Label)
		}
	}
	close(gate)
	d.until("consumer override save completed", func() bool {
		return !w.apply.active() && !w.toolchains.consumerPrefs.saving
	})
	d.pump()

	select {
	case edits := <-loader.savedCh:
		if len(edits) != 1 || edits[0].Value == nil || edits[0].Value.Fixed == nil || edits[0].Value.Fixed.Home != "/fixture/compiler-2" {
			t.Fatalf("saved edits = %+v, want fixed home /fixture/compiler-2", edits)
		}
	default:
		t.Fatal("Apply did not call SaveConsumerPreferences")
	}
	if w.toolchains.consumerPrefs.drafts() != 0 {
		t.Fatalf("drafts after save = %d, want 0", w.toolchains.consumerPrefs.drafts())
	}
	if !d.text(en("desktop.toolchains.consumerOverridden")) {
		t.Fatal("expected Overridden tag after save")
	}

	// Reset button clears the override into a draft and Apply persists a nil edit.
	d.click(en("desktop.toolchains.consumerReset"))
	d.pump()
	if w.toolchains.consumerPrefs.drafts() != 1 {
		t.Fatalf("drafts after Reset = %d, want 1", w.toolchains.consumerPrefs.drafts())
	}
	loader.mu.Lock()
	loader.gate = nil
	loader.mu.Unlock()
	d.click(en("desktop.buildSettings.apply"))
	d.until("reset save completed", func() bool {
		return !w.apply.active() && !w.toolchains.consumerPrefs.saving
	})
	d.pump()
	select {
	case edits := <-loader.savedCh:
		if len(edits) != 1 || edits[0].Value != nil {
			t.Fatalf("reset edits = %+v, want nil Value", edits)
		}
	default:
		t.Fatal("Apply did not send reset edit")
	}
}

func TestToolchainConsumerOverridesConflictAndInvalidSource(t *testing.T) {
	t.Run("conflict keeps draft and shows localized reload notice", func(t *testing.T) {
		loader := newFakeConsumerPrefsLoader("", "")
		loader.saveErr = toolchain.ErrConsumerPreferencesConflict
		w, d := openConsumerPrefsWindow(t, loader, i18n.Chinese)

		selectLabel := i18n.SharedFormat(i18n.Chinese, "desktop.toolchains.consumerChoiceLabel", map[string]string{
			"consumer": "Synthetic Engine",
		})
		d.click(selectLabel)
		d.pump()
		d.click("2.0.0 · /fixture/compiler-2")
		d.pump()
		d.click(i18n.Shared(i18n.Chinese, "desktop.buildSettings.apply"))
		d.until("conflict failure surfaced", func() bool {
			return !w.apply.active() && w.toolchains.consumerPrefs.failed != nil
		})
		d.pump()
		if w.toolchains.consumerPrefs.drafts() != 1 {
			t.Fatalf("conflict cleared draft: drafts = %d", w.toolchains.consumerPrefs.drafts())
		}
		if !d.wrapped(i18n.Shared(i18n.Chinese, "desktop.toolchains.consumerSourceChanged")) {
			t.Fatal("missing localized consumerSourceChanged error notice")
		}
		// Clicking Reload clears the error banner and triggers a fresh load.
		before := loader.loads.Load()
		loader.mu.Lock()
		loader.saveErr = nil
		loader.mu.Unlock()
		d.click(i18n.Shared(i18n.Chinese, "desktop.toolchains.reload"))
		d.until("reloaded consumer preferences", func() bool {
			return loader.loads.Load() > before && !w.toolchains.consumerPrefs.loading
		})
	})

	t.Run("invalid source maps to consumerSourceInvalid notice", func(t *testing.T) {
		loader := newFakeConsumerPrefsLoader("", "")
		loader.loadErr = errors.Join(configfile.ErrEncoding, errors.New("bad utf-8"))
		w, d := openConsumerPrefsWindow(t, loader, i18n.English)
		if w.toolchains.consumerPrefs.readFailed == nil {
			t.Fatal("expected readFailed error")
		}
		if !d.wrapped(en("desktop.toolchains.consumerSourceInvalid")) {
			t.Fatal("missing consumerSourceInvalid error notice")
		}
		if msg := consumerPrefsFailureMessage(i18n.English, &core.Error{Code: core.CodeParseFailed}); msg != en("desktop.toolchains.consumerSourceInvalid") {
			t.Fatalf("CodeParseFailed message = %q, want consumerSourceInvalid", msg)
		}
	})
}

func TestToolchainConsumerOverridesHelpButtonPresent(t *testing.T) {
	loader := newFakeConsumerPrefsLoader("home", "/fixture/compiler-2")
	w, d := openConsumerPrefsWindow(t, loader, i18n.English)
	if !d.text(en("desktop.toolchains.consumerOverridden")) {
		t.Fatal("expected Overridden tag for stored fixed home")
	}
	// Hover the consumer-overrides section's info button and verify its help tooltip text.
	var titleY float32
	for _, label := range d.driver.Snapshot().Labels {
		if label.Value == en("desktop.toolchains.consumerOverridesTitle") {
			titleY = label.Bounds.Y + label.Bounds.Height/2
			break
		}
	}
	if titleY == 0 {
		t.Fatal("missing consumer overrides section title")
	}
	hovered := false
	for _, hit := range d.driver.Snapshot().Hits {
		if hit.Role == gfx.RoleButton && hit.Label == en("native.moreInformation") &&
			titleY >= hit.Bounds.Y-4 && titleY <= hit.Bounds.Y+hit.Bounds.Height+4 {
			if err := d.driver.Move(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
				t.Fatal(err)
			}
			hovered = true
			break
		}
	}
	if !hovered {
		t.Fatal("could not locate info button beside consumer overrides title")
	}
	if err := d.driver.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	var tooltipParts []string
	for _, label := range d.driver.Snapshot().Labels {
		if label.Layer == ui.TooltipLayer {
			tooltipParts = append(tooltipParts, label.Value)
		}
	}
	tooltipText := strings.Join(tooltipParts, " ")
	wantHelp := en("desktop.toolchains.consumerOverridesHelp")
	if !strings.Contains(strings.ReplaceAll(tooltipText, " ", ""), strings.ReplaceAll(wantHelp, " ", "")) {
		t.Fatalf("tooltip text = %q, want %q", tooltipText, wantHelp)
	}
	if got := toolchainEffectiveSummary(i18n.English, toolchainCurrent(&w.toolchains.current().snapshot.Tools[0])); got != "1.2.3 · /fixture/compiler" {
		t.Fatalf("effective summary = %q, want 1.2.3 · /fixture/compiler", got)
	}
}

func TestToolchainConsumerOverridesWorkspaceToolsAndSymbolicLabels(t *testing.T) {
	t.Run("workspace.tools drives both inherit and follow-workspace labels", func(t *testing.T) {
		wsHome := "/fixture/ws-default"
		loader := newFakeConsumerPrefsLoader("home", "/fixture/compiler-2")
		loader.prefs.WorkspaceTools = map[string]core.ToolchainConsumerPreferences{
			fixtureTool: {
				Source: core.ToolchainConsumerPreferenceSource{Kind: "workspace"},
				Fixed:  &core.ToolchainFixed{Home: wsHome},
			},
		}
		loader.prefs.Entries[0].Effective = core.ToolchainConsumerPreferences{
			Source: core.ToolchainConsumerPreferenceSource{Kind: "consumer"},
			Fixed:  &core.ToolchainFixed{Home: "/fixture/compiler-2"},
		}
		_, d := openConsumerPrefsWindow(t, loader, i18n.English)
		selectLabel := i18n.SharedFormat(i18n.English, "desktop.toolchains.consumerChoiceLabel", map[string]string{
			"consumer": "Synthetic Engine",
		})
		d.click(selectLabel)
		d.pump()
		wantInherit := i18n.SharedFormat(i18n.English, "desktop.toolchains.consumerInheritProject", map[string]string{"value": wsHome})
		wantFollow := i18n.SharedFormat(i18n.English, "desktop.toolchains.consumerFollowWorkspace", map[string]string{"value": wsHome})
		if !d.text(wantInherit) {
			t.Fatalf("missing workspace-backed inherit option %q", wantInherit)
		}
		if !d.text(wantFollow) {
			t.Fatalf("missing workspace-backed follow option %q", wantFollow)
		}
	})

	t.Run("pre-existing inherit:tool renders localized label", func(t *testing.T) {
		loader := newFakeConsumerPrefsLoader("inherit:tool", "")
		_, d := openConsumerPrefsWindow(t, loader, i18n.Chinese)
		want := i18n.SharedFormat(i18n.Chinese, "desktop.toolchains.consumerFollowTool", map[string]string{
			"value": "1.2.3 · /fixture/compiler",
		})
		if !d.text(want) {
			t.Fatalf("missing localized inherit:tool label %q", want)
		}
		if d.text("inherit:tool") {
			t.Fatal("raw wire token inherit:tool leaked into UI")
		}
	})

	t.Run("ErrPinCommitted clears after automatic reload succeeds and conflict persists across draft edits", func(t *testing.T) {
		loader := newFakeConsumerPrefsLoader("", "")
		loader.saveErr = toolchain.ErrPinCommitted
		w, d := openConsumerPrefsWindow(t, loader, i18n.English)
		selectLabel := i18n.SharedFormat(i18n.English, "desktop.toolchains.consumerChoiceLabel", map[string]string{
			"consumer": "Synthetic Engine",
		})
		d.click(selectLabel)
		d.pump()
		d.click("2.0.0 · /fixture/compiler-2")
		d.pump()
		beforeLoads := loader.loads.Load()
		d.click(en("desktop.buildSettings.apply"))
		d.until("automatic reload after ErrPinCommitted finished", func() bool {
			return loader.loads.Load() > beforeLoads && !w.toolchains.consumerPrefs.loading && !w.apply.active()
		})
		d.pump()
		if w.toolchains.consumerPrefs.failed != nil {
			t.Fatalf("expected ErrPinCommitted banner to clear after successful auto-reload, got %v", w.toolchains.consumerPrefs.failed)
		}

		// Conflict notice remains visible when user changes the draft.
		loader.mu.Lock()
		loader.saveErr = toolchain.ErrConsumerPreferencesConflict
		loader.mu.Unlock()
		d.click(selectLabel)
		d.pump()
		d.click("2.0.0 · /fixture/compiler-2")
		d.pump()
		d.click(en("desktop.buildSettings.apply"))
		d.until("conflict recorded", func() bool {
			return !w.apply.active() && w.toolchains.consumerPrefs.failed != nil
		})
		d.click(en("desktop.toolchains.consumerReset"))
		d.pump()
		if w.toolchains.consumerPrefs.failed == nil {
			t.Fatal("editing draft hid the conflict notice before reload")
		}
	})
}
