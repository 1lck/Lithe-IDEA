package catalog

// The models a coding agent can be started on (`--model`) on this computer
// (server-go/internal/herdr/agent_models.go):
//
//	claude  Claude Code's own /model list (claude_listed.go)
//	codex   the models Codex's own catalog lists ($CODEX_HOME/models_cache.json)
//	pi      `pi --list-models`: provider/model for every provider pi can use
//	omp     `omp models --json`
//	agy     `agy models`

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"alma-herdr/proc"
)

// AgentModel is AgentModel: what `--model` takes, the model's own name
// where it is nicer than its id, the group it is listed under (pi's
// provider), what its catalog says of it, and the thinking levels it takes
// where they are its own (HasEfforts; none is a model that doesn't think)
// with the one it starts on. "" is undefined.
type AgentModel struct {
	ID, Label, Group, Description string
	Efforts                       []string
	HasEfforts                    bool
	DefaultEffort                 string
}

// agentLaunchSpec is LAUNCH: the levels an agent takes and the arguments
// that start it on a model and a level ({model}, {effort}).
type agentLaunchSpec struct {
	efforts, model, effort []string
}

var agentLaunches = map[string]agentLaunchSpec{
	"claude": {[]string{"low", "medium", "high", "xhigh", "max"}, []string{"--model", "{model}"}, []string{"--effort", "{effort}"}},
	"codex":  {[]string{"low", "medium", "high", "xhigh"}, []string{"-m", "{model}"}, []string{"-c", "model_reasoning_effort={effort}"}},
	"pi":     {[]string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}, []string{"--model", "{model}"}, []string{"--thinking", "{effort}"}},
	"omp":    {[]string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}, []string{"--model", "{model}"}, []string{"--thinking", "{effort}"}},
	"agy":    {[]string{"low", "medium", "high", "xhigh", "max"}, []string{"--model", "{model}"}, []string{"--effort", "{effort}"}},
}

// effortOrder is EFFORT_ORDER: thinking levels from least to most.
var effortOrder = []string{"off", "none", "minimal", "low", "medium", "high", "xhigh", "max", "ultra", "persistent"}

// OrderEfforts is orderEfforts: levels as a picker lists them, least first.
func OrderEfforts(levels []string) []string {
	rank := func(l string) int {
		if i := slices.Index(effortOrder, l); i >= 0 {
			return i
		}
		return len(effortOrder)
	}
	out := slices.Clone(levels)
	slices.SortStableFunc(out, func(a, b string) int { return rank(a) - rank(b) })
	return out
}

var claudeModels = []AgentModel{
	{ID: "opus", Label: "Opus"},
	{ID: "sonnet", Label: "Sonnet"},
	{ID: "haiku", Label: "Haiku"},
	{ID: "fable", Label: "Fable"},
	{ID: "opusplan", Label: "Opus Plan Mode"},
	{ID: "opus[1m]", Label: "Opus (1M context)"},
	{ID: "sonnet[1m]", Label: "Sonnet (1M context)"},
}

// CodexCatalogModels is codexCatalogModels: the models Codex shows in its
// own picker, in its order.
func CodexCatalogModels(text []byte) []AgentModel {
	out := []AgentModel{}
	v, err := parseJSON(text)
	if err != nil {
		return out
	}
	for _, m := range asAnyList(ccGet(v, "models")) {
		o := objOf(m)
		if o == nil {
			continue
		}
		slug, _ := o.Val("slug").(string)
		vis, hasVis := o.Get("visibility")
		if slug == "" || (hasVis && vis != "list") {
			continue
		}
		label := ""
		if name, ok := o.Val("display_name").(string); ok && name != slug {
			label = name
		}
		m := AgentModel{ID: slug, Label: label}
		m.Description, _ = o.Val("description").(string)
		if levels, ok := o.Val("supported_reasoning_levels").([]any); ok {
			m.HasEfforts, m.Efforts = true, []string{}
			for _, l := range levels {
				if e, ok := ccGet(l, "effort").(string); ok && e != "" {
					m.Efforts = append(m.Efforts, e)
				}
			}
		}
		m.DefaultEffort, _ = o.Val("default_reasoning_level").(string)
		out = append(out, m)
	}
	return out
}

