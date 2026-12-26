package aiwindow

import (
	"context"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/gfx"
)

func TestUsageScaleTopIsTheTallestStackOrTheHighestPoint(t *testing.T) {
	nan := float32(math.NaN())
	values := [][]float32{
		{1, nan, 4, 0},
		{2, 3, nan, 0},
		{0.5, nan, 1, 0},
	}
	for name, test := range map[string]struct {
		values  [][]float32
		stacked bool
		want    float64
	}{
		"stacked bars add the series of a slot":  {values, true, 5},
		"lines take the highest point":           {values, false, 4},
		"a gap counts for nothing":               {[][]float32{{nan, nan}}, true, 0},
		"no series":                              {nil, true, 0},
		"series of different lengths":            {[][]float32{{1, 2, 3}, {4}}, true, 5},
		"a negative point never lowers the top":  {[][]float32{{-1, -2}}, false, 0},
		"one series is its own stack":            {[][]float32{{7, 2}}, true, 7},
		"the top of an empty slot list is zero":  {[][]float32{{}}, true, 0},
		"stacked and not agree for one series":   {[][]float32{{3, 9, 4}}, false, 9},
		"stacked slots are summed one at a time": {[][]float32{{1, 5}, {5, 1}}, true, 6},
	} {
		if got := scaleTop(test.values, test.stacked); math.Abs(got-test.want) > 1e-6 {
			t.Errorf("%s: scaleTop = %v, want %v", name, got, test.want)
		}
	}
}

func TestUsageCostScaleWritesEveryTickWithTheSameDecimals(t *testing.T) {
	for _, test := range []struct {
		top  float64
		want int
	}{
		{0, 2}, {-1, 2}, {0.158, 2}, {0.2, 2}, {0.1, 2}, {3.9, 2}, {19.99, 2}, {20, 0}, {143, 0},
		{0.099, 3}, {0.09, 3}, {0.0099, 4}, {1e-9, 6},
	} {
		if got := costDecimals(test.top); got != test.want {
			t.Errorf("costDecimals(%v) = %d, want %d", test.top, got, test.want)
		}
	}

	// A scale reaching 0.158 ticks every 0.05: the dollars of each tick are written alike.
	var v overviewView
	v.setFormats(nil, &overviewModel{}, metricCost, 0.158)
	var ticks []string
	for _, x := range []float32{0, 0.05, 0.1, 0.15, 0.2} {
		ticks = append(ticks, string(v.yFormat(nil, x)))
	}
	if want := []string{"$0.00", "$0.05", "$0.10", "$0.15", "$0.20"}; !equalNames(ticks, want) {
		t.Fatalf("ticks = %v, want %v", ticks, want)
	}
	// Whole dollars from 20 on, and a value under zero is written as zero.
	v.setFormats(nil, &overviewModel{}, metricCost, 143)
	if got := string(v.yFormat(nil, 40)) + string(v.yFormat(nil, -3)); got != "$40$0" {
		t.Fatalf("ticks = %q", got)
	}
}

func TestUsageSampleCountReadsInTheSingularForOne(t *testing.T) {
	for _, test := range []struct {
		lang i18n.Language
		n    uint64
		want string
	}{
		{i18n.English, 1, "1 sample"},
		{i18n.English, 2, "2 samples"},
		{i18n.English, 1200, "1,200 samples"},
		{i18n.Chinese, 1, "1 次采样"},
		{i18n.Chinese, 3, "3 次采样"},
	} {
		w := &window{lang: test.lang}
		if got := w.samples(test.n); got != test.want {
			t.Errorf("samples(%d) in %s = %q, want %q", test.n, test.lang.Code(), got, test.want)
		}
	}
}

