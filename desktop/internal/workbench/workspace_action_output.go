package workbench

import (
	"context"
	"maps"
	"strings"
	"unicode/utf8"
)

type workspaceOutputQuery struct {
	OperationID string
	Cursor      string
	Contains    string
	Level       string
	TailLines   *int
}

// Only immutable string headers leave the window thread. No console text is
// joined, hashed or filtered while the window owns the buffer.
type workspaceConsole struct {
	status map[string]any
	lines  []string
	first  int
	length int
}

func (a *App) workspaceOperationOutput(ctx context.Context, conn *workspaceAccess, query workspaceOutputQuery) any {
	answer := a.onWorkspaceProject(ctx, conn, func(p *project) any {
		op, failure := p.workspaceOperationByID(query.OperationID)
		if failure != nil {
			return failure
		}
		snapshot := workspaceConsole{status: op.snapshot(), lines: []string{}}
		if buffer := op.output; buffer != nil {
			end := buffer.sequence
			if op.endSequence >= 0 {
				end = min(end, op.endSequence)
			}
			snapshot.first = buffer.start
			snapshot.lines = make([]string, max(0, end-buffer.start))
			for i := range snapshot.lines {
				line := buffer.lines.At(i).text
				snapshot.lines[i] = line
				snapshot.length += len(line) + 1
			}
		}
		return snapshot
	})
	snapshot, ok := answer.(workspaceConsole)
	if !ok {
		return answer
	}
	if query.Level != "" || query.Contains != "" || query.TailLines != nil {
		return a.workspaceFilteredOutput(ctx, query, snapshot)
	}
	var window struct {
		Offset, Size int
		Reset        bool
	}
	request := map[string]any{"operation": "workspaceOutputWindow", "operationID": query.OperationID, "first": snapshot.first, "length": snapshot.length, "cursor": query.Cursor}
	if err := a.kernel.PluginWorkflow(ctx, request, &window); err != nil {
		return a.workspaceProjectionFailure(ctx, err)
	}
	page := map[string]any{"operation": "workspaceOutputPage", "operationID": query.OperationID, "first": snapshot.first, "length": snapshot.length, "offset": window.Offset, "text": snapshot.window(window.Offset, window.Size)}
	var result map[string]any
	if err := a.kernel.PluginWorkflow(ctx, page, &result); err != nil {
		return a.workspaceProjectionFailure(ctx, err)
	}
	maps.Copy(snapshot.status, result)
	snapshot.status["reset"] = window.Reset
	return snapshot.status
}

// Copy the requested transport window, dropping an incomplete final rune
// from Core's lookahead so the JSON encoder cannot replace its bytes.
func (s workspaceConsole) window(offset, size int) string {
	var out strings.Builder
	out.Grow(size)
	for _, line := range s.lines {
		if offset > len(line) {
			offset -= len(line) + 1
			continue
		}
		line = line[offset:]
		offset = 0
		n := size - out.Len()
		if n <= len(line) {
			for n > 0 && n < len(line) && !utf8.RuneStart(line[n]) {
				n--
			}
			out.WriteString(line[:n])
			break
		}
		out.WriteString(line)
		out.WriteByte('\n')
	}
	return out.String()
}

// Supply complete lines in reverse batches so the first full result can stop
// the scan. An unusually long line travels alone within the console's bound.
func (a *App) workspaceFilteredOutput(ctx context.Context, query workspaceOutputQuery, snapshot workspaceConsole) any {
	const batchBytes = 128 << 10
	var result struct {
		Output    string
		Truncated bool
	}
	for end := len(snapshot.lines); ; {
		start, size := end, 0
		for start > 0 {
			n := len(snapshot.lines[start-1]) + 1
			if start != end && size+n > batchBytes {
				break
			}
			start--
			size += n
		}
		request := map[string]any{"operation": "workspaceOutputFilter", "lines": snapshot.lines[start:end], "tailLines": query.TailLines, "newer": result.Output, "evicted": start == 0 && snapshot.first > 0}
		if query.Level != "" {
			request["level"] = query.Level
		}
		if query.Contains != "" {
			request["contains"] = query.Contains
		}
		if err := a.kernel.PluginWorkflow(ctx, request, &result); err != nil {
			return a.workspaceProjectionFailure(ctx, err)
		}
		if start == 0 || result.Truncated {
			break
		}
		end = start
	}
	snapshot.status["output"] = result.Output
	snapshot.status["truncated"] = result.Truncated
	return snapshot.status
}
