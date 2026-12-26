package aiwindow

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/1lck/Lithe-IDEA/desktop/internal/windowplace"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// agentsHost is what the main window was asked for, by the commands the Agents page calls on it.
type agentsHost struct {
	mu          sync.Mutex
	terminals   []string
	revealed    []string
	opened      []string
	marketplace int
	// revealErr is what the file manager answers, openErr what the browser does.
	revealErr, openErr error
	// cli is the host's CLI commands; options makes the default one when a test gave none.
	cli *fakeCLIs
	// checkOff turns the check of the newest versions on opening off, as the setting does.
	checkOff bool
}

// options give opts the commands the main window has, recording what they are asked.
func (h *agentsHost) options(opts *WindowOptions) {
	opts.OpenTerminal = func(agent string) {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.terminals = append(h.terminals, agent)
	}
	if h.cli == nil {
		h.cli = newFakeCLIs()
	}
	opts.CLIs = h.cli
	opts.CheckLatest = func() bool { return !h.checkOff }
	opts.OpenURL = func(address string) error {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.opened = append(h.opened, address)
		return h.openErr
	}
	opts.OpenMarketplace = func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.marketplace++
	}
	opts.Reveal = func(path string) error {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.revealed = append(h.revealed, path)
		return h.revealErr
	}
}

// openAgentsWindow builds the production window over the synthetic data as openScenario does, with
// the host's commands given and the catalog of list, nil for the synthetic one.
func openAgentsWindow(t *testing.T, language i18n.Language, dark bool, host *agentsHost, list func() []Agent) (*window, *hostLog) {
	t.Helper()
	log := &hostLog{}
	opts := testOptions(newFakeSource(), log)
	opts.Language = func() i18n.Language { return language }
	opts.Dark = func() bool { return dark }
	if host != nil {
		host.options(&opts)
	}
	if list != nil {
		opts.Agents = list
	}
	w := &window{ctrl: NewController(opts)}
	w.model = newModel(opts, PageAgents, func() { w.inv.Invalidate() })
	t.Cleanup(func() {
		w.model.close()
		w.model.running.Wait()
	})
	return w, log
}

// agentsDriver paints the Agents page of such a window in a headless driver and settles it.
func agentsDriver(t *testing.T, host *agentsHost) (*window, *app.Driver, *hostLog) {
	t.Helper()
	w, log := openAgentsWindow(t, i18n.English, false, host, nil)
	driver, err := app.NewDriver(w.config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	settle(t, w.model)
	paint(t, driver)
	return w, driver, log
}

// hitNamed is the topmost control of the last frame with the given accessible name.
func hitNamed(t *testing.T, driver *app.Driver, name string) gfx.Hit {
	t.Helper()
	var found *gfx.Hit
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == name {
			found = &hit
		}
	}
	if found == nil {
		t.Fatalf("no control named %q in the frame", name)
	}
	return *found
}

func hasHit(driver *app.Driver, name string) bool {
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == name {
			return true
		}
	}
	return false
}

// clickNamed clicks the middle of the element named name and paints the window again.
func clickNamed(t *testing.T, driver *app.Driver, name string) {
	t.Helper()
	hit := hitNamed(t, driver, name)
	if err := driver.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
}

// clickTopmost clicks the control named name that is highest in the last frame, the first row's.
func clickTopmost(t *testing.T, driver *app.Driver, name string) {
	t.Helper()
	var top *gfx.Hit
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == name && (top == nil || hit.Bounds.Y < top.Bounds.Y) {
			h := hit
			top = &h
		}
	}
	if top == nil {
		t.Fatalf("no control named %q in the frame", name)
	}
	if err := driver.Click(top.Bounds.X+top.Bounds.Width/2, top.Bounds.Y+top.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
}

func agentsText(key string) string { return i18n.Shared(i18n.English, "desktop.aiWindow.agents."+key) }

