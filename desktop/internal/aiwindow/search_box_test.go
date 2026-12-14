package aiwindow

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// The search boxes of the pages are one control: each names its field for assistive technology,
// shows the button that clears it only while there is text, and the button empties the page's own
// text. The Sessions page clears through its own action, which also drops what the search found.
func TestSearchBoxClearsEachPagesOwnText(t *testing.T) {
	clear := i18n.Shared(i18n.English, "desktop.aiWindow.sessions.clearSearch")
	for _, test := range []struct {
		name  string
		page  Page
		label string
		text  func(m *Model) *string
	}{
		{"sessions", PageSessions, "desktop.aiWindow.sessions.search", func(m *Model) *string { return &m.sessions.query }},
		{"usage", PageUsage, "desktop.aiWindow.usage.searchPlaceholder", func(m *Model) *string { return &m.usage.searchText }},
		{"providers", PageProviders, "desktop.aiWindow.globalProviders.search", func(m *Model) *string { return &m.globalProviders.query }},
	} {
		t.Run(test.name, func(t *testing.T) {
			w, driver, _ := paintedWindow(t, test.page)
			settle(t, w.model)
			paint(t, driver)
			label := i18n.Shared(i18n.English, test.label)
			if !hasHit(driver, label) {
				t.Fatalf("the page has no field named %q", label)
			}
			if hasHit(driver, clear) {
				t.Fatal("an empty box shows the button that clears it")
			}
			text := test.text(w.model)
			*text = "words"
			paint(t, driver)
			if !hasHit(driver, clear) {
				t.Fatal("a box with text has no button that clears it")
			}
			clickNamed(t, driver, clear)
			settle(t, w.model)
			paint(t, driver)
			if *text != "" || hasHit(driver, clear) {
				t.Fatalf("the button left %q in the box", *text)
			}
			if test.page == PageSessions && (w.model.sessions.typed != "" || w.model.sessions.searched != "") {
				t.Fatalf("the Sessions page still searches %q", w.model.sessions.searched)
			}
		})
	}
}
