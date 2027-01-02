package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/configfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackagetest"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

// serverScriptArgument makes the test binary the interpreter of a tuning script, so the tests
// need no shell or Python on any platform.
const serverScriptArgument = "lithe-server-script-fixture"

// runServerScriptFixture runs the script named by the last argument: "fail", "hang", or a text
// printed with $WORKSPACE, $COUNT (the configured arguments) and $LANGUAGE replaced.
func runServerScriptFixture() {
	if len(os.Args) != 3 || os.Args[1] != serverScriptArgument {
		return
	}
	script, err := os.ReadFile(os.Args[2])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	switch text := strings.TrimSpace(string(script)); text {
	case "fail":
		fmt.Fprintln(os.Stderr, "no environment found")
		os.Exit(3)
	case "hang":
		// The host terminates the interpreter on timeout. Bound its lifetime even
		// if the parent exits before cancelling the command.
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		<-ctx.Done()
		cancel()
	default:
		var input struct {
			Language, Workspace string
			Configuration       struct{ Arguments []string }
		}
		if err := json.NewDecoder(os.Stdin).Decode(&input); err != nil && !errors.Is(err, io.EOF) {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		workspace, err := json.Marshal(input.Workspace)
		if err != nil {
			os.Exit(1)
		}
		fmt.Print(strings.NewReplacer("$WORKSPACE", strings.Trim(string(workspace), `"`), "$COUNT", fmt.Sprint(len(input.Configuration.Arguments)), "$LANGUAGE", input.Language).Replace(text))
	}
	os.Exit(0)
}

// configuringKernel records starts and takes the configuration rules from the real Core.
type configuringKernel struct {
	*fakeKernel
	serverConfigurationKernel
	scriptTimeout int
}

func (k *configuringKernel) PlanServerScript(ctx context.Context, request core.ServerScriptRequest) (core.ServerScriptRun, error) {
	run, err := k.serverConfigurationKernel.PlanServerScript(ctx, request)
	if k.scriptTimeout > 0 {
		run.TimeoutMilliseconds = k.scriptTimeout
	}
	return run, err
}

type serverFixture struct {
	t         *testing.T
	kernel    *configuringKernel
	service   *Service
	workspace string
	program   string
}

func newServerFixture(t *testing.T) *serverFixture {
	t.Helper()
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	kernel := &configuringKernel{
		fakeKernel:                &fakeKernel{started: core.PluginBackendStarted{SessionID: "server-session"}},
		serverConfigurationKernel: core.NewClient(),
	}
	service, err := Open(kernel, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(service.Contexts.CloseAll)
	return &serverFixture{t: t, kernel: kernel, service: service, workspace: t.TempDir(), program: program}
}

// write writes a file of a layer: the document of java for an empty script.
func (f *serverFixture) write(layer, script, text string) {
	f.t.Helper()
	document, err := f.service.ServerDocument(f.t.Context(), layer, f.workspace, "java")
	if script != "" {
		document, err = f.service.ServerScript(f.t.Context(), layer, f.workspace, script)
	}
	if err != nil {
		f.t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(document.Path()), 0o700); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(document.Path(), []byte(text), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

// custom is a document that selects a server of the user's own.
func (f *serverFixture) custom(program string, script []string) string {
	entry := map[string]any{
		"displayName": "Mine", "command": program, "arguments": []string{"--stdio"},
		"environment": map[string]string{"MODE": "test"}, "initializationOptions": map[string]any{"a": 1},
	}
	if script != nil {
		entry["script"] = map[string]any{"path": "scripts/tune", "command": script}
	}
	data, err := json.Marshal(map[string]any{"server": "mine", "servers": map[string]any{"mine": entry}})
	if err != nil {
		f.t.Fatal(err)
	}
	return string(data)
}

func (f *serverFixture) start(entries []pluginmanager.Entry, change func(*BackendRequest)) (*LanguageSession, error) {
	f.t.Helper()
	opened := f.service.Contexts.OpenWithTrust(f.workspace, true)
	request := BackendRequest{WorkingDirectory: f.workspace, Context: opened.ContextRef, Architecture: core.PluginArchitecture(), ProjectCodeAllowed: true}
	if change != nil {
		change(&request)
	}
	return f.service.StartLanguageServer(f.t.Context(), entries, "java", request)
}

func (f *serverFixture) started() core.PluginBackendStart {
	f.t.Helper()
	if len(f.kernel.languageStarts) != 1 {
		f.t.Fatalf("starts = %d, want 1", len(f.kernel.languageStarts))
	}
	return f.kernel.languageStarts[0]
}

// A server of the user's own needs no plugin: the configuration is its whole command line, and
// the script's answer, computed from what it was given, wins over it.
func TestCustomServerStartsWithItsScript(t *testing.T) {
	f := newServerFixture(t)
	f.write(core.ServerLayerProject, "", f.custom(f.program, []string{f.program, serverScriptArgument}))
	f.write(core.ServerLayerProject, "scripts/tune", `{"arguments":["--stdio","$LANGUAGE","$COUNT"],"workspaceConfiguration":{"root":"$WORKSPACE"}}`)
	session, err := f.start(nil, nil)
	if err != nil || session == nil {
		t.Fatalf("start: %v, %v", session, err)
	}
	if session.ConfigurationIssue != nil || session.PluginName != "Mine" || session.ServerKey != "mine" || session.Script != "scripts/tune" {
		t.Fatalf("session = %+v, issue = %v", session, session.ConfigurationIssue)
	}
	got := f.started()
	if got.ExecutablePath != f.program || !reflect.DeepEqual(got.Arguments, []string{"--stdio", "java", "1"}) || got.Environment["MODE"] != "test" {
		t.Fatalf("start = %+v", got)
	}
	var configuration struct{ Root string }
	if err := json.Unmarshal(got.WorkspaceConfiguration, &configuration); err != nil || configuration.Root != f.workspace {
		t.Fatalf("workspace configuration = %s, %v", got.WorkspaceConfiguration, err)
	}
	if len(got.HostServices) != 0 {
		t.Fatalf("a server without a plugin got host services: %v", got.HostServices)
	}
}

// A failed script never stops the server: it starts as configured and says what failed.
func TestFailedServerScriptStartsTheServerUntuned(t *testing.T) {
	for _, tc := range []struct {
		name, script, detail string
		interpreter          []string
		timeout              int
		is                   error
	}{
		{name: "exit code", script: "fail", detail: "no environment found"},
		{name: "not JSON", script: "hello"},
		{name: "time limit", script: "hang", timeout: 200, is: context.DeadlineExceeded},
		{name: "missing", is: os.ErrNotExist},
		{name: "no interpreter", script: "{}", interpreter: []string{}, is: ErrScriptInterpreter},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newServerFixture(t)
			f.kernel.scriptTimeout = tc.timeout
			interpreter := tc.interpreter
			if interpreter == nil {
				interpreter = []string{f.program, serverScriptArgument}
			}
			f.write(core.ServerLayerLocal, "", f.custom(f.program, interpreter))
			if tc.script != "" {
				f.write(core.ServerLayerLocal, "scripts/tune", tc.script)
			}
			session, err := f.start(nil, nil)
			if err != nil || session == nil {
				t.Fatalf("start: %v, %v", session, err)
			}
			var failure *ScriptError
			if !errors.As(session.ConfigurationIssue, &failure) || !strings.Contains(failure.Detail, tc.detail) || session.Script != "" {
				t.Fatalf("issue = %v, script = %q", session.ConfigurationIssue, session.Script)
			}
			if tc.detail != "" && strings.Contains(failure.Error(), tc.detail) {
				t.Fatal("raw script stderr reached the log message")
			}
			if tc.is != nil && !errors.Is(failure, tc.is) {
				t.Fatalf("issue = %v, want %v", failure, tc.is)
			}
			if got := f.started(); !reflect.DeepEqual(got.Arguments, []string{"--stdio"}) {
				t.Fatalf("arguments = %v", got.Arguments)
			}
		})
	}
}

// An untrusted project's documents are not read, and the user's own server does not run there
// either, since it starts as soon as a file opens.
func TestUntrustedProjectStartsNoConfiguredProgram(t *testing.T) {
	untrusted := func(request *BackendRequest) { request.ProjectCodeAllowed = false }
	t.Run("project", func(t *testing.T) {
		f := newServerFixture(t)
		f.write(core.ServerLayerProject, "", f.custom(f.program, nil))
		if session, err := f.start(nil, untrusted); err != nil || session != nil {
			t.Fatalf("the project chose a server without trust: %+v, %v", session, err)
		}
	})
	t.Run("revoked during startup", func(t *testing.T) {
		f := newServerFixture(t)
		f.write(core.ServerLayerProject, "", f.custom(f.program, nil))
		session, err := f.start(nil, func(request *BackendRequest) {
			request.ProviderSelected = func(string, string) { f.service.Contexts.SetTrusted(f.workspace, false) }
		})
		if session != nil || !core.IsLaunchUntrustedWorkspace(err) || len(f.kernel.languageStarts) > 0 {
			t.Fatalf("started after trust was revoked: session = %+v, err = %v", session, err)
		}
	})
	t.Run("global", func(t *testing.T) {
		f := newServerFixture(t)
		f.write(core.ServerLayerGlobal, "", f.custom(f.program, nil))
		if session, err := f.start(nil, untrusted); session != nil || !core.IsLaunchUntrustedWorkspace(err) {
			t.Fatalf("session = %+v, err = %v", session, err)
		}
	})
}

// The project can name programs but never bring them.
func TestServerProgramInsideTheProjectIsRefused(t *testing.T) {
	f := newServerFixture(t)
	program := filepath.Join(f.workspace, "bin", filepath.Base(f.program))
	if err := os.MkdirAll(filepath.Dir(program), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(program, []byte("server"), 0o700); err != nil {
		t.Fatal(err)
	}
	f.write(core.ServerLayerProject, "", f.custom(program, nil))
	if session, err := f.start(nil, nil); session != nil || !errors.Is(err, ErrInsideProject) {
		t.Fatalf("session = %+v, err = %v", session, err)
	}
	if len(f.kernel.languageStarts) != 0 {
		t.Fatal("a program of the project ran")
	}
}

// A feature that lives in a plugin's own server gets a clear refusal, not another server.
func TestRequiredPluginServerIsRefusedWhileAnotherIsSelected(t *testing.T) {
	f := newServerFixture(t)
	f.write(core.ServerLayerGlobal, "", f.custom(f.program, nil))
	entries := []pluginmanager.Entry{serverPackage(t, "1.0.0", true, "java")}
	session, err := f.start(entries, func(request *BackendRequest) { request.RequirePlugin = "example" })
	if session != nil || !errors.Is(err, ErrServerNotSelected) {
		t.Fatalf("session = %+v, err = %v", session, err)
	}
}

func TestSavingServerDocuments(t *testing.T) {
	if !installedpackagetest.Run(t) {
		return
	}
	preferences, err := store.Open()
	if err != nil {
		t.Fatal(err)
	}
	service, err := Open(core.NewClient(), preferences, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(service.Contexts.CloseAll)
	workspace := t.TempDir()
	global, err := service.ServerDocument(t.Context(), core.ServerLayerGlobal, "", "example")
	if err != nil {
		t.Fatal(err)
	}
	installedpackagetest.Outside(t, global.Path())
	if _, err := service.SaveServerDocument(t.Context(), global, "", "{}"); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	ignore := filepath.Join(workspace, filepath.FromSlash(projectIgnoreFile))
	if err := os.MkdirAll(filepath.Dir(ignore), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ignore, []byte("/run"), 0o600); err != nil {
		t.Fatal(err)
	}
	document, err := service.ServerDocument(ctx, core.ServerLayerLocal, workspace, "java")
	if err != nil || document.Exists() {
		t.Fatalf("document = %+v, %v", document, err)
	}
	if _, err := service.SaveServerDocument(ctx, document, workspace, `{"servers":{"mine":{"comand":"x"}}}`); err == nil {
		t.Fatal("an invalid document was written")
	}
	for _, text := range []string{`{"server":"mine"}`, `{}`} {
		if document, err = service.SaveServerDocument(ctx, document, workspace, text); err != nil {
			t.Fatal(err)
		}
	}
	for layer, want := range map[string]string{core.ServerLayerProject: "java", core.ServerLayerGlobal: "example"} {
		ids, err := service.ConfiguredServerLanguages(layer, workspace)
		if err != nil || len(ids) != 1 || ids[0] != want {
			t.Fatalf("%s languages = %v, %v", layer, ids, err)
		}
	}
	if data, err := os.ReadFile(ignore); err != nil || string(data) != "/run\n/lsp/*.local.json\n" {
		t.Fatalf("ignore file = %q, %v", data, err)
	}
	script, err := service.ServerScript(ctx, core.ServerLayerLocal, workspace, "scripts/tune")
	if err != nil {
		t.Fatal(err)
	}
	if script, err = service.SaveServerDocument(ctx, script, workspace, "not { JSON"); err != nil || script.Text != "not { JSON" {
		t.Fatalf("script = %+v, %v", script, err)
	}
	if err := os.WriteFile(script.Path(), []byte("edited elsewhere"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SaveServerDocument(ctx, script, workspace, "mine"); !errors.Is(err, configfile.ErrConflict) {
		t.Fatalf("a later change was overwritten: %v", err)
	}
	for _, invalid := range []string{"../../outside", "scripts/../example.json", "example.json"} {
		if _, err := service.ServerScript(ctx, core.ServerLayerLocal, workspace, invalid); err == nil {
			t.Fatalf("a script outside .lithe/lsp/scripts was read: %s", invalid)
		}
	}
	if _, err := service.ServerDocument(ctx, core.ServerLayerProject, workspace, "../java"); err == nil {
		t.Fatal("a document outside .lithe/lsp was read")
	}
}
