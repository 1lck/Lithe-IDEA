package aiwindow

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/commandinstall"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// cliText is one of the words the CLI parts of the Agents page say, in English.
func cliText(key string) string { return agentsText(key) }

// cliTextWith is a worded line with its parameters.
func cliTextWith(key string, params map[string]string) string {
	return i18n.SharedFormat(i18n.English, "desktop.aiWindow.agents."+key, params)
}

func TestProviderCLIRecoveryUpdatesTheDiagnosedInstallation(t *testing.T) {
	h := openCLIWindow(t, i18n.English, false, nil)
	m := h.w.model
	recovery := agents.CLIRecovery{
		Agent: alphaKey, Workspace: "/example/project", Path: "/example/bin/alpha",
		Version: "1.3.0", Model: "test-model-large",
	}
	active := true
	m.opts.cliRecovery = func(key string) (agents.CLIRecovery, bool) {
		return recovery, active && key == recovery.Agent
	}
	m.opts.clearCLIRecovery = func(updated agents.CLIRecovery) { active = updated != recovery }
	m.show(PageAgents)
	h.settled(t)
	m.toggleAgentDetail(alphaKey)
	h.settled(t)
	if _, ok := m.modelCLIRecovery(alphaKey, "another-model"); ok {
		t.Fatal("the update was offered for a different model")
	}
	label := i18n.SharedFormat(i18n.English, "desktop.agents.cliRecovery.action", map[string]string{"agent": "Alpha Agent"})
	clickNamed(t, h.driver, label)
	h.settled(t)
	dialog := m.cli.update
	if dialog == nil || len(dialog.items) != 1 {
		t.Fatal("the model row did not open the update confirmation")
	}
	if item := dialog.items[0]; item.from != recovery.Version || !strings.Contains(item.command, recovery.Path) {
		t.Fatalf("wrong CLI in the confirmation: %+v", item)
	}
	reads := h.source.providerReads
	clickNamed(t, h.driver, cliText("update.confirm"))
	h.settled(t)
	h.cli.mu.Lock()
	runs := slices.Clone(h.cli.runs)
	h.cli.mu.Unlock()
	if len(runs) != 1 || runs[0].Recovery != recovery {
		t.Fatalf("the update lost the failed installation: %+v", runs)
	}
	if active || h.source.providerReads <= reads {
		t.Fatal("the confirmed update did not clear the diagnosis and refresh provider models")
	}
}

// receive waits, within a bound, for the fake host to start an update, and says which agent.
func receive(t *testing.T, started <-chan string) string {
	t.Helper()
	select {
	case key := <-started:
		return key
	case <-time.After(5 * time.Second):
		t.Fatal("the host was not asked to run an update within 5s")
		return ""
	}
}

// Opening the Agents page sends one agents.cliVersions with check ifStale, from a background thread
// and for no user action: only agents whose plugin looks the newest version up and whose CLI the
// host found are asked about, each with the version and the absolute path the host read. Reading the
// page again, or opening it again, only reads what Core keeps.
func TestOpeningTheAgentsPageChecksTheNewestVersionsOnce(t *testing.T) {
	h := openCLIWindow(t, i18n.English, false, nil)
	reads := h.reads()
	if len(reads) != 1 || reads[0].check != agents.CheckIfStale {
		t.Fatalf("reads on opening = %+v, want one with check ifStale", reads)
	}
	if reads[0].origin.Operation != "" {
		t.Fatalf("the check on opening carries the origin of a user action: %+v", reads[0].origin)
	}
	var asked []string
	for _, query := range reads[0].queries {
		asked = append(asked, query.Agent)
		if query.InstalledVersion == "" || query.ToolPath == "" {
			t.Fatalf("query %+v lacks what the host read", query)
		}
	}
	// Beta's CLI is missing, so there is nothing to compare for it.
	if want := []string{alphaKey, deltaKey, epsilonKey, zetaKey}; !slices.Equal(asked, want) {
		t.Fatalf("asked about %v, want %v", asked, want)
	}
	if reads[0].queries[0] != (agents.CLIVersionQuery{Agent: alphaKey, InstalledVersion: "1.4.0", ToolPath: cliPath("alpha")}) {
		t.Fatalf("Alpha's query = %+v", reads[0].queries[0])
	}

	m := h.w.model
	m.loadAgentsPage(false)
	h.settled(t)
	if got := len(h.reads()); got != 1 {
		t.Fatalf("opening the page again sent %d reads, want still 1", got)
	}
	m.loadAgentsPage(true)
	h.settled(t)
	reads = h.reads()
	if len(reads) != 2 || reads[1].check != agents.CheckCached {
		t.Fatalf("a read after the first = %+v, want one with check cached", reads)
	}
}

