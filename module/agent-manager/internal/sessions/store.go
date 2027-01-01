package sessions

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	sqlite3 "modernc.org/sqlite/lib"
)

const (
	// schemaVersion is the version of the tables. A cache of another version is deleted and read
	// again from the session files, never migrated.
	schemaVersion  = 7
	databasePrefix = "agent-sessions-v"
	// SnapshotDirectory is the part of the cache directory with the files plugins converted. They
	// are never a source themselves.
	SnapshotDirectory = "session-snapshots"
	// maxConnections lets lists be read while a sync writes.
	maxConnections = 4
	// newGeneration is random, so a file that is forgotten and read again never repeats an earlier
	// one, and within 53 bits for JSON.
	newGeneration = "(random() & 9007199254740991)"
)

var databaseName = fmt.Sprintf("%s%d.sqlite3", databasePrefix, schemaVersion)

//go:embed schema.sql
var schema string

// Store is the cache of session records, one SQLite database.
//
// Rows are kept per session file, and dropped together when it is rewritten, deleted or no longer
// listed. Queries leave out what one file copied from another, as an agent that resumes a session
// can copy its history, so dropping a file never loses a call another file also records. Identifiers
// and labels are ASCII without spaces, so no sentence can be stored in them.
type Store struct {
	db           *sql.DB
	snapshotRoot string
	limits       chunkLimits
	gateways     atomic.Pointer[map[string]bool]
	aliases      atomic.Pointer[modelAliasMap]
}

type modelAliasMap struct {
	exact map[string]string
	lower map[string]string
}

// Open opens the cache in directory, which is in the caches of the system. Caches of other versions
// there are deleted, and a damaged one is replaced.
func Open(ctx context.Context, directory string) (*Store, error) {
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return nil, ioError("Could not create the agent session cache directory", err)
	}
	if err := removeOtherVersions(directory); err != nil {
		return nil, err
	}
	path := filepath.Join(directory, databaseName)
	db, err := openDatabase(ctx, path)
	if errors.Is(err, errRebuild) {
		for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
			if err := os.Remove(path + suffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return nil, ioError("Could not delete the agent session cache", err)
			}
		}
		db, err = openDatabase(ctx, path)
	}
	if errors.Is(err, errRebuild) {
		return nil, failure(coreapi.CodeUnknown, "Could not rebuild the agent session cache", "")
	}
	if err != nil {
		return nil, dbError("Could not open the agent session cache", err)
	}
	return &Store{db: db, snapshotRoot: filepath.Join(directory, SnapshotDirectory), limits: defaultLimits}, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// SetGateways names the providers that forward requests to others and name the real one before the
// first "/" of the model. Calls through them are read as calls of that provider and model.
func (s *Store) SetGateways(providers []string) {
	marked := make(map[string]bool, len(providers))
	for _, provider := range providers {
		marked[provider] = true
	}
	s.gateways.Store(&marked)
}

func (s *Store) isGateway(provider string) bool {
	marked := s.gateways.Load()
	return marked != nil && (*marked)[provider]
}

// SetModelAliases maps custom or requested model names (such as "group/astra") to their actual
// standard model IDs (such as "gpt-5.4"). Calls matching an alias keep their original name in
// RequestedModel and count under the mapped Model.
func (s *Store) SetModelAliases(aliases map[string]string) {
	if len(aliases) == 0 {
		s.aliases.Store(nil)
		return
	}
	table := &modelAliasMap{
		exact: make(map[string]string, len(aliases)),
		lower: make(map[string]string, len(aliases)),
	}
	for from, to := range aliases {
		from = strings.TrimSpace(from)
		to = strings.TrimSpace(to)
		if from == "" || to == "" {
			continue
		}
		table.exact[from] = to
		table.lower[strings.ToLower(from)] = to
	}
	if len(table.exact) == 0 {
		s.aliases.Store(nil)
		return
	}
	s.aliases.Store(table)
}

func (s *Store) aliasOf(model string) (string, bool) {
	table := s.aliases.Load()
	if table == nil {
		return "", false
	}
	trimmed := strings.TrimSpace(model)
	if trimmed == "" {
		return "", false
	}
	if to, ok := table.exact[trimmed]; ok {
		return to, true
	}
	to, ok := table.lower[strings.ToLower(trimmed)]
	return to, ok
}

// errRebuild means the file is no cache of this version.
var errRebuild = errors.New("the agent session cache needs to be rebuilt")

