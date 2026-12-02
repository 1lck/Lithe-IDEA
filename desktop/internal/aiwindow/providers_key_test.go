package aiwindow

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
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
	w, driver, _ := paintedWindow(t, PageProviders)
	m := w.model
	backedUp := i18n.Shared(i18n.English, "desktop.aiWindow.providers.backedUp")
	restore := i18n.Shared(i18n.English, "desktop.aiWindow.providers.restore")
	if m.providers.hasBackup(alphaKey) || paints(driver, restore) {
		t.Fatal("the page offers a restore before any change")
	}

	m.setProviderEnabled(alphaKey, "relay", true)
	settle(t, m)
	paint(t, driver)
	if !m.providers.hasBackup(alphaKey) {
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
	m.setProviderEnabled(alphaKey, "relay", false)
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
	m, log := startedModel(t, source, PageProviders)
	source.mu.Lock()
	source.setBackup(alphaKey, func(backup **agents.ProviderBackup) { *backup = &agents.ProviderBackup{SavedAtMs: ago(time.Hour)} })
	source.setBackup(betaKey, func(backup **agents.ProviderBackup) {
		*backup = &agents.ProviderBackup{SavedAtMs: ago(time.Hour), ModifiedSince: true}
	})
	source.mu.Unlock()
	m.loadProviders(true)
	settle(t, m)
	reads := source.providerReads

	m.askRestoreProviders(alphaKey)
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
	if m.providers.hasBackup(alphaKey) || m.providers.notice != "" || source.providerReads != reads+1 {
		t.Fatalf("the restore left backup %v, notice %q, %d reads", m.providers.hasBackup(alphaKey), m.providers.notice, source.providerReads-reads)
	}

	// The configuration changed again after Lithe wrote it: the question says so and the restore
	// lets Core replace those changes.
	m.askRestoreProviders(betaKey)
	if m.library.confirm.text != i18n.Shared(i18n.English, "desktop.aiWindow.providers.restoreTextModified") {
		t.Fatalf("the restore over later changes asked %q", m.library.confirm.text)
	}
	m.library.confirm.run()
	settle(t, m)
	if m.providers.hasBackup(betaKey) {
		t.Fatal("the restore over later changes left the backup")
	}

	// Core refuses a restore; the page shows its code and reads the providers again.
	source.mu.Lock()
	source.setBackup(alphaKey, func(backup **agents.ProviderBackup) { *backup = &agents.ProviderBackup{} })
	source.mu.Unlock()
	m.loadProviders(true)
	settle(t, m)
	source.fail["RestoreProviders"] = refusal("agentProviders.restoreFailed")
	m.askRestoreProviders(alphaKey)
	m.library.confirm.run()
	settle(t, m)
	if m.providers.notice != "agentProviders.restoreFailed" || m.providers.busy(restoreItem(alphaKey)) {
		t.Fatalf("a refused restore left notice %q", m.providers.notice)
	}

	source.mu.Lock()
	restores := slices.Clone(source.restores)
	source.mu.Unlock()
	want := []restoredProviders{{alphaKey, false}, {betaKey, true}, {alphaKey, false}}
	if !reflect.DeepEqual(restores, want) {
		t.Fatalf("restores = %+v, want %+v", restores, want)
	}
	wantActions(t, log, "aiWindow.providers.restore", "aiWindow.providers.restore")
}

// A key typed goes once, in the change that adds or updates the provider, and the dialog forgets
// it on save and on close. An edit never shows the key set; clearing it sends clearKey. A key Core
// would refuse is caught first.
func TestProviderDialogSendsTheKeyOnce(t *testing.T) {
	const key = "test-key-not-real"
	source := newFakeSource()
	m, _ := startedModel(t, source, PageProviders)
	d := &m.providers.edit

	m.openProvider(alphaKey, "")
	d.id, d.name, d.key = "gateway", "Gateway", "  "+key+"  "
	m.saveProvider()
	settle(t, m)
	if d.key != "" {
		t.Fatal("the dialog kept the key after it was saved")
	}

	m.openProvider(alphaKey, "relay")
	if !d.keySet || d.key != "" {
		t.Fatalf("the edit of a provider with a key opened with keySet %v and a key typed", d.keySet)
	}
	d.clearKey = true
	m.saveProvider()
	settle(t, m)

	m.openProvider(alphaKey, "relay")
	d.key = key
	d.open = false
	d.forgetKey()
	if d.key != "" {
		t.Fatal("a dialog closed without saving kept the key")
	}

	m.openProvider(alphaKey, "spare")
	if d.keySet {
		t.Fatal("the edit of a provider without a key says one is set")
	}
	for _, bad := range []string{"line\nbreak", "tab\tkey", strings.Repeat("k", maxKeyBytes+1)} {
		d.key = bad
		m.saveProvider()
		if d.problem != "desktop.aiWindow.providers.problem.key" || !d.open {
			t.Fatalf("the key %q gave %q", bad, d.problem)
		}
	}
	d.key = "a key with spaces"
	m.saveProvider()
	settle(t, m)

	source.mu.Lock()
	changes := slices.Clone(source.providerChanges)
	source.mu.Unlock()
	if len(changes) != 3 {
		t.Fatalf("%d changes, want 3", len(changes))
	}
	if c := changes[0].change; c.Op != agents.ProviderOpAdd || c.Key != key || c.ClearKey {
		t.Fatalf("the addition sent %v without the key trimmed, or with clearKey", c)
	}
	if c := changes[1].change; c.Op != agents.ProviderOpUpdate || c.Key != "" || !c.ClearKey {
		t.Fatalf("clearing the key sent clearKey %v and a key", c.ClearKey)
	}
	if c := changes[2].change; c.Key != "a key with spaces" || c.ClearKey {
		t.Fatalf("the update sent clearKey %v and not the key typed", c.ClearKey)
	}
	if text := fmt.Sprintf("%v %+v %#v %s", changes[0].change, changes[0].change, changes[0].change, changes[0].change); strings.Contains(text, key) {
		t.Fatal("a change formats with its key")
	}
}

