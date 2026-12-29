package mcpcheck

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	jsonType        = "application/json"
	eventStreamType = "text/event-stream"
	sessionHeader   = "Mcp-Session-Id"
	versionHeader   = "Mcp-Protocol-Version"
	// endSession is how long a server may take to end the session once the check is over.
	endSession = time.Second
	maxSession = 1024
)

// ownHeaders are those the check sets, whatever the library has for them.
var ownHeaders = []string{"Host", "Accept", "Content-Type", "Content-Length", "Connection", "Transfer-Encoding", sessionHeader, versionHeader}

// loopback are the addresses of a server on this machine; reason is why another is not checked.
// Lithe reaches no other machine only to check a server.
func loopback(server *url.URL) (addresses []string, reason string) {
	host, port := server.Hostname(), server.Port()
	if port == "" {
		port = "80"
	}
	switch ip := net.ParseIP(host); {
	case strings.EqualFold(strings.TrimSuffix(host, "."), "localhost"):
		addresses = []string{net.JoinHostPort("127.0.0.1", port), net.JoinHostPort("::1", port)}
	case ip != nil && ip.IsLoopback():
		addresses = []string{net.JoinHostPort(host, port)}
	default:
		return nil, reasonRemoteAddress
	}
	switch server.Scheme {
	case "http":
		return addresses, ""
	case "https":
		return nil, reasonSecureConnection
	}
	return nil, reasonRemoteAddress
}

// webChannel talks to a server over HTTP.
type webChannel struct {
	client  *http.Client
	target  *url.URL
	headers http.Header
	// stream carries the answers of a server that speaks the older transport.
	stream    <-chan event
	queue     []message
	session   string
	connected atomic.Bool
}

func (r *Report) checkWeb(ctx context.Context, server Server, budgets Budgets) {
	target, err := url.Parse(strings.TrimSpace(server.URL))
	if err != nil {
		r.fail(agents.ServerCheckUnsupported, "", reasonRemoteAddress)
		return
	}
	addresses, reason := loopback(target)
	if reason != "" {
		r.fail(agents.ServerCheckUnsupported, "", reason)
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	startup, done := context.WithTimeout(ctx, budgets.Startup)
	defer done()
	with := &webChannel{target: target, headers: http.Header{}}
	for name, value := range server.Headers {
		if name = http.CanonicalHeaderKey(name); !slices.Contains(ownHeaders, name) {
			with.headers.Set(name, value)
		}
	}
	with.client = &http.Client{
		Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var dialer net.Dialer
			var failed error
			for _, address := range addresses {
				connection, err := dialer.DialContext(ctx, network, address)
				if err == nil {
					with.connected.Store(true)
					return connection, nil
				}
				failed = err
			}
			return nil, failed
		}},
		// The headers may hold keys, which go nowhere else.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	if server.EventStream {
		if step, err := with.openStream(ctx, startup); err != nil {
			r.stopped(step, err)
			return
		}
	}
	if r.open(startup, with, func(version string) { with.headers.Set(versionHeader, version) }) {
		call, done := context.WithTimeout(ctx, budgets.Call)
		r.list(call, with)
		done()
	}
	if !with.connected.Load() {
		r.Step = stepConnect
	}
	with.end(ctx)
}

func (c *webChannel) do(ctx context.Context, method, accept string, body []byte) (*http.Response, error) {
	asked, err := http.NewRequestWithContext(ctx, method, c.target.String(), bytes.NewReader(body))
	if err != nil {
		return nil, errInvalid
	}
	asked.Header = c.headers.Clone()
	if accept != "" {
		asked.Header.Set("Accept", accept)
	}
	if len(body) > 0 {
		asked.Header.Set("Content-Type", jsonType)
	}
	if c.session != "" {
		asked.Header.Set(sessionHeader, c.session)
	}
	answer, err := c.client.Do(asked)
	if err != nil {
		return nil, broken(ctx, err)
	}
	if answer.StatusCode < 200 || answer.StatusCode > 299 {
		_ = answer.Body.Close()
		return nil, statusError(answer.StatusCode)
	}
	return answer, nil
}

// broken is why reading from a server failed.
func broken(ctx context.Context, err error) error {
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, bufio.ErrTooLong):
		return errInvalid
	}
	return errUnreachable
}

func mediaType(answer *http.Response) string {
	kind, _, _ := mime.ParseMediaType(answer.Header.Get("Content-Type"))
	return kind
}

