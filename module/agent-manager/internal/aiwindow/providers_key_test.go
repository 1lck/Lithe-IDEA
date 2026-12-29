package aiwindow

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/app"
)

// paintedWindow is the production window over the synthetic data, painted by a headless driver.
func paintedWindow(t *testing.T, page Page) (*window, *app.Driver, *hostLog) {
	t.Helper()
	w, log := openScenario(t, i18n.English, false, page)
	driver, err := app.NewDriver(w.config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	settle(t, w.model)
	paint(t, driver)
	return w, driver, log
}

func paint(t *testing.T, driver *app.Driver) {
	t.Helper()
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
}

// paints reports whether the driver's last frame shows text. A wrapped text is painted a line at a
// time, so the lines are joined before looking.
func paints(driver *app.Driver, text string) bool {
	var lines []string
	for _, painted := range driver.Snapshot().Texts {
		lines = append(lines, painted.Value)
	}
	return strings.Contains(strings.Join(lines, " "), text)
}

// The first change of a configuration Core had not backed up says in its toast that the original
// is kept; a later change does not. The backup line shows once Core keeps one.
func TestFirstChangeSaysTheOriginalIsBackedUp(t *testing.T) {
	w, driver, _ := paintedWindow(t, PageAgents)
	m := w.model
	m.toggleAgentDetail(alphaKey)
	paint(t, driver)
	backedUp := i18n.Shared(i18n.English, "desktop.aiWindow.providers.backedUp")
	restore := i18n.Shared(i18n.English, "desktop.aiWindow.providers.restore")
	if m.hasBackup(alphaKey) || paints(driver, restore) {
		t.Fatal("the page offers a restore before any change")
	}

	m.setAgentValue(alphaKey, agents.ProviderOpSetModel, "test-model-small")
	settle(t, m)
	paint(t, driver)
	if !m.hasBackup(alphaKey) {
		t.Fatal("Core's backup was not read after the first change")
	}
	if !paints(driver, backedUp) {
		t.Fatal("the first change's toast did not say the original is backed up")
	}
	if !paints(driver, restore) {
		t.Fatal("the page does not offer to restore the original")
	}

	// The toast goes; a later change's toast says nothing of the backup.
	if err := driver.Advance(10 * time.Second); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	if paints(driver, backedUp) {
		t.Fatal("the first toast is still shown")
	}
	m.setAgentValue(alphaKey, agents.ProviderOpSetModel, "test-model-large")
	settle(t, m)
	paint(t, driver)
	if m.toaster.Len() == 0 || paints(driver, backedUp) {
		t.Fatalf("a later change showed %d toasts, or said again that the original is backed up", m.toaster.Len())
	}
}

// Restoring asks first, sends whether later changes may go as the backup says, and reads the
// providers again; a refusal shows its code.
func TestRestoreAsksAndSendsWhetherLaterChangesGo(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageAgents)
	source.mu.Lock()
	source.setBackup(alphaKey, func(backup **agents.ConfigBackup) { *backup = &agents.ConfigBackup{SavedAtMs: ago(time.Hour)} })
	source.setBackup(betaKey, func(backup **agents.ConfigBackup) {
		*backup = &agents.ConfigBackup{SavedAtMs: ago(time.Hour), ModifiedSince: true}
	})
	source.mu.Unlock()
	m.loadProviders(true)
	m.loadLibrary()
	settle(t, m)
	reads := source.providerReads

	m.askRestoreConfiguration(alphaKey)
	if !m.library.confirm.open || m.library.confirm.text != i18n.Shared(i18n.English, "desktop.aiWindow.providers.restoreText") {
		t.Fatalf("the restore asked %q", m.library.confirm.text)
	}
	source.mu.Lock()
	asked := len(source.restores)
	source.mu.Unlock()
	if asked != 0 {
		t.Fatal("the restore ran before it was confirmed")
	}
	m.library.confirm.run()
	settle(t, m)
	if m.hasBackup(alphaKey) || m.providers.notice != "" || source.providerReads != reads+1 {
		t.Fatalf("the restore left backup %v, notice %q, %d reads", m.hasBackup(alphaKey), m.providers.notice, source.providerReads-reads)
	}

	// The configuration changed again after Lithe wrote it: the question says so and the restore
	// lets Core replace those changes.
	m.askRestoreConfiguration(betaKey)
	if m.library.confirm.text != i18n.Shared(i18n.English, "desktop.aiWindow.providers.restoreTextModified") {
		t.Fatalf("the restore over later changes asked %q", m.library.confirm.text)
	}
	m.library.confirm.run()
	settle(t, m)
	if m.hasBackup(betaKey) {
		t.Fatal("the restore over later changes left the backup")
	}

	// Core refuses a restore; the page shows its code and reads the providers again.
	source.mu.Lock()
	source.setBackup(alphaKey, func(backup **agents.ConfigBackup) { *backup = &agents.ConfigBackup{} })
	source.mu.Unlock()
	m.loadProviders(true)
	m.loadLibrary()
	settle(t, m)
	source.fail["RestoreConfiguration"] = refusal("agentProviders.restoreFailed")
	m.askRestoreConfiguration(alphaKey)
	m.library.confirm.run()
	settle(t, m)
	if m.providers.notice != "agentProviders.restoreFailed" || m.providers.busy(restoreItem(alphaKey)) {
		t.Fatalf("a refused restore left notice %q", m.providers.notice)
	}

	source.mu.Lock()
	restores := slices.Clone(source.restores)
	source.mu.Unlock()
	want := []restoredConfiguration{{alphaKey, false}, {betaKey, true}, {alphaKey, false}}
	if !reflect.DeepEqual(restores, want) {
		t.Fatalf("restores = %+v, want %+v", restores, want)
	}
	wantActions(t, log, "aiWindow.providers.restore", "aiWindow.providers.restore")
}
