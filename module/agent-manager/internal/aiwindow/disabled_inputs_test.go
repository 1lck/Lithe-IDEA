package aiwindow

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/ai"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

type blockingLibrarySource struct {
	*fakeSource
	blockSaves  atomic.Bool
	saveCalls   atomic.Int32
	started     chan struct{}
	release     chan struct{}
	startOnce   sync.Once
	releaseOnce sync.Once
}

func newBlockingLibrarySource(base *fakeSource) *blockingLibrarySource {
	return &blockingLibrarySource{
		fakeSource: base,
		started:    make(chan struct{}),
		release:    make(chan struct{}),
	}
}

func (s *blockingLibrarySource) Release() {
	s.releaseOnce.Do(func() { close(s.release) })
}

func (s *blockingLibrarySource) AwaitSaveStarted(t testing.TB) {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-s.started:
	case <-timer.C:
		t.Fatal("timed out waiting for library save to start")
	}
}

func (s *blockingLibrarySource) SaveLibrary(ctx context.Context, revision string, library agents.Library) (agents.LibrarySaved, error) {
	s.saveCalls.Add(1)
	if s.blockSaves.Load() {
		s.startOnce.Do(func() { close(s.started) })
		select {
		case <-s.release:
		case <-ctx.Done():
			return agents.LibrarySaved{}, ctx.Err()
		}
	}
	return s.fakeSource.SaveLibrary(ctx, revision, library)
}

func aiPrimaryModifier() gfx.Modifiers {
	if runtime.GOOS == "darwin" {
		return gfx.ModifierMeta
	}
	return gfx.ModifierControl
}

func textFieldHitsOf(driver *app.Driver, label string) []gfx.Hit {
	var hits []gfx.Hit
	for _, hit := range hitsOf(driver, label) {
		if hit.Role == gfx.RoleTextField {
			hits = append(hits, hit)
		}
	}
	return hits
}

func buttonHitsOf(driver *app.Driver, label string) []gfx.Hit {
	var hits []gfx.Hit
	for _, hit := range hitsOf(driver, label) {
		if hit.Role == gfx.RoleButton {
			hits = append(hits, hit)
		}
	}
	return hits
}

type blockingGate struct {
	mu      sync.Mutex
	armed   bool
	started chan struct{}
	release chan struct{}
	err     error
}

func (g *blockingGate) Arm(err error) {
	g.mu.Lock()
	g.armed = true
	g.started = make(chan struct{})
	g.release = make(chan struct{})
	g.err = err
	g.mu.Unlock()
}

func (g *blockingGate) Release() {
	g.mu.Lock()
	g.armed = false
	ch := g.release
	g.release = nil
	g.mu.Unlock()
	if ch != nil {
		close(ch)
	}
}

func (g *blockingGate) Await(t testing.TB, name string) {
	t.Helper()
	g.mu.Lock()
	ch := g.started
	g.mu.Unlock()
	if ch == nil {
		t.Fatalf("gate %q was not armed", name)
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-ch:
	case <-timer.C:
		t.Fatalf("timed out waiting for %s to start", name)
	}
}

func (g *blockingGate) Wait(ctx context.Context) error {
	g.mu.Lock()
	armed := g.armed
	started := g.started
	release := g.release
	err := g.err
	if armed {
		g.armed = false
	}
	g.mu.Unlock()
	if !armed {
		return nil
	}
	if started != nil {
		close(started)
	}
	if release != nil {
		select {
		case <-release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return err
}

type blockingAIWindowSource struct {
	*fakeSource
	captureCalls        atomic.Int32
	renameCalls         atomic.Int32
	createCalls         atomic.Int32
	writeCalls          atomic.Int32
	priceCalls          atomic.Int32
	alertCalls          atomic.Int32
	parseCalls          atomic.Int32
	applyProvidersCalls atomic.Int32
	saveLibraryCalls    atomic.Int32
	checkServerCalls    atomic.Int32
	applyPlanCalls      atomic.Int32

	captureGate        blockingGate
	renameGate         blockingGate
	createGate         blockingGate
	writeGate          blockingGate
	priceGate          blockingGate
	alertGate          blockingGate
	alertGate2         blockingGate
	parseGate          blockingGate
	applyProvidersGate blockingGate
	saveLibraryGate    blockingGate
	checkServerGate    blockingGate
	applyPlanGate      blockingGate
}

func newBlockingAIWindowSource(base *fakeSource) *blockingAIWindowSource {
	return &blockingAIWindowSource{fakeSource: base}
}

func (s *blockingAIWindowSource) ReleaseAll() {
	for _, g := range []*blockingGate{
		&s.captureGate, &s.renameGate, &s.createGate, &s.writeGate,
		&s.priceGate, &s.alertGate, &s.alertGate2, &s.parseGate, &s.applyProvidersGate,
		&s.saveLibraryGate, &s.checkServerGate, &s.applyPlanGate,
	} {
		g.Release()
	}
}

func (s *blockingAIWindowSource) CapturePlan(ctx context.Context, revision, name, plan string) (agents.PlanCaptured, error) {
	s.captureCalls.Add(1)
	if err := s.captureGate.Wait(ctx); err != nil {
		return agents.PlanCaptured{}, err
	}
	return s.fakeSource.CapturePlan(ctx, revision, name, plan)
}

func (s *blockingAIWindowSource) RenamePlan(ctx context.Context, revision, plan, name string) (agents.Plans, error) {
	s.renameCalls.Add(1)
	if err := s.renameGate.Wait(ctx); err != nil {
		return agents.Plans{}, err
	}
	return s.fakeSource.RenamePlan(ctx, revision, plan, name)
}

func (s *blockingAIWindowSource) CreateSkill(ctx context.Context, name, description, body string) (agents.SkillCreated, error) {
	s.createCalls.Add(1)
	if err := s.createGate.Wait(ctx); err != nil {
		return agents.SkillCreated{}, err
	}
	return s.fakeSource.CreateSkill(ctx, name, description, body)
}

func (s *blockingAIWindowSource) WriteSkill(ctx context.Context, name, revision, text string) (agents.SkillWritten, error) {
	s.writeCalls.Add(1)
	if err := s.writeGate.Wait(ctx); err != nil {
		return agents.SkillWritten{}, err
	}
	return s.fakeSource.WriteSkill(ctx, name, revision, text)
}

func (s *blockingAIWindowSource) SetPrice(ctx context.Context, pluginID, agentID, model string, price *agents.Price) error {
	s.priceCalls.Add(1)
	if err := s.priceGate.Wait(ctx); err != nil {
		return err
	}
	return s.fakeSource.SetPrice(ctx, pluginID, agentID, model, price)
}

func (s *blockingAIWindowSource) SetRateAlert(ctx context.Context, pluginID, agentID, window string, thresholds []uint8) error {
	call := s.alertCalls.Add(1)
	if call == 1 {
		if err := s.alertGate.Wait(ctx); err != nil {
			return err
		}
	} else {
		if err := s.alertGate2.Wait(ctx); err != nil {
			return err
		}
	}
	return s.fakeSource.SetRateAlert(ctx, pluginID, agentID, window, thresholds)
}

func (s *blockingAIWindowSource) ParseServers(ctx context.Context, text string) (agents.ParsedServers, error) {
	s.parseCalls.Add(1)
	if err := s.parseGate.Wait(ctx); err != nil {
		return agents.ParsedServers{}, err
	}
	return s.fakeSource.ParseServers(ctx, text)
}

func (s *blockingAIWindowSource) ApplyProviders(ctx context.Context, agent string, change agents.ProviderChange) (agents.ProvidersApplied, error) {
	s.applyProvidersCalls.Add(1)
	if err := s.applyProvidersGate.Wait(ctx); err != nil {
		return agents.ProvidersApplied{}, err
	}
	return s.fakeSource.ApplyProviders(ctx, agent, change)
}

func (s *blockingAIWindowSource) SaveLibrary(ctx context.Context, revision string, library agents.Library) (agents.LibrarySaved, error) {
	s.saveLibraryCalls.Add(1)
	if err := s.saveLibraryGate.Wait(ctx); err != nil {
		return agents.LibrarySaved{}, err
	}
	return s.fakeSource.SaveLibrary(ctx, revision, library)
}

func (s *blockingAIWindowSource) CheckServer(ctx context.Context, name string, environment map[string]string, stderr bool) (agents.ServerCheck, error) {
	s.checkServerCalls.Add(1)
	if err := s.checkServerGate.Wait(ctx); err != nil {
		return agents.ServerCheck{}, err
	}
	return s.fakeSource.CheckServer(ctx, name, environment, stderr)
}

func (s *blockingAIWindowSource) ApplyPlan(ctx context.Context, plan, token string) (agents.PlanApplyResult, error) {
	s.applyPlanCalls.Add(1)
	if err := s.applyPlanGate.Wait(ctx); err != nil {
		return agents.PlanApplyResult{}, err
	}
	return s.fakeSource.ApplyPlan(ctx, plan, token)
}

func assertAIWindowReadOnlyControlRejectsEdits(t *testing.T, driver *app.Driver, label string, priorFocusID gfx.ID, current func() string, want string) {
	t.Helper()
	hits := textFieldHitsOf(driver, label)
	if len(hits) != 1 {
		t.Fatalf("%q textfield hits = %d, want 1", label, len(hits))
	}
	hit := hits[0]
	if !hit.ReadOnly || hit.Disabled {
		t.Fatalf("%q hit readOnly=%v disabled=%v, want readOnly=true disabled=false", label, hit.ReadOnly, hit.Disabled)
	}
	if got := current(); got != want {
		t.Fatalf("%q value before readOnly probes = %q, want %q", label, got, want)
	}
	if priorFocusID != (gfx.ID{}) {
		if hit.ID != priorFocusID {
			t.Fatalf("%q hit ID after readOnly = %v, want preserved %v", label, hit.ID, priorFocusID)
		}
		if got := driver.Snapshot().Focused; got != hit.ID {
			t.Fatalf("%q lost focus across readOnly transition: got %v, want %v", label, got, hit.ID)
		}
		if err := driver.Type("blocked"); !errors.Is(err, app.ErrNoTextInput) {
			t.Fatalf("%q while focused+readOnly accepted typing: %v (want app.ErrNoTextInput)", label, err)
		}
		if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
			t.Fatalf("%q backspace while focused+readOnly: %v", label, err)
		}
		if got := current(); got != want {
			t.Fatalf("%q changed while focused+readOnly: got %q, want %q", label, got, want)
		}
	}

	clickHit(t, driver, hit)
	if got := driver.Snapshot().Focused; got != hit.ID {
		t.Fatalf("%q focus after click = %v, want %v (readOnly field should allow focus)", label, got, hit.ID)
	}
	if err := driver.Type("clicked"); !errors.Is(err, app.ErrNoTextInput) {
		t.Fatalf("%q after click while readOnly accepted typing: %v (want app.ErrNoTextInput)", label, err)
	}
	if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatalf("%q backspace after click+readOnly: %v", label, err)
	}
	if got := current(); got != want {
		t.Fatalf("%q changed after click+readOnly: got %q, want %q", label, got, want)
	}
}

func assertAIWindowDisabledControlRejectsEdits(t *testing.T, driver *app.Driver, label string, priorFocusID gfx.ID, current func() string, want string) {
	t.Helper()
	hits := textFieldHitsOf(driver, label)
	if len(hits) != 1 {
		t.Fatalf("%q textfield hits = %d, want 1", label, len(hits))
	}
	hit := hits[0]
	if !hit.Disabled {
		t.Fatalf("%q textfield hit disabled = %v, want true", label, hit.Disabled)
	}
	if !priorFocusID.IsZero() {
		if hit.ID != priorFocusID {
			t.Fatalf("%q hit ID = %v, want previously focused ID %v", label, hit.ID, priorFocusID)
		}
		if focused := driver.Snapshot().Focused; focused == priorFocusID {
			t.Fatalf("%q retained focus after becoming disabled (snapshot.Focused=%v)", label, focused)
		}
		if err := driver.Type("blocked"); !errors.Is(err, app.ErrNoTextInput) {
			t.Fatalf("%q after focused->disabled accepted typing: %v (want app.ErrNoTextInput)", label, err)
		}
		if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
			t.Fatalf("%q backspace after focused->disabled: %v", label, err)
		}
		if got := current(); got != want {
			t.Fatalf("%q changed after focused->disabled: got %q, want %q", label, got, want)
		}
	} else if driver.Snapshot().Focused == hit.ID {
		t.Fatalf("%q disabled hit unexpectedly holds focus", label)
	}

	clickHit(t, driver, hit)
	if driver.Snapshot().Focused == hit.ID {
		t.Fatalf("%q gained focus after click while disabled", label)
	}
	if err := driver.Type("clicked"); !errors.Is(err, app.ErrNoTextInput) {
		t.Fatalf("%q after click while disabled accepted typing: %v (want app.ErrNoTextInput)", label, err)
	}
	if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatalf("%q backspace after click+disabled: %v", label, err)
	}
	if got := current(); got != want {
		t.Fatalf("%q changed after click+disabled: got %q, want %q", label, got, want)
	}
}

