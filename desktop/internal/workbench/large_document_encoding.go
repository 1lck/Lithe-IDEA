package workbench

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
	"runtime"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/documentio"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
)

// Large documents in other encodings than plain UTF-8.
//
// Core owns every encoding rule (encoding.go), and its commands decode and encode what they
// are given whole, which a file of gigabytes cannot be. So the file is cut into segments that
// end where a line ends, each is decoded by Core on its own into the rope, and a save encodes
// the rope a segment at a time into the file. A line break is where every encoding Core has can
// be cut: no character is in two segments, and none of them keeps state from a line to the next.
// Which bytes are a line break is all this file knows of an encoding: the byte 0x0A, which is
// part of no other character in the encodings that hold ASCII as it is, and the unit 0x000A at
// an even offset in UTF-16.
//
// A segment of nothing but ASCII is the same bytes as text in all of them but UTF-16, so it is
// taken as it is and Core is asked only about the segments that hold something else: a log in
// GBK that is mostly ASCII is read nearly as fast as one in UTF-8.
//
// Core's commands take and give their bytes as JSON, which is some megabytes a second on one
// processor. The segments are independent once the encoding is known, so they are decoded and
// encoded in a bounded window and taken in their order (inOrder).
//
// The bytes of such a file are not the editor's text, and they are not kept: a second copy of
// a gigabyte. What a guarded save and the check for a change on disk compare the file with is
// its length and its SHA-256 (largeIdentity), taken while it was read or written. The document
// keeps them where any other keeps the bytes of its file (document.diskBytes), so a conflict
// and its resolution carry them as they carry those bytes.

const (
	// largeSegmentBytes is about how long a segment is, the line that ends it included.
	largeSegmentBytes = 1 << 20
	// Limit concurrent JSON requests even on machines with many processors. A normal
	// segment can include the tail of the preceding read. Longer ones run alone.
	largeCodecWorkers = 10
	largeBufferBytes  = largeSegmentBytes + documentio.StreamPart
	// largeLineBytes is the longest line of a file in another encoding: a segment cannot end
	// inside a line, and Core takes no more than this at once.
	largeLineBytes = 32 << 20
)

// largeIdentity is the bytes of a file by their length and their SHA-256, as the baseline of
// a guarded save and of the check for a change on disk.
type largeIdentity struct {
	size int64
	sum  [sha256.Size]byte
}

// Len implements documentio.Baseline.
func (i *largeIdentity) Len() int { return int(i.size) }

// EqualReader implements documentio.Baseline.
func (i *largeIdentity) EqualReader(src io.Reader) (bool, error) {
	h := sha256.New()
	n, err := io.Copy(h, src)
	if err != nil {
		return false, err
	}
	return n == i.size && bytes.Equal(h.Sum(nil), i.sum[:]), nil
}

// bytes is the identity as a document keeps it in diskBytes.
func (i *largeIdentity) bytes() []byte {
	out := binary.BigEndian.AppendUint64(make([]byte, 0, 8+sha256.Size), uint64(i.size))
	return append(out, i.sum[:]...)
}

// largeIdentityOf is the identity kept in data by bytes, and nil when data is not one.
func largeIdentityOf(data []byte) *largeIdentity {
	if len(data) != 8+sha256.Size {
		return nil
	}
	identity := &largeIdentity{size: int64(binary.BigEndian.Uint64(data))}
	copy(identity.sum[:], data[8:])
	return identity
}

// largeRead is a large document as it was read.
type largeRead struct {
	content editorview.Content
	// encoding and hasBOM are as Core named them; encoding is "" for plain UTF-8, which has
	// no disk either: the file then holds the text's own bytes.
	encoding string
	hasBOM   bool
	// disk is the identity of the file's bytes (largeIdentity.bytes).
	disk []byte
	// lossy says an encoding the user chose could not decode all of the file.
	lossy bool
}

