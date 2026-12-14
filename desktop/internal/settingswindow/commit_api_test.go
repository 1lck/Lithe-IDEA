package settingswindow

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/ai"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
)

func TestCommitAPIDraftAndRemoval(t *testing.T) {
	var stored ai.CommitAPI
	saves := 0
	w := newWindow(NewController(Options{
		CommitAPI: func() ai.CommitAPI { return stored },
		SaveCommitAPI: func(previous, next ai.CommitAPI, key string, done func(error)) {
			saves++
			if previous != stored || (next.Endpoint != "" && key != "test-only") {
				t.Error("unexpected draft or key")
			}
			stored = next
			done(nil)
		},
	}), Values{})
	w.sess.page = pageAIGeneration
	d := openWindow(t, w, func(c *app.Config) { c.Height = 1100 })
	label := func(name string) string { return i18n.Shared(i18n.English, "desktop.commitAPI."+name) }
	for _, field := range []struct{ name, value string }{{"endpoint", "https://example.test/v1"}, {"model", "my-model"}, {"key", "test-only"}} {
		d.click(label(field.name))
		d.typeText(field.value)
	}
	if saves != 0 || d.text("test-only") {
		t.Fatal("editing saved settings or exposed the key")
	}
	d.click(label("use"))
	repaint(d)
	if saves != 1 || stored != (ai.CommitAPI{Endpoint: "https://example.test/v1", Model: "my-model", Protocol: "chatCompletions"}) || w.generation.api.key.Text() != "" {
		t.Fatal("apply did not save the profile and clear the secret field")
	}
	d.click(label("remove"))
	repaint(d)
	if saves != 2 || stored != (ai.CommitAPI{}) || d.has(label("remove")) {
		t.Fatal("removing API did not restore CLI selection")
	}
}
