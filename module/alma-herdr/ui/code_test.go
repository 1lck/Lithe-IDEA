package ui

import (
	"strconv"
	"strings"
	"testing"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"

	"alma-herdr/core"
)

// spell names the class of every colored stretch of code, line by line.
func spell(language string, lines ...string) string {
	names := map[components.MarkdownCodeClass]string{
		components.CodeComment: "comment", components.CodeString: "string", components.CodeNumber: "number", components.CodeKeyword: "keyword",
		components.CodeFunction: "function", components.CodeVariable: "variable", components.CodeFlag: "flag", components.CodeKey: "key",
		components.CodeAdded: "added", components.CodeRemoved: "removed",
	}
	var state codeState
	var out []string
	for _, line := range lines {
		for _, r := range state.highlight(language, line, nil) {
			out = append(out, names[r.Class]+":"+line[r.Start:r.End])
		}
	}
	return strings.Join(out, " ")
}

func TestHighlight(t *testing.T) {
	for _, c := range []struct {
		language string
		code     []string
		want     string
	}{
		// A name is no keyword for having one in it.
		{"bash", []string{`head -40 cmd/components_gen.go | grep -n "go run"; echo new`},
			`function:head flag:-40 string:cmd/components_gen.go function:grep flag:-n string:"go run" function:echo string:new`},
		{"bash", []string{`FOO=1 BAR="a b" go test ./ui 2>&1 | tail -5 # the end`},
			`string:"a b" function:go string:test string:./ui string:2 string:1 function:tail flag:-5 comment:# the end`},
		{"bash", []string{`if [ -f x ]; then echo "$T"/base $HOME; fi`},
			`keyword:if function:[ flag:-f string:x string:] keyword:then function:echo string:"$T" string:/base variable:$HOME keyword:fi`},
		{"bash", []string{`python3 -c 'import sys`, `print(sys.argv)' && ls`},
			`function:python3 flag:-c string:'import sys string:print(sys.argv)' function:ls`},
		{"bash", []string{`cat > a.go <<'EOF'`, `if x { return }`, `EOF`, `gofmt a.go`},
			`function:cat string:a.go string:'EOF' string:EOF function:gofmt string:a.go`},
		{"bash", []string{`x=$(git rev-parse HEAD) # it's done`, `echo ok`},
			`function:git string:rev-parse string:HEAD comment:# it's done function:echo string:ok`},
		{"bash", []string{`docker run \`, `  --rm image`, `ls`}, `function:docker string:run flag:--rm string:image function:ls`},
		{"go", []string{`func (a *App) Run(n int) error { return a.go("hi", 42) // x`, `}`},
			`keyword:func function:Run keyword:return function:go string:"hi" number:42 comment:// x`},
		{"go", []string{"s := `one", "two` + t", "/* a", "b */ var x = nil"},
			"string:`one string:two` comment:/* a comment:b */ keyword:var number:nil"},
		{"py", []string{`def f(x): # y`, `    """doc`, `    end""" + 'a'`},
			`keyword:def function:f comment:# y string:"""doc string:    end""" string:'a'`},
		{"json", []string{`{"name": "x", "n": 3, "ok": true}`}, `key:"name" string:"x" key:"n" number:3 key:"ok" number:true`},
		{"yaml", []string{`on: push # c`, `url: https://a.b`}, `key:on comment:# c key:url`},
		{"diff", []string{`+a`, `-b`, ` c`}, `added:+a removed:-b`},
		{"text", []string{`if this is "prose"`}, ``},
	} {
		if got := spell(c.language, c.code...); got != c.want {
			t.Errorf("%s %q\n got %s\nwant %s", c.language, c.code, got, c.want)
		}
	}
}

func TestAddressesOfOutput(t *testing.T) {
	for line, want := range map[string]string{
		"  Local:   http://localhost:5173/":             "http://localhost:5173/",
		"(see https://example.com/a_(b)), then stop.":   "https://example.com/a_(b)",
		"listening on 10.0.0.111:8788.":                 "http://10.0.0.111:8788",
		"my.local:8788/x and [::1]:80":                  "http://my.local:8788/x http://[::1]:80",
		"app.py:3 0.0.0.0:8788 10.0.0.1:99999 12:30:15": "",
	} {
		var got []string
		for _, w := range addressesIn(line) {
			got = append(got, w.url)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%q opens %q, want %q", line, got, want)
		}
	}
}

func TestExpandTabs(t *testing.T) {
	for in, want := range map[string]string{"a\tb": "a       b", "\t\tx": strings.Repeat(" ", 16) + "x", "中\tb": "中      b", "ok  \t1s": "ok      1s", "plain": "plain"} {
		if got := expandTabs(in); got != want {
			t.Errorf("expandTabs(%q) = %q, want %q", in, got, want)
		}
	}
}

// openCommand opens a chat whose only step is a command that printed lines lines,
// with its detail unfolded.
func openCommand(t *testing.T, command string, lines int) (*App, *headless.Session, *paneState) {
	t.Helper()
	a := New(Options{Width: 900, Height: 700})
	t.Cleanup(a.Close)
	const id = "s-omp-hosts"
	store := a.Backend().(*DemoStore)
	run := call("run", 10, "Bash", "", map[string]any{"command": command})
	var out strings.Builder
	for i := range lines {
		out.WriteString("line " + strconv.Itoa(i) + "\n")
	}
	run.Tool.Summary, run.Tool.Result = "Run it", out.String()
	items := []core.ChatItem{at("u1", core.ItemUser, 0, "Run it."), run}
	for i := range 40 {
		items = append(items, at("a"+strconv.Itoa(i), core.ItemAssistant, 20+i, "Reply number "+strconv.Itoa(i)+"."))
	}
	store.mu.Lock()
	store.chats[id] = items
	store.mu.Unlock()
	a.SelectSession(id)
	ps := a.pane(id)
	ps.folds["steps:run"], ps.folds["tool:run"] = true, true
	ps.scrollToEnd = false
	sess, err := headless.Open(a.Config(), nil, headless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sess.Close() })
	settle(t, sess)
	return a, sess, ps
}

func TestACommandAndItsOutput(t *testing.T) {
	command := "cd /work && " + strings.Repeat("go test ./a/long/package/name ", 12)
	_, sess, ps := openCommand(t, command, 200)
	code, out := ps.monos["code:run"], ps.monos["result:run"]
	if code == nil || out == nil {
		t.Fatalf("the detail is not shown: %v", ps.monos)
	}
	// The command stays on one line, however long, and nothing of the output is cut.
	if len(code.lines) != 1 || code.lines[0] != strings.TrimSpace(command) {
		t.Fatalf("command shows as %q", code.lines)
	}
	if len(out.lines) != 200 {
		t.Fatalf("%d of 200 lines of output", len(out.lines))
	}
	first, ok := out.view.RowRect(0)
	if !ok {
		t.Fatal("the first line of the output is not in view")
	}
	from, to := out.view.Visible()
	if from != 0 || float32(to) > outputHeight/outputLine+2 {
		t.Fatalf("lines %d to %d show, want no more than fit in %v", from, to, outputHeight)
	}
	// The wheel moves the output first, and the chat once the output is at its end.
	wheel := func(delta float32) {
		if err := sess.Scroll(gfx.ScrollEvent{X: first.X + 20, Y: first.Y + 40, DeltaY: delta, Precise: true}); err != nil {
			t.Fatal(err)
		}
		settle(t, sess)
	}
	wheel(500)
	if from, _ := out.view.Visible(); from < 20 || ps.scroller.Offset != 0 {
		t.Fatalf("after the wheel line %d is at the top and the chat is at %v", from, ps.scroller.Offset)
	}
	wheel(1e5)
	if ps.scroller.Offset != 0 {
		t.Fatalf("one turn of the wheel went through the output to the chat: %v", ps.scroller.Offset)
	}
	wheel(120)
	if ps.scroller.Offset == 0 {
		t.Fatal("the chat does not scroll once the output is at its end")
	}
}

func TestOutputIsSelectedAndCopied(t *testing.T) {
	_, sess, ps := openCommand(t, "make", 3)
	out := ps.monos["result:run"]
	row, ok := out.view.RowRect(1)
	if !ok {
		t.Fatal("no output in view")
	}
	if err := sess.DoubleClick(row.X+10, row.Y+row.Height/2); err != nil {
		t.Fatal(err)
	}
	if got := out.view.Text(); got != "line" {
		t.Fatalf("a double click selected %q", got)
	}
}
