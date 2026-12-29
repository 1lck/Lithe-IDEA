package workbench

import (
	"context"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// Per-instance test outcome history merged through Core's build.mergeTestOutcomes.
// Outcomes are keyed by NUL-delimited (project, suite, case) identifiers because Core
// forbids control characters inside decoded test identifiers, preventing collisions
// with '#', '/', ':', '$' or parameterized case names.

type testCaseKey struct {
	project, suite, caseName string
}

type testSuiteKey struct {
	project, suite string
}

type testNameKey struct {
	suite, caseName string
}

type testOutcomeRecord struct {
	id       string
	project  string
	suite    string
	caseName string
	status   string
}

type buildTestOutcomes struct {
	pluginID          string
	records           []testOutcomeRecord
	byCase            map[testCaseKey]string
	bySuite           map[testSuiteKey]string
	hasQualifiedCase  map[testNameKey]bool
	hasQualifiedSuite map[string]bool
}

type buildTestOutcomeUpdate struct {
	instanceID string
	rev        uint64
	outcomes   *buildTestOutcomes
	err        error
}

func testOutcomeID(project, suite, caseName string) string {
	return project + "\x00" + suite + "\x00" + caseName
}

// buildTestOutcomeScope translates provider-owned Coverage into Core's merge scope.
// When Coverage is non-empty, reported test IDs are never added so out-of-scope incoming
// outcomes are dropped by Core. When Coverage is empty, only exact reported case IDs
// are replaced; request selectors are never used to guess coverage.
func buildTestOutcomeScope(results core.BuildTestResults) core.BuildTestOutcomeScope {
	var scope core.BuildTestOutcomeScope
	if len(results.Coverage) > 0 {
		seenIDs := make(map[string]bool, len(results.Coverage))
		seenPrefixes := make(map[string]bool, len(results.Coverage))
		for _, cov := range results.Coverage {
			switch {
			case cov.Suite == "":
				if cov.Project == "" || cov.Case != "" {
					continue
				}
				prefix := cov.Project + "\x00"
				if !seenPrefixes[prefix] {
					seenPrefixes[prefix] = true
					scope.Prefixes = append(scope.Prefixes, prefix)
				}
			case cov.Case == "":
				prefix := cov.Project + "\x00" + cov.Suite + "\x00"
				if !seenPrefixes[prefix] {
					seenPrefixes[prefix] = true
					scope.Prefixes = append(scope.Prefixes, prefix)
				}
			default:
				id := testOutcomeID(cov.Project, cov.Suite, cov.Case)
				if !seenIDs[id] {
					seenIDs[id] = true
					scope.IDs = append(scope.IDs, id)
				}
			}
		}
		return scope
	}
	seenIDs := make(map[string]bool, len(results.Tests))
	for _, tc := range results.Tests {
		id := testOutcomeID(tc.Project, tc.Suite, tc.Case)
		if !seenIDs[id] {
			seenIDs[id] = true
			scope.IDs = append(scope.IDs, id)
		}
	}
	return scope
}

// testStatusSeverity ranks normalized case statuses matching Core's TestStatus order:
// skipped < passed < failed < error.
func testStatusSeverity(status string) int {
	switch status {
	case "error":
		return 4
	case "failed":
		return 3
	case "passed":
		return 2
	default:
		return 1
	}
}

func newBuildTestOutcomes(pluginID string, records []testOutcomeRecord) *buildTestOutcomes {
	if len(records) > testMaxRows {
		records = records[len(records)-testMaxRows:]
	}
	owned := slices.Clone(records)
	byCase := make(map[testCaseKey]string, len(owned))
	bySuite := make(map[testSuiteKey]string)
	hasQualifiedCase := make(map[testNameKey]bool)
	hasQualifiedSuite := make(map[string]bool)
	for _, rec := range owned {
		byCase[testCaseKey{rec.project, rec.suite, rec.caseName}] = rec.status
		suiteKey := testSuiteKey{rec.project, rec.suite}
		if prev, exists := bySuite[suiteKey]; !exists || testStatusSeverity(rec.status) > testStatusSeverity(prev) {
			bySuite[suiteKey] = rec.status
		}
		if rec.project != "" {
			hasQualifiedCase[testNameKey{rec.suite, rec.caseName}] = true
			hasQualifiedSuite[rec.suite] = true
		}
	}
	return &buildTestOutcomes{
		pluginID:          pluginID,
		records:           owned,
		byCase:            byCase,
		bySuite:           bySuite,
		hasQualifiedCase:  hasQualifiedCase,
		hasQualifiedSuite: hasQualifiedSuite,
	}
}

func (a *App) mergeBuildTestOutcomes(ctx context.Context, pluginID string, previous []testOutcomeRecord, results core.BuildTestResults) (*buildTestOutcomes, error) {
	if len(results.Tests) == 0 && len(results.Coverage) == 0 {
		return nil, nil
	}
	prevIDs := make([]string, len(previous))
	for i, rec := range previous {
		prevIDs[i] = rec.id
	}
	incomingIDs := make([]string, len(results.Tests))
	for i, tc := range results.Tests {
		incomingIDs[i] = testOutcomeID(tc.Project, tc.Suite, tc.Case)
	}
	entries, err := a.kernel.MergeBuildTestOutcomes(ctx, prevIDs, incomingIDs, buildTestOutcomeScope(results))
	if err != nil {
		return nil, err
	}
	merged := make([]testOutcomeRecord, 0, len(entries))
	for _, entry := range entries {
		switch entry.Source {
		case core.BuildTestOutcomeSourcePrevious:
			merged = append(merged, previous[entry.Index])
		case core.BuildTestOutcomeSourceIncoming:
			tc := results.Tests[entry.Index]
			merged = append(merged, testOutcomeRecord{
				id:       incomingIDs[entry.Index],
				project:  tc.Project,
				suite:    tc.Suite,
				caseName: tc.Case,
				status:   tc.Status,
			})
		}
	}
	return newBuildTestOutcomes(pluginID, merged), nil
}

func (p *project) snapshotBuildTestOutcomes(instanceID string) ([]testOutcomeRecord, uint64) {
	if p == nil {
		return nil, 0
	}
	existing := p.build.testOutcomes[instanceID]
	if existing == nil {
		return nil, p.build.testOutcomesRev
	}
	return slices.Clone(existing.records), p.build.testOutcomesRev
}

func (p *project) setBuildTestOutcomes(instanceID string, outcomes *buildTestOutcomes) {
	if p == nil {
		return
	}
	if p.build.testOutcomes == nil {
		p.build.testOutcomes = map[string]*buildTestOutcomes{}
	}
	p.build.testOutcomes[instanceID] = outcomes
	p.build.testOutcomesRev++
}

func (p *project) clearAllBuildTestOutcomes() {
	if p == nil {
		return
	}
	p.build.testOutcomes = nil
	p.build.testOutcomesRev++
}

func (p *project) clearPluginBuildTestOutcomes(pluginID string) {
	if p == nil {
		return
	}
	for id, outcomes := range p.build.testOutcomes {
		if outcomes != nil && outcomes.pluginID == pluginID {
			delete(p.build.testOutcomes, id)
		}
	}
	// Always bump the revision on plugin unload so an in-flight run from that
	// plugin cannot repopulate outcomes after teardown.
	p.build.testOutcomesRev++
}

// discoveredTestOutcome returns the latest merged status for a discovered test row
// without allocating on the draw hot path.
func (p *project) discoveredTestOutcome(instance *buildInstance, test core.BuildDiscoveredTest) (string, bool) {
	if p == nil || instance == nil {
		return "", false
	}
	outcomes := p.build.testOutcomes[instance.ID]
	if outcomes == nil {
		return "", false
	}
	projectPath := ""
	if test.Project != nil {
		projectPath = test.Project.Path
	}
	discovered := p.build.discovered[instance.ID]
	if test.Case != "" {
		if status, ok := outcomes.byCase[testCaseKey{projectPath, test.Suite, test.Case}]; ok {
			return status, true
		}
		if projectPath != "" {
			pair := testNameKey{test.Suite, test.Case}
			if !outcomes.hasQualifiedCase[pair] && (discovered == nil || !discovered.ambiguousCase[pair]) {
				status, ok := outcomes.byCase[testCaseKey{"", test.Suite, test.Case}]
				return status, ok
			}
		}
		return "", false
	}
	if test.Suite != "" {
		if status, ok := outcomes.bySuite[testSuiteKey{projectPath, test.Suite}]; ok {
			return status, true
		}
		if projectPath != "" && !outcomes.hasQualifiedSuite[test.Suite] && (discovered == nil || !discovered.ambiguousSuite[test.Suite]) {
			status, ok := outcomes.bySuite[testSuiteKey{"", test.Suite}]
			return status, ok
		}
	}
	return "", false
}