func openInstructionsWindowForSaveTest(t *testing.T, open func(*window)) (*window, *blockingLibrarySource, *app.Driver) {
	t.Helper()
	base := newFakeSource()
	base.library = threeAgentLibrary()
	for _, key := range []string{alphaKey, betaKey, gammaKey} {
		setInstructionFile(&base.library, key, agents.InstructionsCurrent, 0, true)
	}
	src := newBlockingLibrarySource(base)

	w, _ := openScenarioOver(t, src, i18n.English, false, PageLibrary)
	w.model.opts.Agents = threeAgentAgents
	w.model.showLibraryTab(libraryInstructions)

	config := w.config()
	config.Height = 960
	driver, err := app.NewDriver(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	// Release the blocking save gate before driver/model teardown in LIFO order.
	t.Cleanup(src.Release)

	paint(t, driver)
	settle(t, w.model)
	if open != nil {
		open(w)
	}
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)
	return w, src, driver
}

func assertLibrarySavingBarBusy(t *testing.T, driver *app.Driver, src *blockingLibrarySource) {
	t.Helper()
	if _, err := driver.ShortcutChord(aiPrimaryModifier(), 's'); err != nil {
		t.Fatalf("repeat save shortcut while saving: %v", err)
	}
	paint(t, driver)
	if got := src.saveCalls.Load(); got != 1 {
		t.Fatalf("SaveLibrary calls while saving = %d, want 1", got)
	}
	savingHits := hitsOf(driver, i18n.Shared(i18n.English, "desktop.aiWindow.library.instructions.bar.saving"))
	if len(savingHits) != 1 || !savingHits[0].Disabled {
		t.Fatalf("saving bar button = %+v, want 1 disabled hit", savingHits)
	}
	discardHits := hitsOf(driver, i18n.Shared(i18n.English, "desktop.aiWindow.library.instructions.bar.discard"))
	if len(discardHits) != 1 || !discardHits[0].Disabled {
		t.Fatalf("discard bar button = %+v, want 1 disabled hit", discardHits)
	}
}

func TestLibraryInstructionsExtraDisabledAreaRejectsInputWhileSaving(t *testing.T) {
	w, src, driver := openInstructionsWindowForSaveTest(t, func(w *window) {
		w.model.library.openAgent = alphaKey
	})

	alphaName := ""
	for _, agent := range threeAgentAgents() {
		if agent.Key == alphaKey {
			alphaName = agent.Name
			break
		}
	}
	ownLabel := i18n.SharedFormat(i18n.English, "desktop.aiWindow.library.instructions.own", map[string]string{"agent": alphaName})
	extraHits := hitsOf(driver, ownLabel)
	if len(extraHits) != 1 || extraHits[0].Disabled {
		t.Fatalf("%q hits = %+v, want 1 enabled hit while idle", ownLabel, extraHits)
	}

	clickHit(t, driver, extraHits[0])
	if got := driver.Snapshot().Focused; got != extraHits[0].ID {
		t.Fatalf("focused ID = %v, want extra TextArea %v", got, extraHits[0].ID)
	}
	if err := driver.Type("Prefer small patches"); err != nil {
		t.Fatalf("typing into extra TextArea while idle: %v", err)
	}
	paint(t, driver)
	extraValue := func() string {
		if a := w.model.library.draft.agents[alphaKey]; a != nil {
			return a.Extra
		}
		return ""
	}
	if got := extraValue(); got != "Prefer small patches" {
		t.Fatalf("extra TextArea while idle = %q, want %q", got, "Prefer small patches")
	}
	if !w.model.library.dirty() {
		t.Fatal("library draft did not mark dirty after editing extra TextArea")
	}

	extraFocusID := driver.Snapshot().Focused
	src.blockSaves.Store(true)
	// Save via Primary+S while the extra TextArea retains focus so we exercise the focused->disabled transition.
	if _, err := driver.ShortcutChord(aiPrimaryModifier(), 's'); err != nil {
		t.Fatalf("triggering save shortcut while extra TextArea focused: %v", err)
	}
	src.AwaitSaveStarted(t)
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)
	if !w.model.library.saving {
		t.Fatal("library model did not enter saving state")
	}

	assertAIWindowDisabledControlRejectsEdits(t, driver, ownLabel, extraFocusID, extraValue, "Prefer small patches")

	// A second save shortcut while saving must be ignored by saveInstructions.
	assertLibrarySavingBarBusy(t, driver, src)

	src.Release()
	settle(t, w.model)
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)
	if w.model.library.saving {
		t.Fatal("library model remained in saving state after SaveLibrary returned")
	}
	extraHits = hitsOf(driver, ownLabel)
	if len(extraHits) != 1 || extraHits[0].Disabled {
		t.Fatalf("%q after save = %+v, want 1 enabled hit", ownLabel, extraHits)
	}
	clickHit(t, driver, extraHits[0])
	if err := driver.Type(" always"); err != nil {
		t.Fatalf("typing into extra TextArea after recovery: %v", err)
	}
	paint(t, driver)
	if got, want := extraValue(), "Prefer small patches always"; got != want {
		t.Fatalf("extra TextArea after recovery = %q, want %q", got, want)
	}
}

// TestLibraryInstructionSetEditorDisabledFieldsRejectInputWhileSaving verifies that both the
// instruction set name TextField and body TextArea in setEditor drop focus and reject edits
// while SaveLibrary is in flight, preventing save completion from overwriting concurrent input.
func TestLibraryInstructionSetEditorDisabledFieldsRejectInputWhileSaving(t *testing.T) {
	cases := []struct {
		name           string
		focusTextArea  bool
		editInput      string
		editNeedle     string
		postSaveInput  string
		postSaveNeedle string
	}{
		{
			name:           "name_focused_during_save",
			focusTextArea:  false,
			editInput:      " v2",
			editNeedle:     "v2",
			postSaveInput:  " final",
			postSaveNeedle: "final",
		},
		{
			name:           "text_focused_during_save",
			focusTextArea:  true,
			editInput:      " extra",
			editNeedle:     "extra",
			postSaveInput:  " done",
			postSaveNeedle: "done",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, src, driver := openInstructionsWindowForSaveTest(t, func(w *window) {
				w.model.library.openSet = "set-1"
			})

			nameLabel := i18n.Shared(i18n.English, "desktop.aiWindow.library.instructions.setName")
			textLabel := i18n.Shared(i18n.English, "desktop.aiWindow.library.instructions.setText")
			setNameValue := func() string {
				if len(w.model.library.draft.sets) > 0 {
					return w.model.library.draft.sets[0].Name
				}
				return ""
			}
			setTextValue := func() string {
				if len(w.model.library.draft.sets) > 0 {
					return w.model.library.draft.sets[0].Text
				}
				return ""
			}

			nameHits := textFieldHitsOf(driver, nameLabel)
			if len(nameHits) != 1 || nameHits[0].Disabled {
				t.Fatalf("%q hits = %+v, want 1 enabled hit while idle", nameLabel, nameHits)
			}
			textHits := textFieldHitsOf(driver, textLabel)
			if len(textHits) != 1 || textHits[0].Disabled {
				t.Fatalf("%q hits = %+v, want 1 enabled hit while idle", textLabel, textHits)
			}

			focusedLabel, otherLabel := nameLabel, textLabel
			focusedHit := nameHits[0]
			focusedValue, otherValue := setNameValue, setTextValue
			if tc.focusTextArea {
				focusedLabel, otherLabel = textLabel, nameLabel
				focusedHit = textHits[0]
				focusedValue, otherValue = setTextValue, setNameValue
			}

			initialFocused := focusedValue()
			otherKept := otherValue()

			clickHit(t, driver, focusedHit)
			if got := driver.Snapshot().Focused; got != focusedHit.ID {
				t.Fatalf("focused ID = %v, want %q %v", got, focusedLabel, focusedHit.ID)
			}
			if err := driver.Type(tc.editInput); err != nil {
				t.Fatalf("typing into %q while idle: %v", focusedLabel, err)
			}
			paint(t, driver)
			edited := focusedValue()
			if edited == initialFocused || !strings.Contains(edited, tc.editNeedle) {
				t.Fatalf("%q after idle typing = %q (initial %q, want %q)", focusedLabel, edited, initialFocused, tc.editNeedle)
			}
			if !w.model.library.dirty() {
				t.Fatalf("library draft did not mark dirty after editing %q", focusedLabel)
			}

			focusID := driver.Snapshot().Focused
			src.blockSaves.Store(true)
			if _, err := driver.ShortcutChord(aiPrimaryModifier(), 's'); err != nil {
				t.Fatalf("triggering save shortcut while %q focused: %v", focusedLabel, err)
			}
			src.AwaitSaveStarted(t)
			w.inv.Invalidate()
			paint(t, driver)
			paint(t, driver)
			if !w.model.library.saving {
				t.Fatal("library model did not enter saving state")
			}

			assertAIWindowDisabledControlRejectsEdits(t, driver, focusedLabel, focusID, focusedValue, edited)
			assertAIWindowDisabledControlRejectsEdits(t, driver, otherLabel, gfx.ID{}, otherValue, otherKept)
			assertLibrarySavingBarBusy(t, driver, src)

			src.Release()
			settle(t, w.model)
			w.inv.Invalidate()
			paint(t, driver)
			paint(t, driver)
			if w.model.library.saving {
				t.Fatal("library model remained in saving state after SaveLibrary returned")
			}
			if got := focusedValue(); got != edited {
				t.Fatalf("%q after save = %q, want %q", focusedLabel, got, edited)
			}
			if got := otherValue(); got != otherKept {
				t.Fatalf("%q after save = %q, want %q", otherLabel, got, otherKept)
			}

			recoveredHits := textFieldHitsOf(driver, focusedLabel)
			if len(recoveredHits) != 1 || recoveredHits[0].Disabled {
				t.Fatalf("%q after save = %+v, want 1 enabled hit", focusedLabel, recoveredHits)
			}
			otherRecoveredHits := textFieldHitsOf(driver, otherLabel)
			if len(otherRecoveredHits) != 1 || otherRecoveredHits[0].Disabled {
				t.Fatalf("%q after save = %+v, want 1 enabled hit", otherLabel, otherRecoveredHits)
			}

			clickHit(t, driver, recoveredHits[0])
			if err := driver.Type(tc.postSaveInput); err != nil {
				t.Fatalf("typing into %q after recovery: %v", focusedLabel, err)
			}
			paint(t, driver)
			if got := focusedValue(); got == edited || !strings.Contains(got, tc.postSaveNeedle) {
				t.Fatalf("%q after recovery = %q (previous %q, want %q)", focusedLabel, got, edited, tc.postSaveNeedle)
			}
		})
	}
}

func openAIWindowDriver(t *testing.T, base *fakeSource, page Page, configure func(*Model)) (*window, *blockingAIWindowSource, *app.Driver) {
	t.Helper()
	src := newBlockingAIWindowSource(base)
	w, _ := openScenarioOver(t, src, i18n.English, false, page)
	if configure != nil {
		configure(w.model)
	}
	config := w.config()
	config.Height = 1000
	driver, err := app.NewDriver(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	// Release any blocked source call before driver/model teardown in LIFO order.
	t.Cleanup(src.ReleaseAll)

	paint(t, driver)
	settle(t, w.model)
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)
	return w, src, driver
}

func assertDisabledButton(t *testing.T, driver *app.Driver, label string) {
	t.Helper()
	hits := buttonHitsOf(driver, label)
	if len(hits) != 1 || !hits[0].Disabled {
		t.Fatalf("%q button hits = %+v, want 1 disabled hit", label, hits)
	}
}

func assertEnabledButton(t *testing.T, driver *app.Driver, label string) gfx.Hit {
	t.Helper()
	hits := buttonHitsOf(driver, label)
	if len(hits) != 1 || hits[0].Disabled {
		t.Fatalf("%q button hits = %+v, want 1 enabled hit", label, hits)
	}
	return hits[0]
}

