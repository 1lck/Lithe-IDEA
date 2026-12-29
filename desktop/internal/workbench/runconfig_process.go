package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprocess"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/localshell"
	"github.com/1lck/Lithe-IDEA/desktop/internal/loginenv"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/processledger"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shellkind"
)

// This file starts the built-in process runs: shell, PowerShell and batch scripts and
// programs. Core plans each run (`runConfig.createLaunchPlan`); the host only finds the
// executable, writes a script saved as text to a temporary file, and starts the process
// with its output in the Run window. No build plugin takes part, so these runs work while
// every plugin is missing or broken.
//
// Note: 内置运行和运行配置文件格式的决策见 .agents/notes/implemented/architecture/2026-11-18-builtin-process-runs-and-run-file-formats.md

// inlineScriptDirectoryPattern names the temporary directory a script saved as text runs
// from. It lives under the system's temporary directory, never in the app bundle or the
// project, and is removed once the process exits; one left by a crash is the system's to
// clean.
const inlineScriptDirectoryPattern = "lithe-run-script-"

// errRunProgramNotFound is a planned command that no PATH directory holds.
var errRunProgramNotFound = errors.New("run program not found")

// startProcessRun begins the run of a built-in process configuration, or of one of a kind a
// plugin declares, beside the window's other executions and starts it once unsaved documents
// are saved, so the process reads the files on disk. Rerun starts it again.
func (a *App) startProcessRun(p *project, configuration core.RunConfiguration, connection *core.RemoteWorkspaceConnection, debug *connectionDebug) *buildOperation {
	id := configuration.ID
	op := a.beginRunOperation(p, configuration.Name, id, configurationRunKey(id), func(a *App, p *project) {
		if debug != nil {
			a.debugRunConfiguration(p, id, debug.launch.ConfigurationType)
			return
		}
		a.runConfiguration(p, id)
	})
	op.connection = connection
	op.debug = debug
	a.saveProjectDocuments(p, func(ok bool) {
		if op.cancelled {
			a.finishBuildError(p, op, context.Canceled)
			return
		}
		if !ok {
			a.endBuildOperation(p, op, "failed", nil, "unsaved documents could not be saved", "")
			return
		}
		a.runBeforeLaunch(p, op, id, func() {
			if key, ok := configuration.RunTypeReference(); ok {
				if launcher := p.applicationLauncher(key); launcher != nil {
					a.launchApplicationRun(p, op, id, key, *launcher)
				} else if debug != nil {
					a.finishBuildError(p, op, errors.New(a.text.Build.TargetMissing))
				} else {
					a.launchDeclaredRun(p, op, id, key)
				}
				return
			}
			if p.remote != nil {
				a.launchRemoteProcessRun(p, op, id)
				return
			}
			a.launchProcessRun(p, op, id)
		})
	})
	return op
}

// launchProcessRun plans the run, starts its process and waits for it off the window
// thread. The plan is bounded by the run preparation time; the process runs until it
// exits, the user stops it or the project closes.
func (a *App) launchProcessRun(p *project, op *buildOperation, id string) {
	root, kernel, language, logs := p.root, a.kernel, a.language(), a.logSink
	automatic := automaticShellRuns(p.runConfigs.list)[id]
	a.background(p, 0, func(ctx context.Context) func(*App) {
		ctx = attachedWorkspaceContext(ctx, op.connection)
		bounded, cancel := context.WithTimeout(ctx, runPreparationTimeout)
		defer cancel()
		prepare, release := op.bind(bounded)
		defer release()
		process, span, cleanup, err := a.startConfiguredProcess(prepare, ctx, kernel, language, logs, root, id, automatic, func(text string) {
			a.streamBuildOutput(p, op, text)
		})
		defer cleanup()
		if err != nil {
			span.finishStartError(ctx, op, err, err)
			return func(a *App) { a.finishBuildError(p, op, err) }
		}
		a.post(func(a *App) { a.attachProcess(p, op, process) })
		err = process.Wait()
		span.finishExit(ctx, op, err, err)
		return func(a *App) { a.finishBuildRun(p, op, err) }
	})
}

