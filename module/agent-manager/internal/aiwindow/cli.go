package aiwindow

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/commandinstall"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginruntime"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/ui"
)

// The Agents page's knowledge of the agents' CLIs: where each one is and which version it has, the
// newest version its plugin reported, how to update it and, when it is missing, how to install it.
// The host's tool resolution finds the CLI and reads its version; Core asks the plugin for the newest
// version, compares the two and lists the update commands; the window shows them and, once the user
// confirms, has the host run them. Nothing here is a project's: the CLIs are resolved for no
// project, as a CLI outside any project is, so the page does not depend on a project tab being open.

// cliReadTimeout bounds one read of the CLIs: the host resolving every agent's tool and reading its
// version, then Core waiting for the plugins to answer.
const cliReadTimeout = 90 * time.Second

// cliOfferTimeout bounds preparing an install dialog: resolving the tool and running its directory
// probes.
const cliOfferTimeout = 30 * time.Second

// cliCheckTrigger names, in Core's records, a check the user asked for with the button.
const cliCheckTrigger = "aiWindow.agents.checkNow"

// CLIHost is what the Agents page needs from the host to know the agents' CLIs, update them and
// install a missing one. Every call runs off the window thread and returns once ctx ends.
type CLIHost interface {
	// Probe resolves the CLI of each agent that names a tool, for no project, and reads its
	// version, as the host resolves any tool. The answer is keyed by Agent.Key; an agent that names
	// no tool has no entry.
	Probe(ctx context.Context, list []Agent) map[string]CLIProbe
	// Update runs the update command of run.Agent: the CLI the host resolves for it, with
	// run.Arguments, in the user's home directory with the environment the tool's installation
	// declares. It hands each line the command prints to output and returns when the command
	// ended: nil for a success, an *UpdateError for a command that failed or did not start.
	Update(ctx context.Context, run UpdateRun, output func(line string)) error
	// Offer prepares what the install dialog shows for one installer of the agent's plugin: the
	// tool that runs and each target's command line and directory, or the archive a download
	// fetches. It installs nothing.
	Offer(ctx context.Context, pluginID, installer string) (commandinstall.Offer, error)
	// Install runs the installer for the target the user chose and returns the directory its
	// commands are in. A tool hands each line it prints to output, a download reports its phases to
	// progress, from any goroutine. Cancelling ctx stops the tool or the transfer.
	Install(ctx context.Context, pluginID, installer, target string, output func(string), progress func(pluginruntime.Progress)) (string, error)
}

// CLIProbe is what the host's tool resolution found for one agent's CLI.
type CLIProbe struct {
	// Path is the executable the host resolved and Version the version it read from it, empty when
	// it read none.
	Path, Version string
	// Missing says no installation was found, which is when the plugin's installers are offered.
	Missing bool
	// Failed says the resolution failed for another reason than a missing installation, such as a
	// pinned installation of the user's that is gone: an installer would not fix it.
	Failed bool
}

// Found says the host found the CLI.
func (p CLIProbe) Found() bool { return p.Path != "" }

// UpdateRun is one update command the host runs.
type UpdateRun struct {
	Agent     Agent
	Arguments []string
	Recovery  agents.CLIRecovery
}

// Recovery checks are distinct from failures of the update command itself.
const (
	CLISelectionChanged = "selectionChanged"
	CLIVersionUnchanged = "versionUnchanged"
	CLIModelCheckFailed = "modelCheckFailed"
)

// UpdateError is why an update command did not succeed.
type UpdateError struct {
	// ExitCode is the command's exit code, -1 when it ended without one.
	ExitCode int
	// TimedOut says the host stopped it after the time it allows an update.
	TimedOut bool
	// Missing says the CLI was not found any more when the update was about to run.
	Missing bool
	// Err is why it did not start, empty for a command that ran.
	Err     error
	Check   string
	Updated bool
}

func (e *UpdateError) Error() string {
	switch {
	case e.Check != "":
		return "agent CLI recovery check failed: " + e.Check
	case e.TimedOut:
		return "agent update timed out"
	case e.Missing:
		return "agent CLI not found"
	case e.Err != nil:
		return "agent update did not start: " + e.Err.Error()
	}
	return "agent update failed"
}

func (e *UpdateError) Unwrap() error { return e.Err }