// The fields of a row follow what the plugin reported: the model is typed when the plugin declares
// the change; the provider and the profile are menus when there is something to choose among; a
// value with nothing to change is plain text; and a field with no value and no change is left out.
func TestFieldsFollowWhatThePluginReported(t *testing.T) {
	view := testProviders()
	alpha, beta := view.Agents[0], view.Agents[1]

	got := agentFieldSpecs(alpha)
	if len(got) != 3 || got[0].op != agents.ProviderOpSetModel || got[0].kind != fieldText || got[0].value != "test-model-large" {
		t.Fatalf("alpha's fields = %+v, want a typed model first", got)
	}
	if got[1].op != agents.ProviderOpSetCurrent || got[1].kind != fieldMenu || len(got[1].choices) != 4 || got[1].chosen != "test-provider" || got[1].value != "Test Provider" {
		t.Fatalf("alpha's provider field = %+v, want a menu of four with Test Provider chosen", got[1])
	}
	if got[2].op != agents.ProviderOpSetProfile || got[2].kind != fieldMenu || len(got[2].choices) != 2 || got[2].chosen != "fast" {
		t.Fatalf("alpha's profile field = %+v, want a menu of two with fast chosen", got[2])
	}

	// Beta's model is set by an environment variable, so a change of its file would not reach the
	// CLI; it has no profile and cannot change one.
	got = agentFieldSpecs(beta)
	if len(got) != 2 {
		t.Fatalf("beta's fields = %+v, want the model and the provider", got)
	}
	if got[0].kind != fieldFixed || !got[0].overridden || got[0].value != "test-model-small" {
		t.Fatalf("beta's model = %+v, want a fixed value marked as overridden", got[0])
	}
	if got[1].kind != fieldMenu || len(got[1].choices) != 2 || !got[1].choices[1].savedOnly {
		t.Fatalf("beta's provider = %+v, want a menu whose second choice is kept only by Lithe", got[1])
	}

	// Nothing to choose among: a menu has no control, but the value it has is shown.
	lone := alpha
	lone.Providers = nil
	lone.Profiles = nil
	lone.Profile = nil
	got = agentFieldSpecs(lone)
	if len(got) != 2 || got[1].op != agents.ProviderOpSetCurrent || got[1].kind != fieldFixed || len(got[1].choices) != 0 {
		t.Fatalf("with nothing to choose among: %+v, want the provider as fixed text and no profile", got)
	}
	// Nothing set and nothing to set leaves the field out.
	bare := alpha
	bare.Model, bare.Provider, bare.Providers, bare.Profile, bare.Profiles = nil, nil, nil, nil, nil
	bare.Operations = []string{agents.ProviderOpAdd}
	if got = agentFieldSpecs(bare); len(got) != 0 {
		t.Fatalf("an agent that sets nothing and has no value shows %+v", got)
	}
	// The plugin does not declare the change of the model: its value is text, not a control.
	fixed := alpha
	fixed.Operations = []string{agents.ProviderOpSetCurrent}
	if got = agentFieldSpecs(fixed); got[0].op != agents.ProviderOpSetModel || got[0].kind != fieldFixed {
		t.Fatalf("a model the plugin cannot set is %+v, want fixed", got[0])
	}
	// An agent whose configuration is not granted or could not be read has no fields.
	denied := alpha
	denied.MayConfigure = false
	unread := alpha
	unread.ReadError = "agentProviders.readFailed"
	if len(agentFieldSpecs(denied)) != 0 || len(agentFieldSpecs(unread)) != 0 {
		t.Fatal("an agent with no readable configuration shows fields")
	}
}

// A change of a field is the Providers page's: the same checks, the same call to Core, and the item
// marked busy under the name the page's own changes run under.
func TestFieldChangesGoThroughTheProvidersPageChange(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageAgents)

	if problem := m.setAgentValue(alphaKey, agents.ProviderOpSetModel, "test-model-small"); problem != "" {
		t.Fatalf("a model Core takes was refused: %s", problem)
	}
	if !m.providers.busy(fieldKey(alphaKey, agents.ProviderOpSetModel)) {
		t.Fatal("the model is not marked busy while its change runs")
	}
	if problem := m.setAgentValue(alphaKey, agents.ProviderOpSetCurrent, "spare"); problem != "" {
		t.Fatalf("a provider was refused: %s", problem)
	}
	if problem := m.setAgentValue(alphaKey, agents.ProviderOpSetProfile, "review"); problem != "" {
		t.Fatalf("a profile was refused: %s", problem)
	}
	settle(t, m)
	source.mu.Lock()
	changes := slices.Clone(source.providerChanges)
	reads := source.providerReads
	source.mu.Unlock()
	// The changes run side by side, so they may arrive in any order.
	slices.SortFunc(changes, func(a, b appliedProviderChange) int { return strings.Compare(a.change.Op, b.change.Op) })
	want := []appliedProviderChange{
		{alphaKey, agents.ProviderChange{Op: agents.ProviderOpSetModel, Model: "test-model-small"}},
		{alphaKey, agents.ProviderChange{Op: agents.ProviderOpSetProfile, Name: "review"}},
		{alphaKey, agents.ProviderChange{Op: agents.ProviderOpSetCurrent, ID: "spare"}},
	}
	if !reflect.DeepEqual(changes, want) {
		t.Fatalf("Core was sent %+v, want %+v", changes, want)
	}
	if reads < 2 {
		t.Fatalf("the providers were read %d times, want a read after the changes", reads)
	}
	if m.providers.busy(fieldKey(alphaKey, agents.ProviderOpSetModel)) || len(log.failures) != 0 {
		t.Fatalf("busy %v, failures %v after the changes ended", m.providers.busy(fieldKey(alphaKey, agents.ProviderOpSetModel)), log.failures)
	}
	for _, op := range []string{agents.ProviderOpSetModel, agents.ProviderOpSetCurrent, agents.ProviderOpSetProfile} {
		if !slices.Contains(log.actions, "aiWindow.providers."+op) {
			t.Fatalf("recorded %v, want the Providers page's action id for %s", log.actions, op)
		}
	}

	// A name Core would refuse stays in the window and says why; nothing is sent.
	source.mu.Lock()
	before := len(source.providerChanges)
	source.mu.Unlock()
	if problem := m.setAgentValue(alphaKey, agents.ProviderOpSetModel, "  "); problem != "desktop.aiWindow.providers.problem.model" {
		t.Fatalf("an empty model gave problem %q", problem)
	}
	if problem := m.setAgentValue(alphaKey, agents.ProviderOpSetCurrent, "bad id"); problem != "desktop.aiWindow.providers.problem.choose" {
		t.Fatalf("a provider ID with a space gave problem %q", problem)
	}
	source.mu.Lock()
	after := len(source.providerChanges)
	source.mu.Unlock()
	if after != before {
		t.Fatalf("%d changes were sent for names Core refuses", after-before)
	}
	if m.providers.pick.agent != "" || m.providers.pick.op != "" {
		t.Fatal("the Providers page's dialog state was left behind")
	}
}