// PiListedModels is piListedModels: `pi --list-models`' table, a header
// then `provider  model  context …` rows.
func PiListedModels(text string) []AgentModel {
	out := []AgentModel{}
	seen := map[string]bool{}
	// The header names the columns; "thinking" no is a model that takes no level.
	thinking := -1
	for _, line := range strings.Split(text, "\n") {
		f := strings.FieldsFunc(strings.TrimSuffix(line, "\r"), isJSSpace)
		if len(f) >= 2 && f[0] == "provider" && f[1] == "model" {
			thinking = slices.Index(f, "thinking")
			continue
		}
		if len(f) < 2 {
			continue
		}
		id := f[0] + "/" + f[1]
		if seen[id] {
			continue
		}
		seen[id] = true
		m := AgentModel{ID: id, Label: f[1], Group: f[0]}
		if thinking > 1 && thinking < len(f) && f[thinking] == "no" {
			m.HasEfforts, m.Efforts = true, []string{}
		}
		out = append(out, m)
	}
	return out
}

var piExtendedThinkingLevels = []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}

type piEffortCacheEntry struct {
	mtime   int64
	size    int64
	efforts map[string][]string
}

var (
	piEffortCacheMu sync.Mutex
	piEffortCache   = map[string]piEffortCacheEntry{}
)

func piSupportedThinkingLevels(reasoning bool, tmap map[string]any, hasMap bool) []string {
	if !reasoning {
		return []string{}
	}
	out := make([]string, 0, len(piExtendedThinkingLevels))
	for _, lv := range piExtendedThinkingLevels {
		if hasMap {
			val, exists := tmap[lv]
			if exists && val == nil {
				continue
			}
			if (lv == "xhigh" || lv == "max") && (!exists || val == nil) {
				continue
			}
		} else if lv == "xhigh" || lv == "max" {
			continue
		}
		out = append(out, lv)
	}
	return out
}

func readPiEffortFile(file string, nestedProviders bool) map[string][]string {
	fi, err := os.Stat(file)
	if err != nil {
		return nil
	}
	mt, sz := fi.ModTime().UnixNano(), fi.Size()
	piEffortCacheMu.Lock()
	if hit, ok := piEffortCache[file]; ok && hit.mtime == mt && hit.size == sz {
		piEffortCacheMu.Unlock()
		return hit.efforts
	}
	piEffortCacheMu.Unlock()

	b, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var root map[string]any
	if err := json.Unmarshal(b, &root); err != nil || root == nil {
		return nil
	}
	providers := root
	if nestedProviders {
		p, _ := root["providers"].(map[string]any)
		providers = p
	}
	out := map[string][]string{}
	for prov, raw := range providers {
		pObj, _ := raw.(map[string]any)
		if pObj == nil {
			continue
		}
		list, _ := pObj["models"].([]any)
		for _, item := range list {
			mObj, _ := item.(map[string]any)
			if mObj == nil {
				continue
			}
			id, _ := mObj["id"].(string)
			reasoning, hasReasoning := mObj["reasoning"].(bool)
			if id == "" || !hasReasoning {
				continue
			}
			tmap, hasMap := mObj["thinkingLevelMap"].(map[string]any)
			out[strings.ToLower(prov+"/"+id)] = piSupportedThinkingLevels(reasoning, tmap, hasMap)
		}
		if overrides, _ := pObj["modelOverrides"].(map[string]any); overrides != nil {
			for id, ovRaw := range overrides {
				ov, _ := ovRaw.(map[string]any)
				if id == "" || ov == nil {
					continue
				}
				tmap, hasMap := ov["thinkingLevelMap"].(map[string]any)
				reasoning, hasReasoning := ov["reasoning"].(bool)
				if !hasReasoning && !hasMap {
					continue
				}
				if !hasReasoning {
					reasoning = true
				}
				out[strings.ToLower(prov+"/"+id)] = piSupportedThinkingLevels(reasoning, tmap, hasMap)
			}
		}
	}
	piEffortCacheMu.Lock()
	if len(piEffortCache) > 32 {
		clear(piEffortCache)
	}
	piEffortCache[file] = piEffortCacheEntry{mtime: mt, size: sz, efforts: out}
	piEffortCacheMu.Unlock()
	return out
}

