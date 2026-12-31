package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/configfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/loginenv"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
)

const (
	maxRunLocalDocumentBytes = 4 << 20
	// Matches Core toolchains.pinStoragePlan maximumDocumentBytes (1 MiB) for .lithe/toolchains/local.json.
	maxLocalToolchainsDocumentBytes = 1 << 20
)

// buildConsumerID returns the inert "pluginID/buildSystemID" identity used by
// toolchains.resolveConsumerPreferences, or empty when either half is missing.
func buildConsumerID(instance buildInstance) string {
	if instance.PluginID == "" || instance.BuildSystemID == "" {
		return ""
	}
	return instance.PluginID + "/" + instance.BuildSystemID
}

// consumerPreferencesError marks failures reading, inspecting, or decoding the
// local consumer preferences source so build/run preparation fails closed
// instead of treating them as an optional missing build-tool hint.
type consumerPreferencesError struct{ err error }

func (e *consumerPreferencesError) Error() string { return e.err.Error() }
func (e *consumerPreferencesError) Unwrap() error { return e.err }

func wrapConsumerPreferencesError(err error) error {
	if err == nil {
		return nil
	}
	return &consumerPreferencesError{err: err}
}

func isTerminalBuildToolHintError(err error) bool {
	var prefsErr *consumerPreferencesError
	if errors.As(err, &prefsErr) || errors.Is(err, toolchain.ErrConsumerPreferencesConflict) {
		return true
	}
	var unavailable *toolchain.UnavailableError
	if errors.As(err, &unavailable) && unavailable.Terminal {
		return true
	}
	var rejection *core.MarketplaceRejection
	return errors.As(err, &rejection)
}

// projectToolchainState holds the inert local toolchain preferences and saved
// runtime executable paths returned by Core runConfig.projectToolchain.
type projectToolchainState struct {
	preferences        json.RawMessage
	runtimeExecutables map[string]string
}

func normalizeProjectToolchainPath(directory string) string {
	trimmed := strings.TrimSpace(directory)
	if trimmed == "" || trimmed == "." {
		return "."
	}
	path := filepath.ToSlash(trimmed)
	if path != "/" {
		path = strings.TrimRight(path, "/")
		if path == "" {
			return "/"
		}
	}
	return path
}

// loadProjectToolchain captures the local Run document and local toolchains
// file, queries Core runConfig.projectToolchain for the provider root, and
// returns the inert toolPreferences and runtimeExecutablePaths plus a
// post-discovery verifier. When none of local.yaml, legacy local.json, or
// .lithe/toolchains/local.json exists it skips the Core call altogether.
func loadProjectToolchain(ctx context.Context, kernel Kernel, root, directory string) (projectToolchainState, func(context.Context) error, error) {
	if root == "" || kernel == nil {
		return projectToolchainState{}, nil, nil
	}
	yamlSnap, err := configfile.Capture(ctx, root, ".lithe/run/local.yaml", maxRunLocalDocumentBytes)
	if err != nil {
		return projectToolchainState{}, nil, wrapConsumerPreferencesError(err)
	}
	var jsonSnap configfile.Snapshot
	if !yamlSnap.Exists() {
		jsonSnap, err = configfile.Capture(ctx, root, ".lithe/run/local.json", maxRunLocalDocumentBytes)
		if err != nil {
			return projectToolchainState{}, nil, wrapConsumerPreferencesError(err)
		}
	}
	localToolchainsSnap, err := configfile.Capture(ctx, root, ".lithe/toolchains/local.json", maxLocalToolchainsDocumentBytes)
	if err != nil {
		return projectToolchainState{}, nil, wrapConsumerPreferencesError(err)
	}
	if !yamlSnap.Exists() && !jsonSnap.Exists() && !localToolchainsSnap.Exists() {
		return projectToolchainState{}, nil, nil
	}
	verify := func(ctx context.Context) error {
		verifySnap := func(snap configfile.Snapshot) error {
			if err := snap.Verify(ctx); err != nil {
				if errors.Is(err, configfile.ErrConflict) {
					return errors.Join(toolchain.ErrConsumerPreferencesConflict, err)
				}
				return wrapConsumerPreferencesError(err)
			}
			return nil
		}
		if err := verifySnap(yamlSnap); err != nil {
			return err
		}
		if !yamlSnap.Exists() {
			if err := verifySnap(jsonSnap); err != nil {
				return err
			}
		}
		return verifySnap(localToolchainsSnap)
	}
	res, err := kernel.ProjectToolchain(ctx, core.RunProjectToolchainRequest{
		Root: root,
		Path: normalizeProjectToolchainPath(directory),
	})
	if err != nil {
		return projectToolchainState{}, nil, wrapConsumerPreferencesError(err)
	}
	if err := verify(ctx); err != nil {
		return projectToolchainState{}, nil, err
	}
	var prefs json.RawMessage
	if trimmed := bytes.TrimSpace(res.ToolPreferences); len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		prefs = res.ToolPreferences
	}
	return projectToolchainState{
		preferences:        prefs,
		runtimeExecutables: res.Toolchain.RuntimeExecutablePaths,
	}, verify, nil
}