// A refused change shows its code over the page, as one made on the Providers page does.
func TestFieldChangeRefusedByCoreShowsItsCode(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageAgents)
	source.mu.Lock()
	source.fail["ApplyProviders"] = errors.New("refused")
	source.mu.Unlock()
	m.setAgentValue(alphaKey, agents.ProviderOpSetModel, "test-model-small")
	settle(t, m)
	if m.providers.notice == "" || len(log.failures) != 1 {
		t.Fatalf("notice %q, failures %v: the refusal is not shown and logged", m.providers.notice, log.failures)
	}
}

// What the row and its menu offer is decided from what the host gave the window and what Core
// read: a command the host has no part in is left out, and one the user has not allowed yet is
// dimmed.
func TestMenuAvailabilityFollowsTheHostAndTheAgent(t *testing.T) {
	source := newFakeSource()
	bare, _ := startedModel(t, source, PageAgents)
	// The fixture records reveals; this host has no file manager.
	bare.opts.Reveal = nil
	alpha := testAgents()[0]
	got := bare.agentActions(alpha)
	if got.terminal != actionAbsent || got.update != actionAbsent {
		t.Fatalf("with no host commands: terminal %v, update %v, want both absent", got.terminal, got.update)
	}
	if got.reveal != actionAbsent {
		t.Fatalf("reveal %v with no file manager, want it left out", got.reveal)
	}
	if got.up || !got.down {
		t.Fatalf("the first agent can move up %v, down %v", got.up, got.down)
	}

	host := &agentsHost{}
	log := &hostLog{}
	opts := testOptions(newFakeSource(), log)
	host.options(&opts)
	m := newModel(opts, PageAgents, nil)
	t.Cleanup(func() {
		m.close()
		m.running.Wait()
	})
	m.start()
	settle(t, m)
	alpha, beta := testAgents()[0], testAgents()[1]
	if got = m.agentActions(alpha); got.terminal != actionEnabled || got.update != actionEnabled {
		t.Fatalf("alpha: terminal %v, update %v, want both enabled", got.terminal, got.update)
	}
	if got.reveal != actionEnabled || got.configFile != testHome+"/.alpha/config.toml" {
		t.Fatalf("reveal %v of %q, want the file the plugin declared, which exists", got.reveal, got.configFile)
	}
	// Beta has a terminal form but is not allowed to run, and declares no update.
	if got = m.agentActions(beta); got.terminal != actionDisabled || got.update != actionAbsent {
		t.Fatalf("beta: terminal %v, update %v, want the terminal dimmed and no update", got.terminal, got.update)
	}
	if got.up != true || got.down {
		t.Fatalf("the last agent can move up %v, down %v", got.up, got.down)
	}

	// With the first agent hidden, the only one left has nothing to move past.
	m.hideAgents([]string{alphaKey}, true)
	if got = m.agentActions(beta); got.up || got.down {
		t.Fatalf("the only shown agent can move up %v, down %v", got.up, got.down)
	}

	// Core's file does not exist yet: the instruction file stands in unless it is absent too.
	src := newFakeSource()
	src.providers.Agents[0].Files[0].Exists = false
	o := testOptions(src, &hostLog{})
	host.options(&o)
	n := newModel(o, PageAgents, nil)
	t.Cleanup(func() {
		n.close()
		n.running.Wait()
	})
	n.start()
	settle(t, n)
	if got = n.agentActions(alpha); got.configFile != testHome+"/.alpha/AGENTS.md" {
		t.Fatalf("with the declared file missing, the file to show is %q, want the instruction file", got.configFile)
	}
	src.mu.Lock()
	src.library.Agents[0].Instructions.State = "absent"
	src.mu.Unlock()
	n.loadLibrary()
	settle(t, n)
	if got = n.agentActions(alpha); got.reveal != actionAbsent || got.configFile != "" {
		t.Fatalf("with nothing that exists to show: reveal %v of %q, want it left out", got.reveal, got.configFile)
	}
	// Without a way to show files the item is left out whatever Core says.
	o.Reveal = nil
	plain := newModel(o, PageAgents, nil)
	t.Cleanup(func() {
		plain.close()
		plain.running.Wait()
	})
	plain.start()
	settle(t, plain)
	if got = plain.agentActions(alpha); got.reveal != actionAbsent {
		t.Fatalf("reveal %v with no file manager", got.reveal)
	}
}

