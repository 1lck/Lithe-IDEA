//go:build cgo

package nativeplugin

/*
#include "process.h"
*/
import "C"

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"sync"
	"time"
)

// The protocol is process.h's: cgo reads the numbers from there.
const (
	procOpen   = C.PROC_OPEN
	procReply  = C.PROC_REPLY
	procFailed = C.PROC_FAILED

	procHeaderSize = C.sizeof_ProcHeader

	processSupported   = true
	processChannelRoom = 512 << 10
	processStopLimit   = 2 * time.Second

	// How long the UI thread waits for the process after the user did something. The usual
	// answer takes well under a millisecond; past the limit what is shown stays and the
	// rest follows.
	processInputWait = 20 * time.Millisecond
	processTextWait  = 500 * time.Millisecond // for something that cannot follow
)

// A process that has work to do and answers nothing for this long is stuck. It is
// ended and replaced like one that crashed. Tests shorten the limit.
var processHangLimit = 5 * time.Second

// processSurface is what the desktop opens a library as in a process of its own. The
// other side of it is a ProcSurface.
type processSurface[S any] struct {
	descriptor, entry string // what the library exports for it
	// refused says in the terms of the surface why the library could not be opened.
	refused func(status int32) error
	// receiver returns what reads the messages of one process. It runs on the reader
	// goroutine, so decoding costs the UI thread nothing. Nothing that arrives may be
	// trusted: an error ends the process.
	receiver func() func(l *processLink[S], kind uint32, body []byte) error
}

// processLink is one process and the channel to it. The UI thread sends and asks;
// two goroutines do the actual reading and writing, so that a process that is
// stuck or slow can never hold up the UI thread beyond the limit of a question.
type processLink[S any] struct {
	command  *exec.Cmd
	channel  io.ReadWriteCloser
	wake     func()
	receive  func(l *processLink[S], kind uint32, body []byte) error
	features uint64        // what the library can do
	exited   chan struct{} // closed once the process is gone
	dead     chan struct{} // closed once nothing more will arrive; err says why
	err      error

	outMu  sync.Mutex
	lead   func(io.Writer) error // goes out before out
	out    []byte
	queued chan struct{}

	lastID uint32      // UI thread only
	timer  *time.Timer // reused by synchronous questions on the UI thread

	mu       sync.Mutex
	inbox    S     // what the surface filed and the UI thread did not collect yet
	failure  error // the library misbehaved but did not crash
	notified bool
	asked    int  // questions without an answer yet
	late     bool // the last question ran into its limit
	stuck    bool
	hang     *time.Timer
	waiting  uint32
	answer   processAnswer
	received bool
	answered chan struct{}
	expected uint32 // the question whose answer is filed
	file     func(*S, processAnswer)
}

type processAnswer struct {
	status int32
	body   []byte
}

func startProcessLink[S any](executable string, wake func(), receive func(*processLink[S], uint32, []byte) error) (*processLink[S], error) {
	command, channel, err := startProcessCommand(executable, C.PROC_ARGUMENT)
	if err != nil {
		return nil, err
	}
	l := &processLink[S]{command: command, channel: channel, wake: wake, receive: receive, exited: make(chan struct{}),
		dead: make(chan struct{}), queued: make(chan struct{}, 1), answered: make(chan struct{}, 1)}
	l.hang = time.AfterFunc(processHangLimit, l.endStuck)
	l.hang.Stop()
	go func() {
		// log-exempt: 同因收尾失败：退出状态由 finish 从 ProcessState 读取并随断开原因一起报告。
		_ = command.Wait()
		close(l.exited)
		// Something the library started may have inherited the other end and keep it open.
		time.AfterFunc(processStopLimit, func() {
			// log-exempt: 预期的缺失：finish usually closed it long ago.
			_ = l.channel.Close()
		})
	}()
	go l.write()
	go l.read()
	return l, nil
}

func (l *processLink[S]) endStuck() {
	l.mu.Lock()
	stuck := l.asked > 0
	l.stuck = l.stuck || stuck
	l.mu.Unlock()
	if stuck {
		l.kill()
	}
}

