package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

// The test binary is also the program of both plugins the tests install, and the CLI of the
// sample agent.
const (
	agentPluginID = "io.github.lithe-idea.sample-agent"
	agentArgument = "sample-agent"
	agentTool     = "sample"
	agentHome     = "LITHE_SAMPLE_AGENT_HOME"
	cliArgument   = "sample-cli"
	cliUnattended = "--never-ask"
	// cliHeld names the address the CLI stays connected to for as long as it runs.
	cliHeld      = "LITHE_SAMPLE_CLI_HELD"
	sessionTitle = "Fix the sample build"
)

func TestMain(m *testing.M) {
	if os.Getenv(leaseVariable) == "1" {
		main()
		return
	}
	argument := ""
	if len(os.Args) > 1 {
		argument = os.Args[1]
	}
	switch argument {
	case managedArgument:
		runManagedSample()
	case agentArgument:
		runSampleAgent()
	case callerArgument:
		runSampleCaller()
	case cliArgument:
		runSampleCLI()
		return
	case "-state":
		main()
	}
	os.Exit(m.Run())
}

func sampleAgentManifest() map[string]any {
	return map[string]any{
		"schemaVersion": 0, "id": agentPluginID, "displayName": "Sample Agent", "version": "1.0.0", "pluginAPIVersion": 0,
		"requires":      map[string]any{"backend": 0, "pluginExtensions": 0},
		"requiresTools": []string{agentTool},
		"vendor":        map[string]any{"id": "io.github.lithe-idea", "displayName": "Test", "signatureRequirement": "none"},
		"permissions":   []string{"backend.launch"},
		"backend":       map[string]any{"launch": map[string]any{"kind": "packaged", "path": "backend.exe"}, "arguments": []string{agentArgument}},
		"pluginExtensions": map[string]any{"extensions": []any{map[string]any{
			"point": adapterPoint, "version": 1,
			"provider": map[string]any{"id": "dev.lithe.agent-manager", "name": "Lithe Agent Manager"},
			"data": map[string]any{
				"version": "1.0.0", "permissions": []string{"agents.native", "agents.run", "agents.sessions.read", "backend.launch"},
				"agents": []any{map[string]any{
					"id": "sample", "displayName": "Sample Agent", "tool": agentTool,
					"icon":     map[string]any{"svg": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><path fill="#123456" d="M0 0h16v16H0z"/></svg>`},
					"native":   map[string]any{"function": "sample.launch"},
					"terminal": map[string]any{"arguments": []string{}},
					"sessionSources": []any{map[string]any{
						"id": "sessions", "roots": []string{"${env:" + agentHome + "}/sessions"}, "include": []string{"*.jsonl"},
						"format": "jsonLines", "scan": "sample.scan", "read": "sample.read",
					}},
				}},
			},
		}}},
	}
}

// runSampleAgent is the backend of an agent plugin: on every channel it serves the functions its
// declaration names and translates its CLI, as it does for Lithe itself.
func runSampleAgent() {
	backend := lithe.NewBackend("sample-agent")
	backend.OnChannel(func(channel *lithe.PluginChannel) error {
		served := lithe.NewBackend("sample-agent")
		served.OnAgentSessions(newSampleSession)
		if err := errors.Join(
			served.Function("sample.scan", scanSample), served.Function("sample.read", readSample),
			served.Function("sample.launch", func(params json.RawMessage, _ *lithe.Context) (any, error) {
				var request struct{ Unattended bool }
				if err := json.Unmarshal(params, &request); err != nil {
					return nil, err
				}
				arguments := []string{cliArgument}
				if request.Unattended {
					arguments = append(arguments, cliUnattended)
				}
				return map[string]any{"executable": map[string]string{"kind": "tool", "tool": agentTool}, "arguments": arguments}, nil
			}),
			served.Function(resolveToolFunction, func(params json.RawMessage, _ *lithe.Context) (any, error) {
				return resolveSampleTool(backend.Handle().Host(), params)
			}),
		); err != nil {
			return err
		}
		served.Serve(&framed{channel: channel}, &unframed{channel: channel})
		return nil
	})
	os.Exit(backend.Listen())
}

// resolveSampleTool asks Lithe, which the plugin reaches outside the channel.
func resolveSampleTool(host *lithe.Host, params json.RawMessage) (any, error) {
	var request struct {
		Tool    string
		Context *lithe.WorkspaceContext
	}
	if err := json.Unmarshal(params, &request); err != nil {
		return nil, err
	}
	found, err := host.Tools().Resolve(request.Tool, request.Context)
	var refused *lithe.SdkError
	if errors.As(err, &refused) {
		code := refused.Code()
		if refused.Details()["reason"] == "notFound" {
			code = toolNotFound
		}
		return nil, lithe.NewPluginError(code, refused.Message())
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"executable": found.Executable, "environment": found.Environment}, nil
}

// scanSample finds one session and one searchable span on each line of a file, whose title/text is
// the JSON string on that line.
func scanSample(params json.RawMessage, _ *lithe.Context) (any, error) {
	var request struct {
		Lines []struct {
			Offset, Length int
			Text           string
		}
	}
	if err := json.Unmarshal(params, &request); err != nil {
		return nil, err
	}
	sessions := []any{}
	spans := []any{}
	for _, line := range request.Lines {
		sessionID := fmt.Sprint("session-", line.Offset)
		byteRange := map[string]int{"start": line.Offset, "end": line.Offset + line.Length}
		sessions = append(sessions, map[string]any{
			"sessionID": sessionID, "cwd": "/work/project", "startedAtMs": 1795824000000,
			"titleRange": byteRange,
		})
		var text string
		if json.Unmarshal([]byte(line.Text), &text) == nil && text != "" {
			spans = append(spans, map[string]any{
				"sessionID": sessionID, "atMs": 1795824000000, "range": byteRange, "text": text,
			})
		}
	}
	return map[string]any{"sessions": sessions, "calls": []any{}, "spans": spans}, nil
}

func readSample(params json.RawMessage, _ *lithe.Context) (any, error) {
	var request struct {
		Mode  string
		Items []struct{ Lines []string }
	}
	if err := json.Unmarshal(params, &request); err != nil {
		return nil, err
	}
	items := []any{}
	for _, item := range request.Items {
		if request.Mode == "messages" {
			messages := []any{}
			for _, raw := range item.Lines {
				var text string
				if err := json.Unmarshal([]byte(raw), &text); err != nil {
					return nil, err
				}
				messages = append(messages, map[string]any{"role": "user", "text": text, "atMs": 1795824000000})
			}
			items = append(items, map[string]any{"messages": messages})
			continue
		}
		var title string
		if err := json.Unmarshal([]byte(item.Lines[0]), &title); err != nil {
			return nil, err
		}
		items = append(items, map[string]string{"title": title})
	}
	return map[string]any{"items": items}, nil
}

// runSampleCLI is the CLI of the sample agent. It reads "prompt TEXT", the option the user picked
// and "cancel", and writes "say TEXT", "ask QUESTION", "done" and "cancelled", one a line. The
// prompt "wait" leaves its turn running. With cliUnattended it does not ask.
func runSampleCLI() {
	held, err := net.DialTimeout("tcp", os.Getenv(cliHeld), testTimeout)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer held.Close()
	input := bufio.NewScanner(os.Stdin)
	for input.Scan() {
		switch command, text, _ := strings.Cut(input.Text(), " "); command {
		case "prompt":
			fmt.Println("say You asked: ")
			fmt.Println("say " + text)
			switch {
			case text == "wait":
			case slices.Contains(os.Args, cliUnattended):
				fmt.Println("say . The tests pass.")
				fmt.Println("done")
			default:
				fmt.Println("ask Run the tests?")
			}
		case "allow":
			fmt.Println("say . The tests pass.")
			fmt.Println("done")
		case "cancel":
			fmt.Println("cancelled")
		}
	}
}

// sampleSession translates between the CLI's lines and the events of a session.
type sampleSession struct {
	lithe.AgentSessionBase
	session *lithe.AgentSessionHandle
	turn    uint64
}

func newSampleSession(_ lithe.AgentSessionStart, session *lithe.AgentSessionHandle) (lithe.AgentSession, error) {
	return &sampleSession{session: session}, session.Report([]any{map[string]any{"kind": "session", "agentSessionID": "sample-1"}})
}

func (s *sampleSession) Output(lines []string) error {
	var events []any
	for _, line := range lines {
		kind, text, _ := strings.Cut(line, " ")
		event := map[string]any{"turn": s.turn}
		switch kind {
		case "say":
			event["kind"], event["role"], event["messageID"] = "message", "assistant", fmt.Sprint("message-", s.turn)
			event["text"], event["delta"] = text, true
		case "ask":
			event["kind"], event["permission"], event["title"] = "permissionRequested", fmt.Sprint("permission-", s.turn), text
			event["options"] = []any{
				map[string]string{"id": "allow", "label": "Allow", "optionKind": "allowOnce"},
				map[string]string{"id": "deny", "label": "Deny", "optionKind": "rejectOnce"},
			}
		case "done":
			event["kind"], event["reason"] = "turnEnded", "completed"
		case "cancelled":
			event["kind"], event["reason"] = "turnEnded", "cancelled"
		}
		events = append(events, event)
	}
	return s.session.Report(events)
}

func (s *sampleSession) Prompt(turn uint64, text string) error {
	s.turn = turn
	return s.session.Write([]string{"prompt " + text})
}

func (s *sampleSession) Cancel(uint64) error { return s.session.Write([]string{"cancel"}) }

func (s *sampleSession) DecidePermission(_ uint64, _, option string) error {
	return s.session.Write([]string{option})
}

// framed is the messages of a channel as the framed bytes a backend reads.
type framed struct {
	channel *lithe.PluginChannel
	rest    bytes.Buffer
}

func (f *framed) Read(buffer []byte) (int, error) {
	if f.rest.Len() == 0 {
		text, err := f.channel.Receive()
		if err != nil {
			return 0, io.EOF
		}
		fmt.Fprintf(&f.rest, "Content-Length: %d\r\n\r\n%s", len(text), text)
	}
	return f.rest.Read(buffer)
}

// unframed sends the framed bytes a backend writes as messages.
type unframed struct {
	channel *lithe.PluginChannel
	bytes   []byte
}

func (u *unframed) Write(buffer []byte) (int, error) {
	u.bytes = append(u.bytes, buffer...)
	for {
		head, rest, complete := bytes.Cut(u.bytes, []byte("\r\n\r\n"))
		length, _ := strconv.Atoi(string(bytes.TrimPrefix(head, []byte("Content-Length: "))))
		if !complete || len(rest) < length {
			return len(buffer), nil
		}
		if err := u.channel.Send(string(rest[:length])); err != nil {
			return 0, err
		}
		u.bytes = rest[length:]
	}
}
