package core

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

// shippedTargets are the server builds the application ships; the paths do not exist, so a host
// that has a build reads none and Core sends nothing.
var shippedTargets = []RemoteServerBuild{
	{Target: "x86_64-unknown-linux-musl", Path: "/nonexistent/lithe-remote-server-x86_64", SHA256: strings.Repeat("a", 64)},
	{Target: "aarch64-unknown-linux-musl", Path: "/nonexistent/lithe-remote-server-aarch64", SHA256: strings.Repeat("b", 64)},
}

// A session without verified target evidence cannot be kept for automatic recovery.
func TestRemoteResumeRequiresAndPreservesTheVerifiedBinding(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("remote/session-binding-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Session RemoteSession `json:"session"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	session := fixture.Session
	if !session.ResumeConsumed || !session.Resumed || session.SessionBinding == "" || session.SessionToken == nil {
		t.Fatal("verified session contract fields were not decoded")
	}
	binding := session.SessionBinding
	session.SessionBinding = ""
	if session.Resume() != nil {
		t.Fatal("a session without verified evidence was offered for recovery")
	}
	session.SessionBinding = binding
	resume := session.Resume()
	if resume == nil || resume.Binding != session.SessionBinding || resume.Key != session.SessionKey || resume.Token != *session.SessionToken {
		t.Fatal("verified recovery fields were not preserved")
	}
	encoded, err := json.Marshal(resume)
	if err != nil {
		t.Fatal(err)
	}
	var decoded RemoteResume
	if err := json.Unmarshal(encoded, &decoded); err != nil || decoded != *resume {
		t.Fatal("verified recovery fields did not round-trip")
	}
}

// A request of a remote workspace context carries the binding's session and roots, a remote.*
// command never does, and a binding without a session fails before Core sees the request.
func TestRemoteWorkspaceRequestsCarryTheBindingExceptSessionCommands(t *testing.T) {
	binding := NewRemoteWorkspace("/cache/remote/1/abc/repo", "/srv/repo", nil)
	ctx := WithRemoteWorkspace(context.Background(), binding)

	if wire, _, _, err := remoteWorkspaceRequest(context.Background(), "file.read"); wire != nil || err != nil {
		t.Fatalf("a local context sent %+v, %v", wire, err)
	}
	_, _, _, err := remoteWorkspaceRequest(ctx, "file.read")
	var coreErr *Error
	if !errors.As(err, &coreErr) || coreErr.Code != CodeConnectionClosed {
		t.Fatalf("a binding without a session = %v, want connection_closed", err)
	}

	binding.Attach("session-7")
	wire, owner, session, err := remoteWorkspaceRequest(ctx, "file.read")
	if err != nil || owner != binding || session == nil || session.id != "session-7" {
		t.Fatalf("request = %+v, %v, %v", wire, session, err)
	}
	encoded, err := json.Marshal(requestEnvelope{Command: "file.read", Payload: struct{}{}, RemoteWorkspace: wire})
	if err != nil {
		t.Fatal(err)
	}
	if want := `"remoteWorkspace":{"sessionId":"session-7","localRoot":"/cache/remote/1/abc/repo","remoteRoot":"/srv/repo"}`; !strings.Contains(string(encoded), want) {
		t.Fatalf("envelope = %s, want it to contain %s", encoded, want)
	}
	for _, command := range []string{"remote.readDir", "remote.disconnect", "remote.hostRequest"} {
		if wire, _, _, err := remoteWorkspaceRequest(ctx, command); wire != nil || err != nil {
			t.Errorf("%s sent %+v, %v", command, wire, err)
		}
	}
	if got := binding.Detach(); got != "session-7" || binding.SessionID() != "" {
		t.Fatalf("Detach = %q, then SessionID = %q", got, binding.SessionID())
	}
}

func TestCapturedRemoteConnectionCannotMoveToAReplacement(t *testing.T) {
	binding := NewRemoteWorkspace("/cache/remote/repo", "/srv/repo", nil)
	binding.Attach("session-7")
	captured := binding.CaptureConnection()
	ctx := captured.Context(context.Background())
	wire, owner, oldSession, err := remoteWorkspaceRequest(ctx, "lsp.startServer")
	if err != nil || wire == nil || wire.SessionID != "session-7" || owner != binding {
		t.Fatalf("captured start = %+v, %v", wire, err)
	}
	binding.Detach()
	// Even attaching the same ID creates a different connection.
	binding.Attach("session-7")
	lost := &Error{Code: CodeConnectionClosed}
	remoteWorkspaceAnswered(owner, oldSession, lost)
	if captured.IsCurrent() || binding.SessionID() != "session-7" {
		t.Fatal("the old request affected the replacement connection")
	}
	wire, _, _, err = remoteWorkspaceRequest(ctx, "workspace.pluginFile")
	var coreErr *Error
	if wire != nil || !errors.As(err, &coreErr) || coreErr.Code != CodeConnectionClosed {
		t.Fatalf("stale captured request = %+v, %v, want connection_closed", wire, err)
	}
	if wire, _, _, err := remoteWorkspaceRequest(WithoutRemoteWorkspace(ctx), "lsp.stopServer"); wire != nil || err != nil {
		t.Fatalf("cleanup with a session ID = %+v, %v, want no workspace", wire, err)
	}
}

// With the real kernel: a command without a remote adapter is refused instead of reading the
// placeholder, and a command with one over a session Core does not know reports the loss once
// and detaches the binding, so the next request fails without reaching Core.
func TestCoreRefusesUnadaptedCommandsAndAClosedSessionDetachesTheBinding(t *testing.T) {
	client := NewClient()
	var lost atomic.Int32
	var lostSession atomic.Pointer[string]
	binding := NewRemoteWorkspace(t.TempDir(), "/srv/repo", func(sessionID string) {
		lost.Add(1)
		lostSession.Store(&sessionID)
	})
	binding.Attach("no-such-session")
	ctx := WithRemoteWorkspace(testContext(t), binding)

	err := client.Execute(ctx, "core.ping", nil, nil)
	var coreErr *Error
	if !errors.As(err, &coreErr) || coreErr.Code != CodeNotSupported {
		t.Fatalf("core.ping in a remote workspace = %v, want not_supported", err)
	}
	if lost.Load() != 0 || binding.SessionID() != "no-such-session" {
		t.Fatal("a refused command detached the session")
	}

	_, err = client.ListDirectories(ctx, binding.LocalRoot(), []string{""})
	if !errors.As(err, &coreErr) || coreErr.Code != CodeConnectionClosed {
		t.Fatalf("listing over an unknown session = %v, want connection_closed", err)
	}
	if lost.Load() != 1 || lostSession.Load() == nil || *lostSession.Load() != "no-such-session" || binding.SessionID() != "" {
		t.Fatalf("lost %d times, binding session %q", lost.Load(), binding.SessionID())
	}
	_, err = client.ListDirectories(ctx, binding.LocalRoot(), []string{""})
	if !errors.As(err, &coreErr) || coreErr.Code != CodeConnectionClosed || lost.Load() != 1 {
		t.Fatalf("after the loss = %v and lost %d times, want a local connection_closed", err, lost.Load())
	}
}

// The session commands answer for a session Core does not know: nothing to close, and a broken
// connection for a listing or a host request.
func TestRemoteSessionCommandsOfAnUnknownSession(t *testing.T) {
	client := NewClient()
	ctx := testContext(t)
	for _, programs := range []RemoteClosePrograms{RemoteCloseEnd, RemoteCloseKeep, RemoteCloseAsk} {
		result, err := client.RemoteDisconnect(ctx, "no-such-session", programs)
		if err != nil || result.Closed || result.Kept {
			t.Fatalf("disconnect %s = %+v, %v, want nothing closed or kept", programs, result, err)
		}
	}
	var coreErr *Error
	if programs, err := client.RemoteRunningPrograms(ctx, "no-such-session"); programs == nil || len(programs) != 0 || !errors.As(err, &coreErr) || coreErr.Code != CodeConnectionClosed {
		t.Fatalf("runningPrograms = %d, %v, want an empty list and connection_closed", len(programs), err)
	}
	if ended, err := client.RemoteEndPrograms(ctx, "no-such-session", nil); ended != 0 || !errors.As(err, &coreErr) || coreErr.Code != CodeConnectionClosed {
		t.Fatalf("endPrograms = %d, %v, want connection_closed", ended, err)
	}
	if _, err := client.RemoteReadDir(ctx, "no-such-session", "/"); !errors.As(err, &coreErr) || coreErr.Code != CodeConnectionClosed {
		t.Fatalf("readDir = %v, want connection_closed", err)
	}
	if err := client.RemoteServerState(ctx, "no-such-session"); !errors.As(err, &coreErr) || coreErr.Code != CodeConnectionClosed {
		t.Fatalf("server.state = %v, want connection_closed", err)
	}
	if _, err := client.RemoteStat(ctx, "no-such-session", "/srv/repo/README.md"); !errors.As(err, &coreErr) || coreErr.Code != CodeConnectionClosed {
		t.Fatalf("fs.stat = %v, want connection_closed", err)
	}
	if _, _, err := client.RemoteReadFile(ctx, "no-such-session", "/srv/repo/README.md"); !errors.As(err, &coreErr) || coreErr.Code != CodeConnectionClosed {
		t.Fatalf("readFile = %v, want connection_closed", err)
	}
	modified := int64(1)
	if _, saved, err := client.RemoteWriteFile(ctx, "no-such-session", "/srv/repo/README.md", []byte("text"), &RemoteFileVersion{Size: 4, ModifiedMs: &modified}); saved || !errors.As(err, &coreErr) || coreErr.Code != CodeConnectionClosed {
		t.Fatalf("writeFile = %v, %v, want connection_closed", saved, err)
	}
	if _, created, err := client.RemoteStartForward(ctx, "no-such-session", RemoteForwardTarget{Host: "127.0.0.1", Port: 8080}); created || !errors.As(err, &coreErr) || coreErr.Code != CodeConnectionClosed {
		t.Fatalf("startForward = %v, %v, want connection_closed", created, err)
	}
	if stopped, err := client.RemoteStopForward(ctx, "no-such-session", 1); stopped || !errors.As(err, &coreErr) || coreErr.Code != CodeConnectionClosed {
		t.Fatalf("stopForward = %v, %v, want connection_closed", stopped, err)
	}
	if _, err := client.RemoteForwards(ctx, "no-such-session"); !errors.As(err, &coreErr) || coreErr.Code != CodeConnectionClosed {
		t.Fatalf("forwards = %v, want connection_closed", err)
	}
	if _, err := client.RemoteListeningPorts(ctx, "no-such-session"); !errors.As(err, &coreErr) || coreErr.Code != CodeConnectionClosed {
		t.Fatalf("ports.listening = %v, want connection_closed", err)
	}
	if _, err := client.RemotePortRecords(ctx, nil, "no-such-session", "/srv/repo"); !errors.As(err, &coreErr) || coreErr.Code != CodeConnectionClosed {
		t.Fatalf("portRecords = %v, want connection_closed", err)
	}
	label := RemotePortRecordEdit{Port: &RemotePortRecord{Port: 8080, Label: "web"}}
	if changed, updated, _, err := client.EditRemotePortRecords(ctx, nil, "no-such-session", "/srv/repo", label); changed || updated != nil || !errors.As(err, &coreErr) || coreErr.Code != CodeConnectionClosed {
		t.Fatalf("editPortRecords = %v, %v, %v, want connection_closed", changed, updated != nil, err)
	}
	if restored, err := client.RestoreRemoteForwards(ctx, nil, "no-such-session", "/srv/repo"); restored != nil || !errors.As(err, &coreErr) || coreErr.Code != CodeConnectionClosed {
		t.Fatalf("restoreForwards = %d, %v, want connection_closed", len(restored), err)
	}
}

// A context without its remote workspace sends requests that compute from their payload as
// local ones, and leaves a local context as it was.
// A payload-only command of a remote workspace goes as a local request, connected or not, so
// typing and decoding keep working while the host is away; a command that reads the workspace
// still needs the session.
func TestPayloadOnlyCommandsSendNoRemoteWorkspace(t *testing.T) {
	binding := NewRemoteWorkspace("/cache/remote/1/abc/repo", "/srv/repo", nil)
	ctx := WithRemoteWorkspace(context.Background(), binding)
	for _, attached := range []bool{false, true} {
		if attached {
			binding.Attach("session-7")
		}
		for command := range payloadOnlyCommands {
			if wire, owner, session, err := remoteWorkspaceRequest(ctx, command); wire != nil || owner != nil || session != nil || err != nil {
				t.Fatalf("%s (attached %v) = %+v, %v, %v, %v, want a local request", command, attached, wire, owner, session, err)
			}
		}
	}
	for _, command := range []string{
		"build.configurationEditPlan",
		"build.configurationPlan",
		"build.decodeConfiguration",
		"build.decodeConfigurationEdit",
		"build.decodeInlineTestResults",
		"build.mergeTestOutcomes",
		"build.projectOptions",
		"build.resolveModelInputs",
		"build.resolveTestRunOutcome",
		"build.runEntrypointCandidates",
		"debug.validateAdapterEndpoint",
		"diff.compareSelection",
		"editor.canApplyLineEdit",
		"editor.lineEdit",
		"editor.planTextEdits",
		"git.classifyMetadataEffects",
		"git.classifyWorkspacePaths",
		"git.rebasePlanPreview",
		"git.rollbackPlan",
		"git.workspaceStatusMerge",
		"git.workspaceRepositorySelection",
		"git.workspaceHistoryMerge",
		"keymap.analyzeConflicts",
		"keymap.evaluateContext",
		"keymap.modifierGestureStep",
		"keymap.parseContext",
		"keymap.planImportBindings",
		"keymap.schemes.reduce",
		"keymap.workbenchActions",
		"lsp.activationPolicy",
		"lsp.builtinCompletions",
		"lsp.builtinHover",
		"lsp.builtinNavigation",
		"lsp.classifyNavigationTarget",
		"lsp.documentPath",
		"lsp.references.lines",
		"lsp.references.query",
		"plugins.hostApi.authorize",
		"plugins.hostApi.describe",
		"plugins.installed.contributions",
		"runConfig.selectContextConfiguration",
		"search.actions",
		"terminal.parseLinkTarget",
		"workbench.notifications.reduceReadState",
		"workspace.orderEntries",
		"workspace.searchTextBatch",
	} {
		if !payloadOnlyCommands[command] {
			t.Fatalf("%s missing from payloadOnlyCommands", command)
		}
	}
	if payloadOnlyCommands["git.workspaceChangeGroups"] {
		t.Fatal("git.workspaceChangeGroups depends on lithe_workspace::remote_path and must not be payload-only")
	}
	if wire, _, _, err := remoteWorkspaceRequest(ctx, "git.workspaceChangeGroups"); wire == nil || err != nil {
		t.Fatalf("git.workspaceChangeGroups = %+v, %v, want the binding", wire, err)
	}
	if payloadOnlyCommands["git.reconcileDeletedSelection"] {
		t.Fatal("git.reconcileDeletedSelection executes Git on the repository root and must not be payload-only")
	}
	if wire, _, _, err := remoteWorkspaceRequest(ctx, "git.reconcileDeletedSelection"); wire == nil || err != nil {
		t.Fatalf("git.reconcileDeletedSelection = %+v, %v, want the binding", wire, err)
	}
	if payloadOnlyCommands["git.prepareCommitSelection"] {
		t.Fatal("git.prepareCommitSelection executes Git on each repository root and must not be payload-only")
	}
	if wire, _, _, err := remoteWorkspaceRequest(ctx, "git.prepareCommitSelection"); wire == nil || err != nil {
		t.Fatalf("git.prepareCommitSelection = %+v, %v, want the binding", wire, err)
	}
	if payloadOnlyCommands["git.rollbackPrepare"] {
		t.Fatal("git.rollbackPrepare executes Git on the repository root and must not be payload-only")
	}
	if wire, _, _, err := remoteWorkspaceRequest(ctx, "git.rollbackPrepare"); wire == nil || err != nil {
		t.Fatalf("git.rollbackPrepare = %+v, %v, want the binding", wire, err)
	}
	if payloadOnlyCommands["git.historyLocate"] {
		t.Fatal("git.historyLocate executes Git on the repository root and must not be payload-only")
	}
	if wire, _, _, err := remoteWorkspaceRequest(ctx, "git.historyLocate"); wire == nil || err != nil {
		t.Fatalf("git.historyLocate = %+v, %v, want the binding", wire, err)
	}
	if payloadOnlyCommands["debug.runInTerminalResponse"] {
		t.Fatal("debug.runInTerminalResponse mutates session state and must not be payload-only")
	}
	// The pending reverse request belongs to the debug session, even if
	// the workspace connection has changed since the adapter sent it.
	if wire, owner, session, err := remoteWorkspaceRequest(ctx, "debug.runInTerminalResponse"); wire != nil || owner != nil || session != nil || err != nil {
		t.Fatalf("debug.runInTerminalResponse = %+v, %v, %v, %v, want session-only routing", wire, owner, session, err)
	}
	if payloadOnlyCommands["workspace.refreshIndexing"] {
		t.Fatal("workspace.refreshIndexing mutates local workspace indexing state and must not be payload-only")
	}
	if wire, _, _, err := remoteWorkspaceRequest(ctx, "workspace.refreshIndexing"); wire == nil || err != nil {
		t.Fatalf("workspace.refreshIndexing = %+v, %v, want the binding", wire, err)
	}
	if payloadOnlyCommands["build.decodeDiagnostics"] {
		t.Fatal("build.decodeDiagnostics canonicalizes reported paths against the workspace filesystem and must not be payload-only")
	}
	if wire, _, _, err := remoteWorkspaceRequest(ctx, "build.decodeDiagnostics"); wire == nil || err != nil {
		t.Fatalf("build.decodeDiagnostics = %+v, %v, want the binding", wire, err)
	}
	if payloadOnlyCommands["git.fetchPlan"] {
		t.Fatal("git.fetchPlan inspects repository remotes and skipFetchAll config when root is supplied and must not be payload-only")
	}
	if wire, _, _, err := remoteWorkspaceRequest(ctx, "git.fetchPlan"); wire == nil || err != nil {
		t.Fatalf("git.fetchPlan = %+v, %v, want the binding", wire, err)
	}
	if payloadOnlyCommands["git.tags"] {
		t.Fatal("git.tags runs git for-each-ref on the repository root and must not be payload-only")
	}
	if wire, _, _, err := remoteWorkspaceRequest(ctx, "git.tags"); wire == nil || err != nil {
		t.Fatalf("git.tags = %+v, %v, want the binding", wire, err)
	}
	if payloadOnlyCommands["build.syncFingerprint"] {
		t.Fatal("build.syncFingerprint reads workspace files and must not be payload-only")
	}
	if wire, _, _, err := remoteWorkspaceRequest(ctx, "build.syncFingerprint"); wire == nil || err != nil {
		t.Fatalf("build.syncFingerprint = %+v, %v, want the binding", wire, err)
	}
	if payloadOnlyCommands["workspace.searchIndex.warm"] {
		t.Fatal("workspace.searchIndex.warm reads workspace files and must not be payload-only")
	}
	if wire, _, _, err := remoteWorkspaceRequest(ctx, "workspace.searchIndex.warm"); wire == nil || err != nil {
		t.Fatalf("workspace.searchIndex.warm = %+v, %v, want the binding", wire, err)
	}
	for _, command := range []string{"build.decodeInlineTestResults", "build.resolveTestRunOutcome", "workspace.orderEntries"} {
		if wire, _, _, err := remoteWorkspaceRequest(ctx, command); wire != nil || err != nil {
			t.Fatalf("%s = %+v, %v, want no binding", command, wire, err)
		}
	}
	if wire, _, _, err := remoteWorkspaceRequest(ctx, "file.read"); wire == nil || err != nil {
		t.Fatalf("file.read = %+v, %v, want the binding", wire, err)
	}

	detachedCtx := WithRemoteWorkspace(testContext(t), NewRemoteWorkspace("/cache/remote/1/abc/repo", "/srv/repo", nil))
	client := NewClient()
	if results, err := client.DecodeInlineTestResults(detachedCtx, json.RawMessage(`{"format":"litheTestResults","version":0,"tests":[{"suite":"S","case":"c","status":"passed"}]}`)); err != nil || results.Summary.Total != 1 || results.Summary.Passed != 1 {
		t.Fatalf("DecodeInlineTestResults with detached remote workspace = %+v, %v, want 1 passed", results, err)
	}
	exitZero := 0
	if verdict, err := client.ResolveBuildTestOutcome(detachedCtx, BuildTestTermination{Kind: "exited", ExitCode: &exitZero}, "", "", "c", &BuildTestSummary{Total: 1, Passed: 1}); err != nil || verdict.Outcome != "passed" || !verdict.Success {
		t.Fatalf("ResolveBuildTestOutcome with detached remote workspace = %+v, %v, want passed", verdict, err)
	}
	if _, err := client.MergeWorkspaceStatuses(detachedCtx, []string{"alpha"}, nil, []WorkspaceStatusOutcome{{Root: "alpha", Success: true}}); err != nil {
		t.Fatalf("MergeWorkspaceStatuses with detached remote workspace failed: %v", err)
	}
	if order, err := client.OrderWorkspaceEntries(detachedCtx, []WorkspaceOrderEntry{{Name: "v0.1.12.md"}, {Name: "v0.1.4.md"}}, true); err != nil || !slices.Equal(order, []int{1, 0}) {
		t.Fatalf("OrderWorkspaceEntries with detached remote workspace = %v, %v; want [1 0], nil", order, err)
	}
	repos := []WorkspaceRepository{{Path: "/cache/remote/1/abc/repo/alpha", ID: "alpha", Name: "alpha", Role: RepositoryNested}}
	if _, err := client.SelectWorkspaceRepository(detachedCtx, repos, ""); err != nil {
		t.Fatalf("SelectWorkspaceRepository with detached remote workspace failed: %v", err)
	}
	if _, err := client.MergeWorkspaceHistories(detachedCtx, []WorkspaceHistory{{ID: "alpha", Complete: true}}); err != nil {
		t.Fatalf("MergeWorkspaceHistories with detached remote workspace failed: %v", err)
	}
	if _, err := client.ReduceNotificationReadState(detachedCtx, NotificationReadState{}, NotificationArrived(1, nil, false)); err != nil {
		t.Fatalf("ReduceNotificationReadState with detached remote workspace failed: %v", err)
	}
	if indices, err := client.SearchActions(detachedCtx, "run", []ActionSearchCandidate{{Texts: []string{"Run"}}}); err != nil || !slices.Equal(indices, []int{0}) {
		t.Fatalf("SearchActions with detached remote workspace = %v, %v, want [0], nil", indices, err)
	}
	if res, err := client.EvaluateLSPActivation(detachedCtx, nil, LSPActivationAutomaticStart, 1000); err != nil || res.Decision != LSPActivationAllow || res.State != nil || res.RetryAfterMs != nil {
		t.Fatalf("EvaluateLSPActivation with detached remote workspace = %+v, %v, want allow/nil/nil, nil", res, err)
	}
	if res, err := client.ClassifyNavigationTarget(detachedCtx, NavigationTargetClassificationRequest{
		Platform:         "posix",
		WorkspaceRoot:    "/srv/repo",
		Path:             "/srv/repo/main.go",
		SourceLanguageID: "go",
		LanguageID:       "go",
	}); err != nil || res.Classification != NavigationTargetWorkspace || res.IsReadOnly {
		t.Fatalf("ClassifyNavigationTarget with detached remote workspace = %+v, %v, want workspace/false, nil", res, err)
	}
	if expired, err := client.PlanLanguageServerStateRetention(detachedCtx, LanguageServerStateRetentionRequest{
		Retention:      LanguageServerStateRetention{MaxEntries: 1, MaxAgeDays: 1},
		NowUnixSeconds: 86_400,
	}); err != nil || len(expired) != 0 {
		t.Fatalf("PlanLanguageServerStateRetention with detached remote workspace = %v, %v, want [], nil", expired, err)
	}
	if targets, err := client.ParseTerminalLinkTargets(detachedCtx, TerminalLinkTargetRequest{
		Texts: []string{"https://example.com"},
	}); err != nil || len(targets) != 1 || targets[0] == nil || targets[0].Kind != TerminalLinkExternal || targets[0].URL != "https://example.com" {
		t.Fatalf("ParseTerminalLinkTargets with detached remote workspace = %+v, %v, want one external target", targets, err)
	}
	if limit, err := client.GitHistoryWindowRefreshPlan(detachedCtx, 320, 50, true); err != nil || limit != 320 {
		t.Fatalf("GitHistoryWindowRefreshPlan with detached remote workspace = %d, %v, want 320, nil", limit, err)
	}
	if ext, err := client.GitHistoryWindowExtendPlan(detachedCtx, []string{"c1", "c2", "c3"}, []string{"n1", "c1"}, true); err != nil || ext != 1 {
		t.Fatalf("GitHistoryWindowExtendPlan with detached remote workspace = %d, %v, want 1, nil", ext, err)
	}
	if merged, err := client.GitHistoryWindowMergePage(detachedCtx, []string{"c1", "c2"}, []string{"c2", "c3"}, true); err != nil || !slices.Equal(merged.Append, []int{1}) || !merged.HasMore {
		t.Fatalf("GitHistoryWindowMergePage with detached remote workspace = %+v, %v, want {[1] true}, nil", merged, err)
	}
	if plan, err := client.GitRebasePlanPreview(detachedCtx,
		[]RebaseCommit{{Hash: "1111111111111111111111111111111111111111", Message: "first\n"}},
		[]RebaseStep{{Hash: "1111111111111111111111111111111111111111", Action: "pick"}},
	); err != nil || plan.Issue != nil || plan.OutputCommitCount != 1 {
		t.Fatalf("GitRebasePlanPreview with detached remote workspace = %+v, %v, want valid count 1", plan, err)
	}
	if sel, err := client.GitHistoryWindowReconcileSelection(detachedCtx, []string{"c1", "c2"}, []string{"c2"}, "c2", "c2"); err != nil || !slices.Equal(sel.Selected, []string{"c2"}) || sel.Focused != "c2" || sel.Anchor != "c2" {
		t.Fatalf("GitHistoryWindowReconcileSelection with detached remote workspace = %+v, %v, want c2 retained", sel, err)
	}
	if conflicts, err := client.AnalyzeKeymapConflicts(detachedCtx, KeymapAnalyzeConflictsRequest{
		Platform: KeymapBindingPlatform(),
		Layers: []KeymapBindingLayer{{
			Entries: []KeymapBindingEntry{
				{Command: "a", Key: "ctrl+k"},
				{Command: "b", Key: "ctrl+k"},
			},
		}},
	}); err != nil || len(conflicts.Conflicts) != 1 || !slices.Equal(conflicts.Conflicts[0].Commands, []string{"a", "b"}) {
		t.Fatalf("AnalyzeKeymapConflicts with detached remote workspace = %+v, %v, want conflict [a b]", conflicts, err)
	}
	if wk, err := client.WorkbenchKeymap(detachedCtx, KeymapPlatform(), KeymapDebugState{}); err != nil || len(wk.Defaults) == 0 {
		t.Fatalf("WorkbenchKeymap with detached remote workspace = %+v, %v, want defaults", wk, err)
	}
	parsedCtx, err := client.ParseKeymapContext(detachedCtx, "editorFocus && !vimMode")
	if err != nil || parsedCtx.Parsed == nil {
		t.Fatalf("ParseKeymapContext with detached remote workspace = %+v, %v, want parsed table", parsedCtx, err)
	}
	if matches, err := client.EvaluateKeymapContext(detachedCtx, *parsedCtx.Parsed, map[string]bool{"editorFocus": true}); err != nil || !matches {
		t.Fatalf("EvaluateKeymapContext with detached remote workspace = %v, %v, want true", matches, err)
	}
	if state, triggered, err := client.ModifierGestureStep(detachedCtx, nil, ModifierGestureEvent{Kind: "flags", Shift: true}, 1.0); err != nil || len(state) == 0 || triggered {
		t.Fatalf("ModifierGestureStep with detached remote workspace = %s, %v, %v", state, triggered, err)
	}
	if scheme, err := client.ReduceKeymapSchemes(detachedCtx, KeymapSchemeRequest{Current: map[string][]string{"search.files": {"meta+f"}}}); err != nil || scheme.State.Active != "default" {
		t.Fatalf("ReduceKeymapSchemes with detached remote workspace = %+v, %v, want default active", scheme, err)
	}
	srcPath, sym := "src/App.java", "demo.App"
	if id, matched, err := client.SelectRunContextConfiguration(detachedCtx, RunContextSelectionRequest{
		SourcePath: srcPath,
		Symbol:     sym,
		Candidates: []RunContextCandidate{{ID: "cfg-1", SourcePath: &srcPath, Symbol: &sym}},
	}); err != nil || !matched || id != "cfg-1" {
		t.Fatalf("SelectRunContextConfiguration with detached remote workspace = (%q, %v, %v), want (\"cfg-1\", true, nil)", id, matched, err)
	}
}

// A session already points to its original server. Changing the window's
// attachment must not redirect requests or acknowledgements to a new host.
func TestSessionAddressedLSPCommandsSendNoRemoteWorkspace(t *testing.T) {
	binding := NewRemoteWorkspace("/cache/remote/1/abc/repo", "/srv/repo", nil)
	ctx := WithRemoteWorkspace(testContext(t), binding)
	messages := []string{
		"lsp.stopServer", "lsp.destroyServer", "lsp.waitEvents", "lsp.pollEvents",
		"lsp.cancelOperation", "lsp.hostResponse", "lsp.applyEditResponse",
		"lsp.setDetailedDiagnostics", "lsp.hostNotify", "lsp.functionRequest",
		"lsp.pluginServerRequest", "lsp.pluginServerNotify", "lsp.updateWorkspaceConfiguration",
		"lsp.syncDocument", "lsp.saveDocument", "lsp.closeDocument", "lsp.request",
		"lsp.buildRequest", "lsp.toolchainRequest", "lsp.vcsRequest",
	}
	check := func(ctx context.Context, phase string, connected bool) {
		t.Helper()
		for _, command := range messages {
			if payloadOnlyCommands[command] {
				t.Fatalf("%s depends on the server session, not just its payload", command)
			}
			if wire, owner, session, err := remoteWorkspaceRequest(ctx, command); wire != nil || owner != nil || session != nil || err != nil {
				t.Fatalf("%s (%s) = %+v, %v, %v, %v, want session-only routing", command, phase, wire, owner, session, err)
			}
		}
		for _, command := range []string{"lsp.startServer", "debug.createSession", "debug.adapters.executablePlan", "debug.adapters.startArguments"} {
			wire, owner, session, err := remoteWorkspaceRequest(ctx, command)
			if connected {
				if wire == nil || wire.SessionID != "session-7" || owner != binding || session == nil || session.id != "session-7" || err != nil {
					t.Fatalf("%s (%s) = %+v, %v, %v, %v, want current binding", command, phase, wire, owner, session, err)
				}
				continue
			}
			var coreErr *Error
			if wire != nil || owner != nil || session != nil || !errors.As(err, &coreErr) || coreErr.Code != CodeConnectionClosed {
				t.Fatalf("%s (%s) = %+v, %v, %v, %v, want connection_closed", command, phase, wire, owner, session, err)
			}
		}
	}
	check(ctx, "detached", false)
	binding.Attach("session-7")
	captured := binding.CaptureConnection().Context(ctx)
	check(captured, "connected", true)
	binding.Attach("session-7")
	check(captured, "replaced", false)
	check(ctx, "resumed", true)
	// Exercise the real dispatcher. The unknown server must be rejected by
	// the session registry, without touching or disconnecting the new host.
	err := NewClient().SetDetailedDiagnostics(captured, "missing-language-session", true)
	var coreErr *Error
	if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest || binding.SessionID() != "session-7" {
		t.Fatalf("unknown server = %v, current session %q", err, binding.SessionID())
	}
}

func TestPlanPluginUninstallFromRemoteWindow(t *testing.T) {
	const pluginID = "dev.lithe.test.uninstall"
	binding := NewRemoteWorkspace("/cache/remote/repo", "/srv/repo", nil)
	ctx := WithRemoteWorkspace(testContext(t), binding)
	request := PluginLifecycleRequest{
		Installed: []PluginInstalledVersion{{PluginID: pluginID, Version: "1.0.0"}},
		Action:    PluginUninstall, PluginID: pluginID,
	}

	client := NewClient()
	for _, name := range []string{"connected", "disconnected"} {
		t.Run(name, func(t *testing.T) {
			if name == "connected" {
				binding.Attach("remote-window-session")
			} else {
				binding.Detach()
			}
			plan, err := client.PlanPluginLifecycle(ctx, request)
			if err != nil {
				t.Fatal(err)
			}
			if plan.Rejection != "" || len(plan.Steps) == 0 || plan.Steps[0].Kind != PluginStopPrograms {
				t.Fatalf("uninstall plan = %+v, want the plugin's programs stopped first", plan)
			}
		})
	}
}

// Closing every session ends the process's remote development: Core then refuses to connect.
// It runs in a child process, since the refusal lasts as long as the process.
func TestRemoteCloseAllRefusesLaterConnections(t *testing.T) {
	if os.Getenv("LITHE_TEST_REMOTE_CLOSE_ALL") == "1" {
		client := NewClient()
		ctx := testContext(t)
		if closed, err := client.RemoteCloseAll(ctx); err != nil || closed != 0 {
			t.Fatalf("closeAll = %d, %v, want nothing to close", closed, err)
		}
		_, err := client.RemoteConnect(ctx, RemoteConnectRequest{
			Connection:    SSHConnection{Host: "devbox"},
			Servers:       shippedTargets,
			ServerVersion: "0.0.0-test",
		})
		var coreErr *Error
		if !errors.As(err, &coreErr) || coreErr.Code != CodeCancelled {
			t.Fatalf("connect after closeAll = %v, want cancelled", err)
		}
		return
	}
	child := exec.CommandContext(testContext(t), os.Args[0], "-test.run=^TestRemoteCloseAllRefusesLaterConnections$", "-test.count=1")
	child.Env = append(os.Environ(), "LITHE_TEST_REMOTE_CLOSE_ALL=1")
	if output, err := child.CombinedOutput(); err != nil {
		t.Fatalf("child: %v\n%s", err, output)
	}
}

// Connecting relays the password question like a probe. A host without a shipped build is
// unsupportedPlatform and gets nothing; a host with one fails with remote_server_invalid, since
// the shipped file cannot be read, and is sent nothing either.
func TestRemoteConnectAsksThroughTheHostAndSendsNoUnreadableBuild(t *testing.T) {
	standInSSH(t)
	client := NewClient()
	var asked atomic.Int32
	prompt := func(challenge GitAuthChallenge) {
		asked.Add(1)
		go func() {
			_, _ = client.RemoteAuthRespond(context.Background(), challenge.RequestID, answerText("s3cret"))
		}()
	}
	connection := SSHConnection{Host: "devbox", User: "dev"}
	var probe RemoteProbeResult
	var probeErr error
	finishesWithin(t, "probe", testDeadline, func() {
		probe, probeErr = client.RemoteProbe(WithGitAuthentication(testContext(t), prompt), connection, nil)
	})
	if probeErr != nil || probe.Host == nil {
		t.Fatalf("probe = %+v, %v", probe, probeErr)
	}
	var result RemoteConnectResult
	var err error
	finishesWithin(t, "connect", testDeadline, func() {
		result, err = client.RemoteConnect(WithGitAuthentication(testContext(t), prompt), RemoteConnectRequest{
			Connection:    connection,
			Servers:       shippedTargets,
			ServerVersion: "0.0.0-test",
		})
	})
	if asked.Load() < 2 {
		t.Fatalf("asked %d times, want the probe's and the connection's password questions; connect = %+v, %v", asked.Load(), result, err)
	}
	shipped := false
	for _, build := range shippedTargets {
		shipped = shipped || build.Target == probe.Host.ServerTarget
	}
	if !shipped {
		if err != nil || result.Status != RemoteProbeUnsupportedPlatform || result.Session != nil {
			t.Fatalf("connect = %+v, %v, want unsupportedPlatform without a session", result, err)
		}
		return
	}
	var coreErr *Error
	if !errors.As(err, &coreErr) || coreErr.Code != CodeRemoteServerInvalid || strings.Contains(coreErr.Details, "/nonexistent") {
		t.Fatalf("connect = %+v, %v, want remote_server_invalid without the path", result, err)
	}
}

// A malformed build is refused before OpenSSH starts.
func TestRemoteConnectRefusesAMalformedBuildBeforeConnecting(t *testing.T) {
	_, err := NewClient().RemoteConnect(testContext(t), RemoteConnectRequest{
		Connection:    SSHConnection{Host: "devbox"},
		Servers:       []RemoteServerBuild{{Target: "x86_64-unknown-linux-musl", Path: "/nonexistent", SHA256: "not-hex"}},
		ServerVersion: "0.0.0-test",
	})
	var coreErr *Error
	if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
		t.Fatalf("connect = %v, want invalid_request", err)
	}
}

