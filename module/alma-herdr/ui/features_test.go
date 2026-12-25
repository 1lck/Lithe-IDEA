package ui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"alma-herdr/core"
	"alma-herdr/prompt"
	"alma-herdr/theme"
)

func TestArchiveRestoreAndDeleteWithConfirmation(t *testing.T) {
	app, sess := openTestSession(t, Options{Mode: theme.ModeLight})

	// Active session ("Relay backoff") shows Archive and Delete buttons.
	if err := sess.ClickLabel("Archive Relay backoff"); err != nil {
		t.Fatalf("click archive: %v", err)
	}
	if err := sess.Rest(); err != nil {
		t.Fatalf("Rest after archive: %v", err)
	}
	if app.ActiveSessionID() == "s-claude-relay" {
		t.Fatal("archived session should no longer be active")
	}
	if !sess.HasText("Archived") {
		t.Fatal("expected collapsible Archived section after archiving")
	}

	// Expand Archived section and restore it.
	if err := sess.ClickLabel("Archived section"); err != nil {
		t.Fatalf("expand Archived section: %v", err)
	}
	if err := sess.Rest(); err != nil {
		t.Fatalf("Rest after expand archived: %v", err)
	}
	if err := sess.ClickLabel("Restore Relay backoff"); err != nil {
		t.Fatalf("click restore: %v", err)
	}
	if err := sess.Rest(); err != nil {
		t.Fatalf("Rest after restore: %v", err)
	}
	if app.ActiveSessionID() != "s-claude-relay" {
		t.Fatalf("restored session should become active, got %q", app.ActiveSessionID())
	}

	// Delete requires two-step confirmation; Cancel keeps it, Remove hides it.
	if err := sess.ClickLabel("Delete Relay backoff"); err != nil {
		t.Fatalf("click delete: %v", err)
	}
	if err := sess.Rest(); err != nil {
		t.Fatalf("Rest after delete click: %v", err)
	}
	if !sess.HasText("Remove") || !sess.HasText("Cancel") {
		t.Fatalf("expected inline delete confirmation buttons; texts=%v", sess.Texts())
	}
	if err := sess.ClickLabel("Cancel delete"); err != nil {
		t.Fatalf("click cancel delete: %v", err)
	}
	if err := sess.Rest(); err != nil {
		t.Fatalf("Rest after cancel: %v", err)
	}
	if app.ActiveSessionID() != "s-claude-relay" {
		t.Fatal("cancelling delete should keep session")
	}

	if err := sess.ClickLabel("Delete Relay backoff"); err != nil {
		t.Fatalf("click delete again: %v", err)
	}
	if err := sess.Rest(); err != nil {
		t.Fatalf("Rest before confirm: %v", err)
	}
	if err := sess.ClickLabel("Confirm delete"); err != nil {
		t.Fatalf("click confirm delete: %v", err)
	}
	if err := sess.Rest(); err != nil {
		t.Fatalf("Rest after confirm delete: %v", err)
	}
	if _, ok := app.Backend().Session("s-claude-relay"); ok {
		t.Fatal("deleted session should not be returned by backend")
	}
}

type failingLaunchBackend struct {
	*DemoStore
	launchErr error
	attempts  int
}

func (b *failingLaunchBackend) CreateSession(_ context.Context, spec core.LaunchSpec) (core.Session, error) {
	b.attempts++
	if b.launchErr != nil {
		return core.Session{}, b.launchErr
	}
	return b.DemoStore.CreateSession(context.Background(), spec)
}

func TestMissingCLILaunchShowsFriendlyErrorWithRetryAndDismiss(t *testing.T) {
	backend := &failingLaunchBackend{
		DemoStore: NewDemoStore(),
		launchErr: errors.New(`cannot start "pi": No such file or directory (os error 2)`),
	}
	_, sess := openTestSession(t, Options{Backend: backend, Mode: theme.ModeLight})

	if err := sess.ClickLabel("+ New session"); err != nil {
		t.Fatalf("open launcher: %v", err)
	}
	if err := sess.ClickLabel("New pi session"); err != nil {
		t.Fatalf("click New pi session: %v", err)
	}
	if err := sess.Rest(); err != nil {
		t.Fatalf("Rest after failed launch: %v", err)
	}
	if !sess.HasText("pi CLI not found") {
		t.Fatalf("expected friendly missing-CLI title, texts=%v", sess.Texts())
	}
	if err := sess.ClickLabel("Retry launch"); err != nil {
		t.Fatalf("click retry: %v", err)
	}
	if backend.attempts != 2 {
		t.Fatalf("retry attempts = %d, want 2", backend.attempts)
	}
	if err := sess.ClickLabel("Dismiss launch error"); err != nil {
		t.Fatalf("click dismiss: %v", err)
	}
	if err := sess.Rest(); err != nil {
		t.Fatalf("Rest after dismiss: %v", err)
	}
	if sess.HasText("pi CLI not found") {
		t.Fatal("launch error banner should disappear after Dismiss")
	}
}

