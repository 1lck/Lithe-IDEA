package pluginservice

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	pathpkg "path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprocess"
	"github.com/1lck/Lithe-IDEA/desktop/internal/configfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
)

// The user's language-server configuration: each language has a document of its own, <language>.json,
// in the preference directory for every project, and in the project a shared one and a
// machine-local <language>.local.json. Scripts live beside the document that names them.
const (
	globalServerDirectory  = "lsp"
	projectServerDirectory = ".lithe/lsp"
	projectIgnoreFile      = ".lithe/.gitignore"
	localServersIgnoreLine = "/lsp/*.local.json"

	maxServerDocumentBytes = 1 << 20
	maxIgnoreFileBytes     = 64 << 10
	maxScriptErrorBytes    = 4 << 10
)

// ErrServerNotSelected reports that a feature needs its own plugin's language server while the
// user runs another one for the language.
var ErrServerNotSelected = errors.New("the plugin's language server is not the one selected for the language")

// ErrInsideProject reports a program the configuration names that lies in the project, which
// opening the project must not run.
var ErrInsideProject = errors.New("a language server program must not be inside the project")

// ErrScriptInterpreter reports a tuning script nothing names an interpreter for.
var ErrScriptInterpreter = errors.New("the tuning script names no interpreter: add a #! line or set script.command")

// ScriptError is a failed tuning script. The server starts with its untuned configuration.
type ScriptError struct {
	Path   string
	Detail string
	Err    error
}

func (e *ScriptError) Error() string {
	// Detail can contain arbitrary stderr, including the project's environment.
	return fmt.Sprintf("tuning script %s: %v", filepath.Base(e.Path), e.Err)
}

func (e *ScriptError) Unwrap() error { return e.Err }

// serverConfigurationKernel is the part of Core that owns the configuration's rules.
type serverConfigurationKernel interface {
	ResolveServerConfiguration(context.Context, core.ServerConfigurationRequest) (core.ServerConfiguration, error)
	ApplyServerOverrides(context.Context, *core.PluginBackendPlan, core.ServerOverrides) (core.PluginBackendPlan, error)
	PlanServerScript(context.Context, core.ServerScriptRequest) (core.ServerScriptRun, error)
	ApplyServerScript(context.Context, core.PluginBackendPlan, string) (core.PluginBackendPlan, error)
	EditServerConfiguration(context.Context, *string, []core.ServerConfigurationEdit) (string, error)
}

// ServerDocument is one captured configuration document or tuning script; saving it refuses to
// overwrite a later change.
type ServerDocument struct {
	Layer string
	// Language is the language a configuration document is for, empty for a script.
	Language string
	// Script is a tuning script's path relative to the layer's directory, empty for a document.
	Script string
	// Text is the document, empty when the file does not exist.
	Text     string
	snapshot configfile.Snapshot
}

// Path is where the document is or would be created.
func (d ServerDocument) Path() string { return d.snapshot.Path() }

// Exists reports whether the file exists.
func (d ServerDocument) Exists() bool { return d.snapshot.Exists() }

// serverDirectory is the root a layer's files are read below and its directory there.
func (s *Service) serverDirectory(layer, workspace string) (root, directory string, err error) {
	switch layer {
	case core.ServerLayerGlobal:
		if s.Settings == nil {
			return "", "", ErrAssembly
		}
		return s.Settings.PreferenceDirectory(), globalServerDirectory, nil
	case core.ServerLayerProject, core.ServerLayerLocal:
		if workspace == "" {
			return "", "", ErrContextExpired
		}
		return workspace, projectServerDirectory, nil
	}
	return "", "", fmt.Errorf("unknown language server configuration layer %q", layer)
}