// EnrichPiModelEfforts overlays per-model supported thinking levels from pi's
// models-store.json and models.json (honoring thinkingLevelMap null exclusions,
// Discord: Taichi94) onto models listed by `pi --list-models`.
func EnrichPiModelEfforts(models []AgentModel, roots AgentConfigRoots) []AgentModel {
	if len(models) == 0 {
		return models
	}
	home := roots.Home
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	agentDir := trimJS(roots.Env["PI_CODING_AGENT_DIR"])
	if agentDir != "" {
		agentDir = expandConfigHome(agentDir, home)
	} else if home != "" {
		agentDir = filepath.Join(home, ".pi", "agent")
	}
	if agentDir == "" {
		return models
	}
	storeMap := readPiEffortFile(filepath.Join(agentDir, "models-store.json"), false)
	customMap := readPiEffortFile(filepath.Join(agentDir, "models.json"), true)
	if len(storeMap) == 0 && len(customMap) == 0 {
		return models
	}
	var out []AgentModel
	for i, m := range models {
		key := strings.ToLower(m.ID)
		eff, ok := customMap[key]
		if !ok {
			eff, ok = storeMap[key]
		}
		if !ok {
			continue
		}
		if out == nil {
			out = make([]AgentModel, len(models))
			copy(out, models)
		}
		out[i].HasEfforts = true
		out[i].Efforts = eff
	}
	if out == nil {
		return models
	}
	return out
}

// OmpListedModels is ompListedModels: `omp models --json`, each chat model
// by the selector `--model` takes.
func OmpListedModels(text string) []AgentModel {
	out := []AgentModel{}
	if i := strings.IndexByte(text, '{'); i > 0 {
		text = text[i:]
	}
	v, err := parseJSON([]byte(text))
	if err != nil {
		return out
	}
	seen := map[string]bool{}
	for _, m := range asAnyList(ccGet(v, "models")) {
		o := objOf(m)
		if o == nil {
			continue
		}
		if k, has := o.Get("kind"); has && k != "chat" {
			continue
		}
		id, _ := o.Val("selector").(string)
		if id == "" {
			id, _ = o.Val("id").(string)
		}
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		am := AgentModel{ID: id}
		if name, _ := o.Val("name").(string); name != id {
			am.Label = name
		}
		am.Group, _ = o.Val("provider").(string)
		if o.Val("reasoning") == false {
			am.HasEfforts, am.Efforts = true, []string{}
		} else if l, ok := o.Val("thinking").([]any); ok {
			am.HasEfforts, am.Efforts = true, jsStrings(l)
		}
		out = append(out, am)
	}
	return out
}

// AgyListedModels is agyListedModels: `agy models`, "Fetching…" then an
// `id<TAB>name` line each.
func AgyListedModels(text string) []AgentModel {
	out := []AgentModel{}
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		tab := strings.IndexByte(line, '\t')
		if tab <= 0 {
			continue
		}
		id := strings.TrimFunc(line[:tab], isJSSpace)
		label := strings.TrimFunc(line[tab+1:], isJSSpace)
		if id == "" || strings.IndexFunc(id, isJSSpace) >= 0 || seen[id] {
			continue
		}
		seen[id] = true
		m := AgentModel{ID: id}
		if label != id {
			m.Label = label
		}
		out = append(out, m)
	}
	return out
}

const piModelsTTL = 5 * time.Minute

type cachedModels struct {
	at     time.Time
	models []AgentModel
}

type piModelsRun struct {
	done   chan struct{}
	models []AgentModel
}

// modelsState keeps what the agents' own commands listed.
type modelsState struct {
	mu         sync.Mutex
	cached     map[string]cachedModels
	inflight   map[string]*piModelsRun
	failed     map[string]time.Time // when a list last came back empty
	diskLoaded bool
	// list runs an agent's command (nil: runListCommand); tests answer it.
	list func(name string, args ...string) (string, error)
}

type modelsDiskModel struct {
	ID            string    `json:"id"`
	Label         string    `json:"label,omitempty"`
	Group         string    `json:"group,omitempty"`
	Description   string    `json:"description,omitempty"`
	Efforts       *[]string `json:"efforts,omitempty"`
	DefaultEffort string    `json:"defaultEffort,omitempty"`
}

