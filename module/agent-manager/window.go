package main

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/ai"
	"github.com/1lck/Lithe-IDEA/desktop/internal/aiwindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/remote"
)

// openFunction is the function of the manifest's window managementWindow.
const (
	openFunction     = "window.open"
	managementWindow = "io.github.lithe-idea.agent-manager.window"
)

// opening is Lithe asking for the contents of a window it shows.
type opening struct {
	language i18n.Language
	endpoint string
}

// readOpening reads what a window's function is called with, nil for an event this version does
// not know.
func readOpening(params json.RawMessage) (*opening, error) {
	var request struct{ Event, Language, Endpoint string }
	if err := json.Unmarshal(params, &request); err != nil || request.Event != "open" {
		return nil, err
	}
	language, _ := i18n.Parse(request.Language)
	return &opening{language: language, endpoint: request.Endpoint}, nil
}

// dial connects to the window.
func (o *opening) dial() (*net.UnixConn, error) {
	return net.DialUnix("unix", nil, &net.UnixAddr{Name: o.endpoint, Net: "unix"})
}

// openWindow connects the AI management window to the one Lithe made for it.
func (m *module) openWindow(params json.RawMessage, _ *lithe.Context) (any, error) {
	opened, err := readOpening(params)
	if opened == nil || err != nil {
		return nil, err
	}
	if err := m.configure(false); err != nil {
		return nil, err
	}
	conn, err := opened.dial()
	if err != nil {
		return nil, err
	}
	// Lithe opens the window again to change its language, and may do so before it has closed
	// the one there was: each has a controller of its own.
	var shown *remote.Window
	controller := m.newController(opened.language, func() gfx.Rect { return shown.Region() })
	m.guest.Show(conn, func(application *app.Application, window *remote.Window) error {
		shown = window
		if err := controller.Open(application, aiwindow.PageLast); err != nil {
			return err
		}
		m.window.Store(controller)
		m.sync()
		return nil
	})
	return nil, nil
}

func (m *module) newController(language i18n.Language, region func() gfx.Rect) *aiwindow.Controller {
	return aiwindow.NewController(aiwindow.WindowOptions{
		Source: m.kernel, GlobalProviders: m.kernel, ProbeKernel: ai.NewClient(m.client),
		ProviderKeys: credentials.NewProviderKeyStore(filepath.Join(m.state, "provider-keys.json"), nil, ""),
		Store:        store.At(m.state),
		Region:       region,
		Language:     func() i18n.Language { return language },
		Dark:         func() bool { return app.SystemAppearance() == app.AppearanceDark },
		Agents:       func() []aiwindow.Agent { return m.plugins.Load().shown },
		SyncRecords:  m.sync,
		OpenURL:      app.OpenURL,
		Home:         m.home,
		// A server that is checked finds the programs an agent started by Lithe finds.
		ServerEnvironment: func() map[string]string { return map[string]string{"PATH": os.Getenv("PATH")} },
		Failed:            m.failedWith,
		OnClosed:          m.settle,
	})
}

// shownAgent is an agent as the window shows it.
func shownAgent(agent agents.CatalogAgent, icon *agentIcon) aiwindow.Agent {
	shown := aiwindow.Agent{
		Key: agent.Key(), PluginID: agent.PluginID, AgentID: agent.AgentID, Name: agent.DisplayName,
		Tool: agent.Tool, Forms: agent.Forms,
		MayRun: agent.MayRun, MayReadSessions: agent.MayReadSessions, ReadsSessions: agent.ReadsSessions,
		ChecksLatestVersion: agent.ChecksLatestVersion,
	}
	if icon != nil {
		shown.Icon, shown.DarkIcon = icon.light, icon.dark
	}
	if agent.Usage != nil {
		shown.Usage = *agent.Usage
	}
	if agent.Update != nil {
		shown.Updatable, shown.UpdateArguments = true, agent.Update.Arguments
	}
	if agent.Install != nil {
		shown.Install = &aiwindow.Install{Installers: agent.Install.Installers, URL: agent.Install.URL}
	}
	return shown
}
