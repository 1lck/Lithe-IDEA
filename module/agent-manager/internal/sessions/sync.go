package sessions

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
)

const (
	// maxIndexedBytes is how much of a span's text is searchable.
	maxIndexedBytes = 256 << 10
	// maxNamedFailures is how many failed files a report names; it counts them all.
	maxNamedFailures = 32
)

// Parser turns the lines of an agent's session files into records, through the agent's plugin. It
// gives the same records however the lines are split into chunks, so reading what was appended and
// reading everything again agree.
type Parser interface {
	// Version is the revision of the records of the file at path, 0 when the plugin has none. The
	// file is read again when it changes.
	Version(path string) uint32
	// Prepare checks that path can be scanned now, such as that the plugin runs. A failure ends the
	// sync before anything of the file is dropped.
	Prepare(ctx context.Context, path string) error
	// Scan derives the records of a chunk. After a failure the next sync offers the chunk again.
	Scan(ctx context.Context, chunk ScanChunk) (ScanOutput, error)
	// Committed tells that the records of the last scanned chunk are stored.
	Committed()
	// VerifySnapshot checks a converted file again after every scan, before the records of the
	// conversion are published.
	VerifySnapshot(path string) error
}

// SyncReport is what a sync did.
type SyncReport struct {
	Listed, Unchanged, Read int
	// Restarted files were read again from the start, as they or their parser changed.
	Restarted int
	// Removed files are no longer listed or no longer there, and their records are dropped.
	Removed int
	// Failed files stay where they were, so the next sync tries the same bytes. Failures names the
	// first of them.
	Failed   int
	Failures []FileFailure
	// BytesRead are of the session files, decoded for a compressed one.
	BytesRead    uint64
	SkippedLines uint64
	// Calls include the copies one file made of another.
	Sessions, Calls, Spans int
}

// FileFailure is a file a sync could not read, or whose records are not valid.
type FileFailure struct {
	Path string
	Code coreapi.ErrorCode
}

func (r *SyncReport) fail(path string, code coreapi.ErrorCode) {
	r.Failed++
	if len(r.Failures) < maxNamedFailures {
		r.Failures = append(r.Failures, FileFailure{path, code})
	}
}

// Sync brings the records of agent up to date with its session files. Files that are not in the
// list lose theirs. A file that fails is reported and the sync goes on; the end of the context and
// a failure of the cache end it, keeping what is stored so far.
func (s *Store) Sync(ctx context.Context, agent string, files []string, parser Parser) (SyncReport, error) {
	var report SyncReport
	if err := checkCallerID("agent", agent); err != nil {
		return report, err
	}
	listed := make([]string, 0, len(files))
	for _, path := range sortedUnique(files) {
		if utf8.ValidString(path) {
			listed = append(listed, path)
		} else {
			report.fail(path, coreapi.CodeInvalidRequest)
		}
	}
	report.Listed = len(listed)
	unlisted, err := s.unlistedFiles(ctx, agent, listed)
	if err != nil {
		return report, err
	}
	if len(unlisted) != 0 {
		if err := s.write(ctx, func(tx *transaction) error { return forgetFiles(tx, unlisted) }); err != nil {
			return report, err
		}
		report.Removed += len(unlisted)
	}
	for _, path := range listed {
		if err := s.syncListed(ctx, agent, path, parser, &report); err != nil {
			return report, err
		}
	}
	return report, nil
}

func (s *Store) unlistedFiles(ctx context.Context, agent string, listed []string) ([]int64, error) {
	files, err := s.knownFiles(ctx, agent)
	if err != nil {
		return nil, err
	}
	keep := make(map[string]bool, len(listed))
	for _, path := range listed {
		keep[path] = true
	}
	var unlisted []int64
	for _, file := range files {
		if !keep[file.path] {
			unlisted = append(unlisted, file.id)
		}
	}
	return unlisted, nil
}