// cliModel is the page's state of the CLIs. Everything runs on the window thread.
type cliModel struct {
	// probes and versions are what the last read found, by agent key; updates are the update
	// commands Core listed for the agents that are behind.
	probes   map[string]CLIProbe
	versions map[string]agents.CLIVersion
	updates  []agents.CLIUpdate
	// requested identifies the catalog the last read was for, so a changed catalog is read again.
	requested string
	// seq counts the reads, so an answer that a newer read overtook is dropped.
	seq     int
	reading bool
	// checking says the running read asks the plugins now, for the user's button.
	checking bool
	// asked says the window sent the check that runs when the page opens.
	asked bool
	// failure is the code Core refused the last request with, empty when it answered.
	failure string

	update  *updateDialog
	install *installDialog
}

// probe is what the host found for the agent of key.
func (c *cliModel) probe(key string) (CLIProbe, bool) {
	probe, ok := c.probes[key]
	return probe, ok
}

// cliSignature identifies the part of the catalog the CLIs depend on.
func cliSignature(list []Agent) string {
	parts := make([]string, 0, len(list))
	for _, agent := range list {
		check := "-"
		if agent.ChecksLatestVersion {
			check = "+"
		}
		parts = append(parts, agent.Key+"\x00"+agent.Tool+"\x00"+check)
	}
	slices.Sort(parts)
	return strings.Join(parts, "\x01")
}

// cliQueries are the agents Core is asked about: the ones whose plugin looks the newest version up
// and whose CLI the host found. Core refuses a whole request for one malformed field, so a version or
// a path Core would not accept is left out of its query; the agent is then asked about without it.
func cliQueries(list []Agent, probes map[string]CLIProbe) []agents.CLIVersionQuery {
	var queries []agents.CLIVersionQuery
	for _, agent := range list {
		probe := probes[agent.Key]
		if !agent.ChecksLatestVersion || !probe.Found() || len(queries) == agents.MaxVersionQueries {
			continue
		}
		query := agents.CLIVersionQuery{Agent: agent.Key}
		if agents.ValidToolPath(probe.Path) {
			query.ToolPath = probe.Path
		}
		if agents.ValidVersion(probe.Version) {
			query.InstalledVersion = probe.Version
		}
		queries = append(queries, query)
	}
	return queries
}

// syncCLIs reads the CLIs when the page has not read them for the catalog it shows now. A window sends
// the check that runs when the page opens once, unless the user turned it off; any later read only
// reads what Core keeps.
func (m *Model) syncCLIs() {
	c := &m.cli
	if m.opts.CLIs == nil || len(m.agents()) == 0 || c.reading || c.requested == cliSignature(m.agents()) {
		return
	}
	check := agents.CheckCached
	if !c.asked && (m.opts.CheckLatest == nil || m.opts.CheckLatest()) {
		check = agents.CheckIfStale
	}
	m.loadCLIs(check)
}

// loadCLIs resolves the agents' CLIs and has Core compare their versions, asking the plugins as check
// says. It runs the host's resolution and the Core call in the background and shows the answer when
// both are in. CheckNow carries the origin of the user's click, which Core requires.
func (m *Model) loadCLIs(check string) {
	host := m.opts.CLIs
	list := slices.Clone(m.agents())
	if host == nil || len(list) == 0 {
		return
	}
	c := &m.cli
	c.seq++
	mine := c.seq
	c.reading, c.checking = true, check == agents.CheckNow
	c.requested = cliSignature(list)
	if check != agents.CheckCached {
		c.asked = true
	}
	source, parent := m.opts.Source, m.ctx
	type read struct {
		probes map[string]CLIProbe
		answer agents.CLIVersions
		err    error
	}
	m.spawn(func() {
		ctx, cancel := context.WithTimeout(parent, cliReadTimeout)
		defer cancel()
		got := read{probes: host.Probe(ctx, list)}
		if queries := cliQueries(list, got.probes); len(queries) > 0 {
			if check == agents.CheckNow {
				ctx = core.WithOrigin(ctx, core.Origin{Operation: core.NewOperation(), Trigger: cliCheckTrigger})
			}
			got.answer, got.err = source.CLIVersions(ctx, check, queries)
		}
		m.post(func() {
			if c.seq != mine {
				return
			}
			c.reading, c.checking = false, false
			c.probes, c.failure = got.probes, ""
			c.versions, c.updates = map[string]agents.CLIVersion{}, nil
			if got.err != nil {
				m.failed("agents.cliVersions", got.err)
				c.failure = errorCode(got.err)
				return
			}
			for _, version := range got.answer.Agents {
				c.versions[version.Agent] = version
			}
			c.updates = got.answer.Updates
			if check == agents.CheckNow {
				m.toaster.Show(i18n.Shared(m.lang(), "desktop.aiWindow.agents.checked"), "", ui.ToastSuccess)
			}
		})
	})
}

