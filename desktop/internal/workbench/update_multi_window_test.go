package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/cli"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app/singleinstance"
)

// fakeUpdateBus stands in for the single-instance transport the windows reach each other on:
// a claim registers the inbox's handler, a send hands the arguments to the registered handler.
type fakeUpdateBus struct {
	mu       sync.Mutex
	handlers map[string]func(singleinstance.Launch)
}

func newFakeUpdateBus() *fakeUpdateBus {
	return &fakeUpdateBus{handlers: map[string]func(singleinstance.Launch){}}
}

func (b *fakeUpdateBus) instance(id string, args []string, onLaunch func(singleinstance.Launch)) (*singleinstance.Instance, bool, error) {
	b.mu.Lock()
	handler := b.handlers[id]
	if args != nil {
		b.mu.Unlock()
		if handler == nil {
			// Nobody listens at that inbox: the caller claims it, as the real one does.
			return nil, true, nil
		}
		handler(singleinstance.Launch{Args: args})
		return nil, false, nil
	}
	if handler != nil {
		b.mu.Unlock()
		return nil, false, nil
	}
	b.handlers[id] = onLaunch
	b.mu.Unlock()
	return nil, true, nil
}

// send hands args to the inbox id, failing the test when nobody listens there.
func (b *fakeUpdateBus) send(t *testing.T, id string, args []string) {
	t.Helper()
	b.mu.Lock()
	handler := b.handlers[id]
	b.mu.Unlock()
	if handler == nil {
		t.Fatalf("nobody listens at %q", id)
	}
	handler(singleinstance.Launch{Args: args})
}

func replaceUpdateInstance(t *testing.T, bus *fakeUpdateBus) {
	t.Helper()
	previous := updateInstance
	updateInstance = bus.instance
	t.Cleanup(func() { updateInstance = previous })
}

func replaceUpdateProcessAlive(t *testing.T, alive func(pid int, started, command string) bool) {
	t.Helper()
	previous := updateProcessAlive
	updateProcessAlive = alive
	t.Cleanup(func() { updateProcessAlive = previous })
}

