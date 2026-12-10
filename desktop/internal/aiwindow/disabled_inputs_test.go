package aiwindow

import (
	"context"
	"errors"
	"runtime"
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

func assertAIWindowDisabledControlRejectsEdits(t *testing.T, driver *app.Driver, label string, priorFocusID gfx.ID, current func() string, want string) {
	t.Helper()
	hits := hitsOf(driver, label)
	if len(hits) != 1 {
		t.Fatalf("%q hits = %d, want 1", label, len(hits))
	}
	hit := hits[0]
	if hit.Role != gfx.RoleTextField || !hit.Disabled {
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

func TestLibraryInstructionsExtraDisabledAreaRejectsInputWhileSaving(t *testing.T) {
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
	w.model.library.openAgent = alphaKey
	w.inv.Invalidate()
	paint(t, driver)
	paint(t, driver)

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