// checkNow asks every agent's plugin for the newest version, for the user's click.
func (m *Model) checkNow() {
	if m.opts.CLIs == nil || m.cli.reading {
		return
	}
	m.record("aiWindow.agents.checkNow")
	m.loadCLIs(agents.CheckNow)
}

// rereadCLIs resolves the CLIs again and reads what Core keeps of their versions, after a command
// changed a CLI. It asks no plugin: Core's answer for the same plugin and tool is still the newest
// version, and only the installed one is new.
func (m *Model) rereadCLIs() { m.loadCLIs(agents.CheckCached) }

// cliInstalled is the version of the agent's CLI the page shows: the one the host read from the CLI
// it found, else the one the plugin reports from the providers read, as long as the host did not find
// the CLI missing.
func (m *Model) cliInstalled(key string) string {
	if probe, ok := m.cli.probe(key); ok && (probe.Version != "" || probe.Missing) {
		return probe.Version
	}
	if owner, ok := m.providers.providersAgent(key); ok && owner.ReadError == "" {
		return owner.CLIVersion
	}
	return ""
}

// cliMissing says the host looked for the agent's CLI and found none.
func (m *Model) cliMissing(key string) bool {
	probe, ok := m.cli.probe(key)
	return ok && probe.Missing
}

// cliUpdateAvailable says Core compared the agent's CLI with the newest version and found it older.
func (m *Model) cliUpdateAvailable(key string) bool {
	return m.cli.versions[key].UpdateAvailable
}

// pendingUpdates are the agents "update all" would update: the ones Core listed that the user has
// not hidden. The button is offered for two or more, since a row's own button updates one.
func (m *Model) pendingUpdates() []agents.CLIUpdate {
	var list []agents.CLIUpdate
	for _, update := range m.cli.updates {
		if m.agentsUI.arranged.hidden[update.Agent] || !m.cliAgentKnown(update.Agent) ||
			slices.ContainsFunc(list, func(have agents.CLIUpdate) bool { return have.Agent == update.Agent }) {
			continue
		}
		list = append(list, update)
	}
	return list
}

func (m *Model) cliAgentKnown(key string) bool {
	_, ok := m.agent(key)
	return ok
}

// openLink opens an https page, a release's notes or the page that explains installing a CLI, in the
// default browser. The page comes from a plugin through Core, which accepts only https addresses
// with a host; the window checks again before it hands one to the system. The system call may wait for
// the browser, so it runs away from the window thread.
func (m *Model) openLink(address string) {
	open := m.opts.OpenURL
	parsed, err := url.Parse(address)
	if open == nil || err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
		return
	}
	m.record("aiWindow.agents.openLink")
	m.spawn(func() {
		err := open(parsed.String())
		m.post(func() {
			if err != nil {
				m.failed("aiWindow.agents.openLink", err)
				m.toaster.Show(i18n.Shared(m.lang(), "desktop.aiWindow.agents.openLinkFailed"), "", ui.ToastError)
			}
		})
	})
}

// updatePhase is how far an update dialog is.
type updatePhase uint8

const (
	// updateConfirm lists what will run and asks the user to confirm.
	updateConfirm updatePhase = iota
	updateRunning
	// updateFinished says every command ran or was skipped; each item holds its own outcome.
	updateFinished
)

// itemState is how one agent's update stands.
type itemState uint8

const (
	itemPending itemState = iota
	itemRunning
	itemDone
	itemFailed
	// itemSkipped is an update the user stopped before it started.
	itemSkipped
)

// updateItem is one agent the dialog updates.
type updateItem struct {
	agent Agent
	// from is the installed version and to the one it updates to, either empty when not known.
	from, to string
	// command is the CLI and arguments as they will run, shown before the user confirms.
	command   string
	arguments []string
	recovery  agents.CLIRecovery
	state     itemState
	err       error
}

