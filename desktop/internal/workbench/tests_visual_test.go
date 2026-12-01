//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// visualTestResults is a report of four suites over two projects, as a build tool writes one:
// a suite whose cases all passed, one with a failed assertion, an error and a skipped case, a
// slow one, and a suite of the second project. The summary counts the cases, as Core's does.
func visualTestResults() core.BuildTestResults {
	line := func(value int) *int { return &value }
	tests := []core.BuildTestCase{
		{Suite: "CartTest", Case: "addsAnItem", Status: "passed", DurationMillis: millis(12), Path: "src/cart/CartTest.java", Line: line(21)},
		{Suite: "CartTest", Case: "removesAnItem", Status: "passed", DurationMillis: millis(8), Path: "src/cart/CartTest.java", Line: line(34)},
		{Suite: "CartTest", Case: "emptiesTheCart", Status: "passed", DurationMillis: millis(3), Path: "src/cart/CartTest.java", Line: line(47)},
		{Suite: "PaymentTest", Case: "chargesTheCard", Status: "passed", DurationMillis: millis(140), Path: "src/payment/PaymentTest.java", Line: line(18)},
		{
			Suite: "PaymentTest", Case: "appliesTheDiscount", Status: "failed", DurationMillis: millis(36),
			Path: "src/payment/PaymentTest.java", Line: line(52),
			Message: "expected: <90.00> but was: <100.00>\n\tat PaymentTest.appliesTheDiscount(PaymentTest.java:52)\n\tat Discounts.apply(Discounts.java:17)",
		},
		{
			Suite: "PaymentTest", Case: "refundsTheOrder", Status: "error", DurationMillis: millis(210),
			Path: "src/payment/PaymentTest.java", Line: line(71),
			Message: "java.net.ConnectException: Connection refused\n\tat Gateway.refund(Gateway.java:88)",
		},
		{Suite: "PaymentTest", Case: "sendsTheReceipt", Status: "skipped", Path: "src/payment/PaymentTest.java", Line: line(90)},
		{Suite: "IndexTest", Case: "buildsTheIndex", Status: "passed", DurationMillis: millis(1840), Path: "src/search/IndexTest.java", Line: line(15)},
		{Suite: "IndexTest", Case: "findsAPrefix", Status: "passed", DurationMillis: millis(95), Path: "src/search/IndexTest.java", Line: line(29)},
		{Project: "admin", Suite: "UsersTest", Case: "listsTheUsers", Status: "passed", DurationMillis: millis(22), Path: "admin/UsersTest.java", Line: line(12)},
		{Project: "admin", Suite: "UsersTest", Case: "bansAUser", Status: "passed", DurationMillis: millis(17), Path: "admin/UsersTest.java", Line: line(26)},
	}
	results := core.BuildTestResults{Tests: tests}
	for _, test := range tests {
		results.Summary.Total++
		switch test.Status {
		case "passed":
			results.Summary.Passed++
		case "failed":
			results.Summary.Failed++
		case "error":
			results.Summary.Errors++
		default:
			results.Summary.Skipped++
		}
	}
	return results
}

// TestVisualTestsWindow captures the Tests window in the states a user meets: a run with
// failures, a run that passed, a run in progress, the results under a filter, a fold and the
// duration sort, and the same run in a window too narrow for the detail to stand beside the
// tree. Each is drawn in a dark window in Chinese and a light one in English.
func TestVisualTestsWindow(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en"}} {
		for _, scene := range []struct {
			name  string
			width int
		}{
			{"failed", 1440}, {"passed", 1440}, {"running", 1440}, {"filtered", 1440}, {"narrow", 520},
		} {
			t.Run(scene.name+"-"+look.theme, func(t *testing.T) {
				prefs := store.At(t.TempDir())
				if err := prefs.Save(settingsFile, settings{Theme: themeChoice(look.theme), Language: look.language, DisableAutoSave: true}); err != nil {
					t.Fatal(err)
				}
				var session *headless.Session
				h := newHarnessWithDriver(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{look.language}}, func(config app.Config) (*app.Driver, func(), error) {
					config.Width, config.Height = scene.width, 900
					var err error
					session, err = headless.Open(config, nil, headless.Options{})
					if err != nil {
						return nil, nil, err
					}
					return session.Driver(), session.Close, nil
				})
				root := filepath.Join(t.TempDir(), "Shop")
				if err := os.MkdirAll(root, 0700); err != nil {
					t.Fatal(err)
				}
				h.open(root)
				h.settleChain()
				if scene.name == "narrow" {
					// The window never lays out narrower than its minimum, so the headless
					// surface is resized as a docked window's width would be.
					if err := h.driver.Resize(scene.width, 900); err != nil {
						t.Fatal(err)
					}
				}
				p := h.app.project
				h.app.post(func(a *App) {
					s := &p.tests
					// A build system that runs tests and filters them by suite and by case, the
					// one the run used, so the detail offers to rerun the selection.
					instance := buildInstance{
						BuildInstance: core.BuildInstance{ID: "tests@.", PluginID: "dev.example.tests", BuildSystemID: "tests", Root: ".", ModelSource: "provider"},
						PluginID:      "dev.example.tests",
						System: pluginservice.BuildSystemDeclaration{
							DisplayName: "Tests",
							Test:        &pluginservice.BuildTestDeclaration{Scopes: []string{"workspace"}, Filters: []string{"suite", "case"}, Source: "provider"},
						},
						modelLoaded: true,
					}
					p.build.instances, p.build.loaded, p.build.selected = []buildInstance{instance}, true, 0
					s.last = &testSelection{instanceID: instance.ID}
					switch scene.name {
					case "running":
						s.running, s.status = true, a.text.Tests.Running
					case "passed":
						results := visualTestResults()
						results.Tests = filterVisualTests(results.Tests, "passed")
						results.Summary = core.BuildTestSummary{Total: len(results.Tests), Passed: len(results.Tests)}
						a.publishVisualTests(p, results, "passed")
					default:
						a.publishVisualTests(p, visualTestResults(), "testsFailed")
					}
					if scene.name == "filtered" {
						// A user hid the skipped cases, folded the suite that passed and ordered by time.
						s.hideSkipped, s.order = true, testSortDuration
						s.setCollapsed(0, true)
						s.rebuildRows()
						s.settleSelection()
					}
					a.reduceChrome(core.ToggleChrome(itemTests))
				})
				h.settleChain()
				h.app.invalidator.Invalidate()
				h.settleChain()
				if err := session.Screenshot(filepath.Join(out, "tests-"+scene.name+"-"+look.theme+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

// filterVisualTests keeps the cases with the status.
func filterVisualTests(tests []core.BuildTestCase, status string) []core.BuildTestCase {
	var kept []core.BuildTestCase
	for _, test := range tests {
		if test.Status == status {
			kept = append(kept, test)
		}
	}
	return kept
}

// publishVisualTests shows a finished run, as finishTestRun does once Core resolved the outcome.
func (a *App) publishVisualTests(p *project, results core.BuildTestResults, outcome string) {
	s := &p.tests
	s.results = results
	s.verdict = core.BuildTestVerdict{Outcome: outcome, Success: outcome == "passed"}
	s.hasResults = true
	s.status = a.testVerdictStatus(s.verdict, results.Summary)
	s.groups = groupTestResults(results)
	s.rebuildRows()
	s.settleSelection()
}