func TestCodexFooterWithSpacesInModelName(t *testing.T) {
	screen := "\n› fix the layout\n\n  GPT-6.3 Astra high · ~/Dev/OpenRes/Lithe-core-rust\n"
	model, effort := prompt.CodexFooter(screen)
	if model != "GPT-6.3 Astra" || effort != "high" {
		t.Fatalf("CodexFooter = (%q, %q), want (%q, %q)", model, effort, "GPT-6.3 Astra", "high")
	}
}

func TestComposerSlashAndMentionCompletion(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "ui"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ui", "chat_panel.go"), []byte("package ui\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".claude", "commands"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".claude", "commands", "release.md"), []byte("# release\n"), 0644); err != nil {
		t.Fatal(err)
	}

	store := NewDemoStore()
	for i := range store.sessions {
		store.sessions[i].Cwd = dir
	}
	app, sess := openTestSession(t, Options{Backend: store, Mode: theme.ModeLight, Workspace: dir})
	ps := app.pane(app.ActiveSessionID())

	// 1. Trigger '/' by typing in composer and pick a command.
	ps.draft = "/"
	if err := sess.Frame(); err != nil {
		t.Fatalf("Frame after typing slash: %v", err)
	}
	if !sess.HasText("/compact") || !sess.HasText("/clear") {
		t.Fatalf("expected /compact and /clear in slash completion popup; texts=%v", sess.Texts())
	}
	if err := sess.ClickLabel("Insert /compact"); err != nil {
		t.Fatalf("click Insert /compact: %v", err)
	}
	if err := sess.Rest(); err != nil {
		t.Fatalf("Rest after insert slash: %v", err)
	}
	if ps.draft != "/compact " {
		t.Fatalf("draft = %q, want %q", ps.draft, "/compact ")
	}

	// Custom project command is discovered when filtered.
	ps.draft = "/rel"
	if err := sess.Frame(); err != nil {
		t.Fatalf("Frame for custom command: %v", err)
	}
	if !sess.HasText("/release") {
		t.Fatalf("expected custom project command /release; texts=%v", sess.Texts())
	}

	// 2. Trigger '@' mention and pick workspace file.
	ps.draft = "check @chat_p"
	if err := sess.Frame(); err != nil {
		t.Fatalf("Frame for mention: %v", err)
	}
	if !sess.HasText("chat_panel.go") {
		t.Fatalf("expected workspace file chat_panel.go in @ popup; texts=%v", sess.Texts())
	}
	if err := sess.ClickLabel("Insert chat_panel.go"); err != nil {
		t.Fatalf("click Insert chat_panel.go: %v", err)
	}
	if err := sess.Rest(); err != nil {
		t.Fatalf("Rest after insert mention: %v", err)
	}
	if !strings.HasSuffix(ps.draft, "@ui/chat_panel.go ") {
		t.Fatalf("draft = %q, want suffix %q", ps.draft, "@ui/chat_panel.go ")
	}
}