// updateDialog is the dialog that confirms, runs and reports the update of one or more CLIs: the
// commands the plugins declare, one after another, each in the background. They run in the host,
// with no terminal and no project, and the dialog shows what they print.
type updateDialog struct {
	open   bool
	phase  updatePhase
	items  []*updateItem
	output *commandinstall.Output
	cancel context.CancelFunc
}

// askUpdate opens the dialog for the agents of keys, listing what will run. Core's list gives the
// versions and the command of an agent that is behind; for another agent, updated by its own button,
// the catalog gives the command and the version is what the host read.
func (m *Model) askUpdate(keys []string) {
	m.askUpdateFor(keys, agents.CLIRecovery{})
}

func (m *Model) askUpdateFor(keys []string, recovery agents.CLIRecovery) {
	if m.opts.CLIs == nil || m.cli.update != nil {
		return
	}
	var items []*updateItem
	for _, key := range keys {
		agent, ok := m.agent(key)
		if !ok || !agent.MayRun || !agent.Updatable || slices.ContainsFunc(items, func(item *updateItem) bool { return item.agent.Key == key }) {
			continue
		}
		item := &updateItem{agent: agent, arguments: slices.Clone(agent.UpdateArguments)}
		probe, _ := m.cli.probe(key)
		item.from = probe.Version
		item.command = commandLine(probe.Path, agent.Tool, item.arguments)
		for _, update := range m.cli.updates {
			if update.Agent == key {
				item.from, item.to, item.arguments = update.From, update.To, slices.Clone(update.Arguments)
				item.command = commandLine(probe.Path, agent.Tool, item.arguments)
			}
		}
		if recovery.Agent == key {
			item.recovery = recovery
			item.from, item.to = recovery.Version, ""
			item.command = commandLine(recovery.Path, agent.Tool, item.arguments)
		}
		items = append(items, item)
	}
	if len(items) == 0 {
		return
	}
	m.cli.update = &updateDialog{open: true, items: items}
}

