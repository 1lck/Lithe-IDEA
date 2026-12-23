//go:build vivahead && lithevisual

package workbench

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// TestVisualGitRebasePlanPreview captures the Rebase from Here dialog in a valid squash state
// and an invalid leading-fixup state across dark/light themes and zh-Hans/en languages.
func TestVisualGitRebasePlanPreview(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	const (
		baseHash = "0000000000000000000000000000000000000000"
		hashA    = "1111111111111111111111111111111111111111"
		hashB    = "2222222222222222222222222222222222222222"
		hashC    = "3333333333333333333333333333333333333333"
	)
	looks := []visualDialogLook{
		{theme: "dark", language: "zh-Hans"},
		{theme: "light", language: "en"},
		{theme: "dark", language: "en"},
		{theme: "light", language: "zh-Hans"},
	}
	for _, look := range looks {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			kernel := &stubRebaseKernel{
				testKernel: &testKernel{Client: core.NewClient()},
				previewFn: func(context.Context, string, string) (core.RebasePreview, error) {
					return core.RebasePreview{
						Allowed: true,
						Commits: []core.RebaseCommit{
							{Hash: hashA, Message: "Add rebase plan preview binding\n"},
							{Hash: hashB, Message: "Wire derived messages into dialog\n"},
							{Hash: hashC, Message: "Add visual regression coverage\n"},
						},
					}, nil
				},
			}
			h, session := newVisualDialogHarness(t, kernel, look)
			h.open(t.TempDir())
			p := h.app.project

			h.app.post(func(a *App) { a.beginRebaseFromHere(p, p.root, baseHash, "base") })
			h.await("rebase preview loaded", func() bool { return p.rebase.open && !p.rebase.previewBusy && p.rebase.planReady })
			h.app.post(func(a *App) { a.setRebaseAction(p, hashB, "squash") })
			h.redraw()
			h.settle()
			if err := session.Screenshot(filepath.Join(out, "rebase-plan-valid-"+look.theme+"-"+look.language+".png")); err != nil {
				t.Fatal(err)
			}

			h.app.post(func(a *App) { a.setRebaseAction(p, hashA, "fixup") })
			h.redraw()
			h.settle()
			if err := session.Screenshot(filepath.Join(out, "rebase-plan-invalid-"+look.theme+"-"+look.language+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
