// Command lithe is the Lithe desktop client: one window with the start screen and the
// workbench of an open project, painted with Viva on top of the Rust kernel.
package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop"
	"github.com/1lck/Lithe-IDEA/desktop/internal/appicon"
	"github.com/1lck/Lithe-IDEA/desktop/internal/buildinfo"
	"github.com/1lck/Lithe-IDEA/desktop/internal/cli"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/crashorigin"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackage"
	"github.com/1lck/Lithe-IDEA/desktop/internal/loginenv"
	"github.com/1lck/Lithe-IDEA/desktop/internal/logstore"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/1lck/Lithe-IDEA/desktop/internal/workbench"
	"github.com/vivaui/viva/app/singleinstance"
)

func main() {
	// Git and SSH run this program as the AskPass helper of a Git command the user started in
	// Lithe. The helper only relays one question to that window and prints the answer, so it
	// returns before any window, log, store or login environment exists.
	if prompt, helper := core.GitAskPassRequest(os.Args); helper {
		os.Exit(core.GitAskPass(prompt))
	}
	// AppKit needs the process's main thread for the application and its windows. Pin the
	// main goroutine before any setup that can yield, so the scheduler cannot move it.
	runtime.LockOSThread()
	client := core.NewClient()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	launch, err := client.PlanCLILaunch(ctx, os.Args[1:])
	cancel()
	if err != nil {
		fail(err)
	}
	switch launch.Action {
	case "theme":
		if launch.Theme == nil {
			os.Exit(1)
		}
		os.Exit(runTheme(client, *launch.Theme))
	case "help":
		fmt.Println(i18n.Shared(i18n.Detect([]string{os.Getenv("LC_ALL"), os.Getenv("LC_MESSAGES"), os.Getenv("LANG")}), "desktop.cli.usage"))
		return
	case "version":
		fmt.Println(desktop.Version())
		return
	}
	ctx, cancel = context.WithTimeout(context.Background(), 10*time.Second)
	path, file, err := cli.Target(ctx, client, launch.Path)
	cancel()
	if err != nil {
		fail(err)
	}
	if launch.Detach {
		if err := launchGUI(path, launch.Link, launch.NewWindow); err != nil {
			fail(err)
		}
		return
	}
	// This process shows a window, and the window cannot be made before the icon is decoded:
	// the decoding starts here, so it runs while the rest of the start does.
	appicon.Preload()
	preferences, err := store.Open()
	if err != nil {
		fail(err)
	}
	// A start on the user data of a copy that is already running hands that copy its launch and
	// exits before any window, log, plugin or login shell exists; the copy brings its window
	// forward and opens the path. A claim that cannot be made either way leaves this process
	// running on its own, as every start did before.
	var claim *singleinstance.Instance
	var claimErr error
	var launches *workbench.LaunchInbox
	if launch.HandOff {
		build := ""
		if buildinfo.Development {
			build = cli.DevelopmentBuild()
		}
		inbox := workbench.NewLaunchInbox()
		var primary bool
		claim, primary, claimErr = singleinstance.SingleInstance(
			cli.InstanceID(preferences.Dir(), build), cli.HandOffArgs(path, launch.Link), func(l singleinstance.Launch) {
				// Lithe opens only the handed path or link; it runs nothing on the requester's
				// behalf that depends on the elevation reported in l.Elevated.
				inbox.Receive(l.Args)
			})
		if claimErr == nil && !primary {
			return
		}
		if claim != nil {
			inbox.Claimed(claim.Close)
			launches = inbox
		}
	}
	// An app started from Finder or the Dock gets only the system PATH; take the login shell's
	// before any project services start. The CLI requests above are synchronous pure rules.
	var startupLogs *core.BufferedLogEmitter
	var refreshLoginEnvironment func() error
	if !file {
		startupLogs = &core.BufferedLogEmitter{}
		refreshLoginEnvironment = loginenv.ActivateWithLogger(startupLogs)
	}
	version := desktop.Version()
	options := workbench.DesktopOptions(client, preferences, version)
	if file {
		options.OpenFile = path
	} else {
		options.OpenPath = path
	}
	options.Link = launch.Link
	options.Launches = launches
	options.NewWindow = launch.NewWindow
	// A log that cannot be opened leaves the client without its log window instead of
	// keeping it from starting; the window says so when the log is asked for.
	logs, err := logstore.Open(logstore.Options{Kernel: client, Settings: preferences, Version: version})
	if err != nil {
		fmt.Fprintln(os.Stderr, "lithe: log:", err)
	} else {
		// Core holds one waker for the process; this client's log is the one that drains it.
		logs.ObserveCoreFacts()
		captureCrashes(logs, preferences)
		options.Logs = logs
		if claimErr != nil {
			fields := core.LogErrorFields(claimErr)
			fields["operation"] = "single_instance_claim"
			logs.Emit(core.LevelWarn, "app.background.operation_failed", "", fields)
		}
	}
	if startupLogs != nil {
		if logs != nil {
			startupLogs.Attach(logs)
		} else {
			startupLogs.Attach(nil)
		}
	}
	if refreshLoginEnvironment != nil {
		go func() {
			if err := refreshLoginEnvironment(); err != nil && logs != nil {
				fields := core.LogErrorFields(err)
				fields["operation"] = "login_path_cache_write"
				logs.Emit(core.LevelWarn, "app.background.operation_failed", "", fields)
			}
		}()
	}
	err = workbench.New(options).Run()
	// Run released the claim as its window loop ended; Close is idempotent, and this one keeps
	// the release from depending on that path.
	claim.Close()
	// os.Exit skips deferred calls, so the log is closed, and its queue written, here.
	if logs != nil {
		logs.Close()
	}
	if err != nil {
		fail(err)
	}
}

// The shell launcher exits after starting the GUI, without a shell subprocess or
// inherited terminal streams. The child receives an absolute path or the link and no --cli;
// it keeps --new-window, and without it hands its launch to a copy already running.
func launchGUI(path string, link *core.CLILink, newWindow bool) error {
	executable, err := installedpackage.Executable()
	if err != nil {
		return err
	}
	args := []string{}
	if newWindow {
		args = append(args, "--new-window")
	}
	args = append(args, cli.HandOffArgs(path, link)...)
	cmd := exec.Command(executable, args...)
	detachGUI(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// fail reports an error that keeps the client from starting or running and exits.
func fail(err error) {
	fmt.Fprintln(os.Stderr, "lithe:", err)
	os.Exit(1)
}

// captureCrashes has the log keep a fatal crash for the next start, and tell how earlier
// sessions ended: the runtime writes a crash only to stderr, which a packaged app sends nowhere.
// If a plugin library in this process causes it, the log keeps which. The crashes are recorded
// here, before any window can load a plugin, because a plugin that caused several may be kept out
// of this process (pluginservice).
func captureCrashes(logs *logstore.Store, preferences *store.Store) {
	logs.CaptureCrashes()
	for _, crash := range logs.PluginCrashes() {
		if err := pluginstate.RecordCrash(preferences, crash.Plugin, core.NativeCrash{Version: crash.Version, AtMS: crash.At.UnixMilli()}); err != nil {
			fields := core.LogErrorFields(err)
			fields["operation"] = "plugin_crash_record"
			logs.Emit(core.LevelWarn, "app.background.operation_failed", "", fields)
		}
	}
	nativeplugin.Mapping = func(o nativeplugin.Options) func(string) {
		return crashorigin.Loading(crashorigin.Library{Plugin: o.PluginID, Version: o.Version, File: o.Library})
	}
}
