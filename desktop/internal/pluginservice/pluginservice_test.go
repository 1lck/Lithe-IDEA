package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

// fakeKernel records what the stack asked Core to do.
type fakeKernel struct {
	pluginFile       func(context.Context, core.PluginFileRequest) (json.RawMessage, error)
	pluginWatch      func(context.Context, core.PluginWatchChangesRequest) (json.RawMessage, error)
	review           core.MarketplaceReview
	reviewErr        error
	reviewManifest   json.RawMessage
	reviewExpected   [2]string
	reviewApproved   []json.RawMessage
	reviewCaps       map[string][]int
	plan             core.PluginBackendPlan
	planErr          error
	started          core.PluginBackendStarted
	startErr         error
	events           [][]core.BackendEvent
	stopErr          error
	destroyErr       error
	hostResponseErr  error
	decoded          []string
	grammarErr       error
	synced           []string
	documentVersion  int64
	semanticRequests []core.PluginSemanticRequest
	languageStarts   []core.PluginBackendStart
	operations       []core.PluginOperation
	recordErr        error
}

func (k *fakeKernel) ReadPluginFile(ctx context.Context, request core.PluginFileRequest) (json.RawMessage, error) {
	if k.pluginFile == nil {
		return nil, &core.Error{Code: core.CodeNotSupported, Message: "no file fixture"}
	}
	return k.pluginFile(ctx, request)
}

func (k *fakeKernel) PluginWatchChanges(ctx context.Context, request core.PluginWatchChangesRequest) (json.RawMessage, error) {
	if k.pluginWatch == nil {
		return nil, &core.Error{Code: core.CodeNotSupported, Message: "no watch fixture"}
	}
	return k.pluginWatch(ctx, request)
}

func (k *fakeKernel) ReadWorkspaceConfiguration(context.Context, string, int64) (*string, error) {
	return nil, &core.Error{Code: core.CodeNotSupported, Message: "no remote settings fixture"}
}

func (k *fakeKernel) ValidatePluginManifest(_ context.Context, manifest json.RawMessage, _ map[string][]int) (json.RawMessage, error) {
	return manifest, nil
}

func (k *fakeKernel) ReviewMarketplaceInstall(_ context.Context, manifest json.RawMessage, expectedID, expectedVersion string, approvedPrograms []json.RawMessage, capabilities map[string][]int) (core.MarketplaceReview, error) {
	k.reviewManifest = manifest
	k.reviewExpected = [2]string{expectedID, expectedVersion}
	k.reviewApproved = approvedPrograms
	k.reviewCaps = capabilities
	return k.review, k.reviewErr
}

func (k *fakeKernel) PlanPluginBackend(context.Context, json.RawMessage, core.PluginBackendDirectories) (core.PluginBackendPlan, error) {
	return k.plan, k.planErr
}

func (k *fakeKernel) PlanPluginLanguageServer(context.Context, json.RawMessage, string, core.PluginBackendDirectories) (core.PluginBackendPlan, error) {
	return k.plan, k.planErr
}

func (k *fakeKernel) PlanLanguageServerStateRetention(ctx context.Context, request core.LanguageServerStateRetentionRequest) ([]string, error) {
	return core.NewClient().PlanLanguageServerStateRetention(ctx, request)
}

func (k *fakeKernel) PlanPluginBuildProvider(context.Context, json.RawMessage, string, core.PluginBackendDirectories) (core.PluginBackendPlan, error) {
	return k.plan, k.planErr
}

func (k *fakeKernel) PlanPluginVcsProvider(context.Context, json.RawMessage, string, core.PluginBackendDirectories) (core.PluginBackendPlan, error) {
	return k.plan, k.planErr
}

func (k *fakeKernel) StartPluginBackend(context.Context, core.PluginBackendStart) (core.PluginBackendStarted, error) {
	return k.started, k.startErr
}

func (k *fakeKernel) StartPluginLanguageServer(_ context.Context, request core.PluginBackendStart) (core.PluginBackendStarted, error) {
	k.languageStarts = append(k.languageStarts, request)
	return k.started, k.startErr
}