// openLargeDocument reads the file at path as a large document: as plain UTF-8 when it is
// that, and otherwise in the encoding Core detects. A file Core finds no encoding for is
// refused for the reason the plain read gave, so that a binary file is still told from text.
func openLargeDocument(ctx context.Context, kernel editorKernel, path string, limit int64) (largeRead, error) {
	content, err := readLargeDocument(ctx, path, limit)
	if err == nil {
		return largeRead{content: content}, nil
	}
	if kernel == nil || !errors.Is(err, errUnsupportedEncoding) && !errors.Is(err, errNotText) {
		return largeRead{}, err
	}
	read, decodeErr := decodeLargeDocument(ctx, kernel, path, limit, "")
	if decodeErr != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return largeRead{}, ctxErr
		}
		return largeRead{}, err
	}
	return read, nil
}

// decodeLargeDocument reads the file at path decoded by Core, a segment at a time: in
// encoding, or in the encoding Core detects when encoding is empty. A detected encoding must
// decode all of the file; one the caller chose decodes what it can, and lossy says it lost
// some.
func decodeLargeDocument(ctx context.Context, kernel editorKernel, path string, limit int64, encoding string) (largeRead, error) {
	var builder rope.Builder
	chosen := encoding != ""
	read := largeRead{encoding: encoding}
	sum := sha256.New()
	var pending []byte
	first := true
	// settled says Core has decoded a segment, and so named the encoding of the others.
	settled := false
	// Only the reader touches spare. Each worker returns its input with its result;
	// it cannot be overwritten while Core is still reading it.
	var spare [][]byte
	type decodedSegment struct {
		text        string
		lossy       bool
		interiorBOM bool
		input       []byte
	}
	segments := inOrder[decodedSegment]{take: func(segment decodedSegment) error {
		if segment.input != nil {
			spare = append(spare, segment.input[:0])
		}
		if segment.lossy {
			if !chosen {
				return errUnsupportedEncoding
			}
			read.lossy = true
		}
		// Core treats every request as a whole file. A mark it consumed away from
		// file offset zero belongs to the text. Append separately to avoid a copy.
		if segment.interiorBOM {
			builder.Append("\ufeff")
		}
		builder.Append(segment.text)
		return nil
	}}
	// Drop a long line's backing array instead of retaining it until EOF.
	keepSuffix := func(buffer, rest []byte) []byte {
		if cap(buffer) > largeBufferBytes {
			return bytes.Clone(rest)
		}
		return buffer[:copy(buffer, rest)]
	}
	// take consumes a prefix of pending. Transfer the buffer to asynchronous Core
	// jobs; only the suffix after the last line break moves to the next buffer.
	take := func(n int) error {
		if n == 0 {
			return nil
		}
		segment, rest := pending[:n], pending[n:]
		start := first
		first = false
		// After Core identifies UTF-8, valid continuation segments are already text.
		// Explicitly chosen invalid input must still go through Core for lossy decoding.
		id := read.encoding
		plain := settled && (id == "utf-8-bom" || id == "utf-8") && (!chosen || utf8.Valid(segment))
		if plain || !isUTF16(id) && isASCII(segment) && bytes.IndexByte(segment, 0) < 0 {
			// ASCII alone says nothing about the encoding. Core still checks for controls.
			text := string(segment)
			pending = keepSuffix(pending, rest)
			return segments.add(func() (decodedSegment, error) {
				return decodedSegment{text: text}, classifyDocumentPart(text)
			})
		}
		if settled && cap(pending) <= largeBufferBytes {
			if err := segments.add(func() (decodedSegment, error) {
				decoded, err := kernel.DecodeFileBytes(ctx, segment, id)
				return decodedSegment{text: decoded.Text, lossy: decoded.Lossy, input: segment, interiorBOM: decoded.HasBOM}, err
			}); err != nil {
				return err
			}
			pending = nil
			if last := len(spare) - 1; last >= 0 {
				pending, spare = spare[last], spare[:last]
			} else if len(rest) > 0 {
				pending = make([]byte, 0, largeBufferBytes)
			}
			pending = append(pending, rest...)
			return nil
		}
		// The first segment Core decodes says which encoding the file is in, and whether a byte
		// order mark leads it; the ones after it are decoded in that encoding.
		// Preserve the order of earlier ASCII segments and keep oversized requests
		// out of the parallel window.
		if err := segments.finish(false); err != nil {
			return err
		}
		decoded, err := kernel.DecodeFileBytes(ctx, segment, id)
		if err != nil {
			return err
		}
		settled = true
		read.encoding = decoded.Encoding
		if start {
			read.hasBOM = decoded.HasBOM
		}
		pending = keepSuffix(pending, rest)
		return segments.take(decodedSegment{text: decoded.Text, lossy: decoded.Lossy, interiorBOM: !start && decoded.HasBOM})
	}
	size, err := documentio.ReadStream(ctx, path, limit, func(part []byte) error {
		sum.Write(part)
		pending = append(pending, part...)
		for len(pending) >= largeSegmentBytes {
			cut := segmentEnd(pending, read.encoding)
			if cut == 0 {
				if len(pending) > largeLineBytes {
					return errUnsupportedEncoding
				}
				break
			}
			if err := take(cut); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		err = take(len(pending))
	}
	// Every segment handed over is finished before the answer, also when the read stopped.
	if finishErr := segments.finish(err != nil); err == nil {
		err = finishErr
	}
	if err != nil {
		return largeRead{}, err
	}
	read.content = editorview.PrepareText(builder.Rope())
	if (read.encoding == "" || read.encoding == "utf-8") && !read.hasBOM && !read.lossy {
		// Plain UTF-8 after all: the file holds the text's own bytes.
		read.encoding = ""
		return read, nil
	}
	identity := largeIdentity{size: size}
	sum.Sum(identity.sum[:0])
	read.disk = identity.bytes()
	return read, nil
}

// segmentEnd is how many bytes of data, the start of which is where a segment starts, make
// the longest segment that ends where a line ends: 0 when data holds no line break. Before the
// encoding is known, data is taken for UTF-16 when it holds a zero byte, which text in the
// other encodings does not.
func segmentEnd(data []byte, encoding string) int {
	if !isUTF16(encoding) && (encoding != "" || bytes.IndexByte(data, 0) < 0) {
		return bytes.LastIndexByte(data, '\n') + 1
	}
	// The unit 0x000A, whose bytes are in either order, at an even offset.
	for i := len(data)&^1 - 2; i >= 0; i -= 2 {
		if data[i] == '\n' && data[i+1] == 0 || data[i] == 0 && data[i+1] == '\n' {
			return i + 2
		}
	}
	return 0
}

func isUTF16(encoding string) bool {
	return len(encoding) >= 6 && encoding[:6] == "utf-16"
}

func isASCII(data []byte) bool {
	for _, b := range data {
		if b >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// encodedRope is a large document's text as the bytes of its file in an encoding, for a save:
// documentio.Text written a segment at a time, each encoded by Core. Core refuses a character
// the encoding cannot hold; the save then fails and the file is as it was.
type encodedRope struct {
	ctx      context.Context
	kernel   editorKernel
	text     rope.Rope
	encoding string
	bom      bool
	// written is the bytes of the last WriteTo that reached its end.
	written *largeIdentity
}

// Len implements documentio.Text. The bytes are not known before they are encoded: until
// WriteTo has reached its end, Len is the most the text can take, two bytes for each of its
// own and a byte order mark, which is what a save holds against its limit. After it, Len is
// what was written, which is what a file written in place is cut to.
func (e *encodedRope) Len() int {
	if e.written != nil {
		return int(e.written.size)
	}
	return 2*e.text.Len() + 4
}

// check encodes the text without writing it, so that a character the encoding cannot hold is
// found before a file written in place is touched.
func (e *encodedRope) check() error {
	_, err := e.WriteTo(io.Discard)
	return err
}

// WriteTo implements documentio.Text.
func (e *encodedRope) WriteTo(w io.Writer) (int64, error) {
	sum := sha256.New()
	out := io.MultiWriter(w, sum)
	var total int64
	encoded := inOrder[[]byte]{take: func(data []byte) error {
		written, err := out.Write(data)
		total += int64(written)
		return err
	}}
	first := true
	segment := make([]byte, 0, largeSegmentBytes+4096)
	flush := func(n int) error {
		if n == 0 && !first {
			return nil
		}
		bom := e.bom && first
		first = false
		var err error
		if !bom && !isUTF16(e.encoding) && (e.encoding == "utf-8" || e.encoding == "utf-8-bom" || isASCII(segment[:n])) {
			// These bytes already have their disk representation. Drain earlier jobs
			// before writing directly from the reusable buffer, including to the hash.
			if err = encoded.finish(false); err == nil {
				err = encoded.take(segment[:n])
			}
		} else {
			text := string(segment[:n])
			err = encoded.add(func() ([]byte, error) {
				result, err := e.kernel.EncodeFileText(e.ctx, text, e.encoding, &bom)
				return result.Bytes, err
			})
		}
		segment = segment[:copy(segment, segment[n:])]
		return err
	}
	var err error
	e.text.Chunks(0, e.text.Len(), func(chunk string) bool {
		segment = append(segment, chunk...)
		if len(segment) < largeSegmentBytes {
			return true
		}
		// To the end of a line when there is one; a line longer than a segment is cut where a
		// character ends, which every encoding takes as well.
		n := bytes.LastIndexByte(segment, '\n') + 1
		if n == 0 {
			for n = len(segment); n > 0 && !utf8.RuneStart(segment[n-1]); n-- {
			}
			if n > 0 && utf8.FullRune(segment[n-1:]) {
				n = len(segment)
			} else if n > 0 {
				n--
			}
		}
		err = flush(n)
		return err == nil
	})
	if err == nil {
		err = flush(len(segment))
	}
	if finishErr := encoded.finish(err != nil); err == nil {
		err = finishErr
	}
	if err != nil {
		return total, err
	}
	e.written = &largeIdentity{size: total}
	sum.Sum(e.written.sum[:0])
	return total, nil
}

// inOrder runs a bounded window of jobs on other goroutines and gives
// what they return to take in the order the jobs were added, on the goroutine that adds them.
// It stops at the first failure, of a job or of take, in that order.
type inOrder[T any] struct {
	take    func(T) error
	running []chan orderedResult[T]
}

type orderedResult[T any] struct {
	value T
	err   error
}

// add starts job after waiting for the oldest when the window is full.
func (o *inOrder[T]) add(job func() (T, error)) error {
	if len(o.running) >= min(runtime.GOMAXPROCS(0), largeCodecWorkers) {
		if err := o.next(); err != nil {
			return err
		}
	}
	done := make(chan orderedResult[T], 1)
	o.running = append(o.running, done)
	go func() {
		value, err := job()
		done <- orderedResult[T]{value, err}
	}()
	return nil
}

// next waits for the oldest job and takes its result.
func (o *inOrder[T]) next() error {
	result := <-o.running[0]
	o.running = o.running[1:]
	if result.err != nil {
		return result.err
	}
	return o.take(result.value)
}

// finish waits for every job added. Their results are taken in order up to the first failure,
// which it returns; with drop, or after that failure, they are waited for and dropped.
func (o *inOrder[T]) finish(drop bool) error {
	var failure error
	for len(o.running) > 0 {
		if drop || failure != nil {
			<-o.running[0]
			o.running = o.running[1:]
			continue
		}
		failure = o.next()
	}
	return failure
}

var (
	_ documentio.Baseline = (*largeIdentity)(nil)
	_ documentio.Text     = (*encodedRope)(nil)
)
