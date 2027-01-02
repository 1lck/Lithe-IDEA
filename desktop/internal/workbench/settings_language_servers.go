package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginruntime"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
)

// agentRunTimeout bounds each call that opens a conversation; the run itself has no limit.
const agentRunTimeout = 30 * time.Second

// serverFileFormat is the shape of a language's file in the first message of a tuning conversation.
const serverFileFormat = `{"server":"<server key>","servers":{"<server key>":{"displayName":"","command":"","arguments":[],"environment":{},"initializationOptions":{},"workspaceConfiguration":{},"script":{"path":"scripts/<file name>","command":["<interpreter>"]}}}}`

var errAgentUnavailable = errors.New("no enabled plugin runs agents")

// settingsLanguageServers is the Language Servers page's adapter onto the workbench. All calls
// run on the settings window's background workers.
type settingsLanguageServers struct {
	app       *App
	languages *syntax.Registry
}

func (s settingsLanguageServers) recordFailure(ctx context.Context, operation string, err error) {
	(settingsToolchains{app: s.app}).recordFailure(ctx, operation, err)
}

// download stages a verified upstream binary. Only Apply can make this executable active.
func (s settingsLanguageServers) download(ctx context.Context, release marketplace.ServerRelease, progress func(pluginruntime.Progress)) (path string, err error) {
	defer func() { s.recordFailure(ctx, "language_server_download", err) }()
	service := s.app.plugins
	if service == nil || service.Settings == nil || service.RuntimeDownloader == nil {
		return "", pluginservice.ErrAssembly
	}
	workspace := s.projectRoot()
	if release.Method == "toolchain" {
		return pluginservice.ResolveServerProgram(release.Executable, workspace)
	}
	if release.Runtime != "" {
		if _, err := pluginservice.ResolveServerProgram(release.Runtime, workspace); err != nil {
			return "", err
		}
	}
	if release.State != "" {
		if err := os.MkdirAll(release.State, 0700); err != nil {
			return "", err
		}
	}
	source := release.Executable
	if release.Installer != nil {
		source = release.Source
		if source == "" {
			location, err := url.Parse(release.URL)
			if err != nil {
				return "", err
			}
			source = filepath.Base(location.Path)
		}
	}
	manager := pluginruntime.Manager{
		Root:       filepath.Join(service.Settings.PreferenceDirectory(), "lsp", "runtimes"),
		Downloader: service.RuntimeDownloader,
	}
	run, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	installation, err := manager.Prepare(run, pluginruntime.Artifact{
		ID: source, Version: release.Version, CacheKey: release.SHA256,
		RequireExecutable: release.Installer == nil && release.Runtime == "",
		URL:               release.URL, SHA256: release.SHA256, Archive: release.Archive, Executable: source,
	}, func(_ context.Context, candidate pluginruntime.Installation) error {
		if release.Installer != nil || release.Runtime != "" {
			return nil
		} // Prepare checks that the entry is a regular file.
		_, err := exec.LookPath(candidate.Executable)
		return err
	}, func(value pluginruntime.Progress) {
		if value.Cause != nil {
			s.app.recordPluginRuntimeIssue(ctx, value.Cause)
		}
		if progress != nil && !(release.Installer != nil && value.Phase == "ready") {
			progress(value)
		}
	})
	if err != nil {
		return "", err
	}
	if release.Installer != nil {
		return installServerPackage(run, filepath.Join(service.Settings.PreferenceDirectory(), "lsp", "packages"), workspace, release, installation.Executable, progress)
	}
	return installation.Executable, nil
}

func (s settingsLanguageServers) installed(ctx context.Context) (pluginservice.InstalledSnapshot, map[string]string, error) {
	if s.app.plugins == nil {
		return pluginservice.InstalledSnapshot{}, nil, pluginservice.ErrAssembly
	}
	entries, err := s.app.plugins.CurrentInstalled(ctx)
	if err != nil {
		return pluginservice.InstalledSnapshot{}, nil, err
	}
	// A package that cannot be read offers no server; the plugin page shows its failure.
	snapshot, err := s.app.plugins.ReadInstalled(ctx, entries)
	s.recordFailure(ctx, "language_server_settings_plugins", err)
	facts, err := installedPluginFacts(ctx, s.app.plugins, entries, nil)
	s.recordFailure(ctx, "language_server_settings_plugins", err)
	names := make(map[string]string)
	for _, item := range facts {
		for _, capability := range item.Capabilities {
			if capability.Kind == settingswindow.CapabilityLanguageServer && capability.ID != "" {
				names[capability.ID] = capability.Title
			}
		}
	}
	return snapshot, names, ctx.Err()
}

