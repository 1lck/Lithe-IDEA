// Command markdown is the backend of the Lithe Markdown Studio module: native Viva-rendered
// Markdown preview, per-block code controls, and reader features running in an isolated
// processView process.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime"

	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/remote"
)

func main() {
	state := flag.String("state", "", "directory for everything the module persists")
	flag.Parse()
	// Viva window operations stay on the first OS thread.
	runtime.LockOSThread()
	if err := run(*state); err != nil {
		fmt.Fprintln(os.Stderr, "markdown-module:", err)
		os.Exit(1)
	}
}

func run(state string) error {
	if state == "" {
		return fmt.Errorf("-state is required")
	}
	backend, guest := lithe.NewBackend("markdown"), remote.NewGuest()
	m, err := newModule(backend, guest, state)
	if err != nil {
		return err
	}
	if err := errors.Join(
		backend.Function(previewOpenFunction, m.openPreview),
		backend.OnCommand(openTabCommandID, m.openActiveTab),
		backend.View(settingsViewFunction, m.settingsView),
	); err != nil {
		return err
	}
	backend.OnContextsChanged(m.contextsChanged)
	backend.OnShutdown(m.shutdown)

	go func() {
		code := backend.Listen()
		m.shutdown()
		os.Exit(code)
	}()
	return guest.Run(func(*app.Application) error { return nil })
}