func TestPlansInlineNameAndRenameDisabledFieldsRejectInputAndReentryWhileSaving(t *testing.T) {
	nameLabel := i18n.Shared(i18n.English, "desktop.aiWindow.plans.name")
	cancelLabel := i18n.Shared(i18n.English, "desktop.aiWindow.cancel")

	t.Run("capture_new_plan", func(t *testing.T) {
		w, src, driver := openAIWindowDriver(t, newFakeSource(), PageAgents, nil)
		w.model.startNaming()
		w.inv.Invalidate()
		paint(t, driver)
		paint(t, driver)

		nameHits := textFieldHitsOf(driver, nameLabel)
		if len(nameHits) != 1 || nameHits[0].Disabled {
			t.Fatalf("%q hits = %+v, want 1 enabled hit while idle", nameLabel, nameHits)
		}
		clickHit(t, driver, nameHits[0])
		if err := driver.Type("Sprint Plan"); err != nil {
			t.Fatalf("typing plan name: %v", err)
		}
		paint(t, driver)
		if got := w.model.plans.name; got != "Sprint Plan" {
			t.Fatalf("plans.name = %q, want %q", got, "Sprint Plan")
		}

		focusID := driver.Snapshot().Focused
		src.captureGate.Arm(refusal("agentPlans.nameExists"))
		if err := driver.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatalf("pressing Enter to capture plan: %v", err)
		}
		src.captureGate.Await(t, "CapturePlan")
		w.inv.Invalidate()
		paint(t, driver)
		paint(t, driver)

		if !w.model.plans.busy[newPlanItem] {
			t.Fatal("plans model did not mark newPlanItem busy")
		}
		assertAIWindowDisabledControlRejectsEdits(t, driver, nameLabel, focusID, func() string { return w.model.plans.name }, "Sprint Plan")
		assertDisabledButton(t, driver, cancelLabel)
		assertDisabledButton(t, driver, i18n.Shared(i18n.English, "desktop.aiWindow.plans.capture"))

		// Enter / Escape / direct model calls while busy must be ignored.
		if err := driver.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatalf("Enter while busy: %v", err)
		}
		if err := driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatalf("Escape while busy: %v", err)
		}
		w.model.captureNew()
		w.model.stopNaming()
		paint(t, driver)
		if got := src.captureCalls.Load(); got != 1 {
			t.Fatalf("CapturePlan calls while busy = %d, want 1", got)
		}
		if !w.model.plans.naming || w.model.plans.name != "Sprint Plan" {
			t.Fatalf("naming closed or mutated while busy: naming=%v name=%q", w.model.plans.naming, w.model.plans.name)
		}

		// First call fails with nameExists: inputs re-enable and accept edits.
		src.captureGate.Release()
		settle(t, w.model)
		w.inv.Invalidate()
		paint(t, driver)
		paint(t, driver)
		if w.model.plans.busy[newPlanItem] || !w.model.plans.naming || w.model.plans.problem != "agentPlans.nameExists" {
			t.Fatalf("after refusal: busy=%v naming=%v problem=%q", w.model.plans.busy[newPlanItem], w.model.plans.naming, w.model.plans.problem)
		}
		recovered := textFieldHitsOf(driver, nameLabel)
		if len(recovered) != 1 || recovered[0].Disabled {
			t.Fatalf("%q after refusal = %+v, want 1 enabled hit", nameLabel, recovered)
		}
		assertEnabledButton(t, driver, cancelLabel)
		clickHit(t, driver, recovered[0])
		if err := driver.Type(" v2"); err != nil {
			t.Fatalf("typing after refusal: %v", err)
		}
		paint(t, driver)
		if got := w.model.plans.name; got != "Sprint Plan v2" {
			t.Fatalf("plans.name after recovery = %q, want %q", got, "Sprint Plan v2")
		}

		// Second call succeeds and closes the inline naming field.
		if err := driver.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatalf("pressing Enter to retry capture: %v", err)
		}
		settle(t, w.model)
		paint(t, driver)
		if w.model.plans.naming || !slices.Contains(planNames(w.model), "Sprint Plan v2") {
			t.Fatalf("after save: naming=%v plans=%v", w.model.plans.naming, planNames(w.model))
		}

		// Idle Escape still closes the inline naming field.
		w.model.startNaming()
		w.inv.Invalidate()
		paint(t, driver)
		clickHit(t, driver, textFieldHitsOf(driver, nameLabel)[0])
		if err := driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		paint(t, driver)
		if w.model.plans.naming {
			t.Fatal("Escape while idle did not close startNaming field")
		}
	})

	t.Run("rename_plan", func(t *testing.T) {
		w, src, driver := openAIWindowDriver(t, newFakeSource(), PageAgents, nil)
		w.model.togglePlan(focusPlan)
		w.model.startRename(focusPlan)
		w.inv.Invalidate()
		paint(t, driver)
		paint(t, driver)

		nameHits := textFieldHitsOf(driver, nameLabel)
		if len(nameHits) != 1 || nameHits[0].Disabled {
			t.Fatalf("%q hits = %+v, want 1 enabled hit while idle", nameLabel, nameHits)
		}
		clickHit(t, driver, nameHits[0])
		if err := driver.Type(" Updated"); err != nil {
			t.Fatalf("typing rename: %v", err)
		}
		paint(t, driver)
		if got := w.model.plans.rename; got != "Focus Updated" {
			t.Fatalf("plans.rename = %q, want %q", got, "Focus Updated")
		}

		focusID := driver.Snapshot().Focused
		src.renameGate.Arm(refusal("agentPlans.nameExists"))
		if err := driver.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatalf("pressing Enter to rename plan: %v", err)
		}
		src.renameGate.Await(t, "RenamePlan")
		w.inv.Invalidate()
		paint(t, driver)
		paint(t, driver)

		if !w.model.plans.busy[focusPlan] {
			t.Fatal("plans model did not mark focusPlan busy")
		}
		assertAIWindowDisabledControlRejectsEdits(t, driver, nameLabel, focusID, func() string { return w.model.plans.rename }, "Focus Updated")
		assertDisabledButton(t, driver, cancelLabel)
		assertDisabledButton(t, driver, i18n.Shared(i18n.English, "desktop.aiWindow.plans.renameSave"))

		if err := driver.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatalf("Enter while rename busy: %v", err)
		}
		if err := driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatalf("Escape while rename busy: %v", err)
		}
		w.model.saveRename()
		w.model.stopRename()
		paint(t, driver)
		if got := src.renameCalls.Load(); got != 1 {
			t.Fatalf("RenamePlan calls while busy = %d, want 1", got)
		}
		if w.model.plans.renaming != focusPlan || w.model.plans.rename != "Focus Updated" {
			t.Fatalf("rename closed or mutated while busy: renaming=%q rename=%q", w.model.plans.renaming, w.model.plans.rename)
		}

		src.renameGate.Release()
		settle(t, w.model)
		w.inv.Invalidate()
		paint(t, driver)
		paint(t, driver)
		if w.model.plans.busy[focusPlan] || w.model.plans.renaming != focusPlan || w.model.plans.renameProblem != "agentPlans.nameExists" {
			t.Fatalf("after refusal: busy=%v renaming=%q problem=%q", w.model.plans.busy[focusPlan], w.model.plans.renaming, w.model.plans.renameProblem)
		}
		recovered := textFieldHitsOf(driver, nameLabel)
		if len(recovered) != 1 || recovered[0].Disabled {
			t.Fatalf("%q after refusal = %+v, want 1 enabled hit", nameLabel, recovered)
		}
		assertEnabledButton(t, driver, cancelLabel)
		clickHit(t, driver, recovered[0])
		if err := driver.Type(" 2"); err != nil {
			t.Fatalf("typing rename after refusal: %v", err)
		}
		paint(t, driver)

		if err := driver.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatalf("pressing Enter to retry rename: %v", err)
		}
		settle(t, w.model)
		paint(t, driver)
		if w.model.plans.renaming != "" || !slices.Contains(planNames(w.model), "Focus Updated 2") {
			t.Fatalf("after rename: renaming=%q plans=%v", w.model.plans.renaming, planNames(w.model))
		}

		// Idle Escape still closes the inline rename field.
		w.model.startRename(focusPlan)
		w.inv.Invalidate()
		paint(t, driver)
		clickHit(t, driver, textFieldHitsOf(driver, nameLabel)[0])
		if err := driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		paint(t, driver)
		if w.model.plans.renaming != "" {
			t.Fatalf("Escape while idle left renaming=%q", w.model.plans.renaming)
		}
	})
}

func TestSkillsDialogsDisabledFieldsRejectInputAndDismissWhileSaving(t *testing.T) {
	cancelLabel := i18n.Shared(i18n.English, "desktop.aiWindow.cancel")

	t.Run("new_skill_dialog", func(t *testing.T) {
		w, src, driver := openAIWindowDriver(t, newFakeSource(), PageLibrary, func(m *Model) {
			m.showLibraryTab(librarySkills)
		})
		w.model.openNewSkill()
		w.inv.Invalidate()
		paint(t, driver)
		paint(t, driver)

		nameLabel := i18n.Shared(i18n.English, "desktop.aiWindow.library.skills.name")
		descLabel := i18n.Shared(i18n.English, "desktop.aiWindow.library.skills.description")
		bodyLabel := i18n.Shared(i18n.English, "desktop.aiWindow.library.skills.body")
		createLabel := i18n.Shared(i18n.English, "desktop.aiWindow.library.skills.create")

		nameHit := textFieldHitsOf(driver, nameLabel)[0]
		clickHit(t, driver, nameHit)
		if err := driver.Type("audit-skill"); err != nil {
			t.Fatal(err)
		}
		descHit := textFieldHitsOf(driver, descLabel)[0]
		clickHit(t, driver, descHit)
		if err := driver.Type("Checks style"); err != nil {
			t.Fatal(err)
		}
		bodyHit := textFieldHitsOf(driver, bodyLabel)[0]
		clickHit(t, driver, bodyHit)
		if err := driver.Type("Run checks"); err != nil {
			t.Fatal(err)
		}
		paint(t, driver)

		focusID := driver.Snapshot().Focused
		d := &w.model.library.newSkill
		src.createGate.Arm(refusal("agentLibrary.skillExists"))
		createBtn := assertEnabledButton(t, driver, createLabel)
		// Viva names the modal button "Close dialog" and the Windows caption button "Close".
		const dialogCloseLabel = "Close dialog"
		if closeHits := buttonHitsOf(driver, dialogCloseLabel); len(closeHits) != 1 {
			t.Fatalf("new skill dialog close buttons before saving = %+v, want one", closeHits)
		}
		clickHit(t, driver, createBtn)
		src.createGate.Await(t, "CreateSkill")
		w.inv.Invalidate()
		paint(t, driver)
		paint(t, driver)

		if !d.saving || !d.open {
			t.Fatalf("newSkill state while saving: saving=%v open=%v", d.saving, d.open)
		}
		assertAIWindowDisabledControlRejectsEdits(t, driver, nameLabel, gfx.ID{}, func() string { return d.name }, "audit-skill")
		assertAIWindowDisabledControlRejectsEdits(t, driver, descLabel, gfx.ID{}, func() string { return d.description }, "Checks style")
		assertAIWindowDisabledControlRejectsEdits(t, driver, bodyLabel, focusID, func() string { return d.body }, "Run checks")
		assertDisabledButton(t, driver, cancelLabel)
		assertDisabledButton(t, driver, createLabel)

		// Escape, close button, and model re-entry must not close or submit while saving.
		if err := driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		paint(t, driver)
		if !d.open {
			t.Fatal("Escape dismissed newSkillDialog while saving")
		}
		if closeHits := buttonHitsOf(driver, dialogCloseLabel); len(closeHits) != 0 {
			t.Fatalf("new skill dialog close buttons while saving = %+v, want none", closeHits)
		}
		w.model.createSkill()
		w.model.openNewSkill()
		if got := src.createCalls.Load(); got != 1 {
			t.Fatalf("CreateSkill calls while saving = %d, want 1", got)
		}

		src.createGate.Release()
		settle(t, w.model)
		w.inv.Invalidate()
		paint(t, driver)
		paint(t, driver)
		if d.saving || !d.open || d.problem != "agentLibrary.skillExists" {
			t.Fatalf("after refusal: saving=%v open=%v problem=%q", d.saving, d.open, d.problem)
		}
		nameHit = textFieldHitsOf(driver, nameLabel)[0]
		if nameHit.Disabled {
			t.Fatal("name field remained disabled after refusal")
		}
		assertEnabledButton(t, driver, cancelLabel)
		clickHit(t, driver, nameHit)
		if err := driver.Type("-2"); err != nil {
			t.Fatal(err)
		}
		paint(t, driver)

		clickHit(t, driver, assertEnabledButton(t, driver, createLabel))
		settle(t, w.model)
		paint(t, driver)
		if d.open || !slices.Contains(librarySkillNames(w.model), "audit-skill-2") {
			t.Fatalf("after save: open=%v skills=%v", d.open, librarySkillNames(w.model))
		}

		// Idle Escape still dismisses newSkillDialog.
		w.model.openNewSkill()
		w.inv.Invalidate()
		paint(t, driver)
		paint(t, driver)
		if err := driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		paint(t, driver)
		if d.open {
			t.Fatal("Escape while idle did not close newSkillDialog")
		}
	})

	t.Run("edit_skill_dialog", func(t *testing.T) {
		w, src, driver := openAIWindowDriver(t, newFakeSource(), PageLibrary, func(m *Model) {
			m.showLibraryTab(librarySkills)
		})
		w.model.openSkill("release-notes")
		settle(t, w.model)
		w.inv.Invalidate()
		paint(t, driver)
		paint(t, driver)

		fileLabel := i18n.Shared(i18n.English, "desktop.aiWindow.library.skills.file")
		saveLabel := i18n.Shared(i18n.English, "desktop.aiWindow.save")
		e := &w.model.library.skillEdit

		fileHits := textFieldHitsOf(driver, fileLabel)
		if len(fileHits) != 1 || fileHits[0].Disabled {
			t.Fatalf("%q hits = %+v, want 1 enabled hit", fileLabel, fileHits)
		}
		clickHit(t, driver, fileHits[0])
		if err := driver.Type("\nExtra line."); err != nil {
			t.Fatal(err)
		}
		paint(t, driver)
		wantText := e.text

		focusID := driver.Snapshot().Focused
		src.writeGate.Arm(refusal("agentLibrary.skillNameMismatch"))
		clickHit(t, driver, assertEnabledButton(t, driver, saveLabel))
		src.writeGate.Await(t, "WriteSkill")
		w.inv.Invalidate()
		paint(t, driver)
		paint(t, driver)

		if !e.saving || !e.open {
			t.Fatalf("skillEdit state while saving: saving=%v open=%v", e.saving, e.open)
		}
		assertAIWindowDisabledControlRejectsEdits(t, driver, fileLabel, focusID, func() string { return e.text }, wantText)
		assertDisabledButton(t, driver, cancelLabel)
		assertDisabledButton(t, driver, saveLabel)

		if err := driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		paint(t, driver)
		if !e.open {
			t.Fatal("Escape dismissed skillEditorDialog while saving")
		}
		w.model.saveSkill()
		w.model.closeSkill()
		w.model.readSkill()
		if got := src.writeCalls.Load(); got != 1 {
			t.Fatalf("WriteSkill calls while saving = %d, want 1", got)
		}

		src.writeGate.Release()
		settle(t, w.model)
		w.inv.Invalidate()
		paint(t, driver)
		paint(t, driver)
		if e.saving || !e.open || e.problem != "agentLibrary.skillNameMismatch" {
			t.Fatalf("after refusal: saving=%v open=%v problem=%q", e.saving, e.open, e.problem)
		}
		fileHits = textFieldHitsOf(driver, fileLabel)
		if len(fileHits) != 1 || fileHits[0].Disabled {
			t.Fatalf("%q after refusal = %+v, want 1 enabled hit", fileLabel, fileHits)
		}
		assertEnabledButton(t, driver, cancelLabel)
		clickHit(t, driver, fileHits[0])
		if err := driver.Type("\nSecond line."); err != nil {
			t.Fatal(err)
		}
		paint(t, driver)
		finalText := e.text

		clickHit(t, driver, assertEnabledButton(t, driver, saveLabel))
		settle(t, w.model)
		paint(t, driver)
		if e.open {
			t.Fatal("skillEditorDialog remained open after successful save")
		}
		skillsOf(src.fakeSource, func(s *skillsFake) {
			if s.texts["release-notes"].Text != finalText {
				t.Fatalf("persisted text = %q, want %q", s.texts["release-notes"].Text, finalText)
			}
		})

		// Idle Escape still dismisses skillEditorDialog.
		w.model.openSkill("triage")
		settle(t, w.model)
		w.inv.Invalidate()
		paint(t, driver)
		paint(t, driver)
		if err := driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		paint(t, driver)
		if e.open {
			t.Fatal("Escape while idle did not close skillEditorDialog")
		}
	})
}