// buildExecution is the executable and environment Core's candidate order
// selected for one Build or Run action. A toolchain candidate contributes its
// declared exports and PATH entries; a bare command contributes neither.
type buildExecution struct {
	Executable  string
	Environment map[string]string
	PathPrepend []string
	Placement   core.ProcessPlacement
	// Source is the candidate the executable was found by, which the options dialog shows
	// beside a build's runtime.
	Source buildExecutionSource
}

// buildExecutionSource is where an executable came from: the candidate kind Core listed it under
// ("toolchain", "environment", "command", "setting", "projectFile"), the environment variable of
// an environment candidate, and the version and resolver layer of a toolchain selection.
type buildExecutionSource struct {
	Kind, Variable, Version, Layer string
}

// toolchainManifests reads the enabled plugins' manifests off the window
// thread. It is the only host-owned input the shared registry receives.
func (a *App) toolchainManifests(ctx context.Context) ([]json.RawMessage, error) {
	if a.plugins == nil {
		return nil, errors.New("the plugin host is not available")
	}
	entries, err := a.plugins.Manager.Installed()
	if err != nil {
		return nil, err
	}
	plugins, err := a.plugins.ToolchainPlugins(ctx, entries)
	manifests := make([]json.RawMessage, 0, len(plugins))
	for _, plugin := range plugins {
		manifests = append(manifests, plugin.Manifest)
	}
	return manifests, err
}

// usableToolchainManifests is the shared policy for partial plugin reads. A
// missing manifest must not conceal other valid tools; consumers still rely
// on Core to resolve the requested ID. Log the degradation once per discovery.
func (a *App) usableToolchainManifests(ctx context.Context, operation string) ([]json.RawMessage, bool, error) {
	manifests, readErr := a.toolchainManifests(ctx)
	usable, incomplete, err := partialToolchainCatalog(ctx, manifests, readErr)
	if incomplete {
		a.backgroundFailedIn(ctx, operation, readErr)
	}
	return usable, incomplete, err
}

// partialToolchainCatalog accepts valid manifests from a partially unreadable
// plugin set, but cancellation of the *whole request* is always terminal.
// A nested provider may time out independently without canceling ctx.
func partialToolchainCatalog(ctx context.Context, manifests []json.RawMessage, readErr error) ([]json.RawMessage, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if readErr == nil {
		return manifests, false, nil
	}
	if len(manifests) == 0 {
		return nil, false, readErr
	}
	return manifests, true, nil
}

// resolveToolchainSelection resolves one tool for one operation. A caller may
// replace the selector in tests through toolchainResolve.
func (a *App) resolveToolchainSelection(ctx context.Context, root, directory, tool, minimumVersion string) (core.ToolchainSelection, error) {
	if a.toolchainResolve != nil {
		return a.toolchainResolve(ctx, root, directory, tool, minimumVersion)
	}
	return a.defaultToolchainSelection(ctx, root, directory, tool, minimumVersion)
}

func (a *App) globalToolchainRoot() string {
	if a.store == nil {
		return ""
	}
	return a.store.Dir()
}

func (a *App) defaultToolchainSelection(ctx context.Context, root, directory, tool, minimumVersion string) (core.ToolchainSelection, error) {
	manifests, _, err := a.usableToolchainManifests(ctx, "toolchain_selection_discovery")
	if err != nil {
		return core.ToolchainSelection{}, err
	}
	return a.resolveToolchainSelectionFrom(ctx, root, directory, tool, minimumVersion, manifests)
}

// resolveToolchainSelectionFrom reuses a catalog read by a run or debugger.
// Looking it up a second time could report the same partial-manifest failure twice,
// or select a different plugin version between resolving and launching a tool.
func (a *App) resolveToolchainSelectionFrom(ctx context.Context, root, directory, tool, minimumVersion string, manifests []json.RawMessage) (core.ToolchainSelection, error) {
	if a.toolchainResolve != nil {
		return a.toolchainResolve(ctx, root, directory, tool, minimumVersion)
	}
	if directory == "" {
		directory = "."
	}
	return toolchain.Resolve(ctx, a.kernel, root, directory, tool, minimumVersion, nil, manifests, a.toolchainOptions(root))
}

