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

// The Messages card shows with the counts and goes with them; a day's tooltip adds its messages.
func TestOverviewShowsTheMessagesCardAndTheDaysMessages(t *testing.T) {
	w, driver, _ := paintedWindow(t, PageUsage)
	paint(t, driver)
	lang := i18n.English
	title := strings.ToUpper(i18n.Shared(lang, "desktop.aiWindow.usage.messages"))
	o := &w.model.usage.overview
	if countTexts(driver, title) != 1 || !paintsText(driver, count(o.messages)) {
		t.Fatalf("no card of the %d messages", o.messages)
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
	if countTexts(driver, title) != 0 {
		t.Fatal("the Messages card stays under a filter of requests")
	}
}

// The cards spread evenly over as few rows of four as they need.
func TestStatColumnsSpreadTheCardsEvenly(t *testing.T) {
	for cards, want := range map[int]int{3: 4, 4: 4, 6: 3, 7: 4, 8: 4, 9: 3, 10: 4, 12: 4} {
		if got := statColumns(cards); got != want {
			t.Errorf("statColumns(%d) = %d, want %d", cards, got, want)
		}
	}
}
