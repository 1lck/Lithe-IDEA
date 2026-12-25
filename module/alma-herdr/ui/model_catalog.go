package ui

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"alma-herdr/core"
)

// catalogModel is one real model entry discovered from a CLI's own catalog
// or live command output, matching Alma Herdr's /api/herdr/models schema.
type catalogModel struct {
	ID            string
	Label         string
	Description   string
	Group         string
	Efforts       []string
	HasEfforts    bool // distinguishes explicit empty efforts (no reasoning) from unspecified
	DefaultEffort string
}

func (m catalogModel) displayLabel() string {
	if m.Label != "" {
		return m.Label
	}
	return core.ModelDisplayName(m.ID)
}

const modelCacheTTL = 5 * time.Minute

type modelCacheKey struct {
	agent core.AgentKind
	cwd   string
}

type modelCacheEntry struct {
	at      time.Time
	models  []catalogModel
	loading bool
}

var (
	modelCatalogMu sync.Mutex
	modelCatalog   = map[modelCacheKey]*modelCacheEntry{}
)

// discoverModels returns the live model list for agent+cwd, mirroring Alma's r6a():
//   - codex:  reads model_catalog_json (config.toml) or ~/.codex/models_cache.json
//   - claude: Alma's smi aliases + configured/settings models
//   - omp:    runs `omp models --json` asynchronously (5-min cache)
//   - pi:     runs `pi --list-models` asynchronously (5-min cache)
//   - agy:    runs `agy models` asynchronously (5-min cache)
func (a *App) discoverModels(sess core.Session) ([]catalogModel, bool) {
	cwd := a.sessionCwd(sess)
	key := modelCacheKey{agent: sess.Agent, cwd: cwd}

	switch sess.Agent {
	case core.AgentClaude:
		return claudeCatalogModels(sess, currentDiscoveryEnv(cwd)), false

	case core.AgentCodex:
		modelCatalogMu.Lock()
		if e := modelCatalog[key]; e != nil && time.Since(e.at) < 30*time.Second {
			out := e.models
			modelCatalogMu.Unlock()
			return out, false
		}
		modelCatalogMu.Unlock()

		models := loadCodexCatalogModels(currentDiscoveryEnv(cwd))
		modelCatalogMu.Lock()
		modelCatalog[key] = &modelCacheEntry{at: time.Now(), models: models}
		modelCatalogMu.Unlock()
		return models, false

	case core.AgentOmp, core.AgentPi, core.AgentAgy:
		modelCatalogMu.Lock()
		e := modelCatalog[key]
		if e != nil && (e.loading || time.Since(e.at) < modelCacheTTL) {
			models, loading := e.models, e.loading
			modelCatalogMu.Unlock()
			return models, loading
		}
		if e == nil {
			e = &modelCacheEntry{}
			modelCatalog[key] = e
		}
		e.loading = true
		existing := e.models
		modelCatalogMu.Unlock()

		agent := sess.Agent
		go func() {
			models := fetchCLIModels(agent)
			modelCatalogMu.Lock()
			modelCatalog[key] = &modelCacheEntry{
				at:      time.Now(),
				models:  models,
				loading: false,
			}
			modelCatalogMu.Unlock()
			a.wake()
		}()
		return existing, true

	default:
		return nil, false
	}
}

func fetchCLIModels(agent core.AgentKind) []catalogModel {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	var cmd *exec.Cmd
	switch agent {
	case core.AgentOmp:
		cmd = exec.CommandContext(ctx, "omp", "models", "--json")
	case core.AgentPi:
		cmd = exec.CommandContext(ctx, "pi", "--list-models")
	case core.AgentAgy:
		cmd = exec.CommandContext(ctx, "agy", "models")
	default:
		return nil
	}
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	switch agent {
	case core.AgentOmp:
		return parseOmpModelsJSON(string(out))
	case core.AgentPi:
		return parsePiListModels(string(out))
	case core.AgentAgy:
		return parseAgyModels(string(out))
	default:
		return nil
	}
}

// --- Claude catalog (mirrors Alma's smi + mmi) ---

