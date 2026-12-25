//go:build darwin && vivahead

package ui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/headless"

	"alma-herdr/theme"
)

// TestCaptureHerdrScreenshots renders Retina (2x) full-window PNG snapshots of
// the Herdr Viva UI in Light, Dark, SoftDark, Expanded Diff, and Terminal views
// when HERDR_SCREENSHOT_DIR is set (run with `go test -tags vivahead -run TestCaptureHerdrScreenshots`).
func TestCaptureHerdrScreenshots(t *testing.T) {
	dir := os.Getenv("HERDR_SCREENSHOT_DIR")
	if dir == "" {
		t.Skip("set HERDR_SCREENSHOT_DIR to capture Retina PNG screenshots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}

	capture := func(name string, mode theme.Mode, setup func(*App, *headless.Session)) {
		t.Helper()
		app := New(Options{
			Mode:   mode,
			Width:  1240,
			Height: 780,
			Title:  "alma-herdr",
		})
		defer app.Close()

		sess, err := headless.Open(app.Config(), nil, headless.Options{Scale: 2})
		if err != nil {
			t.Fatalf("%s headless.Open: %v", name, err)
		}
		defer sess.Close()

		if setup != nil {
			setup(app, sess)
			if err := sess.Frame(); err != nil {
				t.Fatalf("%s Frame: %v", name, err)
			}
		}
		if err := sess.Rest(); err != nil {
			t.Fatalf("%s Rest: %v", name, err)
		}
		out := filepath.Join(dir, name)
		if err := sess.Screenshot(out); err != nil {
			t.Fatalf("%s Screenshot: %v", name, err)
		}
		t.Logf("captured %s", out)
	}

	// 1. Light hero view (Claude Relay backoff with PromptBanner & 5-agent sidebar)
	capture("alma-herdr-light.png", theme.ModeLight, nil)

	// 2. Dark hero view
	capture("alma-herdr-dark.png", theme.ModeDark, nil)

	// 3. SoftDark showing Codex Working Capsule + expanded frameless StepsGroup + Morandi red/green Diff
	capture("alma-herdr-diff-softdark.png", theme.ModeSoftDark, func(app *App, sess *headless.Session) {
		app.SelectSession("s-codex-settings")
		app.ExpandStepGroup("s-codex-settings", "cx-t1", true)
		app.ExpandToolCall("s-codex-settings", "tc-cx-patch", true)
		_ = sess.Frame()
		app.pane("s-codex-settings").scrollToEnd = false
		app.pane("s-codex-settings").scroller.Offset = 0
	})

	// 4. Codex Working Capsule + Terminal fallback view in Dark mode
	capture("alma-herdr-terminal-dark.png", theme.ModeDark, func(app *App, _ *headless.Session) {
		app.SelectSession("s-codex-settings")
		app.SetViewMode(ViewTerminal)
	})
}
