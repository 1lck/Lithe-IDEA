package sessions

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/klauspost/compress/zstd"
)

// Compressed logs are archives that do not grow. The stamp and the fingerprint of the cache are of
// the file on disk, while the offsets of a parser and of ranges are of its decoded bytes.

const (
	maxDecodedBytes = 1 << 30
	// maxDecodedWindow bounds the memory of decoding, whatever a file asks for.
	maxDecodedWindow = 64 << 20
	readBuffer       = 64 << 10
)

// compression is the suffix of an archived JSON Lines file, "" for a file that is none.
type compression string

const (
	zstdArchive compression = ".zst"
	gzipArchive compression = ".gz"
)

func compressionOf(path string) compression {
	for _, suffix := range []compression{zstdArchive, gzipArchive} {
		if plain, ok := strings.CutSuffix(path, string(suffix)); ok && strings.HasSuffix(plain, ".jsonl") {
			return suffix
		}
	}
	return ""
}

func (c compression) decode(file io.ReaderAt, size uint64) (io.ReadCloser, error) {
	reader := io.NewSectionReader(file, 0, int64(size))
	if c == gzipArchive {
		// A gzip file may hold several members, one after the other.
		return gzip.NewReader(reader)
	}
	decoder, err := zstd.NewReader(reader, zstd.WithDecoderConcurrency(1), zstd.WithDecoderLowmem(true), zstd.WithDecoderMaxWindow(maxDecodedWindow))
	if err != nil {
		return nil, err
	}
	return decoder.IOReadCloser(), nil
}

// decodedSize decodes the whole file, so an archive that is cut short never replaces the records
// of a complete one.
func (c compression) decodedSize(ctx context.Context, file io.ReaderAt, size uint64) (uint64, error) {
	reader, err := c.decode(file, size)
	if err != nil {
		return 0, readFailed(err)
	}
	defer reader.Close()
	buffer := make([]byte, readBuffer)
	decoded := uint64(0)
	for {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		n, err := reader.Read(buffer)
		decoded += uint64(n)
		if errors.Is(err, io.EOF) {
			return decoded, nil
		}
		if err == nil && decoded > maxDecodedBytes {
			err = errors.New("the decoded file is too large")
		}
		if err != nil {
			return 0, readFailed(err)
		}
	}
}

// read reads ranges, which are in order and do not overlap, in one pass, as each needs the bytes
// before it decoded. It is nil when the file changed since the cache read it.
func (c compression) read(ctx context.Context, file *os.File, last cursor, ranges []ByteRange) ([][]byte, error) {
	info, err := file.Stat()
	if err != nil {
		return nil, readFailed(err)
	}
	stamp := stampOf(info)
	print, err := fingerprint(file, stamp.size)
	if err != nil {
		return nil, readFailed(err)
	}
	if last.stamp == nil || *last.stamp != stamp || string(print) != string(last.fingerprint) {
		return nil, nil
	}
	reader, err := c.decode(file, stamp.size)
	if err != nil {
		return nil, readFailed(err)
	}
	defer reader.Close()
	contents := make([][]byte, 0, len(ranges))
	position := uint64(0)
	for _, wanted := range ranges {
		for position < wanted.Start {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			n, err := io.CopyN(io.Discard, reader, int64(min(wanted.Start-position, 1<<20)))
			position += uint64(n)
			if err != nil {
				return nil, readFailed(err)
			}
		}
		bytes := make([]byte, wanted.End-wanted.Start)
		if _, err := io.ReadFull(reader, bytes); err != nil {
			return nil, readFailed(err)
		}
		position = wanted.End
		contents = append(contents, bytes)
	}
	return contents, nil
}