func (s settingsLanguageServers) Load(ctx context.Context, previous *settingswindow.LanguageServerFiles) (files settingswindow.LanguageServerFiles, err error) {
	defer func() { s.recordFailure(ctx, "language_server_settings_load", err) }()
	snapshot, names, err := s.installed(ctx)
	if err != nil {
		return files, err
	}
	files.AgentReady = len(snapshot.WorkspaceExporters("agent.run.start", 1)) > 0
	layers := []string{core.ServerLayerGlobal}
	if root := s.app.toolchainRoot.Load(); root != nil && *root != "" {
		files.Workspace = *root
		if workspace, ok := s.app.plugins.Contexts.ByPath(*root); ok && workspace.Trusted {
			files.Trusted = true
			layers = append(layers, core.ServerLayerProject, core.ServerLayerLocal)
		}
	}
	for _, layer := range layers {
		if layer == core.ServerLayerLocal {
			continue
		}
		configured, err := s.app.plugins.ConfiguredServerLanguages(layer, files.Workspace)
		if err != nil {
			return files, err
		}
		for _, id := range configured {
			if _, known := s.languages.Language(id); known && names[id] == "" {
				names[id] = syntax.BundledLanguageName(id)
			}
		}
	}
	files.Optional = make(map[string]bool)
	var sources []core.SearchLanguageSource
	for _, id := range s.languages.KnownLanguageIDs() {
		language, ok := s.languages.Language(id)
		if !ok || len(language.Extensions)+len(language.FileNames) == 0 {
			continue
		}
		sources = append(sources, core.SearchLanguageSource{LanguageID: id, FileExtensions: language.Extensions, FileNames: language.FileNames})
		if _, exists := names[id]; !exists && !slices.Contains(syntax.CommonLanguageIDs(), id) {
			files.Optional[id] = true
			names[id] = ""
		}
	}
	if files.Trusted {
		detected, searchErr := core.NewClient().SearchWorkspaceLanguages(ctx, files.Workspace, sources)
		s.recordFailure(ctx, "language_server_workspace_languages", searchErr)
		files.ProjectLanguages = make(map[string]bool, len(detected))
		for _, id := range detected {
			files.ProjectLanguages[id] = true
		}
	}
	files.Languages = settingswindow.ServerLanguages(s.languages, names)
	for _, layer := range layers {
		var scripts []string
		for _, each := range files.Languages {
			document, err := s.app.plugins.ServerDocument(ctx, layer, files.Workspace, each.ID)
			if err != nil {
				return files, err
			}
			files.Documents = append(files.Documents, document)
			scripts = append(scripts, settingswindow.LanguageServerScripts(document.Text)...)
		}
		slices.Sort(scripts)
		files.Documents = append(files.Documents, s.scripts(ctx, files.Workspace, layer, slices.Compact(scripts))...)
	}
	if previous != nil && previous.Workspace == files.Workspace {
		s.restartChanged(ctx, snapshot, *previous, files)
	}
	return files, nil
}

// scripts reads the scripts that can be read; the others are left out of the editor, and a
// start reports them.
func (s settingsLanguageServers) scripts(ctx context.Context, workspace, layer string, paths []string) []pluginservice.ServerDocument {
	var documents []pluginservice.ServerDocument
	for _, path := range paths {
		document, err := s.app.plugins.ServerScript(ctx, layer, workspace, path)
		if err != nil {
			s.recordFailure(ctx, "language_server_settings_script", err)
			continue
		}
		documents = append(documents, document)
	}
	return documents
}

