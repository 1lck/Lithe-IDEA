package catalog

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestParseListedModels(t *testing.T) {
	// Codex's catalog: the listed models, not the hidden ones.
	text := `{"models":[{"slug":"gpt-6.2-sol","display_name":"GPT-6.2-Sol","visibility":"list","description":"Fast.","default_reasoning_level":"low","supported_reasoning_levels":[{"effort":"low"},{"effort":"high"},null]},{"slug":"gpt-reserve","display_name":"GPT-Reserve","visibility":"hide"},{"slug":"gpt-6-luna","display_name":"gpt-6-luna","visibility":"list"},{"slug":"gpt-old"},7,null]}`
	if got := CodexCatalogModels([]byte(text)); !reflect.DeepEqual(got, []AgentModel{
		{ID: "gpt-6.2-sol", Label: "GPT-6.2-Sol", Description: "Fast.", Efforts: []string{"low", "high"}, HasEfforts: true, DefaultEffort: "low"},
		{ID: "gpt-6-luna"}, {ID: "gpt-old"},
	}) {
		t.Fatal(got)
	}
	if got := CodexCatalogModels([]byte("not json")); len(got) != 0 {
		t.Fatal(got)
	}
	if got := OrderEfforts([]string{"persistent", "high", "ultra", "low"}); !reflect.DeepEqual(got, []string{"low", "high", "ultra", "persistent"}) {
		t.Fatalf("OrderEfforts = %v", got)
	}
	// pi's table as provider/model.
	table := strings.Join([]string{
		"provider      model                 context  max-out  thinking  images",
		"anthropic     claude-opus-5-5       1M       128K     yes       yes",
		"openrouter    z-ai/glm-5            200K     64K      no        no\r",
		"anthropic     claude-opus-5-5       1M       128K     yes       yes",
		"",
	}, "\n")
	if got := PiListedModels(table); !reflect.DeepEqual(got, []AgentModel{
		{ID: "anthropic/claude-opus-5-5", Label: "claude-opus-5-5", Group: "anthropic"},
		{ID: "openrouter/z-ai/glm-5", Label: "z-ai/glm-5", Group: "openrouter", Efforts: []string{}, HasEfforts: true},
	}) {
		t.Fatal(got)
	}
	// omp's JSON by selector, chat models only.
	ompOut := `warming up
{"models":[{"provider":"magpie","kind":"chat","id":"agy-tui/opus","selector":"magpie/agy-tui/opus","name":"Opus","reasoning":true,"thinking":["low","high"]},{"provider":"magpie","kind":"chat","id":"orch","selector":"magpie/orch","name":"Orchestrator","reasoning":false,"thinking":[]},{"provider":"magpie","kind":"image","id":"img","selector":"magpie/img"}]}`
	if got := OmpListedModels(ompOut); !reflect.DeepEqual(got, []AgentModel{
		{ID: "magpie/agy-tui/opus", Label: "Opus", Group: "magpie", Efforts: []string{"low", "high"}, HasEfforts: true},
		{ID: "magpie/orch", Label: "Orchestrator", Group: "magpie", Efforts: []string{}, HasEfforts: true},
	}) {
		t.Fatal(got)
	}
	if got := OmpListedModels("nope"); len(got) != 0 {
		t.Fatal(got)
	}
	// agy's id<TAB>name lines.
	if got := AgyListedModels("Fetching available models...\ngemini-4-neon-high\tGemini 4 Neon (High)\nbad line\nx\tx\r\n"); !reflect.DeepEqual(got, []AgentModel{
		{ID: "gemini-4-neon-high", Label: "Gemini 4 Neon (High)"}, {ID: "x"},
	}) {
		t.Fatal(got)
	}
}