// A WSL connection is sent as the wsl field alone, and Core refuses one it cannot run by the field
// it names before wsl.exe starts: so do a request naming both a host and a distribution and one
// naming neither.
func TestRemoteConnectSendsWSLAloneAndCoreRefusesItByField(t *testing.T) {
	wire, err := json.Marshal(RemoteConnectRequest{WSL: &WSLConnection{Distribution: "Ubuntu"}, Servers: []RemoteServerBuild{}})
	if err != nil || strings.Contains(string(wire), `"connection"`) || !strings.Contains(string(wire), `"wsl":{"distribution":"Ubuntu"}`) {
		t.Fatalf("request = %s, %v, want the wsl field without a connection", wire, err)
	}
	if identity := (WSLConnection{Distribution: " Debian ", User: " dev "}).Identity(); identity != "wsl:dev@Debian" {
		t.Fatalf("identity = %q", identity)
	}
	client := NewClient()
	for _, tc := range []struct {
		request       RemoteConnectRequest
		field, reason string
	}{
		{RemoteConnectRequest{WSL: &WSLConnection{Distribution: " "}}, "distribution", "required"},
		{RemoteConnectRequest{WSL: &WSLConnection{Distribution: "-d"}}, "distribution", "invalid"},
		{RemoteConnectRequest{WSL: &WSLConnection{Distribution: "Ubuntu", User: "a b"}}, "user", "invalid"},
		{RemoteConnectRequest{Connection: SSHConnection{Host: "devbox"}, WSL: &WSLConnection{Distribution: "Ubuntu"}}, "wsl", "invalid"},
		{RemoteConnectRequest{}, "connection", "required"},
	} {
		tc.request.Servers, tc.request.ServerVersion = shippedTargets, "0.0.0-test"
		_, err := client.RemoteConnect(testContext(t), tc.request)
		if field, reason, ok := RemoteConnectionFieldError(err); !ok || field != tc.field || reason != tc.reason {
			t.Fatalf("connect refused %q %q (%v), want %q %q", field, reason, ok, tc.field, tc.reason)
		}
	}
}

