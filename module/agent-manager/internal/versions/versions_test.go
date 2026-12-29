package versions

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter/adaptertest"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	pluginID = "io.example.agents"
	alpha    = pluginID + "/alpha"
	// silent declares no latestVersion, denied may not run.
	silent = pluginID + "/silent"
	denied = pluginID + "/denied"
)

func contract(t *testing.T) (fixture struct {
	Comparisons []struct{ Installed, Latest, Comparison string }
	Answers     []struct {
		Name   string
		Answer json.RawMessage
		Latest *agents.LatestVersion
	}
}) {
	t.Helper()
	data, err := os.ReadFile(contractfixture.Path("fixtures/agents/cli-versions.json"))
	if err == nil {
		err = json.Unmarshal(data, &fixture)
	}
	if err != nil {
		t.Fatal(err)
	}
	return fixture
}

func TestComparisonsFollowTheContract(t *testing.T) {
	opposite := map[string]string{agents.VersionOlder: agents.VersionNewer, agents.VersionNewer: agents.VersionOlder}
	for _, each := range contract(t).Comparisons {
		if got := compare(each.Installed, each.Latest); got != each.Comparison {
			t.Errorf("compare(%q, %q) = %s, want %s", each.Installed, each.Latest, got, each.Comparison)
		}
		want := each.Comparison
		if turned := opposite[want]; turned != "" {
			want = turned
		}
		if got := compare(each.Latest, each.Installed); got != want {
			t.Errorf("compare(%q, %q) = %s, want %s", each.Latest, each.Installed, got, want)
		}
	}
}

func TestAnswersFollowTheContract(t *testing.T) {
	for _, each := range contract(t).Answers {
		if got := decode(each.Answer); !reflect.DeepEqual(got, each.Latest) {
			t.Errorf("%s: got %+v, want %+v", each.Name, got, each.Latest)
		}
	}
	for page, valid := range map[string]bool{
		"https://example.com": true, "https://[::1]:8443/notes": true, "https://example.com?a=@b": true,
		"https://": false, "https://:443/notes": false, "https:///notes": false, "https://[]/": false, "https://example.com/a b": false,
		"https://example.com/" + strings.Repeat("a", 2048): false,
	} {
		if adapter.ValidPageURL(page) != valid {
			t.Errorf("ValidPageURL(%.40q) = %t", page, !valid)
		}
	}
}

type nextCommands struct{ commands []string }

func (n *nextCommands) Execute(_ context.Context, command string, _, _ any) error {
	n.commands = append(n.commands, command)
	return nil
}

// connect is a client whose plugin answers a check with call.
func connect(t *testing.T, call func(function string, params map[string]any) (string, error)) *agents.Client {
	t.Helper()
	plugins := adapter.New(func(plugin, function string, params, result any, _ time.Duration) error {
		if plugin != pluginID {
			t.Errorf("called %s", plugin)
		}
		var sent map[string]any
		if err := agents.ConvertJSON(params, &sent); err != nil {
			return err
		}
		answer, err := call(function, sent)
		if err != nil {
			return err
		}
		return json.Unmarshal([]byte(answer), result)
	})
	update, latest := map[string]any{"arguments": []string{"update"}}, map[string]any{"function": "latest"}
	// The plugin may not start the conversations of the agent denied has.
	plugins.Configure([]*adapter.Plugin{adaptertest.Declare(t, pluginID, []string{agents.PermissionRun},
		map[string]any{"id": "alpha", "displayName": "Alpha", "latestVersion": latest, "update": update},
		map[string]any{"id": "silent", "displayName": "Silent", "update": update},
		map[string]any{"id": "denied", "displayName": "Denied", "latestVersion": latest, "update": update, "native": map[string]any{"function": "launch"}},
	)})
	return agents.NewClient(New(&nextCommands{}, plugins))
}

func answerOf(version string) string {
	return `{"format":"litheAgentLatestVersion","version":0,"latest":"` + version + `"}`
}

func ask(t *testing.T, client *agents.Client, check string, queries ...agents.CLIVersionQuery) agents.CLIVersions {
	t.Helper()
	answer, err := client.CLIVersions(context.Background(), check, queries)
	if err != nil {
		t.Fatal(err)
	}
	return answer
}

func TestAnAgentThatIsBehindIsListedWithItsUpdate(t *testing.T) {
	tool := filepath.Join(t.TempDir(), "alpha")
	var sent map[string]any
	client := connect(t, func(function string, params map[string]any) (string, error) {
		if function != "latest" {
			t.Errorf("called %s", function)
		}
		sent = params
		return answerOf("1.5.0"), nil
	})
	queries := []agents.CLIVersionQuery{{Agent: denied, InstalledVersion: "1.0.0"}, {Agent: alpha, InstalledVersion: "1.4.0", ToolPath: tool}, {Agent: silent, InstalledVersion: "1.0.0"}}
	if answer := ask(t, client, "", queries...); sent != nil || answer.Agents[0].CheckFailed != nil || answer.Agents[1].Latest != nil {
		t.Fatalf("a cached read asked a plugin: %+v", answer)
	}
	answer := ask(t, client, agents.CheckIfStale, queries...)
	want := map[string]any{"agentID": "alpha", "timeoutMilliseconds": 20000.0, "maximumResponseBytes": 1048576.0, "installedVersion": "1.4.0", "toolPath": tool}
	if !reflect.DeepEqual(sent, want) {
		t.Fatalf("the plugin got %v", sent)
	}
	if failed := answer.Agents[0].CheckFailed; failed == nil || failed.Code != agents.CodeRunNotGranted {
		t.Fatalf("an agent that may not run: %+v", answer.Agents[0])
	}
	found := answer.Agents[1]
	if found.Latest == nil || found.Latest.Version != "1.5.0" || found.Latest.Stale || found.Comparison != agents.VersionOlder || !found.UpdateAvailable || found.CheckFailed != nil {
		t.Fatalf("the agent that is behind: %+v", found)
	}
	if other := answer.Agents[2]; other.ChecksLatestVersion || other.Latest != nil || other.CheckFailed != nil {
		t.Fatalf("an agent that does not check: %+v", other)
	}
	if want := []agents.CLIUpdate{{Agent: alpha, DisplayName: "Alpha", From: "1.4.0", To: "1.5.0", Arguments: []string{"update"}}}; !reflect.DeepEqual(answer.Updates, want) {
		t.Fatalf("updates = %+v", answer.Updates)
	}
	// Another installation has another answer.
	if other := ask(t, client, agents.CheckCached, agents.CLIVersionQuery{Agent: alpha, InstalledVersion: "1.4.0"}); other.Agents[0].Latest != nil || len(other.Updates) != 0 {
		t.Fatalf("another installation: %+v", other)
	}
}

