// Command agent-manager is the backend of the Lithe Agent Manager plugin: everything Lithe knows
// about AI agents, in a process of its own. Lithe shows the windows it draws and carries its
// channels to the agent plugins, and knows nothing about agents itself.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"

	"github.com/1lck/Lithe-IDEA/desktop/internal/loginenv"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/remote"
)

func main() {
	if os.Getenv(leaseVariable) == "1" {
		// Core owns the session lifetime, not the plugin's CLI.
		_, _ = io.Copy(io.Discard, os.Stdin)
		return
	}
	state := flag.String("state", "", "directory for everything the plugin keeps")
	mcpMode := flag.Bool("mcp", false, "run the MCP stdio server for local agent session search")
	flag.Parse()
	if *mcpMode {
		if err := runMCPStdio(*state, os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "agent-manager:", err)
			os.Exit(1)
		}
		return
	}
	// The windows' thread is the first one, which the system's text and image services want.
	runtime.LockOSThread()
	if err := run(*state); err != nil {
		fmt.Fprintln(os.Stderr, "agent-manager:", err)
		os.Exit(1)
	}
}

func run(state string) error {
	if state == "" {
		return fmt.Errorf("-state is required")
	}
	// Before the Rust library starts threads that read the environment.
	refresh := loginenv.Activate()
	backend, guest := lithe.NewBackend("agent-manager"), remote.NewGuest()
	if !carryChannels(backend.Handle().Host()) {
		return fmt.Errorf("the library was in use before its channels were installed")
	}
	m, err := newModule(backend, guest, state)
	if err != nil {
		return err
	}
	if err := errors.Join(
		backend.Function(openFunction, m.openWindow),
		backend.Function(conversationsFunction, m.openConversations),
		m.registerGeneration(),
		backend.Function(commitGenerateFunction, m.generateCommitMessage),
		backend.View(settingsFunction, m.settingsView),
	); err != nil {
		return err
	}
	backend.OnContextsChanged(m.contextsChanged)
	backend.OnChannelPeersChanged(m.peersChanged)
	go m.resumeKeySwitch()
	if m.settings.get().MCPSearch {
		m.failed("mcp_sessions", m.startMCP())
	}
	go m.work()
	if refresh != nil {
		go func() { m.failed("login_environment", refresh()) }()
	}
	// Lithe ends the process with the protocol, whatever the windows are doing.
	go func() {
		code := backend.Listen()
		m.closeMCP()
		os.Exit(code)
	}()
	return guest.Run(func(*app.Application) error { return nil })
}