func claudeCatalogModels(sess core.Session, env discoveryEnv) []catalogModel {
	out := []catalogModel{
		{ID: "opus", Label: "Opus"},
		{ID: "sonnet", Label: "Sonnet"},
		{ID: "haiku", Label: "Haiku"},
		{ID: "fable", Label: "Fable"},
		{ID: "opusplan", Label: "Opus Plan Mode"},
		{ID: "opus[1m]", Label: "Opus (1M context)"},
		{ID: "sonnet[1m]", Label: "Sonnet (1M context)"},
	}
	seen := make(map[string]bool, len(out)+8)
	for _, m := range out {
		seen[strings.ToLower(m.ID)] = true
	}
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" || seen[strings.ToLower(id)] {
			return
		}
		seen[strings.ToLower(id)] = true
		out = append(out, catalogModel{ID: id})
	}
	add(sess.Settings.Model)
	add(sess.Settings.DefaultModel)
	for _, id := range sess.Settings.Configured {
		add(id)
	}
	// Also read ~/.claude/settings.json model if present
	claudeDir := env.claudeConfigDir
	if claudeDir == "" && env.home != "" {
		claudeDir = filepath.Join(env.home, ".claude")
	}
	if claudeDir != "" {
		if data, err := os.ReadFile(filepath.Join(claudeDir, "settings.json")); err == nil {
			var cfg struct {
				Model string `json:"model"`
			}
			if json.Unmarshal(data, &cfg) == nil {
				add(cfg.Model)
			}
		}
	}
	return out
}

// --- Codex catalog (mirrors Alma's I_e + ymi) ---

func codexModelCatalogPaths(env discoveryEnv) []string {
	codexHome := env.codexHome
	if codexHome == "" && env.home != "" {
		codexHome = filepath.Join(env.home, ".codex")
	}
	if codexHome == "" {
		return nil
	}
	defaultCache := filepath.Join(codexHome, "models_cache.json")
	tomlFiles := []string{filepath.Join(codexHome, "config.toml")}
	if env.cwd != "" {
		tomlFiles = append(tomlFiles, filepath.Join(env.cwd, ".codex", "config.toml"))
	}

	var profile, rootCatalog string
	profileCatalogs := map[string]struct{ val, base string }{}
	var rootBase string

	for _, tf := range tomlFiles {
		data, err := os.ReadFile(tf)
		if err != nil {
			continue
		}
		baseDir := filepath.Dir(tf)
		section := ""
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
				section = strings.TrimSpace(line[1 : len(line)-1])
				continue
			}
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			k = strings.TrimSpace(k)
			if hash := strings.Index(v, "#"); hash >= 0 {
				v = v[:hash]
			}
			v = unquoteYAML(strings.TrimSpace(v))
			if section == "" && k == "profile" && v != "" {
				profile = v
			} else if section == "" && k == "model_catalog_json" && v != "" {
				rootCatalog, rootBase = v, baseDir
			} else if strings.HasPrefix(section, "profiles.") && k == "model_catalog_json" && v != "" {
				profileCatalogs[strings.TrimPrefix(section, "profiles.")] = struct{ val, base string }{v, baseDir}
			}
		}
	}

	var customVal, customBase string
	if profile != "" {
		if pc, ok := profileCatalogs[profile]; ok {
			customVal, customBase = pc.val, pc.base
		}
	}
	if customVal == "" {
		customVal, customBase = rootCatalog, rootBase
	}
	if customVal != "" {
		p := expandTilde(customVal, env.home)
		if !filepath.IsAbs(p) && customBase != "" {
			p = filepath.Join(customBase, p)
		}
		p = filepath.Clean(p)
		if p != defaultCache {
			return []string{p, defaultCache}
		}
	}
	return []string{defaultCache}
}

func expandTilde(p, home string) string {
	if home == "" {
		return p
	}
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		return filepath.Join(home, p[2:])
	}
	return p
}

func loadCodexCatalogModels(env discoveryEnv) []catalogModel {
	for _, path := range codexModelCatalogPaths(env) {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if models := parseCodexModelsCache(string(data)); len(models) > 0 {
			return models
		}
	}
	return nil
}

