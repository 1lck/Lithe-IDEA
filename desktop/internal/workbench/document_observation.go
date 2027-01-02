package workbench

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/documentio"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
)

const documentChecksInFlight = 4

// A slot is closed even if native registration finishes after the project closes.
// The OS watch itself coalesces change notifications before waking the window.
type documentDirectoryWatch interface {
	Changes([]string) app.DirectoryChanges
	Close()
}

type documentWatch struct {
	mu            sync.Mutex
	watch         documentDirectoryWatch
	err           error
	stat          os.FileInfo
	ready, closed bool
}

func (w *documentWatch) finish(watch documentDirectoryWatch, err error) {
	w.finishWithStat(watch, nil, err)
}

func (w *documentWatch) finishWithStat(watch documentDirectoryWatch, stat os.FileInfo, err error) {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		if watch != nil {
			watch.Close()
		}
		return
	}
	w.watch, w.stat, w.err, w.ready = watch, stat, err, true
	w.mu.Unlock()
}

func (w *documentWatch) fileInfo() os.FileInfo {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.stat
}

func (w *documentWatch) state() (documentDirectoryWatch, bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	watch, ready, err := w.watch, w.ready, w.err
	w.ready = false
	return watch, ready, err
}

// active reports whether the native watch finished installing without error and has not been closed.
func (w *documentWatch) active() bool {
	if w == nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return !w.closed && w.watch != nil && w.err == nil
}

