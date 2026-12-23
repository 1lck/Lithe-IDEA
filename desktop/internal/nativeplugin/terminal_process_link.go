//go:build darwin && cgo

package nativeplugin

/*
#include "terminal_process.h"
*/
import "C"

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/vivaui/viva/capi"
	"github.com/vivaui/viva/gfx"
	"golang.org/x/sys/unix"
)

// The protocol is terminal_process.h's: cgo reads the numbers from there.
const (
	procOpen         = C.PROC_OPEN
	procConfigure    = C.PROC_CONFIGURE
	procViewport     = C.PROC_VIEWPORT
	procPrefill      = C.PROC_PREFILL
	procStart        = C.PROC_START
	procOutput       = C.PROC_OUTPUT
	procOutputEnd    = C.PROC_OUTPUT_END
	procPassedOn     = C.PROC_PASSED_ON
	procShown        = C.PROC_SHOWN
	procCell         = C.PROC_CELL
	procLook         = C.PROC_LOOK
	procKey          = C.PROC_KEY
	procPointer      = C.PROC_POINTER
	procScroll       = C.PROC_SCROLL
	procText         = C.PROC_TEXT
	procCopy         = C.PROC_COPY
	procSnapshot     = C.PROC_SNAPSHOT
	procFind         = C.PROC_FIND
	procClear        = C.PROC_CLEAR
	procBeginClose   = C.PROC_BEGIN_CLOSE
	procSync         = C.PROC_SYNC
	procReplay       = C.PROC_REPLAY
	procOpenSettings = C.PROC_OPEN_SETTINGS
	procWidgets      = C.PROC_WIDGETS

	procReply     = C.PROC_REPLY
	procTaken     = C.PROC_TAKEN
	procInput     = C.PROC_INPUT
	procResize    = C.PROC_RESIZE
	procEvent     = C.PROC_EVENT
	procFrame     = C.PROC_FRAME
	procImage     = C.PROC_IMAGE
	procImageGone = C.PROC_IMAGE_GONE
	procMeasure   = C.PROC_MEASURE
	procFailed    = C.PROC_FAILED
	procPage      = C.PROC_PAGE

	procPaintRect   = C.PROC_PAINT_RECT
	procPaintClip   = C.PROC_PAINT_CLIP
	procPaintUnclip = C.PROC_PAINT_UNCLIP
	procPaintImage  = C.PROC_PAINT_IMAGE
	procPaintGrid   = C.PROC_PAINT_GRID

	procReadWindow = C.PROC_READ_WINDOW
	procHeaderSize = C.sizeof_ProcHeader
	procSocketRoom = 512 << 10

	terminalStopLimit = 2 * time.Second
	terminalMaxImages = 256
)

// A process that has work to do and answers nothing for this long is stuck. It is
// ended and replaced like one that crashed. Tests shorten the limit.
var terminalHangLimit = 5 * time.Second

var errTerminalStuck = errors.New("nativeplugin: the terminal process stopped answering")

// terminalLink is one process and the socket to it. The UI thread sends and asks;
// two goroutines do the actual reading and writing, so that a process that is
// stuck or slow can never hold up the UI thread beyond the limit of a question.
type terminalLink struct {
	command *exec.Cmd
	socket  net.Conn
	wake    func()
	exited  chan struct{} // closed once the process is gone
	dead    chan struct{} // closed once nothing more will arrive; err says why
	err     error

	outMu  sync.Mutex
	replay func(io.Writer) error // goes out before out
	out    []byte
	queued chan struct{}

	lastID uint32 // UI thread only

	mu       sync.Mutex
	inbox    terminalInbox
	notified bool
	starved  bool // the UI waits for room to send more output
	asked    int  // questions without an answer yet
	late     bool // the last question ran into its limit
	stuck    bool
	hang     *time.Timer
	waiting  uint32
	parting  uint32 // the question whose answer goes to the inbox
	answer   *terminalAnswer
	answered chan struct{}

	images map[uint64]gfx.Bitmap // reader only
}

