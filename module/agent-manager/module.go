package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/1lck/Lithe-IDEA/desktop/internal/loginenv"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/aiwindow"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/library"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/live"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/records"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/versions"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
	"github.com/vivaui/viva/remote"
)

const (
	// adapterPoint is the extension point agent plugins connect to Lithe Agent Manager with; what
	// they say on its channels is in protocol/README.md.
	adapterPoint = "lithe.agentAdapter"
	// configureTimeout bounds asking for the agent plugins and reading what they declare,
	// syncTimeout one reading of the agents' new session files.
	configureTimeout = 30 * time.Second
	syncTimeout      = 2 * time.Minute
)

// module is the running plugin: the agent code, and the windows over it.
type module struct {
	backend *lithe.Backend
	guest   *remote.Guest
	client  *core.Client
	kernel  *agents.Client
	// adapters are the plugins themselves, for the agent code to call, and channels leads to them.
	adapters *adapter.Plugins
	channels *adapter.Channels
	// running are the conversations.
	running      *live.Runtime
	providerKeys *credentials.ProviderKeyStore
	settings     preferences
	streams      generationStreams
	libraryReady bool // guarded by configuring
	// state is the plugin's own directory, home the user's.
	state, home string
	// mcp answers MCP clients, nil while that is off; serving guards it.
	mcp     *mcpSessionServer
	serving sync.Mutex

	// configuring is held while the agents are configured; configured says they were.
	configuring sync.Mutex
	configured  bool
	// plugins are the agents as last configured, never nil.
	plugins atomic.Pointer[pluginSet]
	// window is the AI management window opened last, nil before the first.
	window atomic.Pointer[aiwindow.Controller]
	// syncs wakes work, once for any number of requests.
	syncs chan struct{}
	// placing guards withPlaces.
	placing sync.Mutex
	// grammars color code; the first use parses them.
	grammars func() *syntax.Registry

	// workspaces are the workspaces whose conversations were shown, by Lithe's ID of each, working
	// counts what goes on for them in the background, and sizes are the sizes the user dragged.
	// theme is the one Lithe told last. They belong to the windows' thread.
	workspaces map[string]*workspace
	working    int
	sizes      map[string]float32
	theme      theme
	// run tells the editor tabs of this process apart from those of an earlier one.
	run string
}

// pluginSet is what one configuration found.
type pluginSet struct {
	managed map[string]*cliContract
	catalog []agents.CatalogAgent
	shown   []aiwindow.Agent
	// icons are the agents' own, by agent key.
	icons map[string]*agentIcon
}

func newModule(backend *lithe.Backend, guest *remote.Guest, state string) (*module, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	settings, err := loadSettings(state)
	if err != nil {
		return nil, err
	}
	channels := adapter.NewChannels(func(plugin string) (adapter.Channel, error) {
		return backend.Handle().Host().Channels().Open(plugin, adapterPoint)
	})
	client := core.NewClient()
	m := &module{
		backend: backend, guest: guest, client: client, channels: channels, adapters: adapter.New(channels.Call), providerKeys: newProviderKeys(state, settings),
		state: state, home: home, syncs: make(chan struct{}, 1),
		grammars: sync.OnceValue(syntax.NewRegistry), workspaces: map[string]*workspace{}, sizes: map[string]float32{},
		run: strconv.FormatInt(time.Now().UnixNano(), 36),
	}
	m.running = live.New(client, m.adapters, channels, m.failed)
	kept := library.New(m.running, m.adapters, m.failed)
	recorded := records.New(kept, m.adapters, m.failed)
	m.running.Items, m.running.KeepRateLimits = kept.ComposerItems, recorded.KeepRateLimits
	m.kernel = agents.NewClient(versions.New(recorded, m.adapters))
	m.settings.current.Store(settings)
	m.plugins.Store(&pluginSet{})
	return m, nil
}

// failed records that something the user may miss did not work, by its name and the error's code
// alone: a message can name a file or a server.
func (m *module) failed(operation string, err error) {
	if err != nil && !errors.Is(err, context.Canceled) {
		m.failedWith(operation, failureCode(err))
	}
}

func (m *module) failedWith(operation, code string) {
	// The log takes one registered operation and one code. It refuses a code that is too long,
	// and then the operation alone says what failed.
	log := m.backend.Handle().Diagnostics()
	if log.Degraded(openFunction, operation+":"+code) != nil {
		_ = log.Degraded(openFunction, operation)
	}
}

func failureCode(err error) string {
	var coreErr *coreapi.Error
	var refused *lithe.SdkError
	var failure *adapter.Failure
	switch {
	case errors.As(err, &coreErr):
		return string(coreErr.Code)
	case errors.As(err, &refused):
		return refused.Code()
	case errors.As(err, &failure):
		return failure.Code
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	}
	return "unknown"
}

// peersChanged takes over the agent plugins that were installed, updated or removed.
func (m *module) peersChanged(point string) error {
	if point != adapterPoint {
		return nil
	}
	if err := m.configure(true); err != nil {
		return err
	}
	if window := m.window.Load(); window != nil {
		window.Invalidate()
	}
	m.catalogChanged()
	m.sync()
	return nil
}

