package adapter

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// The codes of the failures of a call and, from HostUnavailable on, of what a plugin asks.
const (
	// Unavailable is the code of a call of a plugin that does not run or has no such function.
	Unavailable   = "plugin.function.unavailable"
	TimedOut      = "requestTimeout"
	failed        = "plugin.function.failed"
	invalidResult = "plugin.function.invalidResult"

	HostUnavailable  = "plugin.host.unavailable"
	HostInvalid      = "plugin.host.invalidParams"
	HostLimit        = "plugin.host.limitExceeded"
	HostNotFound     = "plugin.host.notFound"
	HostPrecondition = "plugin.host.preconditionFailed"
	HostFailed       = "plugin.host.failed"
)

// rpcCodes are the JSON-RPC numbers of the host codes.
var rpcCodes = map[string]int{HostUnavailable: -32601, HostInvalid: -32602, HostLimit: -32014, HostNotFound: -32016, HostPrecondition: -32019, HostFailed: -32603}

const (
	// readyTimeout is how long a plugin may take to answer the first message.
	readyTimeout = 20 * time.Second
	// maxMessage is the largest text a channel carries, maxExplanation the longest message of an error.
	maxMessage     = 16 << 20
	maxExplanation = 1 << 10

	hostMethods = "lithe/host/agents/"
)

var pluginCode = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9._-]{0,63}$`)

// Failure is why an agent plugin did not do what it was asked, or why it is not given what it asks.
type Failure struct{ Code, Message string }

func (f *Failure) Error() string { return f.Message }

// Channel is a channel of Lithe to a plugin. Receive fails once it ended.
type Channel interface {
	Send(text string) error
	Receive() (string, error)
	Close()
}

// Host serves the plugins at the other end of the channels. Its calls for one channel come one after
// another.
type Host interface {
	// Answer answers a request below lithe/host/agents/, given without that. A refusal is a *Failure.
	Answer(from *Link, method string, params json.RawMessage) (any, error)
	Ended(link *Link)
}

// Channels keeps a channel to every plugin that is used.
type Channels struct {
	// Host is set before the first call.
	Host Host
	open func(plugin string) (Channel, error)

	mu    sync.Mutex
	links map[string]*Link
	// connecting is locked while a channel to the plugin opens.
	connecting map[string]*sync.Mutex
}

// NewChannels opens its channels with open.
func NewChannels(open func(plugin string) (Channel, error)) *Channels {
	return &Channels{open: open, links: map[string]*Link{}, connecting: map[string]*sync.Mutex{}}
}

// Call is the Call of these channels.
func (c *Channels) Call(plugin, function string, params, result any, timeout time.Duration) error {
	link, err := c.Link(plugin, function)
	if err != nil || params == nil {
		return err
	}
	return link.Call(function, params, result, timeout)
}

// Link is the channel to a plugin that has function; it starts the plugin when needed.
func (c *Channels) Link(plugin, function string) (*Link, error) {
	c.mu.Lock()
	connecting := c.connecting[plugin]
	if connecting == nil {
		connecting = new(sync.Mutex)
		c.connecting[plugin] = connecting
	}
	c.mu.Unlock()
	connecting.Lock()
	defer connecting.Unlock()
	c.mu.Lock()
	link := c.links[plugin]
	c.mu.Unlock()
	if link == nil {
		var err error
		if link, err = c.connect(plugin); err != nil {
			return nil, &Failure{Unavailable, "The agent plugin cannot be reached."}
		}
	}
	if !link.serves(function) {
		return nil, &Failure{Unavailable, "The agent plugin has no such function."}
	}
	return link, nil
}

func (c *Channels) connect(plugin string) (*Link, error) {
	channel, err := c.open(plugin)
	if err != nil {
		return nil, err
	}
	link := &Link{Plugin: plugin, channel: channel, functions: map[string]bool{}, waiting: map[uint64]chan<- message{}}
	link.changed.L = &link.mu
	c.mu.Lock()
	c.links[plugin] = link
	c.mu.Unlock()
	go link.send()
	go func() {
		link.receive(c.Host)
		c.mu.Lock()
		if c.links[plugin] == link {
			delete(c.links, plugin)
		}
		c.mu.Unlock()
		c.Host.Ended(link)
	}()
	if err := link.initialize(); err != nil {
		channel.Close()
		return nil, err
	}
	return link, nil
}

// Release closes every channel, so Lithe may stop the plugins nobody uses.
func (c *Channels) Release() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, link := range c.links {
		link.channel.Close()
	}
}

// Link is an open channel to a plugin; what is said on it is in protocol/README.md.
type Link struct {
	Plugin  string
	channel Channel

	mu        sync.Mutex
	functions map[string]bool
	last      uint64
	waiting   map[uint64]chan<- message
	ended     bool
	// outgoing are the texts still to send; changed says that there are more or that the channel ended.
	outgoing []string
	changed  sync.Cond
}

// message is any message a plugin sends.
type message struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  json.RawMessage `json:"error"`
}

type sent struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  any             `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *sentError      `json:"error,omitempty"`
}

type sentError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Code string `json:"code"`
	} `json:"data"`
}

type functionList []struct{ ID string }

func (l *Link) initialize() error {
	versions := map[string]any{"versions": []int{0}}
	var answer struct {
		Capabilities struct {
			Experimental struct {
				LitheFunctions *struct {
					Version   int
					Functions functionList
				}
			}
		}
	}
	err := l.request("initialize", func(uint64) any {
		return map[string]any{
			"processId": nil, "rootUri": nil,
			"capabilities": map[string]any{"experimental": map[string]any{"litheLogging": versions, "litheFunctions": versions}},
		}
	}, &answer, readyTimeout)
	if err != nil {
		return err
	}
	serves := answer.Capabilities.Experimental.LitheFunctions
	if serves == nil || serves.Version != 0 {
		return errors.New("the plugin does not serve functions")
	}
	l.register(serves.Functions)
	return l.Notify("initialized", struct{}{})
}