func TestUsageCacheHitRateIsCoresAndNeverTheShareOfAllPromptTokens(t *testing.T) {
	w := &window{lang: i18n.English}
	// Half of the requests report no cache counts: their 800 prompt tokens are not misses. Core's rate
	// is over the requests that report: 90 of 100 tokens.
	rate := 0.9
	o := &overviewModel{}
	o.total = agents.Summary{CacheHitRate: &rate}
	o.totals = tokenSums{input: 810, cacheRead: 90}
	card := w.cacheCard(o)
	if card.value != "90%" || !card.hasBar || card.bar != 0.9 {
		t.Fatalf("card = %+v, want Core's 90%% and not 90/900 = 10%%", card)
	}
	// No request reports its cache counts: no rate and no bar, whatever the sums say.
	o.total = agents.Summary{}
	card = w.cacheCard(o)
	if card.value != "—" || card.hasBar {
		t.Fatalf("card = %+v, want no rate", card)
	}

	// The list gives a group the rate Core read for it, and a row folding groups none.
	row := agents.Summary{CacheHitRate: &rate, Tokens: agents.Tokens{Input: 810, CacheRead: 90}}
	if notes := w.breakdownNotes(row, splitModel); len(notes) != 1 || notes[0] != "90% hit" {
		t.Fatalf("notes = %q", notes)
	}
	merged := agents.Summary{Tokens: agents.Tokens{Input: 810, CacheRead: 90}}
	if notes := w.breakdownNotes(merged, splitModel); len(notes) != 0 {
		t.Fatalf("a folded row shows %q", notes)
	}
}