func TestUsagePriceFormDisabledFieldsRejectInputAndDismissWhileSaving(t *testing.T) {
	w, src, driver := openAIWindowDriver(t, newFakeSource(), PageUsage, nil)
	w.model.openPrices()
	settle(t, w.model)
	w.model.editPrice("")
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)

	modelLabel := i18n.Shared(i18n.English, "desktop.aiWindow.usage.priceModel")
	inputLabel := i18n.Shared(i18n.English, "desktop.aiWindow.usage.priceInput")
	outputLabel := i18n.Shared(i18n.English, "desktop.aiWindow.usage.priceOutput")
	cacheReadLabel := i18n.Shared(i18n.English, "desktop.aiWindow.usage.priceCacheRead")
	cacheWriteLabel := i18n.Shared(i18n.English, "desktop.aiWindow.usage.priceCacheWrite")
	reasoningLabel := i18n.Shared(i18n.English, "desktop.aiWindow.usage.priceReasoning")
	cancelLabel := i18n.Shared(i18n.English, "desktop.aiWindow.cancel")
	saveLabel := i18n.Shared(i18n.English, "desktop.aiWindow.save")

	clickHit(t, driver, textFieldHitsOf(driver, modelLabel)[0])
	if err := driver.Type("custom-model"); err != nil {
		t.Fatal(err)
	}
	clickHit(t, driver, textFieldHitsOf(driver, inputLabel)[0])
	if err := driver.Type("1.5"); err != nil {
		t.Fatal(err)
	}
	clickHit(t, driver, textFieldHitsOf(driver, outputLabel)[0])
	if err := driver.Type("6"); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)

	d := &w.model.pricing.prices
	focusID := driver.Snapshot().Focused
	src.priceGate.Arm(refusal("agentUsage.saveFailed"))
	clickHit(t, driver, assertEnabledButton(t, driver, saveLabel))
	src.priceGate.Await(t, "SetPrice")
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)

	if !d.saving || !d.open || d.edit == nil {
		t.Fatalf("pricesDialog state while saving: saving=%v open=%v edit=%v", d.saving, d.open, d.edit)
	}
	assertAIWindowDisabledControlRejectsEdits(t, driver, modelLabel, gfx.ID{}, func() string { return d.edit.model }, "custom-model")
	assertAIWindowDisabledControlRejectsEdits(t, driver, inputLabel, gfx.ID{}, func() string { return d.edit.fields[priceInput] }, "1.5")
	assertAIWindowDisabledControlRejectsEdits(t, driver, outputLabel, focusID, func() string { return d.edit.fields[priceOutput] }, "6")
	assertAIWindowDisabledControlRejectsEdits(t, driver, cacheReadLabel, gfx.ID{}, func() string { return d.edit.fields[priceCacheRead] }, "")
	assertAIWindowDisabledControlRejectsEdits(t, driver, cacheWriteLabel, gfx.ID{}, func() string { return d.edit.fields[priceCacheWrite] }, "")
	assertAIWindowDisabledControlRejectsEdits(t, driver, reasoningLabel, gfx.ID{}, func() string { return d.edit.fields[priceReasoning] }, "")
	assertDisabledButton(t, driver, cancelLabel)
	assertDisabledButton(t, driver, saveLabel)

	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	if !d.open || d.edit == nil {
		t.Fatal("Escape dismissed pricesDialog while saving")
	}
	w.model.savePrice()
	w.model.choosePricesAgent(betaKey)
	w.model.editPrice("other")
	if got := src.priceCalls.Load(); got != 1 {
		t.Fatalf("SetPrice calls while saving = %d, want 1", got)
	}
	if d.agent != alphaKey || d.edit.model != "custom-model" {
		t.Fatalf("agent or edit mutated while saving: agent=%q model=%q", d.agent, d.edit.model)
	}

	src.priceGate.Release()
	settle(t, w.model)
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)
	if d.saving || !d.open || d.edit == nil || d.err != "agentUsage.saveFailed" {
		t.Fatalf("after refusal: saving=%v open=%v edit=%v err=%q", d.saving, d.open, d.edit, d.err)
	}
	outHit := textFieldHitsOf(driver, outputLabel)[0]
	if outHit.Disabled || textFieldHitsOf(driver, modelLabel)[0].Disabled {
		t.Fatal("price form fields remained disabled after refusal")
	}
	assertEnabledButton(t, driver, cancelLabel)
	clickHit(t, driver, outHit)
	if err := driver.Type(".5"); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)

	clickHit(t, driver, assertEnabledButton(t, driver, saveLabel))
	settle(t, w.model)
	paint(t, driver)
	if d.edit != nil {
		t.Fatalf("priceForm remained open after successful save: %+v", d.edit)
	}
	price, ok := w.model.pricing.userPrices(alphaKey)["custom-model"]
	if !ok || price.Input != 1.5 || price.Output != 6.5 {
		t.Fatalf("saved price = %+v (ok=%v), want Input=1.5 Output=6.5", price, ok)
	}

	// Idle Escape still dismisses pricesDialog.
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	if d.open {
		t.Fatal("Escape while idle did not close pricesDialog")
	}
}

func TestUsageAlertsDialogDisabledFieldsAndKeptSnapshotWhileSaving(t *testing.T) {
	w, src, driver := openAIWindowDriver(t, newFakeSource(), PageUsage, nil)
	w.model.openAlerts(alphaLimits(t, w.model))
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)

	d := &w.model.usage.allowance.alerts
	if len(d.windows) != 2 {
		t.Fatalf("windows = %+v, want 2", d.windows)
	}
	win0Label := d.windows[0].name
	win1Label := d.windows[1].name
	cancelLabel := i18n.Shared(i18n.English, "desktop.aiWindow.cancel")
	saveLabel := i18n.Shared(i18n.English, "desktop.aiWindow.save")

	clickHit(t, driver, textFieldHitsOf(driver, win0Label)[0])
	if err := driver.Type("50, 80"); err != nil {
		t.Fatal(err)
	}
	clickHit(t, driver, textFieldHitsOf(driver, win1Label)[0])
	if err := driver.Type("75"); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)

	focusID := driver.Snapshot().Focused
	src.alertGate.Arm(nil)
	src.alertGate2.Arm(refusal("agentUsage.saveFailed"))
	clickHit(t, driver, assertEnabledButton(t, driver, saveLabel))
	src.alertGate.Await(t, "SetRateAlert#1")
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)

	if !d.saving || !d.open {
		t.Fatalf("alertsDialog state while saving: saving=%v open=%v", d.saving, d.open)
	}
	assertAIWindowDisabledControlRejectsEdits(t, driver, win0Label, gfx.ID{}, func() string { return d.windows[0].text }, "50, 80")
	assertAIWindowDisabledControlRejectsEdits(t, driver, win1Label, focusID, func() string { return d.windows[1].text }, "75")
	assertDisabledButton(t, driver, cancelLabel)
	assertDisabledButton(t, driver, saveLabel)

	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	if !d.open {
		t.Fatal("Escape dismissed alertsDialog while saving")
	}
	w.model.saveAlerts()
	w.model.openAlerts(alphaLimits(t, w.model))
	if got := src.alertCalls.Load(); got != 1 {
		t.Fatalf("SetRateAlert calls while saving first window = %d, want 1", got)
	}

	// Release first window (succeeds), wait for second window RPC, mutate text[0] before call #2 fails.
	src.alertGate.Release()
	src.alertGate2.Await(t, "SetRateAlert#2")
	d.windows[0].text = "99"
	src.alertGate2.Release()
	settle(t, w.model)
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)

	if d.saving || !d.open || d.err != "agentUsage.saveFailed" {
		t.Fatalf("after partial failure: saving=%v open=%v err=%q", d.saving, d.open, d.err)
	}
	if !slices.Equal(d.windows[0].kept, []uint8{50, 80}) {
		t.Fatalf("windows[0].kept = %v, want submitted [50 80] (not mutated text [99])", d.windows[0].kept)
	}
	if d.windows[1].kept != nil {
		t.Fatalf("windows[1].kept = %v, want nil after failure", d.windows[1].kept)
	}
	hit0 := textFieldHitsOf(driver, win0Label)[0]
	hit1 := textFieldHitsOf(driver, win1Label)[0]
	if hit0.Disabled || hit1.Disabled {
		t.Fatal("alert threshold fields remained disabled after failure")
	}
	assertEnabledButton(t, driver, cancelLabel)
	clickHit(t, driver, hit1)
	if err := driver.Type(", 85"); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	if got := d.windows[1].text; got != "75, 85" {
		t.Fatalf("windows[1].text after recovery = %q, want %q", got, "75, 85")
	}

	// Clearing window[0] to empty and failing window[1] again verifies nil thresholds still update kept.
	d.windows[0].text = ""
	d.windows[1].text = "85"
	src.alertCalls.Store(0)
	src.alertGate.Arm(nil)
	src.alertGate2.Arm(refusal("agentUsage.saveFailed"))
	clickHit(t, driver, assertEnabledButton(t, driver, saveLabel))
	src.alertGate.Await(t, "clear-window-0")
	src.alertGate.Release()
	src.alertGate2.Await(t, "fail-window-1")
	d.windows[0].text = "42"
	src.alertGate2.Release()
	settle(t, w.model)
	w.inv.Invalidate()
	paint(t, driver)
	if len(d.windows[0].kept) != 0 {
		t.Fatalf("windows[0].kept after clearing = %v, want empty", d.windows[0].kept)
	}

	// Idle Escape still dismisses alertsDialog.
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	if d.open {
		t.Fatal("Escape while idle did not close alertsDialog")
	}
}

