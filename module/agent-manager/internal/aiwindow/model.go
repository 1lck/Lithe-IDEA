package aiwindow

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/ai"
	"github.com/vivaui/viva/ui"
)

// callTimeout bounds one call to Core; a call that takes longer fails with a timeout the page
// shows like any other failure.
const callTimeout = 30 * time.Second

// Model is the window's state. Everything but the mailbox runs on the window thread: background
// work posts its result, and drain applies it in the window's OnWake.
type Model struct {
	opts WindowOptions

	// The mailbox: results of background work, applied by drain.
	mu      sync.Mutex
	pending []func()
	running sync.WaitGroup
	ctx     context.Context
	stopAll context.CancelFunc
	closed  bool
	// wake asks the window to paint, which drains the mailbox.
	wake func()

	page    Page
	started bool
	// syncing coalesces refresh clicks and shortcuts while the host reads session sources.
	syncing bool

	// cache keeps what the Usage page read; the Controller's outlives the window.
	cache *usageCache

	usage           usageModel
	sessions        sessionsModel
	library         libraryModel
	agentsPage      statsPage
	providers       providersModel
	globalProviders globalProvidersModel
	// agentsUI is how the Agents page is arranged and what is open on it.
	agentsUI agentsUI
	// cli is what the page knows of the agents' CLIs: their versions, updates and installation.
	cli cliModel
	// plans are the plans the Agents page lists under the agents.
	plans plansModel
	// pricing is the currency costs are shown in and the prices the user set for the agents' models.
	pricing pricingModel
	// maskAccounts says an account is shown with only its first and last characters. The switch
	// is on the Providers page; the preference is the window's, kept in layoutFile, and every page
	// that shows an account follows it.
	maskAccounts bool

	// toaster holds the short notes that say a change was written, at the bottom of the window.
	toaster ui.Toaster
}

// newModel returns the model of a window over opts, showing page once it starts.
func newModel(opts WindowOptions, page Page, wake func()) *Model {
	ctx, cancel := context.WithCancel(context.Background())
	m := &Model{opts: opts, ctx: ctx, stopAll: cancel, wake: wake, page: page, cache: &usageCache{}}
	m.usage.init()
	m.library.init()
	m.toaster.Position = ui.ToastBottomCenter
	return m
}

// post hands fn to the window thread.
func (m *Model) post(fn func()) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.pending = append(m.pending, fn)
	m.mu.Unlock()
	if m.wake != nil {
		m.wake()
	}
}

// drain applies what background work posted. It is part of the window's OnWake.
func (m *Model) drain() {
	m.mu.Lock()
	pending := m.pending
	m.pending = nil
	m.mu.Unlock()
	for _, fn := range pending {
		fn()
	}
}

// spawn runs work on its own goroutine.
func (m *Model) spawn(work func()) {
	m.running.Add(1)
	go func() {
		defer m.running.Done()
		work()
	}()
}

// wait blocks until every background task has returned and applies their results, for tests
// and shutdown.
func (m *Model) wait() {
	for {
		m.running.Wait()
		m.mu.Lock()
		quiet := len(m.pending) == 0
		m.mu.Unlock()
		if quiet {
			return
		}
		m.drain()
	}
}

// close stops every task and drops what they would still deliver.
func (m *Model) close() {
	m.stopAll()
	m.globalProviders.clearTransientSecrets()
	m.mu.Lock()
	m.closed = true
	m.pending = nil
	m.mu.Unlock()
}

// start loads the page the window opened on. Calling it again does nothing.
func (m *Model) start() {
	if m.started {
		return
	}
	m.started = true
	m.restoreUsageSnapshot()
	m.restoreUsage(false)
	m.loadPricing()
	m.show(m.page)
}

// show switches to page and loads what it shows the first time it opens.
func (m *Model) show(page Page) {
	if m.page != page {
		m.globalProviders.clearTransientSecrets()
	}
	m.page = page
	if !m.started {
		return
	}
	switch page {
	case PageUsage:
		m.ensureUsage()
	case PageSessions:
		if !m.sessions.loaded && !m.sessions.loading {
			m.reloadSessions()
		}
	case PageLibrary:
		if !m.library.loaded && !m.library.loading {
			m.loadLibrary()
		}
	case PageAgents:
		m.loadAgentsPage(false)
	case PageProviders:
		if !m.globalProviders.loaded && !m.globalProviders.loading {
			m.loadGlobalProviders()
		}
		m.loadProviders(false)
	}
}

