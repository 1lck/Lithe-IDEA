// Package processledger remembers the processes this app started, so that a later start can end
// the ones an earlier run of the app left behind after it crashed or was killed.
//
// A record holds the PID together with the process's start time and command name, and the
// identity of the Lithe process that recorded it. A PID is reused by the system, so a recorded
// PID is ended only when the process still has that start time and command, and only when the
// recording Lithe process is no longer running (or is absent in legacy records): anything else
// belongs to someone else or to a live window and is left alone. Only records this app wrote are
// considered; the ledger never searches for processes by name.
package processledger

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/atomicfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/filelock"
)

const (
	// LedgerFile is the name of the ledger in the application's preferences directory.
	LedgerFile        = "process-ledger.json"
	ledgerLockFile    = ".process-ledger.lock"
	ledgerLockTimeout = 5 * time.Second
)

// Record is one process the app started.
type Record struct {
	PID     int    `json:"pid"`
	Started string `json:"started"`
	Command string `json:"command"`
	// Kind is what the process is (KindRun and the others); empty for records written before kinds.
	Kind string `json:"kind,omitempty"`
	// OwnerPID, OwnerStarted and OwnerCommand identify the Lithe process that recorded this
	// child. Leftovers skips a record while its owner is still the same live process so a
	// newly opened window does not sweep or ask about another live window's children.
	OwnerPID     int    `json:"ownerPid,omitempty"`
	OwnerStarted string `json:"ownerStarted,omitempty"`
	OwnerCommand string `json:"ownerCommand,omitempty"`
}

type processIdentity struct {
	pid     int
	started string
	command string
}

func (id processIdentity) alive() bool {
	started, command, ok := identity(id.pid)
	return ok && started == id.started && command == id.command
}

func (r Record) ownerIdentity() (processIdentity, bool) {
	if r.OwnerPID <= 0 || r.OwnerStarted == "" || r.OwnerCommand == "" {
		return processIdentity{}, false
	}
	return processIdentity{pid: r.OwnerPID, started: r.OwnerStarted, command: r.OwnerCommand}, true
}

// Alive reports whether pid is still the process with that start time and command name: a
// PID the system reused for another process is not the one the record names.
func Alive(pid int, started, command string) bool {
	if pid <= 0 || started == "" || command == "" {
		return false
	}
	return processIdentity{pid: pid, started: started, command: command}.alive()
}

// Self returns this process's pid and the start time and command name the ledger identifies it
// by, so another Lithe window can later tell whether this process is still running. ok is false
// when the platform cannot read them.
func Self() (pid int, started, command string, ok bool) {
	id, ok := selfIdentity()
	if !ok {
		return 0, "", "", false
	}
	return id.pid, id.started, id.command, true
}

// Ledger is the file of records. A nil Ledger, which Open returns without a directory, records
// nothing.
type Ledger struct {
	path string
	mu   sync.Mutex
}

// Kind names what a record is, so the start-up confirmation can label it.
const (
	KindRun      = "run"
	KindTerminal = "terminal"
	KindBuild    = "build"
	KindDebug    = "debug"
	KindProcess  = "process"
)

// ledgers memoizes one Ledger per directory, so every caller in the process shares one lock on the file.
var (
	ledgersMu   sync.Mutex
	ledgers     = map[string]*Ledger{}
	active      *Ledger
	trackFailed func(error)
	selfIDMu    sync.Mutex
	selfID      processIdentity
	selfIDOnce  bool
)

// selfIdentity resolves and caches the current process's identity so repeated child recordings
// in the same Lithe process avoid spawning redundant identity lookups.
func selfIdentity() (processIdentity, bool) {
	selfIDMu.Lock()
	defer selfIDMu.Unlock()
	if selfIDOnce {
		return selfID, true
	}
	pid := os.Getpid()
	started, command, ok := identity(pid)
	if !ok || started == "" || command == "" {
		return processIdentity{}, false
	}
	selfID = processIdentity{pid: pid, started: started, command: command}
	selfIDOnce = true
	return selfID, true
}

// Open returns the ledger in dir, shared by every caller in the process. It does not read the file;
// Leftovers does.
func Open(dir string) *Ledger {
	if dir == "" {
		return nil
	}
	path := filepath.Join(dir, LedgerFile)
	ledgersMu.Lock()
	defer ledgersMu.Unlock()
	if l, ok := ledgers[path]; ok {
		return l
	}
	l := &Ledger{path: path}
	ledgers[path] = l
	return l
}

