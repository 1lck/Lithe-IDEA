//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

// TestVisualDebugVariables captures the Variables section against the fixture
// adapter in both themes and languages: a lazy row shows the value its
// reference returned, an element Core can assign offers Set Value and Set
// Value as Expression, a refused Set Value offers the expression with the text
// kept, and an empty expression shows its hint.
func TestVisualDebugVariables(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{{"light", "zh-Hans"}, {"dark", "en"}, {"dark", "zh-Hans"}, {"light", "en"}} {
		for _, scene := range []struct {
			id   string
			ref  int64
			show func(t *testing.T, h *harness, p *project, scope *debugVarNode)
		}{
			{"lazy-value", 330, func(t *testing.T, h *harness, p *project, scope *debugVarNode) {
				expandDebugChildren(t, h, p, findDebugVariable(scope.container.nodes, "pair"))
			}},
			{"set-value-menu", 320, func(t *testing.T, h *harness, p *project, scope *debugVarNode) {
				h.redraw()
				h.settle()
				h.rightClickNamed(debugVariableLabel(scope.container.nodes[0]))
				h.popupHit(h.shared("native.setValue"))
				h.popupHit(h.shared("native.setValueAsExpression"))
			}},
			{"narrow-refused", 0, func(t *testing.T, h *harness, p *project, _ *debugVarNode) {
				showNarrowRefusedWrite(t, h, p)
			}},
			{"set-value-refused", 320, func(t *testing.T, h *harness, p *project, scope *debugVarNode) {
				v := &p.debug.vars
				row := scope.container.nodes[0]
				h.redraw()
				h.settle()
				h.rightClickNamed(debugVariableLabel(row))
				h.click(center(h.popupHit(h.shared("native.setValue"))))
				h.settle()
				if err := h.driver.Type("new Box(3)"); err != nil {
					t.Fatal(err)
				}
				if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
					t.Fatal(err)
				}
				awaitStateWithin(t, h, 10*time.Second, "the refused write", func() bool { return v.edit.failure != "" && !row.writing })
				h.pageHit(h.shared("native.setValueAsExpression"))
			}},
			{"empty-expression", 320, func(t *testing.T, h *harness, p *project, scope *debugVarNode) {
				v := &p.debug.vars
				row := scope.container.nodes[0]
				h.redraw()
				h.settle()
				h.rightClickNamed(debugVariableLabel(row))
				h.click(center(h.popupHit(h.shared("native.setValueAsExpression"))))
				h.settle()
				for _, key := range []gfx.Key{gfx.KeyBackspace, gfx.KeyEnter} {
					if err := h.driver.Key(key, 0); err != nil {
						t.Fatal(err)
					}
				}
				h.settle()
				if v.edit.node != row || v.edit.failure != h.shared("native.enterAValue") || row.writing {
					t.Fatalf("no hint for the empty expression: %q", v.edit.failure)
				}
			}},
		} {
			t.Run(scene.id+"-"+look.theme+"-"+look.language, func(t *testing.T) {
				opt := debugFixtureOptions(t, debugFixtureManifest)
				opt.Languages = []string{look.language}
				if err := opt.Store.Save(settingsFile, settings{Theme: themeChoice(look.theme), Language: look.language, DisableAutoSave: true}); err != nil {
					t.Fatal(err)
				}
				var session *headless.Session
				h := newHarnessWithDriver(t, opt, func(config app.Config) (*app.Driver, func(), error) {
					config.Width, config.Height = 1200, 900
					var err error
					session, err = headless.Open(config, nil, headless.Options{})
					if err != nil {
						return nil, nil, err
					}
					return session.Driver(), session.Close, nil
				})
				root := t.TempDir()
				for name, text := range map[string]string{"debug.marker": "debug\n", "tests/debug_source.go": "package tests\n\nfunc main() {}\n"} {
					if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				p := openDebugPanel(t, h, root)
				h.clickNamed(h.app.text.Debug.Start)
				awaitStateWithin(t, h, 30*time.Second, "the paused debuggee", func() bool {
					return p.debug.state == "paused" && len(p.debug.vars.scopes) == 2 && p.debug.vars.scopes[0].container != nil
				})
				defer releaseLaunchedDebug(h, p)
				scope := &debugVarNode{name: "Locals", scope: true, ref: scene.ref}
				if scene.ref > 0 {
					p.debug.vars.scopes = []*debugVarNode{scope}
					expandDebugChildren(t, h, p, scope)
				}
				scene.show(t, h, p, scope)
				if err := h.driver.Move(440, 440); err != nil {
					t.Fatal(err)
				}
				h.redraw()
				h.settle()
				if err := session.Screenshot(filepath.Join(out, "debug-"+scene.id+"-"+look.theme+"-"+look.language+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