// startConfiguredProcess plans the built-in process run id under prepare and starts its
// process under run, which ends it when it ends; output receives what the process prints.
// cleanup removes the temporary directory of a script saved as text once the process
// exited, and is always set. It runs off the window thread, with the kernel and language
// taken on it. automaticShell says the configuration is a shell script run whose
// interpreter is left automatic; only then may a Windows run fall back to an installed
// POSIX shell outside the run's PATH.
func (a *App) startConfiguredProcess(prepare, run context.Context, kernel Kernel, language i18n.Language, logs core.LogEmitter, root, id string, automaticShell bool, output func(string)) (*buildprocess.Process, *runProcessSpan, func(), error) {
	cleanup := func() {}
	scratch, err := os.MkdirTemp("", inlineScriptDirectoryPattern)
	if err != nil {
		return nil, nil, cleanup, err
	}
	cleanup = func() {
		if err := os.RemoveAll(scratch); err != nil {
			a.backgroundFailedIn(run, "run_inline_script_cleanup", err)
		}
	}
	plan, err := kernel.CreateRunLaunchPlan(prepare, root, id, filepath.Join(scratch, "script"))
	if err != nil {
		return nil, nil, cleanup, err
	}
	spec, err := a.processRunSpec(prepare, root, plan, automaticShell)
	if errors.Is(err, errRunProgramNotFound) {
		err = errors.New(i18n.SharedFormat(language, "desktop.runConfig.programNotFound", map[string]string{"program": plan.Executable.Command}))
	}
	if err == nil && plan.InlineScript != nil {
		err = writeInlineScript(scratch, *plan.InlineScript)
	}
	if err == nil {
		err = prepare.Err()
	}
	if err != nil {
		return nil, nil, cleanup, err
	}
	span := startRunProcessSpan(run, logs, spec.Executable)
	process, err := buildprocess.Start(run, spec, func(_ buildprocess.Stream, text string) { output(text) })
	return process, span, cleanup, err
}

// processRunSpec turns a launch plan into the process to start: the executable found, the
// working directory under the project, and the environment the plan sets over the login
// environment. A toolchain executable brings its own variables and PATH entries.
// automaticShell allows a Windows bare bash or sh to skip WSL's launcher and fall back to
// an installed native POSIX shell; any other bare command is found on the run's PATH only.
func (a *App) processRunSpec(ctx context.Context, root string, plan core.RunLaunchPlan, automaticShell bool) (buildprocess.Spec, error) {
	directory, err := projectRunDirectory(root, plan.WorkingDirectory)
	if err != nil {
		return buildprocess.Spec{}, err
	}
	environment := make(map[string]string, len(plan.Environment)+len(plan.Env))
	maps.Copy(environment, plan.Environment)
	maps.Copy(environment, plan.Env)
	spec := buildprocess.Spec{
		Kind:             processledger.KindRun,
		Arguments:        plan.Arguments,
		WorkingDirectory: directory,
		CommandLine:      plan.CommandLine,
	}
	switch executable := plan.Executable; {
	case executable.Path != "":
		if !filepath.IsAbs(executable.Path) {
			return buildprocess.Spec{}, fmt.Errorf("run program path is not absolute: %s", executable.Path)
		}
		spec.Executable = executable.Path
	case executable.Command != "":
		searchPath, set := lookupEnvVar(environment, "PATH")
		if !set {
			searchPath = loginenv.Path()
		}
		if runtime.GOOS == "windows" && automaticShell && isWindowsPosixShellCommand(executable.Command) {
			var installedShells []localshell.Choice
			if a.listShells != nil {
				installedShells = a.listShells()
			}
			exe, updatedPath, hasPath, lookupErr := resolveWindowsPosixShell(executable.Command, searchPath, installedShells)
			if lookupErr != nil {
				return buildprocess.Spec{}, lookupErr
			}
			spec.Executable = exe
			if hasPath {
				setWindowsPath(environment, updatedPath)
			}
		} else {
			spec.Executable, err = runCommandOnPath(executable.Command, searchPath)
			if err != nil {
				return buildprocess.Spec{}, err
			}
		}
	case executable.Toolchain != "":
		selection, err := a.resolveRunRuntime(ctx, root, plan.WorkingDirectory, executable)
		if err != nil {
			return buildprocess.Spec{}, err
		}
		spec.Executable = selection.Executable
		environment = applyToolchainSelection(environment, selection)
	default:
		return buildprocess.Spec{}, errors.New("run launch plan has no executable")
	}
	spec.Environment = environment
	return spec, nil
}

