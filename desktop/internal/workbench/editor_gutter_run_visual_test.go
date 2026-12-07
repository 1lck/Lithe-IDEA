//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

func TestVisualEditorGutterRunIcons(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			visualEditorGutterRunIcons(t, out, theme)
		})
	}
}

func visualEditorGutterRunIcons(t *testing.T, out, theme string) {
	t.Helper()
	const source = `package desktop

import (
	"os"
	"testing"
)

func TestVersionMatchesMakefileVersion(t *testing.T) {
	version := Version()
	if version == "" {
		t.Fatal("empty version")
	}
}

func TestPendingCase(t *testing.T) {
	_ = os.Getenv("HOME")
}

func TestFailingCase(t *testing.T) {
	t.Fatal("mismatch")
}

func TestSkippedCase(t *testing.T) {
	t.Skip("not enabled")
}
`
	prefs := store.At(t.TempDir())
	if err := prefs.Save(settingsFile, settings{Theme: themeChoice(theme), Language: "zh-Hans", DisableAutoSave: true}); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "GutterRunSample")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	filePath := filepath.Join(root, "version_test.go")
	if err := os.WriteFile(filePath, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}

	var session *headless.Session
	h := newHarnessWithDriver(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{"zh-Hans"}}, func(config app.Config) (*app.Driver, func(), error) {
		config.Width, config.Height = 960, 560
		var err error
		session, err = headless.Open(config, nil, headless.Options{})
		if err != nil {
			return nil, nil, err
		}
		return session.Driver(), session.Close, nil
	})
	h.open(root)
	p := h.app.project
	h.app.openFile(p, filePath)
	h.settle()
	d := documentNamed(p, "version_test.go")
	if d == nil {
		t.Fatal("version_test.go did not open")
	}

	h.app.post(func(a *App) {
		d.view.SetFoldRanges([]editorview.FoldRange{
			{StartLine: 2, EndLine: 5},
			{StartLine: 7, EndLine: 12},
			{StartLine: 14, EndLine: 16},
			{StartLine: 18, EndLine: 20},
			{StartLine: 22, EndLine: 24},
		})
		a.clearEditorActions(d)
		snapshot := editorActionSnapshot{documentID: d.id, version: d.view.Revision(), collection: d.actionCollection}
		actions := []pluginservice.EditorAction{
			{
				ID:    "run-pkg",
				Title: "运行 'desktop' 中的全部测试",
				Icon:  "run-all",
				Range: pluginservice.EditorActionRange{StartLine: 1, StartColumn: 1, EndLine: 1, EndColumn: 15},
			},
			{
				ID:    "test-passed",
				Title: "运行 'TestVersionMatchesMakefileVersion'",
				Icon:  "test-passed",
				Range: pluginservice.EditorActionRange{StartLine: 8, StartColumn: 1, EndLine: 8, EndColumn: 38},
				Alternatives: []pluginservice.EditorActionChoice{
					{ID: "debug-passed", Title: "调试 'TestVersionMatchesMakefileVersion'", Icon: "debug"},
				},
			},
			{
				ID:    "test-unrun",
				Title: "运行 'TestPendingCase'",
				Icon:  "test",
				Range: pluginservice.EditorActionRange{StartLine: 15, StartColumn: 1, EndLine: 15, EndColumn: 20},
			},
			{
				ID:    "test-failed",
				Title: "运行 'TestFailingCase'",
				Icon:  "test-failed",
				Range: pluginservice.EditorActionRange{StartLine: 19, StartColumn: 1, EndLine: 19, EndColumn: 20},
			},
			{
				ID:    "test-skipped",
				Title: "运行 'TestSkippedCase'",
				Icon:  "test-skipped",
				Range: pluginservice.EditorActionRange{StartLine: 23, StartColumn: 1, EndLine: 23, EndColumn: 20},
			},
		}
		a.presentEditorActions(p, snapshot, actions, nil, nil)
	})
	h.settle()

	// Hover over line 15 (TestPendingCase) to verify the subtle hover pill & spacing.
	hoverCell := findGutterIconCell(t, d, 14, 0)
	if err := h.driver.Move(hoverCell.X+6, hoverCell.Y+hoverCell.Height/2); err != nil {
		t.Fatal(err)
	}
	h.settle()

	if err := session.Screenshot(filepath.Join(out, "gutter-run-"+theme+".png")); err != nil {
		t.Fatal(err)
	}

	// Open the popup menu on line 8 (TestVersionMatchesMakefileVersion) to inspect colored menu icons.
	cell := findGutterIconCell(t, d, 7, 0)
	h.click(gfx.Point{X: cell.X + 6, Y: cell.Y + cell.Height/2})
	h.settle()
	if !d.actionPanel.menuOpen {
		t.Fatal("gutter action menu did not open")
	}
	if err := session.Screenshot(filepath.Join(out, "gutter-run-menu-"+theme+".png")); err != nil {
		t.Fatal(err)
	}
}
