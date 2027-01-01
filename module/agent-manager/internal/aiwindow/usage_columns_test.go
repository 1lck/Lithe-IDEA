package aiwindow

import (
	"reflect"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/app"
)

// fullRequests are requests that have a value in every optional column of the requests table.
func fullRequests() []agents.CallRow {
	first, duration := uint64(600), uint64(5000)
	hit := 0.8
	return []agents.CallRow{{
		Agent: alphaKey, PromptPreview: "Speed up the search index",
		Call: agents.CallRecord{
			Model: "served", RequestedModel: "asked", Provider: "p", Effort: "high",
			Tokens:       agents.CallTokens{Input: tokens(10), Output: tokens(5), CacheRead: tokens(20), CacheWrite5m: tokens(7)},
			FirstTokenMs: &first, DurationMs: &duration,
		},
		Cost:         &agents.CallCost{USD: 0.01},
		CacheHitRate: &hit,
		Speed:        &agents.CallSpeed{Kind: "measured", TokensPerSecond: 40},
	}}
}

// The columns of the requests table go, the least needed first, as the room for the table narrows, and
// a column no request has a value in is never there.
func TestRequestColumnsDropTheLeastNeededFirst(t *testing.T) {
	var all []requestColumn
	for column := colTime; column <= colStatus; column++ {
		all = append(all, column)
	}
	without := func(dropped ...requestColumn) []requestColumn {
		var kept []requestColumn
		for _, column := range all {
			drop := false
			for _, d := range dropped {
				drop = drop || d == column
			}
			if !drop {
				kept = append(kept, column)
			}
		}
		return kept
	}
	for _, test := range []struct {
		room float32
		want []requestColumn
	}{
		{2000, all},
		{1466, all},
		{1465, without(colProvider, colFirstToken)},
		{1297, without(colProvider, colFirstToken, colEffort)},
		{1237, without(colProvider, colFirstToken, colEffort, colHitRate)},
		{1169, without(colProvider, colFirstToken, colEffort, colHitRate, colDuration, colSpeed)},
		// Prompt drops before Requested, which stays visible beside Served and the billing columns.
		{1009, without(colProvider, colFirstToken, colEffort, colHitRate, colDuration, colSpeed, colPrompt)},
		{865, without(colProvider, colFirstToken, colEffort, colHitRate, colDuration, colSpeed, colPrompt, colRequested)},
		{749, without(colProvider, colFirstToken, colEffort, colHitRate, colDuration, colSpeed, colPrompt, colRequested, colCacheWrite, colCacheRead, colCost)},
		// What never goes stays however narrow the room is.
		{0, without(colProvider, colFirstToken, colEffort, colHitRate, colDuration, colSpeed, colPrompt, colRequested, colCacheWrite, colCacheRead, colCost)},
	} {
		if got := requestColumnsFor(fullRequests(), test.room); !reflect.DeepEqual(got, test.want) {
			t.Errorf("requestColumnsFor(room %v) = %v, want %v", test.room, got, test.want)
		}
	}

	// A column nothing has a value in is left out, and a narrow room does not bring it back.
	bare := []agents.CallRow{{Agent: alphaKey, Call: agents.CallRecord{Model: "served", Tokens: agents.CallTokens{Input: tokens(1), Output: tokens(1)}}}}
	want := []requestColumn{colTime, colAgent, colServed, colInput, colOutput, colStatus}
	for _, room := range []float32{2000, 600, 0} {
		if got := requestColumnsFor(bare, room); !reflect.DeepEqual(got, want) {
			t.Errorf("requestColumnsFor(bare rows, room %v) = %v, want %v", room, got, want)
		}
	}
}

// paintedColumns are the columns of the requests table the last frame has a heading for. A heading
// the cell is too narrow for is painted cut short with an ellipsis, and still names its column.
func paintedColumns(w *window, driver *app.Driver) []requestColumn {
	var columns []requestColumn
	for column := colTime; column <= colStatus; column++ {
		heading := strings.ToUpper(w.columnName(column))
		for _, text := range driver.Snapshot().Texts {
			cut, isCut := strings.CutSuffix(text.Value, "…")
			if text.Value == heading || (isCut && cut != "" && strings.HasPrefix(heading, cut)) {
				columns = append(columns, column)
				break
			}
		}
	}
	return columns
}

