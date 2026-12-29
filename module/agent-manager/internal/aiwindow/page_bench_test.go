package aiwindow

import (
	"fmt"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/app"
)

// BenchmarkAIWindowPagePaint measures a full frame of each page of the AI window, over 1,000
// recorded sessions of one folder with a request each.
func BenchmarkAIWindowPagePaint(b *testing.B) {
	for _, page := range []struct {
		name string
		page Page
	}{
		{"sessions", PageSessions}, {"library", PageLibrary}, {"usage", PageUsage}, {"agents", PageAgents}, {"providers", PageProviders},
	} {
		b.Run(page.name, func(b *testing.B) {
			source := newFakeSource()
			session, call := source.sessions[0], source.calls[0]
			source.sessions, source.calls = make([]agents.RecordedSession, 1000), make([]agents.CallRow, 1000)
			for i := range source.sessions {
				session.SessionID, session.Title = fmt.Sprintf("bench-%04d", i), fmt.Sprintf("Recorded session %04d", i)
				call.Call.SessionID, call.Call.Key = session.SessionID, session.SessionID+"-a"
				source.sessions[i], source.calls[i] = session, call
			}
			w, log := openScenarioOver(b, source, i18n.English, false, page.page)
			driver, err := app.NewDriver(w.config(), nil)
			if err != nil {
				b.Fatal(err)
			}
			b.Cleanup(driver.Close)
			settle(b, w.model)
			if err := driver.Paint(); err != nil {
				b.Fatal(err)
			}
			if texts := len(driver.Snapshot().Texts); texts < 10 || len(log.failures) != 0 {
				b.Fatalf("the page shows %d texts after failures %v", texts, log.failures)
			}
			b.ReportAllocs()
			for b.Loop() {
				if err := driver.Paint(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