// Outside Windows there is no WSL: the listing says so without running anything.
func TestRemoteListWSLDistributionsIsUnavailableOutsideWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows lists the machine's own distributions")
	}
	listed, err := NewClient().RemoteListWSLDistributions(testContext(t))
	if err != nil || listed.Available || listed.Distributions == nil || len(listed.Distributions) != 0 || listed.Diagnostics != "" {
		t.Fatalf("listing = %+v, %v, want unavailable with an empty list", listed, err)
	}
}

// A container is sent as the container field alone, and Core refuses a malformed one by the field
// it names before the engine starts.
func TestRemoteConnectSendsAContainerAloneAndCoreRefusesItByField(t *testing.T) {
	container := &ContainerConnection{Engine: ContainerEnginePodman, Container: "web"}
	wire, err := json.Marshal(RemoteConnectRequest{Container: container, Servers: []RemoteServerBuild{}})
	if err != nil || strings.Contains(string(wire), `"connection"`) || !strings.Contains(string(wire), `"container":{"engine":"podman","container":"web"}`) {
		t.Fatalf("request = %s, %v, want the container field without a connection", wire, err)
	}
	if identity := (ContainerConnection{Engine: ContainerEngineDocker, Container: " web ", User: " dev "}).Identity(); identity != "docker:dev@web" {
		t.Fatalf("identity = %q", identity)
	}
	client := NewClient()
	for _, tc := range []struct {
		container     ContainerConnection
		field, reason string
	}{
		{ContainerConnection{Engine: ContainerEngineDocker, Container: " "}, "container", "required"},
		{ContainerConnection{Engine: ContainerEngineDocker, Container: "-web"}, "container", "invalid"},
		{ContainerConnection{Engine: ContainerEngineDocker, Container: "web", User: "root;id"}, "user", "invalid"},
	} {
		request := RemoteConnectRequest{Container: &tc.container, Servers: shippedTargets, ServerVersion: "0.0.0-test"}
		_, err := client.RemoteConnect(testContext(t), request)
		if field, reason, ok := RemoteConnectionFieldError(err); !ok || field != tc.field || reason != tc.reason {
			t.Fatalf("connect refused %q %q (%v), want %q %q", field, reason, ok, tc.field, tc.reason)
		}
	}
}

