package aiwindow

import (
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// An agent whose plugin declares configuration and no providers has a backup once the library
// changed its files. The Agents page shows its backup line from the library's read, and the
// restore it offers works on it although the providers do not list the agent.
func TestAgentWithoutProvidersShowsItsBackupAndRestoresIt(t *testing.T) {
	w, driver, _ := paintedWindow(t, PageAgents)
	m := w.model
	source := m.opts.Source.(*fakeSource)
	withLibraryOnlyAgent(m)
	settle(t, m)
	// The backup line is in the agent's details.
	m.toggleAgentDetail(gammaKey)
	paint(t, driver)
	if _, listed := m.providers.providersAgent(gammaKey); listed {
		t.Fatal("the providers list the agent, which declares none")
	}
	restore := i18n.Shared(i18n.English, "desktop.aiWindow.providers.restore")
	if m.hasBackup(gammaKey) || paints(driver, restore) {
		t.Fatal("the page offers a restore before Lithe changed any file")
	}

	// The library writes an MCP server to the agent's file: Core backs the file up first.
	m.apply(gammaKey, "server:docs-search", agents.LibraryChange{Category: "mcpServers", Op: "put", Name: "docs-search"})
	settle(t, m)
	paint(t, driver)
	if !m.hasBackup(gammaKey) || !paints(driver, restore) {
		t.Fatal("the page does not offer to restore the agent the library changed")
	}
	if want := i18n.SharedFormat(i18n.English, "desktop.aiWindow.providers.backupAt", map[string]string{"time": w.clock(testNow.UnixMilli())}); !paints(driver, want) {
		t.Fatalf("the backup line does not say since when, want %q", want)
	}

	// The restore asks, names the files it puts back, and runs on the agent the library lists.
	m.askRestoreConfiguration(gammaKey)
	if !m.library.confirm.open || m.library.confirm.text != i18n.Shared(i18n.English, "desktop.aiWindow.providers.restoreText") {
		t.Fatalf("the restore asked %q", m.library.confirm.text)
	}
	libraryReads, providerReads := source.reads, source.providerReads
	m.library.confirm.run()
	// The dialog closes as the user confirms it, so that its button is not what the page shows.
	m.library.confirm = confirmDialog{}
	settle(t, m)
	paint(t, driver)
	source.mu.Lock()
	restores := slices.Clone(source.restores)
	source.mu.Unlock()
	if want := []restoredConfiguration{{gammaKey, false}}; !slices.Equal(restores, want) {
		t.Fatalf("restores = %v, want %v", restores, want)
	}
	// What the restore changed shows: the library and the providers are both read again.
	if source.reads != libraryReads+1 || source.providerReads != providerReads+1 {
		t.Fatalf("the restore read the library %d times and the providers %d times", source.reads-libraryReads, source.providerReads-providerReads)
	}
	if m.hasBackup(gammaKey) || paints(driver, restore) || m.providers.notice != "" {
		t.Fatalf("after the restore: backup %v, notice %q", m.hasBackup(gammaKey), m.providers.notice)
	}
}

// A file changed again after Lithe wrote it is replaced only when the user was told: the question
// says so and the restore sends discardLaterChanges, for an agent without providers as for any.
func TestRestoreOfAnAgentWithoutProvidersLetsCoreReplaceLaterChanges(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageAgents)
	withLibraryOnlyAgent(m)
	source.mu.Lock()
	source.setBackup(gammaKey, func(backup **agents.ConfigBackup) {
		*backup = &agents.ConfigBackup{SavedAtMs: ago(time.Hour), ModifiedSince: true}
	})
	source.mu.Unlock()
	m.refresh()
	settle(t, m)

	m.askRestoreConfiguration(gammaKey)
	if m.library.confirm.text != i18n.Shared(i18n.English, "desktop.aiWindow.providers.restoreTextModified") {
		t.Fatalf("the restore over later changes asked %q", m.library.confirm.text)
	}
	m.library.confirm.run()
	settle(t, m)
	source.mu.Lock()
	restores := slices.Clone(source.restores)
	source.mu.Unlock()
	if want := []restoredConfiguration{{gammaKey, true}}; !slices.Equal(restores, want) {
		t.Fatalf("restores = %v, want %v", restores, want)
	}
	if m.hasBackup(gammaKey) {
		t.Fatal("the restore left the backup")
	}
}