// equalNames says a and b hold the same names in the same order.
func equalNames(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// The Overview's totals are one row of five equal cards: tokens, cache hit, cost, output speed and
// requests. The first-token time sits under the output speed, and reasoning, tool calls and messages
// sit under the requests.
func TestUsageTotalsCardsFitFiveEqualCardsInARow(t *testing.T) {
	w, driver, _ := paintedWindow(t, PageUsage)
	richUsage(w.model)
	settle(t, w.model)
	paint(t, driver)
	paint(t, driver)

	lang := i18n.English
	o := &w.model.usage.overview
	labels := []string{
		i18n.Shared(lang, "desktop.aiWindow.usage.tokens"),
		i18n.Shared(lang, "desktop.aiWindow.usage.cardCacheHit"),
		i18n.Shared(lang, "desktop.aiWindow.usage.cost"),
		i18n.Shared(lang, "desktop.aiWindow.usage.metricSpeed"),
		i18n.Shared(lang, "desktop.aiWindow.usage.requests"),
	}
	titleBoxes := func() []gfx.Rect {
		t.Helper()
		var boxes []gfx.Rect
		for _, label := range labels {
			title := strings.ToUpper(label)
			var found []gfx.Rect
			for _, text := range driver.Snapshot().Texts {
				if text.Value == title {
					found = append(found, text.Bounds)
				}
			}
			if len(found) != 1 {
				t.Fatalf("found %d texts %q, want one card title", len(found), title)
			}
			boxes = append(boxes, found[0])
		}
		return boxes
	}
	boxes := titleBoxes()
	for i, box := range boxes {
		if math.Abs(float64(box.Y-boxes[0].Y)) > 1 {
			t.Fatalf("card %d title at y=%v, want the same row as y=%v", i, box.Y, boxes[0].Y)
		}
		if i > 0 && box.X <= boxes[i-1].X {
			t.Fatalf("card %d title at x=%v, want it right of %v", i, box.X, boxes[i-1].X)
		}
	}
	spacing := boxes[1].X - boxes[0].X
	for i := 2; i < len(boxes); i++ {
		if math.Abs(float64((boxes[i].X-boxes[i-1].X)-spacing)) > 1 {
			t.Fatalf("card titles are not equally spaced: %v", boxes)
		}
	}

	// Narrowing the window wraps the cards into a row of three and a row of two, still equal in width.
	if err := driver.Resize(windowMinWidth, 1600); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	paint(t, driver)
	narrow := titleBoxes()
	if math.Abs(float64(narrow[0].Y-narrow[2].Y)) > 1 || narrow[3].Y <= narrow[0].Y+10 || math.Abs(float64(narrow[3].Y-narrow[4].Y)) > 1 {
		t.Fatalf("narrow card titles should lay out 3+2: %v", narrow)
	}
	if math.Abs(float64(narrow[3].X-narrow[0].X)) > 1 || math.Abs(float64(narrow[4].X-narrow[1].X)) > 1 {
		t.Fatalf("narrow wrapped cards should keep the same column positions: %v", narrow)
	}

	hasLine := func(card statCard, text string) bool {
		if card.sub == text {
			return true
		}
		for _, line := range card.lines {
			if line.text == text {
				return true
			}
		}
		return false
	}
	speed := w.speedStatCard(o)
	f := o.total.FirstToken
	if f == nil || f.Calls == 0 {
		t.Fatal("no first-token data in the fixture")
	}
	firstLine := i18n.SharedFormat(lang, "desktop.aiWindow.usage.cardFirstTokenLine", map[string]string{
		"time":    w.duration(uint64(max(f.AverageMs, 0))),
		"samples": w.samples(f.Calls),
	})
	if !hasLine(speed, firstLine) {
		t.Fatalf("speed card lines %+v, want first-token line %q", speed.lines, firstLine)
	}
	requests := w.requestsStatCard(o)
	reasoning := i18n.Shared(lang, "desktop.aiWindow.usage.reasoning") + " " + compact(o.totals.reasoning)
	reasoningFound := false
	for _, line := range requests.lines {
		if strings.HasPrefix(line.text, reasoning) {
			reasoningFound = true
		}
	}
	if !reasoningFound {
		t.Fatalf("requests card lines %+v, want a reasoning line", requests.lines)
	}
	for _, want := range []string{
		i18n.SharedFormat(lang, "desktop.aiWindow.usage.cardToolUsesLine", map[string]string{"count": count(o.total.ToolUses)}),
		i18n.SharedFormat(lang, "desktop.aiWindow.usage.cardMessagesLine", map[string]string{"count": count(o.messages)}),
	} {
		if !hasLine(requests, want) {
			t.Fatalf("requests card lines %+v, want %q", requests.lines, want)
		}
	}
}

// manyGroupsSource adds extra low-usage models so the list beside the chart has more rows than fit
// without scrolling.
type manyGroupsSource struct{ *fakeSource }

func (s manyGroupsSource) Stats(ctx context.Context, query agents.StatsQuery) (agents.Stats, error) {
	stats, err := s.fakeSource.Stats(ctx, query)
	if err != nil || query.Overview == nil || query.SplitBy != "model" {
		return stats, err
	}
	for i := range 28 {
		model := fmt.Sprintf("extra-model-%02d", i)
		key := agents.GroupKey{Kind: "model", Model: model}
		rate := 0.8
		stats.Groups = append(stats.Groups, agents.Summary{
			Key:          key,
			Calls:        1,
			Tokens:       agents.Tokens{Input: 1000, Output: 100, CacheRead: 2000},
			Cost:         &agents.CostTotal{USD: 0.01, PricedCalls: 1},
			Speed:        &agents.SpeedSummary{Calls: 1, MedianTokensPerSecond: 42},
			FirstToken:   &agents.FirstTokenSummary{Calls: 1, AverageMs: 800},
			CacheHitRate: &rate,
		})
	}
	return stats, nil
}

// The list of groups beside the chart is a virtual list inside the chart's height: it paints only
// the rows on screen and scrolls to the rest, while the speed card stays below the row.
func TestUsageBreakdownListIsVirtualizedInsideTheChartHeight(t *testing.T) {
	w, driver, log := usageWindowOver(t, manyGroupsSource{newFakeSource()})
	if len(w.model.usage.overview.groups) < 20 {
		t.Fatalf("only %d groups", len(w.model.usage.overview.groups))
	}
	lang := i18n.English
	chartLabel := i18n.Shared(lang, "desktop.aiWindow.usage.tokens") + " · " + i18n.Shared(lang, "desktop.aiWindow.usage.granularityDay")
	chartHit := firstHitByLabel(t, driver, chartLabel)
	speedTitle := textBoundsByValue(t, driver, i18n.Shared(lang, "desktop.aiWindow.usage.speedRankTitle"))
	if speedTitle.Y > chartHit.Bounds.Y+chartHit.Bounds.Height+120 {
		t.Fatalf("the group list grew past the chart instead of scrolling inside it: chart=%+v speed=%+v", chartHit.Bounds, speedTitle)
	}
	if !paintsText(driver, "extra-model-00") || paintsText(driver, "extra-model-27") {
		t.Fatal("offscreen group rows were painted")
	}
	point := textBoundsByValue(t, driver, "test-model-small")
	if err := driver.Scroll(gfx.ScrollEvent{X: point.X + point.Width/2, Y: point.Y + point.Height/2, DeltaY: 6000, Precise: true}); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	if !paintsText(driver, "extra-model-27") {
		t.Fatal("wheel did not reach the last group")
	}
	if len(log.failures) != 0 {
		t.Fatalf("calls failed: %v", log.failures)
	}
}

// The group rows show the speed samples and first-token time as well as the cache hit rate.
func TestUsageBreakdownNotesIncludeSamplesAndFirstToken(t *testing.T) {
	w := &window{lang: i18n.English}
	rate := 0.9
	notes := w.breakdownNotes(agents.Summary{
		Speed:        &agents.SpeedSummary{Calls: 7, MedianTokensPerSecond: 42},
		FirstToken:   &agents.FirstTokenSummary{Calls: 3, AverageMs: 800},
		CacheHitRate: &rate,
	}, splitModel)
	want := []string{"42 tok/s · 7 samples", "First token 800 ms", "90% hit"}
	if !equalNames(notes, want) {
		t.Fatalf("notes = %q, want %q", notes, want)
	}
}

// A zero at a point is a gap for the chart's tooltip, so it lists only the groups with data in the
// hovered slot.
func TestUsageChartValuesSkipZeroRowsForTheTooltip(t *testing.T) {
	w, driver, _ := paintedWindow(t, PageUsage)
	paint(t, driver)
	if len(w.overview.values) == 0 {
		t.Fatal("no chart series")
	}
	for i, series := range w.overview.values {
		for j, value := range series {
			if value == 0 {
				t.Fatalf("series %d slot %d is zero; want a gap", i, j)
			}
		}
	}
}

// A model or a provider whose cache serves under half of its prompts is marked; a group of few
// requests, one without a rate, and a group that mixes providers are not.
func TestLowHitRateIsMarkedForModelsAndProviders(t *testing.T) {
	rate := func(v float64) *float64 { return &v }
	for _, test := range []struct {
		name  string
		s     agents.Summary
		split usageSplit
		want  bool
	}{
		{"a model under half", agents.Summary{Calls: 5, CacheHitRate: rate(0.49)}, splitModel, true},
		{"a provider under half", agents.Summary{Calls: 80, CacheHitRate: rate(0)}, splitProvider, true},
		{"a model of a provider under half", agents.Summary{Calls: 5, CacheHitRate: rate(0.2)}, splitModelProvider, true},
		{"half", agents.Summary{Calls: 5, CacheHitRate: rate(0.5)}, splitModel, false},
		{"four requests", agents.Summary{Calls: 4, CacheHitRate: rate(0.1)}, splitModel, false},
		{"no rate", agents.Summary{Calls: 50}, splitModel, false},
		{"an agent", agents.Summary{Calls: 50, CacheHitRate: rate(0.1)}, splitAgent, false},
		{"a purpose", agents.Summary{Calls: 50, CacheHitRate: rate(0.1)}, splitPurpose, false},
	} {
		if got := lowHit(test.s, test.split); got != test.want {
			t.Errorf("%s: marked %v, want %v", test.name, got, test.want)
		}
	}
	// The row says a low rate once, on its red line.
	w := &window{lang: i18n.English}
	if notes := w.breakdownNotes(agents.Summary{Calls: 9, CacheHitRate: rate(0.1)}, splitModel); len(notes) != 0 {
		t.Fatalf("the grey line says %q as well", notes)
	}
}
