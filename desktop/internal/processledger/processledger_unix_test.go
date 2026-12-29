//go:build !windows

package processledger

import (
	"bufio"
	"context"
	"errors"
	"os"
	"os/exec"
	ossignal "os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

// helperMode names, in the environment, what TestLedgerHelper does when the tests start this
// test binary as a leftover process.
const (
	helperMode          = "LITHE_TEST_PROCESS_LEDGER"
	helperLedgerDirEnv  = "LITHE_TEST_LEDGER_DIR"
	helperLedgerPIDEnv  = "LITHE_TEST_LEDGER_PID"
	helperLedgerKindEnv = "LITHE_TEST_LEDGER_KIND"
)

// TestLedgerHelper is the leftover process the tests end. "trap-term" exits as soon as it is
// asked to stop; "ignore-term" ignores the request and runs until it is killed; "record-and-wait"
// records the target PID into the test ledger as its own owned child and stays alive until stopped.
// Each prints a line once it is ready, so the test knows when to proceed.
func TestLedgerHelper(t *testing.T) {
	mode := os.Getenv(helperMode)
	if mode == "" {
		t.Skip("only runs as a leftover process")
	}
	switch mode {
	case "trap-term":
		stop := make(chan os.Signal, 1)
		ossignal.Notify(stop, syscall.SIGTERM)
		os.Stdout.WriteString("ready\n")
		select {
		case <-stop:
			os.Exit(0)
		case <-time.After(30 * time.Second):
			os.Exit(2)
		}
	case "ignore-term":
		ossignal.Ignore(syscall.SIGTERM)
		os.Stdout.WriteString("ready\n")
		time.Sleep(30 * time.Second)
		os.Exit(2)
	case "record-and-wait":
		targetPID, err := strconv.Atoi(os.Getenv(helperLedgerPIDEnv))
		if err != nil || targetPID <= 0 {
			os.Exit(3)
		}
		kind := os.Getenv(helperLedgerKindEnv)
		if kind == "" {
			kind = KindTerminal
		}
		if err := Open(os.Getenv(helperLedgerDirEnv)).AddKind(kind, targetPID); err != nil {
			os.Exit(4)
		}
		stop := make(chan os.Signal, 1)
		ossignal.Notify(stop, syscall.SIGTERM)
		os.Stdout.WriteString("ready\n")
		select {
		case <-stop:
			os.Exit(0)
		case <-time.After(30 * time.Second):
			os.Exit(2)
		}
	}
}

// leftover is a running helper process recorded in a ledger of its own.
type leftover struct {
	ledger *Ledger
	cmd    *exec.Cmd
	// done closes once the process has exited and was reaped, so ps no longer finds it.
	done chan struct{}
}

// startLeftover starts the helper in mode, waits until it is ready and records it as a
// leftover from an earlier crashed Lithe process (whose PID no longer holds that start time).
// The process is killed when the test ends, whatever the test did with it.
func startLeftover(t *testing.T, mode string) *leftover {
	t.Helper()
	cmd, done := startHelperProcess(t, mode)
	l := &leftover{ledger: Open(t.TempDir()), cmd: cmd, done: done}
	if err := l.ledger.AddKind(KindRun, cmd.Process.Pid); err != nil {
		t.Fatal(err)
	}
	records, err := l.ledger.read()
	if err != nil || len(records) != 1 {
		t.Fatalf("recorded entries = %+v, %v", records, err)
	}
	if records[0].OwnerPID != os.Getpid() || records[0].OwnerStarted == "" || records[0].OwnerCommand == "" {
		t.Fatalf("missing owner identity on recorded entry: %+v", records[0])
	}
	records[0].OwnerStarted = "Mon Jan  1 00:00:00 2001"
	if err := l.ledger.write(records); err != nil {
		t.Fatal(err)
	}
	return l
}

// recorded returns the ledger's leftovers, which must be exactly the helper.
func (l *leftover) recorded(t *testing.T) []Record {
	t.Helper()
	records, err := l.ledger.Leftovers()
	if err != nil || len(records) != 1 || records[0].PID != l.cmd.Process.Pid || records[0].Kind != KindRun {
		t.Fatalf("leftovers = %+v, %v", records, err)
	}
	return records
}

// exited reports that the helper ended within limit.
func (l *leftover) exited(limit time.Duration) bool {
	select {
	case <-l.done:
		return true
	case <-time.After(limit):
		return false
	}
}

func TestSettleEndsALeftoverThatStopsWithinItsGrace(t *testing.T) {
	l := startLeftover(t, "trap-term")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	started := time.Now()
	count, err := l.ledger.Settle(ctx, l.recorded(t), true, 20*time.Second)
	if err != nil || count != 1 {
		t.Fatalf("settled %d, %v", count, err)
	}
	if elapsed := time.Since(started); elapsed >= 10*time.Second {
		t.Fatalf("a process that stopped when asked was waited for %v", elapsed)
	}
	if !l.exited(5*time.Second) || !l.cmd.ProcessState.Success() {
		t.Fatalf("the process did not exit on its own: %v", l.cmd.ProcessState)
	}
	if records, err := l.ledger.Leftovers(); err != nil || len(records) != 0 {
		t.Fatalf("the settled process is still recorded: %+v, %v", records, err)
	}
}

func TestSettleKillsALeftoverThatOutlivesItsGrace(t *testing.T) {
	l := startLeftover(t, "ignore-term")
	grace := 300 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	started := time.Now()
	count, err := l.ledger.Settle(ctx, l.recorded(t), true, grace)
	if err != nil || count != 1 {
		t.Fatalf("settled %d, %v", count, err)
	}
	if elapsed := time.Since(started); elapsed < grace {
		t.Fatalf("the process was killed after %v, before its grace of %v", elapsed, grace)
	}
	if !l.exited(5 * time.Second) {
		t.Fatal("the process outlived the kill")
	}
	status, ok := l.cmd.ProcessState.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() || status.Signal() != syscall.SIGKILL {
		t.Fatalf("the process ended with %v, want SIGKILL", l.cmd.ProcessState)
	}
}

func TestSettleWithoutEndingForgetsTheLeftover(t *testing.T) {
	l := startLeftover(t, "ignore-term")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if count, err := l.ledger.Settle(ctx, l.recorded(t), false, time.Minute); err != nil || count != 0 {
		t.Fatalf("settled %d, %v", count, err)
	}
	if records, err := l.ledger.Leftovers(); err != nil || len(records) != 0 {
		t.Fatalf("the kept process is still recorded: %+v, %v", records, err)
	}
	if l.exited(200 * time.Millisecond) {
		t.Fatal("a kept process was ended")
	}
}

// TestSettleLeavesAProcessThatIsNotTheRecordedOne checks the guard against a reused PID: a
// record whose start time is not the running process's is not signalled.
func TestSettleLeavesAProcessThatIsNotTheRecordedOne(t *testing.T) {
	l := startLeftover(t, "trap-term")
	record := l.recorded(t)[0]
	record.Started = "Mon Jan  1 00:00:00 2001"
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if count, err := endProcesses(ctx, []Record{record}, time.Minute); err != nil || count != 0 {
		t.Fatalf("ended %d, %v", count, err)
	}
	if l.exited(200 * time.Millisecond) {
		t.Fatal("a process that is not the recorded one was ended")
	}
}

// TestSettleStopsWaitingWhenItsContextEnds checks that a cancelled settlement returns at once
// instead of waiting out the grace.
func TestSettleStopsWaitingWhenItsContextEnds(t *testing.T) {
	l := startLeftover(t, "ignore-term")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err := l.ledger.Settle(ctx, l.recorded(t), true, time.Minute)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the context's", err)
	}
	if elapsed := time.Since(started); elapsed >= 10*time.Second {
		t.Fatalf("a cancelled settlement waited %v", elapsed)
	}
}