// A restore Core refuses shows its code, and the library and the providers are read again either
// way: files it already put back stay put back.
func TestRefusedRestoreOfAnAgentWithoutProvidersShowsItsCode(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageAgents)
	withLibraryOnlyAgent(m)
	source.mu.Lock()
	source.setBackup(gammaKey, func(backup **agents.ConfigBackup) { *backup = &agents.ConfigBackup{SavedAtMs: ago(time.Hour)} })
	source.fail["RestoreConfiguration"] = refusal("agentProviders.restoreFailed")
	source.mu.Unlock()
	m.refresh()
	settle(t, m)
	libraryReads, providerReads := source.reads, source.providerReads

	m.askRestoreConfiguration(gammaKey)
	m.library.confirm.run()
	settle(t, m)
	if m.providers.notice != "agentProviders.restoreFailed" || !m.hasBackup(gammaKey) {
		t.Fatalf("a refused restore left notice %q, backup %v", m.providers.notice, m.hasBackup(gammaKey))
	}
	if source.reads != libraryReads+1 || source.providerReads != providerReads+1 {
		t.Fatalf("the refused restore read the library %d times and the providers %d times", source.reads-libraryReads, source.providerReads-providerReads)
	}
}

// The library's entry for an agent is the one to ask for its backup, and the providers' answers for
// an agent the library does not list; no entry is no backup.
func TestBackupComesFromTheLibraryThenTheProviders(t *testing.T) {
	m, _ := startedModel(t, newFakeSource(), PageAgents)
	library := &agents.ConfigBackup{SavedAtMs: 1}
	providers := &agents.ConfigBackup{SavedAtMs: 2}
	m.library.view.Agents = []agents.LibraryAgent{{Agent: alphaKey, Backup: library}, {Agent: betaKey}}
	m.providers.view.Agents = []agents.ProvidersAgent{{Agent: alphaKey, Backup: providers}, {Agent: betaKey, Backup: providers}, {Agent: gammaKey, Backup: providers}}
	if got := m.backupOf(alphaKey); got != library {
		t.Fatalf("alpha's backup = %+v, want the library's", got)
	}
	if got := m.backupOf(betaKey); got != nil {
		t.Fatalf("beta's backup = %+v, want none: the library lists it without one", got)
	}
	if got := m.backupOf(gammaKey); got != providers {
		t.Fatalf("gamma's backup = %+v, want the providers'", got)
	}
	if got := m.backupOf(testPlugin + "/delta"); got != nil {
		t.Fatalf("an agent no read lists has backup %+v", got)
	}
}

// The first change the library makes to an agent's files says in its toast that the original is
// backed up; a later change, and a skill link that replaces nothing, say nothing of it.
func TestFirstLibraryChangeSaysTheOriginalIsBackedUp(t *testing.T) {
	w, driver, _ := paintedWindow(t, PageLibrary)
	m := w.model
	backedUp := i18n.Shared(i18n.English, "desktop.aiWindow.providers.backedUp")
	if m.hasBackup(alphaKey) {
		t.Fatal("alpha has a backup before any change")
	}
	showToasts := func() bool {
		t.Helper()
		settle(t, m)
		paint(t, driver)
		return paints(driver, backedUp)
	}
	dismiss := func() {
		t.Helper()
		if err := driver.Advance(10 * time.Second); err != nil {
			t.Fatal(err)
		}
		paint(t, driver)
	}

	// Linking a skill replaces nothing of the agent's own: no backup, so nothing to say.
	m.toggleSkill("triage", alphaKey, agents.ItemOff)
	if showToasts() || m.hasBackup(alphaKey) || m.toaster.Len() == 0 {
		t.Fatalf("a skill link said the original is backed up, or showed no toast (%d)", m.toaster.Len())
	}
	dismiss()

	// The first change of a file Core backs up says so.
	m.apply(alphaKey, "server:issue-tracker", agents.LibraryChange{Category: "mcpServers", Op: "put", Name: "issue-tracker"})
	if !showToasts() || !m.hasBackup(alphaKey) {
		t.Fatalf("the first change did not say the original is backed up (backup %v)", m.hasBackup(alphaKey))
	}
	dismiss()
	if paints(driver, backedUp) {
		t.Fatal("the first toast is still shown")
	}

	// The next change to the same agent does not say it again.
	m.apply(alphaKey, "server:issue-tracker", agents.LibraryChange{Category: "mcpServers", Op: "remove", Name: "issue-tracker"})
	if showToasts() || m.toaster.Len() == 0 {
		t.Fatalf("a later change said the original is backed up again, or showed no toast (%d)", m.toaster.Len())
	}
}

// Writing an agent's instruction file and changing its hooks are changes Core backs up too, and
// the toast says the original is backed up when the change gave an agent its first backup.
func TestInstructionsAndHooksBackUpTheAgentsFiles(t *testing.T) {
	w, driver, _ := paintedWindow(t, PageLibrary)
	m := w.model
	backedUp := i18n.Shared(i18n.English, "desktop.aiWindow.providers.backedUp")

	m.writeInstructions(betaKey, true)
	settle(t, m)
	paint(t, driver)
	if !m.hasBackup(betaKey) || !paints(driver, backedUp) {
		t.Fatalf("writing the instructions left backup %v and did not say the original is backed up", m.hasBackup(betaKey))
	}

	if err := driver.Advance(10 * time.Second); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	m.toggleHook("hook-1", alphaKey, agents.ItemOn)
	settle(t, m)
	paint(t, driver)
	if !m.hasBackup(alphaKey) || !paints(driver, backedUp) {
		t.Fatalf("removing the hook left backup %v and did not say the original is backed up", m.hasBackup(alphaKey))
	}
}

