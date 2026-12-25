// Command agent-manager is the backend of the Lithe Agent Manager plugin: everything Lithe knows
// about AI agents, in a process of its own. Lithe shows the windows it draws and carries its
// channels to the agent plugins, and knows nothing about agents itself.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime"

	"github.com/1lck/Lithe-IDEA/desktop/internal/loginenv"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/remote"
)

func main() {
	// The windows' thread is the first one, which the system's text and image services want.
	runtime.LockOSThread()
	state := flag.String("state", "", "directory for everything the plugin keeps")
	readSessions := flag.Bool("read-sessions", false, "let the agent plugins read their recorded sessions")
	flag.Parse()
	if err := run(*state, *readSessions); err != nil {
		fmt.Fprintln(os.Stderr, "agent-manager:", err)
		os.Exit(1)
	}
}

func run(state string, readSessions bool) error {
	if state == "" {
		return fmt.Errorf("-state is required")
	}
	// Before the Rust library starts threads that read the environment.
	refresh := loginenv.Activate()
	backend, guest := lithe.NewBackend("agent-manager"), remote.NewGuest()
	if !carryChannels(backend.Handle().Host()) {
		return fmt.Errorf("the library was in use before its channels were installed")
	}
	m, err := newModule(backend, guest, state, readSessions)
	if err != nil {
		return err
	}
	if err := errors.Join(
		backend.Function(openFunction, m.openWindow),
		backend.Function(conversationsFunction, m.openConversations),
		backend.Function(generateFunction, m.generateText),
		backend.Function(commitGenerateFunction, m.generateCommitMessage),
		backend.OnSettingsChanged(m.settingsChanged),
	); err != nil {
		return err
	}
	backend.OnContextsChanged(m.contextsChanged)
	backend.OnChannelPeersChanged(m.peersChanged)
	go m.work()
	if refresh != nil {
		go func() { m.failed("login_environment", refresh()) }()
	}
	// Lithe ends the process with the protocol, whatever the windows are doing.
	go func() { os.Exit(backend.Listen()) }()
	return guest.Run(func(*app.Application) error { return nil })
}
