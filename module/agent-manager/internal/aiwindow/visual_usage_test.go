//go:build vivahead && lithevisual

package aiwindow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/headless"
)

// openUsageSession opens the production window on the Usage page over the synthetic data and
// settles it, closed when the test ends.
func openUsageSession(t *testing.T, language i18n.Language, dark bool) (*window, *headless.Session, *hostLog) {
	t.Helper()
	w, log := openScenario(t, language, dark, PageUsage)
	session, err := headless.Open(w.config(), nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(session.Close)
	settle(t, w.model)
	return w, session, log
}

// The heights, in logical pixels, a capture of the whole page is taken at: the window is made taller
// than a screen so the page does not scroll and nothing of it is cut off. The Requests tab's table is
// the longer page.
const (
	tallWindow         = 1160
	tallRequestsWindow = 1250
	// The Overview with the calendar, the rankings and the figures per session under its chart is the
	// longest page.
	tallLowerWindow = 2700
)

// shoot paints the window until it rests and saves it as name in dir.
func shoot(t *testing.T, session *headless.Session, dir, name string) {
	t.Helper()
	height := tallWindow
	switch {
	case strings.Contains(name, "requests"):
		height = tallRequestsWindow
	case strings.Contains(name, "lower-"):
		height = tallLowerWindow
	}
	if err := session.Resize(windowWidth, height); err != nil {
		t.Fatal(err)
	}
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := session.Rest(); err != nil {
		t.Fatal(err)
	}
	if err := session.Screenshot(filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
}

// TestUsageClicksFilterThroughTheWindow clicks a row of the list, a bar of the chart and a bar of the
// strip over the table, in the production window: each narrows the page, and the same click again
// takes the narrowing off.
func TestUsageClicksFilterThroughTheWindow(t *testing.T) {
	w, session, _ := openUsageSession(t, i18n.English, false)
	richUsage(w.model)
	settle(t, w.model)
	// A window tall enough for the whole Overview, so every control to click is on screen: the row of
	// choices over the allowance cards moved the list of models down out of the first screen.
	if err := session.Resize(windowWidth, tallWindow); err != nil {
		t.Fatal(err)
	}
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	u := &w.model.usage

	// A row of the list of models.
	if err := session.ClickLabel("button:test-model-small"); err != nil {
		t.Fatal(err)
	}
	settle(t, w.model)
	if len(u.filter.models) != 1 || u.filter.models[0] != "test-model-small" {
		t.Fatalf("a click on a model row left the filter %+v", u.filter)
	}
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := session.ClickLabel("button:test-model-small"); err != nil {
		t.Fatal(err)
	}
	settle(t, w.model)
	if len(u.filter.models) != 0 {
		t.Fatalf("a second click left the filter %+v", u.filter)
	}

	// A bar of the chart of tokens by day.
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	title := i18n.Shared(i18n.English, "desktop.aiWindow.usage.tokens") + " · " + i18n.Shared(i18n.English, "desktop.aiWindow.usage.granularityDay")
	hit, ok := session.Hit(title)
	if !ok {
		t.Fatalf("no chart named %q", title)
	}
	x, y := hit.Bounds.X+hit.Bounds.Width*0.92, hit.Bounds.Y+hit.Bounds.Height*0.5
	if err := session.Move(x, y); err != nil {
		t.Fatal(err)
	}
	if err := session.Click(x, y); err != nil {
		t.Fatal(err)
	}
	settle(t, w.model)
	if u.focus == nil {
		t.Fatal("a click on a bar of the chart did not narrow the page")
	}
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	// The same chart, now of the hours of that day: a click on it cancels the narrowing.
	title = i18n.Shared(i18n.English, "desktop.aiWindow.usage.tokens") + " · " + i18n.Shared(i18n.English, "desktop.aiWindow.usage.granularityHour")
	hit, ok = session.Hit(title)
	if !ok {
		t.Fatalf("no chart named %q after the narrowing", title)
	}
	x, y = hit.Bounds.X+hit.Bounds.Width*0.5, hit.Bounds.Y+hit.Bounds.Height*0.5
	if err := session.Move(x, y); err != nil {
		t.Fatal(err)
	}
	if err := session.Click(x, y); err != nil {
		t.Fatal(err)
	}
	settle(t, w.model)
	if u.focus != nil {
		t.Fatalf("a second click kept the focus %+v", u.focus)
	}

	// A bar of the strip over the requests table.
	w.model.showUsageTab(usageRequests)
	settle(t, w.model)
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	title = i18n.Shared(i18n.English, "desktop.aiWindow.usage.stripTitle")
	hit, ok = session.Hit(title)
	if !ok {
		t.Fatalf("no strip named %q", title)
	}
	x, y = hit.Bounds.X+hit.Bounds.Width*0.92, hit.Bounds.Y+hit.Bounds.Height*0.5
	if err := session.Move(x, y); err != nil {
		t.Fatal(err)
	}
	if err := session.Click(x, y); err != nil {
		t.Fatal(err)
	}
	settle(t, w.model)
	if u.focus == nil {
		t.Fatal("a click on a bar of the strip did not narrow the page")
	}
}

// clickAndSettle clicks the control named label in the production window and lets the model take in
// what the click started.
func clickAndSettle(t *testing.T, w *window, session *headless.Session, label string) {
	t.Helper()
	if err := session.ClickLabel(label); err != nil {
		t.Fatalf("click %q: %v", label, err)
	}
	settle(t, w.model)
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
}

// TestUsageLowerControlsThroughTheWindow clicks the controls the second half of the Overview added, in
// the production window: a day of the calendar, a folder and a session of the rankings, the choices over
// the allowance cards and the view of the groups.
func TestUsageLowerControlsThroughTheWindow(t *testing.T) {
	w, session, _ := openUsageSession(t, i18n.English, false)
	lowerUsage(w.model)
	settle(t, w.model)
	if err := session.Resize(windowWidth, tallLowerWindow); err != nil {
		t.Fatal(err)
	}
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	m := w.model
	u := &m.usage

	// A day of the calendar: the tooltip of its square names the button.
	day := civilDate(testNow.AddDate(0, 0, -4))
	heat := &w.overview.heat
	label := ""
	for i, tip := 0, 0; i < len(heat.weeks); i++ {
		for _, cell := range heat.weeks[i].cells {
			if cell.key == day.Format(time.DateOnly) {
				label = "button:" + heat.tips[tip]
			}
			tip++
		}
	}
	if label == "" {
		t.Fatalf("no square for %s in the calendar", day.Format(time.DateOnly))
	}
	clickAndSettle(t, w, session, label)
	if u.focus == nil {
		t.Fatal("a click on a day of the calendar did not narrow the page")
	}
	clickAndSettle(t, w, session, label)
	if u.focus != nil {
		t.Fatalf("a second click on the day kept the focus %+v", u.focus)
	}

	// A folder of the ranking narrows the page to it, and the same click shows everything again.
	cwd := testHome + "/work/atlas"
	clickAndSettle(t, w, session, "button:atlas")
	if !u.projectOpen(cwd) {
		t.Fatalf("a click on a folder left the filter %+v", u.filter)
	}
	clickAndSettle(t, w, session, "button:atlas")
	if u.projectOpen(cwd) {
		t.Fatalf("a second click on the folder kept the filter %+v", u.filter)
	}

	// The choices over the allowance cards and the list of groups.
	clickAndSettle(t, w, session, "button:By window")
	clickAndSettle(t, w, session, "button:Most used")
	if u.quota != (quotaOptions{group: quotaByWindow, sort: quotaSortUsed}) {
		t.Fatalf("the allowance choices are %+v", u.quota)
	}
	clickAndSettle(t, w, session, "button:Table")
	if u.breakdown != breakdownTable {
		t.Fatalf("the list of groups is %v", u.breakdown)
	}
	clickAndSettle(t, w, session, "button:Cards")
	if u.breakdown != breakdownCards {
		t.Fatalf("the list of groups is %v after the click on cards", u.breakdown)
	}

	// A session of the ranking is shown on the Sessions page.
	clickAndSettle(t, w, session, "button:Fix the flaky watcher test")
	if m.page != PageSessions || m.sessions.detail == nil || m.sessions.detail.id != "a-2" {
		t.Fatalf("a click on a session left page %v and details %+v", m.page, m.sessions.detail)
	}
}

// TestVisualUsage renders the states the Usage page's second half added, in both appearances and
// both languages, with the controls that need a click. Opt in with LITHE_VISUAL_OUTPUT_DIR.
func TestVisualUsage(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture the Usage page")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, language := range []i18n.Language{i18n.Chinese, i18n.English} {
		for _, theme := range []string{"dark", "light"} {
			suffix := "-" + theme + "-" + language.Code() + ".png"
			for _, scenario := range usageScenarios() {
				t.Run(scenario.id+suffix, func(t *testing.T) {
					w, session, log := openUsageSession(t, language, theme == "dark")
					scenario.setUp(w.model)
					settle(t, w.model)
					shoot(t, session, out, "after-"+scenario.id+suffix)
					if len(log.failures) != 0 {
						t.Fatalf("calls failed: %v", log.failures)
					}
				})
			}
			t.Run("usage-time-picker"+suffix, func(t *testing.T) {
				w, session, _ := openUsageSession(t, language, theme == "dark")
				richUsage(w.model)
				w.model.setCustomWindow(novDay(28), novDay(29), 9*60+30, 18*60+45)
				settle(t, w.model)
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
				if err := session.ClickLabel("button:09:30"); err != nil {
					t.Fatal(err)
				}
				settle(t, w.model)
				shoot(t, session, out, "after-usage-time-picker"+suffix)
			})
			t.Run("usage-clicked"+suffix, func(t *testing.T) {
				w, session, _ := openUsageSession(t, language, theme == "dark")
				richUsage(w.model)
				settle(t, w.model)
				if err := session.Resize(windowWidth, tallWindow); err != nil {
					t.Fatal(err)
				}
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
				if err := session.Rest(); err != nil {
					t.Fatal(err)
				}
				if err := session.ClickLabel("button:test-model-small"); err != nil {
					t.Fatal(err)
				}
				settle(t, w.model)
				shoot(t, session, out, "after-usage-clicked"+suffix)
			})
			t.Run("usage-currency-menu"+suffix, func(t *testing.T) {
				w, session, _ := openUsageSession(t, language, theme == "dark")
				currencyUsage(w.model)
				settle(t, w.model)
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
				if err := session.ClickLabel("button:CNY"); err != nil {
					t.Fatal(err)
				}
				settle(t, w.model)
				shoot(t, session, out, "after-usage-currency-menu"+suffix)
			})
			t.Run("usage-gateway-menu"+suffix, func(t *testing.T) {
				w, session, _ := openUsageSession(t, language, theme == "dark")
				richUsage(w.model)
				w.model.pricing.settings.Gateways = []string{"openrouter"}
				settle(t, w.model)
				// The providers' menu is open, with its gateways under the providers.
				w.controls.menu = menuProviders
				w.model.loadOptions()
				settle(t, w.model)
				shoot(t, session, out, "after-usage-gateway-menu"+suffix)
			})
		}
	}
}

func TestUsageModelNamesVisual(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("LITHE_VISUAL_OUTPUT_DIR is not set")
	}
	makeSource := func() *fakeSource {
		source := newFakeSource()
		source.pricingFake.settings.Catalog = []agents.CatalogModel{
			{ID: "gpt-6.3-astra", Name: "GPT-6.3 Astra"},
			{ID: "claude-opus-4-6", Name: "Claude Opus 4.6"},
			{ID: "gemini-4-neon", Name: "Gemini 4 Neon"},
		}
		source.pricingFake.settings.ModelAliases = []agents.ModelAlias{
			{Requested: "group/astra", Model: "gpt-6.3-astra"},
		}
		source.calls = []agents.CallRow{
			{
				Agent: alphaKey, PromptPreview: "Optimize markdown live editing layout",
				Call: agents.CallRecord{
					Key: "c1", SessionID: "s1", StartedAtMs: testNow.Add(-2 * time.Minute).UnixMilli(),
					RequestedModel: "group/astra", Model: "gpt-6.3-astra",
					Tokens: agents.CallTokens{Input: tokens(634), CacheRead: tokens(146252), Output: tokens(41)},
				},
				Cost: &agents.CallCost{USD: 0.08},
			},
			{
				Agent: betaKey, PromptPreview: "Review official model catalog normalization",
				Call: agents.CallRecord{
					Key: "c2", SessionID: "s2", StartedAtMs: testNow.Add(-4 * time.Minute).UnixMilli(),
					RequestedModel: "claude-opus-4-6[1m]", Model: "claude-opus-4-6",
					Tokens: agents.CallTokens{Input: tokens(2764), CacheRead: tokens(391497), Output: tokens(2309)},
				},
				Cost: &agents.CallCost{USD: 0.14},
			},
			{
				Agent: alphaKey, PromptPreview: "Check custom relay fallback model",
				Call: agents.CallRecord{
					Key: "c3", SessionID: "s3", StartedAtMs: testNow.Add(-6 * time.Minute).UnixMilli(),
					Model:  "custom/my-relay",
					Tokens: agents.CallTokens{Input: tokens(580), CacheRead: tokens(143624), Output: tokens(250)},
				},
			},
		}
		return source
	}
	for _, tc := range []struct {
		name string
		lang i18n.Language
		dark bool
	}{
		{"zh-light", i18n.Chinese, false},
		{"en-dark", i18n.English, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _ := openScenarioOver(t, makeSource(), tc.lang, tc.dark, PageUsage)
			session, err := headless.Open(w.config(), nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(session.Close)
			w.model.showUsageTab(usageRequests)
			settle(t, w.model)
			shoot(t, session, out, "usage-requests-official-"+tc.name+".png")

			w.model.setShowModelID(true)
			shoot(t, session, out, "usage-requests-id-"+tc.name+".png")

			w.model.setShowModelID(false)
			w.model.openPrices()
			settle(t, w.model)
			// Populate a long model list to visually verify bounded virtualized scrolling & footer clearance.
			longModels := []agents.Summary{
				{Key: agents.GroupKey{Kind: "model", Model: "gemini-4-neon-medium"}, Calls: 501, Cost: &agents.CostTotal{USD: 295, PricedCalls: 500, UnpricedCalls: 1, NoTokenCalls: 1}},
				{Key: agents.GroupKey{Kind: "model", Model: "gpt-6.3-astra"}, Calls: 420, Cost: &agents.CostTotal{USD: 184, PricedCalls: 420}},
				{Key: agents.GroupKey{Kind: "model", Model: "deepseek-v4.1-flash"}, Calls: 300, Cost: &agents.CostTotal{USD: 13.65, PricedCalls: 50, UnpricedCalls: 250}},
				{Key: agents.GroupKey{Kind: "model", Model: "custom/my-relay"}, Calls: 80, Cost: &agents.CostTotal{UnpricedCalls: 80}},
			}
			for i := range 18 {
				longModels = append(longModels, agents.Summary{
					Key:   agents.GroupKey{Kind: "model", Model: "custom/model-" + string(rune('a'+i))},
					Calls: uint64(40 - i),
					Cost:  &agents.CostTotal{USD: float64(20 - i), PricedCalls: uint64(40 - i)},
				})
			}
			w.model.pricing.prices.models = longModels
			shoot(t, session, out, "usage-prices-virtualized-"+tc.name+".png")

			w.model.setPricesTab(pricesTabAliases)
			shoot(t, session, out, "usage-model-mapping-"+tc.name+".png")
		})
	}
}