type modelsDiskEntry struct {
	At     int64             `json:"at"`
	Models []modelsDiskModel `json:"models"`
}

type modelsDiskFile struct {
	Version int                        `json:"version"`
	Entries map[string]modelsDiskEntry `json:"entries"`
}

func withEnvVar(env []string, key, value string) []string {
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, kv := range env {
		k, _, ok := strings.Cut(kv, "=")
		if ok && (k == key || (runtime.GOOS == "windows" && strings.EqualFold(k, key))) {
			if !replaced {
				out = append(out, key+"="+value)
				replaced = true
			}
			continue
		}
		out = append(out, kv)
	}
	if !replaced {
		out = append(out, key+"="+value)
	}
	return out
}

// AgyUsage is what `agy usage` prints: what is left of the allowances of its login.
func AgyUsage() (string, error) { return runListCommand("agy", "usage") }

func runListCommand(name string, args ...string) (string, error) {
	stdin := ""
	if name == "claude" {
		stdin = claudeListRequest
	}
	return runCommand(name, stdin, args...)
}

func runCommand(name, stdin string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	home, _ := os.UserHomeDir()
	pathKey, pathVal := augmentedPath(home)
	bin := resolveOnPath(name, pathVal)
	env := withEnvVar(os.Environ(), pathKey, pathVal)
	switch name {
	case "agy":
		bin = resolveAgy(home, pathVal)
		// No background updater, whose console window flashes on Windows.
		env = withEnvVar(env, "AGY_CLI_DISABLE_AUTO_UPDATE", "true")
	case "claude":
		env = withEnvVar(env, "DISABLE_AUTOUPDATER", "1")
	}
	if bin == "" {
		return "", exec.ErrNotFound
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = env
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
		cmd.Dir = home // no project's settings
	}
	cmd.WaitDelay = 2 * time.Second
	proc.HideWindow(cmd)
	out, err := cmd.Output()
	if len(out) > 8<<20 {
		out = out[:8<<20]
	}
	return string(out), err
}

func (c *Catalog) modelsCachePathLocked() string {
	if c.DataDir == "" {
		return ""
	}
	return filepath.Join(c.DataDir, "agent-models-cache.json")
}

func (c *Catalog) loadModelsDiskCacheLocked() {
	m := &c.models
	if m.diskLoaded {
		return
	}
	m.diskLoaded = true
	p := c.modelsCachePathLocked()
	if p == "" {
		return
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var f modelsDiskFile
	if err := json.Unmarshal(b, &f); err != nil || len(f.Entries) == 0 {
		return
	}
	if m.cached == nil {
		m.cached = map[string]cachedModels{}
	}
	for k, e := range f.Entries {
		if len(e.Models) == 0 {
			continue
		}
		if _, exists := m.cached[k]; exists {
			continue
		}
		list := make([]AgentModel, 0, len(e.Models))
		for _, dm := range e.Models {
			if dm.ID == "" {
				continue
			}
			am := AgentModel{
				ID:            dm.ID,
				Label:         dm.Label,
				Group:         dm.Group,
				Description:   dm.Description,
				DefaultEffort: dm.DefaultEffort,
			}
			if dm.Efforts != nil {
				am.HasEfforts = true
				am.Efforts = append([]string{}, (*dm.Efforts)...)
			}
			list = append(list, am)
		}
		if len(list) > 0 {
			m.cached[k] = cachedModels{at: time.UnixMilli(e.At), models: list}
		}
	}
}

func saveModelsDiskCache(p string, entries map[string]cachedModels) {
	if p == "" || len(entries) == 0 {
		return
	}
	f := modelsDiskFile{Version: 1, Entries: make(map[string]modelsDiskEntry, len(entries))}
	for k, v := range entries {
		if len(v.models) == 0 {
			continue
		}
		list := make([]modelsDiskModel, 0, len(v.models))
		for _, am := range v.models {
			dm := modelsDiskModel{
				ID:            am.ID,
				Label:         am.Label,
				Group:         am.Group,
				Description:   am.Description,
				DefaultEffort: am.DefaultEffort,
			}
			if am.HasEfforts {
				eff := make([]string, len(am.Efforts))
				copy(eff, am.Efforts)
				dm.Efforts = &eff
			}
			list = append(list, dm)
		}
		f.Entries[k] = modelsDiskEntry{At: v.at.UnixMilli(), Models: list}
	}
	b, err := json.Marshal(f)
	if err != nil {
		return
	}
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, "agent-models-*.tmp")
	if err != nil {
		return
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return
	}
	if err := os.Rename(tmpPath, p); err != nil {
		_ = os.Remove(tmpPath)
	}
}

