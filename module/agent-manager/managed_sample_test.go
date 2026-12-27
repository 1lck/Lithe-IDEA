package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

const managedArgument = "managed-agent"

func managedManifest() map[string]any {
	manifest := sampleAgentManifest()
	manifest["backend"].(map[string]any)["arguments"] = []string{managedArgument}
	manifest["permissions"] = []string{"backend.launch", "workspace.metadata"}
	data := manifest["pluginExtensions"].(map[string]any)["extensions"].([]any)[0].(map[string]any)["data"].(map[string]any)
	data["cli"] = adapter.ManagedCLI{Version: 1, Update: true}
	a := data["agents"].([]any)[0].(map[string]any)
	delete(a, "terminal")
	a["native"] = map[string]any{}
	return manifest
}

// Only the sample plugin sees the installation. The version change is simulated;
// it never updates a real tool or runs a shell.
func runManagedSample() {
	backend := lithe.NewBackend("managed-agent")
	var mu sync.Mutex
	status := cliStatus{1, "outdated", "1.0", "2.0"}
	backend.OnChannel(func(channel *lithe.PluginChannel) error {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		served := lithe.NewBackend("managed-agent")
		host := backend.Handle().Host()
		places := func() (map[string]*place, error) { return (&module{backend: backend}).places() }
		served.OnAgentSessions(func(start lithe.AgentSessionStart, h *lithe.AgentSessionHandle) (lithe.AgentSession, error) {
			open, err := places()
			if err != nil {
				return nil, err
			}
			for _, p := range open {
				if p.trusted && p.matchesFolder(start.Cwd) && start.AgentID == "sample" {
					tool, err := host.Tools().Resolve(agentTool, &p.reference)
					if err != nil {
						return nil, err
					}
					cmd := exec.CommandContext(ctx, tool.Executable, cliArgument)
					cmd.Dir = start.Cwd
					cmd.Env = append(os.Environ(), cliHeld+"="+tool.Environment[cliHeld])
					return startManaged(cmd, h)
				}
			}
			return nil, errCLI
		})
		err := errors.Join(served.Function(adapter.LeaseFunction, func(json.RawMessage, *lithe.Context) (any, error) {
			return map[string]any{"executable": map[string]string{"kind": "tool", "tool": agentTool}, "arguments": []string{}}, nil
		}), served.Function(cliFunction, func(raw json.RawMessage, call *lithe.Context) (any, error) {
			var q struct {
				Version                          int
				Method, AgentID, Current, Target string
				Context                          lithe.WorkspaceContext
			}
			if json.Unmarshal(raw, &q) != nil || q.Version != 1 || q.AgentID != "sample" {
				return nil, errCLI
			}
			open, err := places()
			p := open[q.Context.ID()]
			if err != nil || p == nil || p.reference != q.Context || !p.trusted || p.remote {
				return nil, errCLI
			}
			if _, err := host.Tools().Resolve(agentTool, &q.Context); err != nil {
				var refused *lithe.SdkError
				if q.Method == "cli/status" && errors.As(err, &refused) && refused.Details()["reason"] == "notFound" {
					return cliStatus{Version: 1, State: "missing"}, nil
				}
				return nil, err
			}
			mu.Lock()
			defer mu.Unlock()
			switch q.Method {
			case "cli/status":
			case "cli/update":
				if status.State != "outdated" || q.Current != status.Current || q.Target != status.Latest || call.Cancellation().Context().Err() != nil {
					return nil, errCLI
				}
				status = cliStatus{1, "ready", q.Target, ""}
			default:
				return nil, errCLI
			}
			return status, nil
		}), served.Function("sample.scan", scanSample), served.Function("sample.read", readSample))
		if err != nil {
			return err
		}
		served.Serve(&framed{channel: channel}, &unframed{channel: channel})
		return nil
	})
	os.Exit(backend.Listen())
}

type managedSession struct {
	*sampleSession
	cmd   *exec.Cmd
	input io.WriteCloser
	mu    sync.Mutex
	done  chan struct{}
}

func startManaged(cmd *exec.Cmd, h *lithe.AgentSessionHandle) (lithe.AgentSession, error) {
	input, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		input.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	s := &managedSession{sampleSession: &sampleSession{session: h}, cmd: cmd, input: input, done: make(chan struct{})}
	go func() {
		defer close(s.done)
		lines := bufio.NewScanner(out)
		for lines.Scan() {
			s.mu.Lock()
			err := s.Output([]string{lines.Text()})
			s.mu.Unlock()
			if err != nil {
				break
			}
		}
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()
	if err := h.Report([]any{map[string]any{"kind": "session", "agentSessionID": "sample-1"}}); err != nil {
		s.Exited(nil)
		return nil, err
	}
	return s, nil
}

func (s *managedSession) Prompt(turn uint64, text string) error {
	s.mu.Lock()
	s.turn = turn
	s.mu.Unlock()
	_, err := fmt.Fprintln(s.input, "prompt", text)
	return err
}

func (s *managedSession) Cancel(uint64) error {
	_, err := fmt.Fprintln(s.input, "cancel")
	return err
}

func (s *managedSession) DecidePermission(_ uint64, _, option string) error {
	_, err := fmt.Fprintln(s.input, option)
	return err
}

func (s *managedSession) Exited(*int64) {
	_ = s.input.Close()
	_ = s.cmd.Process.Kill()
	<-s.done
}
