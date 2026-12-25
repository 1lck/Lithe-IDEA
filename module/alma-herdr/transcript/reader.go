package transcript

import (
	"bytes"
	"io"
	"os"

	"alma-herdr/core"
)

const (
	mb           = 1 << 20
	queueTail    = 512 * 1024
	settingsTail = 2 * mb
	briefTail    = 256 * 1024
	headLineMax  = 256 * 1024
	readHeadMax  = 4 * mb
)

// Page is one slice of parsed transcript items with its exact byte range in the
// underlying JSONL file.
type Page struct {
	Items   []core.ChatItem `json:"items"`
	Start   int64           `json:"start"`
	End     int64           `json:"end"`
	HasMore bool            `json:"has_more"`
}

// OpenOption configures a Reader.
type OpenOption func(*Reader)

// WithSidechain enables parsing sidechain lines (for Claude subagent files).
func WithSidechain(on bool) OpenOption {
	return func(r *Reader) { r.sidechain = on }
}

// Reader provides incremental offset-based tailing, LoadOlder backwards paging,
// settings extraction, and queue inspection for any supported agent transcript.
type Reader struct {
	parser       Parser
	path         string
	sidechain    bool
	offset       int64
	oldestOffset int64
	tools        map[string]*core.ChatItem
}

// NewReader constructs a Reader bound to parser and path.
func NewReader(parser Parser, path string, opts ...OpenOption) *Reader {
	r := &Reader{
		parser:       parser,
		path:         path,
		oldestOffset: -1,
		tools:        map[string]*core.ChatItem{},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(r)
		}
	}
	return r
}

// Path returns the transcript file path.
func (r *Reader) Path() string { return r.path }

// Agent returns the agent kind handled by this Reader.
func (r *Reader) Agent() core.AgentKind { return r.parser.Agent() }

// Offset returns the current incremental tail byte offset.
func (r *Reader) Offset() int64 { return r.offset }

// OldestOffset returns the byte offset of the earliest loaded page (for LoadOlder).
func (r *Reader) OldestOffset() int64 { return r.oldestOffset }

// ReadInitial loads the latest `want` items from the end of the file, setting
// both the tail cursor (Offset) and paging cursor (OldestOffset), and caching
// any open tool calls so subsequent Tail() calls pair their results.
func (r *Reader) ReadInitial(want int) (*Page, error) {
	page, err := r.ReadBefore(-1, want)
	if err != nil {
		return nil, err
	}
	r.oldestOffset = page.Start
	r.offset = page.End
	r.tools = map[string]*core.ChatItem{}
	for i := range page.Items {
		if page.Items[i].Tool != nil && !page.Items[i].Tool.Done {
			cp := cloneChatItem(&page.Items[i])
			r.tools[cp.Tool.ID] = &cp
		}
	}
	return page, nil
}

// Tail reads any complete lines appended since the last Tail/ReadInitial call,
// advancing Offset and pairing tool results with earlier pending tool calls.
func (r *Reader) Tail() (*Page, error) {
	items, next, err := r.ReadFrom(r.offset)
	if err != nil {
		return nil, err
	}
	start := r.offset
	if next < start {
		start = 0
		r.oldestOffset = 0
	}
	r.offset = next
	if r.oldestOffset < 0 {
		r.oldestOffset = start
	}
	return &Page{
		Items:   items,
		Start:   start,
		End:     next,
		HasMore: r.oldestOffset > 0,
	}, nil
}

// LoadOlder loads the next older page of at least `want` items ending at
// OldestOffset, updating OldestOffset on success.
func (r *Reader) LoadOlder(want int) (*Page, error) {
	if r.oldestOffset == 0 {
		return &Page{Items: nil, Start: 0, End: 0, HasMore: false}, nil
	}
	end := r.oldestOffset
	page, err := r.ReadBefore(end, want)
	if err != nil {
		return nil, err
	}
	r.oldestOffset = page.Start
	return page, nil
}

