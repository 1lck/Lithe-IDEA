package pluginservice

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

type workflowWindow struct {
	*fakeWorkbench
	mu           sync.Mutex
	progress     ProgressUpdate
	released     []string
	views        []PluginViewRequest
	shown        []string
	answer       string
	answerErr    error
	staged       []int
	repositories []GitRepository
	blockOutput  bool
	entered      chan struct{}
}

func (*workflowWindow) QuickInput(context.Context, string, QuickInput) (*QuickResult, error) {
	return nil, nil
}
func (*workflowWindow) OpenPreview(context.Context, string, PreviewRequest) (PreviewResult, error) {
	return PreviewResult{}, nil
}
func (*workflowWindow) ShowTextDiff(context.Context, string, DiffRequest) error { return nil }
func (w *workflowWindow) OpenPluginView(_ context.Context, _ string, request PluginViewRequest) error {
	w.mu.Lock()
	w.views = append(w.views, request)
	w.mu.Unlock()
	return nil
}
func (w *workflowWindow) ShowPluginToolWindow(_ context.Context, root, pluginID, windowID string) error {
	return w.show(root, pluginID, windowID)
}
func (w *workflowWindow) ShowPluginWindow(_ context.Context, pluginID, windowID string) error {
	return w.show("", pluginID, windowID)
}
func (w *workflowWindow) show(root, pluginID, windowID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.shown = append(w.shown, root+"|"+pluginID+"|"+windowID)
	return w.answerErr
}
func (w *workflowWindow) StagedChanges(_ context.Context, _ string, maximumCharacters int) (json.RawMessage, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.staged = append(w.staged, maximumCharacters)
	if w.answerErr != nil {
		return nil, w.answerErr
	}
	return json.RawMessage(`{"repositories":[],"token":"t"}`), nil
}
func (w *workflowWindow) GitRepositories(context.Context, string) ([]GitRepository, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.repositories, w.answerErr
}
func (w *workflowWindow) UpdateOutput(ctx context.Context, _ string, _ OutputUpdate) error {
	if w.blockOutput {
		close(w.entered)
		<-ctx.Done() // Request and test deadlines bound the simulated window wait.
		return ctx.Err()
	}
	return nil
}
func (w *workflowWindow) UpdateProgress(_ context.Context, _ string, update ProgressUpdate) error {
	w.mu.Lock()
	w.progress = update
	w.mu.Unlock()
	return nil
}
func (*workflowWindow) UpdateStatus(context.Context, string, StatusUpdate) error { return nil }
func (*workflowWindow) UpdateDirectoryTypes(context.Context, string, DirectoryTypesUpdate) error {
	return nil
}
func (*workflowWindow) UpdateDirectoryMarks(context.Context, string, DirectoryMarksUpdate) error {
	return nil
}
func (*workflowWindow) ReadClipboard(context.Context) (string, error) { return "", nil }
func (*workflowWindow) WriteClipboard(context.Context, string) error  { return nil }
func (*workflowWindow) RevealResource(context.Context, string) error  { return nil }
func (*workflowWindow) OpenBrowserResource(context.Context, string, string, string) (bool, error) {
	return false, nil
}
func (w *workflowWindow) ReleaseWorkflow(_, kind, id string) {
	w.mu.Lock()
	w.released = append(w.released, kind+":"+id)
	w.mu.Unlock()
}

func workflowService(t *testing.T, window *workflowWindow) (*Service, WorkspaceContext, *notifyKernel) {
	t.Helper()
	if window.fakeWorkbench == nil {
		window.fakeWorkbench = &fakeWorkbench{}
	}
	kernel := &realActionDecoder{notifyKernel: &notifyKernel{}}
	service, workspace := openEditorServiceWith(t, kernel, window)
	runningActionSession(service, "a", "session-a")
	runningActionSession(service, "b", "session-b")
	t.Cleanup(func() {
		service.Contexts.CloseAll()
		if service.workflow.transport != nil {
			service.workflow.transport.CloseIdleConnections()
		}
	})
	return service, workspace, kernel.notifyKernel
}

