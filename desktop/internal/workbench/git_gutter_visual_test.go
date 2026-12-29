//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

func TestVisualGitGutterPeek(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"light", "dark"} {
		for _, language := range []string{"zh-Hans", "en-US"} {
			t.Run(theme+"-"+language, func(t *testing.T) {
				visualGitGutterPeek(t, out, theme, language)
			})
		}
	}
}

func visualGitGutterPeek(t *testing.T, out, theme, language string) {
	t.Helper()
	const source = `package desktop

import (
	_ "embed"
	"strings"
)

//go:embed viva.toml
var vivaManifest string

// Version returns the version declared by the [app] table in viva.toml.
func Version() string {
	inApp := false
	for line := range strings.SplitSeq(vivaManifest, "\n") {
		line = strings.TrimSpace(line)
		if line == "[app]" {
			inApp = true
			continue
		}
		if strings.HasPrefix(line, "[") {
			inApp = false
			continue
		}
	}
	return ""
}
`
	prefs := store.At(t.TempDir())
	if err := prefs.Save(settingsFile, settings{Theme: themeChoice(theme), Language: language, DisableAutoSave: true}); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "GutterPeekSample")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "version.go")
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}

	var session *headless.Session
	h := newHarnessWithDriver(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{language}}, func(config app.Config) (*app.Driver, func(), error) {
		config.Width, config.Height = 1000, 640
		var err error
		session, err = headless.Open(config, nil, headless.Options{})
		if err != nil {
			return nil, nil, err
		}
		return session.Driver(), session.Close, nil
	})
	h.open(root)
	p := h.app.project
	h.app.openFile(p, path)
	h.settleChain()
	d := p.docs.byPath(path)
	if d == nil {
		t.Fatal("expected version.go to open")
	}
	h.app.focusDocument(d.id)

	hunks := []gitHunk{
		{
			kind: editorview.GutterModified,
			change: core.GutterChange{
				OriginalStart: 14,
				OriginalEnd:   15,
				ModifiedStart: 14,
				ModifiedEnd:   15,
				OriginalLines: []string{"\tfor _, line := range strings.Split(vivaManifest, \"\\n\") {"},
				ModifiedLines: []string{"\tfor line := range strings.SplitSeq(vivaManifest, \"\\n\") {"},
			},
		},
		{
			kind: editorview.GutterAdded,
			change: core.GutterChange{
				OriginalStart: 24,
				OriginalEnd:   24,
				ModifiedStart: 24,
				ModifiedEnd:   25,
				ModifiedLines: []string{"\treturn \"\""},
			},
		},
	}
	d.gutter.hunks = hunks
	d.view.SetGutterDecorations([]editorview.GutterDecoration{hunks[0].decoration(), hunks[1].decoration()})
	h.redraw()

	lineTop := d.view.LineTop(13)
	h.click(gfx.Point{X: d.lastArea.X + 3, Y: lineTop + d.view.LineHeight()/2})
	h.settle()

	if err := session.Screenshot(filepath.Join(out, "git-gutter-peek-"+theme+"-"+language+".png")); err != nil {
		t.Fatal(err)
	}
}