// The table of requests takes the width the page has: the sidebar as the user dragged it, or folded
// away, and not the width a window opens it with. A sidebar dragged wider takes columns away, and one
// folded away gives them back.
func TestRequestsTableColumnsFollowTheSidebar(t *testing.T) {
	w, driver, _ := paintedWindow(t, PageUsage)
	w.model.showUsageTab(usageRequests)
	settle(t, w.model)
	paint(t, driver)
	paint(t, driver)

	// A window of 1180 opens its sidebar 212 wide: the page has 921 for the table, which keeps the
	// prompt and all billing columns (uncached input, cache write, cache read, output, cost).
	opens := []requestColumn{colTime, colAgent, colPrompt, colServed, colInput, colCacheWrite, colCacheRead, colOutput, colCost, colStatus}
	if got := paintedColumns(w, driver); !reflect.DeepEqual(got, opens) {
		t.Fatalf("with the sidebar as it opens the table shows %v, want %v", got, opens)
	}

	// Dragged wider the page has 821: the prompt goes while cache write, cache read and cost stay.
	dragDivider(t, driver, 100)
	if w.side.split.Pos <= sidebarWidth {
		t.Fatalf("the divider did not widen the sidebar: %v", w.side.split.Pos)
	}
	paint(t, driver)
	wider := []requestColumn{colTime, colAgent, colServed, colInput, colCacheWrite, colCacheRead, colOutput, colCost, colStatus}
	if got := paintedColumns(w, driver); !reflect.DeepEqual(got, wider) {
		t.Fatalf("with the sidebar dragged to %v the table shows %v, want %v", w.side.split.Pos, got, wider)
	}

	// Folded away the page has 1134: the prompt comes back with hit rate, duration and speed.
	barButton := mustHit(t, driver, hideLabel())
	if err := driver.Click(barButton.Bounds.X+barButton.Bounds.Width/2, barButton.Bounds.Y+barButton.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	paint(t, driver)
	if !w.side.hidden {
		t.Fatal("the button did not fold the sidebar away")
	}
	folded := []requestColumn{colTime, colAgent, colPrompt, colServed, colInput, colCacheWrite, colCacheRead, colOutput, colHitRate, colCost, colDuration, colSpeed, colStatus}
	if got := paintedColumns(w, driver); !reflect.DeepEqual(got, folded) {
		t.Fatalf("with the sidebar folded away the table shows %v, want %v", got, folded)
	}

	// The billing columns are wide enough for their English headings, which are the longest.
	if w.lang.Code() != "en" {
		t.Fatalf("the window paints in %q, want English", w.lang.Code())
	}
	for _, column := range []requestColumn{colInput, colCacheWrite, colCacheRead} {
		heading := strings.ToUpper(w.columnName(column))
		whole := false
		for _, text := range driver.Snapshot().Texts {
			whole = whole || text.Value == heading
		}
		if !whole {
			t.Errorf("the heading %q is cut short", heading)
		}
	}
}

// The width of the page's content is the window less the sidebar it has, nothing when the sidebar is
// folded away, and no more than the widest the design allows.
func TestPageWidthIsTheWindowLessTheSidebarItHas(t *testing.T) {
	for _, test := range []struct {
		hidden bool
		side   float32
		want   float32
	}{
		{false, sidebarWidth, windowWidth - (sidebarWidth + 1) - 44},
		{false, sidebarMaxWidth, windowWidth - (sidebarMaxWidth + 1) - 44},
		{false, sidebarMinWidth, windowWidth - (sidebarMinWidth + 1) - 44},
		// The width the sidebar had is not the page's once it is folded away.
		{true, sidebarWidth, windowWidth - 44},
		{true, sidebarMaxWidth, windowWidth - 44},
	} {
		if got := pageWidthOf(windowWidth, test.side, test.hidden); got != test.want {
			t.Errorf("pageWidthOf(%v, hidden %v) = %v, want %v", test.side, test.hidden, got, test.want)
		}
	}
	// A very wide window stops at the design's widest.
	if got := pageWidthOf(4000, sidebarWidth, false); got != contentMaxWidth {
		t.Errorf("a window of 4000 has %v for its page, want %v", got, float32(contentMaxWidth))
	}
}
