package workbench

import (
	"context"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/termview"
)

// handleRunInTerminal answers a DAP runInTerminal reverse request decoded by Core.
// Only integrated terminals in local workspaces are supported; external requests,
// missing executables, and remote workspaces fail with a localized message so the
// adapter never hangs waiting for a reply.
func (a *App) handleRunInTerminal(p *project, session *debugSession, event core.DebugEvent) {
	if a.project != p || !p.debug.hasSession(session) || session.stopped.Load() || event.RequestID == "" || event.RunInTerminal == nil {
		return
	}
	lang := a.language()
	fail := func(reason error, message string) {
		a.backgroundFailed("debug_run_in_terminal", reason)
		a.respondRunInTerminal(p, session, core.DebugRunInTerminalResponse{
			SessionID: session.id,
			RequestID: event.RequestID,
			Success:   false,
			Message:   message,
		})
	}
	if p.remote != nil {
		fail(errors.New("remote workspace"), i18n.Shared(lang, "desktop.debug.runInTerminalUnavailable"))
		return
	}
	req := *event.RunInTerminal
	if req.Kind == core.DebugRunInTerminalExternal {
		fail(errors.New("external terminal unsupported"), i18n.Shared(lang, "desktop.debug.runInTerminalExternalUnsupported"))
		return
	}
	if len(req.Args) == 0 || strings.TrimSpace(req.Args[0]) == "" {
		fail(errors.New("missing executable"), i18n.Shared(lang, "desktop.debug.runInTerminalStartFailed"))
		return
	}
	program, args, usesShell := runInTerminalCommand(runtime.GOOS, req, exec.LookPath, os.Getenv("COMSPEC"))
	env, unset := runInTerminalEnvironment(req.Environment)
	dir := resolveRunInTerminalDir(p.root, req.Cwd)
	title := req.Title
	if title == "" {
		title = filepath.Base(req.Args[0])
	}
	var (
		termID    int
		responded bool
	)
	t := a.newTerminalWith(p, terminalOptions{
		shell:        program,
		args:         args,
		env:          env,
		unset:        unset,
		dir:          dir,
		title:        title,
		activate:     true,
		localOnly:    true,
		runImmediate: true,
		// Keep the debuggee output visible after exit without restarting it on Enter.
		exited: func(*int) {},
		started: func(pid int, err error) {
			if responded {
				return
			}
			responded = true
			if termID != 0 {
				delete(session.launchingTerminals, termID)
			}
			if err != nil {
				if session.stopped.Load() || a.project != p || !p.debug.hasSession(session) {
					return
				}
				message := i18n.Shared(lang, "desktop.debug.runInTerminalStartFailed")
				if errors.Is(err, termview.ErrClosed) {
					message = i18n.Shared(lang, "desktop.debug.runInTerminalClosed")
				}
				a.respondRunInTerminal(p, session, core.DebugRunInTerminalResponse{
					SessionID: session.id,
					RequestID: event.RequestID,
					Success:   false,
					Message:   message,
				})
				return
			}
			if a.project != p || !p.debug.hasSession(session) || session.stopped.Load() {
				// Started runs inside pumpTerminal while iterating p.terms.list, so
				// defer closing the tab onto the next window turn.
				if id := termID; id != 0 {
					a.post(func(a *App) {
						if a.project == p && p.terms.find(id) != nil {
							a.closeTerminal(p, id)
						}
					})
				}
				return
			}
			response := core.DebugRunInTerminalResponse{
				SessionID: session.id,
				RequestID: event.RequestID,
				Success:   true,
			}
			if pid > 0 && pid <= math.MaxInt32 {
				pid64 := int64(pid)
				if usesShell {
					response.ShellProcessID = &pid64
				} else {
					response.ProcessID = &pid64
				}
			}
			a.respondRunInTerminal(p, session, response)
		},
	})
	if t == nil {
		fail(errors.New("terminal unavailable"), i18n.Shared(lang, "desktop.debug.runInTerminalUnavailable"))
		return
	}
	termID = t.id
	if !responded {
		if session.launchingTerminals == nil {
			session.launchingTerminals = make(map[int]struct{})
		}
		session.launchingTerminals[termID] = struct{}{}
	}
	if g := p.terms.bench.GroupOf(terminalMember(t.id)); g != nil && g.ID == toolGroup {
		a.reduceChrome(core.SetChromeOpen(itemTerminal, true))
	}
	a.selectTerminal(p, t.id)
}

// respondRunInTerminal sends the reply through Core and writes any outbound DAP
// frames before posting the updated session state.
func (a *App) respondRunInTerminal(p *project, session *debugSession, response core.DebugRunInTerminalResponse) {
	a.background(p, debugOperationTimeout, func(ctx context.Context) func(*App) {
		session.operationMu.Lock()
		defer session.operationMu.Unlock()
		if session.stopped.Load() {
			return nil
		}
		update, err := a.kernel.DebugRunInTerminalResponse(ctx, response)
		if err != nil {
			return func(a *App) { a.finishDebugError(p, session, err) }
		}
		if err := session.writeFrames(update.OutboundFrames); err != nil {
			return a.debugWriteFailed(p, session, err)
		}
		a.postDebugUpdate(p, session, update)
		return nil
	})
}

func runInTerminalCommand(goos string, req core.DebugRunInTerminalRequest, lookPath func(string) (string, error), comspec string) (program string, args []string, usesShell bool) {
	if !req.ArgsCanBeInterpretedByShell {
		args = slices.Clone(req.Args[1:])
		if args == nil {
			args = []string{}
		}
		return req.Args[0], args, false
	}
	command := strings.Join(req.Args, " ")
	if goos == "windows" {
		for _, candidate := range []string{"pwsh.exe", "powershell.exe"} {
			if lookPath != nil {
				if path, err := lookPath(candidate); err == nil {
					return path, []string{"-NoLogo", "-NoProfile", "-Command", command}, true
				}
			}
		}
		if comspec == "" {
			comspec = "cmd.exe"
		}
		return comspec, []string{"/d", "/c", command}, true
	}
	return "/bin/sh", []string{"-c", command}, true
}

func runInTerminalEnvironment(entries []core.DebugRunInTerminalEnvVar) (env, unset []string) {
	for _, entry := range entries {
		if entry.Value == nil {
			unset = append(unset, entry.Name)
		} else {
			env = append(env, entry.Name+"="+*entry.Value)
		}
	}
	return env, unset
}

func resolveRunInTerminalDir(root, cwd string) string {
	if strings.TrimSpace(cwd) == "" {
		return root
	}
	if filepath.IsAbs(cwd) {
		return cwd
	}
	return filepath.Join(root, cwd)
}
