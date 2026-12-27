package adapter_test

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter/adaptertest"
)

// host records what the plugins ask, and refuses the method "refuse".
type host struct {
	mu    sync.Mutex
	asked []string
	ended chan *adapter.Link
}

func (h *host) Answer(from *adapter.Link, method string, params json.RawMessage) (any, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.asked = append(h.asked, from.Plugin+" "+method+" "+string(params))
	switch method {
	case "refuse":
		return nil, &adapter.Failure{Code: adapter.HostLimit, Message: strings.Repeat("x", 2000)}
	case "break":
		return nil, errors.New("private detail")
	}
	return struct{}{}, nil
}

func (h *host) Ended(link *adapter.Link) { h.ended <- link }

func connect(t *testing.T, functions map[string]func(json.RawMessage) (any, error)) (*adapter.Channels, *adaptertest.Plugin, *host) {
	plugin, serves := adaptertest.New(t, functions), &host{ended: make(chan *adapter.Link, 4)}
	channels := adapter.NewChannels(plugin.Open)
	channels.Host = serves
	return channels, plugin, serves
}

func code(err error) string {
	var failure *adapter.Failure
	if errors.As(err, &failure) {
		return failure.Code
	}
	return ""
}

func TestCallsShareOneChannel(t *testing.T) {
	channels, plugin, _ := connect(t, map[string]func(json.RawMessage) (any, error){
		"double": func(params json.RawMessage) (any, error) {
			var n int
			err := json.Unmarshal(params, &n)
			return 2 * n, err
		},
		"refuse": func(json.RawMessage) (any, error) {
			return nil, adaptertest.Refusal{Code: "agents.sample", Message: "Not now."}
		},
		"unnamed": func(json.RawMessage) (any, error) { return nil, adaptertest.Refusal{Code: "no code"} },
	})
	defer channels.Release()
	var calls sync.WaitGroup
	for n := range 8 {
		calls.Go(func() {
			var doubled int
			if err := channels.Call("p", "double", n, &doubled, time.Minute); err != nil || doubled != 2*n {
				t.Errorf("double(%d) = %d, %v", n, doubled, err)
			}
		})
	}
	calls.Wait()
	if plugin.Opened() != 1 {
		t.Fatalf("%d channels were opened", plugin.Opened())
	}
	for function, want := range map[string]string{
		"refuse": "agents.sample", "unnamed": "plugin.function.failed", "missing": adapter.Unavailable,
	} {
		if err := channels.Call("p", function, 0, nil, time.Minute); code(err) != want {
			t.Errorf("%s failed with %v, want %s", function, err, want)
		}
	}
	// Without params the call only starts the plugin.
	if err := channels.Call("p", "double", nil, nil, time.Minute); err != nil {
		t.Error(err)
	}
}

func TestAnOverdueCallIsCancelled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		channels, plugin, _ := connect(t, map[string]func(json.RawMessage) (any, error){
			"slow": func(json.RawMessage) (any, error) {
				<-release
				return nil, nil
			},
			"quick": func(json.RawMessage) (any, error) { return 1, nil },
		})
		defer channels.Release()
		if err := channels.Call("p", "slow", 0, nil, time.Minute); code(err) != adapter.TimedOut {
			t.Fatalf("the call ended with %v", err)
		}
		plugin.Next("$/cancelRequest")
		close(release) // An answer nobody waits for changes nothing.
		var one int
		if err := channels.Call("p", "quick", 0, &one, time.Minute); err != nil || one != 1 {
			t.Fatal(one, err)
		}
	})
}

func TestAPluginAsksTheHost(t *testing.T) {
	channels, plugin, serves := connect(t, map[string]func(json.RawMessage) (any, error){
		"one": func(json.RawMessage) (any, error) { return 1, nil },
	})
	defer channels.Release()
	link, err := channels.Link("p", "one")
	if err != nil {
		t.Fatal(err)
	}
	if got := plugin.Ask("lithe/host/agents/write", []int{1}); got.Code != "" {
		t.Fatal(got)
	}
	if got := plugin.Ask("lithe/host/agents/refuse", 0); got.Code != adapter.HostLimit || len(got.Message) != 1024 {
		t.Fatalf("refused with %s and %d bytes", got.Code, len(got.Message))
	}
	if got := plugin.Ask("lithe/host/agents/break", 0); got.Code != adapter.HostFailed || strings.Contains(got.Message, "private") {
		t.Fatal(got)
	}
	if got := plugin.Ask("lithe/host/tools/resolve", 0); got.Code != adapter.HostUnavailable {
		t.Fatal(got)
	}
	serves.mu.Lock()
	if len(serves.asked) != 3 || serves.asked[0] != "p write [1]" {
		t.Fatalf("the host was asked %q", serves.asked)
	}
	serves.mu.Unlock()

	later := map[string]any{"functions": []map[string]string{{"id": "later"}}}
	if got := plugin.Ask("lithe/function/register", later); got.Code != "" {
		t.Fatal(got)
	}
	if _, err := channels.Link("p", "later"); err != nil {
		t.Fatal(err)
	}
	if got := plugin.Ask("lithe/function/unregister", map[string]any{"ids": []string{"later"}}); got.Code != "" {
		t.Fatal(got)
	}
	if _, err := channels.Link("p", "later"); code(err) != adapter.Unavailable {
		t.Fatal(err)
	}
	if err := link.Notify("big", strings.Repeat("x", 16<<20)); code(err) != adapter.HostLimit {
		t.Fatal(err)
	}
}

func TestAnEndedChannelOpensAgain(t *testing.T) {
	waits, release := make(chan struct{}, 1), make(chan struct{})
	defer close(release)
	channels, plugin, serves := connect(t, map[string]func(json.RawMessage) (any, error){
		"wait": func(json.RawMessage) (any, error) {
			waits <- struct{}{}
			<-release
			return nil, nil
		},
		"one": func(json.RawMessage) (any, error) { return 1, nil },
	})
	link, err := channels.Link("p", "one")
	if err != nil {
		t.Fatal(err)
	}
	failed := make(chan error, 1)
	go func() { failed <- channels.Call("p", "wait", 0, nil, time.Minute) }()
	<-waits
	plugin.End()
	if err := <-failed; code(err) != adapter.Unavailable {
		t.Fatalf("the call ended with %v", err)
	}
	if <-serves.ended != link {
		t.Fatal("another link ended")
	}
	if link.Notify("late", 0) == nil {
		t.Fatal("an ended link took a message")
	}
	if err := channels.Call("p", "one", 0, nil, time.Minute); err != nil || plugin.Opened() != 2 {
		t.Fatal(plugin.Opened(), err)
	}
	channels.Release()
	<-serves.ended
}