// ReadFrom parses complete lines after offset using the Reader's tool-call
// pairing state and returns the new items and next byte offset. If the file
// shrank below offset (truncation/rotation), reading restarts from 0.
func (r *Reader) ReadFrom(offset int64) ([]core.ChatItem, int64, error) {
	f, err := os.Open(r.path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()

	sz, err := fileSize(f)
	if err != nil {
		return nil, 0, err
	}
	if sz < offset {
		offset = 0
		r.tools = map[string]*core.ChatItem{}
	}
	if sz == offset {
		return nil, offset, nil
	}
	buf, err := readAt(f, offset, sz-offset)
	if err != nil {
		return nil, 0, err
	}
	nl := bytes.LastIndexByte(buf, '\n')
	if nl < 0 {
		return nil, offset, nil
	}
	complete := buf[:nl+1]
	state := &ParseState{
		Path:      r.path,
		Sidechain: r.sidechain,
		Tools:     r.tools,
	}
	items := r.parser.ParseLines(complete, state)
	return items, offset + int64(len(complete)), nil
}

// ReadBefore loads at least `want` items from complete lines ending at or
// before `end` (`end < 0` means EOF). Chunk sizes grow geometrically until
// `want` items are collected or byte 0 is reached.
func (r *Reader) ReadBefore(end int64, want int) (*Page, error) {
	if want <= 0 {
		want = 40
	}
	f, err := os.Open(r.path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	sz, err := fileSize(f)
	if err != nil {
		return nil, err
	}
	if end < 0 || end > sz {
		end = sz
	}
	end, err = completeLinesEnd(f, end)
	if err != nil {
		return nil, err
	}
	if end == 0 {
		return &Page{Start: 0, End: 0, HasMore: false}, nil
	}

	chunk := firstChunkSize(want)
	for {
		start, err := lineStart(f, max(int64(0), end-chunk), end)
		if err != nil {
			return nil, err
		}
		buf, err := readAt(f, start, end-start)
		if err != nil {
			return nil, err
		}
		state := &ParseState{
			Path:      r.path,
			Sidechain: r.sidechain,
			Tools:     map[string]*core.ChatItem{},
		}
		items := r.parser.ParseLines(buf, state)
		if len(items) >= want || start == 0 || chunk >= 256*mb {
			return &Page{
				Items:   items,
				Start:   start,
				End:     end,
				HasMore: start > 0,
			}, nil
		}
		chunk *= 4
	}
}

// ReadSince reads all complete lines after `since` (verifying `since` sits on a
// line boundary), seeding open tool calls from before `since`. Returns (nil, nil)
// if `since` is invalid or if the delta exceeds maxItems or maxBytes.
func (r *Reader) ReadSince(since int64, maxItems int, maxBytes int64) (*Page, error) {
	if since < 0 {
		return nil, nil
	}
	f, err := os.Open(r.path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	sz, err := fileSize(f)
	if err != nil {
		return nil, err
	}
	if since > sz {
		return nil, nil
	}
	if since > 0 {
		b, err := readAt(f, since-1, 1)
		if err != nil {
			return nil, err
		}
		if len(b) == 0 || b[0] != '\n' {
			return nil, nil
		}
	}
	end, err := completeLinesEnd(f, sz)
	if err != nil {
		return nil, err
	}
	if end < since || (maxBytes > 0 && end-since > maxBytes) {
		return nil, nil
	}
	buf, err := readAt(f, since, end-since)
	if err != nil {
		return nil, err
	}

	tools := map[string]*core.ChatItem{}
	if since > 0 {
		before, err := r.ReadBefore(since, 40)
		if err != nil {
			return nil, err
		}
		for i := range before.Items {
			if before.Items[i].Tool != nil && !before.Items[i].Tool.Done {
				cp := cloneChatItem(&before.Items[i])
				tools[cp.Tool.ID] = &cp
			}
		}
	}
	items := r.parser.ParseLines(buf, &ParseState{
		Path:      r.path,
		Sidechain: r.sidechain,
		Tools:     tools,
	})
	if maxItems > 0 && len(items) > maxItems {
		return nil, nil
	}
	return &Page{
		Items:   items,
		Start:   since,
		End:     end,
		HasMore: since > 0,
	}, nil
}

// ReadHead reads up to `want` opening items from the start of the file (within
// 4 MB) to locate a session's initial prompt.
func (r *Reader) ReadHead(want int) ([]core.ChatItem, error) {
	if want <= 0 {
		want = 10
	}
	f, err := os.Open(r.path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	sz, err := fileSize(f)
	if err != nil {
		return nil, err
	}
	chunk := min(int64(readHeadMax), firstChunkSize(want))
	for {
		end := min(sz, chunk)
		buf, err := readAt(f, 0, end)
		if err != nil {
			return nil, err
		}
		if end < sz {
			if nl := bytes.LastIndexByte(buf, '\n'); nl < 0 {
				buf = nil
			} else {
				buf = buf[:nl+1]
			}
		}
		items := r.parser.ParseLines(buf, &ParseState{
			Path:      r.path,
			Sidechain: r.sidechain,
			Tools:     map[string]*core.ChatItem{},
		})
		if len(items) >= want || end >= sz || chunk >= readHeadMax {
			return items, nil
		}
		chunk = min(int64(readHeadMax), chunk*4)
	}
}

// Settings extracts the latest model, effort, cwd, git branch, permission mode,
// and context token count from the transcript.
func (r *Reader) Settings() (core.AgentSettings, error) {
	return r.settings(settingsTail)
}

// Brief returns the settings a list of conversations needs. It reads a short
// end of the file, and as much as Settings only when that does not say which
// model the conversation uses. agy and omp write the model and the title once,
// when they change, which can be far from the end.
func (r *Reader) Brief() (core.AgentSettings, error) {
	if agent := r.Agent(); agent == core.AgentAgy || agent == core.AgentOmp {
		return r.Settings()
	}
	settings, err := r.settings(briefTail)
	if err != nil || settings.Model != "" {
		return settings, err
	}
	if st, err := os.Stat(r.path); err != nil || st.Size() <= briefTail {
		return settings, err
	}
	return r.settings(settingsTail)
}

func (r *Reader) settings(tail int64) (core.AgentSettings, error) {
	tailBuf, err := readTail(r.path, tail)
	if err != nil {
		return core.AgentSettings{}, err
	}
	headBuf, _ := readHeadBytes(r.path, headLineMax)
	settings := r.parser.ReadSettings(tailBuf, headBuf, r.path)
	if settings.Cwd != "" && settings.GitBranch == "" {
		settings.GitBranch = gitBranchOf(settings.Cwd)
	}
	return settings, nil
}

// PendingQueue returns messages queued in the transcript (supported by Claude).
func (r *Reader) PendingQueue() ([]core.QueuedMessage, error) {
	tailBuf, err := readTail(r.path, queueTail)
	if err != nil {
		return nil, err
	}
	return r.parser.PendingQueue(tailBuf), nil
}

// ---- file slicing & line helpers ----------------------------------------

func firstChunkSize(want int) int64 {
	if want >= 256 {
		return 2 * mb
	}
	return min(int64(2*mb), max(int64(64*1024), int64(want)*8*1024))
}

func fileSize(f *os.File) (int64, error) {
	st, err := f.Stat()
	if err != nil {
		return 0, err
	}
	return st.Size(), nil
}

func readAt(f *os.File, pos, n int64) ([]byte, error) {
	if n <= 0 {
		return nil, nil
	}
	buf := make([]byte, n)
	read := 0
	for int64(read) < n {
		k, err := f.ReadAt(buf[read:], pos+int64(read))
		read += k
		if err == io.EOF || (err == nil && k == 0) {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	return buf[:read], nil
}

func completeLinesEnd(f *os.File, end int64) (int64, error) {
	const step = 64 * 1024
	hi := end
	for hi > 0 && end-hi < 64*mb {
		lo := max(int64(0), hi-step)
		buf, err := readAt(f, lo, hi-lo)
		if err != nil {
			return 0, err
		}
		if nl := bytes.LastIndexByte(buf, '\n'); nl >= 0 {
			return lo + int64(nl) + 1, nil
		}
		hi = lo
	}
	return end, nil
}

func lineStart(f *os.File, at, end int64) (int64, error) {
	if at <= 0 {
		return 0, nil
	}
	const step = 64 * 1024
	for lo := at; lo < end; lo += step {
		n := min(int64(step), end-lo)
		buf, err := readAt(f, lo, n)
		if err != nil {
			return 0, err
		}
		if nl := bytes.IndexByte(buf, '\n'); nl >= 0 {
			return lo + int64(nl) + 1, nil
		}
		if int64(len(buf)) < n {
			break
		}
	}
	return end, nil
}

func readTail(path string, maxBytes int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sz, err := fileSize(f)
	if err != nil {
		return nil, err
	}
	start := max(int64(0), sz-maxBytes)
	buf, err := readAt(f, start, sz-start)
	if err != nil {
		return nil, err
	}
	if start > 0 {
		if nl := bytes.IndexByte(buf, '\n'); nl < 0 {
			return nil, nil
		} else {
			buf = buf[nl+1:]
		}
	}
	return buf, nil
}

func readHeadBytes(path string, maxBytes int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sz, err := fileSize(f)
	if err != nil {
		return nil, err
	}
	buf, err := readAt(f, 0, min(maxBytes, sz))
	if err != nil {
		return nil, err
	}
	if nl := bytes.LastIndexByte(buf, '\n'); nl >= 0 {
		return buf[:nl], nil
	}
	return buf, nil
}

// eachLine invokes fn for every newline-delimited line in buf (stripping \r).
func eachLine(buf []byte, fn func(line []byte, pos int)) {
	pos := 0
	for pos < len(buf) {
		nl := bytes.IndexByte(buf[pos:], '\n')
		var line []byte
		next := len(buf)
		if nl < 0 {
			line = buf[pos:]
		} else {
			line = buf[pos : pos+nl]
			next = pos + nl + 1
		}
		line = bytes.TrimSuffix(line, []byte{'\r'})
		if len(line) > 0 {
			fn(line, pos)
		}
		pos = next
	}
}

// eachLineReverse invokes fn from the last line in buf backwards until fn returns false.
func eachLineReverse(buf []byte, fn func(line []byte) bool) {
	end := len(buf)
	for end > 0 {
		start := bytes.LastIndexByte(buf[:end], '\n') + 1
		line := bytes.TrimSuffix(buf[start:end], []byte{'\r'})
		if start > 0 {
			end = start - 1
		} else {
			end = 0
		}
		if len(line) == 0 {
			continue
		}
		if !fn(line) {
			return
		}
	}
}

// parseAccum collects parsed items in one pass and handles tool-call pairing
// across incremental reads.
type parseAccum struct {
	out     []*core.ChatItem
	local   map[string]*core.ChatItem
	emitted map[string]bool
	tools   map[string]*core.ChatItem
}

func newParseAccum(state *ParseState) *parseAccum {
	var tools map[string]*core.ChatItem
	if state != nil {
		tools = state.Tools
	}
	return &parseAccum{
		local:   map[string]*core.ChatItem{},
		emitted: map[string]bool{},
		tools:   tools,
	}
}

func (a *parseAccum) push(items ...core.ChatItem) {
	for i := range items {
		cp := items[i]
		a.out = append(a.out, &cp)
	}
}

func (a *parseAccum) pushTool(item core.ChatItem) *core.ChatItem {
	cp := item
	if cp.Tool != nil && cp.Tool.ID != "" {
		a.local[cp.Tool.ID] = &cp
	}
	a.out = append(a.out, &cp)
	return &cp
}

func (a *parseAccum) findTool(callID string) *core.ChatItem {
	if callID == "" {
		return nil
	}
	if it := a.local[callID]; it != nil {
		return it
	}
	if a.tools != nil {
		if it := a.tools[callID]; it != nil {
			if !a.emitted[it.ID] {
				a.emitted[it.ID] = true
				a.out = append(a.out, it)
			}
			return it
		}
	}
	return nil
}

func (a *parseAccum) finish() []core.ChatItem {
	if a.tools != nil {
		for k, v := range a.local {
			a.tools[k] = v
		}
	}
	out := make([]core.ChatItem, len(a.out))
	for i, it := range a.out {
		out[i] = cloneChatItem(it)
	}
	return out
}
