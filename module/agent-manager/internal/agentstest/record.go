package agentstest

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// RecordCore answers agentSessions.page the way Core does for a session file made of lines of
// the given lengths: a page holds the whole lines within 256 KiB of its cursor, in the direction
// asked. Line i is Message(i), by default a prompt "line i" with a turn of its own.
// agentSessions.read answers a range of whole lines as the agent's replies.
type RecordCore struct {
	// Mu guards the fields while a window runs.
	Mu       sync.Mutex
	Lines    []uint64
	Changed  bool
	Sessions []agents.RecordedSession
	Pages    []map[string]any
	Message  func(int) agents.RecordedMessage
	// Text is the text of line i that agentSessions.read answers; nil answers "line i".
	Text func(int) string
	// Subagents answers agentSessions.subagents by session ID, SubagentsError fails it, and
	// SubagentReads are the sessions it was asked for.
	Subagents      map[string]agents.Subagents
	SubagentsError error
	SubagentReads  []string
}

// Size is the length of the session file.
func (f *RecordCore) Size() uint64 {
	var size uint64
	for _, length := range f.Lines {
		size += length
	}
	return size
}

func (f *RecordCore) Execute(ctx context.Context, command string, params, result any) error {
	if command == "agents.projection" {
		// This synthetic reader supplies its own normalized messages without configuring a plugin catalog.
		if req := params.(map[string]any); req["op"] == "open" {
			delete(req, "agent")
		}
		return core.NewClient().Execute(ctx, command, params, result)
	}
	f.Mu.Lock()
	defer f.Mu.Unlock()
	var answer any
	switch command {
	case "agentSessions.list":
		answer = map[string]any{"sessions": f.Sessions}
	case "agentSessions.page":
		query := params.(map[string]any)
		f.Pages = append(f.Pages, query)
		cursor, size := query["cursor"].(uint64), query["size"].(uint64)
		low, high := cursor, min(cursor+(256<<10), size)
		if query["direction"] == "before" {
			low, high = cursor-min(cursor, 256<<10), cursor
		}
		page := agents.RecordPage{Start: cursor, End: cursor, Changed: f.Changed}
		var at uint64
		for i, length := range f.Lines {
			end := at + length
			if at >= low && end <= high && !f.Changed {
				if len(page.Messages) == 0 {
					page.Start = at
				}
				page.End = end
				message := agents.RecordedMessage{ID: "m" + strconv.Itoa(i), Role: "user", Text: "line " + strconv.Itoa(i)}
				if f.Message != nil {
					message = f.Message(i)
				}
				page.Messages = append(page.Messages, message)
			}
			at = end
		}
		if target, ok := query["projection"].(map[string]any); ok && page.End > page.Start {
			client := agents.NewClient(core.NewClient())
			var err error
			page.Restarted, err = client.ProjectRecord(ctx, target["session"].(string), target["ticket"].(uint64), page, query["direction"] == "before", false)
			if err != nil {
				return err
			}
			page.Messages = nil
		}
		answer = page
	case "agentSessions.read":
		span := params.(map[string]any)["range"].(agents.ByteRange)
		if span.Start >= span.End || span.End > f.Size() || span.End-span.Start > 16<<20 {
			return fmt.Errorf("range outside what the cache read")
		}
		read := agents.ReadResult{End: span.Start, Messages: []agents.RecordedMessage{}}
		var at uint64
		for i, length := range f.Lines {
			if end := at + length; at >= span.Start && end <= span.End {
				text := "line " + strconv.Itoa(i)
				if f.Text != nil {
					text = f.Text(i)
				}
				read.Messages = append(read.Messages, agents.RecordedMessage{Role: "assistant", Text: text})
				read.End = end
			}
			at += length
		}
		answer = read
	case "agentSessions.subagents":
		session := params.(map[string]any)["sessionID"].(string)
		f.SubagentReads = append(f.SubagentReads, session)
		if f.SubagentsError != nil {
			return f.SubagentsError
		}
		answer = f.Subagents[session]
	default:
		answer = map[string]any{}
	}
	data, err := json.Marshal(answer)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, result)
}

// PageCount is how many pages were asked for.
func (f *RecordCore) PageCount() int {
	f.Mu.Lock()
	defer f.Mu.Unlock()
	return len(f.Pages)
}
