package records

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/sessions"
)

const (
	// firstWindow is how much of a file a page reads first. It grows only for a longer line.
	firstWindow = 256 << 10
	// maxPage is the size of the messages of a page.
	maxPage = 768 << 10
)

type readRequest struct {
	Agent, Path string
	Range       sessions.ByteRange
}

// located is a session file of an agent Lithe may read.
type located struct {
	*place
	known *agent
	from  *rooted
	path  string
}

func (r *Records) locate(key, path string) (located, error) {
	at, err := r.at()
	if err != nil {
		return located{}, err
	}
	known, err := r.readable(key)
	if err != nil {
		return located{}, err
	}
	from := at.sourceOf(at.sources(known), path)
	if from == nil {
		return located{}, outsideSources()
	}
	return located{at, known, from, path}, nil
}

func (l located) bytes(ctx context.Context, start, end uint64) ([]byte, error) {
	return l.store.ReadRange(ctx, l.known.Key, l.path, sessions.ByteRange{Start: start, End: end})
}

// read is the messages in a range of a session file, up to its last whole line.
func (r *Records) read(ctx context.Context, request readRequest) (agents.ReadResult, error) {
	changed := agents.ReadResult{Changed: true, Messages: []agents.RecordedMessage{}}
	file, err := r.locate(request.Agent, request.Path)
	if err != nil {
		return agents.ReadResult{}, err
	}
	start, end := request.Range.Start, request.Range.End
	content, err := file.bytes(ctx, start, end)
	if err != nil {
		return agents.ReadResult{}, err
	}
	if content == nil {
		return changed, nil
	}
	if content[len(content)-1] != '\n' {
		// A plugin may record a line without its end, which is whole when the end follows.
		if next, err := file.bytes(ctx, end, end+1); err == nil && next != nil && next[0] != '\n' && next[0] != '\r' {
			content = content[:wholeLines(content)]
		}
	}
	answer := agents.ReadResult{Messages: []agents.RecordedMessage{}, End: start + uint64(len(content))}
	if len(content) == 0 {
		return answer, nil
	}
	if messages, err := r.messagesOf(ctx, file.known, file.from, file.path, content, false); err != nil {
		return agents.ReadResult{}, err
	} else if messages != nil {
		answer.Messages = messages
	}
	return answer, nil
}

// window is the whole lines next to cursor, before or after it, in the first size bytes of the file.
// It is false when the file is not the one generation names, and empty when the next line is longer
// than Lithe reads.
func (l located) window(ctx context.Context, generation int64, size, cursor uint64, before bool) (start uint64, content []byte, ok bool, err error) {
	for span := uint64(firstWindow); ; span = min(span*4, sessions.MaxReadBytes) {
		if current, known, err := l.store.Generation(ctx, l.known.Key, l.path); err != nil || !known || current != generation {
			return 0, nil, false, err
		}
		start, end := cursor, min(cursor+span, size)
		if before {
			start, end = cursor-min(cursor, span), cursor
		}
		content, err := l.bytes(ctx, start, end)
		if err != nil || content == nil {
			return 0, nil, false, err
		}
		whole := !before && end == size || before && start == 0
		if !whole {
			if before {
				// The first line may have begun earlier. When it did not, the page before has it.
				skip := bytes.IndexByte(content, '\n') + 1
				if skip == 0 {
					skip = len(content)
				}
				start, content = start+uint64(skip), content[skip:]
			} else {
				content = content[:wholeLines(content)]
			}
		}
		if len(content) != 0 || whole || span == sessions.MaxReadBytes {
			return start, content, true, nil
		}
	}
}

// lineBatches splits content into the lines one call of a plugin reads. A long line is alone.
func lineBatches(content []byte) [][]byte {
	var batches [][]byte
	start, end, lines := 0, 0, 0
	for line := range bytes.Lines(content) {
		if lines == batchLines || lines > 0 && end-start+len(line) > batchBytes {
			batches = append(batches, content[start:end])
			start, lines = end, 0
		}
		end, lines = end+len(line), lines+1
	}
	if end > start {
		batches = append(batches, content[start:end])
	}
	return batches
}

type pageRequest struct {
	Agent, Path string
	Size        uint64
	Generation  int64
	Cursor      uint64
	Direction   string
	// Projection is the view of Core that shows the page.
	Projection *struct {
		Session string
		Ticket  uint64
	}
}