// Listing over a session that is not open is CodeConnectionClosed, and an engine Core does not
// know is refused before anything runs; neither depends on what this machine has installed.
func TestRemoteListContainersNamesTheSessionAndTheEngine(t *testing.T) {
	client := NewClient()
	var coreErr *Error
	if _, err := client.RemoteListContainers(testContext(t), ContainerEngineDocker, "absent"); !errors.As(err, &coreErr) || coreErr.Code != CodeConnectionClosed {
		t.Fatalf("listing over an absent session = %v, want connection_closed", err)
	}
	if _, err := client.RemoteListContainers(testContext(t), "nerdctl", ""); !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
		t.Fatalf("listing with an unknown engine = %v, want invalid_request", err)
	}
}

func TestKeymapImportSourceCommandsPayloadOnlyAndRequestExcluded(t *testing.T) {
	manifest, err := os.ReadFile(contractfixture.Path("fixtures/keymap-import/keymap-import-provider.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	binding := NewRemoteWorkspace("/cache/remote/1/abc/repo", "/srv/repo", nil)
	ctx := WithRemoteWorkspace(testContext(t), binding)
	client := NewClient()

	if _, err := client.PlanKeymapImportSources(ctx, manifest, "first"); err != nil {
		t.Fatalf("PlanKeymapImportSources with unattached remote workspace failed: %v", err)
	}
	if _, err := client.DecodeKeymapImport(ctx, []string{"find-next"}, json.RawMessage(`{"bindings":[{"commandID":"find-next","keys":[]}]}`)); err != nil {
		t.Fatalf("DecodeKeymapImport with unattached remote workspace failed: %v", err)
	}
	_, err = client.RequestPluginKeymapImport(ctx, PluginKeymapImportRequest{
		SessionID:  "missing",
		ProviderID: "first",
		SnapshotID: "snap-1",
	})
	var coreErr *Error
	if !errors.As(err, &coreErr) || coreErr.Code != CodeConnectionClosed {
		t.Fatalf("RequestPluginKeymapImport with unattached remote workspace = %v, want %s", err, CodeConnectionClosed)
	}
}
