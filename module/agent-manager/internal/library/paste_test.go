package library

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

func parsePaste(t *testing.T, text string) agents.ParsedServers {
	t.Helper()
	var parsed agents.ParsedServers
	if err := New(nil, nil, nil).Execute(t.Context(), "agentLibrary.parseServers", map[string]any{"text": text}, &parsed); err != nil {
		t.Fatal(err)
	}
	return parsed
}

// expectPaste compares what was read of text with its JSON, where an unnamed server has the name "".
func expectPaste(t *testing.T, text, servers, problems string) {
	t.Helper()
	var want agents.ParsedServers
	if err := json.Unmarshal(fmt.Appendf(nil, `{"servers":%s,"problems":%s}`, servers, problems), &want); err != nil {
		t.Fatal(err)
	}
	if got := parsePaste(t, text); !reflect.DeepEqual(got, want) {
		read, _ := json.Marshal(got)
		t.Errorf("%s\nreads as %s", text, read)
	}
}

func TestPastedTextReadsInTheCommonShapes(t *testing.T) {
	for text, servers := range map[string]string{
		`{
  // Servers of a desktop client.
  "mcpServers": {
    "github": { "command": "npx", "args": ["-y", "github-mcp"], "env": { "TOKEN": "a // b, }", "PORT": 8080 }, },
    /* A remote one. */
    "remote": { "type": "http", "url": "https://remote.example.test/mcp", "headers": { "Authorization": "secret" } },
    "events": { "url": "https://events.example.test/sse?x=1" },
    "off": { "command": "off-mcp", "disabled": true, "disabledTools": ["write"] },
  }, // the end
}`: `[
			{"name":"github","transport":"stdio","command":"npx","args":["-y","github-mcp"],
			 "environment":[{"name":"TOKEN","value":"a // b, }"},{"name":"PORT","value":"8080"}]},
			{"name":"remote","transport":"http","url":"https://remote.example.test/mcp","headers":[{"name":"Authorization","value":"secret"}]},
			{"name":"events","transport":"sse","url":"https://events.example.test/sse?x=1"},
			{"name":"off","transport":"stdio","command":"off-mcp","enabled":false,"disabledTools":["write"]}]`,
		`{"servers": {"fs": {"type": "stdio", "command": "fs-mcp"}}}`: `[{"name":"fs","transport":"stdio","command":"fs-mcp"}]`,
		`{"context_servers": {"z": {"command": {"path": "z-mcp", "args": ["--x"], "env": {"A": "1"}}}}}`: `[
			{"name":"z","transport":"stdio","command":"z-mcp","args":["--x"],"environment":[{"name":"A","value":"1"}]}]`,
		`{"mcp": {"local": {"type": "local", "command": ["l-mcp", "--y"], "environment": {"B": true}, "enabled": false},
			"far": {"type": "remote", "url": "https://far.example.test/mcp"}}}`: `[
			{"name":"local","transport":"stdio","command":"l-mcp","args":["--y"],"environment":[{"name":"B","value":"true"}],"enabled":false},
			{"name":"far","transport":"http","url":"https://far.example.test/mcp"}]`,
		`{"mcp": {"servers": {"v": {"url": "https://v.example.test/mcp"}}}}`: `[{"name":"v","transport":"http","url":"https://v.example.test/mcp"}]`,
		`{"mcpServers": {"g": {"httpUrl": "https://g.example.test/sse", "excludeTools": ["t"], "startup_timeout_sec": 9}}}`: `[
			{"name":"g","transport":"http","url":"https://g.example.test/sse","disabledTools":["t"],"startupTimeoutSeconds":9}]`,
		`{"command": "solo-mcp", "description": "One server"}`: `[{"name":"","transport":"stdio","command":"solo-mcp","note":"One server"}]`,
		`"frag": {"command": "frag-mcp"},`:                     `[{"name":"frag","transport":"stdio","command":"frag-mcp"}]`,
		`{"ws": {"serverUrl": "https://ws.example.test/mcp"}}`: `[{"name":"ws","transport":"http","url":"https://ws.example.test/mcp"}]`,
	} {
		expectPaste(t, text, servers, "[]")
	}
}

func TestWhatAPastedTextHasWrongIsTold(t *testing.T) {
	expectPaste(t, `{"mcpServers": {"bad": {"args": []}, "neg": {"command": "x", "startupTimeoutSeconds": -1},
		" pad": {"command": "x"}, "a/b": 5, "web": {"url": "ftp://x"}, "args": {"command": "x", "args": ["a", {}]}}}`, "[]", `[
		{"reason":"noCommandOrUrl","path":"/mcpServers/bad"},
		{"reason":"invalidField","path":"/mcpServers/neg","field":"startupTimeoutSeconds"},
		{"reason":"invalidName","path":"/mcpServers/ pad"},
		{"reason":"noCommandOrUrl","path":"/mcpServers/a~1b"},
		{"reason":"invalidField","path":"/mcpServers/web","field":"url"},
		{"reason":"invalidField","path":"/mcpServers/args","field":"args[1]"}]`)
	expectPaste(t, `[{"name": "a", "command": "a"}, {"name": "a", "command": "b"}, {"command": "c"}]`,
		`[{"name":"a","transport":"stdio","command":"a"},{"name":"","transport":"stdio","command":"c"}]`,
		`[{"reason":"duplicateName","path":"/1"}]`)
	// The column counts characters: é is one, though two bytes.
	expectPaste(t, "{\n  /* é */ \"mcpServers\": {\n    \"x\": { \"command\": \"é\" \"y\" }\n  }\n}", "[]", `[{"reason":"syntax","line":3,"column":27}]`)
	expectPaste(t, `{"mcpServers": {`, "[]", `[{"reason":"end","line":1,"column":16}]`)
	expectPaste(t, `{"theme": "dark"}`, "[]", `[{"reason":"noServers"}]`)

	many := map[string]any{}
	for i := range maxItems + 1 {
		many[fmt.Sprint("s", i)] = map[string]string{"command": "s"}
	}
	text, _ := json.Marshal(many)
	if parsed := parsePaste(t, string(text)); len(parsed.Servers) != maxItems || len(parsed.Problems) != 1 || parsed.Problems[0].Reason != pasteTooMany {
		t.Errorf("%d servers, problems %+v", len(parsed.Servers), parsed.Problems)
	}
	err := New(nil, nil, nil).Execute(t.Context(), "agentLibrary.parseServers", map[string]any{"text": strings.Repeat(" ", maxPaste+1)}, nil)
	if refusalCode(err) != "agentLibrary.textTooLarge" {
		t.Error(err)
	}
}
