package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"alma-herdr/core"
	"alma-herdr/hc"
	"alma-herdr/limit"
	"alma-herdr/prompt"
	"alma-herdr/pty"
	"alma-herdr/repo"
	"alma-herdr/transcript"
)

var reTagLine = regexp.MustCompile(`^</?[A-Za-z][\w-]*(\s[^<>]*)?>$`)

var (
	// ErrSessionNotFound is returned when an operation targets an unknown session ID.
	ErrSessionNotFound = errors.New("runtime: session not found")
	// ErrNoDriver is returned when an interactive PTY action is called on a
	// transcript-only session that has no attached PTY driver.
	ErrNoDriver = errors.New("runtime: session has no live PTY driver")
)

type sessionState struct {
	session      core.Session
	reader       *transcript.Reader
	readMu       *sync.Mutex // serializes reader, which is not safe for concurrent use
	loaded       bool        // items were read from reader at least once
	named        time.Time   // LastActive when nameUntitled read the transcript
	blank        bool        // and found nothing in it
	items        []core.ChatItem
	itemIndex    map[string]int // ChatItem.ID -> index in items
	hasOlder     bool
	driver       pty.Driver
	lastPlain    string
	lastANSI     string
	lastPrompt   *core.PendingPrompt
	lastStatus   core.StatusLine
	lastSugg     string
	lastTermCopy core.TerminalSnapshot

	turns     transcript.Turns
	said      *core.UsageLimit // the limit the transcript ends at
	resume    resumeState
	history   historyEntry
	live      liveState
	startedAt time.Time // when the conversation began; zero when not known
}

// LiveBackend implements core.Backend by combining 5-agent transcript discovery
// & incremental tailing, terminal prompt/status/suggestion parsing, safe
// confirm-before-send, and local PTY lifecycle management.
type LiveBackend struct {
	cfg    Config
	ptyMgr *pty.Manager
	held   *hc.Client

	mu         stateLock
	workspaces map[string]core.Workspace
	colors     core.TerminalColors
	sessions   map[string]*sessionState
	byPath     map[string]string // transcript path -> session ID
	subs       map[uint64]func(core.SnapshotEvent)

	nextSubID  atomic.Uint64
	nextSessID atomic.Uint64

	loopMu     sync.Mutex
	loopCancel context.CancelFunc
	loopWG     sync.WaitGroup
	closed     bool

	now          func() time.Time
	madeAt       time.Time
	resumesAt    time.Time // the change of the folder refreshResumes saw last; guarded by scanMu
	manualResume bool      // conversations do not go on by themselves

	repos    *repo.Repos
	listedAt atomic.Int64  // when the list was last asked for, in Unix nanoseconds
	listed   chan struct{} // it was, after a while

	scanMu   sync.Mutex // one disk scan at a time
	lastScan time.Time

	lists listCache
}

// stateLock counts the times the state may have changed, so that a list made
// from it can be used again until then.
type stateLock struct {
	sync.RWMutex
	changes uint64 // guarded by the lock itself
}

func (l *stateLock) Unlock() {
	l.changes++
	l.RWMutex.Unlock()
}

// listCache holds the sorted lists. The interface asks for them several times
// a frame, and there can be hundreds of sessions.
type listCache struct {
	mu         sync.Mutex
	sessions   madeList[core.Session]
	archived   madeList[core.Session]
	workspaces madeList[core.Workspace]
}

// madeList is a list and the change count it was made at.
type madeList[T any] struct {
	items   []T
	changes uint64
	made    bool
}

// get returns the list, making it again when the state changed since.
func (l *madeList[T]) get(b *LiveBackend, make func() []T) []T {
	b.lists.mu.Lock()
	defer b.lists.mu.Unlock()
	b.mu.RLock()
	defer b.mu.RUnlock()
	if !l.made || l.changes != b.mu.changes {
		l.items, l.changes, l.made = make(), b.mu.changes, true
	}
	return l.items
}

var _ core.Backend = (*LiveBackend)(nil)

// New constructs a LiveBackend. Call Start(ctx) or DiscoverNow() to populate
// discovered local sessions.
func New(cfg Config) *LiveBackend {
	var held *hc.Client
	if cfg.Core != nil {
		held = hc.New(cfg.Core)
	}
	return &LiveBackend{
		held:       held,
		cfg:        cfg.withDefaults(),
		ptyMgr:     pty.NewManager(),
		workspaces: make(map[string]core.Workspace),
		sessions:   make(map[string]*sessionState),
		byPath:     make(map[string]string),
		subs:       make(map[uint64]func(core.SnapshotEvent)),
		now:        time.Now,
		madeAt:     time.Now(),
		repos:      repo.New(),
		listed:     make(chan struct{}, 1),
	}
}

// Start runs initial session discovery and, if Config.PollInterval > 0, starts
// the background polling loop until ctx is cancelled or Close is called.
func (b *LiveBackend) Start(ctx context.Context) error {
	if err := b.DiscoverNow(); err != nil {
		return err
	}
	if b.cfg.PollInterval <= 0 {
		return nil
	}
	b.loopMu.Lock()
	defer b.loopMu.Unlock()
	if b.closed || b.loopCancel != nil {
		return nil
	}
	loopCtx, cancel := context.WithCancel(ctx)
	b.loopCancel = cancel
	b.loopWG.Add(3)
	go b.pollLoop(loopCtx)
	go b.scanLoop(loopCtx)
	go b.markLoop(loopCtx)
	return nil
}

func (b *LiveBackend) pollLoop(ctx context.Context) {
	defer b.loopWG.Done()
	ticker := time.NewTicker(b.cfg.PollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			b.PollOnce()
		}
	}
}

