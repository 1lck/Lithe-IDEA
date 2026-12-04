package agents

import (
	"context"
	"encoding/json"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestCLIVersionsSendsTheQueriesAndDecodesTheAnswer(t *testing.T) {
	core := &fakeCore{answers: map[string]string{"agents.cliVersions": `{
		"agents": [{
			"agent": "dev.lithe.test.agent/sample", "pluginID": "dev.lithe.test.agent", "agentID": "sample", "displayName": "Sample",
			"checksLatestVersion": true, "mayRun": true, "installedVersion": "1.4.0",
			"latest": {"version": "1.5.0", "checkedAtMs": 1764806400000, "stale": true, "publishedAtMs": 1764633600000, "releaseNotesUrl": "https://example.com/agent/releases/1.5.0"},
			"comparison": "older", "updateAvailable": true, "update": {"arguments": ["update"]},
			"checkFailed": {"code": "agents.latestVersionFailed", "atMs": 1764806500000}
		}, {
			"agent": "dev.lithe.test.agent/other", "pluginID": "dev.lithe.test.agent", "agentID": "other", "displayName": "Other",
			"checksLatestVersion": false, "mayRun": false, "updateAvailable": false
		}],
		"updates": [{"agent": "dev.lithe.test.agent/sample", "displayName": "Sample", "from": "1.4.0", "to": "1.5.0", "arguments": ["update"]}]
	}`}}
	queries := []CLIVersionQuery{
		{Agent: "dev.lithe.test.agent/sample", InstalledVersion: "1.4.0", ToolPath: "/bin/sample"},
		{Agent: "dev.lithe.test.agent/other"},
	}
	got, err := NewClient(core).CLIVersions(context.Background(), CheckIfStale, queries)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"agents":[{"agent":"dev.lithe.test.agent/sample","installedVersion":"1.4.0","toolPath":"/bin/sample"},{"agent":"dev.lithe.test.agent/other"}],"check":"ifStale"}`; core.payloads[0] != want {
		t.Fatalf("payload = %s\nwant      %s", core.payloads[0], want)
	}
	first := got.Agents[0]
	if first.InstalledVersion != "1.4.0" || first.Latest == nil || first.Latest.Version != "1.5.0" || !first.Latest.Stale ||
		first.Latest.PublishedAtMs != 1764633600000 || first.Latest.ReleaseNotesURL != "https://example.com/agent/releases/1.5.0" ||
		first.Comparison != VersionOlder || !first.UpdateAvailable || first.Update == nil || first.Update.Arguments[0] != "update" ||
		first.CheckFailed == nil || first.CheckFailed.Code != CodeLatestVersionFailed {
		t.Fatalf("first = %+v", first)
	}
	if second := got.Agents[1]; second.ChecksLatestVersion || second.Latest != nil || second.UpdateAvailable || second.CheckFailed != nil {
		t.Fatalf("second = %+v", second)
	}
	if len(got.Updates) != 1 || got.Updates[0].From != "1.4.0" || got.Updates[0].To != "1.5.0" || got.Updates[0].Arguments[0] != "update" {
		t.Fatalf("updates = %+v", got.Updates)
	}

	// Without a check Core answers from what it keeps: the field is left out, not sent empty.
	if _, err := NewClient(core).CLIVersions(context.Background(), "", queries[:1]); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(core.payloads[1], "check") {
		t.Fatalf("payload = %s", core.payloads[1])
	}
}

func TestCatalogDecodesWhatTheHostOffersForAMissingCLI(t *testing.T) {
	core := &fakeCore{answers: map[string]string{"agents.catalog": `{"agents":[
		{"pluginID":"dev.lithe.test.agent","agentID":"sample","displayName":"Sample","tool":"sample-cli","modes":["native"],"forms":["terminal"],"readsSessions":false,"checksLatestVersion":true,"mayRun":true,"mayReadSessions":false,"install":{"installers":["first","second"],"url":"https://example.com/agent/install"}},
		{"pluginID":"dev.lithe.test.agent","agentID":"bare","displayName":"Bare","tool":"bare-cli","modes":["native"],"forms":["terminal"],"readsSessions":false,"checksLatestVersion":false,"mayRun":true,"mayReadSessions":false}
	]}`}}
	catalog, err := NewClient(core).Catalog(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	sample, bare := catalog[0], catalog[1]
	if !sample.ChecksLatestVersion || sample.Install == nil || strings.Join(sample.Install.Installers, ",") != "first,second" || sample.Install.URL != "https://example.com/agent/install" {
		t.Fatalf("sample = %+v", sample)
	}
	if bare.ChecksLatestVersion || bare.Install != nil {
		t.Fatalf("bare = %+v", bare)
	}
}

// What Core accepts as a version and a path is decided before a request goes out: one malformed
// query makes Core refuse every agent of the request.
func TestValidVersionAndToolPathFollowTheContract(t *testing.T) {
	data, err := os.ReadFile(contractfixture.Path("fixtures/agents/cli-versions.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Comparisons []struct{ Installed, Latest string } `json:"comparisons"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Comparisons) == 0 {
		t.Fatal("the fixture has no comparisons")
	}
	// Every version the contract compares, odd ones such as 1..5 and 1.2.3.4.5 included, is a
	// version Core accepts in a query.
	for _, c := range fixture.Comparisons {
		if !ValidVersion(c.Installed) || !ValidVersion(c.Latest) {
			t.Errorf("%q or %q is refused", c.Installed, c.Latest)
		}
	}
	for _, version := range []string{"", "1.5.0 (stable)", "1.5.0\n", "版本1", strings.Repeat("1", MaxVersionBytes+1)} {
		if ValidVersion(version) {
			t.Errorf("version %q is accepted", version)
		}
	}
	if !ValidVersion(strings.Repeat("1", MaxVersionBytes)) {
		t.Error("a version of 64 bytes is refused")
	}
	valid, invalid := []string{"/usr/bin/sample", "/opt/a b/sample"}, []string{"", "sample", "./sample", "/bin/a\x00b", "/" + strings.Repeat("a", MaxToolPathBytes)}
	if runtime.GOOS == "windows" {
		valid, invalid = []string{`C:\Tools\sample.cmd`, "c:/tools/sample", `\\server\share\sample.exe`}, []string{"", "sample", `.\sample`, "C:sample", "C:\\a\x00b"}
	}
	for _, path := range valid {
		if !ValidToolPath(path) {
			t.Errorf("path %q is refused", path)
		}
	}
	for _, path := range invalid {
		if ValidToolPath(path) {
			t.Errorf("path %q is accepted", path)
		}
	}
}
