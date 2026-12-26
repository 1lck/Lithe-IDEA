package runtime

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"alma-herdr/catalog"
	"alma-herdr/core"
	"alma-herdr/proc"
	"alma-herdr/prompt"
	"alma-herdr/pty"
	"alma-herdr/transcript"
)

const (
	scanInterval = 3 * time.Second
	// scanOverlap reaches back past the previous scan, for files written while
	// it ran and transcripts it left for later.
	scanOverlap = 30 * time.Second
	// workingGrace is how long a session counts as working after input went in
	// and before the CLI draws its status line.
	workingGrace = 4 * time.Second
	// stuckAfter is how long a message waits before the chat says that something
	// in the terminal, such as an open /status page, may be in its way.
	stuckAfter = 12 * time.Second
	// flightLimit is how long it counts as working when the message has not
	// reached the transcript either.
	flightLimit = 30 * time.Second
	// claimGrace is how long a new transcript that may belong to a CLI started
	// here is left alone while it has no message to tell by.
	claimGrace = 20 * time.Second
)

var (
	// ErrRunningElsewhere is returned for a session another process is running.
	// Two CLIs writing one transcript would tear the conversation apart.
	ErrRunningElsewhere = errors.New("this session is running in another terminal; continue it there or close it first")
	// ErrTurnRunning is returned when a setting is changed while the CLI works.
	ErrTurnRunning = errors.New("wait for the current turn to finish first")
)

// outMessage is a message waiting to be typed into the CLI.
type outMessage struct {
	echoID string
	text   string
	pasted bool // it is in the input box already; only Enter is missing
}

// launchChoice holds the settings the user picked here. They are passed as
// flags whenever the CLI is started; an empty one keeps the CLI's own setting.
type launchChoice struct {
	model, effort, permission string
	at                        time.Time
}

// liveState is what a session needs to be talked to, not only read.
type liveState struct {
	pollMu     sync.Mutex
	outbox     []outMessage
	echoes     []core.ChatItem // sent from here, not in the transcript yet
	choice     launchChoice
	launchedAt time.Time // zero for a terminal attached from outside
	delivered  bool      // a message reached the CLI since launchedAt
	delivering bool
	limitMenu  bool      // the menu of a usage limit is in front of the input box
	readySince time.Time // the input box has been free since
	actedAt    time.Time // last message or answer sent; zero once the CLI showed it works
	settledAt  time.Time // the CLI stopped working at; zero while it works
	unanswered bool      // it stopped on a message without writing a reply
}

// replyGrace is how long a reply may take to reach the transcript after the
// CLI stopped working.
const replyGrace = 3 * time.Second

// checkAnswered notices a turn that ended with nothing to read: an error the
// CLI shows only on its screen. It reports whether that changed.
func (st *sessionState) checkAnswered(settled bool, now time.Time) bool {
	l := &st.live
	switch {
	case !settled:
		l.settledAt = time.Time{}
	case l.settledAt.IsZero():
		l.settledAt = now
	}
	was := l.unanswered
	l.unanswered = false
	if settled && l.delivered && len(l.echoes) == 0 && len(st.items) > 0 && now.Sub(l.settledAt) >= replyGrace {
		last := st.items[len(st.items)-1]
		l.unanswered = last.Kind == core.ItemUser && last.Command == ""
	}
	return l.unanswered != was
}

// inFlight reports whether a message sent from here has yet to reach the
// transcript: a CLI can hold it for many seconds while its MCP servers start.
// Local commands such as /status never get there, so they do not count.
func (st *sessionState) inFlight(now time.Time) bool {
	if now.Sub(st.live.actedAt) > flightLimit {
		return false
	}
	for _, e := range st.live.echoes {
		if e.Kind == core.ItemUser && !e.Queued && !strings.HasPrefix(e.Text, "/") {
			return true
		}
	}
	return false
}

// turnOpen reports whether the transcript has a turn that began since the CLI
// was started here and has not ended.
func (st *sessionState) turnOpen() bool {
	at := st.session.Settings.TurnOpenedAt
	return !st.live.launchedAt.IsZero() && at.After(st.live.launchedAt)
}

// trailing returns what the chat shows after the transcript's own items.
func (st *sessionState) trailing() []core.ChatItem {
	if !st.live.unanswered {
		return st.live.echoes
	}
	return []core.ChatItem{{
		ID:   "unanswered-" + st.items[len(st.items)-1].ID,
		Kind: core.ItemNotice,
		Text: st.session.Agent.DisplayName() + " stopped without a reply. Terminal shows why.",
		Time: st.live.settledAt,
	}}
}

