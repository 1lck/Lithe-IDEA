//go:build vivahead && lithevisual

package agentchat

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentstest"
)

// TestVisualAgentRest captures a conversation while its CLI runs, while the CLI is closed, which
// looks the same to the pixel, and while a message waits for the CLI to come back.
func TestVisualAgentRest(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en"}} {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			fake := &agentstest.Core{}
			h, session := newVisualHarness(t, windowOptions{core: fake, language: look.language, light: look.theme == "light"})
			h.open(t.TempDir())
			conversation := answeredConversation()
			v := &h.app.agentsView
			v.catalog, v.configured = []agents.CatalogAgent{conversation.agent}, true
			v.conversations = []*Conversation{conversation}
			h.window.setToolOpen(!h.window.toolOpen)
			h.settleChain()
			h.settle()
			f := restFixtureOn(h, fake, conversation)
			shot := func(scene string) []byte {
				t.Helper()
				h.redraw()
				h.settle()
				path := filepath.Join(out, "agent-rest-"+scene+"-"+look.theme+"-"+look.language+".png")
				if err := session.Screenshot(path); err != nil {
					t.Fatal(err)
				}
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				return data
			}
			h.clickNamed(i18n.Shared(h.window.lang, "desktop.agents.promptLabel"))
			running := shot("running")
			f.rest()
			if !bytes.Equal(running, shot("resting")) {
				t.Error("the resting conversation looks different from the running one")
			}
			conversation.prompt = "Go on with the next step"
			h.redraw()
			h.app.sendPrompt(h.app.project(), conversation, SurfaceShortcut)
			f.awake()
			shot("sending")
		})
	}
}
