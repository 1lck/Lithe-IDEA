package core

import (
	"context"
	"encoding/json"
	"fmt"
)

// BuildTestRequest is the selection a build-system test plan runs. Core decides
// whether the declaration can express the selection; the host only names what
// the user asked for. Paths are workspace-relative with forward slashes.
type BuildTestRequest struct {
	Root          string                     `json:"root"`
	Options       map[string]json.RawMessage `json:"options,omitempty"`
	WorkspaceRoot string                     `json:"workspaceRoot,omitempty"`
	Project       *BuildSelection            `json:"project,omitempty"`
	Target        *BuildSelection            `json:"target,omitempty"`
	Suite         string                     `json:"suite,omitempty"`
	Case          string                     `json:"case,omitempty"`
	UserArguments []string                   `json:"userArguments,omitempty"`
	Projects      []string                   `json:"projects,omitempty"`
	// ModelInputs is the Core-resolved read-only snapshot from build.resolveModelInputs.
	ModelInputs json.RawMessage `json:"modelInputs,omitempty"`
	// ProjectCodeAllowed is the workspace's trust, as in BuildPlanRequest.
	ProjectCodeAllowed bool `json:"projectCodeAllowed,omitempty"`
}

// BuildTestResultsRequest asks Core to normalize the results of one test run.
// Result carries the canonical document a provider returned through
// lithe/build/test; command plans leave it nil and Core reads the declared
// report files itself. Output is the run's combined console text.
type BuildTestResultsRequest struct {
	WorkspaceRoot   string          `json:"workspaceRoot"`
	Root            string          `json:"root"`
	Project         string          `json:"project,omitempty"`
	Projects        []string        `json:"projects,omitempty"`
	Output          string          `json:"output,omitempty"`
	Result          json.RawMessage `json:"result,omitempty"`
	NotBeforeMillis *int64          `json:"notBeforeMillis,omitempty"`
}

// BuildTestCase is one normalized test outcome Core decoded. Path and Line are
// the failure location a report declared; they are empty for reports that only
// name the case.
type BuildTestCase struct {
	Project        string `json:"project,omitempty"`
	Suite          string `json:"suite"`
	Case           string `json:"case"`
	Status         string `json:"status"`
	Message        string `json:"message,omitempty"`
	DurationMillis *int64 `json:"durationMillis,omitempty"`
	Path           string `json:"path,omitempty"`
	Line           *int   `json:"line,omitempty"`
	Invocations    int    `json:"invocations"`
}

// BuildTestSummary counts the decoded cases by status.
type BuildTestSummary struct {
	Total   int `json:"total"`
	Passed  int `json:"passed"`
	Failed  int `json:"failed"`
	Errors  int `json:"errors"`
	Skipped int `json:"skipped"`
}

// BuildTestCoverage is one provider-owned completed scope reported by
// build.decodeTestResults: a missing Suite covers the whole Project, and a
// missing Case covers the whole Suite. Hosts never infer coverage from
// request selectors.
type BuildTestCoverage struct {
	Project string `json:"project"`
	Suite   string `json:"suite,omitempty"`
	Case    string `json:"case,omitempty"`
}

// BuildTestResults is Core's normalized answer to build.decodeTestResults.
type BuildTestResults struct {
	Tests    []BuildTestCase     `json:"tests"`
	Summary  BuildTestSummary    `json:"summary"`
	Success  bool                `json:"success"`
	Coverage []BuildTestCoverage `json:"coverage,omitempty"`
}

// BuildTestTermination says how a test process ended, as the host observed it.
// Kind is "exited", "timedOut" or "cancelled".
type BuildTestTermination struct {
	Kind     string `json:"kind"`
	ExitCode *int   `json:"exitCode,omitempty"`
}

// BuildTestVerdict is Core's unified result of build.resolveTestRunOutcome.
// Outcome is "passed", "testsFailed", "exitedWithError", "noTestsMatched",
// "noTestsFound", "timedOut" or "cancelled".
type BuildTestVerdict struct {
	Outcome  string `json:"outcome"`
	Success  bool   `json:"success"`
	ExitCode *int   `json:"exitCode,omitempty"`
}