func (c *webChannel) send(ctx context.Context, sent message) error {
	body, err := json.Marshal(sent)
	if err != nil {
		return errInvalid
	}
	answer, err := c.do(ctx, http.MethodPost, jsonType+", "+eventStreamType, body)
	if err != nil {
		return err
	}
	defer answer.Body.Close()
	if c.stream != nil {
		return nil
	}
	if id := answer.Header.Get(sessionHeader); c.session == "" && len(id) <= maxSession {
		c.session = id
	}
	switch mediaType(answer) {
	case jsonType:
		data, err := io.ReadAll(io.LimitReader(answer.Body, maxMessage+1))
		if err != nil {
			return broken(ctx, err)
		}
		if len(bytes.TrimSpace(data)) == 0 {
			return nil
		}
		if len(data) > maxMessage {
			return errInvalid
		}
		messages, err := readMessages(data)
		c.queue = append(c.queue, messages...)
		return err
	case eventStreamType:
		// The stream may stay open after the answer.
		events := newEvents(answer.Body)
		for {
			next, err := events.next()
			switch {
			case err == io.EOF && sent.Method != "" && len(sent.ID) > 0:
				return errInvalid
			case err == io.EOF:
				return nil
			case err != nil:
				return broken(ctx, err)
			case next.kind != "message":
				continue
			}
			messages, err := readMessages(next.data)
			c.queue = append(c.queue, messages...)
			if err != nil || slices.ContainsFunc(messages, func(m message) bool { return m.answers(&sent) }) {
				return err
			}
		}
	}
	return nil
}

func (c *webChannel) receive(ctx context.Context) (message, error) {
	for {
		if len(c.queue) > 0 {
			next := c.queue[0]
			c.queue = c.queue[1:]
			return next, nil
		}
		if c.stream == nil {
			return message{}, errInvalid
		}
		next, err := c.nextEvent(ctx)
		if err != nil {
			return message{}, err
		}
		if next.kind == "message" {
			if c.queue, err = readMessages(next.data); err != nil {
				return message{}, err
			}
		}
	}
}

func (c *webChannel) nextEvent(ctx context.Context) (event, error) {
	select {
	case next, ok := <-c.stream:
		if !ok {
			return event{}, errUnreachable
		}
		return next, nil
	case <-ctx.Done():
		return event{}, ctx.Err()
	}
}

// openStream opens the stream of the older transport, which lasts as long as ctx, and waits for the
// address to post to until startup ends. It answers the step that failed.
func (c *webChannel) openStream(ctx, startup context.Context) (step string, err error) {
	ctx, cancel := context.WithCancel(ctx)
	unbound := context.AfterFunc(startup, cancel)
	defer unbound()
	answer, err := c.do(ctx, http.MethodGet, eventStreamType, nil)
	if err != nil {
		if startup.Err() != nil {
			err = startup.Err()
		}
		return stepConnect, err
	}
	if mediaType(answer) != eventStreamType {
		_ = answer.Body.Close()
		return stepEndpoint, errInvalid
	}
	stream := make(chan event)
	c.stream = stream
	go func() {
		defer cancel()
		defer close(stream)
		defer answer.Body.Close()
		events := newEvents(answer.Body)
		for {
			next, err := events.next()
			if err != nil {
				return
			}
			select {
			case stream <- next:
			case <-ctx.Done():
				return
			}
		}
	}()
	for {
		next, err := c.nextEvent(startup)
		if err != nil {
			return stepEndpoint, err
		}
		if next.kind != "endpoint" {
			continue
		}
		endpoint, err := c.target.Parse(strings.TrimSpace(string(next.data)))
		if err != nil || endpoint.Scheme != c.target.Scheme || !strings.EqualFold(endpoint.Host, c.target.Host) {
			return stepEndpoint, errInvalid
		}
		c.target = endpoint
		return "", nil
	}
}

// end ends the session the server opened.
func (c *webChannel) end(ctx context.Context) {
	if c.session == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), endSession)
	defer cancel()
	if answer, err := c.do(ctx, http.MethodDelete, "", nil); err == nil {
		_ = answer.Body.Close()
	}
}

// event is one of an event stream.
type event struct {
	kind string
	data []byte
}

type events struct{ lines *bufio.Scanner }

func newEvents(from io.Reader) *events {
	lines := bufio.NewScanner(from)
	lines.Buffer(nil, maxMessage)
	return &events{lines}
}

// next is the next event that has data, io.EOF after the last.
func (e *events) next() (event, error) {
	var kind string
	var data [][]byte
	size := 0
	for e.lines.Scan() {
		line := e.lines.Bytes()
		if len(line) == 0 {
			if data != nil {
				return event{firstOf(kind, "message"), bytes.Join(data, []byte("\n"))}, nil
			}
			kind = ""
			continue
		}
		field, value, _ := bytes.Cut(line, []byte(":"))
		value = bytes.TrimPrefix(value, []byte(" "))
		switch string(field) {
		case "event":
			kind = string(value)
		case "data":
			if size += len(value); size > maxMessage {
				return event{}, bufio.ErrTooLong
			}
			data = append(data, bytes.Clone(value))
		}
	}
	if err := e.lines.Err(); err != nil {
		return event{}, err
	}
	return event{}, io.EOF
}
