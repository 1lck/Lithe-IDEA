package library

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

func TestAServerOfTheLibraryIsChecked(t *testing.T) {
	arrived, answer := make(chan struct{}, 1), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var asked struct {
			ID     int
			Method string
		}
		_ = json.NewDecoder(r.Body).Decode(&asked)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Header.Get("Authorization") != "secret":
			w.WriteHeader(http.StatusUnauthorized)
		case asked.Method == "initialize":
			arrived <- struct{}{}
			<-answer
			fmt.Fprintf(w, `{"id":%d,"result":{"protocolVersion":"2025-06-18"}}`, asked.ID)
		case asked.Method == "tools/list":
			fmt.Fprintf(w, `{"id":%d,"result":{"tools":[{"name":"read"},{"name":"write"}]}}`, asked.ID)
		}
	}))
	defer server.Close()
	f := newFake(t)
	f.save(func(library *agents.Library) {
		library.MCPServers = []agents.LibraryServer{
			{Name: "web", Transport: transportHTTP, URL: server.URL, Headers: []agents.ServerVariable{{Name: "Authorization", Value: text("secret")}}, DisabledTools: []string{"write", "gone"}},
			{Name: "unset", Transport: transportHTTP, URL: server.URL, Headers: []agents.ServerVariable{{Name: "Authorization"}}},
			{Name: "missing", Transport: transportStdio, Command: "no-such-program"},
		}
	})
	type checked struct {
		agents.ServerCheck
		err error
	}
	done := make(chan checked, 1)
	go func() {
		check, err := f.client.CheckServer(f.Context(), "web", nil, false)
		done <- checked{check, err}
	}()
	<-arrived
	_, err := f.client.CheckServer(f.Context(), "web", nil, false)
	f.refuses(err, "agentLibrary.checkBusy")
	close(answer)
	got := <-done
	f.must(got.err)
	if got.Server != "web" || got.Transport != transportHTTP || got.Result != agents.ServerCheckOK || len(got.Tools) != 2 ||
		got.Tools[0].Disabled || !got.Tools[1].Disabled || !slices.Equal(got.UnlistedDisabledTools, []string{"gone"}) {
		t.Errorf("%+v", got)
	}
	_, err = f.client.CheckServer(f.Context(), "unset", nil, false)
	f.refuses(err, reasonValueMissing)
	_, err = f.client.CheckServer(f.Context(), "nothing", nil, false)
	f.refuses(err, "agentLibrary.unknownItem")
	missing, err := f.client.CheckServer(f.Context(), "missing", map[string]string{"PATH": f.home}, true)
	f.must(err)
	if missing.Result != agents.ServerCheckStartFailed || missing.Stderr != nil || missing.UnlistedDisabledTools != nil {
		t.Errorf("%+v", missing)
	}
}

// waitMode makes the test program wait as a server does.
const waitMode = "LITHE_TEST_WAIT"

func TestWaitHelper(*testing.T) {
	if os.Getenv(waitMode) != "" {
		// Longer than the test takes, so nothing is left when it fails.
		time.Sleep(time.Minute)
	}
}

func TestTheProcessesOfTheServersAreListedAndEnded(t *testing.T) {
	arguments := []string{"-test.run=^TestWaitHelper$", "-test.timeout=2m"}
	f := newFake(t)
	f.save(func(library *agents.Library) {
		library.MCPServers = []agents.LibraryServer{{Name: "docs", Transport: transportStdio, Command: os.Args[0], Args: arguments}}
	})
	command := exec.Command(os.Args[0], arguments...)
	command.Env = append(os.Environ(), waitMode+"=1")
	f.must(command.Start())
	gone := make(chan struct{})
	go func() { _ = command.Wait(); close(gone) }()
	t.Cleanup(func() { _ = command.Process.Kill(); <-gone })

	list, err := f.client.ServerProcesses(f.Context(), []agents.AgentTool{{PluginID: pluginID, AgentID: "alpha", Path: os.Args[0]}})
	f.must(err)
	if len(list.Processes) != 1 {
		t.Fatalf("%+v", list)
	}
	found := list.Processes[0]
	if found.ProcessID != uint32(command.Process.Pid) || !slices.Equal(found.Servers, []string{"docs"}) || found.StartedAtMs == 0 ||
		found.Parent == nil || found.Parent.ProcessID != uint32(os.Getpid()) || found.Agent == nil || found.Agent.AgentID != "alpha" {
		t.Errorf("%+v", found)
	}
	_, err = f.client.EndServerProcess(f.Context(), found.ProcessID, "1")
	f.refuses(err, "agentLibrary.processGone")
	parent := found.Parent.ProcessID
	started, err := startOf(f, parent)
	f.must(err)
	_, err = f.client.EndServerProcess(f.Context(), parent, started)
	f.refuses(err, "agentLibrary.notServerProcess")
	ended, err := f.client.EndServerProcess(f.Context(), found.ProcessID, found.StartKey)
	f.must(err)
	if <-gone; ended != 1 {
		t.Errorf("%d ended", ended)
	}
}

// startOf is the start key of a process.
func startOf(f *fake, id uint32) (string, error) {
	_, table, _, err := f.library.runningServers(f.Context())
	for _, process := range table {
		if process.ID == int32(id) {
			return startKey(process), nil
		}
	}
	return "", err
}