// commandLine is a command as the dialog shows it: the CLI's path, else its name, then the arguments,
// each quoted when it holds a space or a quote.
func commandLine(path, tool string, arguments []string) string {
	if path == "" {
		path = tool
	}
	parts := make([]string, 0, len(arguments)+1)
	for _, part := range append([]string{path}, arguments...) {
		if part == "" || strings.ContainsAny(part, " \t\"'") {
			part = `"` + strings.ReplaceAll(part, `"`, `\"`) + `"`
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, " ")
}

// runUpdates runs the confirmed commands one after another and then reads the versions again. An
// update that fails does not stop the ones after it: the CLIs are independent, and the dialog shows
// each one's outcome. Closing the dialog while they run stops the running command and skips the rest.
func (m *Model) runUpdates() {
	d := m.cli.update
	host := m.opts.CLIs
	if d == nil || d.phase != updateConfirm || host == nil {
		return
	}
	d.phase = updateRunning
	d.output = commandinstall.NewOutput(m.wake)
	ctx, cancel := context.WithCancel(m.ctx)
	d.cancel = cancel
	action := "aiWindow.agents.update"
	if len(d.items) > 1 {
		action = "aiWindow.agents.updateAll"
	}
	m.record(action)
	ctx = userAction(ctx, "agents.update")
	items, output := slices.Clone(d.items), d.output
	m.spawn(func() {
		defer cancel()
		for _, item := range items {
			if ctx.Err() != nil {
				m.post(func() { item.state = itemSkipped })
				continue
			}
			m.post(func() { item.state = itemRunning })
			output.Add("$ " + item.command)
			err := host.Update(ctx, UpdateRun{Agent: item.agent, Arguments: item.arguments, Recovery: item.recovery}, output.Add)
			// Read now: the context is cancelled once the last command ended, before this is applied.
			stopped := ctx.Err() != nil
			m.post(func() {
				if item.recovery.Agent != "" {
					var failed *UpdateError
					if err == nil || (errors.As(err, &failed) && (failed.Updated || failed.Check == CLISelectionChanged)) {
						if m.opts.clearCLIRecovery != nil {
							m.opts.clearCLIRecovery(item.recovery)
						}
						m.readProviders()
					}
				}
				switch {
				case err == nil:
					item.state = itemDone
				case stopped:
					// The user closed the dialog: the command was stopped, not run to its end.
					item.state = itemSkipped
				default:
					m.failedCode(action, updateFailure(err))
					item.state, item.err = itemFailed, err
				}
			})
		}
		m.post(func() {
			if m.cli.update == d {
				d.phase = updateFinished
			}
			// A CLI that updated has another version, and an agent that did not may have
			// changed too: the versions are resolved and compared again from what Core keeps.
			m.rereadCLIs()
		})
	})
}

// updateFailure is the code a failed update is reported under in the host's log.
func updateFailure(err error) string {
	var failed *UpdateError
	switch {
	case !errors.As(err, &failed):
		return "unknown"
	case failed.Check != "":
		return failed.Check
	case failed.TimedOut:
		return "timeout"
	case failed.Missing:
		return "notFound"
	case failed.Err != nil:
		return "startFailed"
	}
	return "exitFailed"
}

// closeUpdate closes the update dialog. Commands still running stop with it.
func (m *Model) closeUpdate() {
	d := m.cli.update
	if d == nil {
		return
	}
	if d.cancel != nil {
		d.cancel()
	}
	m.cli.update = nil
}

// installPhase is how far an install dialog is.
type installPhase uint8

const (
	// installOffering waits for the host to prepare what the dialog shows.
	installOffering installPhase = iota
	// installConfirm shows the command, the network use and the places to install into.
	installConfirm
	installRunning
	installDone
	installFailed
)

// installDialog is the dialog that installs a missing CLI through one of its plugin's installers:
// what will run and where its commands land, then the installation's output and outcome.
type installDialog struct {
	open      bool
	phase     installPhase
	agent     Agent
	installer string
	offer     *commandinstall.Offer
	// target is the place the user picked; err is why the offer or the installation failed.
	target    string
	directory string
	err       error
	output    *commandinstall.Output
	cancel    context.CancelFunc
}

// askInstall opens the dialog for one installer of the agent of key and has the host prepare it.
func (m *Model) askInstall(key, installer string) {
	agent, ok := m.agent(key)
	if m.opts.CLIs == nil || m.cli.install != nil || !ok || agent.Install == nil || !slices.Contains(agent.Install.Installers, installer) {
		return
	}
	d := &installDialog{open: true, agent: agent, installer: installer}
	m.cli.install = d
	m.loadOffer(d)
}

// loadOffer asks the host what the dialog shows. The host may run the tool's directory probes, so it
// runs away from the window thread.
func (m *Model) loadOffer(d *installDialog) {
	d.phase, d.err, d.offer = installOffering, nil, nil
	host, parent := m.opts.CLIs, m.ctx
	m.spawn(func() {
		ctx, cancel := context.WithTimeout(parent, cliOfferTimeout)
		offer, err := host.Offer(ctx, d.agent.PluginID, d.installer)
		cancel()
		m.post(func() {
			if m.cli.install != d || d.phase != installOffering {
				return
			}
			if err != nil {
				m.failed("aiWindow.agents.installOffer", err)
				d.phase, d.err = installFailed, err
				return
			}
			d.phase, d.offer, d.target = installConfirm, &offer, offer.FirstUsableTarget()
		})
	})
}

// runInstall runs the installer for the target the user picked, then resolves the tools again.
func (m *Model) runInstall() {
	d := m.cli.install
	host := m.opts.CLIs
	if d == nil || d.phase != installConfirm || d.offer == nil || !d.offer.Usable(d.target) || host == nil {
		return
	}
	d.phase, d.err = installRunning, nil
	d.output = commandinstall.NewOutput(m.wake)
	ctx, cancel := context.WithCancel(m.ctx)
	d.cancel = cancel
	m.record("aiWindow.agents.install")
	output, target := d.output, d.target
	m.spawn(func() {
		defer cancel()
		directory, err := host.Install(ctx, d.agent.PluginID, d.installer, target, output.Add, output.SetProgress)
		// Read now: the context is cancelled when this goroutine returns, before the result is applied.
		stopped := ctx.Err() != nil
		m.post(func() {
			if err != nil && !stopped {
				m.failed("aiWindow.agents.install", err)
			}
			if m.cli.install == d {
				d.directory, d.err = directory, err
				d.phase = installDone
				if err != nil {
					d.phase = installFailed
				}
			}
			// What was installed, or half installed, changes what the tools resolve to.
			m.rereadCLIs()
		})
	})
}

// closeInstall closes the install dialog. An installation still running stops with it.
func (m *Model) closeInstall() {
	d := m.cli.install
	if d == nil {
		return
	}
	if d.cancel != nil {
		d.cancel()
	}
	m.cli.install = nil
}