// waitingSince is when the oldest message still waiting was written here.
func (l *liveState) waitingSince() time.Time {
	for _, e := range l.echoes {
		if e.ID == l.outbox[0].echoID {
			return e.Time
		}
	}
	return time.Now()
}

// failUnsent gives up on the messages still waiting and says why in the chat.
func (l *liveState) failUnsent(reason string) bool {
	if len(l.outbox) == 0 {
		return false
	}
	for i := range l.echoes {
		l.echoes[i].Queued = false
	}
	l.echoes = append(l.echoes, core.ChatItem{
		ID:   "failed-" + l.outbox[0].echoID,
		Kind: core.ItemNotice,
		Text: strings.TrimSpace("Not sent. " + reason),
		Time: time.Now(),
	})
	l.outbox = nil
	return true
}

func squeeze(s string) string { return strings.Join(strings.Fields(s), " ") }

// echoSlack allows for the CLI stamping a message a little before the moment it
// was counted as sent here.
const echoSlack = 10 * time.Second

// dropEchoes removes the echo of every message that items now has, with the
// echoes before it: messages arrive in order, and one that never shows up in
// the transcript (a slash command) is settled by the next that does.
func (st *sessionState) dropEchoes(items []core.ChatItem) {
	for _, it := range items {
		if it.Kind == core.ItemUser || it.Command == "input" {
			st.dropEcho(it.Text, it.Time)
		}
	}
}

func (st *sessionState) dropQueuedEchoes(queued []core.QueuedMessage) {
	for _, q := range queued {
		st.dropEcho(q.Text, time.Time{})
	}
}

// dropEcho settles the echo of text. An equal message from before it was sent
// ("continue", again) is not the one.
func (st *sessionState) dropEcho(text string, at time.Time) {
	text = squeeze(text)
	for i, e := range st.live.echoes {
		if e.Kind != core.ItemUser || e.Queued || !at.IsZero() && at.Before(e.Time.Add(-echoSlack)) {
			continue
		}
		if strings.Contains(text, squeeze(e.Text)) {
			st.live.echoes = append([]core.ChatItem(nil), st.live.echoes[i+1:]...)
			return
		}
	}
}

// showChoice keeps showing the settings picked here until a reply written after
// the pick tells what the CLI really runs with.
func (st *sessionState) showChoice() {
	c := st.live.choice
	if c.at.IsZero() {
		return
	}
	for i := len(st.items) - 1; i >= 0; i-- {
		if st.items[i].Kind == core.ItemAssistant {
			if st.items[i].Time.After(c.at) {
				return
			}
			break
		}
	}
	if c.model != "" {
		st.session.Settings.Model = c.model
	}
	if c.effort != "" {
		st.session.Settings.Effort = c.effort
	}
	if c.permission != "" {
		st.session.PermissionMode = c.permission
		st.session.Settings.PermissionMode = c.permission
	}
}

// background runs fn off the caller's thread, or right away when the caller
// drives polling itself.
func (b *LiveBackend) background(fn func()) {
	if b.cfg.PollInterval <= 0 {
		fn()
		return
	}
	b.loopMu.Lock()
	defer b.loopMu.Unlock()
	if b.closed {
		return
	}
	b.loopWG.Add(1)
	go func() {
		defer b.loopWG.Done()
		fn()
	}()
}

// scanLoop keeps the session list current: conversations started in other
// terminals show up, and sessions without a title get one.
func (b *LiveBackend) scanLoop(ctx context.Context) {
	defer b.loopWG.Done()
	b.loadUntitled(ctx)
	ticker := time.NewTicker(scanInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = b.DiscoverNow()
			b.loadUntitled(ctx)
		}
	}
}

func (b *LiveBackend) loadUntitled(ctx context.Context) {
	for _, s := range b.visible() {
		if ctx.Err() != nil {
			return
		}
		if s.Title == "" && s.TurnTitle == "" && s.TranscriptPath != "" && b.nameUntitled(s) {
			b.emit(core.SnapshotEvent{SessionID: s.ID, Kind: "sessions"})
		}
	}
}

// nameUntitled gives a session the title of its latest message, and finds out
// whether there is anything in it at all. The messages are not kept: there can
// be hundreds of sessions, and few of them are ever looked at.
func (b *LiveBackend) nameUntitled(s core.Session) bool {
	b.mu.RLock()
	st := b.sessions[s.ID]
	done := st == nil || st.loaded || st.named.Equal(s.LastActive)
	b.mu.RUnlock()
	if done {
		return false
	}
	reader, err := b.cfg.Registry.Open(s.Agent, s.TranscriptPath)
	if err != nil {
		return false
	}
	page, err := reader.ReadInitial(b.cfg.InitialPageLimit)
	if err != nil {
		return false
	}
	title := titleOf(reader, page)

	b.mu.Lock()
	defer b.mu.Unlock()
	st.named = s.LastActive
	st.blank = len(page.Items) == 0 && !page.HasMore
	if !st.loaded && st.session.TurnTitle == "" {
		st.session.TurnTitle = title
	}
	return true
}

