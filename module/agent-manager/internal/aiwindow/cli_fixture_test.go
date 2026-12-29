package aiwindow

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/commandinstall"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginruntime"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/app"
)

// The agents of the CLI tests besides Alpha, Beta and Delta (deltaKey): each is in the state its name
// says.
const (
	epsilonKey = testPlugin + "/epsilon"
	zetaKey    = testPlugin + "/zeta"
)

// cliPath is where the fake host finds the CLI of tool: an absolute path on every platform, which
// is what Core accepts as a tool path.
func cliPath(tool string) string {
	if runtime.GOOS == "windows" {
		return `C:\tools\` + tool + ".exe"
	}
	return "/usr/local/bin/" + tool
}

// cliAgents is the catalog of the CLI tests: Alpha updates, Beta may be installed with either of two
// installers or from a page, Delta updates, Epsilon and Zeta only have their versions checked.
func cliAgents() []Agent {
	list := testAgents()
	list[1].Tool, list[1].MayRun, list[1].ChecksLatestVersion = "beta", true, true
	list[1].Install = &Install{Installers: []string{"install-beta", "install-beta-pkg"}, URL: "https://example.test/beta/install"}
	check := func(id, name string, update ...string) Agent {
		agent := Agent{Key: testPlugin + "/" + id, PluginID: testPlugin, AgentID: id, Name: name, Tool: id,
			Forms: []string{"terminal"}, MayRun: true, MayReadSessions: true, ChecksLatestVersion: true}
		if len(update) > 0 {
			agent.Updatable, agent.UpdateArguments = true, update
		}
		return agent
	}
	return append(list, check("delta", "Delta Agent", "upgrade", "delta"), check("epsilon", "Epsilon Agent"), check("zeta", "Zeta Agent"))
}

// versionSpec is what a plugin reports as the newest version of one agent's CLI.
type versionSpec struct {
	latest string
	// comparison overrides the order the fake works out from the two versions.
	comparison string
	stale      bool
	notes      string
	update     []string
	// failed is the code of a check that failed.
	failed    string
	checkedAt int64
}

// versionRead is one agents.cliVersions the window made.
type versionRead struct {
	check   string
	queries []agents.CLIVersionQuery
	origin  core.Origin
}

// compareVersions orders two dotted numeric versions as Core does for the ones it understands.
func compareVersions(installed, latest string) string {
	part := func(list []string, i int) int {
		if i >= len(list) {
			return 0
		}
		n, _ := strconv.Atoi(list[i])
		return n
	}
	a, b := strings.Split(installed, "."), strings.Split(latest, ".")
	for i := 0; i < max(len(a), len(b)); i++ {
		switch x, y := part(a, i), part(b, i); {
		case x < y:
			return agents.VersionOlder
		case x > y:
			return agents.VersionNewer
		}
	}
	return agents.VersionSame
}

// CLIVersions answers like Core from the versionSpecs, and records the request.
func (f *fakeSource) CLIVersions(ctx context.Context, check string, queries []agents.CLIVersionQuery) (agents.CLIVersions, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.versionReads = append(f.versionReads, versionRead{check: check, queries: slices.Clone(queries), origin: core.OriginOf(ctx)})
	if err := f.failure("CLIVersions"); err != nil {
		return agents.CLIVersions{}, err
	}
	var out agents.CLIVersions
	for _, query := range queries {
		spec := f.versionSpecs[query.Agent]
		id := strings.TrimPrefix(query.Agent, testPlugin+"/")
		version := agents.CLIVersion{Agent: query.Agent, PluginID: testPlugin, AgentID: id, DisplayName: strings.ToUpper(id[:1]) + id[1:] + " Agent",
			ChecksLatestVersion: true, MayRun: true, InstalledVersion: query.InstalledVersion}
		if spec.update != nil {
			version.Update = &agents.Update{Arguments: spec.update}
		}
		if spec.failed != "" {
			version.CheckFailed = &agents.CheckFailure{Code: spec.failed, AtMs: ago(time.Hour)}
		}
		if spec.latest != "" {
			checked := spec.checkedAt
			if checked == 0 {
				checked = ago(12 * time.Minute)
			}
			version.Latest = &agents.LatestVersion{Version: spec.latest, CheckedAtMs: checked, Stale: spec.stale, ReleaseNotesURL: spec.notes}
			if query.InstalledVersion != "" {
				version.Comparison = spec.comparison
				if version.Comparison == "" {
					version.Comparison = compareVersions(query.InstalledVersion, spec.latest)
				}
				version.UpdateAvailable = version.Comparison == agents.VersionOlder
			}
		}
		out.Agents = append(out.Agents, version)
		if version.UpdateAvailable && version.Update != nil {
			out.Updates = append(out.Updates, agents.CLIUpdate{Agent: query.Agent, DisplayName: version.DisplayName,
				From: query.InstalledVersion, To: spec.latest, Arguments: slices.Clone(spec.update)})
		}
	}
	return out, nil
}

// fakeRun is what an update command does in the fake host.
type fakeRun struct {
	lines []string
	// exit is the exit code, 0 for a success, and version the version the CLI has after a success.
	exit    int
	version string
}

// fakeInstall is one installation the window asked the fake host for.
type fakeInstall struct {
	pluginID, installer, target string
}

// fakeCLIs is the host's CLI commands over synthetic data: it resolves every agent that names a tool,
// runs no process, and records what it is asked.
type fakeCLIs struct {
	mu     sync.Mutex
	probes map[string]CLIProbe
	probed int

	runs               []UpdateRun
	active, overlapped int
	outcomes           map[string]fakeRun
	// gate holds every update command until the test closes it; started tells which began.
	gate    chan struct{}
	started chan string

	offers       map[string]commandinstall.Offer
	offerErr     map[string]error
	offered      []string
	installs     []fakeInstall
	installErr   error
	installLines []string
	// afterInstall changes what the next probe finds, as an installation does.
	afterInstall func(f *fakeCLIs)
}

func newFakeCLIs() *fakeCLIs {
	return &fakeCLIs{
		probes: map[string]CLIProbe{}, outcomes: map[string]fakeRun{}, started: make(chan string, 16),
		offers: map[string]commandinstall.Offer{}, offerErr: map[string]error{},
	}
}

// Probe finds the CLI of every agent that names a tool, as the test set it, else at cliPath with no
// version read.
func (f *fakeCLIs) Probe(_ context.Context, list []Agent) map[string]CLIProbe {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.probed++
	found := map[string]CLIProbe{}
	for _, agent := range list {
		if agent.Tool == "" {
			continue
		}
		probe, ok := f.probes[agent.Key]
		if !ok {
			probe = CLIProbe{Path: cliPath(agent.Tool)}
		}
		found[agent.Key] = probe
	}
	return found
}

// Update records the command, holds it while gate is closed, and has it print and end as outcomes say.
func (f *fakeCLIs) Update(ctx context.Context, run UpdateRun, output func(string)) error {
	f.mu.Lock()
	f.runs = append(f.runs, run)
	if f.active++; f.active > 1 {
		f.overlapped++
	}
	outcome, gate := f.outcomes[run.Agent.Key], f.gate
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.active--
		f.mu.Unlock()
	}()
	select {
	case f.started <- run.Agent.Key:
	default:
	}
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return &UpdateError{ExitCode: -1}
		}
	}
	for _, line := range outcome.lines {
		output(line)
	}
	if outcome.exit != 0 {
		return &UpdateError{ExitCode: outcome.exit}
	}
	if outcome.version != "" {
		f.mu.Lock()
		probe := f.probes[run.Agent.Key]
		if probe.Path == "" {
			probe.Path = cliPath(run.Agent.Tool)
		}
		probe.Version = outcome.version
		f.probes[run.Agent.Key] = probe
		f.mu.Unlock()
	}
	return nil
}

// Offer answers the offer the test set for the installer.
func (f *fakeCLIs) Offer(_ context.Context, pluginID, installer string) (commandinstall.Offer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.offered = append(f.offered, pluginID+"/"+installer)
	if err := f.offerErr[installer]; err != nil {
		return commandinstall.Offer{}, err
	}
	offer, ok := f.offers[installer]
	if !ok {
		return commandinstall.Offer{}, errors.New("no offer for " + installer)
	}
	return offer, nil
}

// Install records the installation, prints what the test set and applies afterInstall.
func (f *fakeCLIs) Install(_ context.Context, pluginID, installer, target string, output func(string), _ func(pluginruntime.Progress)) (string, error) {
	f.mu.Lock()
	f.installs = append(f.installs, fakeInstall{pluginID, installer, target})
	lines, failure, after := f.installLines, f.installErr, f.afterInstall
	f.mu.Unlock()
	for _, line := range lines {
		output(line)
	}
	if failure != nil {
		return "", failure
	}
	if after != nil {
		f.mu.Lock()
		after(f)
		f.mu.Unlock()
	}
	return "/managed/bin", nil
}

// ran is the agents whose update command ran, in order.
func (f *fakeCLIs) ran() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	keys := make([]string, 0, len(f.runs))
	for _, run := range f.runs {
		keys = append(keys, run.Agent.Key)
	}
	return keys
}

// cliOffer is an installer's offer: a managed place the commands land in and, when unusable is
// set, a second place whose directory the tool's probes could not name.
func cliOffer(installer string, unusable bool) commandinstall.Offer {
	offer := commandinstall.Offer{
		Installer: installer, Commands: []string{"beta"}, Tool: "beta-installer", Executable: cliPath("beta-installer"), MayUseNetwork: true,
		Targets: []commandinstall.Target{{Target: core.CommandInstallManaged, CommandLine: "beta-installer install beta", Directory: filepath.Join(testHome, ".managed", "bin")}},
	}
	if unusable {
		offer.Targets = append(offer.Targets, commandinstall.Target{Target: core.CommandInstallToolDefault, CommandLine: "beta-installer install beta --default"})
	}
	return offer
}

// cliHarness is a window over the CLI catalog, painted in a headless driver.
type cliHarness struct {
	w      *window
	driver *app.Driver
	source *fakeSource
	host   *agentsHost
	cli    *fakeCLIs
	log    *hostLog
}

// newCLIHarness builds the window over cliAgents, with setUp changing what the fake Core, the fake host
// and the host's commands do before the page opens. It opens no driver: the caller paints it in one
// of its own.
func newCLIHarness(t *testing.T, language i18n.Language, dark bool, setUp func(h *cliHarness)) *cliHarness {
	t.Helper()
	h := &cliHarness{source: newFakeSource(), host: &agentsHost{cli: newFakeCLIs()}, log: &hostLog{}}
	h.cli = h.host.cli
	h.source.versionSpecs = cliSpecs()
	h.cli.probes = cliProbes()
	if setUp != nil {
		setUp(h)
	}
	opts := testOptions(h.source, h.log)
	opts.Language = func() i18n.Language { return language }
	opts.Dark = func() bool { return dark }
	opts.Agents = cliAgents
	h.host.options(&opts)
	h.w = &window{ctrl: NewController(opts)}
	h.w.model = newModel(opts, PageAgents, func() { h.w.inv.Invalidate() })
	t.Cleanup(func() {
		h.w.model.close()
		h.w.model.running.Wait()
	})
	return h
}

// openCLIWindow is newCLIHarness painted in a headless driver and settled.
func openCLIWindow(t *testing.T, language i18n.Language, dark bool, setUp func(h *cliHarness)) *cliHarness {
	t.Helper()
	h := newCLIHarness(t, language, dark, setUp)
	var err error
	if h.driver, err = app.NewDriver(h.w.config(), nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.driver.Close)
	settle(t, h.w.model)
	paint(t, h.driver)
	return h
}

// cliProbes are the CLIs the host finds: every one but Beta's.
func cliProbes() map[string]CLIProbe {
	probe := func(tool, version string) CLIProbe { return CLIProbe{Path: cliPath(tool), Version: version} }
	return map[string]CLIProbe{
		alphaKey: probe("alpha", "1.4.0"), betaKey: {Missing: true}, deltaKey: probe("delta", "2.0.0"),
		epsilonKey: probe("epsilon", "3.0.0"), zetaKey: probe("zeta", "4.0.0"),
	}
}

// cliSpecs are the newest versions of the CLIs: Alpha and Delta are behind, Epsilon is current and
// Zeta's check failed.
func cliSpecs() map[string]versionSpec {
	return map[string]versionSpec{
		alphaKey:   {latest: "1.5.0", notes: "https://example.test/alpha/notes", update: []string{"self-update"}},
		deltaKey:   {latest: "2.1.0", notes: "https://example.test/delta/notes", update: []string{"upgrade", "delta"}},
		epsilonKey: {latest: "3.0.0"},
		zetaKey:    {failed: agents.CodeLatestVersionFailed},
	}
}

// reads are the agents.cliVersions the window made so far.
func (h *cliHarness) reads() []versionRead {
	h.source.mu.Lock()
	defer h.source.mu.Unlock()
	return slices.Clone(h.source.versionReads)
}

// settled lets the background work return and paints the window again.
func (h *cliHarness) settled(t *testing.T) {
	t.Helper()
	settle(t, h.w.model)
	paint(t, h.driver)
}
