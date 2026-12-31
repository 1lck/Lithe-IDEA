package pluginservice

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/1lck/Lithe-IDEA/desktop/internal/winpath"
)

func openHostService(t *testing.T) *Service {
	t.Helper()
	service, err := Open(&fakeKernel{}, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	return service
}

func callerContext(plugin string) context.Context {
	return pluginhost.WithCaller(context.Background(), pluginhost.Caller{PluginID: plugin, SessionID: "session-" + plugin})
}

func respond(t *testing.T, service *Service, plugin, method, params string) (json.RawMessage, *pluginhost.Failure) {
	t.Helper()
	return service.HostServices.Respond(callerContext(plugin), pluginhost.MethodPrefix+method, json.RawMessage(params))
}

func hostAPICatalog(t *testing.T) []core.PluginHostAPIMethod {
	t.Helper()
	catalog, err := core.NewClient().DescribePluginHostAPI(t.Context())
	if err != nil {
		t.Fatalf("DescribePluginHostAPI: %v", err)
	}
	return catalog
}

func TestHostServicesGrantWhatIsServed(t *testing.T) {
	service := openHostService(t)
	catalog := hostAPICatalog(t)
	requested := []string{
		"workspace",
		"functions",
		"credentials",
		"tools",
		methodLSRequest,
		"lithe/host/run/start",
		methodKeymapImportListInputs,
		methodKeymapImportReadChunk,
	}
	granted := pluginhost.GrantServices(requested, catalog, service.HostServices)
	if strings.Join(granted, ",") != strings.Join(requested, ",") {
		t.Fatalf("granted = %v, want %v", granted, requested)
	}

	// Missing even one native method blocks the aggregate grant while Core-served grants still pass.
	noop := func(context.Context, json.RawMessage) (json.RawMessage, *pluginhost.Failure) {
		return json.RawMessage(`{}`), nil
	}
	partial := pluginhost.NewServices()
	for _, m := range []string{
		methodListContexts,
		methodGetContext,
		methodCredentialsGet,
		methodCredentialsSet,
	} {
		if err := partial.Register(m, noop); err != nil {
			t.Fatal(err)
		}
	}
	got := pluginhost.GrantServices([]string{"workspace", "credentials", "functions", pluginhost.MethodPrefix + "agents/write"}, catalog, partial)
	want := "functions"
	if strings.Join(got, ",") != want {
		t.Fatalf("partial aggregate granted = %v, want %s", got, want)
	}
}

func TestWorkspaceContextsAreScopedToTheCallingPlugin(t *testing.T) {
	service := openHostService(t)
	root := t.TempDir()
	workspace := service.Contexts.Open(root)
	if again := service.Contexts.Open(root); again.ContextID != workspace.ContextID {
		t.Fatal("opening the same workspace twice made two contexts")
	}

	result, refusal := respond(t, service, "a", "workspace/listContexts", `{}`)
	if refusal != nil {
		t.Fatalf("listContexts: %+v", refusal)
	}
	var listed struct {
		Revision uint64 `json:"revision"`
		Contexts []struct {
			ContextID      string `json:"contextID"`
			StateDirectory string `json:"stateDirectory"`
			Folders        []struct {
				RootID string `json:"rootID"`
				Path   string `json:"path"`
			} `json:"folders"`
		} `json:"contexts"`
	}
	if err := json.Unmarshal(result, &listed); err != nil || len(listed.Contexts) != 1 {
		t.Fatalf("list = %s (%v)", result, err)
	}
	if listed.Contexts[0].StateDirectory != "" {
		t.Fatal("listing contexts created or revealed a state directory")
	}
	if entries, _ := os.ReadDir(pluginpkg.StateRoot(service.Root, "a")); len(entries) != 0 {
		t.Fatalf("listing left directories behind: %v", entries)
	}
	rootA := listed.Contexts[0].Folders[0].RootID

	other, _ := respond(t, service, "b", "workspace/listContexts", `{}`)
	if strings.Contains(string(other), rootA) {
		t.Fatal("two plugins saw the same root ID for one folder")
	}

	reference := `{"context":{"contextID":"` + workspace.ContextID + `","generation":1}}`
	result, refusal = respond(t, service, "a", "workspace/getContext", reference)
	if refusal != nil {
		t.Fatalf("getContext: %+v", refusal)
	}
	var detailed struct {
		StateDirectory string `json:"stateDirectory"`
	}
	_ = json.Unmarshal(result, &detailed)
	pluginRoot := filepath.Join(service.Root, pluginpkg.StateDirectory) + string(filepath.Separator)
	if !strings.HasPrefix(detailed.StateDirectory, pluginRoot) {
		t.Fatalf("state directory %q is outside the plugin storage %q", detailed.StateDirectory, pluginRoot)
	}
	if info, err := os.Stat(detailed.StateDirectory); err != nil || !info.IsDir() {
		t.Fatalf("getContext did not create the state directory: %v", err)
	}

	if result, refusal = respond(t, service, "a", "workspace/getFolders", reference); refusal != nil {
		t.Fatalf("getFolders = %s, %+v", result, refusal)
	}
	// Compare the path the answer names, expanded to its long form: the folder arrives as the
	// 8.3 short name when the environment carries one, which no string search of root matches.
	var folders struct {
		Folders []struct {
			Path string `json:"path"`
		} `json:"folders"`
	}
	if err := json.Unmarshal(result, &folders); err != nil {
		t.Fatalf("getFolders = %s: %v", result, err)
	}
	if len(folders.Folders) != 1 || !winpath.Equal(folders.Folders[0].Path, root) {
		t.Fatalf("getFolders = %s, want the calling plugin's folder %q", result, root)
	}

	stale := `{"context":{"contextID":"` + workspace.ContextID + `","generation":2}}`
	if _, refusal = respond(t, service, "a", "workspace/getContext", stale); refusal == nil || refusal.Code != "plugin.host.contextExpired" {
		t.Fatalf("a stale generation was served: %+v", refusal)
	}
	service.Contexts.Close(root)
	if _, refusal = respond(t, service, "a", "workspace/getFolders", reference); refusal == nil || refusal.Code != "plugin.host.contextExpired" {
		t.Fatalf("a closed context was served: %+v", refusal)
	}
}

// A change of trust reaches the backends as a change of the context, which stays the same one:
// its reference is still good.
func TestWorkspaceContextsCarryTheTrustOfTheWorkspace(t *testing.T) {
	service := openHostService(t)
	root := t.TempDir()
	changes := 0
	service.Contexts.SetObserver(func() { changes++ })
	workspace := service.Contexts.OpenWithTrust(root, true)
	reference := `{"context":{"contextID":"` + workspace.ContextID + `","generation":1}}`
	expect := func(trusted bool, revision uint64, notified int) {
		t.Helper()
		result, refusal := respond(t, service, "a", "workspace/getContext", reference)
		if refusal != nil {
			t.Fatalf("getContext: %+v", refusal)
		}
		var context struct {
			Trusted *bool `json:"trusted"`
		}
		if err := json.Unmarshal(result, &context); err != nil || context.Trusted == nil || *context.Trusted != trusted {
			t.Fatalf("getContext = %s (%v), want trusted %v", result, err, trusted)
		}
		if got := service.Contexts.Revision(); got != revision || changes != notified {
			t.Fatalf("revision %d after %d changes, want %d after %d", got, changes, revision, notified)
		}
	}
	expect(true, 1, 1)
	service.Contexts.SetTrusted(root, false)
	expect(false, 2, 2)
	service.Contexts.SetTrusted(root, false)
	expect(false, 2, 2)
	service.Contexts.SetTrusted(t.TempDir(), true)
	expect(false, 2, 2)
}

func TestSubscriptionDisposeAcceptsAnyID(t *testing.T) {
	service := openHostService(t)
	if result, refusal := respond(t, service, "a", "subscriptions/dispose", `{"subscriptionID":"unknown"}`); refusal != nil || len(result) != 0 {
		t.Fatalf("dispose = %s, %+v", result, refusal)
	}
}

// languageKernel completes forwarded requests from a canned event.
type languageKernel struct {
	fakeKernel
	session *LanguageSession
	event   core.BackendEvent
	seen    []string
}

func (k *languageKernel) PluginServerRequest(_ context.Context, session, operation, plugin, server, method string, _ json.RawMessage, _ int) (string, error) {
	k.seen = append(k.seen, session+"|"+plugin+"|"+server+"|"+method)
	event := k.event
	event.OperationID = operation
	go k.session.deliver(event)
	return operation, nil
}

func TestLanguageServerRequestsReachTheOwnedSession(t *testing.T) {
	kernel := &languageKernel{}
	service, err := Open(kernel, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	workspace := service.Contexts.Open(t.TempDir())
	session := &LanguageSession{
		PluginID: "a", LanguageID: "java", ContextID: workspace.ContextID, ContextGeneration: workspace.Generation,
		Session: pluginbackend.Session{ID: "ls-1"},
	}
	service.registerLanguageSession(session)
	kernel.session = session
	reference := `"context":{"contextID":"` + workspace.ContextID + `","generation":1},"serverID":"java"`

	kernel.event = core.BackendEvent{Type: "requestCompleted", Result: json.RawMessage(`{"value":{"ok":true}}`)}
	result, refusal := respond(t, service, "a", "languageServer/request", `{`+reference+`,"method":"workspace/executeCommand"}`)
	if refusal != nil || string(result) != `{"value":{"ok":true}}` {
		t.Fatalf("request = %s, %+v", result, refusal)
	}
	if len(kernel.seen) != 1 || kernel.seen[0] != "ls-1|a|java|workspace/executeCommand" {
		t.Fatalf("seen = %v", kernel.seen)
	}

	kernel.event = core.BackendEvent{Type: "requestCompleted", Error: json.RawMessage(`{"code":"plugin.host.methodNotDeclared","message":"no","details":{"x":1}}`)}
	_, refusal = respond(t, service, "a", "languageServer/request", `{`+reference+`,"method":"textDocument/hover"}`)
	if refusal == nil || refusal.Code != "plugin.host.methodNotDeclared" || string(refusal.Details) != `{"x":1}` {
		t.Fatalf("Core's refusal was not relayed unchanged: %+v", refusal)
	}

	if _, refusal = respond(t, service, "b", "languageServer/request", `{`+reference+`,"method":"x"}`); refusal == nil || refusal.Code != "plugin.host.foreignContribution" {
		t.Fatalf("another plugin reached the server: %+v", refusal)
	}
	missing := strings.Replace(reference, `"serverID":"java"`, `"serverID":"kotlin"`, 1)
	if _, refusal = respond(t, service, "a", "languageServer/request", `{`+missing+`,"method":"x"}`); refusal == nil || refusal.Code != "plugin.host.languageServerUnavailable" {
		t.Fatalf("a missing server was served: %+v", refusal)
	}

	if result, refusal = respond(t, service, "a", "languageServer/setStatus", `{`+reference+`,"state":"preparing","message":"Importing"}`); refusal != nil || string(result) != `{}` {
		t.Fatalf("setStatus = %s, %+v", result, refusal)
	}
	if status := session.Status(); status.State != "preparing" || status.Message != "Importing" {
		t.Fatalf("status = %+v", status)
	}

	// A stopped server fails the requests still waiting, like a crashed process.
	waiting := make(chan *pluginhost.Failure, 1)
	kernel.event = core.BackendEvent{}
	kernel.session = &LanguageSession{}
	go func() {
		_, failed := respond(t, service, "a", "languageServer/request", `{`+reference+`,"method":"slow"}`)
		waiting <- failed
	}()
	time.Sleep(50 * time.Millisecond)
	session.end()
	select {
	case failed := <-waiting:
		if failed == nil || failed.Code != "plugin.host.languageServerUnavailable" {
			t.Fatalf("a request survived the server: %+v", failed)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a request kept waiting after the server stopped")
	}
}

func TestLanguageStateAndNotificationsReachTheBackend(t *testing.T) {
	kernel := &notifyKernel{}
	service, err := Open(kernel, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	backend := &BackendSession{
		host: service.Host, PluginID: "a", ready: true,
		Session: pluginbackend.Session{ID: "backend-1", Granted: []string{methodLSRequest}},
		done:    make(chan struct{}), changed: make(chan struct{}),
	}
	service.Host.sessions["a"] = backend
	session := &LanguageSession{PluginID: "a", LanguageID: "java", ContextID: "w-1", ContextGeneration: 1, Generation: 3}

	service.observeLanguage(session, core.BackendEvent{Type: "stateChanged", State: "ready"})
	service.observeLanguage(session, core.BackendEvent{Type: "stateChanged", State: "ready"})
	service.observeLanguage(session, core.BackendEvent{Type: "pluginServerNotification", Result: json.RawMessage(`{"serverID":"java","method":"language/status","params":{"type":"Started"}}`)})
	service.observeLanguage(session, core.BackendEvent{Type: "stateChanged", State: "failed"})

	want := []string{
		`backend-1 lithe/host/languageServer/didChangeState {"context":{"contextID":"w-1","generation":1},"generation":3,"serverID":"java","state":"running"}`,
		`backend-1 lithe/host/languageServer/didReceiveNotification {"context":{"contextID":"w-1","generation":1},"generation":3,"method":"language/status","params":{"type":"Started"},"serverID":"java"}`,
		`backend-1 lithe/host/languageServer/didChangeState {"context":{"contextID":"w-1","generation":1},"generation":3,"serverID":"java","state":"crashed"}`,
	}
	if strings.Join(kernel.sent, "\n") != strings.Join(want, "\n") {
		t.Fatalf("sent:\n%s\nwant:\n%s", strings.Join(kernel.sent, "\n"), strings.Join(want, "\n"))
	}
}

type notifyKernel struct {
	fakeKernel
	mu   sync.Mutex
	sent []string
}

func (k *notifyKernel) SendPluginHostNotification(_ context.Context, session, method string, params json.RawMessage) (bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.sent = append(k.sent, session+" "+method+" "+string(params))
	return true, nil
}

func TestBackendCallWaitsForTheFunctionAndItsCompletion(t *testing.T) {
	kernel := &callKernel{}
	service, err := Open(kernel, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	backend := &BackendSession{
		host: service.Host, PluginID: "a",
		Session:   pluginbackend.Session{ID: "backend-1"},
		functions: map[string]bool{}, waiters: map[string]chan core.BackendEvent{},
		done: make(chan struct{}), changed: make(chan struct{}),
	}
	kernel.backend = backend

	type outcome struct {
		value json.RawMessage
		err   error
	}
	done := make(chan outcome, 1)
	go func() {
		value, err := backend.Call(context.Background(), "java.resolveLaunch", json.RawMessage(`{"resolveParams":{}}`), json.RawMessage(`{"contextID":"w-1","generation":1}`), time.Second)
		done <- outcome{value, err}
	}()
	select {
	case <-done:
		t.Fatal("the call ran before the backend was ready and had registered the function")
	case <-time.After(100 * time.Millisecond):
	}
	backend.observe(core.BackendEvent{Type: "stateChanged", State: "ready"})
	backend.observe(core.BackendEvent{Type: "functionsChanged", Result: json.RawMessage(`{"functions":["java.resolveLaunch"],"removed":[]}`)})
	select {
	case got := <-done:
		if got.err != nil || string(got.value) != `{"executable":{}}` {
			t.Fatalf("call = %s, %v", got.value, got.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the call never completed")
	}
	if kernel.context != `{"contextID":"w-1","generation":1}` {
		t.Fatalf("the call did not carry the workspace context: %s", kernel.context)
	}
}

type callKernel struct {
	fakeKernel
	backend *BackendSession
	context string
}

func (k *callKernel) InvokePluginFunctionInContext(_ context.Context, _, operation, _, _ string, _, workspaceContext json.RawMessage, _ int) (string, error) {
	k.context = string(workspaceContext)
	go k.backend.observe(core.BackendEvent{Type: "requestCompleted", OperationID: operation, Result: json.RawMessage(`{"value":{"executable":{}}}`)})
	return operation, nil
}

func TestCredentialsHandlersUseThePluginNamespace(t *testing.T) {
	service := openHostService(t)
	backend := &memoryCredentials{items: map[string]string{}}
	service.Credentials = credentials.New(backend)

	if _, refusal := respond(t, service, "a", "credentials/set", `{"key":"db.main","secret":"s3cret"}`); refusal != nil {
		t.Fatalf("set: %+v", refusal)
	}
	result, refusal := respond(t, service, "a", "credentials/get", `{"key":"db.main"}`)
	if refusal != nil || string(result) != `{"secret":"s3cret"}` {
		t.Fatalf("get = %s %+v", result, refusal)
	}
	if result, refusal := respond(t, service, "b", "credentials/get", `{"key":"db.main"}`); refusal != nil || result != nil {
		t.Fatalf("another plugin read the secret: %s %+v", result, refusal)
	}
	if _, refusal := respond(t, service, "a", "credentials/get", `{"key":"db.main","extra":1}`); refusal == nil || refusal.Code != CodeInvalidParams {
		t.Fatalf("unknown param: %+v", refusal)
	}
	if _, refusal := respond(t, service, "a", "credentials/delete", `{"key":"db.main"}`); refusal != nil {
		t.Fatalf("delete: %+v", refusal)
	}
	if _, refusal := respond(t, service, "a", "credentials/delete", `{"key":"db.main"}`); refusal != nil {
		t.Fatalf("deleting twice: %+v", refusal)
	}
	if result, _ := respond(t, service, "a", "credentials/get", `{"key":"db.main"}`); result != nil {
		t.Fatalf("still present: %s", result)
	}
	for _, item := range backend.log {
		if strings.Contains(item, "s3cret") {
			t.Fatalf("a secret reached a log: %q", item)
		}
	}
}

type memoryCredentials struct {
	items map[string]string
	log   []string
}

func (m *memoryCredentials) Get(service, account string) (string, error) {
	if v, ok := m.items[service+"|"+account]; ok {
		return v, nil
	}
	return "", credentials.ErrNotFound
}
func (m *memoryCredentials) Set(service, account, secret string) error {
	m.items[service+"|"+account] = secret
	return nil
}
func (m *memoryCredentials) Delete(service, account string) error {
	delete(m.items, service+"|"+account)
	return nil
}

// pluginhostGrant is what a launch plan asking for these methods is granted.
func pluginhostGrant(t *testing.T, service *Service, methods ...string) []string {
	t.Helper()
	return pluginhost.GrantServices(methods, hostAPICatalog(t), service.HostServices)
}

func TestRemoteWorkspaceHostPathsKeepNativeAndRemotePathsSeparate(t *testing.T) {
	service := openHostService(t)
	if err := service.AttachWorkbench(&fakeWorkbench{}); err != nil {
		t.Fatal(err)
	}
	service.Contexts.SetObserver(nil)
	placeholder := filepath.Join(t.TempDir(), "placeholder")
	const hostPath = "/home/dev/project"
	const plugin = "dev.lithe.test.remote-metadata"
	workspace := service.Contexts.OpenRemote(core.NewRemoteWorkspace(placeholder, hostPath, nil), "project", "c-build",
		core.RemotePlatform{OS: "linux", Arch: "arm64"}, nil)
	t.Cleanup(service.Contexts.CloseAll)
	ref, err := json.Marshal(workspace.ContextRef)
	if err != nil {
		t.Fatal(err)
	}
	params := `{"context":` + string(ref) + `}`
	rootID := service.Contexts.RootID(plugin, placeholder)
	for _, request := range []struct{ method, params string }{
		{"workspace/listContexts", "{}"},
		{"workspace/getContext", params},
		{"workspace/getFolders", params},
	} {
		result, refusal := respond(t, service, plugin, request.method, request.params)
		if refusal != nil || strings.Contains(string(result), hostPath) || strings.Contains(string(result), "placeholder") || strings.Contains(string(result), `"path"`) {
			t.Fatalf("%s = %s, %+v", request.method, result, refusal)
		}
		if !strings.Contains(string(result), rootID) {
			t.Fatalf("%s omitted the plugin's root ID: %s", request.method, result)
		}
		if request.method != "workspace/getFolders" && !strings.Contains(string(result), `"authority":{"kind":"remote","id":"c-build","platform":{"os":"linux","arch":"arm64"}}`) {
			t.Fatalf("%s omitted the remote authority: %s", request.method, result)
		}
	}
	for _, selection := range []string{"", `,"rootIDs":["` + rootID + `"]`} {
		result, refusal := respond(t, service, plugin, "workspace/getHostPaths", `{"context":`+string(ref)+selection+`}`)
		want := `{"folders":[{"rootID":"` + rootID + `","hostPath":"` + hostPath + `"}]}`
		if refusal != nil || string(result) != want {
			t.Fatalf("getHostPaths = %s, %+v, want %s", result, refusal, want)
		}
	}
	_, refusal := respond(t, service, "dev.lithe.test.other", "workspace/getHostPaths",
		`{"context":`+string(ref)+`,"rootIDs":["`+rootID+`"]}`)
	if refusal == nil || refusal.Code != CodeNotFound {
		t.Fatalf("foreign root refusal = %+v", refusal)
	}

	_, refusal = respond(t, service, plugin, "editor/open", params)
	if refusal == nil || refusal.Code != codeAuthorityUnsupported {
		t.Fatalf("editor/open refusal = %+v, want authorityUnsupported", refusal)
	}
	for _, method := range []string{"debug/start", "run/start"} {
		_, refusal := respond(t, service, plugin, method, params)
		if refusal == nil || refusal.Code != CodeRemoteDisconnected {
			t.Fatalf("%s on the disconnected workspace = %+v, want remoteDisconnected", method, refusal)
		}
	}
	_, refusal = respond(t, service, plugin, "terminal/create",
		`{"context":`+string(ref)+`,"executable":"/usr/bin/printf"}`)
	if refusal == nil || refusal.Code != CodeRemoteDisconnected {
		t.Fatalf("terminal/create on the disconnected workspace = %+v, want remoteDisconnected", refusal)
	}
	if roots := service.Contexts.workspaceRoots(); len(roots) != 0 {
		t.Fatalf("native runtime discovery received remote roots: %v", roots)
	}
	service.Contexts.Close(placeholder)
	_, refusal = respond(t, service, plugin, "workspace/getHostPaths", params)
	if refusal == nil || refusal.Code != CodeContextExpired {
		t.Fatalf("closed context refusal = %+v", refusal)
	}
	local := service.Contexts.Open(t.TempDir())
	ref, err = json.Marshal(local.ContextRef)
	if err != nil {
		t.Fatal(err)
	}
	_, refusal = respond(t, service, plugin, "workspace/getHostPaths", `{"context":`+string(ref)+`}`)
	if refusal == nil || refusal.Code != codeAuthorityUnsupported {
		t.Fatalf("local context refusal = %+v", refusal)
	}
}