// refreshExternal marks the Claude sessions other processes are running.
func (b *LiveBackend) refreshExternal() bool {
	running := transcript.ClaudeProcesses(b.cfg.DiscoverOptions)
	b.mu.Lock()
	defer b.mu.Unlock()
	changed := false
	for _, st := range b.sessions {
		if st.session.Agent != core.AgentClaude || st.driver != nil && st.driver.Alive() || st.session.Connecting {
			continue
		}
		proc, on := running[st.session.SessionID]
		next := st.session.Status
		switch {
		case on && proc.Busy():
			next = core.StatusWorking
		case st.session.External && next == core.StatusWorking:
			next = core.StatusDone
			st.session.Unread = true
		}
		if on != st.session.External || next != st.session.Status {
			changed = true
		}
		st.session.External, st.session.Status = on, next
	}
	return changed
}

// inUse reports whether another process has the session open. Claude registers
// its processes; the other CLIs keep the transcript, or for agy the
// conversation's folder, open while they run.
func (b *LiveBackend) inUse(agent core.AgentKind, sessionID, path string) bool {
	if agent == core.AgentClaude {
		_, on := transcript.ClaudeProcesses(b.cfg.DiscoverOptions)[sessionID]
		return on
	}
	if path == "" {
		return false
	}
	if agent == core.AgentAgy {
		path = filepath.Dir(filepath.Dir(filepath.Dir(path))) // brain/<id>
	}
	return proc.HoldsOpen(path)
}

type claimResult int

const (
	claimNone  claimResult = iota // not ours: an ordinary session on disk
	claimBound                    // it is the transcript of a CLI started here
	claimWait                     // it may be; look again on the next scan
)

// claimTranscript finds the session a new transcript belongs to when the CLI
// picks its own IDs (codex, agy, pi): started here, in that folder, just before
// the transcript was, and with a message in it that was sent from here.
func (b *LiveBackend) claimTranscript(ds transcript.DiscoveredSession) claimResult {
	b.mu.RLock()
	type candidate struct {
		id    string
		texts []string
	}
	var candidates []candidate
	for id, st := range b.sessions {
		if st.session.Agent != ds.Agent || st.reader != nil || st.live.launchedAt.IsZero() {
			continue
		}
		if st.session.SessionID != "" {
			if st.session.SessionID == ds.SessionID {
				candidates = []candidate{{id: id}}
				break
			}
			continue
		}
		if !ds.StartedAt.IsZero() && ds.StartedAt.Before(st.live.launchedAt.Add(-2*time.Second)) {
			continue
		}
		if ds.Cwd != "" && !sameDir(ds.Cwd, st.session.Cwd) {
			continue
		}
		c := candidate{id: id}
		for _, e := range st.live.echoes {
			if e.Kind == core.ItemUser && !e.Queued {
				c.texts = append(c.texts, squeeze(e.Text))
			}
		}
		candidates = append(candidates, c)
	}
	b.mu.RUnlock()
	if len(candidates) == 0 {
		return claimNone
	}
	if ds.SessionID != "" && len(candidates) == 1 && candidates[0].texts == nil {
		b.mu.RLock()
		known := b.sessions[candidates[0].id].session.SessionID == ds.SessionID
		b.mu.RUnlock()
		// Under its own ID, or the only one it can be: typed in the Terminal view.
		if (known || ds.Cwd != "") && b.bindTranscript(candidates[0].id, ds.SessionID, ds.Path) {
			return claimBound
		}
	}
	if reader, err := b.cfg.Registry.Open(ds.Agent, ds.Path); err == nil {
		if items, err := reader.ReadHead(20); err == nil {
			for _, c := range candidates {
				for _, it := range items {
					if it.Kind != core.ItemUser {
						continue
					}
					for _, text := range c.texts {
						if strings.Contains(squeeze(it.Text), text) && b.bindTranscript(c.id, ds.SessionID, ds.Path) {
							return claimBound
						}
					}
				}
			}
		}
	}
	if time.Since(ds.UpdatedAt) < claimGrace {
		return claimWait
	}
	return claimNone
}

func sameDir(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	// Another spelling, such as a link or on Windows other capitals.
	fa, errA := os.Stat(a)
	fb, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(fa, fb)
}

