//go:build vivahead && lithevisual

package aiwindow

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/headless"
)

// TestVisualAIWindowSessionsNarrow renders the Sessions page at the narrowest the window opens at,
// where the rows give up their tokens. Opt in like TestVisualAIWindow.
func TestVisualAIWindowSessionsNarrow(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture the AI management window")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	scenarios := map[string]func(m *Model){
		"sessions-detail": func(m *Model) { m.toggleDetail(m.sessions.folderSessions(testHome + "/work/atlas")[0]) },
		"sessions-subagents": func(m *Model) {
			source := m.opts.Source.(*fakeSource)
			source.mu.Lock()
			source.withSubagents = true
			source.mu.Unlock()
			m.toggleSubagents(m.sessions.folderSessions(testHome + "/work/atlas")[0])
		},
		"sessions-search": func(m *Model) {
			withSearchHits(m)
			m.showAgent(alphaKey)
			m.wait()
			searchFor(m, "search index")
		},
	}
	for _, language := range []i18n.Language{i18n.Chinese, i18n.English} {
		for _, theme := range []string{"dark", "light"} {
			width := windowMinWidth
			for id, setUp := range scenarios {
				t.Run(fmt.Sprintf("%s-%d-%s-%s", id, width, theme, language.Code()), func(t *testing.T) {
					w, _ := openScenario(t, language, theme == "dark", PageSessions)
					session, err := headless.Open(w.config(), nil, headless.Options{})
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(session.Close)
					settle(t, w.model)
					setUp(w.model)
					settle(t, w.model)
					if err := session.Resize(width, windowHeight); err != nil {
						t.Fatal(err)
					}
					// A container query answers from the width the layout gave the list, so the first frame
					// after the resize lays it out and the next one lays the rows out by it.
					for i := 0; i < 3; i++ {
						if err := session.Frame(); err != nil {
							t.Fatal(err)
						}
					}
					if err := session.Rest(); err != nil {
						t.Fatal(err)
					}
					name := fmt.Sprintf("ai-window-%s-w%d-%s-%s.png", id, width, theme, language.Code())
					if err := session.Screenshot(filepath.Join(out, name)); err != nil {
						t.Fatal(err)
					}
				})
			}
		}
	}
}
