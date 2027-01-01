package sessions

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/klauspost/compress/zstd"
)

const (
	testAgent  = "test-agent"
	otherAgent = "other-agent"
)

// lineByLine puts every line in a chunk of its own.
var lineByLine = chunkLimits{chunk: 1, line: MaxLineBytes}

// line is a line of a format no real agent has. Calls, texts and threads belong to the last
// "session" or "use" line, which the parser carries across chunks in its state.
type line struct {
	Type      string  `json:"type"`
	ID        string  `json:"id,omitempty"`
	Parent    string  `json:"parent,omitempty"`
	CWD       string  `json:"cwd,omitempty"`
	Kind      string  `json:"kind,omitempty"`
	At        *int64  `json:"at,omitempty"`
	Updated   *int64  `json:"updated,omitempty"`
	Title     bool    `json:"title,omitempty"`
	Key       string  `json:"key,omitempty"`
	Requested string  `json:"requested,omitempty"`
	Model     string  `json:"model,omitempty"`
	Provider  string  `json:"provider,omitempty"`
	Thread    string  `json:"thread,omitempty"`
	Input     *uint64 `json:"input,omitempty"`
	Output    *uint64 `json:"output,omitempty"`
	Duration  *uint64 `json:"duration,omitempty"`
	First     *uint64 `json:"first,omitempty"`
	Error     string  `json:"error,omitempty"`
	Purpose   string  `json:"purpose,omitempty"`
	Cancel    bool    `json:"cancel,omitempty"`
	Text      string  `json:"text,omitempty"`
	Bad       string  `json:"bad,omitempty"`
}

type testParser struct {
	version uint32
	// failOn fails a chunk with this text, and prepare fails every file.
	failOn  string
	prepare error
	// before runs ahead of every scan.
	before           func(ScanChunk)
	prepared, chunks int
}

func (p *testParser) Version(string) uint32 { return p.version }

func (p *testParser) Prepare(context.Context, string) error {
	p.prepared++
	return p.prepare
}

func (p *testParser) Committed() {}

func (p *testParser) VerifySnapshot(path string) error {
	_, err := ReadSnapshot(path)
	return err
}

func (p *testParser) Scan(_ context.Context, chunk ScanChunk) (ScanOutput, error) {
	p.chunks++
	if p.before != nil {
		p.before(chunk)
	}
	if p.failOn != "" && bytes.Contains(chunk.Bytes, []byte(p.failOn)) {
		return ScanOutput{}, failure(coreapi.CodeParseFailed, "test parser failure", "")
	}
	var state struct {
		Session string     `json:"session"`
		Prompt  *ByteRange `json:"prompt"`
	}
	if chunk.State != nil {
		if err := json.Unmarshal(chunk.State, &state); err != nil {
			return ScanOutput{}, err
		}
	}
	var output ScanOutput
	position := chunk.Offset
	for text := range bytes.Lines(chunk.Bytes) {
		at := ByteRange{position, position + uint64(len(text))}
		position = at.End
		var line line
		if json.Unmarshal(text, &line) != nil {
			continue
		}
		title := &at
		if !line.Title {
			title = nil
		}
		switch line.Type {
		case "session":
			state.Session = line.ID
			updated := line.Updated
			if updated == nil {
				updated = line.At
			}
			output.Sessions = append(output.Sessions, SessionMeta{SessionID: line.ID, ParentSessionID: line.Parent, CWD: line.CWD, StartedAtMs: line.At, UpdatedAtMs: updated, TitleRange: title})
		case "use":
			state.Session = line.ID
		case "prompt":
			state.Prompt = &at
		case "call":
			call := CallRecord{Key: line.Key, SessionID: state.Session, ThreadID: line.Thread, RequestedModel: line.Requested, Model: line.Model, Provider: line.Provider,
				Tokens: Tokens{Input: line.Input, Output: line.Output}, DurationMs: line.Duration, FirstTokenMs: line.First,
				ErrorCategory: line.Error, Purpose: line.Purpose, Cancelled: line.Cancel, Range: at, PromptRange: state.Prompt}
			if line.At != nil {
				call.StartedAtMs = *line.At
			}
			switch line.Bad {
			case "range":
				call.Range = ByteRange{at.End + 10, at.End + 20}
			case "prompt":
				call.PromptRange = &ByteRange{at.End, at.End + 5}
			}
			output.Calls = append(output.Calls, call)
		case "text":
			output.Spans = append(output.Spans, IndexSpan{SessionID: state.Session, AtMs: line.At, Range: at, Text: line.Text})
		case "thread":
			output.Threads = append(output.Threads, ThreadMeta{SessionID: state.Session, ThreadID: line.ID, ParentThreadID: line.Parent, Kind: line.Kind, StartedAtMs: line.At, UpdatedAtMs: line.Updated, TitleRange: title})
		}
	}
	output.State, _ = json.Marshal(state)
	return output, nil
}

func (l line) String() string {
	text, _ := json.Marshal(l)
	return string(text) + "\n"
}

func sessionLine(id, cwd string, at int64) string {
	return line{Type: "session", ID: id, CWD: cwd, At: &at, Title: true}.String()
}

func useLine(id string) string { return line{Type: "use", ID: id}.String() }

func callLine(key string, at int64, model string, input, output uint64) string {
	return line{Type: "call", Key: key, At: &at, Model: model, Input: &input, Output: &output}.String()
}

func threadCall(key string, at int64, model, thread string) string {
	return line{Type: "call", Key: key, At: &at, Model: model, Thread: thread}.String()
}

func textLine(at int64, text string) string { return line{Type: "text", At: &at, Text: text}.String() }

type fixture struct {
	*Store
	t         *testing.T
	directory string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	directory := t.TempDir()
	return &fixture{openStore(t, filepath.Join(directory, "cache")), t, directory}
}

