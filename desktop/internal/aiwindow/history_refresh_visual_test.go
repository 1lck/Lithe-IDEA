//go:build vivahead && lithevisual

package aiwindow

import (
	"os"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// Exercise the real refresh control, not just the model's shortcut path.
func TestHistoryRefreshThroughWindow(t *testing.T) {
	for _, language := range []i18n.Language{i18n.Chinese, i18n.English} {
		for _, theme := range []string{"light", "dark"} {
			t.Run(theme+"-"+language.Code(), func(t *testing.T) {
				w, session, _ := openUsageSession(t, language, theme == "dark")
				w.ctrl.current = w
				m := w.model
				calls := 0
				m.opts.SyncRecords = func() { calls++ }
				for _, page := range []Page{PageUsage, PageSessions} {
					m.show(page)
					settle(t, m)
					if err := session.Frame(); err != nil {
						t.Fatal(err)
					}
					if err := session.ClickLabel("button:" + i18n.Shared(language, "desktop.aiWindow.refresh")); err != nil {
						t.Fatal(err)
					}
					if !m.syncing || !m.busy() {
						t.Fatalf("page %v did not wait for the source sync", page)
					}
					if out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR"); out != "" {
						name := "usage"
						if page == PageSessions {
							name = "sessions"
						}
						shoot(t, session, out, "sync-"+name+"-"+theme+"-"+language.Code()+".png")
					}
					w.ctrl.RecordsSynced(true, false, nil)
					settle(t, m)
					if m.busy() {
						t.Fatalf("page %v remained busy", page)
					}
				}
				if calls != 2 {
					t.Fatalf("two clicks requested %d syncs", calls)
				}
			})
		}
	}
}
