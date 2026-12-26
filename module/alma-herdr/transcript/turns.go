package transcript

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"alma-herdr/core"
)

// turnText is how much of a message and of its replies a turn keeps.
const turnText = 2000

// AddTurns adds the messages among items to turns: each of the user's opens one,
// and the replies after it are its body.
func AddTurns(turns []core.ChatTurn, items []core.ChatItem) []core.ChatTurn {
	for _, it := range items {
		user := it.Kind == core.ItemUser
		if it.Queued || !user && it.Kind != core.ItemAssistant {
			continue
		}
		text := strings.TrimSpace(it.Text)
		if user {
			_, text = UploadImagesIn(text)
			turns = append(turns, core.ChatTurn{ID: it.ID, Title: cut(text, turnText), Length: len(text)})
			continue
		}
		if len(turns) == 0 {
			turns = append(turns, core.ChatTurn{ID: it.ID})
		}
		t := &turns[len(turns)-1]
		t.Length += len(text)
		if room := turnText - len(t.Body); room > 1 && text != "" {
			t.Body = strings.TrimSpace(t.Body + " " + cut(text, room-1))
		}
	}
	return turns
}

// cut is the start of s, at most n bytes of it.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return strings.Clone(s[:n]) // and not all of s for as long as it is kept
}

// Turns lists the turns of a transcript from its start. A transcript only grows,
// so what was read is kept, and only what came after it is read the next time.
type Turns struct {
	mu   sync.Mutex
	path string
	end  int64
	list []core.ChatTurn
}

// Read brings the list up to date with the transcript of r.
func (t *Turns) Read(r *Reader) ([]core.ChatTurn, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	f, err := os.Open(r.path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	size, err := fileSize(f)
	if err != nil {
		return nil, err
	}
	// Antigravity fills in what it wrote before, so its files are read as a whole.
	if whole := r.Agent() == core.AgentAgy; r.path != t.path || size < t.end || whole && size != t.end {
		t.path, t.end, t.list = r.path, 0, nil
	}
	if size == t.end {
		return slices.Clone(t.list), nil
	}
	if _, err := f.Seek(t.end, io.SeekStart); err != nil {
		return nil, err
	}

	const batch = 4 * mb
	var kept []byte // the lines to parse
	parse := func() {
		t.list = AddTurns(t.list, r.parser.ParseLines(kept, &ParseState{Path: r.path, Sidechain: r.sidechain}))
		kept = kept[:0]
	}
	in := bufio.NewReaderSize(f, mb)
	for start := 0; ; {
		// A line longer than the buffer comes in parts.
		part, err := in.ReadSlice('\n')
		kept = append(kept, part...)
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if err != nil {
			kept = kept[:start] // the last line is still being written
			parse()
			if errors.Is(err, io.EOF) {
				err = nil
			}
			return slices.Clone(t.list), err
		}
		line := kept[start:]
		t.end += int64(len(line))
		if !mayHoldTurn(r.Agent(), line) {
			kept = kept[:start]
		} else if len(kept) > batch && r.Agent() != core.AgentAgy {
			parse()
		}
		start = len(kept)
	}
}

// mayHoldTurn reports whether a line can hold a message or a reply. Most of a
// transcript is what tools gave back, which is not worth decoding for this: the
// marks looked for are the JSON of the line itself, since a quote inside a string
// is written \".
func mayHoldTurn(agent core.AgentKind, line []byte) bool {
	has := func(mark string) bool { return bytes.Contains(line, []byte(mark)) }
	switch agent {
	case core.AgentClaude:
		if has(`"type":"tool_result"`) || has(`"type":"assistant"`) {
			return has(`"type":"text"`)
		}
		return has(`"user"`) || has(`"assistant"`) || has(`"queued_command"`)
	case core.AgentCodex:
		return has(`"role"`)
	case core.AgentPi, core.AgentOmp:
		return has(`"user"`) || has(`"assistant"`)
	}
	return true
}