func openStore(t *testing.T, directory string) *Store {
	t.Helper()
	store, err := Open(t.Context(), directory)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func (f *fixture) reopen() {
	f.t.Helper()
	if err := f.Close(); err != nil {
		f.t.Fatal(err)
	}
	f.Store = openStore(f.t, filepath.Join(f.directory, "cache"))
}

func (f *fixture) file(name string, lines ...string) string {
	path := filepath.Join(f.directory, name)
	f.write(path, lines...)
	return path
}

func (f *fixture) write(path string, lines ...string) {
	f.t.Helper()
	if err := os.WriteFile(path, []byte(strings.Join(lines, "")), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) append(path string, lines ...string) {
	f.t.Helper()
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		f.t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.WriteString(strings.Join(lines, "")); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) sync(files ...string) SyncReport {
	return f.syncAs(testAgent, &testParser{}, files...)
}

func (f *fixture) syncAs(agent string, parser Parser, files ...string) SyncReport {
	f.t.Helper()
	report, err := f.Sync(f.t.Context(), agent, files, parser)
	if err != nil {
		f.t.Fatal(err)
	}
	return report
}

func (f *fixture) calls(filter CallFilter) []CallEntry {
	f.t.Helper()
	var entries []CallEntry
	if err := f.EachCall(f.t.Context(), filter, func(entry CallEntry) error {
		entries = append(entries, entry)
		return nil
	}); err != nil {
		f.t.Fatal(err)
	}
	return entries
}

func (f *fixture) keys(filter CallFilter) string {
	var keys []string
	for _, entry := range f.calls(filter) {
		keys = append(keys, entry.Call.Key)
	}
	return strings.Join(keys, ",")
}

func (f *fixture) list(filter SessionFilter) []SessionEntry {
	f.t.Helper()
	if filter.Limit == 0 {
		filter.Limit = 100
	}
	entries, err := f.Sessions(f.t.Context(), filter)
	if err != nil {
		f.t.Fatal(err)
	}
	return entries
}

func (f *fixture) ids(filter SessionFilter) string {
	var ids []string
	for _, entry := range f.list(filter) {
		ids = append(ids, entry.SessionID)
	}
	return strings.Join(ids, ",")
}

func (f *fixture) search(query SearchQuery) []SearchHit {
	f.t.Helper()
	if query.Limit == 0 {
		query.Limit = 100
	}
	hits, err := f.Search(f.t.Context(), query)
	if err != nil {
		f.t.Fatal(err)
	}
	return hits
}

func (f *fixture) times(text string) string {
	var times []string
	for _, hit := range f.search(SearchQuery{Text: text}) {
		times = append(times, fmt.Sprint(*hit.AtMs))
	}
	return strings.Join(times, ",")
}

func sizeOf(t *testing.T, path string) uint64 {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return uint64(info.Size())
}

func expect[T any](t *testing.T, what string, got, want T) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s: %+v, want %+v", what, got, want)
	}
}

func hasCode(err error, code coreapi.ErrorCode) bool { return err != nil && codeOf(err) == code }

func TestSyncReadsWhatWasAppended(t *testing.T) {
	f := newFixture(t)
	path := f.file("a.jsonl", sessionLine("s1", "/work/app", 1000), callLine("c1", 1100, "m", 10, 20))
	first := sizeOf(t, path)
	expect(t, "first sync", f.sync(path), SyncReport{Listed: 1, Read: 1, BytesRead: first, Sessions: 1, Calls: 1})
	expect(t, "nothing new", f.sync(path, path), SyncReport{Listed: 1, Unchanged: 1})

	// The rest of the line comes later. The state carries the session over to it.
	call := callLine("c2", 1200, "m", 5, 6)
	f.append(path, call[:9])
	expect(t, "part of a line", f.sync(path), SyncReport{Listed: 1, Read: 1, BytesRead: 9})
	expect(t, "still part of a line", f.sync(path), SyncReport{Listed: 1, Unchanged: 1})
	f.append(path, call[9:])
	expect(t, "the line", f.sync(path), SyncReport{Listed: 1, Read: 1, BytesRead: uint64(len(call)), Calls: 1})
	entries := f.calls(CallFilter{})
	expect(t, "calls", f.keys(CallFilter{}), "c1,c2")
	last := entries[1]
	expect(t, "session", last.Call.SessionID, "s1")
	expect(t, "directory", last.CWD, "/work/app")
	expect(t, "file", last.Path, path)
	expect(t, "read bytes", last.ReadBytes, sizeOf(t, path))
	expect(t, "generation", last.Generation, f.list(SessionFilter{})[0].Generation)

	// A call that is reported again replaces the first report.
	again := line{Type: "call", Key: "c1", At: ptr(int64(1100)), Input: ptr(uint64(10)), Output: ptr(uint64(20)), Duration: ptr(uint64(2000))}.String()
	start := sizeOf(t, path)
	f.append(path, again)
	f.sync(path)
	replaced := f.calls(CallFilter{})[0].Call
	expect(t, "replaced call", replaced, CallRecord{Key: "c1", SessionID: "s1", StartedAtMs: 1100, Tokens: Tokens{Input: ptr(uint64(10)), Output: ptr(uint64(20))},
		DurationMs: ptr(uint64(2000)), Range: ByteRange{start, start + uint64(len(again))}})
}

func ptr[T any](value T) *T { return &value }

func TestSyncReadsARewrittenFileAgain(t *testing.T) {
	f := newFixture(t)
	path := f.file("a.jsonl", sessionLine("s1", "/w", 1000), callLine("c1", 1100, "m", 1, 2), callLine("c2", 1200, "m", 1, 2))
	f.sync(path)
	f.write(path, sessionLine("s2", "/w", 2000), callLine("c3", 2100, "m", 1, 2), callLine("c4", 2200, "m", 1, 2), callLine("c5", 2300, "m", 1, 2))
	expect(t, "longer", f.sync(path).Restarted, 1)
	expect(t, "calls", f.keys(CallFilter{}), "c3,c4,c5")
	f.write(path, sessionLine("s3", "/w", 3000))
	expect(t, "shorter", f.sync(path).Restarted, 1)
	expect(t, "calls", f.keys(CallFilter{}), "")
	expect(t, "sessions", f.ids(SessionFilter{}), "s3")
}

func TestSyncDropsFilesThatAreGone(t *testing.T) {
	f := newFixture(t)
	a := f.file("a.jsonl", sessionLine("sa", "/w", 1000), callLine("ca", 1100, "m", 1, 2), textLine(1200, "hello"))
	b := f.file("b.jsonl", sessionLine("sb", "/w", 2000), callLine("cb", 2100, "m", 1, 2))
	other := f.file("other.jsonl", sessionLine("so", "/w", 3000), callLine("co", 3100, "m", 1, 2))
	f.sync(a, b)
	f.syncAs(otherAgent, &testParser{}, other)
	expect(t, "all", f.keys(CallFilter{}), "ca,cb,co")
	expect(t, "unlisted", f.sync(a).Removed, 1)
	expect(t, "without b", f.keys(CallFilter{}), "ca,co")
	f.sync(a, b)
	if err := os.Remove(b); err != nil {
		t.Fatal(err)
	}
	expect(t, "deleted", f.sync(a, b).Removed, 1)
	expect(t, "without b", f.keys(CallFilter{}), "ca,co")
	if files, err := f.RemoveAgent(t.Context(), testAgent); err != nil || files != 1 {
		t.Fatalf("removed %d files, %v", files, err)
	}
	expect(t, "without the agent", f.keys(CallFilter{}), "co")
	expect(t, "its sessions", f.ids(SessionFilter{}), "so")
	expect(t, "its text", f.times("hello"), "")
	report := f.sync(a)
	expect(t, "read anew", [2]int{report.Read, report.Restarted}, [2]int{1, 0})
}

