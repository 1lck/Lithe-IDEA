package aiwindow

import (
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// contextRow is a request of the main thread, or of a subagent's thread, that sent a prompt of
// tokens; window is the model's, zero when Core knows none.
func contextRow(at int64, thread string, tokens, window uint64) agents.CallRow {
	row := agents.CallRow{Call: agents.CallRecord{StartedAtMs: at, ThreadID: thread}, Context: &agents.CallContext{Tokens: tokens}}
	if window > 0 {
		share := float64(tokens) / float64(window)
		row.Context.Window, row.Context.Share = &window, &share
	}
	return row
}

// The curve runs over the main thread's requests oldest first; a subagent's request and one that
// reports no input are left out, and the peak is the largest prompt.
func TestContextCurveFollowsTheMainThreadOldestFirst(t *testing.T) {
	noInput := agents.CallRow{Call: agents.CallRecord{StartedAtMs: 5}}
	list := agents.CallList{Total: 6, Calls: []agents.CallRow{
		contextRow(6, "", 30_000, 200_000),
		noInput,
		contextRow(4, "sub-1", 190_000, 200_000),
		contextRow(3, "", 150_000, 200_000),
		contextRow(2, "", 90_000, 200_000),
		contextRow(1, "", 20_000, 200_000),
	}}
	curve := buildContextCurve(list)
	var got []uint64
	for _, point := range curve.points {
		got = append(got, point.tokens)
	}
	if !slices.Equal(got, []uint64{20_000, 90_000, 150_000, 30_000}) || curve.peak != 2 || curve.latest {
		t.Fatalf("curve = %v, peak %d, latest %v", got, curve.peak, curve.latest)
	}
	if top, window := curve.top(); top != 200_000 || !window {
		t.Fatalf("top = %d (window %v), want the window", top, window)
	}
	// A session with more requests than one read lists shows its latest.
	list.Total = 900
	if !buildContextCurve(list).latest {
		t.Fatal("a longer session is not marked as showing its latest requests")
	}
}

// Without a window, or past it, the scale reaches the peak.
func TestContextCurveScaleReachesThePeakWithoutAWindow(t *testing.T) {
	unknown := buildContextCurve(agents.CallList{Total: 2, Calls: []agents.CallRow{contextRow(2, "", 70_000, 0), contextRow(1, "", 10_000, 0)}})
	if top, window := unknown.top(); top != 70_000 || window {
		t.Fatalf("top without a window = %d (window %v)", top, window)
	}
	past := buildContextCurve(agents.CallList{Total: 2, Calls: []agents.CallRow{contextRow(2, "", 140_000, 128_000), contextRow(1, "", 10_000, 128_000)}})
	if top, window := past.top(); top != 140_000 || window {
		t.Fatalf("top past the window = %d (window %v)", top, window)
	}
	if one := buildContextCurve(agents.CallList{Total: 1, Calls: []agents.CallRow{contextRow(1, "", 10_000, 0)}}); one.drawn() {
		t.Fatal("one request is drawn as a curve")
	}
}

// Narrowing the Requests tab to a session reads that session's latest requests, whatever the
// period and the filters, and draws its curve; another session's curve is dropped at once, and the
// tab of every request reads no session.
func TestRequestsOfASessionReadItsContextCurve(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	m.showUsageTab(usageRequests)
	settle(t, m)
	before := len(source.callsQueries)
	if len(m.usage.requests.curve.points) != 0 {
		t.Fatal("the tab of every request has a curve")
	}

	m.showRequests(false, &sessionFilter{agent: alphaKey, id: "a-1"})
	settle(t, m)
	queries := source.callsQueries[before:]
	if len(queries) != 2 {
		t.Fatalf("%d reads of requests, want the page and the session", len(queries))
	}
	whole := queries[1]
	if whole.SessionID != "a-1" || !slices.Equal(whole.Agents, []string{alphaKey}) || whole.SinceMs != 0 || whole.UntilMs != 0 ||
		whole.Limit != agents.MaxCallsPage || whole.Offset != 0 || whole.Previews {
		t.Fatalf("session read = %+v", whole)
	}
	curve := m.usage.requests.curve
	if !curve.drawn() || curve.points[0].at > curve.points[len(curve.points)-1].at {
		t.Fatalf("curve = %+v", curve)
	}
	if peak := curve.points[curve.peak]; peak.window != 200_000 || peak.share <= 0 {
		t.Fatalf("peak = %+v, want the large model's window", peak)
	}

	m.showRequests(false, &sessionFilter{agent: betaKey, id: "b-1"})
	if len(m.usage.requests.curve.points) != 0 {
		t.Fatal("the curve of the session before stays while the next is read")
	}
	settle(t, m)
	if peak := m.usage.requests.curve; !peak.drawn() || peak.points[peak.peak].window != 0 {
		t.Fatalf("curve of a model without a window = %+v", peak)
	}
}

// The tab narrowed to a session shows the curve with its peak and share, and a request's detail says
// how full its context was.
func TestSessionRequestsShowTheContextCurveAndTheDetailItsFill(t *testing.T) {
	w, driver, _ := paintedWindow(t, PageUsage)
	w.model.showUsageTab(usageRequests)
	settle(t, w.model)
	w.model.showRequests(false, &sessionFilter{agent: alphaKey, id: "a-1"})
	settle(t, w.model)
	paint(t, driver)
	paint(t, driver)
	lang := i18n.English
	curve := w.model.usage.requests.curve
	peak := curve.points[curve.peak]
	summary := i18n.SharedFormat(lang, "desktop.aiWindow.usage.contextPeakShare", map[string]string{
		"tokens": compact(peak.tokens), "share": percent(peak.share), "window": compact(peak.window),
	})
	if countTexts(driver, i18n.Shared(lang, "desktop.aiWindow.usage.contextTitle")) != 1 || !paintsText(driver, summary) {
		t.Fatalf("no context curve with %q", summary)
	}

	row := w.model.usage.requests.list.Calls[0]
	w.model.usage.requests.detail = &row
	paint(t, driver)
	fill := i18n.SharedFormat(lang, "desktop.aiWindow.usage.contextOfWindow", map[string]string{
		"tokens": count(row.Context.Tokens), "window": count(*row.Context.Window), "share": percent(*row.Context.Share),
	})
	if !paintsText(driver, fill) {
		t.Fatalf("the detail does not say %q", fill)
	}
}
