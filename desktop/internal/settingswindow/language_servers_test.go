package settingswindow

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/commandinstall"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// serverSource is a LanguageServerSource over real files and the real Core, with one plugin
// server each for two languages.
type serverSource struct {
	service    *pluginservice.Service
	client     *core.Client
	files      LanguageServerFiles
	candidates map[string]string
	saves      int
	asked      []string
	askErr     error
}

func newServerSource(t testing.TB) *serverSource {
	t.Helper()
	client := core.NewClient()
	service, err := pluginservice.Open(client, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(service.Contexts.CloseAll)
	return &serverSource{service: service, client: client, candidates: map[string]string{"alpha": "Alpha Support", "beta": "Beta Support"}, files: LanguageServerFiles{
		Workspace: t.TempDir(), Trusted: true, AgentReady: true,
		Languages: []LanguageServerLanguage{{"alpha", "Alpha", "sample.go"}, {"beta", "Beta", "sample.rs"}, {"text", "text", "sample.txt"}},
	}}
}

func (s *serverSource) Load(ctx context.Context, _ *LanguageServerFiles) (LanguageServerFiles, error) {
	files := s.files
	layers := []string{core.ServerLayerGlobal}
	if files.Trusted && files.Workspace != "" {
		layers = append(layers, core.ServerLayerProject, core.ServerLayerLocal)
	}
	for _, layer := range layers {
		for _, each := range files.Languages {
			document, err := s.service.ServerDocument(ctx, layer, files.Workspace, each.ID)
			if err != nil {
				return files, err
			}
			files.Documents = append(files.Documents, document)
			for _, path := range LanguageServerScripts(document.Text) {
				script, err := s.service.ServerScript(ctx, layer, files.Workspace, path)
				if err != nil {
					return files, err
				}
				files.Documents = append(files.Documents, script)
			}
		}
	}
	return files, nil
}

func (s *serverSource) Preview(ctx context.Context, request LanguageServerPreviewRequest) (preview LanguageServerPreview, err error) {
	for _, each := range request.Files.Languages {
		texts, asked := request.Texts[each.ID]
		if !asked {
			continue
		}
		text := func(layer string) *string {
			if value, ok := texts[layer]; ok {
				return &value
			}
			return nil
		}
		ask := core.ServerConfigurationRequest{ProjectCodeAllowed: true, Layers: core.ServerLayers{
			Global: text(core.ServerLayerGlobal), Project: text(core.ServerLayerProject), Local: text(core.ServerLayerLocal)}}
		if name := s.candidates[each.ID]; name != "" {
			ask.Candidates = []core.ServerCandidate{{PluginID: "dev.example." + each.ID, ServerID: each.ID, DisplayName: name}}
		}
		resolved, err := s.client.ResolveServerConfiguration(ctx, ask)
		if err != nil {
			return preview, err
		}
		row := LanguageServerRow{LanguageServerLanguage: each, ServerConfiguration: resolved, Form: resolved}
		if len(resolved.Servers) > 0 {
			row.Fallback = &resolved.Servers[0]
		}
		preview.Rows = append(preview.Rows, row)
	}
	for _, script := range request.Scripts {
		document, err := s.service.ServerScript(ctx, script.Layer, request.Files.Workspace, script.Path)
		if err != nil {
			return preview, err
		}
		preview.Scripts = append(preview.Scripts, document)
	}
	return preview, nil
}

func (s *serverSource) Edit(ctx context.Context, text string, edits []core.ServerConfigurationEdit) (string, error) {
	return s.service.EditServerText(ctx, text, edits)
}

func (s *serverSource) Save(ctx context.Context, files LanguageServerFiles, drafts []LanguageServerDraft) (written []pluginservice.ServerDocument, err error) {
	s.saves++
	for _, draft := range drafts {
		document, err := s.service.SaveServerDocument(ctx, draft.Document, files.Workspace, draft.Text)
		if err != nil {
			return written, err
		}
		written = append(written, document)
	}
	return written, nil
}

func (s *serverSource) AskAgent(_ context.Context, _ LanguageServerFiles, row LanguageServerRow) error {
	s.asked = append(s.asked, row.ID)
	return s.askErr
}

// path is the file name of the layer, such as alpha.json.
func (s *serverSource) path(layer, name string) string {
	if layer == core.ServerLayerGlobal {
		return filepath.Join(s.service.Settings.PreferenceDirectory(), "lsp", name)
	}
	return filepath.Join(s.files.Workspace, ".lithe", "lsp", filepath.FromSlash(name))
}

func languageServersWindow(t testing.TB, source *serverSource) (*window, *windowDriver) {
	t.Helper()
	w := newWindow(NewController(Options{
		Text: func() *i18n.Messages { return i18n.For(i18n.English) }, Language: func() i18n.Language { return i18n.English },
		LanguageServers: source,
	}), Values{Theme: "dark"})
	w.sess.page = pageLanguageServers
	d := openWindow(t, w, func(config *app.Config) { config.Height = 1000 })
	d.until("the language servers", func() bool { return w.languageServers.viewed })
	return w, d
}

// The page writes nothing until Apply: adding a server edits that language's own file, Apply
// writes it, and a script created for it is written before the configuration names it.
func TestLanguageServersPageAddsAServerAndAScript(t *testing.T) {
	source := newServerSource(t)
	w, d := languageServersWindow(t, source)
	l := w.languageServers
	if len(l.order) != 3 || l.language != "alpha" {
		t.Fatalf("rows = %v, language = %q", l.order, l.language)
	}
	label := func(key string) string { return i18n.Shared(i18n.English, "desktop.languageServers."+key) }
	d.click(label("scopeProject"))
	d.click("text")
	d.pump()
	d.click(label("add"))
	d.pump()
	d.click(label("name"))
	d.typeText("mine")
	d.click(label("program"))
	d.typeText("text-server")
	d.click(label("create"))
	d.until("the new server", func() bool { row := l.rows["text"]; return row.Server != nil && row.Server.Key == "mine" })
	if l.add.open || l.language != "text" {
		t.Fatalf("form open = %t, language = %q", l.add.open, l.language)
	}
	if _, err := os.Stat(source.path(core.ServerLayerProject, "text.json")); !os.IsNotExist(err) {
		t.Fatalf("the page wrote before Apply: %v", err)
	}

	d.click(label("arguments"))
	d.typeText("--stdio\n\n--name=a b\n")
	scrollToEditorControl(t, d, label("scriptPath"))
	d.click(label("scriptPath"))
	d.typeText("scripts/tune.py")
	d.click(label("scriptInterpreter"))
	d.typeText("python3 -I")
	d.until("the new script", func() bool { return !l.writing() && len(l.scripts()) == 1 })
	d.click(label("scriptCreate"))
	d.until("the new script's editor", func() bool { return l.script == "scripts/tune.py" })
	if drafts := l.drafts(); len(drafts) != 2 || drafts[0].Document.Script != "scripts/tune.py" || drafts[1].Document.Language != "text" {
		t.Fatalf("drafts = %+v", drafts)
	}
	d.pump()
	d.click(l.shown().document.Path())
	d.typeText("print('{}')\n")
	d.pump()
	d.clickHit(d.contentHit(i18n.Shared(i18n.English, "desktop.buildSettings.apply")))
	d.until("the written files", func() bool { return !l.saving && source.saves == 1 && len(l.drafts()) == 0 && !w.apply.active() })
	if data, err := os.ReadFile(source.path(core.ServerLayerProject, "scripts/tune.py")); err != nil || string(data) != "print('{}')\n" {
		t.Fatalf("script = %q, %v", data, err)
	}
	data, err := os.ReadFile(source.path(core.ServerLayerProject, "text.json"))
	if err != nil {
		t.Fatal(err)
	}
	draft, ok := parseServerDraft(string(data))
	arguments := member[[]string](draft.Servers["mine"], "arguments")
	if !ok || draft.Server != "mine" || draft.script("mine").Path != "scripts/tune.py" || !slices.Equal(draft.script("mine").Command, []string{"python3", "-I"}) || !slices.Equal(arguments, []string{"--stdio", "--name=a b"}) {
		t.Fatalf("document = %s", data)
	}
	for _, other := range []string{"alpha.json", "beta.json", "text.local.json"} {
		if _, err := os.Stat(source.path(core.ServerLayerProject, other)); !os.IsNotExist(err) {
			t.Fatalf("%s was written too: %v", other, err)
		}
	}
}

// Every language has a file of its own: choosing another language shows that one's text, and a
// mistake in one file leaves the other language's servers alone.
func TestLanguageServersPageShowsTheChosenLanguagesFile(t *testing.T) {
	source := newServerSource(t)
	for name, text := range map[string]string{"alpha.json": `{"sever":"x"}`, "beta.json": `{"server":"mine","servers":{"mine":{"command":"beta-server"}}}`} {
		path := source.path(core.ServerLayerGlobal, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	w, d := languageServersWindow(t, source)
	l := w.languageServers
	if len(l.rows["alpha"].Problems) != 1 || len(l.rows["beta"].Problems) != 0 || l.rows["beta"].Server.Key != "mine" {
		t.Fatalf("rows = %+v", l.rows)
	}
	if !strings.Contains(l.shown().field.Text(), "sever") {
		t.Fatalf("alpha shows %q", l.shown().field.Text())
	}
	d.selectTab("alpha.json")
	d.click("Beta")
	d.until("beta's file", func() bool { return l.language == "beta" && strings.Contains(l.shown().field.Text(), "beta-server") })
}

// A mistake typed into the editor shows its line, stops Apply and keeps the text.
func TestLanguageServersPageKeepsAnInvalidDraft(t *testing.T) {
	source := newServerSource(t)
	w, d := languageServersWindow(t, source)
	l := w.languageServers
	d.selectTab("alpha.json")
	l.shown().field.SetText("{\n  \"servers\": [\n}")
	l.preview("alpha")
	d.until("the problem", func() bool { return len(l.rows["alpha"].Problems) == 1 })
	d.pump()
	if !d.wrapped(i18n.SharedFormat(i18n.English, "desktop.languageServers.problem", map[string]string{"line": "2", "message": l.rows["alpha"].Problems[0].Message})) {
		t.Fatalf("the page does not show line 2 of %+v", l.rows["alpha"].Problems)
	}
	d.clickHit(d.contentHit(i18n.Shared(i18n.English, "desktop.buildSettings.apply")))
	d.until("the refused write", func() bool { return w.apply.failed != nil })
	if _, err := os.Stat(source.path(core.ServerLayerGlobal, "alpha.json")); !os.IsNotExist(err) || !strings.Contains(l.shown().field.Text(), "servers") {
		t.Fatalf("the invalid text was written or lost: %v", err)
	}
	d.clickHit(d.contentHit(i18n.Shared(i18n.English, "desktop.languageServers.revert")))
	d.until("the reverted text", func() bool { return len(l.drafts()) == 0 && len(l.rows["alpha"].Problems) == 0 })
}

// serverJSONColored checks the actual runs painted by the editable field, including
// the key, value and punctuation. The worker may still be coloring this version.
func serverJSONColored(d *windowDriver, entry string) bool {
	snapshot := d.driver.Snapshot()
	for _, line := range snapshot.Texts {
		if !strings.Contains(line.Value, entry) {
			continue
		}
		colors := make(map[gfx.Color]bool)
		length := 0
		for _, run := range snapshot.Runs[line.RunFirst : line.RunFirst+line.RunCount] {
			colors[run.Color] = true
			length += int(run.Bytes)
		}
		if length == len(line.Value) && len(colors) >= 3 {
			return true
		}
	}
	return false
}

// Formatting changes the draft only, and a file changed on disk meanwhile is never overwritten.
func TestLanguageServersPageFormatsAndRefusesAConflict(t *testing.T) {
	source := newServerSource(t)
	path := source.path(core.ServerLayerGlobal, "alpha.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"server":"dev.example.alpha:alpha"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	w, d := languageServersWindow(t, source)
	l := w.languageServers
	if len(l.drafts()) != 0 {
		t.Fatal("opening the page made a draft")
	}
	d.selectTab("alpha.json")
	d.until("highlighted draft", func() bool { return serverJSONColored(d, `"server":"dev.example.alpha:alpha"`) })
	d.click(i18n.Shared(i18n.English, "desktop.languageServers.format"))
	d.until("the formatted text", func() bool { return strings.Contains(l.shown().field.Text(), "\n  \"server\"") })
	d.until("highlighted formatted draft", func() bool { return serverJSONColored(d, `"server": "dev.example.alpha:alpha"`) })
	if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	d.clickHit(d.contentHit(i18n.Shared(i18n.English, "desktop.buildSettings.apply")))
	d.until("the conflict", func() bool { return l.failed != nil })
	d.pump()
	if data, err := os.ReadFile(path); err != nil || string(data) != "{}" || !d.wrapped(i18n.Shared(i18n.English, "desktop.languageServers.conflict")) {
		t.Fatalf("file = %q, %v, failure = %v", data, err, l.failed)
	}
}

// The AI button opens a conversation about its row, and is off with unwritten edits.
func TestLanguageServersPageAsksAnAgent(t *testing.T) {
	source := newServerSource(t)
	w, d := languageServersWindow(t, source)
	l := w.languageServers
	d.clickHit(d.contentHit(i18n.Shared(i18n.English, "desktop.languageServers.askAgentLabel")))
	d.until("the conversation", func() bool { return !l.asking && len(source.asked) == 1 })
	if source.asked[0] != "alpha" || l.failed != nil {
		t.Fatalf("asked = %v, failed = %v", source.asked, l.failed)
	}
	l.choose("alpha", "dev.example.alpha:alpha")
	d.until("the choice", func() bool { return len(l.drafts()) == 1 })
	d.pump()
	if !d.hit(i18n.Shared(i18n.English, "desktop.languageServers.askAgentLabel")).Disabled {
		t.Fatal("the button is enabled with drafts")
	}
}

// Without trust the page offers only the global scope and no conversation.
func TestLanguageServersPageInAnUntrustedProject(t *testing.T) {
	source := newServerSource(t)
	source.files.Trusted = false
	w, d := languageServersWindow(t, source)
	d.pump()
	if len(w.languageServers.texts) != 3 || !d.hit(i18n.Shared(i18n.English, "desktop.languageServers.scopeProject")).Disabled || !d.hit(i18n.Shared(i18n.English, "desktop.languageServers.askAgentLabel")).Disabled {
		t.Fatalf("texts = %d", len(w.languageServers.texts))
	}
}

// Search includes server names. Filtering, changing languages and folding a section
// keep the chosen language's form and JSON buffer in sync.
func TestLanguageServersSearchAndEdit(t *testing.T) {
	source := newServerSource(t)
	source.candidates["beta"] = "Quick Server"
	w, d := languageServersWindow(t, source)
	l := w.languageServers
	label := func(key string) string { return i18n.Shared(i18n.English, "desktop.languageServers."+key) }
	d.click(label("configuredOnly"))
	d.pump()
	if !slices.Equal(l.filteredLanguages(), []string{"alpha", "beta"}) {
		t.Fatalf("filtered languages = %v", l.filteredLanguages())
	}
	d.click(label("search"))
	d.typeText("quick")
	d.pump()
	if !slices.Equal(l.filteredLanguages(), []string{"beta"}) {
		t.Fatalf("search = %v", l.filteredLanguages())
	}
	d.click("Beta")
	d.pump()
	d.click(label("launch"))
	d.pump()
	if !l.launchClosed || d.has(label("arguments")) {
		t.Fatal("the launch section is still open")
	}
	d.click(label("launch"))
	d.pump()
	d.click(label("arguments"))
	d.typeText("--stdio")
	d.until("the edited launch arguments", func() bool { return !l.writing() && len(l.drafts()) == 1 })
	d.selectTab("beta.json")
	if !strings.Contains(l.shown().field.Text(), "--stdio") {
		t.Fatalf("JSON = %q", l.shown().field.Text())
	}
	l.shown().field.SetText(`{"servers":{"dev.example.beta:beta":{
		"arguments":["--debug"],
		"initializationOptions":{"include":"示例"},
		"workspaceConfiguration":{"settings":{"index":true,"limit":8}}
	}}}`)
	l.preview("beta")
	d.selectTab(label("tabForm"))
	d.until("highlighted initialization options", func() bool {
		return serverJSONColored(d, `"include": "示例"`)
	})
	d.click(label("workspaceConfiguration"))
	d.until("highlighted workspace configuration", func() bool {
		return serverJSONColored(d, `"index": true`)
	})
	if value := l.fields.values[serverArguments].Text(); value != "--debug" {
		t.Fatalf("form arguments = %q", value)
	}
}

func TestLanguageServersDefaultListKeepsKnownProviders(t *testing.T) {
	registry := syntax.NewRegistry()
	common := syntax.CommonLanguageIDs()
	names := map[string]string{"example": "Example", "more": "More"}
	languages := ServerLanguages(registry, names)
	if len(languages) != len(common)+2 || len(common) != 8 {
		t.Fatalf("initial languages = %v", languages)
	}
	for _, language := range languages {
		if language.Name == "" || (slices.Contains(common, language.ID) && language.FileName == "") {
			t.Fatalf("incomplete display data for %+v", language)
		}
	}
}

func serverListing(id, name string) core.MarketplacePlugin {
	return core.MarketplacePlugin{
		ID: id, Name: name,
		Availability: core.MarketplaceAvailability{Status: "available", Version: "1.0.0"},
		Versions:     []core.MarketplaceVersion{{Version: "1.0.0", Requires: map[string]int{"languageServers": 0}}},
	}
}

func TestLanguageServersSuggestOnlyReviewedCompatibleProviders(t *testing.T) {
	listed := serverListing("example.a", "Alpha/Alpha++ & Beta")
	listed.Tags = []string{"alpha", "another"}
	disabled, unreviewed, mismatched := listed, listed, listed
	disabled.Availability.Status = "unsupported"
	unreviewed.Unreviewed = true
	mismatched.Availability.Version = "2.0.0"
	unrelated := serverListing("example.b", "Alpha")
	unrelated.Versions[0].Requires = nil
	catalog := indexServerOffers([]core.MarketplacePlugin{listed, disabled, unreviewed, mismatched, unrelated})
	for _, token := range []string{"alpha", "alpha++", "beta", "another"} {
		if got := catalog[token]; len(got) != 1 || got[0].ID != listed.ID {
			t.Fatalf("%s offers = %v", token, got)
		}
	}
}

func TestLanguageServersDownloadSupport(t *testing.T) {
	source := newServerSource(t)
	listing := serverListing("example.text", "Text Support")
	var downloaded string
	var retry bool
	w := newWindow(NewController(Options{
		LanguageServers: source,
		Marketplace: func(context.Context) (marketplace.Snapshot, error) {
			if !retry {
				return marketplace.Snapshot{}, errors.New("offline")
			}
			return marketplace.Snapshot{Index: core.MarketplaceIndex{Plugins: []core.MarketplacePlugin{listing}}}, nil
		},
		InstallPlugin: func(plugin core.MarketplacePlugin, feedback PluginInstallFeedback) {
			downloaded = plugin.ID
			source.candidates["text"] = plugin.Name
			feedback.Finish(false)
		},
	}), Values{})
	w.sess.page = pageLanguageServers
	d := openWindow(t, w, func(config *app.Config) { config.Height = 900 })
	l := w.languageServers
	d.until("the language list", func() bool { return l.viewed })
	l.choose("alpha", l.rows["alpha"].Server.Key)
	d.until("a pending draft", func() bool { return !l.editing && len(l.stale) == 0 && len(l.dirty) == 1 })
	l.show("text")
	words := func(key string) string { return i18n.Shared(i18n.English, key) }
	d.until("the unavailable catalog", func() bool { return d.text(words("ui.retry")) })
	retry = true
	d.click(words("ui.retry"))
	d.until("the suggested package", func() bool { return d.text(listing.Name) })
	d.click(words("desktop.languageServers.installPlugin"))
	d.until("download confirmation", func() bool { return d.text(words("desktop.marketplace.downloadTitle")) })
	if downloaded != "" {
		t.Fatal("downloaded without confirmation")
	}
	d.click(words("native.download"))
	d.until("the installed package", func() bool { return downloaded == listing.ID && d.text(words("ui.done")) })
	w.pluginRegistryChanged.Store(true)
	d.click(words("ui.done"))
	d.until("the new provider", func() bool { return l.rows["text"].Server != nil })
	if len(l.dirty) != 1 || l.language != "text" {
		t.Fatal("install lost the draft or selection")
	}
}

func TestLanguageServersInstallMissingCommand(t *testing.T) {
	source := newServerSource(t)
	source.files.Languages = []LanguageServerLanguage{{ID: "fixture", Name: "Fixture"}}
	source.candidates["fixture"] = "Fixture Server"
	installer := newFakeCommandInstaller()
	installer.download = true
	var retry string
	w := newWindow(NewController(Options{
		LanguageServers: source, CommandInstalls: installer,
		LanguageServerInstalled: func(languageID string) { retry = languageID },
	}), Values{})
	w.sess.page = pageLanguageServers
	d := openWindow(t, w, func(config *app.Config) { config.Height = 900 })
	words := func(key string) string { return i18n.Shared(i18n.English, key) }
	missing := i18n.SharedFormat(i18n.English, "desktop.plugins.commandMissing", map[string]string{"commands": "fixture-ls"})
	d.until("a missing command on the selected server", func() bool { return d.text(missing) })
	d.click(words("desktop.marketplace.install"))
	d.until("the archive digest", func() bool { return d.text(fixtureDigest) })
	d.click(words("desktop.marketplace.install"))
	waitClosed(t, "the download", installer.printed)
	close(installer.release)
	d.until("a fresh command lookup", func() bool { return retry == "fixture" && !d.text(missing) })
	d.click(words("ui.done"))
	d.until("the command to be available", func() bool { return w.commands.dialog == nil && !d.text(missing) })
}

func (d *windowDriver) showServerHelp(language i18n.Language) {
	d.t.Helper()
	help := i18n.Shared(language, "desktop.languageServers.basicHelp")
	bounds := d.hintHit(help).Bounds
	if err := d.driver.Move(bounds.X+bounds.Width/2, bounds.Y+bounds.Height/2); err != nil {
		d.t.Fatal(err)
	}
	if !d.showsHelp(help) {
		d.t.Fatal("hovering the navigation icon did not show basic language server help")
	}
}

func TestLanguageServersNavigationHelp(t *testing.T) {
	w, d := languageServersWindow(t, newServerSource(t))
	w.sess.open[pageLanguages] = true
	d.pump()
	d.showServerHelp(i18n.English)
}

func TestLanguageServersChooseOfficialVersion(t *testing.T) {
	source := newServerSource(t)
	source.files.Languages = []LanguageServerLanguage{{ID: "text", Name: "Text"}}
	selected := marketplace.ServerRelease{Version: "1.2.0", URL: "https://downloads.example.org/fixture.zip", SHA256: fixtureDigest}
	offer := marketplace.ServerOffer{ID: "fixture", Name: "Fixture LS", Arguments: []string{"serve", "--stdio"}, Releases: []marketplace.ServerRelease{{Version: "2.0.0"}, selected}}
	path := filepath.Join(t.TempDir(), "bin", "fixture")
	requests := make(chan marketplace.ServerRelease, 2)
	w := newWindow(NewController(Options{
		LanguageServers: source,
		ServerReleases: func(context.Context) (marketplace.ServerCatalog, error) {
			return marketplace.ServerCatalog{"text": {offer}}, nil
		},
		DownloadServer: func(_ context.Context, release marketplace.ServerRelease, progress func(commandinstall.Progress)) (string, error) {
			requests <- release
			progress(commandinstall.Progress{Phase: "downloading", Total: 20, Received: 15})
			return path, nil
		},
	}), Values{})
	w.sess.page = pageLanguageServers
	d := openWindow(t, w)
	l := w.languageServers
	words := func(key string) string { return i18n.Shared(i18n.English, key) }
	d.until("server release picker", func() bool { return d.has(words("desktop.languageServers.version")) })
	d.click(words("desktop.languageServers.scopeProject"))
	d.click(words("desktop.languageServers.version"))
	d.click(selected.Version)
	d.until("the selected version", func() bool { return l.downloads.upstream.selected[offer.ID] == selected.Version })
	d.click(words("native.download"))
	d.until("the selected archive and digest", func() bool { return d.wrapped(selected.URL) && d.text(fixtureDigest) })
	d.click(words("ui.cancel"))
	d.until("dismissal", func() bool { return l.downloads.upstream.dialog == nil })
	if len(requests) > 0 || l.hasChanges() {
		t.Fatal("cancelling changed the configuration or requested an archive")
	}
	d.click(words("native.download"))
	d.until("second confirmation", func() bool { return d.text(fixtureDigest) })
	d.click(words("desktop.marketplace.install"))
	d.until("the local server draft", func() bool { return l.rows["text"].Server != nil && !l.writing() })
	if len(requests) != 1 || <-requests != selected {
		t.Fatal("the installer did not receive the selected release")
	}
	row := l.rows["text"]
	if row.Server.DisplayName != "Fixture LS 1.2.0" || row.Overrides.Command != path || row.Overrides.Arguments == nil || !slices.Equal(*row.Overrides.Arguments, offer.Arguments) {
		t.Fatalf("selected server = %+v", row)
	}
	if drafts := l.drafts(); l.layer != core.ServerLayerLocal || len(drafts) != 1 || drafts[0].Document.Layer != core.ServerLayerLocal || source.saves != 0 {
		t.Fatalf("drafts = %+v, saves = %d", drafts, source.saves)
	}
}

func TestLanguageServersBrowseAlternativesWithActiveProvider(t *testing.T) {
	source := newServerSource(t)
	first := marketplace.ServerOffer{ID: "first", Name: "First LS", Releases: []marketplace.ServerRelease{{Version: "2.0"}}}
	second := marketplace.ServerOffer{
		ID: "second", Name: "Second LS", Focus: "diagnostics",
		InitializationOptions:  json.RawMessage(`{"check":true}`),
		WorkspaceConfiguration: json.RawMessage(`{"level":"warn"}`),
		Releases: []marketplace.ServerRelease{
			{Version: "2.0"}, {Version: "1.0", URL: "https://downloads.example.org/second.zip", SHA256: fixtureDigest},
		},
	}
	path := filepath.Join(t.TempDir(), "second")
	w := newWindow(NewController(Options{
		LanguageServers: source,
		ServerReleases: func(context.Context) (marketplace.ServerCatalog, error) {
			return marketplace.ServerCatalog{"alpha": {first, {ID: "unsupported", Name: "Unsupported"}, second}}, nil
		},
		DownloadServer: func(_ context.Context, release marketplace.ServerRelease, _ func(commandinstall.Progress)) (string, error) {
			if release != second.Releases[1] {
				return "", errors.New("wrong server or version")
			}
			return path, nil
		},
	}), Values{})
	w.sess.page = pageLanguageServers
	d := openWindow(t, w, func(config *app.Config) { config.Height = 1000 })
	l := w.languageServers
	d.until("configured server and catalog", func() bool { return d.has("Alpha Support") && l.downloads.upstream.status == marketReady })
	if !d.text("First LS · Second LS") {
		t.Fatal("configured language does not preview the servers available for this platform")
	}
	d.click(i18n.Shared(i18n.English, "desktop.languageServers.more"))
	d.until("both alternatives", func() bool { return d.text(first.Name) && d.text(second.Name) })
	d.click(i18n.Shared(i18n.English, "desktop.languageServers.version"))
	d.click("1.0")
	d.until("second server version", func() bool { return l.downloads.upstream.selected[second.ID] == "1.0" })
	d.click(i18n.Shared(i18n.English, "native.download"))
	d.until("second archive", func() bool { return d.wrapped(second.Releases[1].URL) })
	warning := i18n.SharedFormat(i18n.English, "desktop.languageServers.specialized", map[string]string{"focus": i18n.Shared(i18n.English, "desktop.languageServers.diagnostics")})
	if !d.wrapped(warning) || l.downloads.upstream.selected[first.ID] != "" {
		t.Fatal("missing role warning or version choice leaked to another server")
	}
	d.click(i18n.Shared(i18n.English, "desktop.marketplace.install"))
	d.until("second server draft", func() bool { return l.rows["alpha"].Overrides.Command == path && d.has("Second LS 1.0") })
	defaults := l.rows["alpha"].Overrides
	if defaults.InitializationOptions["check"] != true || defaults.WorkspaceConfiguration["level"] != "warn" {
		t.Fatalf("selected server defaults = %+v", defaults)
	}
	d.click("Alpha Support")
	d.until("switch back to the plugin", func() bool {
		row := l.rows["alpha"]
		return row.Server != nil && row.Server.PluginID != "" && !l.writing() && row.Overrides.Empty()
	})
	if !d.has("Second LS 1.0") || source.saves != 0 {
		t.Fatal("switching should keep both choices without saving")
	}
}

func TestLanguageServersFindOptionalLanguageByReleaseName(t *testing.T) {
	source := newServerSource(t)
	source.files.ProjectLanguages = map[string]bool{"beta": true}
	source.files.Optional = map[string]bool{"text": true}
	w, d := languageServersWindow(t, source)
	l := w.languageServers
	if got := l.filteredLanguages(); !slices.Equal(got, []string{"beta", "alpha"}) {
		t.Fatalf("project ordering: %v", got)
	}
	l.downloads.upstream.offers = marketplace.ServerCatalog{"text": {{ID: "fixture", Name: "Sample LS"}}}
	d.click(i18n.Shared(i18n.English, "desktop.languageServers.search"))
	d.typeText("sample ls")
	d.until("the optional language", func() bool { return slices.Equal(l.filteredLanguages(), []string{"text"}) })
	d.click("text")
	d.until("the selected language", func() bool { return l.language == "text" })
	l.query = ""
	if !slices.Contains(l.filteredLanguages(), "text") {
		t.Fatal("selected language disappeared")
	}
}

func TestLanguageServersCompatibleRelease(t *testing.T) {
	offer := marketplace.ServerOffer{Probe: []string{"compiler", "version"}, ToolVersion: "1.2.5", Releases: []marketplace.ServerRelease{
		{Version: "1.20.1-beta", Compatible: "1.20", Prerelease: true}, {Version: "1.20.0", Compatible: "1.20"}, {Version: "1.2.3", Compatible: "1.2"}, {Version: "1.2.2", Compatible: "1.2"},
	}}
	for key, want := range map[string]string{"": "1.2.3", "latest": "1.20.0", "1.2.2": "1.2.2"} {
		if _, _, r := serverVersion(offer, key); r.Version != want {
			t.Errorf("%s: %v", key, r)
		}
	}
	offer.ToolVersion = "1.21.0"
	if _, _, r := serverVersion(offer, "compatible"); r.Version != "" {
		t.Fatalf("mismatched toolchain picked %s", r.Version)
	}
}
