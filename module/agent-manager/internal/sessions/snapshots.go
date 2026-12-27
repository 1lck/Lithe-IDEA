package sessions

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
)

// A plugin whose CLI does not append JSON lines converts its files. Each converted file is in a
// directory named by its digest and never changes, and one transaction replaces the records of the
// whole conversion.

func invalidSnapshot() error {
	return failure(coreapi.CodeInvalidRequest, "The converted session snapshot changed or is unsafe.", "agentSessions.conversionCacheFailed")
}

// SnapshotDigest covers the name and the content of a converted file. It names its directory.
func SnapshotDigest(name string, content []byte) string {
	hash := sha256.New()
	hash.Write([]byte(name))
	hash.Write([]byte{0})
	hash.Write(content)
	return hex.EncodeToString(hash.Sum(nil))
}

// readSnapshot reads a converted file and compares all of it with its digest, as a change in the
// middle would go unnoticed by the fingerprint of a file that only grows.
func readSnapshot(path string) ([]byte, error) {
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		return nil, invalidSnapshot()
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, invalidSnapshot()
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, MaxReadBytes+1))
	if err != nil || len(content) > MaxReadBytes || SnapshotDigest(filepath.Base(path), content) != filepath.Base(filepath.Dir(path)) {
		return nil, invalidSnapshot()
	}
	return content, nil
}

// SnapshotPaths are the converted files the cache has records of.
func (s *Store) SnapshotPaths(ctx context.Context, agent string) ([]string, error) {
	files, err := s.knownFiles(ctx, agent)
	var paths []string
	for _, file := range files {
		if within(s.snapshotRoot, file.path) {
			paths = append(paths, file.path)
		}
	}
	return paths, err
}

// SyncSnapshot publishes a complete conversion together with the ordinary files of agent. Every
// converted file is scanned before the first record is stored. authorize says whether the user
// still lets Lithe read the sessions, and is asked before and after the plugin works.
func (s *Store) SyncSnapshot(ctx context.Context, agent string, files []string, parser Parser, authorize func() error) (SyncReport, error) {
	report := SyncReport{}
	if err := checkCallerID("agent", agent); err != nil {
		return report, err
	}
	listed := sortedUnique(files)
	report.Listed = len(listed)
	type converted struct {
		path    string
		version uint32
		size    uint64
		chunks  []ScanOutput
	}
	var scanned []converted
	var ordinary, snapshots []string
	for _, path := range listed {
		if !within(s.snapshotRoot, path) {
			ordinary = append(ordinary, path)
			continue
		}
		snapshots = append(snapshots, path)
		if err := ctx.Err(); err != nil {
			return report, err
		}
		version := parser.Version(path)
		known, err := s.known(ctx, agent, path)
		if err != nil {
			return report, err
		}
		if known != nil && known.parserVersion == version {
			report.Unchanged++
			continue
		}
		if err := parser.Prepare(ctx, path); err != nil {
			return report, err
		}
		content, err := readSnapshot(path)
		if err != nil {
			return report, err
		}
		file := converted{path: path, version: version, size: uint64(len(content))}
		progress, err := s.scanSnapshot(ctx, path, content, parser, authorize, &file.chunks)
		if err != nil {
			return report, err
		}
		if progress.end != file.size || progress.skippedLines != 0 {
			return report, invalidSnapshot()
		}
		if known != nil {
			report.Restarted++
		}
		report.Read++
		report.BytesRead += file.size
		scanned = append(scanned, file)
	}
	for _, path := range ordinary {
		if err := authorize(); err != nil {
			return report, err
		}
		if err := s.syncListed(ctx, agent, path, parser, &report); err != nil {
			return report, err
		}
	}
	// A converted file that was skipped above may have changed while others were scanned.
	if err := authorize(); err != nil {
		return report, err
	}
	for _, path := range snapshots {
		if err := parser.VerifySnapshot(path); err != nil {
			return report, err
		}
	}
	unlisted, err := s.unlistedFiles(ctx, agent, listed)
	if err != nil {
		return report, err
	}
	spans := 0
	err = s.write(ctx, func(tx *transaction) error {
		if err := forgetFiles(tx, unlisted); err != nil {
			return err
		}
		for _, file := range scanned {
			// Without a stamp and scanned chunks a converted file is never moved to the trash.
			var id int64
			if err := tx.QueryRowContext(ctx, `INSERT INTO files (agent, path, cursor_offset, fingerprint, generation) VALUES (?1, ?2, 0, x'', `+newGeneration+`)
				ON CONFLICT (agent, path) DO UPDATE SET generation = excluded.generation RETURNING id`, agent, file.path).Scan(&id); err != nil {
				return err
			}
			if err := clearFile(tx, id); err != nil {
				return err
			}
			for _, chunk := range file.chunks {
				count, err := writeChunk(tx, id, chunk)
				if err != nil {
					return err
				}
				spans += count
			}
			if err := updateCursor(tx, id, file.size, []byte{1}, nil, nil, file.version); err != nil {
				return err
			}
		}
		return authorize()
	})
	if err != nil {
		return report, err
	}
	report.Removed += len(unlisted)
	report.Spans += spans
	for _, file := range scanned {
		for _, chunk := range file.chunks {
			report.count(chunk, 0)
		}
	}
	return report, nil
}

func (s *Store) scanSnapshot(ctx context.Context, path string, content []byte, parser Parser, authorize func() error, chunks *[]ScanOutput) (lineProgress, error) {
	var state json.RawMessage
	return readLines(bytes.NewReader(content), 0, uint64(len(content)), s.limits, func(offset uint64, lines []byte) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := authorize(); err != nil {
			return err
		}
		output, err := parser.Scan(ctx, ScanChunk{Path: path, Offset: offset, Bytes: lines, State: state})
		if err != nil {
			return err
		}
		if err := validate(output, offset, offset+uint64(len(lines))); err != nil {
			return err
		}
		if state, err = compactState(output.State); err != nil {
			return err
		}
		*chunks = append(*chunks, output)
		return nil
	})
}
