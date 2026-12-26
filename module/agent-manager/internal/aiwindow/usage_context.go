package aiwindow

import "github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"

// contextCurve is how full the context of the session the Requests tab is narrowed to was, request
// by request: the requests of its main thread, oldest first, each with the prompt it sent. A
// subagent's requests fill a context of their own, so they are left out of the main one's curve.
type contextCurve struct {
	points []contextPoint
	// peak is the point whose prompt was the largest, the first of equals; meaningless without points.
	peak int
	// latest says the session has more requests than one read lists, so the curve shows its latest.
	latest bool
}

// contextPoint is one request on the curve: when it started, the tokens of its prompt and, when Core
// knows the model's context window, the window and the share of it the prompt took.
type contextPoint struct {
	at     int64
	tokens uint64
	window uint64
	share  float64
}

// buildContextCurve draws the curve from the latest requests of a session, which Core lists most
// recent first. A request that reports no input has no context to draw.
func buildContextCurve(list agents.CallList) contextCurve {
	var curve contextCurve
	for i := len(list.Calls) - 1; i >= 0; i-- {
		row := list.Calls[i]
		if row.Call.ThreadID != "" || row.Context == nil {
			continue
		}
		point := contextPoint{at: row.Call.StartedAtMs, tokens: row.Context.Tokens}
		if row.Context.Window != nil && row.Context.Share != nil {
			point.window, point.share = *row.Context.Window, *row.Context.Share
		}
		if len(curve.points) > 0 && point.tokens > curve.points[curve.peak].tokens {
			curve.peak = len(curve.points)
		}
		curve.points = append(curve.points, point)
	}
	curve.latest = list.Total > uint64(len(list.Calls))
	return curve
}

// drawn says the curve has enough points to be a line.
func (c contextCurve) drawn() bool { return len(c.points) >= 2 }

// top is the top of the curve's scale and whether it is a window: the largest window a request
// knows, so the scale shows how much room was left, or the peak when it went past every window or
// none is known.
func (c contextCurve) top() (uint64, bool) {
	var window uint64
	for _, point := range c.points {
		window = max(window, point.window)
	}
	var peak uint64
	if len(c.points) > 0 {
		peak = c.points[c.peak].tokens
	}
	if window == 0 || peak > window {
		return peak, false
	}
	return window, true
}