// projectRunDirectory is the native path of a project-relative '/' working directory. Core
// keeps it inside the project; one that leaves it is refused here too.
func projectRunDirectory(root, directory string) (string, error) {
	native := filepath.FromSlash(directory)
	if directory == "" {
		native = "."
	}
	if !filepath.IsLocal(native) && filepath.Clean(native) != "." {
		return "", fmt.Errorf("run working directory is outside the project: %s", directory)
	}
	return filepath.Join(root, native), nil
}

// runCommandOnPath finds a bare command name in the absolute directories of searchPath, in
// order, with the platform's executable extensions on Windows. Relative entries are skipped,
// so a command never resolves against the current directory.
func runCommandOnPath(name, searchPath string) (string, error) {
	for _, directory := range filepath.SplitList(searchPath) {
		if directory == "" || !filepath.IsAbs(directory) {
			continue
		}
		if path, err := pluginhost.CommandInDirectory(directory, name); err == nil {
			return path, nil
		}
	}
	return "", fmt.Errorf("%w: %s: %w", errRunProgramNotFound, name, exec.ErrNotFound)
}

// automaticShellRuns says, by configuration ID, which configurations are shell script runs
// whose interpreter is left automatic (Core plans the platform's POSIX shell for them).
func automaticShellRuns(configurations []core.RunConfiguration) map[string]bool {
	automatic := make(map[string]bool)
	for _, configuration := range configurations {
		if configuration.Provider != runProviderShell {
			continue
		}
		var process struct {
			Interpreter string `json:"interpreter"`
		}
		if raw, ok := configuration.Extensions["process"]; ok && len(raw) > 0 {
			if json.Unmarshal(raw, &process) != nil {
				continue
			}
		}
		if strings.TrimSpace(process.Interpreter) == "" {
			automatic[configuration.ID] = true
		}
	}
	return automatic
}

func lookupEnvVar(environment map[string]string, key string) (string, bool) {
	if value, ok := environment[key]; ok {
		return value, true
	}
	if runtime.GOOS == "windows" {
		for existingKey, value := range environment {
			if strings.EqualFold(existingKey, key) {
				return value, true
			}
		}
	}
	return "", false
}

func setWindowsPath(environment map[string]string, value string) {
	for existingKey := range environment {
		if strings.EqualFold(existingKey, "PATH") && existingKey != "PATH" {
			delete(environment, existingKey)
		}
	}
	environment["PATH"] = value
}

func isWindowsPosixShellCommand(name string) bool {
	base := strings.TrimSuffix(strings.ToLower(name), ".exe")
	return base == "bash" || base == "sh"
}

