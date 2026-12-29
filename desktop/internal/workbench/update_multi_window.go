package workbench

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/atomicfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/buildinfo"
	"github.com/1lck/Lithe-IDEA/desktop/internal/cli"
	"github.com/1lck/Lithe-IDEA/desktop/internal/filelock"
	"github.com/1lck/Lithe-IDEA/desktop/internal/processledger"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app/singleinstance"
)

// Every Lithe window is a process of its own (launchClient), and each has its own updater, so
// a window that installs an update must first close the others: the installer replaces the
// executable the other windows still hold and running, and the restarted version would open
// only the one window the installer started. While a window runs it therefore claims an update
// inbox (startUpdateInbox) and registers it under the preferences directory; the window that
// installs reads those registrations, sends each other window a close request on its inbox,
// waits for its answer and for its process to end, and writes the list of windows it closed
// (update-reopen.json) before it runs the installer. The restarted version reads that list at
// start-up, opens the projects of the window it replaced and starts a window for each of the
// others (restoreStartupProjects). A start with no list restores the workspace session as
// before, and a window with no other window running never touches any of this.

const (
	// updateWindowsDir holds one registration file per running window under the preferences
	// directory, naming the update inbox the other windows can ask it to close at.
	updateWindowsDir = "update-windows"
	// updateReopenFile lists the windows an update closed, for the new version to open again.
	updateReopenFile = "update-reopen.json"
	// updateInstallLockFile is held by the window installing an update, so a second window
	// clicking Update at the same moment neither closes windows nor starts an installer of
	// its own.
	updateInstallLockFile = "update-install.lock"
	// updateCloseRequest marks the arguments a window sends another window's update inbox.
	updateCloseRequest = "--lithe-update-close-v1"
	// updateCloseReply prefixes the private reply inbox a closing window answers the request on.
	updateCloseReply = "app.lithe.update.close.reply.v1\x00"
	// updateWindowWait bounds how long the installing window waits for the other windows to
	// close: a window with unsaved files shows its own prompt, which the user has to answer.
	updateWindowWait = 60 * time.Second
	// updateWindowMargin is how much longer the background task may run than the wait itself.
	updateWindowMargin = 5 * time.Second
	// updateWindowPoll is how often the installing window checks whether a closed window's
	// process has ended.
	updateWindowPoll = 50 * time.Millisecond
)

var (
	// errUpdateWindowsOpen reports that another Lithe window stayed open for the update.
	errUpdateWindowsOpen = errors.New("another Lithe window stayed open for the update")
	// errUpdateAlreadyInstalling reports that another Lithe window is already installing one.
	errUpdateAlreadyInstalling = errors.New("another Lithe window is already installing the update")

	// updateInstance reaches another window's inbox, or claims this window's own; a test
	// replaces it with an in-memory bus.
	updateInstance = singleinstance.SingleInstance
	// updateProcessAlive reports whether a recorded window process is still running; a test
	// replaces it.
	updateProcessAlive = processledger.Alive
	// launchUpdateClient starts another window named by the reopen list; a test replaces it.
	launchUpdateClient = launchClientArgs
)

// updateWindowInbox is the update inbox of one window process: its token, the single-instance
// address the other windows send close requests to, and the registration file that names it.
type updateWindowInbox struct {
	token string
	id    string
	claim *singleinstance.Instance
	path  string
}

// updateWindowRecord is what update-windows/<token>.json holds: the inbox to reach the window
// at, and the process to wait for before the installer runs.
type updateWindowRecord struct {
	Token   string `json:"token"`
	Inbox   string `json:"inbox"`
	PID     int    `json:"pid"`
	Started string `json:"started"`
	Command string `json:"command"`
}

// updateWindowSpec is what one window had open, for the new version to open again.
type updateWindowSpec struct {
	// Primary marks the window that installed the update: the restarted process is its window.
	Primary  bool     `json:"primary,omitempty"`
	Projects []string `json:"projects,omitempty"`
	Active   string   `json:"active,omitempty"`
	// File is the document of a single-file window.
	File string `json:"file,omitempty"`
}

// updateReopenList is update-reopen.json: the windows the update closed.
type updateReopenList struct {
	Windows []updateWindowSpec `json:"windows"`
}

// updateCloseAnswer is what a window answers a close request: whether it closed, and what it
// had open so the new version can reopen it.
type updateCloseAnswer struct {
	Token  string           `json:"token"`
	Closed bool             `json:"closed"`
	Spec   updateWindowSpec `json:"spec,omitempty"`
}

