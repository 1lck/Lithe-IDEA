package pluginservice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
)

// BuildPlugin is one enabled plugin's build declaration. Core still validates
// and plans every command; this is only the catalog the Build window presents.
type BuildPlugin struct {
	PluginID  string
	Version   string
	Directory string
	Manifest  json.RawMessage
	// Systems maps a build-system ID to its provider-owned tasks and runs.
	Systems map[string]BuildSystemDeclaration
}

// BuildSystemDeclaration is the presentation part of one validated build
// system. The fields are generic; no host decision depends on an ID.
type BuildSystemDeclaration struct {
	Icon             core.ContributedIcon
	Options          []core.ContributedBuildOption
	Markers          []string
	PackagedProvider bool
	ID               string
	DisplayName      string
	// Provider is true when this system declares a plugin process. Each request still names
	// its own source: a provider system may read its model or dependencies with a command, so
	// the model's source (BuildInstance.ModelSource) and Dependencies.Source decide how a
	// request runs, not this.
	// Outermost is true when detection.nesting is "outermost", meaning nested
	// markers inside an instance root belong to that enclosing build rather than
	// forming separate instances.
	Outermost bool
	Provider  bool
	// NativeConfiguration is true when a provider build system declares
	// configuration.source == "provider". Core build.configurationPlan remains
	// authoritative on execution.
	NativeConfiguration bool
	// ModelSharing is true when this build system opts into buildSystems[].modelSharing
	// (even with an empty options list). Core build.resolveModelInputs filters what leaves it.
	ModelSharing bool
	// ModelInputs lists the exact optional producer slots declared by buildSystems[].modelInputs,
	// sorted deterministically by PluginID then BuildSystemID.
	ModelInputs []core.BuildModelInputSlot
	Tasks       []BuildTaskDeclaration
	Runs        []BuildRunDeclaration
	// EntrypointRuns are the runs declared with entrypoints (buildProviders 1): the provider
	// names the entrypoints a source file holds, and each starts in its project without a
	// target. They never appear among Runs, which apply to targets.
	EntrypointRuns []BuildRunDeclaration
	// Test is the presentation part of the optional test declaration. Core
	// still owns whether a selection can run; the window only needs to know
	// that the system offers tests and on which scopes.
	Test *BuildTestDeclaration
	// Dependencies is the declared dependency request, nil when the system declares no
	// dependency scopes.
	Dependencies *BuildDependenciesDeclaration
}

// BuildDependenciesDeclaration is the presentation part of a dependency declaration: the
// scopes Core plans a request for. Core refuses any other scope
// (plugin.build.invalidSelection), so the window offers the tree only where it is declared.
type BuildDependenciesDeclaration struct {
	Scopes []string
	// Source is "command" or "provider": where the tree comes from. A system with a provider
	// process may still read its tree with a command, so this, not Provider, picks the path.
	Source string
}

// BuildTestDeclaration is one build system's declared test entry.
type BuildTestDeclaration struct {
	Scopes []string
	// Filters lists the narrower test selectors the declaration accepts, such as "suite" and "case".
	Filters []string
	// TargetTags are the tags a target must carry for a target-scope test run; none accept
	// every target. Core refuses a target without them; the window only hides the entry.
	TargetTags []string
	// Source is "command" or "provider"; the window does not interpret it
	// beyond choosing how to present the run.
	Source    string
	Discovery bool
	// DiscoveryCommand selects the command path for an enabled discovery action.
	DiscoveryCommand bool
}

// BuildTaskDeclaration is one task the Build window may offer.
type BuildTaskDeclaration struct {
	ID          string
	DisplayName string
	Description string
	Group       string
	// Category lists the headings, outermost first, the window files the task under; empty
	// files it by Group. On a fromModel template it is the default of the tasks the model lists.
	Category []string
	Scopes   []string
	// TargetTags are the tags a target must carry for a target-scope run; none accept every
	// target.
	TargetTags            []string
	RequiresUserArguments bool
	FromModel             bool
	Source                string
}

// EntryName is the run configuration of the run on target: the run's declared name before the
// target's, or the target's name alone when the run declares none, as the contract's run.name
// says.
func (r BuildRunDeclaration) EntryName(target string) string {
	if r.Name == "" {
		return target
	}
	return r.Name + " " + target
}

// ActionName is what a menu entry that runs the run on target says: the run's declared name, or
// the target's name when the run declares none.
func (r BuildRunDeclaration) ActionName(target string) string {
	if r.Name == "" {
		return target
	}
	return r.Name
}

