package logwindow

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

type busyGateSource struct {
	*exportSource
	mu           sync.Mutex
	clearCalls   int
	clearEntered chan struct{}
	clearOnce    sync.Once
	clearRelease chan struct{}
}

func (s *busyGateSource) ClearLogs() error {
	s.mu.Lock()
	s.clearCalls++
	entered, release := s.clearEntered, s.clearRelease
	s.mu.Unlock()
	if entered != nil {
		s.clearOnce.Do(func() { close(entered) })
	}
	if release != nil {
		<-release
	}
	return nil
}

func (s *busyGateSource) clearCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clearCalls
}

func (s *busyGateSource) CollectCalls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.queries)
}

func openExportTestWindow(t *testing.T, model *Model) (*window, *app.Driver, chan struct{}) {
	t.Helper()
	var current atomic.Pointer[i18n.Messages]
	current.Store(i18n.For(i18n.English))
	controller := NewController(WindowOptions{Text: current.Load})
	w := newWindow(controller, model)
	woke := make(chan struct{}, 1)
	// Wire Wake before app.NewDriver triggers the initial paint and starts background tasks.
	model.opts.Wake = func() {
		w.inv.Invalidate()
		select {
		case woke <- struct{}{}:
		default:
		}
	}
	controller.current = w
	driver, err := app.NewDriver(w.config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	return w, driver, woke
}

func waitForSignal(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	timer := time.NewTimer(settleLimit)
	defer timer.Stop()
	select {
	case <-ch:
	case <-timer.C:
		t.Fatalf("timed out waiting for %s", what)
	}
}

func waitExportState(t *testing.T, driver *app.Driver, woke <-chan struct{}, what string, done func() bool) {
	t.Helper()
	timer := time.NewTimer(settleLimit)
	defer timer.Stop()
	for !done() {
		select {
		case <-woke:
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
		case <-timer.C:
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func assertNativeExportChoices(t *testing.T, driver *app.Driver, w *window, wantDisabled bool) {
	t.Helper()
	m := &w.text.Logs.ExportDialog
	logs := &w.text.Logs
	radios := []struct {
		label       string
		wantChecked bool
	}{
		{m.CurrentSession, w.model.export.scope == exportCurrent},
		{m.RecentSessions, w.model.export.scope == exportRecent},
		{m.Last24Hours, w.model.export.scope == exportDay},
		{logs.AllChannels, !w.model.export.currentFilterOnly},
		{m.CurrentFilter, w.model.export.currentFilterOnly},
	}
	for _, r := range radios {
		hits := hitsWhere(driver, func(h gfx.Hit) bool {
			return h.Role == gfx.RoleRadio && h.Label == r.label
		})
		if len(hits) == 0 {
			t.Fatalf("radio %q missing RoleRadio hit (disabled=%v)", r.label, wantDisabled)
		}
		hit := hits[len(hits)-1]
		if hit.Disabled != wantDisabled {
			t.Fatalf("radio %q Disabled = %v, want %v", r.label, hit.Disabled, wantDisabled)
		}
		if hit.Checked != r.wantChecked {
			t.Fatalf("radio %q Checked = %v, want %v", r.label, hit.Checked, r.wantChecked)
		}
	}
	envHits := hitsWhere(driver, func(h gfx.Hit) bool {
		return h.Role == gfx.RoleCheckbox && h.Label == m.Environment
	})
	if len(envHits) == 0 {
		t.Fatalf("checkbox %q missing RoleCheckbox hit (disabled=%v)", m.Environment, wantDisabled)
	}
	envHit := envHits[len(envHits)-1]
	if envHit.Disabled != wantDisabled {
		t.Fatalf("checkbox %q Disabled = %v, want %v", m.Environment, envHit.Disabled, wantDisabled)
	}
	if envHit.Checked != w.model.export.includeEnvironment {
		t.Fatalf("checkbox %q Checked = %v, want %v", m.Environment, envHit.Checked, w.model.export.includeEnvironment)
	}
	if envHit.Bounds.Width <= 40 {
		t.Fatalf("checkbox %q hit width = %.1f, want room for its label beside the box", m.Environment, envHit.Bounds.Width)
	}
}

func TestExportSheetDisabledControlsUseNativeVivaHitsAndLockWhileChoosing(t *testing.T) {
	fx := newExportFixture(t)
	saveEntered := make(chan struct{})
	saveRelease := make(chan struct{})
	var saveOnce sync.Once
	var releaseOnce sync.Once
	releaseSave := func() { releaseOnce.Do(func() { close(saveRelease) }) }
	fx.model.opts.SaveFile = func(string) (string, error) {
		saveOnce.Do(func() { close(saveEntered) })
		<-saveRelease
		return "", nil
	}
	w, driver, woke := openExportTestWindow(t, fx.model)
	// Registered after openTestWindow/newExportFixture so LIFO cleanup releases SaveFile first.
	t.Cleanup(releaseSave)

	clickLabeled(t, driver, w.text.Logs.ExportLabel)
	waitExportState(t, driver, woke, "staged export preview", func() bool {
		return fx.model.export.phase == exportAwaiting
	})
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	assertNativeExportChoices(t, driver, w, false)

	clickLabeled(t, driver, w.text.Logs.ExportDialog.Export)
	waitForSignal(t, saveEntered, "SaveFile dialog to start")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	e := &fx.model.export
	if !e.choosing || !fx.model.exportBusy() {
		t.Fatalf("expected choosing & exportBusy, got choosing=%v phase=%d busy=%v", e.choosing, e.phase, fx.model.busy)
	}

	assertNativeExportChoices(t, driver, w, true)

	// Clicking disabled native controls must leave choices unchanged.
	clickLabeled(t, driver, w.text.Logs.ExportDialog.Last24Hours)
	clickLabeled(t, driver, w.text.Logs.ExportDialog.CurrentFilter)
	clickLabeled(t, driver, w.text.Logs.ExportDialog.Environment)
	if e.scope != exportCurrent || e.currentFilterOnly || !e.includeEnvironment {
		t.Fatalf("disabled choice clicks mutated state: scope=%d filterOnly=%v includeEnv=%v",
			e.scope, e.currentFilterOnly, e.includeEnvironment)
	}

	// Primary Export and Cancel buttons must be disabled while choosing a destination.
	exportHit := hitLabeled(t, driver, w.text.Logs.ExportDialog.Export)
	if !exportHit.Disabled {
		t.Fatal("Export button remained enabled while SaveFile dialog is active")
	}
	cancelHit := hitLabeled(t, driver, w.text.Logs.Cancel)
	if !cancelHit.Disabled {
		t.Fatal("Cancel button remained enabled while SaveFile dialog is active")
	}

	// Cancel click, Escape, and scrim click must not dismiss the locked sheet.
	clickHit(t, driver, cancelHit)
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Click(8, 8); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !e.presented || !e.choosing {
		t.Fatalf("locked export sheet was dismissed while choosing: presented=%v choosing=%v", e.presented, e.choosing)
	}

	// Releasing SaveFile with cancellation re-enables controls and allows dismissing again.
	releaseSave()
	waitExportState(t, driver, woke, "SaveFile cancellation to settle", func() bool {
		return !e.choosing
	})
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	assertNativeExportChoices(t, driver, w, false)
	if hitLabeled(t, driver, w.text.Logs.ExportDialog.Export).Disabled {
		t.Fatal("Export button stayed disabled after SaveFile cancelled")
	}
	if hitLabeled(t, driver, w.text.Logs.Cancel).Disabled {
		t.Fatal("Cancel button stayed disabled after SaveFile cancelled")
	}
	clickLabeled(t, driver, w.text.Logs.Cancel)
	if e.presented {
		t.Fatal("Cancel did not dismiss export sheet after SaveFile cancelled")
	}
}

func TestExportSheetLocksWhilePackingAndModelGuardsChoiceSetters(t *testing.T) {
	fx := newExportFixture(t)
	source := &busyGateSource{
		exportSource: fx.source,
		clearEntered: make(chan struct{}),
		clearRelease: make(chan struct{}),
	}
	var releaseOnce sync.Once
	releaseClear := func() { releaseOnce.Do(func() { close(source.clearRelease) }) }
	fx.model.opts.Source = source
	w, driver, woke := openExportTestWindow(t, fx.model)
	t.Cleanup(releaseClear)

	clickLabeled(t, driver, w.text.Logs.ExportLabel)
	waitExportState(t, driver, woke, "staged export preview", func() bool {
		return fx.model.export.phase == exportAwaiting
	})
	e := &fx.model.export
	savedPhase := e.phase
	e.phase = exportExporting
	t.Cleanup(func() {
		if e.phase == exportExporting {
			e.phase = savedPhase
		}
	})
	w.inv.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	assertNativeExportChoices(t, driver, w, true)
	if !hitLabeled(t, driver, w.text.Logs.ExportDialog.Export).Disabled {
		t.Fatal("Export button enabled while packing")
	}
	cancelHit := hitLabeled(t, driver, w.text.Logs.Cancel)
	if !cancelHit.Disabled {
		t.Fatal("Cancel button enabled while packing")
	}
	clickHit(t, driver, cancelHit)
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Click(8, 8); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !e.presented {
		t.Fatal("export sheet dismissed while packing")
	}

	// Model choice setters must ignore calls while exportBusy() is true.
	fx.model.setExportRange(exportDay)
	fx.model.setExportFilterOnly(true)
	fx.model.setExportEnvironment(false)
	if e.scope != exportCurrent || e.currentFilterOnly || !e.includeEnvironment {
		t.Fatalf("choice setters mutated state while busy: scope=%d filterOnly=%v includeEnv=%v",
			e.scope, e.currentFilterOnly, e.includeEnvironment)
	}

	// Retry button must be disabled while exportFailed coincides with m.busy.
	e.phase = savedPhase
	fx.source.fail(errors.New("archive failed"))
	fx.model.exportFailure(stageArchive, errors.New("archive failed"))
	beforeCollect := source.CollectCalls()
	fx.model.clearLogs()
	waitForSignal(t, source.clearEntered, "clearLogs to start")
	w.inv.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	retryHit := hitLabeled(t, driver, w.text.Logs.Retry)
	if !retryHit.Disabled {
		t.Fatal("Retry button enabled while storage operation is busy")
	}
	clickHit(t, driver, retryHit)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if got := source.CollectCalls(); got != beforeCollect {
		t.Fatalf("disabled Retry triggered Collect: got %d calls, want %d", got, beforeCollect)
	}
	releaseClear()
	waitExportState(t, driver, woke, "clearLogs to finish", func() bool {
		return !fx.model.busy
	})
}

func TestToolbarExportAndClearConfirmRespectBusy(t *testing.T) {
	fx := newExportFixture(t)
	source := &busyGateSource{
		exportSource: fx.source,
		clearEntered: make(chan struct{}),
		clearRelease: make(chan struct{}),
	}
	var releaseOnce sync.Once
	releaseClear := func() { releaseOnce.Do(func() { close(source.clearRelease) }) }
	fx.model.opts.Source = source
	w, driver, woke := openExportTestWindow(t, fx.model)
	t.Cleanup(releaseClear)

	// Start a gated ClearLogs operation to hold m.busy == true.
	fx.model.clearLogs()
	waitForSignal(t, source.clearEntered, "clearLogs to start")
	w.inv.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	exportBtn := hitLabeled(t, driver, w.text.Logs.ExportLabel)
	if !exportBtn.Disabled {
		t.Fatal("toolbar Export button remained enabled while model.busy is true")
	}
	clickHit(t, driver, exportBtn)
	if fx.model.export.presented {
		t.Fatal("disabled toolbar Export button presented the export sheet")
	}

	// Open the Clear Logs confirmation while m.busy is still true.
	w.clearOpen = true
	w.inv.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	confirmHit := hitLabeled(t, driver, w.text.Logs.ClearAction)
	if !confirmHit.Disabled {
		t.Fatal("Clear Logs confirmation button remained enabled while model.busy is true")
	}
	clickHit(t, driver, confirmHit)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !w.clearOpen {
		t.Fatal("clicking disabled Clear Logs button dismissed the confirmation dialog")
	}
	if got := source.clearCount(); got != 1 {
		t.Fatalf("ClearLogs calls while busy = %d, want 1", got)
	}
	cancelHit := hitLabeled(t, driver, w.text.Logs.Cancel)
	if cancelHit.Disabled {
		t.Fatal("Cancel button in Clear Logs confirmation should remain enabled while busy")
	}
	clickHit(t, driver, cancelHit)
	if w.clearOpen {
		t.Fatal("Cancel failed to close Clear Logs confirmation dialog")
	}

	releaseClear()
	waitExportState(t, driver, woke, "clearLogs to finish", func() bool {
		return !fx.model.busy
	})
}

func TestConfirmExportAndExportToIgnoreCallsWhileBusy(t *testing.T) {
	fx := newExportFixture(t)
	source := &busyGateSource{
		exportSource: fx.source,
		clearEntered: make(chan struct{}),
		clearRelease: make(chan struct{}),
	}
	var releaseClearOnce sync.Once
	releaseClear := func() { releaseClearOnce.Do(func() { close(source.clearRelease) }) }
	blockedZip := filepath.Join(fx.saves, "blocked.zip")
	var saveCalls atomic.Int32
	var gateSave atomic.Bool
	saveEntered := make(chan struct{}, 1)
	saveRelease := make(chan struct{})
	var releaseSaveOnce sync.Once
	releaseSave := func() { releaseSaveOnce.Do(func() { close(saveRelease) }) }
	fx.model.opts.Source = source
	fx.model.opts.SaveFile = func(string) (string, error) {
		saveCalls.Add(1)
		if gateSave.Load() {
			select {
			case saveEntered <- struct{}{}:
			default:
			}
			<-saveRelease
		}
		return blockedZip, nil
	}
	w, driver, woke := openExportTestWindow(t, fx.model)
	t.Cleanup(releaseClear)
	t.Cleanup(releaseSave)

	clickLabeled(t, driver, w.text.Logs.ExportLabel)
	waitExportState(t, driver, woke, "staged export preview", func() bool {
		return fx.model.export.phase == exportAwaiting
	})
	e := &fx.model.export
	root := e.root

	// Part 1: while m.busy is true, both confirmExport and exportTo must be ignored.
	fx.model.clearLogs()
	waitForSignal(t, source.clearEntered, "clearLogs to start")
	fx.model.confirmExport()
	if e.choosing || saveCalls.Load() != 0 || e.phase != exportAwaiting {
		t.Fatalf("confirmExport ran while busy: choosing=%v saveCalls=%d phase=%d", e.choosing, saveCalls.Load(), e.phase)
	}
	fx.model.exportTo(blockedZip)
	if e.phase != exportAwaiting || e.root != root {
		t.Fatalf("exportTo ran while busy: phase=%d root=%q want %q", e.phase, e.root, root)
	}
	if _, err := os.Stat(blockedZip); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("blocked archive exists while busy: %v", err)
	}

	releaseClear()
	waitExportState(t, driver, woke, "clearLogs to finish", func() bool {
		return !fx.model.busy
	})

	// Part 2: while SaveFile is open (e.choosing == true), direct exportTo must be ignored,
	// and if m.busy turns true before SaveFile returns a path, confirmExport's callback must
	// clear choosing without starting exportTo.
	source.mu.Lock()
	source.clearEntered = make(chan struct{})
	source.clearOnce = sync.Once{}
	source.clearRelease = make(chan struct{})
	secondClearRelease := source.clearRelease
	source.mu.Unlock()
	var releaseSecondClearOnce sync.Once
	releaseSecondClear := func() { releaseSecondClearOnce.Do(func() { close(secondClearRelease) }) }
	t.Cleanup(releaseSecondClear)

	gateSave.Store(true)
	fx.model.confirmExport()
	waitForSignal(t, saveEntered, "SaveFile to enter")
	if !e.choosing {
		t.Fatal("expected choosing=true while SaveFile is open")
	}
	fx.model.exportTo(blockedZip)
	if e.phase != exportAwaiting || e.root != root {
		t.Fatalf("exportTo ran while choosing: phase=%d root=%q want %q", e.phase, e.root, root)
	}

	fx.model.clearLogs()
	waitForSignal(t, source.clearEntered, "second clearLogs to start")
	releaseSave()
	waitExportState(t, driver, woke, "SaveFile callback to settle", func() bool {
		return !e.choosing
	})
	if e.phase != exportAwaiting || e.root != root {
		t.Fatalf("SaveFile callback started exportTo while busy: phase=%d root=%q want %q", e.phase, e.root, root)
	}
	if _, err := os.Stat(blockedZip); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("blocked archive exists after SaveFile returned while busy: %v", err)
	}

	releaseSecondClear()
	waitExportState(t, driver, woke, "second clearLogs to finish", func() bool {
		return !fx.model.busy
	})

	// Once idle again, confirmExport -> exportTo must still complete normally.
	gateSave.Store(false)
	fx.model.confirmExport()
	waitExportState(t, driver, woke, "export completion", func() bool {
		return e.phase == exportCompleted
	})
	if e.destination != blockedZip {
		t.Fatalf("completed destination = %q, want %q", e.destination, blockedZip)
	}
	if _, err := os.Stat(blockedZip); err != nil {
		t.Fatalf("expected completed archive at %q: %v", blockedZip, err)
	}
}