// The setting that turns the check on opening off leaves the page reading what Core keeps, and the
// toolbar says why nothing was checked.
func TestTheCheckOnOpeningCanBeTurnedOff(t *testing.T) {
	h := openCLIWindow(t, i18n.English, false, func(h *cliHarness) {
		h.host.checkOff = true
		h.source.versionSpecs = map[string]versionSpec{}
	})
	reads := h.reads()
	if len(reads) != 1 || reads[0].check != agents.CheckCached {
		t.Fatalf("reads with the check off = %+v, want one with check cached", reads)
	}
	if !paints(h.driver, cliText("versionsOff")) {
		t.Fatal("the toolbar does not say the check is off")
	}
	// The button still checks, as the user's own action.
	clickNamed(t, h.driver, cliText("checkNow"))
	h.settled(t)
	if reads = h.reads(); reads[len(reads)-1].check != agents.CheckNow {
		t.Fatalf("the button sent %+v", reads[len(reads)-1])
	}
}

// "Check for updates" sends check now and marks the request as the user's: Core refuses now for any
// other origin. The toolbar then says when the answers came.
func TestCheckNowIsMarkedAsTheUsersAction(t *testing.T) {
	h := openCLIWindow(t, i18n.English, false, nil)
	if !paints(h.driver, cliTextWith("versionsChecked", map[string]string{"time": h.w.relativeTime(ago(12 * time.Minute))})) {
		t.Fatal("the toolbar does not say when the newest versions were checked")
	}
	clickNamed(t, h.driver, cliText("checkNow"))
	h.settled(t)
	reads := h.reads()
	if len(reads) != 2 {
		t.Fatalf("%d reads, want the one on opening and the user's", len(reads))
	}
	user := reads[1]
	if user.check != agents.CheckNow || user.origin.Operation == "" || user.origin.Trigger != cliCheckTrigger {
		t.Fatalf("the check the button sent = %+v", user)
	}
	if !slices.Contains(h.log.actions, "aiWindow.agents.checkNow") {
		t.Fatalf("the action was not recorded: %v", h.log.actions)
	}
	// The same installed versions are asked about again, and the same page answers.
	if !slices.Equal(user.queries, reads[0].queries) {
		t.Fatalf("queries differ: %+v vs %+v", user.queries, reads[0].queries)
	}
}

// Each row says what Core found: an update, the newest version, a newer CLI, an earlier answer, a
// failed check by the words of its code, and a CLI the host did not find.
func TestRowsSayWhatTheVersionCheckFound(t *testing.T) {
	h := openCLIWindow(t, i18n.English, false, func(h *cliHarness) {
		h.source.versionSpecs[epsilonKey] = versionSpec{latest: "3.0.0", stale: true}
		h.source.versionSpecs[zetaKey] = versionSpec{latest: "4.0.0", failed: agents.CodeBackendUnavailable}
	})
	for _, want := range []string{
		"Can run · CLI 1.4.0 · " + cliTextWith("cliUpdate", map[string]string{"latest": "1.5.0"}),
		"Can run · CLI 2.0.0 · " + cliTextWith("cliUpdate", map[string]string{"latest": "2.1.0"}),
		"Can run · CLI 3.0.0 · " + cliText("cliCurrent") + " · " + cliText("cliStale"),
		"Can run · CLI 4.0.0 · " + cliText("cliCheckFailed"),
		cliText("cliMissing"),
	} {
		if !paints(h.driver, want) {
			t.Fatalf("no line says %q", want)
		}
	}
	// The notes of a newer version open from an icon button on the row; a row without notes has none.
	notes := 0
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == cliText("releaseNotes") {
			notes++
		}
	}
	if notes != 2 {
		t.Fatalf("%d release notes buttons, want one for each of Alpha and Delta", notes)
	}

	// A CLI newer than the release, and one whose versions the plugin could not order.
	h = openCLIWindow(t, i18n.English, false, func(h *cliHarness) {
		h.source.versionSpecs[epsilonKey] = versionSpec{latest: "2.9.0"}
		h.source.versionSpecs[zetaKey] = versionSpec{latest: "nightly", comparison: agents.VersionDifferent}
	})
	for _, want := range []string{
		cliTextWith("cliNewer", map[string]string{"latest": "2.9.0"}),
		cliTextWith("cliLatest", map[string]string{"latest": "nightly"}),
	} {
		if !paints(h.driver, want) {
			t.Fatalf("no line says %q", want)
		}
	}
}

// The details of an agent give the CLI's path, the newest version with a tag for an update and for an
// earlier answer, when it was checked, and why a check failed.
func TestDetailsGiveTheNewestVersionAndWhyACheckFailed(t *testing.T) {
	h := openCLIWindow(t, i18n.English, false, func(h *cliHarness) {
		h.source.versionSpecs[zetaKey] = versionSpec{latest: "4.0.0", stale: true, failed: agents.CodeInvalidLatest}
		// The CLI was updated since its plugin reported 1.4.0.
		h.cli.probes[alphaKey] = CLIProbe{Path: cliPath("alpha"), Version: "1.4.1"}
	})
	m := h.w.model
	m.toggleAgentDetail(alphaKey)
	paint(t, h.driver)
	for _, want := range []string{
		cliText("detail.cliPath"), cliPath("alpha"), cliText("detail.latest"), "1.5.0", cliText("detail.updateTag"),
		cliTextWith("detail.checkedAt", map[string]string{"time": h.w.relativeTime(ago(12 * time.Minute))}),
	} {
		if !paints(h.driver, want) {
			t.Fatalf("Alpha's details do not show %q", want)
		}
	}
	if paints(h.driver, cliTextWith("install.missing", map[string]string{"tool": "alpha"})) {
		t.Fatal("the details of an agent with a CLI offer an install")
	}
	// The CLI version is the one the host read, which the newest one is compared with.
	if !paintsLine(h.driver, cliText("detail.cli")) || !paintsLine(h.driver, "1.4.1") || paintsLine(h.driver, "1.4.0") {
		t.Fatal("Alpha's details do not give the version the host read from its CLI")
	}
	m.toggleAgentDetail(zetaKey)
	paint(t, h.driver)
	for _, want := range []string{cliText("detail.staleTag"), cliText("detail.checkFailed"), i18n.Shared(i18n.English, "desktop.aiWindow.error.cli.invalidLatestVersion")} {
		if !paints(h.driver, want) {
			t.Fatalf("Zeta's details do not show %q", want)
		}
	}
}