func TestLibraryPasteServersDisabledTextAreaRejectsInputWhileReading(t *testing.T) {
	base := newFakeSource()
	base.parsed = agents.ParsedServers{
		Servers: []agents.LibraryServer{{Name: "notes-mcp", Transport: "stdio", Command: "notes-server"}},
	}
	w, src, driver := openAIWindowDriver(t, base, PageLibrary, func(m *Model) {
		m.showLibraryTab(libraryServers)
	})
	w.model.openServer("")
	d := &w.model.library.server
	d.showPaste(true)
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)

	pasteLabel := i18n.Shared(i18n.English, "desktop.aiWindow.library.servers.pasteLabel")
	readLabel := i18n.Shared(i18n.English, "desktop.aiWindow.library.servers.read")
	readingLabel := i18n.Shared(i18n.English, "desktop.aiWindow.library.servers.reading")
	viewFormLabel := i18n.Shared(i18n.English, "desktop.aiWindow.library.servers.viewForm")
	viewPasteLabel := i18n.Shared(i18n.English, "desktop.aiWindow.library.servers.viewPaste")

	pasteHit := textFieldHitsOf(driver, pasteLabel)[0]
	clickHit(t, driver, pasteHit)
	wantPasted := `{"notes":{"command":"notes"}}`
	if err := driver.Type(wantPasted); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)

	focusID := driver.Snapshot().Focused
	src.parseGate.Arm(refusal("agentLibrary.invalidPayload"))
	clickHit(t, driver, assertEnabledButton(t, driver, readLabel))
	src.parseGate.Await(t, "ParseServers")
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)

	if !d.reading || !d.pasting {
		t.Fatalf("serverDialog state while reading: reading=%v pasting=%v", d.reading, d.pasting)
	}
	assertAIWindowDisabledControlRejectsEdits(t, driver, pasteLabel, focusID, func() string { return d.pasted }, wantPasted)
	assertDisabledButton(t, driver, readingLabel)
	assertDisabledButton(t, driver, viewFormLabel)
	assertDisabledButton(t, driver, viewPasteLabel)

	// Clicking disabled Fill in button and calling model entry points must be ignored while reading.
	clickHit(t, driver, buttonHitsOf(driver, viewFormLabel)[0])
	d.showPaste(false)
	w.model.readPasted()
	paint(t, driver)
	if !d.pasting || src.parseCalls.Load() != 1 {
		t.Fatalf("while reading: pasting=%v parseCalls=%d, want true and 1", d.pasting, src.parseCalls.Load())
	}

	// First parse fails: TextArea and segmented buttons re-enable and accept edits.
	src.parseGate.Release()
	settle(t, w.model)
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)
	if d.reading || d.failure != "agentLibrary.invalidPayload" {
		t.Fatalf("after refusal: reading=%v failure=%q", d.reading, d.failure)
	}
	pasteHits := textFieldHitsOf(driver, pasteLabel)
	if len(pasteHits) != 1 || pasteHits[0].Disabled {
		t.Fatalf("%q after refusal = %+v, want 1 enabled hit", pasteLabel, pasteHits)
	}
	assertEnabledButton(t, driver, viewFormLabel)
	clickHit(t, driver, pasteHits[0])
	if err := driver.Type(" "); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)

	// Second parse succeeds with 1 server and fills the form.
	clickHit(t, driver, assertEnabledButton(t, driver, readLabel))
	settle(t, w.model)
	paint(t, driver)
	if !d.filled || d.pasting || d.name != "notes-mcp" {
		t.Fatalf("after parse success: filled=%v pasting=%v name=%q", d.filled, d.pasting, d.name)
	}
}

func TestAgentsModelFieldReadOnlyRejectsInputWhileBusy(t *testing.T) {
	base := newFakeSource()
	base.providers.Agents[0].Models = nil
	base.providers.Agents[0].Model = &agents.CurrentModel{
		ID:     "model-alpha",
		Source: &agents.ValueSource{Layer: agents.LayerUser, File: "config", Path: testHome + "/.alpha/config.toml"},
	}

	w, src, driver := openAIWindowDriver(t, base, PageAgents, func(m *Model) {
		m.opts.Agents = func() []Agent { return testAgents()[:1] }
	})

	modelLabel := i18n.Shared(i18n.English, "desktop.aiWindow.providers.model")
	applyLabel := i18n.Shared(i18n.English, "desktop.aiWindow.agents.field.apply")
	modelHits := textFieldHitsOf(driver, modelLabel)
	if len(modelHits) != 1 || modelHits[0].ReadOnly || modelHits[0].Disabled {
		t.Fatalf("%q hits while idle = %+v, want 1 editable hit", modelLabel, modelHits)
	}

	clickHit(t, driver, modelHits[0])
	if err := driver.Type("-next"); err != nil {
		t.Fatalf("typing into model field while idle: %v", err)
	}
	paint(t, driver)
	field := w.model.agentsUI.field(alphaKey, agents.ProviderOpSetModel)
	if field.text != "model-alpha-next" {
		t.Fatalf("model field text while idle = %q, want %q", field.text, "model-alpha-next")
	}
	modelFocusID := textFieldHitsOf(driver, modelLabel)[0].ID
	if got := driver.Snapshot().Focused; got != modelFocusID {
		t.Fatalf("focused ID = %v, want model field %v", got, modelFocusID)
	}
	assertEnabledButton(t, driver, applyLabel)

	src.applyProvidersGate.Arm(refusal("agentProviders.invalid"))
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatalf("pressing Enter to submit model change: %v", err)
	}
	src.applyProvidersGate.Await(t, "ApplyProviders")
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)

	if !w.model.providers.busy(fieldKey(alphaKey, agents.ProviderOpSetModel)) {
		t.Fatal("providers model did not mark alpha model field busy")
	}
	assertAIWindowReadOnlyControlRejectsEdits(t, driver, modelLabel, modelFocusID, func() string { return field.text }, "model-alpha-next")
	assertDisabledButton(t, driver, applyLabel)

	// Re-entering Enter while busy must be ignored.
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatalf("Enter while busy: %v", err)
	}
	paint(t, driver)
	if got := src.applyProvidersCalls.Load(); got != 1 {
		t.Fatalf("ApplyProviders calls while busy = %d, want 1", got)
	}

	src.applyProvidersGate.Release()
	settle(t, w.model)
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)
	if w.model.providers.busy(fieldKey(alphaKey, agents.ProviderOpSetModel)) {
		t.Fatal("providers model remained busy after ApplyProviders returned")
	}
	modelHits = textFieldHitsOf(driver, modelLabel)
	if len(modelHits) != 1 || modelHits[0].ReadOnly || modelHits[0].Disabled {
		t.Fatalf("%q hits after recovery = %+v, want 1 editable hit", modelLabel, modelHits)
	}
	assertEnabledButton(t, driver, applyLabel)
	clickHit(t, driver, modelHits[0])
	n := len([]rune(field.text))
	if err := driver.SelectText(n, n); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("-v2"); err != nil {
		t.Fatalf("typing into model field after recovery: %v", err)
	}
	paint(t, driver)
	if field.text != "model-alpha-next-v2" {
		t.Fatalf("model field text after recovery = %q, want %q", field.text, "model-alpha-next-v2")
	}
}

type blockingGlobalProviders struct {
	*fakeGlobalProviders
	saveCalls           atomic.Int32
	saveGate            blockingGate
	removeCalls         atomic.Int32
	removeGate          blockingGate
	useGlobalModelCalls atomic.Int32
	useGlobalModelGate  blockingGate
}

func (b *blockingGlobalProviders) SaveGlobalProvider(ctx context.Context, p agents.GlobalProvider, previousID string) ([]agents.GlobalProvider, error) {
	b.saveCalls.Add(1)
	if err := b.saveGate.Wait(ctx); err != nil {
		return nil, err
	}
	return b.fakeGlobalProviders.SaveGlobalProvider(ctx, p, previousID)
}

func (b *blockingGlobalProviders) RemoveGlobalProvider(ctx context.Context, id string) ([]agents.GlobalProvider, error) {
	b.removeCalls.Add(1)
	if err := b.removeGate.Wait(ctx); err != nil {
		return nil, err
	}
	return b.fakeGlobalProviders.RemoveGlobalProvider(ctx, id)
}

func (b *blockingGlobalProviders) UseGlobalModel(ctx context.Context, agent, providerID, modelID, key string) (agents.GlobalModelApplied, error) {
	b.useGlobalModelCalls.Add(1)
	if err := b.useGlobalModelGate.Wait(ctx); err != nil {
		return agents.GlobalModelApplied{}, err
	}
	return b.fakeGlobalProviders.UseGlobalModel(ctx, agent, providerID, modelID, key)
}

type blockingProbeKernel struct {
	ai.ProbeKernel
	iconCalls atomic.Int32
	iconGate  blockingGate
	iconURLs  []string
}

func (b *blockingProbeKernel) ProviderIconCandidates(ctx context.Context, baseURL string, allowsInsecureHTTP bool) (ai.IconCandidatesPlan, error) {
	b.iconCalls.Add(1)
	if err := b.iconGate.Wait(ctx); err != nil {
		return ai.IconCandidatesPlan{}, err
	}
	if len(b.iconURLs) > 0 {
		return ai.IconCandidatesPlan{
			URLs:                 slices.Clone(b.iconURLs),
			MaximumResponseBytes: 65536,
			TimeoutMilliseconds:  5000,
		}, nil
	}
	return b.ProbeKernel.ProviderIconCandidates(ctx, baseURL, allowsInsecureHTTP)
}

func openBlockingGlobalProvidersDriver(t *testing.T, source *fakeSource, list []agents.GlobalProvider) (*window, *blockingGlobalProviders, *app.Driver) {
	t.Helper()
	return openBlockingGlobalProvidersDriverWith(t, source, PageProviders, list, nil, nil, nil)
}

func openBlockingGlobalProvidersDriverWith(
	t *testing.T,
	source *fakeSource,
	page Page,
	list []agents.GlobalProvider,
	probeKernel ai.ProbeKernel,
	clipboard func(string) error,
	onWake func(),
) (*window, *blockingGlobalProviders, *app.Driver) {
	t.Helper()
	if source == nil {
		source = newFakeSource()
	}
	if probeKernel == nil {
		probeKernel = ai.NewClient(core.NewClient())
	}
	gp := &blockingGlobalProviders{
		fakeGlobalProviders: &fakeGlobalProviders{providers: list, agents: source},
	}
	keyStore := credentials.NewProviderKeyStore(filepath.Join(t.TempDir(), "ai-provider-keys.json"), nil, credentials.ProviderKeyStorageFile)
	_ = keyStore.Set(context.Background(), "lithe-relay", "primary", "sk-user-demo-secret-aszY")
	_ = keyStore.Set(context.Background(), "multi-key-relay", "a1", "sk-team-one-1111")
	_ = keyStore.Set(context.Background(), "multi-key-relay", "a2", "sk-team-two-2222")

	w := &window{ctrl: NewController(WindowOptions{
		Source:          source,
		GlobalProviders: gp,
		ProbeKernel:     probeKernel,
		ProviderKeys:    keyStore,
		Language:        func() i18n.Language { return i18n.English },
		Dark:            func() bool { return false },
		Agents:          func() []Agent { return testAgents() },
		Clipboard:       clipboard,
		Now:             func() time.Time { return testNow },
	})}
	w.model = newModel(w.ctrl.opts, page, func() {
		w.inv.Invalidate()
		if onWake != nil {
			onWake()
		}
	})
	t.Cleanup(func() {
		w.model.close()
		w.model.running.Wait()
	})
	w.model.start()

	config := w.config()
	config.Height = 1040
	driver, err := app.NewDriver(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	t.Cleanup(gp.saveGate.Release)
	t.Cleanup(gp.removeGate.Release)
	t.Cleanup(gp.useGlobalModelGate.Release)

	if err := driver.Resize(windowWidth, 1040); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	settle(t, w.model)
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)
	return w, gp, driver
}