func (k *fakeKernel) RecordPluginOperation(_ context.Context, operation core.PluginOperation) error {
	k.operations = append(k.operations, operation)
	return k.recordErr
}

func (k *fakeKernel) WaitBackendEvents(context.Context, string, int) ([]core.BackendEvent, error) {
	if len(k.events) == 0 {
		return nil, nil
	}
	batch := k.events[0]
	k.events = k.events[1:]
	return batch, nil
}

func (k *fakeKernel) StopPluginBackend(context.Context, string, int) (core.PluginBackendStopReceipt, error) {
	if k.stopErr != nil {
		return core.PluginBackendStopReceipt{}, k.stopErr
	}
	return core.PluginBackendStopReceipt{State: "stopped", Disposable: true}, nil
}

func (k *fakeKernel) DestroyPluginBackend(context.Context, string) (core.PluginBackendDestroyReceipt, error) {
	if k.destroyErr != nil {
		return core.PluginBackendDestroyReceipt{}, k.destroyErr
	}
	return core.PluginBackendDestroyReceipt{Destroyed: true, State: "stopped"}, nil
}

func (k *fakeKernel) SetDetailedDiagnostics(context.Context, string, bool) error { return nil }

func (k *fakeKernel) RespondPluginHostRequest(context.Context, string, string, json.RawMessage, *core.PluginHostFailure) error {
	return k.hostResponseErr
}

func (k *fakeKernel) DescribePluginHostAPI(ctx context.Context) ([]core.PluginHostAPIMethod, error) {
	return core.NewClient().DescribePluginHostAPI(ctx)
}

func (k *fakeKernel) AuthorizePluginHostAPI(ctx context.Context, method, service string, grants []string) (core.PluginHostAPIAuthorization, error) {
	return core.NewClient().AuthorizePluginHostAPI(ctx, method, service, grants)
}

func (k *fakeKernel) DecodePluginGrammar(_ context.Context, _ json.RawMessage, languageID, source string) (core.PluginEditorLanguage, error) {
	k.decoded = append(k.decoded, languageID)
	if k.grammarErr != nil {
		return core.PluginEditorLanguage{}, k.grammarErr
	}
	return core.PluginEditorLanguage{
		ID:      languageID,
		Grammar: &core.PluginGrammar{Kind: "textmate", ScopeName: "source." + languageID, Source: source},
	}, nil
}

func (k *fakeKernel) SyncPluginDocument(_ context.Context, request core.PluginDocumentSyncRequest) (core.PluginDocumentSync, error) {
	k.synced = append(k.synced, request.URI)
	k.documentVersion++
	return core.PluginDocumentSync{DocumentVersion: k.documentVersion, Changed: true, URI: request.URI}, nil
}

func (k *fakeKernel) SavePluginDocument(context.Context, string, string, string) (bool, error) {
	return true, nil
}

func (k *fakeKernel) ClosePluginDocument(context.Context, string, string) error { return nil }

func (k *fakeKernel) NotifyPluginWorkspaceFilesChanged(context.Context, string, []core.PluginWorkspaceFileChange) error {
	return nil
}

func (k *fakeKernel) RequestPluginSemantics(_ context.Context, request core.PluginSemanticRequest) (string, error) {
	k.semanticRequests = append(k.semanticRequests, request)
	return "operation-1", nil
}

func (k *fakeKernel) RequestPluginBuild(context.Context, core.PluginBuildProviderRequest) (string, error) {
	return "build-1", nil
}

func (k *fakeKernel) RequestPluginVcs(context.Context, core.PluginVcsRequest) (string, error) {
	return "vcs-1", nil
}

func (k *fakeKernel) CancelPluginOperation(context.Context, string, string) error { return nil }