// A release-notes button opens its page in the default browser; the window opens only https pages
// with a host and no credentials, and says so when the browser could not be asked.
func TestOnlyHTTPSPagesOpenInTheBrowser(t *testing.T) {
	h := openCLIWindow(t, i18n.English, false, nil)
	m := h.w.model
	clickTopmost(t, h.driver, cliText("releaseNotes"))
	settle(t, m)
	if !slices.Equal(h.host.opened, []string{"https://example.test/alpha/notes"}) {
		t.Fatalf("opened %v after the click on Alpha's notes", h.host.opened)
	}
	for _, address := range []string{"", "http://example.test/notes", "file:///etc/passwd", "https:///notes", "https://user:secret@example.test/notes", "javascript:alert(1)", "%zz"} {
		m.openLink(address)
	}
	settle(t, m)
	if len(h.host.opened) != 1 {
		t.Fatalf("opened %v: a page that is not plain https was handed to the system", h.host.opened)
	}

	h.host.openErr = errors.New("no browser")
	m.openLink("https://example.test/other")
	settle(t, m)
	failed := false
	for _, failure := range h.log.failures {
		failed = failed || failure[0] == "aiWindow.agents.openLink"
	}
	if !failed {
		t.Fatalf("a browser that failed was not logged: %v", h.log.failures)
	}
}

// With two or more CLIs behind there is one button that updates all of them. It first lists each
// agent with its versions and the command that will run, and runs nothing until the user confirms;
// then the commands run one after another, the page resolves the CLIs again and reads what Core
// keeps, and the dialog keeps the outcome of each.
func TestUpdateAllConfirmsThenRunsOneAfterAnother(t *testing.T) {
	h := openCLIWindow(t, i18n.English, false, func(h *cliHarness) {
		h.cli.outcomes[alphaKey] = fakeRun{lines: []string{"alpha 1.5.0 installed"}, version: "1.5.0"}
		h.cli.outcomes[deltaKey] = fakeRun{lines: []string{"delta 2.1.0 installed"}, version: "2.1.0"}
	})
	m := h.w.model
	all := cliTextWith("updateAll", map[string]string{"count": "2"})
	clickNamed(t, h.driver, all)
	if len(h.cli.ran()) != 0 {
		t.Fatalf("the update ran before the user confirmed: %v", h.cli.ran())
	}
	for _, want := range []string{
		cliTextWith("update.titleAll", map[string]string{"count": "2"}), cliText("update.prompt"),
		"Alpha Agent", "Delta Agent", "1.4.0 → 1.5.0", "2.0.0 → 2.1.0",
		cliPath("alpha") + " self-update", cliPath("delta") + " upgrade delta", cliText("update.noInput"),
	} {
		if !paints(h.driver, want) {
			t.Fatalf("the confirmation does not show %q", want)
		}
	}
	// Cancel runs nothing and closes the dialog.
	clickNamed(t, h.driver, i18n.Shared(i18n.English, "desktop.aiWindow.cancel"))
	if m.cli.update != nil || len(h.cli.ran()) != 0 {
		t.Fatal("Cancel left the dialog open or ran an update")
	}

	probed := h.cli.probed
	clickNamed(t, h.driver, all)
	clickNamed(t, h.driver, cliText("update.confirmAll"))
	h.settled(t)
	if got := h.cli.ran(); !slices.Equal(got, []string{alphaKey, deltaKey}) {
		t.Fatalf("updates ran %v, want Alpha then Delta", got)
	}
	if h.cli.overlapped != 0 {
		t.Fatal("two update commands ran at once")
	}
	if run := h.cli.runs[0]; !slices.Equal(run.Arguments, []string{"self-update"}) {
		t.Fatalf("Alpha ran with %v", run.Arguments)
	}
	if h.cli.probed != probed+1 {
		t.Fatalf("the host resolved the CLIs %d times, want one more after the updates (was %d)", h.cli.probed, probed)
	}
	reads := h.reads()
	if last := reads[len(reads)-1]; last.check != agents.CheckCached || last.origin.Operation != "" {
		t.Fatalf("the read after the updates = %+v, want the one that reads what Core keeps", last)
	}
	for _, want := range []string{cliText("update.done"), "alpha 1.5.0 installed", "delta 2.1.0 installed"} {
		if !paints(h.driver, want) {
			t.Fatalf("the finished dialog does not show %q", want)
		}
	}
	if !slices.Contains(h.log.actions, "aiWindow.agents.updateAll") {
		t.Fatalf("actions %v", h.log.actions)
	}
	// Both CLIs read their new versions: nothing is behind, so the button is gone.
	if paints(h.driver, all) || !paints(h.driver, "CLI 1.5.0 · "+cliText("cliCurrent")) {
		t.Fatal("the rows were not read again after the updates")
	}
	clickNamed(t, h.driver, i18n.Shared(i18n.English, "ui.done"))
	if m.cli.update != nil {
		t.Fatal("Done left the dialog open")
	}
}