func startHelperProcess(t *testing.T, mode string, extraEnv ...string) (*exec.Cmd, chan struct{}) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestLedgerHelper$")
	env := append(os.Environ(), helperMode+"="+mode)
	cmd.Env = append(env, extraEnv...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	ready := make(chan bool, 1)
	go func() {
		line, _ := bufio.NewReader(stdout).ReadString('\n')
		ready <- line == "ready\n"
		_ = cmd.Wait()
		close(done)
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("the helper process was not reaped")
		}
	})
	select {
	case ok := <-ready:
		if !ok {
			t.Fatalf("the helper process (%s) did not get ready", mode)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("the helper process (%s) did not get ready within 10s", mode)
	}
	return cmd, done
}

// TestLeftoversSkipsProcessesOwnedByLiveOwner reproduces opening a second window while another
// live Lithe window still owns a running terminal in the shared ledger: the live owner's process
// must not be reported as a leftover until that owner process has exited.
func TestLeftoversSkipsProcessesOwnedByLiveOwner(t *testing.T) {
	dir := t.TempDir()
	childCmd, childDone := startHelperProcess(t, "trap-term")
	ownerCmd, ownerDone := startHelperProcess(t, "record-and-wait",
		helperLedgerDirEnv+"="+dir,
		helperLedgerPIDEnv+"="+strconv.Itoa(childCmd.Process.Pid),
		helperLedgerKindEnv+"="+KindTerminal,
	)

	ledger := Open(dir)
	records, err := ledger.Leftovers()
	if err != nil {
		t.Fatalf("leftovers while owner is live: %v", err)
	}
	if len(records) != 0 {
		t.Fatalf("live owner's child reported as leftover: %+v", records)
	}

	if err := ownerCmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ownerDone:
	case <-time.After(5 * time.Second):
		t.Fatal("the owner process was not reaped")
	}

	records, err = ledger.Leftovers()
	if err != nil || len(records) != 1 || records[0].PID != childCmd.Process.Pid || records[0].Kind != KindTerminal {
		t.Fatalf("leftovers after owner died = %+v, %v; want child terminal %d", records, err, childCmd.Process.Pid)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	count, err := ledger.Settle(ctx, records, true, 20*time.Second)
	if err != nil || count != 1 {
		t.Fatalf("settled %d, %v", count, err)
	}
	select {
	case <-childDone:
	case <-time.After(5 * time.Second):
		t.Fatal("the child process did not exit after settle")
	}
}