// Hiding, showing and moving are the window's own: they change the arrangement and send nothing to
// Core, and the arrangement is what the layout keeps and the next window restores.
func TestArrangementIsKeptInTheLayoutAndTouchesNothingElse(t *testing.T) {
	source := newFakeSource()
	dir := t.TempDir()
	opts := testOptions(source, &hostLog{})
	opts.Store = store.At(dir)
	m := newModel(opts, PageAgents, nil)
	t.Cleanup(func() {
		m.close()
		m.running.Wait()
	})
	m.restoreLayout(m.loadLayout())
	m.start()
	settle(t, m)
	if layout := m.keptLayout(windowplace.Placement{}); layout.AgentOrder != nil || layout.AgentsHidden != nil {
		t.Fatalf("an untouched window keeps %v and %v", layout.AgentOrder, layout.AgentsHidden)
	}

	m.moveAgent(betaKey, -1)
	m.hideAgents([]string{alphaKey}, true)
	shown, hidden := m.arrangedAgents()
	if !slices.Equal(agentKeys(shown), []string{betaKey}) || !slices.Equal(agentKeys(hidden), []string{alphaKey}) {
		t.Fatalf("shown %v, hidden %v", agentKeys(shown), agentKeys(hidden))
	}
	source.mu.Lock()
	writes := len(source.saves) + len(source.changes) + len(source.providerChanges) + len(source.restores)
	source.mu.Unlock()
	if writes != 0 {
		t.Fatalf("arranging the agents wrote %d times to Core", writes)
	}

	layout := m.keptLayout(windowplace.Placement{})
	m.saveLayout(layout)
	next := newModel(opts, PageAgents, nil)
	t.Cleanup(func() {
		next.close()
		next.running.Wait()
	})
	next.restoreLayout(next.loadLayout())
	shown, hidden = next.arrangedAgents()
	if !slices.Equal(agentKeys(shown), []string{betaKey}) || !slices.Equal(agentKeys(hidden), []string{alphaKey}) {
		t.Fatalf("the next window restored shown %v, hidden %v", agentKeys(shown), agentKeys(hidden))
	}
	if !slices.Equal(next.agentsUI.arranged.order, []string{betaKey, alphaKey}) {
		t.Fatalf("the next window restored the order %v", next.agentsUI.arranged.order)
	}
}

// The mode that hides several agents at once ticks, hides and shows the ticked ones together, and
// leaving it forgets what was ticked.
func TestManagingHidesAndShowsTickedAgentsTogether(t *testing.T) {
	m, _ := startedModel(t, newFakeSource(), PageAgents)
	m.manageAgents(true)
	m.tickAll(true)
	if got := m.tickedAgents(); !slices.Equal(got, []string{alphaKey, betaKey}) {
		t.Fatalf("ticked %v after Select all", got)
	}
	m.tickAgent(betaKey, false)
	m.hideAgents(m.tickedAgents(), true)
	if _, hidden := m.arrangedAgents(); !slices.Equal(agentKeys(hidden), []string{alphaKey}) {
		t.Fatalf("hidden %v, want alpha only", agentKeys(hidden))
	}
	if len(m.agentsUI.selected) != 0 {
		t.Fatalf("%v is still ticked after it was hidden", m.agentsUI.selected)
	}
	m.tickAgent(alphaKey, true)
	m.hideAgents(m.tickedAgents(), false)
	if _, hidden := m.arrangedAgents(); len(hidden) != 0 {
		t.Fatalf("hidden %v after showing them", agentKeys(hidden))
	}
	m.tickAgent(betaKey, true)
	m.manageAgents(false)
	if m.agentsUI.managing || len(m.agentsUI.selected) != 0 {
		t.Fatal("leaving the mode kept what was ticked")
	}
}

// A click on a row opens its details and another closes them; hiding the agent closes them with
// the row.
func TestClickingARowOpensItsDetails(t *testing.T) {
	_, driver, _ := agentsDriver(t, &agentsHost{})
	name := "Details of Alpha Agent"
	if paints(driver, agentsText("detail.id")) {
		t.Fatal("the details are open before a click")
	}
	clickNamed(t, driver, name)
	if !paints(driver, agentsText("detail.id")) || !paints(driver, alphaKey) {
		t.Fatal("a click on the row did not open its details")
	}
	if !paints(driver, "Config files") || !paints(driver, "~/.alpha/config.toml") {
		t.Fatal("the details do not list the agent's configuration file")
	}
	clickNamed(t, driver, name)
	if paints(driver, agentsText("detail.id")) {
		t.Fatal("a second click left the details open")
	}
}

