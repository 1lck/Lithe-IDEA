package main

import (
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"time"

	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

const (
	pluginID  = "dev.lithe.dependencies"
	inventory = "dependencies.inventory"
	update    = "dependencies.update"
	maxIPC    = 256 << 10
	maxRows   = 256
	maxOwners = 8
	budget    = 10 * time.Second
)

func main() { os.Exit(backend().Listen()) }

func backend() *lithe.Backend {
	b := lithe.NewBackend(pluginID).Version("0.1.1")
	for _, name := range []string{"dependencies.list", "dependencies.check"} {
		if err := b.Function(name, func(params json.RawMessage, call *lithe.Context) (any, error) {
			call.SuppressSuccessDiagnostics()
			deadline := lithe.NewCancellation()
			timer := time.AfterFunc(budget, deadline.Cancel)
			defer timer.Stop()
			// A native view operation is not a Core relay parent. Context.Host
			// would inject its operationID. Restore cancellation explicitly.
			host := b.Handle().Host().WithCancellation(call.Cancellation()).WithCancellation(deadline)
			r := request{functions: host.Functions(), cancelled: call.CheckCancelled, deadline: time.Now().Add(budget), expired: deadline.IsCancelled}
			return r.run(name, params, call.WorkspaceContext(), call.Caller() != nil)
		}); err != nil {
			panic(err)
		}
	}
	return b
}

type functions interface {
	Providers(string) (json.RawMessage, error)
	Invoke(lithe.WorkspaceContext, any) (json.RawMessage, error)
}

type request struct {
	functions functions
	workspace lithe.WorkspaceContext
	cancelled func() error
	deadline  time.Time
	expired   func() bool
	stop      error
}

var nativeKey = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (r *request) run(name string, params json.RawMessage, workspace *lithe.WorkspaceContext, relay bool) (any, error) {
	if err := r.cancelled(); err != nil {
		return nil, err
	}
	var input map[string]json.RawMessage
	valid := !relay && len(params) <= maxIPC && json.Unmarshal(params, &input) == nil && input != nil
	if workspace != nil {
		r.workspace = *workspace
	}
	var value any
	if name == "dependencies.list" {
		switch {
		case !valid || len(input) != 0:
			return empty("unavailable"), nil
		case workspace == nil:
			return empty("noProject"), nil
		}
		value, _ = r.collect("")
	} else {
		var key string
		if !valid || len(input) != 2 || string(input["confirmed"]) != "true" || json.Unmarshal(input["lookup"], &key) != nil {
			return outcome("denied"), nil
		}
		if !nativeKey.MatchString(key) {
			return outcome("unsupported"), nil
		}
		if workspace == nil {
			return outcome("stale"), nil
		}
		value = r.check(key)
	}
	if r.stop != nil {
		return nil, r.stop
	}
	if err := r.cancelled(); err != nil {
		return nil, err
	}
	return value, nil
}

func (r *request) ready() bool {
	if r.stop == nil {
		r.stop = r.cancelled()
	}
	return r.stop == nil && !r.expired() && time.Until(r.deadline) >= time.Millisecond
}

func code(err error) string {
	var coded interface{ Code() string }
	if errors.As(err, &coded) {
		return coded.Code()
	}
	return ""
}

func (r *request) accept(raw json.RawMessage, err error) bool {
	if !r.ready() {
		return false
	}
	if errors.Is(err, lithe.ErrCancelled) || code(err) == "plugin.host.cancelled" || code(err) == "sdk.call.cancelled" {
		r.stop = lithe.ErrCancelled
	}
	return err == nil && len(raw) <= maxIPC
}

func (r *request) invoke(owner, id string, params map[string]any) (json.RawMessage, error) {
	if !r.ready() {
		return nil, errors.New("relay stopped")
	}
	limit := int64(1500)
	if id == update {
		limit = 6000
	}
	raw, err := r.functions.Invoke(r.workspace, map[string]any{
		"pluginID": owner, "functionID": id, "params": params,
		"timeoutMilliseconds": max(1, min(limit, time.Until(r.deadline).Milliseconds())),
	})
	var reply struct{ Value json.RawMessage }
	if !r.accept(raw, err) || json.Unmarshal(raw, &reply) != nil || len(reply.Value) == 0 || reply.Value[0] != '{' {
		if err == nil {
			err = errors.New("invalid relay response")
		}
		return nil, err
	}
	return reply.Value, nil
}