func (s settingsLanguageServers) Preview(ctx context.Context, request settingswindow.LanguageServerPreviewRequest) (preview settingswindow.LanguageServerPreview, err error) {
	defer func() { s.recordFailure(ctx, "language_server_settings_preview", err) }()
	entries, err := s.app.plugins.CurrentInstalled(ctx)
	if err != nil {
		return preview, err
	}
	snapshot, err := s.app.plugins.ReadInstalled(ctx, entries)
	s.recordFailure(ctx, "language_server_settings_plugins", err)
	order := []string{core.ServerLayerGlobal, core.ServerLayerProject, core.ServerLayerLocal}
	for _, each := range request.Files.Languages {
		texts, asked := request.Texts[each.ID]
		if !asked {
			continue
		}
		row := settingswindow.LanguageServerRow{LanguageServerLanguage: each}
		if row.ServerConfiguration, err = s.app.plugins.PreviewServer(ctx, snapshot, each.ID, request.Files.Trusted, texts); err != nil {
			return preview, err
		}
		// A stronger scope can change the running server, but must not leak its
		// executable, options or extra choices into the form of a weaker scope.
		scoped := maps.Clone(texts)
		at := max(slices.Index(order, request.Layer), 0)
		for _, layer := range order[at+1:] {
			delete(scoped, layer)
		}
		row.Form = row.ServerConfiguration
		if len(scoped) != len(texts) {
			row.Form, err = s.app.plugins.PreviewServer(ctx, snapshot, each.ID, request.Files.Trusted, scoped)
			if err != nil {
				return preview, err
			}
		}
		fallback := row.Form
		if text, ok := scoped[request.Layer]; ok && row.Form.ChosenBy == request.Layer {
			cleared, editErr := s.app.plugins.EditServerText(ctx, text, []core.ServerConfigurationEdit{{Kind: "select"}})
			if editErr != nil {
				return preview, editErr
			}
			scoped[request.Layer] = cleared
			fallback, err = s.app.plugins.PreviewServer(ctx, snapshot, each.ID, request.Files.Trusted, scoped)
			if err != nil {
				return preview, err
			}
		}
		row.Fallback, row.FallbackChosen = fallback.Server, fallback.ChosenBy != ""
		preview.Rows = append(preview.Rows, row)
	}
	if request.Files.Trusted && !s.trusted(request.Files.Workspace) {
		return preview, pluginservice.ErrContextExpired
	}
	for _, script := range request.Scripts {
		preview.Scripts = append(preview.Scripts, s.scripts(ctx, request.Files.Workspace, script.Layer, []string{script.Path})...)
	}
	return preview, ctx.Err()
}

func (s settingsLanguageServers) trusted(root string) bool {
	workspace, ok := s.app.plugins.Contexts.ByPath(root)
	return ok && workspace.Trusted
}

func (s settingsLanguageServers) Edit(ctx context.Context, text string, edits []core.ServerConfigurationEdit) (string, error) {
	return s.app.plugins.EditServerText(ctx, text, edits)
}

func (s settingsLanguageServers) Save(ctx context.Context, files settingswindow.LanguageServerFiles, drafts []settingswindow.LanguageServerDraft) (written []pluginservice.ServerDocument, err error) {
	ctx = s.app.performedIn(ctx, "settings.languageServers.save", surfaceButton)
	defer func() { s.recordFailure(ctx, "language_server_settings_save", err) }()
	after := files
	after.Documents = slices.Clone(files.Documents)
	for _, draft := range drafts {
		if draft.Document.Layer != core.ServerLayerGlobal && !s.trusted(files.Workspace) {
			err = pluginservice.ErrContextExpired
			break
		}
		var document pluginservice.ServerDocument
		if document, err = s.app.plugins.SaveServerDocument(ctx, draft.Document, files.Workspace, draft.Text); err != nil {
			break
		}
		written = append(written, document)
		at := slices.IndexFunc(after.Documents, func(each pluginservice.ServerDocument) bool {
			return each.Path() == document.Path()
		})
		if at < 0 {
			after.Documents = append(after.Documents, document)
		} else {
			after.Documents[at] = document
		}
	}
	if len(written) > 0 {
		snapshot, _, readErr := s.installed(ctx)
		if readErr != nil {
			return written, errors.Join(err, readErr)
		}
		s.restartChanged(ctx, snapshot, files, after)
	}
	return written, err
}

// restartChanged restarts the servers that start differently with after than with before.
func (s settingsLanguageServers) restartChanged(ctx context.Context, snapshot pluginservice.InstalledSnapshot, before, after settingswindow.LanguageServerFiles) {
	// The local and shared JSON files reference a single scripts directory.
	scriptKey := func(layer, path string) string {
		if layer == core.ServerLayerLocal {
			layer = core.ServerLayerProject
		}
		return layer + "/" + path
	}
	read := func(files settingswindow.LanguageServerFiles) (texts map[string]map[string]string, scripts map[string]string) {
		texts, scripts = make(map[string]map[string]string), make(map[string]string)
		for _, document := range files.Documents {
			switch {
			case document.Script != "":
				scripts[scriptKey(document.Layer, document.Script)] = document.Text
			case document.Exists():
				if texts[document.Language] == nil {
					texts[document.Language] = make(map[string]string)
				}
				texts[document.Language][document.Layer] = document.Text
			}
		}
		return texts, scripts
	}
	oldTexts, oldScripts := read(before)
	newTexts, newScripts := read(after)
	changed := func(id string, old, next map[string]string, oldTrust, newTrust bool) bool {
		a, oldErr := s.app.plugins.PreviewServer(ctx, snapshot, id, oldTrust, old)
		b, newErr := s.app.plugins.PreviewServer(ctx, snapshot, id, newTrust, next)
		if err := errors.Join(oldErr, newErr); err != nil {
			s.recordFailure(ctx, "language_server_settings_restart", err)
			return false
		}
		if !reflect.DeepEqual(a.Server, b.Server) || !reflect.DeepEqual(a.Overrides, b.Overrides) || !reflect.DeepEqual(a.Script, b.Script) {
			return true
		}
		if b.Script != nil {
			script := scriptKey(b.Script.Layer, b.Script.Path)
			return oldScripts[script] != newScripts[script]
		}
		return false
	}
	// Removing the last file of an uncommon language can also remove its row.
	// Include those languages so their old servers are stopped on reload.
	languages := make(map[string]bool)
	for _, each := range before.Languages {
		languages[each.ID] = true
	}
	for _, each := range after.Languages {
		languages[each.ID] = true
	}
	scriptsChanged := !maps.Equal(oldScripts, newScripts)
	var project, global []string
	for _, id := range slices.Sorted(maps.Keys(languages)) {
		old, next := oldTexts[id], newTexts[id]
		if !scriptsChanged && before.Trusted == after.Trusted && maps.Equal(old, next) {
			continue
		}
		if changed(id, old, next, before.Trusted, after.Trusted) {
			project = append(project, id)
		}
		// Other projects only share the global layer. Core ignores both project
		// documents with projectCodeAllowed=false.
		if changed(id, old, next, false, false) {
			global = append(global, id)
		}
	}
	if len(project)+len(global) > 0 {
		s.app.post(func(a *App) {
			for _, tab := range a.openTabs() {
				languages := global
				if tab.project != nil && tab.project.root == after.Workspace {
					languages = project
				}
				for _, id := range languages {
					tab.restartLanguage(id)
				}
			}
		})
	}
}

