package workbench

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
)

// The Language Servers page reads plugins' servers with their names, previews a project's choice
// against what the project inherits, and moves the running server once the choice is written or
// read again.
func TestSettingsLanguageServersFollowTheProjectsFiles(t *testing.T) {
	const light, full = "io.github.example.settings-light", "io.github.example.settings-full"
	prefs := newPluginSnapshotStore(t)
	pluginRoot := t.TempDir()
	for id, name := range map[string]string{light: "Light", full: "Full"} {
		writeTxServerExecutable(t, writeTxPluginPackage(t, pluginRoot, id, "1.0.0", txLanguageManifest(id, name), false))
		if err := pluginstate.New(prefs).SetEnabled(id, true); err != nil {
			t.Fatal(err)
		}
	}
	kernel := &controllableStopBackendKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarnessWithOptions(t, Options{Kernel: kernel, PluginKernel: kernel, PluginRoot: pluginRoot, Store: prefs, Languages: []string{"zh-Hans"}})
	root := t.TempDir()
	document := filepath.Join(root, "main.txlang")
	if err := os.WriteFile(document, []byte("tx\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	h.app.reloadPluginLanguages()
	h.settle()
	h.app.openFile(h.app.project, document)
	serving := func(id string) func() bool {
		return func() bool {
			h.app.pluginServerMu.Lock()
			defer h.app.pluginServerMu.Unlock()
			return h.app.pluginServerLanguages["txlang"] == id && h.app.pluginServers[id] != nil && len(h.app.pluginServers) == 1
		}
	}
	awaitStateWithin(t, h, 10*time.Second, "the first plugin's server", serving(full))

	source := settingsLanguageServers{app: h.app, languages: h.app.syntaxRegistry()}
	ctx := t.Context()
	// A language outside the initial list appears while its own file exists.
	other := filepath.Join(root, ".lithe", "lsp", "css.local.json")
	if err := os.MkdirAll(filepath.Dir(other), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	files, err := source.Load(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if files.Workspace == "" || !files.Trusted || !files.ProjectLanguages["txlang"] || len(files.Documents) != 3*len(files.Languages) || files.AgentReady {
		t.Fatalf("files = %+v", files)
	}
	isOther := func(language settingswindow.LanguageServerLanguage) bool { return language.ID == "css" }
	if !slices.ContainsFunc(files.Languages, isOther) || files.Optional["css"] {
		t.Fatal("a configured language was hidden")
	}
	if err := os.Remove(other); err != nil {
		t.Fatal(err)
	}
	files, err = source.Load(ctx, &files)
	if err != nil || !slices.ContainsFunc(files.Languages, isOther) || !files.Optional["css"] {
		t.Fatalf("removed configuration still shown: %v, %v", files.Languages, err)
	}
	row := func(texts map[string]string, layer string) settingswindow.LanguageServerRow {
		t.Helper()
		preview, err := source.Preview(ctx, settingswindow.LanguageServerPreviewRequest{Files: files, Layer: layer, Texts: map[string]map[string]string{"txlang": texts}})
		if err != nil {
			t.Fatal(err)
		}
		if len(preview.Rows) != 1 || preview.Rows[0].ID != "txlang" {
			t.Fatalf("rows = %+v", preview.Rows)
		}
		return preview.Rows[0]
	}
	choose := func(id string) string {
		t.Helper()
		text, err := source.Edit(ctx, "", []core.ServerConfigurationEdit{{Kind: "select", Server: id + ":txlang"}})
		if err != nil {
			t.Fatal(err)
		}
		return text
	}
	if got := row(nil, core.ServerLayerProject); got.Server.PluginID != full || got.Fallback.PluginID != full || got.FallbackChosen || len(got.Servers) != 2 {
		t.Fatalf("automatic row = %+v", got)
	}
	// The project's own choice wins, and leaving it out would inherit the global one.
	texts := map[string]string{core.ServerLayerGlobal: choose(light), core.ServerLayerProject: choose(full)}
	if got := row(texts, core.ServerLayerProject); got.Server.PluginID != full || got.Fallback.PluginID != light || !got.FallbackChosen {
		t.Fatalf("inheriting row = %+v", got)
	}

	texts[core.ServerLayerLocal] = `{"server":"local","servers":{"local":{"command":"local-server"}}}`
	if got := row(texts, core.ServerLayerGlobal); got.Server.Key != "local" || got.Form.Server.PluginID != light || len(got.Form.Servers) != 2 || got.Fallback.PluginID != full {
		t.Fatalf("stronger layers leaked into global form: %+v", got)
	}
	at := slices.IndexFunc(files.Documents, func(d pluginservice.ServerDocument) bool {
		return d.Layer == core.ServerLayerProject && d.Language == "txlang"
	})
	written, err := source.Save(ctx, files, []settingswindow.LanguageServerDraft{{Document: files.Documents[at], Text: choose(light)}})
	if err != nil || len(written) != 1 {
		t.Fatalf("written = %+v, %v", written, err)
	}
	awaitStateWithin(t, h, 10*time.Second, "the chosen server", serving(light))

	// A change made outside the page, as an agent makes it, applies when the page reads again.
	files.Documents[at] = written[0]
	if err := os.WriteFile(written[0].Path(), []byte(choose(full)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := source.Load(ctx, &files); err != nil {
		t.Fatal(err)
	}
	awaitStateWithin(t, h, 10*time.Second, "the server chosen on disk", serving(full))

	if err := source.AskAgent(ctx, files, row(nil, core.ServerLayerProject)); err != errAgentUnavailable {
		t.Fatalf("asking without an agent plugin = %v", err)
	}
}

// The conversation exists only once the agent started, so it is shown after that; an agent that
// does not start is reported instead.
func TestOpenAgentConversationWaitsForTheAgent(t *testing.T) {
	for _, tc := range []struct {
		name   string
		states []string
		want   []string
		err    string
	}{
		{"started", []string{`{"state":"starting"}`, `{"state":"running"}`}, []string{"start", "wait", "wait", "show"}, ""},
		{"failed", []string{`{"state":"failed","reason":"not signed in"}`}, []string{"start", "wait"}, "not signed in"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			err := openAgentConversation(func(function string, params json.RawMessage) (json.RawMessage, error) {
				name := strings.TrimPrefix(function, "agent.run.")
				calls = append(calls, name)
				var request struct{ RunID string }
				if err := json.Unmarshal(params, &request); err != nil || (name != "start" && request.RunID != "7") {
					t.Fatalf("%s got %s, %v", name, params, err)
				}
				if name == "wait" {
					state := tc.states[0]
					tc.states = tc.states[1:]
					return json.RawMessage(state), nil
				}
				return json.RawMessage(`{"runId":"7"}`), nil
			}, json.RawMessage(`{"title":"t"}`))
			if got := fmt.Sprint(err); (tc.err == "" && err != nil) || (tc.err != "" && got != tc.err) {
				t.Fatalf("err = %v, want %q", err, tc.err)
			}
			if !slices.Equal(calls, tc.want) {
				t.Fatalf("calls = %v, want %v", calls, tc.want)
			}
		})
	}
}