// BuildRunDeclaration is one provider-owned application, service, or task run.
type BuildRunDeclaration struct {
	Editor *core.ProviderRunEditor
	ID     string
	// Name is the entry name the run declares, empty when it declares none: the contract then
	// names each entry after its target (EntryName, ActionName).
	Name      string
	Execution string
	Tags      []string
	// DebugAdapter is the local ID of the plugin's own adapter the run declares for native
	// debug preparation (`debug.adapter`), empty when the run does not debug that way.
	DebugAdapter string
	// DebugConfigurationType is the public debug adapter type a service run declares for
	// registry connection debugging (`debug.configurationType`): the run listens on a port the
	// host chooses, and the one enabled adapter of that type attaches to it. Empty when the
	// run does not debug that way.
	DebugConfigurationType string
}

// Debuggable reports whether the run declares a way to debug it.
func (r BuildRunDeclaration) Debuggable() bool {
	return r.DebugAdapter != "" || r.DebugConfigurationType != ""
}

// BuildPlugins reads the newest enabled version of every plugin that declares
// build systems. A broken manifest is reported without hiding the others.
func (s *Service) BuildPlugins(ctx context.Context, entries []pluginmanager.Entry) ([]BuildPlugin, error) {
	snapshot, readErr := s.ReadInstalled(ctx, entries)
	contributions, err := snapshot.BuildPlugins()
	return contributions, errors.Join(readErr, err)
}

// ProjectFileNames collects the file markers already validated and projected by
// Core. Multiple systems can recognize one file. Opening its directory lets the
// regular detection pass decide which systems actually provide a model.
func (snapshot InstalledSnapshot) ProjectFileNames() map[string]bool {
	var names map[string]bool
	for _, plugin := range snapshot.catalog.Plugins {
		for _, system := range plugin.BuildSystems {
			for _, name := range system.Markers {
				if names == nil {
					names = make(map[string]bool)
				}
				names[name] = true
			}
		}
	}
	return names
}

// BuildPlugins lists the plugins whose build systems Core's contribution catalog holds.
func (snapshot InstalledSnapshot) BuildPlugins() ([]BuildPlugin, error) {
	var plugins []BuildPlugin
	errs := []error{snapshot.catalogErr}
	for index, installed := range snapshot.manifests {
		declared := snapshot.contributions(index).BuildSystems
		if len(declared) == 0 {
			continue
		}
		presentation, err := declaredBuildPresentation(installed.manifest)
		if err != nil {
			errs = append(errs, fmt.Errorf("plugin %s: decode build configuration: %w", installed.entry.Installed.ID, err))
		}
		modelSharing, modelInputs := declaredModelInputs(installed.manifest)
		systems := make(map[string]BuildSystemDeclaration, len(declared))
		for _, system := range declared {
			decl := buildSystemDeclaration(system)
			decl.NativeConfiguration = system.Provider && presentation[system.ID].native
			decl.Icon = presentation[system.ID].icon
			decl.ModelSharing = modelSharing[system.ID]
			decl.ModelInputs = slices.Clone(modelInputs[system.ID])
			systems[system.ID] = decl
		}
		entry := installed.entry
		plugins = append(plugins, BuildPlugin{
			PluginID:  entry.Installed.ID,
			Version:   entry.Installed.Version,
			Directory: entry.Installed.Path,
			Manifest:  installed.manifest,
			Systems:   systems,
		})
	}
	return plugins, errors.Join(errs...)
}

// LocalizeBuildPresentation updates only this detection's copy of the localized
// build-system presentation (displayName, options, runs, entrypoint runs and tasks).
// Project the manifests Core actually translated in one batch, without rereading
// packages, decoding plugin JSON here or mutating the inventory.
func (s *Service) LocalizeBuildPresentation(ctx context.Context, plugins []BuildPlugin, texts core.BuildOptionTexts) error {
	var request []core.InstalledPluginManifest
	var targets []BuildPlugin
	for _, report := range texts.Localizations {
		if report.Applied == nil {
			continue
		}
		for i, plugin := range plugins {
			if plugin.PluginID == report.PluginID {
				request = append(request, core.InstalledPluginManifest{PluginID: plugin.PluginID, Manifest: texts.Manifests[i]})
				targets = append(targets, plugin)
				break
			}
		}
	}
	if len(request) == 0 {
		return nil
	}
	catalog, err := s.kernel.InstalledContributionsOf(ctx, request)
	if err != nil {
		return err
	}
	if len(catalog.Rejected) > 0 {
		rejected := catalog.Rejected[0]
		return rejected.Err(request[rejected.Index].PluginID)
	}
	for i, declared := range catalog.Plugins {
		systems := targets[i].Systems
		for _, localized := range declared.BuildSystems {
			system, ok := systems[localized.ID]
			if ok {
				system.DisplayName = localized.DisplayName
				system.Options = localized.Options
				system.Runs = buildRuns(localized.Runs)
				system.EntrypointRuns = buildRuns(localized.EntrypointRuns)
				system.Tasks = buildTasks(localized.Tasks)
				systems[localized.ID] = system
			}
		}
	}
	return nil
}