// configure tells the agent code which agent plugins there are; none has to run for it. The first
// window does it for the first time, and a change of the plugins only again.
func (m *module) configure(again bool) error {
	m.configuring.Lock()
	defer m.configuring.Unlock()
	if m.configured != again {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), configureTimeout)
	defer cancel()
	peers, err := m.backend.Handle().Host().Channels().Peers(adapterPoint)
	if err != nil {
		return err
	}
	managed := map[string]*cliContract{}
	var plugins []agents.ConfiguredPlugin
	icons := map[string]*agentIcon{}
	for _, peer := range peers {
		plugin, err := readAdapter(peer)
		m.failed("agent_plugin", err)
		if plugin.configured.Manifest == nil {
			continue
		}
		if plugin.cli != nil {
			managed[peer.PluginID] = plugin.cli
		}
		plugins = append(plugins, plugin.configured)
		for key, icon := range plugin.icons {
			icons[key] = icon
		}
	}
	configured, err := m.kernel.Configure(ctx, plugins)
	if err != nil {
		return err
	}
	for _, rejected := range configured.Rejected {
		m.failedWith("agent_plugin", rejected.Code)
	}
	if err := m.adapters.Configure(plugins, configured.Agents); err != nil {
		return err
	}
	m.running.AgentsChanged()
	set := &pluginSet{catalog: configured.Agents, icons: icons, managed: managed}
	for _, agent := range configured.Agents {
		set.shown = append(set.shown, shownAgent(agent, icons[agent.Key()]))
	}
	m.plugins.Store(set)
	m.configured = true

	m.failed("records_configure", m.configureRecords(ctx, pathEnvironment(configured.Agents)))
	m.failed("library_configure", m.configureLibrary(ctx, configured.Agents))
	return nil
}

func (m *module) configureLibrary(ctx context.Context, catalog []agents.CatalogAgent) error {
	return m.kernel.ConfigureLibrary(ctx, agents.LibraryConfig{
		Directory: filepath.Join(m.state, "agent-library"), UserHome: m.home, Environment: pathEnvironment(catalog),
	})
}

// configureRecords opens the cache of the recorded sessions, with the prices of the models.
func (m *module) configureRecords(ctx context.Context, environment map[string]string) error {
	config := agents.RecordsConfig{
		CacheDirectory: filepath.Join(m.state, "agent-sessions"), DataDirectory: filepath.Join(m.state, "agent-usage"),
		UserHome: m.home, Environment: environment,
	}
	if err := os.MkdirAll(config.CacheDirectory, 0o700); err != nil {
		return err
	}
	prices, stale, err := agents.EnsurePricesFile(config.CacheDirectory, time.Now())
	m.failed("agent_prices", err)
	config.PricesFile = prices
	if _, err := m.kernel.ConfigureRecords(ctx, config); err != nil {
		return err
	}
	if stale {
		go func() { m.failed("agent_prices", m.refreshPrices(config)) }()
	}
	return nil
}

// refreshPrices downloads the prices of today, at most once a day.
func (m *module) refreshPrices(config agents.RecordsConfig) error {
	ctx, cancel := context.WithTimeout(context.Background(), configureTimeout)
	defer cancel()
	prices, updated, err := agents.RefreshPricesFile(ctx, config.CacheDirectory, nil, time.Now())
	if err != nil || !updated {
		return err
	}
	config.PricesFile = prices
	_, err = m.kernel.ConfigureRecords(ctx, config)
	return err
}

// pathEnvironment is the values of the variables the agents' directories name, from the login
// shell first.
func pathEnvironment(catalog []agents.CatalogAgent) map[string]string {
	login, environment := loginenv.Environment(), map[string]string{}
	for _, agent := range catalog {
		for _, name := range agent.SessionRootVariables {
			value := login[name]
			if value == "" {
				value = os.Getenv(name)
			}
			if value != "" {
				environment[name] = value
			}
		}
	}
	return environment
}

// sync has the agents' new session files read soon.
func (m *module) sync() {
	select {
	case m.syncs <- struct{}{}:
	default:
	}
}

// work reads the agents' new session files whenever sync asks, one reading at a time. A request
// during one is met by another after it.
func (m *module) work() {
	for range m.syncs {
		changed, err := m.syncRecords()
		m.failed("records_sync", err)
		m.guest.Post(func() {
			management{m: m}.RecordsSynced(true, changed, err)
			m.settle() // the window may have closed meanwhile
		})
	}
}

func (m *module) syncRecords() (changed bool, failure error) {
	ctx, cancel := context.WithTimeout(context.Background(), syncTimeout)
	defer cancel()
	for _, agent := range m.plugins.Load().catalog {
		if !agent.ReadsSessions || !agent.MayReadSessions || !m.showing() {
			continue
		}
		report, err := m.kernel.Sync(ctx, agent.PluginID, agent.AgentID)
		changed = changed || report.FilesRead > 0 || report.FilesRemoved > 0
		failure = errors.Join(failure, err)
	}
	return changed, failure
}

// showing says whether the AI management window is open.
func (m *module) showing() bool {
	window := m.window.Load()
	return window != nil && window.IsOpen()
}
