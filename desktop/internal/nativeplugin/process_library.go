//go:build cgo

package nativeplugin

/*
#include "process.h"
*/
import "C"

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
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
// SweepSnapshots deletes them at a later start.
var stagedLibraries struct {
	sync.Mutex
	names map[string]string
}

// stageLibrary verifies the approved library and a private copy of it, which is what the
// process loads. Plugins could have changed either since the last time.
func stageLibrary(ctx context.Context, o Options) (name string, err error) {
	if err := o.checkLibrary(); err != nil {
		return "", err
	}
	src, size, err := o.openLibrary()
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, src.Close()) }()
	stagedLibraries.Lock()
	defer stagedLibraries.Unlock()
	if name := stagedLibraries.names[o.SHA256]; name != "" {
		if err := o.verify(io.Discard, sourceReader{ctx, src}, size); err != nil {
			return "", err
		}
		// log-exempt: 预期的缺失：a copy that is gone or was changed is replaced below.
		if copied, err := openSource(filepath.Dir(name), filepath.Base(name)); err == nil {
			err = errors.Join(o.verify(io.Discard, sourceReader{ctx, copied}, size), copied.Close())
			if err == nil {
				return name, nil
			}
		}
		if _, err := src.Seek(0, io.SeekStart); err != nil {
			return "", err
		}
	}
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
	err = errors.Join(o.verify(dst, sourceReader{ctx, src}, size), dst.Close())
	if err == nil {
		err = markSnapshot(dst.Name())
	}
	if err != nil {
		return "", errors.Join(err, removeSnapshot(dst.Name()), os.Remove(dir))
	}
	if stagedLibraries.names == nil {
		stagedLibraries.names = make(map[string]string)
	}
	stagedLibraries.names[o.SHA256] = dst.Name()
	return dst.Name(), nil
}

// verify copies a library and reports whether it is the approved one.
func (o Options) verify(to io.Writer, from io.Reader, size int64) error {
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(to, hash), io.LimitReader(from, size+1))
	if err == nil && (n != size || hex.EncodeToString(hash.Sum(nil)) != o.SHA256) {
		err = errors.New("native library SHA-256 mismatch")
	}
	return err
}
