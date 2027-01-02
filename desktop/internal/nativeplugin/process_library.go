//go:build cgo

package nativeplugin

/*
#include "process.h"
*/
import "C"

import (
	"context"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sync"
)

var errProcessUpdated = errors.New("nativeplugin: Lithe was updated; restart it to use this plugin")

// startProcess starts a process and opens the library there. It verifies the library
// again each time, so a replaced file never runs unapproved. request is what the
// surface tells the library's side of it.
func startProcess[S any](ctx context.Context, o Options, executable string, wake func(), surface *processSurface[S], request []byte) (*processLink[S], error) {
	library, err := stageLibrary(ctx, o)
	if err != nil {
		return nil, err
	}
	l, err := startProcessLink(executable, wake, surface.receiver())
	if err != nil {
		return nil, err
	}
	lengths := appendWords(nil, C.PROC_VERSION, uint32(len(library)), uint32(len(surface.descriptor)), uint32(len(surface.entry)))
	answer, ok := l.ask(2*processHangLimit, true, procOpen, lengths, []byte(library), []byte(surface.descriptor), []byte(surface.entry), request)
	switch {
	case !ok:
		l.close()
		<-l.dead
		err = errors.Join(ErrLaunch, l.err)
	case answer.status == C.PROC_NOT_LOADED:
		err = ErrLaunch
	case answer.status == C.PROC_UPDATED:
		err = errProcessUpdated
	case answer.status != 0:
		err = surface.refused(answer.status)
	}
	if err == nil {
		err = ctx.Err()
	}
	m := wireReader{data: answer.body}
	l.features = m.u64()
	if err == nil && m.bad {
		err = errProcessMessage
	}
	if err != nil {
		l.close()
		return nil, err
	}
	return l, nil
}

// stagedLibraries are the private copies that processes load, by digest. Every process
// of a library maps the same file, because macOS examines one it has not seen before for
// a tenth of a second and more, and because its pages are in memory only once then.
// The first copy of a run may be one an earlier run left (keptSnapshot). SweepSnapshots
// deletes them at a later start.
var stagedLibraries struct {
	sync.Mutex
	names map[string]string
	// The in-process loader holds a different lock and uses its own buffer.
	buffer [32 << 10]byte
}

// stageLibrary verifies the package on every open, and reuses a private copy
// only if it still contains exactly the requested entry and dependencies.
func stageLibrary(ctx context.Context, o Options) (name string, err error) {
	if err := o.checkLibrary(); err != nil {
		return "", err
	}
	stagedLibraries.Lock()
	defer stagedLibraries.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	sources, _, err := o.openLibraries()
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, sources.close()) }()
	key := imageKey(o)
	buf := stagedLibraries.buffer[:]
	if cached := stagedLibraries.names[key]; cached != "" {
		if err := sources.verify(ctx, buf); err != nil {
			return "", err
		}
		if sources.matchesSnapshot(ctx, cached, buf) {
			return cached, nil
		}
		// A sweep or a damaged copy invalidates only this cached path.
		delete(stagedLibraries.names, key)
	}
	if name, err = keptSnapshot(ctx, sources, buf); err != nil {
		return "", err
	}
	if name == "" {
		var snapshot stagedLibrary
		if err := snapshot.create(ctx, sources, buf, true); err != nil {
			return "", errors.Join(err, snapshot.remove())
		}
		name = snapshot.files[0]
	}
	if stagedLibraries.names == nil {
		stagedLibraries.names = make(map[string]string)
	}
	stagedLibraries.names[key] = name
	return name, nil
}

// matchesSnapshot rejects extra files in the loader's search directory and
// reopens every image through the same no-links boundary as the package.
func (files librarySet) matchesSnapshot(ctx context.Context, name string, buf []byte) bool {
	dir := filepath.Dir(name)
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || !ownSnapshotDir(info) {
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != len(files)+1 {
		return false
	}
	marker := filepath.Base(name) + snapshotMarker
	index := slices.IndexFunc(entries, func(entry os.DirEntry) bool { return entry.Name() == marker })
	if index < 0 {
		return false
	}
	recorded, ok := snapshotRecord(dir, entries[index], entries)
	if !ok || len(recorded) != len(files) {
		return false
	}
	for i, src := range files {
		base := path.Base(src.declaration.Library)
		if i == 0 {
			base = filepath.Base(name)
		}
		if !slices.Contains(recorded, base) {
			return false
		}
		copy, err := openSource(dir, base)
		if err != nil {
			return false
		}
		src.file = copy
		info, statErr := copy.Stat()
		valid := statErr == nil && info.Mode().IsRegular() && src.verify(ctx, io.Discard, buf, i == 0) == nil
		if err := copy.Close(); err != nil || !valid {
			return false
		}
	}
	return ctx.Err() == nil
}
