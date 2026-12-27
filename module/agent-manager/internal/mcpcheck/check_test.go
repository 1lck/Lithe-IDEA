package mcpcheck

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// serverMode makes the test program a server over its standard input and output instead.
const serverMode = "LITHE_TEST_MCP_SERVER"

func TestMain(m *testing.M) {
	if mode := os.Getenv(serverMode); mode != "" {
		serve(mode)
	}
	os.Exit(m.Run())
}

// plenty is a budget no test uses up unless it is broken.
var plenty = Budgets{Startup: 20 * time.Second, Call: 20 * time.Second}

const initialized = `{"protocolVersion":"2025-06-18","capabilities":{},"serverInfo":{"name":"docs","version":"1.2"}}`

func reply(id json.RawMessage, result string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":%s}`, id, result)
}

func refuse(id json.RawMessage, code int) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"error":{"code":%d,"message":"no"}}`, id, code)
}

func serve(mode string) {
	in := bufio.NewScanner(os.Stdin)
	next := func() (got message) {
		if !in.Scan() || json.Unmarshal(in.Bytes(), &got) != nil {
			os.Exit(9)
		}
		return got
	}
	first := next()
	switch mode {
	case "exit":
		fmt.Fprintln(os.Stderr, "no token")
		os.Exit(3)
	case "silent":
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	case "stubborn":
		time.Sleep(time.Hour)
	case "refuse":
		fmt.Println(refuse(first.ID, -32000))
		next()
	case "chatty":
		fmt.Fprint(os.Stderr, strings.Repeat("x", maxStderr), "\nthe end\n")
		fmt.Println("starting…")
		fmt.Println("{not json")
		fmt.Println(`{"jsonrpc":"2.0","method":"notifications/message"}`)
		fmt.Println(`{"jsonrpc":"2.0","id":"p","method":"ping"}`)
		if pong := next(); string(pong.ID) != `"p"` || string(pong.Result) != "{}" {
			os.Exit(8)
		}
	}
	fmt.Println(reply(first.ID, initialized))
	if next().Method != "notifications/initialized" {
		os.Exit(7)
	}
	fmt.Println(reply(next().ID, `{"tools":[{"name":"search","description":"Finds pages.\n\nMore."}]}`))
	_, _ = io.Copy(io.Discard, os.Stdin)
	os.Exit(0)
}

func checkMode(t *testing.T, mode string, budgets Budgets) (Report, int) {
	t.Helper()
	pid := 0
	report := Check(t.Context(), Server{Command: os.Args[0], Directory: t.TempDir(), Environment: map[string]string{serverMode: mode}},
		budgets, func(started int) { pid = started })
	return report, pid
}

func TestAStartedServerListsItsTools(t *testing.T) {
	report, pid := checkMode(t, "chatty", plenty)
	want := []agents.ServerTool{{Name: "search", Description: "Finds pages."}}
	if report.Result != agents.ServerCheckOK || !reflect.DeepEqual(report.Tools, want) || report.ToolCount != 1 ||
		*report.ServerInfo != (agents.ServerInfo{Name: "docs", Version: "1.2"}) || report.ProtocolVersion != protocolVersion || pid == 0 {
		t.Errorf("%+v", report.ServerCheck)
	}
	if !report.StderrCut || len(report.Stderr) != maxStderr || !strings.HasSuffix(string(report.Stderr), "the end\n") {
		t.Errorf("standard error of %d bytes, cut %v", len(report.Stderr), report.StderrCut)
	}
}

func TestHowAStartedServerFailsIsTold(t *testing.T) {
	short := Budgets{Startup: 300 * time.Millisecond, Call: time.Second}
	report, _ := checkMode(t, "exit", plenty)
	if report.Result != agents.ServerCheckExited || report.Step != stepInitialize || report.ExitCode == nil || *report.ExitCode != 3 || string(report.Stderr) != "no token\n" {
		t.Errorf("exit: %+v", report)
	}
	for _, mode := range []string{"silent", "stubborn"} {
		if report, _ = checkMode(t, mode, short); report.Result != agents.ServerCheckTimedOut || report.Step != stepInitialize || report.CleanupFailed {
			t.Errorf("%s: %+v", mode, report.ServerCheck)
		}
	}
	if report, _ = checkMode(t, "refuse", plenty); report.Result != agents.ServerCheckHandshakeFailed || report.RPCCode == nil || *report.RPCCode != -32000 {
		t.Errorf("refuse: %+v", report.ServerCheck)
	}
	report = Check(t.Context(), Server{Command: "no-such-program", Directory: t.TempDir()}, plenty, nil)
	if report.Result != agents.ServerCheckStartFailed || report.Step != stepStart || report.Reason != reasonNotFound {
		t.Errorf("missing: %+v", report.ServerCheck)
	}
}

func TestAProgramIsFoundOnThePathOfTheServer(t *testing.T) {
	directory := t.TempDir()
	name, file := "tool", "tool"
	if runtime.GOOS == "windows" {
		file += ".cmd"
	}
	path := filepath.Join(directory, "bin", file)
	if err := os.MkdirAll(filepath.Join(directory, "bin", "other"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	environment := map[string]string{"PATH": strings.Join([]string{directory, filepath.Join(directory, "bin")}, string(filepath.ListSeparator))}
	for command, want := range map[string]string{name: path, " bin/tool ": path, path: path, "other": "", "bin": "", "": ""} {
		if got := findProgram(command, directory, environment); !strings.EqualFold(got, want) {
			t.Errorf("%q is %q", command, got)
		}
	}
}

// script is a channel that gives scripted answers to the requests it is sent.
type script struct {
	answers []string
	queue   []message
	sent    []message
}

func (s *script) send(_ context.Context, sent message) error {
	s.sent = append(s.sent, sent)
	if sent.Method != "" && len(sent.ID) > 0 && len(s.answers) > 0 {
		messages, err := readMessages([]byte(strings.ReplaceAll(s.answers[0], "$", string(sent.ID))))
		s.answers, s.queue = s.answers[1:], append(s.queue, messages...)
		return err
	}
	return nil
}

func (s *script) receive(context.Context) (message, error) {
	if len(s.queue) == 0 {
		return message{}, errEnded
	}
	next := s.queue[0]
	s.queue = s.queue[1:]
	return next, nil
}

func list(answers ...string) (Report, *script) {
	var report Report
	report.Result = agents.ServerCheckOK
	with := &script{answers: answers}
	report.list(context.Background(), with)
	return report, with
}

func TestToolsAreListedPageByPage(t *testing.T) {
	report, with := list(
		`{"id":$,"result":{"tools":[{"name":"a","title":"The A"},{"name":" b"},{"name":7}],"nextCursor":"two"}}`,
		`[{"id":"x","method":"sampling/createMessage"},{"id":$,"result":{"tools":[{"name":"c","annotations":{"title":"See"}}]}}]`)
	want := []agents.ServerTool{{Name: "a", Description: "The A"}, {Name: "c", Description: "See"}}
	if report.Result != agents.ServerCheckOK || !reflect.DeepEqual(report.Tools, want) || report.ToolCount != 4 || !report.ToolsTruncated {
		t.Errorf("%+v", report.ServerCheck)
	}
	if cursor := with.sent[1].Params; !reflect.DeepEqual(cursor, map[string]string{"cursor": "two"}) {
		t.Errorf("the second page asked with %v", cursor)
	}
	if last := with.sent[2]; string(last.ID) != `"x"` || !strings.Contains(string(last.Error), "-32601") {
		t.Errorf("the request of the server was answered with %+v", last)
	}

	endless := make([]string, maxPages)
	for i := range endless {
		endless[i] = fmt.Sprintf(`{"id":$,"result":{"tools":[],"nextCursor":"%d"}}`, i)
	}
	first := `{"id":$,"result":{"tools":[],"nextCursor":"n"}}`
	refusal := `{"id":$,"error":{"code":-1}}`
	for _, tc := range []struct {
		name, result string
		truncated    bool
		answers      []string
	}{
		{"no such method", agents.ServerCheckOK, false, []string{`{"id":$,"error":{"code":-32601}}`}},
		{"refused", agents.ServerCheckProtocolError, false, []string{refusal}},
		{"refused later", agents.ServerCheckOK, true, []string{first, refusal}},
		{"no list", agents.ServerCheckProtocolError, false, []string{`{"id":$,"result":{}}`}},
		{"no result", agents.ServerCheckProtocolError, false, []string{`{"id":$}`}},
		{"endless", agents.ServerCheckOK, true, endless},
		{"gone", agents.ServerCheckExited, false, nil},
	} {
		if report, _ := list(tc.answers...); report.Result != tc.result || report.ToolsTruncated != tc.truncated {
			t.Errorf("%s: %+v", tc.name, report.ServerCheck)
		}
	}
}

func TestLongTextIsCut(t *testing.T) {
	if got := oneLine(" a\n b\tc ", 10); got != "a b c" {
		t.Errorf("%q", got)
	}
	if got := oneLine("éé é éé", 5); got != "éé é…" {
		t.Errorf("%q", got)
	}
}

// web is a server over HTTP that records what it is asked.
type web struct {
	*httptest.Server
	mu    sync.Mutex
	asked []*http.Request
}

func newWeb(t *testing.T, handle func(w http.ResponseWriter, r *http.Request, sent message)) *web {
	out := &web{}
	out.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out.mu.Lock()
		out.asked = append(out.asked, r)
		out.mu.Unlock()
		var sent message
		_ = json.NewDecoder(r.Body).Decode(&sent)
		handle(w, r, sent)
	}))
	t.Cleanup(out.Close)
	return out
}

func answerFor(sent message) string {
	switch sent.Method {
	case "initialize":
		return reply(sent.ID, initialized)
	case "tools/list":
		return reply(sent.ID, `{"tools":[{"name":"search"}]}`)
	}
	return ""
}

func TestAServerIsReachedOverHTTP(t *testing.T) {
	for _, stream := range []bool{false, true} {
		server := newWeb(t, func(w http.ResponseWriter, r *http.Request, sent message) {
			w.Header().Set(sessionHeader, "s-1")
			answer := answerFor(sent)
			switch {
			case answer == "":
				w.WriteHeader(http.StatusAccepted)
			case stream:
				w.Header().Set("Content-Type", eventStreamType)
				fmt.Fprintf(w, ": hello\n\nevent: message\ndata: {\"jsonrpc\":\"2.0\",\ndata: \"method\":\"notifications/x\"}\n\ndata: %s\n\n", answer)
				w.(http.Flusher).Flush()
				// The stream stays open; the check does not wait for its end.
				<-r.Context().Done()
			default:
				w.Header().Set("Content-Type", jsonType+"; charset=utf-8")
				fmt.Fprint(w, answer)
			}
		})
		report := Check(t.Context(), Server{URL: server.URL + "/mcp?x=1", Headers: map[string]string{"X-Key": "k", "accept": "text/html"}}, plenty, nil)
		if report.Result != agents.ServerCheckOK || len(report.Tools) != 1 {
			t.Fatalf("stream %v: %+v", stream, report.ServerCheck)
		}
		var methods []string
		for i, asked := range server.asked {
			methods = append(methods, asked.Method)
			version, session := protocolVersion, "s-1"
			if i == 0 {
				version, session = "", ""
			}
			if asked.Header.Get("X-Key") != "k" || asked.Header.Get("Accept") == "text/html" || asked.URL.RawQuery != "x=1" ||
				asked.Header.Get(versionHeader) != version || asked.Header.Get(sessionHeader) != session {
				t.Errorf("request %d has %v", i, asked.Header)
			}
		}
		if !slices.Equal(methods, []string{"POST", "POST", "POST", "DELETE"}) {
			t.Errorf("%v", methods)
		}
	}
}

func TestAServerOfTheOlderTransportAnswersOnItsStream(t *testing.T) {
	answers := make(chan string, 4)
	endpoint := "messages?id=1"
	server := newWeb(t, func(w http.ResponseWriter, r *http.Request, sent message) {
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusAccepted)
			if answer := answerFor(sent); answer != "" && r.URL.Path == "/messages" {
				answers <- answer
			}
			return
		}
		w.Header().Set("Content-Type", eventStreamType)
		if endpoint != "" {
			fmt.Fprintf(w, "event: endpoint\ndata: %s\n\n", endpoint)
		}
		for {
			w.(http.Flusher).Flush()
			select {
			case answer := <-answers:
				fmt.Fprintf(w, "event: message\ndata: %s\n\n", answer)
			case <-r.Context().Done():
				return
			}
		}
	})
	checked := Server{URL: server.URL + "/sse", EventStream: true}
	if report := Check(t.Context(), checked, plenty, nil); report.Result != agents.ServerCheckOK || len(report.Tools) != 1 {
		t.Errorf("%+v", report.ServerCheck)
	}
	endpoint = "http://elsewhere.example.test/messages"
	if report := Check(t.Context(), checked, plenty, nil); report.Result != agents.ServerCheckProtocolError || report.Step != stepEndpoint {
		t.Errorf("elsewhere: %+v", report.ServerCheck)
	}
	endpoint = ""
	if report := Check(t.Context(), checked, Budgets{Startup: 300 * time.Millisecond}, nil); report.Result != agents.ServerCheckTimedOut || report.Step != stepEndpoint {
		t.Errorf("no endpoint: %+v", report.ServerCheck)
	}
}

func TestHowAReachedServerFailsIsTold(t *testing.T) {
	refusing := newWeb(t, func(w http.ResponseWriter, _ *http.Request, _ message) { w.WriteHeader(http.StatusUnauthorized) })
	moved := newWeb(t, func(w http.ResponseWriter, r *http.Request, _ message) {
		http.Redirect(w, r, refusing.URL, http.StatusFound)
	})
	gone := httptest.NewServer(nil)
	gone.Close()
	unauthorized, found := http.StatusUnauthorized, http.StatusFound
	for _, tc := range []struct {
		url, result, step, reason string
		status                    *int
	}{
		{refusing.URL, agents.ServerCheckHandshakeFailed, stepInitialize, "", &unauthorized},
		{moved.URL, agents.ServerCheckHandshakeFailed, stepInitialize, "", &found},
		{gone.URL, agents.ServerCheckUnreachable, stepConnect, "", nil},
		{"https://127.0.0.1:1/mcp", agents.ServerCheckUnsupported, "", reasonSecureConnection, nil},
		{"http://mcp.example.test/", agents.ServerCheckUnsupported, "", reasonRemoteAddress, nil},
		{"http://localhost.example.test/", agents.ServerCheckUnsupported, "", reasonRemoteAddress, nil},
		{"http://192.168.0.1/", agents.ServerCheckUnsupported, "", reasonRemoteAddress, nil},
		{"http://127.0.0.1.example.test/", agents.ServerCheckUnsupported, "", reasonRemoteAddress, nil},
	} {
		report := Check(t.Context(), Server{URL: tc.url}, plenty, nil)
		if report.Result != tc.result || report.Step != tc.step || report.Reason != tc.reason || !reflect.DeepEqual(report.HTTPStatus, tc.status) {
			t.Errorf("%s: %+v", tc.url, report.ServerCheck)
		}
	}
	if len(refusing.asked) != 1 {
		t.Errorf("the redirect was followed: %d requests", len(refusing.asked))
	}
}

func TestStandardErrorIsToldWithoutSecrets(t *testing.T) {
	long := strings.Repeat("z", maxSummaryLine+1)
	for _, tc := range []struct {
		stderr    string
		cut       bool
		secrets   []string
		text      string
		truncated bool
	}{
		{"token sk-abc-long and sk-abc\n", false, []string{"sk-abc", "sk-abc-long", ""}, "token [redacted] and [redacted]", false},
		{"port 1 of 10, x1 1\n", false, []string{"1"}, "port [redacted] of 10, x1 [redacted]", false},
		{"cret-tail\nkept\n", true, []string{"secret-tail"}, "kept", true},
		{"\x1b[31mred\x1b[0m\ta\x07b \r\n\n\nlast", false, nil, "red ab\nlast", false},
		{long, false, nil, long[1:] + "…", true},
		{strings.Repeat("l\n", maxSummaryLines+1), false, nil, strings.TrimSuffix(strings.Repeat("l\n", maxSummaryLines), "\n"), true},
	} {
		report := Report{Stderr: []byte(tc.stderr), StderrCut: tc.cut}
		if got := report.Summary(tc.secrets); got == nil || got.Text != tc.text || got.Truncated != tc.truncated {
			t.Errorf("%q is told as %+v", tc.stderr, got)
		}
	}
	if got := (&Report{Stderr: []byte(" \n")}).Summary(nil); got != nil {
		t.Errorf("%+v", got)
	}
}
