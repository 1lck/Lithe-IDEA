package workbench

import (
	"bytes"
	"context"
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
// Only plain UTF-8 is read this way: detecting and converting another encoding is a Core
// command that takes the whole file.

// largeDocumentMaxBytes is the largest file that opens as a large document. The text is held
// once in memory, with about four percent more for the tree over it.
const largeDocumentMaxBytes = 2 << 30

// readLargeDocument reads the file at path, of at most limit bytes, as a large document. Each
// part is classified by Core as it arrives, with the same rule as a whole file: a part that is
// not valid UTF-8 or holds binary controls stops the read with the error classifiedDocument
// gives. It runs on a worker and stops when ctx is done.
func readLargeDocument(ctx context.Context, path string, limit int64) (editorview.Content, error) {
	var builder rope.Builder
	// carry is the start of a character the end of the last part cut.
	var carry []byte
	first := true
	_, err := documentio.ReadStream(ctx, path, limit, func(part []byte) error {
		if first {
			first = false
			if bytes.HasPrefix(part, utf8BOM) {
				return errUnsupportedEncoding
			}
		}
		builder.Append(string(part))
		rest := part
		if len(carry) > 0 {
			// The character the last part began is classified with the bytes that finish it.
			need := min(leadLength(carry[0])-len(carry), len(rest))
			carry = append(carry, rest[:need]...)
			rest = rest[need:]
			if !utf8.FullRune(carry) {
				return nil
			}
			if err := classifyDocumentPart(carry); err != nil {
				return err
			}
			carry = carry[:0]
		}
		end := len(rest)
		for i := len(rest) - 1; i >= 0 && i >= len(rest)-(utf8.UTFMax-1); i-- {
			if utf8.RuneStart(rest[i]) {
				if !utf8.FullRune(rest[i:]) {
					end = i
				}
				break
			}
		}
		carry = append(carry, rest[end:]...)
		return classifyDocumentPart(rest[:end])
	})
	if err != nil {
		return editorview.Content{}, err
	}
	if len(carry) > 0 {
		// The file ends inside a character.
		return editorview.Content{}, errUnsupportedEncoding
	}
	return editorview.PrepareText(builder.Rope()), nil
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
func classifyDocumentPart(part []byte) error {
	if len(part) == 0 {
		return nil
	}
	kind, err := core.ClassifyDocumentText(part)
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
func checkLargeDocument(ctx context.Context, path string, baseline rope.Rope, missing bool) (content editorview.Content, changed bool, err error) {
	same, err := documentio.Matches(path, baseline, largeDocumentMaxBytes)
	if err != nil || same && !missing {
		return editorview.Content{}, false, err
	}
	read, err := readLargeDocument(ctx, path, largeDocumentMaxBytes)
	if err != nil {
		return editorview.Content{}, false, err
	}
	return read.Against(baseline), true, nil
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
