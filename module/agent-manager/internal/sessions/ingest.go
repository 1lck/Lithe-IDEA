package sessions

import (
	"bufio"
	"crypto/sha256"
	"errors"
	"io"
	"io/fs"
	"math"
)

const (
	// MaxChunkBytes bounds the whole lines handed to a parser at once, so that a sync does not
	// blow up the memory of plugin backends. A longer line is handed over alone.
	MaxChunkBytes = 512 << 10
	// MaxLineBytes is the longest line handed to a parser. Agents can write a whole attachment on
	// one line; longer lines are skipped, counted, and never held in memory whole.
	MaxLineBytes = 16 << 20
	// fingerprintEdge is how much of each end of the read part of a file its fingerprint covers.
	fingerprintEdge = 4096
)

type chunkLimits struct{ chunk, line int }

var defaultLimits = chunkLimits{MaxChunkBytes, MaxLineBytes}

// fileStamp is the size and the modification time, in milliseconds, of a file.
type fileStamp struct {
	size       uint64
	modifiedMs int64
}

func stampOf(info fs.FileInfo) fileStamp {
	return fileStamp{uint64(info.Size()), info.ModTime().UnixMilli()}
}

// cursor is what the cache remembers of a file between syncs. offset is the end of the last whole
// line read, and fingerprint that of the bytes before it. stamp is nil while a pass is unfinished,
// so the next sync never takes the file as unchanged.
type cursor struct {
	offset      uint64
	stamp       *fileStamp
	fingerprint []byte
}

type readPlan int

const (
	// readFromStart reads a file that is new, shrank or changed, and drops what came from it.
	readFromStart readPlan = iota
	readAppended
	readNothing
)

// planRead decides how to read a file that has stamp now. Agents append to their files, so a sync
// normally reads only what was added.
func planRead(file io.ReaderAt, stamp fileStamp, last *cursor) (readPlan, error) {
	if last == nil {
		return readFromStart, nil
	}
	if last.stamp != nil && *last.stamp == stamp {
		return readNothing, nil
	}
	if stamp.size < last.offset {
		return readFromStart, nil
	}
	current, err := fingerprint(file, last.offset)
	if err != nil {
		return 0, err
	}
	if string(current) != string(last.fingerprint) {
		return readFromStart, nil
	}
	return readAppended, nil
}

// fingerprint covers both ends of the bytes before offset. Appending never changes it. A rewrite
// that keeps both ends and the length is not detected, which agents that append do not do.
func fingerprint(file io.ReaderAt, offset uint64) ([]byte, error) {
	head := min(offset, fingerprintEdge)
	tail := max(offset-min(offset, fingerprintEdge), head)
	hash := sha256.New()
	for _, part := range [][2]uint64{{0, head}, {tail, offset}} {
		bytes := make([]byte, part[1]-part[0])
		if n, err := file.ReadAt(bytes, int64(part[0])); n < len(bytes) {
			return nil, err
		}
		hash.Write(bytes)
	}
	return hash.Sum(nil), nil
}

// lineProgress is what a pass read: end is just past the last whole line, and bytesRead includes a
// partial one after it.
type lineProgress struct {
	end, bytesRead, skippedLines uint64
}

// readLines hands the whole lines of reader, which is at offset start of the file, to onChunk,
// reading at most limit bytes. The bytes of a chunk are contiguous: a skipped line ends the chunk
// before it. A last line without a newline waits for a later pass, when the agent has finished it.
func readLines(reader io.Reader, start, limit uint64, limits chunkLimits, onChunk func(offset uint64, bytes []byte) error) (lineProgress, error) {
	// The buffer of a chunk is not reused, as a parser may still be sending it.
	buffered := bufio.NewReaderSize(io.LimitReader(reader, int64(min(limit, math.MaxInt64))), 64<<10)
	progress := lineProgress{end: start}
	var chunk, line []byte
	position, chunkStart, skipping := start, start, false
	flush := func() error {
		if len(chunk) == 0 {
			return nil
		}
		whole := chunk
		chunk = nil
		return onChunk(chunkStart, whole)
	}
	for {
		part, err := buffered.ReadSlice('\n')
		position += uint64(len(part))
		if !skipping {
			if len(line)+len(part) > limits.line {
				skipping, line = true, nil
			} else {
				line = append(line, part...)
			}
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return progress, readFailed(err)
		}
		if skipping {
			progress.skippedLines++
			skipping = false
			if err := flush(); err != nil {
				return progress, err
			}
		} else {
			if len(chunk)+len(line) > limits.chunk {
				if err := flush(); err != nil {
					return progress, err
				}
			}
			if len(chunk) == 0 {
				chunkStart = position - uint64(len(line))
			}
			chunk = append(chunk, line...)
			line = line[:0]
		}
		progress.end = position
	}
	progress.bytesRead = position - start
	return progress, flush()
}

func readFailed(err error) error {
	return ioError("Could not read an agent session file", err)
}
