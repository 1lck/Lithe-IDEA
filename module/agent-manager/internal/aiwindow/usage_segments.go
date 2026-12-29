package aiwindow

import (
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// usageCalendar sends offset changes, rather than one request per run of local days.
// Include the adjacent days so Core can find both midnights of a partial range.
func usageCalendar(from, until int64, now time.Time) *agents.UsageCalendar {
	start := time.UnixMilli(from).In(now.Location()).AddDate(0, 0, -1)
	if from == 0 {
		// All time has no lower bound. ZoneBounds jumps directly from the
		// initial offset to the first transition known by the platform.
		start = time.Time{}.In(now.Location())
	}
	end := now
	if until != 0 {
		end = time.UnixMilli(until).In(now.Location())
	}
	end = end.AddDate(0, 0, 1)
	previous := utcOffset(start)
	calendar := &agents.UsageCalendar{TodayMs: localDayStart(civilDate(now), now.Location()).UnixMilli(), InitialOffset: previous}
	for at := start; at.Before(end); {
		_, next := at.ZoneBounds()
		if next.IsZero() || next.After(end) {
			break
		}
		// A generated zone rule can end at the last midnight of a leap year.
		if !next.After(at) {
			next = at.AddDate(0, 0, 1)
		}
		offset := utcOffset(next)
		if offset != previous {
			calendar.Offsets = append(calendar.Offsets, agents.CalendarOffset{AtMs: next.UnixMilli(), Seconds: offset})
			previous = offset
		}
		at = next
	}
	return calendar
}