func TestAlmaParityDiscoveryPluginsSkillsAndMentions(t *testing.T) {
	home := t.TempDir()
	proj := filepath.Join(t.TempDir(), "repo", "sub")
	if err := os.MkdirAll(proj, 0755); err != nil {
		t.Fatal(err)
	}

	// Claude plugin with commands, skills, and agents
	plugDir := filepath.Join(home, "plugs", "myplug")
	for _, p := range []string{
		filepath.Join(plugDir, ".claude-plugin"),
		filepath.Join(plugDir, "commands", "ops"),
		filepath.Join(plugDir, "skills", "deploy-helper"),
		filepath.Join(plugDir, "agents"),
		filepath.Join(home, ".claude", "plugins"),
		filepath.Join(filepath.Dir(proj), ".codex", "skills", "repo-skill"),
	} {
		if err := os.MkdirAll(p, 0755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(plugDir, ".claude-plugin", "plugin.json"), []byte(`{"name":"myplug"}`), 0644)
	_ = os.WriteFile(filepath.Join(plugDir, "commands", "ops", "ship.md"), []byte("---\ndescription: Ship release\nargument-hint: <[env]>\n---\nBody"), 0644)
	_ = os.WriteFile(filepath.Join(plugDir, "skills", "deploy-helper", "SKILL.md"), []byte("---\nname: deploy\ndescription: Deploy service\n---\n"), 0644)
	_ = os.WriteFile(filepath.Join(plugDir, "agents", "auditor.md"), []byte("---\nname: auditor\ndescription: Security auditor\n---\n"), 0644)
	_ = os.WriteFile(filepath.Join(home, ".claude", "plugins", "installed_plugins.json"),
		[]byte(`{"plugins":{"myplug@mkt":[{"installPath":"`+filepath.ToSlash(plugDir)+`"}]}}`), 0644)
	_ = os.WriteFile(filepath.Join(filepath.Dir(proj), ".codex", "skills", "repo-skill", "SKILL.md"),
		[]byte("---\nname: repo-skill\ndescription: Ancestor codex skill\n---\n"), 0644)

	env := discoveryEnv{home: home, cwd: proj}

	claudeCmds := discoverSlashCommands(core.AgentClaude, env)
	var foundCmd, foundSkill bool
	for _, c := range claudeCmds {
		if c.name == "myplug:ops:ship" && c.args == "<[env]>" && c.detail == "Ship release" {
			foundCmd = true
		}
		if c.name == "myplug:deploy" && c.detail == "Deploy service" {
			foundSkill = true
		}
	}
	if !foundCmd || !foundSkill {
		t.Fatalf("expected plugin command and skill, got %+v", claudeCmds)
	}

	claudeAgents := discoverClaudeAgents(env)
	var foundAgent, foundBuiltin bool
	for _, ag := range claudeAgents {
		if ag.name == "myplug:auditor" && ag.detail == "Security auditor" {
			foundAgent = true
		}
		if ag.name == "Explore" {
			foundBuiltin = true
		}
	}
	if !foundAgent || !foundBuiltin {
		t.Fatalf("expected plugin + builtin Claude agents, got %+v", claudeAgents)
	}

	codexSkills := discoverCodexSkills(env)
	var foundAncestor bool
	for _, s := range codexSkills {
		if s.name == "repo-skill" && s.detail == "Ancestor codex skill" {
			foundAncestor = true
		}
	}
	if !foundAncestor {
		t.Fatalf("expected ancestor Codex skill, got %+v", codexSkills)
	}
}

func TestModelCatalogParsersMatchAlma(t *testing.T) {
	codexJSON := `{"models":[
		{"slug":"gpt-5.4","display_name":"GPT-5.4","visibility":"list","default_reasoning_level":"high","supported_reasoning_levels":[{"effort":"low"},{"effort":"medium"},{"effort":"high"},{"effort":"xhigh"}]},
		{"slug":"hidden-model","display_name":"Hidden","visibility":"hide"}
	]}`
	codex := parseCodexModelsCache(codexJSON)
	if len(codex) != 1 || codex[0].ID != "gpt-5.4" || codex[0].Label != "GPT-5.4" || len(codex[0].Efforts) != 4 {
		t.Fatalf("codex parse = %+v", codex)
	}

	ompJSON := `{"models":[
		{"kind":"chat","selector":"route/deepseek-v4.1-flash","name":"DeepSeek V4.1 Flash","provider":"route","thinking":["low","medium","high"]},
		{"kind":"embedding","selector":"embed-1"}
	]}`
	omp := parseOmpModelsJSON(ompJSON)
	if len(omp) != 1 || omp[0].ID != "route/deepseek-v4.1-flash" || omp[0].Group != "route" || len(omp[0].Efforts) != 3 {
		t.Fatalf("omp parse = %+v", omp)
	}

	piOut := "provider model context thinking\nanthropic claude-sonnet-4-6 200k yes\nopenai gpt-4o 128k no\n"
	pi := parsePiListModels(piOut)
	if len(pi) != 2 || pi[0].ID != "anthropic/claude-sonnet-4-6" || pi[1].ID != "openai/gpt-4o" || !pi[1].HasEfforts || len(pi[1].Efforts) != 0 {
		t.Fatalf("pi parse = %+v", pi)
	}

	agyOut := "gemini-3-pro\tGemini 3 Pro\ngemini-3-flash\tGemini 3 Flash\n"
	agy := parseAgyModels(agyOut)
	if len(agy) != 2 || agy[0].ID != "gemini-3-pro" || agy[0].Label != "Gemini 3 Pro" {
		t.Fatalf("agy parse = %+v", agy)
	}
}