func invalidPage() error {
	return agents.Refuse(coreapi.CodeInvalidRequest, "agentSessions.invalidPage", "The session page or direction is invalid.")
}

// page is the messages next to a cursor, as many as a page has room for.
func (r *Records) page(ctx context.Context, request pageRequest) (agents.RecordPage, error) {
	var none agents.RecordPage
	cursor, before := request.Cursor, request.Direction == "before"
	if request.Size == 0 || cursor > request.Size || !before && request.Direction != "after" {
		return none, invalidPage()
	}
	file, err := r.locate(request.Agent, request.Path)
	if err != nil {
		return none, err
	}
	empty := agents.RecordPage{Start: cursor, End: cursor, Messages: []agents.RecordedMessage{}}
	changed, tooLong := empty, empty
	changed.Changed, tooLong.TooLong = true, true

	if current, known, err := file.store.Generation(ctx, file.known.Key, file.path); err != nil || !known || current != request.Generation {
		return changed, err
	}
	// The last byte tells whether the file still has all of it, and the one before the cursor that no
	// line is cut in two.
	last, err := file.bytes(ctx, request.Size-1, request.Size)
	if err != nil || last == nil {
		return changed, err
	}
	if cursor > 0 && cursor < request.Size {
		if last, err = file.bytes(ctx, cursor-1, cursor); err != nil || last == nil {
			return changed, err
		}
		if last[0] != '\n' {
			return none, invalidPage()
		}
	}
	if before && cursor == 0 || !before && cursor == request.Size {
		return empty, nil
	}
	start, content, ok, err := file.window(ctx, request.Generation, request.Size, cursor, before)
	if err != nil || !ok {
		return changed, err
	}
	for len(content) != 0 {
		messages, taken, err := r.pageMessages(ctx, file, content, before)
		if err != nil {
			return none, err
		}
		if before {
			start += uint64(len(content) - len(taken))
		}
		content = taken
		page := agents.RecordPage{Start: start, End: start + uint64(len(content)), Messages: messages}
		if request.Projection == nil {
			return page, nil
		}
		var shown struct{ Restarted bool }
		err = r.core.Execute(ctx, "agents.projection", map[string]any{
			"op": "page", "session": request.Projection.Session, "ticket": request.Projection.Ticket,
			"messages": messages, "start": page.Start, "end": page.End, "before": before, "replace": false,
		}, &shown)
		if err == nil {
			return agents.RecordPage{Start: page.Start, End: page.End, Restarted: shown.Restarted}, nil
		}
		if detailsOf(err) != "agentSessions.invalidPage" || !strings.HasPrefix(request.Projection.Session, "history-") {
			return none, err
		}
		// The view has no room for so many messages: try the half next to the cursor.
		split := middleLine(content)
		if before {
			start, content = start+uint64(split), content[split:]
		} else {
			content = content[:split]
		}
		if split == 0 {
			break
		}
	}
	return tooLong, nil
}

// middleLine is the start of the line nearest to the middle, 0 for a single line.
func middleLine(content []byte) int {
	middle := len(content) / 2
	after := bytes.IndexByte(content[middle:len(content)-1], '\n') + 1
	earlier := bytes.LastIndexByte(content[:middle], '\n') + 1
	if after != 0 && (earlier == 0 || after <= middle-earlier) {
		return middle + after
	}
	return earlier
}

// pageMessages has the plugin read content from the side of the cursor on, a batch at a time, until the
// page is full. taken is the part of content the messages are from.
func (r *Records) pageMessages(ctx context.Context, file located, content []byte, before bool) (messages []agents.RecordedMessage, taken []byte, err error) {
	batches := lineBatches(content)
	if before {
		slices.Reverse(batches)
	}
	messages = []agents.RecordedMessage{}
	size, length := 0, 0
	for _, batch := range batches {
		read, err := r.messagesOf(ctx, file.known, file.from, file.path, batch, true)
		if err != nil {
			return nil, nil, err
		}
		encoded, err := json.Marshal(read)
		if err != nil {
			return nil, nil, err
		}
		if len(messages) > 0 && (size+len(encoded) > maxPage || len(messages)+len(read) > maxMessages) {
			break
		}
		size, length = size+len(encoded), length+len(batch)
		if before {
			messages = append(read, messages...)
		} else {
			messages = append(messages, read...)
		}
	}
	if before {
		return messages, content[len(content)-length:], nil
	}
	return messages, content[:length], nil
}