// resolveConsumerToolchainSelection resolves one tool for a build or run
// consumer, consulting .lithe/run/local.yaml toolchain.preferences via Core's
// runConfig.projectToolchain and toolchains.resolveConsumerPreferences,
// applying saved .lithe/toolchains/local.json runtimeExecutablePaths below
// directory pins, and honoring any explicit Run override.
func (a *App) resolveConsumerToolchainSelection(ctx context.Context, kernel Kernel, root, directory, consumer, tool, minimumVersion string, fixed *core.ToolchainFixed) (core.ToolchainSelection, error) {
	if a.toolchainResolve != nil {
		return a.toolchainResolve(ctx, root, directory, tool, minimumVersion)
	}
	if kernel == nil {
		kernel = a.kernel
	}
	manifests, _, err := a.usableToolchainManifests(core.WithoutRemoteWorkspace(ctx), "toolchain_selection_discovery")
	if err != nil {
		return core.ToolchainSelection{}, err
	}
	if directory == "" {
		directory = "."
	}
	if core.RemoteWorkspaceOf(ctx) != nil {
		registry, err := toolchain.RegistryInput(manifests)
		if err != nil {
			return core.ToolchainSelection{}, err
		}
		resolution, err := a.kernel.ResolveRemoteToolchain(ctx, core.RemoteToolchainResolveRequest{
			Registry: registry, Tool: tool, Directory: directory, MinimumVersion: minimumVersion,
		})
		if err != nil {
			return core.ToolchainSelection{}, err
		}
		return toolchain.SelectionFromResolution(tool, resolution)
	}
	state, verify, err := loadProjectToolchain(ctx, kernel, root, directory)
	if err != nil {
		return core.ToolchainSelection{}, err
	}
	options := a.toolchainOptions(root)
	options.Consumer = consumer
	options.ConsumerPreferences = state.preferences
	options.ProjectRuntimeExecutables = state.runtimeExecutables
	options.VerifyConsumerPreferences = verify
	return toolchain.Resolve(ctx, kernel, root, directory, tool, minimumVersion, fixed, manifests, options)
}

func (a *App) toolchainOptions(root string) toolchain.Options {
	return a.toolchainOptionsWithDownloads(root, nil)
}

func (a *App) toolchainOptionsWithDownloads(root string, downloads map[string][]toolchain.Download) toolchain.Options {
	return a.plugins.ToolchainOptions(root, toolchain.Options{
		Downloads: downloads,
		Global:    root == "", GlobalRoot: a.globalToolchainRoot(), Platform: buildPlatform(),
		ManagedFacts:     a.plugins.ManagedToolchainFacts,
		Probe:            a.toolchainProbe,
		BackgroundFailed: a.backgroundFailedIn,
	})
}

// applyToolchainSelection adds the selected installation's declarations to a
// Build or Run environment. Explicit environment from the build plan or provider
// wins; the tool only supplies what the consumer left unset.
func applyToolchainSelection(environment map[string]string, selection core.ToolchainSelection) map[string]string {
	return applyToolchainSelectionOn(environment, selection, runtime.GOOS == "windows")
}

// applyToolchainSelectionOn is applyToolchainSelection with the platform's key rule:
// on Windows (caseInsensitive) a plan's Path and the toolchain's PATH are one variable,
// so the plan's value is what the toolchain prepends to and the result is written back
// under PATH alone; otherwise the child would receive both spellings and keep one.
func applyToolchainSelectionOn(environment map[string]string, selection core.ToolchainSelection, caseInsensitive bool) map[string]string {
	if selection.Environment == nil && len(selection.PathPrepend) == 0 {
		return environment
	}
	merged := make(map[string]string, len(environment)+len(selection.Environment)+1)
	for key, value := range environment {
		merged[key] = value
	}
	lookup := func(key string) (string, bool) {
		if value, ok := merged[key]; ok {
			return value, true
		}
		if caseInsensitive {
			for existing, value := range merged {
				if strings.EqualFold(existing, key) {
					return value, true
				}
			}
		}
		return "", false
	}
	for key, value := range selection.Environment {
		if _, set := lookup(key); !set {
			merged[key] = value
		}
	}
	if len(selection.PathPrepend) > 0 {
		current, set := lookup("PATH")
		if !set {
			current = loginenv.Path()
		}
		parts := append([]string(nil), selection.PathPrepend...)
		if current != "" {
			parts = append(parts, current)
		}
		if caseInsensitive {
			for existing := range merged {
				if strings.EqualFold(existing, "PATH") {
					delete(merged, existing)
				}
			}
		}
		merged["PATH"] = launchSearchPath(parts)
	}
	return merged
}

// selection is the Core selection shape this execution carries, so callers that
// only need its environment can reuse the same merge helper.
func (e buildExecution) selection() core.ToolchainSelection {
	return core.ToolchainSelection{Environment: e.Environment, PathPrepend: e.PathPrepend}
}

// launchSearchPath joins the PATH of a launch: the toolchain's directories first,
// then the inherited ones. Core owns the rule for empty entries and duplicates
// (ASCII case-folded on Windows); only the order is this host's choice, so the
// whole list is passed as the existing entries. If Core cannot answer, the plain
// join keeps the launch working.
func launchSearchPath(entries []string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resolved, err := core.NewClient().ResolveSearchPath(ctx, entries, nil, runtime.GOOS == "windows")
	if err != nil {
		return joinPathEntries(entries)
	}
	return joinPathEntries(resolved)
}

func joinPathEntries(entries []string) string {
	result := ""
	for _, entry := range entries {
		if entry == "" {
			continue
		}
		if result == "" {
			result = entry
			continue
		}
		result += string(filepath.ListSeparator) + entry
	}
	return result
}