func TestWorkflowProgressOwnershipCancellationAndContextCleanup(t *testing.T) {
	window := &workflowWindow{}
	service, workspace, kernel := workflowService(t, window)
	result, refusal := respond(t, service, "a", "progress/create", `{`+contextJSONOf(workspace)+`,"title":"Import","cancellable":true}`)
	if refusal != nil {
		t.Fatal(refusal)
	}
	var created struct{ ProgressID, SubscriptionID string }
	if err := json.Unmarshal(result, &created); err != nil || created.ProgressID == "" || created.ProgressID != created.SubscriptionID {
		t.Fatalf("create=%s, %v", result, err)
	}
	params := `{` + contextJSONOf(workspace) + `,"progressID":"` + created.ProgressID + `","percentage":25}`
	if _, refusal := respond(t, service, "b", "progress/report", params); refusal == nil || refusal.Code != CodeNotFound {
		t.Fatalf("foreign report=%+v", refusal)
	}
	window.progress.Cancel()
	window.progress.Cancel()
	kernel.mu.Lock()
	notifications := append([]string(nil), kernel.sent...)
	kernel.mu.Unlock()
	if len(notifications) != 1 || !strings.Contains(notifications[0], `"cancelled":true`) {
		t.Fatalf("cancel notifications=%v", notifications)
	}
	if _, refusal := respond(t, service, "a", "progress/report", params); refusal == nil || refusal.Code != pluginhost.CodeCancelled {
		t.Fatalf("cancelled report=%+v", refusal)
	}
	service.Contexts.Close(workspace.Path)
	if len(window.released) != 1 || window.released[0] != "progress:"+created.ProgressID {
		t.Fatalf("released=%v", window.released)
	}
	if len(service.workflow.byID) != 0 {
		t.Fatal("context retained workflow resources")
	}
}

func TestWorkflowClosingContextCancelsNativeCreationWithoutWaitingForWindow(t *testing.T) {
	window := &workflowWindow{blockOutput: true, entered: make(chan struct{})}
	service, workspace, _ := workflowService(t, window)
	ctx, cancel := context.WithTimeout(callerContext("a"), 3*time.Second)
	defer cancel()
	done := make(chan *pluginhost.Failure, 1)
	go func() {
		_, refusal := service.HostServices.Respond(ctx, "lithe/host/output/create", json.RawMessage(`{`+contextJSONOf(workspace)+`,"name":"Build"}`))
		done <- refusal
	}()
	select {
	case <-window.entered:
	case <-ctx.Done():
		t.Fatal("native creation did not start")
	}
	closed := make(chan struct{})
	go func() { service.Contexts.Close(workspace.Path); close(closed) }()
	select {
	case <-closed:
	case <-ctx.Done():
		t.Fatal("context close waited for the native window")
	}
	select {
	case refusal := <-done:
		if refusal == nil || refusal.Code != pluginhost.CodeCancelled {
			t.Fatalf("cancel=%+v", refusal)
		}
	case <-ctx.Done():
		t.Fatal("native creation did not terminate")
	}
	if len(service.workflow.byID) != 0 {
		t.Fatal("failed creation leaked a handle")
	}
}

func TestWorkflowHTTPRedirectBinaryBudgetAndContextCancellation(t *testing.T) {
	window := &workflowWindow{}
	service, workspace, _ := workflowService(t, window)
	var redirected atomic.Int32
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			w.Header().Set("Location", "/target")
			w.Header().Set("Set-Cookie", "session=private")
			w.WriteHeader(http.StatusFound)
		case "/target":
			redirected.Add(1)
		case "/binary":
			if r.Header.Get("Cookie") != "" {
				t.Error("a cookie leaked between requests")
			}
			_, _ = w.Write([]byte{0xff, 0x00, 0xfe})
		case "/headers":
			w.Header().Set("X-Large", strings.Repeat("h", 20*1024))
		case "/wait":
			close(started)
			select {
			case <-r.Context().Done():
			case <-time.After(4 * time.Second):
				t.Error("request was not cancelled")
			}
		default:
			_, _ = w.Write([]byte("large"))
		}
	}))
	t.Cleanup(server.Close)
	request := func(ctx context.Context, path string, budget int) (json.RawMessage, *pluginhost.Failure) {
		params := mustMarshal(map[string]any{"context": workspace.ContextRef, "url": server.URL + path, "maximumResponseBytes": budget})
		return service.HostServices.Respond(ctx, "lithe/host/network/request", params)
	}
	ctx, cancel := context.WithTimeout(callerContext("a"), 5*time.Second)
	defer cancel()
	result, refusal := request(ctx, "/redirect", 128)
	if refusal != nil || !strings.Contains(string(result), `"status":302`) || redirected.Load() != 0 {
		t.Fatalf("redirect=%s %+v, followed=%d", result, refusal, redirected.Load())
	}
	result, refusal = request(ctx, "/binary", 128)
	if refusal != nil || !strings.Contains(string(result), `"encoding":"base64"`) || !strings.Contains(string(result), `"body":"/wD+"`) {
		t.Fatalf("binary=%s %+v", result, refusal)
	}
	for _, path := range []string{"/body", "/headers"} {
		if _, refusal = request(ctx, path, 2); refusal == nil || refusal.Code != CodeLimitExceeded {
			t.Fatalf("%s budget=%+v", path, refusal)
		}
	}
	done := make(chan *pluginhost.Failure, 1)
	go func() { _, refusal := request(ctx, "/wait?token=private", 128); done <- refusal }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("HTTP request did not start")
	}
	service.Contexts.Close(workspace.Path)
	select {
	case refusal := <-done:
		if refusal == nil || refusal.Code != pluginhost.CodeCancelled || strings.Contains(refusal.Message, "private") {
			t.Fatalf("cancel=%+v", refusal)
		}
	case <-ctx.Done():
		t.Fatal("context closure did not cancel HTTP")
	}
}