// Close stops the background poll loop and cleanly closes all attached PTY drivers.
func (b *LiveBackend) Close() error {
	b.loopMu.Lock()
	b.closed = true
	cancel := b.loopCancel
	b.loopCancel = nil
	b.loopMu.Unlock()

	if cancel != nil {
		cancel()
	}
	// Close the CLIs first: a message on its way into one stops at a closed PTY.
	err := b.ptyMgr.CloseAll()
	b.loopWG.Wait()
	if b.held != nil {
		b.held.Close()
	}
	return errors.Join(err, b.ptyMgr.CloseAll())
}

// DiscoverNow scans disk for local sessions across all 5 supported agents
// (claude, codex, agy, pi, omp) and merges new ones into the workspace and
// session tables. After the first scan it only opens transcripts written since.
func (b *LiveBackend) DiscoverNow() error {
	b.scanMu.Lock()
	defer b.scanMu.Unlock()

	var records []hc.Record
	if b.held != nil {
		var err error
		records, err = b.held.List(context.Background(), map[string]string{"app": owner})
		if b.lastScan.IsZero() {
			if err != nil {
				return err
			}
			b.restoreHeld(context.Background(), records)
			b.mu.Lock()
			for _, r := range records {
				if st := b.sessions["hc:"+r.Address]; st != nil {
					_ = b.syncHistory(st, terminalIdentity(r))
				}
			}
			b.mu.Unlock()
		}
	}
	opts := b.cfg.DiscoverOptions
	opts.Limit = b.cfg.DiscoveryLimit
	started := time.Now()
	if !b.lastScan.IsZero() {
		opts.Since = b.lastScan.Add(-scanOverlap)
	}
	found, err := b.cfg.Registry.DiscoverAll(opts)
	if err != nil {
		return err
	}
	b.lastScan = started
	if len(found) > b.cfg.DiscoveryLimit {
		found = found[:b.cfg.DiscoveryLimit]
	}

	changed := false
	opened := b.openDiscovered(found)
	for i, ds := range found {
		if ds.Path == "" {
			continue
		}
		b.mu.Lock()
		id, known := b.byPath[ds.Path]
		if known {
			if st := b.sessions[id]; st != nil && !st.loaded && ds.UpdatedAt.After(st.session.LastActive) {
				st.session.LastActive = ds.UpdatedAt
				changed = true
			}
		}
		b.mu.Unlock()
		if known {
			continue
		}
		switch b.claimTranscript(ds) {
		case claimBound:
			b.mu.Lock()
			if st := b.sessions[b.byPath[ds.Path]]; st != nil {
				_ = b.syncHistory(st, "")
			}
			b.mu.Unlock()
			changed = true
			continue
		case claimWait:
			continue
		}
		if opened[i].err != nil {
			continue
		}
		b.addDiscovered(ds, opened[i])
		changed = true
	}
	if len(records) > 0 {
		b.syncHeld(context.Background(), records)
	}
	if b.refreshExternal() {
		changed = true
	}
	if b.refreshResumes() {
		changed = true
	}
	if changed {
		b.emit(core.SnapshotEvent{Kind: "sessions"})
	}
	return nil
}

// openWorkers is how many transcripts are opened at once. Opening is mostly
// reading, and a first scan has hundreds of them to do.
const openWorkers = 4

// openedTranscript is what the start and the end of a transcript say about it.
type openedTranscript struct {
	reader   *transcript.Reader
	settings core.AgentSettings
	queued   []core.QueuedMessage
	err      error
}

// openDiscovered opens the transcripts that are not known yet. The result is in
// the order of found.
func (b *LiveBackend) openDiscovered(found []transcript.DiscoveredSession) []openedTranscript {
	out := make([]openedTranscript, len(found))
	next := make(chan int)
	var workers sync.WaitGroup
	for range min(openWorkers, len(found)) {
		workers.Go(func() {
			for i := range next {
				out[i] = b.openTranscript(found[i])
			}
		})
	}
	for i, ds := range found {
		b.mu.RLock()
		_, known := b.byPath[ds.Path]
		b.mu.RUnlock()
		if !known && ds.Path != "" {
			next <- i
		}
	}
	close(next)
	workers.Wait()
	return out
}

func (b *LiveBackend) openTranscript(ds transcript.DiscoveredSession) (o openedTranscript) {
	if o.reader, o.err = b.cfg.Registry.Open(ds.Agent, ds.Path); o.err != nil {
		return o
	}
	if o.settings, o.err = o.reader.Brief(); o.err != nil {
		return o
	}
	o.queued, _ = o.reader.PendingQueue()
	return o
}

// addDiscovered lists a transcript as a session.
func (b *LiveBackend) addDiscovered(ds transcript.DiscoveredSession, o openedTranscript) {
	settings := o.settings
	cwd := ds.Cwd
	if cwd == "" {
		cwd = settings.Cwd
	}
	wsID := b.ensureWorkspace(cwd, settings.GitBranch)

	id := ds.SessionID
	if id == "" {
		id = fmt.Sprintf("%s-%d", ds.Agent, b.nextSessID.Add(1))
	} else {
		id = string(ds.Agent) + ":" + id
	}
	title := settings.Title
	if title == "" {
		title = strings.TrimSpace(ds.Title)
	}
	lastActive := ds.UpdatedAt
	if lastActive.IsZero() {
		lastActive = time.Now()
	}

	// The messages are read when the session is first looked at: parsing the end
	// of every transcript up front takes seconds.
	st := newSessionState(core.Session{
		ID:             id,
		WorkspaceID:    wsID,
		Title:          title,
		Agent:          ds.Agent,
		Status:         core.StatusIdle,
		Cwd:            cwd,
		GitBranch:      settings.GitBranch,
		TranscriptPath: ds.Path,
		SessionID:      ds.SessionID,
		PermissionMode: settings.PermissionMode,
		Settings:       settings,
		LastActive:     lastActive,
		Queued:         o.queued,
	}, o.reader, nil)
	st.startedAt = ds.StartedAt

	b.mu.Lock()
	defer b.mu.Unlock()
	if _, dup := b.byPath[ds.Path]; dup {
		return
	}
	if _, clash := b.sessions[id]; clash {
		id = fmt.Sprintf("%s-%d", id, b.nextSessID.Add(1))
		st.session.ID = id
	}
	_ = b.syncHistory(st, "")
	b.sessions[id] = st
	b.byPath[ds.Path] = id
}

