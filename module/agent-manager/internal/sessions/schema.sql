CREATE TABLE files (
    id INTEGER PRIMARY KEY,
    agent TEXT NOT NULL,
    path TEXT NOT NULL,
    cursor_offset INTEGER NOT NULL,
    parser_version INTEGER NOT NULL DEFAULT 0,
    parser_fingerprint BLOB,
    parser_modified_ms INTEGER,
    stamp_size INTEGER,
    stamp_modified_ms INTEGER,
    fingerprint BLOB NOT NULL,
    state TEXT,
    generation INTEGER NOT NULL,
    UNIQUE (agent, path)
) STRICT;

CREATE INDEX files_by_path ON files(path);
CREATE TABLE scanned_chunks (
    file_id INTEGER NOT NULL,
    start INTEGER NOT NULL,
    end_offset INTEGER NOT NULL,
    digest BLOB NOT NULL,
    PRIMARY KEY (file_id, start)
) STRICT, WITHOUT ROWID;

CREATE TABLE sessions (
    file_id INTEGER NOT NULL,
    session_id TEXT NOT NULL,
    described INTEGER NOT NULL,
    parent_session_id TEXT,
    cwd TEXT,
    started_at_ms INTEGER,
    updated_at_ms INTEGER,
    agent_version TEXT,
    title_start INTEGER,
    title_end INTEGER,
    PRIMARY KEY (file_id, session_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX sessions_by_id ON sessions (session_id);

CREATE TABLE calls (
    file_id INTEGER NOT NULL,
    call_key TEXT NOT NULL,
    session_id TEXT NOT NULL,
    thread_id TEXT,
    started_at_ms INTEGER NOT NULL,
    requested_model TEXT,
    model TEXT,
    context_window TEXT,
    effort TEXT,
    provider TEXT,
    input_tokens INTEGER,
    output_tokens INTEGER,
    cache_read_tokens INTEGER,
    cache_write_5m_tokens INTEGER,
    cache_write_1h_tokens INTEGER,
    reasoning_tokens INTEGER,
    first_token_ms INTEGER,
    duration_ms INTEGER,
    compaction INTEGER NOT NULL,
    request_id TEXT,
    error_category TEXT,
    account TEXT,
    purpose TEXT,
    cancelled INTEGER NOT NULL,
    tool_uses INTEGER,
    range_start INTEGER NOT NULL,
    range_end INTEGER NOT NULL,
    prompt_start INTEGER,
    prompt_end INTEGER,
    PRIMARY KEY (file_id, call_key)
) STRICT, WITHOUT ROWID;
CREATE INDEX calls_by_key ON calls (call_key);

-- Keep the same first copy as the former ROW_NUMBER query. Readers can then
-- seek to a time range without ranking the whole history first.
CREATE TABLE selected_calls (
    agent TEXT NOT NULL,
    call_key TEXT NOT NULL,
    file_id INTEGER NOT NULL,
    started_at_ms INTEGER NOT NULL,
    PRIMARY KEY (agent, call_key)
) STRICT, WITHOUT ROWID;
CREATE INDEX selected_by_time ON selected_calls(started_at_ms, agent, call_key);

-- The payload holds counts and offsets into the sorted speed samples.
CREATE TABLE usage_days (
    id INTEGER PRIMARY KEY,
    agent TEXT NOT NULL,
    start_ms INTEGER NOT NULL,
    end_ms INTEGER NOT NULL,
    prices BLOB NOT NULL,
    counts BLOB NOT NULL,
    samples BLOB NOT NULL,
    UNIQUE(agent, start_ms)
) STRICT;
CREATE INDEX selected_by_agent_time ON selected_calls(agent, started_at_ms);
CREATE TRIGGER select_inserted_call AFTER INSERT ON calls
WHEN NEW.file_id = (
    SELECT file_id FROM first_copies WHERE call_key = NEW.call_key
      AND agent = (SELECT agent FROM files WHERE id = NEW.file_id)
    ORDER BY path LIMIT 1
)
BEGIN
    DELETE FROM selected_calls WHERE agent = (SELECT agent FROM files WHERE id = NEW.file_id)
      AND call_key = NEW.call_key;
    INSERT INTO selected_calls SELECT agent, NEW.call_key, NEW.file_id, NEW.started_at_ms
      FROM files WHERE id = NEW.file_id;
END;
CREATE TRIGGER replace_removed_call AFTER DELETE ON calls
WHEN EXISTS (SELECT 1 FROM selected_calls WHERE call_key = OLD.call_key
             AND agent = (SELECT agent FROM files WHERE id = OLD.file_id) AND file_id = OLD.file_id)
BEGIN
    DELETE FROM selected_calls WHERE agent = (SELECT agent FROM files WHERE id = OLD.file_id)
        AND call_key = OLD.call_key;
    INSERT INTO selected_calls
    SELECT agent, call_key, file_id, started_at_ms FROM first_copies
    WHERE call_key = OLD.call_key AND agent = (SELECT agent FROM files WHERE id = OLD.file_id)
    ORDER BY path LIMIT 1;
END;

-- Days for one agent never overlap. Seek to the one preceding the instant
-- instead of checking every historical day on every write.
CREATE TRIGGER invalidate_old_day AFTER DELETE ON selected_calls BEGIN
    DELETE FROM usage_days WHERE id = (SELECT id FROM usage_days
        WHERE agent = OLD.agent AND start_ms <= OLD.started_at_ms ORDER BY start_ms DESC LIMIT 1)
        AND end_ms > OLD.started_at_ms;
END;
CREATE TRIGGER invalidate_new_day AFTER INSERT ON selected_calls BEGIN
    DELETE FROM usage_days WHERE id = (SELECT id FROM usage_days
        WHERE agent = NEW.agent AND start_ms <= NEW.started_at_ms ORDER BY start_ms DESC LIMIT 1)
        AND end_ms > NEW.started_at_ms;
END;

-- Threads other than a session's main one, as a file describes them. A
-- thread described by several files merges like a session: first present
-- value by path, earliest start, latest change.
CREATE TABLE threads (
    file_id INTEGER NOT NULL,
    session_id TEXT NOT NULL,
    thread_id TEXT NOT NULL,
    parent_thread_id TEXT,
    kind TEXT,
    started_at_ms INTEGER,
    updated_at_ms INTEGER,
    title_start INTEGER,
    title_end INTEGER,
    PRIMARY KEY (file_id, session_id, thread_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX threads_by_session ON threads (session_id);

CREATE TABLE spans (
    id INTEGER PRIMARY KEY,
    file_id INTEGER NOT NULL,
    session_id TEXT NOT NULL,
    at_ms INTEGER,
    range_start INTEGER NOT NULL,
    range_end INTEGER NOT NULL
) STRICT;
CREATE INDEX spans_by_file ON spans (file_id);

-- Terms only: no content, no positions. The rowid is the span's id.
CREATE VIRTUAL TABLE span_terms USING fts5 (
    terms,
    tokenize = 'ascii',
    content = '',
    contentless_delete = 1,
    detail = 'none'
);