// writeUpdateRecord writes the registration file of one running window into dir.
func writeUpdateRecord(t *testing.T, dir string, record updateWindowRecord) {
	t.Helper()
	path := filepath.Join(dir, updateWindowsDir)
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, record.Token+".json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// updateToken is a token of the shape rand.Text writes.
func updateToken(letter string) string { return strings.Repeat(letter, 26) }

// TestUpdateClosesOtherWindowsAndReopensThem offers an update while another window runs: the
// installing window sends it a close request, waits for its answer and its process to end,
// records both windows in the reopen list, and only then runs the installer.
func TestUpdateClosesOtherWindowsAndReopensThem(t *testing.T) {
	fakes := installFakes(t)
	source := &fakeUpdateSource{feed: updateFeed("0.8.0"), archive: updateFile(t, "lithe.zip")}
	h, _ := newDeltaHarness(t, source)
	a := h.app

	bus := newFakeUpdateBus()
	replaceUpdateInstance(t, bus)
	ownToken, otherToken := updateToken("A"), updateToken("B")
	ownInbox := cli.UpdateWindowID(h.store.Dir(), "", ownToken)
	otherInbox := cli.UpdateWindowID(h.store.Dir(), "", otherToken)
	a.updateInbox = &updateWindowInbox{token: ownToken, id: ownInbox}
	writeUpdateRecord(t, h.store.Dir(), updateWindowRecord{
		Token: otherToken, Inbox: otherInbox, PID: 4242, Started: "started", Command: "lithe",
	})
	otherDir := t.TempDir()
	var alive atomic.Bool
	alive.Store(true)
	replaceUpdateProcessAlive(t, func(pid int, started, command string) bool {
		return pid == 4242 && started == "started" && command == "lithe" && alive.Load()
	})
	bus.handlers[otherInbox] = func(l singleinstance.Launch) {
		token, reply, ok := parseUpdateCloseRequest(l.Args)
		if !ok || token != otherToken {
			t.Errorf("close request %q was not accepted", l.Args)
			return
		}
		payload, err := json.Marshal(updateCloseAnswer{
			Token: token, Closed: true,
			Spec: updateWindowSpec{Projects: []string{otherDir}, Active: otherDir},
		})
		if err != nil {
			t.Errorf("marshal answer: %v", err)
			return
		}
		alive.Store(false)
		bus.send(t, reply, []string{string(payload)})
	}

	a.checkForUpdates(true)
	h.await("the available version", func() bool { return a.updateStatus().Available == "0.8.0" })
	ownDir := t.TempDir()
	h.open(ownDir)
	a.updateNow()
	h.await("the install", func() bool { _, _, _, _, quits := fakes.state(); return quits == 1 })

	if _, _, installs, _, _ := fakes.state(); len(installs) != 1 {
		t.Fatalf("installed %d times, want once", len(installs))
	}
	var list updateReopenList
	found, err := h.store.Load(updateReopenFile, &list)
	if err != nil || !found {
		t.Fatalf("reopen list: found=%v err=%v, want it written before the install", found, err)
	}
	if len(list.Windows) != 2 || !list.Windows[0].Primary || list.Windows[1].Primary {
		t.Fatalf("reopen list %+v, want the installing window first, marked primary, and the other after it", list)
	}
	if got := list.Windows[0]; got.Active != ownDir || len(got.Projects) != 1 || got.Projects[0] != ownDir {
		t.Fatalf("installing window spec %+v, want its project %s read before the tabs closed", got, ownDir)
	}
	if got := list.Windows[1]; got.Active != otherDir || len(got.Projects) != 1 || got.Projects[0] != otherDir {
		t.Fatalf("other window spec %+v, want %s", got, otherDir)
	}
}

// TestUpdateStopsWhenAnotherWindowStaysOpen has the other window answer that it stayed open
// (the user kept an unsaved file): the installer does not run, no reopen list is written, and
// the dialog says why.
func TestUpdateStopsWhenAnotherWindowStaysOpen(t *testing.T) {
	fakes := installFakes(t)
	source := &fakeUpdateSource{feed: updateFeed("0.8.0"), archive: updateFile(t, "lithe.zip")}
	h, _ := newDeltaHarness(t, source)
	a := h.app

	bus := newFakeUpdateBus()
	replaceUpdateInstance(t, bus)
	ownToken, otherToken := updateToken("A"), updateToken("B")
	otherInbox := cli.UpdateWindowID(h.store.Dir(), "", otherToken)
	a.updateInbox = &updateWindowInbox{token: ownToken, id: cli.UpdateWindowID(h.store.Dir(), "", ownToken)}
	writeUpdateRecord(t, h.store.Dir(), updateWindowRecord{
		Token: otherToken, Inbox: otherInbox, PID: 4242, Started: "started", Command: "lithe",
	})
	replaceUpdateProcessAlive(t, func(pid int, _, _ string) bool { return pid == 4242 })
	bus.handlers[otherInbox] = func(l singleinstance.Launch) {
		token, reply, ok := parseUpdateCloseRequest(l.Args)
		if !ok {
			t.Errorf("close request %q was not accepted", l.Args)
			return
		}
		payload, err := json.Marshal(updateCloseAnswer{Token: token, Closed: false})
		if err != nil {
			t.Errorf("marshal answer: %v", err)
			return
		}
		bus.send(t, reply, []string{string(payload)})
	}

	a.checkForUpdates(true)
	h.await("the available version", func() bool { return a.updateStatus().Available == "0.8.0" })
	a.updateNow()
	h.await("the failure", func() bool { return a.updateStatus().Failure != "" })

	status := a.updateStatus()
	if status.Installing {
		t.Fatal("the update still says it is installing after another window stayed open")
	}
	if want := i18n.Shared(a.language(), "desktop.updates.otherWindowsOpen"); status.Failure != want {
		t.Fatalf("failure %q, want %q", status.Failure, want)
	}
	if _, _, installs, _, quits := fakes.state(); len(installs) != 0 || quits != 0 {
		t.Fatalf("installed %d times and quit %d times, want neither while another window is open", len(installs), quits)
	}
	var list updateReopenList
	if found, err := h.store.Load(updateReopenFile, &list); err != nil || found {
		t.Fatalf("reopen list found=%v err=%v, want none written", found, err)
	}
}

// TestOtherUpdateWindowsSkipsOwnDeadAndUnreadableRecords reads the registrations: this
// window's own is skipped, a dead process's file is removed, an unreadable one is removed, and
// only a live window is returned.
func TestOtherUpdateWindowsSkipsOwnDeadAndUnreadableRecords(t *testing.T) {
	h, _ := newDeltaHarness(t, &fakeUpdateSource{})
	a := h.app
	ownToken := updateToken("A")
	deadToken, liveToken := updateToken("B"), updateToken("C")
	writeUpdateRecord(t, h.store.Dir(), updateWindowRecord{Token: ownToken, Inbox: "own", PID: 1, Started: "s", Command: "c"})
	writeUpdateRecord(t, h.store.Dir(), updateWindowRecord{Token: deadToken, Inbox: "dead", PID: 2, Started: "s", Command: "c"})
	writeUpdateRecord(t, h.store.Dir(), updateWindowRecord{Token: liveToken, Inbox: "live", PID: 3, Started: "s", Command: "c"})
	corrupt := filepath.Join(h.store.Dir(), updateWindowsDir, updateToken("D")+".json")
	if err := os.WriteFile(corrupt, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	replaceUpdateProcessAlive(t, func(pid int, _, _ string) bool { return pid == 3 })

	records, err := a.otherUpdateWindows(context.Background(), h.store, &updateWindowInbox{token: ownToken})
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].Token != liveToken || records[0].Inbox != "live" {
		t.Fatalf("other windows %+v, want only the live window %s", records, liveToken)
	}
	if _, err := os.Stat(filepath.Join(h.store.Dir(), updateWindowsDir, deadToken+".json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the dead window's record is still there: %v", err)
	}
	if _, err := os.Stat(corrupt); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the unreadable record is still there: %v", err)
	}
}

