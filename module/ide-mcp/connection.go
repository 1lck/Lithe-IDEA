package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

const maxRequest = 64 << 10
const callTimeout = 12 * time.Second

type reference struct {
	ID         string `json:"contextID"`
	Generation uint64 `json:"generation"`
}

type workspace struct {
	reference
	Name string
	Root string
}

type host interface {
	methods() (map[string]bool, error)
	call(context.Context, string, object) (json.RawMessage, error)
}

type grants struct {
	Configure bool `json:"configure"`
	Execute   bool `json:"execute"`
}

type descriptor struct {
	Port  int    `json:"port"`
	Token string `json:"token"`
}

type connection struct {
	workspace    workspace
	host         host
	tools        []tool
	path         string
	lock         *os.File
	server       *http.Server
	key          string
	lease        string
	done         chan struct{}
	once         sync.Once
	mu           sync.Mutex
	grants       grants
	closedCtx    context.Context
	closedCancel context.CancelFunc
	grantCtx     context.Context
	grantCancel  context.CancelFunc
	slots        chan struct{}
}

// The descriptor and lock live under the private state directory assigned by
// the host. No credential is placed in the client configuration or arguments.
func openConnection(state string, ws workspace, h host) (*connection, error) {
	if !filepath.IsAbs(state) || !filepath.IsAbs(ws.Root) || ws.ID == "" || ws.Generation == 0 {
		return nil, errors.New("missing workspace")
	}
	methods, err := h.methods()
	if err != nil {
		return nil, err
	}
	var tools []tool
	for _, t := range inventory() {
		if t.method == "" || methods[t.method] {
			tools = append(tools, t)
		}
	}
	if len(tools) < 2 {
		return nil, errors.New("workspace services unavailable")
	}
	dir := filepath.Join(state, "connections")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	base := filepath.Join(dir, fmt.Sprintf("%x", sha256.Sum256([]byte(filepath.Clean(ws.Root)))))
	lock, err := os.OpenFile(base+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = lockDescriptor(lock); err != nil {
		lock.Close()
		return nil, err
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		lock.Close()
		return nil, err
	}
	var key [32]byte
	if _, err = rand.Read(key[:]); err != nil {
		listener.Close()
		lock.Close()
		return nil, err
	}
	var leaseID string
	if methods["workspace/retain"] {
		leaseCtx, cancelLease := context.WithTimeout(context.Background(), 5*time.Second)
		raw, leaseErr := h.call(leaseCtx, "workspace/retain", object{"context": ws.reference})
		cancelLease()
		if leaseErr != nil {
			listener.Close()
			lock.Close()
			return nil, leaseErr
		}
		var leased struct {
			SubscriptionID string `json:"subscriptionID"`
		}
		if err := json.Unmarshal(raw, &leased); err != nil || leased.SubscriptionID == "" {
			listener.Close()
			lock.Close()
			return nil, errors.New("invalid workspace lease")
		}
		leaseID = leased.SubscriptionID
	}
	closedCtx, closedCancel := context.WithCancel(context.Background())
	grantCtx, grantCancel := context.WithCancel(closedCtx)
	c := &connection{workspace: ws, host: h, tools: tools, path: base + ".json", lock: lock, done: make(chan struct{}), key: hex.EncodeToString(key[:]), lease: leaseID, closedCtx: closedCtx, closedCancel: closedCancel, grantCtx: grantCtx, grantCancel: grantCancel, slots: make(chan struct{}, 8)}
	c.server = &http.Server{Handler: c, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: callTimeout + time.Second, IdleTimeout: 10 * time.Second, MaxHeaderBytes: 8 << 10}
	if err = writeDescriptor(c.path, descriptor{listener.Addr().(*net.TCPAddr).Port, c.key}); err != nil {
		if leaseID != "" {
			disposeCtx, cancelDispose := context.WithTimeout(context.Background(), 2*time.Second)
			_, _ = h.call(disposeCtx, "subscriptions/dispose", object{"subscriptionID": leaseID})
			cancelDispose()
		}
		grantCancel()
		closedCancel()
		listener.Close()
		lock.Close()
		return nil, err
	}
	go func() {
		defer close(c.done)
		if err := c.server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			c.revoke()
		}
	}()
	return c, nil
}