// Activate makes the ledger in dir the one Track records into, and returns it.
func Activate(dir string) *Ledger {
	l := Open(dir)
	ledgersMu.Lock()
	active = l
	if l == nil {
		trackFailed = nil
	}
	ledgersMu.Unlock()
	return l
}

// SetTrackFailed installs the callback invoked when package-level Track cannot record a started
// process or remove its record after it exits. Passing nil clears the handler.
func SetTrackFailed(fn func(error)) {
	ledgersMu.Lock()
	trackFailed = fn
	ledgersMu.Unlock()
}

func reportTrackFailed(err error) {
	if err == nil {
		return
	}
	ledgersMu.Lock()
	fn := trackFailed
	ledgersMu.Unlock()
	if fn != nil {
		fn(err)
	}
}

// Track records a started process of the given kind in the active ledger and returns the function
// that forgets it when the process has ended. Without an active ledger, or when the process cannot be
// identified, it records nothing and the function does nothing.
func Track(kind string, pid int) func() {
	ledgersMu.Lock()
	l := active
	ledgersMu.Unlock()
	untrack, err := l.Track(kind, pid)
	if err != nil {
		reportTrackFailed(err)
		return func() {}
	}
	return func() {
		if err := untrack(); err != nil {
			reportTrackFailed(err)
		}
	}
}

// Track records a started process of the given kind in l and returns a function that forgets only
// that exact record when the process has ended. When l is nil or the process cannot be identified,
// it records nothing and returns a no-op cleanup.
func (l *Ledger) Track(kind string, pid int) (func() error, error) {
	record, recorded, err := l.addRecord(kind, pid)
	if err != nil || !recorded {
		return func() error { return nil }, err
	}
	return func() error { return l.removeRecord(record) }, nil
}

func (l *Ledger) withLock(ctx context.Context, fn func() error) error {
	return l.withLockMode(ctx, true, fn)
}

func (l *Ledger) withLockMode(ctx context.Context, exclusive bool, fn func() error) (err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if ctx == nil {
		ctx = context.Background()
	}
	dir := filepath.Dir(l.path)
	if exclusive {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	lockCtx, cancel := context.WithTimeout(ctx, ledgerLockTimeout)
	defer cancel()
	acquire := filelock.AcquireShared
	if exclusive {
		acquire = filelock.Acquire
	}
	unlock, err := acquire(lockCtx, filepath.Join(dir, ledgerLockFile))
	if err != nil {
		return err
	}
	defer func() {
		if unlockErr := unlock(); unlockErr != nil {
			err = errors.Join(err, unlockErr)
		}
	}()
	return fn()
}

// AddKind records a started process of the given kind.
func (l *Ledger) AddKind(kind string, pid int) error {
	_, _, err := l.addRecord(kind, pid)
	return err
}

func (l *Ledger) addRecord(kind string, pid int) (Record, bool, error) {
	if l == nil || pid <= 0 {
		return Record{}, false, nil
	}
	started, command, ok := identity(pid)
	if !ok {
		return Record{}, false, nil
	}
	record := Record{PID: pid, Started: started, Command: command, Kind: kind}
	if owner, hasOwner := selfIdentity(); hasOwner {
		record.OwnerPID = owner.pid
		record.OwnerStarted = owner.started
		record.OwnerCommand = owner.command
	}
	err := l.withLock(context.Background(), func() error {
		records, err := l.read()
		if err != nil {
			return err
		}
		records = append(records, record)
		return l.write(records)
	})
	if err != nil {
		return Record{}, false, err
	}
	return record, true, nil
}

func (l *Ledger) removeMatching(match func(Record) bool) error {
	if l == nil {
		return nil
	}
	return l.withLock(context.Background(), func() error {
		records, err := l.read()
		if err != nil {
			return err
		}
		kept := records[:0]
		for _, record := range records {
			if !match(record) {
				kept = append(kept, record)
			}
		}
		if len(kept) == len(records) {
			return nil
		}
		return l.write(kept)
	})
}

func (l *Ledger) removeRecord(target Record) error {
	if l == nil || target.PID <= 0 {
		return nil
	}
	return l.removeMatching(func(record Record) bool { return record == target })
}

// Leftovers returns the recorded processes that are still running and whose recording Lithe
// process is no longer alive (or absent in legacy records). It ends nothing and changes nothing:
// the startup confirmation shows them and Settle acts on the answer.
func (l *Ledger) Leftovers() ([]Record, error) {
	if l == nil {
		return nil, nil
	}
	if _, err := os.Stat(l.path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// log-exempt: 预期的缺失：进程台账文件尚不存在时表示没有遗留进程。
			return nil, nil
		}
		return nil, err
	}
	var records []Record
	err := l.withLockMode(context.Background(), false, func() error {
		var readErr error
		records, readErr = l.read()
		return readErr
	})
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return nil, nil
	}
	var (
		self           processIdentity
		hasSelf        bool
		checkedSelf    bool
		ownerAliveMemo = make(map[processIdentity]bool)
		leftovers      []Record
	)
	for _, record := range records {
		if !current(record) {
			continue
		}
		if owner, hasOwner := record.ownerIdentity(); hasOwner {
			alive, checked := ownerAliveMemo[owner]
			if !checked {
				if !checkedSelf {
					self, hasSelf = selfIdentity()
					checkedSelf = true
				}
				alive = (hasSelf && owner == self) || owner.alive()
				ownerAliveMemo[owner] = alive
			}
			if alive {
				continue
			}
		}
		leftovers = append(leftovers, record)
	}
	return leftovers, nil
}