func (l *processLink[S]) kill() {
	// log-exempt: 预期的缺失：the only failure is that the process already ended.
	_ = l.command.Process.Kill()
}

// close lets the library stop and ends the process if it does not.
func (l *processLink[S]) close() {
	// log-exempt: 预期的缺失：finish may have closed the channel already.
	_ = l.channel.Close()
	go func() {
		limit := time.NewTimer(processStopLimit)
		defer limit.Stop()
		select {
		case <-l.exited:
		case <-limit.C:
			l.kill()
		}
	}()
}

// send only queues; it never waits for the process.
func (l *processLink[S]) send(kind, id uint32, parts ...[]byte) {
	size := 0
	for _, part := range parts {
		size += len(part)
	}
	l.outMu.Lock()
	queued := len(l.out) > 0
	l.out = slices.Grow(l.out, procHeaderSize+size)
	l.out = appendWords(l.out, kind, uint32(size), id, 0)
	for _, part := range parts {
		l.out = append(l.out, part...)
	}
	l.outMu.Unlock()
	if queued {
		return
	}
	select {
	case l.queued <- struct{}{}:
	default:
	}
}

// begin sends messages that can be far more than the channel takes at once, so they are
// written as they are read. Call it before anything but the opening is sent, and send
// something after it.
func (l *processLink[S]) begin(write func(io.Writer) error) {
	l.outMu.Lock()
	l.lead = write
	l.outMu.Unlock()
}

// ask sends a question and waits up to limit for the answer. What shows its effect
// arrives before the answer. While an earlier question is overdue the process gets no
// second chance to hold up the UI thread, unless the caller insists. Without a limit
// nobody waits, but the process still has to answer to count as alive.
func (l *processLink[S]) ask(limit time.Duration, insist bool, kind uint32, parts ...[]byte) (processAnswer, bool) {
	return l.question(limit, insist, nil, kind, parts...)
}

// expect asks without waiting. The answer is filed when it arrives, as a message is.
// Only the last such question counts.
func (l *processLink[S]) expect(file func(*S, processAnswer), kind uint32, parts ...[]byte) {
	l.question(0, false, file, kind, parts...)
}

func (l *processLink[S]) question(limit time.Duration, insist bool, file func(*S, processAnswer), kind uint32, parts ...[]byte) (processAnswer, bool) {
	if l.lastID++; l.lastID == 0 {
		l.lastID = 1
	}
	id := l.lastID
	l.mu.Lock()
	if file != nil {
		l.expected, l.file = id, file
	}
	wait := limit > 0 && (insist || !l.late || l.asked == 0)
	if wait {
		l.waiting, l.received = id, false
		select {
		case <-l.answered:
		default:
		}
	}
	if l.asked++; l.asked == 1 {
		l.hang.Reset(processHangLimit)
	}
	l.mu.Unlock()
	l.send(kind, id, parts...)
	if !wait {
		return processAnswer{}, false
	}
	if l.timer == nil {
		l.timer = time.NewTimer(limit)
	} else {
		l.timer.Reset(limit)
	}
	select {
	case <-l.answered:
	case <-l.dead:
	case <-l.timer.C:
	}
	l.timer.Stop()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.waiting = 0
	l.late = !l.received
	answer := l.answer
	l.answer = processAnswer{}
	return answer, l.received
}

// collect lets the UI thread take what arrived, and the next message wake it again. It
// reports what the library did wrong.
func (l *processLink[S]) collect(take func(*S)) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	take(&l.inbox)
	l.notified = false
	return l.failure
}

// arrive files a message. The UI thread needs no wake while it waits for an answer:
// it looks at the inbox right after.
func (l *processLink[S]) arrive(file func(*S) (wake bool)) {
	l.mu.Lock()
	wake := file(&l.inbox) && l.waiting == 0 && !l.notified
	l.notified = l.notified || wake
	l.mu.Unlock()
	if wake {
		l.wake()
	}
}