// refresh asks the host to sync before reading history. Period changes, automatic
// refreshes and price edits only query Core; they never launch plugin backends.
func (m *Model) refresh() {
	switch m.page {
	case PageUsage, PageSessions:
		if m.opts.SyncRecords == nil {
			m.rereadHistory()
		} else if !m.syncing {
			m.syncing = true
			m.opts.SyncRecords()
		}
	case PageLibrary:
		m.library.sources.stale = true
		m.loadLibrary()
	case PageAgents:
		m.loadAgentsPage(true)
	case PageProviders:
		m.loadGlobalProviders()
		m.loadProviders(true)
	}
}

// written says, in a toast at the bottom of the window, that a change was written. It runs on
// the window thread, where the result of the change is applied.
func (m *Model) written(title string) {
	m.toaster.Show(title, "", ui.ToastSuccess)
}

// rereadHistory refreshes the page without discarding the last successful answer
// when a sync reported no changes or a read failed. A manual refresh must not
// skip records older than the saved watermark.
func (m *Model) rereadHistory() {
	switch m.page {
	case PageUsage:
		m.usage.overview.fromSnapshot, m.usage.requests.fromSnapshot = false, false
		m.loadUsage()
	case PageSessions:
		m.reloadSessions()
	}
}

// recordsChanged keeps the current filters, search and visible results during a reread.
// Imports, native replacements and price edits can all affect calls before a snapshot's
// watermark, so neither an incremental query nor a fresh period cache is sufficient.
func (m *Model) recordsChanged() {
	m.cache.clear()
	u := &m.usage
	u.overview.fromSnapshot, u.requests.fromSnapshot = false, false
	u.overview.stale()
	u.requests.stale()
	u.sessions.stale()
	u.heat.stale()
	u.options.stale()
	m.sessions.stale()
	m.agentsPage.stale()
	m.providers.byProvider.stale()
	m.providers.byModel.stale()
	m.show(m.page)
}

// recordsForgotten drops everything the window holds of the recorded sessions, after Core forgot
// the records of an agent whose consent the user took back, or counts them anew for a gateway the
// user marked or unmarked: the cached and shown answers of the
// Usage page, and the lists of the Sessions page. A read still running read them before they went,
// so its answer is dropped too. The shown page reads again from what is left.
func (m *Model) recordsForgotten() {
	m.cache.clear()
	m.clearUsageSnapshotAsync()
	u := &m.usage
	u.overview.overviewContent, u.sessions.usageSessionsContent, u.requests.requestsContent =
		overviewContent{}, usageSessionsContent{}, requestsContent{}
	u.overview.version++
	u.overview.forget()
	u.sessions.forget()
	u.requests.forget()
	u.heat.forget()
	u.heat.days = nil
	u.heat.version++
	// The open request, the page and the session it was narrowed to are of the forgotten records, and
	// so are the names the filter's menus offer.
	u.requests.detail, u.requests.offset, u.requests.session = nil, 0, nil
	u.options.models, u.options.providers, u.options.purposes = nil, nil, nil
	u.options.forget()

	s := &m.sessions
	s.open, s.detail = nil, nil
	s.list = agents.SessionList{}
	s.setFolders(nil)
	s.counts, s.usage, s.usageRequested, s.found = nil, nil, nil, nil
	s.query, s.typed, s.searched = "", "", ""
	// Each of the reads that fill the page counts its own: counting on drops theirs.
	s.countsSeq++
	s.usageSeq++
	s.delay++
	s.search.forget()
	s.forget()
	// The Agents and Providers pages sum the same records.
	m.agentsPage.forgetStats()
	m.providers.forgetStats()
	m.show(m.page)
}

// load runs fetch in the background and hands its answer to apply on the window thread, unless
// another load counted by seq started since: the newer answer wins. operation names the call in
// the log when it fails.
func load[T any](m *Model, seq *int, operation string, fetch func(context.Context) (T, error), apply func(T, error)) {
	*seq++
	mine := *seq
	parent := m.ctx
	m.spawn(func() {
		ctx, cancel := context.WithTimeout(parent, callTimeout)
		value, err := fetch(ctx)
		cancel()
		m.post(func() {
			if *seq != mine {
				return
			}
			if err != nil {
				m.failed(operation, err)
			}
			apply(value, err)
		})
	})
}