// TestRestoreStartupProjectsOpensOtherWindows reads the reopen list a new version starts with:
// the list is removed, a window is started for each other window that still has its folder or
// document, and one whose folder is gone is left out.
func TestRestoreStartupProjectsOpensOtherWindows(t *testing.T) {
	h, _ := newDeltaHarness(t, &fakeUpdateSource{})
	a := h.app
	dir := t.TempDir()
	file := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(file, []byte("note"), 0o600); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(t.TempDir(), "gone")
	list := updateReopenList{Windows: []updateWindowSpec{
		{Primary: true},
		{Projects: []string{dir}, Active: dir},
		{File: file},
		{Projects: []string{missing}},
	}}
	data, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.store.WriteFile(updateReopenFile, data); err != nil {
		t.Fatal(err)
	}
	var launched [][]string
	previous := launchUpdateClient
	launchUpdateClient = func(args ...string) error {
		launched = append(launched, args)
		return nil
	}
	t.Cleanup(func() { launchUpdateClient = previous })

	a.restoreStartupProjects()
	h.settle()

	if _, err := os.Stat(h.store.Path(updateReopenFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the reopen list is still there: %v", err)
	}
	want := [][]string{{"--", dir}, {"--", file}}
	if !reflect.DeepEqual(launched, want) {
		t.Fatalf("launched %v, want %v", launched, want)
	}
}

// TestCloseForUpdateAnswersAndQuits is the other window's side: it closes its projects, answers
// the installing window with what it had open, and quits.
func TestCloseForUpdateAnswersAndQuits(t *testing.T) {
	fakes := installFakes(t)
	h, _ := newDeltaHarness(t, &fakeUpdateSource{})
	a := h.app
	bus := newFakeUpdateBus()
	replaceUpdateInstance(t, bus)
	ownToken := updateToken("C")
	a.updateInbox = &updateWindowInbox{token: ownToken, id: "own"}
	replyID := updateCloseReply + updateToken("D")
	answers := make(chan updateCloseAnswer, 1)
	bus.handlers[replyID] = func(l singleinstance.Launch) {
		if len(l.Args) != 1 {
			t.Errorf("answer %q, want one argument", l.Args)
			return
		}
		var answer updateCloseAnswer
		if err := json.Unmarshal([]byte(l.Args[0]), &answer); err != nil {
			t.Errorf("decode answer: %v", err)
			return
		}
		answers <- answer
	}

	a.closeForUpdate(ownToken, replyID)
	h.settle()

	select {
	case answer := <-answers:
		if !answer.Closed || answer.Token != ownToken || answer.Spec.Primary {
			t.Fatalf("answer %+v, want the window closed and its token echoed", answer)
		}
	default:
		t.Fatal("the closing window sent no answer")
	}
	if _, _, _, _, quits := fakes.state(); quits != 1 {
		t.Fatalf("quit %d times, want once", quits)
	}
}
