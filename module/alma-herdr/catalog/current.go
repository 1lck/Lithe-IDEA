package catalog

// What a coding agent starts on with no flags, as its own config says, for
// GET /api/herdr/models' `current` (electron/herdr/agent-models.ts
// agentCurrent), so a new chat names its model rather than "Default".

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// AgentCurrent is a model and a thinking level an agent's config starts it
// on; "" when unknown.
type AgentCurrent struct {
	Model, Effort string
}

// AgentConfigRoots is where an agent's config is read from: the server's
// environment and home, the chat's folder and Claude's managed settings
// (Managed nil: the platform's).
type AgentConfigRoots struct {
	Env     map[string]string
	Home    string
	Cwd     string
	Managed *string
}

func liveConfigRoots(cwd string) AgentConfigRoots {
	env := map[string]string{}
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			env[k] = v
		}
	}
	home, _ := os.UserHomeDir()
	return AgentConfigRoots{Env: env, Home: home, Cwd: cwd}
}

func rootsHome(r AgentConfigRoots) string {
	if r.Home != "" {
		return r.Home
	}
	h, _ := os.UserHomeDir()
	return h
}

var (
	reLineSplit = regexp.MustCompile(`\r?\n`)
	reTomlTable = regexp.MustCompile(`^\[\s*(.+?)\s*\]\s*(?:#.*)?$`)
	reTomlKV    = regexp.MustCompile(`^([A-Za-z0-9_-]+)\s*=\s*(?:"((?:[^"\\]|\\.)*)"|'([^']*)')\s*(?:#.*)?$`)
	reTomlBool  = regexp.MustCompile(`^([A-Za-z0-9_-]+)\s*=\s*(true|false)\s*(?:#.*)?$`)
	reTomlEsc   = regexp.MustCompile(`\\(.)`)
)

type tomlTable struct {
	strings map[string]string
	arrays  map[string][]string
	bools   map[string]bool
}

type parsedToml struct {
	order    []string
	tables   map[string]*tomlTable
	segments map[string][]string
}

func newTomlTable() *tomlTable {
	return &tomlTable{
		strings: map[string]string{},
		arrays:  map[string][]string{},
		bools:   map[string]bool{},
	}
}