// titleOf names a conversation by its latest message, or, when a long turn fills
// the whole page, by how it all began.
func titleOf(reader *transcript.Reader, page *transcript.Page) string {
	title := latestUserTitle(page.Items)
	if title == "" && page.HasMore {
		if head, err := reader.ReadHead(20); err == nil {
			title = latestUserTitle(head)
		}
	}
	return title
}

// load reads the end of the session's transcript, once.
func (b *LiveBackend) load(id string) {
	b.mu.RLock()
	st, ok := b.sessions[id]
	if !ok || st.loaded || st.reader == nil {
		b.mu.RUnlock()
		return
	}
	reader, readMu := st.reader, st.readMu
	b.mu.RUnlock()

	readMu.Lock()
	defer readMu.Unlock()
	b.mu.RLock()
	done := st.loaded || st.reader != reader
	b.mu.RUnlock()
	if done {
		return
	}
	page, err := reader.ReadInitial(b.cfg.InitialPageLimit)
	if err != nil {
		return
	}
	settings, sErr := reader.Settings()
	turnTitle := titleOf(reader, page)
	said := reader.UsageLimit()

	b.mu.Lock()
	defer b.mu.Unlock()
	st.loaded = true
	st.setSaid(said, b.now())
	st.setItems(page.Items, page.HasMore)
	if sErr == nil {
		mergeSettings(&st.session, settings)
		st.showChoice()
	}
	st.dropEchoes(page.Items)
	st.session.TurnTitle = turnTitle
	if todos, ok := core.ExtractTodosFromItems(page.Items); ok {
		st.session.Todos = todos
	}
}

// AttachSession registers an explicit session with an optional live/mock PTY
// driver and optional transcript file path. Useful both for attaching external
// panes and for headless end-to-end integration tests.
func (b *LiveBackend) AttachSession(sess core.Session, driver pty.Driver, transcriptPath string) (core.Session, error) {
	if !sess.Agent.Valid() {
		return core.Session{}, fmt.Errorf("runtime: invalid agent %q", sess.Agent)
	}
	if sess.ID == "" {
		sess.ID = fmt.Sprintf("%s-%d", sess.Agent, b.nextSessID.Add(1))
	}
	if transcriptPath == "" {
		transcriptPath = sess.TranscriptPath
	} else {
		sess.TranscriptPath = transcriptPath
	}

	var reader *transcript.Reader
	var initItems []core.ChatItem
	var hasOlder bool
	if transcriptPath != "" {
		var err error
		reader, err = b.cfg.Registry.Open(sess.Agent, transcriptPath)
		if err != nil {
			return core.Session{}, err
		}
		if page, err := reader.ReadInitial(b.cfg.InitialPageLimit); err == nil {
			initItems = page.Items
			hasOlder = page.HasMore
		}
		if settings, err := reader.Settings(); err == nil {
			mergeSettings(&sess, settings)
		}
		if q, err := reader.PendingQueue(); err == nil && len(q) > 0 {
			sess.Queued = q
		}
		if todos, ok := core.ExtractTodosFromItems(initItems); ok {
			sess.Todos = todos
		}
		if sess.TurnTitle == "" {
			sess.TurnTitle = latestUserTitle(initItems)
		}
	}

	if sess.WorkspaceID == "" {
		sess.WorkspaceID = b.ensureWorkspace(sess.Cwd, sess.EffectiveGitBranch())
	} else {
		b.ensureWorkspaceWithID(sess.WorkspaceID, sess.Cwd, sess.EffectiveGitBranch())
	}
	if sess.Title == "" {
		if sess.TurnTitle != "" {
			sess.Title = sess.TurnTitle
		} else {
			sess.Title = sess.Agent.DisplayName()
		}
	}
	if !sess.Status.Valid() {
		sess.Status = core.StatusIdle
	}
	if sess.LastActive.IsZero() {
		sess.LastActive = time.Now()
	}

	sess.Attached = driver != nil
	st := newSessionState(sess, reader, driver)
	st.setItems(initItems, hasOlder)
	st.loaded = true
	if reader != nil {
		st.setSaid(reader.UsageLimit(), b.now())
	}

	b.mu.Lock()
	_ = b.syncHistory(st, "")
	b.sessions[sess.ID] = st
	if transcriptPath != "" {
		b.byPath[transcriptPath] = sess.ID
	}
	b.mu.Unlock()

	if driver != nil {
		b.ptyMgr.Register(sess.ID, driver)
		b.pollSession(sess.ID)
	}
	b.emit(core.SnapshotEvent{SessionID: sess.ID, Kind: "sessions"})

	out, _ := b.Session(sess.ID)
	return out, nil
}

// PollOnce polls every registered session once: tails appended transcript lines
// and scrapes attached PTY screens for prompts, working status, and idle
// suggestions, emitting SnapshotEvents for anything that changed.
func (b *LiveBackend) PollOnce() {
	b.mu.RLock()
	ids := make([]string, 0, len(b.sessions))
	for id := range b.sessions {
		ids = append(ids, id)
	}
	b.mu.RUnlock()

	for _, id := range ids {
		b.pollSession(id)
	}
}

