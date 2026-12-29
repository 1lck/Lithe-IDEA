package workbench

import (
	"bytes"
	"context"
	"runtime"
	"sync"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/documentio"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// A large document is a file of this computer over the budget every other reader of a file
// keeps (search preferences, 16 MiB unless the user raised it). The whole-file path reads such
// a file into one slice, hands that slice to Core and copies it again for each feature that
// works on the whole text; a file of gigabytes cannot take that. A large document is instead
// read a part at a time into the editor's rope (rope.Builder), which then holds the only copy
// of the text, and it is saved and compared with the disk from the rope through fixed buffers
// (documentio.WriteGuardedText, documentio.Matches).
//
// What a large document keeps is what costs the same whatever its size: syntax colours of the
// rows in view, editing, undo, selection, going to a line, saving and noticing a change on
// disk. What it gives up is every feature that reads or sends the whole text on a change:
// language servers and the plugin features that follow them, drafts kept for recovery, local
// history, auto-save, Git markers, folding, the outline, the rendered page of a Markdown file
// and find. It has no language for these to be selected by; its grammar still colours it.
//
// This file reads plain UTF-8, whose bytes are the text. A file in another encoding is decoded
// by Core a segment at a time (large_document_encoding.go).

// largeDocumentMaxBytes is the largest file that opens as a large document. The text is held
// once in memory, with about four percent more for the tree over it.
const largeDocumentMaxBytes = 2 << 30

// readLargeDocument reads the file at path, of at most limit bytes, as a large document. Each
// part is classified by Core, with the same rule as a whole file: a part that is not valid
// UTF-8 or holds binary controls stops the read with the error classifiedDocument gives. The
// parts are classified on several goroutines while the next ones are read, since Core judges
// each character by itself. It runs on a worker and stops when ctx is done.
func readLargeDocument(ctx context.Context, path string, limit int64) (editorview.Content, error) {
	var builder rope.Builder
	classifier := newPartClassifier()
	// carry is the start of a character the end of the last part cut.
	var carry []byte
	first := true
	_, err := documentio.ReadStream(ctx, path, limit, func(part []byte) error {
		if err := classifier.failure(); err != nil {
			return err
		}
		if first {
			first = false
			if bytes.HasPrefix(part, utf8BOM) {
				return errUnsupportedEncoding
			}
		}
		// The rope keeps this copy of the part, and Core reads the same memory.
		text := string(part)
		builder.Append(text)
		if len(carry) > 0 {
			// The character the last part began is classified with the bytes that finish it.
			need := min(leadLength(carry[0])-len(carry), len(text))
			carry = append(carry, text[:need]...)
			text = text[need:]
			if !utf8.FullRune(carry) {
				return nil
			}
			if err := classifyDocumentPart(string(carry)); err != nil {
				return err
			}
			carry = carry[:0]
		}
		end := len(text)
		for i := len(text) - 1; i >= 0 && i >= len(text)-(utf8.UTFMax-1); i-- {
			if utf8.RuneStart(text[i]) {
				if !utf8.FullRuneInString(text[i:]) {
					end = i
				}
				break
			}
		}
		carry = append(carry, text[end:]...)
		classifier.submit(text[:end])
		return nil
	})
	// Every part handed over is judged before the answer, also when the read stopped early.
	if classifyErr := classifier.wait(); classifyErr != nil {
		err = classifyErr
	}
	if err != nil {
		return editorview.Content{}, err
	}
	if len(carry) > 0 {
		// The file ends inside a character.
		return editorview.Content{}, errUnsupportedEncoding
	}
	return editorview.PrepareText(builder.Rope()), nil
}

// partClassifier classifies the parts of a file on as many goroutines as there are
// processors, while the file is still being read. It reports the failure of the earliest part
// that has one, so the answer does not depend on which goroutine finished first.
type partClassifier struct {
	// slots bounds the parts being classified at once; submit waits for one.
	slots   chan struct{}
	running sync.WaitGroup
	mu      sync.Mutex
	next    int
	// failed is the index of the earliest part that failed with err, while err is set.
	failed int
	err    error
}

func newPartClassifier() *partClassifier {
	return &partClassifier{slots: make(chan struct{}, runtime.GOMAXPROCS(0))}
}

// submit classifies part, which ends where a character ends, on another goroutine.
func (c *partClassifier) submit(part string) {
	if part == "" {
		return
	}
	index := c.next
	c.next++
	c.slots <- struct{}{}
	c.running.Add(1)
	go func() {
		defer func() {
			<-c.slots
			c.running.Done()
		}()
		if err := classifyDocumentPart(part); err != nil {
			c.mu.Lock()
			if c.err == nil || index < c.failed {
				c.failed, c.err = index, err
			}
			c.mu.Unlock()
		}
	}()
}

// failure is the failure of a part classified so far, which stops the read early.
func (c *partClassifier) failure() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// wait waits for the parts submitted and returns the failure of the earliest that has one.
func (c *partClassifier) wait() error {
	c.running.Wait()
	return c.failure()
}

// leadLength is how many bytes the character that starts with lead takes in UTF-8, and 1 for
// a byte that starts none: Core then refuses it.
func leadLength(lead byte) int {
	switch {
	case lead >= 0xF0:
		return 4
	case lead >= 0xE0:
		return 3
	case lead >= 0xC0:
		return 2
	}
	return 1
}

// classifyDocumentPart is classifiedDocument for a part of a file that ends where a
// character ends.
func classifyDocumentPart(part string) error {
	if part == "" {
		return nil
	}
	kind, err := core.ClassifyDocumentString(part)
	if err != nil {
		return err
	}
	switch kind {
	case core.DocumentInvalidUTF8:
		return errUnsupportedEncoding
	case core.DocumentBinary:
		return errNotText
	}
	return nil
}

// checkLargeDocument is one check of a large document's file against baseline, the text it was
// read or last saved as. The file is compared as it is read; only one that differs, or one the
// user chose to save though it was deleted (missing), is read again, and content is then its
// text with the change from baseline. A file that is gone gives the system's error, as the
// check of any other document does.
//
// disk is nil for plain UTF-8. Otherwise it is the identity of the file's bytes
// (largeIdentity): the file is compared with that and decoded in encoding, and observed is
// the identity of what was read.
func checkLargeDocument(ctx context.Context, kernel editorKernel, path string, baseline rope.Rope, missing bool, encoding string, disk []byte) (content editorview.Content, changed bool, observed []byte, err error) {
	var expected documentio.Baseline = baseline
	if identity := largeIdentityOf(disk); identity != nil {
		expected = identity
	}
	same, err := documentio.Matches(path, expected, largeDocumentMaxBytes)
	if err != nil || same && !missing {
		return editorview.Content{}, false, nil, err
	}
	if disk != nil {
		if kernel == nil {
			return editorview.Content{}, false, nil, errUnsupportedEncoding
		}
		read, err := decodeLargeDocument(ctx, kernel, path, largeDocumentMaxBytes, encoding)
		if err != nil {
			return editorview.Content{}, false, nil, err
		}
		return read.content.Against(baseline), true, read.disk, nil
	}
	read, err := readLargeDocument(ctx, path, largeDocumentMaxBytes)
	if err != nil {
		return editorview.Content{}, false, nil, err
	}
	return read.Against(baseline), true, nil, nil
}

// refuseLarge reports whether d is a large document, which does not have the feature a
// command asked for, and says so. Features that run by themselves are skipped without a word.
func (a *App) refuseLarge(d *document) bool {
	if d == nil || !d.large {
		return false
	}
	a.notifyInfo(i18n.Shared(a.language(), "desktop.editor.largeDocumentUnavailable"))
	return true
}
