package main

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

type fakeNetwork struct {
	calls []any
	ctx   lithe.WorkspaceContext
	reply json.RawMessage
	err   error
}

func (n *fakeNetwork) Request(ctx lithe.WorkspaceContext, p any) (json.RawMessage, error) {
	n.calls = append(n.calls, p)
	n.ctx = ctx
	return n.reply, n.err
}

func reply(body string) json.RawMessage {
	b, _ := json.Marshal(body)
	return json.RawMessage(`{"status":200,"headers":{"content-type":["application/json"]},"encoding":"utf8","body":` + string(b) + `}`)
}

func confirmed(d declaration) json.RawMessage {
	return json.RawMessage(`{"lookup":"` + d.Lookup + `","confirmed":true}`)
}

func TestRegistryContracts(t *testing.T) {
	ws := &fakeWorkspace{t: t, files: map[string]string{
		"go.mod":            response("module local\nrequire github.com/Org/lib/v2 v2.2.0 // indirect\n"),
		"go.sum":            response("github.com/Org/lib/v2 v2.10.0 h1:dummy"),
		"package.json":      response(`{"dependencies":{"@scope/pkg":"^1.1.0"}}`),
		"package-lock.json": response(`{"lockfileVersion":3,"packages":{"node_modules/@scope/pkg":{"version":"1.2.3"}}}`),
	}}
	ctx, _ := lithe.NewWorkspaceContext("window", 1)
	stop := context.Background().Err
	rows := load(ws, ctx, stop).Rows
	if len(rows) != 2 || rows[0].Locked != "" || strings.Contains(strings.Join(ws.reads, " "), "go.sum") {
		t.Fatal(rows, ws.reads)
	}
	for i, tc := range []struct{ url, body, want string }{
		{"https://proxy.golang.org/github.com/!org/lib/v2/@v/list", "v2.10.0\nv2.9.0\nv3.0.0\nv2.11.0-beta.1\n", `{"latest":"v2.10.0","suggested":"","status":"minor","strategy":"parent"}`},
		{"https://registry.npmjs.org/@scope%2Fpkg/latest", `{"name":"@scope/pkg","version":"1.2.10","dist":{"tarball":"https://ignored.invalid"}}`, `{"latest":"1.2.10","suggested":"1.2.10","status":"patch","strategy":"lock"}`},
	} {
		n := &fakeNetwork{reply: reply(tc.body)}
		got, err := checkOne(confirmed(rows[i]), ctx, ws, n, stop)
		b, _ := json.Marshal(got)
		want := []any{map[string]any{"url": tc.url, "method": "GET", "timeoutMilliseconds": 5000, "maximumResponseBytes": 131072}}
		if err != nil || string(b) != tc.want || !reflect.DeepEqual(want, n.calls) || !reflect.DeepEqual(n.ctx, ctx) {
			t.Fatalf("%s %v %v", b, n.calls, err)
		}
	}
}

func TestCheckGatesAndCancellation(t *testing.T) {
	ws := &fakeWorkspace{t: t, files: map[string]string{"package.json": response(`{"dependencies":{"lib":"^1.0.0"}}`)}}
	ctx := lithe.WorkspaceContext{}
	stop := context.Background().Err
	params := confirmed(load(ws, ctx, stop).Rows[0])
	n := &fakeNetwork{}
	for _, bad := range []string{`{}`, strings.Replace(string(params), "true", "false", 1), strings.Replace(string(params), "true", `true,"url":"https://other.invalid"`, 1)} {
		if got, err := checkOne(json.RawMessage(bad), ctx, ws, n, stop); err != nil || got != outcome("denied") {
			t.Fatal(got, err)
		}
	}
	for _, file := range []string{`{"private":true,"dependencies":{"lib":"^1.0.0"}}`, `{"dependencies":{"lib":"1.0.0"}}`, `{"devDependencies":{"lib":"^1.0.0"}}`, `{}`} {
		ws.files["package.json"] = response(file)
		if got, err := checkOne(params, ctx, ws, n, stop); err != nil || got != outcome("stale") {
			t.Fatal(got, err)
		}
	}
	ws.files["package.json"] = response(`{"dependencies":{"lib":"^1.0.0"}}`)
	ws.files["package-lock.json"] = response(`{"lockfileVersion":1,"dependencies":{"lib":{"version":"1.0.1"}}}`)
	if got, err := checkOne(params, ctx, ws, n, stop); err != nil || got != outcome("stale") {
		t.Fatal(got, err)
	}
	delete(ws.files, "package-lock.json")
	ws.reads = nil
	_, err := checkOne(params, ctx, ws, n, func() error {
		if len(ws.reads) > 1 {
			return lithe.ErrCancelled
		}
		return nil
	})
	if err != lithe.ErrCancelled || len(n.calls) != 0 {
		t.Fatal(err, n.calls)
	}
	_, err = checkOne(params, ctx, ws, n, func() error {
		if len(n.calls) > 0 {
			return lithe.ErrCancelled
		}
		return nil
	})
	if err != lithe.ErrCancelled || len(n.calls) != 1 {
		t.Fatal(err, n.calls)
	}
	for code, want := range map[string]string{"permissionDenied": "denied", "timeout": "offline", "failed": "offline", "limitExceeded": "failed"} {
		n.err = lithe.NewPluginError("plugin.host."+code, "sensitive")
		if got, err := checkOne(params, ctx, ws, n, stop); err != nil || got != outcome(want) {
			t.Fatal(got, err)
		}
	}
}

