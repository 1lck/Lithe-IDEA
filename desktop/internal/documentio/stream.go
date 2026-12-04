package documentio

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
)

// Text is document content a save writes without holding it as one slice: the editor's rope,
// or Bytes.
type Text interface {
	// Len is the number of bytes WriteTo writes.
	Len() int
	io.WriterTo
}

// Baseline is the content a guarded save expects the file to hold, compared with the file as
// it is read rather than with a copy of it: the editor's rope, or Bytes.
type Baseline interface {
	// Len is the number of bytes the file must hold.
	Len() int
	// EqualReader reports whether the reader holds exactly the baseline's bytes. An error is a
	// failure to read, never a difference.
	EqualReader(io.Reader) (bool, error)
}

// Bytes is a byte slice as Text and as Baseline.
type Bytes []byte

// Len implements Text and Baseline.
func (b Bytes) Len() int { return len(b) }

// WriteTo implements Text.
func (b Bytes) WriteTo(w io.Writer) (int64, error) {
	n, err := w.Write(b)
	return int64(n), err
}

// EqualReader implements Baseline.
func (b Bytes) EqualReader(src io.Reader) (bool, error) {
	buffer := make([]byte, min(streamBuffer, len(b)+1))
	rest := []byte(b)
	for {
		n, err := src.Read(buffer)
		if n > len(rest) || !bytes.Equal(buffer[:n], rest[:n]) {
			return false, nil
		}
		rest = rest[n:]
		if errors.Is(err, io.EOF) {
			return len(rest) == 0, nil
		}
		if err != nil {
			return false, err
		}
	}
}

// streamBuffer is how much of a file a stream holds at a time, and StreamPart how much
// ReadStream gives its caller at once.
const (
	streamBuffer = 1 << 20
	StreamPart   = streamBuffer
)

// holds reports whether file, which is size bytes long, holds expected. A file of another
// length differs without being read; the bytes are compared within limit, so a file that
// grows while it is read is a difference too.
func holds(file io.Reader, size int64, expected Baseline, limit int64) (bool, error) {
	if size != int64(expected.Len()) {
		return false, nil
	}
	return expected.EqualReader(io.LimitReader(file, limit+1))
}

// writeText writes data to file through one buffer and flushes it.
func writeText(file *os.File, data Text) error {
	writer := bufio.NewWriterSize(file, streamBuffer)
	if _, err := data.WriteTo(writer); err != nil {
		return err
	}
	return writer.Flush()
}

// ReadStream reads the regular file at path without following its final symlink and gives
// its bytes to part in order, at most StreamPart at a time. part must not keep the slice: it
// is used again for the next part. A file over limit is refused before any of it is read,
// and one that grows past limit while it is read is refused then; part has by then been given
// the bytes before, so its caller must drop what it built. Reading stops with ctx's error once
// ctx is done, and with part's error when it returns one. It returns the bytes read.
//
// Nothing is held in proportion to the file, so limit is bounded only by the caller's budget.
func ReadStream(ctx context.Context, path string, limit int64, part func([]byte) error) (read int64, err error) {
	if limit < 0 {
		return 0, ErrTooLarge
	}
	source, info, err := openReadable(path)
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, source.Close()) }()
	if info.Size() > limit {
		return 0, ErrTooLarge
	}
	buffer := make([]byte, int(min(max(info.Size()+1, 512), StreamPart)))
	for {
		if err = ctx.Err(); err != nil {
			return read, err
		}
		n, readErr := io.ReadFull(source, buffer)
		if read += int64(n); read > limit {
			return read, ErrTooLarge
		}
		if n > 0 {
			if err = part(buffer[:n]); err != nil {
				return read, err
			}
		}
		if errors.Is(readErr, io.EOF) || errors.Is(readErr, io.ErrUnexpectedEOF) {
			return read, nil
		}
		if readErr != nil {
			return read, readErr
		}
		if len(buffer) < StreamPart {
			// The file grew past the size it had when it was opened.
			buffer = make([]byte, StreamPart)
		}
	}
}

// Matches reports whether the regular file at path holds exactly expected, within limit. The
// file is compared as it is read, so checking a large document for a change on disk copies
// neither. A file over limit, or of another length, differs.
func Matches(path string, expected Baseline, limit int64) (same bool, err error) {
	source, info, err := openReadable(path)
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, source.Close()) }()
	if info.Size() > limit {
		return false, nil
	}
	return holds(source, info.Size(), expected, limit)
}
