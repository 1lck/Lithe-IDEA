// Package adaptertest is an agent plugin for tests, at the other end of a channel.
package adaptertest

import (
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
)

// deadline is how long a test waits for what has to happen.
const deadline = 10 * time.Second

// Refusal is how a function of a plugin fails.
type Refusal struct{ Code, Message string }

func (r Refusal) Error() string { return r.Message }

// Plugin is a plugin whose functions are Go functions. A function that is not there is not served.
type Plugin struct {
	t testing.TB
	// Functions are not changed once the plugin is used.
	Functions map[string]func(params json.RawMessage) (any, error)

	mu     sync.Mutex
	opened int
	open   *channel
	last   int
	// told are the notifications that no test asked for yet, answers those of Lithe by request.
	told    []Told
	answers map[string]chan adapter.Failure
	changed chan struct{}
}

// Told is a notification of Lithe.
type Told struct {
	Method string
	Params json.RawMessage
}

type channel struct {
	plugin *Plugin
	texts  chan string
	ended  chan struct{}
	once   sync.Once
}

// New is a plugin that serves functions.
func New(t testing.TB, functions map[string]func(json.RawMessage) (any, error)) *Plugin {
	return &Plugin{t: t, Functions: functions, answers: map[string]chan adapter.Failure{}, changed: make(chan struct{})}
}

// Open is what adapter.NewChannels takes.
func (p *Plugin) Open(string) (adapter.Channel, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.opened++
	p.open = &channel{plugin: p, texts: make(chan string, 1024), ended: make(chan struct{})}
	return p.open, nil
}

// Opened is how many channels were opened.
func (p *Plugin) Opened() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.opened
}

// End ends the channel from the plugin's side.
func (p *Plugin) End() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.open.Close()
}

func (c *channel) Close() { c.once.Do(func() { close(c.ended) }) }

func (c *channel) Receive() (string, error) {
	select {
	case text := <-c.texts:
		return text, nil
	case <-c.ended:
		return "", errors.New("the channel ended")
	}
}

func (c *channel) say(message map[string]any) {
	message["jsonrpc"] = "2.0"
	text, err := json.Marshal(message)
	if err != nil {
		c.plugin.t.Error(err)
	}
	select {
	case c.texts <- string(text):
	case <-c.ended:
	}
}

func (c *channel) Send(text string) error {
	select {
	case <-c.ended:
		return errors.New("the channel ended")
	default:
	}
	var got struct {
		ID     json.RawMessage
		Method string
		Params json.RawMessage
		Error  *struct {
			Message string
			Data    struct{ Code string }
		}
	}
	if err := json.Unmarshal([]byte(text), &got); err != nil {
		return err
	}
	p := c.plugin
	switch {
	case got.Method == "":
		p.mu.Lock()
		answered := p.answers[string(got.ID)]
		p.mu.Unlock()
		var failure adapter.Failure
		if got.Error != nil {
			failure = adapter.Failure{Code: got.Error.Data.Code, Message: got.Error.Message}
		}
		answered <- failure
	case got.ID == nil:
		p.mu.Lock()
		defer p.mu.Unlock()
		p.told = append(p.told, Told{got.Method, got.Params})
		close(p.changed)
		p.changed = make(chan struct{})
	case got.Method == "initialize":
		served := []map[string]string{}
		for name := range p.Functions {
			served = append(served, map[string]string{"id": name})
		}
		c.say(map[string]any{"id": got.ID, "result": map[string]any{"capabilities": map[string]any{
			"experimental": map[string]any{"litheFunctions": map[string]any{"version": 0, "functions": served}},
		}}})
	default:
		go p.invoke(c, got.ID, got.Params)
	}
	return nil
}

func (p *Plugin) invoke(c *channel, id, params json.RawMessage) {
	var call struct {
		FunctionID string
		Params     json.RawMessage
	}
	if err := json.Unmarshal(params, &call); err != nil {
		p.t.Error(err)
	}
	result, err := p.Functions[call.FunctionID](call.Params)
	if err != nil {
		refused := map[string]any{"code": -32000, "message": err.Error()}
		if refusal := (Refusal{}); errors.As(err, &refusal) {
			refused["data"] = map[string]string{"code": refusal.Code}
		}
		c.say(map[string]any{"id": id, "error": refused})
		return
	}
	c.say(map[string]any{"id": id, "result": result})
}

// Ask asks Lithe for something and answers how that was refused, without a code when it was not.
func (p *Plugin) Ask(method string, params any) adapter.Failure {
	p.t.Helper()
	p.mu.Lock()
	p.last++
	id, _ := json.Marshal(p.last)
	answered := make(chan adapter.Failure, 1)
	p.answers[string(id)] = answered
	open := p.open
	p.mu.Unlock()
	open.say(map[string]any{"id": json.RawMessage(id), "method": method, "params": params})
	select {
	case failure := <-answered:
		return failure
	case <-time.After(deadline):
		p.t.Fatalf("Lithe did not answer %s", method)
		return adapter.Failure{}
	}
}

// Next waits for the next notification of method, and leaves those of others.
func (p *Plugin) Next(method string) json.RawMessage {
	p.t.Helper()
	timeout := time.After(deadline)
	for {
		p.mu.Lock()
		at := slices.IndexFunc(p.told, func(told Told) bool { return told.Method == method })
		if at >= 0 {
			params := p.told[at].Params
			p.told = slices.Delete(p.told, at, at+1)
			p.mu.Unlock()
			return params
		}
		changed := p.changed
		p.mu.Unlock()
		select {
		case <-changed:
		case <-timeout:
			p.t.Fatalf("Lithe did not say %s", method)
		}
	}
}

// Told says how many notifications of method wait for Next.
func (p *Plugin) Told(method string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	count := 0
	for _, told := range p.told {
		if told.Method == method {
			count++
		}
	}
	return count
}
