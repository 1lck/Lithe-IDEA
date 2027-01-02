package pluginhost

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// Launch kinds the contract defines.
const (
	// LaunchPackaged starts a program shipped inside the package.
	LaunchPackaged = "packaged"
	// LaunchRuntime starts a packaged runtime that loads an entry file.
	LaunchRuntime = "runtime"
	// LaunchSystemCommand starts a bare command the host resolves itself, such as
	// `gopls` or `pylsp`.
	LaunchSystemCommand = "systemCommand"
	// LaunchTool starts the executable the host resolved for one of the plugin's
	// tool definitions. A backend-resolved language-server launch answers with it.
	LaunchTool = "tool"
	// LaunchCommand starts the program the user's language-server configuration names, which the
	// caller resolved (StartRequest.Executable); no plugin can plan it.
	LaunchCommand = "command"
)

// Launch is the part of a Core launch plan this package verifies: which program
// runs and which package files it needs.
//
// It mirrors only the fields that decide what executes, rather than the whole of
// core.PluginBackendPlan, so the verification stays testable without the kernel.
// The caller that owns the Core client fills it from the plan it received.
type Launch struct {
	// Kind is LaunchPackaged, LaunchRuntime or LaunchSystemCommand.
	Kind string
	// Path is the packaged program, relative to the package.
	Path string
	// Entry is the packaged runtime entry file, relative to the package.
	Entry string
	// PackagedRuntime is the runtime executable, relative to the package.
	PackagedRuntime string
	// Tool is the host runtime a runtime launch starts when it ships no
	// packaged runtime, such as a plugin-written program loaded by a JVM.
	Tool string
	// Commands are the bare command names a system-command launch offers, in the
	// order the host should try them.
	Commands []string
	// Required are the package-relative paths the launch needs.
	Required []string
}

// Resolved is what VerifyLaunch proved about a launch.
type Resolved struct {
	// Executable is the program that will be started.
	Executable string
	// Entry is the verified entry file, empty when the plan names none.
	Entry string
	// Runtime is the verified runtime executable, empty when the plan names none.
	Runtime string
	// Required holds every verified required path, in plan order.
	Required []string
}

// VerifyLaunch resolves every path a launch will use against the installed
// package.
//
// A launch that names a program it does not ship, or reaches one through a
// symbolic link, is refused here rather than started. Nothing in the plan is
// trusted: the kind decides which fields are required, and every path is resolved
// one segment at a time.
func VerifyLaunch(packageDirectory string, launch Launch) (Resolved, error) {
	switch launch.Kind {
	case LaunchPackaged:
		if launch.Path == "" {
			return Resolved{}, fmt.Errorf("%w: a packaged launch names no program", ErrPackagePath)
		}
		executable, err := ResolveExecutable(packageDirectory, launch.Path)
		if err != nil {
			return Resolved{}, err
		}
		required, err := ResolvePackagePaths(packageDirectory, launch.Required)
		if err != nil {
			return Resolved{}, err
		}
		return Resolved{Executable: executable, Required: required}, nil
	case LaunchRuntime:
		// A runtime launch either ships its runtime in the package or names a
		// host runtime the caller resolves. The entry is always package-owned.
		if launch.PackagedRuntime == "" && launch.Tool == "" {
			return Resolved{}, fmt.Errorf("%w: a runtime launch names no runtime", ErrPackagePath)
		}
		resolved := Resolved{}
		if launch.PackagedRuntime != "" {
			runtime, err := ResolveExecutable(packageDirectory, launch.PackagedRuntime)
			if err != nil {
				return Resolved{}, err
			}
			resolved.Runtime = runtime
		}
		if launch.Entry != "" {
			entry, err := ResolvePackagePath(packageDirectory, launch.Entry)
			if err != nil {
				return Resolved{}, err
			}
			resolved.Entry = entry
		}
		required, err := ResolvePackagePaths(packageDirectory, launch.Required)
		if err != nil {
			return Resolved{}, err
		}
		resolved.Required = required
		return resolved, nil
	case LaunchSystemCommand, LaunchCommand:
		// Neither names a package program: the host resolves a bare command itself, and the
		// caller resolved the user's own, so there is nothing here to verify beyond the
		// package files the launch still needs.
		required, err := ResolvePackagePaths(packageDirectory, launch.Required)
		if err != nil {
			return Resolved{}, err
		}
		return Resolved{Required: required}, nil
	case LaunchTool:
		// Current Core plans represent runtime entries as tools. Apply the same
		// native path verification as a legacy runtime before Core instantiates
		// the tool's entry template; a bare tool has no entry to verify.
		if launch.Tool == "" {
			return Resolved{}, fmt.Errorf("%w: a tool launch names no tool", ErrPackagePath)
		}
		entry, err := plannedPackagePath(packageDirectory, launch.Entry)
		if err != nil {
			return Resolved{}, err
		}
		runtime, err := plannedPackagePath(packageDirectory, launch.PackagedRuntime)
		if err != nil {
			return Resolved{}, err
		}
		return VerifyLaunch(packageDirectory, Launch{Kind: LaunchRuntime, Tool: launch.Tool, Entry: entry, PackagedRuntime: runtime, Required: launch.Required})
	default:
		return Resolved{}, fmt.Errorf("%w: unknown launch kind %q", ErrPackagePath, launch.Kind)
	}
}