// failed reports whether the native watch was closed or finished installing with an error.
func (w *documentWatch) failed() bool {
	if w == nil {
		return true
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closed || w.err != nil
}

func (w *documentWatch) close() {
	w.mu.Lock()
	w.closed = true
	watch := w.watch
	w.watch = nil
	w.mu.Unlock()
	if watch != nil {
		watch.Close()
	}
}

func (a *App) watchDocument(p *project, d *document) {
	if d.virtual {
		return
	}
	dir := filepath.Dir(d.path)
	if p.docs.watches == nil {
		p.docs.watches = make(map[string]*documentWatch)
	}
	if _, ok := p.docs.watches[dir]; ok {
		d.checkPending = true
		a.scheduleDocumentChecks(p)
		return
	}
	a.startDocumentWatch(p, dir)
}

func (a *App) startDocumentWatch(p *project, dir string) {
	slot := &documentWatch{}
	p.docs.watches[dir] = slot
	a.tasks.running.Add(1)
	wake := func() {
		a.post(func(a *App) { a.drainDocumentWatch(p, dir, slot) })
	}
	go func() {
		defer a.tasks.running.Done()
		watch, err := app.WatchDirectory(dir, wake)
		var observed documentDirectoryWatch
		if watch != nil {
			observed = watch
		}
		slot.finish(observed, err)
		wake()
	}()
}

func (a *App) unwatchDocument(p *project, removed *document) {
	if removed.virtual {
		return
	}
	dir := filepath.Dir(removed.path)
	for _, d := range p.docs.list {
		if !d.virtual && filepath.Dir(d.path) == dir {
			return
		}
	}
	if slot := p.docs.watches[dir]; slot != nil {
		slot.close()
		delete(p.docs.watches, dir)
	}
}

func (a *App) drainDocumentWatch(p *project, dir string, slot *documentWatch) {
	if a.project != p || p.docs.watches[dir] != slot {
		return
	}
	watch, ready, err := slot.state()
	markDirectory := func() {
		for _, d := range p.docs.list {
			if !d.virtual && filepath.Dir(d.path) == dir {
				d.checkPending = true
			}
		}
	}
	if ready {
		// Covers the interval between reading the file and installing its watch.
		markDirectory()
		if err != nil {
			a.emit(core.LevelWarn, "editor.document.watch_failed", map[string]any{"stage": "create"})
			a.notifyError(i18n.Shared(a.language(), "desktop.document.watchUnavailable"))
		}
	}
	if watch != nil {
		changes := watch.Changes(nil)
		if changes.Resync {
			markDirectory()
			slot.close()
			a.startDocumentWatch(p, dir)
		} else if len(changes.Names) > 512 {
			// An event flood has the same bounded effect as a directory rescan.
			markDirectory()
		} else if len(changes.Names) > 0 {
			names := make(map[string]struct{}, len(changes.Names))
			for _, name := range changes.Names {
				if runtime.GOOS == "windows" {
					name = strings.ToLower(name)
				}
				names[name] = struct{}{}
			}
			for _, d := range p.docs.list {
				if d.virtual || filepath.Dir(d.path) != dir {
					continue
				}
				name := filepath.Base(d.path)
				if runtime.GOOS == "windows" {
					name = strings.ToLower(name)
				}
				if _, ok := names[name]; ok {
					d.checkPending = true
				}
			}
		}
	}
	a.scheduleDocumentChecks(p)
}

func (a *App) scheduleDocumentChecks(p *project) {
	if a.project != p {
		return
	}
	var virtualWaiters []func(bool)
	for _, d := range p.docs.list {
		if d.virtual {
			d.checkPending = false
			if len(d.checkWaiters) > 0 {
				virtualWaiters = append(virtualWaiters, d.checkWaiters...)
				d.checkWaiters = nil
			}
			continue
		}
		if p.docs.checking >= documentChecksInFlight {
			break
		}
		if !d.checkPending || d.checking || d.saving {
			continue
		}
		d.checkPending = false
		d.checkFailed = false
		d.checking = true
		p.docs.checking++
		baseline := d.view.SavedSnapshot()
		path := d.path
		missing := d.recreateMissing
		read, raw := a.documentTextOf(p), a.documentRawOf(p)
		maximum := int64(a.searchPreferences.MaximumFileBytes)
		if baseline.Len() > 16<<20 && p.remote == nil {
			// A host file opens up to remoteDocumentReadLimit, so only a local one is this large.
			read = func(_ context.Context, path string) ([]byte, error) {
				return classifiedDocument(documentio.ReadFileLimit(path, maximum))
			}
		}
		kernel, _ := a.kernel.(editorKernel)
		encoding, hasBOM, disk := d.encoding, d.hasBOM, d.diskBytes
		large := d.large
		a.background(p, 0, func(ctx context.Context) func(*App) {
			if large {
				// The file is compared with the text as it is read, and read again a part at a
				// time only when it differs (large_documents.go).
				content, changed, observed, err := checkLargeDocument(ctx, kernel, path, baseline, missing, encoding, disk)
				return func(a *App) {
					a.finishDocumentCheck(p, d, path, missing, baseline, content, changed, changed, err, observed)
				}
			}
			var data []byte
			var err error
			var same func() bool
			if disk != nil {
				// The file is not plain UTF-8: it is compared as bytes and decoded as it was
				// opened. Its bytes may even be invalid UTF-8, which the text reader refuses.
				data, err = raw(ctx, path)
				same = func() bool { return bytes.Equal(data, disk) }
			} else {
				data, err = read(ctx, path)
				// The baseline is compared in place: copying it would double the memory a check
				// needs for a large document.
				same = func() bool { return baseline.EqualBytes(data) }
			}
			changed := err == nil && (missing || !same())
			var content editorview.Content
			prepared := changed
			if prepared {
				text, decodeErr := decodeExternal(ctx, kernel, data, encoding, hasBOM, disk != nil)
				if decodeErr != nil {
					err, changed, prepared = decodeErr, false, false
				} else {
					content = editorview.PrepareAgainst(baseline, text)
				}
			}
			return func(a *App) {
				a.finishDocumentCheck(p, d, path, missing, baseline, content, changed, prepared, err, data)
			}
		})
	}
	for _, done := range virtualWaiters {
		done(true)
	}
}

// finishDocumentCheck takes the answer of one check of d's file on the window thread: it
// applies it while the document is still the one that was checked, settles the closes that
// waited for it and starts the checks that are due.
func (a *App) finishDocumentCheck(p *project, d *document, path string, missing bool, baseline rope.Rope, content editorview.Content, changed, prepared bool, err error, data []byte) {
	p.docs.checking--
	d.checking = false
	if p.docs.find(d.id) == d {
		if d.path != path || d.recreateMissing != missing {
			d.checkPending = true
		} else {
			a.applyDocumentCheck(p, d, baseline, content, changed, prepared, err, data)
		}
		if !d.checkPending && len(d.checkWaiters) > 0 {
			waiters := d.checkWaiters
			d.checkWaiters = nil
			for _, done := range waiters {
				if d.conflicted {
					done(false)
				} else if d.dirty() || d.view.IsComposing() {
					if d.checkFailed {
						done(false)
					} else {
						a.saveBeforeClose(p, d, done)
					}
				} else {
					done(true)
				}
			}
		}
	}
	a.scheduleDocumentChecks(p)
}

func (a *App) clearDocumentConflict(d *document) {
	d.conflicted = false
	d.recoveredConflict = false
	d.conflictMissing = false
	d.conflictContent = editorview.Content{}
	d.conflictBytes = nil
	d.conflictGeneration++
}

func (a *App) applyDocumentCheck(p *project, d *document, baseline rope.Rope, content editorview.Content, changed, prepared bool, err error, observed []byte) {
	if d.saving || !d.view.HasSavedSnapshot(baseline) {
		d.checkPending = true
		return
	}
	// A retry clears checkFailed before it reads the file. Only a successful
	// reload can establish a new snapshot to report after this one is invalid.
	if err != nil || changed {
		d.sync.saveAfterReload = false
	}
	if errors.Is(err, errRemoteDisconnected) {
		// The host is checked again once the connection opens (reconnectRemote); a close waits
		// for that, as it does for a check that failed.
		d.checkFailed = true
		// log-exempt: 同一次失败已经记录过：连接丢失已记录为 remote_session_lost，状态栏显示重连。
		return
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		d.checkFailed = true
		a.emit(documentFailedLevel, documentEventOpenFailed, documentOpenFields(err))
		a.notifyError(d.name + ": " + i18n.Shared(a.language(), "desktop.document.externalReadFailed"))
		return
	}
	if errors.Is(err, os.ErrNotExist) && d.recreateMissing && !d.conflicted {
		return
	}
	if err == nil && !changed {
		// A recovered conflict was decided against the pre-crash hash. This watcher
		// compares with the newly observed disk baseline and cannot acknowledge it.
		if !d.recoveredConflict {
			a.clearDocumentConflict(d)
		}
		a.finishReloadSync(p, d)
		return
	}
	revision := uint64(d.view.Revision())
	state := core.DocumentState{Status: core.DocumentClean, Revision: revision}
	if d.conflicted {
		state.Status = core.DocumentConflict
		state.SavedRevision = uint64(min(d.savedRevision, d.view.Revision()))
	} else if d.dirty() || d.view.IsComposing() {
		state.Status = core.DocumentDirty
		state.SavedRevision = uint64(min(d.savedRevision, d.view.Revision()))
	}
	event := core.DocumentExternalChanged
	if errors.Is(err, os.ErrNotExist) {
		event = core.DocumentDiskConflict
	}
	ctx, cancel := context.WithTimeout(p.ctx, kernelCallTimeout)
	decision, decisionErr := a.kernel.ReduceDocument(ctx, state, core.DocumentEvent{Type: event})
	cancel()
	if decisionErr != nil {
		d.checkFailed = true
		a.emit(documentFailedLevel, documentEventOpenFailed, documentOpenFields(decisionErr))
		a.notifyError(d.name + ": " + i18n.Shared(a.language(), "desktop.document.externalReadFailed"))
		return
	}
	switch decision.Action {
	case core.DocumentReloadFromDisk:
		if !prepared {
			d.checkPending = true
			return
		}
		// The document is clean here, so its text is the file as it was before the change; local
		// history keeps it so a change made on disk can be undone (#2631). A Git operation the
		// user ran in Lithe changes the file on disk too; the snapshot names the user when the
		// file holds the bytes the operation left (document_host_writes.go).
		previous := d.view.TextSnapshot()
		if d.view.Reload(content) {
			if d.needsCodec() {
				d.diskBytes = observed
			}
			d.savedRevision = d.view.Revision()
			a.resetDocumentDocComments(d)
			a.clearDocumentConflict(d)
			a.refreshOpenFilesSearchIfActive(p)
			if !d.large {
				// The watcher skips open files. A server still starting will
				// receive this revision in its first Open instead of a Change.
				d.sync.saveAfterReload = d.sync.running || d.sync.opened || a.languageServerStarting(d.languageID)
				a.finishReloadSync(p, d)
				a.recordExternalChange(p, d.path, observed, historyTexts{beforeText: previous, afterText: d.view.TextSnapshot()})
			}
		} else {
			d.checkFailed = true
			fields := documentOpenFields(errors.New("document reload was not accepted"))
			a.emit(documentFailedLevel, documentEventOpenFailed, fields)
			a.notifyError(d.name + ": " + i18n.Shared(a.language(), "desktop.document.externalReadFailed"))
		}
	case core.DocumentShowConflict:
		d.conflictMissing = errors.Is(err, os.ErrNotExist)
		d.conflictContent = content
		d.conflictBytes = observed
		d.conflictGeneration++
		if !d.conflicted {
			d.conflicted = true
			a.operationRejected("document_external_change", "disk_conflict")
		}
	default:
		d.checkFailed = true
		fields := documentOpenFields(errors.New("unexpected document lifecycle action"))
		a.emit(documentFailedLevel, documentEventOpenFailed, fields)
		a.notifyError(d.name + ": " + i18n.Shared(a.language(), "desktop.document.externalReadFailed"))
	}
}