func forgetFiles(tx *transaction, ids []int64) error {
	for _, id := range ids {
		if err := forgetFile(tx, id); err != nil {
			return err
		}
	}
	return nil
}

// syncListed reads one file and fails only when the whole sync has to end.
func (s *Store) syncListed(ctx context.Context, agent, path string, parser Parser, report *SyncReport) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	err := s.syncFile(ctx, agent, path, parser, report)
	var abort abortError
	switch {
	case err == nil || errors.Is(err, errSuperseded):
		return nil
	case errors.As(err, &abort):
		return abort.error
	case ctx.Err() != nil:
		return ctx.Err()
	}
	report.fail(path, codeOf(err))
	return nil
}

func (s *Store) syncFile(ctx context.Context, agent, path string, parser Parser, report *SyncReport) error {
	known, err := s.known(ctx, agent, path)
	if err != nil {
		return aborted(err)
	}
	version := parser.Version(path)
	// Most files did not change, and are not even opened.
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s.forgetDeleted(ctx, known, report)
	}
	if err != nil {
		return openFailed(err)
	}
	if known != nil && known.parserVersion == version && known.cursor.stamp != nil && info.Mode().IsRegular() && *known.cursor.stamp == stampOf(info) {
		report.Unchanged++
		return nil
	}
	if !info.Mode().IsRegular() {
		return failure(coreapi.CodeInvalidRequest, "An agent session path is not a regular file", "")
	}
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s.forgetDeleted(ctx, known, report)
	}
	if err != nil {
		return openFailed(err)
	}
	defer file.Close()
	if info, err = file.Stat(); err != nil {
		return readFailed(err)
	}

	pass := filePass{store: s, agent: agent, path: path, file: file, stamp: stampOf(info), archive: compressionOf(path), version: version}
	plan := readFromStart
	if known != nil && known.parserVersion == version && pass.archive == "" {
		if plan, err = planRead(file, pass.stamp, &known.cursor); err != nil {
			return readFailed(err)
		}
	}
	if plan == readNothing {
		report.Unchanged++
		return nil
	}
	if err := parser.Prepare(ctx, path); err != nil {
		return aborted(err)
	}
	size := pass.stamp.size
	if pass.archive != "" {
		if size, err = pass.archive.decodedSize(ctx, file, size); err != nil {
			return err
		}
		if pass.archivePrint, err = fingerprint(file, pass.stamp.size); err != nil {
			return readFailed(err)
		}
	} else {
		pass.identity, pass.identified = identityOf(file)
	}
	if plan == readAppended {
		pass.at = checkpoint{known.id, known.generation, known.cursor.offset, known.cursor.stamp}
		pass.state = known.state
	} else {
		if err := pass.restart(ctx, known); err != nil {
			return err
		}
		if known != nil {
			report.Restarted++
		}
	}
	report.Read++
	return pass.read(ctx, size, parser, report)
}

func openFailed(err error) error {
	return ioError("Could not open an agent session file", err)
}

func (s *Store) forgetDeleted(ctx context.Context, known *knownFile, report *SyncReport) error {
	if known == nil {
		return nil
	}
	err := s.write(ctx, func(tx *transaction) error {
		if err := (checkpoint{known.id, known.generation, known.cursor.offset, known.cursor.stamp}).check(tx); err != nil {
			return err
		}
		return forgetFile(tx, known.id)
	})
	if err == nil {
		report.Removed++
	}
	return aborted(err)
}

// checkpoint is what the cache held of a file when this sync last looked. A plugin scans outside a
// transaction, so it is compared under the writer lock before anything is stored.
type checkpoint struct {
	id, generation int64
	offset         uint64
	stamp          *fileStamp
}

func (c checkpoint) check(tx *transaction) error {
	size, modified := c.stamp.columns()
	var matches bool
	err := tx.QueryRowContext(tx.ctx, `SELECT EXISTS (SELECT 1 FROM files WHERE id = ?1 AND generation = ?2 AND cursor_offset = ?3 AND stamp_size IS ?4
		AND (CASE WHEN length(fingerprint) = 0 THEN parser_modified_ms ELSE stamp_modified_ms END) IS ?5)`,
		c.id, c.generation, c.offset, size, modified).Scan(&matches)
	if err == nil && !matches {
		return errSuperseded
	}
	return err
}

