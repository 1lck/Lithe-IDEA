//go:build vivahead && lithevisual

package settingswindow

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/headless"
)

// TestVisualAgentIdleMinutes captures the choice of when unused conversations close their agent
// process on Settings › AI › Agents, and its open list.
func TestVisualAgentIdleMinutes(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct {
		theme string
		lang  i18n.Language
	}{{"dark", i18n.Chinese}, {"light", i18n.English}} {
		t.Run(look.theme, func(t *testing.T) {
			w := newWindow(NewController(Options{
				Language: func() i18n.Language { return look.lang }, Text: func() *i18n.Messages { return i18n.For(look.lang) }, SystemLanguage: look.lang,
				Agents: &fakeAgentSessions{state: AgentSessionsState{Loaded: true}},
			}), Values{Language: look.lang.Code(), Theme: look.theme})
			w.sess.page = pageAgents
			w.sess.open[pageAI] = true
			cfg := w.config()
			cfg.Width, cfg.Height = 1040, 760
			session, err := headless.Open(cfg, nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(session.Close)
			d := &windowDriver{t: t, w: w, driver: session.Driver()}
			shot := func(scene string) {
				t.Helper()
				// The list fades in.
				if err := session.Advance(time.Second); err != nil {
					t.Fatal(err)
				}
				if err := session.Screenshot(filepath.Join(out, "agent-idle-"+scene+"-"+look.theme+".png")); err != nil {
					t.Fatal(err)
				}
			}
			label := i18n.Shared(look.lang, "desktop.agents.settings.idleLabel")
			d.until("the choice", func() bool { return d.has(label) })
			shot("card")
			d.click(label)
			d.until("the list", func() bool { return d.has(i18n.Shared(look.lang, "desktop.agents.settings.idleNever")) })
			shot("list")
		})
	}
}