func writeDescriptor(path string, d descriptor) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "connection-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	writeErr := json.NewEncoder(tmp).Encode(d)
	if err := errors.Join(writeErr, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func (c *connection) clientConfiguration(program string, textOnly bool) string {
	args := []string{"-connection", c.path}
	if textOnly {
		args = append(args, "-format", "text")
	}
	b, _ := json.Marshal(object{"mcpServers": object{"lithe": object{"command": program, "args": args}}})
	return string(b)
}

func (c *connection) revoke() {
	c.once.Do(func() {
		c.mu.Lock()
		c.closedCancel()
		c.mu.Unlock()
		if c.lease != "" {
			disposeCtx, cancelDispose := context.WithTimeout(context.Background(), 2*time.Second)
			_, _ = c.host.call(disposeCtx, "subscriptions/dispose", object{"subscriptionID": c.lease})
			cancelDispose()
		}
		_ = os.Remove(c.path)
		_ = c.server.Close()
		_ = c.lock.Close()
	})
}

func (c *connection) close() {
	c.revoke()
	select {
	case <-c.done:
	case <-time.After(2 * time.Second):
	}
}

// Invalidate queued mutating work from the preceding grant set without
// cancelling concurrent read-only queries. A launch the IDE already accepted
// remains owned by the IDE and is never replayed.
func (c *connection) allow(g grants) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closedCtx.Err() != nil || c.grants == g {
		return
	}
	c.grantCancel()
	c.grantCtx, c.grantCancel = context.WithCancel(c.closedCtx)
	c.grants = g
}

func (c *connection) snapshot() (context.Context, context.Context, grants) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closedCtx, c.grantCtx, c.grants
}

type call struct {
	Name      string `json:"name"`
	Arguments object `json:"arguments"`
}

func failure(code string) object { return object{"error": object{"code": code}} }

func hostFailureCode(err error) string {
	var code string
	var sdk *lithe.SdkError
	if errors.As(err, &sdk) {
		code = sdk.Code()
	} else if coded, ok := err.(interface{ Code() string }); ok {
		code = coded.Code()
	}
	switch code {
	case "plugin.host.contextExpired", lithe.CodeSessionClosed:
		return "WORKSPACE_CLOSED"
	case "plugin.host.permissionDenied":
		return "PERMISSION_DENIED"
	}
	return "OPERATION_FAILED"
}

func (c *connection) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != "/call" || r.Header.Get("Origin") != "" ||
		subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+c.key)) != 1 {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	default:
		http.Error(w, "Busy", http.StatusTooManyRequests)
		return
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequest))
	decoder.DisallowUnknownFields()
	decoder.UseNumber()
	var req call
	if decoder.Decode(&req) != nil || decoder.Decode(&struct{}{}) != io.EOF {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	reply := c.invoke(r.Context(), req)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	data, err := json.Marshal(reply)
	if err != nil || len(data) > 256<<10 {
		data, _ = json.Marshal(failure("RESULT_TOO_LARGE"))
	}
	_, _ = w.Write(data)
}

func (c *connection) invoke(parent context.Context, req call) any {
	closedCtx, grantCtx, g := c.snapshot()
	if closedCtx.Err() != nil {
		return failure("WORKSPACE_CLOSED")
	}
	if req.Name == "tools/list" {
		list := make([]object, 0, len(c.tools))
		for _, t := range c.tools {
			list = append(list, t.schema())
		}
		return object{"tools": list, "ttlMs": 0, "cacheScope": "private"}
	}
	for _, t := range c.tools {
		if t.name != req.Name {
			continue
		}
		if t.grant == execute && !g.Execute || t.grant == configure && !g.Configure {
			return failure("PERMISSION_DENIED")
		}
		if !t.valid(req.Arguments) {
			return failure("INVALID_ARGUMENTS")
		}
		if t.method == "" {
			names := make([]string, 0, len(c.tools))
			for _, available := range c.tools {
				names = append(names, available.name)
			}
			return object{"workspaceKey": c.workspace.ID, "name": c.workspace.Name, "permissions": g, "tools": names}
		}
		scope := closedCtx
		if t.grant != read {
			scope = grantCtx
		}
		ctx, cancel := context.WithTimeout(parent, callTimeout)
		defer cancel()
		stop := context.AfterFunc(scope, cancel)
		defer stop()
		if closedCtx.Err() != nil {
			return failure("WORKSPACE_CLOSED")
		}
		if scope.Err() != nil {
			return failure("PERMISSION_DENIED")
		}
		raw, err := c.host.call(ctx, t.method, t.params(req.Arguments, c.workspace.reference))
		if closedCtx.Err() != nil {
			return failure("WORKSPACE_CLOSED")
		}
		if scope.Err() != nil {
			return failure("PERMISSION_DENIED")
		}
		if ctx.Err() != nil {
			return failure("TIMEOUT")
		}
		if err != nil {
			return failure(hostFailureCode(err))
		}
		if len(raw) > 256<<10 || !json.Valid(raw) || !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) {
			return failure("INVALID_RESPONSE")
		}
		return raw
	}
	return failure("NOT_SUPPORTED")
}