// When Lithe keeps the agent's list, the dialog sends the model kept with the provider and a new
// provider needs its endpoint; the dialog of an agent whose CLI keeps the list sends no model.
func TestProviderDialogKeepsTheModelWhenLitheKeepsTheList(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageProviders)
	d := &m.providers.edit

	m.openProvider(betaKey, "")
	if !d.keptByLithe {
		t.Fatal("the dialog of an agent whose list Lithe keeps does not ask for the model")
	}
	d.id, d.name, d.model = "mirror", "Mirror", "test-model-mini"
	m.saveProvider()
	if d.problem != "desktop.aiWindow.providers.problem.baseUrlRequired" {
		t.Fatalf("a new provider without an endpoint gave %q", d.problem)
	}
	d.baseURL = "https://mirror.example.test/v1"
	m.saveProvider()
	settle(t, m)

	m.openProvider(betaKey, "backup-gateway")
	if d.model != "test-model-mini" || d.keySet {
		t.Fatalf("the edit opened on model %q, keySet %v", d.model, d.keySet)
	}
	d.open = false

	m.openProvider(alphaKey, "")
	if d.keptByLithe {
		t.Fatal("the dialog of an agent whose CLI keeps the list asks for the model")
	}
	d.id, d.name, d.model = "gateway", "Gateway", "ignored"
	m.saveProvider()
	settle(t, m)

	source.mu.Lock()
	changes := slices.Clone(source.providerChanges)
	source.mu.Unlock()
	if len(changes) != 2 || changes[0].change.Provider.Model != "test-model-mini" ||
		changes[0].change.Provider.BaseURL != "https://mirror.example.test/v1" || changes[1].change.Provider.Model != "" {
		t.Fatalf("changes = %+v", changes)
	}
}

// The key typed reaches neither the host's log nor the painted window, while it is typed and after
// Core refused it; the dialog forgets it once it is sent.
func TestProviderKeyNeverShows(t *testing.T) {
	const key = "test-key-not-real"
	w, driver, log := paintedWindow(t, PageProviders)
	m := w.model
	m.openProvider(alphaKey, "relay")
	m.providers.edit.key = key
	paint(t, driver)
	shown := func(when string) {
		t.Helper()
		snapshot := driver.Snapshot()
		for _, text := range snapshot.Texts {
			if strings.Contains(text.Value, key) {
				t.Fatalf("%s: the window paints the key", when)
			}
		}
		for _, hit := range snapshot.Hits {
			if strings.Contains(hit.Label+hit.Value+hit.Hint, key) {
				t.Fatalf("%s: a control names the key", when)
			}
		}
	}
	shown("typed")
	source := m.opts.Source.(*fakeSource)
	source.fail["ApplyProviders"] = refusal("agentProviders.invalidKey")
	m.saveProvider()
	settle(t, m)
	paint(t, driver)
	shown("refused")
	log.mu.Lock()
	reported := fmt.Sprint(log.failures, log.actions, log.copied, log.resumes)
	log.mu.Unlock()
	if strings.Contains(reported, key) {
		t.Fatal("the host log holds the key")
	}
	if m.providers.notice != "agentProviders.invalidKey" || m.providers.edit.key != "" {
		t.Fatalf("a refused key left notice %q, or the key in the dialog", m.providers.notice)
	}
}

// The list says whether a provider has a key, never what it is.
func TestKeyStateSaysWhetherAKeyIsSet(t *testing.T) {
	w, _ := openScenario(t, i18n.English, false, PageProviders)
	for _, test := range []struct {
		provider agents.ModelProvider
		want     string
	}{
		{agents.ModelProvider{KeySet: true}, "Key: set"},
		{agents.ModelProvider{KeyVariable: "KEY"}, "Key: environment variable KEY"},
		{agents.ModelProvider{KeySet: true, KeyVariable: "KEY"}, "Key: set · Key: environment variable KEY"},
		{agents.ModelProvider{}, "Key: not set"},
	} {
		if got := w.keyState(test.provider); got != test.want {
			t.Errorf("%+v reads %q, want %q", test.provider, got, test.want)
		}
	}
}