func (c *Catalog) startModelsRefreshLocked(key string, parse func(string) []AgentModel, name string, args []string) *piModelsRun {
	m := &c.models
	if run := m.inflight[key]; run != nil {
		return run
	}
	run := &piModelsRun{done: make(chan struct{})}
	if m.inflight == nil {
		m.inflight = map[string]*piModelsRun{}
	}
	m.inflight[key] = run
	list := m.list
	if list == nil {
		list = runListCommand
	}
	argsCopy := append([]string{}, args...)
	go func() {
		out, err := list(name, argsCopy...)
		var parsed []AgentModel
		if err != nil && out == "" {
			parsed = []AgentModel{}
		} else {
			parsed = parse(out)
		}
		run.models = parsed
		var toSave map[string]cachedModels
		cachePath := ""
		m.mu.Lock()
		if m.inflight[key] == run {
			delete(m.inflight, key)
		}
		if len(parsed) > 0 {
			if m.cached == nil {
				m.cached = map[string]cachedModels{}
			}
			m.cached[key] = cachedModels{at: c.clock(), models: parsed}
			delete(m.failed, key)
			if cachePath = c.modelsCachePathLocked(); cachePath != "" {
				toSave = make(map[string]cachedModels, len(m.cached))
				for k, v := range m.cached {
					toSave[k] = v
				}
			}
		} else {
			if m.failed == nil {
				m.failed = map[string]time.Time{}
			}
			m.failed[key] = c.clock()
		}
		m.mu.Unlock()
		close(run.done)
		if toSave != nil {
			saveModelsDiskCache(cachePath, toSave)
		}
	}()
	return run
}

// listedModels is listedModels(): what an agent's own command lists, kept
// 5 minutes in memory and persisted on disk across restarts. Stale entries
// return immediately while refreshing in the background (stale-while-revalidate),
// and failed refreshes keep the last good list. When fast is true on a cold
// miss (nothing in memory or on disk yet), the fetch starts in the background
// and loading=true is returned immediately so callers can render `current`
// without blocking on slow CLIs like `agy models`.
func (c *Catalog) listedModels(parse func(string) []AgentModel, fast bool, name string, args ...string) ([]AgentModel, bool) {
	m := &c.models
	key := strings.Join(append([]string{name}, args...), " ")
	m.mu.Lock()
	c.loadModelsDiskCacheLocked()
	if entry, ok := m.cached[key]; ok && len(entry.models) > 0 {
		if c.clock().Sub(entry.at) >= piModelsTTL {
			c.startModelsRefreshLocked(key, parse, name, args)
		}
		models := entry.models
		m.mu.Unlock()
		return models, false
	}
	run := c.startModelsRefreshLocked(key, parse, name, args)
	m.mu.Unlock()
	if fast {
		return []AgentModel{}, true
	}
	<-run.done
	return run.models, false
}

// agentModels is AgentModels with optional non-blocking cold fast path and
// config roots (so Codex honors project/user model_catalog_json).
func (c *Catalog) agentModels(agent string, roots AgentConfigRoots, fast bool) ([]AgentModel, bool) {
	switch agent {
	case "claude":
		listed, loading := c.claudeListed(fast)
		return ClaudeModels(roots, listed), loading
	case "codex":
		for _, path := range CodexCatalogPaths(roots) {
			if b, err := os.ReadFile(path); err == nil {
				return CodexCatalogModels(b), false
			}
		}
		return []AgentModel{}, false
	case "pi":
		models, loading := c.listedModels(PiListedModels, fast, "pi", "--list-models")
		return EnrichPiModelEfforts(models, roots), loading
	case "omp":
		return c.listedModels(OmpListedModels, fast, "omp", "models", "--json")
	case "agy":
		return c.listedModels(AgyListedModels, fast, "agy", "models")
	}
	return []AgentModel{}, false
}