// fail reports what the library did wrong. The first such thing counts.
func (l *processLink[S]) fail(failure error) {
	l.arrive(func(*S) bool {
		if l.failure == nil {
			l.failure = failure
		}
		return true
	})
}

func (l *processLink[S]) write() {
	// Swap the completed batch back into the queue on the next write. A
	// slow channel can never borrow the bytes that send is appending to.
	var spare []byte
	for {
		select {
		case <-l.queued:
		case <-l.dead:
			return
		}
		l.outMu.Lock()
		data, lead := l.out, l.lead
		l.out, l.lead = spare, nil
		l.outMu.Unlock()
		var err error
		if lead != nil {
			err = lead(l.channel)
		}
		if err == nil {
			_, err = l.channel.Write(data)
		}
		if err != nil {
			// log-exempt: 同因收尾失败：the reader sees the same end of the channel and reports it.
			return
		}
		spare = nil
		if cap(data) <= 256<<10 {
			spare = data[:0]
		}
	}
}

func (l *processLink[S]) read() {
	r := bufio.NewReaderSize(l.channel, 16<<10)
	var head [procHeaderSize]byte
	var body []byte
	for {
		if _, err := io.ReadFull(r, head[:]); err != nil {
			l.finish(err)
			return
		}
		m := wireReader{data: head[:]}
		kind, size, id, status := m.u32(), m.u32(), m.u32(), int32(m.u32())
		if size > C.PROC_MAX_MESSAGE {
			l.finish(errProcessMessage)
			return
		}
		if cap(body) < int(size) || cap(body) > 256<<10 && size < 64<<10 {
			body = make([]byte, size)
		}
		body = body[:size]
		if _, err := io.ReadFull(r, body); err != nil {
			l.finish(err)
			return
		}
		if err := l.dispatch(kind, id, status, body); err != nil {
			l.finish(err)
			return
		}
	}
}

func (l *processLink[S]) dispatch(kind, id uint32, status int32, body []byte) error {
	switch kind {
	case procReply:
		if !l.answers(id, processAnswer{status, body}) {
			return errProcessMessage
		}
	case procFailed:
		l.fail(fmt.Errorf("nativeplugin: the plugin %.200q (%d)", body, status))
	default:
		return l.receive(l, kind, body)
	}
	return nil
}

// answers ends the wait for a question. It reports false when nothing was asked.
func (l *processLink[S]) answers(id uint32, answer processAnswer) bool {
	l.mu.Lock()
	if l.asked--; l.asked > 0 {
		l.hang.Reset(processHangLimit)
	} else {
		l.hang.Stop()
	}
	asked := l.asked >= 0
	file := l.file
	filed := asked && file != nil && id == l.expected
	waited := asked && id != 0 && id == l.waiting && !l.received
	if waited || filed {
		answer.body = bytes.Clone(answer.body)
	}
	if waited {
		l.answer, l.received = answer, true
		l.answered <- struct{}{}
	}
	if filed {
		l.file = nil
	}
	l.mu.Unlock()
	if filed {
		l.arrive(func(inbox *S) bool { file(inbox, answer); return true })
	}
	return asked
}

// finish turns the end of the channel into the reason the process ended.
func (l *processLink[S]) finish(err error) {
	if errors.Is(err, errProcessMessage) {
		l.kill()
	}
	limit := time.NewTimer(processStopLimit)
	defer limit.Stop()
	select {
	case <-l.exited:
	case <-limit.C:
		l.kill()
		<-l.exited
	}
	l.mu.Lock()
	l.hang.Stop()
	stuck := l.stuck
	l.mu.Unlock()
	switch {
	case stuck:
		l.err = errProcessStuck
	case errors.Is(err, errProcessMessage):
		l.err = err
	default:
		l.err = &ProcessError{"ended: " + processEnd(l.command.ProcessState)}
	}
	// log-exempt: 预期的缺失：close may have closed the channel already.
	_ = l.channel.Close()
	close(l.dead)
	l.wake()
}