// An update that fails does not stop the others; the dialog says which failed and why, and the
// failure is logged.
func TestAFailedUpdateDoesNotStopTheOthers(t *testing.T) {
	h := openCLIWindow(t, i18n.English, false, func(h *cliHarness) {
		h.cli.outcomes[alphaKey] = fakeRun{lines: []string{"permission denied"}, exit: 3}
		h.cli.outcomes[deltaKey] = fakeRun{version: "2.1.0"}
	})
	clickNamed(t, h.driver, cliTextWith("updateAll", map[string]string{"count": "2"}))
	clickNamed(t, h.driver, cliText("update.confirmAll"))
	h.settled(t)
	if got := h.cli.ran(); !slices.Equal(got, []string{alphaKey, deltaKey}) {
		t.Fatalf("updates ran %v, want both", got)
	}
	for _, want := range []string{
		cliText("update.failed"), cliText("update.done"), "permission denied",
		cliTextWith("update.exited", map[string]string{"code": "3"}),
	} {
		if !paints(h.driver, want) {
			t.Fatalf("the dialog does not show %q", want)
		}
	}
	if !slices.Contains(h.log.failures, [2]string{"aiWindow.agents.updateAll", "exitFailed"}) {
		t.Fatalf("failures %v", h.log.failures)
	}
}

// Closing the dialog while the updates run stops the one that runs and skips the rest.
func TestClosingTheDialogStopsTheRunningUpdateAndSkipsTheRest(t *testing.T) {
	h := openCLIWindow(t, i18n.English, false, func(h *cliHarness) { h.cli.gate = make(chan struct{}) })
	m := h.w.model
	clickNamed(t, h.driver, cliTextWith("updateAll", map[string]string{"count": "2"}))
	clickNamed(t, h.driver, cliText("update.confirmAll"))
	if first := receive(t, h.cli.started); first != alphaKey {
		t.Fatalf("the first update was %s", first)
	}
	m.closeUpdate()
	settle(t, m)
	if got := h.cli.ran(); !slices.Equal(got, []string{alphaKey}) {
		t.Fatalf("updates ran %v: the one after a closed dialog must be skipped", got)
	}
}

// A row's own button updates one CLI through the same dialog, with the command Core lists for the
// agent when it is behind.
func TestRowButtonUpdatesOneCLI(t *testing.T) {
	h := openCLIWindow(t, i18n.English, false, func(h *cliHarness) {
		h.source.versionSpecs[deltaKey] = versionSpec{latest: "2.0.0"}
		h.cli.outcomes[alphaKey] = fakeRun{version: "1.5.0"}
	})
	if paints(h.driver, cliTextWith("updateAll", map[string]string{"count": "1"})) {
		t.Fatal("the button that updates all shows for one CLI behind")
	}
	clickTopmost(t, h.driver, cliText("updateCli"))
	if !paints(h.driver, cliTextWith("update.titleOne", map[string]string{"agent": "Alpha Agent"})) {
		t.Fatal("the dialog is not for Alpha")
	}
	clickNamed(t, h.driver, cliText("update.confirm"))
	h.settled(t)
	if got := h.cli.ran(); !slices.Equal(got, []string{alphaKey}) {
		t.Fatalf("updates ran %v", got)
	}
	if !slices.Contains(h.log.actions, "aiWindow.agents.update") {
		t.Fatalf("actions %v", h.log.actions)
	}
	// A window the host gave no CLI commands has neither button nor versions.
	bare, driver, _ := agentsDriver(t, nil)
	if hasHit(driver, cliText("updateCli")) || hasHit(driver, cliText("checkNow")) || len(bare.model.cli.versions) != 0 {
		t.Fatal("the CLI parts show with no host behind them")
	}
}

