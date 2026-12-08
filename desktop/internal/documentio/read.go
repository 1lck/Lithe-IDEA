package documentio

import (
	"errors"
	"io"
)

// ReadFile opens the object without following the final symlink, verifies that
// the opened object is a regular file, and bounds the bytes actually read. It
// permits hard links: their effect matters only when a later write is requested.
func ReadFile(path string) (data []byte, err error) {
	return ReadFileLimit(path, maxBytes)
}

// ReadFileLimit reads a regular file without following its final symlink and
// refuses content beyond limit, including bytes added after the size check.
// It is intended for small native metadata whose limit comes from a Core contract.
func ReadFileLimit(path string, limit int64) (data []byte, err error) {
	if limit < 0 || limit > maxNativeBytes {
		return nil, ErrTooLarge
	}
	source, info, err := openReadable(path)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, source.Close()) }()
	if info.Size() > limit {
		return nil, ErrTooLarge
	}
	return readBoundedLimit(source, info.Size(), limit)
}

// ReadFilePrefix reads up to limit bytes of a regular file without following its
// final symlink. Unlike ReadFileLimit, a file larger than limit returns its first
// limit bytes instead of ErrTooLarge.
func ReadFilePrefix(path string, limit int64) (data []byte, err error) {
	if limit < 0 || limit > maxNativeBytes {
		return nil, ErrTooLarge
	}
	source, info, err := openReadable(path)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, source.Close()) }()
	if limit == 0 {
		return nil, nil
	}
	return readBoundedPrefix(source, info.Size(), limit)
}

func readBoundedPrefix(source io.Reader, size, limit int64) ([]byte, error) {
	if limit <= 0 {
		return nil, nil
	}
	// Request size+1 when size < limit so ordinary files hit EOF in a single ReadFull.
	initial := min(max(int64(512), min(size, limit-1)+1), limit)
	buffer := make([]byte, int(initial))
	n, err := io.ReadFull(io.LimitReader(source, limit), buffer)
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return buffer[:n], nil
	}
	if err != nil {
		return nil, err
	}
	if int64(n) >= limit {
		return buffer[:n], nil
	}
	more, err := io.ReadAll(io.LimitReader(source, limit-int64(n)))
	if err != nil {
		return nil, err
	}
	return append(buffer[:n], more...), nil
}

// readBoundedLimit enforces the budget even when a file grows after its size check.
func readBoundedLimit(source io.Reader, size, limit int64) ([]byte, error) {
	if size > limit {
		return nil, ErrTooLarge
	}
	data, err := readBoundedPrefix(source, size, limit+1)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, ErrTooLarge
	}
	return data, nil
}