func (s *fileStamp) columns() (size, modified any) {
	if s == nil {
		return nil, nil
	}
	return s.size, s.modifiedMs
}

// filePass reads one file from its checkpoint on.
type filePass struct {
	store       *Store
	agent, path string
	file        *os.File
	stamp       fileStamp
	version     uint32
	archive     compression
	// archivePrint is the fingerprint of a compressed file, which covers all of it.
	archivePrint []byte
	// Only a file with an identity can later be proved to hold nothing but what was scanned.
	identity   fileIdentity
	identified bool
	at         checkpoint
	state      json.RawMessage
}

func (p *filePass) fingerprint(end uint64) ([]byte, error) {
	if p.archive != "" {
		return p.archivePrint, nil
	}
	print, err := fingerprint(p.file, end)
	if err != nil {
		return nil, readFailed(err)
	}
	return print, nil
}

// restart adds the file, or drops its records.
func (p *filePass) restart(ctx context.Context, known *knownFile) error {
	empty, err := fingerprint(p.file, 0)
	if err != nil {
		return readFailed(err)
	}
	return aborted(p.store.write(ctx, func(tx *transaction) error {
		var row interface{ Scan(...any) error }
		if known != nil {
			if err := (checkpoint{known.id, known.generation, known.cursor.offset, known.cursor.stamp}).check(tx); err != nil {
				return err
			}
			if err := clearFile(tx, known.id); err != nil {
				return err
			}
			row = tx.QueryRowContext(ctx, "UPDATE files SET generation = "+newGeneration+" WHERE id = ?1 RETURNING id, generation", known.id)
		} else {
			row = tx.QueryRowContext(ctx, `INSERT INTO files (agent, path, cursor_offset, fingerprint, generation) VALUES (?1, ?2, 0, ?3, `+newGeneration+`)
				ON CONFLICT (agent, path) DO NOTHING RETURNING id, generation`, p.agent, p.path, empty)
		}
		p.at = checkpoint{}
		if err := row.Scan(&p.at.id, &p.at.generation); err != nil {
			return notFoundAs(err, errSuperseded)
		}
		return updateCursor(tx, p.at.id, 0, empty, nil, nil, p.version)
	}))
}

// read hands the bytes up to size, which are decoded for an archive, to the parser and stores each
// chunk with the cursor behind it.
func (p *filePass) read(ctx context.Context, size uint64, parser Parser, report *SyncReport) error {
	start := p.at.offset
	var reader io.Reader = io.NewSectionReader(p.file, int64(start), int64(size-start))
	if p.archive != "" {
		decoder, err := p.archive.decode(p.file, p.stamp.size)
		if err != nil {
			return readFailed(err)
		}
		defer decoder.Close()
		reader = decoder
	}
	progress, err := readLines(reader, start, size-start, p.store.limits, func(offset uint64, bytes []byte) error {
		return p.scan(ctx, offset, bytes, parser, report)
	})
	if err != nil {
		return err
	}
	report.BytesRead += progress.bytesRead
	report.SkippedLines += progress.skippedLines
	print, err := p.fingerprint(progress.end)
	if err != nil {
		return err
	}
	// The file is finished only when the pass reached the size of its stamp. Otherwise it shrank
	// meanwhile, and the next sync looks at it again.
	var finished *fileStamp
	if progress.bytesRead == size-start {
		finished = &p.stamp
	}
	return aborted(p.store.write(ctx, func(tx *transaction) error {
		if err := p.at.check(tx); err != nil {
			return err
		}
		return updateCursor(tx, p.at.id, progress.end, print, p.state, finished, p.version)
	}))
}

