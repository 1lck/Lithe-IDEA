package aiwindow

import (
	"context"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
)

// Core counts calendar days with one UTC offset for a whole read: a day is the 24 hours that start
// at the offset's midnight. The clock of a place with daylight saving has more than one offset in
// a year, so one read of a period that holds a clock change, or of a past range in the other half
// of the year, would cut its days an hour off the days of the calendar: the first day of a period
// would be split between two of Core's days, and a request just after midnight would count for the
// day before. The chart reads such a period in pieces instead: each piece is whole local days over
// which the clock keeps its offset, starts and ends at a local midnight, and is read with the
// offset the clock had on its days.

// daySegment is a run of whole local days with one UTC offset, read as one piece.
type daySegment struct {
	// since and until bound the piece in Unix milliseconds: local midnights, until being 0 for the
	// piece that reaches now.
	since, until int64
	// offset is the offset from UTC at the midnight the piece starts at, in seconds.
	offset int
	// first and last are the dates of its first and last day; either is "" for a piece that has
	// no known bound on that side.
	first, last string
}

// daySegments are the pieces the days from the local midnight from to the local midnight until
// (0 for today) are read in, oldest first. Days are put in a piece by the offset the clock has at
// their midnight, so a day that is 23 or 25 hours long is the last day of the piece before the
// change.
func daySegments(from, until int64, now time.Time) []daySegment {
	location := now.Location()
	day := midnightOf(time.UnixMilli(from), location)
	last := midnightOf(now, location)
	if until > 0 {
		if end := midnightOf(time.UnixMilli(until-1), location); end.Before(last) {
			last = end
		}
	}
	var out []daySegment
	for ; !day.After(last); day = day.AddDate(0, 0, 1) {
		_, offset := day.Zone()
		date := day.Format("2006-01-02")
		if n := len(out); n > 0 && out[n-1].offset == offset {
			out[n-1].last = date
			continue
		}
		out = append(out, daySegment{since: day.UnixMilli(), offset: offset, first: date, last: date})
	}
	for i := 0; i+1 < len(out); i++ {
		out[i].until = out[i+1].since
	}
	if n := len(out); n > 0 {
		out[n-1].until = until
	}
	return out
}

// foldDays puts the day rows of one piece on its own days. The piece's offset is the one of its
// first midnight, so on a 25-hour day the last hour counts for the next date; that hour belongs to
// the day the piece ends with, and so does anything else outside the piece's dates. Rows of one
// date and group are added, since the fold can leave two of them.
func foldDays(rows []agents.Summary, seg daySegment) []agents.Summary {
	out := make([]agents.Summary, 0, len(rows))
	at := make(map[string]int, len(rows))
	for _, row := range rows {
		if seg.first != "" && row.Key.Date < seg.first {
			row.Key.Date = seg.first
		}
		if seg.last != "" && row.Key.Date > seg.last {
			row.Key.Date = seg.last
		}
		id := row.Key.Date
		if row.Split != nil {
			id += "\x00" + groupID(*row.Split)
		}
		i, folded := at[id]
		if !folded {
			at[id] = len(out)
			out = append(out, row)
			continue
		}
		out[i] = detached(out[i])
		addSummary(&out[i], row)
		// A rate over the requests that report cache counts does not add up.
		out[i].CacheHitRate = nil
	}
	return out
}

// detached is s with its own copy of everything addSummary changes in place.
func detached(s agents.Summary) agents.Summary {
	if s.Cost != nil {
		cost := *s.Cost
		s.Cost = &cost
	}
	if s.Speed != nil {
		speed := *s.Speed
		s.Speed = &speed
	}
	if s.FirstToken != nil {
		first := *s.FirstToken
		s.FirstToken = &first
	}
	return s
}

// readDays reads the daily sums of the local days from the midnight since to the midnight until
// (0 for today), a piece at a time, and returns them by the local date of each day. query is the
// read without its bounds and offset. since is 0 for the beginning of the records, which begin at
// firstAt (0 when Core did not say): the days before the first record are not read.
func readDays(ctx context.Context, source Source, query agents.StatsQuery, since, until, firstAt int64, now time.Time) ([]agents.Summary, error) {
	// With no start at all, Core could not say where the records begin: the whole span is one piece,
	// counted with the offset of now.
	pieces := []daySegment{{until: until, offset: utcOffset(now)}}
	begin := since
	if begin == 0 {
		begin = firstAt
	}
	if begin > 0 {
		pieces = daySegments(begin, until, now)
	}
	var out []agents.Summary
	for _, piece := range pieces {
		query.SinceMs, query.UntilMs, query.UTCOffsetSeconds = piece.since, piece.until, piece.offset
		stats, err := source.Stats(ctx, query)
		if err != nil {
			return nil, err
		}
		out = append(out, foldDays(stats.Summaries, piece)...)
	}
	return out, nil
}