func TestGlobalProviderModalDisabledInputsAndNoCloseWhileSaving(t *testing.T) {
	const dialogCloseLabel = "Close dialog"

	w, gp, driver := openBlockingGlobalProvidersDriver(t, nil, sampleGlobalProviders())
	m := w.model

	m.openEditGlobalProvider("lithe-relay")
	d := &m.globalProviders.edit
	d.accounts = append(d.accounts, globalAccountDraft{id: "backup", label: "Backup", protocol: agents.WireProtocolResponses})
	d.accounts[0].editing = true
	d.advancedOpen = true
	d.moreEndpointsOpen = true
	d.builtinPickerOpen = true
	d.detectionRows = []ai.ProtocolDetectionRow{
		{Protocol: agents.WireProtocolChatCompletions, BaseURL: "https://chat.example.com/v1", Result: ai.ProbeOutcome{Category: "noKey"}},
		{Protocol: agents.WireProtocolResponses, BaseURL: "https://api.example.com/v1", Result: ai.ProbeOutcome{Category: "ok", DurationMs: 2100}},
	}
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)

	if closeHits := buttonHitsOf(driver, dialogCloseLabel); len(closeHits) != 1 {
		t.Fatalf("close dialog buttons before saving = %+v, want 1", closeHits)
	}

	nameLabel := i18n.Shared(i18n.English, "desktop.aiWindow.globalProviders.field.name")
	urlLabel := i18n.Shared(i18n.English, "desktop.aiWindow.globalProviders.field.baseUrl")
	trialLabel := i18n.Shared(i18n.English, "desktop.aiWindow.globalProviders.trialModel")
	keyLabel := i18n.Shared(i18n.English, "desktop.aiWindow.globalProviders.apiKey")
	acctLabelPlaceholder := i18n.Shared(i18n.English, "desktop.aiWindow.globalProviders.accountLabelPlaceholder")
	addModelLabel := i18n.Shared(i18n.English, "desktop.aiWindow.globalProviders.addModel")
	idLabel := i18n.Shared(i18n.English, "desktop.aiWindow.globalProviders.field.id")
	chatLabel := w.wireProtocolLabel(agents.WireProtocolChatCompletions)
	saveLabel := i18n.Shared(i18n.English, "desktop.aiWindow.save")
	cancelLabel := i18n.Shared(i18n.English, "desktop.aiWindow.cancel")
	removeLabel := i18n.Shared(i18n.English, "desktop.aiWindow.globalProviders.remove")
	duplicateLabel := i18n.Shared(i18n.English, "desktop.aiWindow.globalProviders.duplicate")
	useAcctLabel := i18n.Shared(i18n.English, "desktop.aiWindow.globalProviders.useAccount")
	detectRowLabel := w.wireProtocolShortLabel(agents.WireProtocolChatCompletions)

	nameHit := textFieldHitsOf(driver, nameLabel)[0]
	clickHit(t, driver, nameHit)
	if err := driver.Type(" Edited"); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	wantName := d.name
	if wantName != "Lithe Relay Edited" {
		t.Fatalf("name while idle = %q, want %q", wantName, "Lithe Relay Edited")
	}
	nameFocusID := textFieldHitsOf(driver, nameLabel)[0].ID

	gp.saveGate.Arm(refusal("aiProviders.saveFailed"))
	clickHit(t, driver, assertEnabledButton(t, driver, saveLabel))
	gp.saveGate.Await(t, "SaveGlobalProvider")
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)

	if !d.saving || !d.open {
		t.Fatalf("globalProviderDialog while saving: saving=%v open=%v", d.saving, d.open)
	}
	assertAIWindowDisabledControlRejectsEdits(t, driver, nameLabel, nameFocusID, func() string { return d.name }, wantName)
	assertAIWindowDisabledControlRejectsEdits(t, driver, urlLabel, gfx.ID{}, func() string { return d.currentURL() }, "https://api.example.com/v1")
	assertAIWindowDisabledControlRejectsEdits(t, driver, trialLabel, gfx.ID{}, func() string { return d.trialModel }, "gpt-5")
	assertAIWindowDisabledControlRejectsEdits(t, driver, keyLabel, gfx.ID{}, func() string { return d.accounts[0].secret }, "")
	assertAIWindowDisabledControlRejectsEdits(t, driver, acctLabelPlaceholder, gfx.ID{}, func() string { return d.accounts[0].label }, "Work")

	// Scroll inside the modal body so the lower sections (models, Advanced, More endpoints) are visible.
	scrollModal := func(deltaY float32) {
		t.Helper()
		if err := driver.Scroll(gfx.ScrollEvent{X: windowWidth / 2, Y: 480, DeltaY: deltaY, Precise: true}); err != nil {
			t.Fatal(err)
		}
		paint(t, driver)
		paint(t, driver)
	}
	scrollModal(600)
	assertAIWindowDisabledControlRejectsEdits(t, driver, addModelLabel, gfx.ID{}, func() string { return d.addModelID }, "")
	assertAIWindowDisabledControlRejectsEdits(t, driver, idLabel, gfx.ID{}, func() string { return d.id }, "lithe-relay")
	assertAIWindowDisabledControlRejectsEdits(t, driver, chatLabel, gfx.ID{}, func() string { return d.baseURLs[agents.WireProtocolChatCompletions] }, "https://chat.example.com/v1")
	scrollModal(-600)

	assertDisabledButton(t, driver, saveLabel)
	assertDisabledButton(t, driver, cancelLabel)
	assertDisabledButton(t, driver, removeLabel)
	assertDisabledButton(t, driver, duplicateLabel)
	assertDisabledButton(t, driver, useAcctLabel)
	assertDisabledButton(t, driver, detectRowLabel)
	assertDisabledButton(t, driver, "cpu")

	// Escape, Close dialog button, and model re-entry must be blocked while saving.
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	if !d.open {
		t.Fatal("Escape dismissed globalProviderModal while saving")
	}
	if closeHits := buttonHitsOf(driver, dialogCloseLabel); len(closeHits) != 0 {
		t.Fatalf("close dialog buttons while saving = %+v, want none", closeHits)
	}

	acctCountBefore := len(d.accounts)
	m.saveGlobalProviderDialog()
	m.closeGlobalProviderDialog()
	m.openNewGlobalProvider()
	m.openEditGlobalProvider("multi-key-relay")
	m.duplicateGlobalProviderFromDialog()
	m.addDialogAccount()
	m.askRemoveGlobalProvider("lithe-relay", "Lithe Relay")
	m.confirmRemoveGlobalProvider()
	m.adoptDetectedProtocols()
	paint(t, driver)
	if gp.saveCalls.Load() != 1 || !d.open || !d.saving || d.editingID != "lithe-relay" || len(d.accounts) != acctCountBefore || m.globalProviders.confirmRemove.open {
		t.Fatalf("re-entry mutated saving modal: calls=%d open=%v saving=%v editingID=%q accounts=%d confirmRemove=%v",
			gp.saveCalls.Load(), d.open, d.saving, d.editingID, len(d.accounts), m.globalProviders.confirmRemove.open)
	}

	// After failed save, controls re-enable and idle Escape closes cleanly.
	gp.saveGate.Release()
	settle(t, m)
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)
	if d.saving || !d.open || d.problem == "" {
		t.Fatalf("after refusal: saving=%v open=%v problem=%q", d.saving, d.open, d.problem)
	}
	if nameHits := textFieldHitsOf(driver, nameLabel); len(nameHits) != 1 || nameHits[0].Disabled {
		t.Fatalf("%q after refusal = %+v, want 1 enabled hit", nameLabel, nameHits)
	}
	assertEnabledButton(t, driver, saveLabel)
	assertEnabledButton(t, driver, useAcctLabel)
	assertEnabledButton(t, driver, detectRowLabel)
	assertEnabledButton(t, driver, "cpu")
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	if d.open || d.editingID != "" {
		t.Fatalf("idle Escape did not clean up globalProviderModal: open=%v editingID=%q", d.open, d.editingID)
	}
}

func TestGlobalProviderImportModalNoCloseAndDisabledWhileBusy(t *testing.T) {
	const dialogCloseLabel = "Close dialog"

	source := newFakeSource()
	w, gp, driver := openBlockingGlobalProvidersDriver(t, source, sampleGlobalProviders())
	m := w.model

	importActionLabel := i18n.Shared(i18n.English, "desktop.aiWindow.globalProviders.importAction")
	clickHit(t, driver, assertEnabledButton(t, driver, importActionLabel))
	paint(t, driver)
	paint(t, driver)

	d := &m.globalProviders.importDialog
	if !d.open {
		t.Fatal("import button did not open import dialog")
	}
	if closeHits := buttonHitsOf(driver, dialogCloseLabel); len(closeHits) != 1 {
		t.Fatalf("import close buttons while idle = %+v, want 1", closeHits)
	}

	importBtnLabel := i18n.Shared(i18n.English, "desktop.aiWindow.globalProviders.importButton")
	cancelLabel := i18n.Shared(i18n.English, "desktop.aiWindow.cancel")
	importHits := buttonHitsOf(driver, importBtnLabel)
	if len(importHits) == 0 || importHits[0].Disabled {
		t.Fatalf("import row buttons while idle = %+v, want enabled buttons", importHits)
	}

	gp.saveGate.Arm(nil)
	clickHit(t, driver, importHits[0])
	gp.saveGate.Await(t, "SaveGlobalProvider")
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)

	if !d.busy || !d.open {
		t.Fatalf("importDialog while busy: busy=%v open=%v", d.busy, d.open)
	}
	for _, hit := range buttonHitsOf(driver, importBtnLabel) {
		if !hit.Disabled {
			t.Fatalf("import button %+v was not disabled while busy", hit)
		}
	}
	assertDisabledButton(t, driver, cancelLabel)

	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	if !d.open {
		t.Fatal("Escape dismissed importDialog while busy")
	}
	if closeHits := buttonHitsOf(driver, dialogCloseLabel); len(closeHits) != 0 {
		t.Fatalf("import close buttons while busy = %+v, want none", closeHits)
	}

	m.importAgentProvider(alphaKey, agents.ModelProvider{
		ID: "reentry-relay", Name: "Reentry Relay", BaseURL: "https://reentry.example.test/v1", Protocol: "responses",
	})
	paint(t, driver)
	if got := gp.saveCalls.Load(); got != 1 {
		t.Fatalf("SaveGlobalProvider calls while import busy = %d, want 1", got)
	}

	gp.saveGate.Release()
	settle(t, m)
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)
	if d.busy || !d.open {
		t.Fatalf("after import settled: busy=%v open=%v", d.busy, d.open)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	if d.open {
		t.Fatal("idle Escape did not close importDialog")
	}
}

func TestAgentSettingsDisabledFieldsRejectInputAndReentryWhileBusy(t *testing.T) {
	base := newFakeSource()
	base.mu.Lock()
	base.providers.Agents[0].Operations = append(base.providers.Agents[0].Operations, agents.ProviderOpSetSetting)
	base.providers.Agents[0].Settings = []agents.AgentSetting{
		{
			ID:     "envLocked",
			Label:  "Locked mode",
			Kind:   agents.AgentSettingText,
			Value:  "strict",
			Source: &agents.ValueSource{Layer: agents.LayerEnvironment, Variable: "ALPHA_LOCKED"},
		},
		{
			ID:     "notes",
			Label:  "Notes",
			Kind:   agents.AgentSettingText,
			Value:  "",
			Source: &agents.ValueSource{Layer: agents.LayerUser},
		},
		{
			ID:          "sandboxMode",
			Label:       "Sandbox mode",
			Description: "Controls CLI filesystem isolation.",
			Kind:        agents.AgentSettingSelect,
			Value:       "workspace-write",
			Options: []agents.ModelOption{
				{ID: "read-only", Name: "Read only"},
				{ID: "workspace-write", Name: "Workspace write"},
			},
			Source: &agents.ValueSource{Layer: agents.LayerUser},
		},
		{
			ID:     "autoApprove",
			Label:  "Auto approve",
			Kind:   agents.AgentSettingToggle,
			Value:  "false",
			Source: &agents.ValueSource{Layer: agents.LayerUser},
		},
	}
	base.mu.Unlock()

	w, src, driver := openAIWindowDriver(t, base, PageAgents, func(m *Model) {
		m.opts.Agents = func() []Agent { return testAgents()[:1] }
		m.toggleAgentDetail(alphaKey)
	})
	m := w.model

	// Environment-overridden text setting is disabled even when idle.
	assertAIWindowDisabledControlRejectsEdits(t, driver, "Locked mode", gfx.ID{}, func() string {
		return m.agentsUI.settingTexts[settingItem(alphaKey, "envLocked")]
	}, "")

	notesHit := textFieldHitsOf(driver, "Notes")[0]
	clickHit(t, driver, notesHit)
	if err := driver.Type("hello"); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	itemKey := settingItem(alphaKey, "notes")
	if got := m.agentsUI.settingTexts[itemKey]; got != "hello" {
		t.Fatalf("notes draft while idle = %q, want %q", got, "hello")
	}
	notesFocusID := textFieldHitsOf(driver, "Notes")[0].ID

	saveLabel := i18n.Shared(i18n.English, "desktop.aiWindow.save")
	src.applyProvidersGate.Arm(refusal("agentProviders.invalid"))
	clickHit(t, driver, assertEnabledButton(t, driver, saveLabel))
	src.applyProvidersGate.Await(t, "ApplyProviders")
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)

	if !m.providers.busy(itemKey) {
		t.Fatalf("providers model did not mark %q busy", itemKey)
	}
	assertAIWindowDisabledControlRejectsEdits(t, driver, "Notes", notesFocusID, func() string {
		return m.agentsUI.settingTexts[itemKey]
	}, "hello")
	assertDisabledButton(t, driver, saveLabel)

	// Re-entering applyAgentSetting while busy must not issue a second ApplyProviders call.
	m.applyAgentSetting(alphaKey, "notes", "duplicate", nil)
	paint(t, driver)
	if got := src.applyProvidersCalls.Load(); got != 1 {
		t.Fatalf("ApplyProviders calls while busy = %d, want 1", got)
	}

	src.applyProvidersGate.Release()
	settle(t, m)
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)
	if m.providers.busy(itemKey) {
		t.Fatal("setting remained busy after ApplyProviders returned")
	}
	notesHits := textFieldHitsOf(driver, "Notes")
	if len(notesHits) != 1 || notesHits[0].Disabled {
		t.Fatalf("Notes hits after refusal = %+v, want 1 enabled hit", notesHits)
	}
	assertEnabledButton(t, driver, saveLabel)
	clickHit(t, driver, notesHits[0])
	if err := driver.SelectText(5, 5); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("-ok"); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	if got := m.agentsUI.settingTexts[itemKey]; got != "hello-ok" {
		t.Fatalf("notes draft after recovery = %q, want %q", got, "hello-ok")
	}

	// Successful save clears the temporary draft.
	clickHit(t, driver, assertEnabledButton(t, driver, saveLabel))
	settle(t, m)
	paint(t, driver)
	if _, exists := m.agentsUI.settingTexts[itemKey]; exists {
		t.Fatalf("notes draft remained after successful save: %q", m.agentsUI.settingTexts[itemKey])
	}
}