func (b *LiveBackend) pollSession(id string) {
	b.mu.RLock()
	st, ok := b.sessions[id]
	b.mu.RUnlock()
	if !ok {
		return
	}
	// The poll loop and a call that wants fresh state can meet here.
	st.live.pollMu.Lock()
	events := append(b.pollTranscript(id), b.pollScreen(id)...)
	st.live.pollMu.Unlock()

	for _, ev := range events {
		b.emit(ev)
	}
	b.resumeDue(id)
	b.deliver(id)
}

// pollTranscript binds the transcript of a CLI that was started under a known
// ID, and reads what was appended to a transcript that is being looked at.
func (b *LiveBackend) pollTranscript(id string) []core.SnapshotEvent {
	b.mu.RLock()
	st, ok := b.sessions[id]
	if !ok {
		b.mu.RUnlock()
		return nil
	}
	reader, readMu, loaded, attached := st.reader, st.readMu, st.loaded, st.driver != nil
	agent, sessionID, cwd := st.session.Agent, st.session.SessionID, st.session.Cwd
	b.mu.RUnlock()

	if reader == nil {
		if sessionID == "" {
			return nil
		}
		path := b.cfg.Registry.FindTranscript(agent, sessionID, cwd, b.cfg.DiscoverOptions)
		if path == "" || !b.bindTranscript(id, sessionID, path) {
			return nil
		}
		b.mu.Lock()
		_ = b.syncHistory(st, "")
		b.mu.Unlock()
		b.load(id)
		return []core.SnapshotEvent{{SessionID: id, Kind: "chat"}, {SessionID: id, Kind: "sessions"}}
	}
	if !loaded {
		if attached {
			b.load(id) // its state is not all on the screen
		}
		return nil
	}

	readMu.Lock()
	before := reader.Offset()
	page, err := reader.Tail()
	if err != nil || reader.Offset() == before {
		readMu.Unlock()
		return nil
	}
	settings, sErr := reader.Settings()
	queued, qErr := reader.PendingQueue()
	said := reader.UsageLimit()
	readMu.Unlock()

	b.mu.Lock()
	defer b.mu.Unlock()
	if sErr == nil {
		mergeSettings(&st.session, settings)
		st.showChoice()
	}
	st.setSaid(said, b.now())
	if qErr == nil {
		st.session.Queued = queued
		st.dropQueuedEchoes(queued)
	}
	if len(page.Items) > 0 {
		st.dropEchoes(page.Items)
		st.mergeTail(page.Items, page.HasMore)
		if todos, ok := core.ExtractTodosFromItems(st.items); ok {
			st.session.Todos = todos
		}
		if title := latestUserTitle(st.items); title != "" {
			st.session.TurnTitle = title
		}
		st.session.LastActive = time.Now()
		if last := st.items[len(st.items)-1]; !last.Time.IsZero() {
			st.session.LastActive = last.Time
		}
	}
	return []core.SnapshotEvent{{SessionID: id, Kind: "chat"}, {SessionID: id, Kind: "sessions"}}
}

