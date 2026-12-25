package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/headless"

	"alma-herdr/core"
	"alma-herdr/runtime"
	"alma-herdr/theme"
	"alma-herdr/transcript"
	"alma-herdr/ui"
)

func TestBuildAppDemoHeadless(t *testing.T) {
	ctx := context.Background()
	herdrApp, closeAll, err := buildApp(ctx, launchOptions{
		Demo:   true,
		Mode:   theme.ModeLight,
		Width:  1240,
		Height: 780,
	})
	if err != nil {
		t.Fatalf("buildApp(demo): %v", err)
	}
	defer func() {
		if err := closeAll(); err != nil {
			t.Errorf("closeAll(demo): %v", err)
		}
	}()

	if _, ok := herdrApp.Backend().(*ui.DemoStore); !ok {
		t.Fatalf("expected *ui.DemoStore backend, got %T", herdrApp.Backend())
	}

	seen := map[core.AgentKind]bool{}
	for _, s := range herdrApp.Backend().Sessions() {
		seen[s.Agent] = true
	}
	for _, ag := range core.AllAgents() {
		if !seen[ag] {
			t.Errorf("demo backend missing agent %q", ag)
		}
	}

	session, err := headless.Open(herdrApp.Config(), nil, headless.Options{ReferenceText: true})
	if err != nil {
		t.Fatalf("headless.Open(demo): %v", err)
	}
	defer session.Close()

	if !session.HasText("Chat") || !session.HasText("Terminal") {
		t.Fatalf("expected Chat|Terminal toggle in demo UI; texts=%v", session.Texts())
	}
	if !session.HasText("Needs you") {
		t.Fatalf("expected Needs you attention section in demo UI; texts=%v", session.Texts())
	}
}

func TestBuildAppLiveHeadless(t *testing.T) {
	home := t.TempDir()
	projectDir := filepath.Join(home, "work", "herdr-live-demo")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatalf("mkdir projectDir: %v", err)
	}
	claudeDir := filepath.Join(home, ".claude", "projects", transcript.ClaudeProjectDir(projectDir))
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatalf("mkdir claudeDir: %v", err)
	}
	jsonl := `{"type":"user","uuid":"u1","timestamp":"2026-12-25T10:00:00Z","cwd":"` + projectDir + `","message":{"role":"user","content":"Check build status"}}` + "\n" +
		`{"type":"assistant","uuid":"a1","timestamp":"2026-12-25T10:00:03Z","message":{"role":"assistant","model":"claude-sonnet-4-5","content":[{"type":"text","text":"All packages build cleanly."}]}}` + "\n"
	if err := os.WriteFile(filepath.Join(claudeDir, "live-sess-1.jsonl"), []byte(jsonl), 0o644); err != nil {
		t.Fatalf("write synthetic claude transcript: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	herdrApp, closeAll, err := buildApp(ctx, launchOptions{
		Mode:         theme.ModeDark,
		HomeDir:      home,
		Cwd:          projectDir,
		PollInterval: 50 * time.Millisecond,
		Width:        1240,
		Height:       780,
	})
	if err != nil {
		t.Fatalf("buildApp(live): %v", err)
	}
	defer func() {
		if err := closeAll(); err != nil {
			t.Errorf("closeAll(live): %v", err)
		}
	}()

	if _, ok := herdrApp.Backend().(*runtime.LiveBackend); !ok {
		t.Fatalf("expected *runtime.LiveBackend backend, got %T", herdrApp.Backend())
	}
	sessions := herdrApp.Backend().Sessions()
	if len(sessions) != 1 || sessions[0].Agent != core.AgentClaude {
		t.Fatalf("expected 1 discovered claude session, got %+v", sessions)
	}

	session, err := headless.Open(herdrApp.Config(), nil, headless.Options{ReferenceText: true})
	if err != nil {
		t.Fatalf("headless.Open(live): %v", err)
	}
	defer session.Close()

	if !session.HasText("All packages build cleanly.") {
		t.Fatalf("expected discovered live reply in headless UI; texts=%v", session.Texts())
	}
}