func TestGlobalProviderModalFoldsAndInlineActionsGuardedWhileSaving(t *testing.T) {
	w, gp, driver := openBlockingGlobalProvidersDriver(t, nil, sampleGlobalProviders())
	m := w.model

	m.openNewGlobalProvider()
	d := &m.globalProviders.edit
	d.name = "Fold Guard Relay"
	d.setCurrentURL("https://fold.example.com/v1")
	d.newKey = "sk-fold-1234"
	for i := 0; i < collapsedModelChips+3; i++ {
		d.models = append(d.models, agents.GlobalModel{
			ID:       "model-" + strconv.Itoa(i+1),
			Protocol: agents.WireProtocolChatCompletions,
			Selected: i%2 == 0,
		})
	}
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)

	advancedLabel := i18n.Shared(i18n.English, "desktop.aiWindow.globalProviders.advanced")
	moreEndpointsLabel := i18n.Shared(i18n.English, "desktop.aiWindow.globalProviders.moreEndpoints")
	showKeyLabel := i18n.Shared(i18n.English, "desktop.aiWindow.globalProviders.showKey")
	filterSelectedLabel := i18n.Shared(i18n.English, "desktop.aiWindow.globalProviders.filterSelected")
	showRemainingLabel := i18n.SharedFormat(i18n.English, "desktop.aiWindow.globalProviders.showRemaining", map[string]string{
		"count": strconv.Itoa(3),
	})
	saveLabel := i18n.Shared(i18n.English, "desktop.aiWindow.globalProviders.addAction")

	// Scroll to verify Advanced & More endpoints folds are enabled while idle, then scroll back.
	scrollModal := func(deltaY float32) {
		t.Helper()
		if err := driver.Scroll(gfx.ScrollEvent{X: windowWidth / 2, Y: 480, DeltaY: deltaY, Precise: true}); err != nil {
			t.Fatal(err)
		}
		paint(t, driver)
		paint(t, driver)
	}
	scrollModal(600)
	assertEnabledButton(t, driver, advancedLabel)
	assertEnabledButton(t, driver, moreEndpointsLabel)
	scrollModal(-600)

	gp.saveGate.Arm(refusal("aiProviders.saveFailed"))
	clickHit(t, driver, assertEnabledButton(t, driver, saveLabel))
	gp.saveGate.Await(t, "SaveGlobalProvider")
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)

	if !d.saving {
		t.Fatal("globalProviderDialog did not enter saving state")
	}
	assertDisabledButton(t, driver, showKeyLabel)
	assertDisabledButton(t, driver, filterSelectedLabel)
	assertDisabledButton(t, driver, showRemainingLabel)

	scrollModal(600)
	assertDisabledButton(t, driver, advancedLabel)
	assertDisabledButton(t, driver, moreEndpointsLabel)
	// Clicking disabled fold buttons while saving must not toggle fold state.
	clickHit(t, driver, buttonHitsOf(driver, advancedLabel)[0])
	clickHit(t, driver, buttonHitsOf(driver, moreEndpointsLabel)[0])
	paint(t, driver)
	if d.advancedOpen || d.moreEndpointsOpen {
		t.Fatalf("disabled fold buttons toggled while saving: advancedOpen=%v moreEndpointsOpen=%v", d.advancedOpen, d.moreEndpointsOpen)
	}
	scrollModal(-600)

	gp.saveGate.Release()
	settle(t, m)
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)
	scrollModal(600)
	assertEnabledButton(t, driver, advancedLabel)
	assertEnabledButton(t, driver, moreEndpointsLabel)
}

func TestGlobalProviderFetchIconLateResponseDoesNotMutateOrLockWhileSaving(t *testing.T) {
	var pngBuf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.RGBA{R: 12, G: 120, B: 240, A: 255})
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	pngBytes := pngBuf.Bytes()

	var failHTTP atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failHTTP.Load() {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBytes)
	}))
	t.Cleanup(srv.Close)

	kernel := &blockingProbeKernel{
		ProbeKernel: ai.NewClient(core.NewClient()),
		iconURLs:    []string{srv.URL + "/icon.png"},
	}
	woke := make(chan struct{}, 32)
	w, gp, driver := openBlockingGlobalProvidersDriverWith(t, nil, PageProviders, sampleGlobalProviders(), kernel, nil, func() {
		select {
		case woke <- struct{}{}:
		default:
		}
	})
	t.Cleanup(kernel.iconGate.Release)

	m := w.model
	m.openEditGlobalProvider("lithe-relay")
	settle(t, m)
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)

	d := &m.globalProviders.edit
	fetchLabel := i18n.Shared(i18n.English, "desktop.aiWindow.globalProviders.fetchIcon")
	fetchingLabel := i18n.Shared(i18n.English, "desktop.aiWindow.globalProviders.fetchingIcon")
	saveLabel := i18n.Shared(i18n.English, "desktop.aiWindow.save")

	awaitFetchPost := func() {
		t.Helper()
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		for d.fetchingIcon {
			select {
			case <-woke:
				paint(t, driver)
			case <-timer.C:
				t.Fatal("timed out waiting for fetchGlobalProviderIcon m.post")
			}
		}
	}

	// Case 1: Late successful icon fetch arrives while saving -> must reset fetchingIcon without mutating icon preview.
	kernel.iconGate.Arm(nil)
	clickHit(t, driver, assertEnabledButton(t, driver, fetchLabel))
	kernel.iconGate.Await(t, "ProviderIconCandidates#1")
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)
	if !d.fetchingIcon {
		t.Fatal("dialog did not enter fetchingIcon state")
	}

	gp.saveGate.Arm(refusal("aiProviders.saveFailed"))
	clickHit(t, driver, assertEnabledButton(t, driver, saveLabel))
	gp.saveGate.Await(t, "SaveGlobalProvider#1")
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)

	kernel.iconGate.Release()
	awaitFetchPost()
	if d.fetchingIcon {
		t.Fatal("fetchingIcon stayed true after late fetch finished during save")
	}
	if d.icon == nil || d.icon.Kind != "builtin" || d.icon.Name != "sparkles" || len(d.pendingIconBytes) != 0 {
		t.Fatalf("late icon fetch mutated preview while saving: icon=%+v pendingBytes=%d", d.icon, len(d.pendingIconBytes))
	}

	gp.saveGate.Release()
	settle(t, m)
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)
	assertEnabledButton(t, driver, fetchLabel)
	if hits := buttonHitsOf(driver, fetchingLabel); len(hits) != 0 {
		t.Fatalf("fetching button still shown after save failure: %+v", hits)
	}

	// Case 2: Late failed icon fetch arrives while saving -> must reset fetchingIcon without writing iconErr.
	failHTTP.Store(true)
	kernel.iconGate.Arm(nil)
	clickHit(t, driver, assertEnabledButton(t, driver, fetchLabel))
	kernel.iconGate.Await(t, "ProviderIconCandidates#2")
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)

	gp.saveGate.Arm(refusal("aiProviders.saveFailed"))
	clickHit(t, driver, assertEnabledButton(t, driver, saveLabel))
	gp.saveGate.Await(t, "SaveGlobalProvider#2")
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)

	kernel.iconGate.Release()
	awaitFetchPost()
	if d.fetchingIcon || d.iconErr != "" {
		t.Fatalf("late failed icon fetch left fetchingIcon=%v iconErr=%q", d.fetchingIcon, d.iconErr)
	}
	gp.saveGate.Release()
	settle(t, m)
	w.inv.Invalidate()
	paint(t, driver)
	assertEnabledButton(t, driver, fetchLabel)
}

func TestApplyGlobalModelReentryAndGlobalProviderRowKeyDisabledWhileBusy(t *testing.T) {
	// Part A: applyGlobalModel must reject re-entry while fieldKey(agent, SetModel) is busy.
	t.Run("applyGlobalModel-reentry", func(t *testing.T) {
		w, gp, driver := openBlockingGlobalProvidersDriverWith(t, nil, PageAgents, sampleGlobalProviders(), nil, nil, nil)
		m := w.model
		m.loadGlobalProviders()
		settle(t, m)

		gp.useGlobalModelGate.Arm(refusal("agentProviders.invalid"))
		m.applyGlobalModel(alphaKey, "lithe-relay", "gpt-5")
		gp.useGlobalModelGate.Await(t, "UseGlobalModel")
		w.inv.Invalidate()
		paint(t, driver)

		if !m.providers.busy(fieldKey(alphaKey, agents.ProviderOpSetModel)) {
			t.Fatal("providers model did not mark alpha model busy during applyGlobalModel")
		}
		m.applyGlobalModel(alphaKey, "lithe-relay", "gpt-4.1")
		paint(t, driver)
		if got := gp.useGlobalModelCalls.Load(); got != 1 {
			t.Fatalf("UseGlobalModel calls while busy = %d, want 1", got)
		}
		gp.useGlobalModelGate.Release()
		settle(t, m)
	})

	// Part B: row key reveal and copy buttons must be disabled while toggling or removing that provider.
	t.Run("row-key-actions-disabled-while-busy", func(t *testing.T) {
		var clipboardMu sync.Mutex
		var clipboardWrites []string
		clip := func(text string) error {
			clipboardMu.Lock()
			clipboardWrites = append(clipboardWrites, text)
			clipboardMu.Unlock()
			return nil
		}
		w, gp, driver := openBlockingGlobalProvidersDriverWith(t, nil, PageProviders, sampleGlobalProviders(), nil, clip, nil)
		m := w.model

		// Reveal lithe-relay's active key first so both the reveal button and Copy button are visible.
		m.revealGlobalRowKey("lithe-relay", "primary")
		settle(t, m)
		w.inv.Invalidate()
		paint(t, driver)
		paint(t, driver)

		const plainSecret = "sk-user-demo-secret-aszY"
		copyLabel := i18n.Shared(i18n.English, "desktop.aiWindow.globalProviders.copyKey")
		assertEnabledButton(t, driver, plainSecret)
		assertEnabledButton(t, driver, copyLabel)

		// Toggle lithe-relay off while saveGate is held -> row becomes busy.
		gp.saveGate.Arm(refusal("aiProviders.saveFailed"))
		toggleHits := hitsOf(driver, "Lithe Relay")
		var switchHit gfx.Hit
		for _, h := range toggleHits {
			if h.Role == gfx.RoleSwitch {
				switchHit = h
				break
			}
		}
		if switchHit.ID.IsZero() {
			t.Fatalf("no switch hit found for Lithe Relay in %+v", toggleHits)
		}
		clickHit(t, driver, switchHit)
		gp.saveGate.Await(t, "SaveGlobalProvider-toggle")
		w.inv.Invalidate()
		paint(t, driver)
		paint(t, driver)

		if !m.globalProviders.busy("lithe-relay") {
			t.Fatal("globalProviders did not mark lithe-relay busy while toggling")
		}
		assertDisabledButton(t, driver, plainSecret)
		assertDisabledButton(t, driver, copyLabel)

		// Direct model calls while busy must not hide/clear the key or write clipboard.
		m.revealGlobalRowKey("lithe-relay", "primary")
		m.copyGlobalKey("lithe-relay", "primary", plainSecret)
		clipboardMu.Lock()
		copiedCount := len(clipboardWrites)
		clipboardMu.Unlock()
		if m.globalProviders.revealedRowKey == "" || copiedCount != 0 {
			t.Fatalf("busy row allowed key/copy action: revealed=%q copiedCount=%d", m.globalProviders.revealedRowKey, copiedCount)
		}

		gp.saveGate.Release()
		settle(t, m)
		w.inv.Invalidate()
		paint(t, driver)
		paint(t, driver)
		assertEnabledButton(t, driver, plainSecret)
		assertEnabledButton(t, driver, copyLabel)
	})
}