func (l *Link) register(functions functionList) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, function := range functions {
		l.functions[function.ID] = true
	}
}

func (l *Link) serves(function string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.functions[function]
}

// Call calls a function of the plugin and reads its answer into result. A refusal is a *Failure.
func (l *Link) Call(function string, params, result any, timeout time.Duration) error {
	return l.request("lithe/function/invoke", func(id uint64) any {
		return map[string]any{"functionID": function, "operationID": fmt.Sprint("agent-call-", id), "params": params}
	}, result, timeout)
}

// Notify tells the plugin something without waiting for the channel. It fails once that ended.
func (l *Link) Notify(method string, params any) error {
	return l.post(sent{Method: method, Params: params})
}

func (l *Link) post(what sent) error {
	what.JSONRPC = "2.0"
	text, err := json.Marshal(what)
	if err != nil {
		return err
	}
	if len(text) > maxMessage {
		return &Failure{HostLimit, "The message is too large for a channel."}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ended {
		return &Failure{Unavailable, "The channel to the agent plugin ended."}
	}
	l.outgoing = append(l.outgoing, string(text))
	l.changed.Signal()
	return nil
}

// send sends what is posted until the channel ends.
func (l *Link) send() {
	for {
		l.mu.Lock()
		for len(l.outgoing) == 0 && !l.ended {
			l.changed.Wait()
		}
		texts, ended := l.outgoing, l.ended
		l.outgoing = nil
		l.mu.Unlock()
		if ended {
			return
		}
		for _, text := range texts {
			if l.channel.Send(text) != nil {
				l.channel.Close()
				return
			}
		}
	}
}

func (l *Link) request(method string, params func(id uint64) any, result any, timeout time.Duration) error {
	answered := make(chan message, 1)
	l.mu.Lock()
	l.last++
	id := l.last
	if !l.ended {
		l.waiting[id] = answered
	}
	l.mu.Unlock()
	if err := l.post(sent{ID: id, Method: method, Params: params(id)}); err != nil {
		l.forget(id)
		return err
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case answer, ok := <-answered:
		if !ok {
			return &Failure{Unavailable, "The channel to the agent plugin ended."}
		}
		return answer.read(result)
	case <-timer.C:
		l.forget(id)
		_ = l.Notify("$/cancelRequest", map[string]uint64{"id": id})
		return &Failure{TimedOut, "The agent plugin did not answer in time."}
	}
}

func (l *Link) forget(id uint64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.waiting, id)
}

// read reads the answer of a plugin.
func (m message) read(result any) error {
	if m.Error != nil {
		failure := &Failure{Code: failed, Message: "The plugin function failed."}
		var refused struct {
			Message string
			Data    json.RawMessage
		}
		_ = json.Unmarshal(m.Error, &refused)
		if refused.Message != "" {
			failure.Message = agents.Clip(refused.Message, maxExplanation)
		}
		var data struct{ Code string }
		if json.Unmarshal(refused.Data, &data) == nil && pluginCode.MatchString(data.Code) {
			failure.Code = data.Code
		}
		return failure
	}
	if m.Result == nil {
		return &Failure{invalidResult, "The plugin function returned no result."}
	}
	if result == nil {
		return nil
	}
	return json.Unmarshal(m.Result, result)
}

// receive takes the messages of the plugin until the channel ends.
func (l *Link) receive(host Host) {
	for {
		text, err := l.channel.Receive()
		if err != nil {
			break
		}
		var got message
		if json.Unmarshal([]byte(text), &got) != nil || got.ID == nil || string(got.ID) == "null" {
			continue
		}
		if got.Method == "" {
			var id uint64
			if json.Unmarshal(got.ID, &id) != nil {
				continue
			}
			l.mu.Lock()
			if waiting := l.waiting[id]; waiting != nil {
				delete(l.waiting, id)
				waiting <- got
			}
			l.mu.Unlock()
			continue
		}
		answer := sent{ID: got.ID, Result: json.RawMessage("null")}
		result, err := l.answer(host, got)
		if err == nil {
			answer.Result, err = json.Marshal(result)
		}
		if err != nil {
			refused := &Failure{HostFailed, "The host could not answer."}
			errors.As(err, &refused)
			answer.Result, answer.Error = nil, &sentError{Code: rpcCodes[refused.Code], Message: agents.Clip(refused.Message, maxExplanation)}
			answer.Error.Data.Code = refused.Code
		}
		_ = l.post(answer)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ended = true
	l.changed.Signal()
	for _, waiting := range l.waiting {
		close(waiting)
	}
	clear(l.waiting)
}

func (l *Link) answer(host Host, asked message) (any, error) {
	switch asked.Method {
	case "lithe/function/register":
		var params struct{ Functions functionList }
		if json.Unmarshal(asked.Params, &params) != nil {
			return nil, &Failure{HostInvalid, "Invalid functions."}
		}
		l.register(params.Functions)
		return nil, nil
	case "lithe/function/unregister":
		var params struct{ IDs []string }
		if json.Unmarshal(asked.Params, &params) != nil {
			return nil, &Failure{HostInvalid, "Invalid functions."}
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		for _, id := range params.IDs {
			delete(l.functions, id)
		}
		return nil, nil
	}
	if method, ok := strings.CutPrefix(asked.Method, hostMethods); ok {
		return host.Answer(l, method, asked.Params)
	}
	return nil, &Failure{HostUnavailable, "An agent channel does not offer this method."}
}