// terminalInbox is what arrived since the UI thread last looked.
type terminalInbox struct {
	frame  *terminalFrame
	input  []byte
	size   *[4]uint32
	cells  []terminalCell
	events []json.RawMessage
	taken  int
	parted *terminalAnswer
	failed error
	page   *terminalPage
}

type terminalAnswer struct {
	status int32
	body   []byte
}

type terminalCell struct {
	face          uint32
	size          float32
	width, height float32
}

func startTerminalLink(executable string, wake func()) (*terminalLink, error) {
	// As in os.Pipe: no process started meanwhile may inherit the descriptors.
	syscall.ForkLock.RLock()
	pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err == nil {
		unix.CloseOnExec(pair[0])
		unix.CloseOnExec(pair[1])
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return nil, err
	}
	ours, theirs := os.NewFile(uintptr(pair[0]), "terminal"), os.NewFile(uintptr(pair[1]), "terminal")
	for _, fd := range pair {
		for _, option := range []int{unix.SO_SNDBUF, unix.SO_RCVBUF} {
			err = errors.Join(err, unix.SetsockoptInt(fd, unix.SOL_SOCKET, option, procSocketRoom))
		}
	}
	socket, connErr := net.FileConn(ours)
	if err = errors.Join(err, connErr, ours.Close()); err != nil {
		if socket != nil {
			err = errors.Join(err, socket.Close())
		}
		return nil, errors.Join(err, theirs.Close())
	}
	command := exec.Command(executable, C.PROC_ARGUMENT)
	command.ExtraFiles = []*os.File{theirs} // becomes PROC_SOCKET
	if err := errors.Join(command.Start(), theirs.Close()); err != nil {
		return nil, errors.Join(err, socket.Close())
	}
	l := &terminalLink{command: command, socket: socket, wake: wake, exited: make(chan struct{}), dead: make(chan struct{}),
		queued: make(chan struct{}, 1), answered: make(chan struct{}, 1), images: make(map[uint64]gfx.Bitmap)}
	l.hang = time.AfterFunc(terminalHangLimit, l.endStuck)
	l.hang.Stop()
	go func() {
		// log-exempt: 同因收尾失败：退出状态由 finish 从 ProcessState 读取并随断开原因一起报告。
		_ = command.Wait()
		close(l.exited)
	}()
	go l.write()
	go l.read()
	return l, nil
}

func (l *terminalLink) endStuck() {
	l.mu.Lock()
	stuck := l.asked > 0
	l.stuck = l.stuck || stuck
	l.mu.Unlock()
	if stuck {
		l.kill()
	}
}

func (l *terminalLink) kill() {
	// log-exempt: 预期的缺失：the only failure is that the process already ended.
	_ = l.command.Process.Kill()
}

// close lets the library stop and ends the process if it does not.
func (l *terminalLink) close() {
	// log-exempt: 预期的缺失：the socket may already be closed by finish.
	_ = l.socket.Close()
	go func() {
		limit := time.NewTimer(terminalStopLimit)
		defer limit.Stop()
		select {
		case <-l.exited:
		case <-limit.C:
			l.kill()
		}
	}()
}

func appendWords(b []byte, words ...uint32) []byte {
	for _, w := range words {
		b = binary.NativeEndian.AppendUint32(b, w)
	}
	return b
}

func appendFloats(b []byte, floats ...float32) []byte {
	for _, f := range floats {
		b = binary.NativeEndian.AppendUint32(b, math.Float32bits(f))
	}
	return b
}

// send only queues; it never waits for the process.
func (l *terminalLink) send(kind, id uint32, parts ...[]byte) {
	size := 0
	for _, part := range parts {
		size += len(part)
	}
	l.outMu.Lock()
	l.out = appendWords(l.out, kind, uint32(size), id, 0)
	for _, part := range parts {
		l.out = append(l.out, part...)
	}
	l.outMu.Unlock()
	select {
	case l.queued <- struct{}{}:
	default:
	}
}

