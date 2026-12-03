package pluginservice

import (
	"errors"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

// The import reaches the window with the entries as the plugin named them,
// and the answer carries the paths the merge added and removed.
func TestImportRecentProjectsReachesTheWindowAndAnswersAddedAndRemoved(t *testing.T) {
	service := openHostService(t)
	host := &fakeWorkbench{consent: true, importRes: RecentProjectsImportResult{
		Added:   []string{"/projects/atlas"},
		Removed: []string{"/projects/gone"},
	}}
	if err := service.AttachWorkbench(host); err != nil {
		t.Fatal(err)
	}
	result, refusal := respond(t, service, "a", "workspace/recentProjects.importEntries",
		`{"entries":[{"path":"/projects/atlas","lastOpenedAt":3000},{"path":"/projects/notebook","lastOpenedAt":1000}]}`)
	if refusal != nil {
		t.Fatalf("import: %+v", refusal)
	}
	if !strings.Contains(string(result), `"/projects/atlas"`) || !strings.Contains(string(result), `"/projects/gone"`) {
		t.Fatalf("answer = %s", result)
	}
	if len(host.imported) != 1 || len(host.imported[0]) != 2 ||
		host.imported[0][0].Path != "/projects/atlas" || host.imported[0][0].LastOpenedAt != 3000 ||
		host.imported[0][1].Path != "/projects/notebook" || host.imported[0][1].LastOpenedAt != 1000 {
		t.Fatalf("window received %+v", host.imported)
	}
}

// A field the method does not define is refused before the window sees it,
// and the window's failure reaches the plugin as a host failure.
func TestImportRecentProjectsRefusesUnknownFieldsAndPassesTheWindowsFailure(t *testing.T) {
	service := openHostService(t)
	host := &fakeWorkbench{consent: true}
	if err := service.AttachWorkbench(host); err != nil {
		t.Fatal(err)
	}
	_, refusal := respond(t, service, "a", "workspace/recentProjects.importEntries",
		`{"entries":[{"path":"/projects/atlas","lastOpenedAt":1}],"capacity":50}`)
	if refusal == nil || refusal.Code != codeInvalidParams {
		t.Fatalf("unknown option = %+v", refusal)
	}
	if len(host.imported) != 0 {
		t.Fatalf("a refused import reached the window: %+v", host.imported)
	}
	host.importErr = errors.New("the recent projects store is unavailable")
	_, refusal = respond(t, service, "a", "workspace/recentProjects.importEntries",
		`{"entries":[{"path":"/projects/atlas","lastOpenedAt":1}]}`)
	if refusal == nil || refusal.Code != pluginhost.CodeHostFailure {
		t.Fatalf("window failure = %+v", refusal)
	}
}

// The method is a grant of its own: a session granted the workspace service
// alone is not granted the import, and the registered handler admits the
// method grant.
func TestImportRecentProjectsIsAMethodGrantOfItsOwn(t *testing.T) {
	service := openHostService(t)
	method := "lithe/host/workspace/recentProjects.importEntries"
	granted := pluginhost.GrantServices([]string{"workspace", method}, service.HostServices)
	if len(granted) != 2 || granted[0] != "workspace" || granted[1] != method {
		t.Fatalf("granted = %v", granted)
	}
	onlyService := pluginhost.GrantServices([]string{"workspace"}, service.HostServices)
	for _, grant := range onlyService {
		if grant == method {
			t.Fatalf("the workspace service granted the import: %v", onlyService)
		}
	}
}
