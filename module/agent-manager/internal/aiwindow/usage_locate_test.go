package aiwindow

import (
	"reflect"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// callOf is the request of the Requests tab's page in session id: the first of a session that has
// several, which shares its turn's prompt.
func callOf(t *testing.T, m *Model, id string) agents.CallRow {
	t.Helper()
	for _, row := range m.usage.requests.list.Calls {
		if row.Call.SessionID == id {
			return row
		}
	}
	t.Fatalf("no request of session %s on the page", id)
	return agents.CallRow{}
}

// The table of requests asks Core for the start of each request's prompt and shows it in its own
// column, and the details of a request show it too. A request opens in its session from its details:
// at the prompt of its turn when the plugin reports where it is, at the request's own lines when it
// does not, with the file's reading as Core's cache last read it.
func TestARequestShowsItsPromptAndOpensInItsSession(t *testing.T) {
	w, driver, log := paintedWindow(t, PageUsage)
	m := w.model
	source := m.opts.Source.(*fakeSource)
	m.showUsageTab(usageRequests)
	settle(t, m)
	paint(t, driver)
	paint(t, driver)
	if query := source.callsQueries[len(source.callsQueries)-1]; !query.Previews {
		t.Fatalf("the table's page did not ask for previews: %+v", query)
	}
	if !paints(driver, "PROMPT") || !paints(driver, "Speed up the search index") {
		t.Fatal("the table does not show the prompts")
	}

	row := callOf(t, m, "a-1")
	m.usage.requests.detail = &row
	paint(t, driver)
	if !paints(driver, "Speed up the search index") {
		t.Fatal("the details do not show the prompt")
	}
	clickLabeled(t, driver, i18n.Shared(i18n.English, "desktop.aiWindow.usage.viewCall"))
	paint(t, driver)
	if len(log.views) != 1 {
		t.Fatalf("views = %+v", log.views)
	}
	view := log.views[0]
	want := agents.SearchHit{
		Agent: alphaKey, Path: row.Path, SessionID: "a-1", AtMs: row.Call.StartedAtMs, Range: *row.Call.PromptRange,
		PluginID: row.PluginID, AgentID: row.AgentID, ReadBytes: row.ReadBytes, Generation: row.Generation,
	}
	if view.Hit == nil || !reflect.DeepEqual(*view.Hit, want) || view.Session.Cwd != row.Cwd || view.Session.SessionID != "a-1" || view.Session.PluginID != row.PluginID {
		t.Fatalf("view = %+v, hit %+v\nwant hit %+v", view, view.Hit, want)
	}
	if !slices.Contains(log.actions, "aiWindow.usage.viewCall") {
		t.Fatalf("actions = %v", log.actions)
	}

	// The plugin reports no prompt for this session: it opens at the request.
	m.sessionRequests(sessionOf(t, "a-4"))
	settle(t, m)
	quiet := callOf(t, m, "a-4")
	if quiet.Call.PromptRange != nil || quiet.PromptPreview != "" {
		t.Fatalf("the fixture's a-4 has a prompt: %+v", quiet)
	}
	m.viewCall(quiet)
	if hit := log.views[len(log.views)-1].Hit; hit == nil || hit.Range != quiet.Call.Range {
		t.Fatalf("hit = %+v, want the request's own range %+v", hit, quiet.Call.Range)
	}
}

// A request that does not say where it is in its session, or a window without a main window to show
// it in, has no button, and asking shows nothing.
func TestARequestThatCannotBeLocatedHasNoButton(t *testing.T) {
	w, driver, log := paintedWindow(t, PageUsage)
	m := w.model
	m.showUsageTab(usageRequests)
	settle(t, m)
	label := i18n.Shared(i18n.English, "desktop.aiWindow.usage.viewCall")

	row := callOf(t, m, "a-1")
	row.Call.Range = agents.ByteRange{}
	m.usage.requests.detail = &row
	paint(t, driver)
	if paints(driver, label) {
		t.Fatal("a request without its lines has the button")
	}
	m.viewCall(row)

	row = callOf(t, m, "a-1")
	m.opts.View = nil
	m.usage.requests.detail = &row
	paint(t, driver)
	if paints(driver, label) {
		t.Fatal("the button shows without a host to ask")
	}
	m.viewCall(row)
	if len(log.views) != 0 || slices.Contains(log.actions, "aiWindow.usage.viewCall") {
		t.Fatalf("views %+v, actions %v", log.views, log.actions)
	}
}
