package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

type stub struct {
	t         *testing.T
	ws        lithe.WorkspaceContext
	exports   map[string]map[string]int
	pages     map[string]json.RawMessage
	fail      map[string]error
	calls     int
	updates   []string
	cancel    *lithe.Cancellation
	updateRaw json.RawMessage
}

func encoded(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

func sample() row {
	return row{Name: "例", Version: "1", Source: "file", Kind: "direct", Ecosystem: "demo", Provider: "forged", Lookup: "opaque:共享"}
}

func fixture(t *testing.T, owners ...string) *stub {
	w, _ := lithe.NewWorkspaceContext("ws", 1)
	f := &stub{t: t, ws: w, exports: map[string]map[string]int{inventory: {}, update: {}}, pages: map[string]json.RawMessage{}, fail: map[string]error{}, cancel: lithe.NewCancellation()}
	for _, owner := range owners {
		f.exports[inventory][owner], f.exports[update][owner] = 1, 1
		f.pages[owner] = encoded(snapshot{Rows: []row{sample()}})
	}
	f.updateRaw = encoded(result{Latest: "2", Status: "major", Strategy: "review", Advice: "需评估"})
	return f
}

func (f *stub) Providers(id string) (json.RawMessage, error) {
	f.calls++
	providers := []any{}
	for owner, version := range f.exports[id] {
		providers = append(providers, map[string]any{"pluginID": owner, "version": version})
	}
	return encoded(map[string]any{"providers": providers}), f.fail[id]
}

func (f *stub) Invoke(ws lithe.WorkspaceContext, call any) (json.RawMessage, error) {
	f.calls++
	c := call.(map[string]any)
	owner, id := c["pluginID"].(string), c["functionID"].(string)
	if ws != f.ws || len(c) != 4 || f.exports[id][owner] != 1 || c["timeoutMilliseconds"].(int64) <= 0 || c["timeoutMilliseconds"].(int64) > 6000 {
		f.t.Fatalf("unexpected relay: %v %v", ws, c)
	}
	params := c["params"].(map[string]any)
	raw := f.pages[owner]
	if id == update {
		if len(params) != 2 || params["confirmed"] != true || params["lookup"] != sample().Lookup {
			f.t.Fatal(params)
		}
		f.updates = append(f.updates, owner)
		raw = f.updateRaw
	} else if len(params) != 0 {
		f.t.Fatal(params)
	}
	return json.RawMessage(`{"value":` + string(raw) + `}`), f.fail[owner+id]
}

func (f *stub) request() *request {
	return &request{functions: f, deadline: time.Now().Add(budget), expired: func() bool { return false }, cancelled: f.cancel.Check}
}

func (f *stub) list() snapshot {
	v, err := f.request().run("dependencies.list", json.RawMessage(`{}`), &f.ws, false)
	if err != nil {
		f.t.Fatal(err)
	}
	return v.(snapshot)
}

func (f *stub) check(key string) result {
	v, err := f.request().run("dependencies.check", encoded(map[string]any{"lookup": key, "confirmed": true}), &f.ws, false)
	if err != nil {
		f.t.Fatal(err)
	}
	return v.(result)
}

func TestDiscoveryAndPartialFailure(t *testing.T) {
	f := fixture(t)
	if s := f.list(); s.Issue != "noProvider" || s.Rows == nil || s.Warnings == nil || f.calls != 1 {
		t.Fatal(s)
	}
	f = fixture(t, "a", "b", "c", "d")
	f.exports[inventory]["a"] = 2
	f.exports[update]["b"] = 2
	delete(f.exports[update], "c")
	f.fail["d"+inventory] = errors.New("uninstalled")
	s := f.list()
	if len(s.Rows) != 2 || s.Rows[0].Lookup != "" || s.Rows[1].Lookup != "" || len(s.Warnings) == 0 {
		t.Fatal(s)
	}
	f.fail[update] = errors.New("unavailable")
	if len(f.list().Rows) != 2 {
		t.Fatal("lost inventory")
	}
	f.fail[inventory] = errors.New("unavailable")
	if f.list().Issue != "unavailable" {
		t.Fatal("missing discovery failure")
	}
}

func TestRoutingAndStaleSnapshot(t *testing.T) {
	f := fixture(t, "b", "a")
	a, b := f.list().Rows[0], f.list().Rows[1]
	if a.Provider != "a" || b.Provider != "b" || !nativeKey.MatchString(b.Lookup) || a.Lookup == b.Lookup {
		t.Fatal(a, b)
	}
	if v := f.check(b.Lookup); v.Advice != "需评估" || v.Status != "major" || fmt.Sprint(f.updates) != "[b]" {
		t.Fatal(v, f.updates)
	}
	f.ws, _ = lithe.NewWorkspaceContext("ws", 2)
	if f.check(b.Lookup).Status != "stale" {
		t.Fatal("generation reused")
	}
	f.ws, _ = lithe.NewWorkspaceContext("ws", 1)
	d := sample()
	d.Locked = "2"
	f.pages["b"] = encoded(snapshot{Rows: []row{d}})
	if f.check(b.Lookup).Status != "stale" {
		t.Fatal("stale lock reused")
	}
	delete(f.exports[inventory], "b")
	delete(f.exports[update], "b")
	if f.check(b.Lookup).Status != "stale" || len(f.updates) != 1 {
		t.Fatal(f.updates)
	}
	f.fail["a"+update] = errors.New("uninstalled during check")
	if f.check(a.Lookup).Status != "unavailable" {
		t.Fatal("lost provider")
	}
}

func TestRejectBadInputs(t *testing.T) {
	f := fixture(t, "a")
	for _, input := range []string{`null`, `[]`, `{}`, `{"lookup":"abc","confirmed":true}`, `{"lookup":"KEY","confirmed":false}`, `{"lookup":"KEY","confirmed":true,"provider":"a"}`, `{"lookup":"KEY","confirmed":true,"lookup2":"x"}`} {
		v, _ := f.request().run("dependencies.check", json.RawMessage(strings.ReplaceAll(input, "KEY", strings.Repeat("a", 64))), &f.ws, false)
		if v.(result).Status != "denied" && v.(result).Status != "unsupported" {
			t.Fatal(v)
		}
	}
	f.check(strings.Repeat("A", 64))
	f.request().run("dependencies.list", json.RawMessage(`{"provider":"a"}`), &f.ws, false)
	f.request().run("dependencies.list", json.RawMessage(`{}`), &f.ws, true)
	if f.calls != 0 {
		t.Fatal("unauthorized host calls")
	}
	rows := []row{sample(), sample(), sample(), sample(), sample()}
	rows[2].Lookup = strings.Repeat("中", 86)
	rows[3].Lookup, rows[3].Reason = "blocked", "private"
	rows[4].Name = "bad\x00"
	f.pages["a"] = encoded(snapshot{Rows: rows})
	s := f.list()
	if len(s.Rows) != 4 || strings.Contains(string(encoded(s)), "opaque") {
		t.Fatal(s)
	}
	for _, d := range s.Rows {
		if d.Lookup != "" {
			t.Fatal(d)
		}
	}
}

func TestUpdateRevalidationAndCancellation(t *testing.T) {
	f := fixture(t, "a")
	key := f.list().Rows[0].Lookup
	f.exports[update]["a"] = 2
	if f.check(key).Status != "stale" || len(f.updates) != 0 {
		t.Fatal("called incompatible update")
	}
	f.exports[update]["a"] = 1
	f.fail["a"+update] = lithe.ErrCancelled
	params := encoded(map[string]any{"lookup": key, "confirmed": true})
	if _, err := f.request().run("dependencies.check", params, &f.ws, false); !errors.Is(err, lithe.ErrCancelled) {
		t.Fatal(err)
	}
	delete(f.fail, "a"+update)
	f.updateRaw = json.RawMessage(`{"status":"unknown","strategy":"none","extra":"` + strings.Repeat("x", maxIPC) + `"}`)
	if f.check(key).Status != "unavailable" {
		t.Fatal("oversize update accepted")
	}
}

func TestCancellationAndLimits(t *testing.T) {
	f := fixture(t, "a", "b")
	f.fail["a"+inventory] = lithe.ErrCancelled
	if _, err := f.request().run("dependencies.list", json.RawMessage(`{}`), &f.ws, false); !errors.Is(err, lithe.ErrCancelled) || f.calls != 3 {
		t.Fatal(err, f.calls)
	}
	f.cancel.Cancel()
	if _, err := f.request().run("dependencies.list", json.RawMessage(`{}`), &f.ws, false); !errors.Is(err, lithe.ErrCancelled) || f.calls != 3 {
		t.Fatal(err, f.calls)
	}
	f = fixture(t, "a", "b", "c", "d", "e", "f", "g", "h", "i")
	r := f.request()
	r.deadline = time.Now()
	r.run("dependencies.list", json.RawMessage(`{}`), &f.ws, false)
	if f.calls != 0 || !f.list().Limited || f.calls != maxOwners+2 {
		t.Fatal(f.calls)
	}
	for _, size := range []int{1, 1024} {
		var rows []row
		for i := range 130 {
			d := sample()
			d.Lookup, d.Version = fmt.Sprint(i), strings.Repeat("v", size)
			rows = append(rows, d)
		}
		f.pages["a"] = encoded(snapshot{Rows: rows})
		f.pages["b"] = f.pages["a"]
		s := f.list()
		if !s.Limited || len(encoded(s)) > maxIPC || len(s.Rows) > maxRows || size == 1 && len(s.Rows) != maxRows {
			t.Fatal(len(s.Rows), len(encoded(s)))
		}
	}
	f = fixture(t, "a")
	f.pages["a"] = json.RawMessage(strings.Repeat(" ", maxIPC) + `{"rows":[]}`)
	if f.list().Issue != "unavailable" {
		t.Fatal("oversize response accepted")
	}
}