func (b *LiveBackend) bindTranscript(id, sessionID, path string) bool {
	b.mu.RLock()
	st, ok := b.sessions[id]
	b.mu.RUnlock()
	if !ok {
		return false
	}
	reader, err := b.cfg.Registry.Open(st.session.Agent, path)
	if err != nil {
		return false
	}
	b.mu.Lock()
	if owner, taken := b.byPath[path]; taken && owner != id || st.reader != nil {
		b.mu.Unlock()
		return false
	}
	st.reader = reader
	st.loaded = false
	st.session.SessionID = sessionID
	st.session.TranscriptPath = path
	b.byPath[path] = id
	b.mu.Unlock()
	return true
}

// CreateSession launches a new CLI session using Config.DriverFactory (a local
// terminal by default), registers it in the workspace table, and optionally
// sends spec.InitialPrompt once the CLI is ready for it.
func (b *LiveBackend) CreateSession(ctx context.Context, spec core.LaunchSpec) (core.Session, error) {
	if !spec.Agent.Valid() {
		return core.Session{}, fmt.Errorf("runtime: unsupported agent %q", spec.Agent)
	}
	if spec.Cwd == "" && spec.WorkspaceID != "" {
		b.mu.RLock()
		spec.Cwd = b.workspaces[spec.WorkspaceID].Folder
		b.mu.RUnlock()
	}
	if spec.Cwd == "" {
		if cwd, err := os.Getwd(); err == nil {
			spec.Cwd = cwd
		}
		spec.WorkspaceID = ""
	}
	wsID := spec.WorkspaceID
	if wsID == "" {
		wsID = b.ensureWorkspace(spec.Cwd, "")
	} else {
		b.ensureWorkspaceWithID(wsID, spec.Cwd, "")
	}

	id := fmt.Sprintf("%s-new-%d", spec.Agent, b.nextSessID.Add(1))
	st := newSessionState(core.Session{
		ID:             id,
		WorkspaceID:    wsID,
		Title:          strings.TrimSpace(spec.Title),
		Agent:          spec.Agent,
		Status:         core.StatusIdle,
		Cwd:            spec.Cwd,
		PermissionMode: spec.PermissionMode,
		Settings: core.AgentSettings{
			Model:          spec.Model,
			Effort:         spec.Effort,
			Cwd:            spec.Cwd,
			PermissionMode: spec.PermissionMode,
		},
		LastActive: time.Now(),
	}, nil, nil)
	st.startedAt = time.Now()
	st.live.choice = launchChoice{model: spec.Model, effort: spec.Effort, permission: spec.PermissionMode, at: time.Now()}
	b.mu.Lock()
	b.sessions[id] = st
	b.mu.Unlock()

	if err := b.launch(ctx, id, spec); err != nil {
		b.mu.Lock()
		delete(b.sessions, id)
		b.mu.Unlock()
		return core.Session{}, err
	}
	if strings.TrimSpace(spec.InitialPrompt) != "" {
		if err := b.SendMessage(ctx, id, spec.InitialPrompt); err != nil {
			return core.Session{}, err
		}
	} else {
		b.pollSession(id)
	}
	b.emit(core.SnapshotEvent{SessionID: id, Kind: "sessions"})
	out, _ := b.Session(id)
	return out, nil
}