func TestWorkflowGrantsOpenViewButNotHostGeneration(t *testing.T) {
	window := &workflowWindow{}
	service, workspace, _ := workflowService(t, window)
	session := service.Host.Running("a")
	session.manifest = []byte(`{"ui":{"toolWindows":[{"id":"dev.lithe.test.workflow.explorer","title":"Explorer"},{"id":"dev.lithe.test.workflow.notes","title":"Notes","processView":{"function":"notes.open","protocol":1}}]}}`)
	granted := pluginhost.GrantServices([]string{"lithe/host/editor/openView", "lithe/host/ai/generate"}, hostAPICatalog(t), service.HostServices)
	if strings.Join(granted, ",") != "lithe/host/editor/openView" {
		t.Fatalf("granted = %v", granted)
	}

	params := mustMarshal(map[string]any{"context": workspace.ContextRef, "viewID": "dev.lithe.test.workflow.explorer", "title": "Notes"})
	result, refusal := respond(t, service, "a", "editor/openView", string(params))
	if refusal != nil || string(result) != `{"opened":true}` {
		t.Fatalf("openView = %s %+v", result, refusal)
	}
	if len(window.views) != 1 || window.views[0] != (PluginViewRequest{PluginID: "a", ViewID: "dev.lithe.test.workflow.explorer", Title: "Notes"}) {
		t.Fatalf("views = %+v", window.views)
	}
	// Only a view the plugin draws in its own process has a tab for each key.
	keyed := func(view string) *pluginhost.Failure {
		_, refusal := respond(t, service, "a", "editor/openView", string(mustMarshal(map[string]any{"context": workspace.ContextRef, "viewID": view, "key": "today"})))
		return refusal
	}
	if refusal := keyed("dev.lithe.test.workflow.explorer"); refusal == nil || refusal.Code != CodeUnsupportedOption || len(window.views) != 1 {
		t.Fatalf("a key for a view the window draws = %+v, views=%d", refusal, len(window.views))
	}
	if refusal := keyed("dev.lithe.test.workflow.notes"); refusal != nil || len(window.views) != 2 || window.views[1] != (PluginViewRequest{PluginID: "a", ViewID: "dev.lithe.test.workflow.notes", Key: "today"}) {
		t.Fatalf("a key for a view of the plugin's process = %+v, views=%+v", refusal, window.views)
	}
	window.views = window.views[:1]
	// A view of another plugin, or a window the plugin never declared, is Core's refusal.
	foreign := mustMarshal(map[string]any{"context": workspace.ContextRef, "viewID": "dev.lithe.test.other.explorer"})
	if _, refusal := respond(t, service, "a", "editor/openView", string(foreign)); refusal == nil || refusal.Code != CodeInvalidParams || len(window.views) != 1 {
		t.Fatalf("undeclared view = %+v, views=%d", refusal, len(window.views))
	}

}

// lithe/host/window/showView names a tool window with its workspace and a window of the application
// without one. Core refuses every other combination before the window sees the request.
func TestWorkflowShowViewDispatch(t *testing.T) {
	window := &workflowWindow{}
	service, workspace, _ := workflowService(t, window)
	service.Host.Running("a").manifest = []byte(`{"ui":{"toolWindows":[{"id":"dev.lithe.test.workflow.palette","title":"Palette"}],"windows":[{"id":"dev.lithe.test.workflow.manager","title":"Manager"}]}}`)
	if granted := pluginhost.GrantServices([]string{"lithe/host/window/showView"}, hostAPICatalog(t), service.HostServices); len(granted) != 1 {
		t.Fatalf("granted = %v", granted)
	}
	show := func(params map[string]any) (string, *pluginhost.Failure) {
		result, refusal := respond(t, service, "a", "window/showView", string(mustMarshal(params)))
		return string(result), refusal
	}
	palette, manager := "dev.lithe.test.workflow.palette", "dev.lithe.test.workflow.manager"
	for _, params := range []map[string]any{
		{"context": workspace.ContextRef, "viewID": palette},
		{"viewID": manager},
	} {
		if result, refusal := show(params); refusal != nil || result != `{"shown":true}` {
			t.Fatalf("showView %v = %s %+v", params, result, refusal)
		}
	}
	if want := workspace.Path + "|a|" + palette + ",|a|" + manager; strings.Join(window.shown, ",") != want {
		t.Fatalf("shown = %v, want %s", window.shown, want)
	}
	for _, params := range []map[string]any{
		{"viewID": palette},
		{"context": workspace.ContextRef, "viewID": manager},
		{"viewID": "dev.lithe.test.other.manager"},
	} {
		if _, refusal := show(params); refusal == nil || refusal.Code != CodeInvalidParams {
			t.Fatalf("showView %v = %+v", params, refusal)
		}
	}
	window.answerErr = &HostError{Code: CodeNotFound, Message: "The plugin does not declare that window."}
	if _, refusal := show(map[string]any{"viewID": manager}); refusal == nil || refusal.Code != CodeNotFound {
		t.Fatalf("a window the workbench cannot show = %+v", refusal)
	}
}

