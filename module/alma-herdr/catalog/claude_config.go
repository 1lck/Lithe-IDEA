package catalog

import (
	"path/filepath"
	"slices"
	"strings"
)

// The models a Claude Code session has been configured with, for the
// phone's model picker (electron/herdr/claude-models.ts): what the `/model`
// aliases map to and which other model IDs the user set up, from the Claude
// process's environment and the `env` of its settings files (user, project,
// local, managed; the later winning).

// ModelAliases is MODEL_ALIASES.
var ModelAliases = []string{"fable", "opus", "sonnet", "haiku"}

var aliasNames = func() map[string]bool {
	m := map[string]bool{"default": true, "best": true, "opusplan": true}
	for _, a := range ModelAliases {
		m[a] = true
		m[a+"[1m]"] = true
	}
	return m
}()

// ModelConfig is ClaudeModelConfig.
type ModelConfig struct {
	// Aliases is the model each alias runs, in ModelAliases order.
	Aliases    [][2]string
	Configured []string
	Default    *string
	// Start is what a session starts on, an alias as is when the user
	// didn't point it elsewhere ("opus"); Effort the effort it starts with.
	// The chat names them until the first reply does.
	Start  *string
	Effort *string
}

// text is `typeof v === 'string' && v.trim() ? v.trim() : null`.
func text(v any) (string, bool) {
	s, ok := v.(string)
	if !ok {
		return "", false
	}
	s = trimJS(s)
	return s, s != ""
}

// IsModelAlias is isModelAlias.
func IsModelAlias(name string) bool { return aliasNames[strings.ToLower(trimJS(name))] }

// modelConfig is claudeModelConfig: the config from a Claude process's
// environment, its settings layers (lowest first), its `--model` and its
// `--effort`; nil when nothing is configured.
func modelConfig(processEnv map[string]string, layers []any, argvModel, argvEffort *string) *ModelConfig {
	env := map[string]string{}
	for k, v := range processEnv {
		env[k] = v
	}
	var settingsModel, settingsEffort *string
	var available []string
	for _, layer := range layers {
		lo, ok := asObject(layer)
		if !ok {
			continue // only objects reach here; arrays hold no env or model
		}
		if e, ok := asObject(lo.Val("env")); ok {
			for _, k := range e.Keys() {
				if v, ok := e.Val(k).(string); ok {
					env[k] = v
				}
			}
		}
		if m, ok := text(lo.Val("model")); ok {
			settingsModel = &m
		}
		if e, ok := text(lo.Val("effortLevel")); ok {
			settingsEffort = &e
		}
		if arr, ok := lo.Val("availableModels").([]any); ok {
			available = []string{}
			for _, v := range arr {
				if m, ok := text(v); ok {
					available = append(available, m)
				}
			}
		}
	}
	envText := func(k string) *string {
		v, has := env[k]
		if !has {
			return nil
		}
		if m, ok := text(v); ok {
			return &m
		}
		return nil
	}
	c := &ModelConfig{Configured: []string{}}
	aliases := map[string]string{}
	for _, a := range ModelAliases {
		if m := envText("ANTHROPIC_DEFAULT_" + strings.ToUpper(a) + "_MODEL"); m != nil && !IsModelAlias(*m) {
			aliases[a] = *m
			c.Aliases = append(c.Aliases, [2]string{a, *m})
		}
	}
	resolve := func(name string) string {
		base := strings.TrimSuffix(strings.ToLower(name), "[1m]")
		if slices.Contains(ModelAliases, base) {
			if m, ok := aliases[base]; ok {
				return m
			}
		}
		return name
	}
	var startOn *string
	if argvModel != nil {
		if m, ok := text(*argvModel); ok {
			startOn = &m
		}
	}
	if startOn == nil {
		startOn = envText("ANTHROPIC_MODEL")
	}
	if startOn == nil {
		startOn = settingsModel
	}
	mapped := map[string]bool{}
	for _, kv := range c.Aliases {
		mapped[strings.ToLower(kv[1])] = true
	}
	seen := map[string]bool{}
	candidates := []*string{startOn, envText("ANTHROPIC_MODEL"), settingsModel, envText("ANTHROPIC_CUSTOM_MODEL_OPTION")}
	for i := range available {
		candidates = append(candidates, &available[i])
	}
	candidates = append(candidates, envText("ANTHROPIC_SMALL_FAST_MODEL"))
	for _, m := range candidates {
		if m == nil || *m == "" || IsModelAlias(*m) {
			continue
		}
		key := strings.ToLower(*m)
		if mapped[key] || seen[key] {
			continue
		}
		seen[key] = true
		c.Configured = append(c.Configured, *m)
	}
	if startOn != nil && !(IsModelAlias(*startOn) && resolve(*startOn) == *startOn) {
		d := resolve(*startOn)
		c.Default = &d
	}
	// "default" is the account's own model, which nothing here names.
	if startOn != nil && strings.ToLower(*startOn) != "default" {
		st := resolve(*startOn)
		c.Start = &st
	}
	level := func(v *string) *string {
		if v == nil {
			return nil
		}
		t, ok := text(*v)
		if !ok || strings.ToLower(t) == "unset" {
			return nil
		}
		t = strings.ToLower(t)
		return &t
	}
	c.Effort = level(argvEffort)
	if c.Effort == nil {
		c.Effort = level(envText("CLAUDE_CODE_EFFORT_LEVEL"))
	}
	if c.Effort == nil {
		c.Effort = level(settingsEffort)
	}
	if len(c.Aliases) == 0 && len(c.Configured) == 0 && c.Default == nil && c.Start == nil && c.Effort == nil {
		return nil
	}
	return c
}

// managedSettingsPath is managedSettingsPath.
func managedSettingsPath(goos string) string {
	switch goos {
	case "darwin":
		return "/Library/Application Support/ClaudeCode/managed-settings.json"
	case "linux":
		return "/etc/claude-code/managed-settings.json"
	case "windows":
		return `C:\Program Files\ClaudeCode\managed-settings.json`
	}
	return ""
}

// settingsLayers is claudeSettingsLayers: a session's settings files,
// lowest first: user, project, local, managed ("" for none).
func settingsLayers(configDir, projectDir, managed string) []any {
	files := []string{filepath.Join(configDir, "settings.json")}
	if projectDir != "" {
		files = append(files, filepath.Join(projectDir, ".claude", "settings.json"), filepath.Join(projectDir, ".claude", "settings.local.json"))
	}
	if managed != "" {
		files = append(files, managed)
	}
	out := []any{}
	for _, f := range files {
		if j := readJSONObject(f); j != nil {
			out = append(out, j)
		}
	}
	return out
}