// launch starts the session's CLI and takes its terminal. base carries what a
// caller asked for beyond the session's own settings (extra args, env, size).
func (b *LiveBackend) launch(ctx context.Context, id string, base core.LaunchSpec) error {
	b.mu.RLock()
	st, ok := b.sessions[id]
	if !ok {
		b.mu.RUnlock()
		return ErrSessionNotFound
	}
	sess, choice, old, colors := st.session, st.live.choice, st.driver, b.colors
	b.mu.RUnlock()

	spec := base
	spec.Colors = colors
	spec.Agent, spec.Cwd = sess.Agent, sess.Cwd
	spec.Model, spec.Effort, spec.PermissionMode = choice.model, choice.effort, choice.permission
	if spec.Cols <= 0 {
		spec.Cols = 120
	}
	if spec.Rows <= 0 {
		spec.Rows = 36
	}
	if old != nil {
		_ = old.Close()
	}

	if sess.TranscriptPath != "" {
		if sess.SessionID == "" {
			return errors.New("this conversation has no ID to resume it by")
		}
		if sess.Cwd == "" {
			return errors.New("the folder this conversation belongs to is unknown")
		}
		if fi, err := os.Stat(sess.Cwd); err != nil || !fi.IsDir() {
			return fmt.Errorf("its folder %s no longer exists", core.ShortCwd(sess.Cwd))
		}
		if b.inUse(sess.Agent, sess.SessionID, sess.TranscriptPath) {
			return ErrRunningElsewhere
		}
		spec.ResumeID = sess.SessionID
	} else if preset, ok := pty.PresetFor(sess.Agent); ok && preset.NewSessionFlag != "" {
		spec.SessionID = newUUID()
	}

	started := time.Now()
	var driver pty.Driver
	var err error
	if b.held != nil {
		driver, err = b.runHeld(ctx, id, spec, sess.TranscriptPath)
	} else {
		driver, err = b.cfg.DriverFactory(ctx, id, spec)
	}
	if err != nil {
		return err
	}

	b.loopMu.Lock()
	closed := b.closed
	if !closed && b.held == nil {
		b.ptyMgr.Register(id, driver)
	}
	b.loopMu.Unlock()
	if closed {
		if b.held != nil {
			_ = driver.(interface{ Detach() error }).Detach()
		} else {
			_ = driver.Close()
		}
		return pty.ErrClosed
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	st.driver = driver
	st.live.launchedAt = started
	st.live.delivered = false
	st.live.readySince = time.Time{}
	st.live.actedAt = time.Time{}
	st.live.unanswered = false
	for i := range st.live.outbox {
		st.live.outbox[i].pasted = false
	}
	st.lastPrompt = nil
	st.session.Attached = true
	st.session.Connecting = false
	if spec.SessionID != "" {
		st.session.SessionID = spec.SessionID
	}
	if choice.permission == "" {
		// The CLI starts in its own default mode, whatever it was in before.
		st.session.PermissionMode = ""
		st.session.Settings.PermissionMode = ""
	}
	return nil
}

// Connect starts the session's CLI in the background, resuming its conversation.
func (b *LiveBackend) Connect(ctx context.Context, sessionID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	b.mu.Lock()
	st, ok := b.sessions[sessionID]
	switch {
	case !ok:
		b.mu.Unlock()
		return ErrSessionNotFound
	case st.session.External:
		b.mu.Unlock()
		return ErrRunningElsewhere
	case st.session.Connecting || st.driver != nil && st.driver.Alive():
		b.mu.Unlock()
		return nil
	}
	st.session.Connecting = true
	st.session.Status = core.StatusWorking
	st.session.BlockedKind = ""
	st.session.Activity = "Starting " + st.session.Agent.DisplayName() + "…"
	b.mu.Unlock()
	b.emit(core.SnapshotEvent{SessionID: sessionID, Kind: "sessions"})

	b.background(func() {
		// The CLI outlives this call; Close ends it.
		if err := b.launch(context.Background(), sessionID, core.LaunchSpec{}); err != nil {
			b.mu.Lock()
			st.session.Connecting = false
			st.session.Attached = false
			st.session.Status = core.StatusIdle
			st.session.Activity = ""
			if !st.live.failUnsent(sentence(err)) {
				st.live.echoes = append(st.live.echoes, core.ChatItem{
					ID:   fmt.Sprintf("failed-%d", b.nextSessID.Add(1)),
					Kind: core.ItemNotice,
					Text: "Could not start " + st.session.Agent.DisplayName() + ". " + sentence(err),
					Time: time.Now(),
				})
			}
			b.mu.Unlock()
			b.emit(core.SnapshotEvent{SessionID: sessionID, Kind: "chat"})
			b.emit(core.SnapshotEvent{SessionID: sessionID, Kind: "sessions"})
			return
		}
		b.pollSession(sessionID)
	})
	return nil
}

func sentence(err error) string {
	s := strings.TrimPrefix(err.Error(), "runtime: ")
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + s[1:] + "."
}

// SendMessage queues text for the session's CLI, starting or resuming the CLI
// when it is not running here. The message is typed in once the CLI shows its
// input box with no dialog in front of it; until then ChatPage has it as Queued.
func (b *LiveBackend) SendMessage(ctx context.Context, sessionID string, text string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	b.mu.Lock()
	st, ok := b.sessions[sessionID]
	if !ok {
		b.mu.Unlock()
		return ErrSessionNotFound
	}
	if st.session.External {
		b.mu.Unlock()
		return ErrRunningElsewhere
	}
	now := time.Now()
	echoID := fmt.Sprintf("echo-%d", b.nextSessID.Add(1))
	st.live.outbox = append(st.live.outbox, outMessage{echoID: echoID, text: text})
	st.live.echoes = append(st.live.echoes, core.ChatItem{
		ID:         echoID,
		Kind:       core.ItemUser,
		Text:       text,
		OnTerminal: true,
		Queued:     true,
		Time:       now,
	})
	st.session.Suggestion = ""
	st.session.LastActive = now
	if st.session.TurnTitle == "" {
		st.session.TurnTitle = core.TruncateMiddle(squeeze(text), 72)
	}
	alive := st.driver != nil && st.driver.Alive()
	b.mu.Unlock()

	if !alive {
		if err := b.Connect(ctx, sessionID); err != nil {
			b.mu.Lock()
			st.live.outbox = st.live.outbox[:len(st.live.outbox)-1]
			st.live.echoes = st.live.echoes[:len(st.live.echoes)-1]
			b.mu.Unlock()
			return err
		}
	} else {
		b.background(func() { b.pollSession(sessionID) })
	}
	b.emit(core.SnapshotEvent{SessionID: sessionID, Kind: "chat"})
	return nil
}

// deliver types the next waiting message, when the CLI can take it.
func (b *LiveBackend) deliver(id string) {
	b.mu.Lock()
	st, ok := b.sessions[id]
	if !ok || st.driver == nil || !st.driver.Alive() || st.live.delivering || len(st.live.outbox) == 0 {
		b.mu.Unlock()
		return
	}
	if driver := st.driver; st.live.limitMenu {
		st.live.delivering = true
		b.mu.Unlock()
		b.background(func() {
			closeLimitMenu(driver)
			b.mu.Lock()
			st.live.delivering = false
			b.mu.Unlock()
		})
		return
	}
	if st.live.readySince.IsZero() {
		b.mu.Unlock()
		return
	}
	if first := !st.live.launchedAt.IsZero() && !st.live.delivered; first && time.Since(st.live.readySince) < b.cfg.SettleDelay {
		b.mu.Unlock()
		return
	}
	st.live.delivering = true
	driver, agent, msg := st.driver, st.session.Agent, st.live.outbox[0]
	b.mu.Unlock()

	b.background(func() {
		sent, pasted := b.typeMessage(driver, agent, msg, func() { b.entered(id, st, driver, msg.echoID) })
		b.mu.Lock()
		st.live.delivering = false
		if st.driver == driver && !sent {
			st.live.notSent(msg, pasted)
		}
		b.mu.Unlock()
		b.emit(core.SnapshotEvent{SessionID: id, Kind: "chat"})
		b.emit(core.SnapshotEvent{SessionID: id, Kind: "sessions"})
	})
}

// entered counts the next message as sent. The CLI may write it to the
// transcript any moment now, which settles its echo.
func (b *LiveBackend) entered(id string, st *sessionState, driver pty.Driver, echoID string) {
	b.mu.Lock()
	if st.driver != driver || len(st.live.outbox) == 0 || st.live.outbox[0].echoID != echoID {
		b.mu.Unlock()
		return
	}
	now := time.Now()
	st.live.outbox = st.live.outbox[1:]
	st.live.delivered = true
	st.live.actedAt = now
	for i := range st.live.echoes {
		if st.live.echoes[i].ID == echoID {
			st.live.echoes[i].Queued = false
			st.live.echoes[i].Time = now
		}
	}
	st.session.Status = core.StatusWorking
	st.session.Activity = ""
	st.session.BlockedKind = ""
	if st.session.TurnStartedAt.IsZero() {
		st.session.TurnStartedAt = now
	}
	b.mu.Unlock()
	b.emit(core.SnapshotEvent{SessionID: id, Kind: "chat"})
	b.emit(core.SnapshotEvent{SessionID: id, Kind: "sessions"})
}

// notSent has a message wait on, also one that was counted as sent, unless the
// transcript has it by now.
func (l *liveState) notSent(msg outMessage, pasted bool) {
	for i := range l.echoes {
		if l.echoes[i].ID != msg.echoID {
			continue
		}
		if !l.echoes[i].Queued {
			l.echoes[i].Queued = true
			l.actedAt = time.Time{}
			l.outbox = append([]outMessage{msg}, l.outbox...)
		}
		if len(l.outbox) > 0 && l.outbox[0].echoID == msg.echoID {
			l.outbox[0].pasted = pasted
		}
	}
}

// In key group pauses: how long a paste may take to show up in the input box, and
// the input box to let go of a message after Enter. Then Enter is pressed again.
const (
	pastePauses = 5
	enterPauses = 12
	enterTries  = 4
	// Codex reads a paste key by key on a Windows console, some 700 a second.
	pasteRunesPerPause = 40
	pasteLimit         = 30 * time.Second
)

// typeMessage puts msg into the input box and presses Enter. It looks at the
// screen again in between: Enter must not land in a dialog that opened meanwhile.
// In that case the text stays in the input box and only Enter is left to send.
// entered is called right before the first Enter.
func (b *LiveBackend) typeMessage(driver pty.Driver, agent core.AgentKind, msg outMessage, entered func()) (sent, pasted bool) {
	ctx := context.Background()
	command := prompt.IsSlashCommand(msg.text)
	shown := msg.pasted // the box has held the message, or cannot tell
	holds := func() bool {
		holds, known := prompt.ComposerHolds(driver.PlainText(), msg.text)
		shown = shown || holds || !known
		return holds
	}
	if !msg.pasted {
		if !prompt.ComposerReady(agent, driver.PlainText()) {
			return false, false
		}
		// Claude takes a paste for text and not for a command. In pi the list that
		// opens while a command is typed would take the Enter.
		put, pause := driver.SendText, b.cfg.KeyGroupPause
		if command && !strings.Contains(msg.text, "\n") && agent != core.AgentPi && agent != core.AgentOmp {
			put, pause = driver.Type, 2*pause
		}
		if put(msg.text) != nil {
			return false, false
		}
		// A CLI takes keys that arrive together with a paste as part of it.
		time.Sleep(pause)
		limit := (pastePauses + time.Duration(utf8.RuneCountInString(msg.text)/pasteRunesPerPause)) * b.cfg.KeyGroupPause
		waitUntil(ctx, min(limit, pasteLimit), func() bool { return holds() || shown })
	}
	// While a CLI still takes a paste in, a long one or one through a slow Windows
	// console, Enter is lost or breaks the line, and the message stays in the box as
	// if it had been sent (server-go/internal/herdr/submit.go).
	for try := range enterTries {
		screen := driver.PlainText()
		if prompt.ScreenDialog(screen) && prompt.ParsePromptForAgent(agent, screen) != nil {
			return false, true
		}
		if try == 0 {
			entered()
		}
		if driver.SendKeys("enter") != nil {
			return false, true
		}
		if command {
			return true, true // it may have opened a list, which another Enter would answer
		}
		if !shown {
			// An empty box says nothing yet: the message may still be on its way.
			waitUntil(ctx, enterPauses*b.cfg.KeyGroupPause, holds)
		}
		if waitUntil(ctx, enterPauses*b.cfg.KeyGroupPause, func() bool { return !holds() }) {
			return true, true
		}
	}
	return false, true
}

// SetPermissionMode picks the permission tier the CLI runs in.
func (b *LiveBackend) SetPermissionMode(ctx context.Context, sessionID string, mode string) error {
	return b.choose(ctx, sessionID, func(agent core.AgentKind, c *launchChoice) error {
		for _, m := range agent.PermissionModes() {
			if strings.EqualFold(strings.TrimSpace(mode), m) {
				c.permission = m
				return nil
			}
		}
		return fmt.Errorf("%s cannot be started in permission mode %q", agent.DisplayName(), mode)
	})
}

// SetModel picks the model and effort the CLI runs with; an empty one is kept.
// A CLI that is up takes them as its own command (/model, /effort) and keeps
// running, as in Alma; one that is not gets them as flags when it starts.
func (b *LiveBackend) SetModel(ctx context.Context, sessionID string, model, effort string) error {
	model, effort = strings.TrimSpace(model), strings.TrimSpace(effort)
	for _, v := range []string{model, effort} {
		if v != "" && !catalog.ValidLaunchModel(v) {
			return fmt.Errorf("%q cannot be used as a model or an effort", v)
		}
	}
	var before launchChoice
	st, driver, err := b.record(ctx, sessionID, func(agent core.AgentKind, c *launchChoice) error {
		before = *c
		if model != "" {
			c.model = model
			if effort == "" && agent == core.AgentCodex {
				c.effort = "" // codex goes back to the model's own default
			}
		}
		if effort != "" {
			c.effort = effort
		}
		return nil
	})
	if err != nil || driver == nil {
		return err
	}
	spec, ok := catalog.AgentModelSwitch(string(st.session.Agent))
	if !ok {
		return b.restart(ctx, sessionID, driver)
	}
	var commands []string
	switch {
	case spec.CombinedEffort && model != "":
		commands = []string{catalog.CodexModelCommand(model, effort)}
	default:
		if model != "" {
			commands = append(commands, spec.ModelCommand(model))
		}
		if effort != "" {
			commands = append(commands, spec.EffortCommand(effort))
		}
	}
	if err := b.typeSetting(ctx, st, driver, spec, commands); err != nil {
		b.mu.Lock()
		before.at = time.Now()
		st.live.choice = before
		st.showChoice()
		b.mu.Unlock()
		b.emit(core.SnapshotEvent{SessionID: sessionID, Kind: "sessions"})
		return err
	}
	return nil
}

// settingWait is how long a CLI may take to be ready for a settings command,
// and confirmWait how long to say that it took one.
const (
	settingWait = 3 * time.Second
	confirmWait = 2400 * time.Millisecond
)

// typeSetting types commands into a CLI that is up, one after the other. No
// message goes in between, and none of them counts as a turn.
func (b *LiveBackend) typeSetting(ctx context.Context, st *sessionState, driver pty.Driver, spec catalog.ModelSwitchSpec, commands []string) error {
	b.mu.Lock()
	if st.live.delivering {
		b.mu.Unlock()
		return ErrTurnRunning
	}
	st.live.delivering = true
	agent := st.session.Agent
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		st.live.delivering = false
		b.mu.Unlock()
	}()

	closeLimitMenu(driver)
	for _, text := range commands {
		if !waitUntil(ctx, settingWait, func() bool { return prompt.ComposerReady(agent, driver.PlainText()) }) {
			return fmt.Errorf("%s is not taking commands now; its terminal shows why", agent.DisplayName())
		}
		before := driver.PlainText()
		if sent, _ := b.typeMessage(driver, agent, outMessage{text: text}, func() {}); !sent {
			return fmt.Errorf("%s did not take %s; its terminal shows why", agent.DisplayName(), text)
		}
		if spec.NeedsScreenConfirm &&
			!waitUntil(ctx, confirmWait, func() bool { return catalog.CodexModelSwitched(before, driver.PlainText()) }) {
			return fmt.Errorf("%s did not confirm %s; its terminal shows why", agent.DisplayName(), text)
		}
	}
	return nil
}