func TestAFailedChunkIsOfferedAgain(t *testing.T) {
	f := newFixture(t)
	f.limits = lineByLine
	path := f.file("a.jsonl", sessionLine("s1", "/w", 1000), callLine("c1", 1100, "m", 1, 2), textLine(1150, "boom"), callLine("c2", 1200, "m", 1, 2))
	report := f.syncAs(testAgent, &testParser{failOn: "boom"}, path)
	expect(t, "failures", report.Failures, []FileFailure{{path, coreapi.CodeParseFailed}})
	expect(t, "calls before it", f.keys(CallFilter{}), "c1")
	parser := &testParser{}
	expect(t, "read again", f.syncAs(testAgent, parser, path).Restarted, 0)
	expect(t, "chunks", parser.chunks, 2)
	expect(t, "calls", f.keys(CallFilter{}), "c1,c2")
}

func TestANewParserVersionReadsTheFileAgain(t *testing.T) {
	f := newFixture(t)
	f.limits = lineByLine
	first, second := sessionLine("s", "/work", 1), callLine("new-call", 2, "m", 5, 6)
	path := f.file("a.jsonl", first, second)
	f.sync(path)
	report := f.syncAs(testAgent, &testParser{version: 1, failOn: "new-call"}, path)
	expect(t, "restarted and failed", [3]int{report.Restarted, report.Sessions, report.Failed}, [3]int{1, 1, 1})
	// It goes on after the last stored chunk, also in another run.
	f.reopen()
	parser := &testParser{version: 1}
	report = f.syncAs(testAgent, parser, path)
	expect(t, "continued", [2]uint64{uint64(report.Restarted), report.BytesRead}, [2]uint64{0, uint64(len(second))})
	expect(t, "unchanged", f.syncAs(testAgent, parser, path).Unchanged, 1)
	expect(t, "without a version", f.sync(path).BytesRead, sizeOf(t, path))
}

func TestInvalidRecordsFailTheirFileOnly(t *testing.T) {
	f := newFixture(t)
	start := sessionLine("s1", "/w", 1000)
	at := ptr(int64(1))
	invalid := []string{
		f.file("a.jsonl", start, line{Type: "call", Key: "c", At: at, Model: "a whole sentence"}.String()),
		f.file("b.jsonl", start, line{Type: "call", Key: "c", At: at, Bad: "range"}.String()),
		f.file("c.jsonl", start, line{Type: "call", Key: "c", At: at, Bad: "prompt"}.String()),
		f.file("d.jsonl", start, line{Type: "call", Key: "c"}.String()),
		f.file("e.jsonl", sessionLine("第一个会话", "/w", 1)),
		f.file("f.jsonl", sessionLine("s4", "/w\nsecond line", 1)),
		f.file("g.jsonl", start, line{Type: "thread", ID: "t1", Parent: "t1"}.String()),
	}
	valid := f.file("z.jsonl", sessionLine("s5", "/w", 1000), callLine("ok", 2, "m", 1, 2))
	report := f.sync(append(slices.Clone(invalid), valid)...)
	var failed []string
	for _, failure := range report.Failures {
		expect(t, failure.Path, failure.Code, coreapi.CodeParseFailed)
		failed = append(failed, failure.Path)
	}
	expect(t, "failed files", failed, invalid)
	expect(t, "calls", f.keys(CallFilter{}), "ok")
	expect(t, "sessions", f.ids(SessionFilter{}), "s5")
}

func TestAPluginThatDoesNotRunEndsTheSync(t *testing.T) {
	f := newFixture(t)
	plain := f.file("a.jsonl", sessionLine("s1", "/w", 1000), callLine("c1", 1100, "m", 1, 2))
	archive := f.file("b.jsonl.zst", string(zstdEncode(t, sessionLine("s2", "/w", 1000)+callLine("c2", 1200, "m", 1, 2))))
	f.sync(plain, archive)
	unavailable := errors.New("the plugin does not run")
	parser := &testParser{prepare: unavailable}
	expect(t, "unchanged files need no plugin", f.syncAs(testAgent, parser, plain, archive).Unchanged, 2)
	expect(t, "prepared", parser.prepared, 0)
	// The archive is not even decoded, which would fail the file instead.
	f.write(archive, "no archive at all")
	if _, err := f.Sync(t.Context(), testAgent, []string{plain, archive}, parser); !errors.Is(err, unavailable) {
		t.Fatalf("the sync ended with %v", err)
	}
	expect(t, "scanned", parser.chunks, 0)
	expect(t, "calls", f.keys(CallFilter{}), "c1,c2")
}

func TestSyncEndsWithItsContext(t *testing.T) {
	f := newFixture(t)
	f.limits = lineByLine
	path := f.file("a.jsonl", sessionLine("s1", "/w", 1000), callLine("c1", 1100, "m", 1, 2), callLine("c2", 1200, "m", 1, 2))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	parser := &testParser{before: func(chunk ScanChunk) {
		if bytes.Contains(chunk.Bytes, []byte("c2")) {
			cancel()
		}
	}}
	if _, err := f.Sync(ctx, testAgent, []string{path}, parser); !errors.Is(err, context.Canceled) {
		t.Fatalf("the sync ended with %v", err)
	}
	expect(t, "what was stored", f.keys(CallFilter{}), "c1")
	expect(t, "the rest", f.sync(path).Calls, 1)
}