// PlanBuildTest expands one declared test selection into the command or provider
// request that runs it. Core owns the selection rules; a rejected selection is
// returned as *MarketplaceRejection.
func (c *Client) PlanBuildTest(ctx context.Context, manifest json.RawMessage, buildSystemID string, request BuildTestRequest) (BuildPlan, error) {
	const command = "build.testPlan"
	var result buildOutcome
	if err := c.Execute(ctx, command, struct {
		Manifest      json.RawMessage  `json:"manifest"`
		BuildSystemID string           `json:"buildSystemID"`
		WorkspaceRoot string           `json:"workspaceRoot,omitempty"`
		Request       BuildTestRequest `json:"request"`
	}{manifest, buildSystemID, request.WorkspaceRoot, request}, &result); err != nil {
		return BuildPlan{}, err
	}
	if err := result.failure(command); err != nil {
		return BuildPlan{}, err
	}
	if result.Plan == nil {
		return BuildPlan{}, newParseError(command, "build test plan returned no plan", "")
	}
	return *result.Plan, nil
}

// DecodeBuildTestResults normalizes one run's reports. Core validates the
// reports and aggregates repeated invocations; the host never parses a report
// format itself.
func (c *Client) DecodeBuildTestResults(ctx context.Context, manifest json.RawMessage, buildSystemID string, request BuildTestResultsRequest) (BuildTestResults, error) {
	const command = "build.decodeTestResults"
	var result buildOutcome
	if err := c.Execute(ctx, command, struct {
		Manifest      json.RawMessage         `json:"manifest"`
		BuildSystemID string                  `json:"buildSystemID"`
		Request       BuildTestResultsRequest `json:"request"`
	}{manifest, buildSystemID, request}, &result); err != nil {
		return BuildTestResults{}, err
	}
	if err := result.failure(command); err != nil {
		return BuildTestResults{}, err
	}
	if result.Results == nil {
		return BuildTestResults{}, newParseError(command, "build test results returned no results", "")
	}
	return *result.Results, nil
}

// DecodeInlineTestResults validates a standalone runner's canonical report in Core.
func (c *Client) DecodeInlineTestResults(ctx context.Context, report json.RawMessage) (BuildTestResults, error) {
	const command = "build.decodeInlineTestResults"
	var result buildOutcome
	if err := c.Execute(ctx, command, report, &result); err != nil {
		return BuildTestResults{}, err
	}
	if err := result.failure(command); err != nil {
		return BuildTestResults{}, err
	}
	if result.Results == nil {
		return BuildTestResults{}, newParseError(command, "missing test results", "")
	}
	return *result.Results, nil
}

// BuildDiscoveredTest is one exact test discovered by a command or provider. Core accepted it only after the
// ordinary test plan could run it, so Suite, Case, Project and Target go back into
// BuildTestRequest unchanged. ID tells tests with equal names in sibling modules apart.
type BuildDiscoveredTest struct {
	ID      string          `json:"id"`
	Suite   string          `json:"suite"`
	Case    string          `json:"case"`
	Project *BuildSelection `json:"project,omitempty"`
	Target  *BuildSelection `json:"target,omitempty"`
}

// BuildTestDiscovery is Core's answer to build.decodeTestDiscovery, in a stable order.
type BuildTestDiscovery struct {
	Tests []BuildDiscoveredTest `json:"tests"`
}

// BuildDecodeTestDiscoveryRequest carries the plan context the discovery ran with and the
// litheTestDiscovery document returned by a command or provider.
type BuildDecodeTestDiscoveryRequest struct {
	Root                    string                     `json:"root"`
	Options                 map[string]json.RawMessage `json:"options,omitempty"`
	PluginDirectory         string                     `json:"pluginDirectory,omitempty"`
	WorkspaceStateDirectory string                     `json:"workspaceStateDirectory,omitempty"`
	OutputFile              string                     `json:"outputFile,omitempty"`
	Result                  json.RawMessage            `json:"result,omitempty"`
	ModelInputs             json.RawMessage            `json:"modelInputs,omitempty"`
}

// PlanBuildTestDiscovery plans how to list the instance's tests. Only a
// declaration with test discovery accepts it, and it always addresses the whole instance.
func (c *Client) PlanBuildTestDiscovery(ctx context.Context, manifest json.RawMessage, buildSystemID string, request BuildPlanRequest) (BuildPlan, error) {
	return c.planBuild(ctx, "build.testDiscoveryPlan", manifest, buildSystemID, request)
}

