//go:build vivahead && lithevisual

package workbench

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// TestVisualPluginCommitActions captures the plugins' buttons beside the commit message: idle with
// one that needs staged changes, running, the menu of the rest, and the question before a message
// is replaced. The plugin is synthetic.
func TestVisualPluginCommitActions(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, variant := range []struct {
		theme, language, message string
		titles                   [5]string
	}{
		{"light", "zh-Hans", "fix(ui): 保持光标位置", [5]string{"补全范围", "概括改动", "从工单开始", "检查规范", "添加联合作者"}},
		{"dark", "en-US", "fix(ui): keep the caret", [5]string{"Fill in the scope", "Summarize the changes", "Start from the ticket", "Check the convention", "Add a co-author"}},
	} {
		t.Run(variant.theme+"-"+variant.language, func(t *testing.T) {
			kernel := newWorkbenchPluginViewKernel()
			started := make(chan recordedViewCall, 1)
			kernel.handler = func(call recordedViewCall, events chan core.BackendEvent) {
				if call.function == "commit.summary" {
					started <- call
					return
				}
				answer, _ := json.Marshal(map[string]string{"message": variant.message})
				kernel.complete(events, call.operation, answer)
			}
			options := commitActionOptions(t, kernel, variant.theme, variant.language,
				commitActionFixture{suffix: "scope", title: variant.titles[0], icon: "search"},
				commitActionFixture{suffix: "summary", title: variant.titles[1], icon: "refresh", needsStagedChanges: true},
				commitActionFixture{suffix: "ticket", title: variant.titles[2]},
				commitActionFixture{suffix: "check", title: variant.titles[3], needsStagedChanges: true},
				commitActionFixture{suffix: "author", title: variant.titles[4]})
			var session *headless.Session
			h := newHarnessWithDriver(t, options, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1100, 720
				var err error
				session, err = headless.Open(config, nil, headless.Options{})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			screenshot := func(scene string) {
				t.Helper()
				if err := session.Screenshot(filepath.Join(out, "commit-actions-"+scene+"-"+variant.theme+"-"+variant.language+".png")); err != nil {
					t.Fatal(err)
				}
			}
			p := openCommitActions(t, h, newTestRepository(t))
			screenshot("nothing-staged")
			h.stageAll(p)
			more := h.pageHit(i18n.Shared(h.app.language(), "desktop.commitAction.more"))
			h.click(center(more.Bounds))
			screenshot("menu")
			h.click(center(more.Bounds))
			h.sendClick(center(h.pageHit(variant.titles[1]).Bounds))
			awaitCommitActionCall(t, h, started)
			screenshot("running")
			p.commit.action.stop()
			h.settleChain()
			p.commit.setMessage("wip")
			h.clickNamed(variant.titles[0])
			screenshot("replace")
		})
	}
}