func openDatabase(ctx context.Context, path string) (*sql.DB, error) {
	name := filepath.ToSlash(path)
	if !strings.HasPrefix(name, "/") {
		name = "/" + name
	}
	// SQLite writes what undoes a statement to a temporary file in many small pieces, so that is kept in memory.
	source := url.URL{Scheme: "file", Path: name, RawQuery: "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)&_txlock=immediate"}
	db, err := sql.Open("sqlite", source.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(maxConnections)
	if err := prepareSchema(ctx, db); err != nil {
		_ = db.Close()
		if code := sqliteCode(err) & 0xff; code == sqlite3.SQLITE_NOTADB || code == sqlite3.SQLITE_CORRUPT {
			return nil, errRebuild
		}
		return nil, err
	}
	return db, nil
}

// firstCopies is what the triggers find the first copy of a call in. CROSS JOIN makes SQLite look up
// the call first and then its file. It would otherwise try every file of the agent for each call.
const firstCopies = `CREATE VIEW first_copies AS
	SELECT f.agent, c.call_key, c.file_id, c.started_at_ms, f.path
	FROM calls c CROSS JOIN files f ON f.id = c.file_id`

func prepareSchema(ctx context.Context, db *sql.DB) error {
	// A current cache opens without the writer lock, so also while another window syncs.
	version, current, err := versionOf(ctx, db)
	if err != nil || version == schemaVersion && current {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Another window may have created it meanwhile.
	version, current, err = versionOf(ctx, tx)
	if err != nil || version == schemaVersion && current {
		return err
	}
	statements := []string{schema, firstCopies, fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)}
	switch version {
	case 0:
	case schemaVersion:
		// Core wrote it, with the view that tries every file. The records are the same.
		statements = []string{"DROP VIEW first_copies", firstCopies}
	default:
		return errRebuild
	}
	for _, statement := range statements {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			// Without a version the tables are those of an initialization that broke off.
			if version == 0 && ctx.Err() == nil {
				return errRebuild
			}
			return err
		}
	}
	return tx.Commit()
}

// versionOf is the version of the tables, or -1 when they are of an unreleased form of it, and
// whether firstCopies is as it is here.
func versionOf(ctx context.Context, db querier) (version int, current bool, err error) {
	var complete bool
	err = db.QueryRowContext(ctx, `SELECT user_version, EXISTS (SELECT 1 FROM pragma_table_info('files') WHERE name = 'parser_fingerprint'),
			EXISTS (SELECT 1 FROM sqlite_schema WHERE type = 'view' AND name = 'first_copies' AND sql = ?1)
		FROM pragma_user_version`, firstCopies).Scan(&version, &complete, &current)
	if version == schemaVersion && !complete {
		version = -1
	}
	return version, current, err
}

func removeOtherVersions(directory string) error {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return ioError("Could not list the agent session cache directory", err)
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), databasePrefix) || strings.HasPrefix(entry.Name(), databaseName) {
			continue
		}
		// A Lithe of that version may have it open, which Windows does not let anyone delete.
		if err := os.Remove(filepath.Join(directory, entry.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, fs.ErrPermission) {
			return ioError("Could not delete an old agent session cache", err)
		}
	}
	return nil
}