// startUpdateInbox registers this window for the close requests of the other windows while it
// runs: it claims the inbox its token names and writes the registration file that tells the
// other windows the inbox and the process to wait for. It runs when the window opens; a window
// that cannot claim its inbox runs as before and simply is not asked to close.
func (a *App) startUpdateInbox() {
	if a.store == nil || a.documentOnly || a.updateInbox != nil {
		return
	}
	token := rand.Text()
	build := ""
	if buildinfo.Development {
		build = cli.DevelopmentBuild()
	}
	id := cli.UpdateWindowID(a.store.Dir(), build, token)
	claim, primary, err := updateInstance(id, nil, func(l singleinstance.Launch) {
		a.receiveUpdateClose(l.Args)
	})
	if err != nil {
		a.operationFailed("update_window_inbox", err)
		return
	}
	if !primary {
		// Another window already claimed this token; the window still runs without an inbox.
		a.operationFailed("update_window_inbox", errors.New("update inbox is already claimed"))
		claim.Close()
		return
	}
	dir := filepath.Join(a.store.Dir(), updateWindowsDir)
	pid, started, command, ok := processledger.Self()
	if !ok {
		a.operationFailed("update_window_inbox", errors.New("cannot identify this process"))
		claim.Close()
		return
	}
	record := updateWindowRecord{Token: token, Inbox: id, PID: pid, Started: started, Command: command}
	data, err := json.Marshal(record)
	if err == nil {
		err = os.MkdirAll(dir, 0o700)
	}
	if err == nil {
		err = atomicfile.Write(filepath.Join(dir, token+".json"), data, 0o600)
	}
	if err != nil {
		a.operationFailed("update_window_inbox", err)
		claim.Close()
		return
	}
	a.updateInbox = &updateWindowInbox{token: token, id: id, claim: claim, path: filepath.Join(dir, token+".json")}
}

// stopUpdateInbox withdraws this window from the other windows' update coordination once its
// window loop ends, so no close request is sent to a window that is going away.
func (a *App) stopUpdateInbox() {
	inbox := a.updateInbox
	a.updateInbox = nil
	if inbox == nil {
		return
	}
	if err := os.Remove(inbox.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		a.operationFailed("update_window_inbox", err)
	}
	inbox.claim.Close()
}

// receiveUpdateClose takes one close request from the inbox goroutine and hands it to the
// window thread. Any process of this user can send arguments, so the request is read strictly:
// only this protocol with a well-formed token and reply inbox is taken.
func (a *App) receiveUpdateClose(args []string) {
	token, reply, ok := parseUpdateCloseRequest(args)
	if !ok {
		return
	}
	a.post(func(a *App) { a.closeForUpdate(token, reply) })
}

// parseUpdateCloseRequest reads the arguments of a close request: the marker, the nonce the
// reply inbox is named by, the reply inbox, and the token of the window asked to close.
func parseUpdateCloseRequest(args []string) (token, reply string, ok bool) {
	if len(args) != 4 || args[0] != updateCloseRequest {
		return "", "", false
	}
	token, reply = args[3], args[2]
	if !validUpdateToken(token) || !strings.HasPrefix(reply, updateCloseReply) {
		return "", "", false
	}
	if !validUpdateToken(strings.TrimPrefix(reply, updateCloseReply)) {
		return "", "", false
	}
	return token, reply, true
}

// validUpdateToken reports whether token is a random token as rand.Text writes them, which is
// also the shape the theme selection handoff checks.
func validUpdateToken(token string) bool {
	if len(token) < 26 || len(token) > 64 {
		return false
	}
	for _, ch := range token {
		if !strings.ContainsRune("ABCDEFGHIJKLMNOPQRSTUVWXYZ234567", ch) {
			return false
		}
	}
	return true
}

// closeForUpdate closes this window as another window installing an update asked: every
// project tab closes the way quitting closes it, the answer carries what the window had open
// for the new version to reopen, and the application then quits. A user who keeps a tab from
// closing keeps the window open, and the answer says so.
func (a *App) closeForUpdate(token, reply string) {
	if a.sessions == nil {
		a.answerUpdateClose(token, reply, true, a.updateWindowSpec())
		a.quitForUpdate()
		return
	}
	if a.sessions.closing {
		// A close is already running, from this request or the user; the first answer stands.
		return
	}
	spec := a.updateWindowSpec()
	a.sessions.closeAllWithCancel(func() {
		a.answerUpdateClose(token, reply, true, spec)
		a.quitForUpdate()
	}, func() {
		a.answerUpdateClose(token, reply, false, updateWindowSpec{})
	})
}

// answerUpdateClose sends the answer of this window to the installing window's reply inbox.
func (a *App) answerUpdateClose(token, reply string, closed bool, spec updateWindowSpec) {
	spec.Primary = false
	payload, err := json.Marshal(updateCloseAnswer{Token: token, Closed: closed, Spec: spec})
	if err != nil {
		a.operationFailed("update_window_close", err)
		return
	}
	claim, primary, err := updateInstance(reply, []string{string(payload)}, func(singleinstance.Launch) {})
	if err != nil {
		a.operationFailed("update_window_close", err)
		return
	}
	if primary {
		// The installing window stopped waiting: nothing reads the answer.
		claim.Close()
	}
}