// parseCodexModelsCache mirrors Alma's ymi().
func parseCodexModelsCache(raw string) []catalogModel {
	var doc struct {
		Models []struct {
			Slug                    string `json:"slug"`
			DisplayName             string `json:"display_name"`
			Description             string `json:"description"`
			Visibility              string `json:"visibility"`
			DefaultReasoningLevel   string `json:"default_reasoning_level"`
			SupportedReasoningLevel []struct {
				Effort string `json:"effort"`
			} `json:"supported_reasoning_levels"`
		} `json:"models"`
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return nil
	}
	out := make([]catalogModel, 0, len(doc.Models))
	for _, m := range doc.Models {
		if m.Slug == "" {
			continue
		}
		if m.Visibility != "" && m.Visibility != "list" {
			continue
		}
		var efforts []string
		for _, r := range m.SupportedReasoningLevel {
			if r.Effort != "" {
				efforts = append(efforts, r.Effort)
			}
		}
		label := ""
		if m.DisplayName != "" && m.DisplayName != m.Slug {
			label = m.DisplayName
		}
		out = append(out, catalogModel{
			ID:            m.Slug,
			Label:         label,
			Description:   m.Description,
			Efforts:       efforts,
			HasEfforts:    len(efforts) > 0,
			DefaultEffort: m.DefaultReasoningLevel,
		})
	}
	return out
}

// parseOmpModelsJSON mirrors Alma's xmi() for `omp models --json`.
func parseOmpModelsJSON(raw string) []catalogModel {
	start := strings.IndexByte(raw, '{')
	if start < 0 {
		return nil
	}
	var doc struct {
		Models []struct {
			Kind      string   `json:"kind"`
			Selector  string   `json:"selector"`
			ID        string   `json:"id"`
			Name      string   `json:"name"`
			Provider  string   `json:"provider"`
			Reasoning *bool    `json:"reasoning"`
			Thinking  []string `json:"thinking"`
		} `json:"models"`
	}
	if err := json.Unmarshal([]byte(raw[start:]), &doc); err != nil {
		return nil
	}
	seen := map[string]bool{}
	out := make([]catalogModel, 0, len(doc.Models))
	for _, m := range doc.Models {
		if m.Kind != "" && m.Kind != "chat" {
			continue
		}
		id := m.Selector
		if id == "" {
			id = m.ID
		}
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		var efforts []string
		hasEfforts := false
		if m.Reasoning != nil && !*m.Reasoning {
			hasEfforts = true
		} else if len(m.Thinking) > 0 {
			for _, lv := range m.Thinking {
				if lv != "" {
					efforts = append(efforts, lv)
				}
			}
			hasEfforts = len(efforts) > 0
		}
		label := ""
		if m.Name != "" && m.Name != id {
			label = m.Name
		}
		out = append(out, catalogModel{
			ID:         id,
			Label:      label,
			Group:      m.Provider,
			Efforts:    efforts,
			HasEfforts: hasEfforts,
		})
	}
	return out
}

// parsePiListModels mirrors Alma's bmi() for `pi --list-models`.
func parsePiListModels(raw string) []catalogModel {
	var out []catalogModel
	seen := map[string]bool{}
	thinkCol := -1
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if fields[0] == "provider" && fields[1] == "model" {
			for i, f := range fields {
				if f == "thinking" {
					thinkCol = i
					break
				}
			}
			continue
		}
		id := fields[0] + "/" + fields[1]
		if seen[id] {
			continue
		}
		seen[id] = true
		noThink := thinkCol > 1 && thinkCol < len(fields) && fields[thinkCol] == "no"
		out = append(out, catalogModel{
			ID:         id,
			Label:      fields[1],
			Group:      fields[0],
			HasEfforts: noThink, // empty Efforts with HasEfforts=true means reasoning unsupported
		})
	}
	return out
}

// parseAgyModels mirrors Alma's Ami() for `agy models`.
func parseAgyModels(raw string) []catalogModel {
	var out []catalogModel
	seen := map[string]bool{}
	for _, line := range strings.Split(raw, "\n") {
		id, label, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		id = strings.TrimSpace(id)
		label = strings.TrimSpace(label)
		if id == "" || strings.ContainsAny(id, " \t") || seen[id] {
			continue
		}
		seen[id] = true
		if label == id {
			label = ""
		}
		out = append(out, catalogModel{ID: id, Label: label})
	}
	return out
}