// play sends what an earlier process got. Call it before anything else is sent. It is
// written as it is read, because it can be far more than the socket takes at once.
func (l *terminalLink) play(replay func(io.Writer) error) {
	l.outMu.Lock()
	l.replay = func(w io.Writer) error {
		if _, err := w.Write(appendMessage(nil, procReplay, appendWords(nil, 1))); err != nil {
			return err
		}
		return replay(w)
	}
	l.outMu.Unlock()
	l.send(procReplay, 0, appendWords(nil, 0))
}

// part asks the last question before the process may go. The answer arrives in the inbox.
func (l *terminalLink) part(kind uint32, parts ...[]byte) {
	if l.lastID == math.MaxUint32 {
		l.lastID = 0
	}
	l.mu.Lock()
	l.parting = l.lastID + 1
	l.mu.Unlock()
	l.ask(0, false, kind, parts...)
}

// ask sends a question and waits up to limit for the answer. The frame that shows
// its effect arrives before the answer. While an earlier question is overdue the
// process gets no second chance to hold up the UI thread, unless the caller insists.
// Without a limit nobody waits, but the process still has to answer to count as alive.
func (l *terminalLink) ask(limit time.Duration, insist bool, kind uint32, parts ...[]byte) (terminalAnswer, bool) {
	if l.lastID++; l.lastID == 0 {
		l.lastID = 1
	}
	id := l.lastID
	l.mu.Lock()
	wait := limit > 0 && (insist || !l.late || l.asked == 0)
	if wait {
		l.waiting, l.answer = id, nil
		select {
		case <-l.answered:
		default:
		}
	}
	if l.asked++; l.asked == 1 {
		l.hang.Reset(terminalHangLimit)
	}
	l.mu.Unlock()
	l.send(kind, id, parts...)
	if !wait {
		return terminalAnswer{}, false
	}
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case <-l.answered:
	case <-l.dead:
	case <-timer.C:
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.waiting = 0
	l.late = l.answer == nil
	if l.late {
		return terminalAnswer{}, false
	}
	return *l.answer, true
}

// collect empties the inbox and lets the next message wake the UI again.
func (l *terminalLink) collect() terminalInbox {
	l.mu.Lock()
	defer l.mu.Unlock()
	box := l.inbox
	l.inbox = terminalInbox{}
	l.notified = false
	return box
}

// wantRoom asks to be woken once the library took output that was already sent.
func (l *terminalLink) wantRoom(want bool) {
	l.mu.Lock()
	l.starved = want
	now := want && l.inbox.taken > 0
	l.mu.Unlock()
	if now {
		l.wake()
	}
}

// arrive files a message. The UI thread needs no wake while it waits for an answer:
// it looks at the inbox right after.
func (l *terminalLink) arrive(file func(*terminalInbox) (wake bool)) {
	l.mu.Lock()
	wake := file(&l.inbox) && l.waiting == 0 && !l.notified
	l.notified = l.notified || wake
	l.mu.Unlock()
	if wake {
		l.wake()
	}
}

func (l *terminalLink) write() {
	for {
		select {
		case <-l.queued:
		case <-l.dead:
			return
		}
		l.outMu.Lock()
		data, replay := l.out, l.replay
		l.out, l.replay = nil, nil
		l.outMu.Unlock()
		var err error
		if replay != nil {
			err = replay(l.socket)
		}
		if err == nil {
			_, err = l.socket.Write(data)
		}
		if err != nil {
			// log-exempt: 同因收尾失败：the reader sees the same end of the socket and reports it.
			return
		}
		l.outMu.Lock()
		if l.out == nil && cap(data) <= 64<<10 {
			l.out = data[:0]
		}
		l.outMu.Unlock()
	}
}

func (l *terminalLink) read() {
	r := bufio.NewReaderSize(l.socket, 16<<10)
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
			l.finish(errTerminalMessage)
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
		if err := l.receive(kind, id, status, body); err != nil {
			l.finish(err)
			return
		}
	}
}