// ResolveCommand returns the first command the host can find, in the order the
// plan offers them.
//
// A system-command launch names bare commands and the host resolves them with its
// own tool discovery. lookup decides where: PATH, then the directories the host
// installed the plugin's commands into (see CommandStore.Lookup). Project
// toolchains and user overrides are not consulted, so a plan that depends on them
// is refused rather than started with whatever PATH happens to hold. When no
// command is found the error is a *CommandMissingError naming them.
//
// A name that carries a separator is refused: the contract lists bare command
// names, and a path would let a plan name a file the host never checked.
func ResolveCommand(commands []string, lookup func(name string) (string, error)) (string, error) {
	if lookup == nil {
		return "", fmt.Errorf("%w: no command lookup", ErrPackagePath)
	}
	missing := make([]string, 0, len(commands))
	for _, command := range commands {
		if command == "" || strings.ContainsAny(command, `/\`) {
			continue
		}
		if path, err := lookup(command); err == nil && path != "" {
			return path, nil
		}
		missing = append(missing, command)
	}
	if len(missing) == 0 {
		return "", fmt.Errorf("%w: the plan names no bare command", ErrPackagePath)
	}
	return "", &CommandMissingError{Commands: missing}
}

// CommandMissingCode is the contract's code for a systemCommand launch none of
// whose commands the host found.
const CommandMissingCode = "plugin.command.missing"

// CommandMissingError is plugin.command.missing: none of the bare commands a
// systemCommand launch names is on PATH or in a directory the host installed the
// plugin's commands into. The window shows it in the user's language, and plugin
// management offers the command's installer when the plugin declares one.
type CommandMissingError struct {
	// Commands are the commands looked for, in the launch's order.
	Commands []string
}

func (e *CommandMissingError) Error() string {
	return CommandMissingCode + ": none of the commands " + strings.Join(e.Commands, ", ") + " is available"
}

// GrantServices narrows the host-service grants a launch asks for using Core's
// `plugins.hostApi.describe` catalog.
//
// A grant is admitted only when Core declares it and every non-Core-served
// method under that grant has a registered native handler. Implicit methods
// (empty Grant) need no grant and are never returned. Duplicate requested
// grants are deduplicated while preserving the first occurrence's order.
func GrantServices(requested []string, catalog []core.PluginHostAPIMethod, services *Services) []string {
	if services == nil || len(requested) == 0 || len(catalog) == 0 {
		return nil
	}
	registered := make(map[string]struct{})
	for _, method := range services.Grant() {
		registered[method] = struct{}{}
	}
	byGrant := make(map[string][]core.PluginHostAPIMethod, len(catalog))
	for _, entry := range catalog {
		// The legacy session service can be Core-served, but has no desktop consumer.
		if entry.Grant == "" || entry.Service == "agents" {
			continue
		}
		byGrant[entry.Grant] = append(byGrant[entry.Grant], entry)
	}
	granted := make([]string, 0, len(requested))
	seen := make(map[string]struct{}, len(requested))
	for _, grant := range requested {
		if _, dup := seen[grant]; dup {
			continue
		}
		methods := byGrant[grant]
		if len(methods) == 0 {
			continue
		}
		admitted := true
		for _, method := range methods {
			if method.CoreServed {
				continue
			}
			if _, ok := registered[method.Method]; !ok {
				admitted = false
				break
			}
		}
		if !admitted {
			continue
		}
		seen[grant] = struct{}{}
		granted = append(granted, grant)
	}
	if len(granted) == 0 {
		return nil
	}
	return granted
}

// Core expands tool entry paths to absolute native paths. Relativizing them
// preserves ResolvePackagePath's segment-by-segment no-symlink verification;
// traversal, other volumes and files outside the package remain refusals.
func plannedPackagePath(root, path string) (string, error) {
	if !filepath.IsAbs(path) {
		return path, nil
	}
	relative, err := filepath.Rel(root, path)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrPackagePath, err)
	}
	return filepath.ToSlash(relative), nil
}
