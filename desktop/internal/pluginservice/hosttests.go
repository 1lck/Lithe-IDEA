package pluginservice

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

const (
	methodTestsStart   = pluginhost.MethodPrefix + "tests/start"
	methodTestsResults = pluginhost.MethodPrefix + "tests/results"
)

// NativeTestSource captures the exact session owning a test, including subsequent row reruns.
type NativeTestSource struct {
	Context       ContextRef      `json:"context"`
	BuildSystemID string          `json:"buildSystemID"`
	Root          string          `json:"root"`
	Project       string          `json:"project,omitempty"`
	Target        string          `json:"target,omitempty"`
	Suite         string          `json:"suite,omitempty"`
	Case          string          `json:"case,omitempty"`
	OnFinish      string          `json:"onFinish"`
	Runner        string          `json:"runner,omitempty"`
	Filters       []string        `json:"filters,omitempty"`
	Data          json.RawMessage `json:"data,omitempty"`
	receipt       *pluginhost.ResponseReceipt
	session       *BackendSession
	caller        pluginhost.Caller
}

func (s *NativeTestSource) PluginID() string { return s.caller.PluginID }

func (s *NativeTestSource) Live() bool {
	if s.session.isEnded() {
		return false
	}
	_, err := s.session.host.service.Contexts.Lookup(s.Context)
	return err == nil
}

// Retain binds the run to the backend and workspace until the returned release is called.
func (s *NativeTestSource) Retain(cancel context.CancelFunc) (string, func()) {
	service := s.session.host.service
	id := service.resources.add(s.caller, s.Context.ContextID, cancel)
	if !s.Live() {
		cancel()
	}
	runID := "test-" + strconv.FormatUint(service.testSequence.Add(1), 10)
	return runID, func() { service.resources.forget(s.caller, id) }
}

type nativeTestHost interface {
	StartPluginTests(context.Context, string, *NativeTestSource) (string, error)
}

func (s *Service) handleTestsStart(ctx context.Context, raw json.RawMessage) (json.RawMessage, *pluginhost.Failure) {
	var source NativeTestSource
	if err := decodeStrict(raw, &source); err != nil {
		return nil, invalidParams(err)
	}
	caller, workspace, refusal := s.workspaceRequest(ctx, source.Context)
	if refusal != nil {
		return nil, refusal
	}
	source.session = s.Host.Running(caller.PluginID)
	source.caller = caller
	source.receipt = pluginhost.ReceiptOf(ctx)
	if source.session == nil || source.session.Session.ID != caller.SessionID || !source.session.hasFunction(source.OnFinish) {
		return nil, failure(CodePreconditionFailed, "The completion function is not registered on the calling session.")
	}
	if source.Runner != "" && !source.session.hasFunction(source.Runner) {
		return nil, failure(CodePreconditionFailed, "The runner function is not registered on the calling session.")
	}
	window, ok := s.workbench.(nativeTestHost)
	if !ok {
		return nil, failure(CodePreconditionFailed, "The Tests window is unavailable.")
	}
	id, err := window.StartPluginTests(ctx, workspace.Path, &source)
	if err != nil {
		return nil, hostFailureOf(err)
	}
	return marshalResult(map[string]string{"runID": id})
}

// Run calls the captured session. Its ordinary function channel delivers progress and propagates
// cancellation to the plugin runner. The result is normalized by Core before publication.
func (s *NativeTestSource) Run(ctx context.Context, runID, project, suite, caseName string, progress func(string)) (int, json.RawMessage, error) {
	if err := s.receipt.Wait(ctx); err != nil {
		return 0, nil, err
	}
	params := map[string]any{"runID": runID}
	if s.Data != nil {
		params["data"] = s.Data
	}
	if project != "" {
		params["project"] = project
	}
	if suite != "" {
		params["suite"] = suite
	}
	if caseName != "" {
		params["case"] = caseName
	}
	unbind := s.session.host.service.Runs.bindTestRunner(ctx, runID, s.caller, s.Context)
	defer unbind()
	raw, err := s.session.call(ctx, s.Runner, mustMarshal(params), mustMarshal(s.Context), 30*time.Minute, func(value json.RawMessage) {
		var update struct{ Message string }
		if json.Unmarshal(value, &update) == nil && update.Message != "" {
			progress(update.Message)
		}
	})
	if err != nil {
		return 0, nil, err
	}
	var reply struct {
		ExitCode    *int            `json:"exitCode"`
		TestResults json.RawMessage `json:"testResults"`
	}
	if err := decodeStrict(raw, &reply); err != nil {
		return 0, nil, err
	}
	if reply.ExitCode == nil || len(reply.TestResults) == 0 {
		return 0, nil, &HostError{Code: CodePreconditionFailed, Message: "The runner did not return an exit code and a canonical report."}
	}
	return *reply.ExitCode, reply.TestResults, nil
}

type testPageSource struct {
	source *NativeTestSource
	tests  []core.BuildTestCase
}

// Finish retains immutable results during the callback. The answer names only open documents
// whose markers changed, after the plugin has finished consuming its result pages.
func (s *NativeTestSource) Finish(ctx context.Context, id, outcome string, tests []core.BuildTestCase) ([]string, error) {
	if !s.Live() {
		return nil, ErrContextExpired
	}
	service := s.session.host.service
	if err := s.receipt.Wait(ctx); err != nil {
		return nil, err
	}
	service.testPages.Store(id, testPageSource{s, tests})
	defer service.testPages.Delete(id)
	raw, err := s.session.Call(ctx, s.OnFinish, mustMarshal(map[string]any{"runID": id, "outcome": outcome, "total": len(tests)}), mustMarshal(s.Context), 30*time.Second)
	if err != nil {
		return nil, err
	}
	var result struct {
		Documents []string `json:"documents"`
	}
	if err := decodeStrict(raw, &result); err != nil {
		return nil, err
	}
	if len(result.Documents) > 128 {
		return nil, &HostError{Code: CodeLimitExceeded, Message: "A test completion can refresh at most 128 documents."}
	}
	return result.Documents, nil
}

func (s *Service) handleTestsResults(ctx context.Context, raw json.RawMessage) (json.RawMessage, *pluginhost.Failure) {
	var request struct {
		Context ContextRef
		RunID   string
		Offset  int
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, invalidParams(err)
	}
	caller, _, refusal := s.workspaceRequest(ctx, request.Context)
	if refusal != nil {
		return nil, refusal
	}
	value, ok := s.testPages.Load(request.RunID)
	if !ok {
		return nil, failure(CodeNotFound, "The completed test run is no longer available.")
	}
	page := value.(testPageSource)
	if page.source.caller != caller || page.source.Context != request.Context {
		return nil, failure(CodeNotFound, "The completed test run is not available to this caller.")
	}
	if request.Offset < 0 || request.Offset > len(page.tests) {
		return nil, failure(CodeInvalidParams, "The offset is outside the result.")
	}
	type status struct {
		Project string `json:"project,omitempty"`
		Suite   string `json:"suite"`
		Case    string `json:"case"`
		Status  string `json:"status"`
	}
	end := min(request.Offset+16, len(page.tests))
	cases := make([]status, 0, end-request.Offset)
	for _, test := range page.tests[request.Offset:end] {
		cases = append(cases, status{test.Project, test.Suite, test.Case, test.Status})
	}
	result := map[string]any{"tests": cases}
	if end < len(page.tests) {
		result["nextOffset"] = end
	}
	return marshalResult(result)
}