// quitForUpdate ends the application once the close answer was sent.
func (a *App) quitForUpdate() {
	if quit := updateQuit(a); quit != nil {
		quit()
	}
}

// updateWindowSpec is what this window has open, for the new version to open again.
func (a *App) updateWindowSpec() updateWindowSpec {
	if a.documentOnly {
		if a.project != nil && a.project.standalone && a.project.remote == nil {
			return updateWindowSpec{File: filepath.Join(a.project.root, a.project.name)}
		}
		return updateWindowSpec{}
	}
	if a.sessions == nil {
		return updateWindowSpec{}
	}
	session := a.sessions.captureWorkspaceSession()
	return updateWindowSpec{Projects: session.Projects, Active: session.Active}
}

// closeOtherWindowsForUpdate asks every other Lithe window to close for the update, waits for
// their processes to end, and writes the list of windows the new version opens again. It runs
// off the window thread; apply runs on it with the failure, nil when the installer may run.
func (a *App) closeOtherWindowsForUpdate(own updateWindowSpec, apply func(*App, error)) {
	prefs, inbox := a.store, a.updateInbox
	own.Primary = true
	a.background(nil, updateWindowWait+updateWindowMargin, func(ctx context.Context) func(*App) {
		var err error
		if prefs != nil && inbox != nil {
			err = a.coordinateUpdateWindows(ctx, prefs, inbox, own)
		}
		return func(a *App) { apply(a, err) }
	})
}

// coordinateUpdateWindows closes the other windows of this user for the update and records the
// reopen list. It reports nil when there was no other window, when every other window closed
// and ended, and errUpdateWindowsOpen when one stayed open.
func (a *App) coordinateUpdateWindows(ctx context.Context, prefs *store.Store, inbox *updateWindowInbox, own updateWindowSpec) error {
	targets, err := a.otherUpdateWindows(ctx, prefs, inbox)
	if err != nil {
		return err
	}
	if len(targets) == 0 {
		return nil
	}
	if err := os.MkdirAll(prefs.Dir(), 0o755); err != nil {
		return err
	}
	unlock, err := filelock.TryAcquire(prefs.Path(updateInstallLockFile))
	if err != nil {
		if errors.Is(err, filelock.ErrBusy) {
			return errUpdateAlreadyInstalling
		}
		return err
	}
	defer func() {
		if unlockErr := unlock(); unlockErr != nil {
			a.backgroundFailedIn(ctx, "update_install_lock", unlockErr)
		}
	}()
	nonce := rand.Text()
	replyID := updateCloseReply + nonce
	answers := make(chan updateCloseAnswer, len(targets))
	replyClaim, primary, err := updateInstance(replyID, nil, func(l singleinstance.Launch) {
		if len(l.Args) != 1 {
			return
		}
		var answer updateCloseAnswer
		if err := json.Unmarshal([]byte(l.Args[0]), &answer); err != nil {
			return
		}
		select {
		case answers <- answer:
		default:
		}
	})
	if err != nil {
		return err
	}
	if !primary {
		replyClaim.Close()
		return errors.New("the update reply inbox is already claimed")
	}
	defer replyClaim.Close()
	remaining := map[string]updateWindowRecord{}
	for _, target := range targets {
		claim, primary, err := updateInstance(target.Inbox, []string{updateCloseRequest, nonce, replyID, target.Token}, func(singleinstance.Launch) {})
		if err != nil {
			return err
		}
		if primary {
			// Nobody listens at that inbox: the window is gone, and its file is stale.
			claim.Close()
			if removeErr := os.Remove(filepath.Join(prefs.Dir(), updateWindowsDir, target.Token+".json")); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
				a.backgroundFailedIn(ctx, "update_window_record", removeErr)
			}
			continue
		}
		remaining[target.Token] = target
	}
	if len(remaining) == 0 {
		return nil
	}
	deadlineAt := time.Now().Add(updateWindowWait)
	deadline := time.NewTimer(updateWindowWait)
	defer deadline.Stop()
	specs := make([]updateWindowSpec, 0, len(remaining))
	for len(remaining) > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return errUpdateWindowsOpen
		case answer := <-answers:
			target, ok := remaining[answer.Token]
			if !ok {
				continue
			}
			delete(remaining, answer.Token)
			if !answer.Closed {
				return errUpdateWindowsOpen
			}
			if err := waitUpdateWindowGone(ctx, target, deadlineAt); err != nil {
				return err
			}
			specs = append(specs, answer.Spec)
		}
	}
	data, err := json.Marshal(updateReopenList{Windows: append([]updateWindowSpec{own}, specs...)})
	if err != nil {
		return err
	}
	return prefs.WriteFile(updateReopenFile, data)
}