func (p *filePass) scan(ctx context.Context, offset uint64, bytes []byte, parser Parser, report *SyncReport) error {
	if err := ctx.Err(); err != nil {
		return aborted(err)
	}
	output, err := parser.Scan(ctx, ScanChunk{Path: p.path, Offset: offset, Bytes: bytes, State: p.state})
	if err != nil {
		return err
	}
	end := offset + uint64(len(bytes))
	if err := validate(output, offset, end); err != nil {
		return err
	}
	state, err := compactState(output.State)
	if err != nil {
		return err
	}
	print, err := p.fingerprint(end)
	if err != nil {
		return err
	}
	spans := 0
	err = p.store.write(ctx, func(tx *transaction) error {
		if err := p.at.check(tx); err != nil {
			return err
		}
		var err error
		if spans, err = writeChunk(tx, p.at.id, output); err != nil {
			return err
		}
		if p.identified {
			digest := p.identity.digest(p.agent, p.path, p.at.generation, bytes)
			if _, err := tx.exec("INSERT INTO scanned_chunks VALUES (?1, ?2, ?3, ?4)", p.at.id, offset, end, digest); err != nil {
				return err
			}
		}
		return updateCursor(tx, p.at.id, end, print, state, nil, p.version)
	})
	if err != nil {
		return aborted(err)
	}
	report.count(output, spans)
	parser.Committed()
	p.at.offset, p.at.stamp, p.state = end, nil, state
	return nil
}

func updateCursor(tx *transaction, id int64, offset uint64, print []byte, state json.RawMessage, stamp *fileStamp, version uint32) error {
	size, modified := stamp.columns()
	_, err := tx.exec(`UPDATE files SET cursor_offset = ?2, state = ?4, stamp_size = ?5, parser_version = ?7,
			fingerprint = CASE WHEN ?7 = 0 THEN ?3 ELSE x'' END,
			stamp_modified_ms = CASE WHEN ?7 = 0 THEN ?6 END,
			parser_fingerprint = CASE WHEN ?7 <> 0 THEN ?3 END,
			parser_modified_ms = CASE WHEN ?7 <> 0 THEN ?6 END
		WHERE id = ?1`, id, offset, print, optional(string(state)), size, modified, version)
	return err
}

func (r *SyncReport) count(output ScanOutput, spans int) {
	r.Sessions += len(output.Sessions)
	r.Calls += len(output.Calls)
	r.Spans += spans
}

// terms are the words of the span the index keeps.
func (s IndexSpan) terms() string {
	text := s.Text
	if len(text) > maxIndexedBytes {
		text = strings.ToValidUTF8(text[:maxIndexedBytes], "")
	}
	return indexTerms(text)
}

