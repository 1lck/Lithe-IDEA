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
		return nil, errors.Join(err, unstageLibrary(library))
	}
	lengths := appendWords(nil, C.PROC_VERSION, uint32(len(library)), uint32(len(surface.descriptor)), uint32(len(surface.entry)))
	answer, ok := l.ask(2*processHangLimit, true, procOpen, lengths, []byte(library), []byte(surface.descriptor), []byte(surface.entry), request)
	if retainMappedSnapshot {
		go func() {
			<-l.exited
			// log-exempt: 预期的缺失：a file that something still reads stays, and SweepSnapshots deletes it at a later start.
			_ = unstageLibrary(library)
		}()
	} else {
		err = unstageLibrary(library) // the image outlives its file name, as in load
	}
	switch {
	case !ok:
		l.close()
		<-l.dead
		err = errors.Join(ErrLaunch, l.err, err)
	case answer.status == C.PROC_NOT_LOADED:
		err = errors.Join(ErrLaunch, err)
	case answer.status == C.PROC_UPDATED:
		err = errors.Join(errProcessUpdated, err)
	case answer.status != 0:
		err = errors.Join(surface.refused(answer.status), err)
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
	if err == nil && retainMappedSnapshot {
		err = markSnapshot(dst.Name())
	}
	if err != nil {
		return "", errors.Join(err, unstageLibrary(dst.Name()))
	}
	return dst.Name(), nil
}

func unstageLibrary(name string) error {
	err := removeSnapshot(name)
	if err == nil && retainMappedSnapshot {
		err = removeSnapshot(name + snapshotMarker)
	}
	return errors.Join(err, os.Remove(filepath.Dir(name)))
}
