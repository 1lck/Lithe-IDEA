package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

var _ lithe.FunctionHandler = list

type fakeWorkspace struct {
	t       *testing.T
	folders string
	files   map[string]string
	reads   []string
}

func (w *fakeWorkspace) GetFolders(lithe.WorkspaceContext) (json.RawMessage, error) {
	if w.folders != "" {
		return json.RawMessage(w.folders), nil
	}
	return json.RawMessage(`{"folders":[{"rootID":"project"},{"rootID":"other"}]}`), nil
}

func (w *fakeWorkspace) ReadFile(_ lithe.WorkspaceContext, params any) (json.RawMessage, error) {
	r := params.(map[string]any)["resource"].(map[string]string)
	if r["rootID"] != "project" {
		w.t.Fatal("unexpected workspace root")
	}
	w.reads = append(w.reads, r["path"])
	file, ok := w.files[r["path"]]
	if !ok {
		return nil, lithe.NewPluginError("plugin.host.notFound", "missing")
	}
	return json.RawMessage(file), nil
}

func response(text string) string {
	b, _ := json.Marshal(text)
	return `{"isTruncated":false,"text":` + string(b) + `}`
}

func assertJSON(t *testing.T, data snapshot, want string) {
	t.Helper()
	b, err := json.Marshal(data)
	if err != nil || string(b) != want {
		t.Fatalf("got %s (%v), want %s", b, err, want)
	}
}

func TestListAndRefresh(t *testing.T) {
	ws := &fakeWorkspace{t: t, files: map[string]string{
		"go.mod":       response("module example.org/app\nrequire example.org/lib v1.3.5\n"),
		"package.json": response(`{"devDependencies":{"tool":"^2.0.0"}}`),
	}}
	ctx, _ := lithe.NewWorkspaceContext("window", 1)
	assertJSON(t, load(ws, ctx, context.Background().Err), `{"rows":[{"name":"example.org/lib","version":"v1.3.5","kind":"direct","source":"go.mod","locked":"","lookup":"","reason":"private"},{"name":"tool","version":"^2.0.0","kind":"dev","source":"package.json","locked":"","lookup":"9fa37dcb88f5cd1de4c0aa10a8f79138bcbd75b4499e86a6b316568f7452f6e9","reason":""}],"issue":"","warnings":[],"limited":false}`)
	ws.files["go.mod"] = response("module example.org/app\n")
	ws.files["package.json"] = response(`{}`)
	assertJSON(t, load(ws, ctx, context.Background().Err), `{"rows":[],"issue":"","warnings":[],"limited":false}`)
	if !slices.Equal(ws.reads, []string{"go.mod", "package.json", "package-lock.json", "go.mod", "package.json"}) {
		t.Fatal(ws.reads)
	}
}

func TestWorkspaceIssues(t *testing.T) {
	for folders, issue := range map[string]string{`{"folders":[]}`: "noProject", `{}`: "unavailable", `{"folders":[{}]}`: "unavailable"} {
		ws := &fakeWorkspace{t: t, folders: folders}
		assertJSON(t, load(ws, lithe.WorkspaceContext{}, context.Background().Err), `{"rows":[],"issue":"`+issue+`","warnings":[],"limited":false}`)
		if len(ws.reads) != 0 {
			t.Fatal(ws.reads)
		}
	}
}

func TestPartialFailureAndRedaction(t *testing.T) {
	for _, bad := range []string{response("not a module\n"), `{"isTruncated":true,"text":"module a"}`, `{"base64":"AA=="}`, response("module a\n" + strings.Repeat(" ", 128<<10))} {
		ws := &fakeWorkspace{t: t, files: map[string]string{
			"go.mod":       bad,
			"package.json": response(`{"peerDependencies":{"lib":"file:../private"},"optionalDependencies":{"tool":"*"}}`),
		}}
		assertJSON(t, load(ws, lithe.WorkspaceContext{}, context.Background().Err), `{"rows":[{"name":"lib","version":"[redacted]","kind":"peer","source":"package.json","locked":"","lookup":"","reason":"private"},{"name":"tool","version":"*","kind":"optional","source":"package.json","locked":"","lookup":"74fb104aabefea63f049d3f05acba68eb4f1ecdeaa4080bb930a834ce102d18d","reason":""}],"issue":"manifestUnavailable","warnings":["go.mod"],"limited":false}`)
	}
}

func TestListBounds(t *testing.T) {
	for _, count := range []int{255, 256} {
		deps := make(map[string]string)
		for i := range count {
			deps[fmt.Sprintf("lib%d", i)] = "*"
		}
		manifest, _ := json.Marshal(map[string]any{"dependencies": deps})
		ws := &fakeWorkspace{t: t, files: map[string]string{
			"go.mod":       response("module example.org/app\nrequire example.org/lib v1.2.3 // indirect\n"),
			"package.json": response(string(manifest)),
		}}
		data := load(ws, lithe.WorkspaceContext{}, context.Background().Err)
		if len(data.Rows) != 256 || data.Limited != (count+1 > 256) || data.Rows[0].Kind != "indirect" {
			t.Fatalf("%d declarations: rows=%d limited=%t", count+1, len(data.Rows), data.Limited)
		}
	}
	if got := cell("a\n\u202e" + strings.Repeat("字", 1200)); utf8.RuneCountInString(got) != 1024 || !strings.HasPrefix(got, "a��") || !strings.HasSuffix(got, "…") {
		t.Fatal("invalid display text")
	}
}

func TestCancellationStopsFurtherReads(t *testing.T) {
	ws := &fakeWorkspace{t: t}
	load(ws, lithe.WorkspaceContext{}, func() error {
		if len(ws.reads) > 0 {
			return context.Canceled
		}
		return nil
	})
	if !slices.Equal(ws.reads, []string{"go.mod"}) {
		t.Fatal(ws.reads)
	}
}