// ConfiguredServerLanguages finds the existing files that should also appear in
// settings. A trusted project's local and shared files occupy the same directory.
func (s *Service) ConfiguredServerLanguages(layer, workspace string) ([]string, error) {
	root, directory, err := s.serverDirectory(layer, workspace)
	if err != nil {
		return nil, err
	}
	base, err := os.OpenRoot(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer base.Close()
	entries, err := fs.ReadDir(base.FS(), directory)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), ".json")
		if !ok || entry.IsDir() {
			continue
		}
		if layer == core.ServerLayerProject {
			id = strings.TrimSuffix(id, ".local")
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// ServerDocument reads one layer's document of a language without creating anything.
func (s *Service) ServerDocument(ctx context.Context, layer, workspace, languageID string) (ServerDocument, error) {
	// A plugin's language IDs hold none of these (Core's is_language_id).
	if languageID == "" || strings.ContainsAny(languageID, `./\:`) {
		return ServerDocument{}, fmt.Errorf("%w: language %q names no file", configfile.ErrTarget, languageID)
	}
	name := languageID + ".json"
	if layer == core.ServerLayerLocal {
		name = languageID + ".local.json"
	}
	return s.captureServerFile(ctx, ServerDocument{Layer: layer, Language: languageID}, workspace, name)
}

// ServerScript reads the tuning script at path, relative to the layer's directory.
func (s *Service) ServerScript(ctx context.Context, layer, workspace, path string) (ServerDocument, error) {
	// Core refuses such a path when it starts a server; the settings page also reads the
	// scripts of a text that is still being edited.
	if !strings.HasPrefix(path, "scripts/") || pathpkg.Clean(path) != path || strings.ContainsAny(path, `\:`) || !filepath.IsLocal(filepath.FromSlash(path)) {
		return ServerDocument{}, fmt.Errorf("%w: %q is not a script path", configfile.ErrTarget, path)
	}
	return s.captureServerFile(ctx, ServerDocument{Layer: layer, Script: path}, workspace, path)
}

// captureServerFile reads the file name of document's layer. configfile refuses links that lead
// outside the root, so a script is the file the user sees beside the document.
func (s *Service) captureServerFile(ctx context.Context, document ServerDocument, workspace, name string) (ServerDocument, error) {
	root, directory, err := s.serverDirectory(document.Layer, workspace)
	if err != nil {
		return ServerDocument{}, err
	}
	if document.snapshot, err = configfile.Capture(ctx, root, pathpkg.Join(directory, name), maxServerDocumentBytes); err != nil {
		return ServerDocument{}, err
	}
	text, err := document.snapshot.Text()
	if err != nil {
		return ServerDocument{}, err
	}
	if text != nil {
		document.Text = *text
	}
	return document, nil
}

// EditServerText applies edits to the text of a document and formats it, writing nothing; no
// edits only format.
func (s *Service) EditServerText(ctx context.Context, text string, edits []core.ServerConfigurationEdit) (string, error) {
	if s.serverKernel == nil {
		return "", ErrAssembly
	}
	return s.serverKernel.EditServerConfiguration(ctx, &text, edits)
}

// SaveServerDocument writes a document and returns what it wrote: a configuration is validated and
// formatted first, a script is written as it is. Machine-local documents are added to
// .lithe/.gitignore first, so they are never shared by accident.
func (s *Service) SaveServerDocument(ctx context.Context, document ServerDocument, workspace, text string) (ServerDocument, error) {
	if document.Script == "" {
		formatted, err := s.EditServerText(ctx, text, nil)
		if err != nil {
			return document, err
		}
		text = formatted
	}
	if document.Layer == core.ServerLayerLocal && document.Script == "" {
		if err := ignoreLocalServers(ctx, workspace); err != nil {
			return document, err
		}
	}
	if _, err := document.snapshot.Replace(ctx, []byte(text), nil); err != nil {
		return document, err
	}
	if document.Script != "" {
		return s.ServerScript(ctx, document.Layer, workspace, document.Script)
	}
	return s.ServerDocument(ctx, document.Layer, workspace, document.Language)
}

// EditServers applies edits to one layer's document of a language on disk and reports whether it changed.
func (s *Service) EditServers(ctx context.Context, layer, workspace, languageID string, edits []core.ServerConfigurationEdit) (bool, error) {
	if s.serverKernel == nil {
		return false, ErrAssembly
	}
	document, err := s.ServerDocument(ctx, layer, workspace, languageID)
	if err != nil {
		return false, err
	}
	text, err := s.serverKernel.EditServerConfiguration(ctx, &document.Text, edits)
	if err != nil {
		return false, err
	}
	if text == document.Text {
		return false, nil
	}
	_, err = s.SaveServerDocument(ctx, document, workspace, text)
	return err == nil, err
}

// selectEnabledServers makes a newly enabled plugin's server the choice for the languages another
// enabled plugin serves too (Core's selectLanguageServer step).
func (s *Service) selectEnabledServers(ctx context.Context, id string, languages []string) ([]string, error) {
	if len(languages) == 0 || s.serverKernel == nil {
		return nil, nil
	}
	var selected []string
	var failures []error
	for _, language := range languages {
		edit := core.ServerConfigurationEdit{Kind: "pluginEnabled", PluginID: id, ServerID: language}
		changed, err := s.EditServers(ctx, core.ServerLayerGlobal, "", language, []core.ServerConfigurationEdit{edit})
		if err != nil {
			failures = append(failures, fmt.Errorf("select the %s language server of %s: %w", language, id, err))
		} else if changed {
			selected = append(selected, language)
		}
	}
	return selected, errors.Join(failures...)
}

func ignoreLocalServers(ctx context.Context, workspace string) error {
	snapshot, err := configfile.Capture(ctx, workspace, projectIgnoreFile, maxIgnoreFileBytes)
	if err != nil {
		return err
	}
	content := string(snapshot.Bytes())
	for line := range strings.Lines(content) {
		if strings.TrimSpace(line) == localServersIgnoreLine {
			return nil
		}
	}
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	_, err = snapshot.Replace(ctx, []byte(content+localServersIgnoreLine+"\n"), nil)
	return err
}

// LanguageServerChoice is what the settings page and a start know about one language: Core's
// resolution and the documents that could not be read.
type LanguageServerChoice struct {
	core.ServerConfiguration
	// Issues are unreadable documents; the others still apply.
	Issues error
}

// LanguageServers resolves which server runs for languageID in workspace, which may be empty.
func (s *Service) LanguageServers(ctx context.Context, entries []pluginmanager.Entry, languageID, workspace string, trusted bool) (LanguageServerChoice, error) {
	snapshot, err := s.ReadInstalled(ctx, entries)
	if s.serverKernel == nil {
		provider, ok := snapshot.languageServerProvider(languageID, "")
		var choice LanguageServerChoice
		if ok {
			choice.Server = &core.ListedServer{PluginID: provider.entry.Installed.ID}
		}
		return choice, err
	}
	choice, resolveErr := s.resolveServers(ctx, snapshot, languageID, workspace, trusted)
	choice.Issues = errors.Join(err, choice.Issues)
	return choice, resolveErr
}

func (s *Service) resolveServers(ctx context.Context, snapshot InstalledSnapshot, languageID, workspace string, trusted bool) (LanguageServerChoice, error) {
	layers, issues := s.serverLayers(ctx, languageID, workspace, trusted)
	resolved, err := s.resolveLayers(ctx, snapshot, languageID, layers, trusted)
	return LanguageServerChoice{ServerConfiguration: resolved, Issues: issues}, err
}

// PreviewServer resolves languageID as if texts, keyed by layer, were its only documents.
func (s *Service) PreviewServer(ctx context.Context, snapshot InstalledSnapshot, languageID string, trusted bool, texts map[string]string) (core.ServerConfiguration, error) {
	if s.serverKernel == nil {
		return core.ServerConfiguration{}, ErrAssembly
	}
	text := func(layer string) *string {
		if value, ok := texts[layer]; ok {
			return &value
		}
		return nil
	}
	return s.resolveLayers(ctx, snapshot, languageID, core.ServerLayers{
		Global: text(core.ServerLayerGlobal), Project: text(core.ServerLayerProject), Local: text(core.ServerLayerLocal),
	}, trusted)
}

// serverLayers reads a language's documents. The error is why some could not be read.
func (s *Service) serverLayers(ctx context.Context, languageID, workspace string, trusted bool) (core.ServerLayers, error) {
	var issues []error
	read := func(layer string) *string {
		document, err := s.ServerDocument(ctx, layer, workspace, languageID)
		if err != nil {
			issues = append(issues, fmt.Errorf("read the %s language server configuration: %w", layer, err))
			return nil
		}
		if !document.Exists() {
			return nil
		}
		return &document.Text
	}
	layers := core.ServerLayers{Global: read(core.ServerLayerGlobal)}
	// An untrusted project's documents are not even read: they can name programs to run.
	if workspace != "" && trusted {
		layers.Project = read(core.ServerLayerProject)
		layers.Local = read(core.ServerLayerLocal)
	}
	return layers, errors.Join(issues...)
}

func (s *Service) resolveLayers(ctx context.Context, snapshot InstalledSnapshot, languageID string, layers core.ServerLayers, trusted bool) (core.ServerConfiguration, error) {
	request := core.ServerConfigurationRequest{Layers: layers, ProjectCodeAllowed: trusted}
	for i := range snapshot.manifests {
		declared := snapshot.contributions(i)
		for _, server := range declared.LanguageServers {
			if server.LanguageID == languageID {
				request.Candidates = append(request.Candidates, core.ServerCandidate{
					PluginID: declared.PluginID, ServerID: server.LanguageID, DisplayName: declared.Identity.DisplayName,
				})
			}
		}
	}
	return s.serverKernel.ResolveServerConfiguration(ctx, request)
}

// customServerID identifies the sessions of one of the user's own servers, which no plugin owns.
// The digest keeps any key a valid identity, and no plugin ID starts with this prefix.
func customServerID(key, languageID string) string {
	sum := sha256.Sum256([]byte(key + "\x00" + languageID))
	return "user.language-server-" + hex.EncodeToString(sum[:8])
}

// tune applies the user's overrides and then the tuning script to a plugin's plan, or plans the
// user's own server when plan is nil. A failed script is returned beside the plan it did not
// change; any other failure ends the start.
func (s *Service) tune(ctx context.Context, plan *core.PluginBackendPlan, choice LanguageServerChoice, languageID string, request BackendRequest) (core.PluginBackendPlan, *ScriptError, error) {
	if choice.RequiresTrust && request.WorkingDirectory != "" {
		workspace, err := s.workspaceForBackend(ctx, request)
		if err != nil {
			return core.PluginBackendPlan{}, nil, err
		}
		if !workspace.Trusted {
			return core.PluginBackendPlan{}, nil, untrustedLaunch()
		}
	}
	tuned, err := s.serverKernel.ApplyServerOverrides(ctx, plan, choice.Overrides)
	if err != nil || choice.Script == nil {
		return tuned, nil, err
	}
	scripted, err := s.runServerScript(ctx, tuned, *choice.Script, choice.Server.Key, languageID, request)
	if err != nil {
		if ctx.Err() != nil {
			return core.PluginBackendPlan{}, nil, ctx.Err()
		}
		var failure *ScriptError
		if !errors.As(err, &failure) {
			failure = &ScriptError{Path: choice.Script.Path, Err: err}
		}
		return tuned, failure, nil
	}
	return scripted, nil, nil
}

// ServerScriptPath is the file a configuration's script names.
func (s *Service) ServerScriptPath(script core.ServerScript, workspace string) (string, error) {
	root, directory, err := s.serverDirectory(script.Layer, workspace)
	if err != nil {
		return "", err
	}
	return filepath.Join(root, filepath.FromSlash(directory), filepath.FromSlash(script.Path)), nil
}

func (s *Service) runServerScript(ctx context.Context, plan core.PluginBackendPlan, script core.ServerScript, server, languageID string, request BackendRequest) (core.PluginBackendPlan, error) {
	path, err := s.ServerScriptPath(script, request.WorkingDirectory)
	if err != nil {
		return plan, err
	}
	fail := func(err error, detail string) (core.PluginBackendPlan, error) {
		return plan, &ScriptError{Path: path, Detail: strings.TrimSpace(detail), Err: err}
	}
	source, err := s.ServerScript(ctx, script.Layer, request.WorkingDirectory, script.Path)
	if err != nil {
		return fail(err, "")
	}
	if !source.Exists() {
		return fail(os.ErrNotExist, "")
	}
	firstLine, _, _ := strings.Cut(source.Text, "\n")
	run, err := s.serverKernel.PlanServerScript(ctx, core.ServerScriptRequest{
		Script: script, FirstLine: strings.TrimSuffix(firstLine, "\r"), Windows: runtime.GOOS == "windows",
		LanguageID: languageID, Server: server, OS: platformName(), Arch: request.Architecture,
		Workspace: request.WorkingDirectory, Plan: plan,
	})
	if err != nil {
		return fail(err, "")
	}
	if len(run.Command) == 0 {
		return fail(ErrScriptInterpreter, "")
	}
	interpreter, err := ResolveServerProgram(run.Command[0], request.WorkingDirectory)
	if err != nil {
		return fail(err, "")
	}
	output, detail, err := runScriptProcess(ctx, interpreter, append(run.Command[1:len(run.Command):len(run.Command)], path), request.WorkingDirectory, run)
	if err != nil {
		return fail(err, detail)
	}
	scripted, err := s.serverKernel.ApplyServerScript(ctx, plan, output)
	if err != nil {
		return fail(err, detail)
	}
	return scripted, nil
}

// platformName is the contract's name of the operating system.
func platformName() string {
	if runtime.GOOS == "darwin" {
		return "macos"
	}
	return runtime.GOOS
}

// runScriptProcess runs one script to its end, its time limit or its output limit, and ends the
// whole process tree it started.
func runScriptProcess(ctx context.Context, executable string, arguments []string, directory string, run core.ServerScriptRun) (output, detail string, err error) {
	bounded, cancel := context.WithTimeout(ctx, time.Duration(run.TimeoutMilliseconds)*time.Millisecond)
	defer cancel()
	var mu sync.Mutex
	var stdout, stderr strings.Builder
	overflow := false
	process, err := buildprocess.Start(bounded, buildprocess.Spec{
		Executable: executable, Arguments: arguments, WorkingDirectory: directory, Stdin: strings.NewReader(run.Input),
	}, func(stream buildprocess.Stream, text string) {
		mu.Lock()
		defer mu.Unlock()
		if stream == buildprocess.Stderr {
			stderr.WriteString(text[:min(len(text), maxScriptErrorBytes-stderr.Len())])
			return
		}
		if stdout.Len()+len(text) > run.MaximumOutputBytes {
			overflow = true
			cancel()
			return
		}
		stdout.WriteString(text)
	})
	if err != nil {
		return "", "", err
	}
	err = process.Wait()
	mu.Lock()
	defer mu.Unlock()
	switch {
	case overflow:
		err = fmt.Errorf("printed more than %d bytes", run.MaximumOutputBytes)
	case ctx.Err() != nil:
		err = ctx.Err()
	case bounded.Err() != nil:
		err = fmt.Errorf("did not finish within %d ms: %w", run.TimeoutMilliseconds, bounded.Err())
	}
	return stdout.String(), stderr.String(), err
}

// ResolveServerProgram finds a program the user's configuration names, on PATH or by absolute path, and
// refuses one inside the project: servers start when a file opens.
func ResolveServerProgram(command, workspace string) (string, error) {
	path := command
	if !filepath.IsAbs(command) {
		if strings.ContainsAny(command, `/\`) {
			return "", fmt.Errorf("%q must be a command on PATH or an absolute path", command)
		}
		found, err := exec.LookPath(command)
		if err != nil {
			return "", err
		}
		path = found
	} else if _, err := exec.LookPath(command); err != nil {
		return "", err
	}
	inside, err := insideDirectory(path, workspace)
	if err != nil {
		return "", err
	}
	if inside {
		return "", fmt.Errorf("%w: %s", ErrInsideProject, filepath.Base(path))
	}
	return path, nil
}

// insideDirectory compares native file identities, so letter case and links cannot hide that path,
// or the file it links to, is below directory.
func insideDirectory(path, directory string) (bool, error) {
	if directory == "" {
		return false, nil
	}
	root, err := os.Stat(directory)
	if err != nil {
		return false, err
	}
	actual, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false, err
	}
	for _, start := range []string{path, actual} {
		for current := filepath.Dir(start); ; current = filepath.Dir(current) {
			info, err := os.Stat(current)
			if err != nil {
				return false, err
			}
			if os.SameFile(info, root) {
				return true, nil
			}
			if current == filepath.Dir(current) {
				break
			}
		}
	}
	return false, nil
}

// startCustomServer starts a server of the user's own. It has no package, so nothing but the
// user's configuration decides its command line and it gets no host services.
func (s *Service) startCustomServer(ctx context.Context, languageID string, choice LanguageServerChoice, request BackendRequest) (*LanguageSession, error) {
	id := customServerID(choice.Server.Key, languageID)
	if request.ProviderSelected != nil {
		request.ProviderSelected(id, "")
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	attempt := core.StartPluginAttempt(id, core.OperationLanguageServerStart, core.OriginOf(ctx).Operation)
	fail := func(cause error) (*LanguageSession, error) {
		s.EndAttempt(ctx, attempt, core.StageResolve, cause)
		return nil, cause
	}
	if choice.RequiresTrust && !request.ProjectCodeAllowed {
		return fail(untrustedLaunch())
	}
	workspace, err := s.workspaceForBackend(ctx, request)
	if err != nil {
		return fail(err)
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	plan, scriptErr, err := s.tune(ctx, nil, choice, languageID, request)
	if err != nil {
		return fail(err)
	}
	executable, err := ResolveServerProgram(plan.Launch.Command, request.WorkingDirectory)
	if err != nil {
		return fail(err)
	}
	workspaceID := ""
	if workspace.Path != "" && s.Contexts != nil {
		workspaceID = s.Contexts.RootID(id, workspace.Path)
	}
	started, err := s.Backend.Start(ctx, pluginbackend.StartRequest{
		PluginID: id, ProviderID: LanguageServerProviderIDForWorkspace(id, workspaceID), LanguageID: languageID,
		Attempt: attempt, Architecture: request.Architecture, RootURI: request.RootURI, WorkingDirectory: request.WorkingDirectory,
		ProjectCodeAllowed: request.ProjectCodeAllowed, Plan: &plan, Executable: executable,
	})
	if err != nil {
		return fail(err)
	}
	session := &LanguageSession{
		PluginID: id, PluginName: choice.Server.DisplayName, LanguageID: languageID, ServerKey: choice.Server.Key,
		workspace: request.WorkingDirectory, Session: started, ContextID: workspace.ContextID,
		ContextGeneration: workspace.Generation, WorkspaceID: workspaceID,
	}
	s.finishTuning(session, choice, scriptErr)
	return session, nil
}

// finishTuning records what the configuration did to a session and what it could not do.
func (s *Service) finishTuning(session *LanguageSession, choice LanguageServerChoice, scriptErr *ScriptError) {
	session.ServerKey = choice.Server.Key
	session.Configured = choice.RequiresTrust || choice.ChosenBy != "" || !choice.Overrides.Empty()
	session.overrides = choice.Overrides
	var issues []error
	if choice.Issues != nil {
		issues = append(issues, choice.Issues)
	}
	for _, problem := range choice.Problems {
		issues = append(issues, &ServerConfigurationError{Language: session.LanguageID, Problem: problem})
	}
	if scriptErr != nil {
		issues = append(issues, scriptErr)
	} else if choice.Script != nil {
		session.Script = choice.Script.Path
	}
	session.ConfigurationIssue = errors.Join(issues...)
}

// ServerConfigurationError is a configuration document Core left out.
type ServerConfigurationError struct {
	Language string
	Problem  core.ServerConfigurationProblem
}

func (e *ServerConfigurationError) Error() string {
	where := fmt.Sprintf("%s language server configuration of %s", e.Problem.Layer, e.Language)
	if e.Problem.Line > 0 {
		where = fmt.Sprintf("%s, line %d", where, e.Problem.Line)
	}
	return where + ": " + e.Problem.Message
}

// untrustedLaunch is the refusal Core gives a plugin's server, for programs Core never plans.
func untrustedLaunch() error {
	return &core.MarketplaceRejection{Code: core.LaunchUntrustedWorkspace, Message: "The language server configuration runs programs, which needs a trusted workspace."}
}

// tunedConfiguration merges the running server's overrides into a configuration a setting changed.
func (s *Service) tunedConfiguration(ctx context.Context, session *LanguageSession, configuration json.RawMessage) (json.RawMessage, error) {
	if s.serverKernel == nil || session.overrides.WorkspaceConfiguration == nil {
		return configuration, nil
	}
	plan, err := s.serverKernel.ApplyServerOverrides(ctx, &core.PluginBackendPlan{WorkspaceConfiguration: configuration},
		core.ServerOverrides{WorkspaceConfiguration: session.overrides.WorkspaceConfiguration})
	return plan.WorkspaceConfiguration, err
}