// writeChunk stores the records of a chunk and returns how many of its spans have any words.
func writeChunk(tx *transaction, file int64, output ScanOutput) (spans int, err error) {
	for _, session := range output.Sessions {
		if _, err := tx.exec(`INSERT INTO sessions (file_id, session_id, described, parent_session_id, cwd, started_at_ms, updated_at_ms, agent_version, title_start, title_end)
			VALUES (?1, ?2, 1, ?3, ?4, ?5, ?6, ?7, ?8, ?9)
			ON CONFLICT (file_id, session_id) DO UPDATE SET
				described = 1,
				parent_session_id = COALESCE(excluded.parent_session_id, parent_session_id),
				cwd = COALESCE(excluded.cwd, cwd),
				started_at_ms = COALESCE(excluded.started_at_ms, started_at_ms),
				updated_at_ms = COALESCE(excluded.updated_at_ms, updated_at_ms),
				agent_version = COALESCE(excluded.agent_version, agent_version),
				title_start = COALESCE(excluded.title_start, title_start),
				title_end = COALESCE(excluded.title_end, title_end)`,
			file, session.SessionID, optional(session.ParentSessionID), optional(session.CWD), session.StartedAtMs, session.UpdatedAtMs,
			optional(session.AgentVersion), startOf(session.TitleRange), endOf(session.TitleRange)); err != nil {
			return 0, err
		}
	}
	// A session that is only mentioned still has the file as one of its own.
	mentioned := map[string]bool{}
	mention := func(session string) error {
		if mentioned[session] {
			return nil
		}
		mentioned[session] = true
		_, err := tx.exec("INSERT INTO sessions (file_id, session_id, described) VALUES (?1, ?2, 0) ON CONFLICT (file_id, session_id) DO NOTHING", file, session)
		return err
	}
	for _, call := range output.Calls {
		if err := mention(call.SessionID); err != nil {
			return 0, err
		}
		tokens := call.Tokens
		if _, err := tx.exec(`INSERT OR REPLACE INTO calls (file_id, call_key, session_id, thread_id, started_at_ms, requested_model, model, context_window, effort, provider,
				input_tokens, output_tokens, cache_read_tokens, cache_write_5m_tokens, cache_write_1h_tokens, reasoning_tokens, first_token_ms, duration_ms, compaction,
				request_id, error_category, range_start, range_end, account, purpose, cancelled, tool_uses, prompt_start, prompt_end)
			VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13, ?14, ?15, ?16, ?17, ?18, ?19, ?20, ?21, ?22, ?23, ?24, ?25, ?26, ?27, ?28, ?29)`,
			file, call.Key, call.SessionID, optional(call.ThreadID), call.StartedAtMs, optional(call.RequestedModel), optional(call.Model), optional(call.ContextWindow),
			optional(call.Effort), optional(call.Provider), tokens.Input, tokens.Output, tokens.CacheRead, tokens.CacheWrite5m, tokens.CacheWrite1h, tokens.Reasoning,
			call.FirstTokenMs, call.DurationMs, call.Compaction, optional(call.RequestID), optional(call.ErrorCategory), call.Range.Start, call.Range.End,
			optional(call.Account), optional(call.Purpose), call.Cancelled, call.ToolUses, startOf(call.PromptRange), endOf(call.PromptRange)); err != nil {
			return 0, err
		}
	}
	for _, thread := range output.Threads {
		if err := mention(thread.SessionID); err != nil {
			return 0, err
		}
		if _, err := tx.exec(`INSERT INTO threads (file_id, session_id, thread_id, parent_thread_id, kind, started_at_ms, updated_at_ms, title_start, title_end)
			VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9)
			ON CONFLICT (file_id, session_id, thread_id) DO UPDATE SET
				parent_thread_id = COALESCE(excluded.parent_thread_id, parent_thread_id),
				kind = COALESCE(excluded.kind, kind),
				started_at_ms = COALESCE(excluded.started_at_ms, started_at_ms),
				updated_at_ms = COALESCE(excluded.updated_at_ms, updated_at_ms),
				title_start = COALESCE(excluded.title_start, title_start),
				title_end = COALESCE(excluded.title_end, title_end)`,
			file, thread.SessionID, thread.ThreadID, optional(thread.ParentThreadID), optional(thread.Kind), thread.StartedAtMs, thread.UpdatedAtMs,
			startOf(thread.TitleRange), endOf(thread.TitleRange)); err != nil {
			return 0, err
		}
	}
	for _, span := range output.Spans {
		if err := mention(span.SessionID); err != nil {
			return 0, err
		}
		terms := span.terms()
		if terms == "" {
			continue
		}
		row, err := tx.exec("INSERT INTO spans (file_id, session_id, at_ms, range_start, range_end) VALUES (?1, ?2, ?3, ?4, ?5)",
			file, span.SessionID, span.AtMs, span.Range.Start, span.Range.End)
		if err != nil {
			return 0, err
		}
		id, err := row.LastInsertId()
		if err != nil {
			return 0, err
		}
		if _, err := tx.exec("INSERT INTO span_terms (rowid, terms) VALUES (?1, ?2)", id, terms); err != nil {
			return 0, err
		}
		spans++
	}
	return spans, nil
}