func TestStaleAnswersAndOldFailuresAreAskedForAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		var failure error
		client := connect(t, func(string, map[string]any) (string, error) {
			calls++
			return answerOf("1.5.0"), failure
		})
		query := agents.CLIVersionQuery{Agent: alpha, InstalledVersion: "1.5.0"}
		expect := func(check string, wantCalls int, stale bool, failed string) {
			t.Helper()
			found := ask(t, client, check, query).Agents[0]
			code := ""
			if found.CheckFailed != nil {
				code = found.CheckFailed.Code
			}
			if calls != wantCalls || found.Latest == nil || found.Latest.Stale != stale || code != failed {
				t.Fatalf("calls = %d, want %d: %+v, failed with %q", calls, wantCalls, found.Latest, code)
			}
		}
		expect(agents.CheckIfStale, 1, false, "")
		time.Sleep(freshFor - time.Second)
		expect(agents.CheckIfStale, 1, false, "")
		expect(agents.CheckNow, 2, false, "")
		time.Sleep(freshFor)
		expect(agents.CheckCached, 2, true, "")
		failure = &adapter.Failure{Code: adapter.Unavailable}
		expect(agents.CheckIfStale, 3, true, agents.CodeBackendUnavailable)
		time.Sleep(retryAfter - time.Second)
		expect(agents.CheckIfStale, 3, true, agents.CodeBackendUnavailable)
		time.Sleep(time.Second)
		failure = errors.New("no network")
		expect(agents.CheckIfStale, 4, true, agents.CodeLatestVersionFailed)
		failure = nil
		expect(agents.CheckNow, 5, false, "")
	})
}

func TestRequestsShareARunningCheck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		answered := make(chan struct{})
		client := connect(t, func(string, map[string]any) (string, error) {
			calls.Add(1)
			<-answered
			return answerOf("1.5.0"), nil
		})
		query := []agents.CLIVersionQuery{{Agent: alpha}}
		found := make(chan *agents.LatestVersion, 2)
		for range 2 {
			go func() {
				answer, err := client.CLIVersions(t.Context(), agents.CheckNow, query)
				if err != nil {
					t.Error(err)
					found <- nil
					return
				}
				found <- answer.Agents[0].Latest
			}()
		}
		synctest.Wait()
		// One that stops waiting leaves the check to the others.
		canceled, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := client.CLIVersions(canceled, agents.CheckNow, query); !errors.Is(err, context.Canceled) {
			t.Fatalf("a canceled request: %v", err)
		}
		close(answered)
		for range 2 {
			if latest := <-found; latest == nil || latest.Version != "1.5.0" {
				t.Fatalf("latest = %+v", latest)
			}
		}
		if calls.Load() != 1 {
			t.Fatalf("%d checks ran", calls.Load())
		}
	})
}

func TestMalformedRequestsAreRefusedWithoutAsking(t *testing.T) {
	client := connect(t, func(string, map[string]any) (string, error) {
		t.Error("a plugin was asked")
		return answerOf("1.5.0"), nil
	})
	for name, each := range map[string]struct {
		check   string
		queries []agents.CLIVersionQuery
		want    string
	}{
		"nobody":        {agents.CheckNow, nil, agents.CodeInvalidVersionQuery},
		"too many":      {agents.CheckNow, make([]agents.CLIVersionQuery, agents.MaxVersionQueries+1), agents.CodeInvalidVersionQuery},
		"twice":         {agents.CheckNow, []agents.CLIVersionQuery{{Agent: alpha}, {Agent: alpha}}, agents.CodeInvalidVersionQuery},
		"version":       {agents.CheckNow, []agents.CLIVersionQuery{{Agent: alpha, InstalledVersion: "1 0"}}, agents.CodeInvalidVersionQuery},
		"relative path": {agents.CheckNow, []agents.CLIVersionQuery{{Agent: alpha, ToolPath: "bin/alpha"}}, agents.CodeInvalidVersionQuery},
		"check":         {"later", []agents.CLIVersionQuery{{Agent: alpha}}, agents.CodeInvalidVersionQuery},
		"unknown":       {agents.CheckNow, []agents.CLIVersionQuery{{Agent: alpha}, {Agent: pluginID + "/gone"}}, agents.CodeUnknownAgent},
	} {
		_, err := client.CLIVersions(context.Background(), each.check, each.queries)
		var refused *coreapi.Error
		if !errors.As(err, &refused) || refused.Details != each.want {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestOtherCommandsAreHandedOn(t *testing.T) {
	next := &nextCommands{}
	if err := New(next, adapter.New(nil)).Execute(context.Background(), "agents.list", nil, nil); err != nil || !reflect.DeepEqual(next.commands, []string{"agents.list"}) {
		t.Fatalf("%v, %v", next.commands, err)
	}
}