// DecodeBuildTestDiscovery validates the discovered tests. Core rejects the whole
// document rather than publish a partial list.
func (c *Client) DecodeBuildTestDiscovery(ctx context.Context, manifest json.RawMessage, buildSystemID string, request BuildDecodeTestDiscoveryRequest) (BuildTestDiscovery, error) {
	const command = "build.decodeTestDiscovery"
	var result buildOutcome
	if err := c.Execute(ctx, command, struct {
		Manifest      json.RawMessage                 `json:"manifest"`
		BuildSystemID string                          `json:"buildSystemID"`
		Request       BuildDecodeTestDiscoveryRequest `json:"request"`
	}{manifest, buildSystemID, request}, &result); err != nil {
		return BuildTestDiscovery{}, err
	}
	if err := result.failure(command); err != nil {
		return BuildTestDiscovery{}, err
	}
	if result.Discovery == nil {
		return BuildTestDiscovery{}, newParseError(command, "test discovery returned no tests", "")
	}
	return *result.Discovery, nil
}

// ResolveBuildTestOutcome reduces the observed termination and the decoded
// summary to Core's one tool-neutral verdict. An interrupted run never claims
// a test outcome.
func (c *Client) ResolveBuildTestOutcome(ctx context.Context, termination BuildTestTermination, project, suite, caseName string, summary *BuildTestSummary) (BuildTestVerdict, error) {
	const command = "build.resolveTestRunOutcome"
	scope := "workspace"
	switch {
	case caseName != "":
		scope = "case"
	case suite != "":
		scope = "suite"
	case project != "":
		scope = "project"
	}
	var verdict BuildTestVerdict
	payload := struct {
		Termination BuildTestTermination `json:"termination"`
		Scope       string               `json:"scope"`
		Summary     *BuildTestSummary    `json:"summary,omitempty"`
	}{termination, scope, summary}
	if err := c.Execute(ctx, command, payload, &verdict); err != nil {
		return BuildTestVerdict{}, err
	}
	if verdict.Outcome == "" {
		return BuildTestVerdict{}, newParseError(command, "test outcome returned no verdict", "")
	}
	return verdict, nil
}

// Sources returned by build.mergeTestOutcomes.
const (
	BuildTestOutcomeSourcePrevious = "previous"
	BuildTestOutcomeSourceIncoming = "incoming"
)

// BuildTestOutcomeScope selects which test result identifiers a run replaces in
// build.mergeTestOutcomes. An entry is covered when it equals one of IDs or
// starts with one of Prefixes. Empty Prefixes entries are forwarded so Core
// rejects them with CodeInvalidRequest.
type BuildTestOutcomeScope struct {
	IDs      []string `json:"ids,omitempty"`
	Prefixes []string `json:"prefixes,omitempty"`
}

// BuildTestOutcomeMergeEntry identifies one entry of the merged history by its
// input list (BuildTestOutcomeSourcePrevious or BuildTestOutcomeSourceIncoming)
// and zero-based position in that slice.
type BuildTestOutcomeMergeEntry struct {
	Source string `json:"source"`
	Index  int    `json:"index"`
}

// MergeBuildTestOutcomes merges a run's test result identifiers into the stored
// history through Core's pure payload command build.mergeTestOutcomes.
func (c *Client) MergeBuildTestOutcomes(ctx context.Context, previous, incoming []string, scope BuildTestOutcomeScope) ([]BuildTestOutcomeMergeEntry, error) {
	const command = "build.mergeTestOutcomes"
	if previous == nil {
		previous = []string{}
	}
	if incoming == nil {
		incoming = []string{}
	}
	payload := struct {
		Previous []string              `json:"previous"`
		Incoming []string              `json:"incoming"`
		Scope    BuildTestOutcomeScope `json:"scope"`
	}{
		Previous: previous,
		Incoming: incoming,
		Scope:    scope,
	}
	var response struct {
		Entries []BuildTestOutcomeMergeEntry `json:"entries"`
	}
	if err := c.Execute(ctx, command, payload, &response); err != nil {
		return nil, err
	}
	if response.Entries == nil {
		return []BuildTestOutcomeMergeEntry{}, nil
	}
	for _, entry := range response.Entries {
		switch entry.Source {
		case BuildTestOutcomeSourcePrevious:
			if entry.Index < 0 || entry.Index >= len(previous) {
				return nil, newParseError(command, fmt.Sprintf("previous index %d out of range [0, %d)", entry.Index, len(previous)), "")
			}
		case BuildTestOutcomeSourceIncoming:
			if entry.Index < 0 || entry.Index >= len(incoming) {
				return nil, newParseError(command, fmt.Sprintf("incoming index %d out of range [0, %d)", entry.Index, len(incoming)), "")
			}
		default:
			return nil, newParseError(command, fmt.Sprintf("unexpected merge source %q", entry.Source), "")
		}
	}
	return response.Entries, nil
}