// otherUpdateWindows reads the windows running now besides this one from their registration
// files, dropping the files of processes that have ended.
func (a *App) otherUpdateWindows(ctx context.Context, prefs *store.Store, inbox *updateWindowInbox) ([]updateWindowRecord, error) {
	dir := filepath.Join(prefs.Dir(), updateWindowsDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var records []updateWindowRecord
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				a.backgroundFailedIn(ctx, "update_window_record", err)
			}
			continue
		}
		var record updateWindowRecord
		invalid := json.Unmarshal(data, &record)
		if invalid == nil && (!validUpdateToken(record.Token) || record.Inbox == "") {
			// The token names the record's own file and the inbox is where a close request
			// goes: both must have the shape this version writes.
			invalid = errors.New("update window record is invalid")
		}
		if invalid != nil {
			// Not a record this version wrote: it names no inbox to reach.
			a.backgroundFailedIn(ctx, "update_window_record", invalid)
			if removeErr := os.Remove(path); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
				a.backgroundFailedIn(ctx, "update_window_record", removeErr)
			}
			continue
		}
		if record.Token == inbox.token {
			continue
		}
		if !updateProcessAlive(record.PID, record.Started, record.Command) {
			if removeErr := os.Remove(path); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
				a.backgroundFailedIn(ctx, "update_window_record", removeErr)
			}
			continue
		}
		records = append(records, record)
	}
	return records, nil
}

// waitUpdateWindowGone waits until the process of a window that answered it is closing has
// ended, so the installer does not replace files that window still holds.
func waitUpdateWindowGone(ctx context.Context, record updateWindowRecord, deadline time.Time) error {
	ticker := time.NewTicker(updateWindowPoll)
	defer ticker.Stop()
	for updateProcessAlive(record.PID, record.Started, record.Command) {
		if !time.Now().Before(deadline) {
			return errUpdateWindowsOpen
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
	return nil
}

// restoreStartupProjects reopens what the update closed: the projects of the window it
// replaced in this window, and a window for each other window that was open. After an ordinary
// start, with no reopen list, it restores the last workspace session as before.
func (a *App) restoreStartupProjects() {
	prefs, kernel := a.store, a.kernel
	if prefs == nil || kernel == nil {
		return
	}
	a.background(nil, updateWindowWait, func(ctx context.Context) func(*App) {
		var list updateReopenList
		found, err := prefs.Load(updateReopenFile, &list)
		if err != nil {
			a.backgroundFailedIn(ctx, "update_reopen", documentLogError(err))
			return func(a *App) { a.restoreWorkspaceSession() }
		}
		if !found || len(list.Windows) == 0 {
			return func(a *App) { a.restoreWorkspaceSession() }
		}
		if err := prefs.Remove(updateReopenFile); err != nil {
			a.backgroundFailedIn(ctx, "update_reopen", documentLogError(err))
		}
		projects, active, windows := updateReopenPlan(list)
		for _, args := range windows {
			if err := launchUpdateClient(args...); err != nil {
				a.backgroundFailedIn(ctx, "update_reopen", err)
			}
		}
		return func(a *App) {
			if len(projects) == 0 || a.sessions == nil || a.sessions.closing || len(a.sessions.list) > 1 || a.project != nil || a.openingRoot != "" {
				return
			}
			a.sessions.restoreProjects(projects, active)
		}
	})
}

// updateReopenPlan reads the reopen list: the existing projects of the window the update
// replaced, and the arguments of each other window to open again. A path that no longer exists
// is left out rather than failing the start.
func updateReopenPlan(list updateReopenList) (projects []string, active string, windows [][]string) {
	seen := map[string]bool{}
	for _, spec := range list.Windows {
		if spec.Primary {
			for _, path := range spec.Projects {
				if path == "" || seen[path] || !existingDir(path) {
					continue
				}
				seen[path] = true
				projects = append(projects, path)
			}
			if existingDir(spec.Active) {
				active = spec.Active
			}
			continue
		}
		path := spec.File
		if path == "" {
			path = spec.Active
		}
		if path == "" && len(spec.Projects) > 0 {
			path = spec.Projects[0]
		}
		if path == "" || !existingPath(path) {
			continue
		}
		windows = append(windows, []string{"--", path})
	}
	return projects, active, windows
}

// existingDir reports whether path is a folder that still exists.
func existingDir(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// existingPath reports whether path still exists, as a folder or a file.
func existingPath(path string) bool {
	if path == "" {
		return false
	}
	_, err := os.Stat(path)
	return err == nil
}