// A right click opens the row's menu: its items follow the agent, and each does what it says.
func TestRowMenuMovesHidesAndOpensWhatTheHostCan(t *testing.T) {
	host := &agentsHost{}
	w, driver, _ := agentsDriver(t, host)
	m := w.model
	rightClick := func(name string) {
		t.Helper()
		hit := hitNamed(t, driver, name)
		if err := driver.ClickButton(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2, gfx.PointerButtonSecondary); err != nil {
			t.Fatal(err)
		}
		paint(t, driver)
	}
	rightClick("Details of Alpha Agent")
	for _, item := range []string{"menu.moveUp", "menu.moveDown", "menu.terminal", "menu.reveal", "menu.hide"} {
		if !hasHit(driver, agentsText(item)) {
			t.Fatalf("the menu has no %q item", agentsText(item))
		}
	}
	if !hitNamed(t, driver, agentsText("menu.moveUp")).Disabled {
		t.Fatal("the first agent can move up")
	}
	clickNamed(t, driver, agentsText("menu.terminal"))
	if !slices.Equal(host.terminals, []string{alphaKey}) {
		t.Fatalf("the host was asked to open %v in a terminal", host.terminals)
	}

	rightClick("Details of Alpha Agent")
	clickNamed(t, driver, agentsText("menu.reveal"))
	settle(t, m)
	host.mu.Lock()
	revealed := slices.Clone(host.revealed)
	host.mu.Unlock()
	if !slices.Equal(revealed, []string{testHome + "/.alpha/config.toml"}) {
		t.Fatalf("the file manager was asked to show %v", revealed)
	}

	rightClick("Details of Alpha Agent")
	clickNamed(t, driver, agentsText("menu.moveDown"))
	if got := agentKeys(m.agentsUI.arranged.arranged(m.agents())); !slices.Equal(got, []string{betaKey, alphaKey}) {
		t.Fatalf("the order after moving Alpha down: %v", got)
	}
	paint(t, driver)

	rightClick("Details of Alpha Agent")
	clickNamed(t, driver, agentsText("menu.hide"))
	if shown, hidden := m.arrangedAgents(); !slices.Equal(agentKeys(shown), []string{betaKey}) || !slices.Equal(agentKeys(hidden), []string{alphaKey}) {
		t.Fatalf("shown %v, hidden %v after hiding Alpha", agentKeys(shown), agentKeys(hidden))
	}
	if !paints(driver, agentsText("hiddenCountOne")) {
		t.Fatal("the page does not say one agent is hidden")
	}
}

// A file manager that fails is logged by its code and said in a toast; nothing else changes.
func TestRevealFailureIsLoggedAndToasted(t *testing.T) {
	host := &agentsHost{revealErr: errors.New("no file manager")}
	w, _, log := agentsDriver(t, host)
	w.model.revealAgentFile(testHome + "/.alpha/config.toml")
	settle(t, w.model)
	if w.model.toaster.Len() != 1 || len(log.failures) != 1 || log.failures[0][0] != "aiWindow.agents.reveal" {
		t.Fatalf("toasts %d, failures %v", w.model.toaster.Len(), log.failures)
	}
}