// A CLI the host did not find is installed, not updated. Its details offer one button for each
// installer its plugin declares and a link to the page that explains installing it; picking an
// installer asks the host for that installer's offer, and the dialog shows what will run, where it
// lands and the choice of place, and runs it only once the user confirms. Afterwards the host resolves
// the CLIs again and the CLI is found.
func TestInstallAreaOffersEachInstallerAndThePage(t *testing.T) {
	h := openCLIWindow(t, i18n.English, false, func(h *cliHarness) {
		h.cli.offers["install-beta"] = cliOffer("install-beta", false)
		h.cli.offers["install-beta-pkg"] = cliOffer("install-beta-pkg", true)
		h.cli.installLines = []string{"installing beta"}
		h.cli.afterInstall = func(f *fakeCLIs) { f.probes[betaKey] = CLIProbe{Path: cliPath("beta"), Version: "0.9.0"} }
	})
	m := h.w.model
	if hasHit(h.driver, cliText("updateCli")) && countHits(h.driver, cliText("updateCli")) != 2 {
		t.Fatal("Beta, whose CLI is missing, has an update button")
	}
	clickNamed(t, h.driver, "Details of Beta Agent")
	for _, want := range []string{
		cliTextWith("install.missing", map[string]string{"tool": "beta"}),
		cliTextWith("install.runWith", map[string]string{"installer": "install-beta"}),
		cliTextWith("install.runWith", map[string]string{"installer": "install-beta-pkg"}),
		cliText("install.page"),
	} {
		if !paints(h.driver, want) && !hasHit(h.driver, want) {
			t.Fatalf("the install area does not offer %q", want)
		}
	}

	// The page opens in the default browser.
	clickNamed(t, h.driver, cliText("install.page"))
	settle(t, m)
	if !slices.Equal(h.host.opened, []string{"https://example.test/beta/install"}) {
		t.Fatalf("opened %v", h.host.opened)
	}

	// The second installer: the host prepares its offer, and nothing runs yet.
	clickNamed(t, h.driver, cliTextWith("install.runWith", map[string]string{"installer": "install-beta-pkg"}))
	h.settled(t)
	if !slices.Equal(h.cli.offered, []string{testPlugin + "/install-beta-pkg"}) {
		t.Fatalf("the host was asked to prepare %v", h.cli.offered)
	}
	if len(h.cli.installs) != 0 {
		t.Fatal("the installation ran before the user confirmed")
	}
	for _, want := range []string{
		cliTextWith("install.title", map[string]string{"agent": "Beta Agent"}), "beta-installer install beta",
		i18n.Shared(i18n.English, "desktop.plugins.commandInstallLocation"),
	} {
		if !paints(h.driver, want) {
			t.Fatalf("the confirmation does not show %q", want)
		}
	}
	if m.cli.install.target != "managed" {
		t.Fatalf("the place picked first is %q, want the first one that names a directory", m.cli.install.target)
	}
	clickNamed(t, h.driver, i18n.Shared(i18n.English, "desktop.marketplace.install"))
	h.settled(t)
	if want := []fakeInstall{{testPlugin, "install-beta-pkg", "managed"}}; !slices.Equal(h.cli.installs, want) {
		t.Fatalf("installs = %v, want %v", h.cli.installs, want)
	}
	if !paints(h.driver, "installing beta") || !paints(h.driver, "CLI 0.9.0") {
		t.Fatal("the dialog does not show the output or the row the new CLI")
	}
	if !slices.Contains(h.log.actions, "aiWindow.agents.install") {
		t.Fatalf("actions %v", h.log.actions)
	}
	if paints(h.driver, cliText("cliMissing")) {
		t.Fatal("the CLI is still missing after the installation")
	}
}