// A failed read of the library after the change still shows the change's toast, without saying
// anything of a backup it did not see.
func TestLibraryToastShowsWhenTheReadAfterTheChangeFails(t *testing.T) {
	w, driver, _ := paintedWindow(t, PageLibrary)
	m := w.model
	source := m.opts.Source.(*fakeSource)
	// The change goes through; the read that follows it fails.
	source.mu.Lock()
	source.fail["ReadLibrary"] = refusal("agentLibrary.unreadable")
	source.mu.Unlock()
	m.apply(alphaKey, "server:issue-tracker", agents.LibraryChange{Category: "mcpServers", Op: "put", Name: "issue-tracker"})
	settle(t, m)
	paint(t, driver)
	if m.toaster.Len() != 1 || paints(driver, i18n.Shared(i18n.English, "desktop.aiWindow.providers.backedUp")) {
		t.Fatalf("the toast count is %d, or it said the original is backed up of a library it could not read", m.toaster.Len())
	}
}

// Both pages show the backup the library gave an agent: a change of the providers, which writes a
// file the library lists too, reads the library again, and a change of the library reads the
// providers again.
func TestChangesRefreshTheOtherPagesBackup(t *testing.T) {
	// The providers' change on the Agents page, which read both.
	w, driver, _ := paintedWindow(t, PageAgents)
	m := w.model
	m.toggleAgentDetail(alphaKey)
	m.setAgentValue(alphaKey, agents.ProviderOpSetModel, "test-model-small")
	settle(t, m)
	paint(t, driver)
	if agent, ok := m.library.libraryAgent(alphaKey); !ok || agent.Backup == nil {
		t.Fatal("the library was not read again after the providers' change: its entry has no backup")
	}
	if !paints(driver, i18n.Shared(i18n.English, "desktop.aiWindow.providers.restore")) {
		t.Fatal("the Agents page does not offer a restore after the providers' change")
	}

	// The library's change on the Providers page, which read the providers only.
	w, driver, _ = paintedWindow(t, PageProviders)
	if err := driver.Resize(windowWidth, 1600); err != nil {
		t.Fatal(err)
	}
	m = w.model
	if m.library.loaded {
		t.Fatal("the library was read for the Providers page")
	}
	m.apply(betaKey, "server:notes", agents.LibraryChange{Category: "mcpServers", Op: "remove", Name: "notes"})
	settle(t, m)
	// The providers' read after the change is the one that tells of the backup on this page.
	if agent, ok := m.providers.providersAgent(betaKey); !ok || agent.Backup == nil {
		t.Fatal("the providers were not read again after the library's change: Beta's entry has no backup")
	}
	if !m.hasBackup(betaKey) {
		t.Fatal("the Providers page does not know of the backup the library's change gave Beta")
	}
	m.show(PageAgents)
	settle(t, m)
	m.toggleAgentDetail(betaKey)
	paint(t, driver)
	if !paints(driver, i18n.Shared(i18n.English, "desktop.aiWindow.providers.restore")) {
		t.Fatal("the Agents page does not offer a restore after the library's change")
	}
}

// Exercise the real restore action and present its result in the same window after the reread.
func restoredWithSkipped(t *testing.T, m *Model, count int) {
	t.Helper()
	source := m.opts.Source.(*fakeSource)
	source.mu.Lock()
	source.setBackup(betaKey, func(backup **agents.ConfigBackup) {
		*backup = &agents.ConfigBackup{SavedAtMs: ago(time.Hour), CanSkipUnresolved: true}
	})
	reply := skippedRestoreFixture(count)
	source.restoreReply = &reply
	source.mu.Unlock()
	m.refresh()
	settle(t, m)
	m.askRestoreConfiguration(betaKey)
	m.library.confirm.run()
	m.library.confirm = confirmDialog{}
	settle(t, m)
}

func TestRestoreShowsEverySkippedItem(t *testing.T) {
	for _, count := range []int{0, 2} {
		w, driver, _ := paintedWindow(t, PageProviders)
		restoredWithSkipped(t, w.model, count)
		paint(t, driver)
		d := &w.model.providers.restoreReport
		if !d.open || d.result.RestoredCount != count || w.model.hasBackup(betaKey) || !paints(driver, "old-settings") || !paints(driver, "rules:team.md") {
			t.Fatalf("restore count %d: report %+v, backup %v", count, d.result, w.model.hasBackup(betaKey))
		}
	}
}

func skippedRestoreFixture(count int) agents.ConfigRestored {
	return agents.ConfigRestored{Restored: count > 0, RestoredCount: count, SkippedBackupIDs: []string{"old-settings", "rules:team.md"}}
}
