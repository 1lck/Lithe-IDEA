// Note: 工作区授权与连接生命周期见 .agents/notes/implemented/architecture/2026-12-31-ide-mcp-module.md
// Command ide-mcp runs either the optional workspace backend or its stdio
// client. No process is launched when the plugin is not installed.
package main

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

const moduleVersion = "0.1.0"
const settingsFunction = "settings.view"

//go:embed messages/*.json
var messages embed.FS

func labels(language string) map[string]string {
	locale := "en"
	if strings.HasPrefix(strings.ToLower(language), "zh") {
		locale = "zh"
	}
	raw, err := messages.ReadFile("messages/" + locale + ".json")
	var labels map[string]string
	if err != nil || json.Unmarshal(raw, &labels) != nil {
		panic("invalid embedded translations")
	}
	return labels
}

type sdkHost struct{ handle *lithe.BackendHandle }

const prefix = "lithe/host/"

func (h sdkHost) methods() (map[string]bool, error) {
	out := map[string]bool{}
	api := h.handle.Host()
	for _, t := range inventory() {
		if t.method == "" {
			continue
		}
		ok, err := api.Supports(prefix + t.method)
		if err != nil {
			return nil, err
		}
		out[t.method] = ok
	}
	if ok, err := api.Supports(prefix + "workspace/retain"); err == nil {
		out["workspace/retain"] = ok
	} else {
		return nil, err
	}
	return out, nil
}
func (h sdkHost) call(ctx context.Context, method string, params object) (json.RawMessage, error) {
	token := lithe.NewCancellation()
	stop := context.AfterFunc(ctx, token.Cancel)
	defer stop()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result, err := h.handle.Host().WithCancellation(token).Request(prefix+method, params)
	if err != nil && method == "subscriptions/dispose" {
		_ = h.handle.Diagnostics().Degraded(settingsFunction, "workspace.dispose")
	} else if err != nil && ctx.Err() == nil {
		_ = h.handle.Diagnostics().Degraded(settingsFunction, "workspace.request")
	}
	return result, err
}

type module struct {
	host         sdkHost
	state        string
	mu           sync.Mutex
	active       *connection
	pendingLease string
	reverted     uint64
}

func (m *module) close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.disable(); err != nil {
		_ = m.host.handle.Diagnostics().Degraded(settingsFunction, "connection.close")
	}
}

func (m *module) rememberLease(err error) error {
	var pending *leaseReleaseError
	if errors.As(err, &pending) {
		m.pendingLease = pending.id
	}
	return err
}

func (m *module) disable() error {
	if m.active == nil {
		return nil
	}
	c := m.active
	m.active = nil
	return m.rememberLease(c.close())
}

func (m *module) enable(ws workspace, h host) error {
	if err := releaseLease(h, m.pendingLease); err != nil {
		return err
	}
	m.pendingLease = ""
	c, err := openConnection(m.state, ws, h)
	m.active = c
	return m.rememberLease(err)
}

// Closing or replacing a context invalidates the connection. Reopening a
// folder, even at the same path, requires an explicit enable operation.
func (m *module) current(api *lithe.Host) (workspace, error) {
	raw, err := api.Workspace().ListContexts()
	if err != nil {
		return workspace{}, err
	}
	var list struct {
		Contexts []struct {
			reference
			Name      string
			Trusted   bool
			Authority struct{ Kind string }
			Folders   []struct{ Path string }
		}
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return workspace{}, err
	}
	if len(list.Contexts) != 1 {
		return workspace{}, nil
	}
	open := list.Contexts[0]
	if !open.Trusted || open.Authority.Kind != "local" || len(open.Folders) != 1 || open.ID == "" || open.Generation == 0 {
		return workspace{}, nil
	}
	return workspace{open.reference, open.Name, open.Folders[0].Path}, nil
}

func (m *module) changed(json.RawMessage) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active == nil {
		return nil
	}
	current, err := m.current(m.host.handle.Host())
	if err != nil || current != m.active.workspace {
		return errors.Join(err, m.disable())
	}
	return err
}