// lithe/host/git/stagedChanges passes the caller's bound to the window and its answer back as it
// is; a bound outside the contract's range never reaches it.
func TestWorkflowStagedChangesDispatch(t *testing.T) {
	window := &workflowWindow{}
	service, workspace, _ := workflowService(t, window)
	granted := pluginhost.GrantServices([]string{"lithe/host/git/stagedChanges"}, hostAPICatalog(t), service.HostServices)
	if strings.Join(granted, ",") != "lithe/host/git/stagedChanges" {
		t.Fatalf("granted = %v", granted)
	}
	for _, extra := range []string{``, `,"maximumCharacters":5000`} {
		result, refusal := respond(t, service, "a", "git/stagedChanges", `{`+contextJSONOf(workspace)+extra+`}`)
		if refusal != nil || string(result) != `{"repositories":[],"token":"t"}` {
			t.Fatalf("staged changes%s = %s %+v", extra, result, refusal)
		}
	}
	if len(window.staged) != 2 || window.staged[1] != 5000 {
		t.Fatalf("bounds = %v", window.staged)
	}
	if _, refusal := respond(t, service, "a", "git/stagedChanges", `{`+contextJSONOf(workspace)+`,"maximumCharacters":1}`); refusal == nil || refusal.Code != CodeInvalidParams || len(window.staged) != 2 {
		t.Fatalf("a bound out of range = %+v, bounds %v", refusal, window.staged)
	}
	window.answerErr = &HostError{Code: codeAuthorityUnsupported, Message: "The workspace is not on this computer."}
	if _, refusal := respond(t, service, "a", "git/stagedChanges", `{`+contextJSONOf(workspace)+`}`); refusal == nil || refusal.Code != codeAuthorityUnsupported {
		t.Fatalf("remote workspace = %+v", refusal)
	}
}

// lithe/host/git/repositories has a grant of its own, leaves out a branch there is none of, and
// answers an empty list outside a repository.
func TestWorkflowGitRepositoriesDispatch(t *testing.T) {
	window := &workflowWindow{}
	service, workspace, _ := workflowService(t, window)
	const method = "lithe/host/git/repositories"
	if granted := pluginhost.GrantServices([]string{method}, hostAPICatalog(t), service.HostServices); strings.Join(granted, ",") != method {
		t.Fatalf("granted = %v", granted)
	}
	ask := func(want string) {
		t.Helper()
		result, refusal := respond(t, service, "a", "git/repositories", `{`+contextJSONOf(workspace)+`}`)
		if refusal != nil || string(result) != want {
			t.Fatalf("repositories = %s %+v, want %s", result, refusal, want)
		}
	}
	ask(`{"repositories":[]}`)
	window.repositories = []GitRepository{{Root: "/work/orders", Branch: "main", Worktrees: []GitCheckout{
		{Root: "/work/orders", Branch: "main"}, {Root: "/work/orders-bisect"},
	}}}
	ask(`{"repositories":[{"root":"/work/orders","branch":"main","worktrees":[{"root":"/work/orders","branch":"main"},{"root":"/work/orders-bisect"}]}]}`)

	if _, refusal := respond(t, service, "a", "git/repositories", `{`+contextJSONOf(workspace)+`,"root":"/elsewhere"}`); refusal == nil || refusal.Code != "plugin.host.unsupportedOption" {
		t.Fatalf("a root of the plugin's choice = %+v", refusal)
	}
	window.answerErr = &HostError{Code: codeAuthorityUnsupported, Message: "The workspace is not on this computer."}
	if _, refusal := respond(t, service, "a", "git/repositories", `{`+contextJSONOf(workspace)+`}`); refusal == nil || refusal.Code != codeAuthorityUnsupported {
		t.Fatalf("remote workspace = %+v", refusal)
	}
}