// An installation that fails says why and offers the retry; an installer whose offer cannot be
// prepared fails the same way, and the user can close the dialog.
func TestAFailedInstallShowsWhyAndRetries(t *testing.T) {
	h := openCLIWindow(t, i18n.English, false, func(h *cliHarness) {
		h.cli.offers["install-beta"] = cliOffer("install-beta", false)
		h.cli.offerErr["install-beta-pkg"] = errors.New("probe failed")
		h.cli.installErr = errors.New("download failed")
		h.cli.installLines = []string{"fetching"}
	})
	m := h.w.model
	clickNamed(t, h.driver, "Details of Beta Agent")
	clickNamed(t, h.driver, cliTextWith("install.runWith", map[string]string{"installer": "install-beta-pkg"}))
	h.settled(t)
	if m.cli.install == nil || m.cli.install.phase != installFailed {
		t.Fatal("an offer that could not be prepared did not fail the dialog")
	}
	// The Windows title bar also has a Close button. Click the one in Retry's dialog.
	retry := hitNamed(t, h.driver, i18n.Shared(i18n.English, "desktop.aiWindow.retry"))
	hits := h.driver.Snapshot().Hits
	closeLabel := i18n.Shared(i18n.English, "ui.close")
	index := slices.IndexFunc(hits, func(hit gfx.Hit) bool { return hit.Label == closeLabel && hit.Layer == retry.Layer })
	if index < 0 {
		t.Fatal("the failed installation dialog has no Close button")
	}
	bounds := hits[index].Bounds
	if err := h.driver.Click(bounds.X+bounds.Width/2, bounds.Y+bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	paint(t, h.driver)
	if m.cli.install != nil {
		t.Fatal("Close left the dialog open")
	}

	clickNamed(t, h.driver, cliTextWith("install.runWith", map[string]string{"installer": "install-beta"}))
	h.settled(t)
	clickNamed(t, h.driver, i18n.Shared(i18n.English, "desktop.marketplace.install"))
	h.settled(t)
	if !paints(h.driver, "fetching") || m.cli.install.phase != installFailed {
		t.Fatal("the dialog does not show the failed installation with its output")
	}
	h.cli.mu.Lock()
	h.cli.installErr = nil
	h.cli.mu.Unlock()
	clickNamed(t, h.driver, i18n.Shared(i18n.English, "desktop.aiWindow.retry"))
	if m.cli.install.phase != installConfirm {
		t.Fatalf("Retry left the dialog in phase %d, want the confirmation", m.cli.install.phase)
	}
}

// A plugin that declares no installer and no page leaves the user to install the CLI, and the area
// says so.
func TestInstallAreaSaysWhenThereIsNothingToRun(t *testing.T) {
	h := openCLIWindow(t, i18n.English, false, func(h *cliHarness) {
		// the catalog the window reads has Beta without an install
		h.host.cli.probes[betaKey] = CLIProbe{Missing: true}
	})
	h.w.model.opts.Agents = func() []Agent {
		list := cliAgents()
		list[1].Install = nil
		return list
	}
	h.w.model.refresh()
	h.settled(t)
	clickNamed(t, h.driver, "Details of Beta Agent")
	if !paints(h.driver, cliText("install.manual")) {
		t.Fatal("the area does not say the CLI has to be installed by hand")
	}
	if hasHit(h.driver, cliText("install.page")) {
		t.Fatal("a page link shows with no page declared")
	}
	// A single installer is offered as "Install", not as "Install with ...".
	h.w.model.opts.Agents = func() []Agent {
		list := cliAgents()
		list[1].Install = &Install{Installers: []string{"only"}}
		return list
	}
	h.w.model.refresh()
	h.settled(t)
	if !hasHit(h.driver, cliText("install.run")) {
		t.Fatal("one installer is not offered as a plain Install button")
	}
}

// Data that repeats must not stop the window painting: the same agent twice in Core's list of
// updates, an installer or an offer's place or mirror declared twice. Each shows as it is given,
// without two siblings of one name (run with -tags dev).
func TestRepeatedDataStillPaints(t *testing.T) {
	h := openCLIWindow(t, i18n.English, false, func(h *cliHarness) {
		h.cli.offers["install-beta"] = cliOffer("install-beta", false)
		offer := cliOffer("install-beta", false)
		offer.Targets = append(offer.Targets, offer.Targets[0])
		offer.Download = &commandinstall.Download{Version: "1.0.0", URL: "https://example.test/a.zip",
			Mirrors: []string{"https://example.test/m.zip", "https://example.test/m.zip"}, SHA256: strings.Repeat("a", 64)}
		offer.Commands = []string{"beta", "beta"}
		h.cli.offers["install-beta"] = offer
	})
	m := h.w.model
	// Core listing an agent twice among the updates.
	m.cli.updates = append(m.cli.updates, m.cli.updates...)
	m.cli.updates = append(m.cli.updates, agents.CLIUpdate{Agent: alphaKey, From: "1.4.0", To: "1.5.0", Arguments: []string{"self-update"}})
	paint(t, h.driver)
	if got := len(m.pendingUpdates()); got != 2 {
		t.Fatalf("%d agents to update after the repeats, want 2", got)
	}
	m.askUpdate([]string{alphaKey, alphaKey, deltaKey, deltaKey})
	if got := len(m.cli.update.items); got != 2 {
		t.Fatalf("the dialog lists %d items, want one for each agent", got)
	}
	paint(t, h.driver)
	m.closeUpdate()

	// An installer declared twice.
	m.opts.Agents = func() []Agent {
		list := cliAgents()
		list[1].Install = &Install{Installers: []string{"install-beta", "install-beta"}, URL: "https://example.test/beta/install"}
		return list
	}
	m.refresh()
	h.settled(t)
	m.toggleAgentDetail(betaKey)
	paint(t, h.driver)
	if got := countHits(h.driver, cliTextWith("install.runWith", map[string]string{"installer": "install-beta"})); got != 2 {
		t.Fatalf("%d buttons for the repeated installer, want 2", got)
	}
	// The offer with a repeated place, mirror and command.
	m.askInstall(betaKey, "install-beta")
	h.settled(t)
	if m.cli.install == nil || m.cli.install.phase != installConfirm {
		t.Fatal("the offer did not open")
	}
	paint(t, h.driver)
}

// countHits is how many controls of the last frame carry name.
func countHits(driver *app.Driver, name string) int {
	n := 0
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == name {
			n++
		}
	}
	return n
}

