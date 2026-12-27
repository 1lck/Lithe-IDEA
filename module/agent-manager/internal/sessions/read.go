package sessions

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
)

// MaxReadBytes is the longest range ReadRange returns.
const MaxReadBytes = 16 << 20

// Generation is the cache's reading of a file, false when it has not read it.
func (s *Store) Generation(ctx context.Context, agent, path string) (int64, bool, error) {
	if err := checkCallerID("agent", agent); err != nil {
		return 0, false, err
	}
	file, err := s.known(ctx, agent, path)
	if err != nil || file == nil {
		return 0, false, err
	}
	return file.generation, true, nil
}

// readable is a file the cache has read, so nobody reads any other file through it.
func (s *Store) readable(ctx context.Context, agent, path string) (*knownFile, error) {
	if err := checkCallerID("agent", agent); err != nil {
		return nil, err
	}
	file, err := s.known(ctx, agent, path)
	if err == nil && file == nil {
		err = failure(coreapi.CodeInvalidRequest, "The agent session cache has not read this file", "")
	}
	return file, err
}

func (f *knownFile) holds(at ByteRange) bool {
	return at.Start < at.End && at.End <= f.cursor.offset && at.End-at.Start <= MaxReadBytes
}

// ReadRange reads a range of a session file. It is nil when the file is gone or changed since the
// cache read it, as the range may no longer hold what its record says.
func (s *Store) ReadRange(ctx context.Context, agent, path string, at ByteRange) ([]byte, error) {
	file, err := s.readable(ctx, agent, path)
	if err != nil {
		return nil, err
	}
	if !file.holds(at) {
		return nil, failure(coreapi.CodeInvalidRequest, "The byte range is outside what the cache has read of the file", "")
	}
	contents, err := s.readOnePass(ctx, path, file.cursor, []ByteRange{at})
	if err != nil || contents == nil {
		return nil, err
	}
	return contents[0], nil
}

// ReadRanges reads several ranges of one file as ReadRange does, with nil for each it cannot read.
// A compressed file is decoded once for all that do not overlap.
func (s *Store) ReadRanges(ctx context.Context, agent, path string, ranges []ByteRange) ([][]byte, error) {
	file, err := s.readable(ctx, agent, path)
	if err != nil {
		return nil, err
	}
	contents := make([][]byte, len(ranges))
	var waiting []int
	for index, at := range ranges {
		if file.holds(at) {
			waiting = append(waiting, index)
		}
	}
	slices.SortStableFunc(waiting, func(a, b int) int { return int(ranges[a].Start) - int(ranges[b].Start) })
	for len(waiting) != 0 {
		var pass, rest []int
		var wanted []ByteRange
		position, size := uint64(0), uint64(0)
		for _, index := range waiting {
			at := ranges[index]
			if at.Start < position || len(pass) != 0 && size+at.End-at.Start > MaxReadBytes {
				rest = append(rest, index)
				continue
			}
			position, size = at.End, size+at.End-at.Start
			pass, wanted = append(pass, index), append(wanted, at)
		}
		read, err := s.readOnePass(ctx, path, file.cursor, wanted)
		if err != nil || read == nil {
			return contents, err
		}
		for at, index := range pass {
			contents[index] = read[at]
		}
		waiting = rest
	}
	return contents, nil
}

// readOnePass reads ranges that are in order and do not overlap, or nothing when the file changed.
func (s *Store) readOnePass(ctx context.Context, path string, last cursor, ranges []ByteRange) ([][]byte, error) {
	contents := make([][]byte, 0, len(ranges))
	if within(s.snapshotRoot, path) {
		content, err := readSnapshot(path)
		if err != nil || uint64(len(content)) != last.offset {
			return nil, err
		}
		for _, at := range ranges {
			contents = append(contents, content[at.Start:at.End:at.End])
		}
		return contents, nil
	}
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, openFailed(err)
	}
	defer file.Close()
	if archive := compressionOf(path); archive != "" {
		return archive.read(ctx, file, last, ranges)
	}
	info, err := file.Stat()
	if err != nil {
		return nil, readFailed(err)
	}
	if uint64(info.Size()) < last.offset {
		return nil, nil
	}
	print, err := fingerprint(file, last.offset)
	if err != nil {
		return nil, readFailed(err)
	}
	if string(print) != string(last.fingerprint) {
		return nil, nil
	}
	for _, at := range ranges {
		bytes := make([]byte, at.End-at.Start)
		if n, err := file.ReadAt(bytes, int64(at.Start)); n < len(bytes) {
			return nil, readFailed(err)
		}
		contents = append(contents, bytes)
	}
	return contents, nil
}