func splitTomlTable(header string) []string {
	var parts []string
	var cur strings.Builder
	var quote byte
	esc := false
	for i := 0; i < len(header); i++ {
		ch := header[i]
		if esc {
			cur.WriteByte(ch)
			esc = false
			continue
		}
		if quote == '"' && ch == '\\' {
			esc = true
			continue
		}
		if quote != 0 {
			if ch == quote {
				quote = 0
			} else {
				cur.WriteByte(ch)
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			quote = ch
			continue
		}
		if ch == '.' {
			parts = append(parts, strings.TrimSpace(cur.String()))
			cur.Reset()
			continue
		}
		cur.WriteByte(ch)
	}
	parts = append(parts, strings.TrimSpace(cur.String()))
	return parts
}

func parseToml(text string) parsedToml {
	out := parsedToml{
		order:    []string{""},
		tables:   map[string]*tomlTable{"": newTomlTable()},
		segments: map[string][]string{"": nil},
	}
	table := ""
	for _, raw := range reLineSplit.Split(text, -1) {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[[") {
			table = "\x00" // an array of tables: not read
			continue
		}
		if m := reTomlTable.FindStringSubmatch(line); m != nil && !strings.HasPrefix(m[1], "[") {
			parts := splitTomlTable(m[1])
			table = strings.Join(parts, ".")
			if out.tables[table] == nil {
				out.order = append(out.order, table)
				out.tables[table] = newTomlTable()
				out.segments[table] = parts
			}
			continue
		}
		if strings.HasPrefix(line, "[") {
			table = "\x00"
			continue
		}
		if table == "\x00" {
			continue
		}
		tbl := out.tables[table]
		if tbl == nil {
			continue
		}
		if m := reTomlKV.FindStringSubmatchIndex(line); m != nil {
			key := line[m[2]:m[3]]
			var v string
			if m[4] >= 0 {
				v = reTomlEsc.ReplaceAllString(line[m[4]:m[5]], "$1")
			} else {
				v = line[m[6]:m[7]]
			}
			tbl.strings[key] = v
			continue
		}
		if m := reTomlBool.FindStringSubmatch(line); m != nil {
			tbl.bools[m[1]] = m[2] == "true"
			continue
		}
	}
	return out
}

// TomlStrings is tomlStrings: the top-level `key = "value"` pairs of a TOML
// file ("") and those of each `[table]` under its dotted name.
func TomlStrings(text string) map[string]map[string]string {
	p := parseToml(text)
	out := make(map[string]map[string]string, len(p.tables))
	for k, tbl := range p.tables {
		out[k] = tbl.strings
	}
	return out
}

func expandConfigHome(raw, home string) string {
	if raw == "~" {
		return home
	}
	if strings.HasPrefix(raw, "~/") || strings.HasPrefix(raw, `~\`) {
		return filepath.Join(home, raw[2:])
	}
	return raw
}

func parseJSONObjectBytes(b []byte) map[string]any {
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil
	}
	return m
}

func readJSONObject(file string) map[string]any {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	return parseJSONObjectBytes(b)
}

func firstExistingFile(paths ...string) string {
	for _, p := range paths {
		if p == "" {
			continue
		}
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// codexCatalogDefaultModel returns Codex's default visible model from the
// first readable catalog file (lowest finite numeric priority, else first visible).
func codexCatalogDefaultModel(paths []string) string {
	for _, file := range paths {
		obj := readJSONObject(file)
		if obj == nil {
			continue
		}
		models, ok := obj["models"].([]any)
		if !ok {
			continue
		}
		bestSlug := ""
		bestPrio := math.Inf(1)
		for _, raw := range models {
			m, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			slug, _ := m["slug"].(string)
			slug = strings.TrimSpace(slug)
			if slug == "" {
				continue
			}
			if vis, hasVis := m["visibility"]; hasVis && vis != "list" {
				continue
			}
			prio := math.Inf(1)
			if p, ok := m["priority"].(float64); ok && !math.IsNaN(p) && !math.IsInf(p, 0) {
				prio = p
			}
			if bestSlug == "" || prio < bestPrio {
				bestSlug = slug
				bestPrio = prio
			}
		}
		return bestSlug
	}
	return ""
}

type codexConfigEntry struct {
	value   string
	baseDir string
}

func readCodexConfigLayers(r AgentConfigRoots) (codexHome string, merged map[string]map[string]codexConfigEntry) {
	homeDir := rootsHome(r)
	home := trimJS(r.Env["CODEX_HOME"])
	if home != "" {
		home = expandConfigHome(home, homeDir)
	} else {
		home = filepath.Join(homeDir, ".codex")
	}
	files := []string{filepath.Join(home, "config.toml")}
	if r.Cwd != "" {
		files = append(files, filepath.Join(r.Cwd, ".codex", "config.toml"))
	}
	// The files merge key by key, the folder's last; a profile is looked up
	// once, in the merged tables.
	merged = map[string]map[string]codexConfigEntry{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		baseDir := filepath.Dir(f)
		for table, kv := range TomlStrings(string(b)) {
			if merged[table] == nil {
				merged[table] = map[string]codexConfigEntry{}
			}
			for k, v := range kv {
				merged[table][k] = codexConfigEntry{value: v, baseDir: baseDir}
			}
		}
	}
	return home, merged
}

func codexCatalogCandidatesFromMerged(codexHome, homeDir string, merged map[string]map[string]codexConfigEntry) []string {
	fallback := filepath.Join(codexHome, "models_cache.json")
	top := merged[""]
	var prof map[string]codexConfigEntry
	if p := strings.TrimSpace(top["profile"].value); p != "" {
		prof = merged["profiles."+p]
	}
	entry, ok := prof["model_catalog_json"]
	if !ok || strings.TrimSpace(entry.value) == "" {
		entry = top["model_catalog_json"]
	}
	if raw := strings.TrimSpace(entry.value); raw != "" {
		expanded := expandConfigHome(raw, homeDir)
		custom := expanded
		if !filepath.IsAbs(custom) {
			custom = filepath.Join(entry.baseDir, custom)
		}
		if custom != fallback {
			return []string{custom, fallback}
		}
	}
	return []string{fallback}
}

// CodexCatalogPaths returns Codex's candidate catalog files in precedence
// order: `model_catalog_json` from user/project config.toml (honoring the
// active profile), followed by $CODEX_HOME/models_cache.json.
func CodexCatalogPaths(r AgentConfigRoots) []string {
	codexHome, merged := readCodexConfigLayers(r)
	return codexCatalogCandidatesFromMerged(codexHome, rootsHome(r), merged)
}

// CodexCurrent is codexCurrent: `model` and `model_reasoning_effort` from
// $CODEX_HOME/config.toml, then the folder's .codex/config.toml, a
// `profile` set there taking its [profiles.<name>] values over the rest;
// when `model` is unset, falls back to Codex's default visible model from
// `model_catalog_json` or $CODEX_HOME/models_cache.json.
func CodexCurrent(r AgentConfigRoots) AgentCurrent {
	home, merged := readCodexConfigLayers(r)
	top := merged[""]
	var prof map[string]codexConfigEntry
	if p := strings.TrimSpace(top["profile"].value); p != "" {
		prof = merged["profiles."+p]
	}
	pick := func(key string) string {
		if v, ok := prof[key]; ok {
			return strings.TrimSpace(v.value)
		}
		return strings.TrimSpace(top[key].value)
	}
	model := pick("model")
	if model == "" {
		model = codexCatalogDefaultModel(codexCatalogCandidatesFromMerged(home, rootsHome(r), merged))
	}
	return AgentCurrent{Model: model, Effort: strings.ToLower(pick("model_reasoning_effort"))}
}

var reClaudeOpusTier = regexp.MustCompile(`max|team|enterprise|pro`)

// ClaudeCurrent is claudeCurrent: the start model and effort Claude Code's
// settings and environment give a session with no --model / --effort, plus
// ANTHROPIC_DEFAULT_MODEL, ~/.claude.json account default, and per-model
// modelSettings effortLevel.
func ClaudeCurrent(r AgentConfigRoots) AgentCurrent {
	home := rootsHome(r)
	customDir := trimJS(r.Env["CLAUDE_CONFIG_DIR"])
	dir := filepath.Join(home, ".claude")
	if customDir != "" {
		dir = expandConfigHome(customDir, home)
	}
	managed := managedSettingsPath(runtime.GOOS)
	if r.Managed != nil {
		managed = *r.Managed
	}
	layers := settingsLayers(dir, r.Cwd, managed)
	c := modelConfig(r.Env, layers, nil, nil)
	mergedEnv := map[string]string{}
	for k, v := range r.Env {
		mergedEnv[k] = v
	}
	modelEffort := map[string]string{}
	for _, layer := range layers {
		lo, ok := asObject(layer)
		if !ok {
			continue
		}
		if e, ok := asObject(lo.Val("env")); ok {
			for _, k := range e.Keys() {
				if v, ok := e.Val(k).(string); ok {
					mergedEnv[k] = v
				}
			}
		}
		if ms, ok := asObject(lo.Val("modelSettings")); ok {
			for _, k := range ms.Keys() {
				if entry, ok := asObject(ms.Val(k)); ok {
					if lv, ok := entry.Val("effortLevel").(string); ok {
						lv = strings.ToLower(strings.TrimSpace(lv))
						if lv != "" && lv != "unset" {
							modelEffort[strings.ToLower(k)] = lv
						}
					}
				}
			}
		}
	}
	aliases := map[string]string{}
	if c != nil {
		for _, kv := range c.Aliases {
			aliases[kv[0]] = kv[1]
		}
	}
	resolveAlias := func(name string) string {
		base := strings.TrimSuffix(strings.ToLower(name), "[1m]")
		if mapped, ok := aliases[base]; ok && mapped != "" {
			return mapped
		}
		return name
	}
	var out AgentCurrent
	if c != nil && c.Start != nil {
		out.Model = *c.Start
	}
	if c != nil && c.Effort != nil {
		out.Effort = *c.Effort
	}
	envModelRaw := strings.ToLower(strings.TrimSpace(mergedEnv["ANTHROPIC_MODEL"]))
	if out.Model == "" && envModelRaw != "default" {
		defEnv := strings.TrimSpace(mergedEnv["ANTHROPIC_DEFAULT_MODEL"])
		low := strings.ToLower(defEnv)
		if defEnv != "" && low != "default" && low != "inherit" {
			out.Model = resolveAlias(defEnv)
		}
	}
	if out.Model == "" {
		stateFile := filepath.Join(home, ".claude.json")
		if customDir != "" {
			stateFile = filepath.Join(dir, ".claude.json")
		}
		if st := readJSONObject(stateFile); st != nil {
			orgDef, _ := st["orgModelDefaultCache"].(string)
			orgDef = strings.TrimSpace(orgDef)
			if orgDef != "" && strings.ToLower(orgDef) != "default" {
				out.Model = resolveAlias(orgDef)
			} else if oa, ok := st["oauthAccount"].(map[string]any); ok {
				orgType := strings.ToLower(strings.TrimSpace(strOf(oa["organizationType"])))
				billing := strings.ToLower(strings.TrimSpace(strOf(oa["billingType"])))
				rateTier := strings.ToLower(strings.TrimSpace(strOf(oa["organizationRateLimitTier"])))
				isOpusDefault := orgType == "claude_max" ||
					orgType == "claude_team" ||
					orgType == "claude_enterprise" ||
					orgType == "claude_pro" ||
					billing == "stripe_subscription" ||
					reClaudeOpusTier.MatchString(rateTier)
				if isOpusDefault {
					out.Model = resolveAlias("opus")
				} else {
					out.Model = resolveAlias("sonnet")
				}
			}
		}
	}
	if out.Effort == "" && out.Model != "" {
		out.Effort = modelEffort[strings.ToLower(out.Model)]
	}
	return out
}

func strOf(v any) string {
	s, _ := v.(string)
	return s
}

// PiCurrent is piCurrent: `defaultProvider` + `defaultModel` (joined as
// `provider/model`, as `pi --list-models` lists them) and
// `modelThinkingLevels["provider/model"]` over `defaultThinkingLevel`
// (defaulting to pi's `"medium"` when a model is set), from
// $PI_CODING_AGENT_DIR/settings.json (else ~/.pi/agent/settings.json), then
// the folder's .pi/settings.json.
func PiCurrent(r AgentConfigRoots) AgentCurrent {
	home := rootsHome(r)
	agentDir := trimJS(r.Env["PI_CODING_AGENT_DIR"])
	if agentDir != "" {
		agentDir = expandConfigHome(agentDir, home)
	} else {
		agentDir = filepath.Join(home, ".pi", "agent")
	}
	files := []string{filepath.Join(agentDir, "settings.json")}
	if r.Cwd != "" {
		files = append(files, filepath.Join(r.Cwd, ".pi", "settings.json"))
	}
	var defaultProvider, defaultModel, defaultThinkingLevel string
	modelThinkingLevels := map[string]string{}
	for _, f := range files {
		obj := readJSONObject(f)
		if obj == nil {
			continue
		}
		if v, ok := obj["defaultProvider"]; ok {
			if s, ok := v.(string); ok {
				defaultProvider = strings.TrimSpace(s)
			} else {
				defaultProvider = ""
			}
		}
		if v, ok := obj["defaultModel"]; ok {
			if s, ok := v.(string); ok {
				defaultModel = strings.TrimSpace(s)
			} else {
				defaultModel = ""
			}
		}
		if v, ok := obj["defaultThinkingLevel"]; ok {
			if s, ok := v.(string); ok {
				defaultThinkingLevel = strings.ToLower(strings.TrimSpace(s))
			} else {
				defaultThinkingLevel = ""
			}
		}
		if v, ok := obj["modelThinkingLevels"]; ok {
			if mtl, ok := v.(map[string]any); ok {
				for k, raw := range mtl {
					if s, ok := raw.(string); ok {
						if lv := strings.ToLower(strings.TrimSpace(s)); lv != "" {
							modelThinkingLevels[k] = lv
							continue
						}
					}
					delete(modelThinkingLevels, k)
				}
			} else {
				modelThinkingLevels = map[string]string{}
			}
		}
	}
	var model string
	if defaultProvider != "" && defaultModel != "" {
		model = defaultProvider + "/" + defaultModel
	}
	effort := defaultThinkingLevel
	if model != "" {
		if perModel := modelThinkingLevels[model]; perModel != "" {
			effort = perModel
		}
	}
	if effort == "" && model != "" {
		effort = "medium"
	}
	return AgentCurrent{Model: model, Effort: effort}
}

var (
	ompThinkingLevels = map[string]bool{
		"off": true, "minimal": true, "low": true, "medium": true,
		"high": true, "xhigh": true, "max": true, "auto": true,
	}
	reYamlTopKey        = regexp.MustCompile(`^([A-Za-z0-9_-]+)\s*:(.*)$`)
	reYamlDefaultKey    = regexp.MustCompile(`^(?:"default"|'default'|default)\s*:(.*)$`)
	reYamlInlineDefault = regexp.MustCompile(`(?:^|[{,\s])(?:"default"|'default'|default)\s*:\s*("[^"]*"|'[^']*'|[^,}\s#]+)`)
)

func unquoteYamlScalar(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	q := s[0]
	if q == '"' || q == '\'' {
		var out strings.Builder
		for i := 1; i < len(s); i++ {
			if q == '"' && s[i] == '\\' && i+1 < len(s) {
				i++
				out.WriteByte(s[i])
			} else if s[i] == q {
				return strings.TrimSpace(out.String())
			} else {
				out.WriteByte(s[i])
			}
		}
		return strings.TrimSpace(out.String())
	}
	if hash := strings.Index(s, " #"); hash >= 0 {
		s = strings.TrimSpace(s[:hash])
	}
	if s == "null" || s == "~" {
		return ""
	}
	return s
}

type ompYamlFields struct {
	hasDefaultRole     bool
	defaultRole        string
	hasDefaultThinking bool
	defaultThinking    string
}

func parseOmpYaml(text string) ompYamlFields {
	var out ompYamlFields
	inModelRoles := false
	rolesIndent := -1
	text = strings.TrimPrefix(text, "\uFEFF")
	for _, raw := range reLineSplit.Split(text, -1) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(raw) - len(strings.TrimLeft(raw, " \t"))
		if indent == 0 {
			inModelRoles = false
			rolesIndent = -1
			m := reYamlTopKey.FindStringSubmatch(trimmed)
			if m == nil {
				continue
			}
			key := m[1]
			rest := strings.TrimSpace(m[2])
			switch key {
			case "defaultThinkingLevel":
				out.hasDefaultThinking = true
				out.defaultThinking = strings.ToLower(unquoteYamlScalar(rest))
			case "modelRoles":
				if strings.HasPrefix(rest, "{") {
					if dm := reYamlInlineDefault.FindStringSubmatch(rest); dm != nil {
						out.hasDefaultRole = true
						out.defaultRole = unquoteYamlScalar(dm[1])
					}
				} else if rest == "" || strings.HasPrefix(rest, "#") {
					inModelRoles = true
				}
			}
			continue
		}
		if inModelRoles {
			if rolesIndent < 0 {
				rolesIndent = indent
			}
			if indent != rolesIndent {
				continue
			}
			if dm := reYamlDefaultKey.FindStringSubmatch(trimmed); dm != nil {
				out.hasDefaultRole = true
				out.defaultRole = unquoteYamlScalar(dm[1])
			}
		}
	}
	return out
}

// OmpCurrent is ompCurrent: `modelRoles.default` (splitting an optional
// `:thinking` suffix) and `defaultThinkingLevel` (omp's schema default
// `"high"` when config exists and it is unset), from
// `~/.omp/agent/config.yml` (or profile / `$PI_CODING_AGENT_DIR`), then
// `<cwd>/.omp/config.yml`.
func OmpCurrent(r AgentConfigRoots) AgentCurrent {
	home := rootsHome(r)
	profile := trimJS(r.Env["OMP_PROFILE"])
	if profile == "" {
		profile = trimJS(r.Env["PI_PROFILE"])
	}
	envDir := trimJS(r.Env["PI_CODING_AGENT_DIR"])
	var agentDir string
	switch {
	case profile != "":
		agentDir = filepath.Join(home, ".omp", "profiles", profile, "agent")
	case envDir != "":
		agentDir = expandConfigHome(envDir, home)
	default:
		agentDir = filepath.Join(home, ".omp", "agent")
	}
	var files []string
	if f := firstExistingFile(filepath.Join(agentDir, "config.yml"), filepath.Join(agentDir, "config.yaml")); f != "" {
		files = append(files, f)
	}
	if r.Cwd != "" {
		if f := firstExistingFile(filepath.Join(r.Cwd, ".omp", "config.yml"), filepath.Join(r.Cwd, ".omp", "config.yaml")); f != "" {
			files = append(files, f)
		}
	}
	if len(files) == 0 {
		return AgentCurrent{}
	}
	var defaultRole, defaultThinking string
	sawFile := false
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		sawFile = true
		parsed := parseOmpYaml(string(b))
		if parsed.hasDefaultRole {
			defaultRole = parsed.defaultRole
		}
		if parsed.hasDefaultThinking {
			defaultThinking = parsed.defaultThinking
		}
	}
	if !sawFile {
		return AgentCurrent{}
	}
	model := defaultRole
	var roleEffort string
	if model != "" {
		if colon := strings.LastIndexByte(model, ':'); colon > 0 {
			suffix := strings.ToLower(strings.TrimSpace(model[colon+1:]))
			if ompThinkingLevels[suffix] {
				model = strings.TrimSpace(model[:colon])
				roleEffort = suffix
			}
		}
	}
	effort := roleEffort
	if effort == "" {
		effort = defaultThinking
	}
	if effort == "" {
		effort = "high"
	}
	return AgentCurrent{Model: model, Effort: effort}
}

var (
	agyEffortsSet   = map[string]bool{"none": true, "low": true, "medium": true, "high": true, "xhigh": true, "max": true}
	reAgyLabelSplit = regexp.MustCompile(`^(.*\S)\s*\(([A-Za-z]+)\)$`)
	reAgyIDSplit    = regexp.MustCompile(`^(.+)-([a-z]+)$`)
)

func agySplit(raw string) (base, effort string) {
	if m := reAgyLabelSplit.FindStringSubmatch(raw); m != nil {
		if lv := strings.ToLower(m[2]); agyEffortsSet[lv] {
			return strings.TrimSpace(m[1]), lv
		}
	}
	if !strings.ContainsAny(raw, " \t\r\n") {
		if m := reAgyIDSplit.FindStringSubmatch(raw); m != nil && agyEffortsSet[m[2]] {
			return m[1], m[2]
		}
	}
	return raw, ""
}

func agyEntryEffort(m AgentModel) string {
	lbl := m.Label
	if lbl == "" {
		lbl = m.ID
	}
	if _, e := agySplit(lbl); e != "" {
		return e
	}
	_, e := agySplit(m.ID)
	return e
}

// AgyCurrent is agyCurrent: `settings.json`'s `model` (and optional `effort`)
// under agy's app data dir, matched against `agy models` so a saved label
// like `"Gemini 4 Neon (XHigh)"` resolves to its id and effort.
func AgyCurrent(r AgentConfigRoots, models []AgentModel) AgentCurrent {
	home := rootsHome(r)
	geminiDir := filepath.Join(home, ".gemini")
	if raw := trimJS(r.Env["ANTIGRAVITY_GEMINI_DIR"]); raw != "" {
		geminiDir = expandConfigHome(raw, home)
	}
	var dirs []string
	for _, raw := range []string{
		trimJS(r.Env["ANTIGRAVITY_APP_DATA_DIR"]),
		trimJS(r.Env["JETSKI_APP_DATA_DIR"]),
		filepath.Join(geminiDir, "antigravity-cli"),
	} {
		if raw == "" {
			continue
		}
		d := expandConfigHome(raw, home)
		if !slices.Contains(dirs, d) {
			dirs = append(dirs, d)
		}
	}
	var settings map[string]any
	for _, d := range dirs {
		if obj := readJSONObject(filepath.Join(d, "settings.json")); obj != nil {
			settings = obj
			break
		}
	}
	if settings == nil {
		return AgentCurrent{}
	}
	rawModel := strings.TrimSpace(strOf(settings["model"]))
	effort := strings.ToLower(strings.TrimSpace(strOf(settings["effort"])))
	var model string
	if rawModel != "" {
		var direct *AgentModel
		for i := range models {
			if strings.EqualFold(models[i].ID, rawModel) || (models[i].Label != "" && strings.EqualFold(models[i].Label, rawModel)) {
				direct = &models[i]
				break
			}
		}
		if direct != nil {
			model = direct.ID
			if effort == "" {
				effort = agyEntryEffort(*direct)
			}
		} else {
			base, splitEff := agySplit(rawModel)
			if effort == "" {
				effort = splitEff
			}
			var family []AgentModel
			for _, m := range models {
				lbl := m.Label
				if lbl == "" {
					lbl = m.ID
				}
				mb, _ := agySplit(lbl)
				ib, _ := agySplit(m.ID)
				if strings.EqualFold(mb, base) || strings.EqualFold(ib, base) {
					family = append(family, m)
				}
			}
			if len(family) > 0 {
				picked := family[0]
				if effort != "" {
					for _, m := range family {
						if agyEntryEffort(m) == effort {
							picked = m
							break
						}
					}
				}
				model = picked.ID
				if effort == "" {
					effort = agyEntryEffort(picked)
				}
			} else if strings.ContainsAny(rawModel, " \t\r\n") {
				model = base
			} else {
				model = rawModel
			}
		}
	}
	return AgentCurrent{Model: model, Effort: effort}
}

// AgentCurrentWithModels is agentCurrent: what agent starts on with no flags,
// resolving against models where the agent's config needs the catalog.
func AgentCurrentWithModels(agent string, r AgentConfigRoots, models []AgentModel) AgentCurrent {
	switch agent {
	case "claude":
		return ClaudeCurrent(r)
	case "codex":
		return CodexCurrent(r)
	case "pi":
		return PiCurrent(r)
	case "omp":
		return OmpCurrent(r)
	case "agy":
		return AgyCurrent(r, models)
	}
	return AgentCurrent{}
}

// ClaudeModels is claudeModels: Claude Code's `/model` list (listed,
// ClaudeListedModels; its aliases alone when nil), an alias labelled with
// the model it runs where the user (or a gateway such as Magpie) pointed it
// elsewhere through ANTHROPIC_DEFAULT_*_MODEL (by its _NAME when one is
// set), then the other models they configured (Discord: jym). The rows of a
// `modelPicker` setting come right after the list, or alone when it
// replaces the built-in one, as in Claude Code's own /model
// (Discord: runtu).
func ClaudeModels(r AgentConfigRoots, listed []AgentModel) []AgentModel {
	home := rootsHome(r)
	customDir := trimJS(r.Env["CLAUDE_CONFIG_DIR"])
	dir := filepath.Join(home, ".claude")
	if customDir != "" {
		dir = expandConfigHome(customDir, home)
	}
	managed := managedSettingsPath(runtime.GOOS)
	if r.Managed != nil {
		managed = *r.Managed
	}
	rows, only := claudePickerRows(settingsLayers(dir, "", managed))
	if only {
		return rows
	}
	builtIns := claudeBuiltIns(listed)
	layers := settingsLayers(dir, r.Cwd, managed)
	c := modelConfig(r.Env, layers, nil, nil)
	if c == nil {
		return addClaudeModels(builtIns, rows)
	}
	merged := map[string]string{}
	for k, v := range r.Env {
		merged[k] = v
	}
	for _, layer := range layers {
		if lo, ok := asObject(layer); ok {
			if e, ok := asObject(lo.Val("env")); ok {
				for _, k := range e.Keys() {
					if v, ok := e.Val(k).(string); ok {
						merged[k] = v
					}
				}
			}
		}
	}
	runs := map[string]string{}
	for _, kv := range c.Aliases {
		runs[kv[0]] = kv[1]
	}
	out := make([]AgentModel, 0, len(builtIns)+len(c.Configured))
	for _, m := range builtIns {
		base := strings.TrimSuffix(m.ID, "[1m]")
		if to := runs[base]; to != "" {
			name := strings.TrimSpace(merged["ANTHROPIC_DEFAULT_"+strings.ToUpper(base)+"_MODEL_NAME"])
			if name == "" {
				name = to
			}
			label := m.ID
			if i := slices.IndexFunc(claudeModels, func(a AgentModel) bool { return a.ID == m.ID }); i >= 0 {
				label = claudeModels[i].Label
			}
			m.Label = label + " · " + name
		}
		out = append(out, m)
	}
	out = addClaudeModels(out, rows)
	for _, id := range c.Configured {
		// The version an alias is named by is that alias.
		if v := claudeVersionName(id); claudeOwnIDRE.MatchString(id) && slices.ContainsFunc(out, func(m AgentModel) bool { return m.Label == v }) {
			continue
		}
		out = addClaudeModels(out, []AgentModel{{ID: id}})
	}
	return out
}

// addClaudeModels appends the models of more that out doesn't list yet.
func addClaudeModels(out, more []AgentModel) []AgentModel {
	for _, n := range more {
		if !slices.ContainsFunc(out, func(m AgentModel) bool { return strings.EqualFold(m.ID, n.ID) }) {
			out = append(out, n)
		}
	}
	return out
}

// claudePickerRows is claudePickerRows: the rows of the `modelPicker`
// setting and whether they replace the built-in list. Claude Code takes
// the whole setting from the highest layer that has one, managed over the
// user's; a project's settings can't set it, so layers holds only those
// two. A row without a model is left out, and a setting with no row left
// replaces nothing.
func claudePickerRows(layers []any) ([]AgentModel, bool) {
	var picker object
	for _, layer := range layers {
		if lo, ok := asObject(layer); ok {
			if p, ok := asObject(lo.Val("modelPicker")); ok {
				picker = p
			}
		}
	}
	if picker == nil {
		return nil, false
	}
	options, _ := picker.Val("options").([]any)
	var rows []AgentModel
	for _, option := range options {
		o, ok := asObject(option)
		if !ok {
			continue
		}
		text := func(k string) string {
			v, _ := o.Val(k).(string)
			return trimJS(v)
		}
		if id := text("model"); id != "" {
			rows = addClaudeModels(rows, []AgentModel{{ID: id, Label: text("label"), Description: text("description")}})
		}
	}
	return rows, len(rows) > 0 && picker.Val("replaceBuiltInOptions") == true
}