// Every failure code Core can answer a version check with has words of its own in both languages, none
// repeats another's, and one the window does not know falls back to the code itself.
func TestEveryVersionCheckCodeHasItsOwnWords(t *testing.T) {
	codes := []string{
		agents.CodeInvalidVersionQuery, agents.CodeUserActionRequired, agents.CodeUnknownAgent, agents.CodeRunNotGranted,
		agents.CodeBackendUnavailable, agents.CodeLatestVersionFailed, agents.CodeInvalidLatest,
	}
	for _, language := range []i18n.Language{i18n.English, i18n.Chinese} {
		w := &window{lang: language}
		seen := map[string]string{}
		for _, code := range codes {
			text := w.failureText(code)
			if text == "" || strings.Contains(text, code) {
				t.Fatalf("%s: %s has no words of its own: %q", language.Code(), code, text)
			}
			if other, again := seen[text]; again {
				t.Fatalf("%s: %s and %s say the same: %q", language.Code(), code, other, text)
			}
			seen[text] = code
		}
		if text := w.failureText("agents.somethingNew"); !strings.Contains(text, "agents.somethingNew") {
			t.Fatalf("%s: an unknown code is lost: %q", language.Code(), text)
		}
	}
	en, zh := (&window{lang: i18n.English}).failureText(codes[0]), (&window{lang: i18n.Chinese}).failureText(codes[0])
	if en == zh {
		t.Fatal("the code has the same words in both languages")
	}
}

// A refusal of the whole request, which a malformed field causes, shows in the toolbar by the words of
// its code and is logged; the rows keep what they showed.
func TestARefusedVersionRequestShowsInTheToolbar(t *testing.T) {
	h := openCLIWindow(t, i18n.English, false, nil)
	h.source.mu.Lock()
	h.source.fail["CLIVersions"] = refusal(agents.CodeUserActionRequired)
	h.source.mu.Unlock()
	clickNamed(t, h.driver, cliText("checkNow"))
	h.settled(t)
	want := cliTextWith("versionsFailed", map[string]string{"reason": i18n.Shared(i18n.English, "desktop.aiWindow.error.cli.userActionRequired")})
	if !paints(h.driver, want) {
		t.Fatalf("the toolbar does not say %q", want)
	}
	logged := false
	for _, failure := range h.log.failures {
		logged = logged || (failure[0] == "agents.cliVersions" && failure[1] == agents.CodeUserActionRequired)
	}
	if !logged {
		t.Fatalf("the refusal was not logged under its code: %v", h.log.failures)
	}
}

// The synthetic strings of the tests are what the host would pass: a version or path Core would refuse
// is left out of a query, so one malformed field cannot make Core refuse the whole request.
func TestAMalformedVersionOrPathIsLeftOutOfTheQuery(t *testing.T) {
	list := cliAgents()
	probes := map[string]CLIProbe{
		alphaKey:   {Path: cliPath("alpha"), Version: "not valid: spaces"},
		deltaKey:   {Path: "relative/delta", Version: "2.0.0"},
		epsilonKey: {Path: cliPath("epsilon"), Version: strings.Repeat("9", 65)},
		zetaKey:    {Path: cliPath("zeta"), Version: "4.0.0"},
		betaKey:    {Missing: true},
	}
	queries := cliQueries(list, probes)
	want := []agents.CLIVersionQuery{
		{Agent: alphaKey, ToolPath: cliPath("alpha")},
		{Agent: deltaKey, InstalledVersion: "2.0.0"},
		{Agent: epsilonKey, ToolPath: cliPath("epsilon")},
		{Agent: zetaKey, InstalledVersion: "4.0.0", ToolPath: cliPath("zeta")},
	}
	if fmt.Sprint(queries) != fmt.Sprint(want) {
		t.Fatalf("queries = %+v, want %+v", queries, want)
	}
}

// paintsLine says the last frame has a text that is exactly line.
func paintsLine(driver *app.Driver, line string) bool {
	for _, painted := range driver.Snapshot().Texts {
		if painted.Value == line {
			return true
		}
	}
	return false
}