// TestLeftoversTreatsReusedOwnerPIDAsDeadOwner checks that when an earlier Lithe process died
// and its PID was later reused by a live process with a different start time, its recorded child
// is still reported as a leftover.
func TestLeftoversTreatsReusedOwnerPIDAsDeadOwner(t *testing.T) {
	childCmd, _ := startHelperProcess(t, "trap-term")
	ledger := Open(t.TempDir())
	if err := ledger.AddKind(KindTerminal, childCmd.Process.Pid); err != nil {
		t.Fatal(err)
	}
	records, err := ledger.read()
	if err != nil || len(records) != 1 {
		t.Fatalf("records = %+v, %v", records, err)
	}
	records[0].OwnerStarted = "Mon Jan  1 00:00:00 2001"
	if err := ledger.write(records); err != nil {
		t.Fatal(err)
	}
	leftovers, err := ledger.Leftovers()
	if err != nil || len(leftovers) != 1 || leftovers[0].PID != childCmd.Process.Pid {
		t.Fatalf("leftovers = %+v, %v; want child %d", leftovers, err, childCmd.Process.Pid)
	}
}

// TestLeftoversIncludesLegacyUnownedRecords ensures records written before owner fields existed
// continue to be surfaced as leftovers.
func TestLeftoversIncludesLegacyUnownedRecords(t *testing.T) {
	childCmd, _ := startHelperProcess(t, "trap-term")
	ledger := Open(t.TempDir())
	if err := ledger.AddKind(KindRun, childCmd.Process.Pid); err != nil {
		t.Fatal(err)
	}
	records, err := ledger.read()
	if err != nil || len(records) != 1 {
		t.Fatalf("records = %+v, %v", records, err)
	}
	records[0].OwnerPID = 0
	records[0].OwnerStarted = ""
	records[0].OwnerCommand = ""
	if err := ledger.write(records); err != nil {
		t.Fatal(err)
	}
	leftovers, err := ledger.Leftovers()
	if err != nil || len(leftovers) != 1 || leftovers[0].PID != childCmd.Process.Pid {
		t.Fatalf("leftovers = %+v, %v; want legacy child %d", leftovers, err, childCmd.Process.Pid)
	}
}