func TestTwoSyncsStoreARecordOnce(t *testing.T) {
	f := newFixture(t)
	path := f.file("a.jsonl", sessionLine("s", "/work", 1), textLine(2, "unique"))
	other := openStore(t, filepath.Join(f.directory, "cache"))
	parser := &testParser{before: func(ScanChunk) {
		if _, err := other.Sync(t.Context(), testAgent, []string{path}, &testParser{}); err != nil {
			t.Error(err)
		}
	}}
	expect(t, "the later sync gives way", f.syncAs(testAgent, parser, path).Spans, 0)
	expect(t, "hits", len(f.search(SearchQuery{Text: "unique"})), 1)
	expect(t, "unchanged", f.sync(path).Unchanged, 1)
}

func TestLongLinesAreSkipped(t *testing.T) {
	f := newFixture(t)
	f.limits = chunkLimits{chunk: MaxChunkBytes, line: 256}
	path := f.file("a.jsonl", sessionLine("s1", "/w", 1000), textLine(1050, strings.Repeat("word ", 100)), callLine("c1", 1100, "m", 1, 2))
	expect(t, "sync", f.sync(path), SyncReport{Listed: 1, Read: 1, BytesRead: sizeOf(t, path), SkippedLines: 1, Sessions: 1, Calls: 1})
	expect(t, "verified", f.verified("s1"), false)
}

func (f *fixture) verified(session string) bool {
	f.t.Helper()
	files, err := f.Files(f.t.Context(), testAgent, session)
	if err != nil || len(files) == 0 {
		f.t.Fatalf("%d files, %v", len(files), err)
	}
	for _, file := range files {
		ok, err := f.Verify(f.t.Context(), testAgent, file, 0)
		if err != nil {
			f.t.Fatal(err)
		}
		if !ok {
			return false
		}
	}
	return true
}

func TestVerifyComparesEveryByte(t *testing.T) {
	f := newFixture(t)
	f.limits = lineByLine
	long := textLine(2, strings.Repeat("x", 5000))
	path := f.file("a.jsonl", sessionLine("s", "/work", 1), long)
	f.sync(path)
	f.append(path, textLine(3, "middle"), long)
	f.sync(path)
	expect(t, "as it was scanned", f.verified("s"), true)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// The same size and time, and the same ends.
	set := func(content string) {
		f.write(path, content)
		if err := os.Chtimes(path, time.Time{}, info.ModTime()); err != nil {
			t.Fatal(err)
		}
	}
	set(strings.Replace(string(original), "middle", "edited", 1))
	expect(t, "edited", f.verified("s"), false)
	set(string(original))
	expect(t, "restored", f.verified("s"), true)
	f.syncAs(otherAgent, &testParser{}, path)
	expect(t, "with another agent", f.verified("s"), false)
	if _, err := f.RemoveAgent(t.Context(), otherAgent); err != nil {
		t.Fatal(err)
	}
	f.append(path, "part of a line")
	f.sync(path)
	expect(t, "with a line that is not finished", f.verified("s"), false)
	link := filepath.Join(f.directory, "b.jsonl")
	set(string(original))
	f.sync(path)
	expect(t, "read again", f.verified("s"), true)
	if err := os.Link(path, link); err != nil {
		t.Fatal(err)
	}
	expect(t, "with another name", f.verified("s"), false)
}

func TestFilesOfASession(t *testing.T) {
	f := newFixture(t)
	mixed := f.file("a.jsonl", sessionLine("s", "/w", 1), sessionLine("other", "/w", 1), line{Type: "session", ID: "child", Parent: "s"}.String())
	expect(t, "sync", f.sync(mixed).Failed, 0)
	files, err := f.Files(t.Context(), testAgent, "s")
	if err != nil || len(files) != 1 || files[0].OtherSessions != 1 || files[0].Size != sizeOf(t, mixed) {
		t.Fatalf("files %+v, %v", files, err)
	}
	expect(t, "with other sessions", f.verified("s"), false)
	var many []string
	for i := range MaxSessionFiles + 1 {
		many = append(many, f.file(fmt.Sprintf("many-%d.jsonl", i), sessionLine("m", "/w", 1)))
	}
	f.sync(many...)
	files, _ = f.Files(t.Context(), testAgent, "m")
	expect(t, "files", len(files), MaxSessionFiles)
	expect(t, "an incomplete list", f.verified("m"), false)
	f.sync(many[1:]...)
	expect(t, "a complete list", f.verified("m"), true)
}

func zstdEncode(t *testing.T, text string) []byte {
	encoder, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer encoder.Close()
	return encoder.EncodeAll([]byte(text), nil)
}