func TestCLIInstallRadioUsesNativeDisabledRadioBase(t *testing.T) {
	roleHit := func(driver *app.Driver, label string, role gfx.Role) (gfx.Hit, bool) {
		for _, h := range driver.Snapshot().Hits {
			if h.Label == label && h.Role == role && !h.IsLabel {
				return h, true
			}
		}
		return gfx.Hit{}, false
	}
	clickHit := func(t *testing.T, driver *app.Driver, hit gfx.Hit) {
		t.Helper()
		if err := driver.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
			t.Fatal(err)
		}
	}

	h := openCLIWindow(t, i18n.English, false, cliInstallers)
	m := h.w.model
	m.toggleAgentDetail(betaKey)
	h.settled(t)
	m.askInstall(betaKey, "install-beta-pkg")
	h.settled(t)

	managedLabel, _ := commandinstall.TargetWords(i18n.English, "beta-installer", core.CommandInstallManaged)
	defaultLabel, _ := commandinstall.TargetWords(i18n.English, "beta-installer", core.CommandInstallToolDefault)

	managedHit, ok := roleHit(h.driver, managedLabel, gfx.RoleRadio)
	if !ok || managedHit.Disabled || !managedHit.Focusable || !managedHit.Selected {
		t.Fatalf("managed radio hit = %+v (ok=%v), want enabled focusable selected RoleRadio", managedHit, ok)
	}
	defaultHit, ok := roleHit(h.driver, defaultLabel, gfx.RoleRadio)
	if !ok || !defaultHit.Disabled || defaultHit.Focusable || defaultHit.Selected {
		t.Fatalf("default radio hit = %+v (ok=%v), want disabled non-focusable unselected RoleRadio", defaultHit, ok)
	}
	clickHit(t, h.driver, defaultHit)
	h.settled(t)
	if got := m.cli.install.target; got != core.CommandInstallManaged {
		t.Fatalf("clicking disabled target changed install.target to %q", got)
	}
	clickHit(t, h.driver, managedHit)
	paint(t, h.driver)
	if err := h.driver.Key(gfx.KeyTab, 0); err != nil {
		t.Fatal(err)
	}
	paint(t, h.driver)
	if got := h.driver.Snapshot().Focused; got == defaultHit.ID {
		t.Fatalf("Tab moved focus onto disabled radio %v", defaultHit.ID)
	}
	if got := m.cli.install.target; got != core.CommandInstallManaged {
		t.Fatalf("Tab changed install.target to %q, want %q", got, core.CommandInstallManaged)
	}

	// Verify w.radio keeps the same native RadioBase identity across enabled->disabled,
	// works when enabled, and neither mutates *value nor reports change on click or Space
	// transition frames.
	value := "first"
	disabled := false
	changed := 0
	w, driver, _, _ := openOptionalPartHarness(t, PageAgents, nil, func(w *window) {
		ui.Column().Children(func() {
			w.radio(&value, "first", "First option", false)
			if w.radio(&value, "second", "Second option", disabled) {
				changed++
			}
		})
	})
	secondEnabled, ok := roleHit(driver, "Second option", gfx.RoleRadio)
	if !ok || secondEnabled.Disabled || !secondEnabled.Focusable {
		t.Fatalf("enabled Second option hit = %+v (ok=%v), want enabled focusable RoleRadio", secondEnabled, ok)
	}
	clickHit(t, driver, secondEnabled)
	paint(t, driver)
	if value != "second" || changed != 1 {
		t.Fatalf("clicking enabled Second option gave value=%q changed=%d, want second/1", value, changed)
	}
	firstHit, ok := roleHit(driver, "First option", gfx.RoleRadio)
	if !ok {
		t.Fatal("First option hit not found")
	}
	clickHit(t, driver, firstHit)
	paint(t, driver)
	if value != "first" {
		t.Fatalf("clicking First option gave value=%q, want first", value)
	}
	secondEnabled, ok = roleHit(driver, "Second option", gfx.RoleRadio)
	if !ok || secondEnabled.Disabled || !secondEnabled.Focusable {
		t.Fatalf("re-enabled Second option hit = %+v (ok=%v), want enabled focusable RoleRadio", secondEnabled, ok)
	}

	// Press while still enabled, then flip disabled before Release (without invalidating) so
	// PointerUp delivers Surface.Clicked on the first frame where disabled is true.
	cx, cy := secondEnabled.Bounds.X+secondEnabled.Bounds.Width/2, secondEnabled.Bounds.Y+secondEnabled.Bounds.Height/2
	if err := driver.Press(cx, cy, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	disabled = true
	if err := driver.Release(cx, cy, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	if value != "first" || changed != 1 {
		t.Fatalf("w.radio mutated state on enabled->disabled click transition: value=%q changed=%d, want first/1", value, changed)
	}
	secondDisabled, ok := roleHit(driver, "Second option", gfx.RoleRadio)
	if !ok || !secondDisabled.Disabled || secondDisabled.Focusable {
		t.Fatalf("disabled Second option hit = %+v (ok=%v), want disabled non-focusable RoleRadio", secondDisabled, ok)
	}
	if secondDisabled.ID != secondEnabled.ID {
		t.Fatalf("w.radio changed identity on enabled->disabled transition: enabled=%v disabled=%v", secondEnabled.ID, secondDisabled.ID)
	}

	// Re-enable, focus Second option, reset value without moving focus, then press Space
	// without invalidating so Space also arrives on the enabled->disabled transition frame.
	disabled = false
	w.inv.Invalidate()
	paint(t, driver)
	secondEnabled, ok = roleHit(driver, "Second option", gfx.RoleRadio)
	if !ok || secondEnabled.Disabled || !secondEnabled.Focusable {
		t.Fatalf("re-enabled Second option hit = %+v (ok=%v), want enabled focusable RoleRadio", secondEnabled, ok)
	}
	clickHit(t, driver, secondEnabled)
	paint(t, driver)
	if value != "second" || changed != 2 {
		t.Fatalf("clicking re-enabled Second option gave value=%q changed=%d, want second/2", value, changed)
	}
	value = "first"
	w.inv.Invalidate()
	paint(t, driver)
	if got := driver.Snapshot().Focused; got != secondEnabled.ID {
		t.Fatalf("focused ID = %v, want %v (Second option)", got, secondEnabled.ID)
	}
	disabled = true
	if err := driver.Key(gfx.KeySpace, 0); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	if value != "first" || changed != 2 {
		t.Fatalf("w.radio mutated state on enabled->disabled Space transition: value=%q changed=%d, want first/2", value, changed)
	}
	secondDisabled, ok = roleHit(driver, "Second option", gfx.RoleRadio)
	if !ok || !secondDisabled.Disabled || secondDisabled.Focusable {
		t.Fatalf("disabled Second option hit after Space = %+v (ok=%v), want disabled non-focusable RoleRadio", secondDisabled, ok)
	}
}