// waitUntil asks ok until it is true, limit has passed or ctx ends.
func waitUntil(ctx context.Context, limit time.Duration, ok func() bool) bool {
	for end := time.Now().Add(limit); ; {
		if ok() {
			return true
		}
		if time.Now().After(end) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// choose changes a setting only the CLI's flags can: one that is already up here
// is started again with it and resumes its conversation.
func (b *LiveBackend) choose(ctx context.Context, sessionID string, set func(core.AgentKind, *launchChoice) error) error {
	_, driver, err := b.record(ctx, sessionID, set)
	if err != nil || driver == nil {
		return err
	}
	return b.restart(ctx, sessionID, driver)
}

func (b *LiveBackend) restart(ctx context.Context, sessionID string, driver pty.Driver) error {
	if err := driver.Close(); err != nil {
		return err
	}
	return b.Connect(ctx, sessionID)
}

// record keeps a setting the user picked, shows it, and returns the CLI that is
// still to be told, if one is up here.
func (b *LiveBackend) record(ctx context.Context, sessionID string, set func(core.AgentKind, *launchChoice) error) (*sessionState, pty.Driver, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	b.mu.Lock()
	st, ok := b.sessions[sessionID]
	if !ok {
		b.mu.Unlock()
		return nil, nil, ErrSessionNotFound
	}
	if st.session.External {
		b.mu.Unlock()
		return nil, nil, ErrRunningElsewhere
	}
	driver := st.driver
	if driver != nil && !driver.Alive() {
		driver = nil
	}
	// Another model is a way past the limit of this one.
	busy := st.session.Status == core.StatusWorking || st.session.Status == core.StatusBlocked && st.session.BlockedKind != core.BlockedUsageLimit
	if st.session.Connecting || driver != nil && busy {
		b.mu.Unlock()
		return nil, nil, ErrTurnRunning
	}
	choice := st.live.choice
	if err := set(st.session.Agent, &choice); err != nil {
		b.mu.Unlock()
		return nil, nil, err
	}
	choice.at = time.Now()
	st.live.choice = choice
	st.showChoice()
	b.mu.Unlock()
	b.emit(core.SnapshotEvent{SessionID: sessionID, Kind: "sessions"})
	return st, driver, nil
}

// MarkRead clears the unread mark of a session the user is looking at.
func (b *LiveBackend) MarkRead(sessionID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if st, ok := b.sessions[sessionID]; ok {
		st.session.Unread = false
	}
}

func lastScreenLine(plain string) string {
	lines := strings.Split(plain, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if t := strings.TrimSpace(lines[i]); t != "" {
			return core.TruncateMiddle(t, 160)
		}
	}
	return ""
}

func newUUID() string {
	var u [16]byte
	_, _ = rand.Read(u[:])
	u[6] = u[6]&0x0f | 0x40
	u[8] = u[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", u[:4], u[4:6], u[6:8], u[8:10], u[10:])
}