// pollScreen reads the attached terminal for a prompt, the status line and an
// idle suggestion, and settles the session's status from them.
func (b *LiveBackend) pollScreen(id string) []core.SnapshotEvent {
	b.mu.RLock()
	st, ok := b.sessions[id]
	if !ok || st.driver == nil {
		b.mu.RUnlock()
		return nil
	}
	driver := st.driver
	b.mu.RUnlock()

	alive := driver.Alive()
	termSnap := driver.Snapshot()
	plain := termSnap.PlainText()
	ansi := termSnap.ANSI
	now := time.Now()

	b.mu.Lock()
	defer b.mu.Unlock()
	if st.driver != driver {
		return nil // replaced by a relaunch meanwhile
	}
	sess := &st.session
	termChanged := plain != st.lastPlain || ansi != st.lastANSI
	st.lastTermCopy = termSnap
	st.lastPlain = plain
	st.lastANSI = ansi

	var nextPrompt *core.PendingPrompt
	var nextStatusLine core.StatusLine
	var nextSugg string
	next := sess.Status
	nextBlockedKind := ""
	chatChanged, modeChanged := false, false
	hit, planChanged := st.session.UsageLimit, false

	if !alive {
		next = core.StatusDisconnected
		nextBlockedKind = core.BlockedDisconnected
		sess.Attached = false
		sess.Activity = ""
		sess.TurnStartedAt = time.Time{}
		if st.live.failUnsent(sess.Agent.DisplayName() + " exited before the message was sent. " + lastScreenLine(plain)) {
			chatChanged = true
		}
	} else {
		pendingCalls := prompt.PendingCalls(st.items)
		menu := limit.MenuOpen(plain)
		if st.live.limitMenu = menu; !menu {
			nextPrompt = readPrompt(sess.Agent, plain, st.lastPrompt, pendingCalls)
		}
		hit = st.limited(plain, menu, b.now())
		if stLine := prompt.ParseStatusLine(plain); stLine != nil {
			nextStatusLine = *stLine
		}
		if mode := prompt.AgyMode(plain); sess.Agent == core.AgentAgy && mode != "" && mode != sess.PermissionMode {
			sess.PermissionMode, sess.Settings.PermissionMode = mode, mode
			modeChanged = true
		}
		if nextPrompt == nil && !nextStatusLine.Working {
			nextSugg = prompt.ParseSuggestion(ansi)
		}
		if !prompt.ComposerReady(sess.Agent, plain) {
			st.live.readySince = time.Time{}
		} else if st.live.readySince.IsZero() {
			st.live.readySince = now
		}

		switch {
		case nextPrompt != nil:
			next = core.StatusBlocked
			nextBlockedKind = core.BlockedAsk
			if nextPrompt.Context != nil && nextPrompt.Context.Command != nil {
				nextBlockedKind = core.BlockedApprove
			}
			sess.Activity = ""
		case nextStatusLine.Working:
			next = core.StatusWorking
			st.live.actedAt = time.Time{}
			sess.Activity = nextStatusLine.Text
			if sess.TurnStartedAt.IsZero() {
				sess.TurnStartedAt = now.Add(-nextStatusLine.Elapsed)
			}
		case st.turnOpen():
			// The status line is out of view or not one we can read.
			next = core.StatusWorking
			st.live.actedAt = time.Time{}
			if sess.TurnStartedAt.IsZero() {
				sess.TurnStartedAt = sess.Settings.TurnOpenedAt
			}
		case len(st.live.outbox) > 0:
			next = core.StatusWorking
			sess.Activity = "Waiting for " + sess.Agent.DisplayName() + " to be ready…"
			if now.Sub(st.live.waitingSince()) > stuckAfter {
				sess.Activity = sess.Agent.DisplayName() + " is not taking messages yet. Terminal shows why"
			}
		case now.Sub(st.live.actedAt) < workingGrace || st.inFlight(now):
			// A message or an answer just went in; the CLI has not drawn its
			// status line yet.
			next = core.StatusWorking
		case hit != nil:
			planChanged = b.await(st, *hit)
			if next = core.StatusBlocked; sess.Status != next && sess.Resume == nil {
				sess.Unread = true
			}
			nextBlockedKind = core.BlockedUsageLimit
			sess.Activity = ""
			sess.TurnStartedAt = time.Time{}
		case sess.Status == core.StatusWorking || sess.Status == core.StatusBlocked:
			next = core.StatusIdle
			if st.live.launchedAt.IsZero() || st.live.delivered {
				next = core.StatusDone
				sess.Unread = true
			}
			sess.Activity = ""
			sess.TurnStartedAt = time.Time{}
		}
	}

	if alive && (nextStatusLine.Working || st.turnOpen()) {
		planChanged = sess.Resume != nil
		b.worked(st)
		hit = nil
	}
	if st.checkAnswered(alive && (next == core.StatusDone || next == core.StatusIdle), now) {
		chatChanged = true
	}

	promptChanged := !prompt.SamePrompt(st.lastPrompt, nextPrompt)
	metaChanged := next != sess.Status ||
		nextBlockedKind != sess.BlockedKind ||
		nextStatusLine != st.lastStatus ||
		modeChanged || planChanged || (hit == nil) != (sess.UsageLimit == nil) ||
		nextSugg != st.lastSugg

	st.lastPrompt = nextPrompt
	st.lastStatus = nextStatusLine
	st.lastSugg = nextSugg
	sess.PendingPrompt = clonePrompt(nextPrompt)
	sess.StatusLine = nextStatusLine
	sess.Suggestion = nextSugg
	sess.Status = next
	sess.BlockedKind = nextBlockedKind
	sess.UsageLimit = hit
	if promptChanged || metaChanged {
		sess.LastActive = now
	}

	var events []core.SnapshotEvent
	if termChanged {
		events = append(events, core.SnapshotEvent{SessionID: id, Kind: "terminal"})
	}
	if chatChanged {
		events = append(events, core.SnapshotEvent{SessionID: id, Kind: "chat"})
	}
	if promptChanged {
		events = append(events, core.SnapshotEvent{SessionID: id, Kind: "prompt"})
	}
	if metaChanged {
		events = append(events, core.SnapshotEvent{SessionID: id, Kind: "sessions"})
	}
	return events
}

// readPrompt parses the dialog on screen, completed from the tool call it asks
// about when the terminal cut it short.
func readPrompt(agent core.AgentKind, plain string, seen *core.PendingPrompt, calls []core.ToolCall) *core.PendingPrompt {
	if p := prompt.ParsePromptForAgent(agent, plain); p != nil {
		if seen != nil {
			p = prompt.MergeScrolled(seen, p)
		}
		return prompt.AlignPrompt(p, calls)
	}
	if p := prompt.PromptFromCall(calls, plain); p != nil && prompt.PromptShown(p, plain) {
		p.Agent = agent
		return p
	}
	return nil
}

// Workspaces returns all known workspaces ordered by label.
//
// The caller must not change the list.
func (b *LiveBackend) Workspaces() []core.Workspace {
	return b.lists.workspaces.get(b, b.sortedWorkspaces)
}