// TestSettleOnlyEndsRecordsStillPresentInLedger checks that a concurrent second Settle cannot
// terminate a leftover that another startup already settled as kept.
func TestSettleOnlyEndsRecordsStillPresentInLedger(t *testing.T) {
	l := startLeftover(t, "trap-term")
	leftovers := l.recorded(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if count, err := l.ledger.Settle(ctx, leftovers, false, time.Minute); err != nil || count != 0 {
		t.Fatalf("first settle = %d, %v", count, err)
	}
	if count, err := l.ledger.Settle(ctx, leftovers, true, 20*time.Second); err != nil || count != 0 {
		t.Fatalf("second settle with stale records = %d, %v", count, err)
	}
	if l.exited(200 * time.Millisecond) {
		t.Fatal("stale second settle ended a process already kept")
	}
}

// TestTrackUntrackRemovesOnlyItsExactRecord checks that Track records owner identity and its
// returned cleanup removes only the exact tracked record without removing another record sharing
// the same PID.
func TestTrackUntrackRemovesOnlyItsExactRecord(t *testing.T) {
	t.Cleanup(func() { Activate("") })
	ledger := Activate(t.TempDir())
	childCmd, _ := startHelperProcess(t, "trap-term")

	untrack := Track(KindBuild, childCmd.Process.Pid)
	if leftovers, err := ledger.Leftovers(); err != nil || len(leftovers) != 0 {
		t.Fatalf("owned tracked child reported as leftover: %+v, %v", leftovers, err)
	}
	records, err := ledger.read()
	if err != nil || len(records) != 1 || records[0].OwnerPID != os.Getpid() || records[0].OwnerStarted == "" || records[0].OwnerCommand == "" {
		t.Fatalf("tracked record = %+v, %v", records, err)
	}

	other := Record{
		PID:          childCmd.Process.Pid,
		Started:      "Mon Jan  1 00:00:00 2001",
		Command:      records[0].Command,
		Kind:         KindRun,
		OwnerPID:     os.Getpid(),
		OwnerStarted: "Mon Jan  1 00:00:00 2001",
		OwnerCommand: records[0].OwnerCommand,
	}
	if err := ledger.write(append(records, other)); err != nil {
		t.Fatal(err)
	}

	untrack()
	remaining, err := ledger.read()
	if err != nil || len(remaining) != 1 || remaining[0] != other {
		t.Fatalf("remaining records = %+v, %v; want only %+v", remaining, err, other)
	}
}

func TestSettleNilContextEndsLeftover(t *testing.T) {
	l := startLeftover(t, "ignore-term")
	grace := 200 * time.Millisecond
	count, err := l.ledger.Settle(nil, l.recorded(t), true, grace)
	if err != nil || count != 1 {
		t.Fatalf("settled %d, %v", count, err)
	}
	if !l.exited(5 * time.Second) {
		t.Fatal("the process outlived the kill")
	}
}

func TestLeftoversMissingLedgerCreatesNoLockFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "missing")
	leftovers, err := Open(dir).Leftovers()
	if err != nil || len(leftovers) != 0 {
		t.Fatalf("leftovers = %+v, %v; want nil, nil", leftovers, err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stat %s = %v, want not exist", dir, err)
	}
}

func TestTrackReportsRecordAndCleanupFailures(t *testing.T) {
	t.Cleanup(func() { Activate("") })
	var reported []error
	SetTrackFailed(func(err error) { reported = append(reported, err) })

	// Fail initial Track by placing a directory at the ledger file path.
	badLedger := Activate(t.TempDir())
	if err := os.Mkdir(badLedger.path, 0o700); err != nil {
		t.Fatal(err)
	}
	noop := Track(KindBuild, os.Getpid())
	noop()
	if len(reported) != 1 {
		t.Fatalf("reported errors on add failure = %v, want 1", reported)
	}

	// Succeed on Track, then fail the cleanup closure by replacing the ledger file with a non-empty directory.
	reported = nil
	goodLedger := Activate(t.TempDir())
	childCmd, _ := startHelperProcess(t, "trap-term")
	untrack := Track(KindBuild, childCmd.Process.Pid)
	if err := os.Remove(goodLedger.path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(goodLedger.path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goodLedger.path, "blocker"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	untrack()
	if len(reported) != 1 {
		t.Fatalf("reported errors on cleanup failure = %v, want 1", reported)
	}
}
