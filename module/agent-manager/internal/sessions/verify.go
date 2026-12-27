package sessions

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
)

// MaxSessionFiles is how many files of one session Files returns.
const MaxSessionFiles = 256

// unknownModified stands for a time the cache does not have. No file has it.
const unknownModified = math.MinInt64

// fileIdentity is the device and the number of a file on it.
type fileIdentity struct{ device, number uint64 }

// digest covers a scanned chunk with the file it came from and the cache's reading of that file.
func (i fileIdentity) digest(agent, path string, generation int64, bytes []byte) []byte {
	hash := sha256.New()
	for _, number := range []uint64{i.device, i.number, uint64(generation)} {
		hash.Write(binary.LittleEndian.AppendUint64(nil, number))
	}
	hash.Write([]byte(agent + "\x00" + path + "\x00"))
	hash.Write(bytes)
	return hash.Sum(nil)
}

// SessionFile is a file that records a session, as of the last completed read.
type SessionFile struct {
	Path string
	// OtherSessions leaves out the subagents of the session itself.
	OtherSessions int
	Size          uint64
	ModifiedMs    int64
	Generation    int64

	id            int64
	parserVersion uint32
	// exclusive says that the file was read to its end and holds nothing but this session.
	exclusive bool
}

// Files are the files of agent that record a session, by path.
func (s *Store) Files(ctx context.Context, agent, sessionID string) ([]SessionFile, error) {
	if err := checkCallerID("agent", agent); err != nil {
		return nil, err
	}
	files, err := collect(ctx, s.db, func(rows *sql.Rows, file *SessionFile) error {
		return rows.Scan(&file.Path, &file.OtherSessions, &file.Size, &file.ModifiedMs, &file.Generation, &file.id, &file.parserVersion, &file.exclusive)
	}, `SELECT f.path,
			(SELECT COUNT(*) FROM sessions o WHERE o.file_id = f.id AND o.session_id != ?2 AND (o.parent_session_id IS NULL OR o.parent_session_id != ?2)),
			COALESCE(f.stamp_size, 0), COALESCE(f.parser_modified_ms, f.stamp_modified_ms, ?4), f.generation, f.id, f.parser_version,
			f.stamp_size IS f.cursor_offset AND f.cursor_offset > 0
				AND NOT EXISTS (SELECT 1 FROM sessions o WHERE o.file_id = f.id AND o.session_id != ?2)
				AND NOT EXISTS (SELECT 1 FROM files o WHERE o.path = f.path AND o.agent != ?1)
				AND COUNT(*) OVER () <= ?3
		FROM sessions s JOIN files f ON f.id = s.file_id
		WHERE f.agent = ?1 AND s.session_id = ?2
		ORDER BY f.path LIMIT ?3`, agent, sessionID, MaxSessionFiles, int64(unknownModified))
	return files, dbError(readCache, err)
}

// Verify says whether every byte of file is one the parser saw in this session, before the file is
// moved to the trash. The fingerprint of a sync covers only the ends of a file. The caller checks
// that path is still one of the agent's files, and no link.
func (s *Store) Verify(ctx context.Context, agent string, file SessionFile, parserVersion uint32) (bool, error) {
	if !file.exclusive || file.parserVersion != parserVersion || file.ModifiedMs == unknownModified {
		return false, nil
	}
	failed := func(err error) error { return ioError("Could not verify an agent session file", err) }
	opened, err := os.Open(file.Path)
	if err != nil {
		return false, failed(err)
	}
	defer opened.Close()
	same := func(current *os.File, identity fileIdentity) (bool, error) {
		info, err := current.Stat()
		if err != nil {
			return false, failed(err)
		}
		found, ok := identityOf(current)
		return ok && found == identity && info.Mode().IsRegular() && stampOf(info) == fileStamp{file.Size, file.ModifiedMs}, nil
	}
	identity, ok := identityOf(opened)
	if !ok {
		return false, nil
	}
	if unchanged, err := same(opened, identity); err != nil || !unchanged {
		return false, err
	}
	type chunk struct {
		start, end uint64
		digest     []byte
	}
	chunks, err := collect(ctx, s.db, func(rows *sql.Rows, chunk *chunk) error {
		return rows.Scan(&chunk.start, &chunk.end, &chunk.digest)
	}, "SELECT start, end_offset, digest FROM scanned_chunks WHERE file_id = ?1 ORDER BY start", file.id)
	if err != nil {
		return false, dbError("Could not verify the scanned chunks", err)
	}
	offset := uint64(0)
	for _, chunk := range chunks {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		// A gap is a skipped line.
		if chunk.start != offset || chunk.end <= chunk.start || chunk.end > file.Size || chunk.end-chunk.start > MaxLineBytes {
			return false, nil
		}
		bytes := make([]byte, chunk.end-chunk.start)
		if _, err := io.ReadFull(opened, bytes); err != nil {
			return false, failed(err)
		}
		if string(identity.digest(agent, file.Path, file.Generation, bytes)) != string(chunk.digest) {
			return false, nil
		}
		offset = chunk.end
	}
	if offset != file.Size {
		return false, nil
	}
	// The path may name another file by now.
	current, err := os.Open(file.Path)
	if err != nil {
		return false, failed(err)
	}
	defer current.Close()
	return same(current, identity)
}

// notFoundAs is instead for a query without a row, and any other failure as it is.
func notFoundAs(err, instead error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return instead
	}
	return err
}
