package i18n

import "strconv"

// TestMessages are the Tests tool window's words.
type TestMessages struct {
	Run                string
	Rerun              string
	RunAll             string
	Stop               string
	Running            string
	Preparing          string
	Stopping           string
	Empty              string
	NoSystems          string
	SessionEnded       string
	Passed             string
	Failed             string
	ExitedWithError    string
	NoTestsMatched     string
	NoTestsFound       string
	TimedOut           string
	Cancelled          string
	OpenLocation       string
	ResultsUnavailable func(error string) string
	Summary            func(passed, failed, skipped int) string

	ShowPassed      string
	ShowSkipped     string
	SortDefault     string
	SortName        string
	SortDuration    string
	ExpandAll       string
	CollapseAll     string
	CasePassed      string
	CaseFailed      string
	CaseError       string
	CaseSkipped     string
	RerunCase       string
	RerunSuite      string
	PassedNoMessage string
	NoMessage       string
	SelectToSee     string
	NoneShown       string
	ResultsAfterRun string
	SortBy          func(order string) string
	CountFailed     func(count int) string
	CountPassed     func(count int) string
	CountSkipped    func(count int) string
	CountTotal      func(count int) string
}

func testMessages(language Language) TestMessages {
	return TestMessages{
		Run:             Shared(language, "desktop.tests.run"),
		Rerun:           Shared(language, "desktop.tests.rerun"),
		RunAll:          Shared(language, "native.runAllTests"),
		Stop:            Shared(language, "desktop.tests.stop"),
		Running:         Shared(language, "desktop.tests.running"),
		Preparing:       Shared(language, "desktop.tests.preparing"),
		Stopping:        Shared(language, "desktop.tests.stopping"),
		Empty:           Shared(language, "desktop.tests.empty"),
		NoSystems:       Shared(language, "desktop.tests.noSystems"),
		SessionEnded:    Shared(language, "desktop.tests.runnerSessionEnded"),
		Passed:          Shared(language, "native.testsPassed"),
		Failed:          Shared(language, "native.testsFailed"),
		ExitedWithError: Shared(language, "desktop.tests.exitedWithError"),
		NoTestsMatched:  Shared(language, "desktop.tests.noTestsMatched"),
		NoTestsFound:    Shared(language, "desktop.tests.noTestsFound"),
		TimedOut:        Shared(language, "desktop.tests.timedOut"),
		Cancelled:       Shared(language, "desktop.tests.cancelled"),
		OpenLocation:    Shared(language, "desktop.tests.openLocation"),

		ShowPassed:      Shared(language, "desktop.tests.showPassed"),
		ShowSkipped:     Shared(language, "desktop.tests.showSkipped"),
		SortDefault:     Shared(language, "desktop.tests.sortDefault"),
		SortName:        Shared(language, "desktop.tests.sortName"),
		SortDuration:    Shared(language, "desktop.tests.sortDuration"),
		ExpandAll:       Shared(language, "desktop.tests.expandAll"),
		CollapseAll:     Shared(language, "desktop.tests.collapseAll"),
		CasePassed:      Shared(language, "desktop.tests.casePassed"),
		CaseFailed:      Shared(language, "desktop.tests.caseFailed"),
		CaseError:       Shared(language, "desktop.tests.caseError"),
		CaseSkipped:     Shared(language, "desktop.tests.caseSkipped"),
		RerunCase:       Shared(language, "desktop.tests.rerunCase"),
		RerunSuite:      Shared(language, "desktop.tests.rerunSuite"),
		PassedNoMessage: Shared(language, "desktop.tests.passedNoMessage"),
		NoMessage:       Shared(language, "desktop.tests.noMessage"),
		SelectToSee:     Shared(language, "desktop.tests.selectToSee"),
		NoneShown:       Shared(language, "desktop.tests.noneShown"),
		ResultsAfterRun: Shared(language, "desktop.tests.resultsAfterRun"),
		SortBy: func(order string) string {
			return SharedFormat(language, "desktop.tests.sortBy", map[string]string{"order": order})
		},
		CountFailed: func(count int) string {
			return SharedFormat(language, "desktop.tests.countFailed", map[string]string{"count": strconv.Itoa(count)})
		},
		CountPassed: func(count int) string {
			return SharedFormat(language, "desktop.tests.countPassed", map[string]string{"count": strconv.Itoa(count)})
		},
		CountSkipped: func(count int) string {
			return SharedFormat(language, "desktop.tests.countSkipped", map[string]string{"count": strconv.Itoa(count)})
		},
		CountTotal: func(count int) string {
			return SharedFormat(language, "desktop.tests.countTotal", map[string]string{"count": strconv.Itoa(count)})
		},
		ResultsUnavailable: func(reason string) string {
			return SharedFormat(language, "desktop.tests.resultsUnavailable", map[string]string{"error": reason})
		},
		Summary: func(passed, failed, skipped int) string {
			return SharedFormat(language, "desktop.tests.summary", map[string]string{
				"passed":  strconv.Itoa(passed),
				"failed":  strconv.Itoa(failed),
				"skipped": strconv.Itoa(skipped),
			})
		},
	}
}
