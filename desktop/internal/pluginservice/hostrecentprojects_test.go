package pluginservice

import (
	"errors"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

// list reaches the window and answers the list; a remote entry the window
// projected to a name keeps only that name.
func TestRecentProjectsListReachesTheWindow(t *testing.T) {
	service := openHostService(t)
	host := &fakeWorkbench{consent: true, listRes: RecentProjectsListResult{
		Capacity: 20, DefaultCapacity: 20,
		Entries: []RecentProjectView{
			{Path: "/projects/atlas", LastOpenedAt: 3, Pinned: true, Tags: []string{"work"}},
			{Path: "remote:ssh:1:abc", LastOpenedAt: 2, Tags: []string{}, Remote: &RecentProjectRemote{Name: "dev-box"}},
		},
	}}
	if err := service.AttachWorkbench(host); err != nil {
		t.Fatal(err)
	}
	result, refusal := respond(t, service, "a", "workspace/recentProjects.list", `{}`)
	if refusal != nil {
		t.Fatalf("list: %+v", refusal)
	}
	if !strings.Contains(string(result), `"remote":{"name":"dev-box"}`) || strings.Contains(string(result), "connectionId") {
		t.Fatalf("list leaks connection info or loses the name: %s", result)
	}
}

// edit forwards the operations and dryRun to the window and answers added/removed.
func TestRecentProjectsEditReachesTheWindowWithDryRun(t *testing.T) {
	service := openHostService(t)
	host := &fakeWorkbench{consent: true, recentEditRes: RecentProjectsChangeResult{
		Added: []string{"/projects/atlas"}, Removed: []string{},
	}}
	if err := service.AttachWorkbench(host); err != nil {
		t.Fatal(err)
	}
	operations := `[{"op":"upsert","entries":[{"path":"/projects/atlas","lastOpenedAt":3}]}]`
	result, refusal := respond(t, service, "a", "workspace/recentProjects.edit",
		`{"operations":`+operations+`,"dryRun":true}`)
	if refusal != nil {
		t.Fatalf("edit: %+v", refusal)
	}
	if !strings.Contains(string(result), `"/projects/atlas"`) {
		t.Fatalf("answer = %s", result)
	}
	if len(host.recentEdits) != 1 || string(host.recentEdits[0]) != operations || !host.recentEditDryRun[0] {
		t.Fatalf("window received %+v dryRun=%v", host.recentEdits, host.recentEditDryRun)
	}
}

// setCapacity forwards the capacity and dryRun and answers capacity/removed.
func TestRecentProjectsSetCapacityReachesTheWindow(t *testing.T) {
	service := openHostService(t)
	host := &fakeWorkbench{consent: true, capRes: RecentProjectsCapacityResult{
		Capacity: 5, Removed: []string{"/projects/gone"},
	}}
	if err := service.AttachWorkbench(host); err != nil {
		t.Fatal(err)
	}
	result, refusal := respond(t, service, "a", "workspace/recentProjects.setCapacity", `{"capacity":5,"dryRun":true}`)
	if refusal != nil {
		t.Fatalf("setCapacity: %+v", refusal)
	}
	if !strings.Contains(string(result), `"/projects/gone"`) {
		t.Fatalf("answer = %s", result)
	}
	if len(host.capacities) != 1 || host.capacities[0] != 5 || !host.capDryRun[0] {
		t.Fatalf("window received %+v dryRun=%v", host.capacities, host.capDryRun)
	}
}

// A field the method does not define is refused before the window sees it, and
// the window's failure reaches the plugin as a host failure.
func TestRecentProjectsRefuseUnknownFieldsAndPassTheWindowsFailure(t *testing.T) {
	service := openHostService(t)
	host := &fakeWorkbench{consent: true}
	if err := service.AttachWorkbench(host); err != nil {
		t.Fatal(err)
	}
	_, refusal := respond(t, service, "a", "workspace/recentProjects.edit",
		`{"operations":[{"op":"remove","paths":["/p/a"]}],"capacity":50}`)
	if refusal == nil || refusal.Code != CodeInvalidParams {
		t.Fatalf("unknown option = %+v", refusal)
	}
	if len(host.recentEdits) != 0 {
		t.Fatalf("a refused edit reached the window: %+v", host.recentEdits)
	}
	host.recentEditErr = errors.New("the recent projects store is unavailable")
	_, refusal = respond(t, service, "a", "workspace/recentProjects.edit",
		`{"operations":[{"op":"remove","paths":["/p/a"]}]}`)
	if refusal == nil || refusal.Code != pluginhost.CodeHostFailure {
		t.Fatalf("window failure = %+v", refusal)
	}
}

// The three methods are grants of their own: read admits list only, write admits
// edit and setCapacity, and the aggregate workspace service admits none.
func TestRecentProjectsMethodsAreSeparateReadAndWriteGrants(t *testing.T) {
	service := openHostService(t)
	list := "lithe/host/workspace/recentProjects.list"
	edit := "lithe/host/workspace/recentProjects.edit"
	setCapacity := "lithe/host/workspace/recentProjects.setCapacity"
	catalog := hostAPICatalog(t)
	granted := pluginhost.GrantServices([]string{"workspace", list, edit, setCapacity}, catalog, service.HostServices)
	for _, want := range []string{list, edit, setCapacity} {
		found := false
		for _, grant := range granted {
			if grant == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("granted %v missing %s", granted, want)
		}
	}
	onlyService := pluginhost.GrantServices([]string{"workspace"}, catalog, service.HostServices)
	for _, grant := range onlyService {
		if grant == list || grant == edit || grant == setCapacity {
			t.Fatalf("the workspace service granted a recent projects method: %v", onlyService)
		}
	}
}
