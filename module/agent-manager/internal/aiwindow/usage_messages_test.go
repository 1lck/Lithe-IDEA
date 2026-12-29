package aiwindow

import (
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// The Overview's snapshot and the calendar ask Core for the messages only while the filter narrows
// by agent alone: no filter of requests applies to a message, so beside requests narrowed by model
// its count would mislead.
func TestUsageCountsMessagesOnlyWhileTheFilterNarrowsByAgent(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	settle(t, m)
	o := &m.usage.overview
	if read := source.overviewReads()[len(source.overviewReads())-1]; !read.Messages {
		t.Fatalf("overview read = %+v, want messages", read)
	}
	// The synthetic sessions hold two messages a request.
	if !o.messagesOK || o.messages != 2*o.calls || o.calls == 0 {
		t.Fatalf("messages = %d (ok %v) over %d requests", o.messages, o.messagesOK, o.calls)
	}
	heat := &m.usage.heat
	if read := source.heatQueries[len(source.heatQueries)-1]; !read.Messages || !heat.messages {
		t.Fatalf("calendar read = %+v (messages %v)", read, heat.messages)
	}
	var days uint64
	for _, day := range heat.days {
		days += day.messages
	}
	if days == 0 {
		t.Fatal("no day of the calendar has messages")
	}

	m.setFilter(usageFilter{agents: []string{alphaKey}})
	settle(t, m)
	if !o.messagesOK || o.messages != 2*o.calls {
		t.Fatalf("by agent: messages = %d (ok %v) over %d requests", o.messages, o.messagesOK, o.calls)
	}

	for _, filter := range []usageFilter{
		{models: []string{"test-model-small"}},
		{providers: []string{"test-provider"}},
		{outcome: outcomeFailed},
		{cwd: testHome + "/work/atlas"},
		{search: "atlas"},
	} {
		m.setFilter(filter)
		settle(t, m)
		if read := source.overviewReads()[len(source.overviewReads())-1]; read.Messages || o.messagesOK {
			t.Fatalf("filter %+v: overview asked for messages %v, shows them %v", filter, read.Messages, o.messagesOK)
		}
		if read := source.heatQueries[len(source.heatQueries)-1]; read.Messages || heat.messages {
			t.Fatalf("filter %+v: the calendar asked for messages", filter)
		}
	}
}

// The requests card shows the messages line with the counts and it goes with them; a day's tooltip
// adds its messages.
func TestOverviewShowsTheMessagesLineAndTheDaysMessages(t *testing.T) {
	w, driver, _ := paintedWindow(t, PageUsage)
	paint(t, driver)
	lang := i18n.English
	o := &w.model.usage.overview
	line := i18n.SharedFormat(lang, "desktop.aiWindow.usage.cardMessagesLine", map[string]string{"count": count(o.messages)})
	if !paintsText(driver, line) {
		t.Fatalf("no line of the %d messages", o.messages)
	}

	cell := heatCell{key: "2026-11-28", day: heatDay{calls: 3, messages: 6}}
	cell.day.tokens.input = 1200
	tip := w.heatTip(cell, true, false)
	if !strings.HasSuffix(tip, " · "+i18n.SharedFormat(lang, "desktop.aiWindow.usage.messagesCount", map[string]string{"count": "6"})) {
		t.Fatalf("tip = %q, want the day's messages", tip)
	}
	if one := w.heatTip(heatCell{key: "2026-11-28", day: heatDay{messages: 1}}, true, false); !strings.HasSuffix(one, i18n.Shared(lang, "desktop.aiWindow.usage.messagesOne")) {
		t.Fatalf("tip of a day with one message and no requests = %q", one)
	}
	if plain := w.heatTip(cell, false, false); strings.Contains(plain, "messages") {
		t.Fatalf("tip without counted messages = %q", plain)
	}

	w.model.setFilter(usageFilter{models: []string{"test-model-small"}})
	settle(t, w.model)
	paint(t, driver)
	if paintsText(driver, line) {
		t.Fatal("the messages line stays under a filter of requests")
	}
}

// The totals fit five equal cards in a row and wrap only when a card would be narrower than the
// least width.
func TestStatCardColumnsFitFiveAndWrapWhenNarrow(t *testing.T) {
	for room, want := range map[float32]int{
		1200: 5, 923: 5, 832: 5, 831: 4, 643: 3, 500: 3, 400: 2, 160: 1, 100: 1,
	} {
		if got := statCardColumnsFor(room); got != want {
			t.Errorf("statCardColumnsFor(%v) = %d, want %d", room, got, want)
		}
	}
}
