package workbench

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/plugindiag"
)

// A timed-out wait never retries a launch or changes the process. Only the
// completion signal is read outside the window thread.
func (a *App) workspaceWaitForCompletion(ctx context.Context, conn *workspaceAccess, op *workspaceOperation, milliseconds int) any {
	wait := time.NewTimer(time.Duration(milliseconds) * time.Millisecond)
	defer wait.Stop()
	select {
	case <-ctx.Done():
		return workspaceActionTimeout()
	case <-wait.C:
	case <-op.finished:
	}
	type completion struct {
		status      map[string]any
		diagnostics *plugindiag.Set
		failure     string
	}
	reply := a.onWorkspaceProject(ctx, conn, func(p *project) any {
		if _, failure := p.workspaceOperationByID(op.ID); failure != nil {
			return failure
		}
		result := p.workspaceOperationSnapshot(op, false)
		result["finished"] = op.terminal()
		if !op.terminal() {
			return result
		}
		return completion{result, op.diagnostics, op.failure}
	})
	done, ok := reply.(completion)
	if !ok {
		return reply
	}
	if done.diagnostics != nil {
		appendOperationErrors(done.status, done.diagnostics)
	}
	if done.status["state"] == "cancelled" {
		done.status["failureKind"] = "cancelled"
	} else if done.status["state"] == "failed" {
		count, _ := done.status["errorCount"].(int)
		if done.failure != "" {
			if count > 0 {
				done.status["failureKind"] = "diagnostics"
				done.status["message"] = done.failure
				return done.status
			}
			return workspaceActionFailure("LAUNCH_FAILED", done.failure)
		}
		done.status["failureKind"] = "execution"
		if count > 0 {
			done.status["failureKind"] = "diagnostics"
		}
	}
	return done.status
}

// Only structured diagnostics from the same operation are evidence. A failed
// run without a decoder cannot report an error count of zero.
func appendOperationErrors(result map[string]any, set *plugindiag.Set) {
	out := workspaceQueryResult{Items: []workspaceQueryItem{}}
	count := 0
	for _, d := range set.All() {
		if d.Severity != plugindiag.SeverityError {
			continue
		}
		count++
		if count <= 5 {
			out.addDiagnostics(d.DisplayPath, []plugindiag.Diagnostic{d}, 5)
		}
	}
	result["errorCount"] = count
	projected := projectedWorkspaceQuery(workspaceDiagnostics, out, workspaceQuery{Severity: int(plugindiag.SeverityError), Limit: 5})
	result["diagnostics"] = projected["diagnostics"]
	result["truncated"] = projected["truncated"] == true || count > len(out.Items)
}

type workspaceOutputQuery struct {
	OperationID string `json:"operationID"`
	Cursor      string `json:"cursor"`
	TailLines   int    `json:"tailLines"`
	Contains    string `json:"contains"`
	Level       string `json:"level"`
}

// Only immutable line strings leave the window. For an unfiltered tail, copy
// just the requested suffix. Never include a later run's output.
func (a *App) workspaceFilteredOutput(ctx context.Context, conn *workspaceAccess, q workspaceOutputQuery) any {
	type view struct {
		status  map[string]any
		lines   []string
		omitted bool
	}
	reply := a.onWorkspaceProject(ctx, conn, func(p *project) any {
		op, failure := p.workspaceOperationByID(q.OperationID)
		if failure != nil {
			return failure
		}
		v := view{status: p.workspaceOperationSnapshot(op, false)}
		if b := op.output; b != nil {
			end := b.sequence
			if op.endSequence >= 0 {
				end = min(end, op.endSequence)
			}
			start := b.start
			if q.TailLines > 0 && q.Level == "" && q.Contains == "" {
				start = max(start, end-q.TailLines)
			}
			v.omitted = start > 0
			for i := start; i < end; i++ {
				v.lines = append(v.lines, b.lines.At(i-b.start).text)
			}
		}
		return v
	})
	v, ok := reply.(view)
	if !ok {
		return reply
	}
	output, cut := q.filter(v.lines)
	v.status["output"] = output
	v.status["truncated"] = v.omitted || cut
	return v.status
}

// Severity is a text filter, never a compiler verdict. Select backwards to
// keep the end of the latest matching line even for a single oversized row.
func (q workspaceOutputQuery) filter(lines []string) (string, bool) {
	var selected []string
	needle := strings.ToLower(q.Contains)
	remaining := 32 * 1024
	truncated := false
	for i := len(lines) - 1; i >= 0; i-- {
		line := lines[i]
		if q.Level != "" || needle != "" {
			text := strings.ToLower(line)
			if !strings.Contains(text, needle) {
				continue
			}
			errLine := strings.Contains(text, "error") || strings.Contains(text, "错误")
			warnLine := strings.Contains(text, "warn") || strings.Contains(text, "警告")
			if (q.Level == "error" && !errLine) || (q.Level == "warning" && !warnLine) || (q.Level == "errorOrWarning" && !errLine && !warnLine) {
				continue
			}
		}
		if remaining <= 1 || q.TailLines > 0 && len(selected) == q.TailLines {
			truncated = true
			break
		}
		if len(line)+1 > remaining {
			start := len(line) + 1 - remaining
			for start < len(line) && !utf8.RuneStart(line[start]) {
				start++
			}
			line = line[start:]
			truncated = true
		}
		selected = append(selected, line)
		remaining -= len(line) + 1
		if truncated {
			break
		}
	}
	if len(selected) == 0 {
		return "", truncated
	}
	slices.Reverse(selected)
	return strings.Join(selected, "\n") + "\n", truncated
}
