package workbench

import (
	"maps"
	"runtime"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// runPresentation is indexed when the list resolves. Painting the title or
// opening a context menu must not decode a manifest or an extension document.
type runPresentation struct {
	pluginID, group string
	editor          *core.ProviderRunEditor
}

func (a *App) indexRunPresentation(p *project, id string, ref core.RunProviderReference) {
	index := p.buildInstanceIndex(ref)
	if index < 0 {
		return
	}
	instance := &p.build.instances[index]
	run, ok := buildRunDeclaration(instance.System, ref.Run)
	if !ok || run.Editor == nil {
		return
	}
	s := &p.runConfigs
	if s.presentations == nil {
		s.presentations = make(map[string]runPresentation)
	}
	// Different declarations can have the same translated display name.
	s.presentations[id] = runPresentation{
		pluginID: ref.PluginID, group: ref.PluginID + "\x00" + ref.BuildSystemID + "\x00" + ref.Run,
		editor: run.Editor,
	}
	if icon := run.Editor.Icon; icon != nil && icon.Path != "" {
		a.readBuildToolbarIcon(p, ref.PluginID, instance.PackageDirectory, runTypeIconDeclaration(icon))
	}
}

func (s *runConfigState) treeGroup(cfg *core.RunConfiguration) string {
	if cfg == nil {
		return ""
	}
	if meta, ok := s.presentations[cfg.ID]; ok {
		return meta.group
	}
	return runConfigGroupKey(cfg)
}

func (a *App) providerIcon(p *project, cfg *core.RunConfiguration, fallback gfx.Icon) gfx.Icon {
	meta, ok := p.runConfigs.presentations[cfg.ID]
	if !ok || meta.editor.Icon == nil {
		return fallback
	}
	icon := meta.editor.Icon
	if asset, ok := runTypePackageIcon(&a.pluginIcons, meta.pluginID, icon, a.colors.Dark); ok {
		return asset
	}
	if icon.Host != "" {
		if host := pluginToolIcon(icon.Host); host != nil {
			return *host
		}
	}
	return fallback
}

// A promoted field and the environment text are two parts of one saved map.
// Preserve explicitly empty values on an untouched field when no override was entered.
type namedRunEnvironment struct {
	core.ProviderRunEnvironmentField
	value        string
	presentEmpty bool
}

func (e *runConfigEditor) bindPresentation(editor *core.ProviderRunEditor, env map[string]string) {
	if editor == nil {
		return
	}
	e.presentation = editor
	remaining := maps.Clone(env)
	for _, field := range editor.EnvironmentFields {
		if runtime.GOOS == "windows" {
			if _, exact := remaining[field.Variable]; !exact {
				// Keep the spelling the user already saved. Two conflicting
				// spellings are reported on save rather than silently merged.
				for key := range remaining {
					if strings.EqualFold(key, field.Variable) {
						field.Variable = key
						break
					}
				}
			}
		}
		value, present := remaining[field.Variable]
		e.namedEnvironment = append(e.namedEnvironment, namedRunEnvironment{
			ProviderRunEnvironmentField: field, value: value, presentEmpty: present && value == "",
		})
		delete(remaining, field.Variable)
	}
	e.environment = environmentText(remaining)
}

func (e *runConfigEditor) namedEnvironmentFields(ready bool) {
	for index := range e.namedEnvironment {
		item := &e.namedEnvironment[index]
		ui.Part("env-" + item.Variable)
		runConfigLabeledField(item.DisplayName, func(label string) {
			ui.TextField(&item.value, label, item.Variable).FillWidth().Tooltip(item.Variable).Disabled(!ready)
		})
	}
}

func (e *runConfigEditor) launchEnvironment(language i18n.Language) (map[string]string, string) {
	env, line := parseEnvironment(e.environment)
	if line > 0 {
		return nil, i18n.SharedFormat(language, "desktop.runConfig.environmentInvalid", map[string]string{"line": strconv.Itoa(line)})
	}
	for _, item := range e.namedEnvironment {
		for key := range env {
			if key == item.Variable || runtime.GOOS == "windows" && strings.EqualFold(key, item.Variable) {
				return nil, i18n.SharedFormat(language, "desktop.launch.duplicateVariable", map[string]string{"variable": item.Variable, "field": item.DisplayName})
			}
		}
		if item.value != "" || item.presentEmpty {
			env[item.Variable] = item.value
		}
	}
	return env, ""
}

// A provider can keep a machine-readable entrypoint hidden while still
// exposing all portable arguments. Uncustomized providers keep the raw editor.
func (e *runConfigEditor) drawLaunchFields(language i18n.Language, ready bool) {
	info := e.presentation
	field := func(part, label, placeholder string, text *string, height float32) {
		ui.Part(part)
		control := func(label string) {
			if height > 0 {
				ui.TextArea(text, label, placeholder).FillWidth().Height(height).Disabled(!ready)
			} else {
				ui.TextField(text, label, placeholder).FillWidth().Disabled(!ready)
			}
		}
		if info != nil {
			runConfigLabeledField(label, control)
		} else {
			control(label)
		}
	}
	if info != nil {
		if info.EntrypointTitle != "" {
			field("entrypoint", info.EntrypointTitle, i18n.Shared(language, "desktop.launch.defaultEntrypoint"), &e.entrypoint, 0)
		}
		e.namedEnvironmentFields(ready)
		if info.RuntimeArgumentsTitle != "" {
			field("runtime-arguments", info.RuntimeArgumentsTitle, i18n.Shared(language, "desktop.launch.runtimeArgumentsHint"), &e.runtimeArguments, 0)
		}
	}
	// An existing value always remains editable, including on a provider
	// that now rejects program arguments.
	if info == nil || !info.HideProgramArguments || e.arguments != "" {
		field("arguments", i18n.Shared(language, "desktop.runConfig.arguments"), i18n.Shared(language, "desktop.runConfig.argumentsPlaceholder"), &e.arguments, 0)
	}
	field("directory", i18n.Shared(language, "desktop.runConfig.workingDirectory"), i18n.Shared(language, "desktop.runConfig.workingDirectoryPlaceholder"), &e.directory, 0)
	environmentHeight := float32(96)
	if info != nil {
		environmentHeight = 72
	}
	field("environment", i18n.Shared(language, "desktop.runConfig.environment"), i18n.Shared(language, "desktop.runConfig.environmentPlaceholder"), &e.environment, environmentHeight)
	if e.provider && (info == nil || info.RuntimeArgumentsTitle == "") {
		field("runtime-arguments", i18n.Shared(language, "desktop.runConfig.runtimeArguments"), i18n.Shared(language, "desktop.runConfig.runtimeArgumentsPlaceholder"), &e.runtimeArguments, 72)
	}
	if e.provider && info == nil {
		field("entrypoint", i18n.Shared(language, "desktop.runConfig.entrypoint"), i18n.Shared(language, "desktop.runConfig.entrypointPlaceholder"), &e.entrypoint, 0)
	}
}