// gzipEncode writes two members, as appending to a gzip file does.
func gzipEncode(t *testing.T, text string) []byte {
	var out bytes.Buffer
	for _, part := range []string{text[:len(text)/2], text[len(text)/2:]} {
		encoder := gzip.NewWriter(&out)
		if _, err := encoder.Write([]byte(part)); err != nil {
			t.Fatal(err)
		}
		if err := encoder.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return out.Bytes()
}

func TestCompressedFiles(t *testing.T) {
	for suffix, encode := range map[string]func(*testing.T, string) []byte{"zst": zstdEncode, "gz": gzipEncode} {
		t.Run(suffix, func(t *testing.T) {
			f := newFixture(t)
			f.limits = lineByLine
			title, text := sessionLine("s1", "/w", 1000), textLine(1050, strings.Repeat("needle ", 100))
			log := title + text + callLine("c1", 1100, "m", 2, 3)
			path := f.file("a.jsonl."+suffix, string(encode(t, log)))
			// Offsets are of the decoded bytes.
			expect(t, "sync", f.sync(path), SyncReport{Listed: 1, Read: 1, BytesRead: uint64(len(log)), Sessions: 1, Calls: 1, Spans: 1})
			expect(t, "unchanged", f.sync(path).Unchanged, 1)
			hit := f.search(SearchQuery{Text: "needle"})[0]
			expect(t, "read bytes", hit.ReadBytes, uint64(len(log)))
			content, err := f.ReadRange(t.Context(), testAgent, path, hit.Range)
			if err != nil || string(content) != text {
				t.Fatalf("read %q, %v", content, err)
			}
			// Such a file is never proved to hold only what was scanned.
			expect(t, "verified", f.verified("s1"), false)

			longer := encode(t, log+callLine("c2", 1200, "m", 2, 3))
			f.write(path, string(longer[:len(longer)-9]))
			expect(t, "cut short", f.sync(path).Failed, 1)
			expect(t, "calls", f.keys(CallFilter{}), "c1")
			if content, err := f.ReadRange(t.Context(), testAgent, path, hit.Range); err != nil || content != nil {
				t.Fatalf("read %q of a changed file, %v", content, err)
			}
			f.write(path, string(encode(t, sessionLine("s2", "/w", 2000))))
			expect(t, "replaced", f.sync(path).Restarted, 1)
			expect(t, "sessions", f.ids(SessionFilter{}), "s2")
		})
	}
}

func TestReadRanges(t *testing.T) {
	var lines []string
	var ranges []ByteRange
	end := uint64(0)
	for i := range 4 {
		lines = append(lines, sessionLine(fmt.Sprintf("s%d", i), "/w", 1000))
		ranges = append(ranges, ByteRange{end, end + uint64(len(lines[i]))})
		end = ranges[i].End
	}
	log := strings.Join(lines, "")
	f := newFixture(t)
	paths := []string{f.file("a.jsonl", log), f.file("b.jsonl.zst", string(zstdEncode(t, log))), f.file("c.jsonl.gz", string(gzipEncode(t, log)))}
	f.sync(paths...)
	for _, path := range paths {
		read, err := f.ReadRanges(t.Context(), testAgent, path, []ByteRange{ranges[3], ranges[1], {end, end + 1}, {0, end}, ranges[1]})
		if err != nil {
			t.Fatal(err)
		}
		expect(t, path, read, [][]byte{[]byte(lines[3]), []byte(lines[1]), nil, []byte(log), []byte(lines[1])})
	}
}

func TestReadRangeUntilTheFileChanges(t *testing.T) {
	f := newFixture(t)
	first, text := sessionLine("s1", "/w", 1000), textLine(1100, "deploy the service")
	path := f.file("a.jsonl", first, text)
	f.sync(path)
	at := f.search(SearchQuery{Text: "deploy"})[0].Range
	read := func() string {
		t.Helper()
		content, err := f.ReadRange(t.Context(), testAgent, path, at)
		if err != nil {
			t.Fatal(err)
		}
		return string(content)
	}
	expect(t, "text", read(), text)
	f.append(path, callLine("c1", 1200, "m", 1, 2))
	expect(t, "after an append", read(), text)
	for _, refused := range []struct {
		agent, path string
		at          ByteRange
	}{
		{testAgent, path, ByteRange{5, 5}},
		{testAgent, path, ByteRange{0, sizeOf(t, path)}},
		{testAgent, filepath.Join(f.directory, "never-read.jsonl"), at},
		{otherAgent, path, at},
		{"no agent", path, at},
	} {
		if _, err := f.ReadRange(t.Context(), refused.agent, refused.path, refused.at); !hasCode(err, coreapi.CodeInvalidRequest) {
			t.Errorf("%+v: %v", refused, err)
		}
	}
	f.write(path, sessionLine("s9", "/w", 9000), text)
	expect(t, "after a rewrite", read(), "")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	expect(t, "after a removal", read(), "")
}

func TestCopiedCallsCountOnce(t *testing.T) {
	f := newFixture(t)
	original := f.file("a.jsonl", sessionLine("s1", "/w", 1000), callLine("c1", 1100, "m", 1, 2), callLine("c2", 1200, "m", 1, 2))
	resumed := f.file("b.jsonl", useLine("s1"), callLine("c1", 1100, "m", 1, 2), callLine("c3", 1300, "m", 1, 2))
	expect(t, "stored", f.sync(original, resumed).Calls, 4)
	entries := f.calls(CallFilter{})
	expect(t, "calls", f.keys(CallFilter{}), "c1,c2,c3")
	expect(t, "the first file", entries[0].Path, original)
	// The other file tells the directory of the session.
	expect(t, "directory", entries[2].CWD, "/w")
	expect(t, "files", f.list(SessionFilter{})[0].FileCount, 2)
	if err := os.Remove(original); err != nil {
		t.Fatal(err)
	}
	f.sync(original, resumed)
	expect(t, "calls", f.keys(CallFilter{}), "c1,c3")
	expect(t, "the file that is left", f.calls(CallFilter{})[0].Path, resumed)
}

func TestCallFilters(t *testing.T) {
	f := newFixture(t)
	f.sync(f.file("a.jsonl", sessionLine("s1", "/w", 1000), callLine("c1", 1000, "m", 1, 2), sessionLine("s2", "/w", 2000), callLine("c2", 2000, "m", 1, 2)))
	f.syncAs(otherAgent, &testParser{}, f.file("b.jsonl", sessionLine("s3", "/w", 3000), callLine("c3", 3000, "m", 1, 2)))
	for want, filter := range map[string]CallFilter{
		"c1,c2,c3": {},
		"c3":       {Agents: []string{otherAgent}},
		"c2":       {SessionID: "s2"},
		"c1,c3":    {SessionIDs: []string{"s1", "s3"}},
		"c2 ":      {SinceMs: ptr(int64(2000)), UntilMs: ptr(int64(3000))},
	} {
		expect(t, fmt.Sprintf("%+v", filter), f.keys(filter), strings.TrimSpace(want))
	}
	if err := f.EachCall(t.Context(), CallFilter{SessionIDs: make([]string, MaxSessions+1)}, nil); !hasCode(err, coreapi.CodeInvalidRequest) {
		t.Fatalf("too many sessions: %v", err)
	}
	stopped := errors.New("stop")
	if err := f.EachCall(t.Context(), CallFilter{}, func(CallEntry) error { return stopped }); err != stopped {
		t.Fatalf("the visit ended with %v", err)
	}
}

func TestGatewaysNameTheProviderBehindThem(t *testing.T) {
	f := newFixture(t)
	call := func(key, provider, model string) string {
		return line{Type: "call", Key: key, At: ptr(int64(1)), Provider: provider, Model: model}.String()
	}
	f.sync(f.file("a.jsonl", sessionLine("s", "/w", 1), call("a", "gate", "vendor/model/large"), call("b", "gate", "plain"), call("c", "direct", "vendor/model")))
	names := func() string {
		var names []string
		for _, entry := range f.calls(CallFilter{}) {
			names = append(names, entry.Call.Provider+":"+entry.Call.Model)
		}
		return strings.Join(names, " ")
	}
	expect(t, "unmarked", names(), "gate:vendor/model/large gate:plain direct:vendor/model")
	f.SetGateways([]string{"gate"})
	expect(t, "marked", names(), "vendor:model/large gate:plain direct:vendor/model")
}

func TestSessionsMergeTheirFiles(t *testing.T) {
	f := newFixture(t)
	// The first file only continues the session the second one describes.
	continued := f.file("a.jsonl", useLine("s1"), callLine("c9", 5000, "m", 1, 2))
	described := f.file("b.jsonl", sessionLine("s1", "/w", 1000), callLine("c1", 1100, "m", 1, 2))
	f.sync(continued, described, f.file("c.jsonl", sessionLine("s2", "/x", 3000)))
	f.syncAs(otherAgent, &testParser{}, f.file("d.jsonl", sessionLine("s3", "/w", 2000)))
	listed := f.list(SessionFilter{})
	merged := listed[2]
	merged.Generation = 0
	expect(t, "merged", merged, SessionEntry{Agent: testAgent, SessionID: "s1", Path: described, FileCount: 2, CWD: "/w", StartedAtMs: ptr(int64(1000)), UpdatedAtMs: ptr(int64(1000)),
		TitleRange: &ByteRange{0, uint64(len(sessionLine("s1", "/w", 1000)))}, ReadBytes: sizeOf(t, described), Model: "m"})
	archived := []string{ArchivedKey(testAgent, "s2"), ArchivedKey(otherAgent, "s1")}
	for _, test := range []struct {
		filter SessionFilter
		want   string
	}{
		{SessionFilter{}, "s2,s3,s1"},
		{SessionFilter{SessionID: "s3"}, "s3"},
		{SessionFilter{SessionIDs: []string{"s1", "s2"}}, "s2,s1"},
		{SessionFilter{Agents: []string{testAgent}}, "s2,s1"},
		{SessionFilter{CWD: "/w"}, "s3,s1"},
		{SessionFilter{ActiveSinceMs: ptr(int64(2000))}, "s2,s3"},
		{SessionFilter{Offset: 1, Limit: 1}, "s3"},
		{SessionFilter{Archived: archived}, "s2,s3,s1"},
		{SessionFilter{Archived: archived, Archive: ArchiveHide}, "s3,s1"},
		{SessionFilter{Archived: archived, Archive: ArchiveOnly}, "s2"},
	} {
		expect(t, fmt.Sprintf("%+v", test.filter), f.ids(test.filter), test.want)
	}
}

func TestSessionsUnderDirectories(t *testing.T) {
	f := newFixture(t)
	var files []string
	for _, session := range []struct {
		id, cwd          string
		started, updated int64
	}{{"s1", "/w", 1000, 9000}, {"s2", "/w/app", 3000, 3000}, {"s3", "/wx", 4000, 4000}, {"s4", `C:\w\y`, 5000, 5000}, {"s5", "", 6000, 6000}} {
		files = append(files, f.file(session.id+".jsonl", line{Type: "session", ID: session.id, CWD: session.cwd, At: &session.started, Updated: &session.updated}.String()))
	}
	f.sync(files...)
	for _, test := range []struct {
		under []string
		want  string
	}{
		{nil, "s1,s5,s4,s3,s2"},
		{[]string{"/w"}, "s1,s2"},
		{[]string{"/w/"}, "s1,s2"},
		{[]string{"/w/app", `C:\w`}, "s4,s2"},
		{[]string{`C:\`}, "s4"},
		{[]string{"/"}, "s1,s3,s2"},
		{[]string{"/elsewhere"}, ""},
	} {
		expect(t, fmt.Sprint(test.under), f.ids(SessionFilter{Under: test.under}), test.want)
	}
	expect(t, "by start", f.ids(SessionFilter{ByStart: true}), "s5,s4,s3,s2,s1")
	if _, err := f.Sessions(t.Context(), SessionFilter{Under: make([]string, MaxFolders+1)}); !hasCode(err, coreapi.CodeInvalidRequest) {
		t.Fatalf("too many directories: %v", err)
	}
	counts, err := f.Counts(t.Context(), SessionFilter{Under: []string{"/"}, Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	expect(t, "counts", counts, SessionCounts{Total: 3, Groups: []SessionGroup{{"/w", 1, ptr(int64(9000))}, {"/wx", 1, ptr(int64(4000))}, {"/w/app", 1, ptr(int64(3000))}}})
}

func TestListedSessionsNameTheirActivity(t *testing.T) {
	f := newFixture(t)
	opening := sessionLine("s1", "/w", 1000) + textLine(1000, "the prompt") + callLine("c1", 1100, "main-old", 1, 2) + callLine("c2", 1300, "main-new", 1, 2)
	reply := textLine(1350, "the reply")
	f.sync(f.file("a.jsonl", opening, reply, threadCall("c3", 1400, "sub", "t1")),
		// The text of a subagent is not of the session's own file.
		f.file("b.jsonl", useLine("s1"), threadCall("c4", 1500, "sub", "t2"), threadCall("c5", 1600, "sub", "t2"), textLine(1600, "the report")),
		f.file("c.jsonl", sessionLine("s2", "/w", 900), threadCall("c6", 950, "sub-only", "t3")),
		f.file("d.jsonl", sessionLine("s3", "/w", 800)))
	type activity struct {
		messages, subagents int
		model               string
		last                *ByteRange
	}
	var got []activity
	for _, entry := range f.list(SessionFilter{}) {
		got = append(got, activity{entry.MessageCount, entry.SubagentCount, entry.Model, entry.LastMessageRange})
	}
	start := uint64(len(opening))
	expect(t, "activity", got, []activity{{2, 2, "main-new", &ByteRange{start, start + uint64(len(reply))}}, {0, 1, "sub-only", nil}, {0, 0, "", nil}})
	var times []int64
	if err := f.EachMessageTime(t.Context(), CallFilter{}, func(at int64) { times = append(times, at) }); err != nil {
		t.Fatal(err)
	}
	slices.Sort(times)
	expect(t, "message times", times, []int64{1000, 1350})
}

func TestThreadsMergeTheirFiles(t *testing.T) {
	f := newFixture(t)
	opening := sessionLine("s1", "/w", 1000)
	described := line{Type: "thread", ID: "t1", Kind: "reviewer", At: ptr(int64(1200)), Title: true}.String()
	main := f.file("a.jsonl", opening, described, line{Type: "thread", ID: "t2", Parent: "t1", At: ptr(int64(1300))}.String())
	child := f.file("b.jsonl", useLine("s1"), line{Type: "thread", ID: "t1", Kind: "other", At: ptr(int64(1250)), Updated: ptr(int64(1900)), Title: true}.String())
	f.sync(main, child)
	threads := func(agent string) []ThreadEntry {
		t.Helper()
		threads, err := f.Threads(t.Context(), agent, "s1")
		if err != nil {
			t.Fatal(err)
		}
		return threads
	}
	start := uint64(len(opening))
	expect(t, "threads", threads(testAgent), []ThreadEntry{
		{ThreadID: "t1", Kind: "reviewer", StartedAtMs: ptr(int64(1200)), UpdatedAtMs: ptr(int64(1900)), TitlePath: main, TitleRange: &ByteRange{start, start + uint64(len(described))}},
		{ThreadID: "t2", ParentThreadID: "t1", StartedAtMs: ptr(int64(1300))},
	})
	expect(t, "of another agent", len(threads(otherAgent)), 0)
	f.sync(child)
	left := threads(testAgent)
	expect(t, "left", []string{left[0].Kind, left[0].TitlePath}, []string{"other", child})
}

func TestSearch(t *testing.T) {
	f := newFixture(t)
	f.sync(f.file("a.jsonl", sessionLine("s1", "/w", 1000), textLine(1000, "数据库连接失败了"), textLine(2000, "Connection refused by the database"), textLine(3000, "我在中间")))
	f.syncAs(otherAgent, &testParser{}, f.file("b.jsonl", sessionLine("s2", "/w", 4000), textLine(4000, "数据库很快")))
	for text, want := range map[string]string{
		"数据库":              "4000,1000",
		"库连":               "1000",
		"中":                "3000",
		"据":                "4000,1000",
		"间":                "3000",
		"CONNECT":          "2000",
		"connect database": "2000",
		"connect 数据库":      "",
		"refusal":          "",
		"!!! ...":          "",
	} {
		expect(t, text, f.times(text), want)
	}
	for _, test := range []struct {
		query SearchQuery
		want  string
	}{
		{SearchQuery{Agents: []string{testAgent}}, "s1"},
		{SearchQuery{SessionID: "s2"}, "s2"},
		{SearchQuery{Limit: 1}, "s2"},
		{SearchQuery{Archived: []string{ArchivedKey(otherAgent, "s2")}, Archive: ArchiveHide}, "s1"},
		{SearchQuery{Archived: []string{ArchivedKey(otherAgent, "s2")}, Archive: ArchiveOnly}, "s2"},
	} {
		test.query.Text = "数据库"
		hits := f.search(test.query)
		if len(hits) != 1 || hits[0].SessionID != test.want {
			t.Errorf("%+v: %+v", test.query, hits)
		}
	}
}

func TestGatewayHistoryYieldsToTheAgentsOwn(t *testing.T) {
	f := newFixture(t)
	const gateway, native = "dev.lithe.test.bridge/history", "dev.lithe.test.client/client"
	const duplicate, other = "gateway:client:abc:123", "gateway:other:abc:123"
	bridge := f.file("bridge.jsonl", sessionLine(duplicate, "/bridge", 400), textLine(401, "collision"), callLine("bridge", 402, "m", 90, 40),
		sessionLine(other, "/bridge", 300), textLine(301, "unique"), callLine("other", 302, "m", 2, 3))
	local := f.file("local.jsonl", sessionLine("abc:123", "/native", 100), textLine(101, "collision"), callLine("native", 102, "m", 5, 6))
	f.syncAs(gateway, &testParser{}, bridge)
	expect(t, "alone", f.keys(CallFilter{}), "other,bridge")
	f.syncAs(native, &testParser{}, local)
	expect(t, "calls", f.keys(CallFilter{}), "native,other")
	expect(t, "sessions", f.ids(SessionFilter{}), other+",abc:123")
	messages := 0
	if err := f.EachMessageTime(t.Context(), CallFilter{}, func(int64) { messages++ }); err != nil || messages != 2 {
		t.Fatalf("%d messages, %v", messages, err)
	}
	expect(t, "hits", f.times("collision"), "101")
	// An agent that is not asked for hides nothing.
	expect(t, "of the gateway", f.search(SearchQuery{Text: "collision", Agents: []string{gateway}})[0].Agent, gateway)
	if _, err := f.RemoveAgent(t.Context(), native); err != nil {
		t.Fatal(err)
	}
	expect(t, "alone again", f.keys(CallFilter{}), "other,bridge")
	// Of two gateways with one session the first counts.
	f.syncAs("a/history", &testParser{}, bridge)
	expect(t, "two gateways", f.calls(CallFilter{})[0].Agent, "a/history")
	expect(t, "their sessions", f.ids(SessionFilter{}), duplicate+","+other)
}

func TestARebuildGivesTheSameRecords(t *testing.T) {
	f := newFixture(t)
	f.limits = lineByLine
	a := f.file("a.jsonl", sessionLine("s1", "/w", 1000), callLine("c1", 1100, "m", 10, 20), textLine(1150, "数据库迁移 migration plan"))
	b := f.file("b.jsonl", useLine("s1"), callLine("c1", 1100, "m", 10, 20))
	f.sync(a, b)
	f.append(a, callLine("c2", 1200, "m", 30, 40), sessionLine("s2", "/x", 2000), textLine(2100, "another migration"), callLine("c3", 2200, "n", 50, 60))
	f.append(b, callLine("c4", 3000, "n", 1, 2))
	f.sync(a, b)
	whole := &fixture{openStore(t, filepath.Join(f.directory, "whole")), t, f.directory}
	whole.sync(a, b)
	records := func(f *fixture) (records []any) {
		for _, entry := range f.calls(CallFilter{}) {
			entry.Generation = 0
			records = append(records, entry)
		}
		for _, entry := range f.list(SessionFilter{}) {
			entry.Generation = 0
			records = append(records, entry)
		}
		for _, text := range []string{"migration", "数据库", "an"} {
			for _, hit := range f.search(SearchQuery{Text: text}) {
				hit.Generation = 0
				records = append(records, hit)
			}
		}
		return records
	}
	expect(t, "records", records(f), records(whole))
	expect(t, "calls", whole.keys(CallFilter{}), "c1,c2,c3,c4")
}

func TestTheCacheHoldsNoConversation(t *testing.T) {
	f := newFixture(t)
	f.sync(f.file("a.jsonl", sessionLine("s1", "/w", 1000), textLine(1100, "The quick brown fox jumps over the lazy dog"), textLine(1200, "今天去公园散步")))
	expect(t, "words", f.times("quick fox"), "1100")
	expect(t, "pairs", f.times("公园"), "1200")
	files, err := filepath.Glob(filepath.Join(f.directory, "cache", "*"))
	if err != nil || len(files) == 0 {
		t.Fatalf("%d files, %v", len(files), err)
	}
	for _, path := range files {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, text := range []string{"quick brown", "brown fox", "lazy dog", "今天去公园", "去公园散步", "公园散步"} {
			if bytes.Contains(content, []byte(text)) {
				t.Errorf("%s holds %q", filepath.Base(path), text)
			}
		}
	}
}

func TestOldAndDamagedCachesAreReplaced(t *testing.T) {
	f := newFixture(t)
	cache := filepath.Join(f.directory, "cache")
	database := filepath.Join(cache, databaseName)
	path := f.file("a.jsonl", sessionLine("s1", "/w", 1000), callLine("c1", 1100, "m", 1, 2))
	f.sync(path)
	stale, unrelated := f.file("cache/agent-sessions-v0.sqlite3-wal", "old"), f.file("cache/notes.txt", "mine")
	f.reopen()
	expect(t, "kept", f.keys(CallFilter{}), "c1")
	if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the old cache is still there: %v", err)
	}
	if _, err := os.Stat(unrelated); err != nil {
		t.Fatal(err)
	}
	damage := func(change func()) {
		t.Helper()
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		change()
		f.Store = openStore(t, cache)
		expect(t, "empty", f.keys(CallFilter{}), "")
		f.sync(path)
		expect(t, "read again", f.keys(CallFilter{}), "c1")
	}
	statement := func(query string) func() {
		return func() {
			db, err := sql.Open("sqlite", database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(query); err != nil {
				t.Fatal(err)
			}
		}
	}
	damage(statement("PRAGMA user_version = 99"))
	damage(statement("PRAGMA user_version = 0"))
	damage(func() {
		_ = os.Remove(database + "-wal")
		_ = os.Remove(database + "-shm")
		f.write(database, strings.Repeat("x", 4096))
	})
}

func TestACacheCoreWroteIsKept(t *testing.T) {
	f := newFixture(t)
	path := f.file("a.jsonl", sessionLine("s1", "/w", 1000), callLine("c1", 1100, "m", 1, 2))
	f.sync(path)
	for _, statement := range []string{"DROP VIEW first_copies", "CREATE VIEW first_copies AS\n    SELECT f.agent, c.call_key, c.file_id, c.started_at_ms, f.path\n    FROM calls c JOIN files f ON f.id = c.file_id"} {
		if _, err := f.db.ExecContext(t.Context(), statement); err != nil {
			t.Fatal(err)
		}
	}
	f.reopen()
	expect(t, "unchanged", f.sync(path).Unchanged, 1)
	expect(t, "calls", f.keys(CallFilter{}), "c1")
	if _, current, err := versionOf(t.Context(), f.db); err != nil || !current {
		t.Fatalf("the view is still that of Core, %v", err)
	}
	f.append(path, callLine("c2", 1200, "m", 1, 2))
	f.sync(path)
	expect(t, "calls", f.keys(CallFilter{}), "c1,c2")
}

func TestCallerIdentifiersAreChecked(t *testing.T) {
	f := newFixture(t)
	if _, err := f.Sync(t.Context(), "an agent", nil, &testParser{}); !hasCode(err, coreapi.CodeInvalidRequest) {
		t.Fatal(err)
	}
	if _, err := f.RemoveAgent(t.Context(), ""); !hasCode(err, coreapi.CodeInvalidRequest) {
		t.Fatal(err)
	}
}

func TestSnapshotsReplaceAConversionAtOnce(t *testing.T) {
	f := newFixture(t)
	convert := func(name string, lines ...string) string {
		content := strings.Join(lines, "")
		directory := filepath.Join(f.snapshotRoot, SnapshotDigest(name, []byte(content)))
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(directory, name)
		f.write(path, content)
		return path
	}
	allowed := error(nil)
	publish := func(parser Parser, files ...string) (SyncReport, error) {
		return f.SyncSnapshot(t.Context(), testAgent, files, parser, func() error { return allowed })
	}
	a := convert("a.jsonl", sessionLine("s1", "/w", 1000), callLine("c1", 1100, "m", 1, 2))
	b := convert("b.jsonl", sessionLine("s2", "/w", 2000), callLine("c2", 2100, "m", 1, 2), textLine(2200, "hello"))
	own := f.file("own.jsonl", sessionLine("s3", "/w", 3000), callLine("c3", 3100, "m", 1, 2))
	report, err := publish(&testParser{version: 2}, a, b, own)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, "published", report, SyncReport{Listed: 3, Read: 3, BytesRead: sizeOf(t, a) + sizeOf(t, b) + sizeOf(t, own), Sessions: 3, Calls: 3, Spans: 1})
	expect(t, "calls", f.keys(CallFilter{}), "c1,c2,c3")
	paths, err := f.SnapshotPaths(t.Context(), testAgent)
	slices.Sort(paths)
	if want := []string{a, b}; err != nil || !slices.Equal(paths, slices.Sorted(slices.Values(want))) {
		t.Fatalf("converted files %v, %v", paths, err)
	}
	hit := f.search(SearchQuery{Text: "hello"})[0]
	if content, err := f.ReadRange(t.Context(), testAgent, hit.Path, hit.Range); err != nil || string(content) != textLine(2200, "hello") {
		t.Fatalf("read %q, %v", content, err)
	}

	// Nothing is published when a file fails, when access is taken back or when a file changed.
	next := convert("a.jsonl", sessionLine("s1", "/w", 1000), callLine("c4", 1100, "m", 1, 2), callLine("c5", 1200, "m", 1, 2))
	if _, err := publish(&testParser{version: 2, failOn: "c5"}, next); !hasCode(err, coreapi.CodeParseFailed) {
		t.Fatalf("a file that fails: %v", err)
	}
	allowed = errors.New("access is taken back")
	if _, err := publish(&testParser{version: 2}, next); err != allowed {
		t.Fatalf("without access: %v", err)
	}
	allowed = nil
	f.append(b, " ")
	if _, err := publish(&testParser{version: 2}, next, b); !hasCode(err, coreapi.CodeInvalidRequest) {
		t.Fatalf("a changed file: %v", err)
	}
	expect(t, "calls", f.keys(CallFilter{}), "c1,c2,c3")
	report, err = publish(&testParser{version: 2}, next)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, "files", [2]int{report.Read, report.Removed}, [2]int{1, 3})
	expect(t, "calls", f.keys(CallFilter{}), "c4,c5")
}