type cancelledRead struct{ workspace }

func (w cancelledRead) ReadFile(lithe.WorkspaceContext, any) (json.RawMessage, error) {
	return nil, lithe.ErrCancelled
}

func TestHostCancellation(t *testing.T) {
	ws := &fakeWorkspace{t: t, files: map[string]string{"package.json": response(`{"dependencies":{"lib":"1.0.0"}}`)}}
	ctx := lithe.WorkspaceContext{}
	stop := context.Background().Err
	params := confirmed(load(ws, ctx, stop).Rows[0])
	n := &fakeNetwork{err: lithe.ErrCancelled}
	if _, err := checkOne(params, ctx, cancelledRead{ws}, n, stop); err != lithe.ErrCancelled || len(n.calls) != 0 {
		t.Fatal(err, n.calls)
	}
	if _, err := checkOne(params, ctx, ws, n, stop); err != lithe.ErrCancelled || len(n.calls) != 1 {
		t.Fatal(err, n.calls)
	}
}

func TestNoFabricatedVersion(t *testing.T) {
	d := declaration{Source: "package.json", Name: "lib", Version: "1.2.3"}
	for _, tc := range []struct {
		raw  json.RawMessage
		want string
	}{
		{json.RawMessage(`{"status":404}`), "notFound"}, {json.RawMessage(`{"status":403}`), "denied"},
		{json.RawMessage(`{"status":302}`), "failed"}, {json.RawMessage(`{"status":200,"encoding":"base64","body":"e30="}`), "failed"},
		{reply(`{"name":"other","version":"1.2.3"}`), "failed"}, {reply(`{"name":"lib","version":"1.2"}`), "failed"},
		{reply(`{"name":"lib","version":"1.3.0-rc.1"}`), "unknown"}, {reply(`{"name":"lib","version":"1.2.3"}` + strings.Repeat(" ", 131072)), "failed"},
	} {
		if got := interpret(d, tc.raw); got != outcome(tc.want) {
			t.Fatal(got)
		}
	}
	d = declaration{Source: "go.mod", Name: "github.com/org/lib", Version: "v1.2.3"}
	for text, status := range map[string]string{"v1.2.3\ngarbage": "failed", "v2.0.0\nv1.3.0-rc.1": "unknown", "": "unknown"} {
		if got := interpret(d, reply(text)); got != outcome(status) {
			t.Fatal(got)
		}
	}
}

func TestRootLocksAndPrivacy(t *testing.T) {
	ws := &fakeWorkspace{t: t, files: map[string]string{"package.json": response(`{"dependencies":{"lib":"^1.0.0"}}`)}}
	row := func() declaration { return load(ws, lithe.WorkspaceContext{}, context.Background().Err).Rows[0] }
	for v := 1; v <= 3; v++ {
		ws.files["package-lock.json"] = response(fmt.Sprintf(`{"lockfileVersion":%d,"dependencies":{"lib":{"version":"1.0.1"}},"packages":{"node_modules/lib":{"version":"1.0.2"},"node_modules/other/node_modules/lib":{"version":"1.0.3"}}}`, v))
		d := row()
		if d.Locked != []string{"", "1.0.1", "1.0.2", "1.0.2"}[v] || len(d.Lookup) != 64 {
			t.Fatal(d)
		}
	}
	for _, entry := range []string{`{"link":true}`, `{"version":"^1.0.0"}`, `{"version":"1.0.0","resolved":"https://registry.npmjs.org.example/private"}`} {
		ws.files["package-lock.json"] = response(`{"lockfileVersion":3,"packages":{"node_modules/lib":` + entry + `}}`)
		if d := row(); d.Lookup != "" || d.Reason == "" || d.Locked != "" && !strings.Contains(entry, "resolved") {
			t.Fatal(d)
		}
	}
	delete(ws.files, "package-lock.json")
	for _, spec := range []string{"workspace:*", "file:../internal", "git+ssh://host/local", "npm:alias@1"} {
		ws.files["package.json"] = response(`{"dependencies":{"lib":"` + spec + `"}}`)
		if d := row(); d.Lookup != "" || d.Reason != "private" {
			t.Fatal(d)
		}
	}
	for _, version := range []string{"", " v1.0.0"} {
		ws.files["go.mod"] = response("module local\nrequire github.com/org/lib v1.0.0\nreplace github.com/org/lib" + version + " => ../local\n")
		if d := row(); d.Lookup != "" || d.Reason != "replaced" {
			t.Fatal(d)
		}
	}
}
