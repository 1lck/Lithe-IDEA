package workbench

import (
	"context"
	"crypto/sha256"
	"io"
	"os"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// A Git operation the user runs in Lithe — a rollback, checkout, reset or update — writes the
// files on disk the way another program would, so document observation reloads the open files
// it changes as external changes. Local history names who caused each snapshot (#2631): such a
// reload names the user only when the file holds exactly the bytes the operation left, read
// right after it; any other version on disk, written during or after the operation by another
// program, still names an external program.

// hostWrittenFile is what a file held right after an operation of Lithe wrote it, and who ran
// the operation.
type hostWrittenFile struct {
	sum   [sha256.Size]byte
	actor *core.HistoryActor
}

// deferredExternalChange is an external change seen while an operation of Lithe was writing
// files: who caused it is known once the operation has ended.
type deferredExternalChange struct {
	path  string
	texts historyTexts
	sum   [sha256.Size]byte
}

// documentHostWrites follows the operations of Lithe that write the open files of a project.
// The zero value follows none.
type documentHostWrites struct {
	// running counts the operations that have started and not ended.
	running int
	// written is, by path, what an open file held right after the latest operation ended. An
	// entry is used by the next reload of its file, or dropped when the file closes.
	written map[string]hostWrittenFile
	// deferred are the reloads seen while an operation ran, recorded once none is running.
	deferred []deferredExternalChange
}

// backgroundHostWrite runs work as background does, for an operation of the user's that writes
// files of p on disk. Right after work it reads what each file open when it started holds, so
// a reload of exactly that version names the user in local history. A remote workspace keeps no
// local history, so its operations run as any other.
func (a *App) backgroundHostWrite(p *project, timeout time.Duration, work func(ctx context.Context) func(*App)) context.CancelFunc {
	if p == nil || p.remote != nil {
		return a.background(p, timeout, work)
	}
	var paths []string
	for _, d := range p.docs.list {
		if !d.virtual {
			paths = append(paths, d.path)
		}
	}
	p.docs.hostWrites.running++
	return a.background(p, timeout, func(ctx context.Context) func(*App) {
		apply := work(ctx)
		sums := hostWriteSums(paths)
		// Posted on its own rather than with apply, which is dropped once another project is
		// open: the count of running operations must always come down.
		a.post(func(a *App) { a.endHostWrite(p, sums, historyByUser) })
		return apply
	})
}

// hostWriteSums is the SHA-256 of what each file at paths holds, leaving out those it cannot
// read.
func hostWriteSums(paths []string) map[string][sha256.Size]byte {
	sums := make(map[string][sha256.Size]byte, len(paths))
	for _, path := range paths {
		file, err := os.Open(path)
		if err != nil {
			continue
		}
		hash := sha256.New()
		_, err = io.Copy(hash, file)
		_ = file.Close()
		if err == nil {
			sums[path] = [sha256.Size]byte(hash.Sum(nil))
		}
	}
	return sums
}

// endHostWrite ends an operation of actor's that left the files of sums as they hold, and
// records the external changes seen while operations ran once none is left.
func (a *App) endHostWrite(p *project, sums map[string][sha256.Size]byte, actor *core.HistoryActor) {
	w := &p.docs.hostWrites
	w.running--
	if w.written == nil {
		w.written = make(map[string]hostWrittenFile, len(sums))
	}
	for path, sum := range sums {
		w.written[path] = hostWrittenFile{sum: sum, actor: actor}
	}
	if w.running > 0 {
		return
	}
	deferred := w.deferred
	w.deferred = nil
	for _, change := range deferred {
		// A change seen during the operation that is not what it left came before its write,
		// so the operation's entry is kept for the reload of that write.
		a.recordLocalHistory(p, change.path, "externalChange", change.texts, a.externalChangeActor(p, change.path, change.sum, true))
	}
}

// recordExternalChange records, in local history, the texts of the open file at path around a
// reload from disk of observed, the bytes the file holds. While an operation of Lithe writes
// files it waits for the operation to end, to tell whether the operation wrote these bytes.
func (a *App) recordExternalChange(p *project, path string, observed []byte, texts historyTexts) {
	sum := sha256.Sum256(observed)
	if w := &p.docs.hostWrites; w.running > 0 {
		w.deferred = append(w.deferred, deferredExternalChange{path: path, texts: texts, sum: sum})
		return
	}
	a.recordLocalHistory(p, path, "externalChange", texts, a.externalChangeActor(p, path, sum, false))
}

// externalChangeActor is who caused the file at path to hold the bytes of sum: whoever ran the
// operation of Lithe that left exactly these bytes, and an external program otherwise. The
// operation's entry is used once; another version on disk replaces what it left and drops it
// too, unless keep says the version came before the operation's write.
func (a *App) externalChangeActor(p *project, path string, sum [sha256.Size]byte, keep bool) *core.HistoryActor {
	w := &p.docs.hostWrites
	written, ok := w.written[path]
	if ok && written.sum == sum {
		delete(w.written, path)
		return written.actor
	}
	if !keep {
		delete(w.written, path)
	}
	return historyByExternalProgram
}
