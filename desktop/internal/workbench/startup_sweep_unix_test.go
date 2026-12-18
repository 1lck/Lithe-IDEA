//go:build !windows

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/processledger"
)

// unplannedKernel is the real kernel except that it cannot plan process lifecycles.
type unplannedKernel struct{ *core.Client }

func (unplannedKernel) ResolveProcessLifecycle(context.Context, string, json.RawMessage, []core.ProcessRecord) (core.ProcessPlan, error) {
	return core.ProcessPlan{}, errors.New("no plan")
}

// leftoverProcess is a process an earlier run of the app left behind: a sleep recorded in the
// preferences' ledger under kind. ended closes once it exited and was reaped.
type leftoverProcess struct {
	cmd   *exec.Cmd
	ended chan struct{}
}

func startSleepProcess(t *testing.T) *leftoverProcess {
	t.Helper()
	cmd := exec.Command("sleep", "60")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	process := &leftoverProcess{cmd: cmd, ended: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(process.ended)
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		select {
		case <-process.ended:
		case <-time.After(5 * time.Second):
			t.Error("the sleep process was not reaped")
		}
	})
	return process
}

func readLedgerRecords(t *testing.T, dir string) []processledger.Record {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, processledger.LedgerFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var records []processledger.Record
	if err := json.Unmarshal(data, &records); err != nil {
		t.Fatal(err)
	}
	return records
}

func writeLedgerRecords(t *testing.T, dir string, records []processledger.Record) {
	t.Helper()
	data, err := json.Marshal(records)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, processledger.LedgerFile), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func captureProcessRecord(t *testing.T, kind string, pid int) processledger.Record {
	t.Helper()
	scratch := t.TempDir()
	if err := processledger.Open(scratch).AddKind(kind, pid); err != nil {
		t.Fatal(err)
	}
	records := readLedgerRecords(t, scratch)
	if len(records) != 1 {
		t.Fatalf("captured records = %+v, want 1", records)
	}
	return records[0]
}

func startSiblingOwner(t *testing.T) (processledger.Record, func()) {
	t.Helper()
	proc := startSleepProcess(t)
	record := captureProcessRecord(t, processledger.KindProcess, proc.cmd.Process.Pid)
	kill := func() {
		if err := proc.cmd.Process.Kill(); err != nil {
			t.Fatal(err)
		}
		if !proc.endedWithin(5 * time.Second) {
			t.Fatal("the sibling owner process did not exit")
		}
	}
	return record, kill
}

func deadOwnerIdentity(t *testing.T) processledger.Record {
	t.Helper()
	owner, kill := startSiblingOwner(t)
	kill()
	return owner
}

func addRecordWithOwner(t *testing.T, dir, kind string, pid int, owner processledger.Record) {
	t.Helper()
	rec := captureProcessRecord(t, kind, pid)
	rec.OwnerPID = owner.PID
	rec.OwnerStarted = owner.Started
	rec.OwnerCommand = owner.Command
	records := append(readLedgerRecords(t, dir), rec)
	writeLedgerRecords(t, dir, records)
}

// startLeftoverProcess starts a sleep and records it as kind in the ledger in h's preferences
// with a dead earlier owner identity. It is killed when the test ends.
func startLeftoverProcess(t *testing.T, h *harness, kind string) *leftoverProcess {
	t.Helper()
	process := startSleepProcess(t)
	addRecordWithOwner(t, h.store.Dir(), kind, process.cmd.Process.Pid, deadOwnerIdentity(t))
	return process
}

// running reports that the process is still running after a short look.
func (p *leftoverProcess) running() bool {
	select {
	case <-p.ended:
		return false
	case <-time.After(200 * time.Millisecond):
		return true
	}
}

// endedWithin reports that the process ended within limit.
func (p *leftoverProcess) endedWithin(limit time.Duration) bool {
	select {
	case <-p.ended:
		return true
	case <-time.After(limit):
		return false
	}
}