// finish turns the end of the socket into the reason the process ended.
func (l *terminalLink) finish(err error) {
	if errors.Is(err, errTerminalMessage) {
		l.kill()
	}
	limit := time.NewTimer(terminalStopLimit)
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
		l.err = errTerminalStuck
	case errors.Is(err, errTerminalMessage):
		l.err = err
	default:
		reason := l.command.ProcessState.String()
		if code := l.command.ProcessState.ExitCode(); code > C.PROC_CRASHED {
			reason = "signal: " + syscall.Signal(code-C.PROC_CRASHED).String()
		}
		l.err = fmt.Errorf("nativeplugin: the terminal process ended: %s", reason)
	}
	// log-exempt: 预期的缺失：close may have closed the socket already.
	_ = l.socket.Close()
	close(l.dead)
	l.wake()
}

// answers ends the wait for a question. It reports false when nothing was asked.
func (l *terminalLink) answers(id uint32, status int32, body []byte) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.asked--; l.asked > 0 {
		l.hang.Reset(terminalHangLimit)
	} else {
		l.hang.Stop()
	}
	if l.asked < 0 {
		return false
	}
	if id != 0 && id == l.waiting {
		l.answer = &terminalAnswer{status, bytes.Clone(body)}
		l.answered <- struct{}{}
	}
	return true
}

// receive runs on the reader. Decoding happens here and not on the UI thread, and
// nothing that arrives is trusted: a malformed message ends the process.
func (l *terminalLink) receive(kind, id uint32, status int32, body []byte) error {
	m := wireReader{data: body}
	switch kind {
	case procReply:
		if !l.answers(id, status, body) {
			return errTerminalMessage
		}
		l.arrive(func(box *terminalInbox) bool {
			if id == 0 || id != l.parting {
				return false
			}
			box.parted = &terminalAnswer{status, bytes.Clone(body)}
			return true
		})
	case procTaken:
		n := m.u32()
		l.arrive(func(box *terminalInbox) bool { box.taken += int(n); return l.starved })
	case procInput:
		l.arrive(func(box *terminalInbox) bool { box.input = append(box.input, body...); return true })
	case procResize:
		size := [4]uint32{m.u32(), m.u32(), m.u32(), m.u32()}
		l.arrive(func(box *terminalInbox) bool { box.size = &size; return true })
	case procEvent:
		if terminalObject(body) {
			event := bytes.Clone(body)
			l.arrive(func(box *terminalInbox) bool { box.events = append(box.events, event); return true })
		}
	case procFrame:
		frame, err := decodeTerminalFrame(body, l.images)
		if err != nil {
			return err
		}
		l.arrive(func(box *terminalInbox) bool { box.frame = frame; return true })
	case procImage:
		handle := m.u64()
		if m.bad || len(l.images) >= terminalMaxImages {
			return errTerminalMessage
		}
		// log-exempt: 预期的缺失：a picture that cannot be decoded stays blank, as in the desktop's own process.
		if picture, err := capi.NewImage(m.rest()); err == nil {
			l.images[handle] = terminalBitmap(picture.Bitmap())
		}
	case procImageGone:
		delete(l.images, m.u64())
	case procMeasure:
		cell := terminalCell{face: m.u32(), size: m.f32()}
		if !validMonoFace(cell.face) || !(cell.size > 0 && cell.size <= 512) {
			return errTerminalMessage
		}
		l.arrive(func(box *terminalInbox) bool { box.cells = append(box.cells, cell); return true })
	case procFailed:
		failure := fmt.Errorf("nativeplugin: the terminal %.200q (%d)", body, status)
		l.arrive(func(box *terminalInbox) bool { box.failed = failure; return true })
	case procPage:
		page, err := decodeTerminalPage(body)
		if err != nil {
			return err
		}
		l.arrive(func(box *terminalInbox) bool {
			if box.page != nil && box.page.id == page.id {
				page.nodes = box.page.nodes // this one only accounts for more
			}
			box.page = page
			return true
		})
		return nil
	default:
		return errTerminalMessage
	}
	if m.bad {
		return errTerminalMessage
	}
	return nil
}

