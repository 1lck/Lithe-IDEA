package logwindow

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/logstore"
)

// errorsOnly is what Core answers for the records fillRecords loads when only ERROR is shown:
// every channel keeps its total and matches only its errors, one channel none at all.
func errorsOnly(m *Model) {
	channels := map[string]core.LogChannelCount{}
	var records []core.LogRecord
	for channel, count := range m.channels {
		count.Matched = 0
		channels[channel] = count
	}
	for _, record := range m.records {
		if record.Level == core.LevelError {
			records = append(records, record)
			count := channels[record.Channel]
			count.Matched++
			channels[record.Channel] = count
		}
	}
	m.applyCollection(logstore.Query{}, logstore.Collection{
		Directory: "/tmp/logs", CurrentSessionPath: "sessions/2026-11-08",
		Result: core.LogQueryResult{Records: records, Channels: channels, FoldMinimumRun: 3},
	})
}

// The channel list counts what passes the filters, not every record the channel holds: with
// only ERROR shown, a channel without errors shows 0 and the all-channels row adds up the
// matches.
func TestSidebarCountsFollowTheFilters(t *testing.T) {
	channels := map[string]core.LogChannelCount{
		"app":     {Total: 588, Matched: 9, Error: 9},
		"vcs/git": {Total: 234, Matched: 0},
		"core":    {Total: 3504, Matched: 3, Error: 3},
	}
	want := map[string]int{"": 12, "app": 9, "vcs/git": 0, "core": 3}
	for _, row := range sidebarChannelRows(channels) {
		if row.heading != "" {
			continue
		}
		if row.count != want[row.id] {
			t.Errorf("row %q counts %d, want %d", row.id, row.count, want[row.id])
		}
		delete(want, row.id)
	}
	if len(want) != 0 {
		t.Fatalf("the list has no rows for %v", want)
	}
}

// The all-channels row of the painted list follows a filtered query the same way.
func TestSidebarAllChannelsRowShowsTheMatchesAfterFiltering(t *testing.T) {
	fixture, _, driver := bigFixture(t, 40)
	errorsOnly(fixture.model)
	settleWindow(t, driver)
	errors := 0
	for _, record := range fixture.model.records {
		if record.Level == core.LevelError {
			errors++
		}
	}
	rows := sidebarChannelRows(fixture.model.channels)
	if rows[0].count != errors || errors == 0 {
		t.Fatalf("all channels counts %d, want the %d errors", rows[0].count, errors)
	}
	if fixture.model.totalCount != 40 {
		t.Fatalf("the status bar total is %d, want every one of the 40 records", fixture.model.totalCount)
	}
}