func TestOpenAssemblesEveryPart(t *testing.T) {
	service, err := Open(&fakeKernel{}, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if service.Manager == nil || service.Installer == nil || service.Backend == nil || service.HostServices == nil {
		t.Fatalf("service = %+v", service)
	}
	if service.Root == "" {
		t.Fatal("the service has no root")
	}
	if versions := service.Capabilities()["languages"]; len(versions) != 1 || versions[0] != 0 {
		t.Fatalf("capabilities = %v", service.Capabilities())
	}
}

func TestOpenRefusesIncompleteAssembly(t *testing.T) {
	cases := map[string]struct {
		kernel      Kernel
		preferences *store.Store
		root        string
	}{
		"no kernel":      {preferences: store.At(t.TempDir()), root: t.TempDir()},
		"no preferences": {kernel: &fakeKernel{}, root: t.TempDir()},
		"relative root":  {kernel: &fakeKernel{}, preferences: store.At(t.TempDir()), root: "plugins"},
		"empty root":     {kernel: &fakeKernel{}, preferences: store.At(t.TempDir())},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Open(tc.kernel, tc.preferences, tc.root); !errors.Is(err, ErrAssembly) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestReviewerAdaptsCoreReview(t *testing.T) {
	kernel := &fakeKernel{review: core.MarketplaceReview{
		ID:          "example",
		Version:     "1.0.0",
		Permissions: []string{"workspace.read"},
		Programs:    []json.RawMessage{json.RawMessage(`{"kind":"runtime"}`)},
		NewPrograms: []json.RawMessage{json.RawMessage(`{"kind":"run"}`)},
	}}
	approved := []json.RawMessage{json.RawMessage(`{"kind":"runtime"}`)}
	review, err := NewReviewer(kernel).ReviewPluginInstall(context.Background(), json.RawMessage(`{"id":"example"}`), "example", "1.0.0", approved)
	if err != nil {
		t.Fatalf("review: %v", err)
	}
	if len(review.Permissions) != 1 || review.Permissions[0] != "workspace.read" {
		t.Fatalf("permissions = %v", review.Permissions)
	}
	if len(review.Programs) != 1 || string(review.Programs[0]) != `{"kind":"runtime"}` {
		t.Fatalf("programs = %s", review.Programs)
	}
	if len(review.NewPrograms) != 1 || string(review.NewPrograms[0]) != `{"kind":"run"}` {
		t.Fatalf("new programs = %s", review.NewPrograms)
	}
	if kernel.reviewExpected != [2]string{"example", "1.0.0"} {
		t.Fatalf("expected = %v", kernel.reviewExpected)
	}
	if len(kernel.reviewApproved) != 1 {
		t.Fatalf("approved = %s", kernel.reviewApproved)
	}
	// The capabilities handed to Core must be the ones this client implements, not
	// what Core could parse.
	if caps := kernel.reviewCaps["languages"]; len(caps) != 1 || caps[0] != 0 {
		t.Fatalf("capabilities = %v", kernel.reviewCaps)
	}
}

func TestReviewerRefusesWithoutKernel(t *testing.T) {
	if _, err := NewReviewer(nil).ReviewPluginInstall(context.Background(), json.RawMessage(`{}`), "", "", nil); !errors.Is(err, ErrAssembly) {
		t.Fatalf("err = %v", err)
	}
}

func TestReviewerPropagatesCoreRefusal(t *testing.T) {
	refusal := errors.New("plugin.api.unsupported")
	kernel := &fakeKernel{reviewErr: refusal}
	if _, err := NewReviewer(kernel).ReviewPluginInstall(context.Background(), json.RawMessage(`{}`), "", "", nil); !errors.Is(err, refusal) {
		t.Fatalf("err = %v", err)
	}
}

// installedPackage writes an installed package holding manifest and files.
func installedPackage(t *testing.T, manifest string, files map[string]string) pluginmanager.Entry {
	t.Helper()
	directory := filepath.Join(t.TempDir(), "example", "1.0.0")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, pluginpkg.ManifestFile), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		path := filepath.Join(directory, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return pluginmanager.Entry{
		Installed: pluginpkg.Installed{ID: "example", Version: "1.0.0", Path: directory},
		Enabled:   true,
	}
}

// languageDeclaration is the language-grammar contract fixture renamed to example, declaring the
// one language given.
func languageDeclaration(t *testing.T, language map[string]any) string {
	t.Helper()
	declaration := fixtureDeclaration(t, "languages/language-grammar.plugin.json", "example")
	declaration["languages"] = []any{language}
	return encodeManifest(t, declaration)
}

// languageManifest declares examplelang with its grammar in grammars/example.json.
func languageManifest(t *testing.T) string {
	return languageDeclaration(t, map[string]any{
		"id": "examplelang", "displayName": "Example", "fileExtensions": []any{"ex"}, "fileNames": []any{"Examplefile"},
		"grammar": map[string]any{"kind": "textmate", "path": "grammars/example.json"},
	})
}

func TestLoadLanguagesMapsConfiguration(t *testing.T) {
	manifest := languageDeclaration(t, map[string]any{
		"id": "examplelang", "displayName": "Example", "fileExtensions": []any{"ex"},
		"configuration": map[string]any{
			"lineComment": "//", "blockComment": []any{"/*", "*/"},
			"brackets": []any{[]any{"{", "}"}, []any{"[", "]"}}, "autoClosingPairs": []any{[]any{"(", ")"}},
		},
	})
	service, err := Open(&fakeKernel{}, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	languages, err := service.LoadLanguages(context.Background(), []pluginmanager.Entry{installedPackage(t, manifest, nil)})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(languages) != 1 {
		t.Fatalf("languages = %+v", languages)
	}
	language := languages[0]
	if language.Comments.Line != "//" {
		t.Fatalf("line comment = %q", language.Comments.Line)
	}
	if language.Comments.Block.Open != "/*" || language.Comments.Block.Close != "*/" {
		t.Fatalf("block comment = %+v", language.Comments.Block)
	}
	if len(language.Brackets) != 2 || language.Brackets[1].Open != "[" {
		t.Fatalf("brackets = %+v", language.Brackets)
	}
	if len(language.AutoClosing) != 1 || language.AutoClosing[0].Close != ")" {
		t.Fatalf("auto closing = %+v", language.AutoClosing)
	}
	if len(language.Grammar) != 0 {
		t.Fatalf("a language without a grammar carries one: %s", language.Grammar)
	}
}

func TestLoadLanguagesReadsGrammarFromThePackage(t *testing.T) {
	kernel := &fakeKernel{}
	service, err := Open(kernel, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	entry := installedPackage(t, languageManifest(t), map[string]string{"grammars/example.json": `{"scopeName":"source.example"}`})
	languages, err := service.LoadLanguages(context.Background(), []pluginmanager.Entry{entry})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(languages) != 1 {
		t.Fatalf("languages = %+v", languages)
	}
	language := languages[0]
	if language.ID != "examplelang" {
		t.Fatalf("id = %q", language.ID)
	}
	if len(language.Extensions) != 1 || language.Extensions[0] != "ex" {
		t.Fatalf("extensions = %v", language.Extensions)
	}
	if string(language.Grammar) != `{"scopeName":"source.example"}` {
		t.Fatalf("grammar = %s", language.Grammar)
	}
	if len(kernel.decoded) != 1 || kernel.decoded[0] != "examplelang" {
		t.Fatalf("decoded = %v", kernel.decoded)
	}
}

func TestLoadLanguagesSkipsDisabledPlugins(t *testing.T) {
	service, err := Open(&fakeKernel{}, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	entry := installedPackage(t, languageManifest(t), map[string]string{"grammars/example.json": `{}`})
	entry.Enabled = false
	languages, err := service.LoadLanguages(context.Background(), []pluginmanager.Entry{entry})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(languages) != 0 {
		t.Fatalf("a disabled plugin contributed %+v", languages)
	}
}

func TestLoadLanguagesReportsABrokenPackage(t *testing.T) {
	service, err := Open(&fakeKernel{}, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	broken := pluginmanager.Entry{
		Installed: pluginpkg.Installed{ID: "broken", Version: "1.0.0", Path: filepath.Join(t.TempDir(), "absent")},
		Enabled:   true,
	}
	healthy := installedPackage(t, languageManifest(t), map[string]string{"grammars/example.json": `{}`})
	languages, err := service.LoadLanguages(context.Background(), []pluginmanager.Entry{broken, healthy})
	if !errors.Is(err, ErrPackageRead) {
		t.Fatalf("err = %v", err)
	}
	if len(languages) != 1 {
		t.Fatalf("a broken plugin stopped the healthy one: %+v", languages)
	}
}

func TestLoadLanguagesReportsARejectedGrammar(t *testing.T) {
	refusal := errors.New("grammar rejected")
	service, err := Open(&fakeKernel{grammarErr: refusal}, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	entry := installedPackage(t, languageManifest(t), map[string]string{"grammars/example.json": `{}`})
	languages, err := service.LoadLanguages(context.Background(), []pluginmanager.Entry{entry})
	if !errors.Is(err, refusal) {
		t.Fatalf("err = %v", err)
	}
	// The contract has a language whose grammar is refused open as plain text while
	// the rest of the plugin keeps working, so the language is still registered.
	if len(languages) != 1 {
		t.Fatalf("languages = %+v", languages)
	}
	if len(languages[0].Grammar) != 0 {
		t.Fatalf("a rejected grammar was registered: %s", languages[0].Grammar)
	}
}

// A language with only project file names matches no document unless its optional first-line
// metadata gives a pattern; without one it is reported and left out, and the plugin's other
// languages still load.
func TestLoadLanguagesReportsALanguageWithNoMatchingRule(t *testing.T) {
	declaration := fixtureDeclaration(t, "languages/language-system-command.plugin.json", "example")
	declaration["languages"] = append(declaration["languages"].([]any),
		map[string]any{"id": "examplelang", "displayName": "Example", "projectFileNames": []any{"Examplefile"}})
	service, err := Open(&fakeKernel{}, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	entry := installedPackage(t, encodeManifest(t, declaration), nil)
	languages, err := service.LoadLanguages(context.Background(), []pluginmanager.Entry{entry})
	if err == nil || !strings.Contains(err.Error(), "examplelang") {
		t.Fatalf("a language the editor could never match was accepted: %v", err)
	}
	if len(languages) != 1 || languages[0].ID != "go" {
		t.Fatalf("languages = %+v", languages)
	}
}

func TestLoadLanguagesRefusesAnEscapingGrammarPath(t *testing.T) {
	manifest := languageDeclaration(t, map[string]any{
		"id": "examplelang", "displayName": "Example", "fileExtensions": []any{"ex"},
		"grammar": map[string]any{"kind": "textmate", "path": "../outside.json"},
	})
	service, err := Open(&fakeKernel{}, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	entry := installedPackage(t, manifest, nil)
	languages, err := service.LoadLanguages(context.Background(), []pluginmanager.Entry{entry})
	if err == nil {
		t.Fatal("a grammar outside the package was accepted")
	}
	if len(languages) != 0 {
		t.Fatalf("languages = %+v", languages)
	}
}

// These package-assembly tests use minimal manifests, not declaration rules.
// Settings-specific tests override this method with the real Core bridge.
func (k *fakeKernel) ReadPluginSettingsState(context.Context, json.RawMessage, *string, *string, *core.PluginSettingsLocalizationRequest) (core.PluginSettingsState, error) {
	return core.PluginSettingsState{}, nil
}

func (k *fakeKernel) EditPluginSettings(context.Context, json.RawMessage, string, *string, []core.PluginSettingEdit) (core.PluginSettingsEditPlan, error) {
	return core.PluginSettingsEditPlan{}, errors.New("this assembly fixture does not edit preferences")
}

func (k *fakeKernel) ExpandPluginWorkspaceConfiguration(context.Context, json.RawMessage, string, map[string]json.RawMessage, map[string]json.RawMessage) (json.RawMessage, error) {
	return nil, nil
}

func (k *fakeKernel) UpdatePluginWorkspaceConfiguration(context.Context, string, json.RawMessage) (bool, error) {
	return false, nil
}

func (k *fakeKernel) PlanPluginLifecycle(ctx context.Context, request core.PluginLifecycleRequest) (core.PluginLifecycle, error) {
	return core.NewClient().PlanPluginLifecycle(ctx, request)
}

func (k *fakeKernel) SelectInstalledPluginVersions(ctx context.Context, entries []core.InstalledPluginFact, includeDisabled bool) (core.InstalledPluginSelection, error) {
	return core.NewClient().SelectInstalledPluginVersions(ctx, entries, includeDisabled)
}

func (k *fakeKernel) InstalledContributionsOf(ctx context.Context, plugins []core.InstalledPluginManifest) (core.InstalledContributions, error) {
	return core.NewClient().InstalledContributionsOf(ctx, plugins)
}

func (k *fakeKernel) ReadInstalledPluginSettingsState(ctx context.Context, manifest json.RawMessage, id, version string) (core.PluginSettingsState, error) {
	return core.NewClient().ReadInstalledPluginSettingsState(ctx, manifest, id, version)
}

func (k *fakeKernel) ApplyPluginViewResult(ctx context.Context, manifest json.RawMessage, surface core.PluginViewSurface, view, result json.RawMessage) (json.RawMessage, bool, error) {
	return core.NewClient().ApplyPluginViewResult(ctx, manifest, surface, view, result)
}

func (k *fakeKernel) InvokePluginFunction(context.Context, string, string, string, string, json.RawMessage) (string, error) {
	return "", errors.New("fixture kernel does not serve plugin functions")
}

func (k *fakeKernel) PlanPluginSettingsAction(ctx context.Context, request core.PluginSettingsActionRequest) (core.PluginSettingsActionPlan, error) {
	return core.NewClient().PlanPluginSettingsAction(ctx, request)
}

func (k *fakeKernel) InvokePluginFunctionInContext(context.Context, string, string, string, string, json.RawMessage, json.RawMessage, int) (string, error) {
	return "", errors.New("fixture kernel does not serve plugin functions")
}

func (k *fakeKernel) ResolveNativeExecution(context.Context, core.NativeExecutionRequest) (core.NativeExecution, error) {
	return core.NativeExecution{}, errors.New("fixture kernel does not decide where native libraries run")
}

func (k *fakeKernel) NativeExecutionOptions(context.Context, core.NativeExecutionOptionsRequest) (core.NativeExecutionOptions, error) {
	return core.NativeExecutionOptions{}, errors.New("fixture kernel does not decide where native libraries run")
}

func (k *fakeKernel) InvokeNativeViewFunction(context.Context, string, string, string, string, json.RawMessage, json.RawMessage) (string, error) {
	return "", errors.New("fixture kernel does not serve native view functions")
}

func (k *fakeKernel) SendPluginHostNotification(context.Context, string, string, json.RawMessage) (bool, error) {
	return false, nil
}

func (k *fakeKernel) PluginServerRequest(context.Context, string, string, string, string, string, json.RawMessage, int) (string, error) {
	return "", errors.New("fixture kernel does not forward language-server requests")
}

func (k *fakeKernel) PluginServerNotify(context.Context, string, string, string, string, json.RawMessage) (bool, error) {
	return false, nil
}

func (k *fakeKernel) ConfigureFunctionRelay(context.Context, []core.RelayPlugin, []core.RelayContext) error {
	return nil
}

func (k *fakeKernel) DecodePluginLanguageServerLaunch(context.Context, json.RawMessage, string, core.PluginBackendDirectories, json.RawMessage) (core.PluginBackendPlan, error) {
	return core.PluginBackendPlan{}, errors.New("fixture kernel does not decode launches")
}

func (k *fakeKernel) DecodeRunStart(context.Context, json.RawMessage, string, string, json.RawMessage) (core.RunStart, error) {
	return core.RunStart{}, errors.New("fixture kernel does not decode run starts")
}

func (k *fakeKernel) DecodeDebugBackendConfiguration(context.Context, json.RawMessage, json.RawMessage) (core.DebugBackendStart, error) {
	return core.DebugBackendStart{}, errors.New("fixture kernel does not decode debug starts")
}

func (k *fakeKernel) DecodeOutputLinkResolution(context.Context, json.RawMessage) (*core.OutputLocation, error) {
	return nil, errors.New("fixture kernel does not decode output links")
}