func (b *LiveBackend) sortedWorkspaces() []core.Workspace {
	out := make([]core.Workspace, 0, len(b.workspaces))
	for _, ws := range b.workspaces {
		out = append(out, ws)
	}

	sort.Slice(out, func(i, j int) bool {
		if a, b := strings.ToLower(out[i].Label), strings.ToLower(out[j].Label); a != b {
			return a < b
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// AddWorkspace keeps an empty editor project scoped to its own folder.
func (b *LiveBackend) AddWorkspace(folder string) string {
	return b.ensureWorkspace(folder, "")
}

// Sessions returns visible sessions ordered by attention priority (blocked -> done
// -> working -> idle -> disconnected) and newest activity first. The caller must
// not change the list.
func (b *LiveBackend) Sessions() []core.Session {
	b.looked()
	return b.visible()
}

func (b *LiveBackend) visible() []core.Session {
	return b.lists.sessions.get(b, func() []core.Session { return b.historySessions("") })
}

// ArchivedSessions returns the archived sessions, like Sessions.
func (b *LiveBackend) ArchivedSessions() []core.Session {
	return b.lists.archived.get(b, func() []core.Session { return b.historySessions(archived) })
}

// historySessions lists the sessions in a history state. b.mu is held.
func (b *LiveBackend) historySessions(state string) []core.Session {
	out := make([]core.Session, 0, len(b.sessions))
	for _, st := range b.sessions {
		if st.history.state == state && !st.empty() {
			s := cloneSession(st.session)
			s.Archived = state == archived
			out = append(out, s)
		}
	}

	sort.SliceStable(out, func(i, j int) bool {
		if cmp := core.CompareStatus(out[i].Status, out[j].Status); cmp != 0 {
			return cmp < 0
		}
		if !out[i].LastActive.Equal(out[j].LastActive) {
			return out[i].LastActive.After(out[j].LastActive)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// empty reports a transcript in which nothing was said: the CLI was opened and
// closed again.
func (st *sessionState) empty() bool {
	if !st.loaded && st.blank {
		return true
	}
	return st.loaded && st.reader != nil && st.driver == nil && len(st.items) == 0 && len(st.live.echoes) == 0 && !st.hasOlder
}

// Session returns the current snapshot of session id, if present.
func (b *LiveBackend) Session(id string) (core.Session, bool) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	st, ok := b.sessions[id]
	if !ok || st.history.state == removed {
		return core.Session{}, false
	}
	s := cloneSession(st.session)
	s.Archived = st.history.state == archived
	return s, true
}

// ChatPage returns the latest `limit` chat items for sessionID, followed by the
// messages sent from here that its transcript does not have yet, or by a notice
// that the last one got no reply.
func (b *LiveBackend) ChatPage(sessionID string, limit int) core.ChatPage {
	b.load(sessionID)
	b.mu.RLock()
	defer b.mu.RUnlock()
	st, ok := b.sessions[sessionID]
	if !ok {
		return core.ChatPage{}
	}
	start := 0
	if limit > 0 {
		start = max(0, len(st.items)-limit)
	}
	trailing := st.trailing()
	total := len(st.items) + len(trailing)
	return core.ChatPage{
		Items:    append(cloneChatItems(st.items[start:]), trailing...),
		Start:    start,
		End:      total,
		Total:    total,
		HasOlder: start > 0 || st.hasOlder,
	}
}

// LoadOlder returns up to `limit` items older than beforeIndex, paging backward
// from disk via transcript.Reader.LoadOlder when needed.
func (b *LiveBackend) LoadOlder(sessionID string, beforeIndex int, limit int) core.ChatPage {
	if limit <= 0 {
		limit = 40
	}
	b.mu.RLock()
	st, ok := b.sessions[sessionID]
	if !ok {
		b.mu.RUnlock()
		return core.ChatPage{}
	}
	reader, readMu := st.reader, st.readMu
	needDisk := beforeIndex <= 0 && st.hasOlder && reader != nil
	b.mu.RUnlock()

	if needDisk {
		readMu.Lock()
		older, err := reader.LoadOlder(limit)
		readMu.Unlock()
		if err == nil {
			b.mu.Lock()
			if cur, exists := b.sessions[sessionID]; exists {
				if len(older.Items) > 0 {
					prepended := len(older.Items)
					cur.prependOlder(older.Items, older.HasMore)
					beforeIndex += prepended
				} else {
					cur.hasOlder = older.HasMore
				}
			}
			b.mu.Unlock()
		}
	}

	b.mu.RLock()
	defer b.mu.RUnlock()
	st, ok = b.sessions[sessionID]
	if !ok {
		return core.ChatPage{}
	}
	total := len(st.items)
	end := beforeIndex
	if end > total {
		end = total
	}
	if end < 0 {
		end = 0
	}
	start := max(0, end-limit)
	return core.ChatPage{
		Items:    cloneChatItems(st.items[start:end]),
		Start:    start,
		End:      end,
		Total:    total,
		HasOlder: start > 0 || st.hasOlder,
	}
}

// Turns lists every turn of a conversation, also those that are not loaded. The
// first time takes as long as reading its transcript.
func (b *LiveBackend) Turns(sessionID string) []core.ChatTurn {
	b.mu.RLock()
	st, ok := b.sessions[sessionID]
	if !ok || st.reader == nil {
		b.mu.RUnlock()
		return nil
	}
	reader := st.reader
	b.mu.RUnlock()
	turns, _ := st.turns.Read(reader) // without a transcript there are none
	return turns
}

// Terminal returns the latest VT100 terminal snapshot for sessionID.
func (b *LiveBackend) Terminal(sessionID string) core.TerminalSnapshot {
	b.mu.RLock()
	st, ok := b.sessions[sessionID]
	if !ok {
		b.mu.RUnlock()
		return core.TerminalSnapshot{}
	}
	driver := st.driver
	cached := st.lastTermCopy
	b.mu.RUnlock()

	if driver != nil {
		return driver.Snapshot()
	}
	cached.Above, cached.TakesWheel = 0, false // the lines went with the driver
	return cached
}

// TerminalHistory returns lines that scrolled off the session's screen.
func (b *LiveBackend) TerminalHistory(sessionID string, from, count int) [][]core.TerminalCell {
	driver, err := b.requireDriver(sessionID)
	if err != nil {
		return nil
	}
	return driver.HistoryRows(from, count)
}

// AnswerPrompt performs safe confirm-before-send against the session's live PTY
// screen: it re-reads the current screen, verifies IsSameAsk against the prompt
// last surfaced to the user, and dispatches the planned keystrokes/free-text.
func (b *LiveBackend) AnswerPrompt(ctx context.Context, sessionID string, answer core.PromptAnswer) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	b.mu.RLock()
	st, ok := b.sessions[sessionID]
	if !ok {
		b.mu.RUnlock()
		return ErrSessionNotFound
	}
	driver := st.driver
	seen := clonePrompt(st.lastPrompt)
	agent := st.session.Agent
	pendingCalls := prompt.PendingCalls(st.items)
	b.mu.RUnlock()

	if driver == nil {
		return ErrNoDriver
	}

	live := readPrompt(agent, driver.Snapshot().PlainText(), seen, pendingCalls)
	plan, err := prompt.PlanAnswer(seen, live, answer)
	if err != nil {
		return err
	}
	if err := prompt.ExecutePlan(driver, plan, b.cfg.KeyGroupPause); err != nil {
		return err
	}
	b.mu.Lock()
	st.live.actedAt = time.Now()
	b.mu.Unlock()

	b.pollSession(sessionID)
	return nil
}

// StopTurn sends Escape to cancel the active turn or dismiss an open modal.
func (b *LiveBackend) StopTurn(ctx context.Context, sessionID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	driver, err := b.requireDriver(sessionID)
	if err != nil {
		return err
	}
	if err := driver.StopTurn(); err != nil {
		return err
	}
	b.pollSession(sessionID)
	b.emit(core.SnapshotEvent{SessionID: sessionID, Kind: "sessions"})
	return nil
}

// ResizeTerminal updates the live PTY and VT100 screen grid size.
func (b *LiveBackend) ResizeTerminal(sessionID string, cols, rows int) error {
	driver, err := b.requireDriver(sessionID)
	if err != nil {
		return err
	}
	if err := driver.Resize(cols, rows); err != nil {
		return err
	}
	b.emit(core.SnapshotEvent{SessionID: sessionID, Kind: "terminal"})
	return nil
}

// SetTerminalColors is what the CLIs learn when they ask what they are drawn on.
// Most ask only once, as they start.
func (b *LiveBackend) SetTerminalColors(colors core.TerminalColors) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.colors = colors
	for _, st := range b.sessions {
		if d, ok := st.driver.(interface{ SetColors(core.TerminalColors) }); ok {
			d.SetColors(colors)
		}
	}
}

// SendTerminalKeys sends raw named keys to the live PTY for Terminal fallback mode.
func (b *LiveBackend) SendTerminalKeys(sessionID string, keys ...string) error {
	driver, err := b.requireDriver(sessionID)
	if err != nil {
		return err
	}
	if err := driver.SendKeys(keys...); err != nil {
		return err
	}
	b.pollSession(sessionID)
	return nil
}

// TurnTerminalWheel passes the wheel on to the session's program.
func (b *LiveBackend) TurnTerminalWheel(sessionID string, lines, col, row int) error {
	driver, err := b.requireDriver(sessionID)
	if err != nil {
		return err
	}
	return driver.Wheel(lines, col, row)
}

// Subscribe registers a listener notified whenever sessions, chat, prompts, or
// terminal snapshots change. Returns an idempotent unsubscribe function.
func (b *LiveBackend) Subscribe(fn func(core.SnapshotEvent)) (unsubscribe func()) {
	if fn == nil {
		return func() {}
	}
	id := b.nextSubID.Add(1)
	b.mu.Lock()
	b.subs[id] = fn
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		delete(b.subs, id)
		b.mu.Unlock()
	}
}

func (b *LiveBackend) emit(ev core.SnapshotEvent) {
	b.mu.RLock()
	fns := make([]func(core.SnapshotEvent), 0, len(b.subs))
	for _, fn := range b.subs {
		fns = append(fns, fn)
	}
	b.mu.RUnlock()

	for _, fn := range fns {
		fn(ev)
	}
}

func (b *LiveBackend) requireDriver(sessionID string) (pty.Driver, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	st, ok := b.sessions[sessionID]
	if !ok {
		return nil, ErrSessionNotFound
	}
	if st.driver == nil {
		return nil, ErrNoDriver
	}
	return st.driver, nil
}

func (b *LiveBackend) ensureWorkspace(cwd, gitBranch string) string {
	clean := filepath.Clean(strings.TrimSpace(cwd))
	if clean == "" || clean == "." {
		return b.ensureWorkspaceWithID("ws:default", "", gitBranch)
	}
	return b.ensureWorkspaceWithID("ws:"+clean, clean, gitBranch)
}

func (b *LiveBackend) ensureWorkspaceWithID(id, folder, gitBranch string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if existing, ok := b.workspaces[id]; ok {
		if existing.GitBranch == "" && gitBranch != "" {
			existing.GitBranch = gitBranch
			b.workspaces[id] = existing
		}
		return id
	}
	label := filepath.Base(folder)
	if label == "" || label == "." || label == string(filepath.Separator) {
		label = "Other"
	}
	gitRepo := false
	if folder != "" {
		if _, err := os.Stat(filepath.Join(folder, ".git")); err == nil {
			gitRepo = true
		}
	}
	b.workspaces[id] = core.Workspace{
		ID:        id,
		Label:     label,
		Folder:    folder,
		GitRepo:   gitRepo,
		GitBranch: gitBranch,
	}
	return id
}

func newSessionState(sess core.Session, reader *transcript.Reader, driver pty.Driver) *sessionState {
	return &sessionState{
		session:   sess,
		reader:    reader,
		readMu:    new(sync.Mutex),
		driver:    driver,
		itemIndex: make(map[string]int),
	}
}

func (st *sessionState) setItems(items []core.ChatItem, hasOlder bool) {
	st.items = cloneChatItems(items)
	st.hasOlder = hasOlder
	st.rebuildIndex()
}

func (st *sessionState) appendItem(it core.ChatItem) {
	if it.ID != "" {
		if idx, exists := st.itemIndex[it.ID]; exists {
			st.items[idx] = cloneChatItem(it)
			return
		}
		st.itemIndex[it.ID] = len(st.items)
	}
	st.items = append(st.items, cloneChatItem(it))
}

func (st *sessionState) mergeTail(items []core.ChatItem, hasOlder bool) {
	for _, it := range items {
		st.appendItem(it)
	}
	st.hasOlder = hasOlder
}

func (st *sessionState) prependOlder(items []core.ChatItem, hasOlder bool) {
	if len(items) == 0 {
		st.hasOlder = hasOlder
		return
	}
	merged := make([]core.ChatItem, 0, len(items)+len(st.items))
	seen := make(map[string]bool, len(items))
	for _, it := range items {
		merged = append(merged, cloneChatItem(it))
		if it.ID != "" {
			seen[it.ID] = true
		}
	}
	for _, it := range st.items {
		if it.ID != "" && seen[it.ID] {
			continue
		}
		merged = append(merged, it)
	}
	st.items = merged
	st.hasOlder = hasOlder
	st.rebuildIndex()
}

func (st *sessionState) rebuildIndex() {
	clear(st.itemIndex)
	for i, it := range st.items {
		if it.ID != "" {
			st.itemIndex[it.ID] = i
		}
	}
}

func mergeSettings(sess *core.Session, s core.AgentSettings) {
	sess.Settings.TurnOpenedAt = s.TurnOpenedAt
	if s.Model != "" {
		sess.Settings.Model = s.Model
	}
	if s.Effort != "" {
		sess.Settings.Effort = s.Effort
	}
	if s.Cwd != "" {
		sess.Settings.Cwd = s.Cwd
		if sess.Cwd == "" {
			sess.Cwd = s.Cwd
		}
	}
	if s.GitBranch != "" {
		sess.Settings.GitBranch = s.GitBranch
		sess.GitBranch = s.GitBranch
	}
	if s.PermissionMode != "" {
		sess.Settings.PermissionMode = s.PermissionMode
		sess.PermissionMode = s.PermissionMode
	}
	if s.Title != "" {
		sess.Settings.Title = s.Title
		sess.Title = s.Title
	}
	if s.ContextTokens > 0 {
		sess.Settings.ContextTokens = s.ContextTokens
	}
	if s.ContextWindow > 0 {
		sess.Settings.ContextWindow = s.ContextWindow
	}
	if len(s.Aliases) > 0 {
		sess.Settings.Aliases = s.Aliases
	}
	if len(s.Configured) > 0 {
		sess.Settings.Configured = s.Configured
	}
	if s.DefaultModel != "" {
		sess.Settings.DefaultModel = s.DefaultModel
	}
}

func latestUserTitle(items []core.ChatItem) string {
	command := ""
	for i := len(items) - 1; i >= 0; i-- {
		if command == "" && items[i].Command == "input" {
			command = items[i].Text
		}
		if items[i].Kind == core.ItemUser {
			for line := range strings.Lines(items[i].Text) {
				// A line that is only a tag wraps pasted or injected text.
				if t := strings.TrimSpace(line); t != "" && !reTagLine.MatchString(t) {
					return core.TruncateMiddle(t, 72)
				}
			}
		}
	}
	return command
}

func cloneSession(s core.Session) core.Session {
	cp := s
	cp.PendingPrompt = clonePrompt(s.PendingPrompt)
	if len(s.Todos) > 0 {
		cp.Todos = append([]core.TodoItem(nil), s.Todos...)
	}
	if len(s.Queued) > 0 {
		cp.Queued = append([]core.QueuedMessage(nil), s.Queued...)
	}
	return cp
}

func clonePrompt(p *core.PendingPrompt) *core.PendingPrompt {
	if p == nil {
		return nil
	}
	cp := *p
	if p.Header != nil {
		h := *p.Header
		cp.Header = &h
	}
	if p.Question != nil {
		q := *p.Question
		cp.Question = &q
	}
	if p.Hints != nil {
		h := *p.Hints
		cp.Hints = &h
	}
	if p.Submit != nil {
		sub := *p.Submit
		cp.Submit = &sub
	}
	if p.Context != nil {
		ctx := *p.Context
		ctx.Detail = append([]string(nil), p.Context.Detail...)
		ctx.Notes = append([]string(nil), p.Context.Notes...)
		if p.Context.Command != nil {
			cmd := *p.Context.Command
			ctx.Command = &cmd
		}
		if p.Context.Raw != nil {
			raw := *p.Context.Raw
			ctx.Raw = &raw
		}
		cp.Context = &ctx
	}
	if len(p.Options) > 0 {
		cp.Options = make([]core.PromptOption, len(p.Options))
		for i, o := range p.Options {
			if o.Checked != nil {
				v := *o.Checked
				o.Checked = &v
			}
			if len(o.Keys) > 0 {
				o.Keys = make([][]string, len(p.Options[i].Keys))
				for k, grp := range p.Options[i].Keys {
					o.Keys[k] = append([]string(nil), grp...)
				}
			}
			cp.Options[i] = o
		}
	}
	return &cp
}

func cloneChatItems(items []core.ChatItem) []core.ChatItem {
	if len(items) == 0 {
		return nil
	}
	out := make([]core.ChatItem, len(items))
	for i, it := range items {
		out[i] = cloneChatItem(it)
	}
	return out
}

func cloneChatItem(it core.ChatItem) core.ChatItem {
	cp := it
	if len(it.Images) > 0 {
		cp.Images = append([]core.ChatImage(nil), it.Images...)
	}
	if it.Tool != nil {
		t := *it.Tool
		if len(it.Tool.Fields) > 0 {
			t.Fields = append([]core.ToolField(nil), it.Tool.Fields...)
		}
		if len(it.Tool.ResultImages) > 0 {
			t.ResultImages = append([]core.ChatImage(nil), it.Tool.ResultImages...)
		}
		if it.Tool.Diff != nil {
			d := *it.Tool.Diff
			t.Diff = &d
		}
		cp.Tool = &t
	}
	return cp
}