// Settle forgets the given leftovers still present in the ledger, and when end is true ends each
// one that is still the recorded process: every one is asked to stop at once, and those still
// running after grace are killed. Other records, including ones added since, stay in the ledger.
// It returns the number of processes that ended.
func (l *Ledger) Settle(ctx context.Context, settled []Record, end bool, grace time.Duration) (int, error) {
	if l == nil || len(settled) == 0 {
		return 0, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var present []Record
	err := l.withLock(ctx, func() error {
		records, err := l.read()
		if err != nil {
			return err
		}
		kept := make([]Record, 0, len(records))
		for _, record := range records {
			if slices.Contains(settled, record) {
				if !slices.Contains(present, record) {
					present = append(present, record)
				}
				continue
			}
			kept = append(kept, record)
		}
		if len(present) == 0 {
			return nil
		}
		return l.write(kept)
	})
	if err != nil {
		return 0, err
	}
	if !end || len(present) == 0 {
		return 0, nil
	}
	return endProcesses(ctx, present, grace)
}

func (l *Ledger) read() ([]Record, error) {
	data, err := os.ReadFile(l.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var records []Record
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, nil
	}
	if err := json.Unmarshal(data, &records); err != nil {
		// A damaged ledger cannot identify anything safely, so it is treated as empty.
		return nil, nil
	}
	return records, nil
}

// write replaces the ledger atomically, so a crash never leaves half a file.
func (l *Ledger) write(records []Record) error {
	data, err := json.Marshal(records)
	if err != nil {
		return err
	}
	return atomicfile.Write(l.path, data, 0o600)
}

// current reports that record's PID is still the process that was recorded.
func current(record Record) bool {
	return processIdentity{pid: record.PID, started: record.Started, command: record.Command}.alive()
}

// endProcesses asks every recorded process that is still running to stop, waits up to grace for
// them to exit and kills the ones still running then. The identity is checked again before the
// kill, so a PID the system reused during the wait is left alone.
func endProcesses(ctx context.Context, records []Record, grace time.Duration) (int, error) {
	var failures []error
	var asked []Record
	for _, record := range records {
		if !current(record) {
			continue
		}
		if err := signal(record.PID, "TERM"); err != nil {
			failures = append(failures, err)
			continue
		}
		asked = append(asked, record)
	}
	ended := 0
	deadline := time.Now().Add(grace)
	for {
		running := asked[:0]
		for _, record := range asked {
			if current(record) {
				running = append(running, record)
			} else {
				ended++
			}
		}
		asked = running
		if len(asked) == 0 || !time.Now().Before(deadline) {
			break
		}
		select {
		case <-ctx.Done():
			return ended, errors.Join(append(failures, ctx.Err())...)
		case <-time.After(100 * time.Millisecond):
		}
	}
	for _, record := range asked {
		if err := signal(record.PID, "KILL"); err != nil {
			failures = append(failures, err)
			continue
		}
		ended++
	}
	return ended, errors.Join(failures...)
}