func (o *TerminalOptions) startProcess(ctx context.Context, allowed TerminalFeatures, selection []byte) (*terminalLink, uint64, error) {
	return startTerminalProcess(ctx, Options{Package: o.Package, Library: o.Library, SHA256: o.SHA256}, o.Executable, o.Wake,
		procOpen, allowed, o.RequiredFeatures, selection)
}

// startTerminalProcess starts a process for the library and returns the features it
// declared. It verifies the library again each time, so a replaced file never runs
// unapproved.
func startTerminalProcess(ctx context.Context, o Options, executable string, wake func(), open uint32, allowed, required TerminalFeatures, selection []byte) (*terminalLink, uint64, error) {
	library, err := stageLibrary(ctx, o)
	if err != nil {
		return nil, 0, err
	}
	l, err := startTerminalLink(executable, wake)
	if err != nil {
		return nil, 0, errors.Join(err, unstageLibrary(library))
	}
	request := appendWords(nil, C.PROC_VERSION, uint32(allowed), uint32(required), uint32(len(library)), uint32(len(terminalVivaSymbol)), uint32(len(selection)))
	answer, ok := l.ask(2*terminalHangLimit, true, open, request, []byte(library), []byte(terminalVivaSymbol), selection)
	// The image outlives its file name, as in load.
	err = unstageLibrary(library)
	switch {
	case !ok:
		l.close()
		<-l.dead
		err = errors.Join(ErrLaunch, l.err, err)
	case answer.status != 0:
		err = errors.Join(terminalOpenError(answer.status), err)
	}
	if err == nil {
		err = ctx.Err()
	}
	m := wireReader{data: answer.body}
	features := m.u64()
	if err == nil && m.bad {
		err = errTerminalMessage
	}
	if err != nil {
		l.close()
		return nil, 0, err
	}
	return l, features, nil
}

func terminalOpenError(status int32) error {
	switch status {
	case C.PROC_NOT_LOADED:
		return ErrLaunch
	case C.PROC_NO_ENTRY:
		return ErrTerminalEntry
	case C.PROC_OTHER_VIVA:
		return ErrTerminalViva
	case C.PROC_UPDATED:
		return errors.New("nativeplugin: Lithe was updated; restart it to open a terminal")
	case C.PROC_BAD_TABLE:
		return errors.New("nativeplugin: invalid terminal function table")
	}
	return &TerminalCallError{Operation: "bind", Status: TerminalFailed}
}

// stageLibrary copies the approved library to a private file and verifies the copy,
// which is what the process loads. The package path is never opened again.
func stageLibrary(ctx context.Context, o Options) (name string, err error) {
	if err := o.checkLibrary(); err != nil {
		return "", err
	}
	src, size, err := o.openLibrary()
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, src.Close()) }()
	roots, err := snapshotRoots()
	if err != nil {
		return "", err
	}
	dir, err := snapshotDir(roots, snapshotExecutable)
	if err != nil {
		return "", err
	}
	dst, err := os.CreateTemp(dir, o.SHA256+"-*"+libraryExt)
	if err != nil {
		return "", errors.Join(err, os.Remove(dir))
	}
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, hash), io.LimitReader(sourceReader{ctx, src}, size+1))
	err = errors.Join(err, dst.Close())
	if err == nil && (n != size || hex.EncodeToString(hash.Sum(nil)) != o.SHA256) {
		err = errors.New("native library SHA-256 mismatch")
	}
	if err != nil {
		return "", errors.Join(err, unstageLibrary(dst.Name()))
	}
	return dst.Name(), nil
}

func unstageLibrary(name string) error {
	return errors.Join(removeSnapshot(name), os.Remove(filepath.Dir(name)))
}