// openLeftoverService assembles the plugin stack the way a first window does, which finds the
// leftovers in the ledger.
func openLeftoverService(t *testing.T, h *harness) {
	t.Helper()
	service, err := pluginservice.Open(core.NewClient(), h.store, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h.app.plugins = service
	if leftovers := service.StartupLeftovers(); len(leftovers) != 2 {
		t.Fatalf("the service found %+v", leftovers)
	}
}

// recordedLeftovers is what the ledger in h's preferences still holds.
func recordedLeftovers(t *testing.T, h *harness) []processledger.Record {
	t.Helper()
	records, err := processledger.Open(h.store.Dir()).Leftovers()
	if err != nil {
		t.Fatal(err)
	}
	return records
}

// awaitLeftoversSettled pumps the window until the ledger holds no leftover. A settlement
// writes the ledger before it posts its result, so the post's wake sees the write.
func awaitLeftoversSettled(t *testing.T, h *harness) {
	t.Helper()
	awaitStateWithin(t, h, 20*time.Second, "the leftovers to settle", func() bool { return len(recordedLeftovers(t, h)) == 0 })
}

// TestStartupSweepEndsWhatCoreEndsAndAsksAboutTerminals: with the default settings Core ends a
// leftover build without asking and asks about a leftover terminal; ending the terminal on the
// answer leaves nothing recorded.
func TestStartupSweepEndsWhatCoreEndsAndAsksAboutTerminals(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	build := startLeftoverProcess(t, h, processledger.KindBuild)
	terminal := startLeftoverProcess(t, h, processledger.KindTerminal)
	openLeftoverService(t, h)

	h.app.planStartupSweep()
	awaitStateWithin(t, h, 20*time.Second, "the start-up question", func() bool { return h.app.startupSweep.open })
	question := h.app.startupSweep
	if len(question.leftovers) != 1 || question.leftovers[0].PID != terminal.cmd.Process.Pid || len(question.decisions) != 1 || question.decisions[0].Action != "ask" {
		t.Fatalf("the question is %+v, want only the terminal", question)
	}
	if question.grace <= 0 {
		t.Fatalf("the plan gave no stop time: %+v", question)
	}
	if !build.endedWithin(10 * time.Second) {
		t.Fatal("Core's plan ends the build, but it still runs")
	}
	if !terminal.running() {
		t.Fatal("the terminal ended before the user answered")
	}

	h.app.settleStartupSweep(true)
	if h.app.startupSweep.open {
		t.Fatal("the question stayed open after the answer")
	}
	awaitLeftoversSettled(t, h)
	if !terminal.endedWithin(10 * time.Second) {
		t.Fatal("the answer ends the terminal, but it still runs")
	}
}

// TestStartupSweepEndsTerminalsWhenTheSettingSaysSo: the startup sweep setting ends a leftover
// terminal without a question.
func TestStartupSweepEndsTerminalsWhenTheSettingSaysSo(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.app.settings.ProcessTermination.StartupSweep = "terminate"
	build := startLeftoverProcess(t, h, processledger.KindBuild)
	terminal := startLeftoverProcess(t, h, processledger.KindTerminal)
	openLeftoverService(t, h)

	h.app.planStartupSweep()
	awaitLeftoversSettled(t, h)
	if !build.endedWithin(10*time.Second) || !terminal.endedWithin(10*time.Second) {
		t.Fatal("the plan ends both leftovers, but one still runs")
	}
	if h.app.startupSweep.open {
		t.Fatalf("the setting ends terminals, but the question opened: %+v", h.app.startupSweep)
	}
}

// TestStartupSweepAsksAboutEverythingWithoutAPlan: when Core cannot plan, every leftover is asked
// about and none is ended; keeping them forgets them and leaves them running.
func TestStartupSweepAsksAboutEverythingWithoutAPlan(t *testing.T) {
	h := newHarness(t, unplannedKernel{Client: core.NewClient()})
	build := startLeftoverProcess(t, h, processledger.KindBuild)
	terminal := startLeftoverProcess(t, h, processledger.KindTerminal)
	openLeftoverService(t, h)

	h.app.planStartupSweep()
	awaitStateWithin(t, h, 20*time.Second, "the start-up question", func() bool { return h.app.startupSweep.open })
	if question := h.app.startupSweep; len(question.leftovers) != 2 || question.decisions != nil {
		t.Fatalf("the question is %+v, want both leftovers without decisions", question)
	}
	if !build.running() || !terminal.running() {
		t.Fatal("a leftover ended without a plan or an answer")
	}

	h.app.settleStartupSweep(false)
	awaitLeftoversSettled(t, h)
	if !build.running() || !terminal.running() {
		t.Fatal("a kept leftover was ended")
	}
}

// TestStartupSweepIgnoresProcessesOwnedByLiveWindow reproduces opening a second window while an
// earlier window is still running: processes owned by the live sibling window are neither ended
// nor prompted as leftovers, and are only swept once that sibling window exits.
func TestStartupSweepIgnoresProcessesOwnedByLiveWindow(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	owner, killOwner := startSiblingOwner(t)
	build := startSleepProcess(t)
	terminal := startSleepProcess(t)
	addRecordWithOwner(t, h.store.Dir(), processledger.KindBuild, build.cmd.Process.Pid, owner)
	addRecordWithOwner(t, h.store.Dir(), processledger.KindTerminal, terminal.cmd.Process.Pid, owner)

	service, err := pluginservice.Open(core.NewClient(), h.store, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h.app.plugins = service
	if leftovers := service.StartupLeftovers(); len(leftovers) != 0 {
		t.Fatalf("live window processes reported as leftovers: %+v", leftovers)
	}
	h.app.planStartupSweep()
	if h.app.startupSweep.open {
		t.Fatalf("start-up question opened for live window processes: %+v", h.app.startupSweep)
	}
	if !build.running() || !terminal.running() {
		t.Fatal("a live window's child process was ended")
	}
	if records := readLedgerRecords(t, h.store.Dir()); len(records) != 2 {
		t.Fatalf("ledger records = %+v, want both kept while owner is alive", records)
	}

	killOwner()
	openLeftoverService(t, h)
	h.app.planStartupSweep()
	awaitStateWithin(t, h, 20*time.Second, "the start-up question", func() bool { return h.app.startupSweep.open })
	if len(h.app.startupSweep.leftovers) != 1 || h.app.startupSweep.leftovers[0].PID != terminal.cmd.Process.Pid {
		t.Fatalf("the question is %+v, want only the crashed window's terminal", h.app.startupSweep)
	}
	if !build.endedWithin(10 * time.Second) {
		t.Fatal("crashed window's build was not ended")
	}
	h.app.settleStartupSweep(true)
	awaitLeftoversSettled(t, h)
	if !terminal.endedWithin(10 * time.Second) {
		t.Fatal("crashed window's terminal was not ended")
	}
	if records := readLedgerRecords(t, h.store.Dir()); len(records) != 0 {
		t.Fatalf("ledger still holds settled records: %+v", records)
	}
}

// TestStartupSweepKeepsLiveWindowProcessesWhileSweepingCrashedOnes checks that live-window
// records stay untouched in the ledger while crashed-window and legacy unowned leftovers are swept.
func TestStartupSweepKeepsLiveWindowProcessesWhileSweepingCrashedOnes(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	liveOwner, _ := startSiblingOwner(t)
	deadOwner := deadOwnerIdentity(t)

	liveBuild := startSleepProcess(t)
	liveTerm := startSleepProcess(t)
	addRecordWithOwner(t, h.store.Dir(), processledger.KindBuild, liveBuild.cmd.Process.Pid, liveOwner)
	addRecordWithOwner(t, h.store.Dir(), processledger.KindTerminal, liveTerm.cmd.Process.Pid, liveOwner)

	deadBuild := startSleepProcess(t)
	deadTerm := startSleepProcess(t)
	addRecordWithOwner(t, h.store.Dir(), processledger.KindBuild, deadBuild.cmd.Process.Pid, deadOwner)
	addRecordWithOwner(t, h.store.Dir(), processledger.KindTerminal, deadTerm.cmd.Process.Pid, deadOwner)

	legacyTerm := startSleepProcess(t)
	addRecordWithOwner(t, h.store.Dir(), processledger.KindTerminal, legacyTerm.cmd.Process.Pid, processledger.Record{})

	service, err := pluginservice.Open(core.NewClient(), h.store, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h.app.plugins = service
	if leftovers := service.StartupLeftovers(); len(leftovers) != 3 {
		t.Fatalf("StartupLeftovers = %+v, want 3 dead/legacy leftovers", leftovers)
	}

	h.app.planStartupSweep()
	awaitStateWithin(t, h, 20*time.Second, "the start-up question", func() bool { return h.app.startupSweep.open })
	var askedPIDs []int
	for _, rec := range h.app.startupSweep.leftovers {
		askedPIDs = append(askedPIDs, rec.PID)
	}
	slices.Sort(askedPIDs)
	wantAsked := []int{deadTerm.cmd.Process.Pid, legacyTerm.cmd.Process.Pid}
	slices.Sort(wantAsked)
	if !slices.Equal(askedPIDs, wantAsked) {
		t.Fatalf("asked PIDs = %v, want %v", askedPIDs, wantAsked)
	}
	if !deadBuild.endedWithin(10 * time.Second) {
		t.Fatal("crashed window's build was not ended")
	}
	if !liveBuild.running() || !liveTerm.running() || !deadTerm.running() || !legacyTerm.running() {
		t.Fatal("a process ended unexpectedly before confirmation")
	}

	h.app.settleStartupSweep(true)
	awaitLeftoversSettled(t, h)
	if !deadTerm.endedWithin(10*time.Second) || !legacyTerm.endedWithin(10*time.Second) {
		t.Fatal("confirmed dead/legacy terminals were not ended")
	}
	if !liveBuild.running() || !liveTerm.running() {
		t.Fatal("live window's processes were ended")
	}
	remaining := readLedgerRecords(t, h.store.Dir())
	var remainingPIDs []int
	for _, rec := range remaining {
		remainingPIDs = append(remainingPIDs, rec.PID)
	}
	slices.Sort(remainingPIDs)
	wantRemaining := []int{liveBuild.cmd.Process.Pid, liveTerm.cmd.Process.Pid}
	slices.Sort(wantRemaining)
	if !slices.Equal(remainingPIDs, wantRemaining) {
		t.Fatalf("remaining ledger PIDs = %v, want live window's %v", remainingPIDs, wantRemaining)
	}
}