func TestPlanApplyDialogNoCloseAndReentryWhileApplying(t *testing.T) {
	const dialogCloseLabel = "Close dialog"

	w, src, driver := openAIWindowDriver(t, newFakeSource(), PageAgents, nil)
	m := w.model
	m.previewPlan(focusPlan)
	settle(t, m)
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)

	d := &m.plans.apply
	if !d.open || d.preview == nil {
		t.Fatalf("planApplyDialog did not open with preview: open=%v preview=%v", d.open, d.preview)
	}
	if closeHits := buttonHitsOf(driver, dialogCloseLabel); len(closeHits) != 1 {
		t.Fatalf("close dialog buttons before applying = %+v, want 1", closeHits)
	}
	cancelLabel := i18n.Shared(i18n.English, "desktop.aiWindow.cancel")
	applyLabel := i18n.Shared(i18n.English, "desktop.aiWindow.plans.apply")
	applyingLabel := i18n.Shared(i18n.English, "desktop.aiWindow.plans.applying")
	assertEnabledButton(t, driver, cancelLabel)

	src.applyPlanGate.Arm(refusal("agentPlans.applyFailed"))
	clickHit(t, driver, assertEnabledButton(t, driver, applyLabel))
	src.applyPlanGate.Await(t, "ApplyPlan")
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)

	if !d.applying || !d.open {
		t.Fatalf("planApplyDialog while applying: applying=%v open=%v", d.applying, d.open)
	}
	assertDisabledButton(t, driver, cancelLabel)
	assertDisabledButton(t, driver, applyingLabel)
	if closeHits := buttonHitsOf(driver, dialogCloseLabel); len(closeHits) != 0 {
		t.Fatalf("close dialog buttons while applying = %+v, want none", closeHits)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	if !d.open {
		t.Fatal("Escape dismissed planApplyDialog while applying")
	}

	m.closeApply()
	m.applyPlan()
	m.previewPlan(reviewPlan)
	paint(t, driver)
	if src.applyPlanCalls.Load() != 1 || !d.open || !d.applying || d.plan != focusPlan {
		t.Fatalf("re-entry mutated applying plan dialog: calls=%d open=%v applying=%v plan=%q",
			src.applyPlanCalls.Load(), d.open, d.applying, d.plan)
	}

	// Failure unlocks Cancel, Close button, and Escape so the error state is never locked.
	src.applyPlanGate.Release()
	settle(t, m)
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)
	if d.applying || !d.open || m.plans.notice != "agentPlans.applyFailed" {
		t.Fatalf("after ApplyPlan failure: applying=%v open=%v notice=%q", d.applying, d.open, m.plans.notice)
	}
	assertEnabledButton(t, driver, cancelLabel)
	if closeHits := buttonHitsOf(driver, dialogCloseLabel); len(closeHits) != 1 {
		t.Fatalf("close dialog buttons after failure = %+v, want 1", closeHits)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	if d.open {
		t.Fatal("Escape after ApplyPlan failure did not close planApplyDialog")
	}

	// agentPlans.stateChanged must also clear d.applying and unlock re-preview cancellation.
	plansOf(src.fakeSource, func(p *plansFake) { p.stale = 1 })
	m.previewPlan(focusPlan)
	settle(t, m)
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)
	src.applyPlanGate.Arm(nil)
	clickHit(t, driver, assertEnabledButton(t, driver, applyLabel))
	src.applyPlanGate.Await(t, "ApplyPlan#stateChanged")
	src.applyPlanGate.Release()
	settle(t, m)
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)
	if d.applying || !d.open || !d.again {
		t.Fatalf("after stateChanged: applying=%v open=%v again=%v", d.applying, d.open, d.again)
	}
	assertEnabledButton(t, driver, cancelLabel)
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	if d.open {
		t.Fatal("Escape after stateChanged re-preview did not close planApplyDialog")
	}
}

func TestServerCheckDialogNoCloseWhileSavingAndCancellableWhileRunning(t *testing.T) {
	const dialogCloseLabel = "Close dialog"

	w, src, driver := openAIWindowDriver(t, newFakeSource(), PageLibrary, func(m *Model) {
		m.showLibraryTab(libraryServers)
	})
	m := w.model
	closeLabel := i18n.Shared(i18n.English, "desktop.aiWindow.library.close")
	saveToolsLabel := i18n.Shared(i18n.English, "desktop.aiWindow.library.check.saveTools")
	// Windows custom titlebar also renders a caption button labeled "Close" at Layer 65535;
	// match only the modal dialog button on the same layer as a known modal control.
	assertModalClose := func(modalLayer uint16, wantDisabled bool) gfx.Hit {
		t.Helper()
		var hits []gfx.Hit
		for _, hit := range buttonHitsOf(driver, closeLabel) {
			if hit.Layer == modalLayer {
				hits = append(hits, hit)
			}
		}
		if len(hits) != 1 || hits[0].Disabled != wantDisabled {
			t.Fatalf("%q modal button hits on layer %d = %+v, want 1 hit with Disabled=%v", closeLabel, modalLayer, hits, wantDisabled)
		}
		return hits[0]
	}

	// Phase 1: d.running (read-only probe) MUST stay cancellable via Close / Close dialog / Escape.
	src.checkServerGate.Arm(nil)
	m.checkServer("docs-search")
	src.checkServerGate.Await(t, "CheckServer#1")
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)

	c := &m.library.check
	if !c.open || !c.running {
		t.Fatalf("serverCheckDialog while running: open=%v running=%v", c.open, c.running)
	}
	closeHits := buttonHitsOf(driver, dialogCloseLabel)
	if len(closeHits) != 1 {
		t.Fatalf("close dialog buttons while running = %+v, want 1", closeHits)
	}
	assertModalClose(closeHits[0].Layer, false)
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	if c.open {
		t.Fatal("Escape did not cancel running read-only serverCheckDialog")
	}
	src.checkServerGate.Release()
	settle(t, m)
	if c.open || c.result != nil {
		t.Fatalf("late check answer leaked after cancel: open=%v result=%v", c.open, c.result)
	}

	// Phase 2: d.saving (saving checked tools) MUST block Close / NoClose / Escape and re-entry.
	m.checkServer("docs-search")
	settle(t, m)
	m.switchCheckedTool("search", false)
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)

	src.saveLibraryGate.Arm(refusal("agentLibrary.saveFailed"))
	clickHit(t, driver, assertEnabledButton(t, driver, saveToolsLabel))
	src.saveLibraryGate.Await(t, "SaveLibrary")
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)

	if !c.open || !c.saving {
		t.Fatalf("serverCheckDialog while saving: open=%v saving=%v", c.open, c.saving)
	}
	assertDisabledButton(t, driver, saveToolsLabel)
	assertModalClose(buttonHitsOf(driver, saveToolsLabel)[0].Layer, true)
	if closeHits := buttonHitsOf(driver, dialogCloseLabel); len(closeHits) != 0 {
		t.Fatalf("close dialog buttons while saving = %+v, want none", closeHits)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	if !c.open {
		t.Fatal("Escape dismissed serverCheckDialog while saving")
	}

	m.closeServerCheck()
	m.saveCheckedTools()
	m.runServerCheck()
	m.checkServer("issue-tracker")
	m.switchCheckedTool("search", true)
	paint(t, driver)
	if src.saveLibraryCalls.Load() != 1 || !c.open || !c.saving || c.name != "docs-search" || !c.toolOff("search") {
		t.Fatalf("re-entry mutated saving check dialog: saveCalls=%d open=%v saving=%v name=%q toolOff=%v",
			src.saveLibraryCalls.Load(), c.open, c.saving, c.name, c.toolOff("search"))
	}

	src.saveLibraryGate.Release()
	settle(t, m)
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)
	if c.saving || !c.open {
		t.Fatalf("after save failure: saving=%v open=%v", c.saving, c.open)
	}
	closeHits = buttonHitsOf(driver, dialogCloseLabel)
	if len(closeHits) != 1 {
		t.Fatalf("close dialog buttons after failure = %+v, want 1", closeHits)
	}
	assertModalClose(closeHits[0].Layer, false)
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	if c.open {
		t.Fatal("Escape after save failure did not close serverCheckDialog")
	}
}

func TestLibraryPasteServersCancellableWhileReadingResetsState(t *testing.T) {
	const dialogCloseLabel = "Close dialog"

	base := newFakeSource()
	base.parsed = agents.ParsedServers{
		Servers: []agents.LibraryServer{{Name: "notes-mcp", Transport: "stdio", Command: "notes-server"}},
	}
	w, src, driver := openAIWindowDriver(t, base, PageLibrary, func(m *Model) {
		m.showLibraryTab(libraryServers)
	})
	w.model.openServer("")
	d := &w.model.library.server
	d.showPaste(true)
	d.pasted = `{"notes":{"command":"notes"}}`
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)

	readLabel := i18n.Shared(i18n.English, "desktop.aiWindow.library.servers.read")
	cancelLabel := i18n.Shared(i18n.English, "desktop.aiWindow.cancel")

	src.parseGate.Arm(nil)
	clickHit(t, driver, assertEnabledButton(t, driver, readLabel))
	src.parseGate.Await(t, "ParseServers")
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)

	if !d.open || !d.reading {
		t.Fatalf("serverDialog while reading: open=%v reading=%v", d.open, d.reading)
	}
	if closeHits := buttonHitsOf(driver, dialogCloseLabel); len(closeHits) != 1 {
		t.Fatalf("close dialog buttons while reading = %+v, want 1", closeHits)
	}
	clickHit(t, driver, assertEnabledButton(t, driver, cancelLabel))
	paint(t, driver)
	if d.open || d.reading {
		t.Fatalf("after Cancel while reading: open=%v reading=%v, want both false", d.open, d.reading)
	}
	src.parseGate.Release()
	settle(t, w.model)
	if d.open || d.reading || d.filled {
		t.Fatalf("after late ParseServers settled: open=%v reading=%v filled=%v", d.open, d.reading, d.filled)
	}

	// Escape must also dismiss serverDialog while reading and reset reading/pasteRun cleanly.
	w.model.openServer("")
	d.showPaste(true)
	d.pasted = `{"notes":{"command":"notes"}}`
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)
	src.parseGate.Arm(nil)
	clickHit(t, driver, assertEnabledButton(t, driver, readLabel))
	src.parseGate.Await(t, "ParseServers#Escape")
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	if d.open || d.reading {
		t.Fatalf("after Escape while reading: open=%v reading=%v, want both false", d.open, d.reading)
	}
	src.parseGate.Release()
	settle(t, w.model)
	if d.open || d.reading || d.filled {
		t.Fatalf("after Escape late ParseServers settled: open=%v reading=%v filled=%v", d.open, d.reading, d.filled)
	}
}

func TestLibraryImportInstructionsDialogCancelClosesAndLeavesServerDialogUntouched(t *testing.T) {
	w, _, driver := openAIWindowDriver(t, newFakeSource(), PageLibrary, func(m *Model) {
		m.showLibraryTab(libraryInstructions)
	})
	m := w.model
	m.library.pasteRun = 7
	m.library.server = serverDialog{open: false, reading: true}
	m.openImport(gammaKey)
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)

	if !m.library.importing.open {
		t.Fatal("importDialog did not open")
	}
	cancelLabel := i18n.Shared(i18n.English, "desktop.aiWindow.cancel")
	clickHit(t, driver, assertEnabledButton(t, driver, cancelLabel))
	paint(t, driver)

	if m.library.importing.open {
		t.Fatal("Cancel did not close importDialog")
	}
	if m.library.pasteRun != 7 || !m.library.server.reading {
		t.Fatalf("importDialog Cancel mutated server paste state: pasteRun=%d server.reading=%v", m.library.pasteRun, m.library.server.reading)
	}
}
