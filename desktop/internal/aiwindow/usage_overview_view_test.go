package aiwindow

import (
	"math"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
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
	if notes := w.breakdownNotes(row); len(notes) != 1 || notes[0] != "90% hit" {
		t.Fatalf("notes = %q", notes)
	}
	merged := agents.Summary{Tokens: agents.Tokens{Input: 810, CacheRead: 90}}
	if notes := w.breakdownNotes(merged); len(notes) != 0 {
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