// With no agent the page is a guide: agents come from plugins, and a button opens the marketplace
// when the host has one.
func TestEmptyAgentsPageGuidesToTheMarketplace(t *testing.T) {
	host := &agentsHost{}
	w, log := openAgentsWindow(t, i18n.English, false, host, func() []Agent { return nil })
	driver, err := app.NewDriver(w.config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	settle(t, w.model)
	paint(t, driver)
	if !paints(driver, "Agents come from plugins") {
		t.Fatal("the empty page does not say where agents come from")
	}
	clickNamed(t, driver, i18n.Shared(i18n.English, "desktop.agents.openMarketplace"))
	if host.marketplace != 1 || len(log.failures) != 0 {
		t.Fatalf("the marketplace was opened %d times, failures %v", host.marketplace, log.failures)
	}

	// A host with no marketplace leaves the button out.
	bare, _ := openAgentsWindow(t, i18n.English, false, nil, func() []Agent { return nil })
	plain, err := app.NewDriver(bare.config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(plain.Close)
	settle(t, bare.model)
	paint(t, plain)
	if hasHit(plain, i18n.Shared(i18n.English, "desktop.agents.openMarketplace")) {
		t.Fatal("the marketplace button shows with nothing behind it")
	}
}

// The model is typed in the row: Enter sets it through the Providers page's change, and the typed
// text is replaced by what the plugin reports next.
func TestTypingTheModelAndPressingEnterSetsIt(t *testing.T) {
	w, driver, _ := agentsDriver(t, &agentsHost{})
	m := w.model
	field := m.agentsUI.field(alphaKey, agents.ProviderOpSetModel)
	if field.text != "test-model-large" {
		t.Fatalf("the model field holds %q, want the model the CLI uses", field.text)
	}
	hit := hitNamed(t, driver, i18n.Shared(i18n.English, "desktop.aiWindow.providers.model"))
	if err := driver.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	field.text = "test-model-next"
	paint(t, driver)
	if !hasHit(driver, i18n.Shared(i18n.English, "desktop.aiWindow.agents.field.apply")) {
		t.Fatal("a model that differs from the one in use has no button that applies it")
	}
	if err := driver.KeyDown(gfx.KeyEnter, ""); err != nil {
		t.Fatal(err)
	}
	if err := driver.KeyUp(gfx.KeyEnter, ""); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	source := m.opts.Source.(*fakeSource)
	settle(t, m)
	source.mu.Lock()
	changes := slices.Clone(source.providerChanges)
	source.mu.Unlock()
	if len(changes) != 1 || changes[0].change.Op != agents.ProviderOpSetModel || changes[0].change.Model != "test-model-next" {
		t.Fatalf("Core was sent %+v, want one setModel to test-model-next", changes)
	}
}

// Every state of the Agents page paints in both appearances and both languages without the paint
// stopping at an attribute an element does not support (run with -tags dev, as scripts/desktop/check.sh
// does), and without a call to Core failing.
func TestAgentsPagePaintsInEveryState(t *testing.T) {
	states := []struct {
		id    string
		agent func() []Agent
		setUp func(m *Model)
	}{
		{id: "rows"},
		{id: "details", setUp: func(m *Model) { m.toggleAgentDetail(alphaKey) }},
		{id: "details-of-an-agent-with-an-overridden-model", setUp: func(m *Model) { m.toggleAgentDetail(betaKey) }},
		{id: "provider-menu", setUp: func(m *Model) { m.agentsUI.picking = fieldKey(alphaKey, agents.ProviderOpSetCurrent) }},
		{id: "model-refused", setUp: func(m *Model) {
			m.agentsUI.field(alphaKey, agents.ProviderOpSetModel).problem = "desktop.aiWindow.providers.problem.model"
		}},
		{id: "managing", setUp: func(m *Model) {
			m.hideAgents([]string{betaKey}, true)
			m.manageAgents(true)
			m.tickAll(true)
		}},
		{id: "one-hidden", setUp: func(m *Model) { m.hideAgents([]string{betaKey}, true) }},
		{id: "hidden-unrolled", setUp: func(m *Model) {
			m.hideAgents([]string{betaKey}, true)
			m.agentsUI.unrolled = true
		}},
		{id: "all-hidden", setUp: func(m *Model) { m.hideAgents([]string{alphaKey, betaKey}, true) }},
		{id: "backup", setUp: withBackups},
		{id: "details-with-backup", setUp: func(m *Model) {
			withBackups(m)
			m.toggleAgentDetail(alphaKey)
		}},
		{id: "many", agent: moreAgents, setUp: withMoreAgents},
		{id: "many-with-details-and-fold", agent: moreAgents, setUp: func(m *Model) {
			withMoreAgents(m)
			m.hideAgents([]string{deltaKey}, true)
			m.toggleAgentDetail(gammaKey)
		}},
		{id: "many-managing", agent: moreAgents, setUp: func(m *Model) {
			withMoreAgents(m)
			m.hideAgents([]string{deltaKey}, true)
			m.manageAgents(true)
			m.tickAgent(gammaKey, true)
		}},
		{id: "no-agents", agent: func() []Agent { return nil }},
	}
	for _, language := range []i18n.Language{i18n.English, i18n.Chinese} {
		for _, dark := range []bool{false, true} {
			for _, state := range states {
				name := state.id + "-" + language.Code()
				if dark {
					name += "-dark"
				}
				t.Run(name, func(t *testing.T) {
					w, log := openAgentsWindow(t, language, dark, &agentsHost{}, state.agent)
					driver, err := app.NewDriver(w.config(), nil)
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(driver.Close)
					settle(t, w.model)
					if state.setUp != nil {
						state.setUp(w.model)
						settle(t, w.model)
					}
					paint(t, driver)
					if len(log.failures) != 0 {
						t.Fatalf("calls failed: %v", log.failures)
					}
				})
			}
		}
	}
}

// deltaKey is a fourth agent of the synthetic plugin; with Gamma (gammaKey) a list has more than
// two rows.
const deltaKey = testPlugin + "/delta"

// moreAgents are the synthetic catalog and two agents after it.
func moreAgents() []Agent {
	return append(testAgents(),
		Agent{Key: gammaKey, PluginID: testPlugin, AgentID: "gamma", Name: "Gamma Agent", Tool: "gamma", Forms: []string{"conversation"}, MayRun: true},
		Agent{Key: deltaKey, PluginID: testPlugin, AgentID: "delta", Name: "Delta Agent", Tool: "delta", Forms: []string{"terminal"}, MayRun: true, MayReadSessions: true},
	)
}

// withMoreAgents has Core report the configuration of moreAgents' two added agents: Gamma's model and
// provider can be changed, Delta's CLI only reports its version and its model.
func withMoreAgents(m *Model) {
	source := m.opts.Source.(*fakeSource)
	user := &agents.ValueSource{Layer: agents.LayerUser, File: "config", Path: testHome + "/.gamma/config.toml"}
	source.mu.Lock()
	source.providers.Agents = append(source.providers.Agents,
		agents.ProvidersAgent{
			Agent: gammaKey, PluginID: testPlugin, AgentID: "gamma", DisplayName: "Gamma Agent", MayConfigure: true,
			Operations: []string{agents.ProviderOpSetModel, agents.ProviderOpSetCurrent},
			ListKeptBy: agents.ListKeptByCLI,
			Files:      []agents.ProviderFile{{ID: "config", Path: testHome + "/.gamma/config.toml", Exists: true}},
			CLIVersion: "0.9.2",
			Model:      &agents.CurrentModel{ID: "test-model-mini", Source: user},
			Provider:   &agents.CurrentProvider{ID: "gateway", Name: "Gateway", Source: user},
			Providers: []agents.ModelProvider{
				{ID: "gateway", Name: "Gateway", BaseURL: "https://gateway.example.test/v1", Origin: agents.OriginConfiguration, Source: user},
				{ID: "relay", Name: "Relay", BaseURL: "https://relay.example.test", Origin: agents.OriginConfiguration, Source: user},
			},
		},
		agents.ProvidersAgent{
			Agent: deltaKey, PluginID: testPlugin, AgentID: "delta", DisplayName: "Delta Agent", MayConfigure: true,
			Operations: []string{agents.ProviderOpSetModel},
			ListKeptBy: agents.ListKeptByCLI,
			CLIVersion: "2.1.0",
			Model:      &agents.CurrentModel{ID: "test-model-large", Source: &agents.ValueSource{Layer: agents.LayerDefault}},
		},
	)
	source.mu.Unlock()
	m.refresh()
}

// moreAgentsDriver paints the Agents page of a window over moreAgents in a headless driver.
func moreAgentsDriver(t *testing.T, setUp func(m *Model)) (*window, *app.Driver) {
	t.Helper()
	w, _ := openAgentsWindow(t, i18n.English, false, &agentsHost{}, moreAgents)
	driver, err := app.NewDriver(w.config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	settle(t, w.model)
	withMoreAgents(w.model)
	settle(t, w.model)
	if setUp != nil {
		setUp(w.model)
		settle(t, w.model)
	}
	paint(t, driver)
	return w, driver
}

// A row is about two lines high and the fields of every row start at the same place, whatever the
// text beside them is, however many fields the agent has.
func TestRowsAreNarrowAndTheirFieldsLineUp(t *testing.T) {
	_, driver := moreAgentsDriver(t, nil)
	names := []string{"Alpha Agent", "Beta Agent", "Gamma Agent", "Delta Agent"}
	var tops []float32
	for _, name := range names {
		hit := hitNamed(t, driver, "Details of "+name)
		if hit.Bounds.Height > 60 {
			t.Fatalf("the row of %s is %.0f points high, want about two lines (at most 60)", name, hit.Bounds.Height)
		}
		tops = append(tops, hit.Bounds.Y)
	}
	for i := 1; i < len(tops); i++ {
		if tops[i]-tops[i-1] > 70 || tops[i] <= tops[i-1] {
			t.Fatalf("rows start at %v: not stacked closely, one under the other", tops)
		}
	}
	var models []float32
	var providers []float32
	for _, hit := range driver.Snapshot().Hits {
		switch hit.Label {
		case "Model":
			models = append(models, hit.Bounds.X)
		case "Provider":
			providers = append(providers, hit.Bounds.X)
		}
	}
	if len(models) < 3 || len(providers) < 2 {
		t.Fatalf("%d model fields and %d provider fields, want at least 3 and 2", len(models), len(providers))
	}
	for _, x := range models[1:] {
		if x != models[0] {
			t.Fatalf("model fields start at %v: the rows' fields are not in line", models)
		}
	}
	for _, x := range providers[1:] {
		if x != providers[0] {
			t.Fatalf("provider fields start at %v: the rows' fields are not in line", providers)
		}
	}
}

// Under the name a row says whether the agent may run and the one fact worth a glance; the tags, the
// plugin, the library and the requests are in the details only.
func TestRowHoldsOnlyTheSummaryAndTheDetailsHoldTheRest(t *testing.T) {
	_, driver, _ := agentsDriver(t, &agentsHost{})
	if !paints(driver, agentsText("mayRun")+" · CLI 1.4.0") {
		t.Fatal("Alpha's row does not say it may run, with its CLI version")
	}
	// Beta is not allowed to run and its plugin reports no version: nothing follows.
	if !paints(driver, agentsText("mayNotRun")) || paints(driver, agentsText("mayNotRun")+" ·") {
		t.Fatal("Beta's row does not say it may not run, alone")
	}
	inDetails := []string{agentsText("readsSessions"), agentsText("form.terminal"), testPlugin, "MCP servers 1", "~/.alpha/AGENTS.md", "15 requests"}
	for _, text := range inDetails {
		if paints(driver, text) {
			t.Fatalf("a row paints %q, which belongs to the details", text)
		}
	}
	clickTopmost(t, driver, agentsText("details"))
	for _, text := range inDetails {
		if !paints(driver, text) {
			t.Fatalf("the details do not paint %q", text)
		}
	}
}

// The Details button at the row's end opens the details as a click on the row does, and the line that
// restores the configuration Lithe changed is in the details, not in the row.
func TestDetailsButtonOpensTheDetailsWithTheBackupLine(t *testing.T) {
	w, driver, _ := agentsDriver(t, &agentsHost{})
	withBackups(w.model)
	settle(t, w.model)
	paint(t, driver)
	restore := i18n.Shared(i18n.English, "desktop.aiWindow.providers.restore")
	if paints(driver, restore) {
		t.Fatal("a row offers to restore the configuration; that belongs to the details")
	}
	clickTopmost(t, driver, agentsText("details"))
	if !paints(driver, agentsText("detail.id")) || !paints(driver, restore) {
		t.Fatal("the Details button did not open the details with the restore line")
	}
	clickTopmost(t, driver, agentsText("details"))
	if paints(driver, agentsText("detail.id")) {
		t.Fatal("a second click on the button left the details open")
	}
}

// The line at the card's foot folds the hidden agents: it counts them, a click unrolls them, and
// each has a button that shows it again; the button beside it starts the mode.
func TestCardFootFoldsTheHiddenAgents(t *testing.T) {
	w, driver := moreAgentsDriver(t, func(m *Model) { m.hideAgents([]string{deltaKey, betaKey}, true) })
	fold := "2 hidden agents"
	if !hasHit(driver, fold) || !hasHit(driver, agentsText("manage")) {
		t.Fatalf("the foot has no fold of the hidden agents, or no button for the mode")
	}
	if paints(driver, "Delta Agent") {
		t.Fatal("a hidden agent shows in the list")
	}
	clickNamed(t, driver, fold)
	if !paints(driver, "Delta Agent") || !paints(driver, "Beta Agent") {
		t.Fatal("unrolling the fold did not list the hidden agents")
	}
	clickNamed(t, driver, agentsText("manageShow"))
	paint(t, driver)
	if w.model.agentsUI.arranged.hidden[deltaKey] && w.model.agentsUI.arranged.hidden[betaKey] {
		t.Fatal("a Show button left both agents hidden")
	}
}

// The mode that hides several agents at once also orders them: each row has a button that moves it up
// and one that moves it down among the shown agents.
func TestManageModeOrdersTheAgents(t *testing.T) {
	w, driver := moreAgentsDriver(t, func(m *Model) { m.manageAgents(true) })
	if !hasHit(driver, agentsText("menu.moveUp")) || !hasHit(driver, agentsText("menu.moveDown")) {
		t.Fatal("the mode has no buttons to move an agent")
	}
	moves := 0
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == agentsText("menu.moveDown") {
			moves++
		}
	}
	if moves != 4 {
		t.Fatalf("%d move-down buttons, want one per agent", moves)
	}
	// The topmost move-down button is Alpha's, the first agent: the second agent takes its place.
	clickTopmost(t, driver, agentsText("menu.moveDown"))
	shown, _ := w.model.arrangedAgents()
	if got := agentKeys(shown); got[0] != betaKey || got[1] != alphaKey {
		t.Fatalf("after moving the first agent down: %v", got)
	}
}

func TestAgentManageRowCheckboxHitStaysInsideBounds(t *testing.T) {
	_, driver := moreAgentsDriver(t, func(m *Model) { m.manageAgents(true) })
	alpha := hitNamed(t, driver, i18n.SharedFormat(i18n.English, "desktop.aiWindow.agents.select", map[string]string{"name": "Alpha Agent"}))
	beta := hitNamed(t, driver, i18n.SharedFormat(i18n.English, "desktop.aiWindow.agents.select", map[string]string{"name": "Beta Agent"}))
	var up gfx.Hit
	foundUp := false
	for _, h := range driver.Snapshot().Hits {
		if h.Label == agentsText("menu.moveUp") && (!foundUp || h.Bounds.Y < up.Bounds.Y) {
			up, foundUp = h, true
		}
	}
	if !foundUp {
		t.Fatal("moveUp button missing")
	}
	if alpha.Bounds.Height > agentManageRowHeight+0.5 {
		t.Fatalf("agent manage checkbox height exceeded %d: %+v", agentManageRowHeight, alpha.Bounds)
	}
	if alpha.Bounds.Y+alpha.Bounds.Height > beta.Bounds.Y {
		t.Fatalf("adjacent agent manage checkboxes overlapped: %+v vs %+v", alpha.Bounds, beta.Bounds)
	}
	if alpha.Bounds.X+alpha.Bounds.Width > up.Bounds.X {
		t.Fatalf("agent manage checkbox %+v overlapped moveUp button %+v", alpha.Bounds, up.Bounds)
	}
}