// buildSystemDeclaration copies Core's catalog entry of one build system.
func buildSystemDeclaration(system core.ContributedBuildSystem) BuildSystemDeclaration {
	declaration := BuildSystemDeclaration{
		Options: system.Options, Markers: system.Markers, PackagedProvider: system.PackagedProvider,
		ID:             system.ID,
		DisplayName:    system.DisplayName,
		Outermost:      system.Outermost,
		Provider:       system.Provider,
		Tasks:          buildTasks(system.Tasks),
		Runs:           buildRuns(system.Runs),
		EntrypointRuns: buildRuns(system.EntrypointRuns),
	}
	if test := system.Test; test != nil {
		declaration.Test = &BuildTestDeclaration{
			Scopes: test.Scopes, Filters: test.Filters, TargetTags: test.TargetTags, Source: test.Source,
			Discovery: test.Discovery, DiscoveryCommand: test.DiscoveryCommand,
		}
	}
	if dependencies := system.Dependencies; dependencies != nil {
		declaration.Dependencies = &BuildDependenciesDeclaration{Scopes: dependencies.Scopes, Source: dependencies.Source}
	}
	return declaration
}

// buildTasks copies Core's catalog entries of a build system's declared tasks.
func buildTasks(tasks []core.ContributedBuildTask) []BuildTaskDeclaration {
	var declarations []BuildTaskDeclaration
	for _, task := range tasks {
		declarations = append(declarations, BuildTaskDeclaration(task))
	}
	return declarations
}

// buildRuns copies Core's catalog entries of a build system's provider runs.
func buildRuns(runs []core.ContributedBuildRun) []BuildRunDeclaration {
	var declarations []BuildRunDeclaration
	for _, run := range runs {
		declarations = append(declarations, BuildRunDeclaration(run))
	}
	return declarations
}

type buildPresentation struct {
	native bool
	icon   core.ContributedIcon
}

// This is presentation metadata from a Core-admitted declaration. Match it
// only to systems present in the installed contributions for that package.
func declaredBuildPresentation(manifest json.RawMessage) (map[string]buildPresentation, error) {
	if len(manifest) == 0 {
		return nil, nil
	}
	var decoded struct {
		BuildSystems []struct {
			ID            string               `json:"id"`
			Icon          core.ContributedIcon `json:"icon"`
			Configuration *struct {
				Source string `json:"source"`
			} `json:"configuration"`
		} `json:"buildSystems"`
	}
	if err := json.Unmarshal(manifest, &decoded); err != nil {
		return nil, err
	}
	var result map[string]buildPresentation
	for _, system := range decoded.BuildSystems {
		if system.ID == "" {
			continue
		}
		native := system.Configuration != nil && system.Configuration.Source == "provider"
		if !native && system.Icon.Path == "" && system.Icon.Host == "" {
			continue
		}
		if result == nil {
			result = make(map[string]buildPresentation)
		}
		result[system.ID] = buildPresentation{native: native, icon: system.Icon}
	}
	return result, nil
}

func declaredModelInputs(manifest json.RawMessage) (map[string]bool, map[string][]core.BuildModelInputSlot) {
	if len(manifest) == 0 {
		return nil, nil
	}
	var decoded struct {
		BuildSystems []struct {
			ID           string                     `json:"id"`
			ModelSharing json.RawMessage            `json:"modelSharing"`
			ModelInputs  []core.BuildModelInputSlot `json:"modelInputs"`
		} `json:"buildSystems"`
	}
	if err := json.Unmarshal(manifest, &decoded); err != nil {
		return nil, nil
	}
	var sharing map[string]bool
	var inputs map[string][]core.BuildModelInputSlot
	for _, system := range decoded.BuildSystems {
		if system.ID == "" {
			continue
		}
		if trimmed := bytes.TrimSpace(system.ModelSharing); len(trimmed) > 0 && string(trimmed) != "null" {
			if sharing == nil {
				sharing = make(map[string]bool)
			}
			sharing[system.ID] = true
		}
		if len(system.ModelInputs) > 0 {
			if inputs == nil {
				inputs = make(map[string][]core.BuildModelInputSlot)
			}
			slots := slices.Clone(system.ModelInputs)
			slices.SortFunc(slots, func(a, b core.BuildModelInputSlot) int {
				if a.PluginID < b.PluginID {
					return -1
				}
				if a.PluginID > b.PluginID {
					return 1
				}
				if a.BuildSystemID < b.BuildSystemID {
					return -1
				}
				if a.BuildSystemID > b.BuildSystemID {
					return 1
				}
				return 0
			})
			inputs[system.ID] = slots
		}
	}
	return sharing, inputs
}