func isWSLWindowsLauncher(path string) bool {
	normalized := strings.ReplaceAll(strings.ToLower(filepath.Clean(path)), "/", `\`)
	if strings.HasSuffix(normalized, `\system32\bash.exe`) || strings.HasSuffix(normalized, `\microsoft\windowsapps\bash.exe`) {
		return true
	}
	if systemRoot := os.Getenv("SystemRoot"); systemRoot != "" {
		systemLauncher := strings.ReplaceAll(strings.ToLower(filepath.Clean(filepath.Join(systemRoot, "System32", "bash.exe"))), "/", `\`)
		if normalized == systemLauncher {
			return true
		}
	}
	if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
		storeLauncher := strings.ReplaceAll(strings.ToLower(filepath.Clean(filepath.Join(localAppData, "Microsoft", "WindowsApps", "bash.exe"))), "/", `\`)
		if normalized == storeLauncher {
			return true
		}
	}
	return false
}

// resolveWindowsPosixShell finds a native Windows POSIX shell (such as Git Bash or Cygwin)
// before falling back to WSL's System32/WindowsApps bash.exe launcher, which misreads Windows
// paths when invoked directly for process.shell runs.
func resolveWindowsPosixShell(name, searchPath string, installedShells []localshell.Choice) (executable, updatedPath string, hasPath bool, err error) {
	return resolveWindowsPosixShellWith(name, searchPath, installedShells, pluginhost.CommandInDirectory)
}

func resolveWindowsPosixShellWith(name, searchPath string, installedShells []localshell.Choice, commandInDir func(directory, command string) (string, error)) (executable, updatedPath string, hasPath bool, err error) {
	entries := filepath.SplitList(searchPath)
	var firstWSL string
	wslIndex := -1
	var nativePath string
	nativeIndex := -1
	for index, directory := range entries {
		if directory == "" || !filepath.IsAbs(directory) {
			continue
		}
		found, lookupErr := commandInDir(directory, name)
		if lookupErr != nil {
			continue
		}
		if isWSLWindowsLauncher(found) {
			if firstWSL == "" {
				firstWSL = found
				wslIndex = index
			}
			continue
		}
		nativePath = found
		nativeIndex = index
		break
	}
	if nativePath == "" {
		nativePath = fallbackWindowsPosixShell(name, installedShells, commandInDir)
	}
	if nativePath == "" {
		if firstWSL != "" {
			return firstWSL, "", false, nil
		}
		return "", "", false, fmt.Errorf("%w: %s: %w", errRunProgramNotFound, name, exec.ErrNotFound)
	}
	if nativeIndex >= 0 && (wslIndex < 0 || nativeIndex < wslIndex) {
		return nativePath, "", false, nil
	}
	posixBin := nativePosixBinDirectory(nativePath, commandInDir)
	return nativePath, prependWindowsPath(posixBin, entries), true, nil
}

func fallbackWindowsPosixShell(name string, installedShells []localshell.Choice, commandInDir func(directory, command string) (string, error)) string {
	for _, choice := range installedShells {
		if choice.Path == "" || strings.HasPrefix(strings.ToLower(choice.Path), "wsl:") || isWSLWindowsLauncher(choice.Path) {
			continue
		}
		if shellkind.FromProgram(choice.Path) != shellkind.POSIX {
			continue
		}
		dir := filepath.Dir(choice.Path)
		if found, err := commandInDir(dir, name); err == nil && !isWSLWindowsLauncher(found) {
			return found
		}
		if strings.EqualFold(filepath.Base(dir), "bin") {
			usrBin := filepath.Clean(filepath.Join(dir, "..", "usr", "bin"))
			if found, err := commandInDir(usrBin, name); err == nil && !isWSLWindowsLauncher(found) {
				return found
			}
		}
	}
	return ""
}

func nativePosixBinDirectory(executable string, commandInDir func(directory, command string) (string, error)) string {
	dir := filepath.Dir(executable)
	if strings.EqualFold(filepath.Base(dir), "bin") {
		usrBin := filepath.Clean(filepath.Join(dir, "..", "usr", "bin"))
		if _, err := commandInDir(usrBin, "bash"); err == nil {
			return usrBin
		}
	}
	return dir
}

func prependWindowsPath(directory string, existing []string) string {
	result := make([]string, 0, len(existing)+1)
	result = append(result, directory)
	cleaned := filepath.Clean(directory)
	for _, entry := range existing {
		if entry == "" {
			continue
		}
		if strings.EqualFold(filepath.Clean(entry), cleaned) || slices.ContainsFunc(result, func(seen string) bool {
			return strings.EqualFold(filepath.Clean(seen), filepath.Clean(entry))
		}) {
			continue
		}
		result = append(result, entry)
	}
	return strings.Join(result, string(os.PathListSeparator))
}

// writeInlineScript writes a script saved as text where Core planned it, which must be a
// new file directly in the run's temporary directory.
func writeInlineScript(scratch string, script core.RunInlineScript) error {
	if filepath.Dir(script.Path) != filepath.Clean(scratch) {
		return fmt.Errorf("inline script is outside its temporary directory: %s", script.Path)
	}
	file, err := os.OpenFile(script.Path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o700)
	if err != nil {
		return err
	}
	_, err = file.WriteString(script.Content)
	return errors.Join(err, file.Close())
}