// AskAgent starts a run of an agent in the project and shows its conversation. The agent reads
// the project and its own memory; Lithe only tells it what is configured and how.
func (s settingsLanguageServers) AskAgent(ctx context.Context, files settingswindow.LanguageServerFiles, row settingswindow.LanguageServerRow) (err error) {
	ctx = s.app.performedIn(ctx, "settings.languageServers.askAgent", surfaceButton)
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	defer func() { s.recordFailure(ctx, "language_server_settings_agent", err) }()
	snapshot, _, err := s.installed(ctx)
	if err != nil {
		return err
	}
	if !s.trusted(files.Workspace) {
		return errAgentUnavailable
	}
	providers := slices.Sorted(maps.Keys(snapshot.WorkspaceExporters("agent.run.start", 1)))
	if len(providers) == 0 {
		return errAgentUnavailable
	}
	language := i18n.English
	if s.app.shared.text.Load() == i18n.For(i18n.Chinese) {
		language = i18n.Chinese
	}
	global, err := s.app.plugins.ServerDocument(ctx, core.ServerLayerGlobal, "", row.ID)
	if err != nil {
		return err
	}
	server, key := i18n.Shared(language, "desktop.languageServers.none"), "-"
	if row.Server != nil {
		server, key = row.Server.DisplayName, row.Server.Key
	}
	params, err := json.Marshal(map[string]string{
		"title": i18n.SharedFormat(language, "desktop.languageServers.agentTitle", map[string]string{"language": row.Name}),
		"prompt": i18n.SharedFormat(language, "desktop.languageServers.agentPrompt", map[string]string{
			"language": row.Name, "languageID": row.ID, "server": server, "serverKey": key,
			"globalFile": global.Path(), "format": serverFileFormat,
		}),
		"language": language.Code(),
	})
	if err != nil {
		return err
	}
	return openAgentConversation(func(function string, params json.RawMessage) (json.RawMessage, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return s.app.plugins.CallWorkspaceExport(ctx, files.Workspace, providers[0], function, 1, params, agentRunTimeout)
	}, params)
}

// openAgentConversation starts a run with params and shows its conversation, which exists once
// the run is past starting. An agent that fails to start returns its reason.
func openAgentConversation(call func(function string, params json.RawMessage) (json.RawMessage, error), params json.RawMessage) error {
	started, err := call("agent.run.start", params)
	if err != nil {
		return err
	}
	var run struct{ RunID string }
	if err := json.Unmarshal(started, &run); err != nil {
		return err
	}
	if run.RunID == "" {
		return errAgentUnavailable
	}
	known, err := json.Marshal(map[string]string{"runId": run.RunID, "state": "starting"})
	if err != nil {
		return err
	}
	// Each wait answers on a change, or at the provider's own limit with the same state.
	for {
		answer, err := call("agent.run.wait", known)
		if err != nil {
			return err
		}
		var status struct{ State, Reason string }
		if err := json.Unmarshal(answer, &status); err != nil {
			return err
		}
		switch status.State {
		case "starting":
			continue
		case "failed":
			if status.Reason != "" {
				return errors.New(status.Reason)
			}
			return errAgentUnavailable
		case "":
			return errAgentUnavailable
		}
		_, err = call("agent.run.show", started)
		return err
	}
}