func TestEnrichPiModelEffortsFromModelsJSON(t *testing.T) {
	dir := t.TempDir()
	agentDir := filepath.Join(dir, ".pi", "agent")
	if err := os.MkdirAll(agentDir, 0o755); err != nil {
		t.Fatal(err)
	}
	storeJSON := `{
		"anthropic": {"models": [
			{"id": "claude-fable-5", "reasoning": true, "thinkingLevelMap": {"xhigh": "xhigh", "max": "max", "off": null}}
		]},
		"openai": {"models": [
			{"id": "chat-latest", "reasoning": true},
			{"id": "gpt-4.1", "reasoning": false}
		]}
	}`
	customJSON := `{"providers": {"magpie": {"models": [
		{"id": "workbuddy-ai/deepseek-v4.1-flash", "reasoning": true, "thinkingLevelMap": {"off": "none", "minimal": null, "low": "low", "medium": null, "high": "high", "xhigh": null, "max": "max"}}
	]}}}`
	if err := os.WriteFile(filepath.Join(agentDir, "models-store.json"), []byte(storeJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agentDir, "models.json"), []byte(customJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	listed := PiListedModels(strings.Join([]string{
		"provider  model                             context  max-out  thinking  images",
		"magpie    workbuddy-ai/deepseek-v4.1-flash  1M       128K     yes       yes",
		"anthropic claude-fable-5                    1M       128K     yes       yes",
		"openai    chat-latest                       200K     64K      yes       yes",
		"openai    gpt-4.1                           200K     64K      no        yes",
	}, "\n"))
	got := EnrichPiModelEfforts(listed, AgentConfigRoots{Home: dir, Env: map[string]string{}})
	byID := map[string]AgentModel{}
	for _, m := range got {
		byID[m.ID] = m
	}
	wantDeepseek := []string{"off", "low", "high", "max"}
	if ds := byID["magpie/workbuddy-ai/deepseek-v4.1-flash"]; !ds.HasEfforts || strings.Join(ds.Efforts, ",") != strings.Join(wantDeepseek, ",") {
		t.Fatalf("deepseek efforts = %v (has=%v), want %v", ds.Efforts, ds.HasEfforts, wantDeepseek)
	}
	wantFable := []string{"minimal", "low", "medium", "high", "xhigh", "max"}
	if fb := byID["anthropic/claude-fable-5"]; !fb.HasEfforts || strings.Join(fb.Efforts, ",") != strings.Join(wantFable, ",") {
		t.Fatalf("claude-fable-5 efforts = %v, want %v", fb.Efforts, wantFable)
	}
	wantChat := []string{"off", "minimal", "low", "medium", "high"}
	if ch := byID["openai/chat-latest"]; !ch.HasEfforts || strings.Join(ch.Efforts, ",") != strings.Join(wantChat, ",") {
		t.Fatalf("openai/chat-latest efforts = %v, want %v", ch.Efforts, wantChat)
	}
	if g4 := byID["openai/gpt-4.1"]; !g4.HasEfforts || len(g4.Efforts) != 0 {
		t.Fatalf("openai/gpt-4.1 efforts = %v (has=%v), want empty", g4.Efforts, g4.HasEfforts)
	}
}

func TestCodexModelCatalogJSONFromConfigToml(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	codexHome := filepath.Join(home, ".codex")
	project := filepath.Join(dir, "proj")
	if err := os.MkdirAll(codexHome, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(project, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	magpieCat := filepath.Join(home, "magpie", "codex-models.json")
	if err := os.MkdirAll(filepath.Dir(magpieCat), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(magpieCat, []byte(`{"models":[{"slug":"magpie/gpt-6.3","display_name":"GPT-6.3 via Magpie","visibility":"list","priority":1,"supported_reasoning_levels":[{"effort":"medium"},{"effort":"high"}]},{"slug":"magpie/gpt-6.2","visibility":"list","priority":2}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(codexHome, "config.toml"), []byte("model_provider = \"magpie\"\nmodel_catalog_json = \"~/magpie/codex-models.json\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	none := ""
	ids := func(cwd string) (ids []string, current string) {
		roots := AgentConfigRoots{Env: map[string]string{}, Home: home, Cwd: cwd, Managed: &none}
		l := (&Catalog{roots: func(string) AgentConfigRoots { return roots }}).readLaunch("codex", cwd, false)
		for _, m := range l.Models {
			ids = append(ids, m.ID)
		}
		return ids, l.CurrentModel
	}
	check := func(cwd, current string, want ...string) {
		t.Helper()
		if got, cur := ids(cwd); !slices.Equal(got, want) || cur != current {
			t.Fatalf("got %q on %q, want %q on %q", got, cur, want, current)
		}
	}
	check("", "magpie/gpt-6.3", "magpie/gpt-6.3", "magpie/gpt-6.2")

	// Project .codex/config.toml relative model_catalog_json overrides user config.
	projCat := filepath.Join(project, ".codex", "proj-models.json")
	if err := os.WriteFile(projCat, []byte(`{"models":[{"slug":"proj/custom","visibility":"list","priority":0}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".codex", "config.toml"), []byte("model_catalog_json = \"proj-models.json\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	check(project, "proj/custom", "proj/custom")

	// Missing custom catalog falls back to models_cache.json.
	if err := os.WriteFile(filepath.Join(codexHome, "models_cache.json"), []byte(`{"models":[{"slug":"cached-default","visibility":"list","priority":1}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(codexHome, "config.toml"), []byte("model_catalog_json = \"/missing/file.json\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	check("", "cached-default", "cached-default")
}

// testCatalog answers from list instead of the CLIs, its home and its cache
// under dir.
func testCatalog(dir string, now *time.Time, list func(name string, args ...string) (string, error)) *Catalog {
	none, mu := "", &sync.Mutex{}
	c := &Catalog{DataDir: dir, now: func() time.Time { mu.Lock(); defer mu.Unlock(); return *now }}
	c.roots = func(cwd string) AgentConfigRoots {
		return AgentConfigRoots{Env: map[string]string{}, Home: filepath.Join(dir, "home"), Cwd: cwd, Managed: &none}
	}
	c.models.list = list
	return c
}

func settle(t *testing.T, c *Catalog) {
	t.Helper()
	for range 1000 {
		c.models.mu.Lock()
		n := len(c.models.inflight)
		c.models.mu.Unlock()
		if n == 0 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("still running")
}

// A slow CLI: what it starts on shows at once, its list once read, and both
// at once after a restart, while it is asked again or can't answer.
func TestLaunchShowsWhatItHas(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "home", ".gemini", "antigravity-cli", "settings.json"), `{"model":"Gemini 4 Neon (XHigh)"}`)
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	gate := make(chan string)
	list := func(string, ...string) (string, error) {
		if out := <-gate; out != "" {
			return out, nil
		}
		return "", errors.New("network error")
	}
	changed := make(chan struct{}, 16)
	c := testCatalog(dir, &now, list)
	c.Changed = func() { changed <- struct{}{} }
	if l := c.Launch("agy", ""); !l.Loading || len(l.Models) != 0 {
		t.Fatalf("at once: %+v", l)
	}
	<-changed
	if l := c.Launch("agy", ""); !l.Loading || l.CurrentModel != "Gemini 4 Neon" || l.CurrentEffort != "xhigh" {
		t.Fatalf("before its list: %+v", l)
	}
	gate <- "gemini-4-neon-xhigh\tGemini 4 Neon (XHigh)\ngemini-4-neon-high\tGemini 4 Neon (High)\n"
	<-changed
	want := func(l AgentLaunch) {
		t.Helper()
		if l.Loading || len(l.Models) != 2 || l.CurrentModel != "gemini-4-neon-xhigh" || !l.CanPick() {
			t.Fatalf("%+v", l)
		}
	}
	want(c.Launch("agy", ""))
	settle(t, c)
	cache := filepath.Join(dir, "agent-models-cache.json")
	for range 1000 {
		if _, err := os.Stat(cache); err == nil {
			break
		}
		time.Sleep(time.Millisecond)
	}

	now = now.Add(piModelsTTL + time.Minute)
	c = testCatalog(dir, &now, list)
	want(c.readLaunch("agy", "", true))
	gate <- ""
	settle(t, c)
	want(c.readLaunch("agy", "", true))
	gate <- ""
	settle(t, c)
}