// failed reports a failed call to the host's log by its code alone.
func (m *Model) failed(operation string, err error) {
	if m.opts.Failed != nil && !errors.Is(err, context.Canceled) {
		m.opts.Failed(operation, errorCode(err))
	}
}

// failedCode reports a failure that came as a code in an answer of Core's, not as an error: the
// write of an agent's instruction file that a saved library asked for and that failed.
func (m *Model) failedCode(operation, code string) {
	if m.opts.Failed != nil {
		m.opts.Failed(operation, code)
	}
}

// copy puts text on the clipboard; a failure goes to the host's log by its code.
func (m *Model) copy(text string) {
	if m.opts.Clipboard == nil {
		return
	}
	if err := m.opts.Clipboard(text); err != nil {
		m.failed("aiWindow.clipboard", err)
	}
}

// record reports what the user changed to the host's log by a fixed action id that names the
// page, the category and the change. Which agents and how many entries Core records itself,
// in its agent.library facts; a command, a path or a text never leaves the window.
func (m *Model) record(action string) {
	if m.opts.Record != nil {
		m.opts.Record(action)
	}
}

// lang is the interface language now.
func (m *Model) lang() i18n.Language {
	if m.opts.Language != nil {
		return m.opts.Language()
	}
	return i18n.English
}

// now is the time now, which tests fix.
func (m *Model) now() time.Time {
	if m.opts.Now != nil {
		return m.opts.Now()
	}
	return time.Now()
}

// agents are the agents of the catalog now.
func (m *Model) agents() []Agent {
	if m.opts.Agents != nil {
		return m.opts.Agents()
	}
	return nil
}

// agent is the catalog's agent of key, and whether there is one.
func (m *Model) agent(key string) (Agent, bool) {
	for _, agent := range m.agents() {
		if agent.Key == key {
			return agent, true
		}
	}
	return Agent{}, false
}

// agentName is the name of the agent of key: the catalog's, else the one Core answered with the
// library or the providers, else its ID.
func (m *Model) agentName(key string) string {
	if agent, ok := m.agent(key); ok && agent.Name != "" {
		return agent.Name
	}
	if agent, ok := m.library.libraryAgent(key); ok && agent.DisplayName != "" {
		return agent.DisplayName
	}
	if agent, ok := m.providers.providersAgent(key); ok && agent.DisplayName != "" {
		return agent.DisplayName
	}
	if _, id, ok := strings.Cut(key, "/"); ok {
		return id
	}
	return key
}

// userAction is ctx for the requests of a change the user made, operation the change: Core
// changes the library, an agent's files or its providers only for a request of the user's own
// action (origin.source=user) and refuses any other with agentLibrary.userActionRequired, and it
// records the requests of one action under one operation. Every change the window makes starts
// from the user's click or confirmation; the window's reads stay without an origin.
func userAction(ctx context.Context, operation string) context.Context {
	return coreapi.WithOrigin(ctx, coreapi.Origin{Operation: coreapi.NewOperation(), Trigger: "aiWindow." + operation})
}

// refusalCode is the shape of a refusal code in an error's details: a command family and a code,
// both camel case. Details of any other shape are diagnostics, which never reach the window.
var refusalCode = regexp.MustCompile(`^[a-z][A-Za-z]*\.[a-z][A-Za-z]*$`)

// errorCode is the stable code of a failure: Core's refusal code (agentLibrary.fileChanged,
// agentProviders.overridden, …), which Core puts in the details of its error, else Core's category,
// "timeout" for a call that ran out of time, or "unknown".
func errorCode(err error) string {
	var coreErr *coreapi.Error
	var refused ai.Refusal
	switch {
	case errors.As(err, &refused):
		return string(refused)
	case errors.As(err, &coreErr):
		if refusalCode.MatchString(coreErr.Details) {
			return coreErr.Details
		}
		return string(coreErr.Code)
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, errExportChanged):
		return "changed"
	}
	return "unknown"
}
