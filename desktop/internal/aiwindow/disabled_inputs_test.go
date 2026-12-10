package aiwindow

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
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

func assertAIWindowDisabledControlRejectsEdits(t *testing.T, driver *app.Driver, label string, priorFocusID gfx.ID, current func() string, want string) {
	t.Helper()
	hits := textFieldHitsOf(driver, label)
	if len(hits) != 1 {
		t.Fatalf("%q textfield hits = %d, want 1", label, len(hits))
	}
	hit := hits[0]
	if !hit.Disabled {
		t.Fatalf("%q hit = role %v disabled %v, want RoleTextField disabled=true", label, hit.Role, hit.Disabled)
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