func (m *module) view(event *lithe.ViewEvent, call *lithe.Context) (lithe.ViewResult, error) {
	if event.Kind == lithe.ViewClose {
		return lithe.Unchanged(), nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	text := labels(event.Language)
	ws, err := m.current(call.Host())
	if m.active != nil && (err != nil || m.active.workspace != ws || m.active.closedCtx.Err() != nil) {
		err = errors.Join(err, m.disable())
	}
	if ws.ID == "" {
		msg := text["noProject"]
		if err != nil {
			msg = text["failed"]
			_ = call.Diagnostics().Degraded(settingsFunction, "workspace.list")
		}
		return lithe.View(object{"type": "label", "text": msg}), nil
	}
	// Bind control identities to the displayed context and revert epoch. Delayed clicks
	// from an older settings view can never authorize the newly opened project, and a
	// failed toggle enable issues a fresh node ID so pluginview resets the switch OFF.
	ctxHash := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s/%d", ws.ID, ws.Generation))))[:16]
	idSuffix := func() string { return fmt.Sprintf(".%s.%d", ctxHash, m.reverted) }
	node, valid := strings.CutSuffix(event.Node, idSuffix())
	copied := false
	if valid && event.Kind == lithe.ViewChange {
		if value, ok := event.Value.(bool); ok {
			switch node {
			case "enable":
				if !value {
					err = errors.Join(err, m.disable())
				} else if m.active == nil {
					err = m.enable(ws, m.host)
					if err != nil {
						m.reverted++
					}
				}
			case "configure", "execute":
				if m.active != nil {
					_, _, granted := m.active.snapshot()
					if node == "configure" {
						granted.Configure = value
					} else {
						granted.Execute = value
					}
					m.active.allow(granted)
				}
			}
		}
	}
	if valid && event.Kind == lithe.ViewClick && (node == "copy" || node == "text") && m.active != nil {
		var program string
		program, err = os.Executable()
		if err == nil {
			var ref lithe.WorkspaceContext
			ref, err = lithe.NewWorkspaceContext(ws.ID, ws.Generation)
			if err == nil {
				configuration := m.active.clientConfiguration(program, node == "text")
				_, err = call.Host().Clipboard().WriteText(ref, object{"text": configuration})
				copied = err == nil
			}
		}
	}
	suffix := idSuffix()
	toggle := func(key string, on bool, help string) object {
		n := object{"type": "toggle", "id": key + suffix, "label": text[key], "value": on}
		if help != "" {
			n["info"] = text[help]
		}
		return n
	}
	nodes := []any{object{"type": "label", "text": text["title"]}, object{"type": "label", "text": ws.Name}, toggle("enable", m.active != nil, "help")}
	if m.active != nil {
		_, _, g := m.active.snapshot()
		nodes = append(nodes, toggle("configure", g.Configure, "configureHelp"), toggle("execute", g.Execute, "executeHelp"))
		for _, key := range []string{"copy", "text"} {
			nodes = append(nodes, object{"type": "button", "id": key + suffix, "text": text[key]})
		}
	}
	if err != nil {
		_ = call.Diagnostics().Degraded(settingsFunction, "connection.change")
		nodes = append(nodes, object{"type": "banner", "tone": "error", "text": text["failed"]})
	} else if copied {
		nodes = append(nodes, object{"type": "label", "text": text["copied"]})
	}
	return lithe.View(nodes...), nil
}

func run() error {
	state := flag.String("state", "", "plugin state directory")
	path := flag.String("connection", "", "workspace descriptor")
	format := flag.String("format", "auto", "auto, text or structured")
	flag.Parse()
	if *path != "" {
		if *format != "text" && *format != "auto" && *format != "structured" {
			return errors.New("invalid format")
		}
		bridge, err := newBridge(*path)
		if err != nil {
			return err
		}
		return bridge.runClient(*format)
	}
	if *state == "" {
		return errors.New("missing host state")
	}
	backend := lithe.NewBackend("ide-mcp")
	m := &module{state: *state, host: sdkHost{backend.Handle()}}
	defer m.close()
	if err := backend.View(settingsFunction, m.view); err != nil {
		return err
	}
	backend.OnContextsChanged(m.changed)
	if backend.Listen() != 0 {
		return errors.New("backend terminated")
	}
	return nil
}

func main() {
	if run() != nil {
		os.Exit(1)
	}
}