// querier is the database or a transaction of it.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// collect reads every row of a query.
func collect[T any](ctx context.Context, db querier, scan func(rows *sql.Rows, value *T) error, query string, args ...any) ([]T, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var values []T
	for rows.Next() {
		var value T
		if err := scan(rows, &value); err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

// write runs work in a transaction that holds the writer lock from its start.
func (s *Store) write(ctx context.Context, work func(tx *transaction) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return dbError(writeCache, err)
	}
	defer tx.Rollback()
	if err := work(&transaction{Tx: tx, ctx: ctx, statements: map[string]*sql.Stmt{}}); err != nil {
		return dbError(writeCache, err)
	}
	return dbError(writeCache, tx.Commit())
}

// transaction prepares each statement once.
type transaction struct {
	*sql.Tx
	ctx        context.Context
	statements map[string]*sql.Stmt
}

func (t *transaction) exec(query string, args ...any) (sql.Result, error) {
	statement := t.statements[query]
	if statement == nil {
		var err error
		if statement, err = t.PrepareContext(t.ctx, query); err != nil {
			return nil, err
		}
		t.statements[query] = statement
	}
	return statement.ExecContext(t.ctx, args...)
}

// knownFile is a file the cache has read.
type knownFile struct {
	id, generation int64
	parserVersion  uint32
	cursor         cursor
	state          json.RawMessage
}

// The columns of a version that knows no parser versions keep an empty fingerprint for a file of a
// versioned parser, so that version reads the file again instead of continuing it.
const knownFileQuery = `SELECT id, cursor_offset, stamp_size,
		CASE WHEN length(fingerprint) = 0 THEN parser_modified_ms ELSE stamp_modified_ms END,
		CASE WHEN length(fingerprint) = 0 THEN parser_fingerprint ELSE fingerprint END,
		COALESCE(state, ''), CASE WHEN length(fingerprint) = 0 THEN parser_version ELSE 0 END, generation
	FROM files WHERE agent = ?1 AND path = ?2`

// known is the file at path of agent, nil when the cache has not read it.
func (s *Store) known(ctx context.Context, agent, path string) (*knownFile, error) {
	var file knownFile
	var size *uint64
	var modified *int64
	var state string
	err := s.db.QueryRowContext(ctx, knownFileQuery, agent, path).Scan(&file.id, &file.cursor.offset, &size, &modified,
		&file.cursor.fingerprint, &state, &file.parserVersion, &file.generation)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, dbError(readCache, err)
	}
	if size != nil && modified != nil {
		file.cursor.stamp = &fileStamp{*size, *modified}
	}
	if state != "" {
		file.state = json.RawMessage(state)
	}
	return &file, nil
}

type indexedFile struct {
	id   int64
	path string
}

func (s *Store) knownFiles(ctx context.Context, agent string) ([]indexedFile, error) {
	files, err := collect(ctx, s.db, func(rows *sql.Rows, file *indexedFile) error {
		return rows.Scan(&file.id, &file.path)
	}, "SELECT id, path FROM files WHERE agent = ?1", agent)
	return files, dbError(readCache, err)
}

// RemoveAgent drops every record of agent, such as when its plugin is removed or the user takes
// back its access to sessions, and returns how many files it had.
func (s *Store) RemoveAgent(ctx context.Context, agent string) (int, error) {
	if err := checkCallerID("agent", agent); err != nil {
		return 0, err
	}
	files, err := s.knownFiles(ctx, agent)
	if err != nil || len(files) == 0 {
		return 0, err
	}
	return len(files), s.write(ctx, func(tx *transaction) error {
		for _, file := range files {
			if err := forgetFile(tx, file.id); err != nil {
				return err
			}
		}
		return nil
	})
}

func forgetFile(tx *transaction, id int64) error {
	if err := clearFile(tx, id); err != nil {
		return err
	}
	_, err := tx.exec("DELETE FROM files WHERE id = ?1", id)
	return err
}

// clearFile drops the records of a file and keeps its row.
func clearFile(tx *transaction, id int64) error {
	// The index has no content, so its rows can only be deleted one by one.
	spans, err := collect(tx.ctx, tx, func(rows *sql.Rows, span *int64) error { return rows.Scan(span) }, "SELECT id FROM spans WHERE file_id = ?1", id)
	if err != nil {
		return err
	}
	for _, span := range spans {
		if _, err := tx.exec("DELETE FROM span_terms WHERE rowid = ?1", span); err != nil {
			return err
		}
	}
	for _, table := range []string{"spans", "calls", "sessions", "threads", "scanned_chunks"} {
		if _, err := tx.exec("DELETE FROM "+table+" WHERE file_id = ?1", id); err != nil {
			return err
		}
	}
	return nil
}

// Within says whether path is directory or below it.
func Within(directory, path string) bool {
	below, ok := strings.CutPrefix(path, directory)
	return ok && (below == "" || os.IsPathSeparator(below[0]))
}

func jsonList(values []string) string {
	if len(values) == 0 {
		return "[]"
	}
	// Strings always encode.
	list, _ := json.Marshal(values)
	return string(list)
}

// optional stores an absent text as NULL.
func optional(text string) any {
	if text == "" {
		return nil
	}
	return text
}

func startOf(at *ByteRange) any {
	if at == nil {
		return nil
	}
	return at.Start
}

func endOf(at *ByteRange) any {
	if at == nil {
		return nil
	}
	return at.End
}

func rangeOf(start, end *uint64) *ByteRange {
	if start == nil || end == nil {
		return nil
	}
	return &ByteRange{*start, *end}
}

func sortedUnique(paths []string) []string {
	sorted := slices.Sorted(slices.Values(paths))
	return slices.Compact(sorted)
}
